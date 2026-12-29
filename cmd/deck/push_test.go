package main

// Notifications on a locked phone: the roster that is read for it, what is sent
// and when, and rule 97. The clock is that of synctest, or nothing waits on it.
// A push service is a stand-in in memory or a receiver on 127.0.0.1: no other
// address is ever contacted. Every key is made by the running test.

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	agents "deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/codex"
	"deck/internal/httpd"
	"deck/internal/hub"
	"deck/internal/model"
	"deck/internal/platform/fake"
	"deck/internal/push"
)

func TestPushHostFlag(t *testing.T) {
	o, err := parseFlags([]string{"-fake", "-push-host", "127.0.0.1:4711"}, io.Discard)
	if err != nil || o.pushHost != "127.0.0.1:4711" {
		t.Errorf("accepted: %q, %v", o.pushHost, err)
	}
	for _, c := range []struct{ args, message string }{
		{"-push-host 127.0.0.1:4711", "-push-host needs -fake"},
		{"-dev -push-host 127.0.0.1:4711", "-push-host needs -fake"},
	} {
		out := &syncBuffer{}
		if _, err := parseFlags(strings.Fields(c.args), out); err == nil || !strings.Contains(out.String(), c.message) {
			t.Errorf("%s: %v %q", c.args, err, out.String())
		}
	}
	for _, host := range []string{
		"localhost:4711", "127.0.0.2:4711", "0.0.0.0:4711", "192.168.0.10:4711", "example.com:4711",
		"127.0.0.1", "127.0.0.1:", "127.0.0.1:0", "127.0.0.1:70000", "127.0.0.1:04711",
		"127.0.0.1:4711/x", "http://127.0.0.1:4711", "[::1]:4711", "127.0.0.1:4711@example.com",
	} {
		out := &syncBuffer{}
		if _, err := parseFlags([]string{"-fake", "-push-host", host}, out); err == nil ||
			!strings.Contains(out.String(), "-push-host is 127.0.0.1:<port>") {
			t.Errorf("%s: %v %q", host, err, out.String())
		}
	}

	allowed := onlyPushHost("127.0.0.1:4711")
	for address, want := range map[string]bool{
		"http://127.0.0.1:4711/x": true, "https://127.0.0.1:4711/x": false, "http://127.0.0.1:4712/x": false,
		"http://user@127.0.0.1:4711/x": false, "https://fcm.googleapis.com/x": false,
	} {
		u, err := http.NewRequest(http.MethodPost, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := allowed(u.URL); got != want {
			t.Errorf("%s: allowed %v", address, got)
		}
	}
}

// registration is what a browser would sign up with.
func registration(t *testing.T, endpoint string) push.Subscription {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	return push.Subscription{
		Endpoint: endpoint,
		P256dh:   base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(auth),
	}
}

// standHost is the push service of the tests in a bubble. Nothing ever connects
// to it: the transport is a stand-in.
const standHost = "127.0.0.1:9"

// standService plays a push service in memory.
type standService struct {
	t     *testing.T
	start time.Time

	mu     sync.Mutex
	sent   []string // "after path"
	status int
	hang   bool
}

func (s *standService) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	// Every message has the same length.
	if r.URL.Scheme != "http" || r.URL.Host != standHost || len(body) != 358 {
		s.t.Errorf("sent %s with %d bytes", r.URL, len(body))
	}
	s.sent = append(s.sent, fmt.Sprintf("%v %s", time.Since(s.start), r.URL.Path))
	status, hang := s.status, s.hang
	s.mu.Unlock()
	if hang {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
}

// lockedApp is the program without its ports, in a bubble, with a stand-in for
// the roster and one for the push service. Its parts are connected as start does.
type lockedApp struct {
	t     *testing.T
	a     *app
	ui    *fake.Fake
	svc   *standService
	log   *syncBuffer
	start time.Time
	stop  func() // ends the program and waits for it

	device string
	key    []byte // of the device
	sub    push.Subscription

	mu      sync.Mutex
	entries []claudecli.Entry
	problem error         // of the roster
	takes   time.Duration // a read of the roster
	reads   []string      // when the roster was read
}

type lockedOptions struct {
	nobody  bool // no phone has signed up
	entries []claudecli.Entry
	problem error
	takes   time.Duration
}

// listedAs is a roster entry of a live session.
func listedAs(id, status string) claudecli.Entry {
	return claudecli.Entry{SessionID: id, PID: 1 + int(id[len(id)-1]), Kind: "interactive", Status: status, Name: id}
}

func newLockedApp(t *testing.T, o lockedOptions) *lockedApp {
	t.Helper()
	ownHome(t)
	h := &lockedApp{t: t, log: &syncBuffer{}, start: time.Now(),
		entries: o.entries, problem: o.problem, takes: o.takes}
	h.svc = &standService{t: t, start: h.start, status: http.StatusCreated}
	ctx, cancel := context.WithCancel(context.Background())
	a := &app{
		opts:       options{fake: true, dev: true, pushHost: standHost},
		log:        slog.New(slog.NewTextHandler(h.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		ctx:        ctx,
		changed:    make(chan struct{}, 1),
		pushClient: &http.Client{Transport: h.svc},
	}
	h.a = a
	if _, err := a.open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	a.assemble(t.TempDir())
	h.ui = a.platform.(*fake.Fake)
	a.roster = func(ctx context.Context) ([]claudecli.Entry, error) {
		h.mu.Lock()
		h.reads = append(h.reads, time.Since(h.start).String())
		takes := h.takes
		h.mu.Unlock()
		if takes > 0 {
			select {
			case <-time.After(takes):
			case <-ctx.Done(): // as the real one ends with the program
				return nil, ctx.Err()
			}
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		return slices.Clone(h.entries), h.problem
	}

	h.turn(true)
	h.device, h.key = model.NewID("d"), make([]byte, 32)
	rand.Read(h.key)
	err := a.store.PutDevice(model.Device{ID: h.device, Name: "Pixel",
		Key: base64.RawURLEncoding.EncodeToString(h.key), May: model.FullControl()})
	if err != nil {
		t.Fatal(err)
	}
	h.sub = registration(t, "http://"+standHost+"/marker-of-the-address")
	if !o.nobody {
		h.register()
	}

	a.hub.OnPhones(a.phonesChanged)
	a.store.OnConfig(a.setLayout)
	config, rev := a.store.Config()
	a.setLayout(config, rev)
	a.publishSessions()
	var workers sync.WaitGroup
	// Asked for before the poller runs, so that it is one with what the signing up
	// has asked for, and there is one read at the start, not sometimes two.
	a.poller.refresh()
	workers.Go(func() { a.poller.run(ctx) })
	workers.Go(func() { a.notify.watcher.Run(ctx) })
	h.stop = sync.OnceFunc(func() {
		cancel()
		a.follow.Close()
		a.hub.Close()
		a.macros.Stop()
		workers.Wait()
		if err := a.store.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(h.stop)
	synctest.Wait()
	return h
}

func (h *lockedApp) turn(on bool) {
	h.t.Helper()
	config, rev := h.a.store.Config()
	config.Settings.Push.On = on
	if _, err := h.a.store.SaveConfig(config, rev); err != nil {
		h.t.Fatal(err)
	}
}

// register signs the phone up as the server does.
func (h *lockedApp) register() {
	h.t.Helper()
	found, err := h.a.store.PutPushPhone(push.Phone{Device: h.device, Subscription: h.sub, Done: true})
	if err != nil || !found {
		h.t.Fatal(found, err)
	}
	h.a.notify.Changed()
}

func (h *lockedApp) roster(entries ...claudecli.Entry) {
	h.mu.Lock()
	h.entries = entries
	h.mu.Unlock()
}

// hook is a hook event of Claude's, with no phone connected.
func (h *lockedApp) hook(event, session string) {
	body := fmt.Sprintf(`{"session_id":%q,"cwd":"/tmp/web","hook_event_name":%q,`+
		`"tool_name":"Bash","tool_input":{"command":"ls"}}`, session, event)
	req := httptest.NewRequest(http.MethodPost, "/hook/v1/"+event, strings.NewReader(body))
	h.a.broker.HandleHook(httptest.NewRecorder(), req, claude.Source, event)
	synctest.Wait()
}

// until lets the clock run to the time since the start.
func (h *lockedApp) until(at time.Duration) {
	time.Sleep(at - time.Since(h.start))
	synctest.Wait()
}

func (h *lockedApp) pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

// read checks when the roster was read since the last call.
func (h *lockedApp) read(times ...string) {
	h.t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(h.reads, times) {
		h.t.Errorf("after %v the roster was read at %q, want %q", time.Since(h.start), h.reads, times)
	}
	h.reads = nil
}

// sent checks what was sent since the last call, as "after path".
func (h *lockedApp) sent(times ...string) {
	h.t.Helper()
	h.svc.mu.Lock()
	defer h.svc.mu.Unlock()
	got := make([]string, len(h.svc.sent))
	for i, s := range h.svc.sent {
		got[i], _, _ = strings.Cut(s, " ")
	}
	if !slices.Equal(got, times) {
		h.t.Errorf("after %v sent %q, want %q", time.Since(h.start), h.svc.sent, times)
	}
	h.svc.sent = nil
}

// quiet checks that nothing is sent for two hours.
func (h *lockedApp) quiet() {
	h.t.Helper()
	h.pass(2 * time.Hour)
	h.sent()
}

// responsive is what was last asked of the system.
func (h *lockedApp) responsive() bool {
	calls := h.ui.CallsTo("KeepResponsive")
	return len(calls) > 0 && calls[len(calls)-1].Args[0].(bool)
}

func inBubble(t *testing.T, name string, f func(t *testing.T)) {
	t.Run(name, func(t *testing.T) { synctest.Test(t, f) })
}

// The table of 78.5: when the roster is read.
func TestPollAway(t *testing.T) {
	inBubble(t, "nobody signed up: never without a phone", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{nobody: true, entries: []claudecli.Entry{listedAs("s1", "busy")}})
		h.a.poller.refresh()
		h.hook("UserPromptSubmit", "s1")
		h.until(time.Hour)
		h.read()
		if h.responsive() {
			t.Error("kept responsive for nobody")
		}
		// The switch is on and somebody signs up: it is read at once.
		h.register()
		synctest.Wait()
		h.read("1h0m0s")
		h.until(time.Hour + time.Minute)
		h.read("1h0m30s", "1h1m0s")
	})

	inBubble(t, "hooks off: at the start and every 30 s", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "idle")}})
		h.read("0s")
		h.until(95 * time.Second)
		h.read("30s", "1m0s", "1m30s")
		// The last registration goes: no more reads.
		if err := h.a.store.DeletePushPhone(h.device); err != nil {
			t.Fatal(err)
		}
		h.a.notify.Changed()
		h.until(time.Hour)
		h.read()
	})

	inBubble(t, "hooks on: by their events, and every 30 s while a turn is under way", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "idle")}})
		h.read("0s")
		h.until(10 * time.Second)
		h.hook("SessionStart", "s1") // the hooks are seen to be installed
		h.until(time.Hour)
		h.read("11s")

		h.roster(listedAs("s1", "busy"))
		h.hook("UserPromptSubmit", "s1")
		h.until(time.Hour + 70*time.Second)
		h.read("1h0m1s", "1h0m31s", "1h1m1s")

		h.roster(listedAs("s1", "idle"))
		h.hook("Stop", "s1")
		h.until(2 * time.Hour)
		h.read("1h1m11s", "1h1m30s") // the second before the message of its end

		// Neither is a failed session a turn under way.
		h.hook("StopFailure", "s1")
		h.until(3 * time.Hour)
		h.read("2h0m1s", "2h0m20s")
	})

	inBubble(t, "a phone connected: as before, and at once when the last one leaves", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "idle")}})
		h.read("0s")
		h.until(10 * time.Second)
		stream, err := h.a.hub.Subscribe(h.device)
		if err != nil {
			t.Fatal(err)
		}
		h.until(19 * time.Second)
		h.read("10s", "14s", "18s") // hooks off
		stream.Close()
		synctest.Wait()
		h.until(50 * time.Second)
		h.read("19s", "49s")
		// The deck opens and closes again with hooks on and nothing under way.
		h.hook("SessionStart", "s1")
		h.until(60 * time.Second)
		h.read("51s")
		stream, err = h.a.hub.Subscribe(h.device)
		if err != nil {
			t.Fatal(err)
		}
		h.until(85 * time.Second)
		h.read("1m0s", "1m10s", "1m20s")
		stream.Close()
		synctest.Wait()
		h.until(time.Hour)
		h.read("1m25s")
	})
}

