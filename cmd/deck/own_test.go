package main

// The own certificate mode. Every certificate and key here is made by the
// running test, in memory or in its temporary folder. Nothing listens beyond this
// computer: the whole program runs with -lan=off, and the rig's listener only
// ever listens on loopback. A client trusts the test's own authority through its
// RootCAs; one place turns verification off, to show what rule 30 is not.

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/auth"
	"deck/internal/cert"
	"deck/internal/httpd"
	"deck/internal/hub"
	"deck/internal/model"
	"deck/internal/platform/fake"
	"deck/internal/store"
	"deck/internal/tailnet"
	"deck/web"
)

const (
	ownName  = "macbook.local" // of the made-up system
	homeAddr = "192.168.0.10"  // of the rig's computer
	awayAddr = "10.1.2.3"

	certificateFile = "certificate.json"
)

func addrList(list ...string) (addrs []netip.Addr) {
	for _, a := range list {
		addrs = append(addrs, netip.MustParseAddr(a))
	}
	return addrs
}

// listening reports whether something takes connections on the port of this
// computer.
func listening(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(loopback, strconv.Itoa(port)), patience)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func wantListening(t *testing.T, what string, port int, want bool) {
	t.Helper()
	if got := listening(port); got != want {
		t.Errorf("%s: listening %v, want %v", what, got, want)
	}
}

// block makes a file impossible to write or remove. The function it returns
// takes the obstacle away again and puts back what was there.
func block(t *testing.T, path string) func() {
	t.Helper()
	aside := path + ".aside"
	had := os.Rename(path, aside) == nil
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if had {
			if err := os.Rename(aside, path); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func makeCert(t *testing.T, addr string, at time.Time) cert.Made {
	t.Helper()
	made, err := cert.Make(ownName, netip.MustParseAddr(addr), at)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// ownListen records which address and port are asked for, and only ever listens
// on this computer.
type ownListen struct {
	mu     sync.Mutex
	asked  []string
	refuse map[int]error
}

func (f *ownListen) listen(host string, port int) (net.Listener, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, net.JoinHostPort(host, strconv.Itoa(port)))
	if err := f.refuse[port]; err != nil {
		return nil, err
	}
	return listen(loopback, port)
}

// since returns what was asked for after the first n times.
func (f *ownListen) since(n int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked[n:])
}

func (f *ownListen) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

// ownRig is the mode with a store, a hub and ports, a computer whose addresses
// and clock the test sets, and phones that are paired and have a stream.
type ownRig struct {
	t       *testing.T
	dir     string
	store   *store.Store
	hub     *hub.Hub
	ports   *ownListen
	log     *syncBuffer
	phone   *phonePort
	own     *ownConn
	streams int

	port, tlsPort, setupPort int

	mu    sync.Mutex
	addrs []netip.Addr
	later time.Duration // what the clock is ahead
}

func newOwnRig(t *testing.T, phones int) *ownRig {
	t.Helper()
	r := &ownRig{
		t:         t,
		dir:       t.TempDir(),
		hub:       hub.New(),
		ports:     &ownListen{refuse: map[int]error{}},
		log:       &syncBuffer{},
		port:      freePort(t),
		tlsPort:   freePort(t),
		setupPort: freePort(t),
		addrs:     addrList(homeAddr),
	}
	t.Cleanup(r.hub.Close)
	t.Cleanup(r.end)
	var err error
	if r.store, err = store.Open(r.dir); err != nil {
		t.Fatal(err)
	}
	r.pair(phones)
	r.build()
	r.phone.start(phones > 0)
	return r
}

// end closes all three ports, as the end of the program does.
func (r *ownRig) end() {
	if r.phone == nil {
		return
	}
	for _, p := range []*ownPort{r.own.encrypted, r.own.page} {
		if p != nil {
			p.close()
		}
	}
	for _, s := range r.own.stop() {
		s.Close()
	}
	if r.phone.listener != nil {
		r.phone.listener.Close()
	}
	r.phone.server.Close()
}

// build makes the plain port and the mode from what is stored, in place of what
// was there.
func (r *ownRig) build() {
	r.end()
	log := slog.New(slog.NewTextHandler(r.log, nil))
	r.phone = &phonePort{
		server:  httpd.NewServer(http.NotFoundHandler()),
		lan:     true,
		port:    r.port,
		addrs:   r.here,
		listen:  r.ports.listen,
		blocked: func(int, error) {},
		log:     log,
	}
	r.own = &ownConn{
		store:     r.store,
		hub:       r.hub,
		phone:     r.phone,
		log:       log,
		lan:       true,
		addrs:     r.here,
		name:      func() string { return ownName },
		listen:    r.ports.listen,
		now:       r.now,
		blocked:   func(int, error) {},
		tlsPort:   r.tlsPort,
		setupPort: r.setupPort,
	}
	if _, on, _ := r.store.Certificate(); on {
		r.phone.kind, r.phone.closed = kindOwn, true
	}
	r.own.load()
	r.own.phoneHandler = http.NotFoundHandler()
	r.own.setupHandler = httpd.NewSetup(httpd.Deps{
		Store: r.store, Platform: fake.New(), Static: web.FS, Own: r.own, Log: log,
	})
}

func (r *ownRig) here() []netip.Addr {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.addrs)
}

func (r *ownRig) move(addrs ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addrs = addrList(addrs...)
}

func (r *ownRig) now() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Now().Add(r.later)
}

func (r *ownRig) wait(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.later += d
}

// pair adds phones, each with a stream.
func (r *ownRig) pair(phones int) {
	r.t.Helper()
	for i := range phones {
		id := "d_" + strconv.Itoa(i)
		if err := r.store.PutDevice(model.Device{ID: id, Name: id, Key: "a2V5"}); err != nil {
			r.t.Fatal(err)
		}
		if _, err := r.hub.Subscribe(id); err != nil {
			r.t.Fatal(err)
		}
	}
	r.streams = phones
}

func (r *ownRig) wantPhones(kept bool) {
	r.t.Helper()
	want := 0
	if kept {
		want = r.streams
	}
	if n := len(r.store.Devices()); n != want {
		r.t.Errorf("%d phones, want %d", n, want)
	}
	if n := r.hub.Phones(); n != want {
		r.t.Errorf("%d streams, want %d", n, want)
	}
}

// do carries out an action that fits the state.
func (r *ownRig) do(do string) model.OwnView {
	r.t.Helper()
	view, err := r.own.Do(do)
	if err != nil {
		r.t.Errorf("%s: %v", do, err)
	}
	return view
}

// refused asks for an action that does not fit the state.
func (r *ownRig) refused(do string) {
	r.t.Helper()
	before := r.own.View()
	if _, err := r.own.Do(do); !errors.Is(err, errNotFit) {
		r.t.Errorf("%s in state %s: %v, want a refusal", do, before.State, err)
	}
	if after := r.own.View(); after.State != before.State || (after.Setup == nil) != (before.Setup == nil) {
		r.t.Errorf("%s: a refused action changed %s into %s", do, before.State, after.State)
	}
}

// see is a phone that trusts the certificate, asking in the present window.
func (r *ownRig) see() {
	r.t.Helper()
	_, _, id, _, ok := r.own.Setup()
	if !ok {
		r.t.Fatal("the setup page is not open")
	}
	r.own.Seen(id)
}

// switchOn sets the mode up and switches to it.
func (r *ownRig) switchOn() {
	r.t.Helper()
	r.do("prepare")
	r.see()
	if view := r.do("switch"); view.State != stateOn || view.Message != "" {
		r.t.Fatalf("not switched: %+v", view)
	}
}

func (r *ownRig) wantState(want string) model.OwnView {
	r.t.Helper()
	view := r.own.View()
	if view.State != want {
		r.t.Errorf("state %q, want %q", view.State, want)
	}
	return view
}

// wantPorts checks which of the three ports take connections.
func (r *ownRig) wantPorts(what string, plain, encrypted, page bool) {
	r.t.Helper()
	wantListening(r.t, what+", plain port", r.port, plain)
	wantListening(r.t, what+", certificate port", r.tlsPort, encrypted)
	wantListening(r.t, what+", setup port", r.setupPort, page)
}

// private is the private connection over the same plain port.
func (r *ownRig) private(ts *fakeTailscale) *privateConn {
	ctx, end := context.WithCancel(context.Background())
	p := &privateConn{
		store:     r.store,
		hub:       r.hub,
		phone:     r.phone,
		adminPort: testAdminPort,
		find:      func() tailscaleCLI { return ts },
		log:       slog.New(slog.NewTextHandler(r.log, nil)),
		ctx:       ctx,
		workers:   &sync.WaitGroup{},
		mu:        make(chan struct{}, 1),
	}
	r.t.Cleanup(func() {
		end()
		p.workers.Wait()
	})
	return p
}

// filled says which parts of a view that a certificate fills are there.
func filled(v model.OwnView) []bool {
	return []bool{v.Host != "", v.Network != "", v.Tag != "", v.Fingerprint != "", v.Ends != 0}
}

// ownAgent is the whole program with its own two further ports, and the editor
// signed in.
type ownAgent struct {
	*agent
	token              string
	tlsPort, setupPort int
}

func ownFlags(t *testing.T) (flags []string, tlsPort, setupPort int) {
	tlsPort, setupPort = freePort(t), freePort(t)
	return []string{"-tls-port", strconv.Itoa(tlsPort), "-setup-port", strconv.Itoa(setupPort)}, tlsPort, setupPort
}

func startOwn(t *testing.T, data string, extra ...string) *ownAgent {
	t.Helper()
	flags, tlsPort, setupPort := ownFlags(t)
	g := startAgentIn(t, data, append(flags, extra...)...)
	return &ownAgent{agent: g, token: editorToken(t, g), tlsPort: tlsPort, setupPort: setupPort}
}

func (g *ownAgent) view() model.OwnView {
	g.t.Helper()
	return get[model.OwnView](g.t, g.editor, g.token, "/admin/own")
}

// post asks for an action and returns the status and body.
func (g *ownAgent) post(do string) (int, []byte) {
	g.t.Helper()
	return call(g.t, http.MethodPost, g.editor+"/admin/own", `{"do":"`+do+`"}`, "Authorization", "Bearer "+g.token)
}

func (g *ownAgent) do(do string) model.OwnView {
	g.t.Helper()
	status, data := g.post(do)
	if status != http.StatusOK {
		g.t.Fatalf("%s: %d %s", do, status, data)
	}
	var view model.OwnView
	decodeInto(g.t, data, &view)
	return view
}

func (g *ownAgent) wantConflict(do string) {
	g.t.Helper()
	status, data := g.post(do)
	if status != http.StatusConflict || !strings.Contains(string(data), "Changed in another window") {
		g.t.Errorf("%s: %d %s, want 409", do, status, data)
	}
}

func (g *ownAgent) devices() int {
	g.t.Helper()
	return len(get[[]model.DeviceView](g.t, g.editor, g.token, "/admin/devices"))
}

func (g *ownAgent) logged() string {
	g.t.Helper()
	log, err := os.ReadFile(filepath.Join(g.data, "logs", "afterf12.log"))
	if err != nil {
		g.t.Fatal(err)
	}
	return string(log) + g.stderr.String()
}

