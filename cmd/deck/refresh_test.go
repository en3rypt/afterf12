package main

// The one read before a message goes, spec 87.2, and that a program for tests
// sends to nobody, spec 87.3. The clock is that of synctest: nothing waits.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/claudecli"
	"deck/internal/model"
	"deck/internal/push"
)

// slow makes every read of the roster from now on take d.
func (h *lockedApp) slow(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.takes = d
}

// fails makes every read of the roster from now on end in err, nil for none.
func (h *lockedApp) fails(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.problem = err
}

// another signs up one more phone.
func (h *lockedApp) another(path string) {
	h.t.Helper()
	id, key := model.NewID("d"), make([]byte, 32)
	rand.Read(key)
	err := h.a.store.PutDevice(model.Device{ID: id, Name: path,
		Key: base64.RawURLEncoding.EncodeToString(key), May: model.FullControl()})
	if err != nil {
		h.t.Fatal(err)
	}
	sub := registration(h.t, "http://"+standHost+"/"+path)
	found, err := h.a.store.PutPushPhone(push.Phone{Device: id, Subscription: sub})
	if err != nil || !found {
		h.t.Fatal(found, err)
	}
	h.a.notify.Changed()
	synctest.Wait()
}

// every30 are the times from first to last, 30 s apart.
func every30(first, last time.Duration) (times []string) {
	for at := first; at <= last; at += pollAway {
		times = append(times, at.String())
	}
	return times
}

// working is a program with a signed-up phone and one session at work, without
// hooks.
func working(t *testing.T) *lockedApp {
	t.Helper()
	return newLockedApp(t, lockedOptions{entries: []claudecli.Entry{listedAs("s1", "busy")}})
}

