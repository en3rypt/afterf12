package main

// Follow-ups to an agent in the running program, spec 65: which sessions the
// phones are told wait, rule 81's part here and rule 83. No Claude is started:
// the test calls the hooks itself.

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// waitHook is a waiting hook that the test has sent.
type waitHook struct {
	done   chan struct{} // closed when it is answered or has failed
	status int
	length int64
	text   string
	err    error
}

// sendWait sends the waiting hook of a session, as the installed command would.
func sendWait(t *testing.T, g *agent, session string) *waitHook {
	t.Helper()
	header, err := os.ReadFile(filepath.Join(g.data, "hook.hdr"))
	if err != nil {
		t.Fatal(err)
	}
	name, token, _ := strings.Cut(strings.TrimSpace(string(header)), ": ")
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.editor+"/hook/v1/follow",
		strings.NewReader(mustJSON(t, map[string]any{"session_id": session, "hook_event_name": "Stop"})))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(name, token)
	w := &waitHook{done: make(chan struct{})}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	go func() {
		defer close(w.done)
		resp, err := client.Do(req)
		if err != nil {
			w.err = err
			return
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		w.status, w.length, w.text, w.err = resp.StatusCode, resp.ContentLength, string(data), err
	}()
	t.Cleanup(func() {
		cancel()
		<-w.done
	})
	return w
}

// answer waits for the whole answer of the waiting hook.
func (w *waitHook) answer(t *testing.T) string {
	t.Helper()
	select {
	case <-w.done:
	case <-time.After(patience):
		t.Fatal("the waiting hook is still held")
	}
	if w.err != nil || w.status != http.StatusOK || w.length != int64(len(w.text)) {
		t.Fatalf("the waiting hook: %d, length %d, %q, %v", w.status, w.length, w.text, w.err)
	}
	return w.text
}

// act sends a signed action of a phone and wants 200.
func act(t *testing.T, p phone, path string, request any) {
	t.Helper()
	body := mustJSON(t, request)
	status, data := call(t, http.MethodPost, p.base+path, body,
		"X-Deck-Auth", signature(p.id, p.key, http.MethodPost, path, body))
	if status != http.StatusOK {
		t.Fatalf("%s %s: %d %s", path, body, status, data)
	}
}

// A session can be sent a prompt while it waits and has finished.
func TestCanFollow(t *testing.T) {
	g := startAgent(t)
	token := editorToken(t, g) // a login code works once
	p := pairPhone(t, g.editor, token)
	s := p.stream(t)
	const session = "sess-follow"
	// is waits until the phone is told the session with the status, and whether a
	// prompt can be sent to it.
	is := func(status string, can bool) {
		t.Helper()
		event(t, s, model.EvState, func(state model.State) bool {
			x := sessionIn(state, session)
			return x.Status == status && x.CanFollow == can
		})
	}
	hook := func(name string, fields map[string]any) {
		t.Helper()
		claudeEvent(t, g, name, session, "/tmp/web", fields)
	}
	waits := func(w *waitHook) {
		t.Helper()
		eventually(t, "the wait is logged", func() bool {
			return strings.Count(g.stderr.String(), "event=follow ") > 0
		})
		select {
		case <-w.done:
			t.Fatalf("answered at once: %d %q %v", w.status, w.text, w.err)
		default:
		}
	}

	hook("SessionStart", nil)
	hook("UserPromptSubmit", map[string]any{"prompt": "go"})
	is(model.StBusy, false)
	// The waiting hook arrives beside Stop, here before it.
	first := sendWait(t, g, session)
	waits(first)
	is(model.StBusy, false)
	hook("Stop", nil)
	is(model.StDone, true)
	act(t, p, "/api/session", model.SessionRequest{RID: model.NewID("q"), SessionID: session, Op: "ack"})
	is(model.StIdle, true)

	// A prompt of the user's own ends the wait.
	hook("UserPromptSubmit", map[string]any{"prompt": "go on"})
	is(model.StBusy, false)
	if text := first.answer(t); text != "" {
		t.Errorf("released with %q", text)
	}
	hook("StopFailure", nil)
	is(model.StFailed, false)
	second := sendWait(t, g, session)
	is(model.StFailed, true)

	// A follow-up ends it, with the prompt.
	config := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
	config.Config.Prompts = model.List[model.Prompt]{{ID: "pr_1", Name: "Stored", Text: "Go on."}}
	saveConfig(t, g.editor, token, config)
	act(t, p, "/api/session", model.SessionRequest{RID: model.NewID("q"), SessionID: session, Op: "follow",
		PromptID: "pr_1", Held: true})
	is(model.StFailed, false)
	if text := second.answer(t); !strings.HasPrefix(text, "The user of this session sent a follow-up") {
		t.Errorf("sent %q", text)
	}

	// The end of the session ends a wait too.
	third := sendWait(t, g, session)
	is(model.StFailed, true)
	hook("SessionEnd", nil)
	if text := third.answer(t); text != "" {
		t.Errorf("released with %q", text)
	}
}

