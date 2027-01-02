package template

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/brand"
	"deck/internal/model"
	"deck/internal/store"
)

const (
	tooLarge = "This file is too large for a template."
	notOne   = "This isn't a template."
	newer    = "This template needs a newer version of " + brand.Name + "."
	damaged  = "This template is damaged."
	hiddenIn = "This template holds hidden characters, so it isn't opened."
	at       = "This template is damaged: "
)

// wrongFiles are files that are not right, each with why it is refused.
func wrongFiles(t testing.TB) []struct{ name, text, want string } {
	change := func(old, new string) string { return with(t, old, new) }
	oneKey := func(action string) string { return file1(key1(0, action), "", "") }
	step := func(s string) string {
		return file1(key1(0, `{"type":"macro","macro":"macro1"}`), "", macro1(s))
	}
	repeated := func(n int, f func(i int) string) string {
		var s []string
		for i := range n {
			s = append(s, f(i))
		}
		return strings.Join(s, ",")
	}
	long := strings.Repeat("x", 41)
	// scripts is a page of n script keys.
	scripts := func(id string, n int) string {
		var keys []string
		for i := range n {
			keys = append(keys, key1(i, `{"type":"widget.script","script":"date"}`))
		}
		return page1(id, id, keys...)
	}
	return []struct{ name, text, want string }{
		{"over 256 KiB", change(`"Web work"`, `"Web work"`+strings.Repeat(" ", maxBytes)), tooLarge},
		{"nothing", "", notOne},
		{"words", "a template", notOne},
		{"cut off", example[:len(example)/2], notOne},
		{"two values", example + "{}", notOne},
		{"a list", "[" + example + "]", notOne},
		{"null", "null", notOne},
		{"not UTF-8", change("Web work", "Web \xff"), notOne},
		{"a byte order mark", "\ufeff" + example, notOne},
		{"nested very deeply", strings.Repeat("[", 100000), notOne},
		{"no kind", change(`"kind": "deck-template",`, ""), notOne},
		{"another kind", change(`"deck-template"`, `"deck-layout"`), notOne},
		{"a kind that is no text", change(`"deck-template"`, `1`), notOne},
		{"Kind with a capital", change(`"kind": "deck-template"`, `"Kind": "deck-template"`), notOne},
		{"format 3", change(`"format": 2`, `"format": 3`), newer},
		{"a newer format with more in it", change(`"format": 2`, `"format": 7, "layers": []`), newer},
		{"a huge format", change(`"format": 2`, `"format": 1e999`), newer},
		{"no format", change(`"format": 2,`, ""), damaged},
		{"format as text", change(`"format": 2`, `"format": "2"`), damaged},
		{"format 0", change(`"format": 2`, `"format": 0`), damaged},
		{"format 1", change(`"format": 2`, `"format": 1`), damaged},
		{"an unknown field at the top", change(`"format": 2,`, `"format": 2, "settings": {},`), damaged},
		{"off at the top", change(`"format": 2,`, `"format": 2, "off": false,`), damaged},
		{"a capital at the top", change(`"name": "Web work"`, `"Name": "Web work"`), damaged},
		{"the folder of a project", change(`"name": "Project 1" }`, `"name": "Project 1", "path": "/tmp" }`), damaged},
		{"off on a prompt", change(`"id": "prompt1",`, `"id": "prompt1", "off": false,`), damaged},
		{"an unknown field of a page", change(`"kind": "keys",`, `"kind": "keys", "off": false,`), damaged},
		{"a name twice at the top", change(`"format": 2,`, `"format": 2, "name": "Other",`), damaged},
		{"a name twice in an action", change(`"script": "git log`, `"script": "true", "script": "git log`), damaged},
		{"a name twice, once escaped", change(`"script": "npm test"`, `"script": "true", "scr\u0069pt": "npm test"`), damaged},

		{"a reversing character in a command", change("npm test", "npm \u202etest"), hiddenIn},
		{"an escaped one in a script key", change("git log", `\u2066git log`), hiddenIn},
		{"a zero-width space in an address", oneKey(`{"type":"url","url":"https://exa` + "\u200b" + `mple.com"}`), hiddenIn},
		{"a return in a text", oneKey(`{"type":"clipboard","text":"rm x\r"}`), hiddenIn},
		{"a zero byte in a prompt", change("Run the test", `\u0000Run the test`), hiddenIn},
		{"a joiner in the name of a shortcut", oneKey(`{"type":"shortcut","name":"Do` + "\u200d" + `it"}`), hiddenIn},
		{"a mark in the name of an app", change(`"Google Chrome"`, `"Google\ufeff Chrome"`), hiddenIn},
		{"one in the ID of an app", change(`"com.google.Chrome": `, `"com.google.Chrome\u200b": `), hiddenIn},
		{"one in the app of a key", oneKey(`{"type":"app","app":"com.example\u200b.app"}`), hiddenIn},
		{"an escape in a path", step(`{"type":"path.open","path":"/tmp/\u001b[8m"}`), hiddenIn},
		{"a soft hyphen in a folder", step(`{"type":"shell","script":"make","cwd":"/tm\u00adp"}`), hiddenIn},
		{"tags in the prompt of a new session", oneKey(`{"type":"claude.new","project":"project1","mode":"background","prompt":"go` + "\U000E0041" + `"}`), hiddenIn},
		{"a line separator in a step's text", step(`{"type":"clipboard.set","text":"a\u2028b"}`), hiddenIn},
		{"a filler in the icon of an app", file1(strings.Replace(key1(0, `{"type":"system","op":"lock"}`),
			`{"type":"auto"}`, `{"type":"app","value":"a`+"\u3164"+`"}`, 1), "", ""), hiddenIn},
		{"one in a key that is left out", oneKey(`{"type":"teleport","script":"a\u202eb"}`), hiddenIn},
		{"one in a step of a macro that is left out", step(`{"type":"teleport"},{"type":"shell","script":"a\u202eb"}`), hiddenIn},

		{"no name", change(`"Web work"`, `""`), at + "name"},
		{"a name of blanks", change(`"Web work"`, `"  "`), at + "name"},
		{"a long name", change(`"Web work"`, `"`+long+`"`), at + "name"},
		{"a long note", change("Start, test", strings.Repeat("x", 301)), at + "note"},
		{"apps that are no names", change(`"Google Chrome"`, `1`), at + "apps"},
		{"projects that are no list", change("[\n    { \"id\": \"project1\", \"name\": \"Project 1\" }\n  ]", "1"), at + "projects"},
		{"a prompt that is no object", file1("", `1`, ""), at + "prompts[0]"},
		{"no pages", `{"kind":"deck-template","format":2,"name":"T"}`, at + "pages"},
		{"eleven pages", `{"kind":"deck-template","format":2,"name":"T","pages":[` +
			repeated(11, func(i int) string { return fmt.Sprintf(`{"id":"p%d","name":"P","kind":"keys"}`, i) }) + `]}`, at + "pages"},
		{"a page that is null", `{"kind":"deck-template","format":2,"name":"T","pages":[null]}`, at + "pages[0]"},
		{"keys that are no list", `{"kind":"deck-template","format":2,"name":"T","pages":[{"id":"p","name":"P","kind":"keys","keys":{}}]}`, at + "pages[0].keys"},
		{"a key that is no object", file1(`"key"`, "", ""), at + "pages[0].keys[0]"},
		{"a page without a name", change(`"name": "Web",`, ""), at + "pages[0].name"},
		{"a page's name that is no text", change(`"name": "Web",`, `"name": 1,`), at + "pages[0].name"},
		{"an unknown kind of page", change(`"kind": "keys"`, `"kind": "notes"`), at + "pages[0].kind"},
		{"a key on a page of sessions", change(`"kind": "keys"`, `"kind": "sessions"`), at + "pages[0].keys[0].slot"},
		{"a slot that is none", change(`"slot": 8`, `"slot": 18`), at + "pages[0].keys[3].slot"},
		{"a slot that is text", change(`"slot": 8`, `"slot": "8"`), at + "pages[0].keys[3].slot"},
		{"a key on another", change(`"slot": 3,`, `"slot": 2,`), at + "pages[0].keys[1].slot"},
		{"a key on the card's place", change(`"slot": 2,`, `"slot": 0,`), at + "pages[0].keys[0].slot"},
		{"a colour that is none", change(`"label": "Chrome",`, `"label": "Chrome", "colour": "red",`), at + "pages[0].keys[0].colour"},
		{"a colour that is no text", change(`"label": "Chrome",`, `"label": "Chrome", "colour": 1,`), at + "pages[0].keys[0].colour"},
		{"a key three wide", change(`"w": 2`, `"w": 3`), at + "pages[0].keys[2].w"},
		{"a slider one high", oneKey(`{"type":"slider.volume"}`), at + "pages[0].keys[0].h"},
		{"a long label", change(`"Chrome", "icon"`, `"`+long+`", "icon"`), at + "pages[0].keys[0].label"},
		{"an icon without its type", change(`"type": "symbol", "value": "test"`, `"type": "", "value": "test"`), at + "macros[0].icon"},
		{"a symbol icon without a symbol", change(`"value": "test"`, `"value": ""`), at + "macros[0].icon"},
		{"a symbol that is no text", change(`"value": "test"`, `"value": 1`), at + "macros[0].icon.value"},
		{"an icon that is no object", change(`{ "type": "symbol", "value": "test" }`, `"test"`), at + "macros[0].icon"},
		{"an empty operation", oneKey(`{"type":"system","op":""}`), at + "pages[0].keys[0].action.op"},
		{"an operation that is no text", oneKey(`{"type":"system","op":1}`), at + "pages[0].keys[0].action.op"},
		{"an empty operation of a step", step(`{"type":"system","op":""}`), at + "macros[0].steps[0].op"},
		{"no action", file1(`{"slot":2,"w":1,"h":1}`, "", ""), at + "pages[0].keys[0].action"},
		{"an action without a kind", oneKey(`{"app":"com.example.app"}`), at + "pages[0].keys[0].action.type"},
		{"a kind that is no text", oneKey(`{"type":2}`), at + "pages[0].keys[0].action.type"},
		{"a script address", oneKey(`{"type":"url","url":"javascript:alert(1)"}`), at + "pages[0].keys[0].action.url"},
		{"an empty text", oneKey(`{"type":"clipboard","text":""}`), at + "pages[0].keys[0].action.text"},
		{"a shortcut without keys", oneKey(`{"type":"input.keys"}`), at + "pages[0].keys[0].action.keys"},
		{"a shortcut that is a plain letter", oneKey(`{"type":"input.keys","keys":"p"}`), at + "pages[0].keys[0].action.keys"},
		{"keys that are no text", oneKey(`{"type":"input.keys","keys":["cmd","p"]}`), at + "pages[0].keys[0].action.keys"},
		{"a text that may type anywhere unsaid", oneKey(`{"type":"input.text","text":"x"}`), at + "pages[0].keys[0].action.app"},
		{"a line break without Return", oneKey(`{"type":"input.text","text":"a\nb","app":"*"}`), at + "pages[0].keys[0].action.text"},
		{"enter that is no truth value", oneKey(`{"type":"input.text","text":"x","app":"*","enter":1}`), at + "pages[0].keys[0].action.enter"},
		{"a reversing character in a typed text", oneKey(`{"type":"input.text","text":"a\u202eb","app":"*"}`), hiddenIn},
		{"a zero-width space in a shortcut", oneKey(`{"type":"input.keys","keys":"cmd+\u200b"}`), hiddenIn},
		{"a field of another kind", oneKey(`{"type":"url","url":"https://a.b","script":"rm x"}`), at + "pages[0].keys[0].action.script"},
		{"an interval that is none", oneKey(`{"type":"widget.script","script":"date","every":1}`), at + "pages[0].keys[0].action.every"},
		{"an interval that is text", oneKey(`{"type":"widget.script","script":"date","every":"30"}`), at + "pages[0].keys[0].action.every"},
		{"seventeen script keys", file1Pages(scripts("p", 14), scripts("q", 3)), at + "pages[1].keys[2].action.type"},
		{"the place in the file, after keys left out", file1(
			key1(0, `{"type":"teleport"}`)+","+key1(1, `{"type":"url","url":"data:x"}`), "", ""), at + "pages[0].keys[1].action.url"},
		{"an ID twice", file1("", "", macro1("")+","+macro1("")), at + "macros[1].id"},
		{"an ID that is none", file1("", `{"id":"A B","name":"P","text":"x"}`, ""), at + "prompts[0].id"},
		{"a page's ID twice", `{"kind":"deck-template","format":2,"name":"T","pages":[{"id":"p","name":"P","kind":"keys"},{"id":"p","name":"Q","kind":"keys"}]}`, at + "pages[1].id"},
		{"a project without a name", change(`"name": "Project 1" }`, `"name": "" }`), at + "projects[0].name"},
		{"a prompt without text", file1("", `{"id":"prompt1","name":"P","text":""}`, ""), at + "prompts[0].text"},
		{"a prompt that starts with a dash", file1("", `{"id":"prompt1","name":"P","text":"-p"}`, ""), at + "prompts[0].text"},
		{"65 macros", file1("", "", repeated(65, func(i int) string {
			return `{"id":"m` + strconv.Itoa(i) + `","name":"M","icon":{"type":"auto"},"steps":[]}`
		})), at + "macros"},
		{"31 steps", step(repeated(31, func(int) string { return `{"type":"delay","ms":1}` })), at + "macros[0].steps"},
		{"steps that are no list", file1("", "", `{"id":"m","name":"M","icon":{"type":"auto"},"steps":1}`), at + "macros[0].steps"},
		{"a step that is no object", step(`"make"`), at + "macros[0].steps[0]"},
		{"a step without a kind", step(`{"script":"make"}`), at + "macros[0].steps[0].type"},
		{"a command that is no text", step(`{"type":"shell","script":["make"]}`), at + "macros[0].steps[0].script"},
		{"an unknown placeholder", step(`{"type":"shell","script":"make","cwd":"${home}/x"}`), at + "macros[0].steps[0].cwd"},
		{"the place of a macro after one left out", file1("", "",
			`{"id":"a","name":"A","new":1},{"id":"b","name":"","icon":{"type":"auto"}}`), at + "macros[1].name"},
	}
}

