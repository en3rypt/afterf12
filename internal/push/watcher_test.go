package push

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// rig is a Watcher in a bubble of synctest, with stand-ins around it.
type rig struct {
	t     *testing.T
	w     *Watcher
	start time.Time

	mu      sync.Mutex
	phones  []Phone
	online  map[string]bool
	reply   Reply
	got     []string // "at device kind n"
	gone    []string
	hanging map[string]bool // devices whose push service never answers
}

func phoneOf(device string, done bool) Phone {
	return Phone{device, Subscription{Endpoint: "stand-in " + device}, done}
}

// newRig starts a Watcher for the phones. The sessions of at are there before.
func newRig(t *testing.T, phones []Phone, at ...string) *rig {
	r := &rig{t: t, start: time.Now(), phones: phones, online: map[string]bool{},
		hanging: map[string]bool{}, reply: Reply{Outcome: Sent, Status: 201}}
	r.w = New(Options{
		Phones: func() []Phone { r.mu.Lock(); defer r.mu.Unlock(); return slices.Clone(r.phones) },
		Online: func(device string) bool { r.mu.Lock(); defer r.mu.Unlock(); return r.online[device] },
		Send: func(ctx context.Context, sub Subscription, m Message) Reply {
			device := strings.TrimPrefix(sub.Endpoint, "stand-in ")
			r.mu.Lock()
			r.got = append(r.got, fmt.Sprintf("%v %s %s %d", time.Since(r.start), device, m.Kind, m.N))
			hang, reply := r.hanging[device], r.reply
			r.mu.Unlock()
			if hang {
				<-ctx.Done()
				return Reply{Outcome: Later}
			}
			return reply
		},
		Gone: func(device string, sub Subscription) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.gone = append(r.gone, device)
			r.phones = slices.DeleteFunc(r.phones, func(p Phone) bool { return p.Device == device && p.Subscription == sub })
		},
	})
	r.state(at...)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); r.w.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	synctest.Wait()
	return r
}

// state gives the Watcher the sessions, each as "id status".
func (r *rig) state(sessions ...string) {
	list := []model.Session{}
	for _, s := range sessions {
		id, status, _ := strings.Cut(s, " ")
		list = append(list, model.Session{ID: id, Status: status})
	}
	r.w.State(list)
	synctest.Wait()
}

func (r *rig) pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func (r *rig) set(change func()) {
	r.mu.Lock()
	change()
	r.mu.Unlock()
}

// deck opens or closes the deck on a phone and, as the program does, tells the
// Watcher.
func (r *rig) deck(device string, open bool) {
	r.set(func() { r.online[device] = open })
	r.w.Look()
	synctest.Wait()
}

// want checks what was sent since the last call, without the times.
func (r *rig) want(messages ...string) {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	got := []string{}
	for _, g := range r.got {
		_, rest, _ := strings.Cut(g, " ")
		got = append(got, rest)
	}
	r.got = nil
	slices.Sort(got) // phones are served at the same time
	if !slices.Equal(got, append([]string{}, messages...)) {
		r.t.Errorf("after %v sent %q, want %q", time.Since(r.start), got, messages)
	}
}

// after checks that nothing is sent before d has passed, and then these.
func (r *rig) after(d time.Duration, messages ...string) {
	r.t.Helper()
	r.pass(d - time.Millisecond)
	r.want()
	r.pass(time.Millisecond)
	r.want(messages...)
}

// quiet checks that nothing is sent for two hours.
func (r *rig) quiet() {
	r.t.Helper()
	r.pass(2 * time.Hour)
	r.want()
}

func one() []Phone { return []Phone{phoneOf("p", true)} }

func bubble(t *testing.T, name string, f func(t *testing.T)) {
	t.Run(name, func(t *testing.T) { synctest.Test(t, f) })
}

