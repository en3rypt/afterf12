package template

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/store"
)

// A template with both kinds of key that type, and with a media key: out and in
// again, switched off, with everything that the user sees before turning it on.
func TestInputOutAndInAgain(t *testing.T) {
	actions := []model.Action{
		{Type: model.ActInputKeys, Keys: "cmd+shift+p"},
		{Type: model.ActInputKeys, Keys: "alt+left", App: model.AnyApp},
		{Type: model.ActInputKeys, Keys: "cmd++", App: "com.example.editor"},
		{Type: model.ActInputText, Text: "café \U0001F469\u200D\U0001F4BB\tdone", App: "com.apple.TextEdit"},
		{Type: model.ActInputText, Text: "make test\nmake <all> & \"go\"", Enter: true, App: model.AnyApp},
		{Type: model.ActSystem, Op: model.OpMediaPlay},
		{Type: model.ActSystem, Op: model.OpMediaNext},
		{Type: model.ActSystem, Op: model.OpMediaBack},
	}
	var keys []model.Key
	for i, a := range actions {
		k := key("k"+string(rune('a'+i)), i, "K", a)
		k.Hold = a.Enter
		keys = append(keys, k)
	}
	// What is switched off on this Mac is exported like the rest.
	keys[0].Off = true
	c := config(t, nil, keysPage("p", keys...))

	f := mustExport(t, c, "p")
	if strings.Contains(f.Text, `"off"`) || !strings.Contains(f.Text, `"keys": "cmd++"`) ||
		!strings.Contains(f.Text, `"enter": true`) {
		t.Errorf("the file:\n%s", f.Text)
	}
	parts := mustRead(t, f.Text)
	if len(parts.LeftOut) != 0 || len(parts.Pages[0].Keys) != len(actions) {
		t.Fatalf("%+v", parts)
	}
	for i, k := range parts.Pages[0].Keys {
		if k.Action != actions[i] || k.Hold != actions[i].Enter {
			t.Errorf("key %d: hold %v, %+v, want %+v", i, k.Hold, k.Action, actions[i])
		}
		if want := actions[i].Type != model.ActSystem; k.Off != want {
			t.Errorf("key %d (%s): off %v, want %v", i, k.Action.Type, k.Off, want)
		}
	}
	// "Any app" is no app of this Mac, so it is not named as one.
	want := map[string]string{"com.example.editor": "com.example.editor", "com.apple.TextEdit": "com.apple.TextEdit"}
	if !maps.Equal(parts.Apps, want) {
		t.Errorf("apps %v, want %v", parts.Apps, want)
	}
	if invalid := store.Validate(added(parts, true, true)); invalid != nil {
		t.Error(invalid)
	}
}

// A key that types only in an app that the file does not name is left out, like
// a key that opens one.
func TestInputAppThatIsMissing(t *testing.T) {
	for _, action := range []string{
		`{"type":"input.keys","keys":"cmd+p","app":"com.example.other"}`,
		`{"type":"input.text","text":"x","app":"com.example.other"}`,
	} {
		parts := mustRead(t, file1(key1(0, action), "", ""))
		if len(parts.Pages[0].Keys) != 0 || len(parts.Apps) != 0 ||
			!slices.Equal(parts.LeftOut, []string{"1 key needs a newer version and is left out."}) {
			t.Errorf("%s: %+v", action, parts)
		}
	}
}

// A media key is also a step of a macro.
func TestInputMediaStep(t *testing.T) {
	for _, op := range []string{model.OpMediaPlay, model.OpMediaNext, model.OpMediaBack} {
		parts := mustRead(t, file1(key1(0, `{"type":"macro","macro":"macro1"}`), "", macro1(`{"type":"system","op":"`+op+`"}`)))
		if len(parts.Macros) != 1 || parts.Macros[0].Steps[0].Op != op || len(parts.LeftOut) != 0 {
			t.Errorf("%s: %+v", op, parts)
		}
	}
}

// A text key that presses Return is held, whatever the file says; one without
// Return is as the file says.
func TestInputReturnIsHeld(t *testing.T) {
	for _, c := range []struct {
		action string
		hold   bool
	}{
		{`{"type":"input.text","text":"make test","enter":true,"app":"*"}`, true},
		{`{"type":"input.text","text":"make test","app":"*"}`, false},
		{`{"type":"input.text","text":"make test","enter":false,"app":"*"}`, false},
		{`{"type":"input.keys","keys":"cmd+return"}`, false},
	} {
		parts := mustRead(t, file1(key1(0, c.action), "", ""))
		if len(parts.Pages[0].Keys) != 1 {
			t.Fatalf("%s: %+v", c.action, parts)
		}
		if k := parts.Pages[0].Keys[0]; k.Hold != c.hold {
			t.Errorf("%s: hold %v, want %v", c.action, k.Hold, c.hold)
		}
	}
}
