package agent_test

// What the help guide is told of each request: its way, and how it ended. The
// decisions themselves are held by the other tests.

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	agents "deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/model"
	"deck/internal/recent"
)

func TestAskedWays(t *testing.T) {
	allow := model.Decision{Choice: "allow", Held: true}
	for _, row := range []struct {
		name          string
		hold          string
		phones        int
		full          bool // the list of pending requests has no room
		way           string
		end           func(t *testing.T, a asking) // ends a held request
		ended, device string
	}{
		{name: "off", hold: agents.HoldOff, phones: 2, way: recent.WayOff},
		{name: "no phone", hold: model.HoldHandoff, way: recent.WayComputer},
		{name: "list full", hold: model.HoldHandoff, phones: 1, full: true, way: recent.WayComputer},
		{name: "allowed on a phone", hold: model.HoldHandoff, phones: 1, way: recent.WayHeld,
			end:   func(t *testing.T, a asking) { a.decide(t, "d_a", allow) },
			ended: recent.EndedPhone, device: "d_a"},
		{name: "denied on a phone", hold: model.HoldRace, way: recent.WayHeld,
			end:   func(t *testing.T, a asking) { a.decide(t, "d_b", model.Decision{Choice: "deny"}) },
			ended: recent.EndedPhone, device: "d_b"},
		{name: "given back by a phone", hold: model.HoldHandoff, phones: 1, way: recent.WayHeld,
			end:   func(t *testing.T, a asking) { a.decide(t, "d_a", model.Decision{Choice: "release"}) },
			ended: recent.EndedComputer, device: "d_a"},
		{name: "stopped from a phone", hold: model.HoldHandoff, phones: 1, way: recent.WayHeld,
			end:   func(_ *testing.T, a asking) { a.b.RequestStop(releaseSession) },
			ended: recent.EndedPhone},
		{name: "answered at the computer", hold: model.HoldRace, way: recent.WayHeld,
			end:   func(_ *testing.T, a asking) { a.hook("Stop", "stop") },
			ended: recent.EndedComputer},
		{name: "the call ends", hold: model.HoldRace, way: recent.WayHeld,
			end:   func(_ *testing.T, a asking) { a.cancel() },
			ended: recent.EndedComputer},
		{name: "given back by the editor", hold: model.HoldHandoff, phones: 1, way: recent.WayHeld,
			end:   func(_ *testing.T, a asking) { a.b.ReleaseAll() },
			ended: recent.EndedComputer},
		{name: "the time runs out", hold: model.HoldHandoff, phones: 1, way: recent.WayHeld,
			end:   func(_ *testing.T, _ asking) { time.Sleep(agents.HandoffHold) },
			ended: recent.EndedTime},
		{name: "the last phone leaves", hold: model.HoldHandoff, phones: 1, way: recent.WayHeld,
			end:   func(_ *testing.T, a asking) { a.b.PhonesChanged(0); time.Sleep(agents.PhoneGrace) },
			ended: recent.EndedLeft},
	} {
		t.Run(row.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// The hook calls run at once, so what they tell is kept under a lock.
				var mu sync.Mutex
				var told []recent.Asked
				var list []model.Approval
				noted := func() ([]recent.Asked, []model.Approval) {
					mu.Lock()
					defer mu.Unlock()
					return slices.Clone(told), slices.Clone(list)
				}
				b := agents.NewBroker(agents.Options{
					Adapters: []agents.Adapter{claude.Adapter{}},
					Hold:     func(string) string { return row.hold },
					Phones:   func() int { return row.phones },
					OnChange: func(items []model.Approval) {
						mu.Lock()
						defer mu.Unlock()
						list = items
					},
					OnAsked: func(a recent.Asked) {
						mu.Lock()
						defer mu.Unlock()
						told = append(told, a)
					},
				})
				body := hookBody(t, "permission-bash")
				post := func(ctx context.Context, event string, body []byte) {
					req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/hook/v1/"+event, bytes.NewReader(body))
					b.HandleHook(httptest.NewRecorder(), req, claude.Source, event)
				}
				var cancels []context.CancelFunc
				start := func() context.CancelFunc {
					ctx, cancel := context.WithCancel(context.Background())
					cancels = append(cancels, cancel)
					go post(ctx, "PermissionRequest", body)
					synctest.Wait()
					return cancel
				}
				defer func() {
					for _, cancel := range cancels {
						cancel()
					}
					synctest.Wait()
				}()
				if row.full {
					for range agents.MaxPending {
						start()
					}
					mu.Lock()
					told = nil
					mu.Unlock()
				}
				cancel := start()

				want := recent.Asked{Source: model.SourceClaude, Phones: row.phones, Way: row.way}
				got, pending := noted()
				if row.end == nil {
					if !slices.Equal(got, []recent.Asked{want}) {
						t.Fatalf("told %+v, want %+v", got, want)
					}
					return
				}
				if len(pending) != 1 {
					t.Fatalf("%d pending", len(pending))
				}
				want.ID = pending[0].ID
				if !slices.Equal(got, []recent.Asked{want}) {
					t.Fatalf("while it waits: told %+v, want %+v", got, want)
				}
				row.end(t, asking{b: b, id: pending[0].ID, cancel: cancel, hook: func(event, _ string) {
					post(context.Background(), event,
						[]byte(`{"session_id":"`+releaseSession+`","cwd":"/tmp","hook_event_name":"`+event+`"}`))
				}})
				synctest.Wait()
				got, _ = noted()
				end := want
				end.Ended, end.Device = row.ended, row.device
				if !slices.Equal(got, []recent.Asked{want, end}) {
					t.Errorf("told %+v, want the end %+v", got, end)
				}
			})
		})
	}
}

// asking is one held request of TestAskedWays.
type asking struct {
	b      *agents.Broker
	id     string
	cancel context.CancelFunc // ends the hook call
	hook   func(event, name string)
}

func (a asking) decide(t *testing.T, device string, d model.Decision) {
	t.Helper()
	if err := a.b.DecideBy(device, a.id, d); err != nil {
		t.Fatal(err)
	}
}
