package actions

// Keys that type and press shortcuts, spec 75 and 91.3. Everything here runs on
// the fake platform: no key is sent and nothing asks for a permission.

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
	"deck/internal/platform"
)

// inputKey is a key with an automatic picture.
func inputKey(id string, slot int, action model.Action) model.Key {
	return model.Key{ID: id, Slot: slot, W: 1, H: 1, Icon: model.Icon{Type: model.IconAuto}, Action: action}
}

// inputRig is a rig whose first page holds a shortcut, a text, a media key and a
// macro with a media step.
func inputRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	config, rev := r.actions.d.Store.Config()
	config.Macros = append(config.Macros, model.Macro{ID: "m_media", Name: "Media", Icon: model.Icon{Type: model.IconAuto},
		Steps: model.List[model.Step]{{Type: model.StepSystem, Op: model.OpMediaBack}}})
	config.Profiles[0].Pages[0].Keys = model.List[model.Key]{
		inputKey("k_in_keys", 2, model.Action{Type: model.ActInputKeys, Keys: "cmd+p"}),
		inputKey("k_in_text", 3, model.Action{Type: model.ActInputText, Text: "stored", Enter: true, App: model.AnyApp}),
		inputKey("k_in_play", 4, model.Action{Type: model.ActSystem, Op: model.OpMediaNext}),
		inputKey("k_in_macro", 5, model.Action{Type: model.ActMacro, Macro: "m_media"}),
	}
	if _, err := r.actions.d.Store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	return r
}

// mediaRun waits for the run of the media macro to end and returns it.
func (r *rig) mediaRun() model.Run {
	r.t.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		for _, run := range r.macros.Runs() {
			if run.MacroID == "m_media" && run.Status != model.RunRunning {
				return run
			}
		}
	}
	r.t.Fatal("the run of m_media did not end")
	return model.Run{}
}

// Rule 101: nothing is sent without the switch, the permission and the right.
// Whether the connection is encrypted the server says by the right to type, so
// it is checked in internal/httpd.
func TestRule101(t *testing.T) {
	targets := []struct {
		name, key, need, method string
		args                    []any
	}{
		{"a shortcut", "k_in_keys", model.MayType, "SendKeys", []any{"cmd+p", ""}},
		{"a text", "k_in_text", model.MayType, "SendText", []any{"stored", true, model.AnyApp}},
		{"a media key", "k_in_play", model.MayKeys, "SendMedia", []any{model.OpMediaNext}},
		{"a media step", "k_in_macro", model.MayMacros, "SendMedia", []any{model.OpMediaBack}},
	}
	r := inputRig(t)
	on := false
	r.fake.SetInputOn(func() bool { return on })
	yesNo := []bool{false, true}
	for _, target := range targets {
		for _, switched := range yesNo {
			for _, allowed := range yesNo {
				for _, right := range yesNo {
					what := target.name + ": switch " + strconv.FormatBool(switched) + ", permission " +
						strconv.FormatBool(allowed) + ", right " + strconv.FormatBool(right)
					// The phone has the one right that is needed, or all others.
					may := model.List[string]{target.need}
					if !right {
						may = slices.DeleteFunc(model.Rights(), func(s string) bool { return s == target.need })
					}
					on = switched
					r.fake.SetCanInput(allowed)
					r.fake.Reset()

					answer, err := r.actions.Press(t.Context(), target.key, true, may)
					sent := right && switched && allowed
					switch {
					case !right:
						if !errors.Is(err, ErrForbidden) {
							t.Errorf("%s: %v", what, err)
						}
					case target.key == "k_in_macro":
						if err != nil || answer.Status != statusStarted {
							t.Errorf("%s: %+v, %v", what, answer, err)
							break
						}
						run := r.mediaRun()
						if sent != (run.Status == model.RunOK) || !sent && run.Error != "Not allowed on this Mac" {
							t.Errorf("%s: the run %+v", what, run)
						}
					case sent:
						if err != nil || answer.Status != statusOK {
							t.Errorf("%s: %+v, %v", what, answer, err)
						}
					default:
						var shown *Error
						if !errors.As(err, &shown) || *shown != (Error{model.ErrFailed, "Not allowed on this Mac"}) {
							t.Errorf("%s: %v", what, err)
						}
					}
					calls := r.fake.Calls()
					switch {
					case !sent && len(calls) != 0:
						t.Errorf("%s: it was sent: %v", what, calls)
					case sent && (len(calls) != 1 || calls[0].Method != target.method ||
						!reflect.DeepEqual(calls[0].Args, target.args)):
						t.Errorf("%s: calls %v, want %s %v", what, calls, target.method, target.args)
					}
				}
			}
		}
	}
}

