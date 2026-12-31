package recent

import (
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

// clock is a clock that a test moves by hand.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) pass(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func devices(a []Arrival) []string {
	var ids []string
	for _, one := range a {
		ids = append(ids, one.Device)
	}
	return ids
}

// The last 50 are kept, for an hour, and the same thing again within 10 seconds
// counts once.
func TestArrivalsLimits(t *testing.T) {
	c := &clock{at: time.UnixMilli(1_700_000_000_000)}
	l := New(c.now)
	if got := l.Arrivals(); got == nil || len(got) != 0 {
		t.Errorf("an empty log gives %#v", got)
	}

	// 51: the oldest goes, and the newest comes first.
	for i := range 51 {
		l.Arrived(Arrival{What: Paired, Device: "d_" + strconv.Itoa(i), Made: int64(i)})
		c.pass(time.Second)
	}
	got := l.Arrivals()
	if len(got) != 50 || got[0].Device != "d_50" || got[49].Device != "d_1" {
		t.Fatalf("%d kept: %v", len(got), devices(got))
	}
	want := Arrival{At: 1_700_000_050_000, What: Paired, Device: "d_50", Made: 50}
	if got[0] != want {
		t.Errorf("newest = %+v, want %+v", got[0], want)
	}

	// What is older than an hour is not told, without anything new arriving.
	c.pass(time.Hour - 2*time.Second) // d_49 is an hour old to the millisecond
	if got := devices(l.Arrivals()); !slices.Equal(got, []string{"d_50", "d_49"}) {
		t.Errorf("after an hour: %v", got)
	}
	c.pass(2 * time.Second)
	if got := l.Arrivals(); len(got) != 0 {
		t.Errorf("after more than an hour: %v", devices(got))
	}

	// Ten in ten seconds count once, at the time of the last.
	l = New(c.now)
	l.Arrived(Arrival{What: Page})
	for range 10 {
		c.pass(time.Second)
		l.Arrived(Arrival{What: Expired})
	}
	got = l.Arrivals()
	if len(got) != 2 || got[0].What != Expired || got[0].At != c.now().UnixMilli() || got[1].What != Page {
		t.Errorf("ten in ten seconds: %+v", got)
	}
	// A phone that keeps trying stays one entry, and does not push out the rest.
	for range 200 {
		c.pass(5 * time.Second)
		l.Arrived(Arrival{What: Expired})
	}
	if got = l.Arrivals(); len(got) != 2 {
		t.Errorf("trying again and again: %d entries", len(got))
	}
	// Another device, or another thing, is counted on its own, and so is the same
	// thing after ten seconds.
	l.Arrived(Arrival{What: Clock, Device: "d_a"})
	l.Arrived(Arrival{What: Clock, Device: "d_b"})
	l.Arrived(Arrival{What: Removed})
	c.pass(10*time.Second + time.Millisecond)
	l.Arrived(Arrival{What: Removed})
	if got = l.Arrivals(); len(got) != 6 {
		t.Errorf("different things: %+v", got)
	}

	// Many at once.
	l = New(nil)
	var wg sync.WaitGroup
	for i := range 1000 {
		wg.Go(func() {
			l.Arrived(Arrival{What: Paired, Device: "d_" + strconv.Itoa(i)})
			l.Arrivals()
		})
	}
	wg.Wait()
	if n := len(l.Arrivals()); n != 50 {
		t.Errorf("%d kept of 1000", n)
	}

	// A server without a log keeps nothing.
	var none *Log
	none.Arrived(Arrival{What: Page})
	if got := none.Arrivals(); got == nil || len(got) != 0 {
		t.Errorf("no log gives %#v", got)
	}
}