// about is what the open setup page is told, and the certificate it offers.
func (g *ownAgent) about(view model.OwnView) (model.SetupInfo, []byte) {
	g.t.Helper()
	if view.Setup == nil {
		g.t.Fatalf("no setup page: %+v", view)
	}
	status, data := call(g.t, http.MethodGet, view.Setup.URL+"about", "")
	var info model.SetupInfo
	if status != http.StatusOK || json.Unmarshal(data, &info) != nil {
		g.t.Fatalf("about: %d %s", status, data)
	}
	status, authority := call(g.t, http.MethodGet, view.Setup.URL+info.File, "")
	if status != http.StatusOK {
		g.t.Fatalf("certificate: %d", status)
	}
	return info, authority
}

// trusting is a client that trusts the authority, and nothing else.
func trusting(t *testing.T, authority []byte) *http.Client {
	t.Helper()
	parsed, err := x509.ParseCertificate(authority)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	return tlsClient(t, &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13})
}

func tlsClient(t *testing.T, config *tls.Config) *http.Client {
	transport := &http.Transport{TLSClientConfig: config}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: patience}
}

// send makes one request with a client and returns the status and body.
func send(t *testing.T, c *http.Client, method, url, body string, header ...string) (int, []byte) {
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
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

// trust sets the mode up as far as a phone that accepts the certificate, and
// returns that phone's client, the authority and what the page was told.
func (g *ownAgent) trust(view model.OwnView) (*http.Client, []byte, model.SetupInfo) {
	g.t.Helper()
	info, authority := g.about(view)
	client := trusting(g.t, authority)
	if status, data := send(g.t, client, http.MethodGet, info.Check, ""); status != http.StatusOK {
		g.t.Fatalf("check: %d %s", status, data)
	}
	return client, authority, info
}

// pairSecurely scans a code, as a phone that trusts the certificate would.
func (g *ownAgent) pairSecurely(client *http.Client) phone {
	g.t.Helper()
	offer := pairOffer(g.t, g.agent, g.token)
	base, fragment, _ := strings.Cut(offer.URL, "/#p=")
	if want := "https://127.0.0.1:" + strconv.Itoa(g.tlsPort); base != want {
		g.t.Fatalf("pair address %q, want %q", base, want)
	}
	id, secretText, _ := strings.Cut(fragment, ".")
	secret, err := base64.RawURLEncoding.DecodeString(secretText)
	if err != nil {
		g.t.Fatal(err)
	}
	body := mustJSON(g.t, model.PairRequest{PairID: id, Name: "Secure phone"})
	status, data := send(g.t, client, http.MethodPost, base+"/api/pair", body,
		"X-Deck-Auth", signature(id, secret, http.MethodPost, "/api/pair", body), "Origin", base)
	var answer model.PairResponse
	if status != http.StatusOK || json.Unmarshal(data, &answer) != nil {
		g.t.Fatalf("pair: %d %s", status, data)
	}
	return phone{base: base, id: answer.DeviceID, key: auth.DeviceKey(secret, answer.DeviceID)}
}

// secureStream opens the live stream of a phone over TLS.
func secureStream(t *testing.T, client *http.Client, p phone) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", signature(p.id, p.key, http.MethodGet, "/api/events", ""))
	resp, err := (&http.Client{Transport: client.Transport}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream: %d", resp.StatusCode)
	}
	s := &stream{close: cancel, ended: make(chan struct{})}
	go func() {
		defer close(s.ended)
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body) // until the stream ends
	}()
	return s
}

func wantEnded(t *testing.T, what string, s *stream) {
	t.Helper()
	select {
	case <-s.ended:
	case <-time.After(patience):
		t.Errorf("%s: the stream stayed open", what)
	}
}

