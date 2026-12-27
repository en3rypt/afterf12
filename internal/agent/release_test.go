package agent_test

// A request that goes back to the computer never looks answered in between, spec
// 88.6: first the event, then the answer to the agent, then the list.

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	agents "deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/model"
	"deck/internal/sessions"
)

const releaseSession = "11111111-1111-4111-8111-111111111111"

// releases is a Broker whose calls are noted in the order they are made, with the
// session table behind it as the program has it.
type releases struct {
	t     *testing.T
	b     *agents.Broker
	table *sessions.Table

	mu       sync.Mutex
	hold     string
	phones   int
	list     []model.Approval // the last one given to OnChange
	calls    []string         // "released" and "list <n>"
	statuses []string         // of the session, at every change of the table
	call     *hookCall        // the request under way
	wait     chan struct{}    // if set, the next Released waits for it
	entered  chan struct{}    // closed when that one has begun to wait
}

// hookCall is one permission request in flight.
type hookCall struct {
	done   chan struct{} // closed when the handler has answered
	cancel context.CancelFunc
	rec    *httptest.ResponseRecorder
}

func (c *hookCall) finished() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func newReleases(t *testing.T) *releases {
	r := &releases{t: t, hold: model.HoldHandoff, phones: 1}
	r.table = sessions.New(func() {
		view := r.table.View()
		r.mu.Lock()
		defer r.mu.Unlock()
		if len(view) > 0 {
			r.statuses = append(r.statuses, view[0].Status)
		}
	})
	r.b = agents.NewBroker(agents.Options{
		Adapters: []agents.Adapter{claude.Adapter{}},
		Hold:     func(string) string { r.mu.Lock(); defer r.mu.Unlock(); return r.hold },
		Phones:   func() int { r.mu.Lock(); defer r.mu.Unlock(); return r.phones },
		OnEvent: func(e agents.Event) {
			if e.Name == agents.EvReleased {
				r.mu.Lock()
				r.calls = append(r.calls, "released")
				// The answer to the agent comes after.
				if r.call != nil && r.call.finished() {
					r.t.Error("the agent was answered before the release was reported")
				}
				wait, entered := r.wait, r.entered
				r.wait, r.entered = nil, nil
				r.mu.Unlock()
				if wait != nil {
					close(entered)
					<-wait
				}
			}
			r.table.Apply(e)
		},
		OnChange: func(list []model.Approval) {
			r.mu.Lock()
			r.list = list
			r.calls = append(r.calls, "list "+strconv.Itoa(len(list)))
			r.mu.Unlock()
			r.table.SetApprovals(list)
		},
	})
	return r
}

func hookBody(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("../model/testdata/hooks/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// send sends a hook event and returns at once.
func (r *releases) send(event string, body []byte) *hookCall {
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/hook/v1/"+event, bytes.NewReader(body)).WithContext(ctx)
	c := &hookCall{done: make(chan struct{}), cancel: cancel, rec: httptest.NewRecorder()}
	go func() {
		defer close(c.done)
		r.b.HandleHook(c.rec, req, claude.Source, event)
	}()
	return c
}

// held sends a permission request of a session at work and waits until it is
// held. What was noted before is forgotten.
func (r *releases) held(body []byte) (*hookCall, model.Approval) {
	r.t.Helper()
	r.send("UserPromptSubmit", hookBody(r.t, "prompt-submit"))
	synctest.Wait()
	r.mu.Lock()
	r.calls, r.statuses, r.call = nil, nil, nil
	r.mu.Unlock()
	c := r.send("PermissionRequest", body)
	synctest.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	if c.finished() || len(r.list) != 1 {
		r.t.Fatalf("not held: finished %v, %d on the list", c.finished(), len(r.list))
	}
	r.call = c
	return c, r.list[0]
}

func (r *releases) noted() (calls, statuses []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls), slices.Clone(r.statuses)
}

// wayBack is one way in which a held request goes back to the computer.
type wayBack struct {
	name string
	hold string
	end  func(r *releases, a model.Approval)
}

var waysBack = []wayBack{
	{"the last deck closed", model.HoldHandoff, func(r *releases, _ model.Approval) {
		r.b.PhonesChanged(0)
		time.Sleep(agents.PhoneGrace)
	}},
	{"time over, phone first", model.HoldHandoff, func(*releases, model.Approval) { time.Sleep(agents.HandoffHold) }},
	{"time over, both at once", model.HoldRace, func(*releases, model.Approval) { time.Sleep(agents.RaceHold) }},
	{"Answer at computer", model.HoldHandoff, func(r *releases, a model.Approval) {
		if err := r.b.Decide(a.ID, model.Decision{Choice: "release"}); err != nil {
			r.t.Error(err)
		}
	}},
	{"the program's end", model.HoldHandoff, func(r *releases, _ model.Approval) { r.b.ReleaseAll() }},
}

// Check 1: Released comes before the list without the request, every time.
func TestReleasedBeforeTheList(t *testing.T) {
	for _, way := range waysBack {
		t.Run(way.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newReleases(t)
				r.hold = way.hold
				body := hookBody(t, "permission-bash")
				for i := range 1000 {
					r.b.PhonesChanged(1)
					c, a := r.held(body)
					way.end(r, a)
					synctest.Wait()
					calls, _ := r.noted()
					want := []string{"list 1", "released", "list 0"}
					if !slices.Equal(calls, want) || !c.finished() || c.rec.Body.Len() != 0 {
						t.Fatalf("time %d: %q, answered %v", i, calls, c.finished())
					}
				}
			})
		})
	}
}

