package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	agents "deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/model"
	"deck/internal/sessions"
)

const (
	sessionText = "22222222-2222-4222-8222-222222222222" // Codex's own session ID in the test files
	session     = "codex/" + sessionText
)

// The permission requests among the test files.
var permissionFiles = []string{
	"permission-bash", "permission-bash-escalated", "permission-bash-network", "permission-mcp",
	"permission-patch", "permission-permissions", "permission-stdin", "permission-subagent", "permission-unknown",
}

// The other test files and their events.
var eventFiles = map[string]string{
	"session-start": evSessionStart, "prompt-submit": evUserPromptSubmit, "stop": evStop,
	"post-tool-bash": evPostToolUse, "interrupt": evInterrupt, "session-end": evSessionEnd,
}

// harness is a Broker with both agents, its session table and recorded callbacks.
type harness struct {
	t     *testing.T
	b     *agents.Broker
	table *sessions.Table

	mu     sync.Mutex
	hold   string
	phones int
	list   []model.Approval
	events []agents.Event
}

func newHarness(t *testing.T, more ...agents.Adapter) *harness {
	h := &harness{t: t, hold: model.HoldHandoff, phones: 1, table: sessions.New(nil)}
	h.b = agents.NewBroker(agents.Options{
		Adapters: append([]agents.Adapter{claude.Adapter{}, Adapter{}}, more...),
		Hold:     func(string) string { h.mu.Lock(); defer h.mu.Unlock(); return h.hold },
		Phones:   func() int { h.mu.Lock(); defer h.mu.Unlock(); return h.phones },
		Describe: h.table.Describe,
		OnChange: func(items []model.Approval) {
			h.table.SetApprovals(items)
			h.mu.Lock()
			defer h.mu.Unlock()
			h.list = items
		},
		OnEvent: func(e agents.Event) {
			h.table.Apply(e)
			h.mu.Lock()
			defer h.mu.Unlock()
			h.events = append(h.events, e)
		},
	})
	return h
}

func (h *harness) set(hold string, phones int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hold, h.phones = hold, phones
}

func (h *harness) pending() []model.Approval {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.list
}

// seen returns the events so far and forgets them.
func (h *harness) seen() []agents.Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	events := h.events
	h.events = nil
	return events
}

// status is the status of a listed session, or "" without one.
func (h *harness) status(id string) string {
	for _, s := range h.table.View() {
		if s.ID == id {
			return s.Status
		}
	}
	return ""
}

// call is one hook request in flight.
type call struct {
	rec    *httptest.ResponseRecorder
	done   chan struct{}
	cancel context.CancelFunc
}

