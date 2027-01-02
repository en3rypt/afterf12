package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// contentsOf is every file of dir with its content, but for the folder of logs.
func contentsOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() {
			files[e.Name()] = read(t, dir, e.Name())
		}
	}
	return files
}

// kept returns the one file that was kept of name, and fails unless it holds
// content, byte for byte, and only its owner can read it.
func kept(t *testing.T, dir, name, content string) string {
	t.Helper()
	files := brokenFiles(t, dir, name)
	if len(files) != 1 {
		t.Fatalf("%d files kept of %s: %v", len(files), name, files)
	}
	aside := filepath.Base(files[0])
	if _, err := strconv.ParseInt(strings.TrimPrefix(aside, name+".broken-"), 10, 64); err != nil {
		t.Errorf("%s is kept as %s", name, aside)
	}
	if got := read(t, dir, aside); got != content {
		t.Errorf("%s holds %q, want %q", aside, got, content)
	}
	if info, err := os.Stat(files[0]); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%s: %v, %v", aside, info.Mode(), err)
	}
	return aside
}

// unusable returns, for each way a settings file can be of no use, a file and
// another for its copy.
func unusable(t *testing.T) map[string][2]string {
	t.Helper()
	other := defaults(t)
	other.Settings.KeepAwake = false
	older := func(c model.Config) string { return withVersion(t, c, 14) }
	breaking := func(c model.Config) string {
		return strings.Replace(withVersion(t, c, model.ConfigVersion), `"port":47800`, `"port":1`, 1)
	}
	return map[string][2]string{
		"of version 14": {older(defaults(t)), older(other)},
		"no JSON":       {"{ not JSON\n", "neither is this"},
		"breaks a rule": {breaking(defaults(t)), breaking(other)},
	}
}

