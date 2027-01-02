//go:build e2e

package e2e

// The own certificate mode of section 32, over real TLS on loopback: the port
// that serves with the program's own certificate, and the setup page's port.
//
// Every certificate and key here is made by the running program or test. A client
// trusts an authority through its own RootCAs only; no trust setting is touched
// and no verification is turned off. No message of a failure shows the bytes of
// a certificate or key.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"deck/internal/brand"
	"deck/internal/cert"
	"deck/internal/store"
)

const (
	msgOtherConnection = "Another connection is on or being set up"
	msgChanged         = "Changed in another window"
	msgCertMoved       = "The certificate was made for another network"
	msgCertEnded       = "The certificate has ended"
	msgCertBroken      = "The certificate can't be used"

	certificateName = "certificate.json" // in the data folder
	ownNetwork      = "127.0.0"          // with -lan=off
	authorityType   = "application/x-x509-ca-cert"
)

// ownView is what GET and POST /admin/own answer.
type ownView struct {
	State       string `json:"state"`
	Host        string `json:"host"`
	Network     string `json:"network"`
	Address     string `json:"address"`
	Tag         string `json:"tag"`
	Fingerprint string `json:"fingerprint"`
	Ends        int64  `json:"ends"`
	Setup       *struct {
		URL    string `json:"url"`
		QR     string `json:"qr"`
		EndsAt int64  `json:"endsAt"`
		Seen   bool   `json:"seen"`
		File   string `json:"file"`
		Phone  string `json:"phone"`
	} `json:"setup"`
	Remove  bool   `json:"remove"`
	Message string `json:"message"`
}

// setupInfo is what the setup page's "about" answers.
type setupInfo struct {
	Tag   string `json:"tag"`
	File  string `json:"file"`
	Check string `json:"check"`
	Left  int    `json:"left"`
}

func (d *deck) tlsHost() string { return "127.0.0.1:" + strconv.Itoa(d.tlsPort) }

func (d *deck) tlsURL(path string) string { return "https://" + d.tlsHost() + path }

func (d *deck) setupURL(path string) string {
	return "http://127.0.0.1:" + strconv.Itoa(d.setupPort) + path
}

func (d *deck) ownState(t *testing.T) ownView {
	t.Helper()
	return decode[ownView](t, d.admin(t, "GET", "/admin/own", nil))
}

// ownDo asks for an action, which must fit the state.
func (d *deck) ownDo(t *testing.T, do string) ownView {
	t.Helper()
	return decode[ownView](t, d.admin(t, "POST", "/admin/own", map[string]string{"do": do}))
}

// wantChanged asks for an action that does not fit the state.
func (d *deck) wantChanged(t *testing.T, do string) {
	t.Helper()
	status, data := d.adminTry(t, "POST", "/admin/own", map[string]string{"do": do})
	if status != http.StatusConflict || decode[apiError](t, data).Message != msgChanged {
		t.Fatalf("%s: %d %s, want 409 %q", do, status, data, msgChanged)
	}
}

// ownSystem is what the editor's system view says about the mode.
func (d *deck) ownSystem(t *testing.T) bool {
	t.Helper()
	return decode[struct {
		Own bool `json:"own"`
	}](t, d.admin(t, "GET", "/admin/system", nil)).Own
}

// about asks the open setup page what it offers, and fetches the authority's
// certificate from it.
func (d *deck) about(t *testing.T) (setupInfo, []byte) {
	t.Helper()
	status, data := send(t, d.client, "GET", d.setupURL("/about"), nil, nil)
	if status != http.StatusOK {
		t.Fatalf("about: %d %s", status, data)
	}
	wantAboutFields(t, data)
	info := decode[setupInfo](t, data)
	if info.Tag == "" || info.File != brand.ID+"-"+info.Tag+".crt" ||
		!strings.HasPrefix(info.Check, d.tlsURL("/ping?setup=")) || strings.HasSuffix(info.Check, "=") {
		t.Fatalf("about: %+v", info)
	}
	status, header, authority := exchange(t, d.client, "GET", d.setupURL("/"+info.File), "", nil, nil)
	if status != http.StatusOK || header.Get("Content-Type") != authorityType || header.Get("Content-Disposition") != "" {
		t.Fatalf("the certificate: %d %q %q", status, header.Get("Content-Type"), header.Get("Content-Disposition"))
	}
	return info, authority
}

// aboutAs asks as the setup page does on a phone of the system, which it names.
func (d *deck) aboutAs(t *testing.T, system string) setupInfo {
	t.Helper()
	status, data := send(t, d.client, "GET", d.setupURL("/about?system="+system), nil, nil)
	if status != http.StatusOK {
		t.Fatalf("about for %s: %d %s", system, status, data)
	}
	wantAboutFields(t, data)
	return decode[setupInfo](t, data)
}

// wantAboutFields checks that "about" answers tag, file, check and left and no other
// field, so no fingerprint (rule 36).
func wantAboutFields(t *testing.T, data []byte) {
	t.Helper()
	got := slices.Sorted(maps.Keys(decode[map[string]json.RawMessage](t, data)))
	if want := []string{"check", "file", "left", "tag"}; !slices.Equal(got, want) {
		t.Fatalf("about has the fields %v, want %v", got, want)
	}
}

// clientFor is a client that trusts roots and nothing else. It follows no
// redirect, so that one would be seen.
func clientFor(t *testing.T, roots *x509.CertPool) phoneHTTP {
	transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{RootCAs: roots}}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// trusting is the client of a phone that has installed the authority.
