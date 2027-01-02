package agent

import (
	"crypto/sha256"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"deck/internal/model"
	"deck/internal/recent"
)

// Errors of Decide.
var (
	ErrGone    = errors.New("Already answered")
	ErrHold    = errors.New("Hold to approve")
	ErrInvalid = errors.New("This answer is not possible here")
)

// How long a permission prompt is held in each mode. These are changed only
// after the user's hand checks (spec 11.1).
const RaceHold, HandoffHold = 580 * time.Second, 45 * time.Second

const (
	MaxPending = 20              // requests held at once
	PhoneGrace = 5 * time.Second // after the last phone left, before its requests are released

	stopTTL    = 10 * time.Minute
	maxMessage = 500 // characters of a deny message
)

// Notifier tells the user about a new approval.
type Notifier interface{ Notify(model.Approval) }

// Options connects a Broker to the rest of the program. OnChange, OnEvent and
// OnAsked must not call the Broker's Decide, RequestStop or ReleaseAll, nor hand it a
// hook.
type Options struct {
	Adapters []Adapter
	Hold     func(source string) string // a hold of the configuration, or HoldOff
	Phones   func() int
	Describe func(sessionID, cwd string) (name, project string)
	Notify   Notifier               // may be nil
	OnChange func([]model.Approval) // full list, oldest first
	OnEvent  func(Event)
	// OnAsked is told of each permission request, when it arrives and, if it was
	// held, once more when it is over. It may be nil.
	OnAsked func(recent.Asked)
	Now     func() time.Time // nil is time.Now
	Log     *slog.Logger
}

// pending is one held permission request.
type pending struct {
	approval model.Approval
	source   string // the agent that asked
	session  string // as received
	tool     string // as received
	agent    string // agent_id, empty for the main agent
	hash     [sha256.Size]byte
	handoff  bool
	request  Request       // the replies of its agent
	event    Event         // the request, for its release
	done     chan struct{} // closed once, when answered
	reply    []byte        // set before done is closed
	handed   bool          // given back to the computer; set before done is closed
	ended    string        // how it was over, for OnAsked; set before done is closed
	by       string        // the device that answered it, if known; set likewise
	how      string        // how it was over, model.How*; set likewise
	choice   string        // what a phone chose; set likewise
	stopper  string        // the device that stopped its session, if known
}

// Broker holds the permission prompts that wait for an answer.
type Broker struct {
	o Options

	// emit keeps the calls of OnChange in order. Whoever takes a request off the
	// list holds it until the shorter list is out, so that no list lacks a request
	// whose release is not reported yet. It is taken before mu, never after it.
	emit sync.Mutex

	mu       sync.Mutex
	items    []*pending           // oldest first
	stops    map[string]time.Time // session ID to the end of its stop flag
	grace    *time.Timer
	graceGen int

	// What is kept of requests that are over, all under mu: see ended.go.
	now      func() time.Time
	ended    []Ended // oldest first
	last     *Ended
	allowed  []model.AllowedRule // newest last
	stoppers map[string]string   // session ID to the phone that asks to stop it
}

