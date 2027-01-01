package httpd

// Keys that type and press shortcuts, spec 75 and 91.3. Everything here runs on
// the fake platform: no key is sent and nothing asks for a permission.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/platform"
)

const (
	msgNoInput   = "Not allowed on this Mac"
	msgEncrypted = "Needs an encrypted connection"
)

// inputRig is a rig whose first page holds a shortcut, a text, a media key and a
// macro with a media step, with the switch on. Its fake follows the switch of
// the configuration, as the program's does.
type inputRig struct {
	*rig
	encrypted bool // requests come through the private connection
	rid       int
}

func newInputRig(t *testing.T, encrypted bool, options ...setup) *inputRig {
	t.Helper()
	if encrypted {
		options = append(options, with(&fakePrivate{host: tailHost}))
	}
	r := &inputRig{rig: newRig(t, options...), encrypted: encrypted}
	r.fake.SetInputOn(func() bool {
		config, _ := r.store.Config()
		return config.Settings.Input.On
	})
	r.change(func(c *model.Config) {
		c.Settings.Input.On = true
		c.Macros = append(c.Macros, model.Macro{ID: "m_media", Name: "Media", Icon: model.Icon{Type: model.IconAuto},
			Steps: model.List[model.Step]{{Type: model.StepSystem, Op: model.OpMediaNext}}})
		key := func(id string, slot int, action model.Action) model.Key {
			return model.Key{ID: id, Slot: slot, W: 1, H: 1, Icon: model.Icon{Type: model.IconAuto}, Action: action}
		}
		c.Profiles[0].Pages[0].Keys = model.List[model.Key]{
			key("k_in_keys", 2, model.Action{Type: model.ActInputKeys, Keys: "cmd+p"}),
			key("k_in_text", 3, model.Action{Type: model.ActInputText, Text: "x", App: model.AnyApp}),
			key("k_in_play", 4, model.Action{Type: model.ActSystem, Op: model.OpMediaPlay}),
			key("k_in_macro", 5, model.Action{Type: model.ActMacro, Macro: "m_media"}),
		}
	})
	return r
}

// request is a signed request of the phone over the rig's connection.
func (r *inputRig) request(d device, method, target, body string) *http.Request {
	if r.encrypted {
		return signedProxy(d, method, target, body)
	}
	return signed(d, method, target, body)
}

func (r *inputRig) press(d device, keyID string) *httptest.ResponseRecorder {
	r.rid++
	body := `{"rid":"in` + strconv.Itoa(r.rid) + `","keyId":"` + keyID + `","held":true}`
	return serve(r.phone, r.request(d, http.MethodPost, "/api/press", body))
}

// run waits for the run of the media macro to end and returns it.
func (r *inputRig) run() model.Run {
	r.t.Helper()
	var run model.Run
	until(r.t, "the run of m_media ends", func() bool {
		for _, candidate := range r.macros.Runs() {
			if candidate.MacroID == "m_media" && candidate.Status != model.RunRunning {
				run = candidate
				return true
			}
		}
		return false
	})
	return run
}

