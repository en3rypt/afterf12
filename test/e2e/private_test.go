//go:build e2e

package e2e

// The private connection of section 29: the phone port for this computer only,
// reached through the stand-in for Tailscale of tailscale_test.go.

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	msgAddress     = "This address isn't allowed"
	msgPage        = "This page isn't allowed"
	msgNoPrivate   = "The private connection isn't available"
	msgRuleLeft    = "Tailscale still has the rule. To remove it, run: tailscale serve --https=47802 off"
	localName      = "macbook.local" // of the made-up system
	connectSelf    = "connect-src 'self';"
	forwardedProto = "X-Forwarded-Proto"
)

type privateView struct {
	On      bool   `json:"on"`
	State   string `json:"state"`
	Address string `json:"address"`
	Command string `json:"command"`
	Exposed bool   `json:"exposed"`
	Message string `json:"message"`
}

type systemView struct {
	Addresses []string `json:"addresses"`
	Private   bool     `json:"private"`
}

type pingAnswer struct {
	OK    bool   `json:"ok"`
	Local string `json:"local"`
}

func (d *deck) privateState(t *testing.T) privateView {
	t.Helper()
	return decode[privateView](t, d.admin(t, "GET", "/admin/private", nil))
}

// setPrivate asks for the switch and waits until it is done: while the state is
// "working", it asks again (section 30, item 1).
func (d *deck) setPrivate(t *testing.T, on bool) privateView {
	t.Helper()
	started := time.Now()
	view := decode[privateView](t, d.admin(t, "POST", "/admin/private", map[string]bool{"on": on}))
	for view.State == "working" {
		if time.Since(started) > patience {
			t.Fatalf("still switching after %v", time.Since(started))
		}
		time.Sleep(20 * time.Millisecond)
		view = d.privateState(t)
	}
	t.Logf("TIME switch to on=%v: %v", on, time.Since(started).Round(time.Millisecond))
	return view
}

// goPrivate turns the private connection on, which must work.
func (d *deck) goPrivate(t *testing.T) {
	t.Helper()
	if v := d.setPrivate(t, true); !v.On || v.State != "on" || v.Address != privateURL || v.Message != "" {
		t.Fatalf("turning on: %+v", v)
	}
}

func (d *deck) system(t *testing.T) systemView {
	t.Helper()
	return decode[systemView](t, d.admin(t, "GET", "/admin/system", nil))
}

// wifiHosts are the names with their port that a phone on the Wi-Fi would ask
// for: the .local name and this computer's network addresses, as the program
// itself lists them. No connection is made from the network: a request for one
// of these names is sent over loopback.
func (d *deck) wifiHosts(t *testing.T) (hosts []string, ips []netip.Addr) {
	t.Helper()
	port := strconv.Itoa(d.port)
	for _, a := range d.system(t).Addresses {
		hosts = append(hosts, net.JoinHostPort(a, port))
		if ip, err := netip.ParseAddr(a); err == nil {
			ips = append(ips, ip)
		}
	}
	if !slices.Contains(hosts, net.JoinHostPort(localName, port)) {
		t.Fatalf("the .local name is not among the %d addresses", len(hosts))
	}
	t.Logf("names a phone on the Wi-Fi would use: the .local name and %d addresses", len(ips))
	return hosts, ips
}

// plain sends an unsigned GET over plain HTTP to the phone port, under host.
func (d *deck) plain(t *testing.T, host, path string, header http.Header) (int, []byte) {
	t.Helper()
	status, _, data := exchange(t, d.client, "GET", d.phoneURL(path), host, header, nil)
	return status, data
}

// wantRefused checks that a request was refused for where it came from.
func wantRefused(t *testing.T, what string, status int, data []byte, message string) {
	t.Helper()
	if status != http.StatusForbidden {
		t.Fatalf("%s: answer %d %.200s, want 403", what, status, data)
	}
	if got := decode[apiError](t, data); got.Error != "forbidden" || got.Message != message {
		t.Fatalf("%s: answer %s, want %q", what, data, message)
	}
}

// at is the same paired phone, reaching the program another way.
func (p *phone) at(base string, client phoneHTTP) *phone {
	return &phone{base: base, id: p.id, name: p.name, key: p.key, client: client}
}