func TestRule98(t *testing.T) {
	bubble(t, "20 s, and only if it still holds", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy")
		r.state("a approval", "b busy")
		r.after(20*time.Second, "p need 1")
		r.quiet()

		r.state("a busy", "b busy")
		r.state("a approval", "b busy")
		r.pass(19 * time.Second)
		r.state("a busy", "b busy") // answered at the computer
		r.quiet()

		// Counted anew at the end of the wait.
		r.state("a question", "b busy")
		r.pass(15 * time.Second)
		r.state("a question", "b waiting")
		r.after(5*time.Second, "p need 2")
	})

	bubble(t, "a short one does not stand for a younger one", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy")
		r.state("a approval", "b busy")
		r.pass(10 * time.Second)
		r.state("a busy", "b approval")
		r.after(20*time.Second, "p need 1")
	})

	bubble(t, "one a minute", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy", "c busy")
		r.state("a approval", "b busy", "c busy")
		r.after(20*time.Second, "p need 1")
		r.pass(10 * time.Second)
		r.state("a approval", "b approval", "c busy")
		r.pass(30 * time.Second)
		r.state("a approval", "b approval", "c approval") // counted into the next
		r.after(20*time.Second, "p need 3")
		r.quiet()
	})

	bubble(t, "12 an hour", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		for range 12 {
			r.state("a approval")
			r.after(20*time.Second, "p need 1")
			r.state("a busy")
			r.pass(100 * time.Second)
		}
		// 24 minutes have passed: the next goes an hour after the first.
		r.state("a approval")
		r.after(36*time.Minute+20*time.Second, "p need 1")
		r.state("a busy")
		r.state("a approval")
		r.after(2*time.Minute, "p need 1")
	})

	bubble(t, "never more, however much happens", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		for i := range 4 * 360 { // four hours, something new every 10 s
			r.state("a " + []string{model.StBusy, model.StApproval, model.StApproval, model.StFailed}[i%4])
			r.pass(10 * time.Second)
		}
		var at []time.Duration
		for _, g := range r.got {
			d, err := time.ParseDuration(strings.Fields(g)[0])
			if err != nil {
				t.Fatal(err)
			}
			at = append(at, d)
		}
		if len(at) < 36 {
			t.Fatalf("only %d messages", len(at))
		}
		for i := 1; i < len(at); i++ {
			if at[i]-at[i-1] < time.Minute {
				t.Errorf("two within %v", at[i]-at[i-1])
			}
			if i >= 12 && at[i]-at[i-12] < time.Hour {
				t.Errorf("13 within %v", at[i]-at[i-12])
			}
		}
	})

	bubble(t, "no repeat", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy", "c busy")
		r.state("a approval", "b busy", "c busy")
		r.after(20*time.Second, "p need 1")
		r.pass(time.Minute)
		r.state("a approval", "b failed", "c busy") // still "need 1"
		r.quiet()
		r.state("a approval", "b failed", "c approval")
		r.after(20*time.Second, "p need 2")
		r.pass(time.Minute)
		r.state("a approval", "b failed", "c busy")
		r.state("a approval", "b busy", "c busy")
		r.state("a approval", "b failed", "c busy") // a smaller number
		r.quiet()

		// Once nothing of it holds, the next one is told again.
		r.state("a busy", "b busy", "c busy")
		r.state("a approval", "b busy", "c busy")
		r.after(20*time.Second, "p need 1")
	})

	bubble(t, "none while the deck is open", func(t *testing.T) {
		r := newRig(t, []Phone{phoneOf("p", true), phoneOf("q", true)}, "a busy", "b busy")
		r.deck("p", true)
		r.state("a approval", "b busy")
		r.after(20*time.Second, "q need 1")
		r.quiet()
		r.deck("p", false)
		r.quiet() // what was on the open deck is no news
		r.state("a approval", "b approval")
		r.after(20*time.Second, "p need 2", "q need 2")

		// Opened during the wait, and closed again before its end.
		r.state("a busy", "b busy")
		r.pass(time.Hour)
		r.state("a approval", "b busy")
		r.pass(10 * time.Second)
		r.deck("p", true)
		r.pass(2 * time.Second)
		r.deck("p", false)
		r.after(8*time.Second, "q need 1")
		r.quiet()
	})

	bubble(t, "what was told is forgotten when the deck opens", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy")
		r.state("a approval", "b busy")
		r.after(20*time.Second, "p need 1")
		r.deck("p", true)
		r.pass(time.Minute)
		r.deck("p", false)
		r.state("a approval", "b failed")
		r.after(20*time.Second, "p need 1") // a still needs you
	})

	bubble(t, "a deck open for 100 ms", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy")
		r.state("a failed", "b busy")
		r.pass(10 * time.Second)
		r.deck("p", true)
		r.pass(100 * time.Millisecond)
		r.deck("p", false)
		r.quiet() // what was there has been seen
		r.state("a failed", "b done")
		r.after(20*time.Second, "p done 1") // without a
	})

	bubble(t, "finished only after 30 s of work, and if wanted", func(t *testing.T) {
		r := newRig(t, []Phone{phoneOf("p", true), phoneOf("q", false)}, "old busy", "a idle")
		r.state("old busy", "a busy")
		r.pass(29 * time.Second)
		r.state("old busy", "a done")
		r.quiet()
		r.state("old busy", "a busy")
		r.pass(15 * time.Second)
		r.state("old busy", "a approval") // a request is part of the work
		r.pass(5 * time.Second)
		r.state("old busy", "a busy")
		r.pass(10 * time.Second)
		r.state("old busy", "a done")
		r.after(20*time.Second, "p done 1")
		// At work at the program's start: counts as long.
		r.pass(time.Minute)
		r.state("old done", "a done")
		r.after(20*time.Second, "p done 2")
		// A session first seen as done has not been seen to work.
		r.state("old done", "a done", "new done")
		r.quiet()
	})

	bubble(t, "at the start nothing counts", func(t *testing.T) {
		r := newRig(t, one(), "a approval", "b failed", "c done", "d busy")
		r.quiet()
		r.state("a approval", "b failed", "c done", "d failed")
		r.after(20*time.Second, "p need 1") // it does need you
		r.pass(time.Minute)
		r.state("a busy", "b failed", "c done", "d failed")
		r.pass(time.Minute)
		r.state("a busy", "b failed", "c done", "d failed", "e failed")
		r.after(20*time.Second, "p failed 2") // without b, which failed before
	})

	bubble(t, "ends since the deck was last open", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy")
		r.state("a failed", "b busy")
		r.after(20*time.Second, "p failed 1")
		r.deck("p", true)
		r.pass(time.Minute)
		r.deck("p", false)
		r.state("a failed", "b done")
		r.after(20*time.Second, "p done 1")
	})

	bubble(t, "need before failed before done", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy", "c busy")
		r.state("a done", "b failed", "c approval")
		r.after(20*time.Second, "p need 1")
		r.quiet()
		r.state("a busy", "b busy", "c busy")
		r.pass(time.Minute)
		r.state("a done", "b failed", "c busy")
		r.after(20*time.Second, "p failed 1")
	})

	bubble(t, "a test", func(t *testing.T) {
		r := newRig(t, one())
		r.set(func() { r.online["p"] = true })
		r.w.Test("p", 5*time.Second)
		r.w.Test("unknown", 0)
		synctest.Wait()
		r.after(5*time.Second, "p test 1")
		if at, problem := r.w.Status("p"); at != model.Ms(time.Now()) || problem != "" {
			t.Errorf("status %d %q", at, problem)
		}
		r.set(func() { r.reply = Reply{Outcome: Later, Status: 503} })
		r.w.Test("p", 0)
		synctest.Wait()
		r.want("p test 1")
		if _, problem := r.w.Status("p"); problem != "Refused (503)" {
			t.Errorf("status %q", problem)
		}
		r.quiet() // a test is not tried again
		r.set(func() { r.reply = Reply{Outcome: Gone, Status: 410} })
		r.w.Test("p", 0)
		synctest.Wait()
		r.want("p test 1")
		if !slices.Equal(r.gone, []string{"p"}) {
			t.Errorf("gone %q", r.gone)
		}
	})
}

