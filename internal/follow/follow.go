// Package follow holds the waits of the sessions that a stored prompt can be
// sent to. A wait is a hook that Claude Code runs in the background after a
// turn; the text it gets wakes the session.
package follow

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"deck/internal/agent"
)

const (
	maxWaiting = 64            // waits held at once
	maxWait    = 8 * time.Hour // the longest one wait is held
)

// wait is one held wait.
type wait struct {
	session string
	text    chan string // room for the one answer a wait gets
}

// Waiters are the sessions that wait for a prompt, one wait for each. All
// methods may be called at the same time.
type Waiters struct {
	onChange func() // called without mu held, so it may call Has

	mu     sync.Mutex
	waits  []*wait // oldest first
	closed bool
}

// New returns Waiters with nobody waiting. onChange is called after a wait has
// begun or ended; it may be nil.
func New(onChange func()) *Waiters {
	if onChange == nil {
		onChange = func() {}
	}
	return &Waiters{onChange: onChange}
}

// Wait holds until a text is sent to session, and returns it. It returns "" if
// the wait is released instead: by the end of ctx, a later wait of the session,
// Event, Close, 64 later waits, or after 8 hours.
func (w *Waiters) Wait(ctx context.Context, session string) string {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ""
	}
	w.answer(of(session), "")
	if len(w.waits) == maxWaiting {
		w.answer(func(*wait) bool { return true }, "")
	}
	mine := &wait{session: session, text: make(chan string, 1)}
	w.waits = append(w.waits, mine)
	w.mu.Unlock()
	w.onChange()

	timer := time.NewTimer(maxWait)
	defer timer.Stop()
	select {
	case text := <-mine.text:
		return text
	case <-ctx.Done():
	case <-timer.C:
	}
	w.take(func(x *wait) bool { return x == mine }, "")
	// Answered by now: by the line above, or by another that came first.
	return <-mine.text
}

// Send gives text to the wait of session and ends it. It reports false if the
// session isn't waiting, and for a text that is empty or blank: that would end
// the wait without a prompt, so the wait stays.
func (w *Waiters) Send(session, text string) bool {
	return strings.TrimSpace(text) != "" && w.take(of(session), text)
}

// Has reports whether session is waiting.
func (w *Waiters) Has(session string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.ContainsFunc(w.waits, of(session))
}

// Event releases the wait of a session that goes on or ends without it. Stop
// does not: it arrives beside the wait.
func (w *Waiters) Event(e agent.Event) {
	if e.AgentID != "" {
		return
	}
	switch e.Name {
	case "UserPromptSubmit", "PreToolUse", "Interrupt", "SessionEnd":
		w.take(of(e.SessionID), "")
	}
}

// Close releases all waits. Later waits return at once.
func (w *Waiters) Close() {
	w.mu.Lock()
	w.closed = true
	found := false
	for w.answer(func(*wait) bool { return true }, "") {
		found = true
	}
	w.mu.Unlock()
	if found {
		w.onChange()
	}
}

// of matches the wait of session.
func of(session string) func(*wait) bool {
	return func(x *wait) bool { return x.session == session }
}

// take is answer for a caller without the lock, and reports the change.
func (w *Waiters) take(match func(*wait) bool, text string) bool {
	w.mu.Lock()
	found := w.answer(match, text)
	w.mu.Unlock()
	if found {
		w.onChange()
	}
	return found
}

// answer gives text to the oldest wait that match selects and removes it, so
// that no wait is answered twice. It reports whether there was one. The caller
// holds mu.
func (w *Waiters) answer(match func(*wait) bool, text string) bool {
	i := slices.IndexFunc(w.waits, match)
	if i < 0 {
		return false
	}
	w.waits[i].text <- text
	w.waits = slices.Delete(w.waits, i, i+1)
	return true
}
