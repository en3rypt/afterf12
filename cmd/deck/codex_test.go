package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/claude"
	"deck/internal/codex"
	"deck/internal/model"
)

// codexBody is what Codex sends to the hook of event in the session.
func codexBody(event, session, command string) []byte {
	in := map[string]any{"session_id": session, "cwd": "/tmp/web", "hook_event_name": event}
	if command != "" {
		in["tool_name"] = "Bash"
		in["tool_input"] = map[string]any{"command": command}
	}
	body, _ := json.Marshal(in)
	return body
}

// codexHook posts to a Codex hook of the running program, as Codex would.
func codexHook(t *testing.T, editor, data, event string, body []byte) *held {
	t.Helper()
	header, err := os.ReadFile(filepath.Join(data, "hook.hdr"))
	if err != nil {
		t.Fatal(err)
	}
	name, token, _ := strings.Cut(strings.TrimSpace(string(header)), ": ")
	req, err := http.NewRequest(http.MethodPost, editor+"/hook/v1/codex/"+event, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(name, token)
	h := &held{done: make(chan struct{})}
	go func() {
		defer close(h.done)
		client := &http.Client{Transport: &http.Transport{DialContext: (&net.Dialer{}).DialContext, DisableKeepAlives: true}}
		resp, err := client.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		h.body, err = io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Errorf("hook: %d %v", resp.StatusCode, err)
		}
		h.at = time.Now()
	}()
	return h
}

// askCodex is askPermission for Codex.
func askCodex(t *testing.T, editor, data, session, command string) *held {
	t.Helper()
	return codexHook(t, editor, data, "PermissionRequest", codexBody("PermissionRequest", session, command))
}

// sessionIn returns the session of a state with the ID, or an empty one.
func sessionIn(s model.State, id string) model.Session {
	if i := slices.IndexFunc(s.Sessions, func(x model.Session) bool { return x.ID == id }); i >= 0 {
		return s.Sessions[i]
	}
	return model.Session{}
}

func TestCodexFlag(t *testing.T) {
	out := &syncBuffer{}
	if _, err := parseFlags([]string{"-codex-home", "x"}, out); err == nil || !strings.Contains(out.String(), "-codex-home needs -dev") {
		t.Errorf("without -dev: %v, %q", err, out.String())
	}
	errOut := &syncBuffer{}
	if code := run(t.Context(), []string{"-codex-home", "x"}, io.Discard, errOut); code != 2 {
		t.Errorf("run: exit %d, %q", code, errOut.String())
	}
	o, err := parseFlags([]string{"-dev", "-codex-home", "some/folder"}, io.Discard)
	want, _ := filepath.Abs("some/folder")
	if err != nil || o.codexHome != want {
		t.Errorf("with -dev: %q, %v", o.codexHome, err)
	}
}