// wantUnpaired checks that a phone's key is no longer accepted.
func wantUnpaired(t *testing.T, p *phone) {
	t.Helper()
	status, data := p.call(t, "GET", "/api/events", nil)
	wantError(t, status, data, http.StatusUnauthorized, "auth")
	status, data = p.call(t, "POST", "/api/press", map[string]any{"rid": newRID(), "keyId": quieterKey, "held": false})
	wantError(t, status, data, http.StatusUnauthorized, "auth")
}

// wantEnd waits for the end of a stream whose phone was removed by a switch that
// began at started.
func wantEnd(t *testing.T, s *stream, started time.Time) {
	t.Helper()
	select {
	case <-s.done:
		took(t, "end of the stream after switching", s.ended.Sub(started), streamEnd)
	case <-time.After(streamEnd):
		t.Fatalf("the stream is still open %v after switching", time.Since(started))
	}
}

// logTime prints how long the test took.
func logTime(t *testing.T) {
	started := time.Now()
	t.Cleanup(func() { t.Logf("TIME %s: %v", t.Name(), time.Since(started).Round(time.Millisecond)) })
}

func TestPrivatePairAndPress(t *testing.T) {
	logTime(t)
	ts := newTailscale(t)
	d := startDeck(t, "-tailscale", ts.bin)

	// Before: off, and ready to be turned on.
	command := "tailscale serve --bg --https=47802 http://127.0.0.1:" + strconv.Itoa(d.port)
	if v := d.privateState(t); v.On || v.State != "ready" || v.Address != privateURL || v.Command != command || v.Exposed {
		t.Fatalf("before turning on: %+v", v)
	}
	if d.system(t).Private {
		t.Fatal("the system says private before turning on")
	}

	d.goPrivate(t)
	if v := d.privateState(t); !v.On || v.State != "on" || v.Exposed {
		t.Fatalf("after turning on: %+v", v)
	}
	if !d.system(t).Private {
		t.Fatal("the system does not say private after turning on")
	}
	// The command of the plan was run, once, and the rule is exactly that one.
	want := `{"TCP":{"47802":{"HTTPS":true}},"Web":{"` + privateHost + `":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:` +
		strconv.Itoa(d.port) + `"}}}}}`
	if got := ts.read(t, "rules"); got != want {
		t.Fatalf("rules %s, want %s", got, want)
	}
	on := 0
	for _, call := range ts.calls(t) {
		switch call {
		case callOn(d.port):
			on++
		case callStatus, callRules:
		default:
			t.Fatalf("unexpected command %s", call)
		}
	}
	if on != 1 {
		t.Fatalf("the rule was set %d times", on)
	}

	// Everything the phone does from here goes through the proxy.
	client := startProxy(t, d.port)
	status, header, page := exchange(t, client, "GET", privateURL+"/", "", nil, nil)
	if status != http.StatusOK || !strings.HasPrefix(header.Get("Content-Type"), "text/html") {
		t.Fatalf("the page: %d %q %.80s", status, header.Get("Content-Type"), page)
	}

	offered := d.offerAt(t, privateURL, client)
	p := pairOffered(t, offered)
	if got := d.devices(t); len(got) != 1 || got[0].ID != p.id {
		t.Fatalf("devices: %+v", got)
	}
	answer := decode[struct {
		Status string `json:"status"`
	}](t, d.admin(t, "GET", "/admin/pair?id="+offered.id, nil))
	if answer.Status != "paired" {
		t.Fatalf("pair status %q", answer.Status)
	}

	s := p.open(t)
	if !slices.Equal(s.first, fourEvents) {
		t.Fatalf("first events %v, want %v", s.first, fourEvents)
	}
	if hello := decode[helloEvent](t, s.last["hello"]); hello.Device.ID != p.id || hello.Device.Name != p.name {
		t.Fatalf("hello: %s", s.last["hello"])
	}
	if got := d.devices(t); !got[0].Online {
		t.Fatalf("devices with a stream: %+v", got)
	}
	// What Tailscale says about the user gives no access: only the signature does.
	status, data := send(t, client, "GET", privateURL+"/api/events", nil, nil)
	wantError(t, status, data, http.StatusUnauthorized, "auth")

	pressed := time.Now()
	if answer := p.press(t, newRID(), calendarKey, false); answer.Status != "ok" {
		t.Fatalf("press: %+v", answer)
	}
	await(t, s, "state", "Calendar in front", func(st stateEvent) bool {
		return st.Front == calendarID && slices.Contains(st.Running, calendarID)
	})
	t.Logf("TIME press to state: %v", time.Since(pressed).Round(time.Millisecond))

	// An approval: the hook calls this computer, the phone answers through the
	// proxy.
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

	// The tailnet's details are in no log.
	d.stop(t)
	file, err := os.ReadFile(filepath.Join(d.data, "logs", "afterf12.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file), "private connection on") {
		t.Fatal("afterf12.log does not record turning on")
	}
	for name, text := range map[string]string{"afterf12.log": string(file), "stderr": d.errOut.String()} {
		for what, secret := range map[string]string{
			"the Mac's name": "deck-e2e", "the tailnet's name": "tail0000", "the user's login": tailLogin,
			"the user's name": tailUser, "the phone's tailnet address": tailPeer, "the pairing secret": p.secret,
		} {
			if strings.Contains(text, secret) {
				t.Errorf("%s holds %s", name, what)
			}
		}
	}
}

// TestPrivateClosesWifi: once private, nothing that a phone on the Wi-Fi would
// ask for is answered, the phones of before are gone, and nothing opens that way
// again by itself. The program runs with -lan=off, so its port is on loopback
// from the start: what is shown here is that the Wi-Fi names are refused and
// that the port does not appear on the network, not that an open network port
// closes.
func TestPrivateClosesWifi(t *testing.T) {
	logTime(t)
	ts := newTailscale(t)
	d := startDeck(t, "-tailscale", ts.bin)

	old := d.pair(t)
	s := old.open(t)
	hosts, ips := d.wifiHosts(t)
	for _, host := range hosts {
		status, data := d.plain(t, host, "/ping", nil)
		if status != http.StatusOK || decode[pingAnswer](t, data).Local != localName {
			t.Fatalf("before, /ping for %s: %d %s", host, status, data)
		}
	}

	// refused checks that no name of the Wi-Fi gets anything, and that the port
	// is on none of this computer's network addresses.
	refused := func(when string) {
		t.Helper()
		for _, host := range hosts {
			for _, path := range []string{"/ping", "/"} {
				status, data := d.plain(t, host, path, nil)
				wantRefused(t, when+", "+path+" for "+host, status, data, msgAddress)
			}
		}
		for _, ip := range ips {
			conn, err := net.DialTimeout("tcp4", net.JoinHostPort(ip.String(), strconv.Itoa(d.port)), streamEnd)
			if err == nil {
				conn.Close()
				t.Fatalf("%s: the phone port answers on %v", when, ip)
			}
		}
	}

	started := time.Now()
	d.goPrivate(t)
	wantEnd(t, s, started)
	if got := d.devices(t); len(got) != 0 {
		t.Fatalf("devices after turning on: %+v", got)
	}
	client := startProxy(t, d.port)
	wantUnpaired(t, old)
	wantUnpaired(t, old.at(privateURL, client))
	refused("after turning on")

	// The private name, but not over HTTPS.
	status, data := d.plain(t, privateHost, "/ping", nil)
	wantRefused(t, "the name without "+forwardedProto, status, data, msgAddress)
	status, data = d.plain(t, privateHost, "/ping", http.Header{forwardedProto: {"http"}})
	wantRefused(t, "the name with "+forwardedProto+": http", status, data, msgAddress)
	// This computer's own name, but through a proxy.
	status, data = d.plain(t, "", "/ping", http.Header{"X-Forwarded-For": {tailPeer}})
	wantRefused(t, "loopback with X-Forwarded-For", status, data, msgAddress)
	// The private name, but a page of the plain address.
	status, data = send(t, client, "GET", privateURL+"/", http.Header{"Origin": {"http://" + privateHost}}, nil)
	wantRefused(t, "an http origin", status, data, msgPage)

	// The way that is left names no .local hop, and its page may call itself
	// only.
	status, data = send(t, client, "GET", privateURL+"/ping", nil, nil)
	if status != http.StatusOK || decode[pingAnswer](t, data).Local != "" {
		t.Fatalf("/ping through the proxy: %d %s", status, data)
	}
	status, header, _ := exchange(t, client, "GET", privateURL+"/", "", nil, nil)
	if status != http.StatusOK || !strings.Contains(header.Get("Content-Security-Policy"), connectSelf) {
		t.Fatalf("the page through the proxy: %d, policy %q", status, header.Get("Content-Security-Policy"))
	}

	// "Show code" gives the HTTPS address (offerAt checks that) and opens nothing.
	// The code cannot be used over plain HTTP.
	offered := d.offerAt(t, privateURL, client)
	refused(`after "Show code"`)
	body := marshal(t, map[string]string{"pairId": offered.id, "name": "Plain"})
	for _, host := range hosts {
		h := offered.header("POST", "/api/pair", body)
		h.Set("Origin", "http://"+host)
		status, _, data := exchange(t, d.client, "POST", d.phoneURL("/api/pair"), host, h, body)
		wantRefused(t, "pairing under "+host, status, data, msgAddress)
	}
	if got := d.devices(t); len(got) != 0 {
		t.Fatalf("devices after pairing over plain HTTP: %+v", got)
	}
	// It was the address that was wrong: the same code works through the proxy.
	p := pairOffered(t, offered)

	// Tailscale stops. Nothing falls back to Wi-Fi.
	ts.setRunning(t, false)
	if v := d.privateState(t); !v.On || v.State != "broken" {
		t.Fatalf("with Tailscale stopped: %+v", v)
	}
	status, data = d.adminTry(t, "POST", "/admin/pair", nil)
	wantError(t, status, data, http.StatusUnprocessableEntity, "invalid")
	if got := decode[apiError](t, data).Message; got != msgNoPrivate {
		t.Fatalf(`"Show code" with Tailscale stopped: %q, want %q`, got, msgNoPrivate)
	}
	refused("with Tailscale stopped")
	ts.setRunning(t, true)
	if v := d.privateState(t); !v.On || v.State != "on" {
		t.Fatalf("with Tailscale back: %+v", v)
	}
	refused("with Tailscale back")
	if got := d.devices(t); len(got) != 1 || got[0].ID != p.id {
		t.Fatalf("devices at the end: %+v", got)
	}
}

// TestEditorNotThroughProxy: Tailscale pointed at the editor's port by hand gets
// 403 for the pages, the API and the hooks, even with the right tokens.
func TestEditorNotThroughProxy(t *testing.T) {
	logTime(t)
	ts := newTailscale(t)
	d := startDeck(t, "-tailscale", ts.bin)
	d.goPrivate(t)

	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(data))
	}
	hookToken, ok := strings.CutPrefix(read(filepath.Join(d.data, "hook.hdr")), "X-Deck-Hook: ")
	if !ok {
		t.Fatal("hook.hdr has an unexpected form")
	}
	controlToken := read(filepath.Join(d.data, "control.token"))

	type request struct {
		what, method, path string
		header             map[string]string
		body               []byte
	}
	bearer := map[string]string{"Authorization": "Bearer " + d.token}
	hook := map[string]string{"X-Deck-Hook": hookToken, "Content-Type": "application/json"}
	// The page, the API and a hook of the event.
	requests := func(event, payload string) []request {
		return []request{
			{"the editor's page", "GET", "/", nil, nil},
			{"the API", "GET", "/admin/system", bearer, nil},
			{"the configuration", "GET", "/admin/config", bearer, nil},
			{"the hook", "POST", "/hook/v1/" + event, hook, []byte(read(fixture(payload)))},
		}
	}
	headers := func(r request) http.Header {
		h := http.Header{}
		for name, value := range r.header {
			h.Set(name, value)
		}
		return h
	}

	// Directly, all of them work: what refuses them below is the way they come.
	for _, r := range requests("Stop", "stop") {
		if status, data := send(t, d.client, r.method, d.adminURL(r.path), headers(r), r.body); status != http.StatusOK {
			t.Fatalf("directly, %s: %d %.200s", r.what, status, data)
		}
	}

	// The same proxy, pointed at the editor's port.
	client := startProxy(t, d.adminPort)
	through := append(requests("UserPromptSubmit", "prompt-submit"),
		request{"a sign-in", "POST", "/admin/login", map[string]string{"Content-Type": "application/json"},
			marshal(t, map[string]string{"code": d.code})},
		request{"a second launch", "POST", "/admin/open", map[string]string{"X-Deck-Control": controlToken}, nil},
		request{"a hook that would be held", "POST", "/hook/v1/PermissionRequest", hook,
			[]byte(read(fixture("permission-bash")))},
	)
	// With the Host that Tailscale keeps, and with the editor's own, which leaves
	// only what the proxy adds to give it away.
	for _, host := range []string{privateHost, "127.0.0.1:" + strconv.Itoa(d.adminPort)} {
		for _, r := range through {
			status, _, data := exchange(t, client, r.method, privateURL+r.path, host, headers(r), r.body)
			wantRefused(t, r.what+" for "+host, status, data, msgAddress)
		}
	}

	// Each mark of a proxy is enough on its own.
	for _, mark := range []string{
		"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", forwardedProto,
		"Tailscale-User-Login", "Tailscale-Headers-Info", "Tailscale-Funnel-Request",
	} {
		for _, r := range requests("UserPromptSubmit", "prompt-submit") {
			h := headers(r)
			h.Set(mark, "x")
			status, data := send(t, d.client, r.method, d.adminURL(r.path), h, r.body)
			wantRefused(t, r.what+" with "+mark, status, data, msgAddress)
		}
	}
	// Funnel's mark is refused on the phone port too.
	status, data := d.plain(t, "", "/ping", http.Header{"Tailscale-Funnel-Request": {"?1"}})
	wantRefused(t, "the phone port with Funnel's mark", status, data, msgAddress)

	// No refused hook did anything: the log has the direct one only.
	d.stop(t)
	logged := d.errOut.String()
	if !strings.Contains(logged, "event=Stop") {
		t.Fatal("the direct hook is not in the log, so the log shows nothing")
	}
	for _, event := range []string{"event=UserPromptSubmit", "event=PermissionRequest"} {
		if strings.Contains(logged, event) {
			t.Errorf("a refused hook was handled: %s", event)
		}
	}
}

