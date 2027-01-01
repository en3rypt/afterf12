package httpd

// The own certificate mode, and the tests of the security rules of its two
// ports. Every certificate and key here is made by the running test, in memory.

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/auth"
	"deck/internal/brand"
	"deck/internal/cert"
	"deck/internal/claudecli"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/web"
)

const (
	ownName    = "macbook.local"
	ownHost    = lanIP + ":47803"
	setupHost  = lanIP + ":47804"
	ownTag     = "K7QF"
	certFile   = brand.ID + "-" + ownTag + ".crt"
	windowID   = "w_1a2b3c4d5e6f7a8b"
	setupURL   = "http://" + setupHost + "/"
	phoneAddr  = "192.168.0.20:50000"
	aPressBody = `{"rid":"r1","keyId":"k_app1","held":false}`
)

// fakeLeft is how long the fake's setup page stays open: not a whole number of
// seconds, which /about rounds down.
const fakeLeft = 14*time.Minute + 2*time.Second + 900*time.Millisecond

// fakeOwn stands in for the own certificate mode.
type fakeOwn struct {
	made cert.Made

	mu      sync.Mutex
	current string
	later   *string // what Current answers from its second call on
	view    model.OwnView
	refuse  error // what Do answers
	open    bool  // the setup page
	dos     []string
	seen    []string
	opened  []opening
	views   int
}

// opening is one call of Opened.
type opening struct{ id, system string }

// newOwn is the mode, off, with a certificate for the network around addr.
func newOwn(t *testing.T, addr string) *fakeOwn {
	t.Helper()
	made, err := cert.Make(ownName, netip.MustParseAddr(addr), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	made.Tag = ownTag // a fixed one, so that it can be looked for
	return &fakeOwn{made: made, view: model.OwnView{State: "off"}}
}

func (f *fakeOwn) Current() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	current := f.current
	if f.later != nil {
		f.current, f.later = *f.later, nil
	}
	return current
}

func (f *fakeOwn) set(current string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.current = current
}

func (f *fakeOwn) Covers(host string) bool { return f.made.Covers(host) }

func (f *fakeOwn) Known() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current != "" || f.view.Remove
}

func (f *fakeOwn) View() model.OwnView {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.views++
	return f.view
}

func (f *fakeOwn) Do(do string) (model.OwnView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dos = append(f.dos, do)
	return f.view, f.refuse
}

func (f *fakeOwn) Setup() (string, []byte, string, int, time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.open {
		return "", nil, "", 0, 0, false
	}
	return ownTag, f.made.Authority, windowID, 47803, fakeLeft, true
}

func (f *fakeOwn) Ends() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.current == "" {
		return time.Time{}
	}
	return f.made.Ends
}

func (f *fakeOwn) Seen(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, id)
}

func (f *fakeOwn) Opened(id, system string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, opening{id, system})
}

// takeOpened returns the calls of Opened since it was last asked.
func (f *fakeOwn) takeOpened() []opening {
	f.mu.Lock()
	defer f.mu.Unlock()
	opened := f.opened
	f.opened = nil
	return opened
}

func (f *fakeOwn) seenIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.seen)
}

func withOwn(o Own) setup { return func(d *Deps) { d.Own = o } }

// renamed is a computer whose name is not the one in the certificate.
type renamed struct{ platform.Platform }

func (renamed) Hostname() string { return "studio.local" }

// overTLS makes req one that has arrived over TLS 1.3.
func overTLS(req *http.Request) *http.Request {
	req.TLS = &tls.ConnectionState{Version: tls.VersionTLS13, HandshakeComplete: true}
	return req
}

func tlsRequest(method, target, body string) *http.Request {
	return overTLS(request(method, target, body, phoneAddr, ownHost))
}

func setupRequest(method, target string) *http.Request {
	return request(method, target, "", phoneAddr, setupHost)
}

func signedTLS(d device, method, target, body string) *http.Request {
	req := tlsRequest(method, target, body)
	req.Header.Set("X-Deck-Auth", signature(d.id, d.key, method, target, body, time.Now()))
	return req
}

func (r *rig) setupPage() *setupPage {
	s := NewSetup(r.deps).(*setupPage)
	s.hosts.addrs.read = r.phone.hosts.addrs.read
	return s
}

func wantRefused(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	wantError(t, w, http.StatusForbidden, "forbidden", "This address isn't allowed")
}

func (r *rig) notRun() {
	r.t.Helper()
	if calls := r.fake.Calls(); len(calls) != 0 {
		r.t.Errorf("calls = %v", calls)
	}
}

// Rule 4 on the port with the certificate: its own port, and the certificate's
// name or an address that is in the certificate and is this computer's.
func rule04Own(t *testing.T) {
	own := newOwn(t, lanIP)
	private := &fakePrivate{}
	r := newRig(t, withOwn(own), with(private))
	config, rev := r.store.Config()
	config.Settings.ExtraHosts = model.List[string]{"desk.example.net"}
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	// This computer also has an address that the certificate does not cover.
	r.phone.hosts.addrs.read = func() []netip.Addr {
		return []netip.Addr{netip.MustParseAddr(lanIP), netip.MustParseAddr("10.0.0.5")}
	}
	ask := func(req *http.Request, host string) *httptest.ResponseRecorder {
		req.Host = host
		return serve(r.phone, req)
	}

	// Before the switch and after it.
	for _, current := range []string{"", ownTag} {
		own.set(current)
		for _, host := range []string{ownHost, ownName + ":47803", "MacBook.local:47803"} {
			wantOK(t, ask(tlsRequest("GET", "/ping", ""), host))
		}
		for _, host := range []string{
			"localhost:47803", "127.0.0.1:47803", "desk.example.net:47803", "[::1]:47803",
			"192.168.0.99:47803", // in the certificate, not this computer's
			"10.0.0.5:47803",     // this computer's, not in the certificate
			"[::ffff:" + lanIP + "]:47803", "192.168.000.010:47803", "8.8.8.8:47803",
			"other.local:47803", ownName + ".:47803", ownName + ".evil.example:47803", "evil.example:47803", tailHost,
			lanIP + ":47800", lanIP + ":47804", lanIP + ":443", lanIP, ownName, "",
		} {
			for _, path := range []string{"/", "/ping?setup=" + windowID, "/api/events", "/admin/config"} {
				wantRefused(t, ask(tlsRequest("GET", path, ""), host))
			}
		}
	}

	// The plain port is silent while the mode is on, whatever the Host is.
	plain := []string{phoneHost, ownName + ":47800", "localhost:47800", "127.0.0.1:47800", "desk.example.net:47800", ownHost}
	for _, host := range plain {
		for _, path := range []string{"/", "/ping", "/s/phone/app.js", "/api/events", "/nope"} {
			wantRefused(t, ask(phoneRequest("GET", path, ""), host))
		}
	}
	// A connection from before the switch is of no use either (rule 26).
	d := r.addDevice("iPhone")
	wantRefused(t, serve(r.phone, signed(d, "POST", "/api/press", aPressBody)))
	wantRefused(t, serve(r.phone, request("GET", "/", "", "127.0.0.1:1", "127.0.0.1:47800")))
	r.notRun()

	// While both are on, the private connection wins and this port is silent.
	private.set(tailHost)
	wantOK(t, serve(r.phone, proxyRequest("GET", "/ping", "")))
	for _, path := range []string{"/", "/ping"} {
		wantError(t, serve(r.phone, tlsRequest("GET", path, "")),
			http.StatusForbidden, "forbidden", "Only this network can connect")
		wantRefused(t, serve(r.phone, overTLS(request("GET", path, "", "127.0.0.1:1", "127.0.0.1:47803"))))
	}
	private.set("")

	// With the mode off again, the plain port is as before.
	own.set("")
	wantOK(t, serve(r.phone, phoneRequest("GET", "/", "")))

	// Without a mode there is nothing to serve with a certificate.
	none := newRig(t)
	wantRefused(t, serve(none.phone, tlsRequest("GET", "/ping", "")))

	// With -lan=off the certificate is for the addresses around 127.0.0.1.
	local := newRig(t, withOwn(newOwn(t, "127.0.0.1")))
	wantOK(t, serve(local.phone, overTLS(request("GET", "/ping", "", "127.0.0.1:1", "127.0.0.1:47803"))))
	req := overTLS(request("GET", "/ping", "", "127.0.0.1:1", "127.0.0.1:47803"))
	req.Host = "localhost:47803"
	wantRefused(t, serve(local.phone, req))
}

