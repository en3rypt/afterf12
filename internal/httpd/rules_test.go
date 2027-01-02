package httpd

// One test for each security rule of spec 3.10.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/auth"
	"deck/internal/claudecli"
	"deck/internal/model"
	"deck/web"
)

// phoneAPI is every route of the phone API that needs a signature.
var phoneAPI = []struct{ method, path, body string }{
	{"GET", "/api/events", ""},
	{"GET", "/api/run?id=r_1", ""},
	{"GET", "/api/repo?id=x", ""},
	{"GET", "/api/talk?id=x", ""},
	{"POST", "/api/pair", `{"pairId":"p_1","name":"x"}`},
	{"POST", "/api/press", `{"rid":"a","keyId":"k_app1","held":false}`},
	{"POST", "/api/slide", `{"rid":"f","keyId":"k_slider","value":40}`},
	{"POST", "/api/approval", `{"rid":"b","id":"x","decision":"allow","held":true}`},
	{"POST", "/api/session", `{"rid":"c","sessionId":"x","op":"jump","held":false}`},
	{"POST", "/api/run/cancel", `{"rid":"d","runId":"x"}`},
	{"POST", "/api/unpair", `{"rid":"e"}`},
	{"POST", "/api/outcome", `{"rid":"j","of":"a"}`},
	{"POST", "/api/push", `{"rid":"g","endpoint":"x","p256dh":"x","auth":"x","done":false}`},
	{"POST", "/api/push/off", `{"rid":"h"}`},
	{"POST", "/api/push/test", `{"rid":"i"}`},
}

var adminAPI = []struct{ method, path string }{
	{"GET", "/admin/config"}, {"PUT", "/admin/config"}, {"GET", "/admin/apps"}, {"GET", "/admin/path?p=/"},
	{"POST", "/admin/pair"}, {"GET", "/admin/pair?id=x"}, {"GET", "/admin/devices"},
	{"DELETE", "/admin/pair?id=x"},
	{"PATCH", "/admin/devices/d_1"}, {"DELETE", "/admin/devices/d_1"},
	{"POST", "/admin/macro/run"}, {"POST", "/admin/macro/cancel"}, {"GET", "/admin/macro/run?id=x"},
	{"GET", "/admin/claude?scope=user"}, {"POST", "/admin/claude/plan"}, {"POST", "/admin/claude/install"},
	{"POST", "/admin/claude/uninstall"}, {"GET", "/admin/system"}, {"PUT", "/admin/system"},
	{"POST", "/admin/release"}, {"POST", "/admin/quit"},
	{"GET", "/admin/private"}, {"POST", "/admin/private"},
	{"GET", "/admin/own"}, {"POST", "/admin/own"},
	{"GET", "/admin/codex"}, {"POST", "/admin/codex/plan"}, {"POST", "/admin/codex/install"},
	{"POST", "/admin/codex/uninstall"},
	{"GET", "/admin/git"},
	{"GET", "/admin/usage"}, {"POST", "/admin/usage/plan"}, {"POST", "/admin/usage/install"},
	{"POST", "/admin/usage/uninstall"},
	{"GET", "/admin/push"}, {"POST", "/admin/push/test"},
	{"GET", "/admin/input"}, {"POST", "/admin/input/ask"},
	{"GET", "/admin/arrivals"},
	{"GET", "/admin/style"}, {"POST", "/admin/style/resolve"}, {"POST", "/admin/style/export"},
	{"POST", "/admin/style/read"},
}

// Rule 1: the LAN port serves no admin or hook route.
func TestRule01(t *testing.T) {
	r := newRig(t)
	token, code := r.token(), r.tokens.NewCode()
	routes := slices.Clone(adminAPI)
	for _, event := range claudecli.Events() {
		routes = append(routes, struct{ method, path string }{"POST", "/hook/v1/" + event})
	}
	for _, route := range []struct{ method, path string }{
		{"POST", "/admin/login"}, {"POST", "/admin/open"}, {"GET", "/admin/"}, {"GET", "/s/admin/admin.js"},
	} {
		routes = append(routes, route)
	}
	for _, route := range routes {
		req := phoneRequest(route.method, route.path, `{"code":"`+code+`"}`)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Deck-Hook", r.store.HookToken())
		req.Header.Set("X-Deck-Control", r.store.ControlToken())
		wantError(t, serve(r.phone, req), http.StatusNotFound, "notfound", "Not found")
	}
	if _, ok := r.tokens.Login(code); !ok {
		t.Error("the phone port used up a login code")
	}
}

// Rule 2: an /api/* request without a valid signature gets 401 and does
// nothing.
func TestRule02(t *testing.T) {
	r := newRig(t)
	d := r.addDevice("iPhone")
	pending := r.hook("Read", map[string]any{"file_path": "/etc/hosts"})
	before := r.store.Devices()

	routes := append(slices.Clone(phoneAPI),
		struct{ method, path, body string }{"GET", "/api/nope", ""},
		struct{ method, path, body string }{"DELETE", "/api/press", ""})
	headers := map[string]func(method, path, body string) string{
		"none":    func(string, string, string) string { return "" },
		"garbage": func(string, string, string) string { return "v1 " + d.id + " 1 2 3" },
		"wrong key": func(method, path, body string) string {
			return signature(d.id, make([]byte, 32), method, path, body, time.Now())
		},
		"unknown device": func(method, path, body string) string {
			return signature("d_0000000000000000", d.key, method, path, body, time.Now())
		},
	}
	address := 0
	for name, header := range headers {
		for _, route := range routes {
			body := strings.Replace(route.body, `"x"`, strconv.Quote(pending.approval.ID), 1)
			// A new address each time, so that the limiter stays out of it.
			address++
			req := request(route.method, route.path, body, "10.0."+strconv.Itoa(address)+".1:5000", phoneHost)
			if h := header(route.method, route.path, body); h != "" {
				req.Header.Set("X-Deck-Auth", h)
			}
			w := serve(r.phone, req)
			if w.Code != http.StatusUnauthorized {
				t.Errorf("%s, %s %s: status %d", name, route.method, route.path, w.Code)
			}
			wantError(t, w, http.StatusUnauthorized, "auth", "This phone isn't paired")
		}
	}
	if calls := r.fake.Calls(); len(calls) != 0 {
		t.Errorf("calls = %v", calls)
	}
	if !reflect.DeepEqual(before, r.store.Devices()) {
		t.Error("the devices changed")
	}
	select {
	case <-pending.done:
		t.Error("the approval was answered")
	default:
	}
}

