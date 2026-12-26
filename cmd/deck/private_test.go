package main

// No test here runs a real tailscale command: they use fakeTailscale, or a
// script of their own given with -tailscale.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/auth"
	"deck/internal/httpd"
	"deck/internal/hub"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/store"
	"deck/internal/tailnet"
)

const (
	tailName    = "mac.tail1234.ts.net"
	newTailName = "desk.tail1234.ts.net"
	tailHost    = tailName + ":47802"
	tailURL     = "https://" + tailHost
)

var errTest = errors.New("made to fail")

// fakeTailscale stands in for the user's Tailscale. Like the real package, Off
// removes only the rule the latest Rule or On asked about, and On refuses while
// the port has any other rule, one under an old name too.
type fakeTailscale struct {
	info                             tailnet.Info
	infoErr, ruleErr, onErr, offErr  error
	serving                          string // the name our rule is under, or ""
	target                           int
	foreign                          bool // something else has the port
	noRule, foreignAfterOn, setsRule bool // what On does besides
	reaches                          int  // the local port some rule leads to
	onOn, onOff                      func()

	askedName   string
	askedTarget int
	changes     []string // every On and Off
}

func (f *fakeTailscale) Info(context.Context) (tailnet.Info, error) { return f.info, f.infoErr }

func (f *fakeTailscale) rule(name string, phonePort int) tailnet.Rule {
	switch {
	case f.foreign:
		return tailnet.RuleOther
	case f.serving == "":
		return tailnet.RuleNone
	case f.serving == name && f.target == phonePort:
		return tailnet.RuleOurs
	}
	return tailnet.RuleOther
}

func (f *fakeTailscale) Rule(_ context.Context, name string, phonePort int) (tailnet.Rule, error) {
	if name == "" {
		return tailnet.RuleNone, errTest
	}
	f.askedName, f.askedTarget = name, phonePort
	if f.ruleErr != nil {
		return tailnet.RuleNone, f.ruleErr
	}
	return f.rule(name, phonePort), nil
}

func (f *fakeTailscale) Reaches(_ context.Context, port int) (bool, error) {
	return f.reaches == port, nil
}

func (f *fakeTailscale) On(_ context.Context, phonePort int) error {
	f.changes = append(f.changes, "on "+strconv.Itoa(phonePort))
	if f.onOn != nil {
		f.onOn()
	}
	f.askedName, f.askedTarget = f.info.Name, phonePort
	if f.rule(f.info.Name, phonePort) == tailnet.RuleOther {
		return errTest
	}
	if f.onErr == nil && !f.noRule || f.setsRule {
		f.serving, f.target = f.info.Name, phonePort
	}
	f.foreign = f.foreign || f.foreignAfterOn
	return f.onErr
}

func (f *fakeTailscale) Off(context.Context) error {
	f.changes = append(f.changes, "off")
	if f.onOff != nil {
		f.onOff()
	}
	if f.offErr != nil {
		return f.offErr
	}
	if f.rule(f.askedName, f.askedTarget) != tailnet.RuleOurs {
		return errTest
	}
	f.serving = ""
	return nil
}

// privateRig is the private connection with a store, a hub and a phone port that
// only ever listens on this computer. Its phones are paired and have a stream.
type privateRig struct {
	t       *testing.T
	dir     string
	store   *store.Store
	hub     *hub.Hub
	ts      *fakeTailscale
	gone    bool // there is no Tailscale
	ports   *fakePorts
	phone   *phonePort
	p       *privateConn
	log     *syncBuffer
	port    int
	streams int
}

const testAdminPort = 1 // only ever compared, never opened

func newPrivateRig(t *testing.T, phones int) *privateRig {
	t.Helper()
	r := &privateRig{
		t:     t,
		dir:   t.TempDir(),
		hub:   hub.New(),
		ts:    &fakeTailscale{info: tailnet.Info{Running: true, HTTPS: true, Name: tailName}},
		ports: &fakePorts{refuse: map[string]error{}},
		log:   &syncBuffer{},
		port:  freePort(t),
	}
	t.Cleanup(r.hub.Close)
	var err error
	if r.store, err = store.Open(r.dir); err != nil {
		t.Fatal(err)
	}
	r.pair(phones)
	r.restart(false)
	return r
}

