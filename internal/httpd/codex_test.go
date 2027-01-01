package httpd

// Codex behind the servers: rules 45, 49 and 50 of spec 43.8, the editor's four
// routes, the developer mode and a request that reaches a phone. Every Codex
// folder is a temporary one and every payload a made-up one.

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/actions"
	"deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/codex"
	"deck/internal/hookfile"
	"deck/internal/model"
	"deck/internal/sessions"
)

const (
	codexPayloads = "../model/testdata/hooks/codex"
	// sharedID is the session ID of the Codex payloads. Rule 45 gives it to
	// Claude too.
	sharedID = "22222222-2222-4222-8222-222222222222"
	codexID  = "codex/" + sharedID

	// The two answers Codex understands (spec 43.2), and the default denial.
	codexAllow     = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	codexDenyStart = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":`
	codexDeny      = codexDenyStart + `"Denied from phone"}}}`
)

// program knows both agents, with its parts connected as cmd/deck connects them,
// behind its two ports.
type program struct {
	*rig
	table                 *sessions.Table
	editorPort, phonePort *httptest.Server
	folder                string // the sessions work here
	rid                   int

	mu    sync.Mutex
	items []model.Approval // the last list the broker published
}

func newProgram(t *testing.T, options ...setup) *program {
	t.Helper()
	r := newRig(t, options...)
	p := &program{rig: r, folder: filepath.Join(t.TempDir(), "web")}
	var table *sessions.Table
	table = sessions.New(func() { r.hub.Update(func(s *model.State) { s.Sessions = table.View() }) })
	p.table = table
	approvers := func() int {
		n := 0
		for _, id := range r.hub.Devices() {
			if model.Allows(r.store.May(id), model.MayApprove) {
				n++
			}
		}
		return n
	}
	r.broker = agent.NewBroker(agent.Options{
		Adapters: []agent.Adapter{claude.Adapter{}, codex.Adapter{}},
		Phones:   approvers,
		Describe: table.Describe,
		OnChange: func(items []model.Approval) {
			r.hub.SetApprovals(items)
			table.SetApprovals(items)
			p.mu.Lock()
			defer p.mu.Unlock()
			p.items = items
		},
		OnEvent: func(e agent.Event) {
			r.follow.Event(e)
			table.Apply(e)
		},
		Log: r.deps.Log,
	})
	r.hub.OnPhones(func(int) { r.broker.PhonesChanged(approvers()) })
	r.deps.Broker = r.broker
	r.deps.Actions = actions.New(actions.Deps{
		Store:    r.store,
		Platform: r.deps.Platform,
		Macros:   r.macros,
		Broker:   r.broker,
		CLI:      r.deps.CLI,
		Sessions: table,
		Follow:   r.follow,
		Talk:     r.talk,
		RunDir:   t.TempDir(),
	})
	lan := r.phone.hosts.addrs.read
	r.phone = NewPhone(r.deps).(*phone)
	r.admin = NewAdmin(r.deps).(*admin)
	r.phone.hosts.addrs.read, r.admin.hosts.addrs.read = lan, lan
	p.editorPort, p.phonePort = server(t, r.admin), server(t, r.phone)
	return p
}

// phoneStream connects a phone and returns its stream.
func (p *program) phoneStream(d device) *stream {
	p.t.Helper()
	return openStream(p.t, p.phonePort, d).ready(p.t)
}

