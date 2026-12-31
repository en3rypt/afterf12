package store

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// Version 10 had no keys that type. It gets the switch, off, and nothing else
// changes.
func TestConfigVersion10(t *testing.T) {
	old := full(t)
	old.Settings.KeepAwake = false
	old.Settings.Push.On = true
	content := withVersion(t, old, 10)
	if strings.Contains(content, `"input"`) {
		t.Fatal("the old file names the switch")
	}

	data, err := migrate([]byte(content), 10)
	if err != nil {
		t.Fatal(err)
	}
	want := generic(t, []byte(content)).(map[string]any)
	got := generic(t, data).(map[string]any)
	if fmt.Sprint(got["version"]) != fmt.Sprint(model.ConfigVersion) {
		t.Fatalf("became version %v", got["version"])
	}
	want["settings"].(map[string]any)["input"] = map[string]any{"on": false}
	delete(want, "version")
	delete(got, "version")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the step did more than add the switch:\n%s", data)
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

// Every older version gets the switch, off.
func TestInputSwitchForEveryOlderVersion(t *testing.T) {
	for from := 1; from < model.ConfigVersion; from++ {
		old := defaults(t)
		content := withVersion(t, old, from)
		data, err := migrate([]byte(content), from)
		if err != nil {
			t.Fatalf("from %d: %v", from, err)
		}
		doc := generic(t, data).(map[string]any)
		settings := doc["settings"].(map[string]any)
		if fmt.Sprint(doc["version"]) != fmt.Sprint(model.ConfigVersion) || !reflect.DeepEqual(settings["input"], map[string]any{"on": false}) {
			t.Fatalf("from %d: version %v, input %v", from, doc["version"], settings["input"])
		}

		dir := t.TempDir()
		write(t, dir, configName, content)
		c, _ := open(t, dir).Config()
		if c.Version != model.ConfigVersion || !reflect.DeepEqual(c, old) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("from %d: version %d, or something else changed", from, c.Version)
		}
	}
}

