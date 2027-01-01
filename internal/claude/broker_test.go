package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	agents "deck/internal/agent"
	"deck/internal/model"
)

const session = "11111111-1111-4111-8111-111111111111"

// harness is a Broker with recorded callbacks.
type harness struct {
	t *testing.T
	b *agents.Broker

	mu       sync.Mutex
	hold     string
	phones   int
	changes  [][]model.Approval
	events   []agents.Event
	notified []model.Approval
}

type notifyFunc func(model.Approval)

func (f notifyFunc) Notify(a model.Approval) { f(a) }

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, hold: model.HoldHandoff, phones: 1}
	h.b = agents.NewBroker(h.options())
	return h
}

func (h *harness) options() agents.Options {
	return agents.Options{
		Adapters: []agents.Adapter{Adapter{}},
		Hold:     func(string) string { h.mu.Lock(); defer h.mu.Unlock(); return h.hold },
		Phones: func() int {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.phones
		},
		Describe: func(id, cwd string) (string, string) { return "API refactor", filepath.Base(cwd) },
		Notify: notifyFunc(func(a model.Approval) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.notified = append(h.notified, a)
		}),
		OnChange: func(l []model.Approval) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.changes = append(h.changes, l)
		},
		OnEvent: func(e agents.Event) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.events = append(h.events, e)
		},
	}
}

func (h *harness) set(hold string, phones int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hold, h.phones = hold, phones
}

// pending is the last list given to OnChange.
func (h *harness) pending() []model.Approval {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.changes) == 0 {
		return nil
	}
	return h.changes[len(h.changes)-1]
}

// call is one hook request in flight.
type call struct {
	rec    *httptest.ResponseRecorder
	done   chan struct{}
	cancel context.CancelFunc
}

func (h *harness) start(event string, body []byte, header ...string) *call {
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest(http.MethodPost, "/hook/v1/"+event, bytes.NewReader(body)).WithContext(ctx)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	c := &call{rec: httptest.NewRecorder(), done: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(c.done)
		h.b.HandleHook(c.rec, r, Source, event)
	}()
	return c
}

func (c *call) finished() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// reply waits for the handler and returns the body of a 200 answer.
func (c *call) reply(t *testing.T) string {
	t.Helper()
	synctest.Wait()
	if !c.finished() {
		t.Fatal("the request is still held")
	}
	c.cancel()
	if c.rec.Code != http.StatusOK {
		t.Fatalf("status %d", c.rec.Code)
	}
	return c.rec.Body.String()
}

// hold sends a permission request and returns it with its approval.
func (h *harness) holdRequest(body []byte, header ...string) (*call, model.Approval) {
	h.t.Helper()
	before := len(h.pending())
	c := h.start(evPermissionRequest, body, header...)
	synctest.Wait()
	list := h.pending()
	if c.finished() || len(list) != before+1 {
		h.t.Fatalf("not held: finished=%v, pending %d, body %q", c.finished(), len(list), c.rec.Body)
	}
	return c, list[len(list)-1]
}

// send sends an event that is answered at once.
func (h *harness) send(event string, body []byte, header ...string) string {
	h.t.Helper()
	return h.start(event, body, header...).reply(h.t)
}

func (h *harness) decide(id string, d model.Decision) {
	h.t.Helper()
	if err := h.b.Decide(id, d); err != nil {
		h.t.Fatalf("Decide(%+v): %v", d, err)
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "model", "testdata", "hooks", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "replies", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// with returns a fixture with some top level fields replaced; nil removes one.
func with(t *testing.T, name string, fields map[string]any) []byte {
	t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal(fixture(t, name), &m); err != nil {
		t.Fatal(err)
	}
	for k, v := range fields {
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// request builds a permission request for a tool.
func request(t *testing.T, tool string, input any) []byte {
	t.Helper()
	return with(t, "permission-bash", map[string]any{
		"tool_name": tool, "tool_input": input, "permission_suggestions": nil,
	})
}

const multiQuestion = `{"session_id":"` + session + `","cwd":"/Users/me/Work/web","hook_event_name":"PermissionRequest",
"tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Which checks?","header":"Checks","options":[
{"label":"Lint","description":""},{"label":"Types","description":""},{"label":"Tests","description":""}],"multiSelect":true}]}}`

func TestReplies(t *testing.T) {
	zero := 0
	// Written out so that <, > and & reach the broker unescaped, as Claude sends them.
	plan := []byte(`{"session_id":"` + session + `","cwd":"/Users/me/Work/web","hook_event_name":"PermissionRequest",
		"tool_name":"ExitPlanMode","tool_input":{ "plan": "# Plan\n\n1. Read <config> & apply it.", "planFilePath": "/tmp/plan.md" }}`)

	cases := []struct {
		golden   string
		body     []byte
		decision model.Decision
	}{
		{"allow", fixture(t, "permission-bash"), model.Decision{Choice: "allow"}},
		{"always", fixture(t, "permission-bash"), model.Decision{Choice: "always", Held: true, Suggestion: &zero}},
		{"always-mode", fixture(t, "permission-edit"), model.Decision{Choice: "always", Held: true, Suggestion: &zero}},
		{"deny", fixture(t, "permission-bash"), model.Decision{Choice: "deny"}},
		{"deny-interrupt", fixture(t, "permission-bash"), model.Decision{Choice: "deny", Interrupt: true, Message: "Use pnpm <not> npm & retry"}},
		{"plan-deny", fixture(t, "permission-plan"), model.Decision{Choice: "deny"}},
		{"answer", fixture(t, "permission-question"), model.Decision{Choice: "answer", Answers: map[string]string{"Which framework?": "React"}}},
		{"answer-multi", []byte(multiQuestion), model.Decision{Choice: "answer", Answers: map[string]string{"Which checks?": "Lint, Tests"}}},
		{"plan-allow", plan, model.Decision{Choice: "allow"}},
	}
	for _, tc := range cases {
		t.Run(tc.golden, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				c, a := h.holdRequest(tc.body)
				h.decide(a.ID, tc.decision)
				if got, want := c.reply(t), golden(t, tc.golden); got != want {
					t.Errorf("reply\n got %s\nwant %s", got, want)
				}
				if got := c.rec.Header().Get("Content-Type"); got != "application/json" {
					t.Errorf("Content-Type %q", got)
				}
			})
		})
	}
	for _, tc := range []struct{ golden, event, fixture string }{
		{"stop-pre", evPreToolUse, "pre-tool-bash"},
		{"stop-post", evPostToolUse, "post-tool-bash"},
		{"stop-post", evPostToolUseFailure, "post-tool-failure"},
	} {
		t.Run(tc.event, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				h.b.RequestStop(session)
				if got, want := h.send(tc.event, fixture(t, tc.fixture)), golden(t, tc.golden); got != want {
					t.Errorf("reply\n got %s\nwant %s", got, want)
				}
			})
		})
	}
}