// prepared is a data folder with a certificate and, if paired, one phone.
func prepared(t *testing.T, made cert.Made, paired bool) string {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCertificate(store.Certificate(made)); err != nil {
		t.Fatal(err)
	}
	if paired {
		if err := s.PutDevice(model.Device{ID: "d_kept", Name: "Kept", Key: "a2V5"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Rule 22 for this mode; TestRule22 runs it. Switching in either direction leaves
// no paired phone, ends its stream, and every old key gets 401.
func rule22Own(t *testing.T) {
	g := startOwn(t, t.TempDir())
	wifi := pairPhone(t, g.editor, g.token)
	before := wifi.stream(t)
	event(t, before, model.EvState, func(model.State) bool { return true })

	// Wi-Fi goes on during the setup.
	view := g.do("prepare")
	wifi.press(t, "k_volup")
	client, _, _ := g.trust(view)
	if n := g.devices(); n != 1 {
		t.Fatalf("%d phones before the switch", n)
	}

	if view := g.do("switch"); view.State != stateOn || view.Message != "" {
		t.Fatalf("switched: %+v", view)
	}
	wantEnded(t, "switching", before)
	if n := g.devices(); n != 0 {
		t.Errorf("%d phones after the switch", n)
	}
	press := func(base string, p phone) int {
		t.Helper()
		status, _ := send(t, client, http.MethodPost, base+"/api/press", volumeUp, signedPress(p)...)
		return status
	}
	secure := "https://127.0.0.1:" + strconv.Itoa(g.tlsPort)
	if status := press(secure, wifi); status != http.StatusUnauthorized {
		t.Errorf("the old key: %d", status)
	}

	own := g.pairSecurely(client)
	after := secureStream(t, client, own)
	if status := press(secure, own); status != http.StatusOK {
		t.Fatalf("press: %d", status)
	}

	if view := g.do("off"); view.State != stateOff || view.Message != "" || !view.Remove {
		t.Fatalf("off: %+v", view)
	}
	wantEnded(t, "going back", after)
	if n := g.devices(); n != 0 {
		t.Errorf("%d phones after going back", n)
	}
	wantListening(t, "the certificate port after off", g.tlsPort, false)
	// The plain port opens only when the next code is shown.
	wantListening(t, "the plain port after off", g.port, false)
	pairOffer(t, g.agent, g.token)
	for _, old := range []phone{wifi, own} {
		if status, data := call(t, http.MethodPost, g.phoneURL+"/api/press", volumeUp, signedPress(old)...); status != http.StatusUnauthorized {
			t.Errorf("an old key: %d %s", status, data)
		}
	}
}

// keyFinder looks for the private key of the authority in whatever form bytes
// might hold it, and returns every private key it can parse, each one once.
func keyFinder(t *testing.T, authority *ecdsa.PublicKey, data []byte) (keys []*ecdsa.PrivateKey, theAuthority bool) {
	t.Helper()
	public, err := authority.ECDH()
	if err != nil {
		t.Fatal(err)
	}
	try := func(der []byte) {
		var parsed any
		if k, err := x509.ParsePKCS8PrivateKey(der); err == nil {
			parsed = k
		} else if k, err := x509.ParseECPrivateKey(der); err == nil {
			parsed = k
		}
		if key, ok := parsed.(*ecdsa.PrivateKey); ok {
			// The same key found in two forms is one key.
			if !slices.ContainsFunc(keys, func(k *ecdsa.PrivateKey) bool { return k.PublicKey.Equal(&key.PublicKey) }) {
				keys = append(keys, key)
			}
			theAuthority = theAuthority || key.PublicKey.Equal(authority)
		}
		// The private number alone.
		if number, err := ecdh.P256().NewPrivateKey(der); err == nil && number.PublicKey().Equal(public) {
			theAuthority = true
		}
	}
	try(data)
	for _, run := range regexp.MustCompile(`[A-Za-z0-9+/_-]{40,}={0,2}`).FindAll(data, -1) {
		text := strings.TrimRight(string(run), "=")
		for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			if der, err := encoding.DecodeString(text); err == nil {
				try(der)
			}
		}
		if der, err := hex.DecodeString(text); err == nil {
			try(der)
		}
	}
	return keys, theAuthority
}

// A key whose base64 text has neither "+" nor "/" is decoded alike by both
// alphabets. Random keys are like that now and then, so one is picked here.
func TestKeyFinder(t *testing.T) {
	generate := func() *ecdsa.PrivateKey {
		t.Helper()
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	var key *ecdsa.PrivateKey
	var text string
	for tries := 0; key == nil; tries++ {
		if tries == 100_000 {
			t.Fatal("no key without + and / in its text")
		}
		candidate := generate()
		der, err := x509.MarshalPKCS8PrivateKey(candidate)
		if err != nil {
			t.Fatal(err)
		}
		if encoded := base64.StdEncoding.EncodeToString(der); !strings.ContainsAny(encoded, "+/") {
			key, text = candidate, encoded
		}
	}
	data := []byte(mustJSON(t, map[string]string{"key": text}))

	for name, c := range map[string]struct {
		authority    *ecdsa.PublicKey
		theAuthority bool
	}{
		"another authority":   {&generate().PublicKey, false},
		"the authority's own": {&key.PublicKey, true},
	} {
		keys, theAuthority := keyFinder(t, c.authority, data)
		if len(keys) != 1 || !keys[0].PublicKey.Equal(&key.PublicKey) || theAuthority != c.theAuthority {
			t.Errorf("%s: %d keys, the authority's among them: %v", name, len(keys), theAuthority)
		}
	}
}

// byChance is what of a log could hold the four characters of a tag by chance:
// the time, the level, port numbers, addresses and device IDs.
var byChance = regexp.MustCompile(`\b(time|level|port|editor|address|device)=\S+`)

// holdsTag reports whether a log holds the tag, outside those.
func holdsTag(log, tag string) bool {
	return strings.Contains(byChance.ReplaceAllString(log, ""), tag)
}

// Rule 23, the program's part: the authority's private key is in no file, log or
// answer. What the program keeps is the server's key alone, in one file that only
// the user may read, and nothing of the mode reaches the log.
func TestRule23(t *testing.T) {
	g := startOwn(t, t.TempDir())
	answers := &strings.Builder{}
	keep := func(method, url, body string, header ...string) {
		t.Helper()
		_, data := call(t, method, url, body, header...)
		answers.Write(data)
		answers.WriteByte('\n')
	}
	bearer := []string{"Authorization", "Bearer " + g.token}

	view := g.do("prepare")
	client, authority, info := g.trust(view)
	if _, err := os.Stat(filepath.Join(g.data, certificateFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a certificate is stored before the switch: %v", err)
	}
	for _, path := range []string{"", "about", info.File} {
		keep(http.MethodGet, view.Setup.URL+path, "")
	}
	keep(http.MethodGet, g.editor+"/admin/own", "", bearer...)
	on := g.do("switch")
	p := g.pairSecurely(client)
	if status, _ := send(t, client, http.MethodPost, p.base+"/api/press", volumeUp, signedPress(p)...); status != http.StatusOK {
		t.Errorf("press: %d", status)
	}
	again := g.do("open")
	for _, path := range []string{"", "about", info.File} {
		keep(http.MethodGet, again.Setup.URL+path, "")
	}
	for _, path := range []string{"/admin/own", "/admin/system", "/admin/config", "/admin/devices"} {
		keep(http.MethodGet, g.editor+path, "", bearer...)
	}
	for _, path := range []string{"/", "/ping", "/certificate.json", "/about"} {
		_, data := send(t, client, http.MethodGet, p.base+path, "")
		answers.Write(data)
	}

	parsed, err := x509.ParseCertificate(authority)
	if err != nil {
		t.Fatal(err)
	}
	public := parsed.PublicKey.(*ecdsa.PublicKey)
	if on.Fingerprint != cert.Fingerprint(authority) {
		t.Errorf("fingerprint %q is not the authority's", on.Fingerprint)
	}

	// The one file with a key holds the server's, and exactly these fields.
	data, err := os.ReadFile(filepath.Join(g.data, certificateFile))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	decodeInto(t, data, &fields)
	var names []string
	for name := range fields {
		names = append(names, name)
	}
	slices.Sort(names)
	if want := []string{"authority", "ends", "host", "key", "network", "server", "tag", "version"}; !slices.Equal(names, want) {
		t.Errorf("fields %v, want %v", names, want)
	}
	if info, err := os.Stat(filepath.Join(g.data, certificateFile)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("who may read it: %v, %v", info.Mode(), err)
	}
	var stored store.Certificate
	decodeInto(t, data, &stored)
	server, err := x509.ParseCertificate(stored.Server)
	if err != nil {
		t.Fatal(err)
	}
	keys, theAuthority := keyFinder(t, public, data)
	if theAuthority || len(keys) != 1 || !keys[0].PublicKey.Equal(server.PublicKey) {
		t.Errorf("certificate.json: %d keys, the authority's among them: %v", len(keys), theAuthority)
	}

	g.do("done")
	log := g.logged()
	g.end()
	err = filepath.WalkDir(g.data, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		keys, theAuthority := keyFinder(t, public, content)
		if theAuthority {
			t.Errorf("%s holds the authority's key", d.Name())
		}
		if d.Name() != certificateFile && (len(keys) != 0 || strings.Contains(string(content), "PRIVATE KEY")) {
			t.Errorf("%s holds a private key", d.Name())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for what, text := range map[string]string{"an answer": answers.String(), "the log": log} {
		keys, theAuthority := keyFinder(t, public, []byte(text))
		if theAuthority || len(keys) != 0 || strings.Contains(text, "PRIVATE KEY") ||
			strings.Contains(text, base64.StdEncoding.EncodeToString(stored.Key)) {
			t.Errorf("%s holds a private key", what)
		}
	}

	// Rule 32 for the program's lines: no tag, name, fingerprint or address.
	for _, want := range []string{"certificate port open", "setup page open", "own certificate on", "phone paired"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q", want)
		}
	}
	for what, secret := range map[string]string{
		"the name": "macbook", "the fingerprint": on.Fingerprint,
		"the certificate port's address": ":" + strconv.Itoa(g.tlsPort),
		"the setup port's address":       ":" + strconv.Itoa(g.setupPort),
		"an address":                     "https://",
	} {
		if secret == "" || strings.Contains(log, secret) {
			t.Errorf("the log holds %s:\n%s", what, log)
		}
	}
	if on.Tag == "" || holdsTag(log, on.Tag) {
		t.Errorf("the log holds the tag:\n%s", log)
	}
}

// Rule 26: while the mode is on the plain port is not listening, and a connection
// opened earlier gets 403 for every request.
func TestRule26(t *testing.T) {
	g := startOwn(t, t.TempDir())
	p := pairPhone(t, g.editor, g.token)

	var mu sync.Mutex
	dials := 0
	transport := &http.Transport{
		MaxConnsPerHost: 1,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			mu.Lock()
			dials++
			mu.Unlock()
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}
	defer transport.CloseIdleConnections()
	old := &http.Client{Transport: transport, Timeout: patience}
	if status, _ := send(t, old, http.MethodGet, g.phoneURL+"/ping", ""); status != http.StatusOK {
		t.Fatalf("before: %d", status)
	}

	g.trust(g.do("prepare"))
	wantListening(t, "during the setup", g.port, true)
	g.do("switch")

	ask := func(what string) {
		t.Helper()
		wantListening(t, what, g.port, false)
		for _, r := range []struct{ method, path, body string }{
			{"GET", "/ping", ""}, {"GET", "/", ""}, {"GET", "/api/events", ""}, {"POST", "/api/press", volumeUp},
			{"POST", "/api/pair", "{}"}, {"GET", "/s/phone/app.js", ""},
		} {
			status, data := send(t, old, r.method, g.phoneURL+r.path, r.body,
				"X-Deck-Auth", signature(p.id, p.key, r.method, r.path, r.body))
			if status != http.StatusForbidden || !strings.Contains(string(data), "This address isn't allowed") {
				t.Errorf("%s: %s %s: %d %s", what, r.method, r.path, status, data)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if dials != 1 {
			t.Errorf("%s: %d connections, want the old one only", what, dials)
		}
	}
	ask("after the switch")

	// Nothing the editor does opens it again.
	if offer := pairOffer(t, g.agent, g.token); !strings.HasPrefix(offer.URL, "https://") {
		t.Errorf("pair address %q", offer.URL)
	}
	g.do("open")
	g.do("done")
	ask("after Show code and another setup")
	g.end()

	// Nor does a restart.
	again := startAgain(t, g.agent)
	wantListening(t, "after a restart", g.port, false)
	wantListening(t, "the certificate port without a paired phone", g.tlsPort, false)
	token := editorToken(t, again)
	if view := get[model.OwnView](t, again.editor, token, "/admin/own"); view.State != stateOn {
		t.Errorf("after a restart: %+v", view)
	}
}

// Rule 28: a damaged file, ended certificate, other network or taken port never
// opens a plain port or removes the mode.
func TestRule28(t *testing.T) {
	now := time.Now()
	for name, c := range map[string]struct {
		made      func(t *testing.T) cert.Made
		damage    string // written over certificate.json
		taken     bool   // another program has the certificate port
		state     string
		code      int    // what Show code answers
		message   string // with this
		encrypted bool   // the certificate port listens after the start
	}{
		"damaged file": {damage: "{\"version\":1,", state: stateBroken,
			code: 422, message: "The certificate can't be used"},
		"ended certificate": {made: func(t *testing.T) cert.Made { return makeCert(t, loopback, now.Add(-900*24*time.Hour)) },
			state: stateEnded, code: 422, message: "The certificate has ended", encrypted: true},
		"other network": {made: func(t *testing.T) cert.Made { return makeCert(t, awayAddr, now) },
			state: stateMoved, code: 422, message: "The certificate was made for another network", encrypted: true},
		"taken port": {taken: true, state: stateOn, code: 500, message: "Can't listen on the network"},
	} {
		t.Run(name, func(t *testing.T) {
			if c.made == nil {
				c.made = func(t *testing.T) cert.Made { return makeCert(t, loopback, now) }
			}
			data := prepared(t, c.made(t), true)
			file := filepath.Join(data, certificateFile)
			if c.damage != "" {
				if err := os.WriteFile(file, []byte(c.damage), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			flags, tlsPort, _ := ownFlags(t)
			if c.taken {
				other, err := listen(loopback, tlsPort)
				if err != nil {
					t.Fatal(err)
				}
				defer other.Close()
			}
			agent := startAgentIn(t, data, flags...)
			g := &ownAgent{agent: agent, token: editorToken(t, agent), tlsPort: tlsPort}

			check := func(what string) {
				t.Helper()
				wantListening(t, what+", the plain port", g.port, false)
				if now, err := os.ReadFile(file); err != nil || string(now) != string(before) {
					t.Errorf("%s: certificate.json changed or gone: %v", what, err)
				}
				if view := g.view(); view.State != c.state {
					t.Errorf("%s: state %q", what, view.State)
				}
				if !get[model.SystemInfo](t, g.editor, g.token, "/admin/system").Own {
					t.Errorf("%s: the system does not say own", what)
				}
			}
			check("at the start")
			if !c.taken {
				wantListening(t, "the certificate port", tlsPort, c.encrypted)
			}
			status, answer := call(t, http.MethodPost, g.editor+"/admin/pair", "", "Authorization", "Bearer "+g.token)
			if status != c.code || !strings.Contains(string(answer), c.message) {
				t.Errorf("show code: %d %s", status, answer)
			}
			check("after Show code")
			g.wantConflict("prepare")
			g.wantConflict("switch")
			g.wantConflict("cancel")
			if c.state != stateOn {
				g.wantConflict("open")
				g.wantConflict("done")
			} else {
				taken := "Port " + strconv.Itoa(tlsPort) + " is in use"
				if view := g.do("open"); view.Message != taken || view.Setup != nil {
					t.Errorf("open: %+v", view)
				}
				if !strings.Contains(g.logged(), "certificate port not opened") {
					t.Error("no log line")
				}
			}
			check("after the actions")

			// Only the user's "Go back to Wi-Fi" leaves the mode.
			if view := g.do("off"); view.State != stateOff || view.Message != "" || !view.Remove {
				t.Errorf("off: %+v", view)
			}
			if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("after off: %v", err)
			}
			wantListening(t, "after off, before a code", g.port, false)
			pairOffer(t, g.agent, g.token)
			wantListening(t, "after off and a code", g.port, true)
		})
	}

	// A file of a newer version stops the program before anything is opened.
	t.Run("newer version", func(t *testing.T) {
		data := prepared(t, makeCert(t, loopback, now), true)
		file := filepath.Join(data, certificateFile)
		if err := os.WriteFile(file, []byte(`{"version":2}`), 0o600); err != nil {
			t.Fatal(err)
		}
		ownHome(t)
		flags, tlsPort, setupPort := ownFlags(t)
		port := freePort(t)
		args := append([]string{"-dev", "-fake", "-lan=off", "-data", data,
			"-port", strconv.Itoa(port), "-admin-port", strconv.Itoa(freePort(t))}, flags...)
		if code := run(t.Context(), args, &syncBuffer{}, &syncBuffer{}); code != 1 {
			t.Errorf("exit %d", code)
		}
		for _, p := range []int{port, tlsPort, setupPort} {
			wantListening(t, "a newer file", p, false)
		}
		if now, err := os.ReadFile(file); err != nil || string(now) != `{"version":2}` {
			t.Errorf("the file: %q, %v", now, err)
		}
	})
}

// Rule 29: only one kind is active or being set up, and starting another is
// refused.
func TestRule29(t *testing.T) {
	ts := func() *fakeTailscale {
		return &fakeTailscale{info: fakeInfo()}
	}
	refusedPrepare := func(t *testing.T, r *ownRig, when string) {
		t.Helper()
		asked := r.ports.count()
		view := r.do("prepare")
		if view.State != stateOff || view.Message != msgOtherConnection || view.Setup != nil {
			t.Errorf("%s: %+v", when, view)
		}
		if opened := r.ports.since(asked); len(opened) != 0 {
			t.Errorf("%s: listened on %v", when, opened)
		}
		if r.own.Covers(ownName) || r.own.Current() != "" || r.own.Known() {
			t.Errorf("%s: a certificate was made", when)
		}
	}
	change := func(p *privateConn, on bool) model.PrivateView {
		p.Set(on)
		p.workers.Wait()
		return p.View(context.Background())
	}

	t.Run("Tailscale being turned on, on, and being turned off", func(t *testing.T) {
		r := newOwnRig(t, 0)
		fakeTS := ts()
		p := r.private(fakeTS)
		release := make(chan struct{})
		reached := make(chan struct{})
		hold := func() {
			reached <- struct{}{}
			<-release
		}

		fakeTS.onOn = hold
		p.Set(true)
		// Refused from the moment the change is asked for.
		refusedPrepare(t, r, "asked for")
		<-reached
		refusedPrepare(t, r, "being turned on")
		release <- struct{}{}
		p.workers.Wait()
		refusedPrepare(t, r, "on")
		r.refused("off")

		fakeTS.onOff = hold
		p.Set(false)
		<-reached
		refusedPrepare(t, r, "being turned off")
		release <- struct{}{}
		p.workers.Wait()
		if view := r.do("prepare"); view.State != stateSetup || view.Message != "" {
			t.Errorf("once it is off: %+v", view)
		}
	})

	t.Run("a leftover rule being removed", func(t *testing.T) {
		r := newOwnRig(t, 0)
		fakeTS := ts()
		if err := r.store.SetPrivateRule(&store.PrivateRule{Name: tailName, Port: r.port}); err != nil {
			t.Fatal(err)
		}
		fakeTS.serving, fakeTS.target = tailName, r.port
		p := r.private(fakeTS)
		release, reached := make(chan struct{}), make(chan struct{})
		fakeTS.onOff = func() {
			reached <- struct{}{}
			<-release
		}
		p.Set(false)
		<-reached
		refusedPrepare(t, r, "cleaning up")
		release <- struct{}{}
		p.workers.Wait()
		r.do("prepare")
		r.wantState(stateSetup)
	})

	t.Run("a change that ends off gives the connection up", func(t *testing.T) {
		r := newOwnRig(t, 0)
		fakeTS := ts()
		fakeTS.onErr = errTest
		p := r.private(fakeTS)
		if view := change(p, true); view.On {
			t.Fatalf("turned on: %+v", view)
		}
		r.do("prepare")
		r.wantState(stateSetup)
	})

	t.Run("a setup that ends gives the connection up", func(t *testing.T) {
		r := newOwnRig(t, 0)
		r.ports.refuse[r.setupPort] = errTest
		if view := r.do("prepare"); view.State != stateOff || view.Message == "" {
			t.Fatalf("prepare: %+v", view)
		}
		delete(r.ports.refuse, r.setupPort)
		if view := change(r.private(ts()), true); !view.On || view.Message != "" {
			t.Errorf("Tailscale afterwards: %+v", view)
		}
	})

	for _, state := range []string{stateSetup, stateOn, stateMoved, stateEnded, stateBroken} {
		t.Run("Tailscale refused in "+state, func(t *testing.T) {
			r := newOwnRig(t, 0)
			inState(t, r, state)
			fakeTS := ts()
			p := r.private(fakeTS)
			asked := r.ports.count()
			view := change(p, true)
			if view.On || view.Message != msgOtherConnection || p.Host() != "" {
				t.Errorf("view %+v, host %q", view, p.Host())
			}
			if len(fakeTS.changes) != 0 || len(r.ports.since(asked)) != 0 {
				t.Errorf("Tailscale was told %q, listened on %v", fakeTS.changes, r.ports.since(asked))
			}
			if on, _ := r.store.Private(); on {
				t.Error("stored as on")
			}
			r.wantState(state)
			// A rule left over can still be removed, and the mode stays.
			change(p, false)
			r.wantState(state)

			// Once the certificate is given up, Tailscale can be turned on.
			if state == stateSetup {
				r.do("cancel")
			} else {
				r.do("off")
			}
			if view := change(p, true); !view.On || view.Message != "" {
				t.Errorf("afterwards: %+v", view)
			}
		})
	}
}

// inState brings the rig to a state of the mode.
func inState(t *testing.T, r *ownRig, state string) {
	t.Helper()
	switch state {
	case stateOff:
	case stateSetup:
		r.do("prepare")
	case stateOn:
		r.switchOn()
	case stateMoved:
		r.switchOn()
		r.move(awayAddr)
	case stateEnded:
		r.switchOn()
		r.wait(801 * 24 * time.Hour)
	case stateBroken:
		r.switchOn()
		if err := os.WriteFile(filepath.Join(r.dir, certificateFile), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		r.restart()
	}
	r.wantState(state)
}

// restart reads the data folder again and builds anew.
func (r *ownRig) restart() {
	r.t.Helper()
	var err error
	if r.store, err = store.Open(r.dir); err != nil {
		r.t.Fatal(err)
	}
	r.build()
}

// Rule 30: the switch is refused until a device has completed a TLS request in
// this setup.
func TestRule30(t *testing.T) {
	g := startOwn(t, t.TempDir())
	p := pairPhone(t, g.editor, g.token)
	view := g.do("prepare")
	info, authority := g.about(view)
	base, id, ok := strings.Cut(info.Check, "?setup=")
	if !ok {
		t.Fatalf("check address %q", info.Check)
	}
	client := trusting(t, authority)
	unseen := func(what string) {
		t.Helper()
		if v := g.view(); v.State != stateSetup || v.Setup == nil || v.Setup.Seen {
			t.Errorf("%s: %+v", what, v)
		}
		g.wantConflict("switch")
		if n := g.devices(); n != 1 {
			t.Fatalf("%s: %d phones", what, n)
		}
	}
	unseen("at first")
	if status, _ := send(t, client, http.MethodGet, base, ""); status != http.StatusOK {
		t.Fatal("ping over TLS")
	}
	unseen("a ping that names no setup")
	send(t, client, http.MethodGet, base+"?setup=w_0000000000000000", "")
	unseen("a ping that names another setup")
	call(t, http.MethodGet, g.phoneURL+"/ping?setup="+id, "")
	unseen("a ping without TLS")
	if _, err := trusting(t, makeCert(t, loopback, time.Now()).Authority).Get(info.Check); err == nil {
		t.Error("a device that trusts another authority was answered")
	}
	unseen("a device that does not trust the certificate")

	send(t, client, http.MethodGet, info.Check, "")
	if v := g.view(); v.Setup == nil || !v.Setup.Seen {
		t.Fatalf("after the check: %+v", v)
	}
	// A new window has seen nobody, and the old one's name is of no use.
	view = g.do("open")
	if view.Setup == nil || view.Setup.Seen {
		t.Errorf("opened again: %+v", view)
	}
	send(t, client, http.MethodGet, info.Check, "")
	unseen("the earlier window")

	// This is no security step: a device that ignores certificates satisfies it
	// too. The user's comparison of the fingerprint is the security step.
	fresh, _ := g.about(view)
	careless := tlsClient(t, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13})
	send(t, careless, http.MethodGet, fresh.Check, "")
	if v := g.do("switch"); v.State != stateOn || v.Message != "" {
		t.Errorf("switched: %+v", v)
	}
	if status, _ := send(t, client, http.MethodPost, "https://127.0.0.1:"+strconv.Itoa(g.tlsPort)+"/api/press", volumeUp, signedPress(p)...); status != http.StatusUnauthorized {
		t.Errorf("the old key: %d", status)
	}
}

func TestOneKind(t *testing.T) {
	t.Run("Tailscale first", func(t *testing.T) {
		bin, _ := stubTailscale(t)
		g := startOwn(t, t.TempDir(), "-tailscale", bin)
		if view := private(t, g.agent, g.token, `{"on":true}`); view.State != stateOn {
			t.Fatalf("turned on: %+v", view)
		}
		view := g.do("prepare")
		if view.State != stateOff || view.Message != msgOtherConnection || view.Setup != nil || view.Tag != "" {
			t.Errorf("prepare: %+v", view)
		}
		wantListening(t, "certificate port", g.tlsPort, false)
		wantListening(t, "setup port", g.setupPort, false)
		if view := private(t, g.agent, g.token, ""); !view.On || view.State != stateOn {
			t.Errorf("Tailscale: %+v", view)
		}
	})

	t.Run("own certificate first", func(t *testing.T) {
		bin, rule := stubTailscale(t)
		g := startOwn(t, t.TempDir(), "-tailscale", bin)
		refused := func(state string) {
			t.Helper()
			view := private(t, g.agent, g.token, `{"on":true}`)
			if view.On || view.Message != msgOtherConnection {
				t.Errorf("in %s: %+v", state, view)
			}
			if _, err := os.Stat(rule); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("in %s: a rule was set: %v", state, err)
			}
			if v := g.view(); v.State != state {
				t.Errorf("state %q, want %q", v.State, state)
			}
		}
		g.trust(g.do("prepare"))
		refused(stateSetup)
		g.do("switch")
		refused(stateOn)
		g.do("off")
		if view := private(t, g.agent, g.token, `{"on":true}`); view.State != stateOn || view.Message != "" {
			t.Errorf("after off: %+v", view)
		}
	})
}

func TestBothFiles(t *testing.T) {
	t.Run("the program", func(t *testing.T) {
		bin, _ := stubTailscale(t)
		flags, tlsPort, setupPort := ownFlags(t)
		first := startAgent(t, append(flags, "-tailscale", bin)...)
		token := editorToken(t, first)
		private(t, first, token, `{"on":true}`)
		first.end()

		made := makeCert(t, loopback, time.Now())
		s, err := store.Open(first.data)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetCertificate(store.Certificate(made)); err != nil {
			t.Fatal(err)
		}
		// With a paired phone, the certificate port would open at the start.
		if err := s.PutDevice(model.Device{ID: "d_kept", Name: "Kept", Key: "a2V5"}); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}

		again := startAgain(t, first)
		g := &ownAgent{agent: again, token: editorToken(t, again), tlsPort: tlsPort, setupPort: setupPort}
		again.stderr = &syncBuffer{}
		wantListening(t, "while both are on", tlsPort, false)
		if view := g.view(); view.State != stateOff || view.Remove || view.Tag != "" || view.Fingerprint != "" {
			t.Errorf("view: %+v", view)
		}
		if system := get[model.SystemInfo](t, g.editor, g.token, "/admin/system"); system.Own || !system.Private {
			t.Errorf("system: %+v", system)
		}
		if view := g.do("prepare"); view.State != stateOff || view.Message != msgOtherConnection {
			t.Errorf("prepare: %+v", view)
		}
		g.wantConflict("off")
		if view := private(t, g.agent, g.token, ""); !view.On || view.State != stateOn {
			t.Errorf("Tailscale wins: %+v", view)
		}
		if offer := pairOffer(t, g.agent, g.token); !strings.HasPrefix(offer.URL, tailURL+"/#p=") {
			t.Errorf("pair address %q", offer.URL)
		}
		wantListening(t, "while both are on, after Show code", tlsPort, false)
		log := g.logged()
		if n := strings.Count(log, "Tailscale and the own certificate are both on"); n != 1 {
			t.Errorf("%d log lines about both", n)
		}
		if holdsTag(log, made.Tag) {
			t.Errorf("the log holds the tag:\n%s", log)
		}
		for _, secret := range []string{"tail1234", "macbook", cert.Fingerprint(made.Authority)} {
			if strings.Contains(log, secret) {
				t.Errorf("the log holds %q:\n%s", secret, log)
			}
		}

		if view := private(t, g.agent, g.token, `{"on":false}`); view.On || view.Message != "" {
			t.Fatalf("turned off: %+v", view)
		}
		wantListening(t, "the plain port once Tailscale is off", g.port, false)
		view := g.view()
		if view.State != stateOn || view.Fingerprint != cert.Fingerprint(made.Authority) {
			t.Errorf("view: %+v", view)
		}
		if !get[model.SystemInfo](t, g.editor, g.token, "/admin/system").Own {
			t.Error("the system does not say own")
		}
		if n := g.devices(); n != 0 {
			t.Errorf("%d phones", n)
		}
		p := g.pairSecurely(trusting(t, made.Authority))
		if status, _ := send(t, trusting(t, made.Authority), http.MethodPost, p.base+"/api/press", volumeUp, signedPress(p)...); status != http.StatusOK {
			t.Errorf("press: %d", status)
		}
		wantListening(t, "the plain port after a code", g.port, false)
	})

	// Turning Tailscale off never opens a plain port in between.
	t.Run("the order", func(t *testing.T) {
		r := newOwnRig(t, 0)
		if err := r.store.SetCertificate(store.Certificate(makeCert(t, homeAddr, time.Now()))); err != nil {
			t.Fatal(err)
		}
		if err := r.store.SetPrivate(true, tailName); err != nil {
			t.Fatal(err)
		}
		if err := r.store.SetPrivateRule(&store.PrivateRule{Name: tailName, Port: r.port}); err != nil {
			t.Fatal(err)
		}
		r.build() // as at a start with both files
		r.phone.private, r.phone.name = true, tailName
		r.phone.kind, r.phone.closed = kindTailscale, false
		r.phone.start(true)
		r.pair(1)
		r.wantPorts("both on", true, false, false)
		if r.own.Current() != "" || r.own.Known() {
			t.Error("the certificate shows while Tailscale is on")
		}

		ts := &fakeTailscale{info: fakeInfo(), serving: tailName, target: r.port}
		p := r.private(ts)
		asked := r.ports.count()
		// The rule goes last: by then the certificate has taken over.
		looked := false
		ts.onOff = func() {
			looked = true
			r.wantPorts("while the rule is removed", false, false, false)
			if r.own.Current() == "" || r.phone.claim(kindTailscale) {
				t.Error("the certificate has not taken over")
			}
		}
		p.Set(false)
		p.workers.Wait()
		if !looked {
			t.Error("the rule was not removed")
		}
		if opened := r.ports.since(asked); len(opened) != 0 {
			t.Errorf("listened on %v", opened)
		}
		r.wantPorts("Tailscale off", false, false, false)
		r.wantPhones(false)
		if view := r.wantState(stateOn); view.Message != "" {
			t.Errorf("view: %+v", view)
		}
		if _, err := r.phone.url(); !errors.Is(err, errShut) {
			t.Errorf("url: %v", err)
		}
		r.phone.start(true)
		r.wantPorts("asked to open", false, false, false)
	})
}

func TestDoneAfterWindow(t *testing.T) {
	for _, looked := range []bool{false, true} {
		name := "nobody looked"
		if looked {
			name = "after a look"
		}
		t.Run(name, func(t *testing.T) {
			late := func(r *ownRig) {
				r.wait(16 * time.Minute)
				if looked {
					if view := r.own.View(); view.Setup != nil {
						t.Errorf("the window is still shown: %+v", view)
					}
				}
			}

			r := newOwnRig(t, 1)
			r.switchOn()
			r.do("open")
			late(r)
			if view := r.do("done"); view.State != stateOn || view.Setup != nil || view.Message != "" {
				t.Errorf("done: %+v", view)
			}
			r.wantPorts("done", false, true, false)
			// And again, with no window at all.
			r.do("done")

			r = newOwnRig(t, 1)
			r.do("prepare")
			r.see()
			late(r)
			r.refused("switch")
			r.wantPorts("the time is over", true, false, false)
			view := r.do("cancel")
			if view.State != stateOff || !view.Remove || view.Tag == "" || view.Message != "" {
				t.Errorf("cancel: %+v", view)
			}
			r.wantPorts("cancelled", true, false, false)
			r.wantPhones(true)
		})
	}
}

func TestWindowEnds(t *testing.T) {
	if setupWindow != 15*time.Minute || windowCheck != time.Second {
		t.Fatalf("times: %v, %v", setupWindow, windowCheck)
	}
	closed := func(port int) func() bool {
		return func() bool { return !listening(port) }
	}

	t.Run("by itself", func(t *testing.T) {
		shorten(t, &windowCheck, 10*time.Millisecond)
		shorten(t, &setupWindow, 200*time.Millisecond)
		r := newOwnRig(t, 1)
		r.do("prepare")
		// Nobody asks for anything from here on.
		eventually(t, "the setup port closes", closed(r.setupPort))
		eventually(t, "the certificate port closes", closed(r.tlsPort))
		r.wantPorts("over", true, false, false)
		if _, _, _, _, ok := r.own.Setup(); ok {
			t.Error("the page is still served")
		}
		// The certificate stays, for "Open it again".
		view := r.wantState(stateSetup)
		if view.Setup != nil || view.Fingerprint == "" || !r.own.Covers(ownName) {
			t.Errorf("view: %+v", view)
		}

		setupWindow = time.Hour
		again := r.do("open")
		if again.Fingerprint != view.Fingerprint || again.Setup == nil || again.Setup.Seen {
			t.Errorf("opened again: %+v", again)
		}
		r.wantPorts("opened again", true, true, true)
		r.see()
		r.do("switch")

		// With the mode on, only the setup port closes.
		setupWindow = 200 * time.Millisecond
		r.do("open")
		eventually(t, "the setup port closes again", closed(r.setupPort))
		r.wantPorts("over while on", false, true, false)
		r.wantState(stateOn)
	})

	// A computer that slept: the clock has moved on, the timer has not.
	t.Run("by the wall clock", func(t *testing.T) {
		shorten(t, &windowCheck, 10*time.Millisecond)
		r := newOwnRig(t, 0)
		view := r.do("prepare")
		if view.Setup == nil {
			t.Fatalf("prepare: %+v", view)
		}
		ends := time.UnixMilli(view.Setup.EndsAt)
		if left := ends.Sub(r.now()); left > 15*time.Minute || left < 14*time.Minute {
			t.Errorf("the window ends in %v", left)
		}
		_, _, id, _, ok := r.own.Setup()
		if !ok {
			t.Fatal("not open")
		}
		r.wait(15 * time.Minute)
		if _, _, _, _, ok := r.own.Setup(); ok {
			t.Error("still open after 15 minutes")
		}
		r.own.Seen(id) // too late
		eventually(t, "the setup port closes", closed(r.setupPort))
		r.refused("switch")
	})

	// The time that passes counts even if the clock was set back.
	t.Run("a clock set back", func(t *testing.T) {
		start := time.Now()
		w := &ownWindow{opened: start, ends: start.Add(time.Minute).Round(0), length: time.Minute}
		if w.over(start) || !w.over(start.Add(time.Minute)) || w.over(start.Add(-time.Hour)) {
			t.Error("by the wall clock")
		}
		w.ends = start.Add(time.Hour).Round(0) // as if the clock had gone back an hour
		if !w.over(start.Add(2 * time.Minute)) {
			t.Error("the time that passed")
		}
	})

	// done, cancel, switch and off close the setup port at once.
	t.Run("closed at once", func(t *testing.T) {
		for _, c := range []struct{ state, do string }{
			{stateSetup, "cancel"}, {stateSetup, "switch"}, {stateOn, "done"}, {stateOn, "off"},
		} {
			r := newOwnRig(t, 0)
			inState(t, r, c.state)
			if c.state == stateOn {
				r.do("open")
			} else {
				r.see()
			}
			r.wantPorts("open", c.state == stateSetup, true, true)
			// A connection that is open ends with the port.
			conn, err := net.Dial("tcp", net.JoinHostPort(loopback, strconv.Itoa(r.setupPort)))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			// A request that is answered shows that the server has the connection.
			if _, err := io.WriteString(conn, "GET /about HTTP/1.1\r\nHost: 127.0.0.1:"+strconv.Itoa(r.setupPort)+"\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Read(make([]byte, 1)); err != nil {
				t.Fatal(err)
			}
			r.do(c.do)
			wantListening(t, c.do, r.setupPort, false)
			if err := conn.SetReadDeadline(time.Now().Add(patience)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadAll(conn); errors.Is(err, os.ErrDeadlineExceeded) {
				t.Errorf("%s: the connection stayed open", c.do)
			}
		}
	})
}

func TestSwitchFails(t *testing.T) {
	ready := func(t *testing.T) *ownRig {
		r := newOwnRig(t, 2)
		r.do("prepare")
		r.see()
		return r
	}
	stored := func(r *ownRig) bool {
		_, on, _ := r.store.Certificate()
		return on
	}
	stays := func(t *testing.T, r *ownRig, view model.OwnView) {
		t.Helper()
		if view.State != stateSetup || view.Message != msgNotSaved || view.Setup == nil || !view.Setup.Seen {
			t.Errorf("view: %+v", view)
		}
		if r.own.Current() != "" || stored(r) {
			t.Error("switched in part")
		}
		r.wantPorts("Wi-Fi and the setup", true, true, true)
	}
	works := func(t *testing.T, r *ownRig) {
		t.Helper()
		if view := r.do("switch"); view.State != stateOn || view.Message != "" {
			t.Errorf("tried again: %+v", view)
		}
		r.wantPorts("switched", false, true, false)
	}

	t.Run("the phones cannot be removed", func(t *testing.T) {
		r := ready(t)
		clear := block(t, filepath.Join(r.dir, "devices.json"))
		view := r.do("switch")
		stays(t, r, view)
		r.wantPhones(true)
		clear()
		works(t, r)
		r.wantPhones(false)
	})

	t.Run("the certificate cannot be written", func(t *testing.T) {
		r := ready(t)
		clear := block(t, filepath.Join(r.dir, certificateFile))
		view := r.do("switch")
		stays(t, r, view)
		r.wantPhones(true)
		clear()
		works(t, r)
	})

	// A phone that is paired while the others are removed: the plain port is
	// closed just before the latecomers go.
	late := func(t *testing.T, r *ownRig, also func()) {
		r.phone.blocked = func(int, error) {
			if err := r.store.PutDevice(model.Device{ID: "d_late", Name: "late", Key: "a2V5"}); err != nil {
				t.Error(err)
			}
			also()
		}
	}
	t.Run("a late phone", func(t *testing.T) {
		r := ready(t)
		late(t, r, func() {})
		if view := r.do("switch"); view.State != stateOn || view.Message != "" {
			t.Errorf("view: %+v", view)
		}
		r.wantPhones(false)
	})
	t.Run("a late phone that cannot be removed", func(t *testing.T) {
		r := ready(t)
		late(t, r, func() { block(t, filepath.Join(r.dir, "devices.json")) })
		view := r.do("switch")
		if view.State != stateOn || view.Message != msgFailed || view.Setup != nil {
			t.Errorf("view: %+v", view)
		}
		r.wantPorts("on all the same", false, true, false)
	})

	t.Run("going back, the phones cannot be removed", func(t *testing.T) {
		r := newOwnRig(t, 0)
		r.switchOn()
		r.pair(2)
		clear := block(t, filepath.Join(r.dir, "devices.json"))
		view := r.do("off")
		if view.State != stateOn || view.Message != msgNotSaved || view.Remove || !stored(r) || r.own.Current() == "" {
			t.Errorf("view: %+v", view)
		}
		r.wantPhones(true)
		r.wantPorts("still on", false, true, false)
		clear()
		if view := r.do("off"); view.State != stateOff || view.Message != "" {
			t.Errorf("tried again: %+v", view)
		}
	})

	t.Run("going back, the file cannot be removed", func(t *testing.T) {
		r := newOwnRig(t, 0)
		r.switchOn()
		r.pair(2)
		clear := block(t, filepath.Join(r.dir, certificateFile))
		view := r.do("off")
		if view.State != stateOn || view.Message != msgNotSaved || view.Remove || r.own.Current() == "" {
			t.Errorf("view: %+v", view)
		}
		r.wantPhones(true)
		r.wantPorts("still on", false, true, false)
		clear()
		if view := r.do("off"); view.State != stateOff || view.Message != "" {
			t.Errorf("tried again: %+v", view)
		}
		r.wantPorts("off", false, false, false)
	})
}

// answered reports whether a signed request of the phone id is taken, checked as
// the phone port checks it.
func answered(s *store.Store, id string) bool {
	req := httptest.NewRequest(http.MethodPost, "/api/press", nil)
	req.Header.Set("X-Deck-Auth", signature(id, []byte("key"), http.MethodPost, "/api/press", ""))
	_, err := auth.NewVerifier(s.DeviceKey, nil).Verify(req, nil)
	return err == nil
}

// asking has both phones of a rig ask, again and again, until the function it
// returns is called.
func asking(t *testing.T, s *store.Store) (stop func()) {
	t.Helper()
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			if !answered(s, "d_0") || !answered(s, "d_1") {
				t.Error("a signed request was refused")
				return
			}
			select {
			case <-done:
				return
			default:
			}
		}
	})
	return func() {
		close(done)
		wg.Wait()
	}
}

// A switch of the connection that can't be saved leaves the phones as they were,
// with their streams, and they are answered during and after it.
func TestRule131(t *testing.T) {
	after := func(t *testing.T, s *store.Store) {
		t.Helper()
		if !answered(s, "d_0") || !answered(s, "d_1") {
			t.Error("a signed request is refused afterwards")
		}
	}

	t.Run("to the own certificate", func(t *testing.T) {
		r := newOwnRig(t, 2)
		r.do("prepare")
		r.see()
		block(t, filepath.Join(r.dir, certificateFile))
		stop := asking(t, r.store)
		for range 5 {
			if view := r.do("switch"); view.State != stateSetup || view.Message != msgNotSaved {
				t.Errorf("view: %+v", view)
			}
		}
		stop()
		r.wantPhones(true)
		after(t, r.store)
	})

	t.Run("back from the own certificate", func(t *testing.T) {
		r := newOwnRig(t, 0)
		r.switchOn()
		r.pair(2)
		block(t, filepath.Join(r.dir, certificateFile))
		stop := asking(t, r.store)
		for range 5 {
			if view := r.do("off"); view.State != stateOn || view.Message != msgNotSaved {
				t.Errorf("view: %+v", view)
			}
		}
		stop()
		r.wantPhones(true)
		after(t, r.store)
	})

	for name, c := range map[string]struct {
		on      bool // the connection is private before
		fail    func(r *privateRig)
		do      bool // what is asked for
		state   string
		message string
	}{
		// The record of the rule is in the same file, so it stays, and that is
		// what the page says.
		"Tailscale on": {false, func(r *privateRig) {
			r.ts.onOn = func() { r.inTheWay("private.json") }
		}, true, stateReady, msgRuleLeft},
		"Tailscale off": {true, func(r *privateRig) { r.setAside("private.json") },
			false, stateOn, msgNotSaved},
		"Tailscale, a new name": {true, func(r *privateRig) {
			r.ts.info.Name = newTailName
			r.ts.onOn = func() { r.inTheWay("private.json") }
		}, true, stateBroken, msgNotSaved},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPrivateRig(t, 0)
			r.phone.start(false)
			if c.on {
				r.on()
			}
			r.pair(2)
			c.fail(r)
			stop := asking(t, r.store)
			view := r.set(c.do)
			stop()
			if view.State != c.state || view.Message != c.message {
				t.Errorf("view: %+v", view)
			}
			name := ""
			if c.on {
				name = tailName
			}
			r.wantStored(c.on, name)
			r.wantPhones(true)
			after(t, r.store)
		})
	}

	t.Run("the phones could not be put back", func(t *testing.T) {
		r := newPrivateRig(t, 2)
		got := r.p.removal().switched([]string{"d_0", "d_1"}, errors.Join(errTest, store.ErrPhonesLost))
		if got != msgPhonesLost || r.hub.Phones() != 0 {
			t.Errorf("%q, %d streams", got, r.hub.Phones())
		}
	})
}

// Every action in every state, as the table of 32.8 and 34 has it.
func TestOwnActions(t *testing.T) {
	all := []string{"prepare", "open", "done", "switch", "cancel", "off", "dismiss"}
	for name, c := range map[string]struct {
		state   string
		change  func(r *ownRig)
		allowed []string
	}{
		"off":   {stateOff, nil, []string{"prepare", "dismiss"}},
		"setup": {stateSetup, nil, []string{"open", "cancel", "dismiss"}},
		"setup, seen": {stateSetup, func(r *ownRig) { r.see() },
			[]string{"open", "switch", "cancel", "dismiss"}},
		"setup, window closed": {stateSetup, func(r *ownRig) { r.see(); r.wait(16 * time.Minute) },
			[]string{"open", "cancel", "dismiss"}},
		"on":               {stateOn, nil, []string{"open", "done", "off", "dismiss"}},
		"on, window open":  {stateOn, func(r *ownRig) { r.do("open"); r.see() }, []string{"open", "done", "off", "dismiss"}},
		"moved":            {stateMoved, nil, []string{"off", "dismiss"}},
		"ended":            {stateEnded, nil, []string{"off", "dismiss"}},
		"broken":           {stateBroken, nil, []string{"off", "dismiss"}},
		"nothing of these": {stateOff, nil, []string{"prepare", "dismiss"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, do := range append(all, "", "Switch", "reopen") {
				r := newOwnRig(t, 0)
				inState(t, r, c.state)
				if c.change != nil {
					c.change(r)
				}
				if !slices.Contains(c.allowed, do) {
					r.refused(do)
					continue
				}
				if view, err := r.own.Do(do); err != nil || view.Message != "" {
					t.Errorf("%s: %v, %q", do, err, view.Message)
				}
			}
		})
	}
}

// What the view holds, state by state.
func TestOwnView(t *testing.T) {
	r := newOwnRig(t, 0)
	address := "https://" + homeAddr + ":" + strconv.Itoa(r.tlsPort)
	page := "http://" + homeAddr + ":" + strconv.Itoa(r.setupPort) + "/"

	want := model.OwnView{State: stateOff, Host: ownName, Network: "192.168.0"}
	if got := r.own.View(); got != want {
		t.Errorf("off: %+v", got)
	}
	r.move()
	if got := r.own.View(); got != (model.OwnView{State: stateOff, Host: ownName}) {
		t.Errorf("off, no network: %+v", got)
	}
	if got := r.do("prepare"); got.State != stateOff || got.Message != msgNoNetwork {
		t.Errorf("prepare without a network: %+v", got)
	}
	// The message stays until the next action.
	if got := r.own.View(); got.Message != msgNoNetwork {
		t.Errorf("a look: %+v", got)
	}
	r.move(homeAddr)
	if got := r.do("dismiss"); got != want {
		t.Errorf("after the next action: %+v", got)
	}

	view := r.do("prepare")
	_, authority, _, tlsPort, ok := r.own.Setup()
	if !ok || tlsPort != r.tlsPort {
		t.Fatalf("setup: %v, port %d", ok, tlsPort)
	}
	if view.State != stateSetup || view.Address != "" || view.Fingerprint != cert.Fingerprint(authority) ||
		view.Host != ownName || view.Network != "192.168.0" || len(view.Tag) != 4 || view.Remove ||
		view.Setup == nil || view.Setup.URL != page || view.Setup.Seen {
		t.Errorf("setup: %+v %+v", view, view.Setup)
	}
	if left := time.UnixMilli(view.Ends).Sub(r.now()); left < 799*24*time.Hour || left > 801*24*time.Hour {
		t.Errorf("ends in %v", left)
	}
	if !r.own.Known() || r.own.Current() != "" || !r.own.Covers(homeAddr) || !r.own.Covers(ownName) {
		t.Error("what the server is told during a setup")
	}
	r.see()
	on := r.do("switch")
	want = view
	want.State, want.Setup, want.Address = stateOn, nil, address
	if on != want {
		t.Errorf("on: %+v, want %+v", on, want)
	}
	if got := r.own.Current(); got != cert.Fingerprint(authority) {
		t.Errorf("current %q", got)
	}
	// An address of another interface comes first: the one in the network counts.
	r.move(awayAddr, "192.168.0.77")
	if got := r.wantState(stateOn); got.Address != "https://192.168.0.77:"+strconv.Itoa(r.tlsPort) {
		t.Errorf("address %q", got.Address)
	}
	r.move()
	if got := r.wantState(stateOn); got.Address != "" {
		t.Errorf("without a network: %+v", got)
	}
	if got := r.do("open"); got.Message != msgNoNetwork || got.Setup != nil {
		t.Errorf("open without a network: %+v", got)
	}
	if _, err := r.own.url(); !errors.Is(err, httpd.ErrNoNetwork) {
		t.Errorf("url without a network: %v", err)
	}
	r.move(homeAddr)

	off := r.do("off")
	if off != (model.OwnView{State: stateOff, Host: ownName, Network: "192.168.0", Tag: view.Tag, Remove: true}) {
		t.Errorf("off: %+v", off)
	}
	if !r.own.Known() || r.own.Current() != "" || r.own.Covers(homeAddr) {
		t.Error("what the server is told while there is a certificate to remove")
	}
	if got := r.do("dismiss"); got.Remove || got.Tag != "" || r.own.Known() {
		t.Errorf("dismissed: %+v", got)
	}
}

func TestOwnDamagedFile(t *testing.T) {
	other := makeCert(t, homeAddr, time.Now())
	for name, damage := range map[string]func(data []byte) []byte{
		"not JSON":      func([]byte) []byte { return []byte("nonsense") },
		"empty":         func([]byte) []byte { return nil },
		"cut short":     func(data []byte) []byte { return data[:len(data)/2] },
		"an empty list": func([]byte) []byte { return []byte(`{"version":1}`) },
		"a key that does not fit": func(data []byte) []byte {
			var f map[string]any
			decodeInto(t, data, &f)
			f["key"] = other.Key
			return []byte(mustJSON(t, f))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newOwnRig(t, 0)
			r.switchOn()
			path := filepath.Join(r.dir, certificateFile)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, damage(data), 0o600); err != nil {
				t.Fatal(err)
			}
			r.pair(1)
			r.restart()
			asked := r.ports.count()
			r.own.start(true)
			r.phone.start(true)

			want := model.OwnView{State: stateBroken}
			if got := r.own.View(); got != want {
				t.Errorf("view: %+v", got)
			}
			if r.own.Current() != "broken" || !r.own.Known() || r.own.Covers(ownName) || r.own.Covers(homeAddr) {
				t.Error("what the server is told")
			}
			if _, err := r.own.url(); err == nil {
				t.Error("an address for a code")
			}
			if opened := r.ports.since(asked); len(opened) != 0 {
				t.Errorf("listened on %v", opened)
			}
			// Without a known tag, the reminder has none.
			view := r.do("off")
			if view.State != stateOff || !view.Remove || view.Tag != "" || view.Message != "" {
				t.Errorf("off: %+v", view)
			}
			if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the file: %v", err)
			}
		})
	}
}