// start sends a hook call to the editor's port as the installed command does.
func (p *program) start(method, address, body string, change func(http.Header)) *boundaryCall {
	p.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	c := &boundaryCall{done: make(chan struct{}), hangUp: cancel}
	req, err := http.NewRequestWithContext(ctx, method, p.editorPort.URL+address, strings.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	req.Header.Set("X-Deck-Hook", p.store.HookToken())
	req.Header.Set("X-Deck-Ppid", "100")
	if change != nil {
		change(req.Header)
	}
	go func() {
		defer close(c.done)
		c.code, c.kind, c.body, c.err = boundaryDo(p.editorPort, req)
	}()
	p.t.Cleanup(func() {
		cancel()
		<-c.done
	})
	return c
}

// reply waits for the answer of a hook.
func (p *program) reply(c *boundaryCall) (int, string) {
	p.t.Helper()
	select {
	case <-c.done:
	case <-time.After(time.Minute):
		p.t.Fatal("the hook is still held")
	}
	if c.err != nil {
		p.t.Fatal(c.err)
	}
	return c.code, c.body
}

// event sends a hook call that is answered at once, with an empty body.
func (p *program) event(address, body string) {
	p.t.Helper()
	if code, reply := p.reply(p.start(http.MethodPost, address, body, nil)); code != http.StatusOK || reply != "" {
		p.t.Fatalf("%s: %d %q", address, code, reply)
	}
}

// ask sends a permission request and waits until n requests are held.
func (p *program) ask(address, body string, n int) *boundaryCall {
	p.t.Helper()
	c := p.start(http.MethodPost, address, body, nil)
	for deadline := time.Now().Add(time.Minute); len(p.pendingItems()) != n; {
		select {
		case <-c.done:
			p.t.Fatalf("the hook was answered at once: %d %q", c.code, c.body)
		default:
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%d requests are held, want %d", len(p.pendingItems()), n)
		}
		time.Sleep(time.Millisecond)
	}
	return c
}

func (p *program) pendingItems() []model.Approval {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.items
}

// send sends a signed action of a phone through the phone port. extra is the
// members of the body after "rid".
func (p *program) send(d device, path, extra string) (int, model.ErrorResponse) {
	p.t.Helper()
	p.rid++
	body := `{"rid":"c` + strconv.Itoa(p.rid) + `",` + extra + `}`
	req, err := http.NewRequest(http.MethodPost, p.phonePort.URL+path, strings.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", signature(d.id, d.key, http.MethodPost, path, body, time.Now()))
	code, _, answer, err := boundaryDo(p.phonePort, req)
	if err != nil {
		p.t.Fatal(err)
	}
	var refused model.ErrorResponse
	if code != http.StatusOK {
		if err := json.Unmarshal([]byte(answer), &refused); err != nil {
			p.t.Fatalf("%d %q: %v", code, answer, err)
		}
	}
	return code, refused
}

// decide answers an approval. rest is further members of the body.
func (p *program) decide(d device, id, decision, rest string) (int, model.ErrorResponse) {
	p.t.Helper()
	return p.send(d, "/api/approval", `"id":"`+id+`","decision":"`+decision+`"`+rest)
}

// payload is a payload of dir about the program's folder, with some top level
// fields replaced.
func (p *program) payload(dir, name string, fields map[string]any) string {
	p.t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		p.t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(data, &m); err != nil {
		p.t.Fatal(err)
	}
	m["cwd"] = p.folder
	for k, v := range fields {
		m[k] = v
	}
	out, err := json.Marshal(m)
	if err != nil {
		p.t.Fatal(err)
	}
	return string(out)
}

func (p *program) codexHook(name string, fields map[string]any) string {
	p.t.Helper()
	return p.payload(codexPayloads, name, fields)
}

// sameCall gives a payload the tool call of the payloads that ask to run a
// command, so that only the agent tells the two apart.
func sameCall(name string, fields map[string]any) map[string]any {
	if name == "permission-bash" || name == "post-tool-bash" {
		fields["tool_name"] = "Bash"
		fields["tool_input"] = map[string]any{"command": "npm test", "description": "Run test suite"}
	}
	return fields
}

// claudeHook is a Claude payload of the session that has Codex's session ID.
func (p *program) claudeHook(name string) string {
	p.t.Helper()
	return p.payload(boundaryHooks, name, sameCall(name, map[string]any{"session_id": sharedID}))
}

// sessionIDs lists the sessions of the table as "source id".
func (p *program) sessionIDs() []string {
	var ids []string
	for _, s := range p.table.View() {
		ids = append(ids, s.Source+" "+s.ID)
	}
	slices.Sort(ids)
	return ids
}

// Rule 45: the address alone decides which agent a hook belongs to.
func TestRule45(t *testing.T) {
	t.Run("addresses", func(t *testing.T) {
		p := newProgram(t)
		p.phoneStream(p.addDevice("Phone"))
		body := p.codexHook("permission-bash", nil)
		for _, address := range []string{
			"/hook/v1/copilot/PermissionRequest", "/hook/v1/copilot/Stop", "/hook/v1/claude/PermissionRequest",
			"/hook/v1/claude/Stop", "/hook/v1/Codex/Stop", "/hook/v1//Stop",
		} {
			code, reply := p.reply(p.start(http.MethodPost, address, body, nil))
			var got model.ErrorResponse
			if err := json.Unmarshal([]byte(reply), &got); err != nil || code != http.StatusNotFound || got.Error != model.ErrNotFound {
				t.Errorf("%s: %d %q", address, code, reply)
			}
		}
		for address, body := range map[string]string{
			// Events Codex has no hook for, and an event of another name.
			"/hook/v1/codex/PreToolUse":   p.codexHook("post-tool-bash", map[string]any{"hook_event_name": "PreToolUse"}),
			"/hook/v1/codex/Notification": p.codexHook("stop", map[string]any{"hook_event_name": "Notification"}),
			"/hook/v1/codex/":             p.codexHook("stop", nil),
			"/hook/v1/codex/codex/Stop":   p.codexHook("stop", nil),
			"/hook/v1/codex/SessionEnd":   p.codexHook("stop", nil),
			// Claude can't name a session of another agent.
			"/hook/v1/SessionStart": p.payload(boundaryHooks, "session-start", map[string]any{"session_id": codexID}),
		} {
			if code, reply := p.reply(p.start(http.MethodPost, address, body, nil)); code != http.StatusBadRequest || reply != "" {
				t.Errorf("%s: %d %q", address, code, reply)
			}
		}
		for name, c := range map[string]struct {
			method string
			change func(http.Header)
			want   int
		}{
			"no token":    {http.MethodPost, func(h http.Header) { h.Del("X-Deck-Hook") }, http.StatusForbidden},
			"wrong token": {http.MethodPost, func(h http.Header) { h.Set("X-Deck-Hook", p.store.ControlToken()) }, http.StatusForbidden},
			"a browser":   {http.MethodPost, func(h http.Header) { h.Set("Origin", "null") }, http.StatusForbidden},
			"not a POST":  {http.MethodGet, nil, http.StatusNotFound},
		} {
			start := p.codexHook("session-start", nil)
			if code, reply := p.reply(p.start(c.method, "/hook/v1/codex/SessionStart", start, c.change)); code != c.want {
				t.Errorf("%s: %d %q", name, code, reply)
			}
		}
		if ids, items := p.sessionIDs(), p.pendingItems(); len(ids) != 0 || len(items) != 0 {
			t.Errorf("refused calls left sessions %v and requests %v", ids, items)
		}
	})

	t.Run("the same session ID", func(t *testing.T) {
		p := newProgram(t)
		p.phoneStream(p.addDevice("Phone"))
		p.event("/hook/v1/UserPromptSubmit", p.claudeHook("prompt-submit"))
		p.event("/hook/v1/codex/UserPromptSubmit", p.codexHook("prompt-submit", nil))
		both := []string{"claude " + sharedID, "codex " + codexID}
		if got := p.sessionIDs(); !slices.Equal(got, both) {
			t.Fatalf("sessions = %v, want %v", got, both)
		}

		agents := []struct {
			source, prefix string
			hook           func(string) string
		}{
			{"claude", "/hook/v1/", p.claudeHook},
			{"codex", "/hook/v1/codex/", func(name string) string { return p.codexHook(name, sameCall(name, map[string]any{})) }},
		}
		held := func() map[string]model.Approval {
			m := map[string]model.Approval{}
			for _, a := range p.pendingItems() {
				m[a.Source] = a
			}
			return m
		}
		for _, end := range []struct{ event, file string }{
			{"PostToolUse", "post-tool-bash"}, {"UserPromptSubmit", "prompt-submit"}, {"Stop", "stop"},
			{"Interrupt", "interrupt"}, {"SessionEnd", "session-end"},
		} {
			for _, first := range []int{0, 1} {
				one, other := agents[first], agents[1-first]
				calls := map[string]*boundaryCall{}
				for i, a := range agents {
					calls[a.source] = p.ask(a.prefix+"PermissionRequest", a.hook("permission-bash"), i+1)
				}
				if got := held(); got["claude"].SessionID != sharedID || got["codex"].SessionID != codexID {
					t.Fatalf("held: %+v", got)
				}
				// The request is off the list before the event is answered.
				p.event(one.prefix+end.event, one.hook(end.file))
				if got := held(); len(got) != 1 || got[other.source].ID == "" {
					t.Fatalf("%s %s: held %v", one.source, end.event, got)
				}
				if code, reply := p.reply(calls[one.source]); code != http.StatusOK || reply != "" {
					t.Errorf("%s %s: its hook got %d %q", one.source, end.event, code, reply)
				}
				select {
				case <-calls[other.source].done:
					t.Fatalf("%s %s answered the hook of %s", one.source, end.event, other.source)
				default:
				}
				if end.event == "SessionEnd" {
					want := []string{both[1-first]}
					if got := p.sessionIDs(); !slices.Equal(got, want) {
						t.Errorf("after %s's end: sessions %v, want %v", one.source, got, want)
					}
				}
				p.event(other.prefix+end.event, other.hook(end.file))
				p.reply(calls[other.source])
				if got := held(); len(got) != 0 {
					t.Fatalf("still held: %v", got)
				}
			}
		}

		// What a payload says about itself doesn't count: Codex's Stop at
		// Claude's address is Claude's.
		c := p.ask("/hook/v1/codex/PermissionRequest", p.codexHook("permission-bash", nil), 1)
		p.event("/hook/v1/Stop", p.codexHook("stop", nil))
		if got := held(); len(got) != 1 || got["codex"].ID == "" {
			t.Fatalf("held: %v", got)
		}
		p.broker.ReleaseAll()
		p.reply(c)
	})
}

// A Codex request reaches a connected phone, and each answer comes back as the
// exact bytes.
func TestCodexAnswers(t *testing.T) {
	p := newProgram(t)

	// Without a phone it is given back at once.
	p.event("/hook/v1/codex/PermissionRequest", p.codexHook("permission-bash", nil))

	d := p.addDevice("Phone")
	st := p.phoneStream(d)
	// shown reads the stream until it lists one request, and returns it.
	shown := func() model.Approval {
		t.Helper()
		for {
			e := st.next(t)
			if e.name != model.EvApprovals {
				continue
			}
			if got := approvalsOf(t, e); len(got.Items) == 1 {
				return got.Items[0]
			}
		}
	}
	const request = "/hook/v1/codex/PermissionRequest"

	for _, c := range []struct {
		file, decision, rest, title, kind, want string
	}{
		{"permission-bash", "allow", `,"held":true`, "Run a command", model.BodyCommand, codexAllow},
		{"permission-bash", "deny", "", "Run a command", model.BodyCommand, codexDeny},
		{"permission-patch", "allow", `,"held":true`, "Change 3 files", model.BodyDiff, codexAllow},
		{"permission-patch", "deny", "", "Change 3 files", model.BodyDiff, codexDeny},
		{"permission-mcp", "release", "", "Use github: create_issue", model.BodyJSON, ""},
	} {
		hook := p.ask(request, p.codexHook(c.file, nil), 1)
		a := shown()
		if a.Source != "codex" || a.SessionID != codexID || a.Title != c.title || a.BodyKind != c.kind ||
			a.Session != "web" || a.Project != "Codex" || a.Tier != model.TierHold || a.Stop || len(a.Always) != 0 {
			t.Fatalf("%s: the phone was sent %+v", c.file, a)
		}
		if c.decision == "allow" {
			if code, e := p.decide(d, a.ID, "allow", ""); code != http.StatusConflict || e.Error != model.ErrHold {
				t.Errorf("%s without a hold: %d %+v", c.file, code, e)
			}
		}
		if code, e := p.decide(d, a.ID, c.decision, c.rest); code != http.StatusOK {
			t.Fatalf("%s, %s: %d %+v", c.file, c.decision, code, e)
		}
		code, reply := p.reply(hook)
		if code != http.StatusOK || reply != c.want {
			t.Errorf("%s, %s: %d %q, want %q", c.file, c.decision, code, reply, c.want)
		}
		if want := map[bool]string{true: "application/json", false: ""}[c.want != ""]; hook.kind != want {
			t.Errorf("%s, %s: Content-Type %q", c.file, c.decision, hook.kind)
		}
		// Rule 11: an answer is used once.
		if code, e := p.decide(d, a.ID, "deny", ""); code != http.StatusGone || e.Error != model.ErrGone {
			t.Errorf("a second answer: %d %+v", code, e)
		}
	}

	// Rule 11: what is cut can be denied but not allowed.
	long := p.codexHook("permission-bash", map[string]any{
		"tool_input": map[string]any{"command": strings.Repeat("a", 70<<10)}})
	hook := p.ask(request, long, 1)
	a := shown()
	if !a.Truncated {
		t.Fatal("not truncated")
	}
	if code, e := p.decide(d, a.ID, "allow", `,"held":true`); code != http.StatusBadRequest || e.Error != model.ErrInvalid {
		t.Errorf("truncated: %d %+v", code, e)
	}
	if code, e := p.decide(d, a.ID, "deny", ""); code != http.StatusOK {
		t.Errorf("deny of a truncated item: %d %+v", code, e)
	}
	if _, reply := p.reply(hook); reply != codexDeny {
		t.Errorf("reply = %q", reply)
	}
}

// Rule 50: what Codex can't do is not offered, and is refused if asked for.
func TestRule50(t *testing.T) {
	p := newProgram(t)
	d := p.addDevice("Phone")
	p.phoneStream(d)
	p.event("/hook/v1/codex/UserPromptSubmit", p.codexHook("prompt-submit", nil))

	stop := func(when string) {
		t.Helper()
		sessions := p.table.View()
		if len(sessions) != 1 || sessions[0].ID != codexID || sessions[0].CanStop {
			t.Fatalf("%s: sessions %+v", when, sessions)
		}
		code, e := p.send(d, "/api/session", `"sessionId":"`+codexID+`","op":"stop","held":true`)
		if code != http.StatusNotImplemented || e.Error != model.ErrUnsupported || e.Message != "Stop it at the computer" {
			t.Errorf("%s: stop: %d %+v", when, code, e)
		}
		if p.broker.Stopping(codexID) || p.table.View()[0].Stopping {
			t.Errorf("%s: the session is to stop", when)
		}
	}
	stop("while it works")

	hook := p.ask("/hook/v1/codex/PermissionRequest", p.codexHook("permission-bash", nil), 1)
	a := p.pendingItems()[0]
	if a.Stop || len(a.Always) != 0 {
		t.Errorf("offered: stop %v, always %v", a.Stop, a.Always)
	}
	for _, c := range []struct{ decision, rest string }{
		{"always", `,"held":true,"suggestion":0`},
		{"always", `,"held":true`},
		{"deny", `,"interrupt":true`},
		{"answer", `,"held":true,"answers":{"Which?":"This"}`},
	} {
		code, e := p.decide(d, a.ID, c.decision, c.rest)
		if code != http.StatusBadRequest || e.Error != model.ErrInvalid || e.Message != "This answer is not possible here" {
			t.Errorf("%s%s: %d %+v", c.decision, c.rest, code, e)
		}
	}
	stop("with a request held")
	if items := p.pendingItems(); len(items) != 1 || items[0].ID != a.ID {
		t.Fatalf("the request is not held any more: %+v", items)
	}
	select {
	case <-hook.done:
		t.Fatalf("the hook was answered: %q", hook.body)
	default:
	}
	if code, e := p.decide(d, a.ID, "allow", `,"held":true`); code != http.StatusOK {
		t.Fatalf("allow: %d %+v", code, e)
	}
	if _, reply := p.reply(hook); reply != codexAllow {
		t.Errorf("reply = %q", reply)
	}
}

// Rules 38 to 40 for a Codex request: its text and its answer are for a phone
// with "approve" only, and Codex waits for no other.
func TestCodexRights(t *testing.T) {
	p := newProgram(t)
	answers, watches := p.addPhone("Answers", model.MayApprove), p.addPhone("Watches", model.MaySessions)
	other := p.phoneStream(watches)
	const request = "/hook/v1/codex/PermissionRequest"
	body := p.codexHook("permission-bash", nil)

	// Rule 42: a phone that may not answer holds nothing up.
	p.event(request, body)

	answering := p.phoneStream(answers)
	hook := p.ask(request, body, 1)
	id := p.pendingItems()[0].ID
	// read returns what a stream is sent up to the next list of approvals.
	read := func(st *stream) (sent string, items []model.Approval) {
		t.Helper()
		for {
			e := st.next(t)
			sent += e.data
			if e.name == model.EvApprovals {
				return sent, approvalsOf(t, e).Items
			}
		}
	}
	if _, items := read(answering); len(items) != 1 || items[0].ID != id {
		t.Errorf("with approve: %+v", items)
	}
	if sent, items := read(other); len(items) != 0 || strings.Contains(sent, "npm test") {
		t.Errorf("without approve: %s", sent)
	}
	if code, e := p.decide(watches, id, "allow", `,"held":true`); code != http.StatusForbidden || e.Error != model.ErrForbidden {
		t.Errorf("without approve: %d %+v", code, e)
	}
	wantOK(t, p.editor("PATCH", "/admin/devices/"+answers.id, `{"may":["keys"]}`))
	if !answering.ended(time.Minute) {
		t.Fatal("the stream went on after the rights changed")
	}
	if code, e := p.decide(answers, id, "allow", `,"held":true`); code != http.StatusForbidden {
		t.Errorf("after approve was taken: %d %+v", code, e)
	}
	p.broker.ReleaseAll()
	if _, reply := p.reply(hook); reply != "" {
		t.Errorf("reply = %q", reply)
	}
}

// Rule 16 for Codex: neither the log nor what the editor is shown of a plan
// holds a request or the token.
func TestCodexLog(t *testing.T) {
	dir := t.TempDir()
	p := newProgram(t, func(d *Deps) { d.CodexDir = dir })
	d := p.addDevice("Phone")
	p.phoneStream(d)

	const command, reason, prompt = "command-marker --x", "reason-marker", "prompt-marker"
	p.event("/hook/v1/codex/UserPromptSubmit", p.codexHook("prompt-submit", map[string]any{"prompt": prompt}))
	hook := p.ask("/hook/v1/codex/PermissionRequest", p.codexHook("permission-bash", map[string]any{
		"tool_input": map[string]any{"command": command, "description": reason}}), 1)
	id := p.pendingItems()[0].ID
	// A denial with a text of its own is refused, and the text isn't logged.
	if code, e := p.decide(d, id, "deny", `,"message":"denial-marker"`); code != http.StatusBadRequest || e.Error != model.ErrInvalid {
		t.Errorf("deny with a text: %d %+v", code, e)
	}
	if code, e := p.decide(d, id, "deny", ""); code != http.StatusOK {
		t.Fatalf("deny: %d %+v", code, e)
	}
	p.reply(hook)
	w := p.editor("POST", "/admin/codex/plan", "")
	wantOK(t, w)
	plan := decode[model.ClaudePlan](t, w)
	wantOK(t, p.editor("POST", "/admin/codex/install", `{"planId":"`+plan.ID+`"}`))
	if strings.Contains(w.Body.String(), p.store.HookToken()) {
		t.Error("the plan holds the token")
	}

	written := p.log.String()
	// The log is in use, so finding nothing in it means something.
	if !strings.Contains(written, "session="+codexID) {
		t.Errorf("the log lacks the hook:\n%s", written)
	}
	for _, s := range []string{command, reason, prompt, "denial-marker", p.store.HookToken()} {
		if strings.Contains(written, s) {
			t.Errorf("the log holds %q:\n%s", s, written)
		}
	}
}

// Seen turns true with the first hook of Codex's, and with nothing else.
func TestCodexSeen(t *testing.T) {
	dir := t.TempDir()
	p := newProgram(t, func(d *Deps) { d.CodexDir = dir })
	seen := func() bool {
		t.Helper()
		w := p.editor("GET", "/admin/codex", "")
		wantOK(t, w)
		return decode[model.CodexStatus](t, w).Seen
	}
	start := p.codexHook("session-start", nil)
	p.event("/hook/v1/SessionStart", p.claudeHook("session-start"))
	p.reply(p.start(http.MethodPost, "/hook/v1/codex/SessionStart", start,
		func(h http.Header) { h.Set("X-Deck-Hook", "wrong") }))
	p.reply(p.start(http.MethodPost, "/hook/v1/copilot/SessionStart", start, nil))
	p.reply(p.start(http.MethodGet, "/hook/v1/codex/SessionStart", "", nil))
	if seen() {
		t.Fatal("seen before Codex called")
	}
	p.event("/hook/v1/codex/SessionStart", start)
	if !seen() {
		t.Error("not seen")
	}
}

// snapshot returns every file and folder below dir with its mode and bytes.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		var data []byte
		if info.Mode().IsRegular() {
			if data, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		files[name] = info.Mode().String() + " " + string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func putFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// codexPlanOf asks for a plan.
func codexPlanOf(t *testing.T, r *rig) model.ClaudePlan {
	t.Helper()
	w := r.editor("POST", "/admin/codex/plan", "")
	wantOK(t, w)
	return decode[model.ClaudePlan](t, w)
}

func installBody(id string) string { return `{"planId":"` + id + `"}` }

const msgAgain = "This is out of date. Show it again."

// otherHooks is a hooks file of somebody else's, laid out in its own way.
const otherHooks = `{ "description":"mine",
	"hooks": {
		"PermissionRequest": [ {"matcher":"Bash","hooks":[{"type":"command","command":"/usr/local/bin/audit <in> & wait"}]} ],
		"Stop":[{"hooks":[{ "type" : "command" , "command" : "say done", "timeout": 7 }]}]
	} }
`

// Rule 49: Codex's hooks.json changes only after a click, exactly as shown, with
// a backup, leaving all other bytes alone. No other Codex file is ever written.
func TestRule49(t *testing.T) {
	dir := t.TempDir()
	hooks := filepath.Join(dir, "hooks.json")
	putFile(t, hooks, otherHooks)
	putFile(t, filepath.Join(dir, "config.toml"), "model = \"x\"\n[[hooks.Stop]]\n")
	putFile(t, filepath.Join(dir, "auth.json"), "{}\n")
	putFile(t, filepath.Join(dir, "sessions", "one.jsonl"), "{}\n")
	requirements := filepath.Join(t.TempDir(), "requirements.toml")
	putFile(t, requirements, "x = 1\n")
	p := newProgram(t, func(d *Deps) { d.CodexDir, d.CodexRequirements = dir, requirements })
	r := p.rig
	before := snapshot(t, dir)
	unchanged := func(after string) {
		t.Helper()
		if now := snapshot(t, dir); !reflect.DeepEqual(now, before) {
			t.Fatalf("after %s the folder is %v", after, now)
		}
	}

	wantOK(t, r.editor("GET", "/admin/codex", ""))
	unchanged("the status")
	plan := codexPlanOf(t, r)
	unchanged("a plan")
	if plan.Path != hooks || !slices.Equal(plan.Added, codex.Events()) ||
		!strings.Contains(plan.After, "127.0.0.1:47801/hook/v1/codex/PermissionRequest") ||
		!strings.Contains(plan.After, r.store.HookHeaderPath()) || strings.Contains(plan.After, r.store.HookToken()) {
		t.Fatalf("plan = %+v", plan)
	}
	w := r.editor("POST", "/admin/codex/uninstall", "")
	wantOK(t, w)
	if n := decode[model.UninstallResponse](t, w).Removed; n != 0 {
		t.Errorf("removed %d of what was never added", n)
	}
	unchanged("an uninstall of nothing")

	// Only a plan that was shown for Codex installs.
	w = r.editor("POST", "/admin/claude/plan", `{"scope":"user"}`)
	wantOK(t, w)
	claudePlan := decode[model.ClaudePlan](t, w)
	for _, id := range []string{"", "pl_nothing", claudePlan.ID} {
		wantError(t, r.editor("POST", "/admin/codex/install", installBody(id)), 409, "conflict", msgAgain)
	}
	wantError(t, r.editor("POST", "/admin/claude/install", installBody(plan.ID)), 409, "conflict", msgAgain)
	wantError(t, r.editor("POST", "/admin/codex/install", `{"planId":"`+plan.ID+`","after":"{}"}`), 400, "invalid", "")
	wantError(t, r.editor("GET", "/admin/codex/install", ""), 404, "notfound", "")
	unchanged("refused installs")
	// Nor does anything Codex itself sends.
	p.phoneStream(p.addDevice("Phone"))
	for _, c := range []struct{ event, file string }{
		{"SessionStart", "session-start"}, {"UserPromptSubmit", "prompt-submit"}, {"PostToolUse", "post-tool-bash"},
		{"Stop", "stop"}, {"Interrupt", "interrupt"}, {"SessionEnd", "session-end"},
	} {
		p.event("/hook/v1/codex/"+c.event, p.codexHook(c.file, nil))
	}
	held := p.ask("/hook/v1/codex/PermissionRequest", p.codexHook("permission-patch", nil), 1)
	p.broker.ReleaseAll()
	p.reply(held)
	unchanged("Codex's hooks")

	w = r.editor("POST", "/admin/codex/install", installBody(plan.ID))
	wantOK(t, w)
	backup := filepath.Base(decode[model.InstallResponse](t, w).Backup)
	installed := snapshot(t, dir)
	mode := strings.Fields(before["hooks.json"])[0]
	if got := installed["hooks.json"]; got != mode+" "+plan.After {
		t.Errorf("hooks.json is not what was shown:\n%s", got)
	}
	if got := installed[backup]; !strings.HasPrefix(backup, "hooks.json.deck-backup-") || got != before["hooks.json"] {
		t.Errorf("backup %q = %q", backup, got)
	}
	delete(installed, backup)
	installed["hooks.json"] = before["hooks.json"]
	if !reflect.DeepEqual(installed, before) {
		t.Errorf("another file was written: %v", installed)
	}
	// The plan no longer fits the file.
	before = snapshot(t, dir)
	wantError(t, r.editor("POST", "/admin/codex/install", installBody(plan.ID)), 409, "conflict", hookfile.ErrChanged.Error())
	unchanged("an old plan")

	w = r.editor("POST", "/admin/codex/uninstall", "")
	wantOK(t, w)
	if n := decode[model.UninstallResponse](t, w).Removed; n != len(codex.Events()) {
		t.Errorf("removed = %d", n)
	}
	removed := snapshot(t, dir)
	// Ours are gone, and every other byte is as it was.
	if removed["hooks.json"] != mode+" "+otherHooks {
		t.Errorf("after uninstall:\n%s", removed["hooks.json"])
	}
	for name, got := range removed {
		old, known := before[name]
		switch {
		case name == "hooks.json" || known && got == old:
		case !known && strings.HasPrefix(name, "hooks.json.deck-backup-") && got == before["hooks.json"]:
		default:
			t.Errorf("uninstall wrote %s", name)
		}
	}

	// A file that changed since the plan, and files Codex would refuse.
	plan = codexPlanOf(t, r)
	putFile(t, hooks, `{"hooks":{}}`)
	before = snapshot(t, dir)
	wantError(t, r.editor("POST", "/admin/codex/install", installBody(plan.ID)), 409, "conflict", hookfile.ErrChanged.Error())
	unchanged("a changed file")
	for text, message := range map[string]string{
		"{":                        hookfile.ErrInvalidJSON.Error(),
		`{"hooks":{},"model":"x"}`: hookfile.ErrShape.Error(),
	} {
		putFile(t, hooks, text)
		before = snapshot(t, dir)
		wantError(t, r.editor("POST", "/admin/codex/plan", ""), 409, "conflict", message)
		unchanged("a plan for " + text)
	}

	// Without a file there is nothing to back up.
	if err := os.Remove(hooks); err != nil {
		t.Fatal(err)
	}
	before = snapshot(t, dir)
	plan = codexPlanOf(t, r)
	unchanged("a plan without a file")
	w = r.editor("POST", "/admin/codex/install", installBody(plan.ID))
	wantOK(t, w)
	if got := decode[model.InstallResponse](t, w).Backup; got != "" {
		t.Errorf("backup = %q", got)
	}
	installed = snapshot(t, dir)
	if got := installed["hooks.json"]; !strings.HasSuffix(got, " "+plan.After) {
		t.Errorf("hooks.json is not what was shown: %q", got)
	}
	delete(installed, "hooks.json")
	if !reflect.DeepEqual(installed, before) {
		t.Errorf("another file was written: %v", installed)
	}
}

// The four routes in every state of CodexStatus.
func TestCodexRoutes(t *testing.T) {
	const ours = `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"curl http://127.0.0.1:47801/hook/v1/codex/Stop","timeout":5}]}]}}`
	type files struct{ dir, requirements, preferences string }
	for name, c := range map[string]struct {
		arrange func(t *testing.T, f *files)
		want    model.CodexStatus
	}{
		"no folder is named":  {func(_ *testing.T, f *files) { f.dir = "" }, model.CodexStatus{Policy: "ok"}},
		"the path isn't full": {func(_ *testing.T, f *files) { f.dir = "codex-home" }, model.CodexStatus{Policy: "ok"}},
		"the folder is missing": {func(_ *testing.T, f *files) { f.dir = filepath.Join(f.dir, "none") },
			model.CodexStatus{Policy: "ok"}},
		"a file in its place": {func(t *testing.T, f *files) {
			f.dir = filepath.Join(f.dir, "file")
			putFile(t, f.dir, "")
		}, model.CodexStatus{Policy: "ok"}},
		"off": {func(*testing.T, *files) {}, model.CodexStatus{Found: true, Policy: "ok"}},
		"installed": {func(t *testing.T, f *files) { putFile(t, filepath.Join(f.dir, "hooks.json"), ours) },
			model.CodexStatus{Found: true, Installed: true, Policy: "ok"}},
		"company rules": {func(t *testing.T, f *files) { putFile(t, f.requirements, "a = 1\n") },
			model.CodexStatus{Found: true, Policy: "managed"}},
		"company preferences": {func(t *testing.T, f *files) { putFile(t, f.preferences, "") },
			model.CodexStatus{Found: true, Policy: "managed"}},
		"hooks are blocked": {func(t *testing.T, f *files) { putFile(t, f.requirements, "allow_managed_hooks_only = true\n") },
			model.CodexStatus{Found: true, Policy: "blocked"}},
		"config.toml has hooks too": {func(t *testing.T, f *files) {
			putFile(t, filepath.Join(f.dir, "config.toml"), "[[hooks.Stop]]\n")
		}, model.CodexStatus{Found: true, Policy: "ok", Both: true}},
	} {
		t.Run(name, func(t *testing.T) {
			// Where a relative name would lead: nothing here may be read.
			work := t.TempDir()
			putFile(t, filepath.Join(work, "hooks.json"), ours)
			putFile(t, filepath.Join(work, "config.toml"), "[[hooks.Stop]]\n")
			putFile(t, filepath.Join(work, "codex-home", "hooks.json"), ours)
			company := t.TempDir()
			f := files{t.TempDir(), filepath.Join(company, "requirements.toml"), filepath.Join(company, "codex.plist")}
			c.arrange(t, &f)
			r := newRig(t, func(d *Deps) {
				d.CodexDir, d.CodexRequirements, d.CodexPreferences = f.dir, f.requirements, f.preferences
			})
			t.Chdir(work) // after the rig, which reads a fixture by a relative path
			status := func() model.CodexStatus {
				t.Helper()
				w := r.editor("GET", "/admin/codex", "")
				wantOK(t, w)
				return decode[model.CodexStatus](t, w)
			}
			uninstall := func() int {
				t.Helper()
				w := r.editor("POST", "/admin/codex/uninstall", "")
				wantOK(t, w)
				return decode[model.UninstallResponse](t, w).Removed
			}
			if got := status(); got != c.want {
				t.Errorf("status = %+v, want %+v", got, c.want)
			}

			if !c.want.Found {
				before := snapshot(t, work)
				wantError(t, r.editor("POST", "/admin/codex/plan", ""), 409, "conflict", msgNoCodex)
				wantError(t, r.editor("POST", "/admin/codex/install", installBody("pl_x")), 409, "conflict", msgNoCodex)
				if n := uninstall(); n != 0 {
					t.Errorf("removed = %d", n)
				}
				if !reflect.DeepEqual(snapshot(t, work), before) {
					t.Error("the working folder was written")
				}
				if info, err := os.Stat(f.dir); filepath.IsAbs(f.dir) && err == nil && info.IsDir() {
					t.Error("the folder was created")
				}
				return
			}
			plan := codexPlanOf(t, r)
			wantOK(t, r.editor("POST", "/admin/codex/install", installBody(plan.ID)))
			on := c.want
			on.Installed = true
			if got := status(); got != on {
				t.Errorf("after install = %+v, want %+v", got, on)
			}
			if n := uninstall(); n != len(codex.Events()) {
				t.Errorf("removed = %d", n)
			}
			off := c.want
			off.Installed = false
			if got := status(); got != off {
				t.Errorf("after uninstall = %+v, want %+v", got, off)
			}
		})
	}

	t.Run("a hooks file that can't be read", func(t *testing.T) {
		dir := t.TempDir()
		putFile(t, filepath.Join(dir, "hooks.json"), "{")
		r := newRig(t, func(d *Deps) { d.CodexDir = dir })
		wantError(t, r.editor("GET", "/admin/codex", ""), 409, "conflict", claudecli.ErrInvalidJSON.Error())
		for _, route := range []string{"/admin/codex/plan", "/admin/codex/uninstall"} {
			wantError(t, r.editor("POST", route, ""), 409, "conflict", claudecli.ErrInvalidJSON.Error())
		}
	})

	t.Run("the folder goes after the plan", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "codex")
		putFile(t, filepath.Join(dir, "config.toml"), "")
		r := newRig(t, func(d *Deps) { d.CodexDir = dir })
		plan := codexPlanOf(t, r)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		wantError(t, r.editor("POST", "/admin/codex/install", installBody(plan.ID)), 409, "conflict", msgNoCodex)
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("the folder is back: %v", err)
		}
	})

	t.Run("the last five plans are kept", func(t *testing.T) {
		dir := t.TempDir()
		r := newRig(t, func(d *Deps) { d.CodexDir = dir })
		var ids []string
		for range 6 {
			ids = append(ids, codexPlanOf(t, r).ID)
		}
		wantError(t, r.editor("POST", "/admin/codex/install", installBody(ids[0])), 409, "conflict", msgAgain)
		wantOK(t, r.editor("POST", "/admin/codex/install", installBody(ids[1])))
	})
}

