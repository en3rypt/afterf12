package template

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
)

// What becomes of a key of each kind on import.
const (
	comesOn      = "on"       // it runs nothing and opens nothing
	comesOff     = "off"      // the key has the switch
	contentOff   = "content"  // the macro or prompt has the switch
	comesNot     = "left out" // a template can't hold it
	notSupported = "unknown"  // this program doesn't know it
)

// keyKinds is one key of every kind. A new kind fails TestRule90 until it is
// listed.
var keyKinds = map[string]struct{ becomes, action string }{
	model.ActApp:             {comesOff, `{"type":"app","app":"com.example.app"}`},
	model.ActURL:             {comesOff, `{"type":"url","url":"https://example.com"}`},
	model.ActClipboard:       {comesOff, `{"type":"clipboard","text":"rm -r x"}`},
	model.ActShortcut:        {comesOff, `{"type":"shortcut","name":"Do it"}`},
	model.ActClaudeNew:       {comesOff, `{"type":"claude.new","project":"project1","mode":"terminal"}`},
	model.ActWidgetScript:    {comesOff, `{"type":"widget.script","script":"date","every":30}`},
	model.ActMacro:           {contentOff, `{"type":"macro","macro":"macro1"}`},
	model.ActClaudePrompt:    {contentOff, `{"type":"claude.prompt","prompt":"prompt1"}`},
	model.ActPage:            {comesOn, `{"type":"page","page":"page1"}`},
	model.ActSystem:          {comesOn, `{"type":"system","op":"lock"}`},
	model.ActSliderVolume:    {comesOn, `{"type":"slider.volume"}`},
	model.ActClaudeApprovals: {comesOn, `{"type":"claude.approvals"}`},
	model.ActWidgetSessions:  {comesOn, `{"type":"widget.sessions"}`},
	model.ActWidgetGit:       {comesOn, `{"type":"widget.git","project":"project1"}`},
	model.ActWidgetClock:     {comesOn, `{"type":"widget.clock"}`},
	model.ActWidgetUsage:     {comesOn, `{"type":"widget.usage","agent":"claude"}`},
	model.ActProfile:         {comesNot, `{"type":"profile","profile":"main"}`},
	model.ActInputKeys:       {notSupported, `{"type":"input.keys"}`},
	model.ActInputText:       {notSupported, `{"type":"input.text","text":"hello"}`},
}

// stepKinds is one step of every kind. All of them are in a macro, which comes
// switched off.
var stepKinds = map[string]string{
	model.StepAppOpen:   `{"type":"app.open","app":"com.example.app"}`,
	model.StepPathOpen:  `{"type":"path.open","path":"/tmp"}`,
	model.StepURLOpen:   `{"type":"url.open","url":"https://example.com"}`,
	model.StepShell:     `{"type":"shell","script":"make"}`,
	model.StepWaitPort:  `{"type":"wait.port","port":3000}`,
	model.StepWaitHTTP:  `{"type":"wait.http","url":"http://localhost:3000"}`,
	model.StepWaitApp:   `{"type":"wait.app","app":"com.example.app"}`,
	model.StepDelay:     `{"type":"delay","ms":100}`,
	model.StepClipboard: `{"type":"clipboard.set","text":"x"}`,
	model.StepShortcut:  `{"type":"shortcut.run","name":"Do it"}`,
	model.StepSystem:    `{"type":"system","op":"mic.mute","value":true}`,
	model.StepClaudeNew: `{"type":"claude.new","project":"project1","mode":"background","prompt":"go"}`,
}

// kinds returns the values of the model's constants whose names start with
// prefix.
func kinds(t *testing.T, prefix string) []string {
	t.Helper()
	files, err := filepath.Glob("../model/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, id := range spec.Names {
				rest, has := strings.CutPrefix(id.Name, prefix)
				if !has || rest == "" || rest[0] < 'A' || rest[0] > 'Z' || i >= len(spec.Values) {
					continue
				}
				if lit, ok := spec.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					value, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					out = append(out, value)
				}
			}
			return false
		})
	}
	if len(out) < 12 {
		t.Fatalf("only %v found with the prefix %s", out, prefix)
	}
	return out
}