func TestOwnMoved(t *testing.T) {
	t.Run("on", func(t *testing.T) {
		r := newOwnRig(t, 0)
		r.switchOn()
		before := r.own.View()
		open := r.do("open")
		r.move(awayAddr)
		moved := r.wantState(stateMoved)
		if moved.Address != "" || moved.Setup != nil || moved.Fingerprint != before.Fingerprint ||
			moved.Network != "192.168.0" || moved.Tag != before.Tag || moved.Ends != before.Ends {
			t.Errorf("moved: %+v", moved)
		}
		if open.Setup == nil {
			t.Error("no window before the move")
		}
		// The certificate port stays, and nothing falls back.
		r.wantPorts("moved", false, true, false)
		if r.own.Current() == "" || !r.own.Covers(homeAddr) {
			t.Error("the mode is not on")
		}
		if _, err := r.own.url(); err == nil {
			t.Error("an address for a code")
		}
		r.refused("open")
		r.refused("done")
		r.move(homeAddr) // coming home ends the state
		r.wantState(stateOn)
		r.move("192.168.0.200") // a new address in the same network changes nothing
		if got := r.wantState(stateOn); got.Address != "https://192.168.0.200:"+strconv.Itoa(r.tlsPort) {
			t.Errorf("address %q", got.Address)
		}
	})

	t.Run("during a setup", func(t *testing.T) {
		r := newOwnRig(t, 0)
		r.do("prepare")
		r.wait(16 * time.Minute)
		r.wantState(stateSetup)
		r.move(awayAddr)
		asked := r.ports.count()
		view := r.do("open")
		if view.State != stateSetup || view.Setup != nil || view.Message != msgOtherNetwork {
			t.Errorf("open: %+v", view)
		}
		if opened := r.ports.since(asked); len(opened) != 0 {
			t.Errorf("listened on %v", opened)
		}
		r.move(homeAddr)
		if view := r.do("open"); view.Setup == nil || view.Message != "" {
			t.Errorf("at home again: %+v", view)
		}
	})

	t.Run("at the start", func(t *testing.T) {
		r := newOwnRig(t, 0)
		r.switchOn()
		r.move(awayAddr)
		r.restart()
		r.own.start(true)
		r.phone.start(true)
		r.wantState(stateMoved)
		r.wantPorts("moved", false, true, false)
	})
}