// Rule 5 on the port with the certificate: the own origin is the HTTPS one.
func rule05Own(t *testing.T) {
	own := newOwn(t, lanIP)
	own.set(ownTag)
	own.open = true
	r := newRig(t, withOwn(own))
	d := r.addDevice("iPhone")
	ask := func(h http.Handler, req *http.Request, origin string) *httptest.ResponseRecorder {
		req.Header.Set("Origin", origin)
		return serve(h, req)
	}
	wantOK(t, ask(r.phone, tlsRequest("GET", "/", ""), "https://"+ownHost))
	wantOK(t, ask(r.phone, signedTLS(d, "POST", "/api/press", aPressBody), "https://"+ownHost))

	page := r.setupPage()
	wantOK(t, ask(page, setupRequest("GET", "/about"), "http://"+setupHost))
	for _, origin := range []string{
		"http://" + ownHost, "https://" + ownName + ":47803", "https://" + lanIP, "https://" + phoneHost,
		"https://evil.example", setupURL, "null", "",
	} {
		for _, path := range []string{"/", "/s/shared/tokens.css", "/api/events"} {
			wantError(t, ask(r.phone, tlsRequest("GET", path, ""), origin),
				http.StatusForbidden, "forbidden", "This page isn't allowed")
		}
		if w := ask(r.phone, tlsRequest("GET", "/ping", ""), origin); w.Code != http.StatusOK ||
			w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("/ping from %q: status %d, headers %v", origin, w.Code, w.Header())
		}
	}
	for _, origin := range []string{"https://" + setupHost, "http://" + ownHost, "http://evil.example", "null", ""} {
		for _, path := range []string{"/", "/about", "/" + certFile} {
			wantError(t, ask(page, setupRequest("GET", path), origin),
				http.StatusForbidden, "forbidden", "This page isn't allowed")
		}
	}
}

// Rule 6 on both new ports: both ends on a private network or this computer.
func rule06Own(t *testing.T) {
	own := newOwn(t, lanIP)
	own.set(ownTag)
	own.open = true
	r := newRig(t, withOwn(own))
	page := r.setupPage()
	for _, s := range []struct {
		h    http.Handler
		host string
		make func(*http.Request) *http.Request
		path string
	}{
		{r.phone, ownHost, overTLS, "/ping"},
		{page, setupHost, func(r *http.Request) *http.Request { return r }, "/about"},
	} {
		ask := func(from, to string) *httptest.ResponseRecorder {
			req := s.make(request("GET", s.path, "", from, to))
			req.Host = s.host
			return serve(s.h, req)
		}
		wantOK(t, ask(phoneAddr, s.host))
		for _, from := range []string{"8.8.8.8:1", "100.64.0.1:1", "169.254.0.5:1", "[2001:db8::1]:1", "nonsense"} {
			wantError(t, ask(from, s.host), http.StatusForbidden, "forbidden", "Only this network can connect")
		}
		_, port, err := net.SplitHostPort(s.host)
		if err != nil {
			t.Fatal(err)
		}
		wantError(t, ask(phoneAddr, "203.0.113.5:"+port), http.StatusForbidden, "forbidden", "Only this network can connect")
		noLocal := s.make(request("GET", s.path, "", phoneAddr, s.host))
		noLocal = noLocal.WithContext(t.Context())
		wantError(t, serve(s.h, noLocal), http.StatusForbidden, "forbidden", "Only this network can connect")
	}
}

