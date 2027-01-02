package agent

// What is remembered of requests that are over, so that a phone can ask what
// became of one, and of the rules that phones have given. In memory only, and
// nothing of what was asked: how a request ended, and the program's own title.

import (
	"slices"
	"strings"
	"time"

	"deck/internal/model"
	"deck/internal/recent"
)

const (
	endedFor          = 10 * time.Minute
	maxEnded          = 50
	maxAllowed        = 200 // rules in all
	maxAllowedSession = 20  // rules of one session
)

// Ended is one request that is over.
type Ended struct {
	ID        string
	SessionID string
	Title     string // one of the program's own, see ownTitle
	How       string // model.How*
	Choice    string // what the phone chose, model.Choice* or a Decision.Choice
	Device    string // the phone that did it, if one did
	At        time.Time
}

// State tells the phone device what became of the request id. It reports false
// if nothing is known of it.
func (b *Broker) State(device, id string) (model.RequestState, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.ContainsFunc(b.items, func(p *pending) bool { return p.approval.ID == id }) {
		return model.RequestState{State: model.HowWaits}, true
	}
	i := slices.IndexFunc(b.ended, func(e Ended) bool { return e.ID == id })
	if i < 0 || b.now().Sub(b.ended[i].At) >= endedFor {
		return model.RequestState{}, false
	}
	e := b.ended[i]
	switch {
	case e.How == model.HowPhone && e.Device == device:
		return model.RequestState{State: model.HowPhone, Choice: e.Choice}, true
	case e.How == model.HowPhone:
		return model.RequestState{State: model.HowOther}, true
	case e.How == model.HowRan:
		return model.RequestState{State: model.HowComputer}, true
	}
	return model.RequestState{State: e.How}, true
}

// Last is what is told the phone device of the last request, or nil.
func (b *Broker) Last(device string) *model.LastRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.last
	if e == nil {
		return nil
	}
	out := &model.LastRequest{At: model.Ms(e.At), Title: e.Title, By: model.ByComputer, Choice: model.LastHanded}
	if e.Device != "" || e.How == model.HowPhone {
		out.By = model.ByPhone
		if e.Device == device {
			out.By = model.ByHere
		}
	}
	switch e.How {
	case model.HowRan:
		out.Choice = model.LastApproved
	case model.HowComputer:
		out.Choice = model.LastAnswered
	case model.HowPhone:
		switch e.Choice {
		case "allow", "always":
			out.Choice = model.LastApproved
		case "answer":
			out.Choice = model.LastAnswered
		default: // deny, with a reason or with a stop
			out.Choice = model.LastDenied
		}
	}
	return out
}

// Allowed are the rules that phones have allowed in sessions that are still
// listed, newest last.
func (b *Broker) Allowed() model.List[model.AllowedRule] {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.allowed)
}

// StopFrom names the phone that is about to ask for the session to be stopped,
// until done is called: RequestStop is not told which one asks.
func (b *Broker) StopFrom(device, sessionID string) (done func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stoppers[sessionID] = device
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.stoppers[sessionID] == device {
			delete(b.stoppers, sessionID)
		}
	}
}

// record notes how p ended. b.mu is held, and p is just off the list, so that a
// phone that asks finds it in one place or the other.
func (b *Broker) record(p *pending) {
	e := Ended{
		ID:        p.approval.ID,
		SessionID: p.session,
		Title:     ownTitle(p.approval.Title),
		How:       p.how,
		Choice:    p.choice,
		Device:    p.by,
		At:        b.now(),
	}
	if e.Device == "" {
		e.Device = p.stopper
	}
	b.ended = slices.DeleteFunc(b.ended, func(old Ended) bool { return e.At.Sub(old.At) >= endedFor })
	b.ended = append(b.ended, e)
	b.ended = slices.Delete(b.ended, 0, max(0, len(b.ended)-maxEnded))
	// A session that ended and an agent that hung up answered nothing.
	if e.How != model.HowEnded && e.How != model.HowGone {
		b.last = &e
	}
}

// ownTitle is a title without what the request names: no tool of a service or of
// an agent, and nothing of what is set apart.
func ownTitle(title string) string {
	if strings.HasPrefix(title, "Use ") {
		return "Use a tool"
	}
	title, _, _ = strings.Cut(title, ", ")
	return title
}

// asked is the word of recent.Asked for how a request ended.
func asked(how string) string {
	switch how {
	case model.HowPhone:
		return recent.EndedPhone
	case model.HowTime:
		return recent.EndedTime
	case model.HowLeft:
		return recent.EndedLeft
	}
	return recent.EndedComputer
}

// allow notes a rule that a phone gave to a session. b.mu is held.
func (b *Broker) allow(sessionID, label string) {
	rule := model.AllowedRule{Session: sessionID, Label: label}
	b.allowed = slices.DeleteFunc(b.allowed, func(r model.AllowedRule) bool { return r == rule })
	b.allowed = append(b.allowed, rule)
	of := 0
	for i := len(b.allowed) - 1; i >= 0; i-- {
		if b.allowed[i].Session != sessionID {
			continue
		}
		if of++; of > maxAllowedSession {
			b.allowed = slices.Delete(b.allowed, i, i+1)
		}
	}
	b.allowed = slices.Delete(b.allowed, 0, max(0, len(b.allowed)-maxAllowed))
}

// Forget drops the rules of a session: of one that has ended, or that has left
// the list of sessions for any other cause.
func (b *Broker) Forget(sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.allowed = slices.DeleteFunc(b.allowed, func(r model.AllowedRule) bool { return r.Session == sessionID })
}