func TestReadBeforeSending(t *testing.T) {
	// Check 1.
	inBubble(t, "without hooks, answered between the read and the message", func(t *testing.T) {
		h := working(t)
		h.roster(listedAs("s1", "waiting"))
		h.until(35 * time.Second)
		h.read("0s", "30s")
		h.roster(listedAs("s1", "busy"))
		h.until(81 * time.Second)
		h.read("50s", "1m20s")
		h.sent()
		h.quiet()
	})

	// Check 2.
	inBubble(t, "with hooks, approved at the computer before a long command", func(t *testing.T) {
		h := working(t)
		h.hook("UserPromptSubmit", "s1")
		h.hook("PreToolUse", "s1")
		h.until(time.Minute)
		h.read("0s", "1s", "31s")
		h.roster(listedAs("s1", "waiting"))
		h.hook("PermissionRequest", "s1")
		h.until(65 * time.Second)
		h.roster(listedAs("s1", "busy")) // approved; no event until the command ends
		h.until(2 * time.Minute)
		h.read("1m1s", "1m20s", "1m50s")
		h.until(11 * time.Minute)
		h.sent()
		h.hook("PostToolUse", "s1")

		// The next request of the same session is told.
		h.hook("PreToolUse", "s1")
		h.roster(listedAs("s1", "waiting"))
		h.hook("PermissionRequest", "s1")
		h.until(11*time.Minute + 19*time.Second)
		h.sent()
		h.until(11*time.Minute + 21*time.Second)
		h.sent("11m20s")
	})

	// Check 3.
	inBubble(t, "not answered", func(t *testing.T) {
		h := working(t)
		h.roster(listedAs("s1", "waiting"))
		h.until(49 * time.Second)
		h.read("0s", "30s")
		h.sent()
		h.until(50 * time.Second)
		h.read("50s")
		h.sent("50s")
		h.quiet()
	})

	// Check 4.
	inBubble(t, "a read that takes 5 s", func(t *testing.T) {
		h := working(t)
		h.slow(5 * time.Second)
		h.roster(listedAs("s1", "waiting"))
		h.until(59 * time.Second) // found at 35 s, due at 55 s
		h.read("0s", "30s", "55s")
		h.sent()
		h.until(time.Minute)
		h.sent("1m0s")
		h.quiet()
	})
	inBubble(t, "a need that ends during the read", func(t *testing.T) {
		h := working(t)
		h.slow(5 * time.Second)
		h.roster(listedAs("s1", "waiting"))
		h.until(57 * time.Second)
		h.read("0s", "30s", "55s")
		h.roster(listedAs("s1", "busy"))
		h.quiet()
	})

	// Check 5. A need that a hook told of stays when a read fails.
	inBubble(t, "a read that fails", func(t *testing.T) {
		h := working(t)
		h.hook("UserPromptSubmit", "s1")
		h.until(time.Minute)
		h.roster(listedAs("s1", "waiting"))
		h.hook("PermissionRequest", "s1")
		h.until(70 * time.Second)
		h.fails(errors.New("no answer"))
		h.until(81 * time.Second)
		h.sent("1m20s")
		h.quiet()
	})
	// One that only the roster told of goes from the table with a read that fails,
	// as it goes from the tiles. It is told once a read shows it again.
	inBubble(t, "a read that fails, without hooks", func(t *testing.T) {
		h := working(t)
		h.roster(listedAs("s1", "waiting"))
		h.until(40 * time.Second)
		h.fails(errors.New("no answer"))
		h.until(60 * time.Second)
		h.sent()
		h.fails(nil)
		h.until(101 * time.Second) // found again at 80 s
		h.read("0s", "30s", "50s", "1m20s", "1m40s")
		h.sent("1m40s")
	})
	inBubble(t, "a read that hangs", func(t *testing.T) {
		h := working(t)
		h.roster(listedAs("s1", "waiting"))
		h.until(40 * time.Second)
		h.slow(time.Hour)
		h.until(64 * time.Second)
		h.sent()
		h.until(65 * time.Second)
		h.sent("1m5s") // 15 s after it was asked for
	})

	// Check 6.
	inBubble(t, "three phones due at the same time", func(t *testing.T) {
		h := working(t)
		h.another("second")
		h.another("third")
		h.read("0s", "0s", "0s") // at the start, and after each registration
		h.roster(listedAs("s1", "waiting"))
		h.until(51 * time.Second)
		h.read("30s", "50s")
		h.svc.mu.Lock()
		defer h.svc.mu.Unlock()
		slices.Sort(h.svc.sent)
		if want := []string{"50s /marker-of-the-address", "50s /second", "50s /third"}; !slices.Equal(h.svc.sent, want) {
			t.Errorf("sent %q", h.svc.sent)
		}
		h.svc.sent = nil
	})

	// Check 7.
	inBubble(t, "a deck opened during the read", func(t *testing.T) {
		h := working(t)
		h.slow(5 * time.Second)
		h.roster(listedAs("s1", "waiting"))
		h.until(57 * time.Second)
		h.read("0s", "30s", "55s")
		stream, err := h.a.hub.Subscribe(h.device)
		if err != nil {
			t.Fatal(err)
		}
		h.until(2 * time.Minute)
		h.sent()
		stream.Close()
		h.quiet()
	})

	// Check 8.
	inBubble(t, "the program quits during the read", func(t *testing.T) {
		h := working(t)
		h.roster(listedAs("s1", "waiting"))
		h.until(40 * time.Second)
		h.slow(time.Hour)
		h.until(52 * time.Second)
		h.read("0s", "30s", "50s")
		quit := time.Now()
		h.stop()
		if waited := time.Since(quit); waited != 0 {
			t.Errorf("quitting took %v", waited)
		}
		h.sent()
	})

	// Check 10.
	inBubble(t, "nobody due: no read beyond the table", func(t *testing.T) {
		h := working(t)
		h.until(10 * time.Minute)
		h.read(every30(0, 10*time.Minute)...)
		h.roster(listedAs("s1", "waiting"))
		h.until(20 * time.Minute) // found at 10m30s, told at 10m50s
		want := append([]string{"10m30s"}, every30(10*time.Minute+50*time.Second, 20*time.Minute)...)
		h.read(want...)
		h.sent("10m50s")
	})
}

// Check 9: read asks for a poll of its own, and the poller still runs one at a
// time.
func TestPollerRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		type span struct{ from, to time.Duration }
		var mu sync.Mutex
		var polls []span
		running := 0
		p := newPoller(func() int { return 1 }, func(context.Context) time.Duration {
			mu.Lock()
			from := time.Since(start)
			running++
			if running != 1 {
				t.Errorf("%d polls at once", running)
			}
			mu.Unlock()
			time.Sleep(5 * time.Second)
			mu.Lock()
			defer mu.Unlock()
			running--
			polls = append(polls, span{from, time.Since(start)})
			return 0
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); p.run(ctx) }()

		var reads sync.WaitGroup
		read := func() {
			asked := time.Since(start)
			reads.Go(func() {
				p.read(ctx)
				returned := time.Since(start)
				mu.Lock()
				defer mu.Unlock()
				if !slices.ContainsFunc(polls, func(s span) bool { return s.from >= asked && s.to == returned }) {
					t.Errorf("asked at %v, returned at %v, polls %v", asked, returned, polls)
				}
			})
		}
		p.refresh()
		time.Sleep(time.Second)
		read() // during a slow poll
		time.Sleep(time.Second)
		read()
		p.refresh()
		reads.Wait()
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(polls) != 4 {
			t.Errorf("polls %v", polls)
		}
		// Asked for while nothing is to be read for, it returns without a poll, and
		// with a program that ends it returns at once.
		cancel()
		<-done
		ended := time.Now()
		p.read(ctx)
		if time.Since(ended) != 0 {
			t.Error("read waited for a poller that has stopped")
		}
	})
}