// Rule 3: a reused nonce, a time more than 60 s off or a changed body gets 401.
func TestRule03(t *testing.T) {
	r := newRig(t)
	d := r.addDevice("iPhone")
	body := `{"rid":"r1","keyId":"k_app1","held":false}`
	header := signature(d.id, d.key, "POST", "/api/press", body, time.Now())
	send := func(path, body, header string) int {
		req := phoneRequest("POST", path, body)
		req.Header.Set("X-Deck-Auth", header)
		return serve(r.phone, req).Code
	}
	if code := send("/api/press", body, header); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if code := send("/api/press", body, header); code != http.StatusUnauthorized {
		t.Errorf("reused nonce: status %d", code)
	}
	other := strings.Replace(body, "r1", "r2", 1)
	fresh := signature(d.id, d.key, "POST", "/api/press", body, time.Now())
	if code := send("/api/press", other, fresh); code != http.StatusUnauthorized {
		t.Errorf("changed body: status %d", code)
	}
	if code := send("/api/unpair", body, fresh); code != http.StatusUnauthorized {
		t.Errorf("changed path: status %d", code)
	}
	for _, off := range []time.Duration{-61 * time.Second, 62 * time.Second} {
		req := phoneRequest("POST", "/api/press", other)
		req.Header.Set("X-Deck-Auth", signature(d.id, d.key, "POST", "/api/press", other, time.Now().Add(off)))
		got := wantError(t, serve(r.phone, req), http.StatusUnauthorized, "clock", "The phone's clock is off")
		if now := time.UnixMilli(got.Now); time.Since(now).Abs() > 5*time.Second {
			t.Errorf("now = %v", now)
		}
	}
	if calls := r.fake.CallsTo("OpenApp"); len(calls) != 1 {
		t.Errorf("the key ran %d times", len(calls))
	}
}

// Rule 4: only this computer's own names, with the right port. The admin port
// takes only localhost and 127.0.0.1. While private, the phone port takes the
// private name over HTTPS and this computer only.
func TestRule04(t *testing.T) {
	r := newRig(t)
	config, rev := r.store.Config()
	config.Settings.ExtraHosts = model.List[string]{"desk.example.net"}
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	servers := []struct {
		name string
		h    http.Handler
		port string
		req  func(method, target, body string) *http.Request
		own  []string // the names it answers to
	}{
		{"phone", r.phone, "47800", phoneRequest,
			[]string{lanIP, "macbook.local", "MacBook.local", "localhost", "127.0.0.1", "desk.example.net"}},
		{"admin", r.admin, "47801", adminRequest, []string{"localhost", "LocalHost", "127.0.0.1"}},
	}
	for _, s := range servers {
		for _, host := range s.own {
			req := s.req("GET", "/", "")
			req.Host = host + ":" + s.port
			if w := serve(s.h, req); w.Code != http.StatusOK {
				t.Errorf("%s, Host %s: status %d", s.name, req.Host, w.Code)
			}
		}
		// While the private connection is off, its name is not one of them.
		for _, host := range []string{
			tailHost, tailName + ":" + s.port,
			"evil.example:" + s.port, lanIP + ":80", lanIP, "localhost", "8.8.8.8:" + s.port,
			"192.168.0.99:" + s.port, "macbook.local.evil.example:" + s.port, "other.local:" + s.port, "",
			"[::1]:" + s.port,
		} {
			for _, path := range []string{"/", "/ping", "/admin/config", "/api/events"} {
				req := s.req("GET", path, "")
				req.Host = host
				wantError(t, serve(s.h, req), http.StatusForbidden, "forbidden", "This address isn't allowed")
			}
		}
	}

	t.Run("admin names", rule04AdminNames)
	t.Run("private", rule04Private)
	t.Run("own certificate", rule04Own)
}

// The admin port does not answer to the names of the network.
func rule04AdminNames(t *testing.T) {
	private := &fakePrivate{}
	r := newRig(t, with(private))
	config, rev := r.store.Config()
	config.Settings.ExtraHosts = model.List[string]{"desk.example.net"}
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	for _, on := range []string{"", tailHost} {
		private.set(on)
		for _, host := range []string{lanIP + ":47801", "macbook.local:47801", "desk.example.net:47801", tailName + ":47801", tailHost} {
			for _, path := range []string{"/", "/admin/config", "/hook/v1/Stop"} {
				req := adminRequest("GET", path, "")
				req.Host = host
				wantError(t, serve(r.admin, req), http.StatusForbidden, "forbidden", "This address isn't allowed")
			}
		}
	}
}

