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

// hookInput is a hook's payload. The texts of the conversation are read apart,
// so that one that is no string leaves its line empty and the hook is not
// refused.
type hookInput struct {
	model.HookInput
	Prompt      json.RawMessage `json:"prompt"`
	Error       json.RawMessage `json:"error"`
	LastMessage json.RawMessage `json:"last_assistant_message"`
}

// Parse reads the payload of the hook event. It reports false for an event it
// does not know and for a payload that isn't that event's.
func (Adapter) Parse(event string, body []byte, h http.Header) (agent.Call, bool) {
	var payload hookInput
	if !knownEvent(event) || json.Unmarshal(body, &payload) != nil || payload.HookEventName != event {
		return agent.Call{}, false
	}
	in := payload.HookInput
	in.Prompt, in.Error = text(payload.Prompt), text(payload.Error)
	c := agent.Call{Event: newEvent(in, h), Tool: in.ToolName}
	c.Event.Said = said(in, payload.LastMessage)
	switch event {
	case evPostToolUse, evPostToolUseFailure:
		c.Hash = inputHash(in.ToolName, in.ToolInput)
		finished(&c.Event, in, body)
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

// finished adds to ev what the end of a tool call says about the session's work
// (spec 48.4). Nothing of the command or its output is kept.
func finished(ev *agent.Event, in model.HookInput, body []byte) {
	succeeded := ev.Name == evPostToolUse
	if !succeeded {
		// The error of a tool is its output.
		ev.Detail = ""
	}
	switch in.ToolName {
	case "Edit", "Write", "NotebookEdit":
		ev.Edited = succeeded
		return
	case toolBash:
	default:
		return
	}

	var input toolInput
	if json.Unmarshal(in.ToolInput, &input) != nil {
		return
	}
	command, _ := input.str("command")
	ev.Pushed = agent.Pushes(in.ToolName, command)
	name, ok := agent.NamedTest(in.ToolName, command, input.isTrue("run_in_background"))
	if !ok {
		return
	}

	var result struct {
		Interrupt bool            `json:"is_interrupt"`
		Response  json.RawMessage `json:"tool_response"`
	}
	if json.Unmarshal(body, &result) != nil {
		return
	}
	if !succeeded {
		ev.Test = agent.FailedTest(name, result.Interrupt, in.Error)
		return
	}
	var response struct {
		Interrupted bool   `json:"interrupted"`
		Background  string `json:"backgroundTaskId"` // moved there while running
	}
	// A response that is no object is the error text of a failed call.
	if len(result.Response) > 0 && json.Unmarshal(result.Response, &response) != nil || response.Background != "" {
		return
	}
	ev.Test = agent.PassedTest(name, response.Interrupted)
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