func TestWatcherAnswers(t *testing.T) {
	bubble(t, "accepted", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		if at, problem := r.w.Status("p"); at != 0 || problem != "" {
			t.Errorf("before: %d %q", at, problem)
		}
		r.state("a approval")
		r.after(20*time.Second, "p need 1")
		if at, problem := r.w.Status("p"); at != model.Ms(time.Now()) || problem != "" {
			t.Errorf("status %d %q", at, problem)
		}
	})

	bubble(t, "gone", func(t *testing.T) {
		r := newRig(t, []Phone{phoneOf("p", true), phoneOf("q", true)}, "a busy", "b busy")
		r.set(func() { r.reply = Reply{Outcome: Gone, Status: 410} })
		r.state("a approval", "b busy")
		r.after(20*time.Second, "p need 1", "q need 1")
		slices.Sort(r.gone)
		if !slices.Equal(r.gone, []string{"p", "q"}) {
			t.Errorf("gone %q", r.gone)
		}
		r.state("a approval", "b approval")
		r.quiet()
		// Signed up again while the deck was open: only what is new after it.
		r.set(func() {
			r.reply = Reply{Outcome: Sent, Status: 201}
			r.phones = []Phone{{Device: "p", Subscription: Subscription{Endpoint: "stand-in p", Auth: "new"}}}
		})
		r.state("a busy", "b approval")
		r.quiet()
		r.state("a approval", "b approval")
		r.after(20*time.Second, "p need 2")
	})

	for _, c := range []struct {
		name  string
		after time.Duration
		wait  time.Duration
	}{
		{"later, no time named", 0, time.Minute},
		{"later, a short time named", 5 * time.Second, time.Minute},
		{"later, a long time named", 10 * time.Minute, 10 * time.Minute},
	} {
		bubble(t, c.name, func(t *testing.T) {
			r := newRig(t, one(), "a busy", "b busy")
			r.set(func() { r.reply = Reply{Outcome: Later, Status: 429, After: c.after} })
			r.state("a approval", "b busy")
			r.after(20*time.Second, "p need 1")
			if _, problem := r.w.Status("p"); problem != "Refused (429)" {
				t.Errorf("status %q", problem)
			}
			r.after(c.wait, "p need 1") // once more
			r.quiet()                   // and no more
			// The next moment has its own two tries.
			r.state("a approval", "b approval")
			r.after(20*time.Second, "p need 2")
			r.after(c.wait, "p need 2")
			r.quiet()
		})
	}

	bubble(t, "later, and it no longer holds", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		r.set(func() { r.reply = Reply{Outcome: Later} })
		r.state("a approval")
		r.after(20*time.Second, "p need 1")
		r.pass(30 * time.Second)
		r.state("a busy")
		r.quiet()
	})

	bubble(t, "later, counted anew", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy")
		r.set(func() { r.reply = Reply{Outcome: Later} })
		r.state("a approval", "b busy")
		r.after(20*time.Second, "p need 1")
		r.set(func() { r.reply = Reply{Outcome: Sent} })
		r.pass(10 * time.Second)
		r.state("a approval", "b approval")
		r.after(50*time.Second, "p need 2")
		if _, problem := r.w.Status("p"); problem != "" {
			t.Errorf("status %q", problem)
		}
		r.quiet()
	})

	bubble(t, "refused", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy")
		r.set(func() { r.reply = Reply{Outcome: Refused, Status: 403, Reason: "BadJwtToken"} })
		r.state("a approval", "b busy")
		r.after(20*time.Second, "p need 1")
		if _, problem := r.w.Status("p"); problem != "Refused (403, BadJwtToken)" {
			t.Errorf("status %q", problem)
		}
		r.quiet()
		r.state("a approval", "b failed") // the next moment
		r.after(20*time.Second, "p need 1")
	})

	bubble(t, "one of three never answers", func(t *testing.T) {
		r := newRig(t, []Phone{phoneOf("p", true), phoneOf("q", true), phoneOf("r", true)}, "a busy", "b busy")
		r.set(func() { r.hanging["q"] = true })
		r.state("a approval", "b busy")
		r.after(20*time.Second, "p need 1", "q need 1", "r need 1")
		r.pass(time.Minute)
		r.state("a approval", "b approval")
		r.after(20*time.Second, "p need 2", "r need 2")
	})

	bubble(t, "switched off with something waiting", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		r.state("a approval")
		r.pass(10 * time.Second)
		r.set(func() { r.phones = nil })
		r.quiet()
	})
}

