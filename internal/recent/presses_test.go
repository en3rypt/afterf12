package recent

import (
	"strconv"
	"testing"
	"time"
)

// The last 30 presses are kept, for an hour, newest first.
func TestPressesLimits(t *testing.T) {
	c := &clock{at: time.UnixMilli(1_700_000_000_000)}
	l := New(c.now)
	if got := l.Presses(); got == nil || len(got) != 0 {
		t.Errorf("an empty log gives %#v", got)
	}
	for i := range 31 {
		l.Pressed(Press{Device: "d_a", Key: "k_" + strconv.Itoa(i), Result: ResultOK})
		c.pass(time.Second)
	}
	got := l.Presses()
	if len(got) != 30 || got[0].Key != "k_30" || got[29].Key != "k_1" {
		t.Fatalf("%d kept, %+v", len(got), got)
	}
	want := Press{At: 1_700_000_030_000, Device: "d_a", Key: "k_30", Result: ResultOK}
	if got[0] != want {
		t.Errorf("newest = %+v, want %+v", got[0], want)
	}
	// The same key twice is two presses.
	l.Pressed(Press{Device: "d_a", Key: "k_30", Result: ResultOK})
	if got = l.Presses(); got[1].Key != "k_30" {
		t.Errorf("a second press: %+v", got[:2])
	}
	c.pass(time.Hour + time.Second)
	if got = l.Presses(); len(got) != 0 {
		t.Errorf("after an hour: %d kept", len(got))
	}
	var none *Log
	none.Pressed(want)
	if got := none.Presses(); got == nil || len(got) != 0 {
		t.Errorf("no log gives %#v", got)
	}
}