// The key shows why nothing was sent. What the system says beside that is kept
// out of the error, which goes to the log.
func TestInputErrors(t *testing.T) {
	r := inputRig(t)
	for _, key := range []struct{ id, method string }{{"k_in_keys", "SendKeys"}, {"k_in_text", "SendText"}} {
		for _, tt := range []struct {
			err  error
			want string
		}{
			{platform.OnlyIn("iTerm"), "Only in iTerm"},
			{platform.ErrInputBusy, "Still typing"},
			{fmt.Errorf("wrapped: %w", platform.ErrInputHeld), "A key is held on the Mac"},
			{errors.New("could not type stored with cmd+p"), "Didn't work"},
			{context.Canceled, "Didn't work"},
		} {
			r.fake.Fail(key.method, tt.err)
			_, err := r.actions.Press(t.Context(), key.id, true, model.Rights())
			wantError(t, err, model.ErrFailed, tt.want)
			if text := err.Error(); strings.Contains(text, "stored") || strings.Contains(text, "cmd+p") {
				t.Errorf("%s: the log would hold %q", key.id, text)
			}
		}
		r.fake.Fail(key.method, nil)
	}
}

func TestNeed(t *testing.T) {
	r := inputRig(t)
	for key, want := range map[string]string{
		"k_in_keys": model.MayType, "k_in_text": model.MayType, "k_in_play": model.MayKeys,
		"k_in_macro": model.MayMacros, "k_none": "",
	} {
		if got := r.actions.Need(key); got != want {
			t.Errorf("%s needs %q, want %q", key, got, want)
		}
	}
}

// The automatic picture of a shortcut is its signs, or the symbol of a keyboard
// if it has three modifiers or its signs are more than four; a text key has that
// symbol, and a media key its own. No stored form, text or app is in the layout.
func TestLayoutInput(t *testing.T) {
	signs := func(text string) model.IconView { return model.IconView{Text: text} }
	symbol := func(name string) model.IconView { return model.IconView{Symbol: name} }
	keys := func(k string) model.Action {
		return model.Action{Type: model.ActInputKeys, Keys: k, App: "com.example.marked"}
	}
	media := func(op string) model.Action { return model.Action{Type: model.ActSystem, Op: op} }
	cases := []struct {
		action model.Action
		want   model.IconView
	}{
		{keys("cmd+shift+p"), signs("⌘⇧P")},
		{keys("cmd+p"), signs("⌘P")},
		{keys("shift+alt+ctrl+p"), symbol("keyboard")},
		{keys("cmd+shift+alt+w"), symbol("keyboard")},
		{keys("cmd+alt+ctrl+escape"), symbol("keyboard")},
		{keys("cmd+shift+alt+ctrl+p"), symbol("keyboard")},
		{keys("cmd+shift+f1"), signs("⌘⇧F1")},
		{keys("cmd++"), signs("⌘+")},
		{keys("alt+ä"), signs("⌥Ä")},
		{keys("cmd+f12"), signs("⌘F12")},
		{keys("cmd+shift+f12"), symbol("keyboard")},
		{keys("f1"), signs("F1")},
		{keys("f20"), signs("F20")},
		{keys("return"), signs("↩")},
		{keys("tab"), signs("⇥")},
		{keys("space"), signs("␣")},
		{keys("delete"), signs("⌫")},
		{keys("forwarddelete"), signs("⌦")},
		{keys("escape"), signs("⎋")},
		{keys("left"), signs("←")},
		{keys("right"), signs("→")},
		{keys("up"), signs("↑")},
		{keys("down"), signs("↓")},
		{keys("home"), signs("↖")},
		{keys("end"), signs("↘")},
		{keys("pageup"), signs("⇞")},
		{keys("pagedown"), signs("⇟")},
		{model.Action{Type: model.ActInputText, Text: "marked-text", App: "com.example.marked"}, symbol("keyboard")},
		{media(model.OpMediaPlay), symbol("play")},
		{media(model.OpMediaNext), symbol("track-next")},
		{media(model.OpMediaBack), symbol("track-back")},
	}
	for _, tt := range cases {
		c := model.Config{Profiles: model.List[model.Profile]{{Pages: model.List[model.Page]{{
			Keys: model.List[model.Key]{inputKey("k", 0, tt.action)},
		}}}}}
		layout := BuildLayout(c, 1, func(string) string { return "" })
		need, _ := model.NeedOf(tt.action.Type)
		ref := ""
		if tt.action.Type == model.ActSystem {
			ref = tt.action.Op
		}
		// Upright, the first free place is the one beside the card.
		want := model.KeyView{ID: "k", Up: 2, Icon: tt.want, Kind: tt.action.Type, Ref: ref, Need: need, W: 1, H: 1}
		if got := layout.Profiles[0].Pages[0].Keys[0]; got != want {
			t.Errorf("%+v: got %+v, want %+v", tt.action, got, want)
		}
		text, err := jsonOf(layout)
		if err != nil || strings.Contains(text, "marked") || tt.action.Keys != "" && strings.Contains(tt.action.Keys, "+") &&
			strings.Contains(text, tt.action.Keys) {
			t.Errorf("%+v: the layout %s, %v", tt.action, text, err)
		}
	}
}