func TestStateNeverBlocks(t *testing.T) {
	held := make(chan struct{})
	defer close(held)
	// Without Run, and with every function stuck.
	w := New(Options{
		Phones: func() []Phone { <-held; return nil },
		Online: func(string) bool { <-held; return false },
		Gone:   func(string, Subscription) { <-held },
	})
	sessions := []model.Session{{ID: "a", Status: model.StBusy}}
	for i := range 1000 {
		sessions[0].Status = []string{model.StBusy, model.StApproval}[i%2]
		w.State(sessions)
		w.Look()
		w.Test("p", 0)
	}
}

// A finished session stays listed for half an hour. While the phone is locked
// that must not wake anything.
func TestNoTimeToLookAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent []Message
		w := New(Options{
			Phones: one,
			Send: func(_ context.Context, _ Subscription, m Message) Reply {
				sent = append(sent, m)
				return Reply{Outcome: Sent}
			},
		})
		// step is called here in the place of Run.
		none := func(when string) {
			t.Helper()
			if next := w.step(t.Context()); !next.IsZero() {
				t.Errorf("%s: look again in %v", when, time.Until(next))
			}
			synctest.Wait()
		}
		sessions := func(status ...string) {
			list := []model.Session{}
			for i, s := range status {
				list = append(list, model.Session{ID: fmt.Sprint(i), Status: s})
			}
			w.State(list)
		}

		sessions(model.StDone, model.StBusy)
		none("finished before the start")
		sessions(model.StDone, model.StDone) // at work since the start: long
		if next := w.step(t.Context()); time.Until(next) != 20*time.Second {
			t.Errorf("waiting: look again in %v", time.Until(next))
		}
		time.Sleep(20 * time.Second)
		none("being sent")
		if len(sent) != 1 || sent[0] != (Message{KindDone, 1}) {
			t.Fatalf("sent %v", sent)
		}
		none("told")
		sessions(model.StDone, model.StDone, model.StBusy)
		sessions(model.StDone, model.StDone, model.StDone) // too short to count
		none("finished after a short time")
	})
}