// Rule 101: nothing is sent without the switch, the permission, the right and,
// for shortcuts and text, an encrypted connection. Media keys and the media steps
// of macros need no encryption (spec 75.1).
func TestRule101(t *testing.T) {
	targets := []struct {
		name, key, need, method string
		args                    []any
	}{
		{"a shortcut", "k_in_keys", model.MayType, "SendKeys", []any{"cmd+p", ""}},
		{"a text", "k_in_text", model.MayType, "SendText", []any{"x", false, model.AnyApp}},
		{"a media key", "k_in_play", model.MayKeys, "SendMedia", []any{model.OpMediaPlay}},
		{"a media step", "k_in_macro", model.MayMacros, "SendMedia", []any{model.OpMediaNext}},
	}
	yesNo := []bool{false, true}
	for _, encrypted := range yesNo {
		r := newInputRig(t, encrypted)
		for _, target := range targets {
			for _, on := range yesNo {
				for _, allowed := range yesNo {
					for _, right := range yesNo {
						what := target.name + ": encrypted " + strconv.FormatBool(encrypted) + ", switch " +
							strconv.FormatBool(on) + ", permission " + strconv.FormatBool(allowed) +
							", right " + strconv.FormatBool(right)
						// The phone has the one right that is needed, or all others.
						may := []string{target.need}
						if !right {
							may = without(model.Rights(), target.need)
						}
						d := r.addPhone("Phone", may...)
						r.change(func(c *model.Config) { c.Settings.Input.On = on })
						r.fake.SetCanInput(allowed)
						r.fake.Reset()

						w := r.press(d, target.key)
						answer := strings.TrimSpace(w.Body.String())
						want := func(status int, code, message string) {
							t.Helper()
							if w.Code != status {
								t.Errorf("%s: %d %s, want %d %q", what, w.Code, answer, status, message)
								return
							}
							if got := decode[model.ErrorResponse](t, w); got.Error != code || got.Message != message {
								t.Errorf("%s: %s, want %q %q", what, answer, code, message)
							}
						}
						sent := false
						switch {
						case !right:
							want(http.StatusForbidden, model.ErrForbidden, msgForbidden)
						case target.need == model.MayType && !encrypted:
							want(http.StatusForbidden, model.ErrForbidden, msgEncrypted)
						case target.key == "k_in_macro":
							if w.Code != http.StatusOK || !strings.Contains(answer, `"status":"started"`) {
								t.Errorf("%s: %d %s", what, w.Code, answer)
								break
							}
							run := r.run()
							sent = on && allowed
							if sent && (run.Status != model.RunOK || run.Error != "") {
								t.Errorf("%s: the run %+v", what, run)
							}
							if !sent && (run.Status != model.RunFailed || run.Error != msgNoInput) {
								t.Errorf("%s: the run %+v, want %q", what, run, msgNoInput)
							}
						case !on || !allowed:
							want(http.StatusInternalServerError, model.ErrFailed, msgNoInput)
						default:
							sent = true
							if w.Code != http.StatusOK {
								t.Errorf("%s: %d %s", what, w.Code, answer)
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
}

// The editor's answer says each part, and "asked" from the one request that
// asks on.
func TestInputStatus(t *testing.T) {
	r := newInputRig(t, false)
	status := func() model.InputStatus {
		t.Helper()
		w := r.editor("GET", "/admin/input", "")
		wantOK(t, w)
		return decode[model.InputStatus](t, w)
	}
	r.change(func(c *model.Config) { c.Settings.Input.On = false })
	r.fake.SetCanInput(false)
	r.fake.SetInputInfo(platform.InputInfo{Pane: "Device Control and Data Access"})
	if got, want := status(), (model.InputStatus{Pane: "Device Control and Data Access"}); got != want {
		t.Errorf("status = %+v, want %+v", got, want)
	}
	wantError(t, r.editor("POST", "/admin/input/ask", ""), http.StatusConflict, model.ErrConflict, "Turn this on first")
	if status().Asked || len(r.fake.Calls()) != 0 {
		t.Errorf("asked with the switch off: %v", r.fake.Calls())
	}

	r.change(func(c *model.Config) { c.Settings.Input.On = true })
	r.fake.SetInputInfo(platform.InputInfo{Pane: "Accessibility", Stable: true, App: true})
	want := model.InputStatus{On: true, Pane: "Accessibility", Stable: true, App: true}
	if got := status(); got != want {
		t.Errorf("status = %+v, want %+v", got, want)
	}
	w := r.editor("POST", "/admin/input/ask", "")
	wantOK(t, w)
	want.Asked = true
	if got := decode[model.InputStatus](t, w); got != want || status() != want {
		t.Errorf("after asking: %+v, then %+v, want %+v", got, status(), want)
	}
	if calls := r.fake.CallsTo("AskInput"); len(calls) != 1 {
		t.Errorf("asked %d times", len(calls))
	}
	r.fake.SetCanInput(true)
	want.Allowed = true
	if got := status(); got != want {
		t.Errorf("allowed: %+v, want %+v", got, want)
	}
}

// Each reason why nothing is sent is the text on the key, of a press and of a
// macro's step (spec 75.3).
func TestInputErrorTexts(t *testing.T) {
	r := newInputRig(t, true)
	all := []platform.InputError{
		platform.ErrInputNotAllowed, platform.ErrInputPassword, platform.ErrInputLocked, platform.ErrInputHeld,
		platform.ErrInputStopped, platform.ErrInputNoKey, platform.ErrInputBusy, platform.ErrInputFailed,
		platform.ErrInputKeys, platform.ErrInputText, platform.ErrInputApp, platform.ErrInputMedia,
		platform.OnlyIn("iTerm"), platform.OnlyIn(""),
	}
	keys := []struct{ id, method string }{{"k_in_keys", "SendKeys"}, {"k_in_text", "SendText"}, {"k_in_play", "SendMedia"}}
	d := r.addPhone("Phone", model.Rights()...)
	for _, sentinel := range all {
		for _, key := range keys {
			r.fake.Fail(key.method, sentinel)
			// Each press is of a phone of its own, so that none is told it is too
			// quick.
			d = r.addPhone("Phone", model.Rights()...)
			wantError(t, r.press(d, key.id), http.StatusInternalServerError, model.ErrFailed, sentinel.Error())
		}
		wantOK(t, r.press(r.addPhone("Phone", model.Rights()...), "k_in_macro"))
		if run := r.run(); run.Status != model.RunFailed || run.Error != sentinel.Error() {
			t.Errorf("the step: %+v, want %q", run, sentinel)
		}
		for _, key := range keys {
			r.fake.Fail(key.method, nil)
		}
	}

	// The texts that the fake gives itself: another app in front.
	r.change(func(c *model.Config) {
		c.Profiles[0].Pages[0].Keys[0].Action.App = "com.googlecode.iterm2"
		c.Profiles[0].Pages[0].Keys[1].Action.App = "com.apple.TextEdit"
	})
	d = r.addPhone("Phone", model.Rights()...)
	wantError(t, r.press(d, "k_in_keys"), http.StatusInternalServerError, model.ErrFailed, "Only in iTerm")
	wantError(t, r.press(d, "k_in_text"), http.StatusInternalServerError, model.ErrFailed, "Only in TextEdit")
	// An app this Mac doesn't have is not named.
	r.change(func(c *model.Config) {
		c.Profiles[0].Pages[0].Keys[0].Action.App = "com.example.none"
		c.Profiles[0].Pages[0].Keys[1].Action.App = "com.example.none"
	})
	d = r.addPhone("Phone", model.Rights()...)
	for _, key := range []string{"k_in_keys", "k_in_text"} {
		wantError(t, r.press(d, key), http.StatusInternalServerError, model.ErrFailed, "App not found")
	}
}

// Rule 100: nothing asks for the permission but the button in the editor.
func TestRule100(t *testing.T) {
	t.Run("no other request asks", rule100Requests)
	t.Run("one place names the request", rule100Code)
}

// Every route of the editor but the button's, every route of the phones and
// every press, without the permission, over both kinds of connection.
func rule100Requests(t *testing.T) {
	const button = "POST /admin/input/ask"
	for _, encrypted := range []bool{false, true} {
		r := newInputRig(t, encrypted)
		r.fake.SetCanInput(false)
		config, _ := r.store.Config()

		if _, ok := r.admin.routes[button]; !ok {
			t.Fatalf("there is no route %s", button)
		}
		for route := range r.admin.routes {
			method, path, _ := strings.Cut(route, " ")
			if route == button {
				continue
			}
			body := "{}"
			if method == http.MethodGet {
				body = ""
			}
			r.editor(method, path, body)
		}
		r.editor("PATCH", "/admin/devices/d_1", `{"name":"x"}`)
		r.editor("DELETE", "/admin/devices/d_1", "")
		serve(r.admin, adminRequest("POST", "/admin/login", `{"code":"x"}`))
		serve(r.admin, adminRequest("POST", "/admin/open", ""))
		hook := adminRequest("POST", "/hook/v1/Stop", `{"session_id":"s","cwd":"/tmp","hook_event_name":"Stop"}`)
		hook.Header.Set("X-Deck-Hook", r.store.HookToken())
		serve(r.admin, hook)

		for _, route := range phoneAPI {
			if route.path == "/api/events" {
				continue // below
			}
			d := r.addPhone("Phone", model.Rights()...)
			serve(r.phone, r.request(d, route.method, route.path, route.body))
		}
		// The stream, which tells the hello.
		if !encrypted {
			openStream(t, server(t, r.phone), r.addPhone("Watcher", model.Rights()...)).ready(t).stop()
		}

		pressed := 0
		for _, profile := range config.Profiles {
			for _, page := range profile.Pages {
				for _, key := range page.Keys {
					d := r.addPhone("Phone", model.Rights()...)
					r.press(d, key.ID)
					pressed++
				}
			}
		}
		if pressed < 10 {
			t.Fatalf("only %d keys", pressed)
		}
		if calls := r.fake.CallsTo("AskInput"); len(calls) != 0 {
			t.Errorf("encrypted %v: asked %d times", encrypted, len(calls))
		}
	}
}

// One C function names the request of macOS, only internal/native names what
// calls it, and only the editor's button calls AskInput.
func rule100Code(t *testing.T) {
	const (
		request = "CGRequestPostEventAccess"
		pkg     = "deck/internal/osx/input"
		own     = "internal/osx/input/" // the package itself
	)
	var requests, wrappers, asks, buttons []string
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || strings.HasSuffix(path, "_test.go") {
				return err
			}
			name := strings.TrimPrefix(filepath.ToSlash(path), "../../")
			switch filepath.Ext(path) {
			case ".c", ".h", ".m":
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				function := ""
				for _, line := range strings.Split(string(data), "\n") {
					code, _, _ := strings.Cut(line, "//")
					if code != "" && code[0] != ' ' && code[0] != '\t' && strings.Contains(code, "(") {
						function, _, _ = strings.Cut(code, "(")
					}
					for range strings.Count(code, request) {
						requests = append(requests, name+": "+function)
					}
				}
			case ".go":
				set := token.NewFileSet()
				file, err := parser.ParseFile(set, path, nil, parser.ParseComments)
				if err != nil {
					return err
				}
				// A preamble of cgo is a comment, and could name it too.
				for _, group := range file.Comments {
					if strings.Contains(group.Text(), request+"(") {
						requests = append(requests, name+": a comment")
					}
				}
				local := ""
				for _, imported := range file.Imports {
					if imported.Path.Value == strconv.Quote(pkg) {
						local = "input"
						if imported.Name != nil {
							local = imported.Name.Name
						}
					}
				}
				for _, decl := range file.Decls {
					function := ""
					if f, ok := decl.(*ast.FuncDecl); ok {
						function = f.Name.Name
					}
					ast.Inspect(decl, func(n ast.Node) bool {
						switch n := n.(type) {
						case *ast.SelectorExpr:
							x, _ := n.X.(*ast.Ident)
							switch {
							case x != nil && x.Name == "C" && n.Sel.Name == "deckInputAsk":
								wrappers = append(wrappers, name+": "+function)
							case x != nil && local != "" && x.Name == local && n.Sel.Name == "Ask":
								asks = append(asks, name+": "+function)
							case n.Sel.Name == "AskInput":
								buttons = append(buttons, name+": "+function)
							}
						case *ast.CallExpr:
							if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "Ask" && strings.HasPrefix(name, own) {
								asks = append(asks, name+": "+function)
							}
						}
						return true
					})
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		what string
		got  []string
		want string
	}{
		{request + " stands in", requests, "internal/osx/input/input_darwin.m: void deckInputAsk"},
		{"C.deckInputAsk is called in", wrappers, "internal/osx/input/input_darwin.go: Ask"},
		{"input.Ask is named in", asks, "internal/native/native_darwin.go: AskInput"},
		{"AskInput is named in", buttons, "internal/httpd/input.go: askInput"},
	} {
		if !slices.Equal(c.got, []string{c.want}) {
			t.Errorf("%s %q, want only %q", c.what, c.got, c.want)
		}
	}
}