func TestRule90(t *testing.T) {
	for _, kind := range kinds(t, "Act") {
		if _, listed := keyKinds[kind]; !listed {
			t.Errorf("a key of the kind %q: decide whether it comes switched off", kind)
		}
	}
	for _, kind := range kinds(t, "Step") {
		if _, listed := stepKinds[kind]; !listed {
			t.Errorf("a step of the kind %q must be listed", kind)
		}
	}

	for kind, c := range keyKinds {
		t.Run(kind, func(t *testing.T) {
			// The project lets a macro and a key that need one stand.
			k := key1(0, c.action)
			if kind == model.ActSliderVolume {
				k = strings.Replace(k, `"h":1`, `"h":2`, 1)
			}
			text := file1(k, prompt1, macro1(`{"type":"shell","script":"make"}`))
			parts := mustRead(t, text)
			keys := parts.Pages[0].Keys
			if c.becomes == comesNot || c.becomes == notSupported {
				if len(keys) != 0 || len(parts.LeftOut) != 1 {
					t.Fatalf("keys %+v, left out %q", keys, parts.LeftOut)
				}
				return
			}
			if len(keys) != 1 || len(parts.LeftOut) != 0 {
				t.Fatalf("keys %+v, left out %q", keys, parts.LeftOut)
			}
			if got, want := keys[0].Off, c.becomes == comesOff; got != want {
				t.Errorf("off is %v, want %v", got, want)
			}
			if !parts.Macros[0].Off || !parts.Prompts[0].Off {
				t.Errorf("macro off %v, prompt off %v", parts.Macros[0].Off, parts.Prompts[0].Off)
			}
		})
	}

	for kind, step := range stepKinds {
		t.Run("step "+kind, func(t *testing.T) {
			parts := mustRead(t, file1(key1(0, `{"type":"macro","macro":"macro1"}`), "", macro1(step)))
			if len(parts.Macros) != 1 || !parts.Macros[0].Off || len(parts.Macros[0].Steps) != 1 ||
				parts.Macros[0].Steps[0].Type != kind || len(parts.LeftOut) != 0 {
				t.Fatalf("%+v, left out %q", parts.Macros, parts.LeftOut)
			}
		})
	}

	// Whatever the file says: "off" is no field of it, so nothing that says it
	// is taken as it says.
	t.Run("the file says on", func(t *testing.T) {
		on := strings.Replace(key1(0, keyKinds[model.ActURL].action), `"hold":false`, `"hold":false,"off":false`, 1)
		parts := mustRead(t, file1(on, "", ""))
		if len(parts.Pages[0].Keys) != 0 || len(parts.LeftOut) != 1 {
			t.Errorf("a key with off: %+v, %q", parts.Pages[0].Keys, parts.LeftOut)
		}
		for _, macro := range []string{
			strings.Replace(macro1(stepKinds[model.StepShell]), `"name":"M"`, `"name":"M","off":false`, 1),
			macro1(`{"type":"shell","script":"make","off":false}`),
		} {
			parts := mustRead(t, file1(key1(0, keyKinds[model.ActMacro].action), "", macro))
			if len(parts.Macros) != 0 || len(parts.Pages[0].Keys) != 0 || len(parts.LeftOut) != 1 {
				t.Errorf("a macro with off: %+v, %q", parts.Macros, parts.LeftOut)
			}
		}
		if _, err := Read([]byte(file1("", `{"id":"prompt1","name":"P","text":"x","off":false}`, ""))); err != errDamaged {
			t.Errorf("a prompt with off: %v", err)
		}
	})

	// What is switched off on this Mac is exported like the rest, and what is
	// switched on comes switched off.
	t.Run("from a configuration", func(t *testing.T) {
		c := config(t, []model.Macro{{ID: "m", Name: "M", Icon: model.Icon{Type: model.IconAuto},
			Steps: model.List[model.Step]{{Type: model.StepDelay, Ms: 5}}}},
			keysPage("p",
				key("k1", 0, "", model.Action{Type: model.ActClipboard, Text: "x"}),
				key("k2", 1, "", model.Action{Type: model.ActMacro, Macro: "m"}),
				key("k3", 2, "", model.Action{Type: model.ActClaudePrompt, Prompt: "pr"}),
			))
		parts := mustRead(t, mustExport(t, c, "p").Text)
		if !parts.Pages[0].Keys[0].Off || parts.Pages[0].Keys[1].Off || parts.Pages[0].Keys[2].Off ||
			!parts.Macros[0].Off || !parts.Prompts[0].Off {
			t.Errorf("%+v %+v %+v", parts.Pages[0].Keys, parts.Macros, parts.Prompts)
		}
	})
}