// Rule 13 on both new ports: the only other origin is the .local name over
// HTTPS, or, on the setup port, the HTTPS origin of the same host.
func rule13Own(t *testing.T) {
	policy := func(connect string) string {
		return "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
			"media-src 'self'; manifest-src 'self'; connect-src " + connect + "; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	}
	check := func(h http.Handler, req *http.Request, connect string) {
		t.Helper()
		header := serve(h, req).Header()
		for name, want := range map[string]string{
			"Content-Security-Policy": policy(connect),
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
		} {
			if got := header.Get(name); got != want {
				t.Errorf("%s %s %s: %s = %q, want %q", req.Method, req.Host, req.URL.Path, name, got, want)
			}
		}
	}
	ping := func(h http.Handler, req *http.Request) string {
		t.Helper()
		return decode[model.PingResponse](t, serve(h, req)).Local
	}
	own := newOwn(t, lanIP)
	r := newRig(t, withOwn(own))
	const name = "'self' https://" + ownName + ":47803"
	for _, current := range []string{"", ownTag} {
		own.set(current)
		for _, path := range []string{"/", "/s/phone/app.js", "/nope", "/ping", "/api/events"} {
			check(r.phone, tlsRequest("GET", path, ""), name)
		}
		if got := ping(r.phone, tlsRequest("GET", "/ping", "")); got != ownName {
			t.Errorf("/ping over TLS: local = %q", got)
		}
	}
	// The plain port, silent now, names nothing.
	check(r.phone, phoneRequest("GET", "/", ""), "'self'")
	check(r.admin, adminRequest("GET", "/", ""), "'self'")

	// A name that the certificate does not have is not offered.
	for _, platforms := range []setup{
		func(d *Deps) { d.Platform = renamed{d.Platform} },
		func(d *Deps) { d.Platform = noName{d.Platform} },
	} {
		other := newOwn(t, lanIP)
		other.set(ownTag)
		o := newRig(t, withOwn(other), platforms)
		check(o.phone, tlsRequest("GET", "/", ""), "'self'")
		if got := ping(o.phone, tlsRequest("GET", "/ping", "")); got != "" {
			t.Errorf("/ping: local = %q", got)
		}
	}

	own.set("")
	own.open = true
	page := r.setupPage()
	for _, path := range []string{"/", "/about", "/" + certFile, "/nope", "/s/setup/setup.js"} {
		check(page, setupRequest("GET", path), "'self' https://"+ownHost)
	}
	named := setupRequest("GET", "/")
	named.Host = ownName + ":47804"
	check(page, named, name)
	// A Host that is not this computer's never gets into the policy.
	for _, host := range []string{"evil.example:47804", "a;b:47804", lanIP + ":80", ""} {
		req := setupRequest("GET", "/")
		req.Host = host
		check(page, req, "'self'")
	}
	own.open = false
	check(page, setupRequest("GET", "/"), "'self'")
}

// A pairing that is under way when the own certificate is switched, or changed,
// leaves no phone behind.
func rule22Own(t *testing.T) {
	for name, c := range map[string]struct {
		before, after string
		encrypted     bool
		paired        int
	}{
		"to the certificate": {"", ownTag, false, 0},
		"to Wi-Fi":           {ownTag, "", true, 0},
		"a new certificate":  {ownTag, "M2PX", true, 0},
		"nothing changed":    {ownTag, ownTag, true, 1},
	} {
		own := newOwn(t, lanIP)
		own.set(c.before)
		r := newRig(t, withOwn(own))
		id, secret := r.offer()
		req := phoneRequest("POST", "/api/pair", pairBody(id, "Pixel"))
		if c.encrypted {
			req = tlsRequest("POST", "/api/pair", pairBody(id, "Pixel"))
		}
		req.Header.Set("X-Deck-Auth", signature(id, secret, "POST", "/api/pair", pairBody(id, "Pixel"), time.Now()))
		// The request is checked with the old state; the switch follows.
		after := c.after
		own.later = &after
		w := serve(r.phone, req)
		if c.paired == 1 {
			wantOK(t, w)
		} else {
			wantError(t, w, http.StatusGone, "gone", "This code has expired")
		}
		if n := len(r.store.Devices()); n != c.paired {
			t.Errorf("%s: %d devices", name, n)
		}
	}
}

// secured serves h with NewServer and the certificate, as the program does, on a
// loopback port chosen now. states gets a value for each connection that ends.
type secured struct {
	url    string // https://127.0.0.1:port
	server *http.Server
	closed chan struct{}
}

func serveTLS(t *testing.T, made cert.Made, h http.Handler) *secured {
	t.Helper()
	certificate, err := made.TLS()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &secured{url: "https://" + listener.Addr().String(), server: NewServer(h), closed: make(chan struct{}, 64)}
	s.server.TLSConfig.Certificates = []tls.Certificate{certificate}
	s.server.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			s.closed <- struct{}{}
		}
	}
	served := make(chan error, 1)
	go func() { served <- s.server.ServeTLS(listener, "", "") }()
	t.Cleanup(func() {
		_ = s.server.Close()
		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("served: %v", err)
		}
	})
	return s
}

// client trusts the authority of made, and nothing else.
func client(t *testing.T, made cert.Made, edit func(*tls.Config)) *http.Client {
	t.Helper()
	authority, err := x509.ParseCertificate(made.Authority)
	if err != nil {
		t.Fatal(err)
	}
	config := &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}
	config.RootCAs.AddCert(authority)
	if edit != nil {
		edit(config)
	}
	transport := &http.Transport{TLSClientConfig: config, ForceAttemptHTTP2: true}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{
		Transport:     transport,
		Timeout:       time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// send makes one request and returns the response with its body read.
func send(t *testing.T, c *http.Client, method, url, body string, header ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp, readAll(t, resp.Body)
}

// plainTo sends a plain HTTP request to a port and returns all that comes back.
func plainTo(t *testing.T, address, path string) string {
	t.Helper()
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: "+address+"\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	return readAll(t, conn)
}

// Rule 25: the port with the certificate answers TLS 1.3 only, and HTTP/1 only.
// Before the switch it answers only GET /ping.
func TestRule25(t *testing.T) {
	own := newOwn(t, "127.0.0.1")
	r := newRig(t, withOwn(own))
	s := serveTLS(t, own.made, r.phone)
	address := strings.TrimPrefix(s.url, "https://")

	for name, version := range map[string]uint16{"TLS 1.2": tls.VersionTLS12, "TLS 1.1": tls.VersionTLS11} {
		old := client(t, own.made, func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS10, version })
		if resp, err := old.Get(s.url + "/ping"); err == nil {
			resp.Body.Close()
			t.Errorf("%s was answered: %d", name, resp.StatusCode)
		}
	}
	c := client(t, own.made, nil)
	resp, _ := send(t, c, "GET", s.url+"/ping", "")
	if resp.StatusCode != 200 || resp.TLS.Version != tls.VersionTLS13 {
		t.Fatalf("status %d, TLS %x", resp.StatusCode, resp.TLS.Version)
	}
	// The client offers HTTP/2.
	if resp.ProtoMajor != 1 || resp.TLS.NegotiatedProtocol == "h2" {
		t.Errorf("%s, %q", resp.Proto, resp.TLS.NegotiatedProtocol)
	}
	// The handler holds to it too, if a server were set up otherwise.
	older := tlsRequest("GET", "/ping", "")
	older.TLS.Version = tls.VersionTLS12
	wantRefused(t, serve(newRig(t, withOwn(newOwn(t, lanIP))).phone, older))

	// Before the switch.
	routes := []struct{ method, path, body string }{
		{"GET", "/", ""}, {"GET", "/s/phone/app.js", ""}, {"GET", "/s/shared/tokens.css", ""},
		{"GET", "/icon/0123456789abcdef.png", ""}, {"GET", "/nope", ""}, {"GET", "/ping/", ""},
		{"HEAD", "/ping", ""}, {"POST", "/ping?setup=" + windowID, ""}, {"OPTIONS", "/ping", ""},
		{"GET", "/about", ""}, {"GET", "/" + certFile, ""},
		{"GET", "/admin/config", ""}, {"POST", "/admin/login", `{"code":"x"}`}, {"POST", "/hook/v1/Stop", "{}"},
	}
	routes = append(routes, phoneAPI...)
	d := r.addDevice("iPhone")
	for _, route := range routes {
		header := signature(d.id, d.key, route.method, route.path, route.body, time.Now())
		resp, _ := send(t, c, route.method, s.url+route.path, route.body, "X-Deck-Auth", header)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("before the switch, %s %s: status %d", route.method, route.path, resp.StatusCode)
		}
	}
	r.notRun()
	if seen := own.seenIDs(); len(seen) != 0 {
		t.Errorf("seen = %q", seen)
	}
	// Only the setup named in a ping is seen.
	send(t, c, "GET", s.url+"/ping?setup=", "")
	if resp, _ := send(t, c, "GET", s.url+"/ping?setup="+windowID, "", "Origin", "http://127.0.0.1:47804"); resp.StatusCode != 200 {
		t.Errorf("status %d", resp.StatusCode)
	}
	if seen := own.seenIDs(); !slices.Equal(seen, []string{windowID}) {
		t.Errorf("seen = %q", seen)
	}

	// After the switch it is the phone's server, still without the editor.
	own.set(ownTag)
	if resp, body := send(t, c, "GET", s.url+"/", ""); resp.StatusCode != 200 || !strings.Contains(body, "phone "+brand.Name) {
		t.Errorf("page: %d %q", resp.StatusCode, body)
	}
	press := signature(d.id, d.key, "POST", "/api/press", aPressBody, time.Now())
	if resp, body := send(t, c, "POST", s.url+"/api/press", aPressBody, "X-Deck-Auth", press); resp.StatusCode != 200 {
		t.Errorf("press: %d %s", resp.StatusCode, body)
	}
	token := r.token()
	for _, route := range adminAndHooks() {
		resp, _ := send(t, c, route.method, s.url+route.path, "{}",
			"Authorization", "Bearer "+token, "X-Deck-Hook", r.store.HookToken())
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s: status %d", route.method, route.path, resp.StatusCode)
		}
	}
	// A plain request gets no page and no way on.
	if answer := plainTo(t, address, "/"); !strings.HasPrefix(answer, "HTTP/1.0 400 ") ||
		strings.Contains(answer, "Location:") || strings.Contains(answer, brand.Name) {
		t.Errorf("plain: %q", answer)
	}
}

