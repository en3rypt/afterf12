package main

// Usage limits and conversations in the running program: rule 75 of spec 55.9,
// the two switches, and developer mode. Every settings and session file here is
// made by the test in a folder of its own.

import (
	"context"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// postHook posts a body to an address of the editor's port with the hook token,
// wants 200, and returns the reply.
func postHook(t *testing.T, g *agent, address string, body any) string {
	t.Helper()
	header, err := os.ReadFile(filepath.Join(g.data, "hook.hdr"))
	if err != nil {
		t.Fatal(err)
	}
	name, token, _ := strings.Cut(strings.TrimSpace(string(header)), ": ")
	status, data := call(t, http.MethodPost, g.editor+address, mustJSON(t, body), name, token)
	if status != http.StatusOK {
		t.Fatalf("%s: %d %s", address, status, data)
	}
	return string(data)
}

// switches saves a configuration with the two switches of spec 55.
func switches(t *testing.T, editor, token string, keep, codexLimits bool) {
	t.Helper()
	config := get[model.ConfigEnvelope](t, editor, token, "/admin/config")
	config.Config.Settings.Talk.Keep = keep
	config.Config.Settings.Usage.Codex = codexLimits
	saveConfig(t, editor, token, config)
}

// Rule 75: conversations exist only in memory and only while the switch is on.
// Switching off empties them at once.
func TestRule75(t *testing.T) {
	const (
		marker  = "TALK-MARKER"
		early   = "EARLY-MARKER" // said while nothing is kept
		claudes = "sess-talk"
		codexes = "codex/sess-talk-codex"
	)
	bin, _ := stubTailscale(t)
	g := startAgent(t, "-tailscale", bin)
	token := editorToken(t, g)
	if view := private(t, g, token, `{"on":true}`); view.State != stateOn {
		t.Fatalf("turned on: %+v", view)
	}
	status, data := call(t, http.MethodPost, g.editor+"/admin/pair",
		mustJSON(t, model.PairOfferRequest{May: model.Rights()}), "Authorization", "Bearer "+token)
	var offer model.PairOffer
	if status != http.StatusOK {
		t.Fatalf("pair offer: %d %s", status, data)
	}
	decodeInto(t, data, &offer)
	p := pairThroughProxy(t, g, offer)

	// Everything the phone's stream is sent.
	sent := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := proxied(ctx, t, g, http.MethodGet, "/api/events", "",
		"X-Deck-Auth", signature(p.id, p.key, http.MethodGet, "/api/events", ""))
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("stream: %v %+v", err, resp)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		defer resp.Body.Close()
		_, _ = io.Copy(sent, resp.Body)
	}()

	// talk asks for the conversation of a session, as the phone does.
	talk := func(session string) model.TalkView {
		t.Helper()
		path := "/api/talk?id=" + strings.ReplaceAll(session, "/", "%2F") + "&after=0"
		status, data := throughProxy(t, g, http.MethodGet, path, "",
			"X-Deck-Auth", signature(p.id, p.key, http.MethodGet, path, ""))
		if status != http.StatusOK {
			t.Fatalf("talk: %d %s", status, data)
		}
		var view model.TalkView
		decodeInto(t, data, &view)
		return view
	}
	// say runs a text through prompt, tool and answer of both agents.
	say := func(text string) {
		t.Helper()
		claudeEvent(t, g, "UserPromptSubmit", claudes, "/tmp/web", map[string]any{"prompt": text + "-prompt"})
		for _, event := range []string{"PostToolUse", "PostToolUseFailure"} {
			claudeEvent(t, g, event, claudes, "/tmp/web", map[string]any{
				"tool_name": "Bash", "tool_input": map[string]any{"command": "echo " + text + "-tool"},
			})
		}
		claudeEvent(t, g, "Stop", claudes, "/tmp/web", map[string]any{"last_assistant_message": text + "-answer"})
		for _, body := range []map[string]any{
			{"hook_event_name": "UserPromptSubmit", "prompt": text + "-codex-prompt"},
			{"hook_event_name": "PostToolUse", "tool_name": "Bash",
				"tool_input": map[string]any{"command": "echo " + text}},
			{"hook_event_name": "Stop", "last_assistant_message": text + "-codex-answer"},
		} {
			body["session_id"], body["cwd"] = strings.TrimPrefix(codexes, "codex/"), "/tmp/web"
			postHook(t, g, "/hook/v1/codex/"+body["hook_event_name"].(string), body)
		}
	}
	empty := func(when string, kept bool) {
		t.Helper()
		for _, session := range []string{claudes, codexes} {
			if view := talk(session); view.Kept != kept || len(view.Entries) != 0 {
				t.Errorf("%s, %s: %+v", when, session, view)
			}
		}
	}

	say(early)
	empty("off from the start", false)
	switches(t, g.editor, token, true, false)
	empty("just switched on", true)

	say(marker)
	view := talk(claudes)
	kinds := []string{}
	for _, entry := range view.Entries {
		kinds = append(kinds, entry.Kind)
		if !strings.Contains(entry.Text, marker) {
			t.Errorf("entry %+v", entry)
		}
	}
	if want := []string{"prompt", "tool", "tool", "answer"}; !view.Kept || !slices.Equal(kinds, want) {
		t.Fatalf("Claude's entries: %v, want %v", kinds, want)
	}
	if view := talk(codexes); len(view.Entries) != 3 {
		t.Errorf("Codex's entries: %+v", view.Entries)
	}

	// The marked text has reached the program. It is in nothing else it says.
	answers := []string{}
	for _, path := range []string{
		"/admin/config", "/admin/apps", "/admin/path?p=/tmp", "/admin/devices", "/admin/pair?id=x",
		"/admin/macro/run?id=x", "/admin/claude?scope=user", "/admin/codex", "/admin/usage", "/admin/git",
		"/admin/system", "/admin/private", "/admin/own",
	} {
		_, data := call(t, http.MethodGet, g.editor+path, "", "Authorization", "Bearer "+token)
		answers = append(answers, path+" "+string(data))
	}
	for _, path := range []string{"/", "/ping", "/api/run?id=x", "/api/repo?id=" + claudes} {
		_, data := throughProxy(t, g, http.MethodGet, path, "",
			"X-Deck-Auth", signature(p.id, p.key, http.MethodGet, path, ""))
		answers = append(answers, path+" "+string(data))
	}
	// A change after the last hook, so that the stream has sent all before it.
	status, data = throughProxy(t, g, http.MethodPost, "/api/press", volumeUp, signedPress(p)...)
	if status != http.StatusOK {
		t.Fatalf("press: %d %s", status, data)
	}
	eventually(t, "the stream shows both sessions and the press", func() bool {
		all := sent.String()
		return strings.Contains(all, `"id":"`+claudes+`"`) && strings.Contains(all, `"id":"`+codexes+`"`) &&
			strings.Contains(all, `"volume":44`)
	})

	// Off empties at once: switched on again, nothing is there.
	switches(t, g.editor, token, false, false)
	empty("switched off", false)
	switches(t, g.editor, token, true, false)
	empty("switched on again", true)
	say(marker)
	if view := talk(claudes); len(view.Entries) != 4 {
		t.Errorf("kept again: %+v", view)
	}

	g.end()
	select {
	case <-ended:
	case <-time.After(patience):
		t.Fatal("the stream did not end")
	}
	said := map[string]string{
		"the stream": sent.String(), "stderr": g.stderr.String(), "stdout": g.stdout.String(),
		"the answers": strings.Join(answers, "\n"),
	}
	maps.Copy(said, files(t, g.data))
	if _, logged := said[filepath.Join(g.data, "logs", "afterf12.log")]; !logged || !strings.Contains(said["stderr"], claudes) {
		t.Fatal("the log was not looked at")
	}
	for where, text := range said {
		if strings.Contains(text, marker) || strings.Contains(text, early) {
			t.Errorf("a text of a conversation is in %s", where)
		}
	}
}

