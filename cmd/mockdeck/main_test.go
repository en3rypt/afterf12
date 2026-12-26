package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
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

func request(t *testing.T, ctx context.Context, method, url, body string) *http.Response {
	t.Helper()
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
	if len(fx.tools) != 6 || len(fx.asks) != 3 || len(fx.config.Macros) != 4 {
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
