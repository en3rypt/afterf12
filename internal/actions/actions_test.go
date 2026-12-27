package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/platform/fake"
	"deck/internal/sessions"
	"deck/internal/store"
)

const (
	cursorID = "com.todesktop.230313mzl4w4u92"
	notesID  = "com.apple.Notes"
)

// fixture is the full configuration of the model package.
func fixture(t *testing.T) model.Config {
	t.Helper()
	data, err := os.ReadFile("../model/testdata/config/full.json")
	if err != nil {
		t.Fatal(err)
	}
	var c model.Config
	if err := model.DecodeStrict(bytes.NewReader(data), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

type rig struct {
	t         *testing.T
	actions   *Actions
	fake      *fake.Fake
	broker    *agent.Broker
	table     *sessions.Table
	macros    *macro.Engine
	runDir    string
	project   string        // an existing project folder
	cliLog    string        // what the stand-in for claude was called with
	refreshed int           // calls of Refresh
	pending   chan struct{} // an approval was added
}

// newRig sets up the actions on the fake platform with a configuration whose
// macros run nothing and whose project is a temporary folder.
// logDuration prints how long a test that runs a script took, if it fails.
func logDuration(t *testing.T) {
	start := time.Now()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("took %v", time.Since(start))
		}
	})
}

func newRig(t *testing.T) *rig {
	t.Helper()
	logDuration(t)
	r := &rig{t: t, fake: fake.New(), runDir: t.TempDir(), project: t.TempDir(), pending: make(chan struct{}, 16)}

	bin := t.TempDir()
	r.cliLog = filepath.Join(bin, "calls")
	script := filepath.Join(bin, "claude")
	body := "#!/bin/sh\necho \"$PWD|$*\" >> '" + r.cliLog + "'\n" +
		"if [ \"$1\" = --bg ]; then echo 'backgrounded · ab12cd34'; fi\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	cli := claudecli.New(script, "/usr/bin:/bin", nil)

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := fixture(t)
	c.Projects[0].Path = r.project
	c.Macros[0].Steps = model.List[model.Step]{{Type: model.StepDelay, Ms: 60000}}
	for i := 1; i < len(c.Macros); i++ {
		c.Macros[i].Steps = model.List[model.Step]{}
	}
	if _, err := st.SaveConfig(c, 1); err != nil {
		t.Fatal(err)
	}

	r.table = sessions.New(nil)
	r.broker = agent.NewBroker(agent.Options{
		Adapters: []agent.Adapter{claude.Adapter{}},
		Hold:     func(string) string { return model.HoldRace },
		OnEvent:  r.table.Apply,
		OnChange: func(items []model.Approval) {
			r.table.SetApprovals(items)
			if len(items) > 0 {
				r.pending <- struct{}{}
			}
		},
	})
	r.macros = macro.New(macro.Env{Platform: r.fake, LogDir: t.TempDir()}, nil)
	t.Cleanup(r.macros.Stop)
	r.actions = New(Deps{
		Store:    st,
		Platform: r.fake,
		Macros:   r.macros,
		Broker:   r.broker,
		CLI:      func() *claudecli.CLI { return cli },
		Sessions: r.table,
		RunDir:   r.runDir,
		Refresh:  func() { r.refreshed++ },
	})
	return r
}

func wantError(t *testing.T, err error, code, message string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want an *Error", err)
	}
	if e.Code != code || e.Message != message {
		t.Errorf("error = {%q, %q}, want {%q, %q}", e.Code, e.Message, code, message)
	}
}