// Rule 175: settings that this version can't use are never converted,
// overwritten or deleted. The file, and its copy if that can't be used either,
// are kept beside it under another name, and the program starts with its
// defaults.
func TestRule175(t *testing.T) {
	const name, bak = "config.json", "config.json.bak"
	// saveTwice saves two different configurations, the second of which writes
	// over the copy.
	saveTwice := func(t *testing.T, s *Store) {
		t.Helper()
		c := defaults(t)
		save(t, s, c)
		c.Settings.KeepAwake = !c.Settings.KeepAwake
		save(t, s, c)
	}

	for what, files := range unusable(t) {
		t.Run(what, func(t *testing.T) {
			dir := t.TempDir()
			for n, content := range map[string]string{name: files[0], bak: files[1]} {
				if err := os.WriteFile(filepath.Join(dir, n), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			s := open(t, dir)
			if !s.Fresh() {
				t.Fatal("the folder is not fresh")
			}
			if exists(dir, name) || exists(dir, bak) {
				t.Error("a file that can't be used is still under its name")
			}
			first, second := kept(t, dir, name, files[0]), kept(t, dir, bak, files[1])
			if got := s.TakeKept(); got != first {
				t.Errorf("TakeKept() = %q, want %q", got, first)
			}
			if got := s.TakeKept(); got != "" {
				t.Errorf("the second TakeKept() = %q", got)
			}

			saveTwice(t, s)
			if kept(t, dir, name, files[0]) != first || kept(t, dir, bak, files[1]) != second {
				t.Error("a kept file has another name after two saves")
			}
			// Nor does starting again, which forgets the copy.
			if err := s.ForgetHistory(); err != nil {
				t.Fatal(err)
			}
			kept(t, dir, name, files[0])
			kept(t, dir, bak, files[1])
			// The next start has nothing to say.
			if got := open(t, dir).TakeKept(); got != "" {
				t.Errorf("TakeKept() after the next start = %q", got)
			}
		})

		t.Run(what+", no copy", func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, name, files[0])
			s := open(t, dir)
			first := kept(t, dir, name, files[0])
			if got := s.TakeKept(); !s.Fresh() || got != first {
				t.Errorf("fresh %v, TakeKept() = %q, want %q", s.Fresh(), got, first)
			}
			saveTwice(t, s)
			kept(t, dir, name, files[0])
			if len(brokenFiles(t, dir, bak)) != 0 {
				t.Error("a copy was kept that there never was")
			}
		})

		t.Run(what+", an empty copy", func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, name, files[0])
			write(t, dir, bak, "")
			s := open(t, dir)
			saveTwice(t, s)
			kept(t, dir, name, files[0])
			kept(t, dir, bak, "")
		})

		// A file that already has the name of this second is all there may be of
		// what was kept before.
		t.Run(what+", the name is taken", func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, name, files[0])
			write(t, dir, bak, files[1])
			earlier := map[string]string{}
			for at := time.Now().Unix() - 1; at < time.Now().Unix()+20; at++ {
				for _, n := range []string{name, bak} {
					taken := fmt.Sprintf("%s.broken-%d", n, at)
					earlier[taken] = fmt.Sprintf("kept before: %s %d", n, at)
					write(t, dir, taken, earlier[taken])
				}
			}
			s := open(t, dir)
			aside := s.TakeKept()
			if _, ok := earlier[aside]; ok || aside == "" || read(t, dir, aside) != files[0] {
				t.Fatalf("kept as %q", aside)
			}
			saveTwice(t, s)
			got := contentsOf(t, dir)
			for taken, content := range earlier {
				if got[taken] != content {
					t.Errorf("%s was replaced", taken)
				}
			}
			copies := 0
			for n, content := range got {
				if strings.HasPrefix(n, bak+".broken-") && earlier[n] == "" && content == files[1] {
					copies++
				}
			}
			if copies != 1 {
				t.Errorf("the copy is kept %d times", copies)
			}
		})

		t.Run(what+", a usable copy", func(t *testing.T) {
			dir := t.TempDir()
			good := withVersion(t, defaults(t), model.ConfigVersion)
			write(t, dir, name, files[0])
			write(t, dir, bak, good)
			s := open(t, dir)
			if c, _ := s.Config(); s.Fresh() || !reflect.DeepEqual(c, defaults(t)) {
				t.Errorf("the copy is not used: fresh %v", s.Fresh())
			}
			if got := s.TakeKept(); got != "" {
				t.Errorf("TakeKept() = %q", got)
			}
			kept(t, dir, name, files[0])
			if read(t, dir, name) != good || len(brokenFiles(t, dir, bak)) != 0 {
				t.Error("the copy did not take the place of the file")
			}
		})
	}

	t.Run("a good file", func(t *testing.T) {
		dir := t.TempDir()
		good := withVersion(t, defaults(t), model.ConfigVersion)
		write(t, dir, name, good)
		write(t, dir, bak, "{") // nobody asks for it
		past := time.Now().Add(-time.Hour).Truncate(time.Second)
		if err := os.Chtimes(filepath.Join(dir, name), past, past); err != nil {
			t.Fatal(err)
		}
		s := open(t, dir)
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !info.ModTime().Equal(past) || read(t, dir, name) != good || read(t, dir, bak) != "{" {
			t.Errorf("Open rewrote a file: %v", err)
		}
		if got := s.TakeKept(); s.Fresh() || got != "" || len(brokenFiles(t, dir, name)) != 0 {
			t.Errorf("fresh %v, TakeKept() = %q", s.Fresh(), got)
		}
	})

	// One newer file refuses the folder, whatever the other is: nothing is
	// moved, written or deleted.
	t.Run("newer", func(t *testing.T) {
		older := withVersion(t, defaults(t), 14)
		newer := withVersion(t, defaults(t), model.ConfigVersion+1)
		for what, files := range map[string][2]string{
			"a newer file, an older copy": {newer, older},
			"an older file, a newer copy": {older, newer},
			"no JSON, a newer copy":       {"{", newer},
		} {
			dir := t.TempDir()
			write(t, dir, name, files[0])
			write(t, dir, bak, files[1])
			if _, err := Open(dir); !errors.Is(err, ErrNewer) {
				t.Errorf("%s: Open: %v", what, err)
			}
			if got, want := contentsOf(t, dir), map[string]string{name: files[0], bak: files[1]}; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: the folder holds %d files, not the two as they were", what, len(got))
			}
		}
	})
}

// The copy is set aside before the file, so that a start that stops between the
// two never leaves an unusable copy under the name that a later save writes
// over.
func TestRule175Interrupted(t *testing.T) {
	const name, bak = "config.json", "config.json.bak"
	failed := errors.New("no more")
	for what, files := range unusable(t) {
		for at := 1; at <= 2; at++ {
			t.Run(fmt.Sprintf("%s, rename %d fails", what, at), func(t *testing.T) {
				dir := t.TempDir()
				write(t, dir, name, files[0])
				write(t, dir, bak, files[1])

				calls := 0
				rename = func(from, to string) error {
					if calls++; calls == at {
						return failed
					}
					return os.Rename(from, to)
				}
				t.Cleanup(func() { rename = os.Rename })
				if _, err := Open(dir); !errors.Is(err, failed) {
					t.Fatalf("Open: %v", err)
				}
				rename = os.Rename

				got := contentsOf(t, dir)
				if got[name] != files[0] {
					t.Error("the file left its name before the copy was safe")
				}
				if _, there := got[bak]; there != (at == 1) {
					t.Errorf("the copy is under its name: %v", there)
				}
				found := map[string]bool{}
				for _, content := range got {
					found[content] = true
				}
				if !found[files[0]] || !found[files[1]] {
					t.Errorf("of the two files %v and %v are left", found[files[0]], found[files[1]])
				}

				// The next start finishes it, and two saves take nothing away.
				s := open(t, dir)
				c := defaults(t)
				save(t, s, c)
				c.Settings.KeepAwake = false
				save(t, s, c)
				kept(t, dir, name, files[0])
				kept(t, dir, bak, files[1])
			})
		}
	}
}

