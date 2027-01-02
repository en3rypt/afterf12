package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"deck/internal/claudecli"
	"deck/internal/model"
)

// answerTo sends a request of the phone and returns the status and the body.
func answerTo(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	resp := request(t, ctx, method, url, body)
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(bytes.TrimSpace(got))
}

// refusedAs is the sentence and the cause of an answer.
func refusedAs(t *testing.T, body string) model.ErrorResponse {
	t.Helper()
	var e model.ErrorResponse
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return e
}

func TestPageOf(t *testing.T) {
	for _, state := range pageOfStates {
		for _, deck := range []string{"full", "design"} {
			_, phone := startedWith(t, withDeck(deck, dataDir), withPageOf(state, dataDir))
			o := heard(t, phone)
			s := o.state.Sessions[0]
			var asks []model.Approval
			for _, a := range o.approvals.Items {
				if a.SessionID == s.ID {
					asks = append(asks, a)
				}
			}
			want := map[string]string{"request": model.StApproval, "two": model.StApproval, "done": model.StDone,
				"failed": model.StFailed, "bare": model.StIdle}[state]
			if want == "" {
				want = model.StBusy
			}
			requests := map[string]int{"request": 1, "two": 2}[state]
			if s.Status != want || len(asks) != requests {
				t.Errorf("%s, %s: %s with %d requests", deck, state, s.Status, len(asks))
			}
			switch state {
			case "working", "wifi", "refused", "stopping":
				if s.Repo == nil || s.Repo.Conflicts != 3 || s.Repo.PR == nil || s.Missing != nil || s.Test == nil {
					t.Errorf("%s: %+v %+v", state, s, s.Repo)
				}
				if s.Stopping != (state == "stopping") {
					t.Errorf("%s: stopping %t", state, s.Stopping)
				}
			case "request":
				if s.Repo == nil || s.Repo.PR != nil || s.Missing == nil || s.Missing.Pull != model.MissingOff ||
					asks[0].ExpiresAt-asks[0].CreatedAt != 38_000 {
					t.Errorf("%s: %+v %+v %+v", state, s, s.Missing, asks[0])
				}
			case "bare":
				if s.Repo != nil || s.Test != nil || s.Missing == nil || s.Missing.Git != model.MissingNone || !s.CanStop {
					t.Errorf("%s: %+v %+v", state, s, s.Missing)
				}
			case "done":
				if s.Source != model.SourceCodex || s.CanStop || s.CanFollow {
					t.Errorf("%s: %+v", state, s)
				}
			case "allowed":
				if len(o.approvals.Allowed) != 1 || o.approvals.Allowed[0] != (model.AllowedRule{Session: s.ID, Label: "npm test"}) {
					t.Errorf("%s: %+v", state, o.approvals.Allowed)
				}
			}
		}
	}
	_, phone := startedWith(t, withPageOf("refused", dataDir))
	s := heard(t, phone).state.Sessions[0]
	status, body := answerTo(t, "POST", phone.URL+"/api/session", `{"rid":"r","sessionId":"`+s.ID+`","op":"jump"}`)
	if status != http.StatusInternalServerError || refusedAs(t, body).Message != "App not found" {
		t.Errorf("jump: %d %s", status, body)
	}
	if err := withPageOf("resting", dataDir)(&mock{}); err == nil {
		t.Error("-page-of resting was taken")
	}
}

func TestMissingFacts(t *testing.T) {
	for _, tc := range []struct{ git, github, wantGit, wantPull string }{
		{"off", "ok", "off", ""}, {"many", "ok", "many", ""}, {"wait", "ok", "wait", ""}, {"none", "ok", "none", ""},
		{"busy", "ok", "", ""}, {"busy", "off", "", "off"}, {"busy", "elsewhere", "", "elsewhere"},
		{"busy", "none", "", "none"}, {"busy", "missing", "", "tool"}, {"busy", "signedout", "", "signedout"},
		{"busy", "failed", "", "failed"}, {"busy", "waiting", "", "wait"},
	} {
		_, phone := startedWith(t, withGit(tc.git, tc.github))
		// The third session of the fixtures has everything under -git busy.
		s := heard(t, phone).state.Sessions[2]
		var missing model.MissingView
		if s.Missing != nil {
			missing = *s.Missing
		}
		if missing != (model.MissingView{Git: tc.wantGit, Pull: tc.wantPull}) {
			t.Errorf("-git %s -github %s: %+v", tc.git, tc.github, missing)
		}
		if hasPR := s.Repo != nil && s.Repo.PR != nil; hasPR != (tc.wantGit == "" && tc.wantPull == "") {
			t.Errorf("-git %s -github %s: a pull request: %t", tc.git, tc.github, hasPR)
		}
	}
}