func TestPermissionFixtures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		base := func(a model.Approval) model.Approval {
			a.SessionID, a.Session, a.Project, a.Cwd = session, "API refactor", "web", "/Users/me/Work/web"
			a.CreatedAt, a.ExpiresAt = model.Ms(now), model.Ms(now.Add(agents.HandoffHold))
			a.Source, a.Stop = model.SourceClaude, true
			return a
		}
		testRule := model.List[model.AlwaysChoice]{{Index: 0, Label: "npm test"}}
		bash := model.Approval{
			Kind: "tool", Tool: "Bash", Title: "Run a command", Body: "npm test", BodyKind: "command",
			Reason: "Run test suite", Tier: "tap", Always: testRule, Why: "harmless",
		}
		subagent := bash
		subagent.Agent = "Explore"

		var plan struct {
			ToolInput struct {
				Plan string `json:"plan"`
			} `json:"tool_input"`
		}
		if err := json.Unmarshal(fixture(t, "permission-plan"), &plan); err != nil {
			t.Fatal(err)
		}

		want := map[string]model.Approval{
			"permission-bash": bash,
			"permission-bash-danger": {
				Kind: "tool", Tool: "Bash", Title: "Run a command", Body: "rm -rf node_modules",
				BodyKind: "command", Reason: "Remove node_modules", Tier: "hold", Why: "listed",
			},
			"permission-edit": {
				Kind: "tool", Tool: "Edit", Title: "Edit a file",
				Body:     "@ src/server.ts\n-const port = 3000;\n+const port = Number(process.env.PORT ?? 3000);",
				BodyKind: "diff", Tier: "tap", Why: "inside", Files: model.List[string]{""},
				Always: model.List[model.AlwaysChoice]{{Index: 0, Label: "file edits, and commands such as mv and cp"}},
			},
			"permission-write": {
				Kind: "tool", Tool: "Write", Title: "Create a file",
				Body: "@ notes.txt\n+Remember to update the changelog.", BodyKind: "diff", Tier: "tap",
				Why: "inside", Files: model.List[string]{"new"},
			},
			"permission-mcp": {
				Kind: "tool", Tool: "mcp__github__create_issue", Title: "Use github: create_issue",
				Body:     "{\n  \"title\": \"Login fails after the token expires\",\n  \"body\": \"Steps to reproduce:\\n1. Sign in\\n2. Wait for the token to expire\\n3. Reload the page\"\n}",
				BodyKind: "json", Tier: "hold", Why: "service",
			},
			"permission-question": {
				Kind: "question", Tool: "AskUserQuestion", Title: "Question", BodyKind: "text", Tier: "tap",
				Questions: model.List[model.Question]{{
					Question: "Which framework?", Header: "Framework",
					Options: model.List[model.Option]{
						{Label: "React", Description: "Component library"},
						{Label: "Vue", Description: "Progressive framework"},
						{Label: "Svelte", Description: "Compiled components"},
					},
				}},
			},
			"permission-plan": {
				Kind: "plan", Tool: "ExitPlanMode", Title: "Approve this plan",
				// Every field of the input is read: the plan's file too.
				Body: plan.ToolInput.Plan + "\nPlan file: /tmp/plan.md", BodyKind: "text", Tier: "tap", Why: "plan",
			},
			"permission-subagent": subagent,
		}

		files, err := filepath.Glob(filepath.Join("..", "model", "testdata", "hooks", "permission-*.json"))
		if err != nil || len(files) != len(want) {
			t.Fatalf("%d permission fixtures, %d expectations, %v", len(files), len(want), err)
		}
		ids := map[string]bool{}
		for name, w := range want {
			h := newHarness(t)
			c, got := h.holdRequest(fixture(t, name))
			if len(got.ID) != 22 || ids[got.ID] {
				t.Errorf("%s: ID %q", name, got.ID)
			}
			ids[got.ID] = true
			w = base(w)
			w.ID = got.ID
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(w)
			if !bytes.Equal(gotJSON, wantJSON) {
				t.Errorf("%s\n got %s\nwant %s", name, gotJSON, wantJSON)
			}
			h.b.ReleaseAll()
			if body := c.reply(t); body != "" {
				t.Errorf("%s: released with %q", name, body)
			}
			synctest.Wait()
			h.mu.Lock()
			if len(h.notified) != 1 || !reflect.DeepEqual(h.notified[0], got) {
				t.Errorf("%s: notified %d times", name, len(h.notified))
			}
			h.mu.Unlock()
		}
	})
}

func TestHandoffNoPhone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.set(model.HoldHandoff, 0)
		if body := h.send(evPermissionRequest, fixture(t, "permission-bash")); body != "" {
			t.Errorf("body %q", body)
		}
		// The request itself and its release.
		if h.pending() != nil || len(h.events) != 2 {
			t.Errorf("pending %v, events %d", h.pending(), len(h.events))
		}
		// Race mode holds without a phone.
		h.set(model.HoldRace, 0)
		c, _ := h.holdRequest(fixture(t, "permission-bash"))
		h.b.ReleaseAll()
		c.reply(t)
	})
}

// expires checks that a held request is released exactly after wait.
func expires(t *testing.T, h *harness, wait time.Duration, header ...string) {
	t.Helper()
	start := time.Now()
	c, a := h.holdRequest(fixture(t, "permission-bash"), header...)
	if a.ExpiresAt-a.CreatedAt != wait.Milliseconds() {
		t.Errorf("expires after %d ms", a.ExpiresAt-a.CreatedAt)
	}
	time.Sleep(wait - time.Since(start) - time.Millisecond)
	synctest.Wait()
	if c.finished() {
		t.Fatal("released too early")
	}
	time.Sleep(time.Millisecond)
	if body := c.reply(t); body != "" {
		t.Errorf("body %q", body)
	}
	if len(h.pending()) != 0 {
		t.Errorf("still pending: %v", h.pending())
	}
	if err := h.b.Decide(a.ID, model.Decision{Choice: "allow"}); err != agents.ErrGone {
		t.Errorf("Decide after expiry: %v", err)
	}
}

func TestHandoffTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		expires(t, newHarness(t), 45*time.Second)
	})
}

func TestRaceTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.set(model.HoldRace, 1)
		expires(t, h, 580*time.Second)
	})
}

func TestRaceByEntry(t *testing.T) {
	RaceEntries["test-entry"] = true
	defer delete(RaceEntries, "test-entry")
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		expires(t, h, agents.RaceHold, "X-Deck-Entry", "test-entry")
	})
}

func TestPhoneGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		handoff, _ := h.holdRequest(fixture(t, "permission-bash"))
		h.set(model.HoldRace, 1)
		race, _ := h.holdRequest(fixture(t, "permission-edit"))

		h.b.PhonesChanged(0)
		time.Sleep(4 * time.Second)
		h.b.PhonesChanged(1) // the phone returns
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if handoff.finished() {
			t.Fatal("released although a phone returned")
		}

		h.b.PhonesChanged(0)
		time.Sleep(3 * time.Second)
		h.b.PhonesChanged(0) // does not restart the grace period
		time.Sleep(2*time.Second - time.Millisecond)
		synctest.Wait()
		if handoff.finished() {
			t.Fatal("released before the grace period ended")
		}
		time.Sleep(time.Millisecond)
		if body := handoff.reply(t); body != "" {
			t.Errorf("body %q", body)
		}
		if race.finished() || len(h.pending()) != 1 {
			t.Fatal("a race item must stay")
		}
		h.b.ReleaseAll()
		race.reply(t)
	})
}

func TestGoneByDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(fixture(t, "permission-bash"))
		c.cancel()
		synctest.Wait()
		if !c.finished() || len(h.pending()) != 0 || c.rec.Body.Len() != 0 {
			t.Fatalf("finished=%v pending=%d body=%q", c.finished(), len(h.pending()), c.rec.Body)
		}
		if err := h.b.Decide(a.ID, model.Decision{Choice: "allow"}); err != agents.ErrGone {
			t.Errorf("Decide: %v", err)
		}
	})
}

