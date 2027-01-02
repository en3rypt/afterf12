package store

// history.json holds what was changed lately, and the configuration as it was
// before the last change. All of it can be done without: a save never fails
// because of it, and a file that can't be understood counts as empty.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"deck/internal/history"
	"deck/internal/model"
)

const historyName = "history.json"

// ErrNoPrevious says that there is no earlier configuration to go back to.
var ErrNoPrevious = errors.New("there is no earlier configuration")

// openHistory reads history.json. A file of a newer version, or one that holds
// another version of the settings, counts as empty: nothing of it could be put
// back. It is replaced at the next change: it is not worth refusing to start
// for.
func (s *Store) openHistory() {
	data, err := os.ReadFile(filepath.Join(s.dir, historyName))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err == nil {
		version, verr := readVersion(data)
		if verr == nil && version > history.Version {
			return
		}
		var l history.Log
		if verr == nil && model.DecodeStrict(bytes.NewReader(data), &l) == nil && l.Version == history.Version {
			if l.Config == model.ConfigVersion {
				s.history = l
			}
			return
		}
	}
	// No detail, because the file holds the user's configuration.
	slog.Warn("store: file is unusable, starting with an empty history", "file", historyName)
}

// note adds a save to the history and writes it. The save has happened, so a
// failure to write is only logged. s.mu is held.
func (s *Store) note(before, after model.Config, what string) {
	s.history.Note(before, after, what, s.now())
	// Not indented, so that the file is about as large as its limit says, and
	// without a backup.
	data, err := json.Marshal(s.history)
	if err == nil {
		err = writeAtomic(s.dir, historyName, data, false)
	}
	if err != nil {
		slog.Warn("store: could not write "+historyName, "err", err)
	}
}

// History returns a copy of what was changed lately, newest first, without the
// earlier configuration.
func (s *Store) History() history.Log {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history.Trim(s.now())
	l := s.history
	l.Previous = nil
	data, err := json.Marshal(l)
	var out history.Log
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil {
		panic("store: copy the history: " + err.Error())
	}
	return out
}

// CanGoBack reports whether GoBack has a configuration to go back to. A history
// can have entries and none, such as after a change that was undone.
func (s *Store) CanGoBack() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.earlier()
	return ok
}

// PageBefore returns the page with the ID as it was before an entry of the
// history. ok is false if the entry did not change it, or made it.
func (s *Store) PageBefore(entry, page string) (model.Page, bool) {
	for _, e := range s.History().Entries {
		if e.ID != entry {
			continue
		}
		for _, b := range e.Pages {
			if b.Page == page && b.Was != nil {
				return *b.Was, true
			}
		}
	}
	return model.Page{}, false
}

// GoBack saves the configuration as it was before the last change, if rev is the
// current revision, and returns the new revision. The ports stay as they are.
// What was there is then the one before, so going back again takes it back.
func (s *Store) GoBack(rev int) (int, error) {
	c, err := s.previous(rev)
	if err != nil {
		return 0, err
	}
	// A save in between changes the revision, and this one is then refused.
	return s.SaveConfigAs(c, rev, "Went back one change")
}

// previous returns the configuration that GoBack saves.
func (s *Store) previous(rev int) (model.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rev != s.rev {
		return model.Config{}, ErrConflict
	}
	c, ok := s.earlier()
	if !ok {
		return c, ErrNoPrevious
	}
	here := decodeConfig(s.config).Settings
	c.Settings.Port, c.Settings.AdminPort = here.Port, here.AdminPort
	return c, nil
}

// earlier returns the configuration before the newest entry of the history, if
// one is kept. s.mu is held.
func (s *Store) earlier() (model.Config, bool) {
	var c model.Config
	s.history.Trim(s.now())
	ok := s.history.Previous != nil && model.DecodeStrict(bytes.NewReader(s.history.Previous), &c) == nil
	return c, ok
}

// ForgetHistory removes what is kept of earlier configurations: the history and
// the backup of config.json.
func (s *Store) ForgetHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = history.Log{}
	var failed []error
	for _, name := range []string{historyName, configName + bakSuffix} {
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
		}
	}
	syncDir(s.dir)
	return errors.Join(failed...)
}