func wantCalls(t *testing.T, f *fake.Fake, want ...fake.Call) {
	t.Helper()
	got := f.Calls()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

func call(method string, args ...any) fake.Call { return fake.Call{Method: method, Args: args} }

func (r *rig) cliCalls() string {
	data, err := os.ReadFile(r.cliLog)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

func TestPressTable(t *testing.T) {
	ok := model.ActionResponse{Status: "ok"}
	link := func(r *rig) string {
		return claudecli.DeepLink(r.project, "Summarize the open work in this project.")
	}
	tests := []struct {
		name  string
		key   string
		held  bool
		calls func(*rig) []fake.Call
	}{
		{"app", "k_app1", false, func(*rig) []fake.Call { return []fake.Call{call("OpenApp", notesID)} }},
		{"url", "k_url", false, func(*rig) []fake.Call { return []fake.Call{call("OpenURL", "http://localhost:3000")} }},
		{"volume up", "k_volup", false, func(*rig) []fake.Call { return []fake.Call{call("SetVolume", 44)} }},
		{"volume down", "k_voldn", false, func(*rig) []fake.Call { return []fake.Call{call("SetVolume", 32)} }},
		{"mute", "k_mute", false, func(*rig) []fake.Call { return []fake.Call{call("SetMuted", true)} }},
		{"mic", "k_mic", false, func(*rig) []fake.Call { return []fake.Call{call("SetMicMuted", true)} }},
		{"lock", "k_lock", false, func(*rig) []fake.Call { return []fake.Call{call("Lock")} }},
		{"clipboard", "k_clip", false, func(*rig) []fake.Call { return []fake.Call{call("SetClipboard", "me@example.com")} }},
		{"shortcut", "k_short", false, func(*rig) []fake.Call { return []fake.Call{call("RunShortcut", "Focus")} }},
		{"new session", "k_new", false, func(r *rig) []fake.Call { return []fake.Call{call("OpenURL", link(r))} }},
		{"held key without hold", "k_app1", true, func(*rig) []fake.Call { return []fake.Call{call("OpenApp", notesID)} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			got, err := r.actions.Press(context.Background(), tt.key, tt.held, model.FullControl())
			if err != nil || got != ok {
				t.Fatalf("Press = %+v, %v", got, err)
			}
			wantCalls(t, r.fake, tt.calls(r)...)
		})
	}

	t.Run("refused", func(t *testing.T) {
		for _, tt := range []struct {
			key, code, message string
		}{
			{"nope", model.ErrNotFound, "This key no longer exists"},
			{"k_start", model.ErrHold, "Hold to run"},
			{"k_page", model.ErrInvalid, "This key is handled on the phone"},
			{"k_prof", model.ErrInvalid, "This key is handled on the phone"},
			{"k_appr", model.ErrInvalid, "This key is handled on the phone"},
			{"k_prompt", model.ErrInvalid, "This key is handled on the phone"},
		} {
			r := newRig(t)
			_, err := r.actions.Press(context.Background(), tt.key, false, model.FullControl())
			wantError(t, err, tt.code, tt.message)
			wantCalls(t, r.fake)
			if runs := r.macros.Runs(); len(runs) != 0 {
				t.Errorf("%s: runs = %v", tt.key, runs)
			}
		}
	})

	t.Run("macro", func(t *testing.T) {
		r := newRig(t)
		got, err := r.actions.Press(context.Background(), "k_start", true, model.FullControl())
		if err != nil || got.Status != "started" || got.RunID == "" {
			t.Fatalf("Press = %+v, %v", got, err)
		}
		again, err := r.actions.Press(context.Background(), "k_start", true, model.FullControl())
		if err != nil || again != (model.ActionResponse{Status: "busy"}) {
			t.Fatalf("second Press = %+v, %v", again, err)
		}
	})

	t.Run("too many macros", func(t *testing.T) {
		r := newRig(t)
		for i := range 4 {
			m := model.Macro{ID: fmt.Sprint("m_extra", i), Steps: model.List[model.Step]{{Type: model.StepDelay, Ms: 60000}}}
			if _, err := r.macros.Start(m, nil); err != nil {
				t.Fatal(err)
			}
		}
		_, err := r.actions.Press(context.Background(), "k_start", true, model.FullControl())
		wantError(t, err, model.ErrFailed, "Too many macros running")
		if !errors.Is(err, macro.ErrTooMany) {
			t.Errorf("cause is lost: %v", err)
		}
	})

	t.Run("failures", func(t *testing.T) {
		secret := "cannot open http://localhost:3000"
		for _, tt := range []struct {
			key, method, message string
			err                  error
		}{
			{"k_app1", "OpenApp", "App not found", platform.ErrAppNotFound},
			{"k_app1", "OpenApp", "App not found", fmt.Errorf("open: %w", platform.ErrAppNotFound)},
			{"k_app1", "OpenApp", "Didn't work", errors.New("boom")},
			{"k_volup", "SetVolume", "No volume control", platform.ErrNoVolume},
			{"k_mute", "SetMuted", "No volume control", platform.ErrNoVolume},
			{"k_mic", "SetMicMuted", "No microphone", platform.ErrNoMic},
			{"k_lock", "Lock", "Not available here", platform.ErrUnsupported},
			{"k_short", "RunShortcut", "Shortcut failed", errors.New("boom")},
			{"k_short", "RunShortcut", "Not available here", platform.ErrUnsupported},
			{"k_url", "OpenURL", "Didn't work", errors.New(secret)},
			{"k_new", "OpenURL", "Didn't work", errors.New(secret)},
			{"k_clip", "SetClipboard", "Didn't work", errors.New("me@example.com")},
		} {
			r := newRig(t)
			r.fake.Fail(tt.method, tt.err)
			_, err := r.actions.Press(context.Background(), tt.key, false, model.FullControl())
			wantError(t, err, model.ErrFailed, tt.message)
			// What was passed to the system must not come back in the text
			// that gets logged.
			if strings.Contains(err.Error(), "localhost") || strings.Contains(err.Error(), "example.com") {
				t.Errorf("%s: error text repeats the input: %v", tt.key, err)
			}
			if tt.err != nil && !errors.Is(err, tt.err) {
				t.Errorf("%s: cause is lost: %v", tt.key, err)
			}
		}
	})
}

// sessionIDs are the sessions that withSessions adds.
const (
	interactive = "11111111-1111-4111-8111-111111111111"
	background  = "22222222-2222-4222-8222-222222222222"
	inCursor    = "33333333-3333-4333-8333-333333333333"
)

func (r *rig) withSessions() {
	r.table.SetRoster([]claudecli.Entry{
		{SessionID: background, ID: "ab12cd34", Kind: "background", State: "working", Cwd: r.project},
		{SessionID: interactive, PID: 100, Kind: "interactive", Status: "busy", Cwd: r.project},
		{SessionID: inCursor, PID: 200, Kind: "interactive", Status: "idle", Cwd: r.project},
	}, nil)
	r.fake.SetOwner(100, platform.App{ID: "com.googlecode.iterm2"}, false)
	r.fake.SetOwner(200, platform.App{ID: cursorID}, true)
}

func (r *rig) session(id string) model.Session {
	r.t.Helper()
	for _, s := range r.table.View() {
		if s.ID == id {
			return s
		}
	}
	r.t.Fatalf("no session %s", id)
	return model.Session{}
}

func TestSessionOps(t *testing.T) {
	ok := model.ActionResponse{Status: "ok"}
	do := func(r *rig, req model.SessionRequest) (model.ActionResponse, error) {
		return r.actions.Session(context.Background(), req, model.FullControl())
	}

	t.Run("jump to a terminal", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		got, err := do(r, model.SessionRequest{SessionID: interactive, Op: "jump"})
		if err != nil || got != ok {
			t.Fatalf("Session = %+v, %v", got, err)
		}
		wantCalls(t, r.fake, call("OpenApp", "com.googlecode.iterm2"))
	})
	t.Run("jump to an editor with its folder", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		if _, err := do(r, model.SessionRequest{SessionID: inCursor, Op: "jump"}); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, r.fake, call("OpenApp", cursorID), call("OpenPath", r.project, cursorID))
	})
	t.Run("jump to a background session", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		if _, err := do(r, model.SessionRequest{SessionID: background, Op: "jump"}); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(r.runDir, "attach-ab12cd34.command")
		wantCalls(t, r.fake, call("OpenPath", file, "com.apple.Terminal"))
		script, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(script), "attach ab12cd34") {
			t.Errorf("attach file = %q, %v", script, err)
		}
	})
	t.Run("jump without an owner", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		r.fake.Fail("OwnerApp", errors.New("boom"))
		_, err := do(r, model.SessionRequest{SessionID: interactive, Op: "jump"})
		wantError(t, err, model.ErrFailed, "Didn't work")
	})

	t.Run("stop needs a hold", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		_, err := do(r, model.SessionRequest{SessionID: interactive, Op: "stop"})
		wantError(t, err, model.ErrHold, "Hold to stop")
		if r.session(interactive).Stopping || r.broker.Stopping(interactive) {
			t.Error("the session is stopping without a hold")
		}
	})
	t.Run("stop at the next step", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		got, err := do(r, model.SessionRequest{SessionID: interactive, Op: "stop", Held: true})
		want := model.ActionResponse{Status: "ok", Message: "Stops at the next step"}
		if err != nil || got != want {
			t.Fatalf("Session = %+v, %v", got, err)
		}
		if !r.session(interactive).Stopping || !r.broker.Stopping(interactive) {
			t.Error("the session is not stopping")
		}
	})
	t.Run("stop with a prompt pending", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		body := `{"session_id":"` + interactive + `","cwd":"/tmp","hook_event_name":"PermissionRequest",` +
			`"tool_name":"Bash","tool_input":{"command":"ls"}}`
		answer := httptest.NewRecorder()
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			defer close(done)
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/hook/v1/PermissionRequest", strings.NewReader(body))
			r.broker.HandleHook(answer, req, claude.Source, "PermissionRequest")
		}()
		select {
		case <-r.pending:
		case <-time.After(time.Minute):
			t.Fatal("no approval")
		}
		got, err := do(r, model.SessionRequest{SessionID: interactive, Op: "stop", Held: true})
		if err != nil || got != ok {
			t.Fatalf("Session = %+v, %v", got, err)
		}
		<-done
		if !strings.Contains(answer.Body.String(), `"interrupt":true`) {
			t.Errorf("hook reply = %s", answer.Body)
		}
		if r.session(interactive).Stopping {
			t.Error("a denied prompt leaves nothing to stop")
		}
	})
	t.Run("stop a background session", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		got, err := do(r, model.SessionRequest{SessionID: background, Op: "stop", Held: true})
		if err != nil || got != ok {
			t.Fatalf("Session = %+v, %v", got, err)
		}
		if calls := r.cliCalls(); !strings.Contains(calls, "|stop ab12cd34") {
			t.Errorf("claude calls = %q", calls)
		}
		if r.refreshed != 1 {
			t.Errorf("Refresh called %d times", r.refreshed)
		}
	})

	t.Run("prompt", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		got, err := do(r, model.SessionRequest{SessionID: interactive, Op: "prompt", PromptID: "pr_test"})
		want := model.ActionResponse{Status: "ok", Message: "Copied. Paste it in the session."}
		if err != nil || got != want {
			t.Fatalf("Session = %+v, %v", got, err)
		}
		wantCalls(t, r.fake,
			call("SetClipboard", "Run the test suite and fix failures."),
			call("OpenApp", "com.googlecode.iterm2"))
	})
	t.Run("unknown prompt", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		_, err := do(r, model.SessionRequest{SessionID: interactive, Op: "prompt", PromptID: "nope"})
		wantError(t, err, model.ErrNotFound, "This prompt no longer exists")
		wantCalls(t, r.fake)
	})
	t.Run("ack", func(t *testing.T) {
		r := newRig(t)
		r.table.Apply(agent.Event{SessionID: interactive, Name: "Stop", Pid: 1})
		if s := r.session(interactive); s.Status != model.StDone {
			t.Fatalf("status = %s", s.Status)
		}
		got, err := do(r, model.SessionRequest{SessionID: interactive, Op: "ack"})
		if err != nil || got != ok {
			t.Fatalf("Session = %+v, %v", got, err)
		}
		if s := r.session(interactive); s.Status != model.StIdle {
			t.Errorf("status = %s after ack", s.Status)
		}
	})
	t.Run("unknown", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		_, err := do(r, model.SessionRequest{SessionID: "nope", Op: "jump"})
		wantError(t, err, model.ErrNotFound, "This session no longer exists")
		_, err = do(r, model.SessionRequest{SessionID: interactive, Op: "erase"})
		wantError(t, err, model.ErrInvalid, "Unknown operation")
		wantCalls(t, r.fake)
	})
}

