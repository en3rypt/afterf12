// Package claude answers Claude Code's hooks: it holds permission prompts until
// they are answered on a phone, at the computer or not at all.
package claude

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"deck/internal/model"
)

// Errors of Decide.
var (
	ErrGone    = errors.New("Already answered")
	ErrHold    = errors.New("Hold to approve")
	ErrInvalid = errors.New("This answer is not possible here")
)

const (
	maxPending = 20
	phoneGrace = 5 * time.Second
	stopTTL    = 10 * time.Minute
	maxMessage = 500 // characters of a deny message
)

// Notifier tells the user about a new approval.
type Notifier interface{ Notify(model.Approval) }

// EvReleased is the name of the Event sent when a permission request goes back
// to the computer. It is not a Claude hook.
const EvReleased = "Released"

// Event is one hook event.
type Event struct {
	SessionID, Cwd, Name, AgentID, Entry string // Name = hook event name or EvReleased
	Pid                                  int
	Detail                               string // notification type, error or reason
	Background                           bool
}

// Options connects a Broker to the rest of the program.
type Options struct {
	Hold     func() string
	Phones   func() int
	Describe func(sessionID, cwd string) (name, project string)
	Notify   Notifier               // may be nil
	OnChange func([]model.Approval) // full list, oldest first
	OnEvent  func(Event)
	Log      *slog.Logger
}

// pending is one held permission request.
type pending struct {
	approval model.Approval
	session  string // as received
	tool     string // as received
	agent    string // agent_id, empty for the main agent
	hash     [sha256.Size]byte
	handoff  bool
	input    json.RawMessage                // tool_input as received
	asked    []asked                        // questions only
	rules    map[int]model.PermissionUpdate // offered "always" rules by index
	done     chan struct{}                  // closed once, when answered
	reply    []byte                         // set before done is closed
	handed   bool                           // given back to the computer; set before done is closed
}

// Broker holds the permission prompts that wait for an answer.
type Broker struct {
	o Options

	emit sync.Mutex // keeps OnChange calls in order

	mu       sync.Mutex
	items    []*pending           // oldest first
	stops    map[string]time.Time // session ID to the end of its stop flag
	grace    *time.Timer
	graceGen int
}