func TestGoneByEvents(t *testing.T) {
	other := "22222222-2222-4222-8222-222222222222"
	cases := []struct {
		name, event, fixture string
		fields               map[string]any
		gone                 bool
	}{
		{"post tool", evPostToolUse, "post-tool-bash", nil, true},
		{"post tool failure", evPostToolUseFailure, "post-tool-failure", nil, true},
		{"post tool, subagent", evPostToolUse, "post-tool-bash", map[string]any{"agent_id": "ag_1"}, true},
		{"post tool, other input", evPostToolUse, "post-tool-bash", map[string]any{"tool_input": map[string]any{"command": "npm run x"}}, false},
		{"post tool, other tool", evPostToolUse, "post-tool-bash", map[string]any{"tool_name": "Read"}, false},
		{"post tool, other session", evPostToolUse, "post-tool-bash", map[string]any{"session_id": other}, false},
		{"pre tool", evPreToolUse, "pre-tool-bash", nil, false},
		{"prompt", evUserPromptSubmit, "prompt-submit", nil, true},
		{"stop", evStop, "stop", nil, true},
		{"stop failure", evStopFailure, "stop-failure", nil, true},
		{"interrupt", evInterrupt, "interrupt", nil, true},
		{"session end", evSessionEnd, "session-end", nil, true},
		{"stop, other session", evStop, "stop", map[string]any{"session_id": other}, false},
		{"notification", evNotification, "notification-permission", nil, false},
		{"session start", evSessionStart, "session-start", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				c, a := h.holdRequest(fixture(t, "permission-bash"))
				if body := h.send(tc.event, with(t, tc.fixture, tc.fields)); body != "" {
					t.Errorf("event body %q", body)
				}
				synctest.Wait()
				if c.finished() != tc.gone {
					t.Fatalf("finished = %v, want %v", c.finished(), tc.gone)
				}
				if tc.gone {
					if body := c.reply(t); body != "" || len(h.pending()) != 0 {
						t.Errorf("body %q, pending %d", body, len(h.pending()))
					}
					if err := h.b.Decide(a.ID, model.Decision{Choice: "allow"}); err != agents.ErrGone {
						t.Errorf("Decide: %v", err)
					}
					return
				}
				h.b.ReleaseAll()
				c.reply(t)
			})
		})
	}
}

func TestSubagentEventKeepsPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(fixture(t, "permission-subagent"))
		for event, name := range map[string]string{
			evUserPromptSubmit: "prompt-submit", evStop: "stop", evStopFailure: "stop-failure",
			evInterrupt: "interrupt", evSessionEnd: "session-end",
		} {
			h.send(event, with(t, name, map[string]any{"agent_id": "ag_2"}))
			if c.finished() || len(h.pending()) != 1 {
				t.Fatalf("%s from a subagent removed the prompt", event)
			}
		}
		h.decide(a.ID, model.Decision{Choice: "allow"})
		c.reply(t)
	})
}

func TestSecondDecisionGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(fixture(t, "permission-bash"))
		h.decide(a.ID, model.Decision{Choice: "allow"})
		for _, choice := range []string{"allow", "deny", "release", "bogus"} {
			if err := h.b.Decide(a.ID, model.Decision{Choice: choice}); err != agents.ErrGone {
				t.Errorf("second %s: %v", choice, err)
			}
		}
		if got := c.reply(t); got != golden(t, "allow") {
			t.Errorf("reply %s", got)
		}
		if err := h.b.Decide("nothing", model.Decision{Choice: "allow"}); err != agents.ErrGone {
			t.Errorf("unknown ID: %v", err)
		}
	})
}

func TestHoldRequired(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		zero := 0

		danger, a := h.holdRequest(fixture(t, "permission-bash-danger"))
		if err := h.b.Decide(a.ID, model.Decision{Choice: "allow"}); err != agents.ErrHold {
			t.Errorf("allow without held: %v", err)
		}
		h.decide(a.ID, model.Decision{Choice: "allow", Held: true})
		if got := danger.reply(t); got != golden(t, "allow") {
			t.Errorf("reply %s", got)
		}

		// "always" needs a hold even on tier tap.
		tap, a := h.holdRequest(fixture(t, "permission-bash"))
		if err := h.b.Decide(a.ID, model.Decision{Choice: "always", Suggestion: &zero}); err != agents.ErrHold {
			t.Errorf("always without held: %v", err)
		}
		h.decide(a.ID, model.Decision{Choice: "always", Suggestion: &zero, Held: true})
		tap.reply(t)

		// Deny and release never need one.
		for _, choice := range []string{"deny", "release"} {
			c, a := h.holdRequest(fixture(t, "permission-bash-danger"))
			h.decide(a.ID, model.Decision{Choice: choice})
			if got := c.reply(t); (got == "") != (choice == "release") {
				t.Errorf("%s: reply %q", choice, got)
			}
		}
	})
}

func TestChoicesByKind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		zero, seven := 0, 7
		answers := map[string]string{"Which framework?": "React"}
		cases := []struct {
			fixture string
			invalid []model.Decision
		}{
			{"permission-bash", []model.Decision{
				{Choice: "answer", Held: true, Answers: answers}, {Choice: ""}, {Choice: "yes", Held: true},
				{Choice: "always", Held: true}, {Choice: "always", Held: true, Suggestion: &seven},
			}},
			{"permission-question", []model.Decision{
				{Choice: "allow", Held: true}, {Choice: "always", Held: true, Suggestion: &zero},
			}},
			{"permission-plan", []model.Decision{
				{Choice: "answer", Answers: answers}, {Choice: "always", Held: true, Suggestion: &zero},
			}},
		}
		for _, tc := range cases {
			c, a := h.holdRequest(fixture(t, tc.fixture))
			for _, d := range tc.invalid {
				if err := h.b.Decide(a.ID, d); err != agents.ErrInvalid {
					t.Errorf("%s %+v: %v", tc.fixture, d, err)
				}
			}
			h.decide(a.ID, model.Decision{Choice: "release"})
			c.reply(t)
		}
	})
}

func TestTruncated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		body := with(t, "permission-write", map[string]any{
			"tool_input": map[string]any{
				"file_path": "/Users/me/Work/web/big.txt",
				"content":   strings.Repeat("é", agents.MaxShown),
			},
			"permission_suggestions": []any{map[string]any{"type": "setMode", "mode": "acceptEdits"}},
		})
		for _, d := range []model.Decision{{Choice: "deny"}, {Choice: "release"}} {
			c, a := h.holdRequest(body)
			if !a.Truncated || a.Tier != "hold" || len(a.Always) != 0 {
				t.Fatalf("truncated=%v tier=%s always=%v", a.Truncated, a.Tier, a.Always)
			}
			if len(a.Body) > agents.MaxShown || len(a.Body) < agents.MaxShown-4 || !utf8Valid(a.Body) {
				t.Fatalf("body of %d bytes", len(a.Body))
			}
			zero := 0
			for _, refused := range []model.Decision{
				{Choice: "allow", Held: true}, {Choice: "always", Held: true, Suggestion: &zero},
			} {
				if err := h.b.Decide(a.ID, refused); err != agents.ErrInvalid {
					t.Errorf("%s: %v", refused.Choice, err)
				}
			}
			h.decide(a.ID, d)
			c.reply(t)
		}

		// A cut question cannot be answered.
		long := strings.Repeat("x", agents.MaxShown+1)
		c, a := h.holdRequest(request(t, "AskUserQuestion", map[string]any{"questions": []any{
			map[string]any{"question": "Q", "options": []any{map[string]any{"label": long}}},
		}}))
		if !a.Truncated || a.Tier != "hold" {
			t.Errorf("question: truncated=%v tier=%s", a.Truncated, a.Tier)
		}
		answer := model.Decision{Choice: "answer", Held: true, Answers: map[string]string{"Q": long[:agents.MaxShown]}}
		if err := h.b.Decide(a.ID, answer); err != agents.ErrInvalid {
			t.Errorf("answer: %v", err)
		}
		h.b.ReleaseAll()
		c.reply(t)

		// Exactly at the limit nothing is cut.
		c, a = h.holdRequest(request(t, "Bash", map[string]any{"command": strings.Repeat("x", agents.MaxShown)}))
		if a.Truncated || len(a.Body) != agents.MaxShown {
			t.Errorf("at the limit: truncated=%v, %d bytes", a.Truncated, len(a.Body))
		}
		h.b.ReleaseAll()
		c.reply(t)
	})
}