// pair adds phones, each with a stream.
func (r *privateRig) pair(phones int) {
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

// restart makes the phone port and the connection as the program does at its
// start, from what is stored. open says whether to start the port too.
func (r *privateRig) restart(open bool) {
	r.t.Helper()
	log := slog.New(slog.NewTextHandler(r.log, nil))
	on, name := r.store.Private()
	r.ports.hosts = nil
	r.phone = &phonePort{
		server:  httpd.NewServer(http.NotFoundHandler()),
		lan:     true,
		port:    r.port,
		addrs:   func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("192.168.0.10")} },
		listen:  r.ports.listen,
		blocked: func(int, error) {},
		log:     log,
		private: on,
		name:    name,
	}
	server := r.phone.server
	r.t.Cleanup(func() { server.Close() })
	r.p = &privateConn{
		store:     r.store,
		hub:       r.hub,
		phone:     r.phone,
		adminPort: testAdminPort,
		find: func() tailscaleCLI {
			if r.gone {
				return nil
			}
			return r.ts
		},
		log: log,
	}
	if open {
		r.phone.start(len(r.store.Devices()) > 0)
	}
}

func (r *privateRig) set(on bool) model.PrivateView {
	r.t.Helper()
	view, err := r.p.Set(r.t.Context(), on)
	if err != nil {
		r.t.Fatal(err)
	}
	return view
}

func (r *privateRig) view() model.PrivateView { return r.p.View(r.t.Context()) }

// on turns the connection on and forgets what that took.
func (r *privateRig) on() {
	r.t.Helper()
	if view := r.set(true); view.State != stateOn || view.Message != "" {
		r.t.Fatalf("not turned on: %+v", view)
	}
	r.ts.changes = nil
}

// wifi reports whether the port was asked to take connections from the network.
func (r *privateRig) wifi() bool { return slices.Contains(r.ports.hosts, allAddresses) }

func (r *privateRig) wantStored(on bool, name string) {
	r.t.Helper()
	if gotOn, gotName := r.store.Private(); gotOn != on || gotName != name {
		r.t.Errorf("stored %v %q, want %v %q", gotOn, gotName, on, name)
	}
}

// wantPhones checks that the phones and their streams are all there, or all
// gone.
func (r *privateRig) wantPhones(kept bool) {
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
	if !kept {
		for i := range r.streams {
			if _, ok := r.store.DeviceKey("d_" + strconv.Itoa(i)); ok {
				r.t.Errorf("phone %d still has a key", i)
			}
		}
	}
}

// wantChanges checks what Tailscale was told. PORT stands for the phone port.
func (r *privateRig) wantChanges(changes ...string) {
	r.t.Helper()
	var want []string
	for _, c := range changes {
		want = append(want, strings.Replace(c, "PORT", strconv.Itoa(r.port), 1))
	}
	if !slices.Equal(r.ts.changes, want) {
		r.t.Errorf("Tailscale was told %q, want %q", r.ts.changes, want)
	}
}

// inTheWay makes the file name of the data folder impossible to write.
func (r *privateRig) inTheWay(name string) {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.RemoveAll(path); err != nil {
		r.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		r.t.Fatal(err)
	}
}

func (r *privateRig) wantNoNameInLog() {
	r.t.Helper()
	for _, name := range []string{"tail1234", "ts.net"} {
		if strings.Contains(r.log.String(), name) {
			r.t.Errorf("the log names the tailnet:\n%s", r.log.String())
		}
	}
}

func TestPrivateOn(t *testing.T) {
	r := newPrivateRig(t, 2)
	r.phone.start(true)
	// The rule is set before anything changes here.
	r.ts.onOn = func() {
		r.wantStored(false, "")
		r.wantPhones(true)
		if r.p.Host() != "" || !r.phone.network {
			t.Error("changed before the rule was there")
		}
	}

	want := model.PrivateView{
		State:   stateReady,
		Address: tailURL,
		Command: "tailscale serve --bg --https=47802 http://127.0.0.1:" + strconv.Itoa(r.port),
	}
	if got := r.view(); got != want {
		t.Errorf("before: %+v", got)
	}
	r.wantChanges()

	want.On, want.State = true, stateOn
	if got := r.set(true); got != want {
		t.Errorf("after: %+v", got)
	}
	r.wantChanges("on PORT")
	r.wantStored(true, tailName)
	r.wantPhones(false)
	if r.p.Host() != tailHost || r.phone.network || r.phone.listener == nil {
		t.Errorf("host %q, open to the network: %v", r.p.Host(), r.phone.network)
	}
	if got, err := r.phone.url(); err != nil || got != tailURL {
		t.Errorf("url: %q, %v", got, err)
	}
	if !slices.Equal(r.ports.hosts, []string{allAddresses, loopback}) {
		t.Errorf("listened on %v", r.ports.hosts)
	}
	r.wantNoNameInLog()
}