func TestOwnEnded(t *testing.T) {
	r := newOwnRig(t, 0)
	r.switchOn()
	before := r.own.View()
	ends := time.UnixMilli(before.Ends)

	// A clock before the start of the certificate is no state.
	r.wait(-48 * time.Hour)
	r.wantState(stateOn)

	r.wait(48*time.Hour + ends.Sub(time.Now()) - time.Hour)
	r.wantState(stateOn)
	open := r.do("open")
	if open.Setup == nil {
		t.Fatalf("open: %+v", open)
	}
	r.wait(2 * time.Hour)
	view := r.wantState(stateEnded)
	if view.Address != "" || view.Setup != nil || !slices.Equal(filled(view), []bool{true, true, true, true, true}) {
		t.Errorf("ended: %+v", view)
	}
	// Ended comes before moved.
	r.move(awayAddr)
	r.wantState(stateEnded)
	r.wantPorts("ended", false, true, false)
	if r.own.Current() == "" {
		t.Error("the mode is not on")
	}
	r.refused("open")
	r.refused("done")
	if view := r.do("off"); view.State != stateOff || view.Tag != before.Tag || !view.Remove {
		t.Errorf("off: %+v", view)
	}
}

// Who opens the ports, when, and on which addresses.
func TestOwnPorts(t *testing.T) {
	both := func(host string, r *ownRig) []string {
		return []string{
			net.JoinHostPort(host, strconv.Itoa(r.tlsPort)),
			net.JoinHostPort(host, strconv.Itoa(r.setupPort)),
		}
	}
	for _, lan := range []bool{true, false} {
		r := newOwnRig(t, 0)
		host := allAddresses
		if !lan {
			host = loopback
			r.own.lan, r.phone.lan = false, false
		}
		asked := r.ports.count()
		view := r.do("prepare")
		if got := r.ports.since(asked); !slices.Equal(got, both(host, r)) {
			t.Errorf("lan %v: listened on %v", lan, got)
		}
		wantNetwork := "192.168.0"
		if !lan {
			wantNetwork = "127.0.0"
		}
		if view.Network != wantNetwork {
			t.Errorf("lan %v: network %q", lan, view.Network)
		}
	}

	// At the start only for a phone that was paired, else when a code is shown.
	for _, paired := range []bool{true, false} {
		r := newOwnRig(t, 0)
		r.switchOn()
		r.restart()
		asked := r.ports.count()
		r.own.start(paired)
		r.phone.start(paired)
		r.wantPorts("start", false, paired, false)
		want := "https://" + homeAddr + ":" + strconv.Itoa(r.tlsPort)
		for range 2 {
			if got, err := r.own.url(); err != nil || got != want {
				t.Errorf("url: %q, %v", got, err)
			}
		}
		if got := r.ports.since(asked); !slices.Equal(got, both(allAddresses, r)[:1]) {
			t.Errorf("listened on %v", got)
		}
	}

	// Once the program is stopping, nothing more is opened.
	r := newOwnRig(t, 0)
	r.do("prepare")
	if servers := r.own.stop(); len(servers) != 2 {
		t.Errorf("%d servers to shut down", len(servers))
	} else {
		for _, s := range servers {
			s.Close()
		}
	}
	asked := r.ports.count()
	r.do("open")
	r.own.start(true)
	if _, err := r.own.url(); err == nil {
		t.Error("an address for a code")
	}
	if got := r.ports.since(asked); len(got) != 0 {
		t.Errorf("listened on %v", got)
	}

	t.Run("quitting", func(t *testing.T) {
		g := startOwn(t, t.TempDir())
		g.trust(g.do("prepare"))
		g.end()
		for _, port := range []int{g.port, g.tlsPort, g.setupPort} {
			eventually(t, "the port closes", func() bool { return !listening(port) })
		}
	})
}

