package httpd

// Follow-ups to an agent, spec 65: the waiting hook, sending a stored prompt
// (rule 80), denying with a stored reason, and writing the waiting hook into a
// settings file (rule 82). Every settings file here is made by the test in a
// folder of its own, and a script stands in for Claude Code.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/claudecli"
	"deck/internal/model"
)

// followRead is what Claude reads before a prompt, spec 65.3.
const followRead = "The user of this session sent a follow-up from their own phone. " +
	"It is a prompt that they wrote and stored on this computer:\n\n"

// stored holds a text that a shell, a page or JSON could take for something
// else.
const stored = "Say \"$HOME\" and `date`, 100% of it.\n\n  Then: <b> & 'done' \\n \u00e9"

// until waits until ok holds.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never happened: %s", what)
		}
	}
}

// waitingHook is the call of the waiting hook of a session, as the installed
// command makes it.
func (p *program) waitingHook(session string) *boundaryCall {
	p.t.Helper()
	body, err := json.Marshal(map[string]any{"session_id": session, "hook_event_name": "Stop"})
	if err != nil {
		p.t.Fatal(err)
	}
	return p.start(http.MethodPost, "/hook/v1/follow", string(body), nil)
}

// listen sends the waiting hook of a session that has none and returns once it
// waits.
func (p *program) listen(session string) *boundaryCall {
	p.t.Helper()
	c := p.waitingHook(session)
	until(p.t, "the session waits", func() bool { return p.follow.Has(session) })
	return c
}

// text is what the waiting hook was answered with.
func (p *program) text(c *boundaryCall) string {
	p.t.Helper()
	code, reply := p.reply(c)
	if code != http.StatusOK || c.kind != "text/plain; charset=utf-8" {
		p.t.Fatalf("the waiting hook got %d %q %q", code, c.kind, reply)
	}
	return reply
}

// stillWaits fails if the waiting hook was answered.
func (p *program) stillWaits(what, session string, c *boundaryCall) {
	p.t.Helper()
	select {
	case <-c.done:
		p.t.Fatalf("%s: the wait ended with %q", what, c.body)
	default:
	}
	if !p.follow.Has(session) {
		p.t.Fatalf("%s: the session no longer waits", what)
	}
}

// finishedSession makes the session of the test files one that has finished a
// turn.
func (p *program) finishedSession() {
	p.t.Helper()
	for _, event := range [][2]string{{"SessionStart", "session-start"}, {"UserPromptSubmit", "prompt-submit"}, {"Stop", "stop"}} {
		p.event("/hook/v1/"+event[0], p.payload(boundaryHooks, event[1], nil))
	}
}

// followBody is the body of the operation "follow", after "rid".
func followBody(session, prompt string, held bool) string {
	return `"sessionId":"` + session + `","op":"follow","promptId":"` + prompt + `","held":` + strconv.FormatBool(held)
}

