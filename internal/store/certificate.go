package store

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"deck/internal/cert"
	"deck/internal/model"
)

const (
	certificateName    = "certificate.json"
	certificateVersion = 1
)

// errUnusable holds nothing of the certificate, so it can be logged.
var errUnusable = errors.New("store: the certificate can't be used")

// Certificate is the certificate of the own certificate mode. Its fields are
// those of cert.Made, so that each converts to the other.
type Certificate struct {
	Tag       string       `json:"tag"`
	Host      string       `json:"host"`
	Network   netip.Prefix `json:"network"`
	Ends      time.Time    `json:"ends"`
	Authority []byte       `json:"authority"`
	Server    []byte       `json:"server"`
	Key       []byte       `json:"key"`
}

type certificateFile struct {
	Version int `json:"version"`
	Certificate
}

// usable reports whether c can be served with. A certificate that has ended is
// usable here, so it is checked as of its own end and not by the clock.
func (c Certificate) usable() bool {
	return c.Tag != "" && c.Network.Addr().Is4() && c.Network.Bits() == 24 &&
		cert.Made(c).Check(c.Ends) == nil
}

func (c Certificate) clone() Certificate {
	c.Authority, c.Server, c.Key = slices.Clone(c.Authority), slices.Clone(c.Server), slices.Clone(c.Key)
	return c
}

// openCertificate reads certificate.json. The file's existence means the mode is
// on: one that cannot be read or used stays where it is, so that the mode is
// never left by itself.
func (s *Store) openCertificate() error {
	data, err := os.ReadFile(filepath.Join(s.dir, certificateName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	s.certificateOn = true
	if err == nil {
		version, verr := readVersion(data)
		if verr == nil && version > certificateVersion {
			return fmt.Errorf("%s: %w", certificateName, ErrNewer)
		}
		var f certificateFile
		if verr == nil && model.DecodeStrict(bytes.NewReader(data), &f) == nil &&
			f.Version == certificateVersion && f.usable() {
			s.certificate, s.certificateUsable = f.Certificate, true
			return nil
		}
	}
	// No detail, because the file holds a key.
	slog.Warn("store: file is unusable, the mode stays on", "file", certificateName)
	return nil
}

// Certificate returns the certificate in use. on reports whether there is a
// certificate.json, which means the mode is on. usable is false if that file
// cannot be read or used; c is then empty.
func (s *Store) Certificate() (c Certificate, on, usable bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.certificate.clone(), s.certificateOn, s.certificateUsable
}

// SetCertificate writes c, which turns the mode on. Nothing changes if c cannot
// be used or the file cannot be written.
func (s *Store) SetCertificate(c Certificate) error {
	if !c.usable() {
		return errUnusable
	}
	c = c.clone()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setCertificate(c)
}

// SwitchToCertificate writes c as SetCertificate does, and removes the phones
// with it: both are done, or neither. It returns the IDs of the phones that are
// gone, and ErrPhonesLost if only they could not be kept.
func (s *Store) SwitchToCertificate(c Certificate) (gone []string, err error) {
	// Before anything is written.
	if !c.usable() {
		return nil, errUnusable
	}
	c = c.clone()
	return s.withoutPhones(func() error { return s.setCertificate(c) })
}

// setCertificate writes c, which is usable and the store's own. s.mu is held.
func (s *Store) setCertificate(c Certificate) error {
	if err := writeJSON(s.dir, certificateName, certificateFile{certificateVersion, c}, false); err != nil {
		return err
	}
	s.certificate, s.certificateOn, s.certificateUsable = c, true, true
	return nil
}

// DeleteCertificate removes the certificate and its key, which turns the mode
// off. No file to remove is not an error.
func (s *Store) DeleteCertificate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deleteCertificate()
}

// SwitchFromCertificate removes the certificate as DeleteCertificate does, and
// the phones with it, as SwitchToCertificate does.
func (s *Store) SwitchFromCertificate() (gone []string, err error) {
	return s.withoutPhones(s.deleteCertificate)
}

// deleteCertificate is DeleteCertificate with s.mu held.
func (s *Store) deleteCertificate() error {
	err := os.Remove(filepath.Join(s.dir, certificateName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	syncDir(s.dir)
	s.certificate, s.certificateOn, s.certificateUsable = Certificate{}, false, false
	return nil
}