// In developer mode the user's own Codex folder is neither read nor written. A
// temporary folder stands in for the user's home.
func TestCodexDevMode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	own := filepath.Join(home, ".codex")
	putFile(t, filepath.Join(own, "hooks.json"), otherHooks)
	putFile(t, filepath.Join(own, "config.toml"), "[[hooks.Stop]]\n")
	putFile(t, filepath.Join(own, "sub", "hooks.json"), otherHooks)

	// refused wants all four routes to say no, and the folder untouched.
	refused := func(t *testing.T, dir string) {
		t.Helper()
		before := snapshot(t, own)
		r := newRig(t, func(d *Deps) { d.CodexDir, d.Dev = dir, true })
		const message = "Not available in developer mode"
		wantError(t, r.editor("GET", "/admin/codex", ""), 409, "conflict", message)
		wantError(t, r.editor("POST", "/admin/codex/plan", ""), 409, "conflict", message)
		wantError(t, r.editor("POST", "/admin/codex/install", installBody("pl_x")), 409, "conflict", message)
		wantError(t, r.editor("POST", "/admin/codex/uninstall", ""), 409, "conflict", message)
		if !reflect.DeepEqual(snapshot(t, own), before) {
			t.Error("the user's folder was written")
		}
	}
	link := func(t *testing.T, target, name string) {
		t.Helper()
		if err := os.Symlink(target, name); err != nil {
			t.Skipf("no links here: %v", err)
		}
	}

	for name, dir := range map[string]func(t *testing.T) string{
		"no folder is given":     func(*testing.T) string { return "" },
		"the path isn't full":    func(*testing.T) string { return "codex-home" },
		"the folder itself":      func(*testing.T) string { return own },
		"a folder in it":         func(*testing.T) string { return filepath.Join(own, "sub") },
		"a folder not yet there": func(*testing.T) string { return filepath.Join(own, "new") },
		"another spelling":       func(*testing.T) string { return filepath.Join(home, ".CODEX") },
		"a link to it": func(t *testing.T) string {
			dir := filepath.Join(t.TempDir(), "codex")
			link(t, own, dir)
			return dir
		},
		"hooks.json leads into it": func(t *testing.T) string {
			dir := t.TempDir()
			link(t, filepath.Join(own, "hooks.json"), filepath.Join(dir, "hooks.json"))
			return dir
		},
		"config.toml leads into it": func(t *testing.T) string {
			dir := t.TempDir()
			link(t, filepath.Join(own, "config.toml"), filepath.Join(dir, "config.toml"))
			return dir
		},
	} {
		t.Run(name, func(t *testing.T) { refused(t, dir(t)) })
	}

	t.Run("a given folder elsewhere", func(t *testing.T) {
		dir := t.TempDir()
		r := newRig(t, func(d *Deps) { d.CodexDir, d.Dev = dir, true })
		wantOK(t, r.editor("GET", "/admin/codex", ""))
		plan := codexPlanOf(t, r)

		// A link that appears after the plan is seen at the install.
		before := snapshot(t, own)
		hooks := filepath.Join(dir, "hooks.json")
		link(t, filepath.Join(own, "hooks.json"), hooks)
		wantError(t, r.editor("POST", "/admin/codex/install", installBody(plan.ID)),
			409, "conflict", "Not available in developer mode")
		if !reflect.DeepEqual(snapshot(t, own), before) {
			t.Error("the user's folder was written")
		}
		if err := os.Remove(hooks); err != nil {
			t.Fatal(err)
		}
		wantOK(t, r.editor("POST", "/admin/codex/install", installBody(plan.ID)))
		wantOK(t, r.editor("POST", "/admin/codex/uninstall", ""))
	})

	// Outside developer mode the user's own folder is the usual one.
	t.Run("not developer mode", func(t *testing.T) {
		r := newRig(t, func(d *Deps) { d.CodexDir = own })
		w := r.editor("GET", "/admin/codex", "")
		wantOK(t, w)
		if got := decode[model.CodexStatus](t, w); !got.Found || !got.Both {
			t.Errorf("status = %+v", got)
		}
	})
}
