// Package recent remembers for a short time what phones did, so that the editor can
// say why something doesn't work. It is kept in memory only.
package recent

import (
	"maps"
	"slices"
	"sync"
	"time"
)

// The values of Arrival.What.
const (
	Page    = "page"    // the phone's page was asked for
	Paired  = "paired"  // a phone was paired
	Expired = "expired" // a code that had run out, or had been ended
	Used    = "used"    // a code that had paired a phone already
	Unknown = "unknown" // a code that isn't known here, or a wrong signature for one
	Removed = "removed" // a phone that isn't paired any more
	Clock   = "clock"   // a clock that is off
	Blocked = "blocked" // too many failures from where it came
	// Abandoned is a pairing whose phone never opened its stream, and that was
	// removed for that.
	Abandoned = "abandoned"
)

const (
	maxKept  = 50
	maxAge   = time.Hour
	together = 10 * time.Second // the same thing again within this counts once
)

// Arrival is one thing a phone did. It never holds the network address, the
// browser's name, a code or any other text of the request.
type Arrival struct {
	At     int64  `json:"at"`
	What   string `json:"what"`             // page, paired, expired, used, unknown, removed, clock, blocked, abandoned
	Device string `json:"device,omitempty"` // ID, if it is known
	Made   int64  `json:"made,omitempty"`   // when the code it brought was made
}

// Log holds what phones did lately: their arrivals, presses and what they show,
// and the agents' requests. All of it is gone when the program ends. It is safe
// for concurrent use. A nil Log keeps nothing.
type Log struct {
	now func() time.Time

	mu      sync.Mutex
	kept    []Arrival        // oldest first
	presses []Press          // oldest first
	asked   []Asked          // oldest first
	shown   map[string]Shown // by device, while it is connected
	left    map[string]int64 // by device, when its last stream closed
}

// New returns an empty Log. A nil clock means time.Now.
func New(now func() time.Time) *Log {
	if now == nil {
		now = time.Now
	}
	return &Log{now: now}
}

// Arrived notes a, at the present time. The same What of the same device within
// 10 seconds counts once, at the time of the latest, so that a phone that tries
// again and again doesn't push out the rest.
func (l *Log) Arrived(a Arrival) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.drop(now)
	a.At = now.UnixMilli()
	l.kept = slices.DeleteFunc(l.kept, func(old Arrival) bool {
		return old.What == a.What && old.Device == a.Device && a.At-old.At <= together.Milliseconds()
	})
	l.kept = append(l.kept, a)
	if len(l.kept) > maxKept {
		l.kept = slices.Delete(l.kept, 0, len(l.kept)-maxKept)
	}
}

// Arrivals returns what is remembered, newest first.
func (l *Log) Arrivals() []Arrival {
	list := []Arrival{}
	if l == nil {
		return list
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.drop(l.now())
	list = append(list, l.kept...)
	slices.Reverse(list)
	return list
}

// drop forgets what is more than an hour old. l.mu is held.
func (l *Log) drop(now time.Time) {
	old := func(at int64) bool { return now.UnixMilli()-at > maxAge.Milliseconds() }
	l.kept = slices.DeleteFunc(l.kept, func(a Arrival) bool { return old(a.At) })
	l.presses = slices.DeleteFunc(l.presses, func(p Press) bool { return old(p.At) })
	l.asked = slices.DeleteFunc(l.asked, func(a Asked) bool { return old(a.At) })
}

// Keep forgets the lines of every phone that paired no longer knows, such as one
// that was removed. A request stays, without the phone that answered it. paired
// is asked under the lock, so it must not call the Log.
func (l *Log) Keep(paired func(device string) bool) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	gone := func(device string) bool { return device != "" && !paired(device) }
	l.kept = slices.DeleteFunc(l.kept, func(a Arrival) bool { return gone(a.Device) })
	l.presses = slices.DeleteFunc(l.presses, func(p Press) bool { return gone(p.Device) })
	for i := range l.asked {
		if gone(l.asked[i].Device) {
			l.asked[i].Device = ""
		}
	}
	maps.DeleteFunc(l.shown, func(device string, _ Shown) bool { return gone(device) })
	maps.DeleteFunc(l.left, func(device string, _ int64) bool { return gone(device) })
}

// Clear forgets everything.
func (l *Log) Clear() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kept, l.presses, l.asked, l.shown, l.left = nil, nil, nil, nil, nil
}
