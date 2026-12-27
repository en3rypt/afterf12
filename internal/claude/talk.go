package claude

import (
	"encoding/json"
	"strings"

	"deck/internal/agent"
	"deck/internal/model"
)

// said returns what a hook adds to the conversation of its session (spec 55.2),
// or nil. A subagent adds nothing. last is the field last_assistant_message.
// Nothing is cut to a length and nothing is kept here.
func said(in model.HookInput, last json.RawMessage) []agent.Said {
	if in.AgentID != "" {
		return nil
	}
	var s agent.Said
	switch in.HookEventName {
	case evUserPromptSubmit:
		s = agent.Said{Kind: "prompt", Text: in.Prompt}
	case evPostToolUse, evPostToolUseFailure:
		s = toolSaid(in)
		s.OK = in.HookEventName == evPostToolUse
	case evStop:
		if s = (agent.Said{Kind: "answer", Text: text(last)}); s.Text == "" {
			return nil
		}
	case evStopFailure:
		if s = (agent.Said{Kind: "error", Text: text(last)}); s.Text == "" {
			s.Text = in.Error
		}
	case evInterrupt:
		s = agent.Said{Kind: "stop"}
	default:
		return nil
	}
	return []agent.Said{s}
}

// toolSaid returns the word and the one line for a tool call. Its output is not
// read.
func toolSaid(in model.HookInput) agent.Said {
	var input toolInput
	if json.Unmarshal(in.ToolInput, &input) != nil {
		input = nil
	}
	word, line := "Used", in.ToolName
	field := func(w, name string) {
		word = w
		line, _ = input.str(name)
	}
	path := func(w, name string) {
		if field(w, name); line != "" {
			line = shownPath(in.Cwd, line)
		}
	}
	switch in.ToolName {
	case toolBash:
		field("Ran", "command")
	case "Edit", "Write":
		path("Changed", "file_path")
	case "NotebookEdit":
		path("Changed", "notebook_path")
	case "Read":
		path("Read", "file_path")
	case "Grep", "Glob":
		field("Searched", "pattern")
	case "WebSearch":
		field("Searched", "query")
	case "WebFetch":
		field("Opened", "url")
	case "Task", "Agent":
		field("Subagent", "description")
	}
	return agent.Said{Kind: "tool", Word: word, Text: oneLine(line)}
}

// oneLine returns the first line of s, with " …" if there are more.
func oneLine(s string) string {
	first, _, more := strings.Cut(strings.TrimSpace(s), "\n")
	if more {
		return strings.TrimSuffix(first, "\r") + " …"
	}
	return first
}

// text returns raw if it is a string, else "".
func text(raw json.RawMessage) string {
	s, _ := toolInput{"": raw}.str("")
	return s
}