// What is sent for a locked phone, and when.
func TestPushSending(t *testing.T) {
	inBubble(t, "20 s after the read that finds it", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
		h.roster(listedAs("s1", "waiting"))
		h.until(49 * time.Second) // found at 30 s
		h.sent()
		h.until(51 * time.Second)
		h.sent("50s")
		h.quiet()
		if at, problem := h.a.notify.Status(h.device); at == 0 || problem != "" {
			t.Errorf("status %d %q", at, problem)
		}
		h.logged("notification sent")
		h.noSecrets()
	})

	inBubble(t, "waiting at the start gives no message, with a slow first read", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{takes: 5 * time.Second,
			entries: []claudecli.Entry{listedAs("s1", "waiting")}})
		h.until(10 * time.Second)
		h.read("0s")
		h.quiet()
		// What comes later is news.
		h.mu.Lock()
		h.entries = []claudecli.Entry{listedAs("s1", "waiting"), listedAs("s2", "waiting")}
		h.mu.Unlock()
		h.pass(2 * time.Minute)
		h.svc.mu.Lock()
		defer h.svc.mu.Unlock()
		if len(h.svc.sent) != 1 {
			t.Errorf("sent %q", h.svc.sent)
		}
		h.svc.sent = nil
	})

	inBubble(t, "a roster that can't be read counts as read", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{problem: claudecli.ErrNotFound})
		h.until(time.Minute)
		body := `{"session_id":"c1","cwd":"/tmp/web","hook_event_name":"PermissionRequest",` +
			`"tool_name":"Bash","tool_input":{"command":"ls"}}`
		req := httptest.NewRequest(http.MethodPost, "/hook/v1/codex/PermissionRequest", strings.NewReader(body))
		h.a.broker.HandleHook(httptest.NewRecorder(), req, codex.Source, "PermissionRequest")
		h.until(time.Minute + 21*time.Second)
		h.sent("1m20s")
	})

	inBubble(t, "answered at the computer within 20 s, with hooks", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
		h.hook("UserPromptSubmit", "s1")
		h.hook("PreToolUse", "s1")
		h.pass(time.Minute)
		// With no phone connected the request goes to the computer at once.
		h.hook("PermissionRequest", "s1")
		if got := h.a.table.View()[0].Status; got != model.StWaiting {
			t.Fatalf("status %q", got)
		}
		h.pass(19 * time.Second)
		h.hook("PostToolUse", "s1")
		h.hook("PreToolUse", "s1")
		h.quiet()

		// Left alone, it is told, as long as the roster says that it waits.
		h.roster(listedAs("s1", "waiting"))
		h.hook("PermissionRequest", "s1")
		h.pass(21 * time.Second)
		h.svc.mu.Lock()
		defer h.svc.mu.Unlock()
		if len(h.svc.sent) != 1 {
			t.Errorf("sent %q", h.svc.sent)
		}
		h.svc.sent = nil
	})

	// Without hooks only a read shows the need and its end. One that is answered
	// before the next read is never seen.
	inBubble(t, "answered at the computer within 20 s, without hooks", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
		h.until(15 * time.Second)
		h.roster(listedAs("s1", "waiting"))
		h.until(29 * time.Second)
		h.roster(listedAs("s1", "busy"))
		h.quiet()
	})

	inBubble(t, "switched off with a message waiting", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
		h.roster(listedAs("s1", "waiting"))
		h.until(40 * time.Second)
		if !h.responsive() {
			t.Error("not kept responsive")
		}
		h.turn(false)
		synctest.Wait()
		if h.a.store.PushKey() != nil || len(h.a.store.PushPhones()) != 0 || h.responsive() {
			t.Error("something is left")
		}
		h.read("0s", "30s")
		h.quiet()
		h.read()
		// On again, the phone has to sign up again, and what it finds there has
		// been seen.
		h.turn(true)
		h.pass(time.Minute)
		h.register()
		h.quiet()
	})

	inBubble(t, "a phone removed with a message waiting", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
		h.roster(listedAs("s1", "waiting"))
		h.until(40 * time.Second)
		_, editor := h.servers()
		if code, body := editor("DELETE", "/admin/devices/"+h.device, ""); code != http.StatusOK {
			t.Fatalf("remove: %d %s", code, body)
		}
		synctest.Wait()
		if len(h.a.store.PushPhones()) != 0 || h.responsive() {
			t.Error("still signed up")
		}
		h.quiet()
	})

	inBubble(t, "the connection switched with a message waiting", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
		h.roster(listedAs("s1", "waiting"))
		h.until(40 * time.Second)
		if !(removal{h.a.store, h.a.hub, h.a.log, h.a.pushChanged}).all() {
			t.Fatal("not removed")
		}
		synctest.Wait()
		if len(h.a.store.PushPhones()) != 0 || h.responsive() {
			t.Error("still signed up")
		}
		h.quiet()
	})

	inBubble(t, "a registration that is gone", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
		h.svc.status = http.StatusGone
		h.roster(listedAs("s1", "waiting"))
		h.until(51 * time.Second)
		h.sent("50s")
		if len(h.a.store.PushPhones()) != 0 || h.responsive() {
			t.Error("still signed up")
		}
		h.read("0s", "30s", "50s")
		h.until(time.Hour)
		h.read()
		h.logged("notification registration gone")
		h.noSecrets()
	})

	inBubble(t, "the program quits while one is being sent", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
		h.svc.hang = true
		h.roster(listedAs("s1", "waiting"))
		h.until(51 * time.Second)
		h.sent("50s")
		quit := time.Now()
		h.stop() // it would be stuck in the bubble if the send went on
		if waited := time.Since(quit); waited != 0 {
			t.Errorf("quitting took %v", waited)
		}
		h.noSecrets()
	})

	inBubble(t, "a deck that is open is told nothing", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
		stream, err := h.a.hub.Subscribe(h.device)
		if err != nil {
			t.Fatal(err)
		}
		h.roster(listedAs("s1", "waiting"))
		h.pass(time.Hour)
		h.sent()
		stream.Close()
		h.quiet()
	})

	inBubble(t, "kept responsive while a session is not idle", func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "idle")}})
		if h.responsive() {
			t.Error("with an idle session")
		}
		h.roster(listedAs("s1", "busy"))
		h.pass(30 * time.Second)
		if !h.responsive() {
			t.Error("not while a session works")
		}
		h.roster(listedAs("s1", "idle"))
		h.pass(30 * time.Second)
		if h.responsive() {
			t.Error("still, with every session idle")
		}
	})
}

