package template

// The checks of section 82.7: emoji and hidden characters, what Export refuses
// and leaves out, and values that are not known.

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/store"
)

// emojiTexts are written with a joiner, a selector or a key sign.
var emojiTexts = map[string]string{
	"a woman at a computer":      "\U0001F469\u200D\U0001F4BB",
	"a red heart":                "\u2764\uFE0F",
	"a thumb with a skin colour": "\U0001F44D\U0001F3FD",
	"the key 1":                  "1\uFE0F\u20E3",
	"the key #":                  "#\uFE0F\u20E3",
	"information":                "\u2139\uFE0F",
	"a flag of two letters":      "\U0001F1E9\U0001F1EA",
	"a heart on fire":            "\u2764\uFE0F\u200D\U0001F525",
	"a skin colour, then joined": "\U0001F469\U0001F3FD\u200D\U0001F4BB",
	"a rainbow flag":             "\U0001F3F3\uFE0F\u200D\U0001F308",
	"a double exclamation mark":  "\u203C\uFE0F",
	"an arrow of mathematics":    "\u2194\uFE0F",
}

// hiddenTexts are not to be seen where they stand.
var hiddenTexts = map[string]string{
	"a joiner between letters":             "a\u200Db",
	"a joiner at the start":                "\u200D\U0001F4BB",
	"a joiner at the end":                  "\U0001F469\u200D",
	"a joiner alone":                       "\u200D",
	"a joiner between a letter and a sign": "a\u200D\U0001F4BB",
	"a joiner twice":                       "\U0001F469\u200D\u200D\U0001F4BB",
	"a joiner after a selector on nothing": "\uFE0F\u200D\U0001F525",
	"a selector after a letter":            "a\uFE0F",
	"a selector after a digit":             "1\uFE0F",
	"a selector at the start":              "\uFE0F",
	"a selector twice":                     "\u2764\uFE0F\uFE0F",
	"a key sign after a letter":            "a\uFE0F\u20E3",
	"the first selector":                   "\u2764\uFE00",
	"the one before the last":              "\u2764\uFE0E",
	"a selector of the other block":        "a\U000E0100",
	"one more of them":                     "\U0001F469\U000E0101",
	"the flag of England, written in tags": "\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F",
	"a lone return":                        "a\rb",
	"a zero-width space":                   "a\u200Bb",
}

// textsOf returns a configuration with s in a command, a prompt, a text, an
// address and the name of a shortcut, as keys, steps and a stored prompt have
// them.
func textsOf(t *testing.T, s string) model.Config {
	t.Helper()
	c := config(t, []model.Macro{{ID: "m", Name: "M", Project: "pj", Icon: model.Icon{Type: model.IconAuto},
		Steps: model.List[model.Step]{
			{Type: model.StepShell, Script: "echo " + s},
			{Type: model.StepClipboard, Text: s},
			{Type: model.StepURLOpen, URL: "https://example.com/" + s},
			{Type: model.StepShortcut, Name: s},
			{Type: model.StepClaudeNew, Project: "pj", Mode: model.ModeTerminal, Prompt: s},
		}}},
		keysPage("p",
			key("k1", 0, s, model.Action{Type: model.ActWidgetScript, Script: "echo " + s}),
			key("k2", 1, "", model.Action{Type: model.ActClipboard, Text: s}),
			key("k3", 2, "", model.Action{Type: model.ActURL, URL: "https://example.com/" + s}),
			key("k4", 3, "", model.Action{Type: model.ActShortcut, Name: s}),
			key("k5", 4, "", model.Action{Type: model.ActClaudeNew, Project: "pj", Mode: model.ModeTerminal, Prompt: s}),
			key("k6", 5, "", model.Action{Type: model.ActMacro, Macro: "m"}),
			key("k7", 6, "", model.Action{Type: model.ActClaudePrompt, Prompt: "pr"}),
		))
	c.Prompts[0].Text = s
	c.Profiles[0].Pages[0].Keys[5].Hold = true // the macro has a command
	return c
}

func TestEmojiOutAndIn(t *testing.T) {
	for name, s := range emojiTexts {
		c := textsOf(t, s)
		parts, err := Read([]byte(mustExport(t, c, "p").Text))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		want := meaning(t, c.Profiles[0].Pages, c.Macros, c.Prompts)
		if got := meaning(t, parts.Pages, parts.Macros, parts.Prompts); got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, want)
		}
	}
}