func TestCodexDir(t *testing.T) {
	home, set, flag := t.TempDir(), t.TempDir(), t.TempDir()
	for _, c := range []struct {
		name            string
		dev             bool
		env, flag, home string
		want            string
	}{
		{name: "the user's", home: home, want: filepath.Join(home, ".codex")},
		{name: "$CODEX_HOME", env: set, home: home, want: set},
		{name: "a relative $CODEX_HOME stays", env: "rel", home: home, want: "rel"},
		{name: "no home folder"},
		{name: "developer mode", dev: true, env: set, home: home},
		{name: "developer mode with the flag", dev: true, env: set, flag: flag, home: home, want: flag},
	} {
		t.Setenv("CODEX_HOME", c.env)
		if got := codexDir(c.dev, c.flag, c.home); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// files returns every file and folder below dir with its content.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			data, err := os.ReadFile(path)
			found[path] = string(data)
			return err
		}
		found[path] = "folder"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// Developer mode without -codex-home stays out of the Codex folder, and out of
// the one $CODEX_HOME names.
func TestCodexDevWithoutFolder(t *testing.T) {
	named := t.TempDir()
	t.Setenv("CODEX_HOME", named)
	g := startAgent(t)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	home, err := os.UserHomeDir() // the test's own, made by startAgent
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatalf("the start left %v in the home folder, %v", entries, err)
	}
	for _, dir := range []string{filepath.Join(home, ".codex"), named} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "hooks.json"), []byte(`{"hooks":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before, beforeNamed := files(t, home), files(t, named)

	for _, r := range [][3]string{
		{http.MethodGet, "/admin/codex", ""},
		{http.MethodPost, "/admin/codex/plan", ""},
		{http.MethodPost, "/admin/codex/install", `{"planId":"x"}`},
		{http.MethodPost, "/admin/codex/uninstall", ""},
	} {
		status, data := call(t, r[0], g.editor+r[1], r[2], "Authorization", "Bearer "+token)
		if status != http.StatusConflict || !strings.Contains(string(data), "Not available in developer mode") {
			t.Errorf("%s %s: %d %s", r[0], r[1], status, data)
		}
	}
	if !maps.Equal(files(t, home), before) || !maps.Equal(files(t, named), beforeNamed) {
		t.Error("a Codex folder was touched")
	}
}

// With -codex-home the routes work in that folder and nowhere else.
func TestCodexDevFolder(t *testing.T) {
	dir := t.TempDir()
	g := startAgent(t, "-codex-home", dir)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, body string) []byte {
		t.Helper()
		status, data := call(t, http.MethodPost, g.editor+path, body, "Authorization", "Bearer "+token)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %s", path, status, data)
		}
		return data
	}
	if s := get[model.CodexStatus](t, g.editor, token, "/admin/codex"); !s.Found || s.Installed {
		t.Fatalf("status: %+v", s)
	}
	var plan model.ClaudePlan
	if err := json.Unmarshal(post("/admin/codex/plan", ""), &plan); err != nil || plan.Path != codex.HooksFile(dir) {
		t.Fatalf("plan for %q, %v", plan.Path, err)
	}
	post("/admin/codex/install", mustJSON(t, model.InstallRequest{PlanID: plan.ID}))
	if s := get[model.CodexStatus](t, g.editor, token, "/admin/codex"); !s.Installed {
		t.Errorf("after installing: %+v", s)
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Errorf("something in the home folder: %v, %v", entries, err)
	}
}

// A developer run doesn't put its data, or Claude's hooks, into the Codex folder.
func TestDevStaysOutOfCodex(t *testing.T) {
	home := ownHome(t)
	codexHome := filepath.Join(home, ".codex")
	data := filepath.Join(codexHome, "deck")
	errOut := &syncBuffer{}
	code := run(t.Context(), []string{"-dev", "-fake", "-lan=off", "-data", data,
		"-port", strconv.Itoa(freePort(t)), "-admin-port", strconv.Itoa(freePort(t))}, io.Discard, errOut)
	if code != 2 || !strings.Contains(errOut.String(), "Not available in developer mode") {
		t.Errorf("data folder: exit %d, %q", code, errOut.String())
	}
	override := filepath.Join(codexHome, "hooks.json")
	if got, err := settingsPaths(home, true, override)(scopeUser, ""); err != errDevSettings {
		t.Errorf("Claude settings file: %q, %v", got, err)
	}
	if _, err := os.Lstat(codexHome); !os.IsNotExist(err) {
		t.Errorf("the folder was made: %v", err)
	}
}

// With "ask" off a Codex request goes back at once, although a phone could
// answer it, and its session doesn't say "At computer".
func TestCodexAskOff(t *testing.T) {
	g := startAgent(t)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	p := pairPhone(t, g.editor, token)
	const id = "codex/sess-1"
	start := func(session string) {
		t.Helper()
		codexHook(t, g.editor, g.data, "UserPromptSubmit", codexBody("UserPromptSubmit", session, "")).released(t)
	}
	// stateAfter returns a state that holds everything that happened before it.
	// It starts another session and waits for that to arrive.
	stateAfter := func(s *stream, marker string) model.State {
		t.Helper()
		start(marker)
		return event(t, s, model.EvState, func(st model.State) bool { return sessionIn(st, "codex/"+marker).ID != "" })
	}
	start("sess-1")

	// For comparison: asked, with nobody connected, the session says it.
	askCodex(t, g.editor, g.data, "sess-1", "make deploy").released(t)
	s := p.stream(t)
	if x := sessionIn(stateAfter(s, "marker-1"), id); x.Status != model.StWaiting {
		t.Fatalf("given back with no phone: status %q", x.Status)
	}
	start("sess-1") // the next event ends that

	config := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
	config.Config.Settings.Codex.Ask = false
	saveConfig(t, g.editor, token, config)

	askCodex(t, g.editor, g.data, "sess-1", "make deploy").released(t)
	if x := sessionIn(stateAfter(s, "marker-2"), id); x.Status != model.StBusy {
		t.Errorf("status %q, want %q", x.Status, model.StBusy)
	}
	// The list of requests never changed.
	if a := event(t, s, model.EvApprovals, func(model.Approvals) bool { return true }); a.Rev != 1 || len(a.Items) != 0 {
		t.Errorf("approvals: number %d with %d items", a.Rev, len(a.Items))
	}
	// Claude is still asked.
	hook := askPermission(t, g.editor, g.data, "sess-claude", "make deploy")
	event(t, s, model.EvApprovals, func(a model.Approvals) bool { return len(a.Items) == 1 })
	g.end()
	hook.released(t)
}

// A Claude and a Codex session with the same session ID, each with a request.
func TestCodexBesideClaude(t *testing.T) {
	g := startAgent(t)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	s := pairPhone(t, g.editor, token).stream(t)

	ofClaude := askPermission(t, g.editor, g.data, "sess-1", "make deploy")
	event(t, s, model.EvApprovals, func(a model.Approvals) bool { return len(a.Items) == 1 })
	ofCodex := askCodex(t, g.editor, g.data, "sess-1", "make deploy")
	list := event(t, s, model.EvApprovals, func(a model.Approvals) bool { return len(a.Items) == 2 })
	got := map[string]string{}
	for _, item := range list.Items {
		got[item.SessionID] = item.Source
	}
	if want := map[string]string{"sess-1": claude.Source, "codex/sess-1": codex.Source}; !maps.Equal(got, want) {
		t.Errorf("requests %v", got)
	}
	state := event(t, s, model.EvState, func(st model.State) bool {
		return len(st.Sessions) == 2 && sessionIn(st, "codex/sess-1").Status == model.StApproval &&
			sessionIn(st, "sess-1").Status == model.StApproval
	})
	if x := sessionIn(state, "codex/sess-1"); x.Source != codex.Source || x.Name != "web" || x.Project != "Codex" {
		t.Errorf("Codex session: %+v", x)
	}
	if x := sessionIn(state, "sess-1"); x.Source != claude.Source {
		t.Errorf("Claude session: %+v", x)
	}

	// The end of the Codex session takes its request and its tile only.
	codexHook(t, g.editor, g.data, "SessionEnd", codexBody("SessionEnd", "sess-1", "")).released(t)
	ofCodex.released(t)
	event(t, s, model.EvState, func(st model.State) bool {
		return len(st.Sessions) == 1 && st.Sessions[0].ID == "sess-1" && st.Sessions[0].Status == model.StApproval
	})
	select {
	case <-ofClaude.done:
		t.Fatal("Claude's request went with it")
	default:
	}
	g.end()
	ofClaude.released(t)
}

// Codex's events say nothing about Claude's hooks and ask for no roster poll.
func TestCodexIsNotClaude(t *testing.T) {
	a := bareApp(t, options{fake: true, dev: true})
	for _, event := range []string{"SessionStart", "UserPromptSubmit", "PermissionRequest", "Stop", "SessionEnd"} {
		command := ""
		if event == "PermissionRequest" {
			command = "make deploy"
		}
		req := httptest.NewRequest(http.MethodPost, "/hook/v1/codex/"+event, bytes.NewReader(codexBody(event, "sess-1", command)))
		rec := httptest.NewRecorder()
		a.broker.HandleHook(rec, req, codex.Source, event)
		if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
			t.Fatalf("%s: %d %q", event, rec.Code, rec.Body.String())
		}
		if a.hooked.Load() || a.hub.State().Claude.Installed {
			t.Errorf("%s counts as a hook of Claude's", event)
		}
		select {
		case <-a.poller.hooks:
			t.Errorf("%s asks for a roster poll", event)
		default:
		}
	}
}

// A silent Codex session goes after 2 hours. Nothing but the roster polls
// publishes that, and they go on without Claude.
func TestCodexSilentWithoutClaude(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := bareApp(t, options{fake: true, dev: true})
		if a.cli() != nil {
			t.Fatal("there is a Claude program")
		}
		req := httptest.NewRequest(http.MethodPost, "/hook/v1/codex/SessionStart",
			bytes.NewReader(codexBody("SessionStart", "sess-1", "")))
		a.broker.HandleHook(httptest.NewRecorder(), req, codex.Source, "SessionStart")
		if len(a.hub.State().Sessions) != 1 {
			t.Fatal("no session")
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		p := newPoller(func() int { return 1 }, a.pollRoster) // a phone is connected
		go func() { defer close(done); p.run(ctx) }()
		p.refresh()

		time.Sleep(2*time.Hour - time.Minute)
		synctest.Wait()
		if len(a.hub.State().Sessions) != 1 {
			t.Error("gone before its time")
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if n := len(a.hub.State().Sessions); n != 0 {
			t.Errorf("%d sessions published after 2 hours", n)
		}
		cancel()
		<-done
	})
}