// logged checks that the log has a line, so that finding no secret in it means
// something.
func (h *lockedApp) logged(line string) {
	h.t.Helper()
	if !strings.Contains(h.log.String(), line) {
		h.t.Errorf("the log lacks %q:\n%s", line, h.log.String())
	}
}

// noSecrets checks that the log holds no address, no key and no text of a
// message.
func (h *lockedApp) noSecrets() {
	h.t.Helper()
	written := h.log.String()
	secrets := []string{"marker-of-the-address", standHost, h.sub.P256dh, h.sub.Auth, `"kind"`, "needs you"}
	if key := h.a.store.PushKey(); key != nil {
		secrets = append(secrets, key.Public())
	}
	for i, secret := range secrets {
		if strings.Contains(written, secret) {
			h.t.Errorf("the log holds secret %d", i)
		}
	}
}

// servers are the handlers of both ports, as the program makes them, without a
// port: ask sends a request to one of them.
func (h *lockedApp) servers() (phone, editor func(method, path, body string) (int, string)) {
	h.t.Helper()
	deps := h.a.deps()
	deps.Private, deps.Own = nil, nil
	phonePort, adminPort := httpd.NewPhone(deps), httpd.NewAdmin(deps)
	token, ok := h.a.admin.Login(h.a.admin.NewCode())
	if !ok {
		h.t.Fatal("no token")
	}
	ask := func(server http.Handler, port, method, path, body string, header ...string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host, req.RemoteAddr = "127.0.0.1:"+port, "127.0.0.1:50001"
		n, _ := strconv.Atoi(port)
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey,
			&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: n}))
		req.Header.Set(header[0], header[1])
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	phone = func(method, path, body string) (int, string) {
		return ask(phonePort, "47800", method, path, body, "X-Deck-Auth", signature(h.device, h.key, method, path, body))
	}
	editor = func(method, path, body string) (int, string) {
		return ask(adminPort, "47801", method, path, body, "Authorization", "Bearer "+token)
	}
	return phone, editor
}