// TestBackToWifi: going back removes the rule and the phones and refuses the
// private name, and pairing over the plain address works again. With -lan=off
// that address is the loopback one.
func TestBackToWifi(t *testing.T) {
	logTime(t)
	ts := newTailscale(t)
	d := startDeck(t, "-tailscale", ts.bin)
	d.goPrivate(t)
	client := startProxy(t, d.port)
	private := pairOffered(t, d.offerAt(t, privateURL, client))
	s := private.open(t)
	hosts, _ := d.wifiHosts(t)
	for _, host := range hosts {
		status, data := d.plain(t, host, "/ping", nil)
		wantRefused(t, "while private, /ping for "+host, status, data, msgAddress)
	}

	before := len(ts.calls(t))
	started := time.Now()
	if v := d.setPrivate(t, false); v.On || v.State != "ready" || v.Message != "" || v.Exposed {
		t.Fatalf("turning off: %+v", v)
	}
	wantEnd(t, s, started)

	// The rule is gone. It was removed once, after the rules were looked at.
	if got := ts.read(t, "rules"); got != "{}" {
		t.Fatalf("rules after turning off: %s", got)
	}
	since := ts.calls(t)[before:]
	off := slices.Index(since, callOff)
	if off < 1 || since[off-1] != callRules || slices.Contains(since[off+1:], callOff) {
		t.Fatalf("commands while turning off: %v", since)
	}
	if d.system(t).Private {
		t.Fatal("the system still says private")
	}
	if got := d.devices(t); len(got) != 0 {
		t.Fatalf("devices after turning off: %+v", got)
	}

	// The old key is worth nothing, and the private name is not one of the
	// program's any more, so a rule that was left would lead nowhere.
	wantUnpaired(t, private.at(d.phoneURL(""), d.client))
	status, data := send(t, client, "GET", privateURL+"/ping", nil, nil)
	wantRefused(t, "the private name after turning off", status, data, msgAddress)

	for _, host := range hosts {
		status, data := d.plain(t, host, "/ping", nil)
		if status != http.StatusOK || decode[pingAnswer](t, data).Local != localName {
			t.Fatalf("after, /ping for %s: %d %s", host, status, data)
		}
	}

	// A code has the plain address again (offer checks that), and a phone paired
	// with it works.
	p := d.pair(t)
	again := p.open(t)
	if !slices.Equal(again.first, fourEvents) {
		t.Fatalf("first events %v, want %v", again.first, fourEvents)
	}
	if answer := p.press(t, newRID(), calendarKey, false); answer.Status != "ok" {
		t.Fatalf("press: %+v", answer)
	}
	await(t, again, "state", "Calendar in front", func(st stateEvent) bool { return st.Front == calendarID })
	wantUnpaired(t, private.at(d.phoneURL(""), d.client))
}

