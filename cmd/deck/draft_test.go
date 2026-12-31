package main

import (
	"testing"

	"deck/internal/model"
	"deck/internal/store"
)

// An unfinished script key never runs by itself: the runner isn't given it.
func TestScriptKeysWithoutDrafts(t *testing.T) {
	c := store.DefaultConfig(nil, false)
	script := func(id string, a model.Action, draft bool) model.Key {
		a.Type = model.ActWidgetScript
		return model.Key{ID: id, Action: a, Draft: draft}
	}
	c.Profiles[0].Pages[0].Keys = model.List[model.Key]{
		script("k_ready", model.Action{Script: "date", Every: 30}, false),
		script("k_half", model.Action{Every: 30}, true),
	}
	keys := scriptKeys(c)
	if len(keys) != 1 || keys[0].ID != "k_ready" {
		t.Errorf("script keys: %+v", keys)
	}
}
