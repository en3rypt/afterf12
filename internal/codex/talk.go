package codex

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"deck/internal/agent"
)

// said returns what a hook adds to the conversation of its session (spec 55.2),
// or nil. A subagent adds nothing. Nothing is cut to a length and nothing is
// kept here.
func said(in hookInput) []agent.Said {
	if in.AgentID != "" {
		return nil
	}
	var s agent.Said
	switch in.HookEventName {
	case evUserPromptSubmit:
		s = agent.Said{Kind: "prompt", Text: text(in.Prompt)}
	case evPostToolUse:
		s = toolSaid(in)
	case evStop:
		if s = (agent.Said{Kind: "answer", Text: text(in.LastMessage)}); s.Text == "" {
			return nil
		}
	case evInterrupt:
		s = agent.Said{Kind: "stop"}
	default:
		return nil
	}
	return []agent.Said{s}
}

// toolSaid returns the word and the one line for a finished tool call. Its
// output is not read.
func toolSaid(in hookInput) agent.Said {
	var input toolInput
	if json.Unmarshal(in.ToolInput, &input) != nil {
		input = nil
	}
	word, line := "Used", in.ToolName
	switch in.ToolName {
	case toolBash:
		command, _ := input.str("command")
		word, line = "Ran", command
	case toolPatch:
		patch, _ := input.str("command")
		word, line = "Changed", patchNames(in.Cwd, patch)
	}
	// Codex has no event for a call that failed.
	return agent.Said{Kind: "tool", Word: word, Text: oneLine(line), OK: true}
}

// patchNames returns the files that the headers of a patch name, joined with
// ", ". A path inside cwd is shown from there on.
func patchNames(cwd, patch string) string {
	var names []string
	for line := range strings.SplitSeq(patch, "\n") {
		for _, mark := range []string{patchUpdate, patchAdd, patchDelete} {
			name, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), mark)
			if ok && name != "" {
				names = append(names, shownPath(cwd, name))
			}
		}
	}
	return strings.Join(names, ", ")
}

// shownPath is path relative to cwd if it is inside cwd, else path itself.
func shownPath(cwd, path string) string {
	rel, err := filepath.Rel(cwd, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return rel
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
