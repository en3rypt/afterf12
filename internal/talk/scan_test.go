package talk

// Rule 113 for the conversations, for what a code scan found (spec 97).

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/agent"
)

// The conversations of at most 256 sessions are held, and the quietest goes.
func TestRule113(t *testing.T) {
	stop := agent.Said{Kind: "stop"}
	// held fails unless exactly the sessions from first to last are.
	held := func(t *testing.T, l *Log, first, last int) {
		t.Helper()
		if len(l.sessions) != 256 {
			t.Errorf("%d sessions", len(l.sessions))
		}
		for i := first; i <= last; i++ {
			if l.sessions[strconv.Itoa(i)] == nil {
				t.Fatalf("session %d went", i)
			}
		}
	}

	t.Run("one after another", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := New(on)
			for i := range 20000 {
				l.Event(ev(strconv.Itoa(i), stop))
				time.Sleep(time.Millisecond)
			}
			held(t, l, 20000-256, 19999)
			// The one that has just spoken is not the quietest any more.
			l.Event(ev(strconv.Itoa(20000-256), stop))
			time.Sleep(time.Millisecond)
			l.Event(ev("new", stop))
			if len(l.sessions) != 256 || l.sessions["new"] == nil || l.sessions[strconv.Itoa(20000-256)] == nil ||
				l.sessions[strconv.Itoa(20000-255)] != nil {
				t.Errorf("%d sessions, not the quietest went", len(l.sessions))
			}
		})
	})

	// All at the same time: the one that spoke last still stays.
	t.Run("all at once", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := New(on)
			for i := range 20000 {
				id := strconv.Itoa(i)
				l.Event(ev(id, stop))
				if len(entries(l, id)) != 1 {
					t.Fatalf("session %d, which spoke last, is not held", i)
				}
			}
			if len(l.sessions) != 256 {
				t.Errorf("%d sessions", len(l.sessions))
			}
		})
	})
}
