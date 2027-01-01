package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"deck/internal/model"
)

// Version 7 had no script keys. It becomes the current version and nothing else
// changes.
func TestConfigVersion7(t *testing.T) {
	old := full(t)
	content := withVersion(t, old, 7)

	data, err := migrate([]byte(content), 7)
	if err != nil {
		t.Fatal(err)
	}
	want := generic(t, []byte(content)).(map[string]any)
	got := generic(t, data).(map[string]any)
	if fmt.Sprint(got["version"]) != fmt.Sprint(model.ConfigVersion) {
		t.Fatalf("became version %v", got["version"])
	}
	// What later steps add.
	want["settings"].(map[string]any)["push"] = map[string]any{"on": false}
	want["settings"].(map[string]any)["input"] = map[string]any{"on": false}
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
	version, err := readVersion([]byte(read(t, dir, configName)))
	if err != nil || version != model.ConfigVersion || read(t, dir, configName+bakSuffix) != content {
		t.Fatalf("saved as %v, %v", version, err)
	}
}

// scriptKey returns a script key at slot.
func scriptKey(id string, slot int, a model.Action) model.Key {
	k := sized(id, slot, 1, 1)
	a.Type = model.ActWidgetScript
	k.Action = a
	return k
}

// refusedScript checks that c is refused at path and that nothing is written.
func refusedScript(t *testing.T, name string, c model.Config, path, message string) {
	t.Helper()
	dir := t.TempDir()
	s := open(t, dir)
	_, rev := s.Config()
	_, err := s.SaveConfig(c, rev)
	var verr *ValidationError
	if !errors.As(err, &verr) || verr.Path != path || verr.Message != message {
		t.Errorf("%s: %v, want %s: %s", name, err, path, message)
	}
	if exists(dir, configName) {
		t.Errorf("%s: the configuration was written", name)
	}
}

// storedScript checks that c is saved and read back as it is.
func storedScript(t *testing.T, name string, c model.Config) {
	t.Helper()
	dir := t.TempDir()
	save(t, open(t, dir), c)
	got, _ := open(t, dir).Config()
	if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
		t.Errorf("%s: read back as %+v", name, got.Profiles[0].Pages[0].Keys)
	}
}

func TestScriptKeyStored(t *testing.T) {
	// Every interval, with and without a project, in all four sizes and held.
	for i, every := range []int{0, 30, 60, 300, 900, 3600} {
		for w := 1; w <= 2; w++ {
			for h := 1; h <= 2; h++ {
				project := []string{"", "web"}[i%2]
				k := scriptKey("k_s", 2, model.Action{Script: "date", Every: every, Project: project})
				k.W, k.H, k.Hold = w, h, h == 2
				c := onePage(t, k)
				c.Projects = model.List[model.Project]{{ID: "web", Name: "Web", Path: "/tmp/web"}}
				storedScript(t, fmt.Sprintf("every %d, %d×%d", every, w, h), c)
			}
		}
	}
	// The longest command, counted in characters and not in bytes. A command is
	// no address and no macro step: it passes as it is.
	for _, script := range []string{
		strings.Repeat("é", 10000),
		"- ${project.path} ${nope}\n\techo \"<a & b>\"\n",
	} {
		c := onePage(t, scriptKey("k_s", 2, model.Action{Script: script}))
		storedScript(t, script[:4], c)
	}

	// The names in the file, and nothing of a script for a key that is none.
	dir := t.TempDir()
	save(t, open(t, dir), onePage(t,
		scriptKey("k_s", 2, model.Action{Script: "date", Every: 60}), sized("k_c", 3, 1, 1)))
	var file struct {
		Profiles []struct {
			Pages []struct {
				Keys []struct {
					Action map[string]any `json:"action"`
				} `json:"keys"`
			} `json:"pages"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal([]byte(read(t, dir, configName)), &file); err != nil {
		t.Fatal(err)
	}
	keys := file.Profiles[0].Pages[0].Keys
	for i, want := range []map[string]any{
		{"type": "widget.script", "script": "date", "every": 60.0},
		{"type": "widget.clock"},
	} {
		if !reflect.DeepEqual(keys[i].Action, want) {
			t.Errorf("key %d written as %v, want %v", i, keys[i].Action, want)
		}
	}
}

func TestScriptKeyRefused(t *testing.T) {
	const path = "profiles[0].pages[0].keys[0].action."
	for _, c := range []struct {
		name    string
		action  model.Action
		field   string
		message string
	}{
		{"no command", model.Action{}, "script", "Enter a script"},
		{"10,001 characters", model.Action{Script: strings.Repeat("a", 10001)}, "script", "Enter a script"},
		{"every second", model.Action{Script: "date", Every: 1}, "every", "Unknown value"},
		{"every 31 s", model.Action{Script: "date", Every: 31}, "every", "Unknown value"},
		{"every two hours", model.Action{Script: "date", Every: 7200}, "every", "Unknown value"},
		{"every less than nothing", model.Action{Script: "date", Every: -30}, "every", "Unknown value"},
		{"no such project", model.Action{Script: "date", Project: "nope"}, "project", "No longer exists"},
		{"a field of a macro", model.Action{Script: "date", Macro: "m"}, "macro", "Not used here"},
		{"a field of a usage widget", model.Action{Script: "date", Agent: model.SourceClaude}, "agent", "Not used here"},
		{"a field of a clipboard key", model.Action{Script: "date", Text: "x"}, "text", "Not used here"},
	} {
		refusedScript(t, c.name, onePage(t, scriptKey("k_s", 2, c.action)), path+c.field, c.message)
	}

	// No other kind takes a command or an interval.
	for _, typ := range []string{
		model.ActWidgetClock, model.ActWidgetSessions, model.ActWidgetGit, model.ActSliderVolume,
	} {
		for field, action := range map[string]model.Action{
			"script": {Type: typ, Script: "date"},
			"every":  {Type: typ, Every: 60},
		} {
			k := sized("k_s", 2, 1, 2)
			k.Action = action
			refusedScript(t, typ+" with "+field, onePage(t, k), path+field, "Not used here")
		}
	}
}

// At most 16 script keys, counted across profiles and pages.
func TestScriptKeyLimit(t *testing.T) {
	// with returns a configuration with n script keys: ten on the first page, the
	// others on a page of a second profile, after a key that is none.
	with := func(n int) model.Config {
		var first, second model.List[model.Key]
		second = append(second, sized("k_clock", 17, 1, 1))
		for i := range n {
			k := scriptKey(fmt.Sprintf("k_%d", i), pinnedSlots[i%10], model.Action{Script: "date"})
			if i < 10 {
				first = append(first, k)
			} else {
				second = append(second, k)
			}
		}
		c := onePage(t, first...)
		c.Profiles = append(c.Profiles, model.Profile{
			ID: "other", Name: "Other", Apps: model.List[string]{},
			Pages: model.List[model.Page]{{ID: "p", Name: "P", Kind: model.PageKeys, Keys: second}},
		})
		return c
	}
	storedScript(t, "16 keys", with(16))
	const path = "profiles[1].pages[0].keys[7].action.type"
	refusedScript(t, "17 keys", with(17), path, "Too many script keys")
	refusedScript(t, "18 keys, the 17th is named", with(18), path, "Too many script keys")

	// Each check starts to count anew.
	c := with(16)
	for range 2 {
		if err := Validate(c); err != nil {
			t.Fatal(err)
		}
	}
}
