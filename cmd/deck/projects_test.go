package main

// The project of a session, spec 58.2. Every folder is made here.

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	agents "deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/codex"
	"deck/internal/model"
	"deck/internal/platform/fake"
	"deck/internal/store"
)

func TestProjectOf(t *testing.T) {
	root := resolved(t)
	home := filepath.Join(root, "home")
	in := func(path string) string { return filepath.Join(root, filepath.FromSlash(path)) }
	for _, dir := range []string{"web/server/api", "web-old", "real/sub", "home/code/app", "other"} {
		if err := os.MkdirAll(in(dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	symlink(t, in("real"), in("link"))
	projects := []model.Project{
		{Name: "Web", Path: in("web") + "/"},
		{Name: "Server", Path: in("web/server")},
		{Name: "Linked", Path: in("link")},
		{Name: "Home", Path: "~/code"},
		{Name: "Gone", Path: in("gone")},
	}
	dirs := projectDirs(projects, home)
	want := []projectDir{
		{"Web", in("web")},
		{"Server", in("web/server")},
		{"Linked", in("link")}, {"Linked", in("real")},
		{"Home", in("home/code")},
		{"Gone", in("gone")},
	}
	if !slices.Equal(dirs, want) {
		t.Fatalf("projectDirs = %q, want %q", dirs, want)
	}
	reversed := slices.Clone(dirs)
	slices.Reverse(reversed)

	for _, tt := range []struct{ what, cwd, want string }{
		{"the folder itself", in("web"), "Web"},
		{"a folder inside", in("web/client/src"), "Web"},
		{"a neighbour with the same beginning", in("web-old"), ""},
		{"inside that neighbour", in("web-old/src"), ""},
		{"the inner of two projects", in("web/server"), "Server"},
		{"inside the inner", in("web/server/api"), "Server"},
		{"a neighbour of the inner", in("web/server-old"), "Web"},
		{"the typed link", in("link/sub"), "Linked"},
		{"where the link leads", in("real/sub"), "Linked"},
		{"below the home folder", in("home/code/app"), "Home"},
		{"the home folder", home, ""},
		{"other letter case", strings.ToUpper(in("web/Client")), "Web"},
		{"a folder that does not exist", in("gone/x"), "Gone"},
		{"no project", in("other"), ""},
		{"above the projects", root, ""},
		{"no folder", "", ""},
	} {
		for _, list := range [][]projectDir{dirs, reversed} {
			if got := projectOf(tt.cwd, list); got != tt.want {
				t.Errorf("%s: projectOf(%q) = %q, want %q", tt.what, tt.cwd, got, tt.want)
			}
		}
	}
	if got := projectOf(in("web"), nil); got != "" {
		t.Errorf("without projects: %q", got)
	}
	// Without a home folder "~/" names nothing.
	if got := projectDirs([]model.Project{{Name: "Home", Path: "~/code"}}, ""); len(got) != 0 {
		t.Errorf("without a home folder: %q", got)
	}
}

// A changed project reaches the stream without another event of any session
// (spec 58.2). Nothing here polls, so only the saved configuration can send it.
func TestProjectChanged(t *testing.T) {
	data, cache, home := t.TempDir(), t.TempDir(), resolved(t)
	cwd := filepath.Join(home, "web", "src")
	synctest.Test(t, func(t *testing.T) {
		log := slog.New(slog.DiscardHandler)
		a := &app{ctx: t.Context(), opts: options{fake: true, dev: true}, log: log, platform: fake.New(), home: home}
		a.settingsPath = settingsPaths("", true, "")
		var err error
		if a.store, err = store.Open(data); err != nil {
			t.Fatal(err)
		}
		defer a.store.Close()
		a.assemble(cache)
		defer a.hub.Close()
		sub, err := a.hub.Subscribe("d_1")
		if err != nil {
			t.Fatal(err)
		}
		defer sub.Close()

		const ofClaude, ofCodex = "sess-work", "codex/a"
		// sent waits for a state in which both sessions are in the project.
		sent := func(what, in string) {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			for {
				name, body, err := sub.Next(ctx)
				if err != nil {
					t.Fatalf("%s: no state with %q: %v", what, in, err)
				}
				if name != model.EvState {
					continue
				}
				var st model.State
				if err := json.Unmarshal(body, &st); err != nil {
					t.Fatal(err)
				}
				c, x := sessionIn(st, ofClaude), sessionIn(st, ofCodex)
				if c.ID != "" && x.ID != "" && c.In == in && x.In == in {
					if x.Project != "Codex" {
						t.Errorf("%s: a Codex session with the project %q", what, x.Project)
					}
					return
				}
			}
		}
		rev := 0
		save := func(projects ...model.Project) {
			rev++
			a.setLayout(model.Config{Projects: projects}, rev)
		}

		save()
		a.table.Apply(agents.Event{Source: claude.Source, SessionID: ofClaude, Name: "UserPromptSubmit", Cwd: cwd})
		a.table.Apply(agents.Event{Source: codex.Source, SessionID: ofCodex, Name: "UserPromptSubmit", Cwd: cwd})
		sent("no project", "")
		save(model.Project{ID: "p_1", Name: "Web", Path: "~/web"})
		sent("a new project", "Web")
		save(model.Project{ID: "p_1", Name: "Shop", Path: "~/web"})
		sent("a new name", "Shop")
		save(model.Project{ID: "p_1", Name: "Shop", Path: "~/other"})
		sent("another folder", "")
		save(model.Project{ID: "p_1", Name: "Shop", Path: cwd})
		sent("the folder of the sessions", "Shop")
		save()
		sent("the project removed", "")
	})
}