// statusInput is what Claude Code gives its status line.
func statusInput(session string, duration, used int) map[string]any {
	resets := time.Now().Add(2 * time.Hour).Unix()
	return map[string]any{
		"session_id": session,
		"cost":       map[string]any{"total_api_duration_ms": duration},
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": used, "resets_at": resets},
		},
	}
}

// rollout writes a session file of Codex below dir with one reading, and returns
// its path.
func rollout(t *testing.T, dir string, used int) string {
	t.Helper()
	now := time.Now()
	line := mustJSON(t, map[string]any{
		"timestamp": now.UTC().Format(time.RFC3339Nano), "type": "event_msg",
		"payload": map[string]any{"type": "token_count", "rate_limits": map[string]any{
			"limit_id": "codex",
			"primary": map[string]any{
				"used_percent": used, "window_minutes": 300, "resets_at": now.Add(2 * time.Hour).Unix(),
			},
		}},
	}) + "\n"
	path := filepath.Join(dir, "sessions", "rollout-test-"+strconv.Itoa(used)+".jsonl")
	putText(t, path, line)
	return path
}

func putText(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, text, 0o600)
}

// codexStop says that a turn of a Codex session has ended.
func codexStop(t *testing.T, g *agent, session, transcript string) {
	t.Helper()
	postHook(t, g, "/hook/v1/codex/Stop", map[string]any{
		"session_id": session, "cwd": "/tmp/web", "hook_event_name": "Stop", "transcript_path": transcript,
	})
}