func TestPromptWithoutJump(t *testing.T) {
	r := newRig(t)
	r.withSessions()
	cause := errors.New("boom")
	r.fake.Fail("OpenApp", cause)
	_, err := r.actions.Session(context.Background(),
		model.SessionRequest{SessionID: interactive, Op: "prompt", PromptID: "pr_test"}, model.FullControl())
	wantError(t, err, model.ErrFailed, "Copied, but the session didn't open")
	if !errors.Is(err, cause) {
		t.Errorf("cause is lost: %v", err)
	}
	wantCalls(t, r.fake,
		call("SetClipboard", "Run the test suite and fix failures."),
		call("OpenApp", "com.googlecode.iterm2"))
}

const (
	itermSessionID = "w0t1p0:0F3A9C1E-7B2D-4e8a-9c10-5D6E7F8A9B0C"
	itermReveal    = "iterm2:reveal?sessionid=" + itermSessionID
)

// jumpTo brings the interactive session of withSessions to the front.
func (r *rig) jumpTo(t *testing.T) {
	t.Helper()
	got, err := r.actions.Session(context.Background(), model.SessionRequest{SessionID: interactive, Op: "jump"}, model.FullControl())
	if err != nil || got != (model.ActionResponse{Status: "ok"}) {
		t.Fatalf("Session = %+v, %v", got, err)
	}
}

