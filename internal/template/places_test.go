package template

import (
	"slices"
	"testing"

	"deck/internal/model"
)

// Each note says what its line is part of, with the ID and the name it has in
// the configuration.
func TestNotePlaces(t *testing.T) {
	// A file's project is "Project 1", so only such a short name marks its line.
	t.Setenv("USER", "Project")
	const mail = "someone@example.com"
	c := model.Config{
		Projects: model.List[model.Project]{{ID: "pj_web", Name: "Web", Path: "~/web"}},
		Prompts:  model.List[model.Prompt]{{ID: "pr_one", Name: "Ask", Text: "Write to " + mail}},
		Macros: model.List[model.Macro]{{ID: "m_one", Name: "Start web", Project: "pj_web",
			Icon: model.Icon{Type: model.IconAuto},
			Steps: model.List[model.Step]{{Type: model.StepShell, Script: "echo hi"},
				{Type: model.StepShell, Script: "cd /Users/sam/Work/web"}}}},
		Profiles: model.List[model.Profile]{{ID: "main", Name: "Main", Pages: model.List[model.Page]{
			{ID: "pg_left", Name: "Not chosen", Kind: model.PageKeys},
			{ID: "pg_desk", Name: mail, Kind: model.PageKeys, Keys: model.List[model.Key]{
				{ID: "k_draft", W: 1, H: 1, Label: "Draft", Draft: true, Action: model.Action{Type: model.ActURL}},
				{ID: "k_gone", Slot: 1, W: 1, H: 1, Label: "Gone", Action: model.Action{Type: model.ActProfile}},
				{ID: "k_macro", Slot: 2, W: 1, H: 1, Label: "Run", Icon: model.Icon{Type: model.IconAuto},
					Action: model.Action{Type: model.ActMacro, Macro: "m_one"}},
				{ID: "k_prompt", Slot: 3, W: 1, H: 1, Label: "Prompt", Icon: model.Icon{Type: model.IconAuto},
					Action: model.Action{Type: model.ActClaudePrompt, Prompt: "pr_one"}},
				{ID: "k_url", Slot: 4, W: 1, H: 1, Label: "Local", Icon: model.Icon{Type: model.IconAuto},
					Action: model.Action{Type: model.ActURL, URL: "http://printer.local"}},
			}},
		}}},
	}
	file, err := Export(c, model.TemplateExport{Profile: "main", Pages: []string{"pg_desk"}, Name: "Mine",
		Note: "Ask " + mail})
	if err != nil {
		t.Fatal(err)
	}
	type place struct{ kind, id, name string }
	var got []place
	lines := 0
	for _, n := range file.Notes {
		if n.Line == lines {
			continue
		}
		lines = n.Line
		p := place{n.Kind, n.ID, n.Name}
		if !slices.Contains(got, p) {
			got = append(got, p)
		}
	}
	want := []place{
		{"head", "", ""},
		{"project", "pj_web", "Web"},
		{"prompt", "pr_one", "Ask"},
		{"macro", "m_one", "Start web"},
		{"page", "pg_desk", mail},
		{"key", "k_url", "Local"},
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("no note in %+v", w)
		}
	}
	for _, p := range got {
		if !slices.Contains(want, p) {
			t.Errorf("a note in %+v", p)
		}
	}
}
