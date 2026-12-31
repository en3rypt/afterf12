package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"deck/internal/model"
)

// withVersion returns c as a file of the version would hold it. Version 1 had no
// Codex settings, versions 1 and 2 had no look, versions 1 to 3 had no Git
// settings, the keys of versions 1 to 4 had no sizes, versions 1 to 5 had no
// settings for conversations and usage limits, versions 1 to 9 had no switch for
// notifications, and versions 1 to 10 had none for typing.
func withVersion(t *testing.T, c model.Config, version int) string {
	t.Helper()
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	doc["version"] = version
	if version == 1 {
		delete(doc["settings"].(map[string]any), "codex")
	}
	if version < 3 {
		delete(doc["settings"].(map[string]any), "look")
	}
	if version < 4 {
		delete(doc["settings"].(map[string]any), "git")
	}
	if version < 5 {
		for _, profile := range objects(doc["profiles"]) {
			for _, page := range objects(profile["pages"]) {
				for _, key := range objects(page["keys"]) {
					delete(key, "w")
					delete(key, "h")
				}
			}
		}
	}
	if version < 6 {
		delete(doc["settings"].(map[string]any), "talk")
		delete(doc["settings"].(map[string]any), "usage")
	}
	if version < 7 {
		delete(doc, "reasons")
	}
	if version < 10 {
		delete(doc["settings"].(map[string]any), "push")
	}
	if version < 11 {
		delete(doc["settings"].(map[string]any), "input")
	}
	data, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConfigVersion1(t *testing.T) {
	// Choices that differ from the defaults must survive the step.
	old := defaults(t)
	old.Settings.KeepAwake = false
	old.Settings.AdminPort = 50000
	old.Settings.Claude.Hold = model.HoldRace
	content := withVersion(t, old, 1)

	dir := t.TempDir()
	write(t, dir, configName, content)
	s := open(t, dir)
	c, _ := s.Config()
	if c.Version != model.ConfigVersion || !c.Settings.Codex.Ask {
		t.Fatalf("version %d, ask %v", c.Version, c.Settings.Codex.Ask)
	}
	if s.Fresh() || !reflect.DeepEqual(c, old) || len(brokenFiles(t, dir, configName)) != 0 {
		t.Fatal("something else changed, or the file was taken as broken")
	}
	// Like every step, this one reaches the disk with the next save.
	if read(t, dir, configName) != content {
		t.Fatal("Open rewrote config.json")
	}
	save(t, s, c)
	version, err := readVersion([]byte(read(t, dir, configName)))
	if err != nil || version != model.ConfigVersion {
		t.Fatalf("saved version %v, %v", version, err)
	}
	if read(t, dir, configName+bakSuffix) != content {
		t.Fatal("the backup is not the version 1 file")
	}
}

func TestCodexAskDefault(t *testing.T) {
	if !defaults(t).Settings.Codex.Ask {
		t.Error("ask is off by default")
	}
}

func TestCodexAskOffStays(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	c := defaults(t)
	c.Settings.Codex.Ask = false
	save(t, s, c)

	again, _ := open(t, dir).Config()
	if again.Settings.Codex.Ask || !reflect.DeepEqual(again, c) {
		t.Fatalf("after reopening: ask %v", again.Settings.Codex.Ask)
	}
}

func TestNewerConfigRefused(t *testing.T) {
	content := withVersion(t, defaults(t), model.ConfigVersion+1)
	dir := t.TempDir()
	write(t, dir, configName, content)
	if _, err := Open(dir); !errors.Is(err, ErrNewer) {
		t.Fatalf("Open: %v", err)
	}
	if read(t, dir, configName) != content || len(brokenFiles(t, dir, configName)) != 0 {
		t.Fatal("the newer file was touched")
	}
}
