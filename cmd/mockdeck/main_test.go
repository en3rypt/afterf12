package main

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"deck/internal/model"
)

const (
	dataDir = "../../internal/model/testdata"
	webDir  = "../../web"
)

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(newMock(fx, webDir).phoneHandler())
	t.Cleanup(s.Close)
	return s
}

// The tests write "r", "r1" or "r2" as the ID of some request. The mock runs an
// ID once, as the program does, so each gets a number of its own.
var (
	someRID = regexp.MustCompile(`"rid":"r[12]?"`)
	rids    atomic.Int64
)

func request(t *testing.T, ctx context.Context, method, url, body string) *http.Response {
	t.Helper()
	body = someRID.ReplaceAllStringFunc(body, func(string) string {
		return `"rid":"n` + strconv.FormatInt(rids.Add(1), 10) + `"`
	})
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", "v1 d_0123456789abcdef 0 n s")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestFixturesLoad(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(fx.tools) != 6 || len(fx.asks) != 3 || len(fx.config.Macros) != 5 {
		t.Errorf("loaded %d tools, %d asks, %d macros", len(fx.tools), len(fx.asks), len(fx.config.Macros))
	}
}

func TestRoutes(t *testing.T) {
	s := testServer(t)
	for _, tc := range []struct{ method, path, body, contentType string }{
		{"GET", "/", "", "text/html; charset=utf-8"},
		{"GET", "/s/shared/tokens.css", "", "text/css; charset=utf-8"},
		{"GET", "/ping", "", "application/json"},
		{"POST", "/api/press", `{"rid":"r1","keyId":"k_lock","held":false}`, "application/json"},
	} {
		resp := request(t, context.Background(), tc.method, s.URL+tc.path, tc.body)
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != tc.contentType {
			t.Errorf("%s %s: %d %q %s", tc.method, tc.path, resp.StatusCode, resp.Header.Get("Content-Type"), body)
		}
		if strings.Contains(string(body), "%NAME%") {
			t.Errorf("%s %s: the name was not filled in", tc.method, tc.path)
		}
	}
}

func TestStreamSendsFourEvents(t *testing.T) {
	s := testServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp := request(t, ctx, "GET", s.URL+"/api/events", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	var events []string
	for len(events) < 4 && lines.Scan() {
		if name, found := strings.CutPrefix(lines.Text(), "event: "); found {
			events = append(events, name)
		}
	}
	if want := []string{"hello", "layout", "state", "approvals"}; !slices.Equal(events, want) {
		t.Errorf("events = %v, want %v (%v)", events, want, lines.Err())
	}
}

func TestSignCheck(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(newMock(fx, webDir).adminHandler())
	t.Cleanup(s.Close)

	sum := func(key []byte, message string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(message))
		return h.Sum(nil)
	}
	for _, pairing := range []bool{false, true} {
		secret := make([]byte, 16)
		rand.Read(secret)
		id, nonce := model.NewID("d"), model.NewToken(12)
		ts := time.Now().UnixMilli()
		body := `{"name":"Zoë 📱 ` + model.NewToken(8) + `"}`
		key := secret
		if !pairing {
			key = sum(secret, "deck-device-v1\n"+id)
		}
		message := fmt.Sprintf("v1\nPOST\n/api/press?a=1\n%d\n%s\n%x", ts, nonce, sha256.Sum256([]byte(body)))
		header := fmt.Sprintf("v1 %s %d %s %x", id, ts, nonce, sum(key, message))
		// The last hex digit is swapped for another one.
		altered := header[:len(header)-1] + "0"
		if altered == header {
			altered = header[:len(header)-1] + "1"
		}

		for sent, want := range map[string]string{
			header:  `{"ok":true}`,
			altered: `{"ok":false,"message":"header differs"}`,
		} {
			input, err := json.Marshal(map[string]any{
				"secret": base64.RawURLEncoding.EncodeToString(secret), "deviceId": id, "pairing": pairing,
				"method": "POST", "path": "/api/press?a=1", "body": body, "ts": ts, "nonce": nonce,
				"key": base64.RawURLEncoding.EncodeToString(key), "header": sent,
			})
			if err != nil {
				t.Fatal(err)
			}
			resp := request(t, context.Background(), "POST", s.URL+"/mock/sign-check", string(input))
			answer, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(string(answer)); resp.StatusCode != http.StatusOK || got != want {
				t.Errorf("pairing %v: %d %s, want %s", pairing, resp.StatusCode, got, want)
			}
		}
	}
}

func TestCanStopFollowsStatus(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	check := func(when string, want ...bool) {
		t.Helper()
		m.mu.Lock()
		state, _ := m.snapshot()
		m.mu.Unlock()
		var got []bool
		for _, s := range state.Sessions {
			got = append(got, s.CanStop)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: canStop = %v, want %v", when, got, want)
		}
	}
	// s_0, s_1 and s_7 are busy, s_3 is in the background.
	start := []bool{true, true, false, true, false, false, false, true}
	check("start", start...)
	m.trigger("2") // a question for s_1
	check("question", start...)
	m.mu.Lock()
	m.removeApproval(0, model.StWaiting)
	m.mu.Unlock()
	check("waiting", true, false, false, true, false, false, false, true)
}