// A step that fails before the choice is stored removes our rule again and
// changes nothing else.
func TestPrivateOnFailsClean(t *testing.T) {
	for name, c := range map[string]struct {
		fail    func(r *privateRig)
		state   string
		message string
		changes []string
	}{
		"no Tailscale":  {func(r *privateRig) { r.gone = true }, stateMissing, "", nil},
		"no answer":     {func(r *privateRig) { r.ts.infoErr = errTest }, stateStopped, "", nil},
		"not running":   {func(r *privateRig) { r.ts.info.Running = false }, stateStopped, "", nil},
		"no HTTPS":      {func(r *privateRig) { r.ts.info.HTTPS = false }, stateNoHTTPS, "", nil},
		"no name":       {func(r *privateRig) { r.ts.info.Name = "" }, stateNoHTTPS, "", nil},
		"no rules":      {func(r *privateRig) { r.ts.ruleErr = errTest }, stateStopped, "", nil},
		"port is taken": {func(r *privateRig) { r.ts.foreign = true }, stateBusy, "", nil},
		"On fails": {func(r *privateRig) { r.ts.onErr = errTest },
			stateReady, msgUnavailable, []string{"on PORT"}},
		"On fails after setting the rule": {func(r *privateRig) { r.ts.onErr, r.ts.setsRule = errTest, true },
			stateReady, msgUnavailable, []string{"on PORT", "off"}},
		"On sets no rule": {func(r *privateRig) { r.ts.noRule = true },
			stateReady, msgUnavailable, []string{"on PORT"}},
		"the rule is not ours": {func(r *privateRig) { r.ts.foreignAfterOn = true },
			stateBusy, msgUnavailable, []string{"on PORT"}},
		"not stored": {func(r *privateRig) { r.inTheWay("private.json") },
			stateReady, msgFailed, []string{"on PORT", "off"}},
		"not stored, and the rule stays": {func(r *privateRig) { r.inTheWay("private.json"); r.ts.offErr = errTest },
			stateReady, msgRuleLeft, []string{"on PORT", "off"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPrivateRig(t, 2)
			r.phone.start(true)
			c.fail(r)
			view := r.set(true)
			if view.On || view.State != c.state || view.Message != c.message {
				t.Errorf("view: %+v", view)
			}
			r.wantChanges(c.changes...)
			r.wantStored(false, "")
			r.wantPhones(true)
			if r.p.Host() != "" || !r.phone.network || !slices.Equal(r.ports.hosts, []string{allAddresses}) {
				t.Errorf("host %q, listened on %v", r.p.Host(), r.ports.hosts)
			}
			r.wantNoNameInLog()
		})
	}

	t.Run("the phone port is another program's", func(t *testing.T) {
		r := newPrivateRig(t, 2)
		r.ports.refuse[loopback] = errTest
		r.ports.refuse[allAddresses] = errTest
		r.phone.start(true)
		view := r.set(true)
		if want := "Can't open port " + strconv.Itoa(r.port); view.On || view.Message != want {
			t.Errorf("view: %+v", view)
		}
		r.wantChanges() // nothing is told to lead there
		r.wantStored(false, "")
		r.wantPhones(true)
	})
}

// Once the choice is stored, every step is taken, and a failure leaves the port
// closed to the network.
func TestPrivateOnFailsAfterStore(t *testing.T) {
	t.Run("the port does not open again", func(t *testing.T) {
		r := newPrivateRig(t, 2)
		r.phone.start(true)
		r.ports.refuse[loopback] = errTest
		view := r.set(true)
		if !view.On || view.Message != "Can't open port "+strconv.Itoa(r.port) {
			t.Errorf("view: %+v", view)
		}
		r.wantStored(true, tailName)
		r.wantPhones(false)
		if r.phone.listener != nil || r.p.Host() != tailHost {
			t.Errorf("still open, host %q", r.p.Host())
		}
		delete(r.ports.refuse, loopback)
		r.ports.hosts = nil
		if got, err := r.phone.url(); err != nil || got != tailURL || !slices.Equal(r.ports.hosts, []string{loopback}) {
			t.Errorf("the next code: %q, %v, %v", got, err, r.ports.hosts)
		}
	})

	t.Run("the phones are not removed from disk", func(t *testing.T) {
		r := newPrivateRig(t, 2)
		r.phone.start(true)
		r.inTheWay("devices.json")
		view := r.set(true)
		if !view.On || view.State != stateOn || view.Message != msgFailed {
			t.Errorf("view: %+v", view)
		}
		r.wantPhones(false)
		r.wantNoNameInLog()
	})
}

