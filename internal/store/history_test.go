package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/history"
	"deck/internal/model"
)

// sentences are all that the history says, one string for each entry.
func sentences(s *Store) []string {
	var out []string
	for _, e := range s.History().Entries {
		out = append(out, strings.Join(e.What, "; "))
	}
	return out
}

// mark writes a word into every field of c that holds an address, a command, a
// text, a prompt, a reason, a folder or anything else that is no name.
func mark(c *model.Config) {
	const m = "zzmark"
	c.Settings.ExtraHosts = model.List[string]{m + ".example"}
	c.Settings.Claude.ClaudePath = "/" + m
	for i := range c.Projects {
		c.Projects[i].Path = "/" + m
	}
	for i := range c.Prompts {
		c.Prompts[i].Text = m
	}
	for i := range c.Reasons {
		c.Reasons[i].Text = m
	}
	for i := range c.Profiles {
		c.Profiles[i].Apps = model.List[string]{m + ".app"}
		for j := range c.Profiles[i].Pages {
			for k := range c.Profiles[i].Pages[j].Keys {
				key := &c.Profiles[i].Pages[j].Keys[k]
				a := &key.Action
				switch a.Type {
				case model.ActApp:
					a.App = m
				case model.ActURL:
					a.URL = "http://" + m + "/"
				case model.ActClipboard:
					a.Text = m
				case model.ActShortcut:
					a.Name = m
				case model.ActClaudeNew:
					a.Prompt = m
				case model.ActWidgetScript:
					a.Script = m
				}
				if key.Icon.Type == model.IconApp {
					key.Icon.Value = m
				}
			}
		}
	}
	for i := range c.Macros {
		for j := range c.Macros[i].Steps {
			s := &c.Macros[i].Steps[j]
			s.Label = m
			for _, f := range []*string{&s.App, &s.Text, &s.Name, &s.Prompt, &s.Script} {
				if *f != "" {
					*f = m
				}
			}
			for _, f := range []*string{&s.Path, &s.Cwd} {
				if *f != "" {
					*f = "/" + m
				}
			}
			if s.URL != "" {
				s.URL = "http://" + m + "/"
			}
		}
	}
}

