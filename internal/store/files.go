package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	dirMode  = 0o700
	fileMode = 0o600

	bakSuffix    = ".bak"
	brokenSuffix = ".broken-"
	tempInfix    = ".tmp-"
)

// rename moves an unusable file aside. A test puts one that fails in its place.
var rename = os.Rename

// ownFiles are the files this package writes, without their backups.
var ownFiles = []string{configName, devicesName, hookName, controlName, privateName, certificateName, pushName, historyName}

func makeDir(dir string) error {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	return os.Chmod(dir, dirMode)
}

// removeTemps deletes the temporary files that an interrupted write left.
func removeTemps(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		rest, hidden := strings.CutPrefix(e.Name(), ".")
		name, _, temp := strings.Cut(rest, tempInfix)
		if !hidden || !temp || !slices.Contains(ownFiles, strings.TrimSuffix(name, bakSuffix)) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func restrictFiles(dir string) error {
	for _, name := range ownFiles {
		for _, n := range []string{name, name + bakSuffix} {
			err := os.Chmod(filepath.Join(dir, n), fileMode)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// removeKeyBackups deletes the backups of the files that hold keys and tokens.
// Such a backup could bring back a removed phone or an old token.
func removeKeyBackups(dir string) error {
	for _, name := range []string{devicesName, hookName, controlName, certificateName, pushName} {
		err := os.Remove(filepath.Join(dir, name+bakSuffix))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// load reads and parses the file name. ok is false if there is no usable
// content. A file that does not parse is moved aside and, if backup is true, its
// backup is used instead, as it is where there is no file at all. A backup that
// is of no use is moved aside too, before the file. aside is the name given when
// nothing usable was left, else "". A file from a newer version is left alone and
// gives ErrNewer.
func load[T any](dir, name string, backup bool, parse func([]byte) (T, error)) (value T, ok bool, aside string, err error) {
	var none T
	path := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if !backup {
			return none, false, "", nil
		}
		return loadLone(dir, name, parse)
	}
	if err != nil {
		return none, false, "", err
	}
	value, perr := parse(data)
	if perr == nil {
		return value, true, "", nil
	}
	if errors.Is(perr, ErrNewer) {
		return none, false, "", fmt.Errorf("%s: %w", name, ErrNewer)
	}

	// The backup is read before anything is moved, so that a newer backup
	// leaves the folder as it was.
	var previous []byte
	copied := false // there is a backup, which may be empty
	if backup {
		previous, err = os.ReadFile(path + bakSuffix)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return none, false, "", err
		}
		if err == nil {
			v, berr := parse(previous)
			if errors.Is(berr, ErrNewer) {
				return none, false, "", fmt.Errorf("%s: %w", name+bakSuffix, ErrNewer)
			}
			value, ok, copied = v, berr == nil, true
		}
	}

	// The next save but one would write over the backup. It goes first: a start
	// that stops here leaves the file under its name, and the next one finds
	// both.
	if copied && !ok {
		if _, err := setAside(dir, name+bakSuffix); err != nil {
			return none, false, "", err
		}
	}
	broken, err := setAside(dir, name)
	if err != nil {
		return none, false, "", err
	}
	if !ok {
		slog.Warn("store: file and backup are unusable, starting fresh", "file", name, "movedTo", broken, "err", perr)
		return none, false, broken, nil
	}
	slog.Warn("store: file is unusable, using the backup", "file", name, "movedTo", broken, "err", perr)
	if err := writeAtomic(dir, name, previous, backup); err != nil {
		return none, false, "", err
	}
	return value, true, "", nil
}

// loadLone is load where there is no file and perhaps a backup. A usable backup
// is written as the file before anything is saved. One that can't be used is
// moved aside, since a save would write over it.
func loadLone[T any](dir, name string, parse func([]byte) (T, error)) (value T, ok bool, aside string, err error) {
	var none T
	previous, err := os.ReadFile(filepath.Join(dir, name+bakSuffix))
	if errors.Is(err, fs.ErrNotExist) {
		return none, false, "", nil
	}
	if err != nil {
		return none, false, "", err
	}
	value, perr := parse(previous)
	if perr == nil {
		slog.Warn("store: file is missing, using the backup", "file", name)
		if err := writeAtomic(dir, name, previous, true); err != nil {
			return none, false, "", err
		}
		return value, true, "", nil
	}
	if errors.Is(perr, ErrNewer) {
		return none, false, "", fmt.Errorf("%s: %w", name+bakSuffix, ErrNewer)
	}
	aside, err = setAside(dir, name+bakSuffix)
	if err != nil {
		return none, false, "", err
	}
	slog.Warn("store: backup is unusable, starting fresh", "file", name+bakSuffix, "movedTo", aside, "err", perr)
	return none, false, aside, nil
}

// setAside gives the file name another name beside it, which is returned. It
// never takes one that exists: what could not be read may be all there is.
func setAside(dir, name string) (string, error) {
	for at := time.Now().Unix(); ; at++ {
		aside := fmt.Sprintf("%s%s%d", name, brokenSuffix, at)
		_, err := os.Lstat(filepath.Join(dir, aside))
		if err == nil {
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err := rename(filepath.Join(dir, name), filepath.Join(dir, aside)); err != nil {
			return "", err
		}
		return aside, os.Chmod(filepath.Join(dir, aside), fileMode)
	}
}

// writeJSON writes v to the file name as indented JSON.
func writeJSON(dir, name string, v any, keep bool) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(dir, name, append(data, '\n'), keep)
}

// writeAtomic replaces the file name with data and, if keep is true, keeps the
// previous content as name.bak. At every moment the file is either the old or
// the new one.
func writeAtomic(dir, name string, data []byte, keep bool) error {
	path := filepath.Join(dir, name)
	temp, err := writeTemp(dir, name, data)
	if err != nil {
		return err
	}
	defer os.Remove(temp) // does nothing after the rename

	if keep {
		if err := keepBackup(dir, name); err != nil {
			return err
		}
	}
	if err := os.Rename(temp, path); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

// keepBackup copies the file name, if it exists, to name.bak.
func keepBackup(dir, name string) error {
	path := filepath.Join(dir, name)
	old, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	bak, err := writeTemp(dir, name+bakSuffix, old)
	if err != nil {
		return err
	}
	if err := os.Rename(bak, path+bakSuffix); err != nil {
		os.Remove(bak)
		return err
	}
	return nil
}

// writeTemp writes data to a new synced file next to name and returns its path.
func writeTemp(dir, name string, data []byte) (path string, err error) {
	f, err := os.CreateTemp(dir, "."+name+tempInfix+"*")
	if err != nil {
		return "", err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(f.Name())
			path = ""
		}
	}()
	if err := f.Chmod(fileMode); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		return "", err
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	return f.Name(), nil
}

// syncDir makes a rename durable where the system allows it. Its errors are
// ignored: the new file is already in place, so the write has happened.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	defer d.Close()
	_ = d.Sync()
}