// adminAndHooks is every route that only the admin port may serve.
func adminAndHooks() []struct{ method, path string } {
	routes := slices.Clone(adminAPI)
	for _, event := range claudecli.Events() {
		routes = append(routes, struct{ method, path string }{"POST", "/hook/v1/" + event})
	}
	for _, path := range []string{"/admin/", "/s/admin/admin.js"} {
		routes = append(routes, struct{ method, path string }{"GET", path})
	}
	return append(routes, struct{ method, path string }{"POST", "/admin/login"},
		struct{ method, path string }{"POST", "/admin/open"})
}

// Rule 27: the setup port answers only during a setup, and serves only the page,
// its files, /about and the certificate.
func TestRule27(t *testing.T) {
	own := newOwn(t, lanIP)
	own.open = true
	r := newRig(t, withOwn(own), func(d *Deps) { d.Static = web.FS })
	page := r.setupPage()
	ask := func(method, path string) *httptest.ResponseRecorder {
		req := setupRequest(method, path)
		req.Header.Set("Authorization", "Bearer "+r.token())
		req.Header.Set("X-Deck-Hook", r.store.HookToken())
		req.Header.Set("X-Deck-Control", r.store.ControlToken())
		return serve(page, req)
	}

	served := map[string]string{
		"/":                    "text/html; charset=utf-8",
		"/about":               "application/json",
		"/" + certFile:         "application/x-x509-ca-cert",
		"/s/setup/setup.js":    "text/javascript; charset=utf-8",
		"/s/setup/setup.css":   "text/css; charset=utf-8",
		"/s/shared/tokens.css": "text/css; charset=utf-8",
	}
	// Every file of the two folders, and no other, is a path of the page.
	want := []string{"/"}
	want = append(want, "/s/extra/frame.css", "/s/extra/frame.js")
	for _, dir := range []string{"setup", "shared"} {
		entries, err := fs.ReadDir(web.FS, dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if _, known := contentType(e.Name()); known && e.Name() != indexFile {
				want = append(want, "/s/"+dir+"/"+e.Name())
			}
		}
	}
	var got []string
	for path := range page.files {
		got = append(got, path)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}

	for path, kind := range served {
		for _, method := range []string{"GET", "HEAD"} {
			w := ask(method, path)
			if w.Code != 200 || w.Header().Get("Content-Type") != kind {
				t.Errorf("%s %s: %d %q", method, path, w.Code, w.Header().Get("Content-Type"))
			}
		}
	}
	index := ask("GET", "/").Body.String()
	if strings.Contains(index, namePlaceholder) || strings.Count(index, brand.Name) < 3 {
		t.Error("the name is not filled in")
	}
	got1 := ask("GET", "/"+certFile)
	if got1.Body.String() != string(own.made.Authority) || got1.Header().Values("Content-Disposition") != nil {
		t.Errorf("certificate: %d bytes, %v", got1.Body.Len(), got1.Header())
	}
	// Four fields: the certificate's tag and file, where to check it, and the
	// whole seconds the page has left.
	info := model.SetupInfo{Tag: ownTag, File: certFile, Check: "https://" + ownHost + "/ping?setup=" + windowID, Left: 842}
	if got := decode[model.SetupInfo](t, ask("GET", "/about")); got != info {
		t.Errorf("about = %+v", got)
	}
	named := setupRequest("GET", "/about")
	named.Host = ownName + ":47804"
	info.Check = "https://" + ownName + ":47803/ping?setup=" + windowID
	if got := decode[model.SetupInfo](t, serve(page, named)); got != info {
		t.Errorf("about under the name = %+v", got)
	}

	notFound := func(method, path string) {
		t.Helper()
		if w := ask(method, path); w.Code != http.StatusNotFound {
			t.Errorf("%s %s: status %d", method, path, w.Code)
		} else {
			wantError(t, w, http.StatusNotFound, "notfound", "Not found")
		}
	}
	for _, route := range adminAndHooks() {
		notFound(route.method, route.path)
	}
	for _, route := range phoneAPI {
		notFound(route.method, route.path)
	}
	for _, path := range []string{
		"/ping", "/ping?setup=" + windowID, "/index.html", "/admin", "/s/phone/app.js", "/s/admin/admin.js", "/s/setup/",
		"/s/setup/index.html", "/s/setup/../phone/index.html", "/setup/setup.js", "//", "/about/", "/About",
		"/" + brand.ID + "-M2PX.crt", "/" + brand.ID + "-" + ownTag + ".key", "/" + certFile + "/",
		"/certificate.json", "/icon/0123456789abcdef.png", "/favicon.ico",
	} {
		notFound("GET", path)
		notFound("HEAD", path)
	}
	for path := range served {
		for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT"} {
			req := setupRequest("GET", path)
			req.Method = method
			wantError(t, serve(page, req), http.StatusNotFound, "notfound", "Not found")
		}
	}
	for _, host := range []string{"evil.example:47804", lanIP + ":47800", "192.168.0.99:47804", ""} {
		for path := range served {
			req := setupRequest("GET", path)
			req.Host = host
			wantRefused(t, serve(page, req))
		}
	}
	funnel := setupRequest("GET", "/")
	funnel.Header.Set(funnelHeader, "?1")
	wantRefused(t, serve(page, funnel))

	// No other port serves the certificate or says what is being set up.
	own.set(ownTag)
	for _, path := range []string{"/about", "/" + certFile, "/s/setup/setup.js"} {
		for name, w := range map[string]*httptest.ResponseRecorder{
			"certificate port": serve(r.phone, tlsRequest("GET", path, "")),
			"editor's port":    serve(r.admin, adminRequest("GET", path, "")),
		} {
			if w.Code != http.StatusNotFound {
				t.Errorf("%s, %s: status %d", name, path, w.Code)
			}
		}
	}

	// The end of the setup is seen with each request.
	own.open = false
	for path := range served {
		notFound("GET", path)
		notFound("HEAD", path)
	}
	own.open = true
	wantOK(t, ask("GET", "/about"))
	none := newRig(t).setupPage()
	for path := range served {
		wantError(t, serve(none, setupRequest("GET", path)), http.StatusNotFound, "notfound", "Not found")
	}
	if len(own.dos) != 0 || len(own.seenIDs()) != 0 {
		t.Errorf("the setup port changed something: %v, %v", own.dos, own.seenIDs())
	}

	// Nothing is answered around the handler.
	local := newOwn(t, "127.0.0.1")
	local.open = true
	s := server(t, newRig(t, withOwn(local)).setupPage())
	conn, err := net.Dial("tcp", s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "OPTIONS * HTTP/1.1\r\nHost: "+s.Listener.Addr().String()+"\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if answer := readAll(t, conn); !strings.HasPrefix(answer, "HTTP/1.1 404 ") {
		t.Errorf("OPTIONS *: %q", answer)
	}
}

