package store

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"deck/internal/model"
)

// Version 8 had nothing to switch off. It becomes the current version and nothing
// else changes.
func TestConfigVersion8(t *testing.T) {
	old := full(t)
	content := withVersion(t, old, 8)

	data, err := migrate([]byte(content), 8)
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

// offIn returns the IDs of what a file says is switched off, in its lists of
// keys, macros and prompts, and fails if it says off in any other way.
func offIn(t *testing.T, content string) []string {
	t.Helper()
	var found []string
	note := func(list string, items []map[string]any) {
		for _, item := range items {
			switch value, ok := item["off"]; {
			case !ok:
			case value == true:
				found = append(found, fmt.Sprintf("%s %v", list, item["id"]))
			default:
				t.Errorf("%s %v: off is written as %v", list, item["id"], value)
			}
		}
	}
	doc := generic(t, []byte(content)).(map[string]any)
	for _, profile := range objects(doc["profiles"]) {
		for _, page := range objects(profile["pages"]) {
			note("key", objects(page["keys"]))
		}
	}
	note("macro", objects(doc["macros"]))
	note("prompt", objects(doc["prompts"]))
	if n := strings.Count(content, `"off"`); n != len(found) {
		t.Errorf(`the file says "off" %d times, %d of them at a key, macro or prompt`, n, len(found))
	}
	return found
}

// off is left out of the file when false, and stored and read back when true.
func TestOffStored(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*model.Config)
		want   func(model.Config) []string
	}{
		{"nothing", func(*model.Config) {}, func(model.Config) []string { return nil }},
		{"a key", func(c *model.Config) { key(c, kStart).Off = true },
			func(c model.Config) []string { return []string{"key " + key(&c, kStart).ID} }},
		{"a macro", func(c *model.Config) { c.Macros[1].Off = true },
			func(c model.Config) []string { return []string{"macro " + c.Macros[1].ID} }},
		{"a prompt", func(c *model.Config) { c.Prompts[0].Off = true },
			func(c model.Config) []string { return []string{"prompt " + c.Prompts[0].ID} }},
		{"one of each", func(c *model.Config) {
			key(c, kURL).Off, c.Macros[0].Off, c.Prompts[1].Off = true, true, true
		}, func(c model.Config) []string {
			return []string{"key " + key(&c, kURL).ID, "macro " + c.Macros[0].ID, "prompt " + c.Prompts[1].ID}
		}},
	} {
		config := full(t)
		for i := range config.Profiles {
			for j := range config.Profiles[i].Pages {
				for k := range config.Profiles[i].Pages[j].Keys {
					config.Profiles[i].Pages[j].Keys[k].Off = false
				}
			}
		}
		for i := range config.Macros {
			config.Macros[i].Off = false
		}
		for i := range config.Prompts {
			config.Prompts[i].Off = false
		}
		c.change(&config)
		dir := t.TempDir()
		save(t, open(t, dir), config)
		if got, want := offIn(t, read(t, dir, configName)), c.want(config); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: off in the file: %v, want %v", c.name, got, want)
		}
		got, _ := open(t, dir).Config()
		if !reflect.DeepEqual(got, config) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("%s: read back differently", c.name)
		}
	}
}