// A copy that stands alone, with no settings file beside it, is used if it can
// be. One that can't be is set aside, so that no save writes over it.
func TestRule175LoneCopy(t *testing.T) {
	const name, bak = "config.json", "config.json.bak"
	contents := map[string]string{"empty": ""}
	for what, files := range unusable(t) {
		contents[what] = files[1]
	}
	for what, content := range contents {
		t.Run(what, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, bak, content)
			s := open(t, dir)
			aside := kept(t, dir, bak, content)
			if got := s.TakeKept(); !s.Fresh() || got != aside {
				t.Errorf("fresh %v, TakeKept() = %q, want %q", s.Fresh(), got, aside)
			}
			c := defaults(t)
			save(t, s, c)
			c.Settings.KeepAwake = false
			save(t, s, c)
			if kept(t, dir, bak, content) != aside || len(brokenFiles(t, dir, name)) != 0 {
				t.Error("the copy is not what was kept, or a file was kept that there never was")
			}
		})
	}

	// A copy that can be used is the settings, and nothing is said.
	t.Run("usable", func(t *testing.T) {
		dir := t.TempDir()
		want := onePage(t)
		want.Settings.KeepAwake = false
		good := withVersion(t, want, model.ConfigVersion)
		write(t, dir, bak, good)
		s := open(t, dir)
		if got := s.TakeKept(); s.Fresh() || got != "" {
			t.Fatalf("fresh %v, TakeKept() = %q", s.Fresh(), got)
		}
		c, _ := s.Config()
		if c.Settings.KeepAwake || len(c.Profiles[0].Pages[0].Keys) != 0 || len(c.Profiles) != len(want.Profiles) {
			t.Errorf("the settings are not those of the copy: %+v", c.Settings)
		}
		// The file is written from the copy before any save.
		if !exists(dir, name) || read(t, dir, name) != good || read(t, dir, bak) != good {
			t.Fatal("the file is not the copy, or the copy is gone")
		}
		c.Settings.KeepAwake = true
		save(t, s, c)
		if read(t, dir, bak) != good {
			t.Error("the first save did not keep the first state")
		}
		c.Settings.FollowApp = !c.Settings.FollowApp
		save(t, s, c)
		if len(brokenFiles(t, dir, name))+len(brokenFiles(t, dir, bak)) != 0 {
			t.Error("a file was set aside")
		}
	})

	t.Run("newer", func(t *testing.T) {
		dir := t.TempDir()
		newer := withVersion(t, defaults(t), model.ConfigVersion+1)
		write(t, dir, bak, newer)
		if _, err := Open(dir); !errors.Is(err, ErrNewer) {
			t.Errorf("Open: %v", err)
		}
		if got, want := contentsOf(t, dir), map[string]string{bak: newer}; !reflect.DeepEqual(got, want) {
			t.Errorf("the folder holds %d files, not the copy as it was", len(got))
		}
	})
}

// A page without keys may say null, and may leave the list out.
func TestPageWithoutKeys(t *testing.T) {
	// The first page of this configuration has no key.
	const empty = `,"keys":[]`
	whole := withVersion(t, onePage(t), model.ConfigVersion)
	if !strings.Contains(whole, empty) {
		t.Fatalf("no page without keys in %s", whole)
	}
	for _, keys := range []string{`,"keys":null`, empty, ""} {
		content := strings.Replace(whole, empty, keys, 1)
		dir := t.TempDir()
		write(t, dir, configName, content)
		s := open(t, dir)
		if c, _ := s.Config(); s.Fresh() || len(c.Profiles[0].Pages[0].Keys) != 0 || read(t, dir, configName) != content {
			t.Errorf("%q: fresh %v, %+v", keys, s.Fresh(), c.Profiles)
		}
	}
}
