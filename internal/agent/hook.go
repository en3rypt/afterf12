package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"deck/internal/model"
)

// MaxBody is the size of the largest hook call that is read.
const MaxBody = 8 << 20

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
	i := slices.IndexFunc(b.o.Adapters, func(a Adapter) bool { return a.Source() == source })
	if i < 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	adapter := b.o.Adapters[i]
	c, ok := adapter.Parse(event, body, r.Header)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	b.o.Log.Info("hook", "event", event, "session", c.Event.SessionID, "tool", c.Tool, "entry", c.Event.Entry)

	if c.Request != nil {
		writeReply(w, b.permission(r.Context(), source, c))
		return
	}
	reply := b.apply(adapter, c)
	b.o.OnEvent(c.Event)
	writeReply(w, reply)
}

// apply takes in an event other than a permission request and returns the reply.
func (b *Broker) apply(adapter Adapter, c Call) []byte {
	ev := c.Event
	sameSession := func(p *pending) bool { return p.session == ev.SessionID }

	switch ev.Name {
	case evPreToolUse:
		if b.Stopping(ev.SessionID) {
			return adapter.StopReply(false)
		}
	case evPostToolUse, evPostToolUseFailure:
		b.resolve(func(p *pending) bool {
			return sameSession(p) && p.tool == c.Tool && p.hash == c.Hash
		}, nil, false)
		if b.Stopping(ev.SessionID) {
			return adapter.StopReply(true)
		}
	case evUserPromptSubmit, evStop, evStopFailure, evInterrupt:
		if ev.AgentID == "" {
			b.ClearStop(ev.SessionID)
		}
		// Each agent's event says something about its own prompts only.
		b.resolve(func(p *pending) bool { return sameSession(p) && p.agent == ev.AgentID }, nil, false)
	case evSessionEnd:
		if ev.AgentID == "" {
			b.ClearStop(ev.SessionID)
			b.resolve(sameSession, nil, false)
		}
	}
	return nil
}

// permission holds a permission request until it is answered and returns the
// reply.
func (b *Broker) permission(ctx context.Context, source string, c Call) []byte {
	ev := c.Event
	b.o.OnEvent(ev)

	handoff := b.o.Hold(source) != model.HoldRace && !c.Race
	if handoff && b.o.Phones() == 0 {
		b.released(ev)
		return nil
	}
	wait := RaceHold
	if handoff {
		wait = HandoffHold
	}

	name, project := b.o.Describe(ev.SessionID, ev.Cwd)
	p, ok := newPending(c, name, project)
	if !ok {
		b.released(ev)
		return nil
	}
	p.handoff = handoff
	now := time.Now()
	p.approval.CreatedAt = model.Ms(now)
	p.approval.ExpiresAt = model.Ms(now.Add(wait))
	if !b.add(p) {
		b.released(ev)
		return nil
	}
	if b.o.Notify != nil {
		go b.o.Notify.Notify(p.approval)
	}

	timer := time.NewTimer(wait)
	defer timer.Stop()
	// handed is true when the wait ran out, false when the connection closed.
	release := func(handed bool) { b.resolve(func(q *pending) bool { return q == p }, nil, handed) }
	select {
	case <-p.done:
	case <-ctx.Done():
		release(false)
	case <-timer.C:
		release(true)
	}
	<-p.done
	if p.handed {
		b.released(ev)
	}
	return p.reply
}

// newPending has the request of c built and fills in what every agent's
// approval has. It reports false if the request cannot be shown, which leaves it
// to the computer.
func newPending(c Call, name, project string) (*pending, bool) {
	request, ok := c.Request(name, project)
	if !ok {
		return nil, false
	}
	p := &pending{
		session: c.Event.SessionID,
		tool:    c.Tool,
		agent:   c.Event.AgentID,
		hash:    c.Hash,
		request: request,
		done:    make(chan struct{}),
	}
	a := &p.approval
	*a = request.Approval
	a.ID = model.NewToken(16)
	a.SessionID = c.Event.SessionID
	var s Shower
	a.Session = s.Show(name)
	a.Project = s.Show(project)
	// What is not shown whole can't be allowed, whichever part was cut.
	if s.Cut {
		a.Truncated, a.Always, a.Tier = true, nil, model.TierHold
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