func TestPrivateOff(t *testing.T) {
	for name, c := range map[string]struct {
		change  func(r *privateRig)
		message string
		changes []string
	}{
		"all well":                  {func(*privateRig) {}, "", []string{"off"}},
		"no rule any more":          {func(r *privateRig) { r.ts.serving = "" }, "", nil},
		"the rule is someone's now": {func(r *privateRig) { r.ts.foreign = true }, "", nil},
		"Off fails":                 {func(r *privateRig) { r.ts.offErr = errTest }, msgRuleLeft, []string{"off"}},
		"no rules":                  {func(r *privateRig) { r.ts.ruleErr = errTest }, msgRuleLeft, nil},
		"no Tailscale":              {func(r *privateRig) { r.gone = true }, msgRuleLeft, nil},
		"not running":               {func(r *privateRig) { r.ts.info.Running = false }, "", []string{"off"}},
		"renamed":                   {func(r *privateRig) { r.ts.info.Name = newTailName }, "", []string{"off"}},
		"the phones stay on disk":   {func(r *privateRig) { r.inTheWay("devices.json") }, msgFailed, []string{"off"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPrivateRig(t, 0)
			r.phone.start(false)
			r.on()
			r.pair(2) // on the private address
			// The rule goes last, when nothing answers to it any more.
			r.ts.onOff = func() {
				r.wantStored(false, "")
				r.wantPhones(false)
				if r.p.Host() != "" {
					t.Error("the name is still set")
				}
			}
			c.change(r)
			r.ports.hosts = nil
			view := r.set(false)
			if view.On || view.Message != c.message {
				t.Errorf("view: %+v", view)
			}
			r.wantChanges(c.changes...)
			r.wantStored(false, "")
			r.wantPhones(false)
			// The network port opens only when the next code is shown.
			if r.wifi() || r.phone.network {
				t.Errorf("listened on %v", r.ports.hosts)
			}
			if got, err := r.phone.url(); err != nil || got != "http://192.168.0.10:"+strconv.Itoa(r.port) || !r.phone.network {
				t.Errorf("the next code: %q, %v", got, err)
			}
			r.wantNoNameInLog()
		})
	}

	t.Run("not stored", func(t *testing.T) {
		r := newPrivateRig(t, 2)
		r.phone.start(true)
		r.on()
		r.inTheWay("private.json")
		view := r.set(false)
		if !view.On || view.State != stateOn || view.Message != msgFailed || r.p.Host() != tailHost {
			t.Errorf("view: %+v, host %q", view, r.p.Host())
		}
		r.wantChanges()
	})

	t.Run("already off", func(t *testing.T) {
		r := newPrivateRig(t, 2)
		r.phone.start(true)
		if view := r.set(false); view.On || view.Message != "" {
			t.Errorf("view: %+v", view)
		}
		r.wantChanges()
		r.wantPhones(true)
	})
}

