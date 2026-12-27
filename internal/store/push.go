package store

// push.json holds what notifications on a locked phone need (74.5): the private
// key and the registrations of the phones. It is apart from config.json, so that
// neither is ever in a configuration, and it has no backup, so that both go with
// the switch or with the phone. It exists only while the switch is on. Nothing of
// its content is ever in an error or in the log.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"deck/internal/brand"
	"deck/internal/model"
	"deck/internal/push"
)

const (
	pushName    = "push.json"
	pushVersion = 1
)

// ErrPushOff says that notifications are off, so no registration is kept.
var ErrPushOff = errors.New("notifications are off")

type pushFile struct {
	Version int                   `json:"version"`
	Key     []byte                `json:"key"` // as push.NewPrivate makes it
	Phones  model.List[pushPhone] `json:"phones"`
}

// pushPhone is one registration. Its fields are those of push.Phone, so that each
// converts to the other.
type pushPhone struct {
	Device       string            `json:"device"`
	Subscription push.Subscription `json:"subscription"`
	Done         bool              `json:"done"`
}

// PushKey returns the key that signs notifications, or nil while they are off. It
// is the same *push.Key for as long as the private key is the same.
func (s *Store) PushKey() *push.Key {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notifyKey
}

// PushPhones returns a copy of the registrations: none while notifications are
// off.
func (s *Store) PushPhones() []push.Phone {
	s.mu.Lock()
	defer s.mu.Unlock()
	phones := make([]push.Phone, len(s.notify.Phones))
	for i, p := range s.notify.Phones {
		phones[i] = push.Phone(p)
	}
	return phones
}

// PutPushPhone records the registration of a paired phone, in place of an earlier
// one. It reports whether there is a paired phone with this ID; nothing is kept
// otherwise. While notifications are off it returns ErrPushOff. Nothing changes if
// the file cannot be written.
func (s *Store) PutPushPhone(p push.Phone) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.notifyKey == nil {
		return false, ErrPushOff
	}
	if s.deviceIndex(p.Device) < 0 {
		return false, nil
	}
	next := s.notify
	next.Phones = slices.Clone(next.Phones)
	if i := s.pushIndex(p.Device); i >= 0 {
		next.Phones[i] = pushPhone(p)
	} else {
		next.Phones = append(next.Phones, pushPhone(p))
	}
	return true, s.writePush(next)
}

// DeletePushPhone removes the registration of a phone. None is not an error.
// Nothing changes if the file cannot be written.
func (s *Store) DeletePushPhone(device string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deletePush(s.pushIndex(device))
}

// DeletePushSubscription removes the registration of a phone if it is still sub,
// so that one the phone has made meanwhile stays. Nothing changes if the file
// cannot be written.
func (s *Store) DeletePushSubscription(device string, sub push.Subscription) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.pushIndex(device)
	if i < 0 || s.notify.Phones[i].Subscription != sub {
		return nil
	}
	return s.deletePush(i)
}

// DeleteAllPushPhones removes every registration and keeps the key. Nothing
// changes if the file cannot be written.
func (s *Store) DeleteAllPushPhones() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.notify.Phones) == 0 {
		return nil
	}
	next := s.notify
	next.Phones = nil
	return s.writePush(next)
}

// deletePush removes the registration at i, or nothing if i is negative. s.mu is
// held.
func (s *Store) deletePush(i int) error {
	if i < 0 {
		return nil
	}
	next := s.notify
	next.Phones = slices.Delete(slices.Clone(next.Phones), i, i+1)
	return s.writePush(next)
}

// pushIndex must be called with s.mu held.
func (s *Store) pushIndex(device string) int {
	return slices.IndexFunc(s.notify.Phones, func(p pushPhone) bool { return p.Device == device })
}

// openPush reads push.json. A file that cannot be understood counts as none:
// settlePush then writes over it or removes it. Unlike devices.json it is not set
// aside, because the copy would outlast the switch.
func (s *Store) openPush() error {
	data, err := os.ReadFile(filepath.Join(s.dir, pushName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	version, verr := readVersion(data)
	if verr == nil && version > pushVersion {
		return fmt.Errorf("%s: %w", pushName, ErrNewer)
	}
	var f pushFile
	if verr == nil && model.DecodeStrict(bytes.NewReader(data), &f) == nil && f.Version == pushVersion {
		if key, err := push.NewKey(f.Key, brand.PushSubject); err == nil {
			s.notify, s.notifyKey = f, key
			return nil
		}
	}
	slog.Warn("store: file is unusable, the phones have to sign up again", "file", pushName)
	return nil
}

// settlePush makes push.json agree with the switch and with the paired phones. It
// is called by Open, after the other files are read.
func (s *Store) settlePush() error {
	if err := s.switchPush(decodeConfig(s.config).Settings.Push.On); err != nil {
		return err
	}
	s.dropRemovedPush()
	return nil
}

// switchPush makes push.json, with a new key, when the switch is on and there is
// none, and removes it when the switch is off. s.mu is held, or the Store is not
// yet shared.
func (s *Store) switchPush(on bool) error {
	switch {
	case !on:
		return s.writePush(pushFile{})
	case s.notifyKey != nil:
		return nil
	}
	key, err := push.NewPrivate()
	if err != nil {
		return err
	}
	return s.writePush(pushFile{Key: key})
}

// dropRemovedPush removes the registrations of phones that are no longer paired.
// It does not fail, so that removing a phone never does: in memory they are gone
// at once, and a file that could not be written is put right at its next write or
// at the next start. s.mu is held, or the Store is not yet shared.
func (s *Store) dropRemovedPush() {
	next := s.notify
	next.Phones = slices.DeleteFunc(slices.Clone(next.Phones), func(p pushPhone) bool {
		return s.deviceIndex(p.Device) < 0
	})
	if len(next.Phones) == len(s.notify.Phones) {
		return
	}
	if err := s.writePush(next); err != nil {
		s.notify = next
		slog.Warn("store: could not write "+pushName, "err", err)
	}
}

// writePush writes next, or removes the file if next has no key, and then makes it
// current. s.mu is held, or the Store is not yet shared.
func (s *Store) writePush(next pushFile) error {
	if len(next.Key) == 0 {
		switch err := os.Remove(filepath.Join(s.dir, pushName)); {
		case err == nil:
			syncDir(s.dir)
		case !errors.Is(err, fs.ErrNotExist):
			return err
		}
		s.notify, s.notifyKey = pushFile{}, nil
		return nil
	}
	key := s.notifyKey
	if key == nil || !bytes.Equal(next.Key, s.notify.Key) {
		var err error
		if key, err = push.NewKey(next.Key, brand.PushSubject); err != nil {
			return err
		}
	}
	next.Version = pushVersion
	if err := writeJSON(s.dir, pushName, next, false); err != nil {
		return err
	}
	s.notify, s.notifyKey = next, key
	return nil
}