func TestRule92(t *testing.T) {
	files := wrongFiles(t)
	if len(files) < 40 {
		t.Fatalf("%d files, want at least 40", len(files))
	}
	for _, f := range files {
		parts, err := Read([]byte(f.text))
		switch {
		case err == nil:
			t.Errorf("%s: read", f.name)
		case err.Error() != f.want:
			t.Errorf("%s: %q, want %q", f.name, err, f.want)
		}
		if !reflect.DeepEqual(parts, model.TemplateParts{}) {
			t.Errorf("%s: refused, but gave %+v", f.name, parts)
		}
	}
}

// A key or a step that this program doesn't know is left out, never half
// understood, and so is a key that needs what the file has not.
func TestRule92LeftOut(t *testing.T) {
	const macroKey = `{"type":"macro","macro":"macro1"}`
	make1 := `{"type":"shell","script":"make"}`
	lock := `{"type":"system","op":"lock"}`
	keyWith := func(old, new string) string {
		return strings.Replace(key1(0, `{"type":"url","url":"https://a.b"}`), old, new, 1)
	}
	byMacro := func(macro string) string { return file1(key1(0, macroKey), "", macro) }

	for _, c := range []struct{ name, text string }{
		{"a new kind of key", file1(key1(0, `{"type":"teleport","to":"mars"}`), "", "")},
		{"a new kind with a field of another form", file1(key1(0, `{"type":"teleport","script":["a"]}`), "", "")},
		{"a key for the mouse", file1(key1(0, `{"type":"input.mouse"}`), "", "")},
		{"a new field of a key", file1(keyWith(`"hold":false`, `"hold":false,"shape":"round"`), "", "")},
		{"off on a key", file1(keyWith(`"hold":false`, `"hold":false,"off":true`), "", "")},
		{"an ID on a key", file1(keyWith(`"hold":false`, `"hold":false,"id":"k1"`), "", "")},
		{"a new field of an action", file1(keyWith(`"url":"https://a.b"`, `"url":"https://a.b","in":"private"`), "", "")},
		{"a capital in an action", file1(keyWith(`"url":`, `"URL":`), "", "")},
		{"a letter that only folds to one", file1(key1(0, `{"type":"widget.script","ſcript":"date"}`), "", "")},
		{"an unknown operation of a key", file1(key1(0, `{"type":"system","op":"sleep"}`), "", "")},
		{"an unknown operation of a step", byMacro(macro1(make1 + `,{"type":"system","op":"sleep"}`))},
		{"a new kind of step", byMacro(macro1(make1 + `,{"type":"teleport"}`))},
		{"a new field of a step", byMacro(macro1(`{"type":"shell","script":"make","as":"root"}`))},
		{"a new field of a macro", byMacro(strings.Replace(macro1(make1), `"name":"M"`, `"name":"M","env":{}`, 1))},
		{"a new form of the steps", byMacro(`{"id":"macro1","name":"M","steps":{},"graph":true}`)},
		{"off on a macro", byMacro(strings.Replace(macro1(make1), `"name":"M"`, `"name":"M","off":true`, 1))},
		{"no such app", file1(key1(0, `{"type":"app","app":"com.example.other"}`), "", "")},
		{"no such macro", file1(key1(0, macroKey), "", "")},
		{"no such prompt", file1(key1(0, `{"type":"claude.prompt","prompt":"prompt9"}`), "", "")},
		{"no such page", file1(key1(0, `{"type":"page","page":"page9"}`), "", "")},
		{"a profile", file1(key1(0, `{"type":"profile","profile":"main"}`), "", "")},
		{"no such project for a session", file1(key1(0, `{"type":"claude.new","project":"project9","mode":"terminal"}`), "", "")},
		{"no such project for Git", file1(key1(0, `{"type":"widget.git","project":"project9"}`), "", "")},
		{"no such project for a script", file1(key1(0, `{"type":"widget.script","project":"project9","script":"date"}`), "", "")},
		{"no such project for a macro", byMacro(strings.Replace(macro1(make1), "project1", "project9", 1))},
		{"no such project for a step", byMacro(macro1(`{"type":"claude.new","project":"project9","mode":"terminal"}`))},
	} {
		parts, err := Read([]byte(c.text))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if len(parts.Pages[0].Keys) != 0 || len(parts.Macros) != 0 || len(parts.Projects) != 0 || len(parts.Apps) != 0 {
			t.Errorf("%s: %+v", c.name, parts)
		}
		if want := []string{"1 key needs a newer version and is left out."}; !slices.Equal(parts.LeftOut, want) {
			t.Errorf("%s: left out %q", c.name, parts.LeftOut)
		}
	}

	// Two keys of one macro with a new kind of step go with it; the rest stays.
	parts := mustRead(t, file1(
		key1(0, macroKey)+","+key1(1, lock)+","+key1(2, macroKey), prompt1, macro1(`{"type":"teleport"}`)))
	if keys := parts.Pages[0].Keys; len(keys) != 1 || keys[0].Slot != free(1) || len(parts.Macros) != 0 || len(parts.Prompts) != 1 {
		t.Errorf("%+v", parts)
	}
	if want := []string{"2 keys need a newer version and are left out."}; !slices.Equal(parts.LeftOut, want) {
		t.Errorf("left out %q", parts.LeftOut)
	}
	// Nothing left out, nothing said; and lists are lists.
	data, err := json.Marshal(mustRead(t, file1("", "", "")))
	if err != nil || strings.Contains(string(data), "null") || !strings.Contains(string(data), `"apps":{},"leftOut":[]`) {
		t.Errorf("%s, %v", data, err)
	}
	// Even when the file says null.
	mustMarshal, err := json.Marshal(mustRead(t, `{"kind":"deck-template","format":2,"name":"T","note":null,"apps":null,"macros":null,"pages":[{"id":"p","name":"P","kind":"keys","keys":null}]}`))
	if err != nil || strings.Contains(string(mustMarshal), "null") {
		t.Errorf("%s, %v", mustMarshal, err)
	}
}

