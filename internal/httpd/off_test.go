package httpd

// What is switched off, spec 72.3 and rule 91. The fake platform shows what
// would have been opened or set, and no script runs here (internal/script has
// that part of the rule).

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/platform"
)

const offMessage = "Turn this on in the editor first"

// actionKinds returns every kind of key action the model names.
func actionKinds(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../model/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, id := range spec.Names {
				if !strings.HasPrefix(id.Name, "Act") || i >= len(spec.Values) {
					continue
				}
				if lit, ok := spec.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					kind, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					kinds = append(kinds, kind)
				}
			}
			return true
		})
	}
	return kinds
}

// change saves the configuration as change leaves it.
func (r *rig) change(change func(*model.Config)) {
	r.t.Helper()
	config, rev := r.store.Config()
	change(&config)
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		r.t.Fatal(err)
	}
}

func macroOf(c *model.Config, id string) *model.Macro {
	return &c.Macros[slices.IndexFunc(c.Macros, func(m model.Macro) bool { return m.ID == id })]
}

func promptOf(c *model.Config, id string) *model.Prompt {
	return &c.Prompts[slices.IndexFunc(c.Prompts, func(p model.Prompt) bool { return p.ID == id })]
}

// wantRuns waits until the runs are over and fails unless there are n.
func (r *rig) wantRuns(what string, n int) {
	r.t.Helper()
	until(r.t, "the runs end", func() bool {
		return !slices.ContainsFunc(r.macros.Runs(), func(run model.Run) bool { return run.Status == model.RunRunning })
	})
	if runs := r.macros.Runs(); len(runs) != n {
		r.t.Errorf("%s: %d runs, want %d", what, len(runs), n)
	}
}

// Rule 91: what is switched off does nothing: no press, macro, script, prompt or
// follow-up. Turned on, the same works.
func TestRule91(t *testing.T) {
	t.Run("keys", rule91Keys)
	t.Run("macros", rule91Macros)
	t.Run("prompts", rule91Prompts)
}