func TestJumpITermTab(t *testing.T) {
	setUp := func(t *testing.T) *rig {
		t.Helper()
		r := newRig(t)
		r.withSessions()
		r.fake.SetEnv(100, "ITERM_SESSION_ID", itermSessionID)
		return r
	}
	t.Run("jump", func(t *testing.T) {
		r := setUp(t)
		r.jumpTo(t)
		wantCalls(t, r.fake, call("OpenApp", itermID), call("OpenURL", itermReveal))
	})
	t.Run("prompt", func(t *testing.T) {
		r := setUp(t)
		_, err := r.actions.Session(context.Background(),
			model.SessionRequest{SessionID: interactive, Op: "prompt", PromptID: "pr_test"}, model.FullControl())
		if err != nil {
			t.Fatal(err)
		}
		wantCalls(t, r.fake,
			call("SetClipboard", "Run the test suite and fix failures."),
			call("OpenApp", itermID), call("OpenURL", itermReveal))
	})
	t.Run("app not opened", func(t *testing.T) {
		r := setUp(t)
		r.fake.Fail("OpenApp", errors.New("boom"))
		_, err := r.actions.Session(context.Background(), model.SessionRequest{SessionID: interactive, Op: "jump"}, model.FullControl())
		wantError(t, err, model.ErrFailed, "Didn't work")
		wantCalls(t, r.fake, call("OpenApp", itermID))
	})
}