// While private, the phone port answers to the private name over HTTPS, and to
// this computer without a proxy.
func rule04Private(t *testing.T) {
	r := newRig(t, with(&fakePrivate{host: tailHost}))
	config, rev := r.store.Config()
	config.Settings.ExtraHosts = model.List[string]{"desk.example.net"}
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	ask := func(host string, header ...string) *httptest.ResponseRecorder {
		req := proxyRequest("GET", "/", "")
		req.Header = http.Header{}
		req.Host = host
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Add(header[i], header[i+1])
		}
		return serve(r.phone, req)
	}
	wantOK(t, ask(tailHost, "X-Forwarded-Proto", "https"))
	wantOK(t, ask(strings.ToUpper(tailHost), "X-Forwarded-Proto", "https"))
	wantOK(t, ask("localhost:47800"))
	wantOK(t, ask("127.0.0.1:47800"))

	refused := func(w *httptest.ResponseRecorder) {
		t.Helper()
		wantError(t, w, http.StatusForbidden, "forbidden", "This address isn't allowed")
	}
	refused(ask(tailHost))
	refused(ask(tailHost, "X-Forwarded-Proto", "http"))
	refused(ask(tailHost, "X-Forwarded-Proto", "http", "X-Forwarded-Proto", "https"))
	refused(ask(tailHost, "X-Forwarded-Proto", "https, http"))
	for _, host := range []string{
		tailName, tailName + ":47800", tailName + ":443", "other.tail1234.ts.net:47802", ":47802",
		lanIP + ":47800", "macbook.local:47800", "desk.example.net:47800", "127.0.0.1:47802", "localhost", "",
	} {
		refused(ask(host))
		refused(ask(host, "X-Forwarded-Proto", "https"))
	}
	for _, header := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Server"} {
		refused(ask("localhost:47800", header, "x"))
		refused(ask("127.0.0.1:47800", header, "https"))
	}

	// A name that is not known lets nothing through but this computer itself.
	nameless := newRig(t, with(&fakePrivate{host: ":47802"}))
	req := proxyRequest("GET", "/", "")
	req.Host = ":47802"
	wantError(t, serve(nameless.phone, req), http.StatusForbidden, "forbidden", "This address isn't allowed")
}

// Rule 5: a foreign Origin gets 403, and the admin port also checks
// Sec-Fetch-Site.
func TestRule05(t *testing.T) {
	r := newRig(t)
	with := func(req *http.Request, name, value string) *http.Request {
		req.Header.Set(name, value)
		return req
	}
	foreign := []string{"http://evil.example", "null", "https://" + phoneHost, "http://" + lanIP, "http://" + lanIP + ":3000", ""}
	for _, origin := range foreign {
		for _, path := range []string{"/", "/s/shared/tokens.css", "/api/events"} {
			w := serve(r.phone, with(phoneRequest("GET", path, ""), "Origin", origin))
			wantError(t, w, http.StatusForbidden, "forbidden", "This page isn't allowed")
		}
		w := serve(r.phone, with(phoneRequest("GET", "/ping", ""), "Origin", origin))
		if w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("/ping from %q: status %d, headers %v", origin, w.Code, w.Header())
		}
		w = serve(r.admin, with(adminRequest("GET", "/", ""), "Origin", origin))
		wantError(t, w, http.StatusForbidden, "forbidden", "")
	}
	if w := serve(r.phone, with(phoneRequest("GET", "/", ""), "Origin", "http://"+phoneHost)); w.Code != http.StatusOK {
		t.Errorf("own origin: status %d", w.Code)
	}
	if w := serve(r.admin, with(adminRequest("GET", "/", ""), "Origin", "http://"+adminHost)); w.Code != http.StatusOK {
		t.Errorf("own origin, admin: status %d", w.Code)
	}
	for _, site := range []string{"same-origin", "none"} {
		if w := serve(r.admin, with(adminRequest("GET", "/", ""), "Sec-Fetch-Site", site)); w.Code != http.StatusOK {
			t.Errorf("Sec-Fetch-Site %s: status %d", site, w.Code)
		}
	}
	for _, site := range []string{"cross-site", "same-site", ""} {
		for _, path := range []string{"/", "/admin/config"} {
			w := serve(r.admin, with(adminRequest("GET", path, ""), "Sec-Fetch-Site", site))
			wantError(t, w, http.StatusForbidden, "forbidden", "")
		}
	}

	t.Run("private", rule05Private)
	t.Run("own certificate", rule05Own)
}

// Under the private name the own origin is the HTTPS one.
func rule05Private(t *testing.T) {
	r := newRig(t, with(&fakePrivate{host: tailHost}))
	ask := func(req *http.Request, origin string) *httptest.ResponseRecorder {
		req.Header.Set("Origin", origin)
		return serve(r.phone, req)
	}
	d := r.addDevice("iPhone")
	wantOK(t, ask(proxyRequest("GET", "/", ""), "https://"+tailHost))
	const body = `{"rid":"r1","keyId":"k_app1","held":false}`
	press := proxyRequest("POST", "/api/press", body)
	press.Header.Set("X-Deck-Auth", signature(d.id, d.key, "POST", "/api/press", body, time.Now()))
	wantOK(t, ask(press, "https://"+tailHost))

	for _, origin := range []string{
		"http://" + tailHost, "https://" + tailName, "https://" + tailName + ":443", "https://evil.example",
		"http://" + phoneHost, "http://127.0.0.1:47800", "null", "",
	} {
		w := ask(proxyRequest("GET", "/", ""), origin)
		wantError(t, w, http.StatusForbidden, "forbidden", "This page isn't allowed")
	}
	// This computer keeps its own origin.
	local := func() *http.Request {
		return request("GET", "/", "", "127.0.0.1:50000", "127.0.0.1:47800")
	}
	wantOK(t, ask(local(), "http://127.0.0.1:47800"))
	wantError(t, ask(local(), "https://127.0.0.1:47800"), http.StatusForbidden, "forbidden", "This page isn't allowed")
}

// Rule 6: both ends of a connection to the LAN port are private or loopback.
func TestRule06(t *testing.T) {
	r := newRig(t)
	ping := func(from, to string) int {
		return serve(r.phone, request("GET", "/ping", "", from, to)).Code
	}
	for _, from := range []string{"192.168.0.20:1", "10.1.2.3:1", "172.16.9.9:1", "127.0.0.1:1", "[::1]:1", "[fd00::2]:1", "[::ffff:192.168.0.20]:1"} {
		if code := ping(from, phoneHost); code != http.StatusOK {
			t.Errorf("from %s: status %d", from, code)
		}
	}
	for _, from := range []string{"8.8.8.8:1", "172.32.0.1:1", "169.254.0.5:1", "100.64.0.1:1", "[2001:db8::1]:1", "[::ffff:8.8.8.8]:1", "nonsense"} {
		w := serve(r.phone, request("GET", "/ping", "", from, phoneHost))
		wantError(t, w, http.StatusForbidden, "forbidden", "Only this network can connect")
	}
	if code := ping("192.168.0.20:1", "203.0.113.5:47800"); code != http.StatusForbidden {
		t.Errorf("public local address: status %d", code)
	}
	noLocal := phoneRequest("GET", "/ping", "")
	noLocal = noLocal.WithContext(t.Context())
	if code := serve(r.phone, noLocal).Code; code != http.StatusForbidden {
		t.Errorf("unknown local address: status %d", code)
	}

	t.Run("private", rule06Private)
	t.Run("own certificate", rule06Own)
}