// Every kind of key, switched off and then on.
func rule91Keys(t *testing.T) {
	const onPhone = "This key is handled on the phone"
	// want is what a press does once the key is on: the call on the platform, or
	// "tap" for the runner of the scripts, or "" with the answer's message.
	kinds := map[string]struct {
		action  model.Action
		want    string
		message string
	}{
		model.ActApp:    {action: model.Action{App: "com.apple.Notes"}, want: "OpenApp"},
		model.ActURL:    {action: model.Action{URL: "https://example.com"}, want: "OpenURL"},
		model.ActSystem: {action: model.Action{Op: model.OpLock}, want: "Lock"},
		model.ActClipboard: {action: model.Action{Text: "npm run build"},
			want: "SetClipboard"},
		model.ActShortcut: {action: model.Action{Name: "Focus"}, want: "RunShortcut"},
		model.ActClaudeNew: {action: model.Action{Project: "web", Prompt: "Look.", Mode: model.ModeTerminal},
			want: "OpenURL"},
		model.ActWidgetScript:    {action: model.Action{Script: "echo never"}, want: "tap"},
		model.ActMacro:           {action: model.Action{Macro: "m_test"}, want: "SetClipboard"},
		model.ActSliderVolume:    {want: "SetVolume"},
		model.ActClaudePrompt:    {action: model.Action{Prompt: "pr_test"}, message: onPhone},
		model.ActClaudeApprovals: {message: onPhone},
		model.ActPage:            {action: model.Action{Page: "apps"}, message: onPhone},
		model.ActProfile:         {action: model.Action{Profile: "meeting"}, message: onPhone},
		model.ActWidgetSessions:  {message: onPhone},
		model.ActWidgetGit:       {message: onPhone},
		model.ActWidgetClock:     {message: onPhone},
		model.ActWidgetUsage:     {action: model.Action{Agent: "claude"}, message: onPhone},
		model.ActInputKeys:       {action: model.Action{Keys: "cmd+p"}, want: "SendKeys"},
		model.ActInputText:       {action: model.Action{Text: "x", App: model.AnyApp}, want: "SendText"},
	}

	all := actionKinds(t)
	if len(all) < len(kinds) {
		t.Fatalf("only %d kinds found: %v", len(all), all)
	}
	for _, kind := range all {
		c, decided := kinds[kind]
		if !decided {
			t.Errorf("%q is a new kind of key: decide what off does to it", kind)
			continue
		}
		t.Run(kind, func(t *testing.T) {
			// A shortcut and a text need the right to type, an encrypted
			// connection and the switch.
			need, _ := model.NeedOf(kind)
			typing := need == model.MayType
			var options []setup
			if typing {
				options = append(options, with(&fakePrivate{host: tailHost}))
			}
			r := newRig(t, options...)
			d := r.addDevice("Phone")
			post := r.post
			if typing {
				d = r.addPhone("Typing phone", model.MayType)
				post = func(d device, path, body string) *httptest.ResponseRecorder {
					return serve(r.phone, signedProxy(d, http.MethodPost, path, body))
				}
				r.change(func(config *model.Config) { config.Settings.Input.On = true })
			}
			c.action.Type = kind
			high := 1
			if kind == model.ActSliderVolume {
				high = 2 // a slider is two keys high
			}
			r.change(func(config *model.Config) {
				macroOf(config, "m_test").Steps = model.List[model.Step]{{Type: model.StepClipboard, Text: "ran"}}
				page := &config.Profiles[0].Pages[0]
				page.Keys = model.List[model.Key]{{ID: "k_rule91", Slot: 2, W: 1, H: high, Label: "Key",
					Icon: model.Icon{Type: model.IconAuto}, Action: c.action, Off: true}}
			})
			press := func(rid string, held bool) (string, string) {
				if kind == model.ActSliderVolume {
					return "/api/slide", `{"rid":"` + rid + `","keyId":"k_rule91","value":31}`
				}
				return "/api/press", `{"rid":"` + rid + `","keyId":"k_rule91","held":` + strconv.FormatBool(held) + `}`
			}
			r.fake.Reset()
			for i, held := range []bool{false, true} {
				path, body := press("off"+strconv.Itoa(i), held)
				wantError(t, post(d, path, body), http.StatusConflict, model.ErrConflict, offMessage)
			}
			// A key with "Hold to run" says first that it is off.
			r.change(func(config *model.Config) { config.Profiles[0].Pages[0].Keys[0].Hold = true })
			path, body := press("off-hold", false)
			wantError(t, post(d, path, body), http.StatusConflict, model.ErrConflict, offMessage)
			r.wantRuns("off", 0)
			if calls, taps := r.fake.Calls(), r.scripts.count(); len(calls) != 0 || taps != 0 {
				t.Errorf("off: calls %v, %d taps", calls, taps)
			}

			r.change(func(config *model.Config) {
				config.Profiles[0].Pages[0].Keys[0].Off = false
				config.Profiles[0].Pages[0].Keys[0].Hold = false
			})
			path, body = press("on", false)
			w := post(d, path, body)
			switch c.want {
			case "":
				wantError(t, w, http.StatusBadRequest, model.ErrInvalid, c.message)
				if calls := r.fake.Calls(); len(calls) != 0 {
					t.Errorf("calls %v", calls)
				}
			case "tap":
				wantOK(t, w)
				if taps := r.scripts.count(); taps != 1 {
					t.Errorf("%d taps", taps)
				}
			default:
				wantOK(t, w)
				until(t, c.want, func() bool { return len(r.fake.CallsTo(c.want)) == 1 })
			}
		})
	}
}