// One test a minute for each phone, counted together for both ports.
func TestPushTestLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newLockedApp(t, lockedOptions{problem: claudecli.ErrNotFound})
		phone, editor := h.servers()
		rid := 0
		fromPhone := func() (int, string) {
			rid++
			return phone("POST", "/api/push/test", fmt.Sprintf(`{"rid":"r%d"}`, rid))
		}
		fromEditor := func() (int, string) {
			return editor("POST", "/admin/push/test", `{"device":"`+h.device+`"}`)
		}
		const wait = `{"error":"conflict","message":"Wait a minute before the next test"}`
		want := func(ask func() (int, string), status int, body string) {
			t.Helper()
			if code, got := ask(); code != status || got != body {
				t.Errorf("at %v: %d %s, want %d %s", time.Since(h.start), code, got, status, body)
			}
			synctest.Wait()
		}
		const ok = `{"status":"ok"}`

		want(fromPhone, 200, ok)
		h.until(4 * time.Second)
		h.sent() // the phone can be locked first
		h.until(6 * time.Second)
		h.sent("5s")
		want(fromEditor, 409, wait)
		h.until(59 * time.Second)
		want(fromEditor, 409, wait)
		want(fromPhone, 409, wait)
		h.until(time.Minute)
		want(fromEditor, 200, ok)
		h.sent("1m0s") // at once
		h.until(time.Minute + 30*time.Second)
		want(fromPhone, 409, wait)
		h.sent()
		h.until(2 * time.Minute)
		want(fromPhone, 200, ok)
		h.until(3 * time.Minute)
		h.sent("2m5s")
	})
}

