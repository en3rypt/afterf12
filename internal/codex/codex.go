// Package codex reads Codex's hooks, writes the replies Codex understands and
// adds the hooks to Codex's hooks.json. internal/agent holds its permission
// requests.
package codex

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strconv"

	"deck/internal/agent"
	"deck/internal/model"
)

// Source names Codex to the broker. The ID of a Codex session is Source, "/" and
// Codex's own session ID, so that it never meets a session of another agent.
const Source = model.SourceCodex

// The hooks that are installed.
const (
	evPermissionRequest = "PermissionRequest"
	evSessionStart      = "SessionStart"
	evUserPromptSubmit  = "UserPromptSubmit"
	evStop              = "Stop"
	evPostToolUse       = "PostToolUse"
	evInterrupt         = "Interrupt"
	evSessionEnd        = "SessionEnd"
)

// Adapter is Codex behind the broker.
type Adapter struct{}

var _ agent.Adapter = Adapter{}

// Source returns "codex".
func (Adapter) Source() string { return Source }

// Can says that Codex has no "always", can't be stopped and shows no prompt of
// its own while a hook runs.
func (Adapter) Can() agent.Can { return agent.Can{} }

// StopReply returns nil: Codex can't be stopped by a hook.
func (Adapter) StopReply(bool) []byte { return nil }

// hookInput is what is read of the payload Codex sends to a hook.
type hookInput struct {
	SessionID     string          `json:"session_id"`
	Cwd           string          `json:"cwd"`
	HookEventName string          `json:"hook_event_name"`
	ToolName      string          `json:"tool_name"`
	ToolInput     json.RawMessage `json:"tool_input"`
	AgentID       string          `json:"agent_id"`
	AgentType     string          `json:"agent_type"`
	Reason        string          `json:"reason"`
	// Read apart, so that one that is no string is left empty and the hook is
	// not refused.
	Transcript  json.RawMessage `json:"transcript_path"`
	Prompt      json.RawMessage `json:"prompt"`
	LastMessage json.RawMessage `json:"last_assistant_message"`
}

// Parse reads the payload of the hook event. It reports false for an event that
// is not installed, for a payload that isn't that event's and for one without a
// session.
func (Adapter) Parse(event string, body []byte, h http.Header) (agent.Call, bool) {
	var in hookInput
	if !installed(event) || json.Unmarshal(body, &in) != nil || in.HookEventName != event || in.SessionID == "" {
		return agent.Call{}, false
	}
	c := agent.Call{
		Event: agent.Event{
			SessionID:  Source + "/" + in.SessionID,
			Cwd:        in.Cwd,
			Name:       in.HookEventName,
			AgentID:    in.AgentID,
			Detail:     in.Reason,
			Said:       said(in),
			Transcript: text(in.Transcript),
		},
		Tool: in.ToolName,
	}
	if pid, err := strconv.Atoi(h.Get("X-Deck-Ppid")); err == nil && pid > 0 {
		c.Event.Pid = pid
	}
	switch event {
	case evPostToolUse:
		c.Hash = inputHash(in.ToolName, in.ToolInput)
		finished(&c.Event, in)
	case evPermissionRequest:
		c.Hash = inputHash(in.ToolName, in.ToolInput)
		c.Request = func(string, string) (agent.Request, bool) { return newRequest(in) }
	}
	return c, true
}

// finished adds to ev what a finished tool call says about the session's work.
// Codex's hook has no exit code, so no test result is read (spec 48.1).
func finished(ev *agent.Event, in hookInput) {
	switch in.ToolName {
	case toolPatch:
		ev.Edited = true
	case toolBash:
		var input toolInput
		if json.Unmarshal(in.ToolInput, &input) != nil {
			return
		}
		command, _ := input.str("command")
		ev.Pushed = agent.Pushes(in.ToolName, command)
	}
}

func compactJSON(raw json.RawMessage) []byte {
	var buf bytes.Buffer
	if json.Compact(&buf, raw) != nil {
		return nil
	}
	return buf.Bytes()
}

// inputHash identifies a tool call.
func inputHash(tool string, input json.RawMessage) [sha256.Size]byte {
	return sha256.Sum256(append([]byte(tool+"\n"), compactJSON(input)...))
}