func TestPrivateRepair(t *testing.T) {
	for name, c := range map[string]struct {
		change  func(r *privateRig)
		message string
		changes []string
		name    string // stored afterwards
		kept    bool   // the phones
		state   string // afterwards
	}{
		"the rule is gone": {func(r *privateRig) { r.ts.serving = "" },
			"", []string{"on PORT"}, tailName, true, stateOn},
		"someone else's rule": {func(r *privateRig) { r.ts.foreign = true },
			msgRuleBusy, nil, tailName, true, stateBroken},
		"not running": {func(r *privateRig) { r.ts.info.Running = false },
			msgUnavailable, nil, tailName, true, stateBroken},
		"no HTTPS": {func(r *privateRig) { r.ts.info.HTTPS = false },
			msgUnavailable, nil, tailName, true, stateBroken},
		"no name": {func(r *privateRig) { r.ts.info.Name = "" },
			msgUnavailable, nil, tailName, true, stateBroken},
		"no Tailscale": {func(r *privateRig) { r.gone = true },
			msgUnavailable, nil, tailName, true, stateBroken},
		"On fails": {func(r *privateRig) { r.ts.serving, r.ts.onErr = "", errTest },
			msgUnavailable, []string{"on PORT"}, tailName, true, stateBroken},

		// The rule under the old name goes first.
		"renamed": {func(r *privateRig) { r.ts.info.Name = newTailName },
			"", []string{"off", "on PORT"}, newTailName, false, stateOn},
		"renamed, no rule": {func(r *privateRig) { r.ts.serving, r.ts.info.Name = "", newTailName },
			"", []string{"on PORT"}, newTailName, false, stateOn},
		"renamed, the old rule is not ours": {func(r *privateRig) { r.ts.foreign, r.ts.info.Name = true, newTailName },
			msgRuleBusy, nil, tailName, true, stateBroken},
		"renamed, the old rule stays": {func(r *privateRig) { r.ts.offErr, r.ts.info.Name = errTest, newTailName },
			msgRuleLeft, []string{"off"}, tailName, true, stateBroken},
		"renamed, On fails": {func(r *privateRig) { r.ts.info.Name, r.ts.onErr = newTailName, errTest },
			msgUnavailable, []string{"off", "on PORT"}, tailName, true, stateBroken},
		"renamed, On fails after setting the rule": {func(r *privateRig) {
			r.ts.info.Name, r.ts.onErr, r.ts.setsRule = newTailName, errTest, true
		}, msgUnavailable, []string{"off", "on PORT", "off"}, tailName, true, stateBroken},
		"renamed, not stored": {func(r *privateRig) {
			r.ts.info.Name = newTailName
			r.inTheWay("private.json")
		}, msgFailed, []string{"off", "on PORT", "off"}, tailName, true, stateBroken},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPrivateRig(t, 0)
			r.phone.start(false)
			r.on()
			r.pair(1)
			c.change(r)
			r.ports.hosts = nil
			view := r.set(true)
			if !view.On || view.Message != c.message || view.State != c.state || view.Address != "https://"+c.name+":47802" {
				t.Errorf("view: %+v", view)
			}
			r.wantChanges(c.changes...)
			r.wantStored(true, c.name)
			r.wantPhones(c.kept)
			if r.p.Host() != c.name+":47802" || r.wifi() || r.phone.network {
				t.Errorf("host %q, listened on %v", r.p.Host(), r.ports.hosts)
			}
			r.wantNoNameInLog()
		})
	}
}