// percentages lists the windows as "agent used".
func percentages(windows []model.UsageWindow) []string {
	list := []string{}
	for _, w := range windows {
		list = append(list, w.Agent+" "+strconv.Itoa(w.Used))
	}
	return list
}

// The program publishes the limits, and drops them when the status line is
// turned off (spec 64.2, ruling 9) and when Codex's switch goes off.
func TestUsageProgram(t *testing.T) {
	codexHome, settings := t.TempDir(), filepath.Join(t.TempDir(), "settings.json")
	putText(t, settings, `{"statusLine":{"type":"command","command":"echo mine"}}`)
	g := startAgent(t, "-codex-home", codexHome, "-claude-settings", settings)
	token := editorToken(t, g)
	p := pairPhone(t, g.editor, token)
	s := p.stream(t)

	shows := func(want ...string) {
		t.Helper()
		event(t, s, model.EvState, func(st model.State) bool { return slices.Equal(percentages(st.Usage), want) })
	}
	editor := func(method, path, body string, want int) []byte {
		t.Helper()
		status, data := call(t, method, g.editor+path, body, "Authorization", "Bearer "+token)
		if status != want {
			t.Fatalf("%s %s: %d %s", method, path, status, data)
		}
		return data
	}
	claudes := func() []string {
		t.Helper()
		return percentages(get[model.UsageStatus](t, g.editor, token, "/admin/usage").Windows)
	}

	if reply := postHook(t, g, "/hook/v1/usage", statusInput("a", 1, 42)); reply != "" {
		t.Errorf("reply %q", reply)
	}
	shows("claude 42")
	switches(t, g.editor, token, false, true)
	codexStop(t, g, "one", rollout(t, codexHome, 7))
	shows("claude 42", "codex 7")

	var plan model.UsagePlan
	decodeInto(t, editor(http.MethodPost, "/admin/usage/plan", "", http.StatusOK), &plan)
	editor(http.MethodPost, "/admin/usage/install", mustJSON(t, model.InstallRequest{PlanID: plan.ID}), http.StatusOK)
	wrapped, err := os.ReadFile(settings)
	if err != nil || !strings.Contains(string(wrapped), "/hook/v1/usage") {
		t.Fatalf("not wrapped: %s %v", wrapped, err)
	}

	// Refused: the numbers stay.
	putText(t, settings, strings.Replace(string(wrapped), "--noproxy", "--proxy", 1))
	editor(http.MethodPost, "/admin/usage/uninstall", "", http.StatusConflict)
	if got := claudes(); !slices.Equal(got, []string{"claude 42"}) {
		t.Errorf("after a refusal: %v", got)
	}
	putText(t, settings, string(wrapped))
	editor(http.MethodPost, "/admin/usage/uninstall", "", http.StatusOK)
	shows("codex 7")
	if got := claudes(); len(got) != 0 {
		t.Errorf("after turning off: %v", got)
	}

	// Codex's switch off forgets at once, and nothing is read while it is off.
	switches(t, g.editor, token, false, false)
	shows()
	codexStop(t, g, "two", rollout(t, codexHome, 8))
	time.Sleep(2 * time.Second) // a read would come after 1 s
	shows()
	switches(t, g.editor, token, false, true)
	shows()
	codexStop(t, g, "three", rollout(t, codexHome, 9))
	shows("codex 9")
}

