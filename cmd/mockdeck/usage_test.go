package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

func TestUsageFlags(t *testing.T) {
	for _, c := range []struct {
		option func(*mock) error
		want   string
	}{
		{withUsage("some", "off"), "-usage must be"},
		{withUsage("normal", "yes"), "-wrap must be"},
		{withTalk("short"), "-talk must be"},
	} {
		err := run(context.Background(), "127.0.0.1:0", "127.0.0.1:0", webDir, dataDir, "ok", "missing", "off",
			"full", "off", c.option)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("run = %v, want %q", err, c.want)
		}
	}
}

// flagged is a mock with these flags.
func flagged(t *testing.T, options ...func(*mock) error) *mock {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	for _, option := range options {
		if err := option(m); err != nil {
			t.Fatal(err)
		}
	}
	m.reset()
	return m
}

func (m *mock) used() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, _ := m.snapshot()
	list := []string{}
	for _, w := range state.Usage {
		list = append(list, w.Agent+" "+w.Kind+" "+strconv.Itoa(w.Used))
	}
	return list
}

func TestUsageStates(t *testing.T) {
	normal := []string{"claude 5h 42", "claude week 18", "codex 5h 7", "codex week 63"}
	high := []string{"claude 5h 96", "claude week 90", "claude spend 104", "codex 5h 89", "codex week 100"}
	for usage, want := range map[string][]string{"none": {}, "normal": normal, "old": normal, "high": high} {
		m := flagged(t, withUsage(usage, "off"))
		if got := m.used(); !slices.Equal(got, want) {
			t.Errorf("-usage %s: %v", usage, got)
		}
		m.mu.Lock()
		now := model.Ms(time.Now())
		for _, w := range m.state.Usage {
			if age := now - w.At; (usage == "old") != (age > 30*60*1000) || w.ResetsAt <= now {
				t.Errorf("-usage %s: read %d ms ago, resets at %d", usage, age, w.ResetsAt)
			}
		}
		m.mu.Unlock()
	}
}

func TestWrapStates(t *testing.T) {
	for _, state := range wrapStates {
		m := flagged(t, withUsage("normal", state))
		s := httptest.NewServer(m.adminHandler())
		var status model.UsageStatus
		adminRequest(t, "GET", s.URL+"/admin/usage", "", &status)
		want := strings.Replace(state, "noline", "off", 1)
		if status.Wrap != want || status.Line != (state != "noline") || len(status.Windows) != 2 {
			t.Errorf("-wrap %s: %+v", state, status)
		}

		var plan model.UsagePlan
		var refused model.ErrorResponse
		if state == "edited" || state == "unusable" {
			for _, path := range []string{"/admin/usage/plan", "/admin/usage/uninstall"} {
				if code := adminRequest(t, "POST", s.URL+path, "", &refused); code != http.StatusConflict || refused.Message == "" {
					t.Errorf("-wrap %s %s: %d %+v", state, path, code, refused)
				}
			}
			if len(m.used()) != 4 {
				t.Errorf("-wrap %s: %v after a refusal", state, m.used())
			}
			s.Close()
			continue
		}
		adminRequest(t, "POST", s.URL+"/admin/usage/plan", "", &plan)
		if (plan.Before == "") != (state == "noline") || !strings.HasPrefix(plan.After, "deck_in=") ||
			!strings.HasSuffix(plan.After, plan.Before) {
			t.Errorf("-wrap %s: plan %+v", state, plan)
		}
		if code := adminRequest(t, "POST", s.URL+"/admin/usage/install", `{"planId":"`+plan.ID+`"}`, nil); code != http.StatusOK {
			t.Errorf("-wrap %s: install %d", state, code)
		}
		adminRequest(t, "GET", s.URL+"/admin/usage", "", &status)
		if status.Wrap != "on" || !status.Line {
			t.Errorf("-wrap %s, turned on: %+v", state, status)
		}
		adminRequest(t, "POST", s.URL+"/admin/usage/uninstall", "", nil)
		if got := m.used(); !slices.Equal(got, []string{"codex 5h 7", "codex week 63"}) {
			t.Errorf("-wrap %s, turned off: %v", state, got)
		}
		s.Close()
	}
}

func TestTalkStates(t *testing.T) {
	for _, state := range talkStates {
		m := flagged(t, withTalk(state))
		view := func() model.TalkView { return m.talk.View("s_0", 0) }
		got := view()
		entries := map[string]int{"off": 0, "empty": 0, "long": len(longTalk()), "hostile": len(hostileTalk()),
			"fifty": 50} // as many as are kept of a session
		if got.Kept != (state != "off") || len(got.Entries) != entries[state] {
			t.Errorf("-talk %s: kept %v, %d entries", state, got.Kept, len(got.Entries))
		}
		m.trigger("7")
		if more := view(); state != "off" && len(more.Entries) != min(len(got.Entries)+1, 50) {
			t.Errorf("-talk %s, trigger 7: %d entries", state, len(more.Entries))
		}

		// The port asks for read and an encrypted connection, as the program does.
		ask := func() (int, string) {
			s := httptest.NewServer(m.phoneHandler())
			defer s.Close()
			resp := request(t, context.Background(), "GET", s.URL+"/api/talk?id=s_0&after=0", "")
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			return resp.StatusCode, string(body)
		}
		if code, body := ask(); code != http.StatusForbidden {
			t.Errorf("without read: %d %s", code, body)
		}
		m.mu.Lock()
		m.devices[0].May = model.Rights()
		m.mu.Unlock()
		if code, body := ask(); code != http.StatusForbidden || !strings.Contains(body, "Needs an encrypted connection") {
			t.Errorf("plain: %d %s", code, body)
		}
		m.mu.Lock()
		m.private = "on"
		m.mu.Unlock()
		if code, body := ask(); code != http.StatusOK || !strings.Contains(body, `"entries":[`) {
			t.Errorf("-talk %s: %d %s", state, code, body)
		}

		// Switched off in the editor: forgotten at once, and on again it is empty.
		m.mu.Lock()
		config := clone(m.config)
		m.mu.Unlock()
		for _, keep := range []bool{false, true} {
			config.Config.Settings.Talk.Keep = keep
			answer := m.putConfig(nil, config)
			if answer.status != http.StatusOK {
				t.Fatalf("save: %+v", answer)
			}
			config.Rev++
			if got := view(); got.Kept != keep || len(got.Entries) != 0 {
				t.Errorf("-talk %s, keep %v: %+v", state, keep, got)
			}
		}
	}
}