func TestPrivateView(t *testing.T) {
	r := newPrivateRig(t, 0)
	r.phone.start(false)
	command := tailnet.Command(r.port)
	check := func(what string, want model.PrivateView) {
		t.Helper()
		want.Command = command
		if got := r.view(); got != want {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}

	r.gone = true
	check("missing", model.PrivateView{State: "missing"})
	r.gone = false
	r.ts.info.Running = false
	check("stopped", model.PrivateView{State: "stopped"})
	r.ts.info = tailnet.Info{Running: true, Name: tailName}
	check("nohttps", model.PrivateView{State: "nohttps", Address: tailURL})
	r.ts.info = tailnet.Info{Running: true, HTTPS: true}
	check("no name", model.PrivateView{State: "nohttps"})
	r.ts.info.Name = tailName
	r.ts.foreign = true
	check("busy", model.PrivateView{State: "busy", Address: tailURL})
	r.ts.foreign = false
	check("ready", model.PrivateView{State: "ready", Address: tailURL})
	r.ts.serving, r.ts.target = tailName, r.port // left over
	check("ready with our rule left", model.PrivateView{State: "ready", Address: tailURL})
	r.ts.reaches = testAdminPort
	check("a rule at the editor", model.PrivateView{State: "ready", Address: tailURL, Exposed: true})
	r.ts.reaches = 0

	r.on()
	check("on", model.PrivateView{On: true, State: "on", Address: tailURL})
	r.ts.reaches = testAdminPort
	check("on, with a rule at the editor", model.PrivateView{On: true, State: "on", Address: tailURL, Exposed: true})
	r.ts.reaches = 0
	broken := model.PrivateView{On: true, State: "broken", Address: tailURL}
	r.ts.serving = ""
	check("the rule is gone", broken)
	r.ts.serving = tailName
	r.ts.info.Running = false
	check("Tailscale is off", broken)
	r.ts.info.Running, r.ts.info.Name = true, newTailName
	check("renamed", broken)
	r.gone = true
	check("no Tailscale", broken)
}

// Rule 18: while private the phone port listens on this computer only: after the
// start, after "Show code" and after a wake.
func TestRule18(t *testing.T) {
	r := newPrivateRig(t, 2)
	if err := r.store.SetPrivate(true, tailName); err != nil {
		t.Fatal(err)
	}
	only := func(after string) {
		t.Helper()
		if r.wifi() || r.phone.network || r.phone.listener == nil || len(r.ports.hosts) == 0 {
			t.Errorf("after %s: listened on %v", after, r.ports.hosts)
		}
	}
	// With paired phones the program would open the network port at its start.
	r.restart(true)
	only("the start")

	for range 2 {
		if got, err := r.phone.url(); err != nil || got != tailURL {
			t.Errorf("url: %q, %v", got, err)
		}
	}
	only("Show code")

	a := &app{phone: r.phone, poller: newPoller(r.hub.Phones, func(context.Context) time.Duration { return time.Minute }), changed: make(chan struct{}, 1)}
	a.platformEvent(platform.Woke)
	only("a wake")

	// Nothing that binds can reach the network.
	r.phone.start(true)
	only("being asked for the network")
	r.phone.listener.Close()
	r.phone.listener = nil
	if _, err := r.phone.url(); err != nil {
		t.Fatal(err)
	}
	only("opening again")
}

// Private, the port never opens to the network by itself, whatever is wrong.
func TestPrivateNoFallback(t *testing.T) {
	for name, fail := range map[string]func(r *privateRig){
		"no Tailscale": func(r *privateRig) { r.gone = true },
		"no answer":    func(r *privateRig) { r.ts.infoErr = errTest },
		"not running":  func(r *privateRig) { r.ts.info.Running = false },
		"no rule":      func(r *privateRig) {},
		"not a rule":   func(r *privateRig) { r.ts.foreign = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newPrivateRig(t, 2)
			if err := r.store.SetPrivate(true, tailName); err != nil {
				t.Fatal(err)
			}
			fail(r)
			r.restart(true)
			if view := r.view(); view.State != stateBroken {
				t.Errorf("view: %+v", view)
			}
			r.set(true) // a repair, which may or may not succeed
			if _, err := r.phone.url(); err != nil {
				t.Errorf("url: %v", err)
			}
			if r.wifi() || r.phone.network || r.p.Host() != tailHost {
				t.Errorf("listened on %v, host %q", r.ports.hosts, r.p.Host())
			}
			r.wantStored(true, tailName)
			r.wantPhones(true)
		})
	}

	t.Run("a damaged private.json", func(t *testing.T) {
		r := newPrivateRig(t, 2)
		if err := os.WriteFile(filepath.Join(r.dir, "private.json"), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		var err error
		if r.store, err = store.Open(r.dir); err != nil {
			t.Fatal(err)
		}
		r.restart(true)
		if _, err := r.phone.url(); !errors.Is(err, errNoName) {
			t.Errorf("url: %v", err)
		}
		if view := r.view(); !view.On || view.State != stateBroken || view.Address != "" {
			t.Errorf("view: %+v", view)
		}
		if r.wifi() || r.phone.network || r.p.Host() != ":47802" {
			t.Errorf("listened on %v, host %q", r.ports.hosts, r.p.Host())
		}
		// The way out is back to Wi-Fi.
		if view := r.set(false); view.On || view.Message != msgRuleLeft {
			t.Errorf("view: %+v", view)
		}
	})
}

func TestFindTailscale(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "tailscale")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		opts  options
		found bool
	}{
		{options{tailscale: bin}, true},
		{options{fake: true, tailscale: bin}, true},
		{options{fake: true}, false}, // even with one on the PATH
		{options{tailscale: bin + "-nope"}, false},
		{options{}, true},
	} {
		a := &app{opts: c.opts, path: dir}
		first := a.findTailscale()
		if got := first != nil; got != c.found {
			t.Errorf("%+v: found %v", c.opts, got)
		}
		// One value for as long as the program is in its place.
		if a.findTailscale() != first {
			t.Errorf("%+v: another value the second time", c.opts)
		}
	}
	o, err := parseFlags([]string{"-tailscale", "bin/tailscale"}, io.Discard)
	if err != nil || !filepath.IsAbs(o.tailscale) {
		t.Errorf("-tailscale: %q, %v", o.tailscale, err)
	}
}