// In developer mode the user's own Codex folder gives no session file, directly
// or through links.
func TestUsageCodexDevFolder(t *testing.T) {
	a := bareApp(t, options{fake: true, dev: true})
	own := filepath.Join(a.home, ".codex")
	rollout(t, own, 91)
	elsewhere := t.TempDir()
	rollout(t, elsewhere, 7)
	link, half := filepath.Join(t.TempDir(), "codex"), t.TempDir()
	symlink(t, own, link)
	symlink(t, filepath.Join(own, "sessions"), filepath.Join(half, "sessions"))
	before := files(t, own)

	for name, c := range map[string]struct{ flag, want string }{
		"no folder is given":      {"", ""},
		"the user's folder":       {own, ""},
		"a folder in it":          {filepath.Join(own, "sub"), ""},
		"a link to it":            {link, ""},
		"its sessions lead there": {half, ""},
		"a folder elsewhere":      {elsewhere, elsewhere},
	} {
		a.opts.codexHome = c.flag
		if got := a.codexSessions(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	// Outside developer mode the user's own folder is the usual one.
	a.opts.dev = false
	t.Setenv("CODEX_HOME", "")
	if got := a.codexSessions(); got != own {
		t.Errorf("not developer mode: %q, want %q", got, own)
	}
	if !maps.Equal(files(t, own), before) {
		t.Error("the user's folder was written")
	}
}

// In developer mode neither the user's settings nor Codex's folder is touched.
// Folders of the test's own stand in for both.
func TestUsageDevMode(t *testing.T) {
	// The flag names a link, which the test points somewhere once the home
	// folder is there.
	link := filepath.Join(t.TempDir(), "codex")
	g := startAgent(t, "-codex-home", link)
	token := editorToken(t, g)
	home, err := os.UserHomeDir() // the test's own, made by startAgent
	if err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(home, ".claude", "settings.json")
	putText(t, settings, `{"statusLine":{"type":"command","command":"echo mine"}}`)
	own := filepath.Join(home, ".codex")
	ownSession := rollout(t, own, 91)
	symlink(t, own, link)
	before := files(t, home)

	for _, r := range [][3]string{
		{http.MethodGet, "/admin/usage", ""},
		{http.MethodPost, "/admin/usage/plan", ""},
		{http.MethodPost, "/admin/usage/install", `{"planId":"x"}`},
		{http.MethodPost, "/admin/usage/uninstall", ""},
	} {
		status, data := call(t, r[0], g.editor+r[1], r[2], "Authorization", "Bearer "+token)
		if status != http.StatusConflict || !strings.Contains(string(data), "Not available in developer mode") {
			t.Errorf("%s %s: %d %s", r[0], r[1], status, data)
		}
	}

	switches(t, g.editor, token, false, true)
	p := pairPhone(t, g.editor, token)
	s := p.stream(t)
	codexStop(t, g, "own", ownSession)
	time.Sleep(2 * time.Second) // a read would come after 1 s
	event(t, s, model.EvState, func(st model.State) bool { return len(st.Usage) == 0 })

	// The same way with another folder gives its numbers, and only those.
	elsewhere := t.TempDir()
	session := rollout(t, elsewhere, 7)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	symlink(t, elsewhere, link)
	codexStop(t, g, "other", session)
	event(t, s, model.EvState, func(st model.State) bool {
		return slices.Equal(percentages(st.Usage), []string{"codex 7"})
	})
	if !maps.Equal(files(t, home), before) {
		t.Error("the user's files were touched")
	}
}