// The name and the project are shown with a request. A cut in either makes it
// one that can't be allowed, like a cut body.
func TestLongNameOrProject(t *testing.T) {
	long := strings.Repeat("x", agents.MaxShown+1)
	for _, tc := range []struct{ name, session, project string }{
		{"name", long, "web"},
		{"project", "API refactor", long},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				o := h.options()
				o.Describe = func(string, string) (string, string) { return tc.session, tc.project }
				h.b = agents.NewBroker(o)
				// Without the long text this one has tier tap and an "always" choice.
				c, a := h.holdRequest(fixture(t, "permission-bash"))
				if !a.Truncated || a.Tier != "hold" || len(a.Always) != 0 {
					t.Errorf("truncated=%v tier=%s always=%v", a.Truncated, a.Tier, a.Always)
				}
				if len(a.Session) > agents.MaxShown || len(a.Project) > agents.MaxShown {
					t.Errorf("%d and %d bytes shown", len(a.Session), len(a.Project))
				}
				zero := 0
				for _, refused := range []model.Decision{
					{Choice: "allow", Held: true}, {Choice: "always", Held: true, Suggestion: &zero},
				} {
					if err := h.b.Decide(a.ID, refused); err != agents.ErrInvalid {
						t.Errorf("%s: %v", refused.Choice, err)
					}
				}
				h.b.ReleaseAll()
				c.reply(t)
			})
		})
	}
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "") == s }

func TestBodyLineLimit(t *testing.T) {
	// numbered returns n lines without a final newline.
	numbered := func(n int) string { return strings.Repeat("x\n", n-1) + "x" }
	suggestions := []any{map[string]any{"type": "setMode", "mode": "acceptEdits"}}
	command := func(body string) []byte {
		return with(t, "permission-bash", map[string]any{
			"tool_input": map[string]any{"command": body}, "permission_suggestions": suggestions,
		})
	}
	// The diff of a new file has a header line above the lines of the content.
	write := func(content string) []byte {
		return with(t, "permission-write", map[string]any{
			"tool_input":             map[string]any{"file_path": "/Users/me/Work/web/long.txt", "content": content},
			"permission_suggestions": suggestions,
		})
	}
	cases := []struct {
		name string
		body []byte
		cut  bool
		tier string
	}{
		{"command of 2000 lines", command(numbered(agents.MaxLines)), false, "hold"},
		{"command of 2001 lines", command(numbered(agents.MaxLines + 1)), true, "hold"},
		{"command of 2000 lines and a final newline", command(numbered(agents.MaxLines) + "\n"), true, "hold"},
		{"diff of 2000 lines", write(numbered(agents.MaxLines-1) + "\n"), false, "tap"},
		{"diff of 2001 lines", write(numbered(agents.MaxLines) + "\n"), true, "hold"},
		// Without a last line break one line more says so, and it counts.
		{"diff of 1999 lines that says one more", write(numbered(agents.MaxLines - 2)), false, "tap"},
		{"diff of 2000 lines that says one more", write(numbered(agents.MaxLines - 1)), true, "hold"},
	}
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		zero := 0
		for _, tc := range cases {
			c, a := h.holdRequest(tc.body)
			if n := strings.Count(a.Body, "\n") + 1; n != agents.MaxLines {
				t.Errorf("%s: %d lines", tc.name, n)
			}
			if a.Truncated != tc.cut || a.Tier != tc.tier || (len(a.Always) == 0) != tc.cut {
				t.Errorf("%s: truncated=%v tier=%s always=%v", tc.name, a.Truncated, a.Tier, a.Always)
			}
			if tc.cut {
				for _, refused := range []model.Decision{
					{Choice: "allow", Held: true}, {Choice: "always", Held: true, Suggestion: &zero},
				} {
					if err := h.b.Decide(a.ID, refused); err != agents.ErrInvalid {
						t.Errorf("%s, %s: %v", tc.name, refused.Choice, err)
					}
				}
				h.decide(a.ID, model.Decision{Choice: "deny"})
			} else {
				h.decide(a.ID, model.Decision{Choice: "allow", Held: true})
			}
			c.reply(t)
		}
	})
}