// No sentence of the history holds what is in a field that is no name; the file
// is the user's alone, has no backup and goes on request.
func TestRule132(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	c := full(t)
	c.Reasons = model.List[model.Reason]{{ID: "rs_1", Text: "Not now"}}
	save(t, s, c)
	if len(s.History().Entries) != 0 || exists(dir, historyName) {
		t.Fatalf("the first configuration of a folder is noted: %v", sentences(s))
	}

	marked := decodeConfig(mustJSON(t, c))
	mark(&marked)
	save(t, s, marked)
	save(t, s, c)
	// Everything goes, and comes back.
	empty := decodeConfig(mustJSON(t, marked))
	empty.Macros, empty.Prompts, empty.Projects, empty.Reasons = nil, nil, nil, nil
	for i := range empty.Profiles {
		for j := range empty.Profiles[i].Pages {
			empty.Profiles[i].Pages[j].Keys = nil
		}
	}
	save(t, s, empty)
	save(t, s, marked)

	said := sentences(s)
	if len(said) != 4 {
		t.Fatalf("%d entries: %q", len(said), said)
	}
	for _, line := range said {
		if strings.Contains(strings.ToLower(line), "zzmark") || line == "" {
			t.Errorf("a sentence holds what it must not: %q", line)
		}
	}

	info, err := os.Stat(filepath.Join(dir, historyName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("%s has mode %o", historyName, info.Mode().Perm())
	}
	if exists(dir, historyName+bakSuffix) {
		t.Error("the history has a backup")
	}

	// Modes are put right at the start.
	if err := os.Chmod(filepath.Join(dir, historyName), 0o644); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	if info, err := os.Stat(filepath.Join(dir, historyName)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("after the start: %v, %v", info.Mode().Perm(), err)
	}

	if !exists(dir, configName+bakSuffix) || len(s.History().Entries) != 4 {
		t.Fatalf("before forgetting: %d entries", len(s.History().Entries))
	}
	for range 2 { // nothing to forget is not an error
		if err := s.ForgetHistory(); err != nil {
			t.Fatal(err)
		}
	}
	if exists(dir, historyName) || exists(dir, configName+bakSuffix) || len(s.History().Entries) != 0 {
		t.Error("something of the earlier configurations is left")
	}
	if _, rev := s.Config(); true {
		if _, err := s.GoBack(rev); !errors.Is(err, ErrNoPrevious) {
			t.Errorf("go back after forgetting: %v", err)
		}
	}

	// A history that can't be written doesn't fail the save.
	if err := os.Mkdir(filepath.Join(dir, historyName), 0o700); err != nil {
		t.Fatal(err)
	}
	said = nil
	log := captureLog(t)
	save(t, s, c)
	if !strings.Contains(log.String(), historyName) || strings.Contains(log.String(), "zzmark") {
		t.Errorf("the log: %q", log.String())
	}
	if got, _ := s.Config(); !reflect.DeepEqual(got, c) || len(s.History().Entries) != 1 {
		t.Errorf("the save: %d entries", len(s.History().Entries))
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestGoBack(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return at }
	if _, err := s.GoBack(1); !errors.Is(err, ErrNoPrevious) {
		t.Fatalf("a fresh folder: %v", err)
	}

	first := full(t)
	save(t, s, first)
	second := full(t)
	key(&second, kURL).Label = "Docs"
	save(t, s, second)
	// Only the ports change: going back must keep them.
	third := decodeConfig(mustJSON(t, second))
	third.Settings.Port, third.Settings.AdminPort = 5000, 5001
	key(&third, kClip).Label = "Mail me"
	at = at.Add(time.Hour)
	save(t, s, third)

	_, rev := s.Config()
	if _, err := s.GoBack(rev - 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("a stale revision: %v", err)
	}
	var seen []int
	s.OnConfig(func(_ model.Config, rev int) { seen = append(seen, rev) })
	next, err := s.GoBack(rev)
	if err != nil || next != rev+1 || !slices.Equal(seen, []int{next}) {
		t.Fatalf("GoBack = %d, %v; told %v", next, err, seen)
	}
	want := decodeConfig(mustJSON(t, second))
	want.Settings.Port, want.Settings.AdminPort = 5000, 5001
	got, _ := s.Config()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("not as before the last change")
	}
	if said := sentences(s); len(said) != 3 || said[0] != "Went back one change" {
		t.Errorf("sentences: %q", said)
	}

	// Again takes it back, also after a restart.
	s = open(t, dir)
	s.now = func() time.Time { return at }
	_, rev = s.Config()
	if _, err := s.GoBack(rev); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Config(); !reflect.DeepEqual(got, third) {
		t.Error("going back twice is not where it started")
	}

	// A change with a name of its own.
	_, rev = s.Config()
	restored := decodeConfig(mustJSON(t, first))
	if _, err := s.SaveConfigAs(restored, rev, "Restored a backup"); err != nil {
		t.Fatal(err)
	}
	if said := sentences(s); said[0] != "Restored a backup" {
		t.Errorf("sentences: %q", said)
	}
}

func TestCanGoBack(t *testing.T) {
	s := open(t, t.TempDir())
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return at }
	can := func(want bool, when string) {
		t.Helper()
		if s.CanGoBack() != want {
			t.Errorf("%s: CanGoBack() = %v", when, !want)
		}
	}
	can(false, "a fresh folder")
	c := full(t)
	save(t, s, c)
	can(false, "the first configuration")
	key(&c, kURL).Label = "Docs"
	save(t, s, c)
	can(true, "after a change")
	at = at.Add(31 * 24 * time.Hour)
	can(false, "after 31 days")
	key(&c, kURL).Label = "Docs again"
	save(t, s, c)
	can(true, "after another change")
	if err := s.ForgetHistory(); err != nil {
		t.Fatal(err)
	}
	can(false, "after forgetting")
}