// Rule 31: no answer has Strict-Transport-Security, and no port redirects.
func TestRule31(t *testing.T) {
	own := newOwn(t, "127.0.0.1")
	own.open = true
	private := &fakePrivate{}
	r := newRig(t, withOwn(own), with(private))
	page := r.setupPage()
	paths := []string{
		"/", "//", "/index.html", "/s", "/s/", "/s/shared", "/s/setup", "/s/setup/", "/s/phone", "/s/phone/index.html",
		"/s/phone/../admin", "/s/phone/awake.mp4", "/ping", "/ping/", "/about", "/" + certFile, "/admin", "/admin/",
		"/api", "/api/", "/hook", "/icon", "/nope",
	}
	check := func(name, path string, status int, header http.Header) {
		t.Helper()
		if status >= 300 && status < 400 || header.Get("Location") != "" {
			t.Errorf("%s %s: status %d, to %q", name, path, status, header.Get("Location"))
		}
		if got := header.Values("Strict-Transport-Security"); got != nil {
			t.Errorf("%s %s: %v", name, path, got)
		}
	}
	for _, current := range []string{"", ownTag} {
		own.set(current)
		for _, path := range paths {
			for _, method := range []string{"GET", "HEAD", "POST"} {
				for name, c := range map[string]struct {
					h   http.Handler
					req *http.Request
				}{
					"plain": {r.phone, phoneRequest(method, path, "")},
					"TLS":   {r.phone, tlsRequest(method, path, "")},
					"setup": {page, setupRequest(method, path)},
					"admin": {r.admin, adminRequest(method, path, "")},
				} {
					w := serve(c.h, c.req)
					check(name, path, w.Code, w.Header())
				}
			}
		}
	}
	private.set(tailHost)
	for _, path := range paths {
		w := serve(r.phone, proxyRequest("GET", path, ""))
		check("private", path, w.Code, w.Header())
	}
	private.set("")

	// And over real connections, where the server itself could answer.
	encrypted := serveTLS(t, own.made, r.phone)
	c := client(t, own.made, nil)
	plain := server(t, page)
	for _, path := range paths {
		resp, _ := send(t, c, "GET", encrypted.url+path, "")
		check("real TLS", path, resp.StatusCode, resp.Header)
		resp, _ = send(t, c, "GET", plain.URL+path, "")
		check("real setup", path, resp.StatusCode, resp.Header)
		answer := plainTo(t, strings.TrimPrefix(encrypted.url, "https://"), path)
		head, _, _ := strings.Cut(answer, "\r\n\r\n")
		if !strings.HasPrefix(answer, "HTTP/1.0 400 ") || head != "HTTP/1.0 400 Bad Request" {
			t.Errorf("plain to TLS, %s: %q", path, answer)
		}
	}
}

// captureLog sends what a library writes on its own to the log of the test too.
func captureLog(t *testing.T, to io.Writer) {
	t.Helper()
	oldLogger, oldOutput, oldFlags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(slog.NewTextHandler(to, nil)))
	t.Cleanup(func() {
		slog.SetDefault(oldLogger)
		log.SetOutput(oldOutput)
		log.SetFlags(oldFlags)
	})
}