func trusting(t *testing.T, authority []byte) phoneHTTP {
	t.Helper()
	parsed, err := x509.ParseCertificate(authority)
	if err != nil {
		t.Fatalf("the authority does not parse: %v", err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	return clientFor(t, roots)
}

// goOwn sets the mode up as the editor and a phone do, and switches to it. It
// returns that phone's client, the authority and the view.
func (d *deck) goOwn(t *testing.T) (phoneHTTP, []byte, ownView) {
	t.Helper()
	if v := d.ownDo(t, "prepare"); v.State != "setup" || v.Message != "" || v.Setup == nil {
		t.Fatalf("prepare: %+v", v)
	}
	info, authority := d.about(t)
	client := trusting(t, authority)
	if status, data := send(t, client, "GET", info.Check, nil, nil); status != http.StatusOK {
		t.Fatalf("check: %d %s", status, data)
	}
	v := d.ownDo(t, "switch")
	if v.State != "on" || v.Message != "" || v.Address != d.tlsURL("") || v.Setup != nil {
		t.Fatalf("switch: %+v", v)
	}
	return client, authority, v
}

// fingerprint is the SHA-256 of a certificate as Android shows it, calculated
// here and not by the program.
func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	pairs := make([]string, len(sum))
	for i, b := range sum {
		pairs[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(pairs, ":")
}

func dialPort(port int) error {
	conn, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(port), patience)
	if err != nil {
		return err
	}
	return conn.Close()
}

func wantListening(t *testing.T, what string, port int) {
	t.Helper()
	if err := dialPort(port); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// wantClosed checks that the port refuses connections.
func wantClosed(t *testing.T, what string, port int) {
	t.Helper()
	if err := dialPort(port); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("%s: port %d does not refuse connections: %v", what, port, err)
	}
}

// wantPlainAnswer checks that an answer neither redirects nor asks for HTTPS
// from now on (rule 31).
func wantPlainAnswer(t *testing.T, what string, status int, header http.Header) {
	t.Helper()
	if status >= 300 && status < 400 || header.Get("Location") != "" {
		t.Errorf("%s: redirects: %d %q", what, status, header.Get("Location"))
	}
	if values := header.Values("Strict-Transport-Security"); len(values) != 0 {
		t.Errorf("%s: has Strict-Transport-Security %q", what, values)
	}
}

// attempt is a GET that may fail.
func attempt(t *testing.T, client phoneHTTP, url string) (*http.Response, []byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("GET %s: no end after %v", req.URL.Path, patience)
	}
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return resp, data, err
}

// wantNoPage checks that a plain HTTP request to the encrypted port gets no
// page: no answer at all, or a bare refusal.
func wantNoPage(t *testing.T, d *deck, path string) {
	t.Helper()
	wantListening(t, "the encrypted port", d.tlsPort)
	// A client that follows no redirect, so that one would be seen.
	resp, data, err := attempt(t, clientFor(t, x509.NewCertPool()), "http://"+d.tlsHost()+path)
	if resp == nil {
		t.Logf("plain HTTP %s to the encrypted port: %v", path, err)
		return
	}
	wantPlainAnswer(t, "plain HTTP "+path, resp.StatusCode, resp.Header)
	if resp.StatusCode != http.StatusBadRequest || bytes.ContainsAny(data, "<{") ||
		strings.Contains(resp.Header.Get("Content-Type"), "html") {
		t.Errorf("plain HTTP %s to the encrypted port: %d %q %.120q", path, resp.StatusCode, resp.Header.Get("Content-Type"), data)
	}
}

// wantUnknownAuthority checks that a client cannot connect because it does not
// know who signed the certificate.
func wantUnknownAuthority(t *testing.T, what string, client phoneHTTP, url string) {
	t.Helper()
	resp, _, err := attempt(t, client, url)
	if resp != nil {
		t.Fatalf("%s: answered with %d", what, resp.StatusCode)
	}
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		t.Fatalf("%s: %v, want an unknown-authority error", what, err)
	}
}

