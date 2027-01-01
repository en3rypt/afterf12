package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
	"deck/internal/store"
)

// startedWith is a mock started with these flags, as run starts it.
func startedWith(t *testing.T, options ...func(*mock) error) (*mock, *httptest.Server) {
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
	m.mu.Lock()
	m.reset()
	m.mu.Unlock()
	s := httptest.NewServer(m.phoneHandler())
	t.Cleanup(s.Close)
	return m, s
}

// opening is what a phone hears first.
type opening struct {
	hello     model.Hello
	layout    model.Layout
	state     model.State
	approvals model.Approvals
}

func heard(t *testing.T, phone *httptest.Server) opening {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lines := bufio.NewScanner(request(t, ctx, "GET", phone.URL+"/api/events", "").Body)
	lines.Buffer(nil, 1<<20)
	var o opening
	into := map[string]any{"hello": &o.hello, "layout": &o.layout, "state": &o.state, "approvals": &o.approvals}
	for name := ""; len(into) > 0 && lines.Scan(); {
		if event, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
			name = event
		}
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if v := into[name]; ok && v != nil {
			if err := json.Unmarshal([]byte(data), v); err != nil {
				t.Fatal(err)
			}
			delete(into, name)
		}
	}
	if len(into) != 0 {
		t.Fatalf("the stream ended early: %v", lines.Err())
	}
	return o
}

// sessions is each session of a state as "name status", with how many minutes it
// has had that status at the time at.
func sessions(state model.State, at int64) []string {
	var list []string
	for _, s := range state.Sessions {
		list = append(list, fmt.Sprintf("%s %s %d", s.Name, s.Status, (at-s.Since+30_000)/60_000))
	}
	return list
}

func TestDesignDeck(t *testing.T) {
	m, phone := startedWith(t, withDeck("design", dataDir), withNow("16:32"))
	if err := store.Validate(m.fx.config); err != nil {
		t.Errorf("the configuration: %+v", err)
	}
	o := heard(t, phone)

	at := time.Date(2026, 12, 30, 16, 32, 0, 0, time.Local)
	if now := time.UnixMilli(o.hello.Now); now.Sub(at).Abs() > time.Minute || o.hello.Start != at.UnixMilli() {
		t.Errorf("hello at %v, started %v", now, time.UnixMilli(o.hello.Start))
	}

	var pages []string
	for _, page := range o.layout.Profiles[0].Pages {
		line := page.Name + ":"
		for _, k := range page.Keys {
			line += " " + k.Label
		}
		pages = append(pages, line)
	}
	if want := []string{
		"Desk: backend Mic Volume Run tests Start web Meeting Sessions Push Local site Lock Usage",
		"Apps: Browser Mail Notes Calendar Terminal Editor Music Messages Play Next track Focus",
		"Sessions:",
	}; o.layout.Profiles[0].Name != "Work" || !slices.Equal(pages, want) {
		t.Errorf("profile %s: %q", o.layout.Profiles[0].Name, pages)
	}

	want := []string{"API refactor approval 0", "Database migration busy 12", "Docs site busy 3",
		"Flaky test failed 4", "Release notes done 20"}
	if got := sessions(o.state, o.hello.Now); !slices.Equal(got, want) {
		t.Errorf("sessions %q", got)
	}
	git := o.state.Sessions[1]
	if git.Repo == nil || git.Repo.Branch != "feature/db-migration" || git.Repo.Changed != 5 || git.Repo.PR == nil ||
		git.Repo.PR.Failed != 1 || git.Note != "Checks failed" || git.In != "backend" {
		t.Errorf("git %+v %+v", git, git.Repo)
	}
	for _, s := range o.state.Sessions[2:] {
		if s.Repo != nil || s.Note != "" {
			t.Errorf("%s has %+v %q", s.Name, s.Repo, s.Note)
		}
	}
	if u := o.state.Usage; len(u) != 2 || u[0].Kind != "5h" || u[0].Used != 42 ||
		time.UnixMilli(u[0].ResetsAt).Sub(at.Add(128*time.Minute)).Abs() > time.Minute {
		t.Errorf("usage %+v", u)
	}
	if r := o.state.Runs; len(r) != 1 || r[0].MacroID != "m_tests" || (o.hello.Now-r[0].EndedAt+30_000)/60_000 != 4 {
		t.Errorf("runs %+v", r)
	}
	if o.state.Front != "com.example.terminal" || o.state.Audio.Volume != 38 || o.state.Audio.MicMuted {
		t.Errorf("state %+v", o.state)
	}

	items := o.approvals.Items
	if len(items) != 2 || items[0].Body != "npm test" || items[1].Kind != model.KindQuestion {
		t.Fatalf("requests %+v", items)
	}
	left := time.Duration(items[0].ExpiresAt-o.hello.Now) * time.Millisecond
	if left > 38*time.Second || left < 30*time.Second {
		t.Errorf("npm test has %v left", left)
	}
}