// privateRecord is what private.json in the data folder holds.
type privateRecord struct {
	On   bool `json:"on"`
	Rule *struct {
		Name string `json:"name"`
		Port int    `json:"port"`
	} `json:"rule"`
}

func (d *deck) record(t *testing.T) privateRecord {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(d.data, "private.json"))
	if err != nil {
		t.Fatal(err)
	}
	return decode[privateRecord](t, data)
}

// restart starts the stopped program again, with the same folders and ports, and
// signs in anew.
func (d *deck) restart(t *testing.T) {
	t.Helper()
	first := d.process
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("stderr of the program before the restart:\n%s", first.errOut.String())
		}
	})
	d.process, d.gone, d.client = start(t, d.command()), false, newHTTP()
	eventually(t, "the Editor: line after the restart", func() bool {
		return editorLine.MatchString(d.out.String()) || !d.running()
	})
	m := editorLine.FindStringSubmatch(d.out.String())
	if m == nil {
		t.Fatalf("the program ended at the restart: %v", d.err)
	}
	d.code = m[2]
	d.token = d.login(t, d.code)
}

// TestQuitDuringSwitch: the program is told to quit while Tailscale is still
// setting the rule. It ends well, it remembers the rule, and after a restart
// turning off removes it.
func TestQuitDuringSwitch(t *testing.T) {
	logTime(t)
	ts := newTailscale(t)
	ts.write(t, "slow", "")
	d := startDeck(t, "-tailscale", ts.bin)

	if v := decode[privateView](t, d.admin(t, "POST", "/admin/private", map[string]bool{"on": true})); v.State != "working" {
		t.Fatalf("turning on: %+v", v)
	}
	// Once the stand-in has written the rule, its command does not return.
	want := `{"TCP":{"47802":{"HTTPS":true}},"Web":{"` + privateHost + `":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:` +
		strconv.Itoa(d.port) + `"}}}}}`
	eventually(t, "the rule set by the stand-in", func() bool {
		return slices.Contains(ts.calls(t), callOn(d.port)) && ts.read(t, "rules") == want
	})
	if v := d.privateState(t); v.State != "working" {
		t.Fatalf("while the rule is being set: %+v", v)
	}

	// stop sends SIGINT and checks and logs how long the program takes to exit.
	d.stop(t)
	if d.err != nil {
		t.Fatalf("the program after SIGINT: %v", d.err)
	}
	if got := ts.read(t, "rules"); got != want {
		t.Fatalf("rules after quitting: %s, want %s", got, want)
	}
	if r := d.record(t); r.On || r.Rule == nil || r.Rule.Name != tailName || r.Rule.Port != d.port {
		t.Fatalf("private.json after quitting: on=%v rule=%+v, want off with the rule for port %d", r.On, r.Rule, d.port)
	}

	// The program knows that a rule may be left, and says so with every view.
	d.restart(t)
	if !d.system(t).Private {
		t.Fatal("after the restart the system does not say private")
	}
	for range 2 {
		if v := d.privateState(t); v.On || v.State != "ready" || v.Message != msgRuleLeft {
			t.Fatalf("after the restart: %+v", v)
		}
	}

	before := len(ts.calls(t))
	if v := d.setPrivate(t, false); v.On || v.State != "ready" || v.Message != "" {
		t.Fatalf("turning off: %+v", v)
	}
	if got := ts.read(t, "rules"); got != "{}" {
		t.Fatalf("rules after turning off: %s", got)
	}
	// The rule was removed once, after the rules were looked at, and not set.
	since := ts.calls(t)[before:]
	off := slices.Index(since, callOff)
	if off < 1 || since[off-1] != callRules || slices.Contains(since[off+1:], callOff) ||
		slices.Contains(since, callOn(d.port)) {
		t.Fatalf("commands while turning off: %v", since)
	}

	// Nothing is recorded any more.
	if r := d.record(t); r.On || r.Rule != nil {
		t.Fatalf("private.json after turning off: on=%v rule=%+v", r.On, r.Rule)
	}
	if d.system(t).Private {
		t.Fatal("the system still says private")
	}
	if v := d.privateState(t); v.On || v.State != "ready" || v.Message != "" {
		t.Fatalf("after turning off: %+v", v)
	}
}