// pushReceiver plays the push service on this computer.
type pushReceiver struct {
	server *httptest.Server
	host   string
	got    chan *http.Request // with its body read into its header "Length"

	mu     sync.Mutex
	status int
	hang   bool
}

func newPushReceiver(t *testing.T) *pushReceiver {
	t.Helper()
	p := &pushReceiver{got: make(chan *http.Request, 16), status: http.StatusCreated}
	release := make(chan struct{})
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Header.Set("Length", strconv.Itoa(len(body)))
		p.mu.Lock()
		status, hang := p.status, p.hang
		p.mu.Unlock()
		p.got <- r
		if hang {
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(p.server.Close)
	t.Cleanup(func() { close(release) }) // first
	p.host = strings.TrimPrefix(p.server.URL, "http://")
	return p
}

func (p *pushReceiver) answer(status int, hang bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status, p.hang = status, hang
}

func (p *pushReceiver) next(t *testing.T) *http.Request {
	t.Helper()
	select {
	case r := <-p.got:
		return r
	case <-time.After(patience):
		t.Fatal("no message")
		return nil
	}
}

// helloThroughProxy opens the stream of a phone under the private name, reads
// its hello and closes it.
func helloThroughProxy(t *testing.T, g *agent, p phone) model.Hello {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	req := proxied(ctx, t, g, http.MethodGet, "/api/events", "",
		"X-Deck-Auth", signature(p.id, p.key, http.MethodGet, "/api/events", ""))
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	event := ""
	for lines.Scan() {
		if name, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
			event = name
		} else if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok && event == model.EvHello {
			var hello model.Hello
			decodeInto(t, []byte(data), &hello)
			return hello
		}
	}
	t.Fatalf("no hello: %d %v", resp.StatusCode, lines.Err())
	return model.Hello{}
}

