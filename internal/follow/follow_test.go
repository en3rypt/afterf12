package follow

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/agent"
)

// The tests run in synctest bubbles: Wait returns when every wait holds, and
// the test moves the clock.

// bubble runs f with fresh Waiters and ends all waits after it.
func bubble(t *testing.T, f func(t *testing.T, w *Waiters)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := New(nil)
		defer w.Close()
		f(t, w)
	})
}

// start begins a wait and returns where its result arrives.
func start(ctx context.Context, w *Waiters, session string) <-chan string {
	got := make(chan string, 1)
	go func() { got <- w.Wait(ctx, session) }()
	synctest.Wait()
	return got
}

// holds wants the wait of got not to have ended.
func holds(t *testing.T, got <-chan string) {
	t.Helper()
	synctest.Wait()
	select {
	case text := <-got:
		t.Errorf("the wait ended with %q", text)
	default:
	}
}

// ends wants the wait of got to have returned want.
func ends(t *testing.T, got <-chan string, want string) {
	t.Helper()
	synctest.Wait()
	select {
	case text := <-got:
		if text != want {
			t.Errorf("the wait returned %q, want %q", text, want)
		}
	default:
		t.Error("the wait holds")
	}
}

func event(session, name string) agent.Event {
	return agent.Event{Source: "claude", SessionID: session, Name: name}
}

func TestRule80(t *testing.T) {
	bubble(t, func(t *testing.T, w *Waiters) {
		const text = "Run `make check` and print $HOME,\n\"twice\" 'over' \\n %s é"
		if w.Send("a", text) {
			t.Error("sent with nobody waiting")
		}
		a, b := start(t.Context(), w, "a"), start(t.Context(), w, "b")
		if w.Send("c", text) {
			t.Error("sent to a session that doesn't wait")
		}
		if !w.Has("a") || !w.Has("b") || w.Has("c") {
			t.Error("Has is wrong")
		}
		if !w.Send("a", text) {
			t.Fatal("not sent")
		}
		if w.Has("a") {
			t.Error("still waits after Send")
		}
		if w.Send("a", text) {
			t.Error("sent twice")
		}
		ends(t, a, text)
		holds(t, b)

		// Nothing is kept for the next wait.
		a = start(t.Context(), w, "a")
		holds(t, a)
	})
}

func TestRule81(t *testing.T) {
	t.Run("the connection ends", func(t *testing.T) {
		bubble(t, func(t *testing.T, w *Waiters) {
			ctx, cancel := context.WithCancel(t.Context())
			a, b := start(ctx, w, "a"), start(t.Context(), w, "b")
			holds(t, a)
			cancel()
			ends(t, a, "")
			holds(t, b)
			if w.Has("a") || w.Send("a", "x") {
				t.Error("still waits")
			}
			ends(t, start(ctx, w, "a"), "")
			if w.Has("a") {
				t.Error("a wait that was over before it began is held")
			}
		})
	})

	for _, name := range []string{"UserPromptSubmit", "PreToolUse", "Interrupt", "SessionEnd"} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(t *testing.T, w *Waiters) {
				a, b := start(t.Context(), w, "a"), start(t.Context(), w, "b")
				sub := event("a", name)
				sub.AgentID = "helper"
				w.Event(sub)
				w.Event(event("c", name))
				holds(t, a)
				w.Event(event("a", name))
				ends(t, a, "")
				holds(t, b)
				if w.Has("a") || !w.Has("b") {
					t.Error("Has is wrong")
				}
			})
		})
	}

	t.Run("other events", func(t *testing.T) {
		bubble(t, func(t *testing.T, w *Waiters) {
			a := start(t.Context(), w, "a")
			for _, name := range []string{
				"Stop", "StopFailure", "PostToolUse", "PostToolUseFailure", "PermissionRequest",
				"Notification", "SessionStart", agent.EvReleased, "",
			} {
				w.Event(event("a", name))
			}
			holds(t, a)
		})
	})

	t.Run("8 hours", func(t *testing.T) {
		bubble(t, func(t *testing.T, w *Waiters) {
			a := start(t.Context(), w, "a")
			time.Sleep(time.Hour)
			b := start(t.Context(), w, "b")
			time.Sleep(7*time.Hour - time.Nanosecond)
			holds(t, a)
			time.Sleep(time.Nanosecond)
			ends(t, a, "")
			holds(t, b)
			if w.Has("a") || w.Send("a", "x") || !w.Has("b") {
				t.Error("Has is wrong after 8 hours")
			}
			time.Sleep(time.Hour)
			ends(t, b, "")
		})
	})

	t.Run("Close", func(t *testing.T) {
		bubble(t, func(t *testing.T, w *Waiters) {
			a, b := start(t.Context(), w, "a"), start(t.Context(), w, "b")
			w.Close()
			ends(t, a, "")
			ends(t, b, "")
			ends(t, start(t.Context(), w, "a"), "")
			if w.Has("a") || w.Send("a", "x") {
				t.Error("waits after Close")
			}
			w.Close()
		})
	})
}

