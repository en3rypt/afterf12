package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// canFollow lists the sessions of the mock that wait for a stored prompt.
func canFollow(m *mock) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, _ := m.snapshot()
	var ids []string
	for _, s := range state.Sessions {
		if s.CanFollow {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

func TestFollowFlags(t *testing.T) {
	// The finished sessions of the test data: done, failed and idle.
	finished := []string{"s_4", "s_5", "s_6"}
	if got := canFollow(flagged(t)); !slices.Equal(got, finished) {
		t.Errorf("by default: %v", got)
	}
	if got := canFollow(flagged(t, withFollow("off", 0))); got != nil {
		t.Errorf("-follow off: %v", got)
	}
	for _, n := range []int{0, 3, 12} {
		reasons := flagged(t, withFollow("on", n)).config.Config.Reasons
		if len(reasons) != n {
			t.Errorf("-reasons %d: %d", n, len(reasons))
		}
		if where, message := reasonProblem(reasons); message != "" {
			t.Errorf("-reasons %d: %s %s", n, where, message)
		}
		// Those of the design's page of reasons, in its order.
		if n > 0 && (reasons[0].Text != "Explain first what this does and why." ||
			reasons[2].Text != "Don't install anything new.") ||
			n == 12 && reasons[11].Text != "Write down what you found and stop." {
			t.Errorf("-reasons %d: %v", n, reasons)
		}
	}
	for _, wrong := range []func(*mock) error{withFollow("", 0), withFollow("yes", 0), withFollow("on", 4)} {
		if err := run(context.Background(), "127.0.0.1:0", "127.0.0.1:0", webDir, dataDir,
			"ok", "missing", "off", "full", "off", wrong); err == nil {
			t.Error("a wrong flag was taken")
		}
	}
}

func TestFollowUp(t *testing.T) {
	m := flagged(t)
	send := func(session, prompt string, held bool) reply {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.followUp(model.SessionRequest{SessionID: session, Op: "follow", PromptID: prompt, Held: held})
	}
	for _, c := range []struct {
		session, prompt string
		held            bool
		status          int
		message         string
	}{
		{"s_4", "pr_test", false, http.StatusConflict, "Hold to send"},
		{"s_4", "pr_gone", true, http.StatusNotFound, "This prompt no longer exists"},
		{"s_2", "pr_test", true, http.StatusConflict, "This session isn't waiting any more"},
		{"s_4", "pr_test", true, http.StatusOK, ""},
		{"s_4", "pr_test", true, http.StatusConflict, "This session isn't waiting any more"},
	} {
		got := send(c.session, c.prompt, c.held)
		refused, _ := got.body.(model.ErrorResponse)
		if got.status != c.status || refused.Message != c.message {
			t.Errorf("%s %s %v: %d %+v", c.session, c.prompt, c.held, got.status, got.body)
		}
	}
	if got := canFollow(m); !slices.Equal(got, []string{"s_5", "s_6"}) {
		t.Errorf("after sending: %v", got)
	}
	entries := m.talk.View("s_4", 0).Entries
	if last := entries[len(entries)-1]; last.Kind != "prompt" || !strings.HasPrefix(last.Text, "Run the test suite") {
		t.Errorf("the conversation ends with %+v", last)
	}
}

func TestMockReasons(t *testing.T) {
	m, phone, admin := mayServers(t, model.FullControl())
	m.mu.Lock()
	m.reasonsStart = 3
	m.reset()
	m.mu.Unlock()
	m.trigger("1") // a tool asks
	m.mu.Lock()
	id := m.approvals.Items[0].ID
	m.mu.Unlock()
	decide := func(body string) int {
		t.Helper()
		return request(t, context.Background(), "POST", phone.URL+"/api/approval",
			`{"rid":"r","id":"`+id+`",`+body+`}`).StatusCode
	}
	for body, want := range map[string]int{
		`"decision":"allow","held":true,"reasonId":"rs_1"`:     http.StatusBadRequest,
		`"decision":"deny","interrupt":true,"reasonId":"rs_1"`: http.StatusBadRequest,
		`"decision":"deny","reasonId":"rs_9"`:                  http.StatusNotFound,
	} {
		if got := decide(body); got != want {
			t.Errorf("%s: %d, want %d", body, got, want)
		}
	}
	if got := decide(`"decision":"deny","reasonId":"rs_2"`); got != http.StatusOK {
		t.Errorf("deny with a reason: %d", got)
	}

	// A saved change of the reasons sends the requests again.
	var envelope model.ConfigEnvelope
	adminRequest(t, "GET", admin.URL+"/admin/config", "", &envelope)
	m.mu.Lock()
	before := m.approvals.Rev
	m.mu.Unlock()
	body := func() string {
		t.Helper()
		data, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	envelope.Config.Reasons = envelope.Config.Reasons[:1]
	envelope.Config.Reasons[0].Text = ""
	if got := adminRequest(t, "PUT", admin.URL+"/admin/config", body(), nil); got != http.StatusUnprocessableEntity {
		t.Errorf("an empty reason: %d", got)
	}
	envelope.Config.Reasons[0].Text = "Another."
	if got := adminRequest(t, "PUT", admin.URL+"/admin/config", body(), nil); got != http.StatusOK {
		t.Fatalf("save: %d", got)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, approvals := m.snapshot(); approvals.Rev <= before || len(approvals.Reasons) != 1 {
		t.Errorf("after the change: %+v", approvals)
	}
}
