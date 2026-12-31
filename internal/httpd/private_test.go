package httpd

// The private connection, and the tests of the security rules it adds.

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/auth"
	"deck/internal/claudecli"
	"deck/internal/model"
)

const (
	tailName = "mac.tail1234.ts.net"
	tailHost = tailName + ":47802"
)

// fakePrivate stands in for the private connection.
type fakePrivate struct {
	mu    sync.Mutex
	host  string
	later *string // what Host answers from its second call on
	view  model.PrivateView
	left  bool // a rule may be left
	views int  // how often View was asked
	sets  []bool
}

func (f *fakePrivate) Host() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	host := f.host
	if f.later != nil {
		f.host, f.later = *f.later, nil
	}
	return host
}

func (f *fakePrivate) set(host string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.host = host
}

func (f *fakePrivate) Known() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.host != "" || f.left || f.view.State == "working"
}

func (f *fakePrivate) View(context.Context) model.PrivateView {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.views++
	return f.view
}

func (f *fakePrivate) Set(on bool) model.PrivateView {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets = append(f.sets, on)
	return f.view
}

func with(p Private) setup { return func(d *Deps) { d.Private = p } }

// proxyRequest is a request of a phone as Tailscale passes it on.
func proxyRequest(method, target, body string) *http.Request {
	req := request(method, target, body, "127.0.0.1:50002", "127.0.0.1:47800")
	req.Host = tailHost
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", tailHost)
	req.Header.Set("X-Forwarded-For", "100.64.0.7")
	return req
}

func TestPrivateRoutes(t *testing.T) {
	view := model.PrivateView{State: "ready", Address: "https://" + tailHost, Command: "tailscale serve", Exposed: true, Message: "Said"}
	private := &fakePrivate{view: view}
	r := newRig(t, with(private))

	for _, c := range []struct{ method, body string }{{"GET", ""}, {"POST", `{"on":true}`}, {"POST", `{"on":false}`}} {
		w := r.editor(c.method, "/admin/private", c.body)
		wantOK(t, w)
		if got := decode[model.PrivateView](t, w); got != view {
			t.Errorf("%s: %+v", c.method, got)
		}
	}
	if !slices.Equal(private.sets, []bool{true, false}) {
		t.Errorf("sets = %v", private.sets)
	}
	for _, body := range []string{"", `{"on":"yes"}`, `{"on":true,"command":"ls"}`} {
		wantError(t, r.editor("POST", "/admin/private", body), http.StatusBadRequest, "invalid", "The request isn't valid")
	}
	if len(private.sets) != 2 {
		t.Errorf("sets = %v", private.sets)
	}

	on := func() bool {
		return decode[model.SystemInfo](t, r.editor("GET", "/admin/system", "")).Private
	}
	if on() {
		t.Error("private while off")
	}
	private.set(tailHost)
	if !on() {
		t.Error("not private while on")
	}
	// Off, but being changed or with a rule left: the page has to ask.
	private.set("")
	private.left = true
	if !on() {
		t.Error("not private with a rule left")
	}

	none := newRig(t)
	for method, body := range map[string]string{"GET": "", "POST": `{"on":true}`} {
		wantError(t, none.editor(method, "/admin/private", body), http.StatusNotFound, "notfound", "Not found")
	}
}

// While the connection is being changed, in either direction, no code is shown.
// With nothing private, Tailscale is not asked.
func TestShowCodeDuringChange(t *testing.T) {
	const busy = "The connection is being changed. Try again in a moment."
	private := &fakePrivate{}
	var asked int
	r := newRig(t, with(private), func(d *Deps) {
		d.PhoneURL = func() (string, error) { asked++; return "http://" + phoneHost, nil }
	})
	wantOK(t, r.editor("POST", "/admin/pair", ""))
	if private.views != 0 {
		t.Errorf("looked %d times with nothing private", private.views)
	}

	for _, c := range []struct {
		host string
		on   bool
	}{{"", false}, {tailHost, true}} {
		private.set(c.host)
		private.view = model.PrivateView{On: c.on, State: "working"}
		wantError(t, r.editor("POST", "/admin/pair", ""), http.StatusUnprocessableEntity, "invalid", busy)
	}
	if asked != 1 {
		t.Errorf("the port was asked for %d times", asked)
	}

	// Off with a rule left: a code for Wi-Fi is shown.
	private.set("")
	private.left, private.view = true, model.PrivateView{State: "ready"}
	wantOK(t, r.editor("POST", "/admin/pair", ""))
}