// While private, both ends must be this computer. It is checked for every
// request, so a connection from the network that was open before the switch is
// useless too.
func rule06Private(t *testing.T) {
	private := &fakePrivate{}
	r := newRig(t, with(private))
	d := r.addDevice("iPhone")
	wantOK(t, serve(r.phone, signed(d, "POST", "/api/press", `{"rid":"r1","keyId":"k_app1","held":false}`)))

	private.set(tailHost)
	ran := len(r.fake.Calls())
	const body = `{"rid":"r2","keyId":"k_app1","held":false}`
	for _, c := range []struct{ from, to, host string }{
		{"192.168.0.20:1", phoneHost, phoneHost}, // opened before the switch
		{"192.168.0.20:1", phoneHost, tailHost},
		{"192.168.0.20:1", "127.0.0.1:47800", tailHost},
		{"127.0.0.1:1", phoneHost, tailHost},
		{"100.64.0.7:1", "127.0.0.1:47800", tailHost},
		{"nonsense", "127.0.0.1:47800", tailHost},
	} {
		req := request("POST", "/api/press", body, c.from, c.to)
		req.Host = c.host
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Deck-Auth", signature(d.id, d.key, "POST", "/api/press", body, time.Now()))
		wantError(t, serve(r.phone, req), http.StatusForbidden, "forbidden", "Only this network can connect")
	}
	noLocal := proxyRequest("GET", "/ping", "")
	noLocal = noLocal.WithContext(t.Context())
	wantError(t, serve(r.phone, noLocal), http.StatusForbidden, "forbidden", "Only this network can connect")
	if len(r.fake.Calls()) != ran {
		t.Errorf("calls = %v", r.fake.Calls())
	}

	for _, ends := range [][2]string{{"127.0.0.1:1", "127.0.0.1:47800"}, {"[::1]:1", "[::1]:47800"}} {
		req := request("GET", "/ping", "", ends[0], ends[1])
		req.Host = tailHost
		req.Header.Set("X-Forwarded-Proto", "https")
		wantOK(t, serve(r.phone, req))
	}
}

// pairWith asks to pair, signed with the secret of an offer.
func (r *rig) pairWith(id string, secret []byte, body string) (int, []byte) {
	req := phoneRequest("POST", "/api/pair", body)
	req.Header.Set("X-Deck-Auth", signature(id, secret, "POST", "/api/pair", body, time.Now()))
	w := serve(r.phone, req)
	return w.Code, w.Body.Bytes()
}

func (r *rig) offer() (id string, secret []byte) {
	r.t.Helper()
	id, encoded, _ := r.pairing.New(model.FullControl(), auth.PairLife)
	secret, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		r.t.Fatal(err)
	}
	return id, secret
}

func pairBody(id, name string) string {
	return `{"pairId":"` + id + `","name":"` + name + `"}`
}

// Rule 7: a pairing secret works once and dies after 2 minutes.
func TestRule07(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		id, secret := r.offer()
		code, body := r.pairWith(id, secret, pairBody(id, "iPhone"))
		if code != http.StatusOK {
			t.Fatalf("status = %d, %s", code, body)
		}
		if code, _ := r.pairWith(id, secret, pairBody(id, "Intruder")); code != http.StatusUnauthorized {
			t.Errorf("second use: status %d", code)
		}

		// Its phone opens its stream, so that the pairing is kept.
		r.phone.claims.claim(r.store.Devices()[0].ID)

		id, secret = r.offer()
		time.Sleep(2 * time.Minute)
		if code, _ := r.pairWith(id, secret, pairBody(id, "Late")); code != http.StatusUnauthorized {
			t.Errorf("after 2 minutes: status %d", code)
		}

		id, secret = r.offer()
		time.Sleep(2*time.Minute - time.Second)
		if code, body := r.pairWith(id, secret, pairBody(id, "Just")); code != http.StatusOK {
			t.Errorf("just in time: status %d, %s", code, body)
		}
		if n := len(r.store.Devices()); n != 2 {
			t.Errorf("%d devices", n)
		}
	})
}

// Rule 8: 10 auth failures in a minute from one address give 429 for 60 s.
func TestRule08(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		d := r.addDevice("iPhone")
		press := func(rid string) *http.Request {
			return signed(d, "POST", "/api/press", `{"rid":"`+rid+`","keyId":"k_app1","held":false}`)
		}
		// A wrong clock is not a failed sign-in.
		for range 20 {
			req := phoneRequest("GET", "/api/events", "")
			req.Header.Set("X-Deck-Auth", signature(d.id, d.key, "GET", "/api/events", "", time.Now().Add(-time.Hour)))
			wantError(t, serve(r.phone, req), http.StatusUnauthorized, "clock", "")
		}
		wantOK(t, serve(r.phone, press("first")))

		for range 10 {
			wantError(t, serve(r.phone, phoneRequest("GET", "/api/events", "")), http.StatusUnauthorized, "auth", "")
		}
		wantError(t, serve(r.phone, press("blocked")), http.StatusTooManyRequests, "limited", "Too many attempts")
		wantError(t, serve(r.phone, phoneRequest("GET", "/", "")), http.StatusTooManyRequests, "limited", "")

		other := press("other")
		other.RemoteAddr = "192.168.0.21:50000"
		wantOK(t, serve(r.phone, other))

		time.Sleep(59 * time.Second)
		wantError(t, serve(r.phone, press("still")), http.StatusTooManyRequests, "limited", "")
		time.Sleep(time.Second)
		wantOK(t, serve(r.phone, press("again")))

		// Failed pairing counts too.
		for range 10 {
			if code, _ := r.pairWith("p_nothing", []byte("secret"), pairBody("p_nothing", "x")); code != http.StatusUnauthorized {
				t.Fatalf("pair: status %d", code)
			}
		}
		wantError(t, serve(r.phone, press("after pairing")), http.StatusTooManyRequests, "limited", "")
	})

	t.Run("private", rule08Private)
}