// storedPush is push.json as it lies on disk.
type storedPush struct {
	Version int    `json:"version"`
	Key     string `json:"key"`
	Phones  []struct {
		Device       string            `json:"device"`
		Subscription push.Subscription `json:"subscription"`
		Done         bool              `json:"done"`
	} `json:"phones"`
}

// readPush reads push.json, or nil if there is none.
func readPush(t *testing.T, data string) *storedPush {
	t.Helper()
	path := filepath.Join(data, "push.json")
	text, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("push.json: %v %v", info.Mode(), err)
	}
	var stored storedPush
	decodeInto(t, text, &stored)
	return &stored
}

// Rule 97: the key and the registrations are only in push.json, readable by the
// user alone, and go with the switch or with the phone.
func TestRule97(t *testing.T) {
	receiver := newPushReceiver(t)
	bin, _ := stubTailscale(t)
	g := startAgent(t, "-tailscale", bin, "-push-host", receiver.host)
	token := editorToken(t, g)
	editor := func(method, path, body string) (int, []byte) {
		t.Helper()
		return call(t, method, g.editor+path, body, "Authorization", "Bearer "+token)
	}
	turn := func(on bool) {
		t.Helper()
		envelope := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
		envelope.Config.Settings.Push.On = on
		if status, data := editor(http.MethodPut, "/admin/config", mustJSON(t, envelope)); status != http.StatusOK {
			t.Fatalf("save: %d %s", status, data)
		}
	}
	// What must be nowhere but in push.json.
	var secrets []string
	signUp := func(p phone, path string) push.Subscription {
		t.Helper()
		sub := registration(t, "http://"+receiver.host+path)
		body := mustJSON(t, model.PushRequest{RID: model.NewID("q"), Endpoint: sub.Endpoint,
			P256dh: sub.P256dh, Auth: sub.Auth})
		status, data := throughProxy(t, g, http.MethodPost, "/api/push", body,
			"X-Deck-Auth", signature(p.id, p.key, http.MethodPost, "/api/push", body), "Origin", tailURL)
		if status != http.StatusOK {
			t.Fatalf("sign up: %d %s", status, data)
		}
		secrets = append(secrets, strings.TrimPrefix(path, "/"), sub.P256dh, sub.Auth)
		return sub
	}
	newPhone := func() phone {
		t.Helper()
		return pairThroughProxy(t, g, pairOffer(t, g, token))
	}
	registered := func() int {
		t.Helper()
		stored := readPush(t, g.data)
		if stored == nil {
			return -1
		}
		return len(stored.Phones)
	}
	testFor := func(p phone) *http.Request {
		t.Helper()
		if status, data := editor(http.MethodPost, "/admin/push/test", `{"device":"`+p.id+`"}`); status != http.StatusOK {
			t.Fatalf("test: %d %s", status, data)
		}
		return receiver.next(t)
	}

	if view := private(t, g, token, `{"on":true}`); view.State != stateOn {
		t.Fatalf("turned on: %+v", view)
	}
	if readPush(t, g.data) != nil {
		t.Fatal("push.json before the switch")
	}
	turn(true)
	stored := readPush(t, g.data)
	if stored == nil || stored.Key == "" || len(stored.Phones) != 0 {
		t.Fatal("no key once switched on")
	}
	secrets = append(secrets, stored.Key)

	first := newPhone()
	if h := helloThroughProxy(t, g, first); h.Push == "" || h.Pushed {
		t.Errorf("hello before signing up: key %v, pushed %v", h.Push != "", h.Pushed)
	}
	sub := signUp(first, "/marker-one")
	hello := helloThroughProxy(t, g, first)
	if hello.Push == "" || !hello.Pushed {
		t.Errorf("hello after signing up: key %v, pushed %v", hello.Push != "", hello.Pushed)
	}
	if stored = readPush(t, g.data); len(stored.Phones) != 1 || stored.Phones[0].Subscription != sub {
		t.Fatal("the registration is not in push.json")
	}

	// A message goes to the receiver, and nowhere else.
	got := testFor(first)
	if got.Method != http.MethodPost || got.URL.Path != "/marker-one" || got.Header.Get("Length") != "358" ||
		got.Header.Get("Topic") != "deck" || got.Header.Get("TTL") != "600" ||
		!strings.HasPrefix(got.Header.Get("Authorization"), "vapid t=") {
		t.Errorf("message: %s %s, %s bytes", got.Method, got.URL.Path, got.Header.Get("Length"))
	}
	eventually(t, "the editor is told when", func() bool {
		phones := get[[]model.PushPhone](t, g.editor, token, "/admin/push")
		return len(phones) == 1 && phones[0].Device == first.id && phones[0].At > 0 && phones[0].Error == ""
	})

	// Nowhere else: not in another file of the data folder, nor in an answer.
	elsewhere := func() {
		t.Helper()
		files := 0
		err := filepath.WalkDir(g.data, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() || path == filepath.Join(g.data, "push.json") {
				return err
			}
			if strings.HasPrefix(d.Name(), "push") {
				t.Errorf("a second file: %s", d.Name())
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files++
			for i, secret := range secrets {
				if strings.Contains(string(content), secret) {
					t.Errorf("%s holds secret %d", d.Name(), i)
				}
			}
			return nil
		})
		if err != nil || files == 0 {
			t.Fatal(files, err)
		}
		for _, path := range []string{"/admin/config", "/admin/devices", "/admin/push", "/admin/system"} {
			_, data := editor(http.MethodGet, path, "")
			for i, secret := range secrets {
				if strings.Contains(string(data), secret) {
					t.Errorf("%s holds secret %d", path, i)
				}
			}
		}
		for i, secret := range secrets {
			if strings.Contains(g.stderr.String()+g.stdout.String(), secret) {
				t.Errorf("the output holds secret %d", i)
			}
		}
	}
	elsewhere()

	// The phone is removed.
	if status, data := editor(http.MethodDelete, "/admin/devices/"+first.id, ""); status != http.StatusOK {
		t.Fatalf("remove: %d %s", status, data)
	}
	if n := registered(); n != 0 {
		t.Errorf("%d registrations after removing the phone", n)
	}

	// The connection is switched, off and on.
	signUp(newPhone(), "/marker-two")
	if view := private(t, g, token, `{"on":false}`); view.State != stateReady {
		t.Fatalf("turned off: %+v", view)
	}
	if n := registered(); n != 0 {
		t.Errorf("%d registrations after switching the connection", n)
	}
	private(t, g, token, `{"on":true}`)

	// The push service no longer knows the registration.
	gone := newPhone()
	signUp(gone, "/marker-three")
	receiver.answer(http.StatusGone, false)
	testFor(gone)
	eventually(t, "the registration is deleted", func() bool { return registered() == 0 })
	if h := helloThroughProxy(t, g, gone); h.Push == "" || h.Pushed {
		t.Errorf("hello after a 410: key %v, pushed %v", h.Push != "", h.Pushed)
	}
	receiver.answer(http.StatusCreated, false)
	signUp(gone, "/marker-four")
	if h := helloThroughProxy(t, g, gone); !h.Pushed {
		t.Error("not pushed after signing up again")
	}

	// The switch.
	turn(false)
	if readPush(t, g.data) != nil {
		t.Error("push.json is there after the switch")
	}
	if h := helloThroughProxy(t, g, gone); h.Push != "" || h.Pushed {
		t.Errorf("hello while off: %v", h.Pushed)
	}
	turn(true)
	stored = readPush(t, g.data)
	if stored == nil || len(stored.Phones) != 0 || slices.Contains(secrets, stored.Key) {
		t.Fatal("not a new key")
	}
	secrets = append(secrets, stored.Key)

	// The program quits while a message is being sent.
	last := newPhone()
	signUp(last, "/marker-five")
	elsewhere()
	receiver.answer(0, true)
	testFor(last)
	g.end()

	log, err := os.ReadFile(filepath.Join(g.data, "logs", "afterf12.log"))
	if err != nil {
		t.Fatal(err)
	}
	for i, secret := range append(secrets, receiver.host, hello.Push, `"kind"`, "needs you") {
		if strings.Contains(string(log), secret) || strings.Contains(g.stderr.String(), secret) {
			t.Errorf("the log holds secret %d", i)
		}
	}
	for _, want := range []string{"phone signed up for notifications", "notification registration gone"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("the log lacks %q", want)
		}
	}
}