// NewBroker returns a Broker with nothing pending.
func NewBroker(o Options) *Broker {
	if o.Hold == nil {
		o.Hold = func() string { return model.HoldHandoff }
	}
	if o.Phones == nil {
		o.Phones = func() int { return 0 }
	}
	if o.Describe == nil {
		o.Describe = func(string, string) (string, string) { return "", "" }
	}
	if o.OnChange == nil {
		o.OnChange = func([]model.Approval) {}
	}
	if o.OnEvent == nil {
		o.OnEvent = func(Event) {}
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Broker{o: o, stops: map[string]time.Time{}}
}

// Decide answers the approval with the given ID. It returns ErrGone, ErrInvalid
// or ErrHold, checked in that order.
func (b *Broker) Decide(id string, d model.Decision) error {
	b.mu.Lock()
	i := slices.IndexFunc(b.items, func(p *pending) bool { return p.approval.ID == id })
	if i < 0 {
		b.mu.Unlock()
		return ErrGone
	}
	p := b.items[i]
	reply, err := p.decide(d)
	if err != nil {
		b.mu.Unlock()
		return err
	}
	p.reply = reply
	p.handed = d.Choice == "release"
	close(p.done)
	b.items = slices.Delete(b.items, i, i+1)
	b.mu.Unlock()
	b.publish()
	return nil
}

// decide returns the hook reply for d.
func (p *pending) decide(d model.Decision) ([]byte, error) {
	kind := p.approval.Kind
	approvable := !p.approval.Truncated
	needsHold := p.approval.Tier == model.TierHold
	var reply []byte

	switch {
	case d.Choice == "allow" && approvable && kind == model.KindTool:
		reply = allowReply(nil, nil)
	case d.Choice == "allow" && approvable && kind == model.KindPlan:
		reply = allowReply(nil, p.input)
	case d.Choice == "always" && approvable && kind == model.KindTool && d.Suggestion != nil:
		rule, ok := p.rules[*d.Suggestion]
		if !ok {
			return nil, ErrInvalid
		}
		reply = allowReply([]model.PermissionUpdate{rule}, nil)
		needsHold = true
	case d.Choice == "answer" && approvable && kind == model.KindQuestion:
		answers, ok := matchAnswers(p.asked, d.Answers)
		if !ok {
			return nil, ErrInvalid
		}
		reply = answerReply(p.input, answers)
	case d.Choice == "deny":
		return denyReply(p.denyMessage(d.Message), d.Interrupt), nil
	case d.Choice == "release":
		return nil, nil
	default:
		return nil, ErrInvalid
	}

	if needsHold && !d.Held {
		return nil, ErrHold
	}
	return reply, nil
}

func (p *pending) denyMessage(msg string) string {
	if msg == "" {
		if p.approval.Kind == model.KindPlan {
			return "Keep planning"
		}
		return "Denied from phone"
	}
	if r := []rune(msg); len(r) > maxMessage {
		return string(r[:maxMessage])
	}
	return msg
}

// matchAnswers checks the answers of a phone, which saw the shown texts, and
// returns them with the texts Claude sent.
func matchAnswers(questions []asked, answers map[string]string) (map[string]string, bool) {
	out := map[string]string{}
	seen := map[string]bool{}
	for _, q := range questions {
		value, ok := answers[q.shown]
		if !ok {
			return nil, false
		}
		seen[q.shown] = true
		var picked []int
		if q.multi {
			picked, ok = splitChoices(q.shownLabels, value, 0)
		} else {
			i := slices.Index(q.shownLabels, value)
			picked, ok = []int{i}, i >= 0
		}
		if !ok {
			return nil, false
		}
		labels := make([]string, len(picked))
		for n, i := range picked {
			labels[n] = q.labels[i]
		}
		out[q.text] = strings.Join(labels, ", ")
	}
	if len(answers) != len(seen) {
		return nil, false
	}
	return out, true
}

// splitChoices reads value as labels from position from onwards, in order,
// joined by ", ".
func splitChoices(labels []string, value string, from int) ([]int, bool) {
	for i := from; i < len(labels); i++ {
		if value == labels[i] {
			return []int{i}, true
		}
		if rest, ok := strings.CutPrefix(value, labels[i]+", "); ok {
			if more, ok := splitChoices(labels, rest, i+1); ok {
				return append([]int{i}, more...), true
			}
		}
	}
	return nil, false
}

// RequestStop stops a session. If it has pending prompts they are denied with
// an interrupt and immediate is true; otherwise its next tool hook stops it.
func (b *Broker) RequestStop(sessionID string) (immediate bool) {
	denied := b.resolve(
		func(p *pending) bool { return p.session == sessionID },
		func(p *pending) []byte { return denyReply(p.denyMessage(""), true) }, false)
	if denied {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stops[sessionID] = time.Now().Add(stopTTL)
	return false
}

// ClearStop removes the stop flag of a session.
func (b *Broker) ClearStop(sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.stops, sessionID)
}

// Stopping reports whether a session is flagged to stop.
func (b *Broker) Stopping(sessionID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	end, ok := b.stops[sessionID]
	if ok && !time.Now().Before(end) {
		delete(b.stops, sessionID)
		return false
	}
	return ok
}

// PhonesChanged takes the number of connected phones. When none is left, the
// prompts held in handoff mode are released after a grace period.
func (b *Broker) PhonesChanged(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n > 0 {
		if b.grace != nil {
			b.grace.Stop()
			b.grace = nil
		}
		b.graceGen++
		return
	}
	if b.grace != nil {
		return
	}
	b.graceGen++
	gen := b.graceGen
	b.grace = time.AfterFunc(phoneGrace, func() { b.graceOver(gen) })
}

func (b *Broker) graceOver(gen int) {
	b.mu.Lock()
	if gen == b.graceGen {
		b.grace = nil
	}
	b.mu.Unlock()
	// The match runs under b.mu, so a phone that has returned is seen.
	b.resolve(func(p *pending) bool { return p.handoff && gen == b.graceGen }, nil, true)
}

// ReleaseAll gives every pending prompt back to the computer.
func (b *Broker) ReleaseAll() {
	b.resolve(func(*pending) bool { return true }, nil, true)
}

// resolve answers every pending prompt that match selects, with reply or with
// an empty body if reply is nil. handed says that the prompts go back to the
// computer. It reports whether there was any.
func (b *Broker) resolve(match func(*pending) bool, reply func(*pending) []byte, handed bool) bool {
	b.mu.Lock()
	before := len(b.items)
	b.items = slices.DeleteFunc(b.items, func(p *pending) bool {
		if !match(p) {
			return false
		}
		if reply != nil {
			p.reply = reply(p)
		}
		p.handed = handed
		close(p.done)
		return true
	})
	found := len(b.items) != before
	b.mu.Unlock()
	if found {
		b.publish()
	}
	return found
}

// add puts p on the list, unless the list is full.
func (b *Broker) add(p *pending) bool {
	b.mu.Lock()
	if len(b.items) >= maxPending {
		b.mu.Unlock()
		return false
	}
	b.items = append(b.items, p)
	b.mu.Unlock()
	b.publish()
	return true
}

// publish sends the current list to OnChange.
func (b *Broker) publish() {
	b.emit.Lock()
	defer b.emit.Unlock()
	b.mu.Lock()
	list := make([]model.Approval, len(b.items))
	for i, p := range b.items {
		list[i] = p.approval
	}
	b.mu.Unlock()
	b.o.OnChange(list)
}

// writeReply writes a hook reply. A nil reply is an empty body.
func writeReply(w http.ResponseWriter, reply []byte) {
	if len(reply) == 0 {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(reply)
}