func TestOwnPairAndPress(t *testing.T) {
	logTime(t)
	d := startDeck(t)

	// A phone paired over Wi-Fi first.
	wifi := d.pair(t)
	old := wifi.open(t)
	if v := d.ownState(t); v.State != "off" || v.Host != localName || v.Network != ownNetwork ||
		v.Tag != "" || v.Fingerprint != "" || v.Address != "" || v.Setup != nil || v.Remove {
		t.Fatalf("before: %+v", v)
	}
	wantClosed(t, "the encrypted port before a setup", d.tlsPort)
	wantClosed(t, "the setup port before a setup", d.setupPort)

	view := d.ownDo(t, "prepare")
	if view.State != "setup" || view.Message != "" || view.Host != localName || view.Network != ownNetwork ||
		view.Address != "" || len(view.Tag) != 4 || view.Setup == nil || view.Setup.URL != d.setupURL("/") ||
		!strings.HasPrefix(view.Setup.QR, "<svg ") || view.Setup.Seen {
		t.Fatalf("prepare: %+v", view)
	}
	// The connected phone is told where the setup page is.
	await(t, old, "state", "the setup port", func(st stateEvent) bool { return st.Setup != nil && *st.Setup == d.setupPort })

	// Wi-Fi goes on during the setup: that phone can still press.
	if answer := wifi.press(t, newRID(), calendarKey, false); answer.Status != "ok" {
		t.Fatalf("press over Wi-Fi: %+v", answer)
	}
	await(t, old, "state", "Calendar in front", func(st stateEvent) bool { return st.Front == calendarID })

	// Before a device has accepted the certificate, there is no switching.
	d.wantChanged(t, "switch")
	if v := d.ownState(t); v.State != "setup" || v.Setup == nil || v.Setup.Seen {
		t.Fatalf("after the refused switch: %+v", v)
	}
	if got := d.devices(t); len(got) != 1 || got[0].ID != wifi.id {
		t.Fatalf("devices after the refused switch: %+v", got)
	}

	// The setup page: it and what it needs, and nothing else.
	status, header, page := exchange(t, clientFor(t, x509.NewCertPool()), "GET", d.setupURL("/"), "", nil, nil)
	if status != http.StatusOK || !strings.HasPrefix(header.Get("Content-Type"), "text/html") ||
		!bytes.Contains(page, []byte(brand.Name)) || bytes.Contains(page, []byte("%NAME%")) {
		t.Fatalf("the setup page: %d %q", status, header.Get("Content-Type"))
	}
	wantPlainAnswer(t, "the setup page", status, header)
	for _, path := range []string{"/s/setup/setup.js", "/s/setup/setup.css", "/s/shared/tokens.css"} {
		if status, data := send(t, d.client, "GET", d.setupURL(path), nil, nil); status != http.StatusOK {
			t.Fatalf("setup port, %s: %d %.120s", path, status, data)
		}
	}
	for _, path := range []string{
		"/ping", "/api/events", "/s/phone/app.js", "/admin", "/admin/own", "/hook/v1/Stop", "/" + certificateName,
	} {
		status, data := send(t, d.client, "GET", d.setupURL(path), nil, nil)
		wantError(t, status, data, http.StatusNotFound, "notfound")
	}
	status, data := send(t, d.client, "POST", d.setupURL("/about"), nil, nil)
	wantError(t, status, data, http.StatusNotFound, "notfound")

	info, authority := d.about(t)
	if info.Tag != view.Tag {
		t.Fatalf("about names %q, the view %q", info.Tag, view.Tag)
	}
	// The view names the same file, and the phone's system once its page does.
	if v := d.ownState(t); v.Setup == nil || v.Setup.File != info.File || v.Setup.Phone != "" {
		t.Fatalf("before the system is named: %+v", v.Setup)
	}
	android := d.aboutAs(t, "android")
	android.Left = info.Left // the seconds left go down between two questions
	if android != info {
		t.Fatalf("about for android: %+v, without a system %+v", android, info)
	}
	if v := d.ownState(t); v.Setup == nil || v.Setup.File != info.File || v.Setup.Phone != "android" {
		t.Fatalf("after about for android: %+v", v.Setup)
	}
	client := trusting(t, authority)

	// Before the switch the encrypted port answers GET /ping and nothing else.
	for _, r := range []struct{ method, path string }{
		{"GET", "/"}, {"GET", "/api/events"}, {"GET", "/s/phone/app.js"}, {"POST", "/api/pair"}, {"POST", "/ping"},
	} {
		status, data := send(t, client, r.method, d.tlsURL(r.path), nil, nil)
		wantRefused(t, "before the switch, "+r.method+" "+r.path, status, data, msgAddress)
	}

	// The check of the setup page, which tells that the phone trusts it.
	status, header, data = exchange(t, client, "GET", info.Check, "", nil, nil)
	if status != http.StatusOK || !decode[pingAnswer](t, data).OK {
		t.Fatalf("check: %d %s", status, data)
	}
	wantPlainAnswer(t, "check", status, header)
	seen := d.ownState(t)
	if seen.State != "setup" || seen.Setup == nil || !seen.Setup.Seen {
		t.Fatalf("after the check: %+v", seen)
	}
	if want := fingerprint(authority); seen.Fingerprint != want || view.Fingerprint != want {
		t.Fatalf("fingerprints %q and %q, the authority's is %q", view.Fingerprint, seen.Fingerprint, want)
	}

	started := time.Now()
	on := d.ownDo(t, "switch")
	if on.State != "on" || on.Message != "" || on.Address != d.tlsURL("") || on.Setup != nil ||
		on.Tag != view.Tag || on.Fingerprint != view.Fingerprint || on.Ends != view.Ends || on.Remove {
		t.Fatalf("switch: %+v", on)
	}
	wantEnd(t, old, started)
	if got := d.devices(t); len(got) != 0 {
		t.Fatalf("devices after the switch: %+v", got)
	}
	wantClosed(t, "the setup port after the switch", d.setupPort)
	if !d.ownSystem(t) {
		t.Fatal("the system does not say own")
	}

	// Pair, stream and press over HTTPS (offerAt checks the address of the code).
	status, header, page = exchange(t, client, "GET", d.tlsURL("/"), "", nil, nil)
	if status != http.StatusOK || !strings.HasPrefix(header.Get("Content-Type"), "text/html") {
		t.Fatalf("the phone page: %d %q %.80s", status, header.Get("Content-Type"), page)
	}
	wantPlainAnswer(t, "the phone page", status, header)
	p := pairOffered(t, d.offerAt(t, d.tlsURL(""), client))
	if got := d.devices(t); len(got) != 1 || got[0].ID != p.id {
		t.Fatalf("devices: %+v", got)
	}
	s := p.open(t)
	if !slices.Equal(s.first, fourEvents) {
		t.Fatalf("first events %v, want %v", s.first, fourEvents)
	}
	if hello := decode[helloEvent](t, s.last["hello"]); hello.Device.ID != p.id {
		t.Fatalf("hello: %s", s.last["hello"])
	}
	if answer := p.press(t, newRID(), quieterKey, false); answer.Status != "ok" {
		t.Fatalf("press: %+v", answer)
	}
	await(t, s, "state", "one step quieter", func(st stateEvent) bool { return st.Audio.Volume == startVolume-volumeStep })

	// An approval: the hook calls this computer, the phone answers over HTTPS.
	d.installHooks(t)
	h := d.hook(t, "PermissionRequest", "permission-bash")
	item := awaitItem(t, s)
	if item.Kind != "tool" || item.Tool != "Bash" || item.Body != "npm test" {
		t.Fatalf("approval: %+v", item)
	}
	if !h.running() {
		t.Fatalf("the hook did not wait: %q", h.out.String())
	}
	p.mustDecide(t, item.ID, "allow", false, nil)
	wantOutput(t, h.finish(t, patience), golden(t, "allow"))
	awaitNoItem(t, s)

	// The .local name: /ping tells it, and a request for it is answered.
	status, data = send(t, client, "GET", d.tlsURL("/ping"), nil, nil)
	if status != http.StatusOK || decode[pingAnswer](t, data).Local != localName {
		t.Fatalf("/ping over TLS: %d %s", status, data)
	}
	named := net.JoinHostPort(localName, strconv.Itoa(d.tlsPort))
	status, _, data = exchange(t, client, "GET", d.tlsURL("/ping"), named, nil, nil)
	if status != http.StatusOK || decode[pingAnswer](t, data).Local != localName {
		t.Fatalf("/ping with Host %s: %d %s", named, status, data)
	}
	// The same with the name in the address, so that the certificate is checked
	// against it. Nothing is looked up: the name is dialled as loopback.
	byName := trusting(t, authority)
	var dialer net.Dialer
	byName.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		if addr != named {
			return nil, fmt.Errorf("this client may not reach %s", addr)
		}
		return dialer.DialContext(ctx, "tcp4", d.tlsHost())
	}
	status, data = send(t, byName, "GET", "https://"+named+"/ping", nil, nil)
	if status != http.StatusOK || decode[pingAnswer](t, data).Local != localName {
		t.Fatalf("/ping by name: %d %s", status, data)
	}
	if answer := p.at("https://"+named, byName).press(t, newRID(), quieterKey, false); answer.Status != "ok" {
		t.Fatalf("press by name: %+v", answer)
	}
}