// A macro that is switched off doesn't run, by a key that is on or by the
// editor, and a key that is off doesn't run a macro that is on.
func rule91Macros(t *testing.T) {
	r := newRig(t)
	d := r.addDevice("Phone")
	// k_test runs m_test.
	r.change(func(c *model.Config) {
		m := macroOf(c, "m_test")
		m.Steps = model.List[model.Step]{{Type: model.StepClipboard, Text: "ran"}}
		m.Off = true
	})
	r.fake.Reset()
	wantError(t, r.post(d, "/api/press", `{"rid":"1","keyId":"k_test","held":true}`),
		http.StatusConflict, model.ErrConflict, offMessage)
	wantError(t, r.editor("POST", "/admin/macro/run", `{"macroId":"m_test"}`),
		http.StatusConflict, model.ErrConflict, offMessage)
	r.wantRuns("off", 0)
	if calls := r.fake.Calls(); len(calls) != 0 {
		t.Errorf("off: calls %v", calls)
	}

	r.change(func(c *model.Config) { macroOf(c, "m_test").Off = false })
	wantOK(t, r.post(d, "/api/press", `{"rid":"2","keyId":"k_test","held":false}`))
	r.wantRuns("by a key", 1)
	wantOK(t, r.editor("POST", "/admin/macro/run", `{"macroId":"m_test"}`))
	r.wantRuns("by the editor", 1) // the newer run of the macro replaces the older
	if calls := r.fake.CallsTo("SetClipboard"); len(calls) != 2 {
		t.Errorf("on: %v", calls)
	}

	// A macro that is turned off while it runs goes on to its end.
	const app = "com.example.awaited"
	r.change(func(c *model.Config) {
		macroOf(c, "m_test").Steps = model.List[model.Step]{
			{Type: model.StepWaitApp, App: app, TimeoutMs: 60000},
			{Type: model.StepClipboard, Text: "to the end"},
		}
	})
	r.fake.Reset()
	wantOK(t, r.post(d, "/api/press", `{"rid":"3","keyId":"k_test","held":false}`))
	r.change(func(c *model.Config) { macroOf(c, "m_test").Off = true })
	wantError(t, r.post(d, "/api/press", `{"rid":"4","keyId":"k_test","held":false}`),
		http.StatusConflict, model.ErrConflict, offMessage)
	if calls := r.fake.CallsTo("SetClipboard"); len(calls) != 0 {
		t.Fatalf("the macro didn't wait: %v", calls)
	}
	r.fake.SetRunning(app)
	r.wantRuns("turned off meanwhile", 1)
	if run := r.macros.Runs()[0]; run.Status != model.RunOK {
		t.Errorf("the run: %+v", run)
	}
	if calls := r.fake.CallsTo("SetClipboard"); len(calls) != 1 || calls[0].Args[0] != "to the end" {
		t.Errorf("the last step: %v", calls)
	}
}

// A prompt that is switched off is not copied and not sent, and a key that sends
// it is off too.
func rule91Prompts(t *testing.T) {
	p := newProgram(t)
	d := p.addDevice("Phone")
	p.finishedSession()
	p.fake.SetOwner(boundaryProcess, platform.App{ID: "com.apple.Terminal", Name: "Terminal"}, false)
	// k_prompt sends pr_test.
	p.change(func(c *model.Config) { promptOf(c, "pr_test").Off = true })
	wait := p.listen(boundarySession)
	p.fake.Reset()

	refused := func(what, path, extra string) {
		t.Helper()
		status, answer := p.send(d, path, extra)
		if status != http.StatusConflict || answer.Error != model.ErrConflict || answer.Message != offMessage {
			t.Errorf("%s: %d %+v", what, status, answer)
		}
	}
	follow := followBody(boundarySession, "pr_test", true)
	copyOf := `"sessionId":"` + boundarySession + `","op":"prompt","promptId":"pr_test","held":false`
	refused("a follow-up", "/api/session", follow)
	refused("a copy", "/api/session", copyOf)
	refused("the key", "/api/press", `"keyId":"k_prompt","held":false`)
	p.stillWaits("after what was refused", boundarySession, wait)
	if calls := p.fake.Calls(); len(calls) != 0 {
		t.Errorf("off: calls %v", calls)
	}
	if view := p.talk.View(boundarySession, 0); slices.ContainsFunc(view.Entries,
		func(e model.TalkEntry) bool { return strings.HasPrefix(e.Text, "Run the test suite") }) {
		t.Error("what wasn't sent is in the conversation")
	}

	// The key switched off refuses too, though its prompt is on.
	p.change(func(c *model.Config) {
		promptOf(c, "pr_test").Off = false
		c.Profiles[0].Pages[3].Keys[6].Off = true
	})
	refused("the key that is off", "/api/press", `"keyId":"k_prompt","held":false`)

	p.change(func(c *model.Config) { c.Profiles[0].Pages[3].Keys[6].Off = false })
	if status, answer := p.send(d, "/api/session", copyOf); status != http.StatusOK {
		t.Errorf("a copy: %d %+v", status, answer)
	}
	if calls := p.fake.CallsTo("SetClipboard"); len(calls) != 1 {
		t.Errorf("on: %v", calls)
	}
	if status, answer := p.send(d, "/api/session", follow); status != http.StatusOK {
		t.Errorf("a follow-up: %d %+v", status, answer)
	}
	if got, want := p.text(wait), followRead+"Run the test suite and fix failures."; got != want {
		t.Errorf("the hook got %q, want %q", got, want)
	}
}
