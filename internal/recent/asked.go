package recent

import "slices"

const maxAsked = 20

// The values of Asked.Way.
const (
	WayHeld     = "held"     // it waits for a phone, or waited
	WayComputer = "computer" // it went to the computer at once
	WayOff      = "off"      // asking the phone is switched off
)

// The values of Asked.Ended, of a request that was held.
const (
	EndedPhone    = "phone"    // answered on a phone
	EndedComputer = "computer" // answered at the computer, or given back to it
	EndedTime     = "time"     // its time ran out, so it went to the computer
	EndedLeft     = "left"     // no phone was left, so it went to the computer
)

// Asked is one permission request of an agent. It holds nothing of what was
// asked: no command, file, question, answer or project.
type Asked struct {
	At     int64  `json:"at"`
	Source string `json:"source"` // claude, codex
	Phones int    `json:"phones"` // connected phones that may answer, at that moment
	Way    string `json:"way"`
	Ended  string `json:"ended,omitempty"` // "" while it waits, or if it did not
	Device string `json:"device,omitempty"`
	// ID is of a request that is held, so that its end finds it again.
	ID string `json:"-"`
}

// Request notes a. Without Ended it is a new request, at the present time.
// With Ended it is the end of the request with the same ID, which keeps the time
// it was asked at; one that is not remembered any more stays forgotten.
func (l *Log) Request(a Asked) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.drop(now)
	if a.Ended != "" {
		i := slices.IndexFunc(l.asked, func(old Asked) bool { return old.ID == a.ID })
		if i >= 0 && a.ID != "" {
			l.asked[i].Ended, l.asked[i].Device = a.Ended, a.Device
		}
		return
	}
	a.At = now.UnixMilli()
	l.asked = append(l.asked, a)
	if len(l.asked) > maxAsked {
		l.asked = slices.Delete(l.asked, 0, len(l.asked)-maxAsked)
	}
}

// Requests returns what is remembered, newest first.
func (l *Log) Requests() []Asked {
	list := []Asked{}
	if l == nil {
		return list
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.drop(l.now())
	list = append(list, l.asked...)
	slices.Reverse(list)
	return list
}
