package script

import (
	"testing"
	"time"
)

func off(k Key) Key {
	k.Off = true
	return k
}

// Rule 91: a script that is switched off never runs, neither on a tap nor at its
// interval. Turned on, one with an interval runs at once.
func TestRule91(t *testing.T) {
	bubble(t, "neither by tap nor by interval", func(t *testing.T, h *harness) {
		h.connect()
		h.set(off(key("a", every)), off(key("b", 0)))
		h.press("a", false, true)
		h.press("b", false, true)
		h.wait(5 * time.Hour)
		h.leave()
		h.connect()
		h.wait(time.Hour)
		if calls := h.calls(); len(calls) != 0 {
			t.Fatalf("ran: %q", h.ran(0))
		}
		for _, id := range []string{"a", "b"} {
			if v := h.view(id); v.Running || v.At != 0 || v.Error != "" || len(v.Lines) != 0 {
				t.Errorf("%s shows %+v", id, v)
			}
		}

		// Turned on, the one with an interval runs at once, the other on a tap.
		before := h.changes.Load()
		h.set(key("a", every), key("b", 0))
		if got := h.ran(0); got != "a" {
			t.Fatalf("turned on, ran %q", got)
		}
		if h.changes.Load() == before {
			t.Error("no change told")
		}
		h.wait(2 * time.Second)
		h.shows("a", "a", "")
		h.press("b", true, true)
		if got := h.ran(1); got != "b" {
			t.Errorf("a tap ran %q", got)
		}
		h.wait(2 * every)
		if n := len(h.times("a")); n < 2 {
			t.Errorf("a ran %d times", n)
		}
	})

	bubble(t, "switched off again", func(t *testing.T, h *harness) {
		h.f.set(func() { h.f.takes["a"] = time.Hour })
		h.connect()
		h.set(key("a", time.Hour))
		h.wait(time.Second)
		// A run that is under way ends.
		h.set(off(key("a", time.Hour)))
		if ended, all, _, _ := h.f.counts(); len(ended) != 1 || all != 0 {
			t.Fatalf("ended %v, %d still run", ended, all)
		}
		h.shows("a", "", "")
		n := len(h.calls())
		h.press("a", false, true)
		h.wait(5 * time.Hour)
		if len(h.calls()) != n {
			t.Errorf("ran again: %q", h.ran(n))
		}
		// Turned on, it starts anew, though it ran less than its interval ago.
		h.f.set(func() { h.f.takes["a"] = time.Second })
		h.set(key("a", time.Hour))
		if got := h.ran(n); got != "a" {
			t.Errorf("turned on, ran %q", got)
		}
	})

	bubble(t, "switched off while in line", func(t *testing.T, h *harness) {
		h.connect()
		keys := []Key{key("a", 0), key("b", 0), key("c", 0), key("d", 0)}
		h.set(keys...)
		for _, k := range keys {
			h.press(k.ID, true, true)
		}
		if got := h.ran(0); got != "a,b,c" {
			t.Fatalf("ran %q", got)
		}
		keys[3].Off = true
		h.set(keys...)
		h.wait(time.Hour)
		if got := h.ran(0); got != "a,b,c" {
			t.Errorf("ran %q", got)
		}
		if h.view("d").Running {
			t.Error("it still says that it runs")
		}
	})

	bubble(t, "turned on without a phone", func(t *testing.T, h *harness) {
		h.set(off(key("a", every)))
		h.set(key("a", every))
		h.wait(time.Hour)
		if calls := h.calls(); len(calls) != 0 {
			t.Fatalf("ran without a phone: %q", h.ran(0))
		}
		h.connect()
		if got := h.ran(0); got != "a" {
			t.Errorf("a phone connected, ran %q", got)
		}
	})
}