// countedRequests stands where every request of the usual client goes, so that
// none can leave this computer, and counts them.
type countedRequests struct {
	mu sync.Mutex
	to []string
}

func (c *countedRequests) RoundTrip(r *http.Request) (*http.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.to = append(c.to, r.URL.Host)
	return nil, errors.New("not sent by this test")
}

func (c *countedRequests) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.to)
}

// Rule 94: a program started with -fake contacts at most the receiver named by
// -push-host. Check 11.
func TestRule94Fake(t *testing.T) {
	counted := &countedRequests{}
	usual := http.DefaultTransport
	http.DefaultTransport = counted
	t.Cleanup(func() { http.DefaultTransport = usual })

	real := []string{
		"https://fcm.googleapis.com/fcm/send/x",
		"https://jmt17.google.com/fcm/send/x",
		"https://updates.push.services.mozilla.com/wpush/v2/x",
		"https://web.push.apple.com/x",
	}
	const receiver = "http://127.0.0.1:4711/x"
	all := append(slices.Clone(real), receiver, "https://127.0.0.1/x")

	a := bareApp(t, options{fake: true, dev: true})
	config, rev := a.store.Config()
	config.Settings.Push.On = true
	if _, err := a.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	send := func(n *notifier, address string) push.Reply {
		return n.sender.Send(t.Context(), registration(t, address), push.Message{Kind: push.KindNeed, N: 1})
	}
	// allows checks which addresses can be signed up, and that a message for any
	// other one is not even asked for.
	allows := func(what string, n *notifier, allowed ...string) {
		t.Helper()
		for _, address := range all {
			want := slices.Contains(allowed, address)
			if got := n.Check(registration(t, address)) == nil; got != want {
				t.Errorf("%s: %s can be signed up: %v", what, address, got)
			}
			if want {
				continue
			}
			before := counted.count()
			if r := send(n, address); r.Outcome != push.Refused || r.Reason != "Address not allowed" || counted.count() != before {
				t.Errorf("%s: %s: %+v, %d requests", what, address, r, counted.count()-before)
			}
		}
	}
	allows("-fake alone", a.notify)
	if counted.count() != 0 {
		t.Errorf("requests to %q", counted.to)
	}

	a.opts.pushHost = "127.0.0.1:4711"
	flagged := a.newNotifier()
	allows("-push-host", flagged, receiver)
	// The counter does see a request: this one goes to it and nowhere else.
	send(flagged, receiver)
	if !slices.Equal(counted.to, []string{"127.0.0.1:4711"}) {
		t.Errorf("requests to %q", counted.to)
	}

	// Without -fake the four services of the browsers' makers. Nothing is sent.
	a.opts.pushHost, a.opts.fake = "", false
	usualProgram := a.newNotifier()
	for _, address := range all {
		if got := usualProgram.Check(registration(t, address)) == nil; got != slices.Contains(real, address) {
			t.Errorf("without -fake: %s can be signed up: %v", address, got)
		}
	}
	if counted.count() != 1 {
		t.Errorf("requests to %q", counted.to)
	}
}

// The started program answers 400 to signing up, while it has nobody to send to.
func TestRule94FakeSignUp(t *testing.T) {
	bin, _ := stubTailscale(t)
	g := startAgent(t, "-tailscale", bin)
	token := editorToken(t, g)
	if view := private(t, g, token, `{"on":true}`); view.State != stateOn {
		t.Fatalf("turned on: %+v", view)
	}
	envelope := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
	envelope.Config.Settings.Push.On = true
	status, data := call(t, http.MethodPut, g.editor+"/admin/config", mustJSON(t, envelope),
		"Authorization", "Bearer "+token)
	if status != http.StatusOK {
		t.Fatalf("save: %d %s", status, data)
	}
	p := pairThroughProxy(t, g, pairOffer(t, g, token))
	for _, address := range []string{
		"https://fcm.googleapis.com/fcm/send/x", "https://jmt17.google.com/fcm/send/x",
		"https://updates.push.services.mozilla.com/wpush/v2/x", "https://web.push.apple.com/x",
		"http://127.0.0.1:4711/x",
	} {
		sub := registration(t, address)
		body := mustJSON(t, model.PushRequest{RID: model.NewID("q"), Endpoint: sub.Endpoint,
			P256dh: sub.P256dh, Auth: sub.Auth})
		status, data := throughProxy(t, g, http.MethodPost, "/api/push", body,
			"X-Deck-Auth", signature(p.id, p.key, http.MethodPost, "/api/push", body), "Origin", tailURL)
		if status != http.StatusBadRequest || !strings.Contains(string(data), `"invalid"`) {
			t.Errorf("%s: %d %s", address, status, data)
		}
	}
	if stored := readPush(t, g.data); stored == nil || len(stored.Phones) != 0 {
		t.Error("something was signed up")
	}
}
