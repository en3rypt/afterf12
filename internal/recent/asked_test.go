package recent

import (
	"strconv"
	"testing"
	"time"
)

// The last 20 requests are kept, for an hour, and the end of one joins it.
func TestRequests(t *testing.T) {
	c := &clock{at: time.UnixMilli(1_700_000_000_000)}
	l := New(c.now)
	if got := l.Requests(); got == nil || len(got) != 0 {
		t.Errorf("an empty log gives %#v", got)
	}
	held := Asked{Source: "claude", Phones: 1, Way: WayHeld, ID: "a"}
	l.Request(held)
	c.pass(time.Second)
	l.Request(Asked{Source: "codex", Way: WayComputer})
	c.pass(time.Second)

	// The end keeps the time it was asked at.
	held.Ended, held.Device = EndedPhone, "d_a"
	l.Request(held)
	got := l.Requests()
	want := Asked{At: 1_700_000_000_000, Source: "claude", Phones: 1, Way: WayHeld,
		Ended: EndedPhone, Device: "d_a", ID: "a"}
	if len(got) != 2 || got[1] != want || got[0].Source != "codex" {
		t.Fatalf("%+v", got)
	}

	// The end of a request that is not remembered adds nothing.
	l.Request(Asked{Source: "claude", Way: WayHeld, Ended: EndedTime, ID: "b"})
	l.Request(Asked{Source: "claude", Way: WayHeld, Ended: EndedTime})
	if got = l.Requests(); len(got) != 2 || got[0].Ended != "" {
		t.Errorf("an end without its start: %+v", got)
	}

	for i := range 25 {
		l.Request(Asked{Source: strconv.Itoa(i), Way: WayOff})
	}
	if got = l.Requests(); len(got) != 20 || got[0].Source != "24" || got[19].Source != "5" {
		t.Errorf("%d kept: %+v", len(got), got)
	}
	c.pass(time.Hour + time.Second)
	if got = l.Requests(); len(got) != 0 {
		t.Errorf("after an hour: %d kept", len(got))
	}
	var none *Log
	none.Request(held)
	if got := none.Requests(); got == nil || len(got) != 0 {
		t.Errorf("no log gives %#v", got)
	}
}