// Rule 81, the program's part: it quits with ten waits within the usual time.
func TestRule81(t *testing.T) {
	// A server that had to wait for a wait would now outlast the test's patience.
	old := shutdownWait
	shutdownWait = 2 * patience
	t.Cleanup(func() { shutdownWait = old })
	g := startAgent(t)

	var waits []*waitHook
	for i := range 10 {
		waits = append(waits, sendWait(t, g, "sess-quit-"+strconv.Itoa(i)))
	}
	eventually(t, "ten waits", func() bool { return strings.Count(g.stderr.String(), "event=follow ") == 10 })
	for _, w := range waits {
		select {
		case <-w.done:
			t.Fatalf("answered before the program quit: %d %q %v", w.status, w.text, w.err)
		default:
		}
	}
	g.end()
	// Each got its whole answer: none was cut off with its server.
	for _, w := range waits {
		if text := w.answer(t); text != "" {
			t.Errorf("released with %q", text)
		}
	}
}

// Rule 83: neither reasons nor prompts are in the log or in the stream of a
// phone without the right.
func TestRule83(t *testing.T) {
	const (
		reason  = "REASON-MARKER"
		changed = "CHANGED-REASON-MARKER"
		prompt  = "PROMPT-MARKER"
		session = "sess-rule83"
	)
	g := startAgent(t)
	token := editorToken(t, g)
	save := func(text string) {
		t.Helper()
		config := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
		config.Config.Settings.Talk.Keep = true
		config.Config.Reasons = model.List[model.Reason]{{ID: "rs_1", Text: text}}
		config.Config.Prompts = model.List[model.Prompt]{{ID: "pr_1", Name: "Stored", Text: prompt}}
		saveConfig(t, g.editor, token, config)
	}
	save(reason)

	full := pairPhone(t, g.editor, token)
	viewer := pairPhone(t, g.editor, token)
	status, data := call(t, http.MethodPatch, g.editor+"/admin/devices/"+viewer.id, `{"may":["keys","macros"]}`,
		"Authorization", "Bearer "+token)
	if status != http.StatusOK {
		t.Fatalf("rights: %d %s", status, data)
	}
	// Everything each phone's stream is sent.
	listen := func(p phone) (*syncBuffer, chan struct{}) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Deck-Auth", signature(p.id, p.key, http.MethodGet, "/api/events", ""))
		resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("stream: %v %+v", err, resp)
		}
		sent, ended := &syncBuffer{}, make(chan struct{})
		go func() {
			defer close(ended)
			defer resp.Body.Close()
			_, _ = io.Copy(sent, resp.Body)
		}()
		return sent, ended
	}
	fullSent, fullEnded := listen(full)
	viewerSent, viewerEnded := listen(viewer)
	has := func(sent *syncBuffer, what, text string) {
		t.Helper()
		eventually(t, what, func() bool { return strings.Contains(sent.String(), text) })
	}
	has(fullSent, "the phone's first list", "event: approvals")
	has(viewerSent, "the viewer's first list", "event: approvals")

	claudeEvent(t, g, "SessionStart", session, "/tmp/web", nil)
	claudeEvent(t, g, "Stop", session, "/tmp/web", nil)
	wait := sendWait(t, g, session)
	has(fullSent, "the session waits", `"canFollow":true`)
	act(t, full, "/api/session", model.SessionRequest{RID: model.NewID("q"), SessionID: session, Op: "follow",
		PromptID: "pr_1", Held: true})
	if text := wait.answer(t); !strings.HasSuffix(text, "\n\n"+prompt) {
		t.Fatalf("sent %q", text)
	}

	hook := askPermission(t, g.editor, g.data, session, "make deploy")
	has(fullSent, "the request", "make deploy")
	list := event(t, full.stream(t), model.EvApprovals, func(a model.Approvals) bool { return len(a.Items) == 1 })
	act(t, full, "/api/approval", model.ApprovalRequest{RID: model.NewID("q"), ID: list.Items[0].ID,
		Decision: model.Decision{Choice: "deny", ReasonID: "rs_1"}})
	select {
	case <-hook.done:
	case <-time.After(patience):
		t.Fatal("the request is still held")
	}
	if !strings.Contains(string(hook.body), "Denied by the user: "+reason) {
		t.Fatalf("the hook got %s", hook.body)
	}
	has(fullSent, "the first reason", reason)
	save(changed)
	has(fullSent, "the changed reason", changed)

	// A change after all of the above, which both phones are sent.
	claudeEvent(t, g, "UserPromptSubmit", session, "/tmp/web", map[string]any{"prompt": "go on"})
	has(fullSent, "the phone is up to date", `"status":"busy"`)
	has(viewerSent, "the viewer is up to date", `"status":"busy"`)
	g.end()
	for _, ended := range []chan struct{}{fullEnded, viewerEnded} {
		select {
		case <-ended:
		case <-time.After(patience):
			t.Fatal("a stream did not end")
		}
	}

	log, err := os.ReadFile(filepath.Join(g.data, "logs", "afterf12.log"))
	if err != nil || !strings.Contains(string(log), "event=follow session="+session) {
		t.Fatalf("the log was not looked at: %v", err)
	}
	for _, secret := range []string{reason, changed, prompt} {
		for what, said := range map[string]string{
			"the log": string(log), "stderr": g.stderr.String(), "stdout": g.stdout.String(),
			"the viewer's stream": viewerSent.String(),
		} {
			if strings.Contains(said, secret) {
				t.Errorf("%s holds %q", what, secret)
			}
		}
	}
	// No phone is sent the text of a prompt.
	if strings.Contains(fullSent.String(), prompt) || strings.Contains(viewerSent.String(), `"reasons"`) {
		t.Error("a stream holds what it must not")
	}
}
