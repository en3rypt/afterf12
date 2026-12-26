package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"deck/internal/model"
	"deck/internal/store"
)

// openData is the start of the program up to the configuration: it opens the data
// folder and returns the configuration and its file.
func openData(t *testing.T, opts options, data string) (model.Config, string) {
	t.Helper()
	a := &app{opts: opts, log: slog.New(slog.DiscardHandler), ctx: t.Context()}
	if _, err := a.open(data); err != nil {
		t.Fatal(err)
	}
	config, _ := a.store.Config()
	if err := a.store.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(filepath.Join(data, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return config, string(file)
}

// hasSessions reports whether a profile of c has the page of the sessions.
func hasSessions(c model.Config) bool {
	return slices.ContainsFunc(c.Profiles, func(p model.Profile) bool {
		return slices.ContainsFunc(p.Pages, func(page model.Page) bool {
			return page.ID == "sessions" && page.Name == "Sessions" && page.Kind == model.PageSessions
		})
	})
}

// devFlags parses the flags of a developer run.
func devFlags(t *testing.T, extra ...string) options {
	t.Helper()
	o, err := parseFlags(append([]string{"-dev", "-fake", "-lan=off"}, extra...), &syncBuffer{})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// The default configuration has the page of the sessions if Claude's program or
// the Codex folder is found. A configuration that is there stays as it is.
func TestDefaultSessionsPage(t *testing.T) {
	claudeBin, codexHome := stubClaude(t), t.TempDir()
	for _, c := range []struct {
		name  string
		flags []string
		want  bool
	}{
		{"Claude only", []string{"-claude", claudeBin}, true},
		{"Codex only", []string{"-codex-home", codexHome}, true},
		{"both", []string{"-claude", claudeBin, "-codex-home", codexHome}, true},
		{"neither", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The user's own folder and $CODEX_HOME are there: developer mode takes
			// neither.
			home := ownHome(t)
			if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CODEX_HOME", t.TempDir())
			opts := devFlags(t, c.flags...)

			if config, _ := openData(t, opts, t.TempDir()); hasSessions(config) != c.want {
				t.Errorf("fresh: page of the sessions %v, want %v", !c.want, c.want)
			}

			// One that is there, with the page where a fresh one would have none and
			// the other way round.
			data := t.TempDir()
			s, err := store.Open(data)
			if err != nil {
				t.Fatal(err)
			}
			_, rev := s.Config()
			if _, err := s.SaveConfig(store.DefaultConfig(nil, !c.want), rev); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(filepath.Join(data, "config.json"))
			if err != nil {
				t.Fatal(err)
			}
			config, after := openData(t, opts, data)
			if hasSessions(config) == c.want || after != string(before) {
				t.Error("the configuration changed")
			}
		})
	}
}

// What -codex-home names counts only if it is a folder outside the user's own.
func TestDefaultNoCodexFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		dir  func(home string) string
	}{
		{"missing", func(string) string { return filepath.Join(t.TempDir(), "none") }},
		{"a file", func(string) string { return file }},
		{"the user's own", func(home string) string { return filepath.Join(home, ".codex") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := ownHome(t)
			if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
				t.Fatal(err)
			}
			config, _ := openData(t, devFlags(t, "-codex-home", c.dir(home)), t.TempDir())
			if hasSessions(config) {
				t.Error("there is a page of the sessions")
			}
		})
	}
}

// Outside developer mode the Codex folder is that of $CODEX_HOME, or the user's
// own.
func TestDefaultUsersCodexFolder(t *testing.T) {
	for _, c := range []struct {
		name       string
		own, named bool
		want       bool
	}{
		{"the user's own", true, false, true},
		{"$CODEX_HOME", false, true, true},
		{"none", false, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := ownHome(t) // a made-up one
			t.Setenv("CODEX_HOME", "")
			if c.own {
				if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if c.named {
				t.Setenv("CODEX_HOME", t.TempDir())
			}
			if config, _ := openData(t, options{fake: true}, t.TempDir()); hasSessions(config) != c.want {
				t.Errorf("page of the sessions %v, want %v", !c.want, c.want)
			}
		})
	}
}