// Rule 32: the server key is in no answer. The log holds no key, fingerprint,
// tag, name or address of this mode.
func TestRule32(t *testing.T) {
	own := newOwn(t, "127.0.0.1")
	own.open = true
	own.view = model.OwnView{
		State: "setup", Host: ownName, Network: "127.0.0", Tag: ownTag,
		Fingerprint: cert.Fingerprint(own.made.Authority), Ends: model.Ms(own.made.Ends),
		Setup: &model.OwnSetup{URL: "http://127.0.0.1:47804/", EndsAt: 1},
	}
	var phoneURLError error
	r := newRig(t, withOwn(own), func(d *Deps) {
		d.PhoneURL = func() (string, error) { return "https://127.0.0.1:47803", phoneURLError }
	})
	captureLog(t, r.log)

	// The server's own log works, until the server has a certificate.
	quiet := NewServer(r.phone)
	quiet.ErrorLog.Print("a plain server says this")
	quiet.TLSConfig.Certificates = []tls.Certificate{{}}
	quiet.ErrorLog.Print("unheard-with-certificate")
	NewServer(r.setupPage()).ErrorLog.Print("unheard-from-setup")
	if written := r.log.String(); !strings.Contains(written, "a plain server says this") ||
		strings.Contains(written, "unheard") {
		t.Fatalf("error log: %s", written)
	}

	var answers strings.Builder
	keep := func(w *httptest.ResponseRecorder) *httptest.ResponseRecorder {
		answers.WriteString(w.Body.String())
		if err := w.Header().Write(&answers); err != nil {
			t.Fatal(err)
		}
		return w
	}
	page := r.setupPage()
	for _, path := range []string{"/", "/about", "/" + certFile, "/nope", "/certificate.json"} {
		keep(serve(page, request("GET", path, "", "127.0.0.1:1", "127.0.0.1:47804")))
	}
	keep(r.editor("GET", "/admin/own", ""))
	for _, do := range []string{"prepare", "open", "done", "switch", "cancel", "off", "dismiss"} {
		keep(r.editor("POST", "/admin/own", `{"do":"`+do+`"}`))
	}
	own.refuse = errors.New("can't do that at " + ownName + " " + ownTag)
	keep(r.editor("POST", "/admin/own", `{"do":"switch"}`))
	own.view.Setup.URL += "other"
	r.fake.Fail("QRMatrix", errors.New("cannot draw "+own.view.Setup.URL))
	keep(r.editor("GET", "/admin/own", ""))
	wantError(t, keep(r.editor("POST", "/admin/pair", "")), 500, "failed", "The code couldn't be drawn")
	r.fake.Fail("QRMatrix", nil)

	// With the mode on: a port that cannot be opened, then a pairing.
	own.set(ownTag)
	own.view.State = "on"
	phoneURLError = errors.New("listen tcp 127.0.0.1:47803: address already in use")
	wantError(t, keep(r.editor("POST", "/admin/pair", "")), 500, "failed", "Can't listen on the network")
	phoneURLError = nil
	for _, state := range []string{"moved", "ended", "broken"} {
		own.view.State = state
		keep(r.editor("POST", "/admin/pair", ""))
	}
	id, secret := r.offer()
	req := overTLS(request("POST", "/api/pair", pairBody(id, "Pixel"), "127.0.0.1:1", "127.0.0.1:47803"))
	req.Header.Set("X-Deck-Auth", signature(id, secret, "POST", "/api/pair", pairBody(id, "Pixel"), time.Now()))
	wantOK(t, keep(serve(r.phone, req)))

	// Refused handshakes, which a server would otherwise log with the address.
	s := serveTLS(t, own.made, r.phone)
	refused := func(name string, edit func(*tls.Config)) {
		t.Helper()
		c := client(t, own.made, edit)
		if resp, err := c.Get(s.url + "/ping?setup=" + windowID); err == nil {
			resp.Body.Close()
			t.Fatalf("%s: answered", name)
		}
		<-s.closed // the server has said all it will say about it
	}
	refused("unknown authority", func(c *tls.Config) { c.RootCAs = x509.NewCertPool() })
	refused("TLS 1.2", func(c *tls.Config) { c.MaxVersion = tls.VersionTLS12 })
	refused("another name", func(c *tls.Config) { c.ServerName = "other.local" })
	plainTo(t, strings.TrimPrefix(s.url, "https://"), "/")
	<-s.closed
	resp, body := send(t, client(t, own.made, nil), "GET", s.url+"/ping?setup="+windowID, "")
	answers.WriteString(body)
	if err := resp.Header.Write(&answers); err != nil {
		t.Fatal(err)
	}

	written := r.log.String()
	// The log is in use, so finding nothing in it means something.
	for _, want := range []string{"phone paired", "setup code not drawn", "phone port not opened"} {
		if !strings.Contains(written, want) {
			t.Errorf("the log lacks %q:\n%s", want, written)
		}
	}
	forms := func(data []byte) []string {
		return []string{
			string(data), hex.EncodeToString(data), strings.ToUpper(hex.EncodeToString(data)),
			base64.StdEncoding.EncodeToString(data), base64.RawURLEncoding.EncodeToString(data),
		}
	}
	absent := []string{
		ownTag, ownName, "macbook", "127.0.0.", ":47803", ":47804", windowID,
		cert.Fingerprint(own.made.Authority), cert.Fingerprint(own.made.Server), "PRIVATE KEY",
	}
	absent = append(absent, forms(own.made.Key)...)
	absent = append(absent, forms(own.made.Authority)...)
	for i, secret := range absent {
		if strings.Contains(written, secret) {
			t.Errorf("the log holds item %d:\n%s", i, written)
		}
	}
	parsed, err := x509.ParsePKCS8PrivateKey(own.made.Key)
	if err != nil {
		t.Fatal(err)
	}
	der, err := parsed.(interface{ Bytes() ([]byte, error) }).Bytes() // the private number alone
	if err != nil {
		t.Fatal(err)
	}
	for i, secret := range append(forms(own.made.Key), append(forms(der), "PRIVATE KEY")...) {
		if strings.Contains(answers.String(), secret) {
			t.Errorf("an answer holds the server key, form %d", i)
		}
	}
}

// drawn counts the codes drawn.
type drawn struct {
	platform.Platform
	codes *[]string
}

func (d drawn) QRMatrix(text string) ([][]bool, error) {
	*d.codes = append(*d.codes, text)
	return d.Platform.QRMatrix(text)
}

func TestOwnRoutes(t *testing.T) {
	own := newOwn(t, lanIP)
	var codes []string
	r := newRig(t, withOwn(own), func(d *Deps) { d.Platform = drawn{d.Platform, &codes} })
	get := func() model.OwnView {
		t.Helper()
		w := r.editor("GET", "/admin/own", "")
		wantOK(t, w)
		return decode[model.OwnView](t, w)
	}

	if got := get(); got != own.view || len(codes) != 0 {
		t.Errorf("off: %+v, %v", got, codes)
	}
	window := &model.OwnSetup{URL: setupURL, EndsAt: 7, Seen: true}
	own.view = model.OwnView{State: "setup", Tag: ownTag, Setup: window, Message: ""}
	first := get()
	if first.Setup == nil || !strings.HasPrefix(first.Setup.QR, "<svg ") || first.Setup.URL != setupURL ||
		first.Setup.EndsAt != 7 || !first.Setup.Seen {
		t.Fatalf("setup = %+v", first.Setup)
	}
	if again := get(); again.Setup.QR != first.Setup.QR || len(codes) != 1 {
		t.Errorf("drawn %d times", len(codes))
	}
	if window.QR != "" {
		t.Error("the program's view was changed")
	}

	for _, do := range []string{"prepare", "open", "done", "switch", "cancel", "off", "dismiss"} {
		w := r.editor("POST", "/admin/own", `{"do":"`+do+`"}`)
		wantOK(t, w)
		if got := decode[model.OwnView](t, w); got.State != "setup" || got.Setup.QR != first.Setup.QR {
			t.Errorf("%s: %+v", do, got)
		}
	}
	if want := []string{"prepare", "open", "done", "switch", "cancel", "off", "dismiss"}; !slices.Equal(own.dos, want) {
		t.Errorf("did %v", own.dos)
	}
	for _, body := range []string{
		"", `{"do":1}`, `{"do":"off","force":true}`, `{"do":"off"}x`,
		// An action that there is none of never reaches the program.
		"{}", `{"do":""}`, `{"do":"Off"}`, `{"do":" off"}`, `{"do":"delete"}`, `{"do":"prepare,off"}`,
	} {
		wantError(t, r.editor("POST", "/admin/own", body), http.StatusBadRequest, "invalid", "The request isn't valid")
	}
	if len(own.dos) != 7 {
		t.Errorf("did %v", own.dos)
	}
	own.refuse = errors.New("not now")
	wantError(t, r.editor("POST", "/admin/own", `{"do":"switch"}`), http.StatusConflict, "conflict", "Changed in another window")

	own.refuse = nil
	own.view.Setup = &model.OwnSetup{URL: setupURL + "next"}
	if next := get(); next.Setup.QR == first.Setup.QR || len(codes) != 2 {
		t.Errorf("another address: drawn %d times", len(codes))
	}
	r.fake.Fail("QRMatrix", errors.New("no"))
	own.view.Setup = &model.OwnSetup{URL: setupURL}
	if got := get(); got.Setup.QR != "" || got.Message != "The code couldn't be drawn" {
		t.Errorf("not drawn: %+v", got)
	}

	known := func(h *rig) bool {
		return decode[model.SystemInfo](t, h.editor("GET", "/admin/system", "")).Own
	}
	own.view.Remove = false
	if known(r) {
		t.Error("own while off")
	}
	own.view.Remove = true
	if !known(r) {
		t.Error("not own with a certificate to remove")
	}

	none := newRig(t)
	for method, body := range map[string]string{"GET": "", "POST": `{"do":"off"}`} {
		wantError(t, none.editor(method, "/admin/own", body), http.StatusNotFound, "notfound", "Not found")
	}
	if known(none) {
		t.Error("own without a mode")
	}
}