func TestPageBefore(t *testing.T) {
	s := open(t, t.TempDir())
	first := full(t)
	save(t, s, first)
	second := full(t)
	key(&second, kURL).Label = "Docs"
	second.Profiles[0].Pages = append(second.Profiles[0].Pages,
		model.Page{ID: "pg_new", Name: "New", Kind: model.PageKeys, Keys: model.List[model.Key]{}})
	save(t, s, second)

	log := s.History()
	if log.Previous != nil || len(log.Entries) != 1 {
		t.Fatalf("History(): %d entries, previous %v", len(log.Entries), log.Previous != nil)
	}
	entry := log.Entries[0]
	page := first.Profiles[0].Pages[macrosPage]
	got, ok := s.PageBefore(entry.ID, page.ID)
	if !ok || !reflect.DeepEqual(got, page) {
		t.Errorf("PageBefore = %v, %+v", ok, got)
	}
	if _, ok := s.PageBefore(entry.ID, "pg_new"); ok {
		t.Error("a page that was made has one before it")
	}
	if _, ok := s.PageBefore("h_none", page.ID); ok {
		t.Error("an entry that there is not")
	}
	if _, ok := s.PageBefore(entry.ID, "none"); ok {
		t.Error("a page that there is not")
	}

	// What is handed out is a copy.
	got.Keys[0].Label = "changed"
	log.Entries[0].What[0] = "changed"
	for i := range log.Entries[0].Pages {
		if was := log.Entries[0].Pages[i].Was; was != nil {
			was.Name = "changed"
		}
	}
	again, _ := s.PageBefore(entry.ID, page.ID)
	if !reflect.DeepEqual(again, page) || sentences(s)[0] == "changed" {
		t.Error("the history can be changed from outside")
	}
}

func TestHistoryAtOpen(t *testing.T) {
	// folder has a history of one entry.
	folder := func(t *testing.T) string {
		dir := t.TempDir()
		s := open(t, dir)
		save(t, s, full(t))
		c := full(t)
		key(&c, kURL).Label = "Docs"
		save(t, s, c)
		return dir
	}
	t.Run("kept", func(t *testing.T) {
		if n := len(open(t, folder(t)).History().Entries); n != 1 {
			t.Errorf("%d entries", n)
		}
	})
	t.Run("too old", func(t *testing.T) {
		s := open(t, folder(t))
		s.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
		if n := len(s.History().Entries); n != 0 {
			t.Errorf("%d entries after 31 days", n)
		}
		if _, rev := s.Config(); true {
			if _, err := s.GoBack(rev); !errors.Is(err, ErrNoPrevious) {
				t.Errorf("go back after 31 days: %v", err)
			}
		}
	})
	for _, c := range []struct {
		name   string
		change func(string) string
		warns  bool
	}{
		{"not JSON", func(string) string { return "{" }, true},
		{"an unknown field", func(s string) string { return strings.Replace(s, `{`, `{"new":1,`, 1) }, true},
		{"a newer version", func(s string) string { return strings.Replace(s, `"version":1,`, `"version":2,"new":1,`, 1) }, false},
		{"another version of the settings", func(s string) string {
			at := func(version int) string { return fmt.Sprintf(`"config":%d,`, version) }
			return strings.Replace(s, at(model.ConfigVersion), at(model.ConfigVersion-1), 1)
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := folder(t)
			old := read(t, dir, historyName)
			content := c.change(old)
			if content == old {
				t.Fatalf("nothing was changed: %.100s", old)
			}
			write(t, dir, historyName, content)
			log := captureLog(t)
			s := open(t, dir)
			if got := s.History(); len(got.Entries) != 0 {
				t.Fatalf("%d entries", len(got.Entries))
			}
			if strings.Contains(log.String(), historyName) != c.warns {
				t.Errorf("the log: %q", log.String())
			}
			if read(t, dir, historyName) != content {
				t.Error("Open rewrote the file")
			}
			again := full(t)
			save(t, s, again)
			var l history.Log
			if err := json.Unmarshal([]byte(read(t, dir, historyName)), &l); err != nil || len(l.Entries) != 1 ||
				l.Version != 1 || l.Config != model.ConfigVersion {
				t.Errorf("after the next change: %v, %+v", err, l)
			}
			m, err := filepath.Glob(filepath.Join(dir, historyName+".*"))
			if err != nil && !errors.Is(err, fs.ErrNotExist) || len(m) != 0 {
				t.Errorf("beside the history there is %v", m)
			}
		})
	}
}

// captureLog returns what is logged from now to the end of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	log := &bytes.Buffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return log
}