// Check 2: the session goes from what it asks straight to waiting.
func TestReleasedStatus(t *testing.T) {
	for fixture, asking := range map[string]string{
		"permission-bash":     model.StApproval,
		"permission-question": model.StQuestion,
		"permission-plan":     model.StQuestion,
	} {
		for _, way := range waysBack {
			t.Run(fixture+", "+way.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r := newReleases(t)
					r.hold = way.hold
					body := hookBody(t, fixture)
					for i := range 100 {
						r.b.PhonesChanged(1)
						_, a := r.held(body)
						way.end(r, a)
						synctest.Wait()
						_, statuses := r.noted()
						if want := []string{asking, model.StWaiting}; !slices.Equal(statuses, want) {
							t.Fatalf("time %d: %q, want %q", i, statuses, want)
						}
					}
				})
			})
		}
	}
}

// Check 4: what a phone answers, or the agent's own event ends, is not reported
// as released.
func TestAnsweredIsNotReleased(t *testing.T) {
	decide := func(d model.Decision) func(*releases, *hookCall, model.Approval) {
		return func(r *releases, _ *hookCall, a model.Approval) {
			if err := r.b.Decide(a.ID, d); err != nil {
				r.t.Error(err)
			}
		}
	}
	event := func(name, fixture string) func(*releases, *hookCall, model.Approval) {
		return func(r *releases, _ *hookCall, _ model.Approval) {
			r.send(name, hookBody(r.t, fixture))
		}
	}
	for name, c := range map[string]struct {
		fixture string
		end     func(r *releases, c *hookCall, a model.Approval)
	}{
		"allowed":  {"permission-bash", decide(model.Decision{Choice: "allow", Held: true})},
		"denied":   {"permission-bash", decide(model.Decision{Choice: "deny"})},
		"answered": {"permission-question", decide(model.Decision{Choice: "answer", Answers: map[string]string{"Which framework?": "React"}})},
		"stopped": {"permission-bash", func(r *releases, _ *hookCall, _ model.Approval) {
			r.b.RequestStop(releaseSession)
		}},
		"the tool ran":      {"permission-bash", event("PostToolUse", "post-tool-bash")},
		"the turn ended":    {"permission-bash", event("Stop", "stop")},
		"the session ended": {"permission-bash", event("SessionEnd", "session-end")},
		"the hook closed":   {"permission-bash", func(_ *releases, c *hookCall, _ model.Approval) { c.cancel() }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newReleases(t)
				call, a := r.held(hookBody(t, c.fixture))
				c.end(r, call, a)
				synctest.Wait()
				calls, _ := r.noted()
				if want := []string{"list 1", "list 0"}; !slices.Equal(calls, want) || !call.finished() {
					t.Errorf("%q, answered %v", calls, call.finished())
				}
			})
		})
	}
}

// Check 5: the connection of the hook breaks while the request goes back.
func TestConnectionBreaksWhileGoingBack(t *testing.T) {
	for _, way := range waysBack {
		t.Run(way.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newReleases(t)
				r.hold = way.hold
				c, a := r.held(hookBody(t, "permission-bash"))
				wait, entered := make(chan struct{}), make(chan struct{})
				r.mu.Lock()
				r.wait, r.entered = wait, entered
				r.mu.Unlock()
				done := make(chan struct{})
				go func() { defer close(done); way.end(r, a) }()
				<-entered // the release is being reported
				c.cancel()
				// The handler may now wait for the list to go out, which synctest
				// cannot wait for. So it only gets the chance to run.
				for range 100 {
					runtime.Gosched()
				}
				if calls, _ := r.noted(); c.finished() || !slices.Equal(calls, []string{"list 1", "released"}) {
					t.Errorf("while reporting: %q, answered %v", calls, c.finished())
				}
				close(wait)
				<-done
				<-c.done
				synctest.Wait()
				if calls, _ := r.noted(); !c.finished() || !slices.Equal(calls, []string{"list 1", "released", "list 0"}) {
					t.Errorf("at the end: %q, answered %v", calls, c.finished())
				}
			})
		})
	}
	// Both at the same time, in whatever order they come.
	t.Run("at the same time", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newReleases(t)
			body := hookBody(t, "permission-bash")
			for i := range 1000 {
				c, _ := r.held(body)
				go c.cancel()
				go r.b.ReleaseAll()
				synctest.Wait()
				calls, _ := r.noted()
				released := []string{"list 1", "released", "list 0"}
				closed := []string{"list 1", "list 0"}
				if !c.finished() || !slices.Equal(calls, released) && !slices.Equal(calls, closed) {
					t.Fatalf("time %d: %q, answered %v", i, calls, c.finished())
				}
			}
		})
	})
}