// Rule 17: the admin port refuses whatever came through a proxy, and every
// connection that is not from this computer to this computer.
func TestRule17(t *testing.T) {
	var opened, quit int
	private := &fakePrivate{}
	r := newRig(t, with(private), func(d *Deps) {
		d.OpenEditor = func() { opened++ }
		d.Quit = func() { quit++ }
	})
	pending := r.hook("Bash", map[string]any{"command": "rm -rf build"})
	token, code := r.token(), r.tokens.NewCode()
	revision := func() int { _, rev := r.store.Config(); return rev }
	before := revision()

	routes := slices.Clone(adminAPI)
	for _, event := range claudecli.Events() {
		routes = append(routes, struct{ method, path string }{"POST", "/hook/v1/" + event})
	}
	for _, path := range []string{"/", "/s/admin/admin.js", "/s/shared/tokens.css", "/icon/x.png", "/nope"} {
		routes = append(routes, struct{ method, path string }{"GET", path})
	}
	routes = append(routes, struct{ method, path string }{"POST", "/admin/login"}, struct{ method, path string }{"POST", "/admin/open"})

	// Each request carries everything that would otherwise let it in.
	build := func(method, path, from, to string) *http.Request {
		req := request(method, path, `{"code":"`+code+`","on":true}`, from, to)
		req.Host = adminHost
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Deck-Hook", r.store.HookToken())
		req.Header.Set("X-Deck-Control", r.store.ControlToken())
		return req
	}
	here := func(method, path string) *http.Request { return build(method, path, "127.0.0.1:50001", adminHost) }
	refused := func(name string, req *http.Request) {
		t.Helper()
		w := serve(r.admin, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s, %s %s: status %d", name, req.Method, req.URL.Path, w.Code)
			return
		}
		wantError(t, w, http.StatusForbidden, "forbidden", "This address isn't allowed")
	}

	for _, host := range []string{"", tailHost} {
		private.set(host)
		for _, route := range routes {
			for _, header := range []string{
				"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto",
				"Tailscale-User-Login", "Tailscale-Funnel-Request", "Tailscale-Anything", "TAILSCALE-HEADERS-INFO",
			} {
				for _, value := range []string{"x", ""} {
					req := here(route.method, route.path)
					req.Header.Set(header, value)
					refused(header, req)
				}
			}
			for name, ends := range map[string][2]string{
				"from the network": {"192.168.0.20:1", adminHost},
				"to the network":   {"127.0.0.1:1", "192.168.0.10:47801"},
				"from the tailnet": {"100.64.0.7:1", adminHost},
				"unknown remote":   {"nonsense", adminHost},
			} {
				refused(name, build(route.method, route.path, ends[0], ends[1]))
			}
			refused("unknown local address", here(route.method, route.path).WithContext(t.Context()))
		}
	}

	if opened != 0 || quit != 0 || revision() != before || len(private.sets) != 0 {
		t.Errorf("something happened: opened %d, quit %d, revision %d, sets %v", opened, quit, revision(), private.sets)
	}
	select {
	case <-pending.done:
		t.Error("the approval was answered")
	default:
	}
	if _, ok := r.tokens.Login(code); !ok {
		t.Error("the login code was used up")
	}
	// Without those headers the same requests work.
	wantOK(t, serve(r.admin, here("GET", "/admin/config")))
	wantOK(t, serve(r.admin, here("POST", "/admin/open")))
	ipv6 := request("GET", "/", "", "[::1]:1", "[::1]:47801")
	ipv6.Host = "localhost:47801"
	wantOK(t, serve(r.admin, ipv6))
}

// Rule 19: what Tailscale passes on from the public internet gets 403 on both
// ports.
func TestRule19(t *testing.T) {
	for _, host := range []string{"", tailHost} {
		r := newRig(t, with(&fakePrivate{host: host}))
		d := r.addDevice("iPhone")
		token := r.token()
		phone := phoneRequest
		if host != "" {
			phone = proxyRequest
		}
		send := func(h http.Handler, req *http.Request, value string) {
			t.Helper()
			req.Header.Set("Tailscale-Funnel-Request", value)
			wantError(t, serve(h, req), http.StatusForbidden, "forbidden", "This address isn't allowed")
		}
		const body = `{"rid":"r1","keyId":"k_app1","held":false}`
		for _, value := range []string{"?1", ""} {
			for _, path := range []string{"/", "/ping", "/s/phone/app.js"} {
				send(r.phone, phone("GET", path, ""), value)
			}
			press := phone("POST", "/api/press", body)
			press.Header.Set("X-Deck-Auth", signature(d.id, d.key, "POST", "/api/press", body, time.Now()))
			send(r.phone, press, value)

			config := adminRequest("GET", "/admin/config", "")
			config.Header.Set("Authorization", "Bearer "+token)
			send(r.admin, config, value)
			send(r.admin, adminRequest("GET", "/", ""), value)
		}
		if len(r.fake.Calls()) != 0 {
			t.Errorf("calls = %v", r.fake.Calls())
		}
	}
}

