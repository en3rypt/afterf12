package agent_test

// Rule 172: how a request ended is kept without its content, for ten minutes,
// and which other phone answered is not told.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	agents "deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/model"
)

// ends is a Broker with requests to end in every way.
type ends struct {
	t     *testing.T
	b     *agents.Broker
	hold  string
	log   bytes.Buffer
	mu    sync.Mutex
	list  []model.Approval
	stops []context.CancelFunc
}

// newEnds returns one. It must be called inside a synctest bubble.
func newEnds(t *testing.T) *ends {
	e := &ends{t: t, hold: model.HoldRace}
	e.b = agents.NewBroker(agents.Options{
		Adapters: []agents.Adapter{claude.Adapter{}},
		Hold:     func(string) string { return e.hold },
		Phones:   func() int { return 1 },
		Describe: func(string, string) (string, string) { return "marker-name", "marker-project" },
		OnChange: func(list []model.Approval) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.list = list
		},
		Log: slog.New(slog.NewTextHandler(&e.log, nil)),
	})
	t.Cleanup(func() {
		for _, stop := range e.stops {
			stop()
		}
		synctest.Wait()
	})
	return e
}

func (e *ends) items() []model.Approval {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.list)
}

const (
	sessionA = "aaaaaaaa-1111-4111-8111-111111111111"
	sessionB = "bbbbbbbb-1111-4111-8111-111111111111"
)

// body is a hook's payload of a session.
func (e *ends) body(event, session, tool string, input any, more map[string]any) []byte {
	e.t.Helper()
	m := map[string]any{"session_id": session, "cwd": "/marker-folder", "hook_event_name": event}
	if tool != "" {
		m["tool_name"], m["tool_input"] = tool, input
	}
	for k, v := range more {
		m[k] = v
	}
	data, err := json.Marshal(m)
	if err != nil {
		e.t.Fatal(err)
	}
	return data
}

// hook hands the broker a hook call and returns when it is held or answered.
func (e *ends) hook(ctx context.Context, event string, body []byte) {
	go func() {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/hook/v1/"+event, bytes.NewReader(body))
		e.b.HandleHook(httptest.NewRecorder(), req, claude.Source, event)
	}()
	synctest.Wait()
}

// ask has a request held, and returns it and what ends its connection.
func (e *ends) ask(session, tool string, input any, more map[string]any) (model.Approval, context.CancelFunc) {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e.stops = append(e.stops, cancel)
	before := len(e.items())
	e.hook(ctx, "PermissionRequest", e.body("PermissionRequest", session, tool, input, more))
	list := e.items()
	if len(list) != before+1 {
		e.t.Fatalf("%s was not held: %d on the list", tool, len(list))
	}
	return list[len(list)-1], cancel
}

func command(text string) map[string]any {
	return map[string]any{"command": text, "description": "marker-reason"}
}

// alwaysRule is a suggestion that lets a request be allowed for good.
func alwaysRule(rule string) map[string]any {
	return map[string]any{"permission_suggestions": []any{map[string]any{
		"type": "addRules", "behavior": "allow", "destination": "session",
		"rules": []any{map[string]any{"toolName": "Bash", "ruleContent": rule}},
	}}}
}

func (e *ends) decide(device, id string, d model.Decision) {
	e.t.Helper()
	if err := e.b.DecideBy(device, id, d); err != nil {
		e.t.Fatal(err)
	}
	synctest.Wait()
}

func (e *ends) state(device, id string) string {
	state, known := e.b.State(device, id)
	if !known {
		return "unknown"
	}
	return strings.TrimSpace(state.State + " " + state.Choice)
}

