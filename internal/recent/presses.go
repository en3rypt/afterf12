package recent

import "slices"

const maxPresses = 30

// The values of Press.Result that say a key did something. Every other value
// says why it did not.
const (
	ResultOK      = "ok"
	ResultRunning = "running" // it was started, or ran already
)

// The values of Press.Result that are not the code of an error.
const (
	ResultHold     = "hold"      // the key needs a hold
	ResultOff      = "off"       // it is switched off
	ResultDraft    = "draft"     // it is not finished
	ResultDenied   = "denied"    // the phone lacks the right
	ResultPlain    = "plain"     // it needs an encrypted connection
	ResultNotFound = "not_found" // the key, or what it runs, is gone
)

// Press is one tap or hold on a key that reached this computer. It holds
// nothing of what the key does: not its name, and no output.
type Press struct {
	At     int64  `json:"at"`
	Device string `json:"device"`
	Key    string `json:"key"` // its ID, or "" if the phone named no ID
	Held   bool   `json:"held"`
	Result string `json:"result"`
	// Message is the text the phone was given, if it is one of the program's own.
	Message string `json:"message,omitempty"`
	RunID   string `json:"runId,omitempty"`
}

// Pressed notes p, at the present time.
func (l *Log) Pressed(p Press) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.drop(now)
	p.At = now.UnixMilli()
	l.presses = append(l.presses, p)
	if len(l.presses) > maxPresses {
		l.presses = slices.Delete(l.presses, 0, len(l.presses)-maxPresses)
	}
}

// Presses returns what is remembered, newest first.
func (l *Log) Presses() []Press {
	list := []Press{}
	if l == nil {
		return list
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.drop(l.now())
	list = append(list, l.presses...)
	slices.Reverse(list)
	return list
}
