package claude

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	agents "deck/internal/agent"
)

// other are values that a text field must not be.
var other = []any{json.RawMessage("null"), 7, true, []any{"a"}, map[string]any{"a": "b"}}

// one checks that the hook says exactly want.
func one(t *testing.T, title, event, file string, fields map[string]any, want agents.Said) {
	t.Helper()
	got := parsed(t, event, file, fields)
	if !reflect.DeepEqual(got.Said, []agents.Said{want}) || got.Transcript != "" {
		t.Errorf("%s: %+v, transcript %q, want %+v", title, got.Said, got.Transcript, want)
	}
}

// nothing checks that the hook says nothing.
func nothing(t *testing.T, title, event, file string, fields map[string]any) {
	t.Helper()
	if got := parsed(t, event, file, fields); got.Said != nil || got.Transcript != "" {
		t.Errorf("%s: %+v, transcript %q", title, got.Said, got.Transcript)
	}
}

func TestSaidPromptAnswerErrorStop(t *testing.T) {
	long := "First\nsecond\u202e\n" + string(make([]byte, 20000))
	one(t, "prompt", evUserPromptSubmit, "prompt-submit", nil, agents.Said{Kind: "prompt", Text: "Fix the tests"})
	one(t, "prompt as sent", evUserPromptSubmit, "prompt-submit", map[string]any{"prompt": long},
		agents.Said{Kind: "prompt", Text: long})
	one(t, "no prompt", evUserPromptSubmit, "prompt-submit", map[string]any{"prompt": nil}, agents.Said{Kind: "prompt"})

	one(t, "answer", evStop, "stop", nil, agents.Said{Kind: "answer", Text: "Done."})
	nothing(t, "no answer", evStop, "stop", map[string]any{"last_assistant_message": nil})
	nothing(t, "empty answer", evStop, "stop", map[string]any{"last_assistant_message": ""})

	one(t, "error", evStopFailure, "stop-failure", nil, agents.Said{Kind: "error", Text: "rate_limit"})
	one(t, "error with a message", evStopFailure, "stop-failure",
		map[string]any{"last_assistant_message": "API Error: 429"}, agents.Said{Kind: "error", Text: "API Error: 429"})
	one(t, "error with an empty message", evStopFailure, "stop-failure",
		map[string]any{"last_assistant_message": ""}, agents.Said{Kind: "error", Text: "rate_limit"})
	one(t, "error without a text", evStopFailure, "stop-failure", map[string]any{"error": nil}, agents.Said{Kind: "error"})

	one(t, "interrupt", evInterrupt, "interrupt", map[string]any{"last_assistant_message": "x"}, agents.Said{Kind: "stop"})

	for _, v := range other {
		one(t, "prompt of another type", evUserPromptSubmit, "prompt-submit", map[string]any{"prompt": v},
			agents.Said{Kind: "prompt"})
		nothing(t, "answer of another type", evStop, "stop", map[string]any{"last_assistant_message": v})
		one(t, "message of another type", evStopFailure, "stop-failure", map[string]any{"last_assistant_message": v},
			agents.Said{Kind: "error", Text: "rate_limit"})
		one(t, "error of another type", evStopFailure, "stop-failure", map[string]any{"error": v},
			agents.Said{Kind: "error"})
	}
}

