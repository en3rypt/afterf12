// Package claude reads Claude Code's hooks and writes the replies Claude
// understands. internal/agent holds its permission prompts.
package claude

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"

	"deck/internal/agent"
	"deck/internal/model"
)

// Source names Claude to the broker.
const Source = "claude"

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

// Adapter is Claude behind the broker.
type Adapter struct{}

var _ agent.Adapter = Adapter{}

// Source returns "claude".
func (Adapter) Source() string { return Source }

// Can says that Claude has an answer to everything the phone offers.
func (Adapter) Can() agent.Can { return agent.Can{Always: true, Stop: true, Race: true} }

// Parse reads the payload of the hook event. It reports false for an event it
// does not know and for a payload that isn't that event's.
func (Adapter) Parse(event string, body []byte, h http.Header) (agent.Call, bool) {
	var in model.HookInput
	if !knownEvent(event) || json.Unmarshal(body, &in) != nil || in.HookEventName != event {
		return agent.Call{}, false
	}
	c := agent.Call{Event: newEvent(in, h), Tool: in.ToolName}
	switch event {
	case evPostToolUse, evPostToolUseFailure:
		c.Hash = inputHash(in.ToolName, in.ToolInput)
	case evPermissionRequest:
		c.Hash = inputHash(in.ToolName, in.ToolInput)
		c.Race = RaceEntries[c.Event.Entry]
		c.Request = func(string, string) (agent.Request, bool) { return newRequest(in) }
		if in.ToolName == toolQuestion && !AnswerQuestions {
			c.Event.Detail = "question"
			c.Request = func(string, string) (agent.Request, bool) { return agent.Request{}, false }
		}
	}
	return c, true
}

// StopReply returns the reply that stops Claude, before or after a tool runs.
func (Adapter) StopReply(after bool) []byte {
	if after {
		return stopAfterReply()
	}
	return stopBeforeReply()
}

func newEvent(in model.HookInput, h http.Header) agent.Event {
	ev := agent.Event{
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
