package codex

import (
	"net/http"
	"testing"
)

// Codex's events say that files were edited and that something was pushed, but
// never how tests went: its hook has no exit code.
func TestToolEvents(t *testing.T) {
	for _, tc := range []struct {
		event, tool, command string
		edited, pushed       bool
	}{
		{evPostToolUse, toolPatch, "*** Begin Patch\n*** End Patch", true, false},
		{evPostToolUse, toolBash, "npm test", false, false},
		{evPostToolUse, toolBash, "go test ./...", false, false},
		{evPostToolUse, toolBash, "git push", false, true},
		{evPostToolUse, toolBash, "cd web && gh pr create --fill 2>&1", false, true},
		{evPostToolUse, toolBash, "git add . && git push", false, false},
		{evPostToolUse, toolStdin, "git push", false, false},
		{evPermissionRequest, toolPatch, "*** Begin Patch\n*** End Patch", false, false},
		{evPermissionRequest, toolBash, "git push", false, false},
	} {
		file := "post-tool-bash"
		if tc.event == evPermissionRequest {
			file = "permission-bash"
		}
		body := with(t, file, map[string]any{"tool_name": tc.tool, "tool_input": map[string]any{"command": tc.command}})
		c, ok := Adapter{}.Parse(tc.event, body, http.Header{})
		if !ok {
			t.Fatalf("%s %s was refused", tc.event, tc.tool)
		}
		if ev := c.Event; ev.Edited != tc.edited || ev.Pushed != tc.pushed || ev.Test != nil {
			t.Errorf("%s %s %q: %+v", tc.event, tc.tool, tc.command, ev)
		}
	}
}