// Rule 20: the identity headers of Tailscale are never used, passed on or
// logged. Access still needs the signature of the device.
func TestRule20(t *testing.T) {
	r := newRig(t, with(&fakePrivate{host: tailHost, view: model.PrivateView{State: "on"}}))
	const login, name, picture = "owner@example.com", "Identity Marker", "https://picture-marker.example/p"
	var answers []string
	ask := func(req *http.Request) *httptest.ResponseRecorder {
		req.Header.Set("Tailscale-User-Login", login)
		req.Header.Set("Tailscale-User-Name", name)
		req.Header.Set("Tailscale-User-Profile-Pic", picture)
		w := serve(r.phone, req)
		answers = append(answers, w.Body.String())
		return w
	}

	d := r.addDevice("iPhone")
	for i, route := range phoneAPI {
		req := proxyRequest(route.method, route.path, route.body)
		// An address for each: ten failed sign-ins would block a single one.
		req.Header.Set("X-Forwarded-For", "100.64.1."+strconv.Itoa(i))
		w := ask(req)
		wantError(t, w, http.StatusUnauthorized, "auth", "This phone isn't paired")
	}
	if len(r.fake.Calls()) != 0 {
		t.Errorf("calls = %v", r.fake.Calls())
	}

	const body = `{"rid":"r1","keyId":"k_app1","held":false}`
	press := proxyRequest("POST", "/api/press", body)
	press.Header.Set("X-Deck-Auth", signature(d.id, d.key, "POST", "/api/press", body, time.Now()))
	wantOK(t, ask(press))

	// The name of a phone comes from its own request.
	id, secret := r.offer()
	pair := proxyRequest("POST", "/api/pair", pairBody(id, "Pixel"))
	pair.Header.Set("X-Deck-Auth", signature(id, secret, "POST", "/api/pair", pairBody(id, "Pixel"), time.Now()))
	w := ask(pair)
	wantOK(t, w)
	if got := decode[model.PairResponse](t, w).Name; got != "Pixel" {
		t.Errorf("name = %q", got)
	}

	written := r.log.String() + strings.Join(answers, "")
	for _, device := range r.store.Devices() {
		written += device.Name
	}
	for _, secret := range []string{login, name, "picture-marker"} {
		if strings.Contains(written, secret) {
			t.Errorf("%q is in an answer, a device or the log", secret)
		}
	}

	// No code reads them.
	for _, dir := range []string{".", "../../cmd/deck"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatal(files, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(strings.ToLower(string(source)), `"tailscale-user`) {
				t.Errorf("%s reads an identity header", file)
			}
		}
	}
}

// Rule 21: private and Tailscale unavailable: no request from the network is
// answered, and "Show code" fails. That the port stays on this computer is
// tested with the program, in cmd/deck.
func TestRule21(t *testing.T) {
	private := &fakePrivate{host: tailHost, view: model.PrivateView{On: true, State: "broken"}}
	var asked int
	r := newRig(t, with(private), func(d *Deps) {
		d.PhoneURL = func() (string, error) { asked++; return "https://" + tailHost, nil }
	})
	d := r.addDevice("iPhone")
	for _, req := range []*http.Request{
		phoneRequest("GET", "/", ""),
		phoneRequest("GET", "/ping", ""),
		signed(d, "GET", "/api/events", ""),
		signed(d, "POST", "/api/press", `{"rid":"r1","keyId":"k_app1","held":false}`),
	} {
		wantError(t, serve(r.phone, req), http.StatusForbidden, "forbidden", "Only this network can connect")
	}
	if len(r.fake.Calls()) != 0 {
		t.Errorf("calls = %v", r.fake.Calls())
	}

	wantError(t, r.editor("POST", "/admin/pair", ""), http.StatusUnprocessableEntity,
		"invalid", "The private connection isn't available")
	if asked != 0 || len(r.fake.CallsTo("QRMatrix")) != 0 {
		t.Errorf("a code was on its way: %d, %v", asked, r.fake.Calls())
	}

	private.view.State = "on"
	w := r.editor("POST", "/admin/pair", "")
	wantOK(t, w)
	if url := decode[model.PairOffer](t, w).URL; !strings.HasPrefix(url, "https://"+tailHost+"/#p=") {
		t.Errorf("address %q", url)
	}
}

// Rule 22: a pairing that is under way when the connection is switched leaves
// no phone behind. The switch itself is tested with the program, in cmd/deck.
func TestRule22(t *testing.T) {
	for name, c := range map[string]struct{ before, after string }{
		"to private": {"", tailHost},
		"to Wi-Fi":   {tailHost, ""},
		"renamed":    {tailHost, "other.tail1234.ts.net:47802"},
	} {
		private := &fakePrivate{host: c.before}
		r := newRig(t, with(private))
		id, encoded, _ := r.pairing.New(model.FullControl(), auth.PairLife)
		secret, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		build := phoneRequest
		if c.before != "" {
			build = proxyRequest
		}
		req := build("POST", "/api/pair", pairBody(id, "Pixel"))
		req.Header.Set("X-Deck-Auth", signature(id, secret, "POST", "/api/pair", pairBody(id, "Pixel"), time.Now()))
		// The request is checked with the old state; the switch follows.
		after := c.after
		private.later = &after
		wantError(t, serve(r.phone, req), http.StatusGone, "gone", "This code has expired")
		if n := len(r.store.Devices()); n != 0 {
			t.Errorf("%s: %d devices", name, n)
		}
	}

	t.Run("own certificate", rule22Own)
}