// runs returns every text of parts that can run or be sent.
func runs(parts model.TemplateParts) []string {
	var out []string
	for id, name := range parts.Apps {
		out = append(out, id, name)
	}
	for _, p := range parts.Prompts {
		out = append(out, p.Text)
	}
	for _, m := range parts.Macros {
		for _, s := range m.Steps {
			out = append(out, s.App, s.Path, s.URL, s.Script, s.Cwd, s.Text, s.Name, s.Prompt)
		}
	}
	for _, p := range parts.Pages {
		for _, k := range p.Keys {
			a := k.Action
			out = append(out, a.App, a.URL, a.Text, a.Name, a.Script, a.Prompt)
		}
	}
	return out
}

func FuzzRead(f *testing.F) {
	f.Add([]byte(example))
	// A full page, and one with a large key.
	var full []string
	for n := range 14 {
		full = append(full, keyAt1("k", free(n), 1, 1, `{"type":"system","op":"lock"}`))
	}
	f.Add([]byte(file1Pages(page1("p", "P", full...), page1("q", "Q", keyAt1("a", 2, 2, 2, `{"type":"page","page":"p"}`)))))
	for _, k := range keyKinds {
		f.Add([]byte(file1(key1(0, k.action), prompt1, macro1(`{"type":"shell","script":"make"}`))))
	}
	for _, s := range stepKinds {
		f.Add([]byte(file1(key1(0, `{"type":"macro","macro":"macro1"}`), "", macro1(s))))
	}
	for _, w := range wrongFiles(f) {
		if len(w.text) < 4096 {
			f.Add([]byte(w.text))
		}
	}
	f.Fuzz(func(t *testing.T, text []byte) {
		parts, err := Read(text)
		if err != nil {
			if !reflect.DeepEqual(parts, model.TemplateParts{}) {
				t.Fatalf("refused with %v, but gave %+v", err, parts)
			}
			if m := err.Error(); !slices.Contains([]string{tooLarge, notOne, newer, damaged, hiddenIn}, m) && !strings.HasPrefix(m, at) {
				t.Fatalf("an unknown reason: %q", m)
			}
			return
		}
		for _, s := range runs(parts) {
			if hasHidden(s) {
				t.Fatalf("a hidden character in %q", s)
			}
		}
		for _, m := range parts.Macros {
			if !m.Off {
				t.Fatalf("a macro that is on: %+v", m)
			}
		}
		for _, p := range parts.Prompts {
			if !p.Off {
				t.Fatalf("a prompt that is on: %+v", p)
			}
		}
		for _, p := range parts.Pages {
			for _, k := range p.Keys {
				switch k.Action.Type {
				case model.ActApp, model.ActURL, model.ActClipboard, model.ActShortcut, model.ActClaudeNew, model.ActWidgetScript,
					model.ActInputKeys, model.ActInputText:
					if !k.Off {
						t.Fatalf("a key that is on: %+v", k)
					}
				case model.ActProfile:
					t.Fatalf("a key that can't be: %+v", k)
				}
			}
		}
		for _, choose := range []bool{true, false} {
			c := added(parts, true, choose)
			if invalid := store.Validate(c); invalid != nil {
				t.Fatalf("as a new profile: %v", invalid)
			}
			// What the editor saves is read back strictly.
			data, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			var back model.Config
			if err := model.DecodeStrict(strings.NewReader(string(data)), &back); err != nil {
				t.Fatal(err)
			}
			if len(parts.Pages) < model.MaxPages {
				if invalid := store.Validate(added(parts, false, choose)); invalid != nil {
					t.Fatalf("as pages of a profile: %v", invalid)
				}
			}
		}
	})
}