// Rule 80: a follow-up is sent only by a hold, with the right "sessions", to a
// session that waits, once, and as stored.
func TestRule80(t *testing.T) {
	p := newProgram(t)
	config, rev := p.store.Config()
	config.Prompts = append(config.Prompts,
		model.Prompt{ID: "pr_stored", Name: "Stored", Text: stored},
		model.Prompt{ID: "pr_blank", Name: "Blank", Text: " \n\t "})
	if _, err := p.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	d := p.addDevice("Phone")
	p.finishedSession()
	session := boundarySession

	refused := func(what string, d device, body string, status int, code, message string) {
		t.Helper()
		got, answer := p.send(d, "/api/session", body)
		if got != status || answer.Error != code || answer.Message != message {
			t.Errorf("%s: %d %+v, want %d %q %q", what, got, answer, status, code, message)
		}
	}
	const notWaiting = "This session isn't waiting any more"
	refused("nobody waits", d, followBody(session, "pr_stored", true),
		http.StatusConflict, model.ErrConflict, notWaiting)

	wait := p.listen(session)
	refused("a tap", d, followBody(session, "pr_stored", false), http.StatusConflict, model.ErrHold, "Hold to send")
	refused("without held", d, `"sessionId":"`+session+`","op":"follow","promptId":"pr_stored"`,
		http.StatusConflict, model.ErrHold, "Hold to send")
	without := p.addDevice("Without sessions")
	if _, err := p.store.SetDeviceMay(without.id, []string{model.MayKeys, model.MayApprove}); err != nil {
		t.Fatal(err)
	}
	refused("without the right", without, followBody(session, "pr_stored", true),
		http.StatusForbidden, model.ErrForbidden, "Not allowed on this phone")
	refused("an unknown prompt", d, followBody(session, "pr_gone", true),
		http.StatusNotFound, model.ErrNotFound, "This prompt no longer exists")
	refused("a blank prompt", d, followBody(session, "pr_blank", true),
		http.StatusBadRequest, model.ErrInvalid, "Enter the prompt")
	refused("an unknown session", d, followBody("gone", "pr_stored", true),
		http.StatusNotFound, model.ErrNotFound, "This session no longer exists")
	// No other operation on the session ends the wait.
	for _, op := range []string{"ack", "jump", "prompt"} {
		p.send(d, "/api/session", `"sessionId":"`+session+`","op":"`+op+`","held":true,"promptId":"pr_stored"`)
	}
	p.stillWaits("after what was refused", session, wait)
	if view := p.talk.View(session, 0); slices.ContainsFunc(view.Entries,
		func(e model.TalkEntry) bool { return e.Text == stored }) {
		t.Error("what wasn't sent is in the conversation")
	}
	before := len(p.talk.View(session, 0).Entries)

	// Two phones hold at the same moment: one of them sends.
	other := p.addDevice("Second phone")
	bodies := [2]string{
		`{"rid":"both",` + followBody(session, "pr_stored", true) + `}`,
		`{"rid":"both",` + followBody(session, "pr_stored", true) + `}`,
	}
	var codes [2]int
	var start sync.WaitGroup
	var done sync.WaitGroup
	start.Add(1)
	for i, phone := range []device{d, other} {
		done.Go(func() {
			start.Wait()
			codes[i] = p.post(phone, "/api/session", bodies[i]).Code
		})
	}
	start.Done()
	done.Wait()
	sorted := slices.Sorted(slices.Values(codes[:]))
	if !slices.Equal(sorted, []int{http.StatusOK, http.StatusConflict}) {
		t.Fatalf("two phones: %v", codes)
	}
	if got, want := p.text(wait), followRead+stored; got != want {
		t.Errorf("the hook got %q, want %q", got, want)
	}
	entries := p.talk.View(session, 0).Entries
	if len(entries) != before+1 || entries[len(entries)-1].Kind != "prompt" || entries[len(entries)-1].Text != stored {
		t.Errorf("the conversation: %+v", entries)
	}
	refused("once", d, followBody(session, "pr_stored", true), http.StatusConflict, model.ErrConflict, notWaiting)

	// The same request again is answered as before and sends nothing, though the
	// session waits again.
	winner := d
	if codes[1] == http.StatusOK {
		winner = other
	}
	again := p.listen(session)
	if w := p.post(winner, "/api/session", bodies[0]); w.Code != http.StatusOK {
		t.Errorf("the same request again: %d %s", w.Code, w.Body)
	}
	p.stillWaits("after the same request again", session, again)

	// A session that waits gets no prompt that another is sent.
	const second = "22222222-2222-4222-8222-222222222222"
	// Another process: one of the first's would take its place.
	if code, reply := p.reply(p.start(http.MethodPost, "/hook/v1/SessionStart",
		p.payload(boundaryHooks, "session-start", map[string]any{"session_id": second}),
		func(h http.Header) { h.Set("X-Deck-Ppid", "200") })); code != http.StatusOK || reply != "" {
		t.Fatalf("second session: %d %q", code, reply)
	}
	beside := p.listen(second)
	w := p.post(d, "/api/session", `{"rid":"last",`+followBody(session, "pr_test", true)+`}`)
	wantOK(t, w)
	if answer := decode[model.ActionResponse](t, w); answer != (model.ActionResponse{Status: "ok"}) {
		t.Errorf("answer %+v", answer)
	}
	if got, want := p.text(again), followRead+"Run the test suite and fix failures."; got != want {
		t.Errorf("the hook got %q, want %q", got, want)
	}
	p.stillWaits("the other session", second, beside)

	for _, secret := range []string{"$HOME", "Run the test suite"} {
		if strings.Contains(p.log.String(), secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
}

// The waiting hook's address: who may call it, what it answers and when.
func TestFollowHook(t *testing.T) {
	p := newProgram(t)
	const session = "33333333-3333-4333-8333-333333333333"

	// ask is one call over the port, and says how long the answer says it is.
	ask := func(method, token, body string) (int, int64, string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, method, p.editorPort.URL+"/hook/v1/follow", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Deck-Hook", token)
		resp, err := p.editorPort.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, resp.ContentLength, string(data)
	}
	token := p.store.HookToken()
	body := `{"session_id":"` + session + `"}`

	if code, _, _ := ask(http.MethodPost, "wrong", body); code != http.StatusForbidden {
		t.Errorf("a wrong token: %d", code)
	}
	if code, _, _ := ask(http.MethodGet, token, body); code != http.StatusNotFound {
		t.Errorf("GET: %d", code)
	}
	// Answered at once, with nothing: nothing names a session of Claude's.
	for _, unusable := range []string{"", "not JSON", "{}", `{"session_id":7}`, `{"session_id":"codex/x"}`} {
		if code, length, text := ask(http.MethodPost, token, unusable); code != http.StatusOK || length != 0 || text != "" {
			t.Errorf("%q: %d, length %d, %q", unusable, code, length, text)
		}
	}
	if p.follow.Has(session) || p.follow.Has("codex/x") {
		t.Fatal("something waits")
	}

	// The answer says its length, with a text and without.
	for _, want := range []string{"A text\nof two lines", ""} {
		answered := make(chan struct{})
		go func() {
			defer close(answered)
			until(t, "the session waits", func() bool { return p.follow.Has(session) })
			if want == "" {
				// A tool of the session ends the wait, without a text.
				p.event("/hook/v1/PreToolUse", p.payload(boundaryHooks, "pre-tool-bash", map[string]any{"session_id": session}))
			} else if !p.follow.Send(session, want) {
				t.Error("not sent")
			}
		}()
		code, length, text := ask(http.MethodPost, token, body)
		<-answered
		if code != http.StatusOK || length != int64(len(want)) || text != want {
			t.Errorf("%q: %d, length %d, %q", want, code, length, text)
		}
	}

	// The waiting hook is no hook of the broker's: it names no session.
	quiet := p.listen("44444444-4444-4444-8444-444444444444")
	if ids := p.sessionIDs(); slices.ContainsFunc(ids, func(id string) bool { return strings.Contains(id, "4444") }) {
		t.Errorf("sessions %v", ids)
	}
	// A hook that goes away no longer waits.
	quiet.hangUp()
	until(t, "the wait ends with its hook", func() bool { return !p.follow.Has("44444444-4444-4444-8444-444444444444") })

	if log := p.log.String(); !strings.Contains(log, "event=follow session="+session) || strings.Contains(log, "two lines") {
		t.Errorf("the log:\n%s", log)
	}
}

// nextEvent is the name and data of the next event of a stream.
func nextEvent(t *testing.T, s *stream) (string, string) {
	t.Helper()
	e := s.next(t)
	return e.name, e.data
}

// A denial with a stored reason, and the reasons on the stream.
func TestDenyWithReason(t *testing.T) {
	p := newProgram(t)
	save := func(change func(c *model.Config)) {
		t.Helper()
		config, rev := p.store.Config()
		change(&config)
		if _, err := p.store.SaveConfig(config, rev); err != nil {
			t.Fatal(err)
		}
	}
	reasons := func(texts ...string) func(*model.Config) {
		return func(c *model.Config) {
			c.Reasons = model.List[model.Reason]{}
			for i, text := range texts {
				c.Reasons = append(c.Reasons, model.Reason{ID: "rs_" + strconv.Itoa(i+1), Text: text})
			}
		}
	}
	const first = "Explain first what this does and why."
	save(reasons(first, "Second reason."))
	d := p.addDevice("Phone")
	phone := p.phoneStream(d)
	viewerDevice := p.addDevice("Viewer")
	if _, err := p.store.SetDeviceMay(viewerDevice.id, []string{model.MaySessions, model.MayKeys}); err != nil {
		t.Fatal(err)
	}
	viewer := openStream(t, p.phonePort, viewerDevice)
	var sent []string
	for range 4 {
		_, data := nextEvent(t, viewer)
		sent = append(sent, data)
	}

	hook := p.ask("/hook/v1/PermissionRequest", p.payload(boundaryHooks, "permission-bash", nil), 1)
	id := p.pendingItems()[0].ID
	// list reads until the phone's stream sends requests, and returns them.
	list := func() (model.Approvals, string) {
		t.Helper()
		for {
			if name, data := nextEvent(t, phone); name == model.EvApprovals {
				var a model.Approvals
				if err := json.Unmarshal([]byte(data), &a); err != nil {
					t.Fatal(err)
				}
				return a, data
			}
		}
	}
	held, _ := list()
	if len(held.Items) != 1 || len(held.Reasons) != 2 || held.Reasons[0] != (model.Reason{ID: "rs_1", Text: first}) {
		t.Fatalf("the phone was sent %+v", held)
	}

	for _, wrong := range []struct{ decision, rest string }{
		{"allow", `,"held":true`},
		{"always", `,"held":true,"suggestion":0`},
		{"release", ``},
		{"deny", `,"interrupt":true`},
	} {
		code, e := p.decide(d, id, wrong.decision, wrong.rest+`,"reasonId":"rs_1"`)
		if code != http.StatusBadRequest || e.Error != model.ErrInvalid {
			t.Errorf("a reason with %s%s: %d %+v", wrong.decision, wrong.rest, code, e)
		}
	}
	code, e := p.decide(d, id, "deny", `,"reasonId":"rs_9"`)
	if code != http.StatusNotFound || e.Error != model.ErrNotFound || e.Message != "This reason no longer exists" {
		t.Errorf("an unknown reason: %d %+v", code, e)
	}
	if code, e := p.decide(viewerDevice, id, "deny", `,"reasonId":"rs_1"`); code != http.StatusForbidden {
		t.Errorf("without the right: %d %+v", code, e)
	}
	if n := len(p.pendingItems()); n != 1 {
		t.Fatalf("%d requests are held", n)
	}
	if code, e := p.decide(d, id, "deny", `,"reasonId":"rs_1"`); code != http.StatusOK {
		t.Fatalf("deny: %d %+v", code, e)
	}
	if _, reply := p.reply(hook); !strings.Contains(reply, `"behavior":"deny","message":"Denied by the user: `+first+`",`) {
		t.Errorf("the hook got %s", reply)
	}

	// empty reads until the phone has been sent that nothing waits.
	empty := func() {
		t.Helper()
		for {
			if a, _ := list(); len(a.Items) == 0 {
				return
			}
		}
	}
	empty()
	codexCall := p.ask("/hook/v1/codex/PermissionRequest", p.codexHook("permission-bash", nil), 1)
	if waiting, _ := list(); len(waiting.Items) != 1 {
		t.Fatalf("the phone was sent %+v", waiting)
	}
	if code, e := p.decide(d, p.pendingItems()[0].ID, "deny", `,"reasonId":"rs_2"`); code != http.StatusOK {
		t.Fatalf("deny of Codex: %d %+v", code, e)
	}
	if _, reply := p.reply(codexCall); reply != codexDenyStart+`"Denied by the user: Second reason."}}}` {
		t.Errorf("Codex was told %s", reply)
	}
	empty()

	// Changed reasons send the list again.
	save(reasons("Another reason."))
	changed, _ := list()
	if len(changed.Reasons) != 1 || changed.Reasons[0].Text != "Another reason." {
		t.Errorf("after a change: %+v", changed)
	}
	save(reasons())
	if none, data := list(); len(none.Reasons) != 0 || strings.Contains(data, "reasons") {
		t.Errorf("without reasons: %s", data)
	}
	// A save that leaves them sends no list: the next event is the state that a
	// hook changes.
	save(func(c *model.Config) { c.Settings.KeepAwake = !c.Settings.KeepAwake })
	p.event("/hook/v1/UserPromptSubmit", p.payload(boundaryHooks, "prompt-submit", map[string]any{"prompt": "go on"}))
	for {
		name, data := nextEvent(t, phone)
		if name == model.EvApprovals {
			t.Errorf("a list without a change: %s", data)
		}
		if name == model.EvState && strings.Contains(data, `"status":"busy"`) {
			break
		}
	}

	// The phone without the right was sent no reason at any time.
	for !strings.Contains(sent[len(sent)-1], `"status":"busy"`) {
		_, data := nextEvent(t, viewer)
		sent = append(sent, data)
	}
	for _, data := range sent {
		for _, secret := range []string{first, "Second reason.", "Another reason.", `"reasons"`} {
			if strings.Contains(data, secret) {
				t.Errorf("the viewer was sent %s", data)
			}
		}
	}
	for _, secret := range []string{first, "Second reason.", "Another reason."} {
		if strings.Contains(p.log.String(), secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
}

// versionStub is a script that stands in for Claude Code: it prints line for
// --version, and fails with "".
func versionStub(t *testing.T, line string) *claudecli.CLI {
	t.Helper()
	script := "#!/bin/sh\necho '" + line + "'\n"
	if line == "" {
		script = "#!/bin/sh\nexit 1\n"
	}
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return claudecli.New(path, "/usr/bin:/bin", time.Now)
}

// Rule 82: the waiting hook is written only after it was shown, and only for a
// version that knows it. Turning it off gives back the file as it was with the
// hooks alone.
func TestRule82(t *testing.T) {
	logDuration(t)
	var cli *claudecli.CLI
	r := newRig(t, func(d *Deps) { d.CLI = func() *claudecli.CLI { return cli } })

	// plan asks for a plan, and answers with the status and the refusal.
	plan := func(follow bool) (model.ClaudePlan, int, model.ErrorResponse) {
		t.Helper()
		w := r.editor(http.MethodPost, "/admin/claude/plan", `{"scope":"user","follow":`+strconv.FormatBool(follow)+`}`)
		if w.Code != http.StatusOK {
			return model.ClaudePlan{}, w.Code, decode[model.ErrorResponse](t, w)
		}
		return decode[model.ClaudePlan](t, w), w.Code, model.ErrorResponse{}
	}
	install := func(p model.ClaudePlan) {
		t.Helper()
		wantOK(t, r.editor(http.MethodPost, "/admin/claude/install", `{"planId":"`+p.ID+`"}`))
	}
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(r.settings)
		if os.IsNotExist(err) {
			return ""
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	follows := func() bool {
		t.Helper()
		w := r.editor(http.MethodGet, "/admin/claude?scope=user", "")
		wantOK(t, w)
		return decode[model.ClaudeStatus](t, w).Follow
	}

	const own = `{
  "model": "opus",
  "hooks": {
    "Stop": [
      { "hooks": [ { "type": "command", "command": "say done" } ] }
    ]
  }
}
`
	for name, start := range map[string]string{"no file": "", "a file of the user's": own} {
		t.Run(name, func(t *testing.T) {
			if err := os.RemoveAll(r.settings); err != nil {
				t.Fatal(err)
			}
			if start != "" {
				if err := os.WriteFile(r.settings, []byte(start), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			// An older version and an unknown one: refused, and nothing is
			// written. The hooks alone are shown to them as before.
			for _, line := range []string{"2.1.332 (Claude Code)", "2.0.999", "1.9.999", "2.1", "2.1.333-beta",
				"v2.1.400", "nonsense", " ", "", "no program"} {
				cli = nil
				if line != "no program" {
					cli = versionStub(t, line)
				}
				_, code, refusal := plan(true)
				if code != http.StatusConflict || refusal.Error != model.ErrConflict ||
					refusal.Message != "Needs Claude Code 2.1.333 or newer" {
					t.Errorf("version %q: %d %+v", line, code, refusal)
				}
				alone, code, _ := plan(false)
				if code != http.StatusOK || strings.Contains(alone.After, "asyncRewake") || strings.Contains(alone.After, "/follow") {
					t.Errorf("version %q, the hooks alone: %d %s", line, code, alone.After)
				}
			}
			if got := read(); got != start {
				t.Fatalf("a plan wrote %q", got)
			}
			for _, line := range []string{"2.1.1000", "2.2.0", "10.0.0", "2.1.333 (Claude Code)"} {
				cli = versionStub(t, line)
				if _, code, refusal := plan(true); code != http.StatusOK {
					t.Errorf("version %q: %d %+v", line, code, refusal)
				}
			}

			cli = versionStub(t, "2.1.333 (Claude Code)")
			alone, _, _ := plan(false)
			install(alone)
			hooks := read()
			if follows() {
				t.Error("the waiting hook is told before it is there")
			}
			with, _, _ := plan(true)
			if got := read(); got != hooks {
				t.Fatalf("showing the waiting hook wrote %q", got)
			}
			if strings.Count(with.After, `"asyncRewake": true`) != 1 || !strings.Contains(with.After, `"timeout": 28800`) ||
				!slices.Equal(with.Added, alone.Added) {
				t.Errorf("shown: %v %s", with.Added, with.After)
			}
			wantError(t, r.editor(http.MethodPost, "/admin/claude/install", `{"planId":"pl_none"}`),
				http.StatusConflict, model.ErrConflict, "This is out of date. Show it again.")
			install(with)
			if got := read(); got != with.After {
				t.Errorf("written %q, shown %q", got, with.After)
			}
			if !follows() {
				t.Error("the waiting hook isn't told")
			}
			off, _, _ := plan(false)
			install(off)
			if got := read(); got != hooks {
				t.Errorf("turned off:\n%s\nwith the hooks alone:\n%s", got, hooks)
			}
			if follows() {
				t.Error("still told")
			}

			// Turning Claude off takes the waiting hook too.
			with, _, _ = plan(true)
			install(with)
			w := r.editor(http.MethodPost, "/admin/claude/uninstall", `{"scope":"user"}`)
			wantOK(t, w)
			if removed := decode[model.UninstallResponse](t, w).Removed; removed != len(claudecli.Events())+1 {
				t.Errorf("removed %d", removed)
			}
			if got := read(); strings.Contains(got, "/hook/v1/") || follows() {
				t.Errorf("after turning Claude off: %s", got)
			}
		})
	}
}