// The page of sessions of the design has seven of its own, two of which ask.
func TestDesignSessions(t *testing.T) {
	m, phone := startedWith(t, withDeck("sessions", dataDir), withNow("16:32"))
	if err := store.Validate(m.fx.config); err != nil {
		t.Errorf("the configuration: %+v", err)
	}
	o := heard(t, phone)
	want := []string{"API refactor approval 0", "Pick a framework question 0", "docs waiting 3",
		"Namespace allocation preview component busy 12", "typescript-66 failed 6", "api done 20", "web 2 idle 45"}
	if got := sessions(o.state, o.hello.Now); !slices.Equal(got, want) {
		t.Errorf("sessions %q", got)
	}
	if s := o.state.Sessions[4]; s.Note != "Tests failed" {
		t.Errorf("%s has the note %q", s.Name, s.Note)
	}
	if items := o.approvals.Items; len(items) != 2 || items[1].SessionID != "s_1" || items[1].Session != "Pick a framework" {
		t.Errorf("requests %+v", items)
	}
}

// A request of the sample goes when its time is up.
func TestDesignRequestsExpire(t *testing.T) {
	m, phone := startedWith(t, withDeck("design", dataDir), func(m *mock) error {
		m.fx.approvals.Items[0].ExpiresAt = m.fx.hello.Now + 100
		return nil
	})
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		m.mu.Lock()
		left := len(m.approvals.Items)
		m.mu.Unlock()
		if left == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d requests are left", left)
		}
	}
	if got := heard(t, phone).approvals.Items; got[0].Kind != model.KindQuestion {
		t.Errorf("left: %+v", got)
	}
}

func TestStartFlags(t *testing.T) {
	design := withDeck("design", dataDir)
	calm := []string{"API refactor busy 1", "Database migration busy 12", "Docs site busy 3",
		"Flaky test failed 4", "Release notes done 20"}
	for name, tc := range map[string]struct {
		calm     calmFlag
		waits    string
		sessions []string
	}{
		"calm":  {calm: "on", sessions: calm},
		"first": {calm: "first", sessions: calm},
		"waits": {waits: "computer", sessions: append(slices.Clone(calm), "docs waiting 3")},
	} {
		_, phone := startedWith(t, design, withStart(tc.calm, tc.waits, ""))
		o := heard(t, phone)
		if got := sessions(o.state, o.hello.Now); !slices.Equal(got, tc.sessions) || len(o.approvals.Items) != 0 {
			t.Errorf("%s: %q, %d requests", name, got, len(o.approvals.Items))
		}
	}

	// On the fixtures of before, calm leaves no session waiting, and one waits
	// with -waits computer.
	for waits, want := range map[string]int{"": 0, "computer": 1} {
		_, phone := startedWith(t, withStart("on", waits, ""))
		waiting := 0
		for _, s := range heard(t, phone).state.Sessions {
			if s.Status == model.StWaiting {
				waiting++
			}
			if s.Since == 0 {
				t.Errorf("%s has no time", s.ID)
			}
		}
		if waiting != want {
			t.Errorf("-waits %q: %d wait", waits, waiting)
		}
	}

	for look, want := range map[string]model.LookSettings{
		"":         {Style: "glass", Theme: "tide"},
		"tide":     {Style: "glass", Theme: "tide"},
		"graphite": {Style: "glass", Theme: "graphite"},
		"mono":     {Style: "glass", Theme: "mono"},
		"contrast": {Style: "contrast", Theme: "tide"},
	} {
		_, phone := startedWith(t, design, withStart("", "", look))
		if got := heard(t, phone).layout.Look; got != want {
			t.Errorf("-look %q: %+v", look, got)
		}
	}

	var c calmFlag
	for value, want := range map[string]calmFlag{"true": "on", "first": "first", "false": ""} {
		if err := c.Set(value); err != nil || c != want {
			t.Errorf("-calm=%s: %q %v", value, c, err)
		}
	}
	m, _ := startedWith(t)
	for name, bad := range map[string]func(*mock) error{
		"-calm":    func(*mock) error { return c.Set("often") },
		"-deck":    withDeck("other", dataDir),
		"-now":     withNow("half past four"),
		"-waits":   withStart("", "phone", ""),
		"-look":    withStart("", "", "paper"),
		"-lose":    withCut(-1, 0),
		"-swallow": withCut(0, -1),
	} {
		if bad(m) == nil {
			t.Errorf("%s takes anything", name)
		}
	}
}

