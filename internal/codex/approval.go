package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"deck/internal/agent"
	"deck/internal/model"
)

// The tools with a view of their own.
const (
	toolBash        = "Bash"
	toolPatch       = "apply_patch"
	toolPermissions = "request_permissions"
	toolStdin       = "write_stdin"
)

// The exact replies Codex understands (spec 43.2). Anything else is an empty
// body, which is no decision.
const (
	allowText = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	denyStart = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":`
	denyEnd   = `}}}`

	denied = "Denied from phone"
)

// denyReply refuses a request with message, written with <, > and & as they are.
func denyReply(message string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(message) != nil {
		return nil
	}
	return []byte(denyStart + strings.TrimSuffix(buf.String(), "\n") + denyEnd)
}

// toolInput gives access to the fields of a tool_input object.
type toolInput map[string]json.RawMessage

// str returns the named field if it is a string.
func (t toolInput) str(name string) (string, bool) {
	raw := t[name]
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// only reports whether every field of the input is one of names and a string.
func (t toolInput) only(names ...string) bool {
	for name := range t {
		if _, ok := t.str(name); !ok || !slices.Contains(names, name) {
			return false
		}
	}
	return true
}

func indentJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	compact := compactJSON(raw)
	if json.Indent(&buf, compact, "", "  ") != nil {
		return string(compact)
	}
	return buf.String()
}

// newRequest builds the approval for a permission request and the replies to
// it. Every one needs a hold. It reports false if there is nothing to show,
// which leaves the request to the computer.
func newRequest(in hookInput) (agent.Request, bool) {
	if in.ToolName == "" || len(in.ToolInput) == 0 {
		return agent.Request{}, false
	}
	var fields toolInput
	if json.Unmarshal(in.ToolInput, &fields) != nil {
		fields = nil
	}

	var title, body, bodyKind string
	// written are the places in body where a hidden character is written out
	// already, and files the words of its lines that name a file.
	var written []int
	var files []string
	raw, why := false, model.WhyCodex
	whole := func() { body, bodyKind = indentJSON(in.ToolInput), model.BodyJSON }
	// unread shows the whole input because a part of it is not known.
	unread := func() {
		whole()
		raw = true
	}
	reasonField := "description"

	switch in.ToolName {
	case toolBash:
		title = "Run a command"
		description, _ := fields.str("description")
		sandbox, asked := fields.str("sandbox_permissions")
		escalated := sandbox == "require_escalated"
		if escalated {
			title, why = "Run a command outside the sandbox", model.WhySandbox
		} else if strings.HasPrefix(description, "network-access ") {
			title, why = "Run a command with network access", model.WhyNetwork
		}
		command, ok := fields.str("command")
		// Any other sandbox_permissions asks for something no title names.
		if !ok || !fields.only("command", "description", "sandbox_permissions") || asked && !escalated {
			unread()
			break
		}
		body, bodyKind = command, model.BodyCommand
	case toolPatch:
		title = "Change files"
		patch, ok := fields.str("command")
		read, whollyRead := patchDiff(patch)
		if !ok || !whollyRead || !fields.only("command", "description") {
			unread()
			break
		}
		body, bodyKind, written, files = read.diff, model.BodyDiff, read.written, read.words
		switch {
		case read.files == 1:
			title = "Change a file"
		case read.files > 1:
			title = fmt.Sprintf("Change %d files", read.files)
		}
	case toolPermissions:
		title, reasonField = "Give more permissions", "reason"
		whole()
	case toolStdin:
		title = "Type into a running command"
		whole()
	default:
		title = "Use " + in.ToolName
		if rest, ok := strings.CutPrefix(in.ToolName, "mcp__"); ok {
			if server, tool, ok := strings.Cut(rest, "__"); ok {
				title = "Use " + server + ": " + tool
			}
		}
		whole()
	}
	// Only the last of two fields of one name was read above.
	if agent.Repeats(in.ToolInput) {
		unread()
		written, files = nil, nil
	}
	reason, _ := fields.str(reasonField)

	var s agent.Shower
	a := model.Approval{
		Kind:     model.KindTool,
		Tool:     s.At(model.PartTitle).ShowLine(in.ToolName),
		Cwd:      s.At(model.PartFolder).ShowLine(in.Cwd),
		Agent:    s.At(model.PartAgent).ShowLine(in.AgentType),
		Title:    s.At(model.PartTitle).ShowLine(title),
		Body:     s.At(model.PartBody).ShowBody(body, written...),
		BodyKind: bodyKind,
		Reason:   s.At(model.PartReason).Show(reason),
		Tier:     model.TierHold,
		Raw:      raw,
	}
	a.Truncated, a.Cut, a.Hidden = s.Cut, s.Parts, s.Hidden
	// A line that was cut off takes its word with it.
	a.Files = files[:min(len(files), strings.Count("\n"+a.Body, "\n@ "))]
	if !a.Truncated {
		a.Why = why
	}

	return agent.Request{
		Approval: a,
		Allow:    func() []byte { return []byte(allowText) },
		// Codex can't be told to stop, so stop changes nothing.
		Deny: func(message string, _ bool) []byte {
			if message == "" {
				message = denied
			}
			return denyReply(message)
		},
	}, true
}