func TestPrivateSwitches(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	m.switchTime = 600 * time.Millisecond // longer than the three requests of set
	s := httptest.NewServer(m.adminHandler())
	t.Cleanup(s.Close)

	call := func(method, body string) model.PrivateView {
		t.Helper()
		req, err := http.NewRequest(method, s.URL+"/admin/private", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer mock")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var view model.PrivateView
		if err := model.DecodeStrict(resp.Body, &view); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: %d %v", method, body, resp.StatusCode, err)
		}
		return view
	}
	// set posts, expects "working" with the present state, and waits for the end.
	set := func(on bool) model.PrivateView {
		t.Helper()
		body := fmt.Sprintf(`{"on":%v}`, on)
		before := call("GET", "")
		for _, view := range []model.PrivateView{call("POST", body), call("GET", ""), call("POST", body)} {
			if view.State != "working" || view.On != before.On || view.Address != "" || view.Message != "" || view.Left {
				t.Errorf("during a switch to %v: %+v", on, view)
			}
		}
		m.mu.Lock()
		known := m.systemInfo().Private
		m.mu.Unlock()
		if !known {
			t.Errorf("during a switch to %v: not known", on)
		}
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if view := call("GET", ""); view.State != "working" {
				return view
			}
			if time.Now().After(end) {
				t.Fatalf("the switch to %v did not end", on)
			}
		}
	}
	check := func(when string, view model.PrivateView, state string, on bool, devices int) {
		t.Helper()
		m.mu.Lock()
		defer m.mu.Unlock()
		address := ""
		if on || state == "ready" {
			address = privateAddress
		}
		if view.State != state || view.On != on || view.Address != address || m.systemInfo().Private != on {
			t.Errorf("%s: %+v, want state %q, on %v", when, view, state, on)
		}
		if view.Message != "" || view.Left {
			t.Errorf("%s: message %q, left %v", when, view.Message, view.Left)
		}
		if len(m.devices) != devices {
			t.Errorf("%s: %d phones, want %d", when, len(m.devices), devices)
		}
	}
	start := func(state string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.privateStart = state
		m.reset()
	}

	check("start", call("GET", ""), "missing", false, 2)
	check("on while missing", set(true), "missing", false, 2)
	start("broken")
	check("repair", set(true), "on", true, 2)
	check("back", set(false), "ready", false, 0)
	check("on", set(true), "on", true, 0)

	start("left")
	left := call("GET", "")
	m.mu.Lock()
	known := m.systemInfo().Private
	m.mu.Unlock()
	if left.On || left.State != "ready" || left.Message != msgRuleLeft || !left.Left || !known {
		t.Errorf("left: %+v, known %v", left, known)
	}
	check("try again", set(false), "ready", false, 2)

	start("working")
	call("POST", `{"on":true}`)
	time.Sleep(2 * m.switchTime)
	if view := call("GET", ""); view.State != "working" || view.On {
		t.Errorf("working: %+v", view)
	}
}

func TestUnknownPrivateState(t *testing.T) {
	err := run(context.Background(), "127.0.0.1:0", "127.0.0.1:0", webDir, dataDir, "ok", "off", "off", "full", "off")
	if err == nil || !strings.Contains(err.Error(), "-private must be") {
		t.Errorf("run = %v", err)
	}
}

// Both ports serve the files that are loaded when needed, and a saved look
// reaches an open stream as a new layout.
func TestLook(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	phone := httptest.NewServer(m.phoneHandler())
	admin := httptest.NewServer(m.adminHandler())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	// The stream ends with ctx, so that the servers can close.
	t.Cleanup(func() { cancel(); phone.Close(); admin.Close() })

	for _, s := range []*httptest.Server{phone, admin} {
		resp := request(t, ctx, "GET", s.URL+"/s/extra/look.css", "")
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/css; charset=utf-8" {
			t.Errorf("look.css: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}

	resp := request(t, ctx, "GET", phone.URL+"/api/events", "")
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	layout := func() model.Layout {
		t.Helper()
		var found bool
		for lines.Scan() {
			if lines.Text() == "event: layout" {
				found = true
			} else if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok && found {
				var l model.Layout
				if err := json.Unmarshal([]byte(data), &l); err != nil {
					t.Fatal(err)
				}
				return l
			}
		}
		t.Fatalf("no layout event: %v", lines.Err())
		return model.Layout{}
	}
	first := layout()
	if want := (model.LookView{Style: model.StyleGlass, Theme: model.ThemeTide}); first.Look != want {
		t.Errorf("first look = %+v, want %+v", first.Look, want)
	}

	config := clone(fx.config)
	want := model.LookSettings{Style: model.StyleGlass, Theme: model.ThemeMoss}
	config.Settings.Look = want
	// Moss has no files of its own, so it comes as made.
	body, err := json.Marshal(model.ConfigEnvelope{Rev: 1, Config: config})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, "PUT", admin.URL+"/admin/config", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer mock")
	saved, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	saved.Body.Close()
	if saved.StatusCode != http.StatusOK {
		t.Fatalf("save: status %d", saved.StatusCode)
	}
	next := layout()
	if next.Look.Style != want.Style || next.Look.Theme != model.ThemeMade || next.Look.Sheet == "" || next.Rev == first.Rev {
		t.Errorf("after the save: look %+v rev %d, want moss as made and a new rev (was %d)", next.Look, next.Rev, first.Rev)
	}

	if !m.trigger("0") {
		t.Fatal("no reset trigger")
	}
	if reset := layout(); reset.Look != first.Look {
		t.Errorf("after a reset: look %+v, want %+v", reset.Look, first.Look)
	}
}
