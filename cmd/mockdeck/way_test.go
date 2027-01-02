package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

func way(stream, page string, ends int, pairing string) func(*mock) error {
	return withWay(stream, page, ends, "", pairing)
}

func TestStreamRefused(t *testing.T) {
	for cause, want := range map[string]int{"full": 429, "network": 403, "address": 403, "attempts": 429} {
		m, phone := startedWith(t, way(cause, "current", -1, ""))
		status, body := answerTo(t, "GET", phone.URL+"/api/events", "")
		if status != want || refusedAs(t, body).Cause != cause {
			t.Errorf("-stream %s: %d %s", cause, status, body)
		}
		if !m.trigger("stream") {
			t.Fatal("no trigger stream")
		}
		heard(t, phone)
	}
}

func TestPageAndEnds(t *testing.T) {
	_, phone := startedWith(t)
	if _, body := answerTo(t, "GET", phone.URL+"/", ""); strings.Contains(body, "%PAGE%") {
		t.Error("the page's mark was not filled in")
	}
	if hello := heard(t, phone).hello; hello.Page != pageMark || hello.Ends != 0 {
		t.Errorf("by itself: %+v", hello)
	}
	for ends, said := range map[int]bool{0: true, 30: true, 31: false} {
		_, phone := startedWith(t, way("", "old", ends, ""))
		hello := heard(t, phone).hello
		days := time.UnixMilli(hello.Ends).Sub(time.Now()).Round(24 * time.Hour)
		if hello.Page != otherMark || (hello.Ends != 0) != said || said && days != time.Duration(ends)*24*time.Hour {
			t.Errorf("-ends %d: %q %d, %v", ends, hello.Page, hello.Ends, days)
		}
	}
	for _, bad := range []error{way("x", "current", -1, "")(&mock{}), way("", "new", -1, "")(&mock{}),
		way("", "current", -2, "")(&mock{}), way("", "current", -1, "x")(&mock{})} {
		if bad == nil {
			t.Error("a wrong value was taken")
		}
	}
}

func TestPairingFails(t *testing.T) {
	pair := `{"pairId":"p_mock","name":"iPhone"}`
	for state, want := range map[string]struct {
		status int
		cause  string
	}{
		"expired": {410, ""}, "refused": {403, "network"}, "address": {403, "address"}, "many": {429, "attempts"},
		"slow": {200, ""},
	} {
		m, phone := startedWith(t, way("", "current", -1, state))
		m.way.slow = time.Millisecond
		status, body := answerTo(t, "POST", phone.URL+"/api/pair", pair)
		if status != want.status || status != http.StatusOK && refusedAs(t, body).Cause != want.cause {
			t.Errorf("-pairing %s: %d %s", state, status, body)
		}
	}

	_, phone := startedWith(t, way("", "current", -1, "silent"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", phone.URL+"/api/pair", strings.NewReader(pair))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", "v1 p_mock 0 n s")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
		t.Errorf("silent answered %d", resp.StatusCode)
	}
}

func TestSetupPort(t *testing.T) {
	started := func(own string) (*mock, *httptest.Server) {
		m, _ := startedWith(t, func(m *mock) error { m.ownStart = own; return nil })
		s := httptest.NewServer(m.setupHandler())
		t.Cleanup(s.Close)
		return m, s
	}
	m, s := started("off")
	for path, want := range map[string]int{"/": 200, "/s/setup/setup.js": 200, "/s/extra/frame.js": 200,
		"/s/extra/frame.css": 200, "/s/extra/request.js": 404, "/s/phone/app.js": 404, "/api/events": 404,
		"/" + ownFile: 200, "/ping": 503} {
		if status, body := answerTo(t, "GET", s.URL+path, ""); status != want {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	about := func() (int, model.SetupInfo) {
		status, body := answerTo(t, "GET", s.URL+"/about?system=android", "")
		var info model.SetupInfo
		if err := json.Unmarshal([]byte(body), &info); err != nil {
			t.Fatal(err)
		}
		return status, info
	}
	status, info := about()
	if status != 200 || info.Tag != ownTag || info.File != ownFile || info.Left < 890 ||
		!strings.HasPrefix(info.Check, s.URL+"/ping?setup=") {
		t.Errorf("about: %d %+v", status, info)
	}
	m.trigger("trust")
	if status, body := answerTo(t, "GET", info.Check, ""); status != 200 {
		t.Errorf("trusted: %d %s", status, body)
	}
	m.trigger("closed")
	if status, _ := about(); status != 404 {
		t.Errorf("closed: %d", status)
	}

	for own, want := range map[string][2]int{"setup": {200, 503}, "seen": {200, 200}, "closed": {404, 503}} {
		_, s = started(own)
		got := [2]int{}
		got[0], _ = answerTo(t, "GET", s.URL+"/about", "")
		got[1], _ = answerTo(t, "GET", s.URL+"/ping", "")
		if got != want {
			t.Errorf("-own %s: about and check %v, want %v", own, got, want)
		}
	}
}

func TestSetupInState(t *testing.T) {
	m, phone := startedWith(t, func(m *mock) error { m.ownStart, m.way.port = "setup", 47902; return nil })
	m.mu.Lock()
	state, _ := m.snapshot()
	m.mu.Unlock()
	if heard(t, phone).state.Setup != 47902 || state.Setup != 47902 {
		t.Errorf("setup = %d", state.Setup)
	}
}