// The program reads the roster at its start for a phone that is signed up.
func TestPushReadsAtStart(t *testing.T) {
	logDuration(t)
	dir := t.TempDir()
	runs := filepath.Join(dir, "runs")
	bin := filepath.Join(dir, "claude")
	script := "#!/bin/sh\necho \"$1\" >> '" + runs + "'\necho '[]'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	receiver := newPushReceiver(t)

	ownHome(t)
	data := t.TempDir()
	a := &app{opts: options{fake: true, dev: true}, log: slog.New(slog.DiscardHandler), ctx: t.Context()}
	if _, err := a.open(data); err != nil {
		t.Fatal(err)
	}
	config, rev := a.store.Config()
	config.Settings.Push.On = true
	if _, err := a.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	if err := a.store.PutDevice(model.Device{ID: "d_1", Name: "Pixel", Key: "a2V5"}); err != nil {
		t.Fatal(err)
	}
	sub := registration(t, "http://"+receiver.host+"/x")
	if found, err := a.store.PutPushPhone(push.Phone{Device: "d_1", Subscription: sub}); !found || err != nil {
		t.Fatal(found, err)
	}
	if err := a.store.Close(); err != nil {
		t.Fatal(err)
	}

	startAgentIn(t, data, "-claude", bin, "-push-host", receiver.host)
	eventually(t, "the roster is read with no phone connected", func() bool {
		lines, _ := os.ReadFile(runs)
		return strings.Contains(string(lines), "agents")
	})
}