// TestOwnUntrusted: without the authority there is no connection, before or
// after the switch, and the encrypted port speaks TLS 1.3 only.
func TestOwnUntrusted(t *testing.T) {
	logTime(t)
	d := startDeck(t)
	if v := d.ownDo(t, "prepare"); v.State != "setup" || v.Message != "" {
		t.Fatalf("prepare: %+v", v)
	}
	info, authority := d.about(t)

	// A phone with no authority, and one with another one.
	other, err := cert.Make(localName, netip.MustParseAddr("127.0.0.1"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	strangers := map[string]phoneHTTP{
		"no authority":      clientFor(t, x509.NewCertPool()),
		"another authority": trusting(t, other.Authority),
	}
	refused := func(when, check string) {
		t.Helper()
		for who, client := range strangers {
			for _, url := range []string{check, d.tlsURL("/ping"), d.tlsURL("/")} {
				wantUnknownAuthority(t, when+", "+who, client, url)
			}
		}
	}
	plain := func() {
		t.Helper()
		for _, path := range []string{"/", "/ping", "/api/events"} {
			wantNoPage(t, d, path)
		}
	}
	// The authority alone is not enough for a client of an older TLS.
	older := func(when string) {
		t.Helper()
		client := trusting(t, authority)
		client.Transport.(*http.Transport).TLSClientConfig.MaxVersion = tls.VersionTLS12
		resp, _, err := attempt(t, client, d.tlsURL("/ping"))
		if resp != nil || err == nil || !strings.Contains(err.Error(), "protocol version") {
			t.Fatalf("%s, TLS 1.2: %v, want a refusal of the version", when, err)
		}
	}
	unseen := func(what string) {
		t.Helper()
		if v := d.ownState(t); v.Setup == nil || v.Setup.Seen {
			t.Fatalf("%s: %+v", what, v)
		}
	}

	refused("during the setup", info.Check)
	unseen("after the strangers")
	d.wantChanged(t, "switch")
	plain()
	older("during the setup")
	unseen("after plain HTTP and TLS 1.2")

	// With the authority it works, so the refusals above say something.
	client := trusting(t, authority)
	if status, data := send(t, client, "GET", info.Check, nil, nil); status != http.StatusOK {
		t.Fatalf("check: %d %s", status, data)
	}
	if v := d.ownDo(t, "switch"); v.State != "on" || v.Message != "" {
		t.Fatalf("switch: %+v", v)
	}
	refused("after the switch", info.Check)
	plain()
	older("after the switch")

	// Another setup, for another phone, is not satisfied by a stranger either.
	if v := d.ownDo(t, "open"); v.State != "on" || v.Setup == nil || v.Message != "" {
		t.Fatalf("open: %+v", v)
	}
	again, _ := d.about(t)
	refused("in the next setup", again.Check)
	unseen("after the strangers, while on")
	if status, data := send(t, client, "GET", again.Check, nil, nil); status != http.StatusOK {
		t.Fatalf("check while on: %d %s", status, data)
	}
}

// TestOwnClosesWifi: the switch ends what Wi-Fi had open and closes its port.
func TestOwnClosesWifi(t *testing.T) {
	logTime(t)
	d := startDeck(t)
	old := d.pair(t)
	s := old.open(t)

	// A client that keeps one connection, opened before the switch.
	var dials atomic.Int32
	var dialer net.Dialer
	transport := &http.Transport{
		Proxy:           nil,
		MaxConnsPerHost: 1,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			dials.Add(1)
			return dialer.DialContext(ctx, network, addr)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	earlier := &http.Client{Transport: transport}
	if status, data := send(t, earlier, "GET", d.phoneURL("/ping"), nil, nil); status != http.StatusOK {
		t.Fatalf("before: %d %s", status, data)
	}

	d.ownDo(t, "prepare")
	info, authority := d.about(t)
	client := trusting(t, authority)
	if status, data := send(t, client, "GET", info.Check, nil, nil); status != http.StatusOK {
		t.Fatalf("check: %d %s", status, data)
	}
	wantListening(t, "the plain port during the setup", d.port)
	wantListening(t, "the setup port during the setup", d.setupPort)

	started := time.Now()
	if v := d.ownDo(t, "switch"); v.State != "on" || v.Message != "" {
		t.Fatalf("switch: %+v", v)
	}
	wantEnd(t, s, started)
	wantClosed(t, "the plain port after the switch", d.port)
	wantClosed(t, "the setup port after the switch", d.setupPort)
	wantListening(t, "the encrypted port after the switch", d.tlsPort)

	// The connection from before gets nothing any more.
	for _, r := range []struct {
		method, path string
		body         []byte
	}{
		{"GET", "/ping", nil}, {"GET", "/", nil}, {"GET", "/api/events", nil},
		{"POST", "/api/press", marshal(t, map[string]any{"rid": newRID(), "keyId": quieterKey, "held": false})},
	} {
		status, data := send(t, earlier, r.method, d.phoneURL(r.path), old.header(r.method, r.path, r.body), r.body)
		wantRefused(t, "the earlier connection, "+r.method+" "+r.path, status, data, msgAddress)
	}
	if n := dials.Load(); n != 1 {
		t.Fatalf("%d connections were dialled, want the earlier one only", n)
	}

	// The old key is worth nothing over HTTPS.
	wantUnpaired(t, old.at(d.tlsURL(""), client))

	// The encrypted port has no editor and no hook, whatever the tokens say.
	token, err := os.ReadFile(filepath.Join(d.data, "hook.hdr"))
	if err != nil {
		t.Fatal(err)
	}
	hookToken, ok := strings.CutPrefix(strings.TrimSpace(string(token)), "X-Deck-Hook: ")
	if !ok {
		t.Fatal("hook.hdr has an unexpected form")
	}
	payload, err := os.ReadFile(fixture("permission-bash"))
	if err != nil {
		t.Fatal(err)
	}
	editor := http.Header{}
	editor.Set("Authorization", "Bearer "+d.token)
	change := editor.Clone()
	change.Set("Origin", d.tlsURL(""))
	change.Set("Content-Type", "application/json")
	hook := http.Header{}
	hook.Set("X-Deck-Hook", hookToken)
	hook.Set("Content-Type", "application/json")
	for _, r := range []struct {
		method, path string
		header       http.Header
		body         []byte
	}{
		{"GET", "/admin", editor, nil},
		{"GET", "/admin/own", editor, nil},
		{"POST", "/admin/own", change, []byte(`{"do":"off"}`)},
		{"POST", "/hook/v1/PermissionRequest", hook, payload},
	} {
		status, data := send(t, client, r.method, d.tlsURL(r.path), r.header, r.body)
		if status != http.StatusNotFound {
			t.Fatalf("%s %s on the encrypted port: %d %.200s, want 404", r.method, r.path, status, data)
		}
	}
	if v := d.ownState(t); v.State != "on" {
		t.Fatalf("at the end: %+v", v)
	}
}

// TestOwnBackToWifi: going back closes the encrypted port, removes the
// certificate and the phones, and Wi-Fi works as before.
func TestOwnBackToWifi(t *testing.T) {
	logTime(t)
	d := startDeck(t)
	client, _, on := d.goOwn(t)
	p := pairOffered(t, d.offerAt(t, d.tlsURL(""), client))
	s := p.open(t)
	stored := filepath.Join(d.data, certificateName)
	if _, err := os.Stat(stored); err != nil {
		t.Fatalf("while on: %v", err)
	}

	started := time.Now()
	off := d.ownDo(t, "off")
	if off.State != "off" || !off.Remove || off.Tag != on.Tag || off.Message != "" || off.Setup != nil ||
		off.Address != "" || off.Fingerprint != "" {
		t.Fatalf("off: %+v", off)
	}
	wantEnd(t, s, started)
	wantClosed(t, "the encrypted port after off", d.tlsPort)
	if _, err := os.Stat(stored); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s after off: %v", certificateName, err)
	}
	// The plain port opens only when the next code is shown.
	wantClosed(t, "the plain port before a code", d.port)
	if got := d.devices(t); len(got) != 0 {
		t.Fatalf("devices after off: %+v", got)
	}
	if !d.ownSystem(t) {
		t.Fatal("the system does not say own while a certificate is to be removed")
	}

	if v := d.ownDo(t, "dismiss"); v.State != "off" || v.Remove || v.Tag != "" || v.Message != "" {
		t.Fatalf("dismiss: %+v", v)
	}
	if d.ownSystem(t) {
		t.Fatal("the system still says own")
	}

	// "Show code" has the plain address again (offer checks that), and the plain
	// page loads.
	offered := d.offer(t)
	status, header, page := exchange(t, d.client, "GET", d.phoneURL("/"), "", nil, nil)
	if status != http.StatusOK || !strings.HasPrefix(header.Get("Content-Type"), "text/html") {
		t.Fatalf("the plain page: %d %q %.80s", status, header.Get("Content-Type"), page)
	}
	wantUnpaired(t, p.at(d.phoneURL(""), d.client))
	wifi := pairOffered(t, offered)
	if answer := wifi.press(t, newRID(), calendarKey, false); answer.Status != "ok" {
		t.Fatalf("press over Wi-Fi: %+v", answer)
	}
	wantClosed(t, "the encrypted port at the end", d.tlsPort)

	// A further setup that is given up: the phone hears of it, and then no more.
	later := wifi.open(t)
	if v := d.ownDo(t, "prepare"); v.State != "setup" || v.Message != "" {
		t.Fatalf("a further prepare: %+v", v)
	}
	await(t, later, "state", "the setup port", func(st stateEvent) bool { return st.Setup != nil && *st.Setup == d.setupPort })
	if v := d.ownDo(t, "cancel"); v.State != "off" || v.Message != "" || v.Setup != nil {
		t.Fatalf("cancel: %+v", v)
	}
	await(t, later, "state", "no setup port", func(st stateEvent) bool { return st.Setup == nil })
}

// TestOwnSurvivesRestart: the mode, its certificate and its phones are kept.
func TestOwnSurvivesRestart(t *testing.T) {
	logTime(t)
	d := startDeck(t)
	client, authority, on := d.goOwn(t)
	p := pairOffered(t, d.offerAt(t, d.tlsURL(""), client))

	same := func(when string) {
		t.Helper()
		v := d.ownState(t)
		if v.State != "on" || v.Fingerprint != on.Fingerprint || v.Tag != on.Tag || v.Ends != on.Ends ||
			v.Address != on.Address || v.Setup != nil || v.Message != "" {
			t.Fatalf("%s: %+v", when, v)
		}
	}
	restart := func() {
		t.Helper()
		d.stop(t)
		d.restart(t)
	}

	restart()
	same("after a restart")
	wantClosed(t, "the plain port after a restart", d.port)
	wantClosed(t, "the setup port after a restart", d.setupPort)
	wantListening(t, "the encrypted port with a paired phone", d.tlsPort)

	// The phone works without pairing again, trusting the same authority.
	again := p.at(d.tlsURL(""), trusting(t, authority))
	s := again.open(t)
	if hello := decode[helloEvent](t, s.last["hello"]); hello.Device.ID != p.id {
		t.Fatalf("hello after a restart: %s", s.last["hello"])
	}
	if answer := again.press(t, newRID(), calendarKey, false); answer.Status != "ok" {
		t.Fatalf("press after a restart: %+v", answer)
	}
	await(t, s, "state", "Calendar in front", func(st stateEvent) bool { return st.Front == calendarID })
	s.close()

	// Without a paired phone the encrypted port waits for "Show code".
	d.admin(t, "DELETE", "/admin/devices/"+p.id, nil)
	restart()
	same("after a restart without phones")
	wantClosed(t, "the encrypted port without a phone", d.tlsPort)
	wantClosed(t, "the plain port without a phone", d.port)
	fresh := trusting(t, authority)
	offered := d.offerAt(t, d.tlsURL(""), fresh)
	wantListening(t, `the encrypted port after "Show code"`, d.tlsPort)
	wantClosed(t, `the plain port after "Show code"`, d.port)
	next := pairOffered(t, offered)
	if answer := next.press(t, newRID(), quieterKey, false); answer.Status != "ok" {
		t.Fatalf("press: %+v", answer)
	}
}

// keyForms reports whether data holds the key whose private number is given: as
// the number itself or as anything that contains it, in base64 or in hex, or
// with the heading of a PEM file.
func keyForms(data, number []byte) bool {
	if bytes.Contains(data, number) || bytes.Contains(data, []byte("PRIVATE KEY")) {
		return true
	}
	for _, run := range regexp.MustCompile(`[A-Za-z0-9+/_-]{40,}`).FindAll(data, -1) {
		// The run may begin with characters that are not part of the key's text,
		// so it is read from each of the four places a group can start.
		for skip := range 4 {
			text := string(run[skip:])
			if len(text)%4 == 1 {
				text = text[:len(text)-1]
			}
			for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
				if decoded, err := encoding.DecodeString(text); err == nil && bytes.Contains(decoded, number) {
					return true
				}
			}
		}
	}
	return strings.Contains(strings.ToLower(string(data)), hex.EncodeToString(number))
}

// keptKey reads the server key that the program keeps, and returns its private
// number and the whole file. Neither may be shown.
func keptKey(t *testing.T, d *deck) (number, file []byte) {
	t.Helper()
	file, err := os.ReadFile(filepath.Join(d.data, certificateName))
	if err != nil {
		t.Fatal(err)
	}
	var kept struct {
		Key []byte `json:"key"`
	}
	if json.Unmarshal(file, &kept) != nil {
		t.Fatal(certificateName + " is not the expected JSON")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(kept.Key)
	key, ok := parsed.(*ecdsa.PrivateKey)
	if err != nil || !ok {
		t.Fatal(certificateName + " holds no ECDSA key")
	}
	private, err := key.ECDH()
	if err != nil {
		t.Fatal("the key is not usable")
	}
	return private.Bytes(), file
}

// byChance is what of a log could hold the four characters of a tag by chance:
// times, levels, port numbers, addresses, IDs and counts.
var byChance = regexp.MustCompile(`\b(time|level|port|editor|address|device|version|count)=\S+`)

// TestOwnNoSecrets: after a whole round, no answer holds the server key, and the
// log holds no key, tag, fingerprint, name or address of the mode, nor the
// phone's system.
func TestOwnNoSecrets(t *testing.T) {
	logTime(t)
	d := startDeck(t)

	type answer struct {
		what string
		data []byte
	}
	var answers []answer
	// keep makes a request and records the whole answer.
	keep := func(client phoneHTTP, method, url string, header http.Header, body []byte) (int, []byte) {
		t.Helper()
		status, h, data := exchange(t, client, method, url, "", header, body)
		var whole bytes.Buffer
		fmt.Fprintln(&whole, status)
		if err := h.Write(&whole); err != nil {
			t.Fatal(err)
		}
		whole.Write(data)
		answers = append(answers, answer{method + " " + url, whole.Bytes()})
		return status, data
	}
	editor := func(method, path string, body any) []byte {
		t.Helper()
		h := http.Header{}
		h.Set("Authorization", "Bearer "+d.token)
		if method != http.MethodGet {
			h.Set("Origin", d.adminURL(""))
			h.Set("Content-Type", "application/json")
		}
		status, data := keep(d.client, method, d.adminURL(path), h, marshal(t, body))
		if status != http.StatusOK {
			t.Fatalf("%s %s: %d", method, path, status)
		}
		return data
	}
	act := func(do string) ownView {
		t.Helper()
		v := decode[ownView](t, editor("POST", "/admin/own", map[string]string{"do": do}))
		t.Logf("%s: state %s", do, v.State)
		return v
	}

	// Another program has the setup port: nothing stays open.
	holder, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(d.setupPort))
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if v := act("prepare"); v.State != "off" || v.Message != "Port "+strconv.Itoa(d.setupPort)+" is in use" || v.Setup != nil {
		t.Fatalf("prepare with the setup port taken: %+v", v)
	}
	wantClosed(t, "the encrypted port after a failed prepare", d.tlsPort)
	wantListening(t, "the plain port, which Wi-Fi keeps after a failed prepare", d.port)
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}

	// The setup.
	view := act("prepare")
	if view.State != "setup" || view.Message != "" {
		t.Fatalf("prepare: %+v", view)
	}
	info, authority := d.about(t)
	setupFiles := []string{
		"/", "/s/setup/setup.js", "/s/setup/setup.css", "/s/shared/tokens.css", "/about",
		"/" + info.File, "/" + certificateName,
		// Both systems are named, so that the log could hold either.
		"/about?system=android", "/about?system=iphone",
	}
	for _, path := range setupFiles {
		keep(d.client, "GET", d.setupURL(path), nil, nil)
	}
	// The program took the system, so it had it to log.
	if v := d.ownState(t); v.Setup == nil || v.Setup.Phone != "iphone" {
		t.Fatalf("after about for both systems: %+v", v.Setup)
	}
	client := trusting(t, authority)
	for _, url := range []string{info.Check, d.tlsURL("/ping"), d.tlsURL("/"), d.tlsURL("/" + certificateName)} {
		keep(client, "GET", url, nil, nil)
	}
	// What a server would write to the log about a phone, if it wrote anything.
	wantUnknownAuthority(t, "no authority", clientFor(t, x509.NewCertPool()), d.tlsURL("/ping"))
	wantNoPage(t, d, "/")
	editor("GET", "/admin/own", nil)

	// The switch, a pairing, a stream and a press.
	on := act("switch")
	if on.State != "on" || on.Message != "" || on.Fingerprint != fingerprint(authority) {
		t.Fatalf("switch: %+v", on)
	}
	offered := d.offerAt(t, d.tlsURL(""), client)
	status, data := offered.pairOnce(t, "Test phone")
	if status != http.StatusOK {
		t.Fatalf("pair: %d %s", status, data)
	}
	answers = append(answers, answer{"the pairing", data})
	p := offered.paired(t, data)
	s := p.open(t)
	for name, data := range s.last {
		answers = append(answers, answer{"the " + name + " event", data})
	}
	press := marshal(t, map[string]any{"rid": newRID(), "keyId": quieterKey, "held": false})
	if status, _ := keep(client, "POST", d.tlsURL("/api/press"), p.header("POST", "/api/press", press), press); status != http.StatusOK {
		t.Fatalf("press: %d", status)
	}
	for _, path := range []string{"/", "/ping", "/about", "/admin/own", "/" + certificateName, "/" + info.File} {
		keep(client, "GET", d.tlsURL(path), nil, nil)
	}
	for _, path := range []string{"/admin/own", "/admin/system", "/admin/config", "/admin/devices", "/admin/private"} {
		editor("GET", path, nil)
	}
	if v := act("open"); v.Setup == nil || v.Message != "" {
		t.Fatalf("open: %+v", v)
	}
	for _, path := range setupFiles {
		keep(d.client, "GET", d.setupURL(path), nil, nil)
	}
	act("done")

	// The key, while the file is there.
	number, file := keptKey(t, d)
	if !keyForms(file, number) {
		t.Fatal("the search does not find the key where it is, so it shows nothing")
	}

	if v := act("off"); v.State != "off" || v.Message != "" {
		t.Fatalf("off: %+v", v)
	}
	editor("GET", "/admin/own", nil)
	act("dismiss")
	d.stop(t)

	logs := map[string]string{"stderr": d.errOut.String(), "stdout": d.out.String()}
	entries, err := os.ReadDir(filepath.Join(d.data, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		content, err := os.ReadFile(filepath.Join(d.data, "logs", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		logs["logs/"+e.Name()] = string(content)
	}
	// Before anything else: a log that holds the key must not be shown.
	for name, text := range logs {
		if keyForms([]byte(text), number) {
			d.quiet = true
			t.Fatalf("%s holds the server key", name)
		}
	}
	for _, a := range answers {
		if keyForms(a.data, number) {
			t.Errorf("the answer to %s holds the server key", a.what)
		}
	}
	t.Logf("searched %d answers for the server key", len(answers))

	// The search of the log means something only if it did record the round.
	tlsPort, setupPort := strconv.Itoa(d.tlsPort), strconv.Itoa(d.setupPort)
	for _, line := range []string{
		`msg="setup page not opened" port=` + setupPort + ` taken=true`,
		`msg="certificate port open" port=` + tlsPort,
		`msg="setup page open" port=` + setupPort,
		`msg="own certificate on"`,
		`msg="phone paired"`,
		`msg="own certificate off"`,
	} {
		if !strings.Contains(logs["logs/afterf12.log"], line) {
			t.Errorf("afterf12.log has no line with %s", line)
		}
	}
	_, setupID, ok := strings.Cut(info.Check, "?setup=")
	if !ok || setupID == "" {
		t.Fatalf("check address %q", info.Check)
	}
	tag := regexp.MustCompile(`(^|[^A-Za-z0-9])` + regexp.QuoteMeta(on.Tag) + `($|[^A-Za-z0-9])`)
	plainFingerprint := strings.ReplaceAll(on.Fingerprint, ":", "")
	for name, text := range logs {
		if tag.MatchString(byChance.ReplaceAllString(text, "")) {
			t.Errorf("%s holds the tag", name)
		}
		lower := strings.ToLower(text)
		for _, system := range []string{"android", "iphone"} {
			if strings.Contains(lower, system) {
				t.Errorf("%s holds the phone's system, %s", name, system)
			}
		}
		upper := strings.ToUpper(text)
		if strings.Contains(upper, on.Fingerprint) || strings.Contains(upper, plainFingerprint) {
			t.Errorf("%s holds the fingerprint", name)
		}
		for what, secret := range map[string]string{
			"the name":                     "macbook",
			"the encrypted port's address": ":" + tlsPort,
			"the setup port's address":     ":" + setupPort,
			"an HTTPS address":             "https://",
			"the check address":            "?setup=",
			"the setup's ID":               setupID,
			"a refused handshake":          "handshake",
			"the text of a listen error":   "address already in use",
		} {
			if strings.Contains(text, secret) {
				t.Errorf("%s holds %s", name, what)
			}
		}
	}
}

// TestOwnUnusable: a certificate made for another network, one that has ended and
// a damaged file keep the mode on, with no plain port, until the user goes back.
func TestOwnUnusable(t *testing.T) {
	logTime(t)
	made := func(t *testing.T, addr string, at time.Time) *cert.Made {
		t.Helper()
		m, err := cert.Make(localName, netip.MustParseAddr(addr), at)
		if err != nil {
			t.Fatal(err)
		}
		return &m
	}
	for _, c := range []struct {
		state, message string
		made           func(t *testing.T) *cert.Made // nil: the file is damaged
		network        string
		encrypted      bool // the encrypted port listens at the start
	}{
		{
			state: "moved", message: msgCertMoved, network: "10.1.2", encrypted: true,
			made: func(t *testing.T) *cert.Made { return made(t, "10.1.2.3", time.Now()) },
		},
		{
			state: "ended", message: msgCertEnded, network: ownNetwork, encrypted: true,
			made: func(t *testing.T) *cert.Made { return made(t, "127.0.0.1", time.Now().Add(-900*24*time.Hour)) },
		},
		{state: "broken", message: msgCertBroken},
	} {
		t.Run(c.state, func(t *testing.T) {
			d := startDeck(t)
			old := d.pair(t)

			// The data folder is prepared while the program is stopped.
			d.stop(t)
			stored := filepath.Join(d.data, certificateName)
			var tag, print string
			if c.made != nil {
				m := c.made(t)
				tag, print = m.Tag, fingerprint(m.Authority)
				s, err := store.Open(d.data)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.SetCertificate(store.Certificate(*m)); err != nil {
					t.Fatal(err)
				}
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(stored, []byte("not a certificate"), 0o600); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(stored)
			if err != nil {
				t.Fatal(err)
			}
			d.restart(t)

			unchanged := func(when string) {
				t.Helper()
				wantClosed(t, when+", the plain port", d.port)
				if c.encrypted {
					wantListening(t, when+", the encrypted port", d.tlsPort)
				} else {
					wantClosed(t, when+", the encrypted port", d.tlsPort)
				}
				wantClosed(t, when+", the setup port", d.setupPort)
				if now, err := os.ReadFile(stored); err != nil || !bytes.Equal(now, before) {
					t.Fatalf("%s: %s changed or gone (read error: %v)", when, certificateName, err)
				}
				v := d.ownState(t)
				if v.State != c.state || v.Tag != tag || v.Fingerprint != print || v.Network != c.network ||
					v.Address != "" || v.Setup != nil || v.Remove || (v.Ends == 0) != (c.made == nil) ||
					(v.Host == "") != (c.made == nil) {
					t.Fatalf("%s: %+v", when, v)
				}
				if !d.ownSystem(t) {
					t.Fatalf("%s: the system does not say own", when)
				}
			}
			unchanged("at the start")

			status, data := d.adminTry(t, "POST", "/admin/pair", nil)
			wantError(t, status, data, http.StatusUnprocessableEntity, "invalid")
			if got := decode[apiError](t, data).Message; got != c.message {
				t.Fatalf(`"Show code": %q, want %q`, got, c.message)
			}
			d.wantChanged(t, "prepare")
			unchanged(`after "Show code"`)

			// "Go back to Wi-Fi" is the way out.
			if v := d.ownDo(t, "off"); v.State != "off" || !v.Remove || v.Tag != tag || v.Message != "" {
				t.Fatalf("off: %+v", v)
			}
			if _, err := os.Stat(stored); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("%s after off: %v", certificateName, err)
			}
			wantClosed(t, "after off, the encrypted port", d.tlsPort)
			if got := d.devices(t); len(got) != 0 {
				t.Fatalf("devices after off: %+v", got)
			}
			// offer checks that the address is the plain one.
			p := d.pair(t)
			wantUnpaired(t, old)
			if status, data := send(t, d.client, "GET", d.phoneURL("/"), nil, nil); status != http.StatusOK {
				t.Fatalf("the plain page: %d %.80s", status, data)
			}
			if answer := p.press(t, newRID(), calendarKey, false); answer.Status != "ok" {
				t.Fatalf("press over Wi-Fi: %+v", answer)
			}
		})
	}
}

// TestOwnAndTailscale: only one kind of connection is on or being set up.
func TestOwnAndTailscale(t *testing.T) {
	logTime(t)
	ts := newTailscale(t)
	d := startDeck(t, "-tailscale", ts.bin)

	// noChange checks that the stand-in was only ever asked, not told.
	noChange := func(when string) {
		t.Helper()
		if got := ts.read(t, "rules"); got != "{}" {
			t.Fatalf("%s: rules %s", when, got)
		}
		for _, call := range ts.calls(t) {
			if call != callStatus && call != callRules {
				t.Fatalf("%s: the stand-in was given %s", when, call)
			}
		}
	}
	refusedPrivate := func(when, state string) {
		t.Helper()
		if v := d.setPrivate(t, true); v.On || v.Message != msgOtherConnection {
			t.Fatalf("%s, Make private: %+v", when, v)
		}
		noChange(when)
		if d.system(t).Private {
			t.Fatalf("%s: the system says private", when)
		}
		if v := d.ownState(t); v.State != state {
			t.Fatalf("%s: own certificate %+v, want state %s", when, v, state)
		}
	}

	d.ownDo(t, "prepare")
	info, authority := d.about(t)
	refusedPrivate("during a setup", "setup")
	client := trusting(t, authority)
	if status, data := send(t, client, "GET", info.Check, nil, nil); status != http.StatusOK {
		t.Fatalf("check: %d %s", status, data)
	}
	if v := d.ownDo(t, "switch"); v.State != "on" {
		t.Fatalf("switch: %+v", v)
	}
	refusedPrivate("with the mode on", "on")

	// The other way round.
	d.ownDo(t, "off")
	d.ownDo(t, "dismiss")
	d.goPrivate(t)
	rules := ts.read(t, "rules")
	if v := d.ownDo(t, "prepare"); v.State != "off" || v.Message != msgOtherConnection || v.Setup != nil ||
		v.Tag != "" || v.Fingerprint != "" {
		t.Fatalf("prepare with Tailscale on: %+v", v)
	}
	wantClosed(t, "the encrypted port", d.tlsPort)
	wantClosed(t, "the setup port", d.setupPort)
	if v := d.privateState(t); !v.On || v.State != "on" || ts.read(t, "rules") != rules {
		t.Fatalf("Tailscale afterwards: %+v", v)
	}
}
