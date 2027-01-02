package main

// A session that goes from the list takes the rules that phones gave it, also
// when its agent was killed and no hook said that it ended.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/model"
	"deck/internal/platform/fake"
	"deck/internal/store"
)

// The setup page says how long it stays open, and the certificate that is on
// when it ends.
func TestOwnLeftAndEnds(t *testing.T) {
	r := newOwnRig(t, 0)
	left := func() time.Duration {
		t.Helper()
		_, _, _, _, left, ok := r.own.Setup()
		if !ok {
			t.Fatal("the setup page is not open")
		}
		return left
	}
	r.do("prepare")
	first := left()
	if first > setupWindow || first < setupWindow-time.Minute {
		t.Errorf("left %v of %v", first, setupWindow)
	}
	r.wait(time.Minute)
	if got := left(); got > first-time.Minute || got < first-2*time.Minute {
		t.Errorf("a minute later: %v, was %v", got, first)
	}
	if ends := r.own.Ends(); !ends.IsZero() {
		t.Errorf("ends %v before the switch", ends)
	}
	r.see()
	view := r.do("switch")
	if ends := r.own.Ends(); view.Ends == 0 || model.Ms(ends) != view.Ends {
		t.Errorf("ends %v, the editor has %d", ends, view.Ends)
	}
	r.do("off")
	if ends := r.own.Ends(); !ends.IsZero() {
		t.Errorf("ends %v once off", ends)
	}
}

func TestRulesLeaveWithSession(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	synctest.Test(t, func(t *testing.T) {
		a := &app{
			store: s, platform: fake.New(), home: t.TempDir(), ctx: t.Context(),
			log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		a.opts.fake = true
		a.assemble(t.TempDir())
		defer a.hub.Close()
		defer a.macros.Stop()
		// A phone that answers, so that requests are held.
		if err := s.PutDevice(model.Device{ID: "d_1", Name: "Phone", Key: "a2V5", May: model.FullControl()}); err != nil {
			t.Fatal(err)
		}
		sub, err := a.hub.Subscribe("d_1")
		if err != nil {
			t.Fatal(err)
		}
		defer sub.Close()

		const id = "aaaaaaaa-1111-4111-8111-111111111111"
		listed := []claudecli.Entry{{SessionID: id, ID: "short", PID: 100, Cwd: "/work/a", Kind: "interactive"}}
		a.table.SetRoster(listed, nil)

		body, err := json.Marshal(map[string]any{
			"session_id": id, "cwd": "/work/a", "hook_event_name": "PermissionRequest",
			"tool_name": "Bash", "tool_input": map[string]any{"command": "ls"},
			"permission_suggestions": []any{map[string]any{
				"type": "addRules", "behavior": "allow", "destination": "session",
				"rules": []any{map[string]any{"toolName": "Bash", "ruleContent": "ls"}},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/hook/v1/PermissionRequest", bytes.NewReader(body))
			a.broker.HandleHook(httptest.NewRecorder(), req, claude.Source, "PermissionRequest")
		}()
		synctest.Wait()
		var held model.Approvals
		for range 4 {
			event, data, err := sub.Next(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if event == model.EvApprovals {
				if err := json.Unmarshal(data, &held); err != nil {
					t.Fatal(err)
				}
			}
		}
		if len(held.Items) != 1 {
			t.Fatalf("%d requests held", len(held.Items))
		}
		zero := 0
		err = a.broker.DecideBy("d_1", held.Items[0].ID, model.Decision{Choice: "always", Held: true, Suggestion: &zero})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if n := len(a.broker.Allowed()); n != 1 {
			t.Fatalf("%d rules", n)
		}

		// The agent is killed: two rosters lack it, and no hook says anything.
		a.table.SetRoster(nil, nil)
		if n := len(a.broker.Allowed()); n != 1 {
			t.Errorf("%d rules after one roster without it", n)
		}
		a.table.SetRoster(nil, nil)
		if got := a.broker.Allowed(); len(got) != 0 {
			t.Errorf("rules of a session that is gone: %+v", got)
		}
	})
}
