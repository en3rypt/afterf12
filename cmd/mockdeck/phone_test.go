package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"deck/internal/httpd"
)

// The mock has the manifest and the page that links it as the program does, spec
// 96.
func TestInstall(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	const link = `<link rel="manifest" href="/manifest.webmanifest">`
	for _, private := range []string{"missing", "on"} {
		m := newMock(fx, webDir)
		m.private = private
		s := httptest.NewServer(m.phoneHandler())
		t.Cleanup(s.Close)
		get := func(path, agent string) (int, string, string) {
			t.Helper()
			req, err := http.NewRequest("GET", s.URL+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("User-Agent", agent)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			return resp.StatusCode, resp.Header.Get("Content-Type"), string(body)
		}

		encrypted := private == "on"
		for _, agent := range []string{"Linux; Android 10; K", "iPhone"} {
			code, _, body := get("/", agent)
			if want := encrypted && agent != "iPhone"; code != http.StatusOK || strings.Contains(body, link) != want {
				t.Errorf("-private %s, %s: status %d, linked %v", private, agent, code, !want)
			}
		}
		code, kind, body := get(httpd.ManifestPath, "")
		switch {
		case encrypted && (code != http.StatusOK || kind != "application/manifest+json" || body != string(httpd.Manifest())):
			t.Errorf("-private %s: manifest %d %q %s", private, code, kind, body)
		case !encrypted && code != http.StatusNotFound:
			t.Errorf("-private %s: manifest %d", private, code)
		}
	}
}
