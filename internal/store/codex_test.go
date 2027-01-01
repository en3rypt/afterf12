package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"deck/internal/model"
)

// withVersion returns c as a file that says it is of the version.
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
	data, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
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