// A blank text would end the wait as a release does, so it is not sent.
func TestBlankTextDoesNotEndAWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var changes atomic.Int32
		w := New(func() { changes.Add(1) })
		defer w.Close()
		got := start(t.Context(), w, "a")
		for _, blank := range []string{"", " ", "\n", " \t\r\n ", "\u00a0\u2003"} {
			if w.Send("a", blank) {
				t.Errorf("%q was sent", blank)
			}
			holds(t, got)
		}
		if !w.Has("a") || changes.Load() != 1 {
			t.Errorf("Has = %v after %d changes", w.Has("a"), changes.Load())
		}
		// The text is given as it is, blanks around it too.
		if !w.Send("a", " x\n") {
			t.Fatal("not sent")
		}
		ends(t, got, " x\n")
	})
}

func TestSecondWaitOfOneSession(t *testing.T) {
	bubble(t, func(t *testing.T, w *Waiters) {
		ctx, cancel := context.WithCancel(t.Context())
		first := start(ctx, w, "a")
		second := start(t.Context(), w, "a")
		ends(t, first, "")
		// The end of the older connection doesn't touch the newer wait.
		cancel()
		holds(t, second)
		if !w.Send("a", "text") {
			t.Fatal("not sent")
		}
		ends(t, second, "text")
	})
}

func TestAtMost64(t *testing.T) {
	bubble(t, func(t *testing.T, w *Waiters) {
		var got []<-chan string
		for i := range 64 {
			got = append(got, start(t.Context(), w, strconv.Itoa(i)))
		}
		for _, g := range got {
			holds(t, g)
		}
		// A second wait of one session takes no new place, and is then the newest.
		again := start(t.Context(), w, "0")
		ends(t, got[0], "")
		for _, g := range got[1:] {
			holds(t, g)
		}
		last := start(t.Context(), w, "64")
		ends(t, got[1], "")
		if w.Has("1") || w.Send("1", "x") {
			t.Error("the oldest still waits")
		}
		for _, g := range got[2:] {
			holds(t, g)
		}
		holds(t, again)
		holds(t, last)
		waiting := 0
		for i := range 65 {
			if w.Has(strconv.Itoa(i)) {
				waiting++
			}
		}
		if waiting != 64 {
			t.Errorf("%d wait", waiting)
		}
	})
}

func TestSentOnceWithTenSenders(t *testing.T) {
	bubble(t, func(t *testing.T, w *Waiters) {
		for range 50 {
			got := start(t.Context(), w, "a")
			gate := make(chan struct{})
			sent := make(chan string, 10)
			var senders sync.WaitGroup
			for i := range 10 {
				senders.Go(func() {
					<-gate
					if text := fmt.Sprintf("text %d", i); w.Send("a", text) {
						sent <- text
					}
				})
			}
			close(gate)
			senders.Wait()
			if len(sent) != 1 {
				t.Fatalf("%d senders succeeded", len(sent))
			}
			ends(t, got, <-sent)
		}
	})
}

// Everything at once: each text that Send reports as sent reaches one wait, and
// no other text reaches any.
func TestAllAtOnce(t *testing.T) {
	const n = 300
	var w *Waiters
	w = New(func() { w.Has("0") })
	var mu sync.Mutex
	sent, received := map[string]int{}, map[string]int{}
	note := func(m map[string]int, text string) {
		mu.Lock()
		defer mu.Unlock()
		m[text]++
	}
	var waits, others sync.WaitGroup
	for i := range n {
		session := strconv.Itoa(i % 80)
		ctx, cancel := context.WithCancel(t.Context())
		waits.Go(func() {
			if text := w.Wait(ctx, session); text != "" {
				note(received, text)
			}
		})
		others.Go(func() {
			if text := "text " + strconv.Itoa(i); w.Send(session, text) {
				note(sent, text)
			}
			w.Has(session)
			switch i % 3 {
			case 0:
				cancel()
			case 1:
				w.Event(event(session, "PreToolUse"))
			}
		})
		defer cancel()
	}
	others.Wait()
	w.Close()
	waits.Wait()
	if len(sent) != len(received) {
		t.Errorf("%d sent, %d received", len(sent), len(received))
	}
	for text := range sent {
		if received[text] != 1 {
			t.Errorf("%q received %d times", text, received[text])
		}
	}
}

func TestOnChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var seen []bool // whether "a" waited at each call
		var mu sync.Mutex
		var w *Waiters
		w = New(func() {
			has := w.Has("a")
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, has)
		})
		defer w.Close()
		want := func(what string, list ...bool) {
			t.Helper()
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if fmt.Sprint(seen) != fmt.Sprint(list) {
				t.Errorf("%s: onChange saw %v, want %v", what, seen, list)
			}
			seen = nil
		}

		ctx, cancel := context.WithCancel(t.Context())
		start(ctx, w, "a")
		want("Wait", true)
		cancel()
		want("the end of ctx", false)
		start(t.Context(), w, "a")
		want("Wait", true)
		w.Send("a", "x")
		want("Send", false)
		w.Send("a", "x")
		w.Event(event("a", "PreToolUse"))
		w.Close()
		want("nothing to end")

		w = New(w.onChange)
		start(t.Context(), w, "a")
		want("Wait", true)
		w.Event(event("a", "Interrupt"))
		want("Event", false)
		start(t.Context(), w, "a")
		want("Wait", true)
		time.Sleep(8 * time.Hour)
		want("8 hours", false)
		start(t.Context(), w, "a")
		start(t.Context(), w, "b")
		want("two waits", true, true)
		w.Close()
		want("Close", false)
	})
}
