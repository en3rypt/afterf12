package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The home folder here does not exist: only the texts of paths are used.
func TestDevRefusesUserSettings(t *testing.T) {
	const home = "/Users/nobody-at-all"

	_, err := settingsPaths(home, true, "")(scopeUser, "")
	if !errors.Is(err, errDevSettings) || err.Error() != "Not available in developer mode" {
		t.Errorf("user scope: %v", err)
	}
	for _, override := range []string{
		home + "/.claude/settings.json",
		home + "/.claude/sub/other.json",
		home + "/.Claude/settings.json",
		home + "/work/../.claude/settings.json",
	} {
		for _, scope := range []string{scopeUser, scopeProject} {
			if got, err := settingsPaths(home, true, override)(scope, ""); !errors.Is(err, errDevSettings) {
				t.Errorf("%s scope with %s: %q, %v", scope, override, got, err)
			}
		}
	}

	got, err := settingsPaths(home, false, "")(scopeUser, "")
	if err != nil || got != home+"/.claude/settings.json" {
		t.Errorf("outside developer mode: %q, %v", got, err)
	}
}

func TestSettingsPaths(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "work", "web")
	file := filepath.Join(home, "work", "file")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	path := settingsPaths(home, true, "")
	want := filepath.Join(project, ".claude", "settings.local.json")
	for _, dir := range []string{project, project + "/", "~/work/web"} {
		if got, err := path(scopeProject, dir); err != nil || got != want {
			t.Errorf("%q: %q, %v", dir, got, err)
		}
	}
	for dir, wantErr := range map[string]error{
		filepath.Join(home, "gone"): fs.ErrNotExist,
		file:                        errNoFolder,
		"work/web":                  errFullPath,
		"":                          errFullPath,
	} {
		if _, err := path(scopeProject, dir); !errors.Is(err, wantErr) {
			t.Errorf("%q: %v, want %v", dir, err, wantErr)
		}
	}
	if _, err := path("system", ""); !errors.Is(err, errScope) {
		t.Errorf("unknown scope: %v", err)
	}

	// The flag replaces the file of both scopes.
	override := filepath.Join(home, "try.json")
	for _, scope := range []string{scopeUser, scopeProject} {
		if got, err := settingsPaths(home, true, override)(scope, ""); err != nil || got != override {
			t.Errorf("%s scope: %q, %v", scope, got, err)
		}
	}
}

func TestSettingsPathInsideClaude(t *testing.T) {
	home := t.TempDir()
	mkdir := func(parts ...string) string {
		dir := filepath.Join(append([]string{home}, parts...)...)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	link := func(target string, parts ...string) string {
		path := filepath.Join(append([]string{home}, parts...)...)
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		return path
	}
	claudeDir := mkdir(".claude")
	existing := filepath.Join(claudeDir, "settings.json")
	if err := os.WriteFile(existing, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	mkdir("work")
	throughDir := mkdir("work", "through")
	link(claudeDir, "work", "through", ".claude")
	throughFile := mkdir("work", "file", ".claude")
	link(existing, "work", "file", ".claude", "settings.local.json")
	dangling := mkdir("work", "dangling", ".claude")
	link("../../../.claude/not-yet.json", "work", "dangling", ".claude", "settings.local.json")

	refused := func(name string, path func(string, string) (string, error), scope, dir string) {
		t.Helper()
		if got, err := path(scope, dir); !errors.Is(err, errDevSettings) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	dev := settingsPaths(home, true, "")
	refused("the home folder as a project", dev, scopeProject, home)
	refused("a link to the home folder", dev, scopeProject, link(home, "work", "home"))
	refused("a linked .claude folder", dev, scopeProject, throughDir)
	refused("a linked settings file", dev, scopeProject, filepath.Dir(throughFile))
	refused("a link to a file that is not there", dev, scopeProject, filepath.Dir(dangling))
	for name, override := range map[string]string{
		"a link as the flag":      link(existing, "work", "flag.json"),
		"a path through a link":   filepath.Join(throughDir, ".claude", "new.json"),
		"a link to the folder":    filepath.Join(link(claudeDir, "work", "folder"), "new.json"),
		"back out and in again":   filepath.Join(home, "work") + "/home/.claude/x.json",
		"another case of letters": filepath.Join(home, ".CLAUDE", "x.json"),
	} {
		refused(name, settingsPaths(home, true, override), scopeUser, "")
	}

	// A folder whose name only starts the same is another folder.
	other := filepath.Join(mkdir(".claude-other"), "settings.json")
	if got, err := settingsPaths(home, true, other)(scopeUser, ""); err != nil || got != other {
		t.Errorf("a sibling folder: %q, %v", got, err)
	}
	// Outside developer mode the user may choose any folder.
	if _, err := settingsPaths(home, false, "")(scopeProject, home); err != nil {
		t.Errorf("outside developer mode: %v", err)
	}

	// .claude may itself be a link, and its target is then just as private.
	linked := t.TempDir()
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(linked, ".claude")); err != nil {
		t.Fatal(err)
	}
	refused("the target of a linked .claude",
		settingsPaths(linked, true, filepath.Join(target, "settings.json")), scopeUser, "")
}

// The roster is read only while a phone is connected: on connect, a second after
// a burst of hook events and at the interval the last poll returned.
func TestPollTiming(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		phones, start := 0, time.Now()
		var polls []time.Duration
		p := newPoller(
			func() int { return phones },
			func(context.Context) time.Duration {
				polls = append(polls, time.Since(start))
				return pollWithHooks
			})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); p.run(ctx) }()
		sleepUntil := func(at time.Duration) {
			time.Sleep(at - time.Since(start))
			synctest.Wait()
		}

		p.hookEvent()
		p.refresh()
		sleepUntil(time.Minute) // nothing without a phone

		phones = 1
		p.refresh() // connect, at 60 s
		synctest.Wait()
		sleepUntil(73 * time.Second) // the interval, at 70 s
		p.hookEvent()
		sleepUntil(73*time.Second + 500*time.Millisecond)
		p.hookEvent()                // the burst goes on
		sleepUntil(80 * time.Second) // one poll, at 74.5 s
		sleepUntil(85 * time.Second) // the interval from that poll, at 84.5 s

		phones = 0
		p.refresh()
		synctest.Wait()
		p.hookEvent()
		sleepUntil(2 * time.Minute)

		cancel()
		<-done
		want := []time.Duration{60 * time.Second, 70 * time.Second, 74500 * time.Millisecond, 84500 * time.Millisecond}
		if len(polls) != len(want) {
			t.Fatalf("polls at %v, want %v", polls, want)
		}
		for i := range want {
			if polls[i] != want[i] {
				t.Errorf("polls at %v, want %v", polls, want)
				break
			}
		}
	})
}