// Three phones over real connections to a receiver of the test; one push service
// never answers.
func TestThreePhones(t *testing.T) {
	release := make(chan struct{})
	arrived := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		arrived <- r.URL.Path
		if r.URL.Path == "/q" {
			<-release
		}
		w.WriteHeader(201)
	}))
	defer srv.Close()
	defer close(release)

	var phones []Phone
	for _, device := range []string{"p", "q", "r"} {
		phones = append(phones, Phone{Device: device, Subscription: newStandIn(t).sub(srv.URL + "/" + device)})
	}
	w := New(Options{
		Phones: func() []Phone { return phones },
		Send:   local(newKey(t), srv).Send,
	})
	w.wait = time.Millisecond // the wait itself is tested with synctest
	w.State([]model.Session{{ID: "a", Status: model.StBusy}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	w.State([]model.Session{{ID: "a", Status: model.StApproval}})

	paths := []string{}
	for range phones {
		select {
		case p := <-arrived:
			paths = append(paths, p)
		case <-time.After(time.Minute):
			t.Fatalf("only %q arrived", paths)
		}
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"/p", "/q", "/r"}) {
		t.Errorf("arrived %q", paths)
	}
	accepted := func(device string) bool { at, _ := w.Status(device); return at != 0 }
	for limit := time.Now().Add(time.Minute); !accepted("p") || !accepted("r"); time.Sleep(time.Millisecond) {
		if time.Now().After(limit) {
			t.Fatal("the others waited for the silent one")
		}
	}
	// The program quits while one is being sent.
	cancel()
	select {
	case <-done:
	case <-time.After(time.Minute):
		t.Fatal("Run does not end")
	}
	if accepted("q") {
		t.Error("q was never answered")
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestLogHoldsNoSecret(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		key := newKey(t)
		stand := newStandIn(t)
		sub := stand.sub("https://fcm.googleapis.com/fcm/send/very-secret-address")
		network := &wire{}
		s := NewSender(SenderOptions{Key: func() *Key { return key }, Client: &http.Client{Transport: network}})
		log := &lockedBuffer{}
		w := New(Options{
			Phones: func() []Phone { return []Phone{{Device: "p", Subscription: sub}} },
			Send:   s.Send,
			Log:    slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		})
		w.State(nil)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done }()

		for _, status := range []int{201, 410, 429, 403} {
			network.mu.Lock()
			network.status = status
			network.mu.Unlock()
			w.Test("p", 0)
			synctest.Wait()
		}
		if network.count() != 4 || strings.Count(log.String(), "\n") != 4 {
			t.Fatalf("%d requests, log:\n%s", network.count(), log)
		}
		secrets := []string{"very-secret", "googleapis", "https", sub.P256dh, sub.Auth, key.Public(), "vapid",
			"eyJ", "kind", "agent"}
		for _, secret := range secrets {
			if strings.Contains(log.String(), secret) {
				t.Errorf("the log holds %q", secret)
			}
		}
	})
}
