package store

import (
	"encoding/json"
	"reflect"
	"testing"

	"deck/internal/model"
)

func TestSavedTalkAndUsageStay(t *testing.T) {
	if c := defaults(t); c.Settings.Talk.Keep || c.Settings.Usage.Codex {
		t.Error("a first run has a switch on")
	}
	for _, on := range []struct{ keep, codex bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		dir := t.TempDir()
		c := defaults(t)
		c.Settings.Talk.Keep, c.Settings.Usage.Codex = on.keep, on.codex
		save(t, open(t, dir), c)
		var file struct {
			Settings struct {
				Talk  map[string]bool `json:"talk"`
				Usage map[string]bool `json:"usage"`
			} `json:"settings"`
		}
		if err := json.Unmarshal([]byte(read(t, dir, configName)), &file); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(file.Settings.Talk, map[string]bool{"keep": on.keep}) ||
			!reflect.DeepEqual(file.Settings.Usage, map[string]bool{"codex": on.codex}) {
			t.Errorf("%+v written as %v and %v", on, file.Settings.Talk, file.Settings.Usage)
		}
		got, _ := open(t, dir).Config()
		if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("%+v read back as %+v, %+v", on, got.Settings.Talk, got.Settings.Usage)
		}
	}
}

// widget.usage needs an agent, claude or codex, and no other action takes one.
func TestUsageWidgetAction(t *testing.T) {
	usage := func(agent string) model.Action {
		return model.Action{Type: model.ActWidgetUsage, Agent: agent}
	}
	const path = "profiles[0].pages[0].keys[0].action.agent"

	// Stored in all four sizes, for either agent.
	for _, agent := range []string{model.SourceClaude, model.SourceCodex} {
		for w := 1; w <= 2; w++ {
			for h := 1; h <= 2; h++ {
				k := sized("k_usage", 2, w, h)
				k.Action = usage(agent)
				c := onePage(t, k)
				dir := t.TempDir()
				save(t, open(t, dir), c)
				got, _ := open(t, dir).Config()
				if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
					t.Errorf("%s, %d×%d: read back as %+v", agent, w, h, got.Profiles[0].Pages[0].Keys)
				}
			}
		}
	}

	for _, c := range []struct{ agent, message string }{
		{"", "Missing"},
		{"Claude", "Unknown value"},
		{"claude ", "Unknown value"},
		{"gemini", "Unknown value"},
	} {
		k := sized("k_usage", 2, 1, 1)
		k.Action = usage(c.agent)
		if err := Validate(onePage(t, k)); err == nil || err.Path != path || err.Message != c.message {
			t.Errorf("agent %q: %v, want %s", c.agent, err, c.message)
		}
	}

	// Every key of the test data, and the kinds it lacks, given an agent.
	config := full(t)
	var others []model.Action
	for _, k := range config.Profiles[0].Pages[macrosPage].Keys {
		others = append(others, k.Action)
	}
	others = append(others, model.Action{Type: model.ActApp, App: "com.apple.Notes"})
	for _, typ := range []string{model.ActSliderVolume, model.ActWidgetSessions, model.ActWidgetGit, model.ActWidgetClock} {
		others = append(others, model.Action{Type: typ})
	}
	others = append(others, model.Action{Type: model.ActWidgetScript, Script: "date"})
	seen := map[string]bool{}
	for _, action := range others {
		seen[action.Type] = true
		c := full(t)
		k := *key(&c, 0)
		k.Action, k.H = action, 2 // two high, which every kind may be
		c.Profiles[0].Pages[macrosPage].Keys = model.List[model.Key]{k}
		if err := Validate(c); err != nil {
			t.Errorf("%s without an agent: %v", action.Type, err)
			continue
		}
		for _, agent := range []string{model.SourceClaude, "x"} {
			c.Profiles[0].Pages[macrosPage].Keys[0].Action.Agent = agent
			want := actPath(0, "agent")
			if err := Validate(c); err == nil || err.Path != want || err.Message != "Not used here" {
				t.Errorf("%s with agent %q: %v, want Not used here", action.Type, agent, err)
			}
		}
	}
	// Every kind but widget.usage was tried.
	if len(seen) != 16 {
		t.Errorf("%d kinds tried, want 16: %v", len(seen), seen)
	}
}
