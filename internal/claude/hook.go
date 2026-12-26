package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"deck/internal/model"
)

const maxBody = 8 << 20

// The hook events.
const (
	evPermissionRequest  = "PermissionRequest"
	evPreToolUse         = "PreToolUse"
	evPostToolUse        = "PostToolUse"
	evPostToolUseFailure = "PostToolUseFailure"
	evUserPromptSubmit   = "UserPromptSubmit"
	evStop               = "Stop"
	evStopFailure        = "StopFailure"
	evInterrupt          = "Interrupt"
	evSessionStart       = "SessionStart"
	evNotification       = "Notification"
	evSessionEnd         = "SessionEnd"
)

var entryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

func knownEvent(event string) bool {
	switch event {
	case evPermissionRequest, evPreToolUse, evPostToolUse, evPostToolUseFailure,
		evUserPromptSubmit, evStop, evStopFailure, evInterrupt, evSessionStart,
		evNotification, evSessionEnd:
		return true
	}
	return false
}

// HandleHook answers one hook call. The caller has already checked the token.
// Every body it writes is one of the exact replies; anything else is empty.
func (b *Broker) HandleHook(w http.ResponseWriter, r *http.Request, event string) {
	// The whole body is read first, so that a closed connection is noticed.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}
	var in model.HookInput
	if !knownEvent(event) || json.Unmarshal(body, &in) != nil || in.HookEventName != event {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ev := newEvent(in, r.Header)
	b.o.Log.Info("hook", "event", event, "session", in.SessionID, "tool", in.ToolName, "entry", ev.Entry)

	if event == evPermissionRequest {
		writeReply(w, b.permission(r.Context(), in, ev))
		return
	}
	reply := b.apply(in)
	b.o.OnEvent(ev)
	writeReply(w, reply)
}

func newEvent(in model.HookInput, h http.Header) Event {
	ev := Event{
		SessionID:  in.SessionID,
		Cwd:        in.Cwd,
		Name:       in.HookEventName,
		AgentID:    in.AgentID,
		Background: len(in.BackgroundTasks) > 0,
	}
	if pid, err := strconv.Atoi(h.Get("X-Deck-Ppid")); err == nil && pid > 0 {
		ev.Pid = pid
	}
	if entry := h.Get("X-Deck-Entry"); entryPattern.MatchString(entry) {
		ev.Entry = entry
	}
	switch {
	case in.NotificationType != "":
		ev.Detail = in.NotificationType
	case in.Error != "":
		ev.Detail = in.Error
	default:
		ev.Detail = in.Reason
	}
	return ev
}

// apply takes in an event other than a permission request and returns the reply.
func (b *Broker) apply(in model.HookInput) []byte {
	sameSession := func(p *pending) bool { return p.session == in.SessionID }

	switch in.HookEventName {
	case evPreToolUse:
		if b.Stopping(in.SessionID) {
			return stopBeforeReply()
		}
	case evPostToolUse, evPostToolUseFailure:
		hash := inputHash(in.ToolName, in.ToolInput)
		b.resolve(func(p *pending) bool {
			return sameSession(p) && p.tool == in.ToolName && p.hash == hash
		}, nil, false)
		if b.Stopping(in.SessionID) {
			return stopAfterReply()
		}
	case evUserPromptSubmit, evStop, evStopFailure, evInterrupt:
		if in.AgentID == "" {
			b.ClearStop(in.SessionID)
		}
		// Each agent's event says something about its own prompts only.
		b.resolve(func(p *pending) bool { return sameSession(p) && p.agent == in.AgentID }, nil, false)
	case evSessionEnd:
		if in.AgentID == "" {
			b.ClearStop(in.SessionID)
			b.resolve(sameSession, nil, false)
		}
	}
	return nil
}

// permission holds a permission request until it is answered and returns the
// reply.
func (b *Broker) permission(ctx context.Context, in model.HookInput, ev Event) []byte {
	question := in.ToolName == toolQuestion
	if question && !AnswerQuestions {
		ev.Detail = "question"
		b.o.OnEvent(ev)
		b.released(ev)
		return nil
	}
	b.o.OnEvent(ev)

	handoff := b.o.Hold() != model.HoldRace && !RaceEntries[ev.Entry]
	if handoff && b.o.Phones() == 0 {
		b.released(ev)
		return nil
	}
	wait := RaceHold
	if handoff {
		wait = HandoffHold
	}

	name, project := b.o.Describe(in.SessionID, in.Cwd)
	p, ok := newPending(in, name, project)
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

// released reports that the permission request of ev goes back to the computer.
func (b *Broker) released(ev Event) {
	ev.Name, ev.Detail = EvReleased, ""
	b.o.OnEvent(ev)
}