func TestRule172(t *testing.T) {
	question := map[string]any{"questions": []any{map[string]any{
		"question": "marker-question", "options": []any{map[string]any{"label": "marker-option"}}}}}
	held := func(choice string) model.Decision { return model.Decision{Choice: choice, Held: true} }
	zero := 0
	rules := alwaysRule("make marker")
	for _, tc := range []struct {
		name  string
		tool  string
		input any
		more  map[string]any
		end   func(e *ends, a model.Approval, cancel context.CancelFunc)
		// What the phone that did it, and another one, are told.
		state, other string
		// The last request: title "" where this one is not noted.
		title, by, otherBy, choice string
	}{
		{"allowed on a phone", "Bash", command("marker-command"), nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) { e.decide("d_a", a.ID, held("allow")) },
			"phone allow", "other", "Run a command", "here", "phone", "approved"},
		{"always", "Bash", command("make marker"), rules,
			func(e *ends, a model.Approval, _ context.CancelFunc) {
				e.decide("d_a", a.ID, model.Decision{Choice: "always", Held: true, Suggestion: &zero})
			},
			"phone always", "other", "Run a command", "here", "phone", "approved"},
		{"denied", "Bash", command("marker-command"), nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) { e.decide("d_a", a.ID, held("deny")) },
			"phone deny", "other", "Run a command", "here", "phone", "denied"},
		{"denied with a reason", "Bash", command("marker-command"), nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) {
				e.decide("d_a", a.ID, model.Decision{Choice: "deny", ReasonID: "r_1", Message: "marker-message"})
			},
			"phone reason", "other", "Run a command", "here", "phone", "denied"},
		{"denied with a stop", "Bash", command("marker-command"), nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) {
				e.decide("d_a", a.ID, model.Decision{Choice: "deny", Interrupt: true})
			},
			"phone stop", "other", "Run a command", "here", "phone", "denied"},
		{"answered", "AskUserQuestion", question, nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) {
				e.decide("d_a", a.ID, model.Decision{Choice: "answer", Answers: map[string]string{"marker-question": "marker-option"}})
			},
			"phone answer", "other", "Question", "here", "phone", "answered"},
		{"its session stopped", "Bash", command("marker-command"), nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) {
				done := e.b.StopFrom("d_a", a.SessionID)
				e.b.RequestStop(a.SessionID)
				done()
				synctest.Wait()
			},
			"phone stop", "other", "Run a command", "here", "phone", "denied"},
		{"given back by a phone", "Bash", command("marker-command"), nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) { e.decide("d_a", a.ID, held("release")) },
			"handed", "handed", "Run a command", "here", "phone", "handed"},
		{"given back by the menu", "Bash", command("marker-command"), nil,
			func(e *ends, _ model.Approval, _ context.CancelFunc) { e.b.ReleaseAll() },
			"handed", "handed", "Run a command", "computer", "computer", "handed"},
		{"the tool ran", "Bash", command("marker-command"), nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) {
				e.hook(context.Background(), "PostToolUse",
					e.body("PostToolUse", a.SessionID, "Bash", command("marker-command"), nil))
			},
			"computer", "computer", "Run a command", "computer", "computer", "approved"},
		{"a prompt came", "Bash", command("marker-command"), nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) {
				e.hook(context.Background(), "UserPromptSubmit", e.body("UserPromptSubmit", a.SessionID, "", nil, nil))
			},
			"computer", "computer", "Run a command", "computer", "computer", "answered"},
		{"its time ran out", "Bash", command("marker-command"), nil,
			func(e *ends, _ model.Approval, _ context.CancelFunc) {
				time.Sleep(agents.RaceHold)
				synctest.Wait()
			},
			"time", "time", "Run a command", "computer", "computer", "handed"},
		{"the session ended", "Bash", command("marker-command"), nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) {
				e.hook(context.Background(), "SessionEnd", e.body("SessionEnd", a.SessionID, "", nil, nil))
			},
			"ended", "ended", "", "", "", ""},
		{"the agent hung up", "Bash", command("marker-command"), nil,
			func(e *ends, _ model.Approval, cancel context.CancelFunc) { cancel(); synctest.Wait() },
			"gone", "gone", "", "", "", ""},
		{"no phone was left", "Bash", command("marker-command"), nil,
			func(e *ends, _ model.Approval, _ context.CancelFunc) {
				e.b.PhonesChanged(0)
				time.Sleep(agents.PhoneGrace)
				synctest.Wait()
			},
			"left", "left", "Run a command", "computer", "computer", "handed"},
		// Nothing a request names is in the title that is kept.
		{"a tool of a service", "mcp__marker_server__marker_tool", map[string]any{"x": "marker-input"}, nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) { e.decide("d_a", a.ID, held("allow")) },
			"phone allow", "other", "Use a tool", "here", "phone", "approved"},
		{"a time limit", "Bash", map[string]any{"command": "marker-command", "timeout": 60000}, nil,
			func(e *ends, a model.Approval, _ context.CancelFunc) { e.decide("d_a", a.ID, held("allow")) },
			"phone allow", "other", "Run a command", "here", "phone", "approved"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnds(t)
				if tc.state == "left" {
					e.hold = model.HoldHandoff
				}
				if e.b.Last("d_a") != nil {
					t.Fatal("a last request before any")
				}
				a, cancel := e.ask(sessionA, tc.tool, tc.input, tc.more)
				if got := e.state("d_a", a.ID); got != "waits" {
					t.Fatalf("while it waits: %s", got)
				}
				made := time.Now()
				tc.end(e, a, cancel)
				over := time.Now()
				if got := e.state("d_a", a.ID); got != tc.state {
					t.Errorf("its phone is told %q, want %q", got, tc.state)
				}
				if got := e.state("d_b", a.ID); got != tc.other {
					t.Errorf("another phone is told %q, want %q", got, tc.other)
				}
				last := e.b.Last("d_a")
				if tc.title == "" {
					if last != nil {
						t.Errorf("noted as the last: %+v", last)
					}
					return
				}
				if last == nil || last.At < model.Ms(made) || last.At > model.Ms(over) {
					t.Fatalf("last %+v", last)
				}
				if last.Title != tc.title || last.By != tc.by || last.Choice != tc.choice {
					t.Errorf("last %q %q %q, want %q %q %q", last.Title, last.By, last.Choice, tc.title, tc.by, tc.choice)
				}
				if got := e.b.Last("d_b"); got.By != tc.otherBy {
					t.Errorf("another phone: by %q", got.By)
				}
				// Nothing of what was asked is kept or logged. The line of a hook
				// names the tool, as it always has.
				state, _ := e.b.State("d_a", a.ID)
				told, err := json.Marshal([]any{state, last})
				if err != nil || strings.Contains(string(told), "marker") {
					t.Errorf("told %s, %v", told, err)
				}
				for line := range strings.SplitSeq(e.log.String(), "\n") {
					if strings.Contains(line, "marker") && !strings.Contains(line, "msg=hook") {
						t.Errorf("logged: %s", line)
					}
				}
			})
		})
	}
}