// Behind the proxy every request comes from 127.0.0.1, so failures under the
// private name are counted by the last valid address in X-Forwarded-For.
func rule08Private(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		private := &fakePrivate{host: tailHost}
		r := newRig(t, with(private))
		from := func(method, path string, forwarded []string) *httptest.ResponseRecorder {
			req := proxyRequest(method, path, "")
			req.Header.Del("X-Forwarded-For")
			for _, f := range forwarded {
				req.Header.Add("X-Forwarded-For", f)
			}
			return serve(r.phone, req)
		}

		// What a phone puts in front of the proxy's address changes nothing.
		for i := range 10 {
			forwarded := []string{"10.9.9." + strconv.Itoa(i) + ", 100.64.0.7"}
			wantError(t, from("GET", "/api/events", forwarded), http.StatusUnauthorized, "auth", "")
		}
		for name, forwarded := range map[string][]string{
			"the same":            {"100.64.0.7"},
			"with junk behind":    {"100.64.0.7, not-an-address"},
			"in the earlier line": {"100.64.0.7", "junk"},
			"in the later line":   {"100.64.0.99", "100.64.0.7"},
			"mapped":              {"::ffff:100.64.0.7"},
		} {
			if code := from("GET", "/", forwarded).Code; code != http.StatusTooManyRequests {
				t.Errorf("%s: status %d", name, code)
			}
		}
		for name, forwarded := range map[string][]string{
			"another phone":   {"100.64.0.8"},
			"another at last": {"100.64.0.7, 100.64.0.8"},
			"no address":      nil,
			"only junk":       {"junk"},
		} {
			if code := from("GET", "/", forwarded).Code; code != http.StatusOK {
				t.Errorf("%s: status %d", name, code)
			}
		}
		// This computer itself is counted by where it connects from.
		local := request("GET", "/", "", "127.0.0.1:50000", "127.0.0.1:47800")
		wantOK(t, serve(r.phone, local))
		time.Sleep(time.Minute)
		if code := from("GET", "/", []string{"100.64.0.7"}).Code; code != http.StatusOK {
			t.Errorf("after a minute: status %d", code)
		}

		// While private is off, the header is not believed.
		private.set("")
		for i := range 10 {
			req := phoneRequest("GET", "/api/events", "")
			req.Header.Set("X-Forwarded-For", "100.64.1."+strconv.Itoa(i))
			wantError(t, serve(r.phone, req), http.StatusUnauthorized, "auth", "")
		}
		wantError(t, serve(r.phone, phoneRequest("GET", "/", "")), http.StatusTooManyRequests, "limited", "")
	})
}

// Rule 9: revoking a device closes its stream within 1 s, and its next request
// gets 401.
func TestRule09(t *testing.T) {
	r := newRig(t)
	s := server(t, r.phone)
	gone, stays := r.addDevice("Old"), r.addDevice("New")
	lost := openStream(t, s, gone).ready(t)
	kept := openStream(t, s, stays).ready(t)

	wantOK(t, r.editor("DELETE", "/admin/devices/"+gone.id, ""))
	if !lost.ended(10 * time.Second) {
		t.Fatal("the stream of the removed phone is still open")
	}
	wantError(t, r.post(gone, "/api/press", `{"rid":"r1","keyId":"k_app1","held":false}`),
		http.StatusUnauthorized, "auth", "")
	if again := openStream(t, s, gone); again.status != http.StatusUnauthorized {
		t.Errorf("new stream: status %d", again.status)
	}
	if kept.ended(100 * time.Millisecond) {
		t.Error("the other phone lost its stream")
	}

	// A phone that removes itself is treated the same.
	wantOK(t, r.post(stays, "/api/unpair", `{"rid":"r2"}`))
	if !kept.ended(10 * time.Second) {
		t.Error("the stream is still open after unpair")
	}
	wantError(t, r.post(stays, "/api/press", `{"rid":"r3","keyId":"k_app1","held":false}`),
		http.StatusUnauthorized, "auth", "")
	if len(r.fake.Calls()) != 0 {
		t.Errorf("calls = %v", r.fake.Calls())
	}
}