func TestJumpITermWithoutTab(t *testing.T) {
	const uuid = "0F3A9C1E-7B2D-4e8a-9c10-5D6E7F8A9B0C"
	id := func(value string) map[string]string { return map[string]string{"ITERM_SESSION_ID": value} }
	for _, tt := range []struct {
		name string
		env  map[string]string
	}{
		{"inside tmux", map[string]string{"ITERM_SESSION_ID": itermSessionID, "TMUX": "/tmp/tmux-501/default,1,0"}},
		{"an empty TMUX", map[string]string{"ITERM_SESSION_ID": itermSessionID, "TMUX": ""}},
		{"no ID", nil},
		{"an empty ID", id("")},
		{"no tab part", id(uuid)},
		{"no UUID", id("w0t1p0:")},
		{"a short UUID", id(itermSessionID[:len(itermSessionID)-1])},
		{"too many digits", id("w12345t1p0:" + uuid)},
		{"another parameter", id(itermSessionID + "&command=ls")},
		{"a line break at the end", id(itermSessionID + "\n")},
		{"a second line", id(itermSessionID + "\nrm -rf /")},
		{"a line before", id("x\n" + itermSessionID)},
		{"a space before", id(" " + itermSessionID)},
		{"a slash", id("w0t1p0:/" + uuid)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			r.withSessions()
			for name, value := range tt.env {
				r.fake.SetEnv(100, name, value)
			}
			// The ID of another process is not this session's.
			r.fake.SetEnv(200, "ITERM_SESSION_ID", itermSessionID)
			r.jumpTo(t)
			wantCalls(t, r.fake, call("OpenApp", itermID))
		})
	}
}

func TestJumpLinkFails(t *testing.T) {
	r := newRig(t)
	r.withSessions()
	r.fake.SetEnv(100, "ITERM_SESSION_ID", itermSessionID)
	logged := make(lineWriter, 4)
	r.actions.d.Log = slog.New(slog.NewTextHandler(logged, nil))
	r.fake.Fail("OpenURL", errors.New("cannot open "+itermReveal))

	r.jumpTo(t)
	wantCalls(t, r.fake, call("OpenApp", itermID), call("OpenURL", itermReveal))
	if len(logged) != 1 {
		t.Fatalf("logged %d records", len(logged))
	}
	line := <-logged
	if !strings.Contains(line, "iTerm2 tab not shown") {
		t.Errorf("logged %q", line)
	}
	for _, part := range []string{"reveal", "sessionid", "w0t1p0", "0F3A9C1E"} {
		if strings.Contains(line, part) {
			t.Errorf("the log holds the link: %q", line)
		}
	}
}

func TestJumpOtherApps(t *testing.T) {
	// Each of them can have inherited the ID, such as an editor started from an
	// iTerm2 tab.
	for _, app := range []string{"com.apple.Terminal", "com.mitchellh.ghostty", cursorID} {
		t.Run(app, func(t *testing.T) {
			r := newRig(t)
			r.withSessions()
			r.fake.SetOwner(100, platform.App{ID: app}, false)
			r.fake.SetEnv(100, "ITERM_SESSION_ID", itermSessionID)
			r.jumpTo(t)
			wantCalls(t, r.fake, call("OpenApp", app))
		})
	}
	t.Run("an editor with its folder", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		r.fake.SetEnv(200, "ITERM_SESSION_ID", itermSessionID)
		if _, err := r.actions.Session(context.Background(), model.SessionRequest{SessionID: inCursor, Op: "jump"}, model.FullControl()); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, r.fake, call("OpenApp", cursorID), call("OpenPath", r.project, cursorID))
	})
	t.Run("a background session", func(t *testing.T) {
		r := newRig(t)
		r.withSessions()
		// The roster gives no process for it.
		r.fake.SetEnv(0, "ITERM_SESSION_ID", itermSessionID)
		if _, err := r.actions.Session(context.Background(), model.SessionRequest{SessionID: background, Op: "jump"}, model.FullControl()); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, r.fake, call("OpenPath", filepath.Join(r.runDir, "attach-ab12cd34.command"), terminalID))
	})
}

