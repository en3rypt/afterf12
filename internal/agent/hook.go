package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"deck/internal/model"
	"deck/internal/recent"
)

// MaxBody is the size of the largest hook call that is read.
const MaxBody = 8 << 20

// MaxSessionID is the length of the longest session ID that is taken. Those of
// the agents have under 50 characters.
const MaxSessionID = 256

// The names of Event.Name that the Broker acts on. An adapter whose agent has
// other words translates them into these.
const (
	evPreToolUse         = "PreToolUse"
	evPostToolUse        = "PostToolUse"
	evPostToolUseFailure = "PostToolUseFailure"
	evUserPromptSubmit   = "UserPromptSubmit"
	evStop               = "Stop"
	evStopFailure        = "StopFailure"
	evInterrupt          = "Interrupt"
	evSessionEnd         = "SessionEnd"
)

// HandleHook answers one hook call of the agent source. The caller has already
// checked the token. Every body it writes is one of that agent's exact replies;
// anything else is empty.
func (b *Broker) HandleHook(w http.ResponseWriter, r *http.Request, source, event string) {
	// The whole body is read first, so that a closed connection is noticed.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}
	adapter := b.adapter(source)
	if adapter == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	c, ok := adapter.Parse(event, body, r.Header)
	// The address alone says which agent this is.
	c.Event.Source = source
	if !ok || !fits(source, c.Event.SessionID) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	b.o.Log.Info("hook", "event", event, "session", c.Event.SessionID, "tool", c.Tool, "entry", c.Event.Entry)

	if c.Request != nil {
		writeReply(w, b.permission(r.Context(), adapter, c))
		return
	}
	reply := b.apply(adapter, c)
	b.o.OnEvent(c.Event)
	writeReply(w, reply)
}

// fits reports whether a session ID is one that the agent source may name:
// none is longer than MaxSessionID, Claude's hold no "/", and those of any other
// agent start with "<source>/". So the IDs of two agents are never equal.
func fits(source, sessionID string) bool {
	if len(sessionID) > MaxSessionID {
		return false
	}
	if source == model.SourceClaude {
		return !strings.Contains(sessionID, "/")
	}
	return strings.HasPrefix(sessionID, source+"/")
}

// apply takes in an event other than a permission request and returns the reply.
func (b *Broker) apply(adapter Adapter, c Call) []byte {
	ev := c.Event
	sameSession := func(p *pending) bool { return p.source == ev.Source && p.session == ev.SessionID }

	switch ev.Name {
	case evPreToolUse:
		if b.Stopping(ev.SessionID) {
			return adapter.StopReply(false)
		}
	case evPostToolUse, evPostToolUseFailure:
		b.resolve(func(p *pending) bool {
			return sameSession(p) && p.tool == c.Tool && p.hash == c.Hash
		}, nil, false, model.HowRan)
		if b.Stopping(ev.SessionID) {
			return adapter.StopReply(true)
		}
	case evUserPromptSubmit, evStop, evStopFailure, evInterrupt:
		if ev.AgentID == "" {
			b.ClearStop(ev.SessionID)
		}
		// Each agent's event says something about its own prompts only.
		b.resolve(func(p *pending) bool { return sameSession(p) && p.agent == ev.AgentID }, nil, false, model.HowComputer)
	case evSessionEnd:
		if ev.AgentID == "" {
			b.ClearStop(ev.SessionID)
			// First, so that the list that goes out lacks its rules.
			b.Forget(ev.SessionID)
			b.resolve(sameSession, nil, false, model.HowEnded)
		}
	}
	return nil
}

// permission holds a permission request until it is answered and returns the
// reply.
func (b *Broker) permission(ctx context.Context, adapter Adapter, c Call) []byte {
	ev := c.Event
	b.o.OnEvent(ev)

	hold := b.o.Hold(ev.Source)
	phones := b.o.Phones()
	asked := recent.Asked{Source: ev.Source, Phones: phones, Way: recent.WayOff}
	if hold == HoldOff {
		b.o.OnAsked(asked)
		return nil
	}
	asked.Way = recent.WayComputer // unless it is held below
	can := adapter.Can()
	// An agent that shows no prompt of its own meanwhile is held phone first.
	handoff := !can.Race || hold != model.HoldRace && !c.Race
	if handoff && phones == 0 {
		b.released(ev)
		b.o.OnAsked(asked)
		return nil
	}
	wait := RaceHold
	if handoff {
		wait = HandoffHold
	}

	name, project := b.o.Describe(ev.SessionID, ev.Cwd)
	p, ok := newPending(c, can, name, project)
	if !ok {
		b.released(ev)
		b.o.OnAsked(asked)
		return nil
	}
	p.handoff = handoff
	p.approval.Both = !handoff
	now := time.Now()
	p.approval.CreatedAt = model.Ms(now)
	p.approval.ExpiresAt = model.Ms(now.Add(wait))
	if !b.add(p) {
		b.released(ev)
		b.o.OnAsked(asked)
		return nil
	}
	asked.Way, asked.ID = recent.WayHeld, p.approval.ID
	b.o.OnAsked(asked)
	if b.o.Notify != nil {
		go b.o.Notify.Notify(p.approval)
	}

	timer := time.NewTimer(wait)
	defer timer.Stop()
	// handed is true when the wait ran out, false when the connection closed.
	release := func(handed bool, how string) {
		b.resolve(func(q *pending) bool { return q == p }, nil, handed, how)
	}
	select {
	case <-p.done:
	case <-ctx.Done():
		release(false, model.HowGone)
	case <-timer.C:
		release(true, model.HowTime)
	}
	<-p.done
	asked.Ended, asked.Device = p.ended, p.by
	b.o.OnAsked(asked)
	return p.reply
}

// newPending has the request of c built and fills in what every agent's
// approval has. It reports false if the request cannot be shown, which leaves it
// to the computer.
func newPending(c Call, can Can, name, project string) (*pending, bool) {
	request, ok := c.Request(name, project)
	if !ok {
		return nil, false
	}
	p := &pending{
		source:  c.Event.Source,
		session: c.Event.SessionID,
		tool:    c.Tool,
		agent:   c.Event.AgentID,
		hash:    c.Hash,
		request: request,
		event:   c.Event,
		done:    make(chan struct{}),
	}
	a := &p.approval
	*a = request.Approval
	a.ID = model.NewToken(16)
	a.SessionID = c.Event.SessionID
	a.Source = c.Event.Source
	a.Stop = can.Stop
	var s Shower
	a.Session = s.At(model.PartSession).ShowLine(name)
	a.Project = s.ShowLine(project)
	// What is not shown whole can't be allowed, whichever part was cut.
	if s.Cut {
		a.Truncated, a.Always, a.Tier, a.Why = true, nil, model.TierHold, ""
		a.Cut = inOrder(a.Cut, s.Parts)
	}
	return p, true
}

// released reports that the permission request of ev goes back to the computer.
func (b *Broker) released(ev Event) {
	ev.Name, ev.Detail = EvReleased, ""
	b.o.OnEvent(ev)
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
