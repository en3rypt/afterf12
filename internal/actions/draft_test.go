package actions

import (
	"context"
	"testing"

	"deck/internal/model"
)

// A key that is not finished does nothing: a press and a slide are refused, and
// the layout says that it is off.
func TestRule137(t *testing.T) {
	r := newRig(t)
	c, rev := r.actions.d.Store.Config()
	drafts := []model.Action{
		{Type: model.ActApp}, {Type: model.ActURL}, {Type: model.ActMacro}, {Type: model.ActSystem},
		{Type: model.ActClipboard}, {Type: model.ActShortcut}, {Type: model.ActPage}, {Type: model.ActProfile},
		{Type: model.ActClaudeNew, Mode: model.ModeTerminal}, {Type: model.ActClaudePrompt},
		{Type: model.ActWidgetUsage}, {Type: model.ActWidgetScript, Every: 30},
		{Type: model.ActInputKeys}, {Type: model.ActInputText, App: model.AnyApp},
	}
	page := model.Page{ID: "pg_drafts", Name: "Drafts", Kind: model.PageKeys}
	for i, a := range drafts {
		page.Keys = append(page.Keys, model.Key{ID: "k_d" + string(rune('a'+i)), Slot: []int{2, 3, 4, 5, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}[i], W: 1, H: 1,
			Label: "Half", Icon: model.Icon{Type: model.IconAuto}, Hold: i%2 == 0, Draft: true, Action: a})
	}
	c.Profiles[0].Pages = append(c.Profiles[0].Pages, page)
	if _, err := r.actions.d.Store.SaveConfig(c, rev); err != nil {
		t.Fatal(err)
	}

	for _, k := range page.Keys {
		for _, held := range []bool{false, true} {
			_, err := r.actions.Press(context.Background(), k.ID, held, model.Rights())
			wantError(t, err, model.ErrConflict, "This key isn't finished")
		}
		value := 50
		if _, err := r.actions.Slide(context.Background(), k.ID, &value, model.Rights()); err == nil {
			t.Errorf("%s: slid", k.Action.Type)
		}
	}
	wantCalls(t, r.fake)
	if runs := r.macros.Runs(); len(runs) != 0 {
		t.Errorf("runs: %v", runs)
	}
	if calls := r.cliCalls(); calls != "" {
		t.Errorf("claude was called: %q", calls)
	}

	views := map[string]model.KeyView{}
	for _, profile := range BuildLayout(c, 1, func(string) string { return "" }).Profiles {
		for _, page := range profile.Pages {
			for _, k := range page.Keys {
				views[k.ID] = k
			}
		}
	}
	for _, k := range page.Keys {
		if v := views[k.ID]; !v.Off || !v.Draft {
			t.Errorf("%s: off %v, draft %v", k.Action.Type, v.Off, v.Draft)
		}
	}
	if v := views["k_app1"]; v.Off || v.Draft {
		t.Errorf("a finished key: off %v, draft %v", v.Off, v.Draft)
	}

	// A slider can't be saved unfinished, as it lacks nothing. The refusal is
	// the draft's also then.
	for _, a := range []model.Key{{Draft: true}, {Draft: true, Off: true}} {
		if !switchedOff(c, a) {
			t.Errorf("a draft is not off: %+v", a)
		}
	}
}