// jsonNames lists the members a JSON value of type t can have. A field tagged
// "-" is none: it is neither read nor written.
func jsonNames(t reflect.Type) []string {
	var names []string
	for _, field := range reflect.VisibleFields(t) {
		if field.Anonymous || field.Tag.Get("json") == "-" {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Rule 10: no field of the phone API carries a command, path, URL or script,
// and unknown fields get 400.
func TestRule10(t *testing.T) {
	// A new field in a request must be looked at before it is added here.
	for _, tt := range []struct {
		request any
		fields  string
	}{
		{model.PairRequest{}, "name pairId"},
		{model.PressRequest{}, "held keyId rid"},
		{model.SlideRequest{}, "keyId rid value"},
		{model.ApprovalRequest{}, "answers decision held id interrupt reasonId rid suggestion"},
		{model.SessionRequest{}, "held op promptId rid sessionId"},
		{model.CancelRequest{}, "rid runId"},
		{model.UnpairRequest{}, "rid"},
		{model.OutcomeRequest{}, "of rid"},
		{model.PushRequest{}, "auth done endpoint p256dh rid"},
	} {
		if got := strings.Join(jsonNames(reflect.TypeOf(tt.request)), " "); got != tt.fields {
			t.Errorf("%T has the fields %q, want %q", tt.request, got, tt.fields)
		}
	}

	r := newRig(t)
	d := r.addDevice("iPhone")
	for i, extra := range []string{`"command":"ls"`, `"path":"/etc"`, `"url":"http://a"`, `"script":"x"`} {
		r.phone.rate.times = nil // more requests than one phone may send in a second
		for _, route := range phoneAPI {
			if route.method != "POST" || route.path == "/api/pair" {
				continue
			}
			body := strings.Replace(route.body, `"rid":"`, `"rid":"`+strconv.Itoa(i)+route.path[5:8], 1)
			body = strings.TrimSuffix(body, "}") + "," + extra + "}"
			wantError(t, r.post(d, route.path, body), http.StatusBadRequest, "invalid", "The request isn't valid")
		}
		id, secret := r.offer()
		body := `{"pairId":"` + id + `","name":"x",` + extra + `}`
		if code, _ := r.pairWith(id, secret, body); code != http.StatusBadRequest {
			t.Errorf("pair with %s: status %d", extra, code)
		}
	}
	if len(r.fake.Calls()) != 0 || len(r.store.Devices()) != 1 {
		t.Errorf("something happened: %v, %d devices", r.fake.Calls(), len(r.store.Devices()))
	}
}

// Rule 11: an approval ID works once, a hold item needs a hold, and a truncated
// item cannot be allowed.
func TestRule11(t *testing.T) {
	r := newRig(t)
	d := r.addDevice("iPhone")
	decide := func(rid, id, decision string, hold bool) (int, model.ErrorResponse) {
		body, err := json.Marshal(model.ApprovalRequest{RID: rid, ID: id, Decision: model.Decision{Choice: decision, Held: hold}})
		if err != nil {
			t.Fatal(err)
		}
		w := r.post(d, "/api/approval", string(body))
		if w.Code == http.StatusOK {
			return w.Code, model.ErrorResponse{}
		}
		return w.Code, decode[model.ErrorResponse](t, w)
	}

	h := r.hook("Bash", map[string]any{"command": "rm -rf build"})
	if h.approval.Tier != model.TierHold {
		t.Fatalf("tier = %s", h.approval.Tier)
	}
	if code, e := decide("1", h.approval.ID, "allow", false); code != 409 || e.Error != "hold" || e.Message != "Hold to approve" {
		t.Errorf("without a hold: %d %+v", code, e)
	}
	if code, e := decide("2", h.approval.ID, "allow", true); code != 200 {
		t.Fatalf("with a hold: %d %+v", code, e)
	}
	if reply := h.wait(t); !strings.Contains(reply, `"behavior":"allow"`) {
		t.Errorf("reply = %s", reply)
	}
	if code, e := decide("3", h.approval.ID, "allow", true); code != 410 || e.Error != "gone" || e.Message != "Already answered" {
		t.Errorf("second use: %d %+v", code, e)
	}

	cut := r.hook("Bash", map[string]any{"command": strings.Repeat("a", 70<<10)})
	if !cut.approval.Truncated {
		t.Fatal("not truncated")
	}
	if code, e := decide("4", cut.approval.ID, "allow", true); code != 400 || e.Error != "invalid" {
		t.Errorf("truncated: %d %+v", code, e)
	} else {
		checkMessage(t, e.Message)
	}
	if code, e := decide("5", cut.approval.ID, "deny", false); code != 200 {
		t.Errorf("deny of a truncated item: %d %+v", code, e)
	}
	if reply := cut.wait(t); !strings.Contains(reply, `"behavior":"deny"`) {
		t.Errorf("reply = %s", reply)
	}
}

// Rule 12: being on this computer is not enough.
func TestRule12(t *testing.T) {
	var opened int
	r := newRig(t, func(d *Deps) { d.OpenEditor = func() { opened++ } })

	for _, route := range append(slices.Clone(adminAPI),
		struct{ method, path string }{"GET", "/admin/nope"}, struct{ method, path string }{"GET", "/admin/login"}) {
		for _, header := range []string{"", "Bearer ", "Bearer wrong", r.token()} {
			req := adminRequest(route.method, route.path, "{}")
			if header != "" {
				req.Header.Set("Authorization", header)
			}
			wantError(t, serve(r.admin, req), 401, "auth", "Open the editor from the menu bar icon")
		}
	}

	code := r.tokens.NewCode()
	login := func() int {
		w := serve(r.admin, adminRequest("POST", "/admin/login", `{"code":"`+code+`"}`))
		if w.Code == 200 {
			token := decode[model.LoginResponse](t, w).Token
			req := adminRequest("GET", "/admin/config", "")
			req.Header.Set("Authorization", "Bearer "+token)
			wantOK(t, serve(r.admin, req))
		}
		return w.Code
	}
	if first, second := login(), login(); first != 200 || second != 401 {
		t.Errorf("login: %d then %d", first, second)
	}

	body := `{"session_id":"s","cwd":"/tmp","hook_event_name":"Stop"}`
	hook := func(token, origin string) int {
		req := adminRequest("POST", "/hook/v1/Stop", body)
		if token != "" {
			req.Header.Set("X-Deck-Hook", token)
		}
		if origin != "-" {
			req.Header.Set("Origin", origin)
		}
		w := serve(r.admin, req)
		if w.Code != 200 {
			wantError(t, w, w.Code, "forbidden", "")
		} else if w.Body.Len() != 0 {
			t.Errorf("hook reply = %q", w.Body)
		}
		return w.Code
	}
	if code := hook(r.store.HookToken(), "-"); code != 200 {
		t.Errorf("hook: status %d", code)
	}
	for _, token := range []string{"", "wrong", r.store.ControlToken(), r.store.HookToken() + "x"} {
		if code := hook(token, "-"); code != 403 {
			t.Errorf("hook with token %q: status %d", token, code)
		}
	}
	for _, origin := range []string{"http://" + adminHost, "http://evil.example", "null", ""} {
		if code := hook(r.store.HookToken(), origin); code != 403 {
			t.Errorf("hook with Origin %q: status %d", origin, code)
		}
	}

	open := func(token string) int {
		req := adminRequest("POST", "/admin/open", "")
		req.Header.Set("X-Deck-Control", token)
		return serve(r.admin, req).Code
	}
	if open("") != 401 || open(r.store.HookToken()) != 401 || opened != 0 {
		t.Error("the editor opened without the control token")
	}
	if open(r.store.ControlToken()) != 200 || opened != 1 {
		t.Errorf("the editor did not open: %d times", opened)
	}
}

// Rule 13: the security headers of both pages.
func TestRule13(t *testing.T) {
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
				t.Errorf("%s %s: %s = %q, want %q", req.Host, req.URL.Path, name, got, want)
			}
		}
	}
	r := newRig(t)
	for _, path := range []string{"/", "/s/phone/app.js", "/nope", "/ping", "/api/events"} {
		check(r.phone, phoneRequest("GET", path, ""), "'self' http://macbook.local:47800")
	}
	for _, path := range []string{"/", "/s/admin/admin.js", "/nope", "/admin/config"} {
		check(r.admin, adminRequest("GET", path, ""), "'self'")
	}
	refused := phoneRequest("GET", "/", "")
	refused.RemoteAddr = "8.8.8.8:1"
	check(r.phone, refused, "'self' http://macbook.local:47800")

	nameless := newRig(t, func(d *Deps) { d.Platform = noName{d.Platform} })
	check(nameless.phone, phoneRequest("GET", "/", ""), "'self'")
	check(nameless.admin, adminRequest("GET", "/", ""), "'self'")

	// While private, a page talks to its own origin only, and is not told of
	// the .local name.
	private := newRig(t, with(&fakePrivate{host: tailHost}))
	for _, path := range []string{"/", "/s/phone/app.js", "/nope", "/ping", "/api/events"} {
		check(private.phone, proxyRequest("GET", path, ""), "'self'")
	}
	check(private.phone, request("GET", "/", "", "127.0.0.1:50000", "127.0.0.1:47800"), "'self'")
	check(private.phone, refused, "'self'")
	check(private.admin, adminRequest("GET", "/", ""), "'self'")
	ping := func(h http.Handler, req *http.Request) string {
		return decode[model.PingResponse](t, serve(h, req)).Local
	}
	if got := ping(private.phone, proxyRequest("GET", "/ping", "")); got != "" {
		t.Errorf("/ping while private: local = %q", got)
	}
	if got := ping(r.phone, phoneRequest("GET", "/ping", "")); got != "macbook.local" {
		t.Errorf("/ping: local = %q", got)
	}

	t.Run("own certificate", rule13Own)
}