// stubTailscale writes a script that stands in for the tailscale command. It
// keeps its rule in the file "rule" next to it.
func stubTailscale(t *testing.T) (bin, rule string) {
	t.Helper()
	logDuration(t)
	dir := t.TempDir()
	bin = filepath.Join(dir, "tailscale")
	script := `#!/bin/sh
here=$(dirname "$0")
case "$1 $2" in
"status --json") echo '{"BackendState":"Running","Self":{"DNSName":"` + tailName + `."},"CertDomains":["` + tailName + `"]}' ;;
"serve status") if [ -f "$here/rule" ]; then cat "$here/rule"; else echo '{}'; fi ;;
"serve --bg") printf '{"TCP":{"47802":{"HTTPS":true}},"Web":{"` + tailHost + `":{"Handlers":{"/":{"Proxy":"%s"}}}}}' "$4" > "$here/rule" ;;
"serve --https=47802") rm -f "$here/rule" ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, filepath.Join(dir, "rule")
}

func decodeInto(t *testing.T, data []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
}

func editorToken(t *testing.T, g *agent) string {
	t.Helper()
	return signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
}

// private reads or changes the connection through the editor's API.
func private(t *testing.T, g *agent, token, body string) model.PrivateView {
	t.Helper()
	if body == "" {
		return get[model.PrivateView](t, g.editor, token, "/admin/private")
	}
	status, data := call(t, http.MethodPost, g.editor+"/admin/private", body, "Authorization", "Bearer "+token)
	if status != http.StatusOK {
		t.Fatalf("POST /admin/private: %d %s", status, data)
	}
	var view model.PrivateView
	decodeInto(t, data, &view)
	return view
}

func pairOffer(t *testing.T, g *agent, token string) model.PairOffer {
	t.Helper()
	status, data := call(t, http.MethodPost, g.editor+"/admin/pair", "", "Authorization", "Bearer "+token)
	if status != http.StatusOK {
		t.Fatalf("pair offer: %d %s", status, data)
	}
	var offer model.PairOffer
	decodeInto(t, data, &offer)
	return offer
}

// proxied makes a request to the phone port as Tailscale passes it on.
func proxied(ctx context.Context, t *testing.T, g *agent, method, path, body string, header ...string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, g.phoneURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = tailHost
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", tailHost)
	req.Header.Set("X-Forwarded-For", "100.64.0.7")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	return req
}

func throughProxy(t *testing.T, g *agent, method, path, body string, header ...string) (int, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	resp, err := http.DefaultClient.Do(proxied(ctx, t, g, method, path, body, header...))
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

// pairThroughProxy scans a private code, as a phone would.
func pairThroughProxy(t *testing.T, g *agent, offer model.PairOffer) phone {
	t.Helper()
	fragment, ok := strings.CutPrefix(offer.URL, tailURL+"/#p=")
	if !ok {
		t.Fatalf("pair address %q", offer.URL)
	}
	id, secretText, _ := strings.Cut(fragment, ".")
	secret, err := base64.RawURLEncoding.DecodeString(secretText)
	if err != nil {
		t.Fatal(err)
	}
	body := mustJSON(t, model.PairRequest{PairID: id, Name: "Tailnet phone"})
	status, data := throughProxy(t, g, http.MethodPost, "/api/pair", body,
		"X-Deck-Auth", signature(id, secret, http.MethodPost, "/api/pair", body), "Origin", tailURL)
	if status != http.StatusOK {
		t.Fatalf("pair: %d %s", status, data)
	}
	var answer model.PairResponse
	decodeInto(t, data, &answer)
	return phone{base: g.phoneURL, id: answer.DeviceID, key: auth.DeviceKey(secret, answer.DeviceID)}
}

// proxyStream opens the live stream of a phone through the proxy.
func proxyStream(t *testing.T, g *agent, p phone) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req := proxied(ctx, t, g, http.MethodGet, "/api/events", "",
		"X-Deck-Auth", signature(p.id, p.key, http.MethodGet, "/api/events", ""))
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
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

const volumeUp = `{"rid":"r1","keyId":"k_volup","held":false}`

// signedPress is the header of a press of the volume key.
func signedPress(p phone) []string {
	return []string{"X-Deck-Auth", signature(p.id, p.key, http.MethodPost, "/api/press", volumeUp)}
}

// Rule 22: switching in either direction leaves no paired phone, ends its
// stream, and every old key gets 401.
func TestRule22(t *testing.T) {
	bin, rule := stubTailscale(t)
	g := startAgent(t, "-tailscale", bin)
	token := editorToken(t, g)
	devices := func() int { return len(get[[]model.DeviceView](t, g.editor, token, "/admin/devices")) }
	ended := func(s *stream, what string) {
		t.Helper()
		eventually(t, what, func() bool {
			select {
			case <-s.ended:
				return true
			default:
				return false
			}
		})
	}

	wifi := pairPhone(t, g.editor, token)
	before := wifi.stream(t)
	event(t, before, model.EvState, func(model.State) bool { return true })

	view := private(t, g, token, `{"on":true}`)
	if !view.On || view.State != stateOn || view.Address != tailURL || view.Message != "" {
		t.Fatalf("turned on: %+v", view)
	}
	ended(before, "the Wi-Fi phone's stream ends")
	if n := devices(); n != 0 {
		t.Errorf("%d phones after turning on", n)
	}
	status, data := throughProxy(t, g, http.MethodPost, "/api/press", volumeUp, signedPress(wifi)...)
	if status != http.StatusUnauthorized {
		t.Errorf("the old key: %d %s", status, data)
	}
	if !get[model.SystemInfo](t, g.editor, token, "/admin/system").Private {
		t.Error("the system does not say private")
	}
	if _, err := os.Stat(rule); err != nil {
		t.Fatal(err)
	}

	// A save from the editor keeps the choice.
	config := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
	config.Config.Profiles[0].Name = "Desk"
	saveConfig(t, g.editor, token, config)

	// Pairing through the proxy, with the private address.
	tailnetPhone := pairThroughProxy(t, g, pairOffer(t, g, token))
	status, data = throughProxy(t, g, http.MethodPost, "/api/press", volumeUp, signedPress(tailnetPhone)...)
	if status != http.StatusOK {
		t.Fatalf("press: %d %s", status, data)
	}
	after := proxyStream(t, g, tailnetPhone)

	view = private(t, g, token, `{"on":false}`)
	if view.On || view.State != stateReady || view.Message != "" {
		t.Fatalf("turned off: %+v", view)
	}
	ended(after, "the private phone's stream ends")
	if n := devices(); n != 0 {
		t.Errorf("%d phones after turning off", n)
	}
	status, data = call(t, http.MethodPost, g.phoneURL+"/api/press", volumeUp, signedPress(tailnetPhone)...)
	if status != http.StatusUnauthorized {
		t.Errorf("the old key: %d %s", status, data)
	}
	if _, err := os.Stat(rule); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the rule is still there: %v", err)
	}
	// The leftover name leads nowhere.
	if status, _ := throughProxy(t, g, http.MethodGet, "/", ""); status != http.StatusForbidden {
		t.Errorf("the name after turning off: %d", status)
	}

	log, err := os.ReadFile(filepath.Join(g.data, "logs", "deck.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), "tail1234") || strings.Contains(g.stderr.String(), "tail1234") {
		t.Errorf("the log names the tailnet:\n%s", log)
	}
}

func TestPrivateSurvivesRestart(t *testing.T) {
	bin, _ := stubTailscale(t)
	first := startAgent(t, "-tailscale", bin)
	token := editorToken(t, first)
	if view := private(t, first, token, `{"on":true}`); view.State != stateOn {
		t.Fatalf("turned on: %+v", view)
	}
	p := pairThroughProxy(t, first, pairOffer(t, first, token))
	first.end()

	out, errOut := &syncBuffer{}, &syncBuffer{}
	ctx, stop := context.WithCancel(context.Background())
	exit := make(chan int, 1)
	go func() { exit <- run(ctx, first.args, out, errOut) }()
	t.Cleanup(func() {
		stop()
		if code := <-exit; code != 0 {
			t.Errorf("exit %d: %s", code, errOut.String())
		}
	})
	eventually(t, "the second start serves", func() bool { return editorLine.MatchString(out.String()) })
	again := &agent{t: t, editor: first.editor, phoneURL: first.phoneURL, stdout: out}
	token = editorToken(t, again)

	view := private(t, again, token, "")
	if !view.On || view.State != stateOn || view.Address != tailURL {
		t.Errorf("after a restart: %+v", view)
	}
	status, data := throughProxy(t, again, http.MethodPost, "/api/press", volumeUp, signedPress(p)...)
	if status != http.StatusOK {
		t.Errorf("the paired phone: %d %s", status, data)
	}
	if offer := pairOffer(t, again, token); !strings.HasPrefix(offer.URL, tailURL+"/#p=") {
		t.Errorf("pair address %q", offer.URL)
	}
	// The rule is removed by a program that did not set it.
	if view := private(t, again, token, `{"on":false}`); view.On || view.Message != "" {
		t.Errorf("turned off after a restart: %+v", view)
	}
}