// holds saves how Claude's permission requests are held.
func (h *lockedApp) holds(mode string) {
	h.t.Helper()
	config, rev := h.a.store.Config()
	config.Settings.Claude.Hold = mode
	if _, err := h.a.store.SaveConfig(config, rev); err != nil {
		h.t.Fatal(err)
	}
}

// request sends a permission request and does not wait for its answer. The
// channel is closed once the agent has it.
func (h *lockedApp) request(session string) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		body := fmt.Sprintf(`{"session_id":%q,"cwd":"/tmp/web","hook_event_name":"PermissionRequest",`+
			`"tool_name":"Bash","tool_input":{"command":"ls"}}`, session)
		req := httptest.NewRequest(http.MethodPost, "/hook/v1/PermissionRequest", strings.NewReader(body))
		h.a.broker.HandleHook(httptest.NewRecorder(), req, claude.Source, "PermissionRequest")
	}()
	synctest.Wait()
	return done
}

// approval is the ID of the request that the open deck was shown.
func (h *lockedApp) approval(deck *hub.Sub) string {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(h.t.Context(), time.Second)
	defer cancel()
	for {
		event, data, err := deck.Next(ctx)
		if err != nil {
			h.t.Fatal(err)
		}
		var list model.Approvals
		if event == model.EvApprovals && json.Unmarshal(data, &list) == nil && len(list.Items) == 1 {
			return list.Items[0].ID
		}
	}
}

// A request that the user has seen on an open deck and that then goes back to the
// computer is not told again (spec 88.6).
func TestPushSeenRequestGoesBack(t *testing.T) {
	for _, way := range []struct {
		name, hold string
		end        func(h *lockedApp, deck *hub.Sub)
	}{
		{"the last deck closed", model.HoldHandoff, func(_ *lockedApp, deck *hub.Sub) {
			deck.Close()
			time.Sleep(agents.PhoneGrace)
		}},
		{"time over while open", model.HoldHandoff, func(_ *lockedApp, deck *hub.Sub) {
			time.Sleep(agents.HandoffHold)
			deck.Close()
		}},
		{"time over after the deck closed", model.HoldRace, func(_ *lockedApp, deck *hub.Sub) {
			deck.Close()
			time.Sleep(agents.RaceHold)
		}},
		{"Answer at computer", model.HoldHandoff, func(h *lockedApp, deck *hub.Sub) {
			if err := h.a.broker.Decide(h.approval(deck), model.Decision{Choice: "release"}); err != nil {
				h.t.Error(err)
			}
			deck.Close()
		}},
	} {
		inBubble(t, way.name, func(t *testing.T) {
			// Which of two things comes first is what is tried, so several times.
			for range 20 {
				h := working(t)
				h.holds(way.hold)
				h.hook("UserPromptSubmit", "s1")
				h.hook("PreToolUse", "s1")
				h.pass(time.Minute)
				deck, err := h.a.hub.Subscribe(h.device)
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				h.roster(listedAs("s1", "waiting"))
				answered := h.request("s1")
				h.pass(3 * time.Second)
				status := func() string { return h.a.table.View()[0].Status }
				if got := status(); got != model.StApproval {
					t.Fatalf("seen as %q", got)
				}
				way.end(h, deck)
				synctest.Wait()
				select {
				case <-answered:
				default:
					t.Fatal("still held")
				}
				if got := status(); got != model.StWaiting {
					t.Fatalf("after it went back: %q", got)
				}
				h.quiet()

				// The next new request is told.
				h.roster(listedAs("s1", "busy"))
				h.hook("PostToolUse", "s1")
				h.hook("PreToolUse", "s1")
				h.pass(time.Minute)
				h.roster(listedAs("s1", "waiting"))
				next := h.request("s1")
				h.pass(19 * time.Second)
				h.sent()
				h.pass(2 * time.Second)
				h.svc.mu.Lock()
				n := len(h.svc.sent)
				h.svc.sent = nil
				h.svc.mu.Unlock()
				if n != 1 {
					t.Fatalf("%d messages for the next request", n)
				}
				h.a.broker.ReleaseAll()
				<-next
				h.stop()
				if t.Failed() {
					return
				}
			}
		})
	}
}