// Rule 14: the pages build no HTML from text and run no text as code.
func TestRule14(t *testing.T) {
	banned := regexp.MustCompile(`(inner|outer)HTML|insertAdjacentHTML|(^|[^A-Za-z0-9_])eval\(|new Function`)
	handler := regexp.MustCompile(`<[^>]*\s(?i:on[a-z]+)\s*=|<script>|<script type="module">`)
	found := func(name, text string) bool {
		return banned.MatchString(text) || strings.HasSuffix(name, ".html") && handler.MatchString(text)
	}
	for name, sample := range map[string]string{
		"a.js": "node.innerHTML = x", "b.js": "n.outerHTML=x", "c.js": "n.insertAdjacentHTML('beforeend', x)",
		"d.js": "eval(x)", "e.html": `<button onclick="go()">`, "f.html": "<img\nonerror=x>",
	} {
		if !found(name, sample) {
			t.Fatalf("the check misses %q", sample)
		}
	}

	files := 0
	err := fs.WalkDir(web.FS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") && !strings.HasSuffix(path, ".html") {
			return err
		}
		data, err := fs.ReadFile(web.FS, path)
		if err != nil {
			return err
		}
		files++
		if found(path, string(data)) {
			t.Errorf("web/%s uses something banned", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 10 {
		t.Errorf("only %d files checked", files)
	}
}

// Rule 15: at most 3 streams for a device and 8 in total.
func TestRule15(t *testing.T) {
	r := newRig(t)
	s := server(t, r.phone)
	one, two, three := r.addDevice("1"), r.addDevice("2"), r.addDevice("3")
	open := func(d device) *stream { return openStream(t, s, d).ready(t) }

	first := open(one)
	second := open(one)
	open(one)
	open(one)
	if !first.ended(10 * time.Second) {
		t.Error("a fourth stream left the oldest one open")
	}
	if second.ended(100 * time.Millisecond) {
		t.Error("a fourth stream closed more than the oldest one")
	}
	for range 3 {
		open(two)
	}
	open(three)
	open(three)
	if n := r.hub.Phones(); n != 8 {
		t.Fatalf("%d streams", n)
	}
	if ninth := openStream(t, s, three); ninth.status != http.StatusTooManyRequests {
		t.Errorf("ninth stream: status %d", ninth.status)
	}
	req := signed(three, "GET", "/api/events", "")
	wantError(t, serve(r.phone, req), http.StatusTooManyRequests, "limited", "Too many phones connected")
	if n := r.hub.Phones(); n != 8 {
		t.Errorf("%d streams", n)
	}
}

// Rule 16: secrets, prompts and commands are never written to the log.
func TestRule16(t *testing.T) {
	logDuration(t)
	// A stand-in for claude that repeats what it was given and fails.
	script := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$*\" >&2\necho \"$*\"\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cli := claudecli.New(script, "/usr/bin:/bin", nil)
	r := newRig(t, func(d *Deps) { d.CLI = func() *claudecli.CLI { return cli } })

	// What a library writes on its own is caught too.
	oldLogger, oldOutput := slog.Default(), log.Writer()
	slog.SetDefault(slog.New(slog.NewTextHandler(r.log, nil)))
	t.Cleanup(func() {
		slog.SetDefault(oldLogger)
		log.SetOutput(oldOutput)
	})

	const (
		promptText  = "prompt-marker-run-the-suite"
		commandText = "command-marker --with-argument"
		clipText    = "clipboard-marker-text"
		urlText     = "https://url-marker.example/inside"
		newText     = "new-session-marker"
	)
	config, rev := r.store.Config()
	config.Prompts[0].Text = promptText
	for i := range config.Profiles[0].Pages[3].Keys {
		key := &config.Profiles[0].Pages[3].Keys[i]
		switch key.ID {
		case "k_clip":
			key.Action.Text = clipText
		case "k_url":
			key.Action.URL = urlText
		case "k_new":
			key.Action.Prompt = newText
		}
	}
	config.Macros[1].Steps = model.List[model.Step]{{Type: model.StepClipboard, Text: clipText}}
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	secrets := []string{promptText, commandText, clipText, urlText, "url-marker", newText, r.store.HookToken(), r.store.ControlToken()}

	// Pairing.
	code := r.tokens.NewCode()
	w := serve(r.admin, adminRequest("POST", "/admin/login", `{"code":"`+code+`"}`))
	token := decode[model.LoginResponse](t, w).Token
	offered := r.editor("POST", "/admin/pair", `{"may":["keys","macros","approve","sessions"]}`)
	wantOK(t, offered)
	offer := decode[model.PairOffer](t, offered)
	_, fragment, _ := strings.Cut(offer.URL, "#p=")
	id, encoded, _ := strings.Cut(fragment, ".")
	secret, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	status, body := r.pairWith(id, secret, pairBody(id, "iPhone"))
	if status != 200 {
		t.Fatalf("pair: %d %s", status, body)
	}
	var paired model.PairResponse
	if err := json.Unmarshal(body, &paired); err != nil {
		t.Fatal(err)
	}
	key, ok := r.store.DeviceKey(paired.DeviceID)
	if !ok {
		t.Fatal("no key")
	}
	d := device{paired.DeviceID, key}
	secrets = append(secrets, code, token, offer.URL, encoded, base64.RawURLEncoding.EncodeToString(key))

	// A code that cannot be drawn, with an error that repeats the address.
	r.fake.Fail("QRMatrix", errors.New("cannot draw "+urlText))
	wantError(t, r.editor("POST", "/admin/pair", ""), 500, "failed", "")

	// Presses that fail with errors repeating what was passed.
	for _, method := range []string{"OpenURL", "SetClipboard"} {
		r.fake.Fail(method, errors.New("cannot use "+urlText+" "+clipText+" "+promptText+" "+newText))
	}
	for i, keyID := range []string{"k_url", "k_new", "k_clip"} {
		wantError(t, r.post(d, "/api/press", `{"rid":"p`+strconv.Itoa(i)+`","keyId":"`+keyID+`","held":false}`), 500, "failed", "")
	}

	// A hook with a command, a session prompt and a refused signature.
	h := r.hook("Bash", map[string]any{"command": commandText})
	wantError(t, r.post(d, "/api/session",
		`{"rid":"s1","sessionId":"`+h.approval.SessionID+`","op":"prompt","held":false,"promptId":"pr_test"}`), 500, "failed", "")
	wantOK(t, r.post(d, "/api/approval", `{"rid":"a1","id":"`+h.approval.ID+`","decision":"deny","held":false}`))
	h.wait(t)
	header := signature(d.id, d.key, "POST", "/api/press", "other body", time.Now())
	refused := phoneRequest("POST", "/api/press", `{"rid":"z","keyId":"k_clip","held":false}`)
	refused.Header.Set("X-Deck-Auth", header)
	wantError(t, serve(r.phone, refused), 401, "auth", "")
	secrets = append(secrets, header[strings.LastIndexByte(header, ' ')+1:])

	// A macro whose step fails.
	if w := r.editor("POST", "/admin/macro/run", `{"macroId":"`+config.Macros[1].ID+`"}`); w.Code != 200 {
		t.Fatalf("macro: %d %s", w.Code, w.Body)
	}
	for deadline := time.Now().Add(time.Minute); r.macros.Runs()[0].Status == model.RunRunning; {
		if time.Now().After(deadline) {
			t.Fatal("the macro did not end")
		}
		time.Sleep(10 * time.Millisecond)
	}

	written := r.log.String()
	// The log is in use, so finding nothing in it means something.
	for _, want := range []string{"phone paired", "action failed", "hook"} {
		if !strings.Contains(written, want) {
			t.Errorf("the log lacks %q:\n%s", want, written)
		}
	}
	for _, s := range secrets {
		if s == "" {
			t.Fatal("an empty secret")
		}
		if strings.Contains(written, s) {
			t.Errorf("the log holds %q:\n%s", s, written)
		}
	}
}

// Rule 44: a code that the editor takes back stops working at once.
func TestRule44(t *testing.T) {
	r := newRig(t)
	// takeBack ends a code as the editor does and returns the answer.
	takeBack := func(id string) model.PairStatus {
		t.Helper()
		w := r.editor("DELETE", "/admin/pair?id="+id, "")
		wantOK(t, w)
		return decode[model.PairStatus](t, w)
	}

	id, secret := r.offer()
	if got := takeBack(id); got.Status != "expired" || got.Device != nil {
		t.Errorf("answer = %+v, want expired", got)
	}
	if status, body := r.pairWith(id, secret, pairBody(id, "Photo")); status != http.StatusUnauthorized {
		t.Errorf("a code taken back: status %d, %s", status, body)
	}
	if n := len(r.store.Devices()); n != 0 {
		t.Fatalf("%d phones are stored", n)
	}

	// Without the editor's token nothing ends.
	id, secret = r.offer()
	for _, header := range []string{"", "Bearer nonsense"} {
		req := adminRequest("DELETE", "/admin/pair?id="+id, "")
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		wantError(t, serve(r.admin, req), http.StatusUnauthorized, "auth", "")
	}
	if status, body := r.pairWith(id, secret, pairBody(id, "iPhone")); status != http.StatusOK {
		t.Fatalf("after a refused DELETE: status %d, %s", status, body)
	}

	// A phone that was quicker stays paired, and the editor is told of it.
	got := takeBack(id)
	devices := r.store.Devices()
	if len(devices) != 1 {
		t.Fatalf("%d phones are stored", len(devices))
	}
	if got.Status != "paired" || got.Device == nil || got.Device.ID != devices[0].ID || got.Device.Name != "iPhone" {
		t.Errorf("answer = %+v, want paired with the phone", got)
	}
}
