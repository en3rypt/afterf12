package hookfile

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// resolve follows a symlink to its target, which need not exist.
func resolve(path string) (string, error) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real, nil
	}
	for range 40 {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return path, nil
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	return "", errors.New("Too many symbolic links")
}

// writeSettings replaces the file with after, if it still holds before. The old
// file is backed up first and the new one is renamed into place.
func writeSettings(path string, before, after []byte) (backup string, err error) {
	target, err := resolve(path)
	if err != nil {
		return "", err
	}
	current, err := os.ReadFile(target)
	existed := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if !bytes.Equal(current, before) {
		return "", ErrChanged
	}
	mode := fs.FileMode(0o600)
	if existed {
		info, err := os.Stat(target)
		if err != nil {
			return "", err
		}
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if existed {
		if backup, err = writeBackup(target, current, mode); err != nil {
			return "", err
		}
	}
	temp, err := os.CreateTemp(dir, ".deck-tmp-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name()) // fails harmlessly after the rename
	if err := fill(temp, after, mode); err != nil {
		return "", err
	}
	if err := os.Rename(temp.Name(), target); err != nil {
		return "", err
	}
	return backup, nil
}

// writeBackup copies data next to target. An earlier backup made in the same
// second is never overwritten; the name gets a number instead.
func writeBackup(target string, data []byte, mode fs.FileMode) (string, error) {
	base := target + ".deck-backup-" + time.Now().Format("20060102-150405")
	name := base
	for n := 2; ; n++ {
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, fs.ErrExist) {
			name = base + "-" + strconv.Itoa(n)
			continue
		}
		if err != nil {
			return "", err
		}
		if err := fill(f, data, mode); err != nil {
			os.Remove(name)
			return "", err
		}
		return name, nil
	}
}

// fill writes data to f with exactly mode, syncs and closes it.
func fill(f *os.File, data []byte, mode fs.FileMode) error {
	err := f.Chmod(mode)
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}