func TestAnswerValidation(t *testing.T) {
	input := map[string]any{"questions": []any{
		map[string]any{"question": "One\u202E?", "multiSelect": false, "options": []any{
			map[string]any{"label": "A\u200B"}, map[string]any{"label": "B"},
		}},
		map[string]any{"question": "Many?", "multiSelect": true, "options": []any{
			map[string]any{"label": "x"}, map[string]any{"label": "y, z"}, map[string]any{"label": "w"},
		}},
	}}
	const one, many = `One\u202E?`, "Many?"
	invalid := []map[string]string{
		nil,
		{one: "B"},
		{many: "x"},
		{one: "B", many: "x", "Other?": "x"},
		{"One\u202E?": "B", many: "x"},
		{one: "C", many: "x"},
		{one: "A\u200B", many: "x"},
		{one: "B, A\\u200B", many: "x"},
		{one: "B", many: ""},
		{one: "B", many: "w, x"},
		{one: "B", many: "x, x"},
		{one: "B", many: "x,w"},
		{one: "B", many: "x, "},
		{one: "B", many: "y"},
	}
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(request(t, "AskUserQuestion", input))
		if a.Questions[0].Question != one || a.Questions[0].Options[0].Label != `A\u200B` {
			t.Fatalf("shown %+v", a.Questions[0])
		}
		for _, answers := range invalid {
			if err := h.b.Decide(a.ID, model.Decision{Choice: "answer", Answers: answers}); err != agents.ErrInvalid {
				t.Errorf("%v: %v", answers, err)
			}
		}
		// The reply carries the texts as Claude sent them.
		h.decide(a.ID, model.Decision{Choice: "answer", Answers: map[string]string{one: `A\u200B`, many: "x, y, z, w"}})
		var got struct {
			HookSpecificOutput struct {
				Decision struct {
					UpdatedInput struct {
						Questions []any             `json:"questions"`
						Answers   map[string]string `json:"answers"`
					} `json:"updatedInput"`
				} `json:"decision"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(c.reply(t)), &got); err != nil {
			t.Fatal(err)
		}
		in := got.HookSpecificOutput.Decision.UpdatedInput
		want := map[string]string{"One\u202E?": "A\u200B", many: "x, y, z, w"}
		if !reflect.DeepEqual(in.Answers, want) || !reflect.DeepEqual(in.Questions, input["questions"]) {
			t.Errorf("answers %q, questions %v", in.Answers, in.Questions)
		}
	})
}

func TestUnreadableQuestions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		for _, input := range []any{map[string]any{}, map[string]any{"questions": []any{}}, map[string]any{"questions": "?"}} {
			if body := h.send(evPermissionRequest, request(t, "AskUserQuestion", input)); body != "" {
				t.Errorf("%v: body %q", input, body)
			}
		}
		if h.pending() != nil {
			t.Errorf("pending %v", h.pending())
		}
	})
}

func TestAlwaysRewrite(t *testing.T) {
	suggestions := []any{
		map[string]any{"type": "addRules", "behavior": "deny", "rules": []any{map[string]any{"toolName": "Bash", "ruleContent": "a"}}},
		map[string]any{"type": "addRules", "behavior": "allow", "destination": "userSettings", "rules": []any{
			map[string]any{"toolName": "Bash", "ruleContent": "git log:*"}, map[string]any{"toolName": "WebSearch"},
		}},
		map[string]any{"type": "setMode", "mode": "bypassPermissions", "destination": "session"},
		map[string]any{"type": "addDirectories", "directories": []any{"/"}},
		map[string]any{"type": "setMode", "mode": "acceptEdits", "destination": "userSettings"},
		map[string]any{"type": "addRules", "behavior": "allow", "rules": []any{}},
		map[string]any{"type": "addRules", "behavior": "allow", "rules": []any{map[string]any{"toolName": "Read", "ruleContent": "x\u202Ey"}}},
	}
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		body := with(t, "permission-bash", map[string]any{
			"tool_input": map[string]any{"command": "git log -p"}, "permission_suggestions": suggestions,
		})
		_, a := h.holdRequest(body)
		want := model.List[model.AlwaysChoice]{
			{Index: 1, Label: "git log -p, every WebSearch call"},
			{Index: 4, Label: "file edits, and commands such as mv and cp"},
			{Index: 6, Label: `Read x\u202Ey`},
		}
		if !reflect.DeepEqual(a.Always, want) {
			t.Fatalf("always %+v", a.Always)
		}
		h.b.ReleaseAll()

		for index, rule := range map[int]string{
			1: `{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"git log -p"},{"toolName":"WebSearch"}],"behavior":"allow","destination":"session"}`,
			4: `{"type":"setMode","mode":"acceptEdits","destination":"session"}`,
			6: `{"type":"addRules","rules":[{"toolName":"Read","ruleContent":"x` + "\u202E" + `y"}],"behavior":"allow","destination":"session"}`,
		} {
			c, a := h.holdRequest(body)
			h.decide(a.ID, model.Decision{Choice: "always", Held: true, Suggestion: &index})
			want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedPermissions":[` + rule + `]}}}`
			if got := c.reply(t); got != want {
				t.Errorf("index %d\n got %s\nwant %s", index, got, want)
			}
		}
	})
}

func TestAlwaysDropsWholeBash(t *testing.T) {
	rule := func(tool, content string) map[string]any {
		return map[string]any{"toolName": tool, "ruleContent": content}
	}
	add := func(rules ...any) map[string]any {
		return map[string]any{"type": "addRules", "behavior": "allow", "rules": rules}
	}
	var suggestions []any
	for _, tool := range []string{"Bash", "PowerShell", "Monitor"} {
		suggestions = append(suggestions, add(map[string]any{"toolName": tool}),
			add(rule(tool, "*")), add(rule(tool, "npm test"), rule(tool, "*")),
			add(rule(tool, ":*")), add(rule(tool, "ls *")), add(rule(tool, "npx foo *")), add(rule(tool, "  ")))
	}
	for _, r := range []model.PermissionRule{
		{ToolName: "Bash", RuleContent: "npm test"},
		{ToolName: "WebSearch"}, {ToolName: "mcp__github__create_issue"},
		{ToolName: "Read", RuleContent: "src/**"}, {ToolName: "WebFetch", RuleContent: "domain:example.com"},
	} {
		if broadRule(r) {
			t.Errorf("refused %+v", r)
		}
	}
	// An open rule for commands is offered only as the command of the request.
	for command, r := range map[string]model.PermissionRule{
		"git status -s":       {ToolName: "Bash", RuleContent: "git status *"},
		"git log -p":          {ToolName: "Bash", RuleContent: "git log:*"},
		"npm run test:unit x": {ToolName: "Monitor", RuleContent: " npm run test:unit * "},
	} {
		if got, ok := offeredRule(r, r.ToolName, command); !ok || got.RuleContent != command {
			t.Errorf("%+v for %q: %+v %v", r, command, got, ok)
		}
	}
	for _, r := range []model.PermissionRule{
		{ToolName: "Bash", RuleContent: "git *"}, {ToolName: "Bash", RuleContent: "git status*"},
		{ToolName: "Bash", RuleContent: "git * status *"}, {ToolName: "Bash", RuleContent: "git status * x"},
		{ToolName: "Bash", RuleContent: "git  status *"}, {ToolName: "Bash", RuleContent: "git 'x' *"},
		{ToolName: "Bash", RuleContent: "sudo ls *"}, {ToolName: "Bash", RuleContent: "python3 -m:*"},
		{ToolName: "Bash", RuleContent: "kubectl get *"}, {ToolName: "Read"}, {ToolName: "Edit"},
		{ToolName: "WebFetch"}, {ToolName: "mcp__github"}, {ToolName: "mcp__github__*"}, {ToolName: "mcp__*__x"},
		{ToolName: "Read", RuleContent: "*"}, {ToolName: "Read", RuleContent: "**"},
		{ToolName: "Edit", RuleContent: "/**"}, {ToolName: "Read", RuleContent: "//**"},
		{ToolName: "Read", RuleContent: "~/**"}, {ToolName: "WebFetch", RuleContent: "domain:*"},
	} {
		if !broadRule(r) {
			t.Errorf("offered %+v", r)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(with(t, "permission-bash", map[string]any{"permission_suggestions": suggestions}))
		if len(a.Always) != 0 {
			t.Errorf("offered %+v", a.Always)
		}
		for i := range suggestions {
			if err := h.b.Decide(a.ID, model.Decision{Choice: "always", Held: true, Suggestion: &i}); err != agents.ErrInvalid {
				t.Errorf("suggestion %d: %v", i, err)
			}
		}
		h.b.ReleaseAll()
		c.reply(t)
	})
}

func TestAlwaysMixedRules(t *testing.T) {
	good := map[string]any{"toolName": "Bash", "ruleContent": "npm test"}
	var suggestions []any
	for _, bad := range []map[string]any{
		{"toolName": "Bash", "ruleContent": "ls *"}, {"toolName": "Read"}, {"toolName": "Read", "ruleContent": "~/**"},
	} {
		for _, rules := range [][]any{{good, bad}, {bad, good}} {
			suggestions = append(suggestions, map[string]any{"type": "addRules", "behavior": "allow", "rules": rules})
		}
	}
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(with(t, "permission-bash", map[string]any{"permission_suggestions": suggestions}))
		if len(a.Always) != 0 {
			t.Errorf("offered %+v", a.Always)
		}
		for i := range suggestions {
			if err := h.b.Decide(a.ID, model.Decision{Choice: "always", Held: true, Suggestion: &i}); err != agents.ErrInvalid {
				t.Errorf("suggestion %d: %v", i, err)
			}
		}
		h.b.ReleaseAll()
		c.reply(t)
	})
}