func TestSaidTool(t *testing.T) {
	type m = map[string]any
	const cwd = "/Users/me/Work/web" // the folder the hook files name
	for _, tc := range []struct {
		tool       string
		input      any
		word, line string
	}{
		{"Bash", m{"command": "npm test", "description": "Run test suite"}, "Ran", "npm test"},
		{"Bash", m{"command": "go build ./...\ngo test ./..."}, "Ran", "go build ./... …"},
		{"Bash", m{"command": "make\r\nmake check\r\n"}, "Ran", "make …"},
		{"Bash", m{"command": "npm test\n"}, "Ran", "npm test"},
		{"Bash", m{"command": "cat " + cwd + "/a"}, "Ran", "cat " + cwd + "/a"},
		{"Bash", m{}, "Ran", ""},
		{"Bash", m{"command": 7}, "Ran", ""},
		{"Edit", m{"file_path": cwd + "/src/a.ts", "old_string": "x", "new_string": "y"}, "Changed", "src/a.ts"},
		{"Edit", m{"file_path": "/etc/hosts"}, "Changed", "/etc/hosts"},
		{"Edit", m{"file_path": cwd + "-old/a"}, "Changed", cwd + "-old/a"},
		{"Edit", m{"file_path": cwd + "/../other/a"}, "Changed", cwd + "/../other/a"},
		{"Edit", m{"file_path": "src/a.ts"}, "Changed", "src/a.ts"},
		{"Edit", m{"file_path": []any{"a"}}, "Changed", ""},
		{"Edit", m{}, "Changed", ""},
		{"Write", m{"file_path": cwd + "/b.go", "content": "PRIVATE"}, "Changed", "b.go"},
		{"NotebookEdit", m{"notebook_path": cwd + "/n.ipynb", "new_source": "PRIVATE"}, "Changed", "n.ipynb"},
		{"NotebookEdit", m{"notebook_path": "/tmp/n.ipynb"}, "Changed", "/tmp/n.ipynb"},
		{"NotebookEdit", m{"file_path": "/tmp/n.ipynb"}, "Changed", ""},
		{"Read", m{"file_path": cwd + "/README.md"}, "Read", "README.md"},
		{"Read", m{"file_path": "/etc/hosts", "limit": 5}, "Read", "/etc/hosts"},
		{"Read", m{}, "Read", ""},
		{"Grep", m{"pattern": "func main", "path": cwd}, "Searched", "func main"},
		{"Glob", m{"pattern": "**/*.go"}, "Searched", "**/*.go"},
		{"Glob", m{"pattern": false}, "Searched", ""},
		{"WebSearch", m{"query": "go 1.26 release notes"}, "Searched", "go 1.26 release notes"},
		{"WebSearch", m{}, "Searched", ""},
		{"WebFetch", m{"url": "https://example.com/a", "prompt": "PRIVATE"}, "Opened", "https://example.com/a"},
		{"WebFetch", m{"url": 1}, "Opened", ""},
		{"Task", m{"description": "Find the bug", "prompt": "PRIVATE"}, "Subagent", "Find the bug"},
		{"Agent", m{"description": "Find\nthe bug"}, "Subagent", "Find …"},
		{"Agent", m{"prompt": "PRIVATE"}, "Subagent", ""},
		{"mcp__github__create_issue", m{"title": "PRIVATE"}, "Used", "mcp__github__create_issue"},
		{"PowerShell", m{"command": "PRIVATE"}, "Used", "PowerShell"},
		{"apply_patch", m{"command": "*** Update File: a"}, "Used", "apply_patch"},
		{"Bash", nil, "Ran", ""},
		{"Bash", "npm test", "Ran", ""},
		{"Read", []any{"a"}, "Read", ""},
		{"Mine", nil, "Used", "Mine"},
	} {
		want := agents.Said{Kind: "tool", Word: tc.word, Text: tc.line, OK: true}
		fields := map[string]any{"tool_name": tc.tool, "tool_input": tc.input, "tool_response": "PRIVATE-OUTPUT"}
		one(t, tc.tool, evPostToolUse, "post-tool-bash", fields, want)
		want.OK = false
		delete(fields, "tool_response")
		fields["error"] = "Exit code 1\nPRIVATE-OUTPUT"
		one(t, tc.tool+" failed", evPostToolUseFailure, "post-tool-failure", fields, want)
	}
}

// Subagents are left out, and so are the events that say nothing.
func TestSaidNothing(t *testing.T) {
	for event, file := range map[string]string{
		evUserPromptSubmit: "prompt-submit", evPostToolUse: "post-tool-bash", evPostToolUseFailure: "post-tool-failure",
		evStop: "stop", evStopFailure: "stop-failure", evInterrupt: "interrupt",
	} {
		nothing(t, event+" of a subagent", event, file, map[string]any{"agent_id": "ag_1"})
	}
	for event, file := range map[string]string{
		evPreToolUse: "pre-tool-bash", evPermissionRequest: "permission-bash", evSessionStart: "session-start",
		evSessionEnd: "session-end", evNotification: "notification-permission",
	} {
		nothing(t, event, event, file, map[string]any{"prompt": "p", "last_assistant_message": "a"})
	}
}

// A permission request is not refused for a field it has no use for.
func TestParseTakesFieldsOfAnotherType(t *testing.T) {
	body := with(t, "permission-bash", map[string]any{"prompt": 1, "error": 2, "last_assistant_message": 3})
	c, ok := Adapter{}.Parse(evPermissionRequest, body, http.Header{})
	if !ok || c.Event.Said != nil || c.Event.Detail != "" {
		t.Fatalf("%v %+v", ok, c.Event)
	}
}