// menuProgram is the program with its menu bar item, on the fake platform and
// without the network, and the editor signed in.
type menuProgram struct {
	t             *testing.T
	ui            *fake.Fake
	editor, token string
	stop          func()
}

func startMenu(t *testing.T, data string, port, tlsPort, setupPort int) *menuProgram {
	t.Helper()
	ownHome(t)
	t.Setenv("CODEX_HOME", "") // a first run looks for the Codex folder
	adminListener, err := listen(loopback, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, quit := context.WithCancel(context.Background())
	a := &app{
		opts:      options{fake: true, noOpen: true, port: port, tlsPort: tlsPort, setupPort: setupPort},
		log:       slog.New(slog.DiscardHandler),
		ctx:       ctx,
		stdout:    &syncBuffer{},
		adminPort: portOf(adminListener),
		changed:   make(chan struct{}, 1),
	}
	fresh, err := a.open(data)
	if err != nil {
		t.Fatal(err)
	}
	a.assemble(t.TempDir())
	a.start(adminListener)
	done := make(chan error, 1)
	go func() { done <- a.runUI(fresh, quit) }()

	m := &menuProgram{t: t, ui: a.platform.(*fake.Fake), editor: "http://127.0.0.1:" + strconv.Itoa(a.adminPort)}
	m.stop = sync.OnceFunc(func() {
		quit()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(patience):
			t.Error("the main loop did not end")
		}
		a.stop()
	})
	t.Cleanup(m.stop)
	eventually(t, "the menu appears", func() bool { return m.status() != "" })
	m.token = signIn(t, m.editor, a.admin.NewCode())
	return m
}