func TestShowCodeOwn(t *testing.T) {
	own := newOwn(t, lanIP)
	private := &fakePrivate{}
	var asked int
	r := newRig(t, withOwn(own), with(private), func(d *Deps) {
		d.PhoneURL = func() (string, error) { asked++; return "https://" + ownHost, nil }
	})
	offer := func() model.PairOffer {
		t.Helper()
		w := r.editor("POST", "/admin/pair", "")
		wantOK(t, w)
		return decode[model.PairOffer](t, w)
	}
	// While off or being set up, the code is for Wi-Fi and nothing is looked at.
	offer()
	if own.views != 0 {
		t.Errorf("looked %d times", own.views)
	}

	own.set(ownTag)
	for state, message := range map[string]string{
		"moved":  "The certificate was made for another network",
		"ended":  "The certificate has ended",
		"broken": "The certificate can't be used",
	} {
		own.view.State = state
		wantError(t, r.editor("POST", "/admin/pair", ""), http.StatusUnprocessableEntity, "invalid", message)
	}
	if asked != 1 {
		t.Errorf("the port was asked for %d times", asked)
	}
	own.view.State = "on"
	if url := offer().URL; !strings.HasPrefix(url, "https://"+ownHost+"/#p=") {
		t.Errorf("address %q", url)
	}

	// While the private connection is on, it wins over a certificate file.
	own.view.State = "broken"
	private.set(tailHost)
	private.view = model.PrivateView{On: true, State: "on"}
	offer()
}

// The error log of a server with a certificate is silent, but for a crash in a
// handler: that is told with its stack, without the phone's address and without
// what the handler panicked with.
func TestCrashLogged(t *testing.T) {
	own := newOwn(t, "127.0.0.1")
	written := &syncBuffer{}
	captureLog(t, written)
	// Joined here, so that the stack cannot hold it as a line of source.
	marker := strings.Join([]string{"marker", "in-the-panic"}, "-")
	s := serveTLS(t, own.made, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(marker) }))

	refusing := client(t, own.made, func(c *tls.Config) { c.RootCAs = x509.NewCertPool() })
	if resp, err := refusing.Get(s.url + "/ping"); err == nil {
		resp.Body.Close()
		t.Fatal("answered an unknown authority")
	}
	<-s.closed // the server has said all it will say about it
	if got := written.String(); got != "" {
		t.Errorf("a refused handshake wrote: %s", got)
	}

	if resp, err := client(t, own.made, nil).Get(s.url + "/ping"); err == nil {
		resp.Body.Close()
		t.Fatalf("a crash was answered: %d", resp.StatusCode)
	}
	<-s.closed
	got := written.String()
	for _, want := range []string{"request handler crashed", "goroutine "} {
		if !strings.Contains(got, want) {
			t.Errorf("the log lacks %q: %s", want, got)
		}
	}
	for _, secret := range []string{marker, "127.0.0.1"} {
		if strings.Contains(got, secret) {
			t.Errorf("the log holds %q: %s", secret, got)
		}
	}
}

// A server from NewServer keeps plain HTTP as it was: no certificate, no TLS.
func TestPlainServerStaysPlain(t *testing.T) {
	r := newRig(t)
	s := server(t, r.phone)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+"/ping", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.TLS != nil || resp.ProtoMajor != 1 {
		t.Errorf("%d %s", resp.StatusCode, resp.Proto)
	}
}

// secretForms is a secret as an answer could hold it.
func secretForms(secret []byte) []string {
	return []string{
		string(secret), hex.EncodeToString(secret), strings.ToUpper(hex.EncodeToString(secret)),
		base64.RawStdEncoding.EncodeToString(secret), base64.RawURLEncoding.EncodeToString(secret),
	}
}

// Rule 33: a phone is paired only with the secret of a code shown on this
// computer's screen. No phone or setup route gives out a pairing secret or
// device key, or pairs a phone that has none.
func TestRule33(t *testing.T) {
	for name, current := range map[string]string{"before the switch": "", "after the switch": ownTag} {
		t.Run(name, func(t *testing.T) {
			// The clock stands still, so the code cannot run out under way.
			synctest.Test(t, func(t *testing.T) { rule33(t, current) })
		})
	}
}

