package agent_test

// Rule 113 at the broker's door, for what a code scan found (spec 97).

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	agents "deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/codex"
	"deck/internal/model"
)

// A session ID of more than 256 characters does not get in.
func TestRule113(t *testing.T) {
	for _, tc := range []struct {
		name, source, event string
		idLength, status    int // idLength is that of the ID as the agent sends it
	}{
		{"claude, at the limit", claude.Source, "Stop", 256, http.StatusOK},
		{"claude, one more", claude.Source, "Stop", 257, http.StatusBadRequest},
		{"claude, a request", claude.Source, "PermissionRequest", 257, http.StatusBadRequest},
		{"claude, very long", claude.Source, "Stop", 1 << 20, http.StatusBadRequest},
		// The "codex/" in front of Codex's ID counts too.
		{"codex, at the limit", codex.Source, "Stop", 250, http.StatusOK},
		{"codex, one more", codex.Source, "Stop", 251, http.StatusBadRequest},
		{"codex, a request", codex.Source, "PermissionRequest", 251, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var mu sync.Mutex
				events, requests := 0, 0
				b := agents.NewBroker(agents.Options{
					Adapters: []agents.Adapter{claude.Adapter{}, codex.Adapter{}},
					Hold:     func(string) string { return model.HoldHandoff },
					Phones:   func() int { return 1 },
					OnEvent:  func(agents.Event) { mu.Lock(); defer mu.Unlock(); events++ },
					OnChange: func(list []model.Approval) { mu.Lock(); defer mu.Unlock(); requests += len(list) },
				})
				body := fmt.Appendf(nil, `{"session_id":%q,"cwd":"/w","hook_event_name":%q,`+
					`"tool_name":"Bash","tool_input":{"command":"ls"}}`, strings.Repeat("a", tc.idLength), tc.event)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				r := httptest.NewRequest(http.MethodPost, "/hook/v1/"+tc.event, bytes.NewReader(body)).WithContext(ctx)
				rec := httptest.NewRecorder()
				done := make(chan struct{})
				go func() {
					defer close(done)
					b.HandleHook(rec, r, tc.source, tc.event)
				}()
				synctest.Wait()
				select {
				case <-done:
				default:
					cancel() // it is held
					<-done
					t.Error("the request is held")
				}
				mu.Lock()
				defer mu.Unlock()
				if rec.Code != tc.status {
					t.Errorf("status %d, want %d", rec.Code, tc.status)
				}
				if taken := tc.status == http.StatusOK; !taken && (events != 0 || requests != 0) {
					t.Errorf("%d events and %d requests stored", events, requests)
				} else if taken && events != 1 {
					t.Errorf("%d events", events)
				}
			})
		})
	}
}