// status is the first line of the menu.
func (m *menuProgram) status() string {
	for _, item := range m.ui.Menu() {
		if item.ID == menuStatus {
			return item.Title
		}
	}
	return ""
}

func (m *menuProgram) wantStatus(when, want string) {
	m.t.Helper()
	if got := m.status(); got != want {
		m.t.Errorf("%s: the menu says %q, want %q", when, got, want)
	}
}

// showCode asks for a pairing code and returns the status of the answer.
func (m *menuProgram) showCode() int {
	m.t.Helper()
	status, _ := call(m.t, http.MethodPost, m.editor+"/admin/pair", "", "Authorization", "Bearer "+m.token)
	return status
}

func (m *menuProgram) do(do string) model.OwnView {
	m.t.Helper()
	status, data := call(m.t, http.MethodPost, m.editor+"/admin/own", `{"do":"`+do+`"}`, "Authorization", "Bearer "+m.token)
	if status != http.StatusOK {
		m.t.Fatalf("%s: %d %s", do, status, data)
	}
	var view model.OwnView
	decodeInto(m.t, data, &view)
	return view
}

// A certificate port that cannot be opened shows in the menu while the mode is
// on. The setup port never does, and during a setup the menu belongs to the plain
// port.
func TestOwnBlockedMenu(t *testing.T) {
	data := prepared(t, makeCert(t, loopback, time.Now()), true)
	port, tlsPort, setupPort := freePort(t), freePort(t), freePort(t)
	take := func(port int) net.Listener {
		t.Helper()
		l, err := listen(loopback, port)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	inUse := func(port int) string { return "Port " + strconv.Itoa(port) + " is in use" }
	const idle = "No phone connected"

	other := take(tlsPort)
	m := startMenu(t, data, port, tlsPort, setupPort)
	m.wantStatus("taken at the start, with a paired phone", inUse(tlsPort))
	other.Close()
	if status := m.showCode(); status != http.StatusOK {
		t.Fatalf("show code: %d", status)
	}
	m.wantStatus("free again, after Show code", idle)

	other = take(setupPort)
	if view := m.do("open"); view.Message != inUse(setupPort) {
		t.Errorf("open: %+v", view)
	}
	m.wantStatus("the setup port taken", idle)
	other.Close()
	m.stop()

	other = take(tlsPort)
	m = startMenu(t, data, port, tlsPort, setupPort)
	m.wantStatus("taken at the next start", inUse(tlsPort))
	if view := m.do("off"); view.State != stateOff {
		t.Fatalf("off: %+v", view)
	}
	m.wantStatus("after off", idle)

	if view := m.do("prepare"); view.State != stateOff || view.Message != inUse(tlsPort) {
		t.Errorf("prepare: %+v", view)
	}
	m.wantStatus("taken during prepare", idle)

	// Nor does a setup that works clear what the plain port reported.
	other.Close()
	take(port)
	if status := m.showCode(); status != http.StatusInternalServerError {
		t.Fatalf("show code on a taken port: %d", status)
	}
	m.wantStatus("the plain port taken", inUse(port))
	if view := m.do("prepare"); view.State != stateSetup || view.Message != "" {
		t.Fatalf("prepare: %+v", view)
	}
	m.wantStatus("during a setup", inUse(port))
}

// The lines the program writes about its two further ports and the switch.
func TestOwnLogLines(t *testing.T) {
	r := newOwnRig(t, 0)
	before := len(r.log.String()) // the plain port's own line
	taken := &net.OpError{Op: "listen", Net: "tcp4", Err: errTest}
	r.ports.refuse[r.tlsPort] = taken
	if view := r.do("prepare"); view.Message != "Can't open port "+strconv.Itoa(r.tlsPort) {
		t.Errorf("prepare: %+v", view)
	}
	delete(r.ports.refuse, r.tlsPort)
	r.ports.refuse[r.setupPort] = taken
	if view := r.do("prepare"); view.Message != "Can't open port "+strconv.Itoa(r.setupPort) || view.State != stateOff {
		t.Errorf("prepare: %+v", view)
	}
	r.wantPorts("Wi-Fi alone", true, false, false)
	delete(r.ports.refuse, r.setupPort)
	r.switchOn()
	view := r.do("off")

	var lines []string
	for line := range strings.Lines(r.log.String()[before:]) {
		_, rest, _ := strings.Cut(strings.TrimSpace(line), " level=")
		lines = append(lines, "level="+rest)
	}
	tlsPort, setupPort := " port="+strconv.Itoa(r.tlsPort), " port="+strconv.Itoa(r.setupPort)
	want := []string{
		`level=ERROR msg="certificate port not opened"` + tlsPort + ` taken=false`,
		`level=INFO msg="certificate port open"` + tlsPort,
		`level=ERROR msg="setup page not opened"` + setupPort + ` taken=false`,
		`level=INFO msg="certificate port open"` + tlsPort,
		`level=INFO msg="setup page open"` + setupPort,
		// No phone was paired, so none was removed.
		`level=INFO msg="own certificate on"`,
		`level=INFO msg="own certificate off"`,
	}
	if !slices.Equal(lines, want) {
		t.Errorf("log:\n%s", strings.Join(lines, "\n"))
	}
	if holdsTag(r.log.String(), view.Tag) {
		t.Error("the log holds the tag")
	}
}

func TestOwnFlags(t *testing.T) {
	o, err := parseFlags(nil, io.Discard)
	if err != nil || o.tlsPort != 0 || o.setupPort != 0 || defaultTLSPort != 47803 || defaultSetupPort != 47804 {
		t.Errorf("defaults: %+v, %v", o, err)
	}
	o, err = parseFlags([]string{"-tls-port", "1234", "-setup-port", "1235"}, io.Discard)
	if err != nil || o.tlsPort != 1234 || o.setupPort != 1235 {
		t.Errorf("given: %+v, %v", o, err)
	}
	for _, args := range [][]string{{"-tls-port", "70000"}, {"-setup-port", "-1"}} {
		if _, err := parseFlags(args, io.Discard); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}
}

// fakeInfo is a Tailscale that can serve this computer.
func fakeInfo() tailnet.Info { return tailnet.Info{Running: true, HTTPS: true, Name: tailName} }

// opens asks the open setup page what it asks as it loads, with query after the
// path.
func (g *ownAgent) opens(view model.OwnView, query string) {
	g.t.Helper()
	if view.Setup == nil {
		g.t.Fatalf("no setup page: %+v", view)
	}
	if status, data := call(g.t, http.MethodGet, view.Setup.URL+"about"+query, ""); status != http.StatusOK {
		g.t.Fatalf("about%s: %d %s", query, status, data)
	}
}

// wantPhone checks what the view says about the open setup page: the system of
// the phone that opened it, and the certificate's file name.
func wantPhone(t *testing.T, what string, view model.OwnView, system string) {
	t.Helper()
	if view.Setup == nil {
		t.Fatalf("%s: no setup page: %+v", what, view)
	}
	if view.Setup.Phone != system || view.Setup.File != httpd.CertFile(view.Tag) {
		t.Errorf("%s: phone %q, file %q; want %q, %q", what, view.Setup.Phone, view.Setup.File, system, httpd.CertFile(view.Tag))
	}
}

// Rule 32 as section 38.7 words it, the program's part: the log holds nothing of
// the phone's system either. TestRule23 checks the rest of the rule.
func TestRule32(t *testing.T) {
	g := startOwn(t, t.TempDir())
	view := g.do("prepare")
	g.opens(view, "?system=android")
	wantPhone(t, "during the setup", g.view(), "android")
	g.opens(view, "?system=iphone")
	wantPhone(t, "another phone", g.view(), "iphone")
	g.trust(view)
	g.do("switch")
	again := g.do("open")
	g.opens(again, "?system=android")
	wantPhone(t, "while on", g.view(), "android")
	g.do("done")
	g.do("off")
	view = g.do("prepare")
	g.opens(view, "?system=iphone")
	g.do("cancel")
	g.end()

	log := g.logged()
	for _, want := range []string{"setup page open", "own certificate on", "own certificate off", "stopped"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q", want)
		}
	}
	for _, word := range []string{"android", "iphone"} {
		if strings.Contains(strings.ToLower(log), word) {
			t.Errorf("the log names the phone's system:\n%s", log)
		}
	}
}

