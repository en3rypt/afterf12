package codex

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	agents "deck/internal/agent"
)

// other are values that a text field must not be.
var other = []any{json.RawMessage("null"), 7, true, []any{"a"}, map[string]any{"a": "b"}}

// parsed reads a hook file with some fields replaced and returns its event.
func parsed(t *testing.T, event, file string, fields map[string]any) agents.Event {
	t.Helper()
	c, ok := Adapter{}.Parse(event, with(t, file, fields), http.Header{})
	if !ok {
		t.Fatalf("%s %v was refused", event, fields)
	}
	return c.Event
}

// one checks that the hook says exactly want.
func one(t *testing.T, title, event, file string, fields map[string]any, want agents.Said) {
	t.Helper()
	if got := parsed(t, event, file, fields).Said; !reflect.DeepEqual(got, []agents.Said{want}) {
		t.Errorf("%s: %+v, want %+v", title, got, want)
	}
}

// nothing checks that the hook says nothing.
func nothing(t *testing.T, title, event, file string, fields map[string]any) {
	t.Helper()
	if got := parsed(t, event, file, fields).Said; got != nil {
		t.Errorf("%s: %+v", title, got)
	}
}

func TestSaidPromptAnswerStop(t *testing.T) {
	one(t, "prompt", evUserPromptSubmit, "prompt-submit", nil, agents.Said{Kind: "prompt", Text: "Run the tests"})
	one(t, "no prompt", evUserPromptSubmit, "prompt-submit", map[string]any{"prompt": nil}, agents.Said{Kind: "prompt"})
	one(t, "answer", evStop, "stop", nil, agents.Said{Kind: "answer", Text: "All tests pass."})
	nothing(t, "no answer", evStop, "stop", map[string]any{"last_assistant_message": nil})
	nothing(t, "empty answer", evStop, "stop", map[string]any{"last_assistant_message": ""})
	one(t, "interrupt", evInterrupt, "interrupt", nil, agents.Said{Kind: "stop"})
	for _, v := range other {
		one(t, "prompt of another type", evUserPromptSubmit, "prompt-submit", map[string]any{"prompt": v},
			agents.Said{Kind: "prompt"})
		nothing(t, "answer of another type", evStop, "stop", map[string]any{"last_assistant_message": v})
	}
}

func TestSaidTool(t *testing.T) {
	type m = map[string]any
	const cwd = "/Users/me/Work/web" // the folder the hook files name
	patch := "*** Begin Patch\n*** Update File: " + cwd + "/src/a.ts\n*** Move to: src/b.ts\n@@\n-PRIVATE\n" +
		"+*** Add File: not-a-header\n*** Add File: docs/new.md\r\n+x\n*** Delete File: /etc/old\n*** End of File\n*** End Patch"
	for _, tc := range []struct {
		tool       string
		input      any
		word, line string
	}{
		{toolBash, m{"command": "npm test"}, "Ran", "npm test"},
		{toolBash, m{"command": "go build ./...\ngo test ./..."}, "Ran", "go build ./... …"},
		{toolBash, m{"command": "npm test\n"}, "Ran", "npm test"},
		{toolBash, m{}, "Ran", ""},
		{toolBash, m{"command": []any{"npm", "test"}}, "Ran", ""},
		{toolBash, "npm test", "Ran", ""},
		{toolPatch, m{"command": patch}, "Changed", "src/a.ts, docs/new.md, /etc/old"},
		{toolPatch, m{"command": "*** Begin Patch\n*** Add File: " + cwd + "-old/a\n*** End Patch"}, "Changed", cwd + "-old/a"},
		{toolPatch, m{"command": "no patch"}, "Changed", ""},
		{toolPatch, m{"command": 7}, "Changed", ""},
		{toolPatch, nil, "Changed", ""},
		{"mcp__github__create_issue", m{"title": "PRIVATE"}, "Used", "mcp__github__create_issue"},
		{toolStdin, m{"chars": "PRIVATE"}, "Used", toolStdin},
	} {
		one(t, tc.tool, evPostToolUse, "post-tool-bash", map[string]any{"tool_name": tc.tool, "tool_input": tc.input},
			agents.Said{Kind: "tool", Word: tc.word, Text: tc.line, OK: true})
	}
}

// Subagents are left out, and so are the events that say nothing.
func TestSaidNothing(t *testing.T) {
	for event, file := range map[string]string{
		evUserPromptSubmit: "prompt-submit", evPostToolUse: "post-tool-bash", evStop: "stop", evInterrupt: "interrupt",
	} {
		nothing(t, event+" of a subagent", event, file, map[string]any{"agent_id": "ag_1"})
	}
	for event, file := range map[string]string{
		evPermissionRequest: "permission-bash", evSessionStart: "session-start", evSessionEnd: "session-end",
	} {
		nothing(t, event, event, file, map[string]any{"prompt": "p", "last_assistant_message": "a"})
	}
}

// The path of the session file is passed on for every event, and left empty if
// it is missing or no string.
func TestTranscript(t *testing.T) {
	const path = "/tmp/sessions/rollout-1.jsonl"
	for event, file := range map[string]string{
		evPermissionRequest: "permission-bash", evSessionStart: "session-start", evUserPromptSubmit: "prompt-submit",
		evPostToolUse: "post-tool-bash", evStop: "stop", evInterrupt: "interrupt", evSessionEnd: "session-end",
	} {
		if got := parsed(t, event, file, map[string]any{"transcript_path": path}).Transcript; got != path {
			t.Errorf("%s: %q", event, got)
		}
		for _, v := range append(other, any(nil)) {
			if got := parsed(t, event, file, map[string]any{"transcript_path": v}).Transcript; got != "" {
				t.Errorf("%s with %v: %q", event, v, got)
			}
		}
	}
}
