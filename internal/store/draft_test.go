package store

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"deck/internal/model"
)

// Version 11 had no unfinished keys. It becomes the current version and nothing
// else changes; the number makes an older program refuse the file.
func TestConfigVersion11(t *testing.T) {
	old := full(t)
	content := withVersion(t, old, 11)

	data, err := migrate([]byte(content), 11)
	if err != nil {
		t.Fatal(err)
	}
	want := generic(t, []byte(content)).(map[string]any)
	got := generic(t, data).(map[string]any)
	if fmt.Sprint(got["version"]) != fmt.Sprint(model.ConfigVersion) {
		t.Fatalf("became version %v", got["version"])
	}
	delete(want, "version")
	delete(got, "version")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the step changed more than the version:\n%s", data)
	}

	dir := t.TempDir()
	write(t, dir, configName, content)
	s := open(t, dir)
	c, _ := s.Config()
	if s.Fresh() || c.Version != model.ConfigVersion || !reflect.DeepEqual(c, old) || len(brokenFiles(t, dir, configName)) != 0 {
		t.Fatalf("version %d: something else changed, or the file was taken as broken", c.Version)
	}
	if read(t, dir, configName) != content {
		t.Fatal("Open rewrote config.json")
	}
	save(t, s, c)
	// A program of version 11 refuses what is newer than it knows, by this number.
	version, err := readVersion([]byte(read(t, dir, configName)))
	if err != nil || version <= 11 || read(t, dir, configName+bakSuffix) != content {
		t.Fatalf("saved as %v, %v", version, err)
	}
}

// needing are the kinds of key that need something, each without it, with the
// field that is then asked for.
var needing = []struct {
	action model.Action
	field  string
}{
	{model.Action{Type: model.ActApp}, "app"},
	{model.Action{Type: model.ActURL}, "url"},
	{model.Action{Type: model.ActMacro}, "macro"},
	{model.Action{Type: model.ActSystem}, "op"},
	{model.Action{Type: model.ActClipboard}, "text"},
	{model.Action{Type: model.ActShortcut}, "name"},
	{model.Action{Type: model.ActPage}, "page"},
	{model.Action{Type: model.ActProfile}, "profile"},
	{model.Action{Type: model.ActClaudeNew, Mode: model.ModeTerminal}, "project"},
	{model.Action{Type: model.ActClaudeNew, Project: "web"}, "mode"},
	{model.Action{Type: model.ActClaudeNew, Project: "web", Mode: model.ModeBackground}, "prompt"},
	{model.Action{Type: model.ActClaudePrompt}, "prompt"},
	{model.Action{Type: model.ActWidgetUsage}, "agent"},
	{model.Action{Type: model.ActWidgetScript, Every: 60}, "script"},
	{model.Action{Type: model.ActInputKeys}, "keys"},
	{model.Action{Type: model.ActInputText, App: model.AnyApp}, "text"},
	{model.Action{Type: model.ActInputText, Text: "hello"}, "app"},
}

// oneKey is full.json with the key at kStart turned into k.
func oneKey(t *testing.T, a model.Action, draft bool) model.Config {
	c := full(t)
	k := key(&c, kStart)
	k.Action, k.Draft, k.Hold, k.Icon = a, draft, false, model.Icon{Type: model.IconAuto}
	return c
}

// A key that lacks what it needs is taken only as a draft, and a key that lacks
// nothing only as none.
func TestRule137(t *testing.T) {
	refused := func(name string, c model.Config, path, message string) {
		t.Helper()
		dir := t.TempDir()
		s := open(t, dir)
		_, rev := s.Config()
		_, err := s.SaveConfig(c, rev)
		var verr *ValidationError
		if !errors.As(err, &verr) || verr.Path != path || message != "" && verr.Message != message {
			t.Errorf("%s: %v, want %s: %s", name, err, path, message)
		}
		if exists(dir, configName) {
			t.Errorf("%s: the configuration was written", name)
		}
	}

	for _, n := range needing {
		name := n.action.Type + " without " + n.field
		refused(name, oneKey(t, n.action, false), actPath(kStart, n.field), "")

		c := oneKey(t, n.action, true)
		dir := t.TempDir()
		s := open(t, dir)
		_, rev := s.Config()
		if _, err := s.SaveConfig(c, rev); err != nil {
			t.Errorf("%s, as a draft: %v", name, err)
			continue
		}
		got, _ := open(t, dir).Config()
		if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("%s: the draft is read back differently", name)
		}
	}

	// A finished key can't be hidden as a draft, whatever it takes.
	whole := full(t)
	for i := range whole.Profiles[0].Pages[macrosPage].Keys {
		c := full(t)
		key(&c, i).Draft = true
		refused("finished "+key(&c, i).ID, c, keyPath(i, "draft"), "Not used here")
	}
	for _, typ := range []string{model.ActClaudeApprovals, model.ActWidgetSessions, model.ActWidgetClock, model.ActWidgetGit} {
		refused(typ, oneKey(t, model.Action{Type: typ}, true), keyPath(kStart, "draft"), "Not used here")
	}

	// What is wrong is refused in a draft too.
	refused("a wrong address", oneKey(t, model.Action{Type: model.ActURL, URL: "file:///etc/hosts"}, true),
		actPath(kStart, "url"), "This kind of address isn't allowed")
	refused("a field too many", oneKey(t, model.Action{Type: model.ActApp, URL: "http://x/"}, true),
		actPath(kStart, "url"), "Not used here")
	refused("a gone macro", oneKey(t, model.Action{Type: model.ActMacro, Macro: "m_no"}, true),
		actPath(kStart, "macro"), "No longer exists")
}