func (h *harness) start(source, event string, body []byte, header ...string) *call {
	ctx, cancel := context.WithCancel(context.Background())
	path := "/hook/v1/" + source + "/" + event
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body)).WithContext(ctx)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	c := &call{rec: httptest.NewRecorder(), done: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(c.done)
		h.b.HandleHook(c.rec, r, source, event)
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

// holdRequest sends a permission request and returns it with its approval.
func (h *harness) holdRequest(source string, body []byte, header ...string) (*call, model.Approval) {
	h.t.Helper()
	before := len(h.pending())
	c := h.start(source, evPermissionRequest, body, header...)
	synctest.Wait()
	list := h.pending()
	if c.finished() || len(list) != before+1 {
		h.t.Fatalf("not held: finished=%v, pending %d, body %q", c.finished(), len(list), c.rec.Body)
	}
	return c, list[len(list)-1]
}

// send sends a Codex event that is answered at once.
func (h *harness) send(event string, body []byte, header ...string) string {
	h.t.Helper()
	return h.start(Source, event, body, header...).reply(h.t)
}

func (h *harness) decide(id string, d model.Decision) {
	h.t.Helper()
	if err := h.b.Decide(id, d); err != nil {
		h.t.Fatalf("Decide(%+v): %v", d, err)
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "model", "testdata", "hooks", "codex", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// with returns a test file with some top level fields replaced; nil removes one.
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
	return with(t, "permission-bash", map[string]any{"tool_name": tool, "tool_input": input})
}

// The exact replies Codex understands, written out.
const (
	wantAllow  = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	wantDenied = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Denied from phone"}}}`
)

func TestRule46(t *testing.T) {
	zero := 0
	wantText := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Use pnpm <not> npm & \"retry\"\n"}}}`
	long := strings.Repeat("é", 600)
	wantLong := strings.Replace(wantDenied, "Denied from phone", strings.Repeat("é", 500), 1)

	// Every answer a phone can give: what it gets back, and what Codex gets.
	answers := []struct {
		name     string
		decision model.Decision
		err      error
		reply    string
	}{
		{"allow", model.Decision{Choice: "allow", Held: true}, nil, wantAllow},
		{"allow without a hold", model.Decision{Choice: "allow"}, agents.ErrHold, ""},
		{"always", model.Decision{Choice: "always", Held: true, Suggestion: &zero}, agents.ErrInvalid, ""},
		{"answer", model.Decision{Choice: "answer", Held: true, Answers: map[string]string{"a": "b"}}, agents.ErrInvalid, ""},
		{"deny", model.Decision{Choice: "deny"}, nil, wantDenied},
		{"deny with a text", model.Decision{Choice: "deny", Message: "Use pnpm <not> npm & \"retry\"\n"}, nil, wantText},
		{"deny with a long text", model.Decision{Choice: "deny", Message: long}, nil, wantLong},
		{"deny and stop", model.Decision{Choice: "deny", Interrupt: true}, agents.ErrInvalid, ""},
		{"release", model.Decision{Choice: "release"}, nil, ""},
		{"an unknown choice", model.Decision{Choice: "interrupt", Held: true}, agents.ErrInvalid, ""},
	}
	// Every way a request ends without an answer.
	ends := map[string]func(*harness, *call){
		"the time limit": func(*harness, *call) { time.Sleep(agents.HandoffHold) },
		"a closed hook":  func(_ *harness, c *call) { c.cancel() },
		"no phone left": func(h *harness, _ *call) {
			h.b.PhonesChanged(0)
			time.Sleep(agents.PhoneGrace)
		},
		"the program ending": func(h *harness, _ *call) { h.b.ReleaseAll() },
		"the session ending": func(h *harness, _ *call) { h.send(evSessionEnd, fixture(t, "session-end")) },
	}

	for _, file := range permissionFiles {
		t.Run(file, func(t *testing.T) {
			for _, tc := range answers {
				t.Run(tc.name, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						h := newHarness(t)
						c, a := h.holdRequest(Source, fixture(t, file))
						if err := h.b.Decide(a.ID, tc.decision); err != tc.err {
							t.Fatalf("Decide: %v, want %v", err, tc.err)
						}
						if tc.err != nil {
							// Refused: the request stays open and Codex hears nothing.
							if synctest.Wait(); c.finished() || len(h.pending()) != 1 {
								t.Fatal("a refused answer ended the request")
							}
							h.b.ReleaseAll()
						}
						if got := c.reply(t); got != tc.reply {
							t.Errorf("reply\n got %s\nwant %s", got, tc.reply)
						}
						want := ""
						if tc.reply != "" {
							want = "application/json"
						}
						if got := c.rec.Header().Get("Content-Type"); got != want {
							t.Errorf("Content-Type %q", got)
						}
					})
				})
			}
			for name, end := range ends {
				t.Run(name, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						h := newHarness(t)
						c, _ := h.holdRequest(Source, fixture(t, file))
						end(h, c)
						synctest.Wait()
						if !c.finished() || c.rec.Body.Len() != 0 {
							t.Errorf("finished %v, body %q", c.finished(), c.rec.Body)
						}
						c.cancel()
					})
				})
			}
			for name, setUp := range map[string]func(*harness){
				"no phone": func(h *harness) { h.set(model.HoldHandoff, 0) },
				"ask off":  func(h *harness) { h.set(agents.HoldOff, 1) },
				"a full list": func(h *harness) {
					for range agents.MaxPending {
						h.holdRequest(Source, fixture(t, file))
					}
				},
			} {
				t.Run(name, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						h := newHarness(t)
						setUp(h)
						if got := h.send(evPermissionRequest, fixture(t, file)); got != "" {
							t.Errorf("reply %q", got)
						}
						h.b.ReleaseAll()
					})
				})
			}
		})
	}

	// Events get an empty body, also for a session that was told to stop.
	for file, event := range eventFiles {
		t.Run(file, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				h.b.RequestStop(session)
				if got := h.send(event, fixture(t, file)); got != "" {
					t.Errorf("reply %q", got)
				}
			})
		})
	}
}

func TestRule47(t *testing.T) {
	zero := 0
	for _, file := range permissionFiles {
		t.Run(file, func(t *testing.T) {
			// The setting "both at once" changes nothing for Codex.
			for _, hold := range []string{model.HoldHandoff, model.HoldRace} {
				synctest.Test(t, func(t *testing.T) {
					h := newHarness(t)
					h.set(hold, 1)
					c, a := h.holdRequest(Source, fixture(t, file))
					if a.Tier != model.TierHold || a.Stop || len(a.Always) != 0 || a.Truncated {
						t.Errorf("approval %+v", a)
					}
					if got := a.ExpiresAt - a.CreatedAt; got != agents.HandoffHold.Milliseconds() {
						t.Errorf("held for %d ms", got)
					}
					if err := h.b.Decide(a.ID, model.Decision{Choice: "allow"}); err != agents.ErrHold {
						t.Errorf("allow without a hold: %v", err)
					}
					h.decide(a.ID, model.Decision{Choice: "allow", Held: true})
					if got := c.reply(t); got != wantAllow {
						t.Errorf("reply %s", got)
					}
				})
			}
		})
	}

	long := strings.Repeat("x", agents.MaxShown+1)
	lines := strings.Repeat("x\n", agents.MaxLines) + "x"
	patch := "*** Begin Patch\n*** Add File: a.txt\n" + strings.Repeat("+x\n", agents.MaxLines) + "*** End Patch"
	for name, body := range map[string][]byte{
		"a long command":        request(t, toolBash, map[string]any{"command": long}),
		"too many lines":        request(t, toolBash, map[string]any{"command": lines}),
		"a long patch":          request(t, toolPatch, map[string]any{"command": patch}),
		"a long input":          request(t, "mcp__a__b", map[string]any{"text": long}),
		"a long reason":         request(t, toolBash, map[string]any{"command": "ls", "description": long}),
		"a long tool name":      request(t, long, map[string]any{}),
		"a long folder":         with(t, "permission-bash", map[string]any{"cwd": "/" + long}),
		"a long agent type":     with(t, "permission-subagent", map[string]any{"agent_type": long}),
		"hidden characters":     request(t, toolBash, map[string]any{"command": strings.Repeat("\u202E", agents.MaxShown/6+1)}),
		"a long permission set": request(t, toolPermissions, map[string]any{"permissions": long}),
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				c, a := h.holdRequest(Source, body)
				if !a.Truncated || a.Tier != model.TierHold {
					t.Errorf("truncated %v, tier %s", a.Truncated, a.Tier)
				}
				for _, d := range []model.Decision{
					{Choice: "allow", Held: true}, {Choice: "always", Held: true, Suggestion: &zero},
				} {
					if err := h.b.Decide(a.ID, d); err != agents.ErrInvalid {
						t.Errorf("%s of a cut request: %v", d.Choice, err)
					}
				}
				h.decide(a.ID, model.Decision{Choice: "deny"})
				if got := c.reply(t); got != wantDenied {
					t.Errorf("reply %s", got)
				}
			})
		})
	}

	// What has nothing to show is not offered to the phone.
	for name, body := range map[string][]byte{
		"no input":     with(t, "permission-bash", map[string]any{"tool_input": nil}),
		"no tool name": with(t, "permission-bash", map[string]any{"tool_name": nil}),
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				if got := h.send(evPermissionRequest, body); got != "" || len(h.pending()) != 0 {
					t.Errorf("reply %q, pending %v", got, h.pending())
				}
				if got := h.status(session); got != model.StWaiting {
					t.Errorf("status %q", got)
				}
			})
		})
	}
}

func TestEventsAndStates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		base := agents.Event{Source: "codex", SessionID: session, Cwd: "/Users/me/Work/web"}
		base.Transcript = "/tmp/t.jsonl" // every hook file names it (spec 55.3)
		event := func(name, detail string) agents.Event {
			e := base
			e.Name, e.Detail = name, detail
			return e
		}
		for _, step := range []struct{ file, status string }{
			{"session-start", model.StIdle},
			{"prompt-submit", model.StBusy},
			{"post-tool-bash", model.StBusy},
			{"stop", model.StDone},
			{"prompt-submit", model.StBusy},
			{"interrupt", model.StIdle},
			{"session-end", ""},
		} {
			h.send(eventFiles[step.file], fixture(t, step.file), "X-Deck-Ppid", "4321")
			if got := h.status(session); got != step.status {
				t.Errorf("after %s: status %q, want %q", step.file, got, step.status)
			}
		}
		events := h.seen()
		first := event(evSessionStart, "")
		first.Pid = 4321
		last := event(evSessionEnd, "other")
		last.Pid = 4321
		if len(events) != 7 || !reflect.DeepEqual(events[0], first) || !reflect.DeepEqual(events[6], last) {
			t.Errorf("events %+v", events)
		}

		h.send(evSessionStart, fixture(t, "session-start"), "X-Deck-Ppid", "-1")
		if got := h.seen(); !reflect.DeepEqual(got, []agents.Event{event(evSessionStart, "")}) {
			t.Errorf("events %+v", got)
		}
	})
}

// A request that is given back shows "At computer" until the next event.
func TestGivenBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, _ := h.holdRequest(Source, fixture(t, "permission-bash"))
		if got := h.status(session); got != model.StApproval {
			t.Errorf("status %q while held", got)
		}
		time.Sleep(agents.HandoffHold - time.Millisecond)
		if synctest.Wait(); c.finished() {
			t.Fatal("given back early")
		}
		time.Sleep(time.Millisecond)
		if got := c.reply(t); got != "" || h.status(session) != model.StWaiting {
			t.Errorf("reply %q, status %q", got, h.status(session))
		}
		h.send(evPostToolUse, fixture(t, "post-tool-bash"))
		if got := h.status(session); got != model.StIdle {
			t.Errorf("status %q after the next event", got)
		}
	})
}

// With "ask" off the request is given back at once and the state doesn't change.
func TestHoldOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.set(agents.HoldOff, 1)
		h.send(evUserPromptSubmit, fixture(t, "prompt-submit"))
		h.seen()
		start := time.Now()
		if got := h.send(evPermissionRequest, fixture(t, "permission-bash")); got != "" {
			t.Errorf("reply %q", got)
		}
		if time.Since(start) != 0 || len(h.pending()) != 0 {
			t.Errorf("waited %v, pending %v", time.Since(start), h.pending())
		}
		events := h.seen()
		if len(events) != 1 || events[0].Name != evPermissionRequest {
			t.Errorf("events %+v, want the request alone and no %s", events, agents.EvReleased)
		}
		if got := h.status(session); got != model.StBusy {
			t.Errorf("status %q", got)
		}
	})
}

// PostToolUse releases a held request only if its input is the same. For a
// command Codex leaves out the description there, so such a request stays.
func TestPostToolUseHash(t *testing.T) {
	for _, tc := range []struct {
		name     string
		input    map[string]any
		released bool
	}{
		{"the command with a description", map[string]any{"command": "npm test", "description": "Run test suite"}, false},
		{"the command alone", map[string]any{"command": "npm test"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				c, _ := h.holdRequest(Source, request(t, toolBash, tc.input))
				h.send(evPostToolUse, fixture(t, "post-tool-bash"))
				if synctest.Wait(); c.finished() != tc.released {
					t.Errorf("finished %v", c.finished())
				}
				h.b.ReleaseAll()
				if got := c.reply(t); got != "" {
					t.Errorf("reply %q", got)
				}
			})
		})
	}
}

func TestTurnEndReleases(t *testing.T) {
	for _, file := range []string{"prompt-submit", "stop", "interrupt", "session-end"} {
		t.Run(file, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				main, _ := h.holdRequest(Source, fixture(t, "permission-bash"))
				sub, _ := h.holdRequest(Source, fixture(t, "permission-subagent"))
				h.send(eventFiles[file], fixture(t, file))
				if got := main.reply(t); got != "" {
					t.Errorf("main request released with %q", got)
				}
				// The end of the session ends the subagent's request too.
				if synctest.Wait(); sub.finished() != (file == "session-end") {
					t.Errorf("subagent request finished %v", sub.finished())
				}
				h.b.ReleaseAll()
				sub.reply(t)
			})
		})
	}
}

// claudeFixture is a Claude test file with the session ID of the Codex ones.
func claudeFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "model", "testdata", "hooks", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	m["session_id"], m["cwd"] = sessionText, "/Users/me/Work/web"
	if data, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	return data
}

// Neither agent can touch the other's sessions or requests, even when both use
// the same session ID text (the part of rule 45 that is not about addresses).
func TestAgentsApart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		// The same command without a description, so that the hashes are equal.
		input := map[string]any{"command": "npm test"}
		var m map[string]any
		if err := json.Unmarshal(claudeFixture(t, "permission-bash"), &m); err != nil {
			t.Fatal(err)
		}
		m["tool_input"] = input
		body, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		ofClaude, a := h.holdRequest(claude.Source, body)
		ofCodex, b := h.holdRequest(Source, request(t, toolBash, input))
		if a.SessionID != sessionText || a.Source != "claude" || !a.Stop ||
			b.SessionID != session || b.Source != "codex" || b.Stop {
			t.Fatalf("approvals %+v\n%+v", a, b)
		}
		if view := h.table.View(); len(view) != 2 {
			t.Fatalf("sessions %+v", view)
		}

		claudeEvent := func(event, file string) {
			h.start(claude.Source, event, claudeFixture(t, file)).reply(t)
		}
		open := func(c *call, what string) {
			t.Helper()
			if synctest.Wait(); c.finished() {
				t.Fatal(what + " ended the other agent's request")
			}
		}
		claudeEvent("PostToolUse", "post-tool-bash")
		claudeEvent("UserPromptSubmit", "prompt-submit")
		open(ofCodex, "a Claude event")
		claudeEvent("Stop", "stop")
		claudeEvent("SessionEnd", "session-end")
		open(ofCodex, "a Claude event")
		if h.status(session) != model.StApproval || h.status(sessionText) != "" {
			t.Errorf("sessions %+v", h.table.View())
		}

		ofClaude, _ = h.holdRequest(claude.Source, body)
		for _, file := range []string{"post-tool-bash", "prompt-submit", "stop", "interrupt", "session-end"} {
			h.send(eventFiles[file], fixture(t, file))
			open(ofClaude, "a Codex event")
		}
		if h.status(sessionText) != model.StApproval || h.status(session) != "" {
			t.Errorf("sessions %+v", h.table.View())
		}
		h.b.ReleaseAll()
		ofClaude.reply(t)
		ofCodex.reply(t)
	})
}

// stray is an adapter that names the session as it likes.
type stray struct{ Adapter }

func (stray) Source() string { return "other" }

func (stray) Parse(event string, body []byte, _ http.Header) (agents.Call, bool) {
	return agents.Call{Event: agents.Event{Source: "claude", SessionID: string(body), Name: event}}, true
}

// The address says which agent a hook belongs to, and the session ID must fit.
func TestSessionIDFitsSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, stray{})
		for _, id := range []string{"", sessionText, session, "claude/1", "otherx/1", "other"} {
			c := h.start("other", evStop, []byte(id))
			synctest.Wait()
			if c.rec.Code != http.StatusBadRequest || c.rec.Body.Len() != 0 || len(h.seen()) != 0 {
				t.Errorf("%q: %d %q", id, c.rec.Code, c.rec.Body)
			}
			c.cancel()
		}
		h.start("other", evStop, []byte("other/1")).reply(t)
		if got := h.seen(); len(got) != 1 || got[0].Source != "other" {
			t.Errorf("events %+v", got)
		}

		// A Claude hook can't name a Codex session.
		var m map[string]any
		if err := json.Unmarshal(claudeFixture(t, "stop"), &m); err != nil {
			t.Fatal(err)
		}
		m["session_id"] = session
		body, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		c := h.start(claude.Source, evStop, body)
		synctest.Wait()
		if c.rec.Code != http.StatusBadRequest || len(h.seen()) != 0 {
			t.Errorf("status %d", c.rec.Code)
		}
		c.cancel()
	})
}

func TestBadRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		events := []string{"PreToolUse", "Notification", "SubagentStop", "PermissionRequest2", ""}
		cases := map[string][]byte{}
		for _, event := range events {
			cases[event] = with(t, "stop", map[string]any{"hook_event_name": event})
		}
		cases[evStop] = []byte("{")
		cases[evSessionStart] = fixture(t, "stop") // another event's payload
		cases[evInterrupt] = with(t, "interrupt", map[string]any{"session_id": nil})
		cases[evPermissionRequest] = with(t, "permission-bash", map[string]any{"session_id": 1})
		for event, body := range cases {
			c := h.start(Source, event, body)
			synctest.Wait()
			if c.rec.Code != http.StatusBadRequest || c.rec.Body.Len() != 0 {
				t.Errorf("%s: %d %q", event, c.rec.Code, c.rec.Body)
			}
			c.cancel()
		}
		if got := h.seen(); len(got) != 0 || len(h.pending()) != 0 {
			t.Errorf("events %+v", got)
		}
		if slices.Contains(Events(), "PreToolUse") {
			t.Error("PreToolUse is installed")
		}
	})
}