// Rule 34, the program's part: the phone's system is one of two fixed words, is
// kept for one window, and is in no file and no log line. internal/httpd checks
// which values the setup page passes on.
func TestRule34(t *testing.T) {
	t.Run("two words, in no file or log", func(t *testing.T) {
		g := startOwn(t, t.TempDir())
		// Keys are random text, which could spell anything.
		random := regexp.MustCompile(`[A-Za-z0-9+/_-]{40,}={0,2}`)
		noFile := func(when string) {
			t.Helper()
			files := 0
			err := filepath.WalkDir(g.data, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				content, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				files++
				text := strings.ToLower(d.Name() + "\n" + string(random.ReplaceAll(content, nil)))
				for _, word := range []string{"android", "iphone"} {
					if strings.Contains(text, word) {
						t.Errorf("%s: %s holds %q", when, d.Name(), word)
					}
				}
				return nil
			})
			if err != nil || files == 0 {
				t.Fatalf("%s: %d files, %v", when, files, err)
			}
		}

		view := g.do("prepare")
		wantPhone(t, "a new window", view, "")
		for _, c := range []struct{ query, want string }{
			{"", ""},
			{"?system=windows", ""},
			{"?system=Android", ""},
			{"?system=android&system=iphone", ""},
			{"?system=android", "android"},
			{"?system=windows", "android"},
			{"", "android"},
			{"?system=iphone", "iphone"}, // the latest page load wins
		} {
			g.opens(view, c.query)
			wantPhone(t, "after about"+c.query, g.view(), c.want)
		}
		noFile("during the setup")

		client, _, _ := g.trust(view)
		g.do("switch")
		g.pairSecurely(client) // writes a file with the mode on
		view = g.do("open")
		wantPhone(t, "a window while on", view, "")
		g.opens(view, "?system=android")
		wantPhone(t, "while on", g.view(), "android")
		noFile("while on")

		g.do("done")
		g.end()
		noFile("after the end")
		for _, word := range []string{"android", "iphone"} {
			if log := g.logged(); strings.Contains(strings.ToLower(log), word) {
				t.Errorf("the log names the phone's system:\n%s", log)
			}
		}
	})

	t.Run("one window", func(t *testing.T) {
		// The timer must not close the window while the clock is moved.
		shorten(t, &windowCheck, time.Hour)
		r := newOwnRig(t, 0)
		view := r.do("prepare")
		_, _, id, _, ok := r.own.Setup()
		if !ok {
			t.Fatal("not open")
		}
		r.own.Opened("w_0000000000000000", "android")
		wantPhone(t, "another window's name", r.own.View(), "")
		r.wait(15 * time.Minute)
		r.own.Opened(id, "android") // too late
		r.wait(-15 * time.Minute)
		wantPhone(t, "after the time", r.own.View(), "")
		r.own.Opened(id, "android")
		wantPhone(t, "in time", r.own.View(), "android")

		view = r.do("open")
		wantPhone(t, "opened again", view, "")
		r.own.Opened(id, "iphone")
		wantPhone(t, "the earlier window", r.own.View(), "")

		// Nothing is left of it once the window is closed.
		_, _, id, _, _ = r.own.Setup()
		r.own.Opened(id, "iphone")
		if view := r.do("cancel"); view.Setup != nil {
			t.Fatalf("cancel: %+v", view)
		}
		r.own.Opened(id, "iphone")
		wantPhone(t, "the next setup", r.do("prepare"), "")
	})
}

// wantNotice checks the port of the setup page in the state the phones get.
func (r *ownRig) wantNotice(what string, port int) {
	r.t.Helper()
	if got := r.hub.State().Setup; got != port {
		r.t.Errorf("%s: setup %d, want %d", what, got, port)
	}
}

// Rule 35: the notice carries the port of the setup page, only while a
// certificate is being set up and its window is open.
func TestRule35(t *testing.T) {
	t.Run("state by state", func(t *testing.T) {
		shorten(t, &windowCheck, 10*time.Millisecond)
		r := newOwnRig(t, 0)
		r.wantNotice("before prepare", 0)
		r.ports.refuse[r.setupPort] = errTest
		r.do("prepare")
		r.wantNotice("a setup page that did not open", 0)
		delete(r.ports.refuse, r.setupPort)

		r.do("prepare")
		r.wantNotice("prepared", r.setupPort)
		r.see()
		r.do("open")
		r.wantNotice("opened again", r.setupPort)

		// Nobody asks for anything when the time is over.
		r.wait(16 * time.Minute)
		eventually(t, "the notice goes", func() bool { return r.hub.State().Setup == 0 })
		r.wantState(stateSetup)
		r.wantNotice("the time is over", 0)
		r.do("open")
		r.wantNotice("opened after the time", r.setupPort)

		r.do("cancel")
		r.wantNotice("cancelled", 0)

		r.do("prepare")
		r.wantNotice("prepared again", r.setupPort)
		r.see()
		r.do("switch")
		r.wantNotice("switched", 0)

		// While the mode is on, also with a window open.
		if view := r.do("open"); view.Setup == nil {
			t.Fatalf("open: %+v", view)
		}
		r.wantNotice("a window while on", 0)
		r.see()
		r.wantNotice("a phone that trusts", 0)
		r.do("done")
		r.wantNotice("done", 0)
		r.do("open")
		r.restart()
		r.wantState(stateOn)
		r.wantNotice("on after a restart", 0)
		r.do("open")
		r.wantNotice("a window after a restart", 0)
		r.do("off")
		r.wantNotice("off", 0)

		r.do("prepare")
		r.wantNotice("a setup after off", r.setupPort)
		for _, s := range r.own.stop() {
			s.Close()
		}
		r.wantNotice("stopping", 0)
	})

	t.Run("on a phone's stream", func(t *testing.T) {
		g := startOwn(t, t.TempDir())
		s := pairPhone(t, g.editor, g.token).stream(t)
		setup := func(port int) {
			t.Helper()
			event(t, s, model.EvState, func(state model.State) bool { return state.Setup == port })
		}
		setup(0)
		g.do("prepare")
		setup(g.setupPort)
		g.do("cancel")
		setup(0)
	})
}
