package actions

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"deck/internal/model"
)

// The layout lists the new sessions that keys are prepared to start: one for
// each project, mode and prompt, and never the prompt or the folder.
func TestStarts(t *testing.T) {
	c := fixture(t)
	c.Projects = model.List[model.Project]{
		{ID: "web", Name: "Web", Path: "/marker-folder"},
		{ID: "api", Name: "API", Path: "/marker-other"},
	}
	key := func(id string, slot int, project, mode, prompt string) model.Key {
		return model.Key{
			ID: id, Slot: slot, W: 1, H: 1, Label: "Label " + id,
			Action: model.Action{Type: model.ActClaudeNew, Project: project, Mode: mode, Prompt: prompt},
		}
	}
	draft := key("k_draft", 0, "web", model.ModeTerminal, "marker-draft")
	draft.Draft = true
	off := key("k_off", 1, "web", model.ModeTerminal, "marker-off")
	off.Off = true
	c.Profiles = model.List[model.Profile]{
		{ID: "main", Name: "Main", Pages: model.List[model.Page]{{ID: "p1", Name: "One", Kind: "keys", Keys: model.List[model.Key]{
			draft, off,
			key("k_second", 5, "api", model.ModeBackground, "marker-prompt"),
			key("k_first", 2, "web", model.ModeTerminal, ""),
		}}}},
		{ID: "other", Name: "Other", Pages: model.List[model.Page]{{ID: "p2", Name: "Two", Kind: "keys", Keys: model.List[model.Key]{
			key("k_double", 0, "api", model.ModeBackground, "marker-prompt"),
			key("k_mode", 1, "api", model.ModeTerminal, "marker-prompt"),
			key("k_prompt", 2, "api", model.ModeBackground, "marker-second"),
		}}}},
	}
	layout := BuildLayout(c, 1, func(string) string { return "" })
	want := model.List[model.StartView]{
		{Key: "k_first", Name: "Label k_first", Project: "Web", Mode: model.ModeTerminal},
		{Key: "k_second", Name: "Label k_second", Project: "API", Mode: model.ModeBackground, Prompt: true},
		{Key: "k_mode", Name: "Label k_mode", Project: "API", Mode: model.ModeTerminal, Prompt: true},
		{Key: "k_prompt", Name: "Label k_prompt", Project: "API", Mode: model.ModeBackground, Prompt: true},
	}
	if !reflect.DeepEqual(layout.Starts, want) {
		t.Errorf("starts = %+v", layout.Starts)
	}
	data, err := json.Marshal(layout)
	if err != nil || strings.Contains(string(data), "marker") {
		t.Errorf("the layout: %v, %s", err, data)
	}
}