func rule33(t *testing.T, current string) {
	own := newOwn(t, lanIP)
	own.set(current)
	own.open = true
	r := newRig(t, withOwn(own), func(d *Deps) { d.Static = web.FS })
	page := r.setupPage()
	id, secret := r.offer() // the code on the screen
	another := bytes.Clone(secret)
	another[0] ^= 1

	// Every route: the files of both servers, the phone API, what only the
	// editor's port serves, and the rest.
	paths := []string{
		"/", "/nope", "/ping", "/ping?setup=" + windowID, "/about", "/about?system=android", "/" + certFile,
		"/icon/0123456789abcdef.png",
	}
	for _, files := range []static{r.phone.files, page.files} {
		for path := range files {
			paths = append(paths, path)
		}
	}
	bodies := map[string]string{}
	for _, route := range phoneAPI {
		paths, bodies[route.path] = append(paths, route.path), route.body
	}
	for _, route := range adminAndHooks() {
		paths = append(paths, route.path)
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	bodies["/api/pair"] = pairBody(id, "Intruder") // it names the live code

	now := time.Now
	signers := map[string]func(method, path, body string) string{
		"unsigned":        func(_, _, _ string) string { return "" },
		"not a signature": func(_, _, _ string) string { return "v1 " + id },
		"the code, another secret": func(m, p, b string) string {
			return signature(id, another, m, p, b, now())
		},
		"another code, the secret": func(m, p, b string) string {
			return signature("p_nothing", secret, m, p, b, now())
		},
		"no device's key": func(m, p, b string) string {
			return signature("d_nothing", another, m, p, b, now())
		},
		"the secret, another method": func(m, p, b string) string {
			return signature(id, secret, "X"+m, p, b, now())
		},
		"the secret, another path": func(m, p, b string) string {
			return signature(id, secret, m, p+"x", b, now())
		},
		"the secret, another body": func(m, p, b string) string {
			return signature(id, secret, m, p, b+" ", now())
		},
		"the secret, an old time": func(m, p, b string) string {
			return signature(id, secret, m, p, b, now().Add(-time.Hour))
		},
	}

	ports := []struct {
		name      string
		h         http.Handler
		host      string
		encrypted bool
	}{
		{"plain", r.phone, phoneHost, false},
		{"certificate", r.phone, ownHost, true},
		{"setup", page, setupHost, false},
	}
	// The phone port that pairs now.
	open := ports[0]
	if current != "" {
		open = ports[1]
	}

	// No GET gives out the code that is typed either.
	spelledCode := auth.Spell(secret)
	absent := append(secretForms(secret), spelledCode, strings.ReplaceAll(spelledCode, "-", ""))
	for _, path := range []string{"/admin/pair?id=" + id, "/admin/devices", "/admin/arrivals", "/admin/own"} {
		w := r.editor("GET", path, "")
		wantOK(t, w)
		for _, form := range absent {
			if strings.Contains(w.Body.String(), form) || strings.Contains(w.Body.String(), `"code"`) {
				t.Fatalf("GET %s gives out the code", path)
			}
		}
	}
	asked := 0
	for _, port := range ports {
		for _, path := range paths {
			for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
				for signer, sign := range signers {
					// Each from its own address, so that none is turned away
					// for the failures before it.
					asked++
					from := netip.AddrFrom4([4]byte{10, byte(asked >> 16), byte(asked >> 8), byte(asked)})
					req := request(method, path, bodies[path], netip.AddrPortFrom(from, 50000).String(), port.host)
					if port.encrypted {
						req = overTLS(req)
					}
					if header := sign(method, path, bodies[path]); header != "" {
						req.Header.Set("X-Deck-Auth", header)
					}
					w := serve(port.h, req)
					name := port.name + " port, " + method + " " + path + ", " + signer
					if w.Code == http.StatusTooManyRequests {
						t.Fatalf("%s: turned away before the route", name)
					}
					// The pairing itself must have looked at the signature.
					if port.name == open.name && method == "POST" && path == "/api/pair" &&
						w.Code != http.StatusUnauthorized {
						t.Fatalf("%s: status %d", name, w.Code)
					}
					answer := w.Body.String() + fmt.Sprint(w.Header())
					for i, form := range absent {
						if strings.Contains(answer, form) {
							t.Fatalf("%s: the answer holds the secret, form %d", name, i)
						}
					}
				}
			}
		}
	}
	if n := len(r.store.Devices()); n != 0 {
		t.Fatalf("%d devices stored", n)
	}
	r.notRun()

	// The code was live all along: with its secret a phone is paired now, and
	// the answer gives out neither it nor the phone's key.
	body := pairBody(id, "Pixel")
	req := request("POST", "/api/pair", body, phoneAddr, open.host)
	if open.encrypted {
		req = overTLS(req)
	}
	req.Header.Set("X-Deck-Auth", signature(id, secret, "POST", "/api/pair", body, now()))
	w := serve(r.phone, req)
	wantOK(t, w)
	devices := r.store.Devices()
	if len(devices) != 1 {
		t.Fatalf("%d devices stored", len(devices))
	}
	key, ok := r.store.DeviceKey(devices[0].ID)
	if !ok {
		t.Fatal("the phone has no key")
	}
	answer := w.Body.String() + fmt.Sprint(w.Header())
	for i, form := range append(absent, secretForms(key)...) {
		if strings.Contains(answer, form) {
			t.Errorf("the pairing answer holds a secret, form %d", i)
		}
	}
}

// Rule 34, as far as the setup port goes: only the words "android" and
// "iphone", named once in GET /about, are passed on, and no answer differs for
// what is named.
func TestRule34(t *testing.T) {
	own := newOwn(t, lanIP)
	own.open = true
	r := newRig(t, withOwn(own), func(d *Deps) { d.Static = web.FS })
	captureLog(t, r.log)
	page := r.setupPage()
	answer := func(req *http.Request) string {
		w := serve(page, req)
		return fmt.Sprintf("%d %v %q", w.Code, w.Header(), w.Body)
	}
	// ask sends target and, beside it, the same without a query: the two answers
	// must be the same. want is what has been passed on.
	ask := func(method, target string, edit func(*http.Request), want ...opening) {
		t.Helper()
		path, _, _ := strings.Cut(target, "?")
		named, bare := setupRequest(method, target), setupRequest(method, path)
		if edit != nil {
			edit(named)
			edit(bare)
		}
		short := target[:min(len(target), 80)]
		if got, plain := answer(named), answer(bare); got != plain {
			t.Errorf("%s %s: the answer differs: %.300s, without: %.300s", method, short, got, plain)
		}
		if got := own.takeOpened(); !slices.Equal(got, want) {
			t.Errorf("%s %s: opened %.100q, want %q", method, short, got, want)
		}
	}
	wantOK(t, serve(page, setupRequest("GET", "/about")))

	for _, system := range []string{"android", "iphone", "android"} {
		ask("GET", "/about?system="+system, nil, opening{windowID, system})
	}
	ask("GET", "/about?other=1&system=iphone", nil, opening{windowID, "iphone"})

	for _, value := range []string{
		"", "Android", "ANDROID", "iPhone", "IPHONE", "ios", "iOS", "windows", "androi", "androids",
		" android", "android ", "android\n", "android\x00", "android,iphone", "iphone/",
		strings.Repeat("a", 1<<16), "android" + strings.Repeat(" ", 1<<16),
	} {
		ask("GET", "/about?system="+url.QueryEscape(value), nil)
	}
	for _, query := range []string{
		"system", "System=android", "SYSTEM=iphone", "os=android", "system[]=android",
		"system=android&system=iphone", "system=iphone&system=android", "system=android&system=android",
		"system=&system=android", "system=iphone&system=", "system=ios&system=android",
	} {
		ask("GET", "/about?"+query, nil)
	}
	for _, path := range []string{
		"/", "/about/", "/About", "/nope", "/ping", "/" + certFile, "/s/setup/setup.js", "/s/shared/tokens.css",
	} {
		ask("GET", path+"?system=android", nil)
	}
	for _, method := range []string{"HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		ask(method, "/about?system=iphone", nil)
	}
	// What is refused passes nothing on either.
	for _, edit := range []func(*http.Request){
		func(req *http.Request) { req.Host = "evil.example:47804" },
		func(req *http.Request) { req.Header.Set("Origin", "http://evil.example") },
		func(req *http.Request) { req.Header.Set(funnelHeader, "?1") },
		func(req *http.Request) { req.RemoteAddr = "8.8.8.8:1" },
	} {
		ask("GET", "/about?system=android", edit)
	}
	own.open = false
	ask("GET", "/about?system=android", nil)

	for _, word := range []string{"android", "iphone"} {
		if strings.Contains(strings.ToLower(r.log.String()), word) {
			t.Errorf("the log names the system: %s", r.log.String())
		}
	}
}
