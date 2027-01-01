package recent

import (
	"testing"
	"time"
)

// What a phone shows is kept until it is gone, and when it was last connected
// until the program ends.
func TestShown(t *testing.T) {
	c := &clock{at: time.UnixMilli(1_700_000_000_000)}
	l := New(c.now)
	check := func(what, device string, shown Shown, left int64) {
		t.Helper()
		if s, at := l.Phone(device); s != shown || at != left {
			t.Errorf("%s: %+v left %d, want %+v left %d", what, s, at, shown, left)
		}
	}
	check("nothing said", "d_a", Shown{}, 0)
	l.Showing("d_a", Shown{Profile: "main"})
	l.Showing("d_a", Shown{Profile: "meeting", Pinned: true})
	l.Showing("d_b", Shown{Profile: "main"})
	check("the latest", "d_a", Shown{Profile: "meeting", Pinned: true}, 0)

	l.Gone("d_a")
	left := c.now().UnixMilli()
	check("gone", "d_a", Shown{}, left)
	check("the other", "d_b", Shown{Profile: "main"}, 0)
	c.pass(48 * time.Hour)
	l.Arrivals()
	check("two days later", "d_a", Shown{}, left)

	var none *Log
	none.Showing("d_a", Shown{Profile: "main"})
	none.Gone("d_a")
	none.Keep(func(string) bool { return false })
	none.Clear()
	if s, at := none.Phone("d_a"); s != (Shown{}) || at != 0 {
		t.Errorf("no log: %+v %d", s, at)
	}
}

// A removed phone has no line, a request stays without it, and Clear forgets
// everything.
func TestKeepAndClear(t *testing.T) {
	l := New(nil)
	for _, d := range []string{"d_a", "d_b"} {
		l.Arrived(Arrival{What: Paired, Device: d})
		l.Pressed(Press{Device: d})
		l.Request(Asked{Way: WayHeld, ID: d})
		l.Request(Asked{Way: WayHeld, ID: d, Ended: EndedPhone, Device: d})
		l.Showing(d, Shown{Profile: "main"})
		l.Gone(d)
		l.Showing(d, Shown{Profile: "main"})
	}
	l.Arrived(Arrival{What: Page})
	l.Keep(func(device string) bool {
		if device == "" {
			t.Error("asked about no phone")
		}
		return device == "d_b"
	})
	if got := l.Arrivals(); len(got) != 2 || got[0].What != Page || got[1].Device != "d_b" {
		t.Errorf("arrivals %+v", got)
	}
	if got := l.Presses(); len(got) != 1 || got[0].Device != "d_b" {
		t.Errorf("presses %+v", got)
	}
	if got := l.Requests(); len(got) != 2 || got[0].Device != "d_b" || got[1].Device != "" {
		t.Errorf("requests %+v", got)
	}
	if s, at := l.Phone("d_a"); s != (Shown{}) || at != 0 {
		t.Errorf("the removed phone: %+v %d", s, at)
	}
	if s, at := l.Phone("d_b"); s.Profile != "main" || at == 0 {
		t.Errorf("the other: %+v %d", s, at)
	}
	l.Clear()
	s, at := l.Phone("d_b")
	if len(l.Arrivals())+len(l.Presses())+len(l.Requests()) != 0 || s != (Shown{}) || at != 0 {
		t.Error("something is left")
	}
	l.Showing("d_b", Shown{Profile: "main"})
	l.Gone("d_b")
	if _, at := l.Phone("d_b"); at == 0 {
		t.Error("not usable after Clear")
	}
}