func TestReadRefusesHidden(t *testing.T) {
	quote := func(s string) string {
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for name, s := range hiddenTexts {
		for place, text := range map[string]string{
			"a command":            file1(key1(0, `{"type":"widget.script","script":`+quote("echo "+s)+`}`), "", ""),
			"a text":               file1(key1(0, `{"type":"clipboard","text":`+quote(s)+`}`), "", ""),
			"a shortcut":           file1(key1(0, `{"type":"shortcut","name":`+quote(s)+`}`), "", ""),
			"an address":           file1(key1(0, `{"type":"url","url":`+quote("https://a.b/"+s)+`}`), "", ""),
			"a prompt":             file1("", `{"id":"p","name":"P","text":`+quote(s)+`}`, ""),
			"a step":               file1("", "", macro1(`{"type":"shell","script":`+quote(s)+`}`)),
			"written as an escape": file1(key1(0, `{"type":"clipboard","text":"`+escaped(s)+`"}`), "", ""),
		} {
			if _, err := Read([]byte(text)); err == nil || err.Error() != hiddenIn {
				t.Errorf("%s in %s: %v", name, place, err)
			}
		}
	}
	// And the emoji are read.
	for name, s := range emojiTexts {
		if _, err := Read([]byte(file1(key1(0, `{"type":"clipboard","text":"`+escaped(s)+`"}`), "", ""))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// escaped writes every character of s as a JSON escape.
func escaped(s string) string {
	const digits = "0123456789abcdef"
	var out strings.Builder
	unit := func(u rune) {
		out.WriteString(`\u`)
		for shift := 12; shift >= 0; shift -= 4 {
			out.WriteByte(digits[u>>shift&15])
		}
	}
	for _, r := range s {
		if r < 0x10000 {
			unit(r)
			continue
		}
		unit(0xD800 + (r-0x10000)>>10)
		unit(0xDC00 + (r-0x10000)&0x3FF)
	}
	return out.String()
}

func TestExportLineEnds(t *testing.T) {
	const s, want = "one\r\ntwo\r\n", "one\ntwo\n"
	c := config(t, []model.Macro{{ID: "m", Name: "M", Project: "pj", Icon: model.Icon{Type: model.IconAuto},
		Steps: model.List[model.Step]{
			{Type: model.StepShell, Script: s},
			{Type: model.StepClipboard, Text: s},
			{Type: model.StepClaudeNew, Project: "pj", Mode: model.ModeTerminal, Prompt: s},
		}}},
		keysPage("p",
			key("k1", 0, "", model.Action{Type: model.ActWidgetScript, Script: s}),
			key("k2", 1, "", model.Action{Type: model.ActClipboard, Text: s}),
			key("k3", 2, "", model.Action{Type: model.ActClaudeNew, Project: "pj", Mode: model.ModeTerminal, Prompt: s}),
			key("k4", 3, "", model.Action{Type: model.ActMacro, Macro: "m"}),
			key("k5", 4, "", model.Action{Type: model.ActClaudePrompt, Prompt: "pr"}),
		))
	c.Prompts[0].Text = s
	before, _ := json.Marshal(c)
	f := mustExport(t, c, "p")
	if after, _ := json.Marshal(c); string(after) != string(before) {
		t.Error("the configuration was changed")
	}
	if strings.Contains(f.Text, `\r`) {
		t.Errorf("a return is in\n%s", f.Text)
	}
	parts := mustRead(t, f.Text)
	keys, steps := parts.Pages[0].Keys, parts.Macros[0].Steps
	for i, got := range []string{
		keys[0].Action.Script, keys[1].Action.Text, keys[2].Action.Prompt,
		steps[0].Script, steps[1].Text, steps[2].Prompt, parts.Prompts[0].Text,
	} {
		if got != want {
			t.Errorf("text %d: %q", i, got)
		}
	}
}

func TestExportRefusesHidden(t *testing.T) {
	const tail = " holds hidden characters, so nobody could open this file. Type its text again."
	// Each makes the configuration with bad in one text of one item.
	type items struct {
		c     model.Config
		label *string
	}
	fresh := func() items {
		c := config(t, []model.Macro{{ID: "m", Name: "Build", Icon: model.Icon{Type: model.IconAuto},
			Steps: model.List[model.Step]{{Type: model.StepShell, Script: "make"}}}},
			model.Page{ID: "p", Name: "Web", Kind: model.PageKeys, Keys: model.List[model.Key]{
				key("k1", 0, "Deploy", model.Action{Type: model.ActClipboard, Text: "fine"}),
				key("k2", 1, "Tests", model.Action{Type: model.ActMacro, Macro: "m"}),
				key("k3", 2, "Ask", model.Action{Type: model.ActClaudePrompt, Prompt: "pr"}),
			}})
		return items{c: c, label: &c.Profiles[0].Pages[0].Keys[0].Label}
	}
	places := []struct {
		name, want string
		put        func(x items, bad string)
	}{
		{"a text of a key", `The key "Deploy"`, func(x items, bad string) {
			x.c.Profiles[0].Pages[0].Keys[0].Action.Text = bad
		}},
		{"a command of a key", `The key "Deploy"`, func(x items, bad string) {
			x.c.Profiles[0].Pages[0].Keys[0].Action = model.Action{Type: model.ActWidgetScript, Script: bad}
		}},
		{"a shortcut of a key", `The key "Deploy"`, func(x items, bad string) {
			x.c.Profiles[0].Pages[0].Keys[0].Action = model.Action{Type: model.ActShortcut, Name: bad}
		}},
		{"a key without a label", `A key on the page "Web"`, func(x items, bad string) {
			*x.label = ""
			x.c.Profiles[0].Pages[0].Keys[0].Action.Text = bad
		}},
		{"a key with a label of blanks", `A key on the page "Web"`, func(x items, bad string) {
			*x.label = "  "
			x.c.Profiles[0].Pages[0].Keys[0].Action.Text = bad
		}},
		{"a key with hidden characters in its label", `A key on the page "Web"`, func(x items, bad string) {
			*x.label = "Dep\u200Bloy"
			x.c.Profiles[0].Pages[0].Keys[0].Action.Text = bad
		}},
		{"a step of a macro", `The macro "Build"`, func(x items, bad string) {
			x.c.Macros[0].Steps[0].Script = bad
		}},
		{"the icon of a macro", `The macro "Build"`, func(x items, bad string) {
			x.c.Macros[0].Icon = model.Icon{Type: model.IconApp, Value: bad}
		}},
		{"a prompt", `The prompt "Fix"`, func(x items, bad string) {
			x.c.Prompts[0].Text = bad
		}},
	}
	for _, place := range places {
		for name, bad := range map[string]string{
			"a lone return": "a\rb", "two returns and a break": "a\r\r\nb",
			"a zero-width space": "a\u200Bb", "a selector": "a\U000E0101",
		} {
			x := fresh()
			place.put(x, bad)
			if err := store.Validate(x.c); err != nil {
				t.Fatal(err)
			}
			f, err := Export(x.c, model.TemplateExport{Profile: "main", Pages: model.List[string]{"p"}, Name: "T"})
			if err == nil || err.Error() != place.want+tail {
				t.Errorf("%s, %s: %v", name, place.name, err)
			}
			if f.Text != "" || f.Notes != nil || f.LeftOut != nil {
				t.Errorf("%s, %s: refused, but gave %+v", name, place.name, f)
			}
		}
	}
	// A label is neither run nor sent.
	x := fresh()
	*x.label = "Dep\u200Bloy"
	mustRead(t, mustExport(t, x.c, "p").Text)
}

func TestExportSaysLeftOut(t *testing.T) {
	stays := key("k0", 0, "", model.Action{Type: model.ActSystem, Op: model.OpLock})
	toPage := key("k1", 1, "", model.Action{Type: model.ActPage, Page: "q"})
	toProfile := key("k2", 2, "", model.Action{Type: model.ActProfile, Profile: "main"})
	const one = "1 key leads to a page or profile that isn't in this template, and is left out."
	const two = "2 keys lead to a page or profile that isn't in this template, and are left out."
	for _, c := range []struct {
		name  string
		keys  []model.Key
		pages []string
		want  string
	}{
		{"none", []model.Key{stays}, []string{"p"}, `[]`},
		{"one to a page", []model.Key{stays, toPage}, []string{"p"}, `["` + one + `"]`},
		{"one to a profile", []model.Key{toProfile}, []string{"p"}, `["` + one + `"]`},
		{"both", []model.Key{stays, toPage, toProfile}, []string{"p"}, `["` + two + `"]`},
		{"a page that is chosen", []model.Key{toPage}, []string{"p", "q"}, `[]`},
	} {
		f := mustExport(t, config(t, nil, keysPage("p", c.keys...), keysPage("q")), c.pages...)
		data, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(f.LeftOut)
		if string(got) != c.want || !strings.Contains(string(data), `"leftOut":`+c.want) {
			t.Errorf("%s: %s", c.name, got)
		}
	}
}

func TestUnknownIcons(t *testing.T) {
	const one = "1 symbol isn't known here. The usual one is shown instead."
	const two = "2 symbols aren't known here. The usual ones are shown instead."
	const known = `{"type":"symbol","value":"test"}`
	auto := model.Icon{Type: model.IconAuto}
	keyWith := func(slot int, icon string) string {
		return strings.Replace(key1(slot, `{"type":"system","op":"lock"}`), `{"type":"auto"}`, icon, 1)
	}
	macroWith := func(icon string) string {
		return strings.Replace(macro1(""), `{"type":"auto"}`, icon, 1)
	}
	for name, icon := range map[string]string{
		"an unknown symbol":                     `{"type":"symbol","value":"rocket"}`,
		"an unknown type":                       `{"type":"picture","value":"x"}`,
		"an unknown type without a value":       `{"type":"glyph"}`,
		"a new form of the value":               `{"type":"picture","value":{"data":"x"}}`,
		"an unknown field":                      `{"type":"auto","tint":1}`,
		"an unknown field of a symbol":          `{"type":"symbol","value":"test","tint":1}`,
		"a capital":                             `{"Type":"auto"}`,
		"a value of a new form with a new name": `{"type":"symbol","value":["a"],"set":2}`,
	} {
		parts, err := Read([]byte(file1(keyWith(0, icon), "", macroWith(known))))
		if err != nil || parts.Pages[0].Keys[0].Icon != auto || !slices.Equal(parts.LeftOut, []string{one}) {
			t.Errorf("%s on a key: %v %+v", name, err, parts)
		}
		parts, err = Read([]byte(file1(keyWith(0, known), "", macroWith(icon))))
		if err != nil || len(parts.Macros) != 1 || parts.Macros[0].Icon != auto || !slices.Equal(parts.LeftOut, []string{one}) {
			t.Errorf("%s on a macro: %v %+v", name, err, parts)
		}
		parts, err = Read([]byte(file1(keyWith(0, icon), "", macroWith(icon))))
		if err != nil || !slices.Equal(parts.LeftOut, []string{two}) {
			t.Errorf("%s on both: %v %+v", name, err, parts)
		}
		if err == nil {
			if invalid := store.Validate(added(parts, true, true)); invalid != nil {
				t.Errorf("%s: %v", name, invalid)
			}
		}
	}

	// Only what is taken is counted: not the icon of a key or macro that is left
	// out. Its sentence comes after that of the keys.
	bad := `{"type":"symbol","value":"rocket"}`
	left := strings.Replace(macroWith(bad), `"steps":[]`, `"steps":[{"type":"teleport"}]`, 1)
	parts := mustRead(t, file1(
		strings.Replace(keyWith(0, bad), `"type":"system"`, `"type":"teleport"`, 1)+","+
			strings.Replace(keyWith(1, bad), `{"type":"system","op":"lock"}`, `{"type":"macro","macro":"macro1"}`, 1)+","+
			keyWith(2, bad), "", left))
	want := []string{"2 keys need a newer version and are left out.", one}
	if !slices.Equal(parts.LeftOut, want) || len(parts.Macros) != 0 || parts.Pages[0].Keys[0].Icon != auto {
		t.Errorf("%+v", parts)
	}

	// The app of an icon that is not known is not named.
	parts = mustRead(t, file1(keyWith(0, `{"type":"app","value":"com.example.app","tint":1}`), "", ""))
	if len(parts.Apps) != 0 {
		t.Errorf("%v", parts.Apps)
	}
}

func TestUnknownOperations(t *testing.T) {
	const one = "1 key needs a newer version and is left out."
	// In a key.
	parts := mustRead(t, file1(key1(0, `{"type":"system","op":"sleep"}`)+","+key1(1, `{"type":"system","op":"lock"}`), "", ""))
	if keys := parts.Pages[0].Keys; len(keys) != 1 || keys[0].Slot != free(1) || !slices.Equal(parts.LeftOut, []string{one}) {
		t.Errorf("%+v", parts)
	}
	// In a step: the macro goes, and with it its keys.
	parts = mustRead(t, file1(key1(0, `{"type":"macro","macro":"macro1"}`), "",
		macro1(`{"type":"shell","script":"make"},{"type":"system","op":"sleep"}`)))
	if len(parts.Pages[0].Keys) != 0 || len(parts.Macros) != 0 || !slices.Equal(parts.LeftOut, []string{one}) {
		t.Errorf("%+v", parts)
	}
	// Every operation of the model is known.
	for _, op := range []string{model.OpVolumeUp, model.OpVolumeDown, model.OpVolumeMute, model.OpMicMute, model.OpLock,
		model.OpMediaPlay, model.OpMediaNext, model.OpMediaBack} {
		parts := mustRead(t, file1(key1(0, `{"type":"system","op":"`+op+`"}`), "", ""))
		if len(parts.Pages[0].Keys) != 1 {
			t.Errorf("%s: %+v", op, parts)
		}
	}
}

// FuzzExport: whatever Export makes, Read accepts; and it refuses only what
// holds a hidden character.
func FuzzExport(f *testing.F) {
	for _, texts := range []map[string]string{emojiTexts, hiddenTexts} {
		for _, s := range texts {
			f.Add(s, s, s, s, s)
		}
	}
	f.Add("one\r\ntwo", "echo ${project.path}", "https://example.com/?a=1&b=<2>", testHome+"/work", "Deploy")
	f.Add("a\r\r\nb", "\x00", "mailto:a@b.c", "/x\r\ny", "")
	f.Add("-x", "\xff", "x:y", "", "\U0001F469\u200D\U0001F4BB")
	f.Fuzz(func(t *testing.T, text, script, address, path, label string) {
		if r := []rune(label); len(r) > 40 {
			label = string(r[:40])
		}
		// Most texts should make a valid configuration, or little is tried.
		if text == "" {
			text = "x"
		}
		if script == "" {
			script = "x"
		}
		address = "https://example.com/" + address
		c := store.DefaultConfig(nil, false)
		c.Projects = model.List[model.Project]{{ID: "pj", Name: "P", Path: "/p"}}
		c.Prompts = model.List[model.Prompt]{{ID: "pr", Name: "Fix", Text: text}}
		c.Macros = model.List[model.Macro]{{ID: "m", Name: "M", Project: "pj", Icon: model.Icon{Type: model.IconAuto},
			Steps: model.List[model.Step]{
				{Type: model.StepShell, Script: script, Cwd: "/" + path},
				{Type: model.StepClipboard, Text: text},
				{Type: model.StepClaudeNew, Project: "pj", Mode: model.ModeTerminal, Prompt: text},
				{Type: model.StepShortcut, Name: script},
				{Type: model.StepURLOpen, URL: address},
				{Type: model.StepPathOpen, Path: "~/" + path},
			}}}
		c.Profiles[0].Pages = model.List[model.Page]{keysPage("p",
			key("k1", 0, label, model.Action{Type: model.ActClipboard, Text: text}),
			key("k2", 1, label, model.Action{Type: model.ActWidgetScript, Script: script}),
			key("k3", 2, label, model.Action{Type: model.ActClaudeNew, Project: "pj", Mode: model.ModeBackground, Prompt: text}),
			key("k4", 3, label, model.Action{Type: model.ActShortcut, Name: script}),
			key("k5", 4, label, model.Action{Type: model.ActURL, URL: address}),
			key("k6", 5, label, model.Action{Type: model.ActApp, App: "com.example.a"}),
			key("k7", 6, label, model.Action{Type: model.ActMacro, Macro: "m"}),
			key("k8", 7, label, model.Action{Type: model.ActClaudePrompt, Prompt: "pr"}),
		)}

		// As the configuration is kept: as JSON, which is UTF-8.
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var kept model.Config
		if err := json.Unmarshal(data, &kept); err != nil {
			t.Fatal(err)
		}
		if store.Validate(kept) != nil {
			t.Skip()
		}

		// What the file may not hold, of what is in it.
		step := kept.Macros[0].Steps
		bad := slices.ContainsFunc([]string{
			lf(kept.Prompts[0].Text), lf(step[0].Script), step[0].Cwd, step[3].Name, step[4].URL, step[5].Path,
		}, hasHidden)

		out, err := Export(kept, model.TemplateExport{Profile: "main", Pages: model.List[string]{"p"}, Name: "T"})
		if err != nil {
			if err == errTooLarge || bad && strings.HasSuffix(err.Error(), "holds hidden characters, so nobody could open this file. Type its text again.") {
				return
			}
			t.Fatalf("refused, hidden %v: %v", bad, err)
		}
		if bad {
			t.Fatalf("made with hidden characters:\n%s", out.Text)
		}
		parts, err := Read([]byte(out.Text))
		if err != nil {
			t.Fatalf("made, but not read: %v\n%s", err, out.Text)
		}
		if len(parts.LeftOut) != 0 || len(parts.Pages[0].Keys) != 8 ||
			parts.Prompts[0].Text != lf(kept.Prompts[0].Text) ||
			parts.Macros[0].Steps[0].Script != lf(step[0].Script) {
			t.Fatalf("read differently: %+v", parts)
		}
		if invalid := store.Validate(added(parts, true, true)); invalid != nil {
			t.Fatal(invalid)
		}
	})
}