// The mock notes a session's new status when it changes, as the program does.
func TestMockSince(t *testing.T) {
	m, phone := startedWith(t, withDeck("design", dataDir), withNow("16:32"))
	time.Sleep(5 * time.Millisecond)
	before := model.Ms(m.now())
	for _, id := range []string{"a_design-run", "a_design-question"} {
		request(t, context.Background(), "POST", phone.URL+"/api/approval",
			`{"rid":"r","id":"`+id+`","decision":"deny"}`)
	}
	// The time is that of the change, not that of the first phone to look.
	after := model.Ms(m.now())
	time.Sleep(100 * time.Millisecond)
	o := heard(t, phone)
	if s := o.state.Sessions[0]; s.Status != model.StBusy || s.Since < before || s.Since > after {
		t.Errorf("answered: %s since %d, not within %d to %d", s.Status, s.Since, before, after)
	}
}

// post sends body to the phone port with exactly its request ID, and returns the
// status and the body of the answer, or the error of a connection that was cut.
func post(t *testing.T, phone *httptest.Server, path, body string) (int, string, error) {
	t.Helper()
	req, err := http.NewRequest("POST", phone.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", "v1 "+pairedPhone+" 0 n s")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(data)), err
}

// The mock runs a request ID once and tells what became of it, and -lose and
// -swallow cut a press off.
func TestMockOutcome(t *testing.T) {
	const okay = `{"status":"ok"}`
	press := func(rid, key string) string { return `{"rid":"` + rid + `","keyId":"` + key + `","held":false}` }
	check := func(t *testing.T, phone *httptest.Server, path, body string, code int, want string) {
		t.Helper()
		got, answer, err := post(t, phone, path, body)
		if err != nil || got != code || answer != want {
			t.Errorf("%s %s: %d %s %v, want %d %s", path, body, got, answer, err, code, want)
		}
	}
	front := func(m *mock) string {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.state.Front
	}
	const late = `{"error":"gone","message":"This came too late"}`

	t.Run("once", func(t *testing.T) {
		m, phone := startedWith(t)
		check(t, phone, "/api/press", press("a", "k_mic"), 200, okay)
		check(t, phone, "/api/press", press("a", "k_mic"), 200, okay)
		m.mu.Lock()
		if !m.state.Audio.MicMuted {
			t.Error("the microphone was switched twice")
		}
		m.mu.Unlock()
		check(t, phone, "/api/shown", `{"rid":"s","profile":"main","pinned":false}`, 200, okay)
		check(t, phone, "/api/outcome", `{"rid":"o1","of":"s"}`, 200, `{"known":true,"ok":true,"answer":`+okay+`}`)
		check(t, phone, "/api/outcome", `{"rid":"o2","of":"x"}`, 200, `{"known":false}`)
		check(t, phone, "/api/press", press("x", "k_mic"), 410, late)
		check(t, phone, "/api/outcome", `{"rid":"o3","of":""}`, 400,
			`{"error":"invalid","message":"The request body is not valid"}`)
		// A reset forgets, as the mock does everything.
		m.trigger("0")
		check(t, phone, "/api/press", press("x", "k_mic"), 200, okay)
	})

	t.Run("lose", func(t *testing.T) {
		m, phone := startedWith(t, withCut(2, 0))
		check(t, phone, "/api/press", press("a", "k_mic"), 200, okay)
		if code, answer, err := post(t, phone, "/api/press", press("b", "k_app1")); err == nil {
			t.Fatalf("the second press was answered: %d %s", code, answer)
		}
		if got := front(m); got != "com.apple.Notes" {
			t.Errorf("the press was not carried out: %s in front", got)
		}
		check(t, phone, "/api/outcome", `{"rid":"o","of":"b"}`, 200, `{"known":true,"ok":true,"answer":`+okay+`}`)
		check(t, phone, "/api/press", press("b", "k_app1"), 200, okay)
	})

	t.Run("swallow", func(t *testing.T) {
		m, phone := startedWith(t, withCut(0, 1))
		if code, answer, err := post(t, phone, "/api/press", press("b", "k_mic")); err == nil {
			t.Fatalf("the first press was answered: %d %s", code, answer)
		}
		m.mu.Lock()
		if m.state.Audio.MicMuted {
			t.Error("the press was carried out")
		}
		m.mu.Unlock()
		check(t, phone, "/api/outcome", `{"rid":"o","of":"b"}`, 200, `{"known":false}`)
		check(t, phone, "/api/press", press("b", "k_mic"), 410, late)
		check(t, phone, "/api/press", press("c", "k_mic"), 200, okay)
	})
}