func TestPreparedStarts(t *testing.T) {
	press := `{"rid":"r","keyId":"k_new_tests","held":true}`
	for state, want := range map[string]struct {
		status  int
		message string
	}{
		"ok":        {http.StatusOK, ""},
		"slow":      {http.StatusOK, ""},
		"untrusted": {http.StatusInternalServerError, claudecli.ErrUntrusted.Error()},
		"failed":    {http.StatusInternalServerError, "Something went wrong"},
	} {
		m, phone := startedWith(t, withStarts(3, state, "yes", 0))
		m.work.slow = time.Millisecond
		if starts := heard(t, phone).layout.Starts; !slices.Equal(starts, designStarts) {
			t.Fatalf("starts: %+v", starts)
		}
		status, body := answerTo(t, "POST", phone.URL+"/api/press", press)
		if status != want.status || want.message != "" && refusedAs(t, body).Message != want.message {
			t.Errorf("-start %s: %d %s", state, status, body)
		}
	}
	_, phone := startedWith(t, withStarts(0, "ok", "no", 0))
	if starts := heard(t, phone).layout.Starts; len(starts) != 0 {
		t.Errorf("-starts 0: %+v", starts)
	}
	status, body := answerTo(t, "POST", phone.URL+"/api/session", `{"rid":"r","sessionId":"s_0","op":"prompt","promptId":"pr_test"}`)
	if status != http.StatusInternalServerError || refusedAs(t, body).Message != "Copied, but the session didn't open" {
		t.Errorf("-open no: %d %s", status, body)
	}
	for _, bad := range []error{withStarts(2, "ok", "yes", 0)(&mock{}), withStarts(0, "no", "yes", 0)(&mock{}),
		withStarts(0, "ok", "maybe", 0)(&mock{}), withStarts(0, "ok", "yes", -1)(&mock{})} {
		if bad == nil {
			t.Error("a wrong value was taken")
		}
	}
}

func TestFollowGoneAndFifty(t *testing.T) {
	_, phone := startedWith(t, withFollow("gone", 0), withTalk("fifty"), readable)
	s := heard(t, phone).state.Sessions[4]
	if !s.CanFollow {
		t.Fatalf("%+v", s)
	}
	status, body := answerTo(t, "POST", phone.URL+"/api/session",
		`{"rid":"r","sessionId":"`+s.ID+`","op":"follow","promptId":"pr_test","held":true}`)
	if status != http.StatusConflict || refusedAs(t, body).Message != "This session isn't waiting any more" {
		t.Errorf("follow: %d %s", status, body)
	}
	if now := heard(t, phone).state.Sessions[4]; now.CanFollow {
		t.Errorf("it still waits: %+v", now)
	}
	status, body = answerTo(t, "GET", phone.URL+"/api/talk?id="+s.ID, "")
	var view model.TalkView
	if err := json.Unmarshal([]byte(body), &view); status != http.StatusOK || err != nil || len(view.Entries) != 50 {
		t.Errorf("talk: %d, %d entries, %v", status, len(view.Entries), err)
	}
}

// readable gives the phone every right and the private connection, which a
// conversation needs.
func readable(m *mock) error {
	m.mayStart, m.privateStart = model.Rights(), "on"
	return nil
}

// runOf presses a macro's key and waits until its run is as done says.
func runOf(t *testing.T, phone *httptest.Server, done func(model.RunDetail) bool) model.RunDetail {
	t.Helper()
	status, body := answerTo(t, "POST", phone.URL+"/api/press", `{"rid":"r","keyId":"k_start","held":true}`)
	var pressed model.ActionResponse
	if err := json.Unmarshal([]byte(body), &pressed); status != http.StatusOK || err != nil || pressed.RunID == "" {
		t.Fatalf("press: %d %s", status, body)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		status, body := answerTo(t, "GET", phone.URL+"/api/run?id="+pressed.RunID, "")
		var detail model.RunDetail
		if err := json.Unmarshal([]byte(body), &detail); status != http.StatusOK || err != nil {
			t.Fatalf("run: %d %s", status, body)
		}
		if done(detail) {
			return detail
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run is %s", body)
		}
	}
}

func TestRunShapes(t *testing.T) {
	ended := func(d model.RunDetail) bool { return d.Status != model.RunRunning }
	of := func(shape string, done func(model.RunDetail) bool) model.RunDetail {
		_, phone := startedWith(t, withDeck("design", dataDir), withMacros(shape, "ok"), withStarts(-1, "ok", "yes", 5))
		return runOf(t, phone, done)
	}
	statuses := func(d model.RunDetail) (list []string) {
		for _, s := range d.Steps {
			list = append(list, s.Status)
		}
		return list
	}

	d := of("long", func(model.RunDetail) bool { return true })
	if d.Status != model.RunRunning || len(d.Steps) != 30 || d.Steps[13].Status != "ok" ||
		d.Steps[14].Status != "running" || d.Steps[15].Status != "" || d.Ms < 252_000 || d.Ms > 260_000 {
		t.Errorf("long: %+v", d)
	}
	d = of("steps", ended)
	if d.Status != model.RunFailed || d.Ms != 32_000 || !slices.Equal(statuses(d), []string{"ok", "ok", "failed", ""}) ||
		d.Steps[2] != (model.StepShown{Label: "Waiting for port 3000", Status: "failed", Ms: 30_000, Error: "Timed out"}) ||
		!slices.Equal(d.Tail, leftLines) || d.ExitCode != nil {
		t.Errorf("steps: %+v", d)
	}
	d = of("silent", ended)
	if d.Status != model.RunFailed || d.Ms != 200 || len(d.Tail) != 0 || d.ExitCode == nil || *d.ExitCode != 1 || d.Steps != nil {
		t.Errorf("silent: %+v", d)
	}
	d = of("passed", ended)
	if d.Status != model.RunOK || d.Ms != 3100 || !slices.Equal(d.Tail, passedLines) || d.Steps != nil {
		t.Errorf("passed: %+v", d)
	}
}
