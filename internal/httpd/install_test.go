package httpd

// Installing the deck as an app, spec 96.

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"deck/internal/brand"
	"deck/internal/model"
	"deck/web"
)

const (
	chromeAndroid = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) " +
		"Chrome/141.0.0.0 Mobile Safari/537.36"
	safariIPhone = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_6 like Mac OS X) AppleWebKit/605.1.15 " +
		"(KHTML, like Gecko) Version/18.6 Mobile/15E148 Safari/604.1"
	safariIPad = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 " +
		"(KHTML, like Gecko) Version/18.6 Safari/605.1.15"
	chromeDesktop = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 " +
		"(KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"
)

// Rule 106: the manifest is served only over an encrypted connection, and holds
// the product's name and fixed values, nothing of this computer.
func TestRule106(t *testing.T) {
	want := `{"id":"/","name":"` + brand.Name + `","short_name":"` + brand.Name + `","start_url":"/","scope":"/",` +
		`"display":"standalone","theme_color":"#000000","background_color":"#000000","icons":[` +
		`{"src":"/s/extra/icon-192.png","sizes":"192x192","type":"image/png","purpose":"any"},` +
		`{"src":"/s/extra/icon-512.png","sizes":"512x512","type":"image/png","purpose":"any"},` +
		`{"src":"/s/extra/icon-512.png","sizes":"512x512","type":"image/png","purpose":"maskable"}]}`
	served := func(t *testing.T, w *httptest.ResponseRecorder) {
		t.Helper()
		wantOK(t, w)
		for name, value := range map[string]string{
			"Content-Type":  "application/manifest+json",
			"Cache-Control": "no-cache",
		} {
			if got := w.Header().Get(name); got != value {
				t.Errorf("%s = %q, want %q", name, got, value)
			}
		}
		if w.Header().Get("ETag") == "" {
			t.Error("no ETag")
		}
		if got := w.Body.String(); got != want {
			t.Errorf("manifest = %s\nwant %s", got, want)
		}
	}
	none := func(t *testing.T, w *httptest.ResponseRecorder) {
		t.Helper()
		wantError(t, w, http.StatusNotFound, model.ErrNotFound, "Not found")
	}

	// The computer's name, its private name, its address and, with the home
	// folder, its user.
	of := []string{"macbook", tailName, lanIP, "127.0.0.1"}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		of = append(of, home)
	}
	for _, own := range of {
		if strings.Contains(strings.ToLower(string(Manifest())), strings.ToLower(own)) {
			t.Errorf("the manifest holds %q", own)
		}
	}

	t.Run("Tailscale", func(t *testing.T) {
		r := newRig(t, with(&fakePrivate{host: tailHost}))
		served(t, serve(r.phone, proxyRequest("GET", ManifestPath, "")))
		// This computer itself is answered too, but its connection is plain.
		none(t, serve(r.phone, request("GET", ManifestPath, "", "127.0.0.1:50000", "127.0.0.1:47800")))
	})
	t.Run("own certificate", func(t *testing.T) {
		own := newOwn(t, lanIP)
		r := newRig(t, withOwn(own))
		// Before the certificate is in use: its port answers only GET /ping, and
		// the plain port has no manifest.
		wantRefused(t, serve(r.phone, tlsRequest("GET", ManifestPath, "")))
		none(t, serve(r.phone, phoneRequest("GET", ManifestPath, "")))
		own.set(ownTag)
		served(t, serve(r.phone, tlsRequest("GET", ManifestPath, "")))
	})
	t.Run("plain", func(t *testing.T) {
		r := newRig(t)
		none(t, serve(r.phone, phoneRequest("GET", ManifestPath, "")))
		// A header can't make a plain connection a private one.
		claimed := phoneRequest("GET", ManifestPath, "")
		claimed.Header.Set("X-Forwarded-Proto", "https")
		none(t, serve(r.phone, claimed))
	})
	t.Run("editor and setup", func(t *testing.T) {
		own := newOwn(t, lanIP)
		own.set(ownTag)
		own.open = true
		r := newRig(t, withOwn(own))
		none(t, serve(r.admin, adminRequest("GET", ManifestPath, "")))
		none(t, serve(r.setupPage(), setupRequest("GET", ManifestPath)))
	})
}

// Rule 107: only Android over an encrypted connection gets the link. Every other
// browser gets the page byte for byte as before.
func TestRule107(t *testing.T) {
	own := newOwn(t, lanIP)
	r := newRig(t, withOwn(own), func(d *Deps) { d.Static = web.FS })
	private := newRig(t, with(&fakePrivate{host: tailHost}), func(d *Deps) { d.Static = web.FS })

	source, err := web.FS.ReadFile("phone/index.html")
	if err != nil {
		t.Fatal(err)
	}
	before := bytes.ReplaceAll(source, []byte(namePlaceholder), []byte(brand.Name))
	// The mark of the page's files, which both pages carry.
	before = bytes.ReplaceAll(before, []byte(pagePlaceholder), []byte(r.phone.page))
	const line = `<link rel="manifest" href="/manifest.webmanifest">` + "\n"
	linked := bytes.Replace(before, []byte("</head>"), []byte(line+"</head>"), 1)
	if bytes.Equal(linked, before) || bytes.Contains(before, []byte(`rel="manifest"`)) {
		t.Fatal("the page has no head to link in, or already links a manifest")
	}

	tags := map[string]string{} // "linked" or "plain" to its ETag
	check := func(t *testing.T, h http.Handler, req *http.Request, offered bool) {
		t.Helper()
		w := serve(h, req)
		wantOK(t, w)
		want, kind := before, "plain"
		if offered {
			want, kind = linked, "linked"
		}
		if !bytes.Equal(w.Body.Bytes(), want) {
			t.Errorf("%q: not the %s page: %d bytes, want %d", req.UserAgent(), kind, w.Body.Len(), len(want))
		}
		tag := w.Header().Get("ETag")
		if was, seen := tags[kind]; tag == "" || seen && was != tag {
			t.Errorf("%q: ETag %q of the %s page, was %q", req.UserAgent(), tag, kind, was)
		}
		tags[kind] = tag
		if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("Content-Type = %q", got)
		}
	}
	as := func(req *http.Request, agent string) *http.Request {
		req.Header.Set("User-Agent", agent)
		return req
	}
	agents := []string{chromeAndroid, safariIPhone, safariIPad, chromeDesktop, ""}

	for _, agent := range agents {
		android := agent == chromeAndroid
		check(t, r.phone, as(phoneRequest("GET", "/", ""), agent), false)
		check(t, private.phone, as(proxyRequest("GET", "/", ""), agent), android)
	}
	own.set(ownTag)
	for _, agent := range agents {
		check(t, r.phone, as(tlsRequest("GET", "/", ""), agent), agent == chromeAndroid)
	}
	if tags["plain"] == tags["linked"] {
		t.Errorf("both pages have the ETag %q", tags["plain"])
	}

	// A browser that holds the page without the link gets the one with it, and
	// packed too.
	held := as(tlsRequest("GET", "/", ""), chromeAndroid)
	held.Header.Set("If-None-Match", tags["plain"])
	held.Header.Set("Accept-Encoding", "gzip")
	w := serve(r.phone, held)
	wantOK(t, w)
	zipped, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(zipped); err != nil || !bytes.Equal(got, linked) {
		t.Errorf("packed: %d bytes, %v", len(got), err)
	}
}