// lineWriter passes on each record a log handler writes.
type lineWriter chan string

func (w lineWriter) Write(p []byte) (int, error) {
	w <- string(p)
	return len(p), nil
}

func TestBackgroundStart(t *testing.T) {
	const prompt = "background-prompt-marker"
	// started is a rig whose k_new key starts a session in the background with
	// a script as claude. The script runs in the folder dir.
	type started struct {
		r         *rig
		dir       string
		refreshed chan struct{}
		logged    lineWriter
	}
	setUp := func(t *testing.T, script string) started {
		t.Helper()
		r := newRig(t)
		s := started{r: r, dir: r.project, refreshed: make(chan struct{}, 4), logged: make(lineWriter, 4)}
		bin := filepath.Join(t.TempDir(), "claude")
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
			t.Fatal(err)
		}
		cli := claudecli.New(bin, "/usr/bin:/bin", nil)
		r.actions.d.CLI = func() *claudecli.CLI { return cli }
		r.actions.d.Refresh = func() { s.refreshed <- struct{}{} }
		r.actions.d.Log = slog.New(slog.NewTextHandler(s.logged, nil))

		config, rev := r.actions.d.Store.Config()
		for _, profile := range config.Profiles {
			for _, page := range profile.Pages {
				for i := range page.Keys {
					if key := &page.Keys[i]; key.ID == "k_new" {
						key.Action.Mode, key.Action.Prompt = model.ModeBackground, prompt
					}
				}
			}
		}
		if _, err := r.actions.d.Store.SaveConfig(config, rev); err != nil {
			t.Fatal(err)
		}
		return s
	}
	press := func(s started) (model.ActionResponse, error) {
		return s.r.actions.Press(context.Background(), "k_new", false, model.FullControl())
	}
	ok := model.ActionResponse{Status: "ok"}

	t.Run("quick success", func(t *testing.T) {
		s := setUp(t, "echo 'backgrounded · ab12cd34'\n")
		if got, err := press(s); err != nil || got != ok {
			t.Fatalf("Press = %+v, %v", got, err)
		}
		if n := len(s.refreshed); n != 1 {
			t.Errorf("Refresh called %d times", n)
		}
	})

	t.Run("quick failure", func(t *testing.T) {
		s := setUp(t, "echo 'This folder is not trusted' >&2\nexit 1\n")
		_, err := press(s)
		wantError(t, err, model.ErrFailed, "Open Claude once in this folder first")
		if len(s.refreshed) != 0 || len(s.logged) != 0 {
			t.Errorf("refreshed %d, logged %d", len(s.refreshed), len(s.logged))
		}
	})

	// The script waits for the file "release" and then writes "ended".
	const slow = "i=0\nwhile [ ! -e release ] && [ $i -lt 1200 ]; do sleep 0.05; i=$((i+1)); done\n" +
		"[ -e release ] || exit 1\n: > ended\n"
	shorten := func(t *testing.T) {
		t.Helper()
		old := startWait
		startWait = 100 * time.Millisecond
		t.Cleanup(func() { startWait = old })
	}
	// pressSlow presses the key, checks that it answers while the script still
	// runs, and then lets the script end.
	pressSlow := func(t *testing.T, s started) {
		t.Helper()
		got, err := press(s)
		if err != nil || got != ok {
			t.Fatalf("Press = %+v, %v", got, err)
		}
		if _, err := os.Stat(filepath.Join(s.dir, "ended")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the script had ended: %v", err)
		}
		if len(s.refreshed) != 0 {
			t.Error("Refresh was called before the session started")
		}
		if err := os.WriteFile(filepath.Join(s.dir, "release"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("slow success", func(t *testing.T) {
		shorten(t)
		s := setUp(t, slow+"echo 'backgrounded · ab12cd34'\n")
		pressSlow(t, s)
		// Press has returned and cancelled its context; the script goes on.
		select {
		case <-s.refreshed:
		case <-time.After(time.Minute):
			t.Fatal("the start did not finish")
		}
		if _, err := os.Stat(filepath.Join(s.dir, "ended")); err != nil {
			t.Errorf("the script did not run to its end: %v", err)
		}
		if len(s.logged) != 0 {
			t.Errorf("logged %q", <-s.logged)
		}
	})

	t.Run("slow failure", func(t *testing.T) {
		shorten(t)
		s := setUp(t, slow+"echo \"$*\" >&2\nexit 1\n")
		pressSlow(t, s)
		select {
		case line := <-s.logged:
			if !strings.Contains(line, "Claude didn't start") || strings.Contains(line, prompt) {
				t.Errorf("logged %q", line)
			}
		case <-time.After(time.Minute):
			t.Fatal("the failure was not logged")
		}
		if _, err := os.Stat(filepath.Join(s.dir, "ended")); err != nil {
			t.Errorf("the script did not run to its end: %v", err)
		}
	})
}

func TestRunner(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	d := r.actions.d
	run := NewRunner(r.fake, d.CLI)

	dir := filepath.Join(t.TempDir(), "my project")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := run.NewSession(ctx, model.ModeBackground, dir, "Do it"); err != nil {
		t.Fatal(err)
	}
	if calls := r.cliCalls(); !strings.Contains(calls, "|--bg --name my project Do it") {
		t.Errorf("claude calls = %q", calls)
	}

	err := run.NewSession(ctx, model.ModeBackground, dir, "  ")
	if err == nil || err.Error() != "Enter the prompt" {
		t.Errorf("empty prompt: %v", err)
	}

	if err := run.NewSession(ctx, model.ModeTerminal, dir, ""); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, r.fake, call("OpenURL", claudecli.DeepLink(dir, "")))

	missing := NewRunner(r.fake, func() *claudecli.CLI { return nil })
	if err := missing.NewSession(ctx, model.ModeBackground, dir, "Do it"); !errors.Is(err, claudecli.ErrNotFound) {
		t.Errorf("without claude: %v", err)
	}
	wantError(t, failure(claudecli.ErrUntrusted), model.ErrFailed, "Open Claude once in this folder first")
}

func TestLayoutHidesSecrets(t *testing.T) {
	c := fixture(t)
	c.Macros[0].Steps = append(c.Macros[0].Steps,
		model.Step{Type: model.StepClipboard, Text: "step clipboard text"},
		model.Step{Type: model.StepClaudeNew, Project: "web", Mode: model.ModeBackground, Prompt: "step prompt"})
	layout := BuildLayout(c, 7, func(string) string { return "/icon/0123456789abcdef.png" })
	data, err := jsonOf(layout)
	if err != nil {
		t.Fatal(err)
	}

	var secrets []string
	add := func(values ...string) {
		for _, v := range values {
			if v != "" {
				secrets = append(secrets, v)
			}
		}
	}
	for _, p := range c.Projects {
		add(p.Path)
	}
	for _, p := range c.Prompts {
		add(p.Text)
	}
	for _, profile := range c.Profiles {
		for _, page := range profile.Pages {
			for _, key := range page.Keys {
				add(key.Action.URL, key.Action.Text)
				if key.Action.Type == model.ActClaudeNew {
					add(key.Action.Prompt)
				}
			}
		}
	}
	for _, m := range c.Macros {
		for _, s := range m.Steps {
			add(s.URL, s.Path, s.Script, s.Cwd, s.Text, s.Prompt)
		}
	}
	if len(secrets) < 10 {
		t.Fatalf("only %d values to look for", len(secrets))
	}
	for _, secret := range secrets {
		if strings.Contains(data, secret) {
			t.Errorf("the layout holds %q", secret)
		}
	}

	if layout.Rev != 7 || !layout.FollowApp || len(layout.Profiles) != 2 || len(layout.Prompts) != 2 {
		t.Errorf("layout = rev %d, follow %v, %d profiles, %d prompts",
			layout.Rev, layout.FollowApp, len(layout.Profiles), len(layout.Prompts))
	}
	if got := layout.Profiles[1].Apps; len(got) != 1 || got[0] != "us.zoom.xos" {
		t.Errorf("apps = %v", got)
	}
}

func TestAutomaticIcons(t *testing.T) {
	icon := func(id string) string {
		if id == notesID {
			return "/icon/notes.png"
		}
		return ""
	}
	auto := model.Icon{Type: model.IconAuto}
	macros := model.List[model.Macro]{
		{ID: "m_auto", Icon: auto},
		{ID: "m_sym", Icon: model.Icon{Type: model.IconSymbol, Value: "test"}},
		{ID: "m_text", Icon: model.Icon{Type: model.IconText, Value: "GO"}},
	}
	symbol := func(s string) model.IconView { return model.IconView{Symbol: s} }
	text := func(s string) model.IconView { return model.IconView{Text: s} }
	system := func(op string) model.Action { return model.Action{Type: model.ActSystem, Op: op} }
	tests := []struct {
		icon   model.Icon
		label  string
		action model.Action
		want   model.IconView
		ref    string
	}{
		{auto, "Notes", model.Action{Type: model.ActApp, App: notesID}, model.IconView{App: "/icon/notes.png"}, notesID},
		{auto, "Gone", model.Action{Type: model.ActApp, App: "a.b.Gone"}, text("Go"), "a.b.Gone"},
		{auto, "", model.Action{Type: model.ActApp, App: "a.b.Émile"}, text("Ém"), "a.b.Émile"},
		{auto, "x", model.Action{Type: model.ActMacro, Macro: "m_auto"}, symbol("run"), "m_auto"},
		{auto, "x", model.Action{Type: model.ActMacro, Macro: "m_sym"}, symbol("test"), "m_sym"},
		{auto, "x", model.Action{Type: model.ActMacro, Macro: "m_text"}, text("GO"), "m_text"},
		{auto, "x", model.Action{Type: model.ActURL, URL: "https://a"}, symbol("link"), ""},
		{auto, "x", model.Action{Type: model.ActClipboard, Text: "t"}, symbol("clip"), ""},
		{auto, "x", model.Action{Type: model.ActShortcut, Name: "n"}, symbol("run"), ""},
		{auto, "x", model.Action{Type: model.ActPage, Page: "p"}, symbol("grid"), "p"},
		{auto, "x", model.Action{Type: model.ActProfile, Profile: "p"}, symbol("adjust"), "p"},
		{auto, "x", model.Action{Type: model.ActClaudeApprovals}, symbol("ask"), ""},
		{auto, "x", model.Action{Type: model.ActClaudeNew, Prompt: "literal"}, symbol("plus"), ""},
		{auto, "x", model.Action{Type: model.ActClaudePrompt, Prompt: "pr1"}, symbol("terminal"), "pr1"},
		{auto, "x", system(model.OpVolumeUp), symbol("vol-up"), model.OpVolumeUp},
		{auto, "x", system(model.OpVolumeDown), symbol("vol-down"), model.OpVolumeDown},
		{auto, "x", system(model.OpVolumeMute), symbol("vol-mute"), model.OpVolumeMute},
		{auto, "x", system(model.OpMicMute), symbol("mic"), model.OpMicMute},
		{auto, "x", system(model.OpLock), symbol("lock"), model.OpLock},
		{auto, "x", model.Action{Type: model.ActSliderVolume}, symbol("volume"), ""},
		{auto, "x", model.Action{Type: model.ActWidgetSessions}, symbol("terminal"), ""},
		{auto, "x", model.Action{Type: model.ActWidgetGit}, symbol("branch"), ""},
		{auto, "x", model.Action{Type: model.ActWidgetClock}, symbol("clock"), ""},
		{model.Icon{Type: model.IconSymbol, Value: "day"}, "x", model.Action{Type: model.ActURL}, symbol("day"), ""},
		{model.Icon{Type: model.IconText, Value: "AB"}, "x", model.Action{Type: model.ActURL}, text("AB"), ""},
		{model.Icon{Type: model.IconApp, Value: notesID}, "x", model.Action{Type: model.ActURL}, model.IconView{App: "/icon/notes.png"}, ""},
	}
	for _, tt := range tests {
		c := model.Config{Macros: macros, Profiles: model.List[model.Profile]{{Pages: model.List[model.Page]{{
			Keys: model.List[model.Key]{{ID: "k", Slot: 3, Label: tt.label, Icon: tt.icon, Hold: true, Action: tt.action}},
		}}}}}
		got := BuildLayout(c, 1, icon).Profiles[0].Pages[0].Keys[0]
		need, _ := model.NeedOf(tt.action.Type)
		want := model.KeyView{ID: "k", Slot: 3, Label: tt.label, Icon: tt.want, Kind: tt.action.Type, Ref: tt.ref, Hold: true, Need: need}
		if got != want {
			t.Errorf("%+v %+v: got %+v, want %+v", tt.icon, tt.action, got, want)
		}
	}
}

func jsonOf(v any) (string, error) {
	data, err := json.Marshal(v)
	return string(data), err
}

func TestPermit(t *testing.T) {
	// An unknown kind of action is refused, also with every right.
	for _, kind := range []string{
		model.ActInputKeys, model.ActInputText, // need the right to type, which full control lacks
		"nonsense", "",
	} {
		wantError(t, permit(kind, model.FullControl()), model.ErrForbidden, "Not allowed on this phone")
	}
	// The phone handles these itself, so they need no right.
	for _, kind := range []string{model.ActPage, model.ActProfile,
		model.ActWidgetSessions, model.ActWidgetGit, model.ActWidgetClock} {
		if err := permit(kind, nil); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
	wantError(t, permit(model.ActApp, nil), model.ErrForbidden, "Not allowed on this phone")
}