// Ten minutes and fifty requests, and the last one for as long as the program
// runs.
func TestRule172Forgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnds(t)
		var ids []string
		end := func() {
			a, _ := e.ask(sessionA, "Bash", command("ls"), nil)
			e.decide("d_a", a.ID, model.Decision{Choice: "allow"})
			ids = append(ids, a.ID)
		}
		for range 51 {
			end()
		}
		if e.state("d_a", ids[0]) != "unknown" || e.state("d_a", ids[1]) != "phone allow" {
			t.Errorf("after 51: %s, %s", e.state("d_a", ids[0]), e.state("d_a", ids[1]))
		}
		time.Sleep(10*time.Minute - time.Second)
		if got := e.state("d_a", ids[50]); got != "phone allow" {
			t.Errorf("before ten minutes: %s", got)
		}
		time.Sleep(time.Second)
		if got := e.state("d_a", ids[50]); got != "unknown" {
			t.Errorf("after ten minutes: %s", got)
		}
		if last := e.b.Last("d_a"); last == nil || last.Choice != "approved" {
			t.Errorf("the last one went: %+v", last)
		}
		if got := e.state("d_a", "never"); got != "unknown" {
			t.Errorf("one that never was: %s", got)
		}
	})
}

// A clock of its own is the one that the record goes by.
func TestEndedClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at := time.Now()
		var list []model.Approval
		var mu sync.Mutex
		b := agents.NewBroker(agents.Options{
			Adapters: []agents.Adapter{claude.Adapter{}},
			Hold:     func(string) string { return model.HoldRace },
			Now:      func() time.Time { return at },
			OnChange: func(items []model.Approval) { mu.Lock(); defer mu.Unlock(); list = items },
		})
		e := &ends{t: t, b: b}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		e.hook(ctx, "PermissionRequest", e.body("PermissionRequest", sessionA, "Bash", command("ls"), nil))
		mu.Lock()
		id := list[0].ID
		mu.Unlock()
		e.decide("d_a", id, model.Decision{Choice: "allow"})
		if last := b.Last("d_a"); last.At != model.Ms(at) {
			t.Errorf("at %d, want %d", last.At, model.Ms(at))
		}
		at = at.Add(10 * time.Minute)
		if _, known := b.State("d_a", id); known {
			t.Error("still known ten minutes later by the broker's clock")
		}
	})
}

func TestAllowedEndsWithSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnds(t)
		zero := 0
		always := func(session, rule string) {
			a, _ := e.ask(session, "Bash", command(rule), alwaysRule(rule))
			e.decide("d_a", a.ID, model.Decision{Choice: "always", Held: true, Suggestion: &zero})
		}
		labels := func() (out []string) {
			for _, r := range e.b.Allowed() {
				out = append(out, r.Session[:1]+" "+r.Label)
			}
			return out
		}
		if e.b.Allowed() != nil {
			t.Error("rules before any")
		}
		always(sessionA, "make one")
		always(sessionB, "make two")
		always(sessionA, "make one") // given again, it is the newest
		if got, want := labels(), []string{"b make two", "a make one"}; !slices.Equal(got, want) {
			t.Errorf("allowed %q, want %q", got, want)
		}
		// A request allowed once is no rule.
		a, _ := e.ask(sessionA, "Bash", command("make once"), alwaysRule("make once"))
		e.decide("d_a", a.ID, model.Decision{Choice: "allow", Held: true})
		// The end of a subagent is not that of the session.
		e.hook(context.Background(), "SessionEnd", e.body("SessionEnd", sessionA, "", nil, map[string]any{"agent_id": "ag_1"}))
		if n := len(e.b.Allowed()); n != 2 {
			t.Fatalf("%d rules", n)
		}
		e.hook(context.Background(), "SessionEnd", e.body("SessionEnd", sessionA, "", nil, nil))
		if got := labels(); !slices.Equal(got, []string{"b make two"}) {
			t.Errorf("after the end: %q", got)
		}

		// 20 for a session, 200 in all, the oldest go first.
		for i := range 25 {
			always(sessionA, "make a"+strconv.Itoa(i))
		}
		got := labels()
		if len(got) != 21 || got[0] != "b make two" || got[1] != "a make a5" || got[20] != "a make a24" {
			t.Errorf("%d rules of two sessions: %q", len(got), got)
		}
		for s := range 12 {
			for i := range 20 {
				always(fmt.Sprintf("%08d-1111-4111-8111-111111111111", s), "make "+strconv.Itoa(i))
			}
		}
		if n := len(e.b.Allowed()); n != 200 {
			t.Errorf("%d rules in all", n)
		}
	})
}