// NewBroker returns a Broker with nothing pending.
func NewBroker(o Options) *Broker {
	if o.Hold == nil {
		o.Hold = func(string) string { return model.HoldHandoff }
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
	if o.OnAsked == nil {
		o.OnAsked = func(recent.Asked) {}
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Broker{o: o, now: o.Now, stops: map[string]time.Time{}, stoppers: map[string]string{}}
}

// Decide answers the approval with the given ID. It returns ErrGone, ErrInvalid
// or ErrHold, checked in that order.
func (b *Broker) Decide(id string, d model.Decision) error {
	return b.DecideBy("", id, d)
}

// DecideBy is Decide of the phone device, which OnAsked is told of.
func (b *Broker) DecideBy(device, id string, d model.Decision) error {
	b.emit.Lock()
	defer b.emit.Unlock()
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
	p.how, p.by, p.choice = model.HowPhone, device, d.Choice
	switch {
	case p.handed:
		p.how = model.HowHanded
	case d.Choice == "deny" && d.Interrupt:
		p.choice = model.ChoiceStop
	case d.Choice == "deny" && d.ReasonID != "":
		p.choice = model.ChoiceReason
	}
	p.ended = asked(p.how)
	if d.Choice == "always" {
		offered := slices.IndexFunc(p.approval.Always, func(c model.AlwaysChoice) bool { return c.Index == *d.Suggestion })
		if offered >= 0 {
			b.allow(p.session, p.approval.Always[offered].Label)
		}
	}
	b.items = slices.Delete(b.items, i, i+1)
	b.record(p)
	b.mu.Unlock()
	b.finish([]*pending{p})
	return nil
}

// decide returns the hook reply for d.
func (p *pending) decide(d model.Decision) ([]byte, error) {
	kind := p.approval.Kind
	approvable := !p.approval.Truncated
	needsHold := p.approval.Tier == model.TierHold
	var reply []byte

	switch {
	// A reason goes with a denial alone, and not with one that stops (spec
	// 65.3). The Mac looks up its text and puts it in d.Message.
	case d.ReasonID != "" && (d.Choice != "deny" || d.Interrupt):
		return nil, ErrInvalid
	case d.Choice == "allow" && approvable && (kind == model.KindTool || kind == model.KindPlan):
		reply = p.request.Allow()
	case d.Choice == "always" && approvable && kind == model.KindTool && d.Suggestion != nil && p.request.Always != nil:
		var ok bool
		if reply, ok = p.request.Always(*d.Suggestion); !ok {
			return nil, ErrInvalid
		}
		needsHold = true
	case d.Choice == "answer" && approvable && kind == model.KindQuestion && p.request.Answer != nil:
		var ok bool
		if reply, ok = p.request.Answer(d.Answers); !ok {
			return nil, ErrInvalid
		}
	case d.Choice == "deny" && (!d.Interrupt || p.approval.Stop):
		return p.deny(d.Message, d.Interrupt), nil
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

// deny returns the reply that refuses the request, with msg cut to size.
func (p *pending) deny(msg string, stop bool) []byte {
	if r := []rune(msg); len(r) > maxMessage {
		msg = string(r[:maxMessage])
	}
	return p.request.Deny(msg, stop)
}

// Can says what the agent source is able to do; nothing if it is unknown.
func (b *Broker) Can(source string) Can {
	if a := b.adapter(source); a != nil {
		return a.Can()
	}
	return Can{}
}

// adapter returns the adapter of source, or nil.
func (b *Broker) adapter(source string) Adapter {
	i := slices.IndexFunc(b.o.Adapters, func(a Adapter) bool { return a.Source() == source })
	if i < 0 {
		return nil
	}
	return b.o.Adapters[i]
}

// RequestStop stops a session. If it has pending prompts they are denied with
// an interrupt and immediate is true; otherwise its next tool hook stops it.
func (b *Broker) RequestStop(sessionID string) (immediate bool) {
	denied := b.resolve(
		func(p *pending) bool { return p.session == sessionID },
		func(p *pending) []byte {
			// Called under b.mu.
			p.choice, p.stopper = model.ChoiceStop, b.stoppers[sessionID]
			return p.deny("", true)
		}, false, model.HowPhone)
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
	b.grace = time.AfterFunc(PhoneGrace, func() { b.graceOver(gen) })
}

func (b *Broker) graceOver(gen int) {
	b.mu.Lock()
	if gen == b.graceGen {
		b.grace = nil
	}
	b.mu.Unlock()
	// The match runs under b.mu, so a phone that has returned is seen.
	b.resolve(func(p *pending) bool { return p.handoff && gen == b.graceGen }, nil, true, model.HowLeft)
}

// ReleaseAll gives every pending prompt back to the computer.
func (b *Broker) ReleaseAll() {
	b.resolve(func(*pending) bool { return true }, nil, true, model.HowHanded)
}

// resolve answers every pending prompt that match selects, with reply or with
// an empty body if reply is nil. handed says that the prompts go back to the
// computer, and how, a model.How*, how they are over. It reports whether there
// was any.
func (b *Broker) resolve(match func(*pending) bool, reply func(*pending) []byte, handed bool, how string) bool {
	b.emit.Lock()
	defer b.emit.Unlock()
	b.mu.Lock()
	var out []*pending
	b.items = slices.DeleteFunc(b.items, func(p *pending) bool {
		if !match(p) {
			return false
		}
		if reply != nil {
			p.reply = reply(p)
		}
		p.handed, p.how, p.ended = handed, how, asked(how)
		b.record(p)
		out = append(out, p)
		return true
	})
	b.mu.Unlock()
	if len(out) == 0 {
		return false
	}
	b.finish(out)
	return true
}

// finish ends requests that are off the list. One that goes back to the computer
// is reported first, so that its session waits without a gap. b.emit is held.
func (b *Broker) finish(list []*pending) {
	for _, p := range list {
		if p.handed {
			b.released(p.event)
		}
		close(p.done)
	}
	b.send()
}

// add puts p on the list, unless the list is full.
func (b *Broker) add(p *pending) bool {
	b.mu.Lock()
	if len(b.items) >= MaxPending {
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
	b.send()
}

// send does it for a caller that holds b.emit.
func (b *Broker) send() {
	b.mu.Lock()
	list := make([]model.Approval, len(b.items))
	for i, p := range b.items {
		list[i] = p.approval
	}
	b.mu.Unlock()
	b.o.OnChange(list)
}