// addRead is a suggestion with one Read rule for each content.
func addRead(contents ...string) map[string]any {
	var rules []any
	for _, c := range contents {
		rules = append(rules, map[string]any{"toolName": "Read", "ruleContent": c})
	}
	return map[string]any{"type": "addRules", "behavior": "allow", "rules": rules}
}

func TestAlwaysLabels(t *testing.T) {
	for _, tc := range []struct {
		name       string
		suggestion map[string]any
		label      string
	}{
		{"rules with content", addRead("src/**", "docs/**"), "Read src/**, Read docs/**"},
		{"rule without content", map[string]any{"type": "addRules", "behavior": "allow",
			"rules": []any{map[string]any{"toolName": "WebSearch"}}}, "every WebSearch call"},
		{"setMode acceptEdits", map[string]any{"type": "setMode", "mode": "acceptEdits"},
			"file edits, and commands such as mv and cp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				c, a := h.holdRequest(with(t, "permission-bash",
					map[string]any{"permission_suggestions": []any{tc.suggestion}}))
				want := model.List[model.AlwaysChoice]{{Index: 0, Label: tc.label}}
				if !reflect.DeepEqual(a.Always, want) {
					t.Errorf("always %+v", a.Always)
				}
				h.b.ReleaseAll()
				c.reply(t)
			})
		})
	}
}

func TestAlwaysLongDropped(t *testing.T) {
	x := func(n int) string { return strings.Repeat("x", n) }
	for _, tc := range []struct {
		name    string
		rules   []string
		offered bool
	}{
		{"200", []string{x(200)}, true},
		{"201", []string{x(201)}, false},
		{"200 characters in 400 bytes", []string{strings.Repeat("é", 200)}, true},
		{"joined to 200", []string{x(99), x(99)}, true},
		{"joined to 201", []string{x(99), x(100)}, false},
		// A hidden character is written as six: \u202E.
		{"hidden to 200", []string{x(194) + "\u202E"}, true},
		{"hidden to 201", []string{x(195) + "\u202E"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				c, a := h.holdRequest(with(t, "permission-bash", map[string]any{
					"tool_name": "Read", "tool_input": map[string]any{"file_path": "/Users/me/Work/web/a"},
					"permission_suggestions": []any{addRead(tc.rules...)},
				}))
				if got := len(a.Always) == 1; got != tc.offered || a.Truncated {
					t.Errorf("offered %v, truncated %v", got, a.Truncated)
				}
				zero := 0
				if !tc.offered {
					if err := h.b.Decide(a.ID, model.Decision{Choice: "always", Held: true, Suggestion: &zero}); err != agents.ErrInvalid {
						t.Errorf("Decide: %v", err)
					}
				}
				h.b.ReleaseAll()
				c.reply(t)
			})
		})
	}
}

func TestAlwaysAtMostThree(t *testing.T) {
	// The first and third are not offered and do not count.
	suggestions := []any{
		map[string]any{"type": "addDirectories", "directories": []any{"/"}},
		addRead("a"),
		addRead(strings.Repeat("x", 201)),
		addRead("b"), addRead("c"), addRead("d"), addRead("e"),
	}
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(with(t, "permission-bash", map[string]any{"permission_suggestions": suggestions}))
		want := model.List[model.AlwaysChoice]{{Index: 1, Label: "Read a"}, {Index: 3, Label: "Read b"}, {Index: 4, Label: "Read c"}}
		if !reflect.DeepEqual(a.Always, want) {
			t.Fatalf("always %+v", a.Always)
		}
		for _, index := range []int{5, 6} { // the fourth and fifth that would pass
			if err := h.b.Decide(a.ID, model.Decision{Choice: "always", Held: true, Suggestion: &index}); err != agents.ErrInvalid {
				t.Errorf("suggestion %d: %v", index, err)
			}
		}
		third := 4
		h.decide(a.ID, model.Decision{Choice: "always", Held: true, Suggestion: &third})
		c.reply(t)
	})
}

func TestDenyMessageCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(fixture(t, "permission-bash"))
		h.decide(a.ID, model.Decision{Choice: "deny", Message: strings.Repeat("é", 600)})
		if got := strings.Count(c.reply(t), "é"); got != 500 {
			t.Errorf("%d characters", got)
		}
	})
}

// Without a text of the Mac's, what Claude is told says what was asked.
func TestDenyTextOfAQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"The user skipped this question","interrupt":false}}}`
		c, a := h.holdRequest(fixture(t, "permission-question"))
		h.decide(a.ID, model.Decision{Choice: "deny"})
		if got := c.reply(t); got != want {
			t.Errorf("skipped\n got %s\nwant %s", got, want)
		}

		want = strings.Replace(want, `"interrupt":false`, `"interrupt":true`, 1)
		c, a = h.holdRequest(fixture(t, "permission-question"))
		h.decide(a.ID, model.Decision{Choice: "deny", Interrupt: true})
		if got := c.reply(t); got != want {
			t.Errorf("skipped and stopped\n got %s\nwant %s", got, want)
		}

		c, _ = h.holdRequest(fixture(t, "permission-question"))
		if !h.b.RequestStop(session) {
			t.Fatal("not immediate")
		}
		if got := c.reply(t); got != want {
			t.Errorf("stopped\n got %s\nwant %s", got, want)
		}
	})
}

func TestStopFlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		pre := fixture(t, "pre-tool-bash")
		if h.b.Stopping(session) || h.send(evPreToolUse, pre) != "" {
			t.Fatal("stopping before a request")
		}
		for event, name := range map[string]string{
			evStop: "stop", evStopFailure: "stop-failure", evInterrupt: "interrupt",
			evUserPromptSubmit: "prompt-submit", evSessionEnd: "session-end",
		} {
			if h.b.RequestStop(session) {
				t.Fatal("immediate with nothing pending")
			}
			// The flag stays for every tool hook until a clearing event.
			for range 2 {
				if got := h.send(evPreToolUse, pre); got != golden(t, "stop-pre") {
					t.Fatalf("pre: %q", got)
				}
			}
			if got := h.send(evNotification, fixture(t, "notification-permission")); got != "" || !h.b.Stopping(session) {
				t.Fatalf("notification: %q", got)
			}
			if got := h.send(event, fixture(t, name)); got != "" {
				t.Errorf("%s: %q", event, got)
			}
			if h.b.Stopping(session) || h.send(evPreToolUse, pre) != "" {
				t.Errorf("%s did not clear the flag", event)
			}
		}

		h.b.RequestStop(session)
		h.b.ClearStop(session)
		if h.b.Stopping(session) {
			t.Error("ClearStop")
		}

		h.b.RequestStop(session)
		time.Sleep(10*time.Minute - time.Millisecond)
		if !h.b.Stopping(session) {
			t.Error("flag ended early")
		}
		time.Sleep(time.Millisecond)
		if h.b.Stopping(session) || h.send(evPreToolUse, pre) != "" {
			t.Error("flag did not end after 10 minutes")
		}
	})
}

func TestStopWithPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		first, _ := h.holdRequest(fixture(t, "permission-bash-danger"))
		second, _ := h.holdRequest(fixture(t, "permission-plan"))
		other, o := h.holdRequest(with(t, "permission-bash", map[string]any{"session_id": "other"}))

		if !h.b.RequestStop(session) {
			t.Fatal("not immediate")
		}
		want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Denied from phone","interrupt":true}}}`
		if got := first.reply(t); got != want {
			t.Errorf("first %s", got)
		}
		want = strings.Replace(want, "Denied from phone", "Keep planning", 1)
		if got := second.reply(t); got != want {
			t.Errorf("second %s", got)
		}
		if h.b.Stopping(session) {
			t.Error("flag set although prompts were denied")
		}
		if list := h.pending(); len(list) != 1 || list[0].ID != o.ID || other.finished() {
			t.Errorf("other session: %v", list)
		}
		h.b.ReleaseAll()
		other.reply(t)
	})
}

