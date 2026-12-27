package push

// The one Refresh before a message goes, spec 87.2.

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// looks stands in for Refresh.
type looks struct {
	r     *rig
	takes time.Duration
	then  []string // the sessions it finds, as state takes them; nil: it fails

	mu      sync.Mutex
	at      []string // when it was asked for
	running int
}

// refreshing gives the Watcher of r a Refresh.
func refreshing(r *rig, takes time.Duration, then ...string) *looks {
	l := &looks{r: r, takes: takes, then: then}
	r.w.mu.Lock()
	r.w.o.Refresh = l.look
	r.w.mu.Unlock()
	return l
}

func (l *looks) look(ctx context.Context) {
	l.mu.Lock()
	l.at = append(l.at, time.Since(l.r.start).String())
	l.running++
	if l.running != 1 {
		l.r.t.Errorf("%d at once", l.running)
	}
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.running--
	}()
	select {
	case <-time.After(l.takes):
	case <-ctx.Done():
		return
	}
	if l.then == nil {
		return
	}
	list := []model.Session{}
	for _, s := range l.then {
		id, status, _ := strings.Cut(s, " ")
		list = append(list, model.Session{ID: id, Status: status})
	}
	l.r.w.State(list)
}

// asked checks when it was asked for since the last call.
func (l *looks) asked(times ...string) {
	l.r.t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Equal(l.at, times) {
		l.r.t.Errorf("after %v asked at %q, want %q", time.Since(l.r.start), l.at, times)
	}
	l.at = nil
}

func TestRefresh(t *testing.T) {
	bubble(t, "asked before the message, which goes right after", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		l := refreshing(r, 0, "a approval")
		r.state("a approval")
		r.pass(19 * time.Second)
		l.asked()
		r.after(time.Second, "p need 1")
		l.asked("20s")
		r.quiet()
		l.asked()
	})

	bubble(t, "5 s", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		l := refreshing(r, 5*time.Second, "a approval")
		r.state("a approval")
		r.after(25*time.Second, "p need 1")
		l.asked("20s")
		r.quiet()
	})

	bubble(t, "what ends during it is not told", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		l := refreshing(r, 5*time.Second, "a busy")
		r.state("a approval")
		r.quiet()
		l.asked("20s")
	})

	bubble(t, "one that fails: by what is known", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		l := refreshing(r, time.Second)
		r.state("a approval")
		r.after(21*time.Second, "p need 1")
		l.asked("20s")
	})

	bubble(t, "one that hangs: 15 s", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		l := refreshing(r, time.Hour, "a busy")
		r.state("a approval")
		r.after(35*time.Second, "p need 1")
		l.asked("20s")
		r.quiet()
	})

	bubble(t, "three phones, one Refresh", func(t *testing.T) {
		r := newRig(t, []Phone{phoneOf("p", true), phoneOf("q", true), phoneOf("s", true)}, "a busy")
		l := refreshing(r, time.Second, "a approval")
		r.state("a approval")
		r.after(21*time.Second, "p need 1", "q need 1", "s need 1")
		l.asked("20s")
	})

	bubble(t, "a deck opened during it", func(t *testing.T) {
		r := newRig(t, []Phone{phoneOf("p", true), phoneOf("q", true)}, "a busy")
		l := refreshing(r, 5*time.Second, "a approval")
		r.state("a approval")
		r.pass(22 * time.Second)
		r.deck("p", true)
		r.after(3*time.Second, "q need 1")
		l.asked("20s")
		r.quiet()
	})

	bubble(t, "not asked while nobody is due", func(t *testing.T) {
		r := newRig(t, one(), "a busy", "b busy")
		l := refreshing(r, 0, "a approval", "b busy")
		r.quiet()
		r.deck("p", true)
		r.state("a approval", "b busy")
		r.quiet()
		l.asked()
		r.deck("p", false)
		r.quiet() // it was seen
		l.asked()

		r.state("a busy", "b busy")
		r.state("a approval", "b busy")
		r.after(20*time.Second, "p need 1")
		l.asked("6h0m20s")
		// The next is held back by the minute: asked when it is due, not before.
		l.then = []string{"a approval", "b approval"}
		r.pass(10 * time.Second)
		r.state("a approval", "b approval")
		r.pass(49 * time.Second)
		l.asked()
		r.after(time.Second, "p need 2")
		l.asked("6h1m20s")
		// Once it is told, nothing is due any more.
		r.quiet()
		l.asked()
	})

	bubble(t, "good for 2 s", func(t *testing.T) {
		r := newRig(t, []Phone{phoneOf("p", true), phoneOf("q", false)}, "a busy", "b busy")
		r.state("a approval", "b busy")
		l := refreshing(r, 0, "a approval", "b busy")
		r.after(20*time.Second, "p need 1", "q need 1")
		l.asked("20s")
		r.pass(time.Hour)
		l.then = []string{"a approval", "b approval"}
		r.state("a approval", "b approval")
		r.after(20*time.Second, "p need 2", "q need 2")
		l.asked("1h0m40s")
	})

	bubble(t, "a test message doesn't ask", func(t *testing.T) {
		r := newRig(t, one(), "a busy")
		l := refreshing(r, 0, "a busy")
		r.w.Test("p", 0)
		synctest.Wait()
		r.want("p test 1")
		l.asked()
	})

	// The program quits while it is under way.
	bubble(t, "quitting", func(t *testing.T) {
		under := false
		w := New(Options{
			Phones:  one,
			Refresh: func(ctx context.Context) { under = true; <-ctx.Done() },
			Send: func(context.Context, Subscription, Message) Reply {
				t.Error("sent")
				return Reply{}
			},
		})
		w.State([]model.Session{{ID: "a", Status: model.StBusy}})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		w.State([]model.Session{{ID: "a", Status: model.StApproval}})
		time.Sleep(22 * time.Second)
		synctest.Wait()
		quit := time.Now()
		cancel()
		<-done
		if waited := time.Since(quit); !under || waited != 0 {
			t.Errorf("under way %v, quitting took %v", under, waited)
		}
	})
}