// The shortcuts and texts of section 75.3, accepted and refused.
func TestValidateInput(t *testing.T) {
	const (
		shortcut  = "Not a valid shortcut"
		modifier  = "A character needs cmd, alt or ctrl"
		missing   = "Missing"
		notUsed   = "Not used here"
		noText    = "Enter the text"
		tooLong   = "Too long"
		hidden    = "Holds hidden characters"
		lineBreak = "A line break presses Return. Turn on 'Press Return at the end' to allow it."
	)
	keys := func(k string) model.Action { return model.Action{Type: model.ActInputKeys, Keys: k} }
	text := func(s string) model.Action {
		return model.Action{Type: model.ActInputText, Text: s, App: "com.apple.TextEdit"}
	}
	entered := func(s string) model.Action {
		a := text(s)
		a.Enter = true
		return a
	}
	with := func(a model.Action, change func(*model.Action)) model.Action {
		change(&a)
		return a
	}

	type input struct {
		name    string
		action  model.Action
		field   string // "" means valid
		message string
	}
	var cases []input
	accept := func(a model.Action) {
		cases = append(cases, input{name: fmt.Sprintf("%q %q enter %v app %q", a.Keys, a.Text, a.Enter, a.App), action: a})
	}
	refuse := func(a model.Action, field, message string) {
		cases = append(cases, input{fmt.Sprintf("%q %q enter %v app %q", a.Keys, a.Text, a.Enter, a.App), a, field, message})
	}

	named := []string{"return", "tab", "space", "delete", "forwarddelete", "escape", "left", "right", "up", "down",
		"home", "end", "pageup", "pagedown"}
	for i := 1; i <= 20; i++ {
		named = append(named, fmt.Sprintf("f%d", i))
	}
	// A named key needs no modifier and takes each of them.
	for _, k := range named {
		accept(keys(k))
		accept(keys("cmd+shift+alt+ctrl+" + k))
		accept(keys("shift+" + k))
	}
	// Every set of the four modifiers, in their order: a character needs one of
	// cmd, alt and ctrl.
	modifiers := []string{"cmd", "shift", "alt", "ctrl"}
	for set := range 16 {
		var held []string
		for i, m := range modifiers {
			if set&(1<<i) != 0 {
				held = append(held, m)
			}
		}
		k := keys(strings.Join(append(held, "p"), "+"))
		if set&^2 == 0 {
			refuse(k, "keys", modifier)
		} else {
			accept(k)
		}
		// The other way round is another order.
		if len(held) > 1 {
			slices.Reverse(held)
			refuse(keys(strings.Join(append(held, "p"), "+")), "keys", shortcut)
		}
	}
	for _, c := range []string{"a", "z", "1", "0", "ä", "é", "ß", "+", "-", ",", ".", "/", "\\", "[", "`", "=", "€", "ю"} {
		accept(keys("cmd+" + c))
		refuse(keys(c), "keys", modifier)
		refuse(keys("shift+"+c), "keys", modifier)
	}
	for _, k := range []string{
		"cmd", "cmd+", "cmd+shift+", "+", "++", "cmd+P", "cmd+Ä", "cmd+pp", "cmd+ p", "cmd+p ", " cmd+p",
		"Cmd+p", "command+p", "meta+p", "cmd-p", "cmd+cmd+p", "cmd+shift+cmd+p", "cmd++p", "p+cmd",
		"cmd+ ", "cmd+\u00a0", "cmd+\t", "cmd+\n", "cmd+\x00", "cmd+\u200b", "cmd+\u202e", "cmd+\ufe0f",
		"cmd+\u034f", "cmd+e\u0301", "cmd+Return", "cmd+enter", "cmd+esc", "cmd+f0", "cmd+f21", "cmd+F1", "f01",
	} {
		// "+" alone is a character without a modifier.
		if k == "+" {
			refuse(keys(k), "keys", modifier)
			continue
		}
		refuse(keys(k), "keys", shortcut)
	}
	refuse(keys(""), "keys", missing)

	// Keys may say where; a text must.
	for _, app := range []string{"", model.AnyApp, "com.apple.TextEdit"} {
		accept(with(keys("cmd+p"), func(a *model.Action) { a.App = app }))
	}
	accept(with(text("x"), func(a *model.Action) { a.App = model.AnyApp }))
	refuse(with(text("x"), func(a *model.Action) { a.App = "" }), "app", missing)

	for _, s := range []string{"x", " ", "\t", "a\tb", "café", "two words", "-p", "${HOME}", "rm -rf x",
		"\U0001F469\u200D\U0001F4BB", "\u2764\ufe0f", a(2000), strings.Repeat("é", 2000), strings.Repeat("\U0001F600", 2000)} {
		accept(text(s))
		accept(entered(s))
	}
	for _, s := range []string{"a\nb", "a\n", "\n", "a\n\nb"} {
		refuse(text(s), "text", lineBreak)
		accept(entered(s))
	}
	for _, s := range []string{"a\rb", "a\r\n", "\x00", "a\x1b[8m", "\x7f", "a\u0085b", "a\vb", "a\fb",
		"a\u200bb", "a\u200db", "a\u200cb", "\ufeffx", "a\u00adb", "a\u202eb", "a\u2066b", "a\u200eb", "a\u2028b",
		"a\u2029b", "a\ufe0f", "a\U000E0041"} {
		refuse(text(s), "text", hidden)
		refuse(entered(s), "text", hidden)
	}
	refuse(text(""), "text", noText)
	refuse(text(a(2001)), "text", tooLong)
	refuse(entered(strings.Repeat("é", 2001)), "text", tooLong)

	// Fields of another kind.
	refuse(with(keys("cmd+p"), func(a *model.Action) { a.Text = "x" }), "text", notUsed)
	refuse(with(keys("cmd+p"), func(a *model.Action) { a.Enter = true }), "enter", notUsed)
	refuse(with(text("x"), func(a *model.Action) { a.Keys = "cmd+p" }), "keys", notUsed)
	refuse(with(text("x"), func(a *model.Action) { a.Script = "ls" }), "script", notUsed)
	refuse(model.Action{Type: model.ActClipboard, Text: "x", Enter: true}, "enter", notUsed)
	refuse(model.Action{Type: model.ActClipboard, Text: "x", Keys: "cmd+p"}, "keys", notUsed)
	refuse(model.Action{Type: model.ActSystem, Op: model.OpLock, Keys: "cmd+p"}, "keys", notUsed)

	// What is copied has its own rules, which stay.
	accept(model.Action{Type: model.ActClipboard, Text: "a\r\nb\u200b" + a(3000)})

	// The media keys are system operations.
	for _, op := range []string{model.OpMediaPlay, model.OpMediaNext, model.OpMediaBack} {
		accept(model.Action{Type: model.ActSystem, Op: op})
	}

	for _, tc := range cases {
		c := full(t)
		*act(&c, kStart) = tc.action
		err := Validate(c)
		switch {
		case tc.field == "" && err != nil:
			t.Errorf("%s: got %v, want valid", tc.name, err)
		case tc.field != "" && (err == nil || err.Path != actPath(kStart, tc.field) || err.Message != tc.message):
			t.Errorf("%s: got %v, want %s: %s", tc.name, err, tc.field, tc.message)
		}
	}
}

// A media key is also a step of a macro.
func TestValidateMediaStep(t *testing.T) {
	for _, op := range []string{model.OpMediaPlay, model.OpMediaNext, model.OpMediaBack} {
		c := full(t)
		*step(&c, 0) = model.Step{Type: model.StepSystem, Op: op}
		if err := Validate(c); err != nil {
			t.Errorf("%s: %v", op, err)
		}
	}
}