// The events that end the turn of one agent, with their fixtures.
var turnEnds = map[string]string{
	evUserPromptSubmit: "prompt-submit", evStop: "stop", evStopFailure: "stop-failure", evInterrupt: "interrupt",
}

func TestStopFlagIgnoresSubagents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.b.RequestStop(session)
		events := maps.Clone(turnEnds)
		events[evSessionEnd] = "session-end"
		for event, name := range events {
			h.send(event, with(t, name, map[string]any{"agent_id": "ag_1"}))
			if !h.b.Stopping(session) {
				t.Fatalf("%s from a subagent cleared the flag", event)
			}
		}
		if got := h.send(evPreToolUse, fixture(t, "pre-tool-bash")); got != golden(t, "stop-pre") {
			t.Errorf("pre: %q", got)
		}
		h.send(evStop, fixture(t, "stop"))
		if h.b.Stopping(session) {
			t.Error("the main agent's Stop left the flag")
		}
	})
}

func TestMainStopKeepsSubagentPrompt(t *testing.T) {
	for event, name := range turnEnds {
		t.Run(event, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				main, _ := h.holdRequest(fixture(t, "permission-bash"))
				sub, s := h.holdRequest(fixture(t, "permission-subagent"))

				h.send(event, fixture(t, name))
				if body := main.reply(t); body != "" {
					t.Errorf("main prompt released with %q", body)
				}
				if list := h.pending(); sub.finished() || len(list) != 1 || list[0].ID != s.ID {
					t.Fatalf("subagent prompt gone: %v", list)
				}

				// The subagent's own event releases its prompt and no other.
				main, o := h.holdRequest(fixture(t, "permission-bash"))
				h.send(event, with(t, name, map[string]any{"agent_id": "ag_1"}))
				if body := sub.reply(t); body != "" {
					t.Errorf("subagent prompt released with %q", body)
				}
				if list := h.pending(); main.finished() || len(list) != 1 || list[0].ID != o.ID {
					t.Fatalf("main prompt gone: %v", list)
				}
				h.b.ReleaseAll()
				main.reply(t)
			})
		})
	}
}

func TestSessionEndClearsAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		main, _ := h.holdRequest(fixture(t, "permission-bash"))
		sub, _ := h.holdRequest(fixture(t, "permission-subagent"))
		second, _ := h.holdRequest(with(t, "permission-subagent", map[string]any{"agent_id": "ag_2"}))
		other, o := h.holdRequest(with(t, "permission-bash", map[string]any{"session_id": "other"}))

		h.send(evSessionEnd, with(t, "session-end", map[string]any{"agent_id": "ag_1"}))
		if len(h.pending()) != 4 {
			t.Fatalf("SessionEnd from a subagent left %v", h.pending())
		}
		h.b.RequestStop("flagged") // another session's flag is kept
		h.send(evSessionEnd, fixture(t, "session-end"))
		for _, c := range []*call{main, sub, second} {
			if body := c.reply(t); body != "" {
				t.Errorf("released with %q", body)
			}
		}
		if list := h.pending(); other.finished() || len(list) != 1 || list[0].ID != o.ID {
			t.Errorf("other session: %v", list)
		}
		if !h.b.Stopping("flagged") {
			t.Error("another session's flag was cleared")
		}
		h.b.ReleaseAll()
		other.reply(t)
	})
}

func TestNonDecisionBodiesEmpty(t *testing.T) {
	fixtures := map[string]string{
		evPermissionRequest: "permission-bash", evPreToolUse: "pre-tool-bash", evPostToolUse: "post-tool-bash",
		evPostToolUseFailure: "post-tool-failure", evUserPromptSubmit: "prompt-submit", evStop: "stop",
		evStopFailure: "stop-failure", evInterrupt: "interrupt", evSessionStart: "session-start",
		evNotification: "notification-permission", evSessionEnd: "session-end",
	}
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.set(model.HoldHandoff, 0)
		for event, name := range fixtures {
			if body := h.send(event, fixture(t, name)); body != "" {
				t.Errorf("%s: %q", event, body)
			}
		}
		// With no phone, the permission request is also released at once.
		if len(h.events) != len(fixtures)+1 {
			t.Errorf("%d events for %d calls", len(h.events), len(fixtures))
		}
	})
}

func TestEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		base := agents.Event{Source: "claude", SessionID: session, Cwd: "/Users/me/Work/web"}
		event := func(name, detail string) agents.Event {
			e := base
			e.Name, e.Detail = name, detail
			return e
		}
		h.send(evNotification, fixture(t, "notification-permission"), "X-Deck-Ppid", "4321", "X-Deck-Entry", "claude-vscode")
		h.send(evStopFailure, fixture(t, "stop-failure"), "X-Deck-Ppid", "-1", "X-Deck-Entry", "bad entry")
		h.send(evSessionEnd, fixture(t, "session-end"), "X-Deck-Ppid", "x", "X-Deck-Entry", strings.Repeat("a", 65))
		h.send(evStop, with(t, "stop", map[string]any{"background_tasks": []any{map[string]any{"id": "1"}}}))
		h.send(evInterrupt, with(t, "interrupt", map[string]any{"agent_id": "ag_1"}))

		first := event(evNotification, "permission_prompt")
		first.Pid, first.Entry = 4321, "claude-vscode"
		background := event(evStop, "")
		background.Background = true
		agent := event(evInterrupt, "stop")
		agent.AgentID = "ag_1"
		want := []agents.Event{first, event(evStopFailure, "rate_limit"), event(evSessionEnd, "other"), background, agent}
		// What is said in the conversation (spec 55.2); the subagent says nothing.
		want[1].Said = []agents.Said{{Kind: "error", Text: "rate_limit"}}
		want[3].Said = []agents.Said{{Kind: "answer", Text: "Done."}}
		if !reflect.DeepEqual(h.events, want) {
			t.Errorf("events\n got %+v\nwant %+v", h.events, want)
		}
	})
}

func TestBadRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		for _, tc := range []struct {
			event string
			body  []byte
			code  int
		}{
			{"Unknown", with(t, "stop", map[string]any{"hook_event_name": "Unknown"}), 400},
			{evStop, fixture(t, "permission-bash"), 400},
			{evPermissionRequest, fixture(t, "stop"), 400},
			{evStop, []byte("{"), 400},
			{evStop, nil, 400},
			{evStop, []byte("null"), 400},
			{evStop, bytes.Repeat([]byte(" "), agents.MaxBody+1), 413},
		} {
			c := h.start(tc.event, tc.body)
			synctest.Wait()
			c.cancel()
			if c.rec.Code != tc.code || c.rec.Body.Len() != 0 {
				t.Errorf("%s %.40q: %d %q, want %d", tc.event, tc.body, c.rec.Code, c.rec.Body, tc.code)
			}
		}
		if len(h.events) != 0 {
			t.Errorf("events %v", h.events)
		}
	})
}

func TestPendingLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		var calls []*call
		var ids []string
		for range 20 {
			c, a := h.holdRequest(fixture(t, "permission-bash"))
			calls, ids = append(calls, c), append(ids, a.ID)
		}
		if body := h.send(evPermissionRequest, fixture(t, "permission-bash")); body != "" {
			t.Errorf("21st: %q", body)
		}
		list := h.pending()
		if len(list) != 20 {
			t.Fatalf("%d pending", len(list))
		}
		for i, a := range list {
			if a.ID != ids[i] {
				t.Fatal("not oldest first")
			}
		}
		h.b.ReleaseAll()
		for _, c := range calls {
			c.reply(t)
		}
		if len(h.pending()) != 0 {
			t.Error("ReleaseAll left items")
		}
	})
}

func TestLogHidesSecrets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		h := newHarness(t)
		o := h.options()
		o.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
		h.b = agents.NewBroker(o)

		c, a := h.holdRequest(request(t, "Bash", map[string]any{"command": "echo s3cret", "description": "s3cret"}),
			"X-Deck-Entry", "cli")
		h.decide(a.ID, model.Decision{Choice: "deny", Message: "s3cret"})
		c.reply(t)
		h.send(evUserPromptSubmit, with(t, "prompt-submit", map[string]any{"prompt": "s3cret"}))

		out := log.String()
		for _, secret := range []string{"s3cret", "/Users/me", "transcript"} {
			if strings.Contains(out, secret) {
				t.Errorf("log contains %q:\n%s", secret, out)
			}
		}
		for _, part := range []string{"event=PermissionRequest", "session=" + session, "tool=Bash", "entry=cli"} {
			if !strings.Contains(out, part) {
				t.Errorf("log misses %q:\n%s", part, out)
			}
		}
	})
}

func TestMinimalOptions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.b = agents.NewBroker(agents.Options{Adapters: []agents.Adapter{Adapter{}}, Phones: func() int { return 1 }})
		c := h.start(evPermissionRequest, fixture(t, "permission-bash"))
		synctest.Wait()
		h.b.ReleaseAll()
		c.reply(t)
		h.send(evStop, fixture(t, "stop"))
	})
}

// released returns the EvReleased events so far.
func (h *harness) released() []agents.Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []agents.Event
	for _, e := range h.events {
		if e.Name == agents.EvReleased {
			out = append(out, e)
		}
	}
	return out
}

func TestReleasedEvent(t *testing.T) {
	// The request of a subagent, so that the agent ID can be checked.
	const agent = "ag_1"
	bash := func(t *testing.T) []byte { return fixture(t, "permission-subagent") }
	header := []string{"X-Deck-Ppid", "4321", "X-Deck-Entry", "cli"}

	// held holds a subagent's request, ends it with end and returns its reply.
	held := func(end func(h *harness, c *call, a model.Approval)) func(*testing.T, *harness) {
		return func(t *testing.T, h *harness) {
			c, a := h.holdRequest(bash(t), header...)
			if got := h.released(); len(got) != 0 {
				t.Fatalf("released while held: %+v", got)
			}
			end(h, c, a)
			c.reply(t)
		}
	}
	event := func(name, fixture string, fields map[string]any) func(*testing.T, *harness) {
		return func(t *testing.T, h *harness) {
			held(func(h *harness, _ *call, _ model.Approval) { h.send(name, with(t, fixture, fields)) })(t, h)
		}
	}
	// atOnce sends a request that gets an empty reply at once.
	atOnce := func(t *testing.T, h *harness, body []byte) {
		if reply := h.send(evPermissionRequest, body, header...); reply != "" {
			t.Errorf("reply %q", reply)
		}
	}

	cases := []struct {
		name     string
		released bool
		do       func(*testing.T, *harness)
	}{
		{"hold timed out", true, held(func(*harness, *call, model.Approval) { time.Sleep(agents.HandoffHold) })},
		{"phone grace ended", true, held(func(h *harness, _ *call, _ model.Approval) {
			h.b.PhonesChanged(0)
			time.Sleep(agents.PhoneGrace)
		})},
		{"release all", true, held(func(h *harness, _ *call, _ model.Approval) { h.b.ReleaseAll() })},
		{"decide release", true, held(func(h *harness, _ *call, a model.Approval) {
			h.decide(a.ID, model.Decision{Choice: "release"})
		})},
		{"no phone", true, func(t *testing.T, h *harness) {
			h.set(model.HoldHandoff, 0)
			atOnce(t, h, bash(t))
		}},
		{"list full", true, func(t *testing.T, h *harness) {
			var calls []*call
			for range agents.MaxPending {
				c, _ := h.holdRequest(fixture(t, "permission-bash"))
				calls = append(calls, c)
			}
			atOnce(t, h, bash(t))
			// A closed connection adds no event, unlike ReleaseAll.
			for _, c := range calls {
				c.cancel()
			}
		}},
		{"unreadable question", true, func(t *testing.T, h *harness) {
			atOnce(t, h, with(t, "permission-subagent", map[string]any{
				"tool_name": toolQuestion, "tool_input": map[string]any{},
			}))
		}},

		{"connection closed", false, held(func(_ *harness, c *call, _ model.Approval) { c.cancel() })},
		{"post tool", false, event(evPostToolUse, "post-tool-bash", map[string]any{"agent_id": agent})},
		{"post tool failure", false, event(evPostToolUseFailure, "post-tool-failure", map[string]any{"agent_id": agent})},
		{"prompt", false, event(evUserPromptSubmit, "prompt-submit", map[string]any{"agent_id": agent})},
		{"stop", false, event(evStop, "stop", map[string]any{"agent_id": agent})},
		{"stop failure", false, event(evStopFailure, "stop-failure", map[string]any{"agent_id": agent})},
		{"interrupt", false, event(evInterrupt, "interrupt", map[string]any{"agent_id": agent})},
		{"session end", false, event(evSessionEnd, "session-end", nil)},
		{"allowed", false, held(func(h *harness, _ *call, a model.Approval) {
			h.decide(a.ID, model.Decision{Choice: "allow", Held: true})
		})},
		{"denied", false, held(func(h *harness, _ *call, a model.Approval) {
			h.decide(a.ID, model.Decision{Choice: "deny"})
		})},
		{"denied by stop", false, held(func(h *harness, _ *call, _ model.Approval) { h.b.RequestStop(session) })},
		{"answered", false, func(t *testing.T, h *harness) {
			c, a := h.holdRequest(with(t, "permission-question", map[string]any{"agent_id": agent}), header...)
			h.decide(a.ID, model.Decision{Choice: "answer", Answers: map[string]string{"Which framework?": "React"}})
			c.reply(t)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				tc.do(t, h)
				synctest.Wait()
				var want []agents.Event
				if tc.released {
					want = []agents.Event{{
						Source: "claude", SessionID: session, Cwd: "/Users/me/Work/web", Name: agents.EvReleased,
						AgentID: agent, Entry: "cli", Pid: 4321,
					}}
				}
				if got := h.released(); !reflect.DeepEqual(got, want) {
					t.Errorf("released\n got %+v\nwant %+v", got, want)
				}
			})
		})
	}
}

func TestReleasedIsNotAHook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c := h.start(agents.EvReleased, with(t, "stop", map[string]any{"hook_event_name": agents.EvReleased}))
		synctest.Wait()
		c.cancel()
		if c.rec.Code != http.StatusBadRequest || c.rec.Body.Len() != 0 {
			t.Errorf("%d %q", c.rec.Code, c.rec.Body)
		}
		if len(h.events) != 0 {
			t.Errorf("events %+v", h.events)
		}
	})
}
