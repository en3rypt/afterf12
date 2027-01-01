package model

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAgentJSONNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  []string
	}{
		{"Session", Session{}, []string{
			"canStop", "id", "kind", "name", "project", "slot", "source", "startedAt", "status", "stopping",
		}},
		{"Approval", Approval{}, []string{
			"always", "body", "bodyKind", "createdAt", "cwd", "expiresAt", "id", "kind", "project", "reason",
			"session", "sessionId", "source", "stop", "tier", "title", "tool", "truncated",
		}},
		{"Settings", Settings{}, []string{
			"adminPort", "claude", "clock", "codex", "extraHosts", "followApp", "git", "input", "keepAwake", "look",
			"port", "push", "talk", "usage",
		}},
		{"LookSettings", LookSettings{}, []string{"style", "theme", "wear"}},
		{"Layout", Layout{}, []string{"followApp", "look", "profiles", "prompts", "rev"}},
		{"CodexSettings", CodexSettings{}, []string{"ask"}},
		{"CodexStatus", CodexStatus{}, []string{"both", "found", "installed", "policy", "seen"}},
	} {
		data, err := json.Marshal(c.value)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := slices.Sorted(maps.Keys(fields)); !slices.Equal(got, c.want) {
			t.Errorf("%s: fields %v, want %v", c.name, got, c.want)
		}
	}
	if SourceClaude != "claude" || SourceCodex != "codex" {
		t.Errorf("sources %q and %q", SourceClaude, SourceCodex)
	}
}

// The test data of Codex's hooks: one file for each installed event and each
// kind of request, each with the fields of its event (spec 43.2 and 43.5).
func TestCodexHookFixtures(t *testing.T) {
	always := []string{"cwd", "hook_event_name", "session_id", "transcript_path"}
	turn := []string{"model", "permission_mode", "turn_id"}
	fields := map[string][]string{
		"SessionStart":      {"model", "permission_mode", "source"},
		"UserPromptSubmit":  slices.Concat(turn, []string{"prompt"}),
		"Stop":              slices.Concat(turn, []string{"last_assistant_message", "stop_hook_active"}),
		"PostToolUse":       slices.Concat(turn, []string{"tool_input", "tool_name", "tool_response", "tool_use_id"}),
		"Interrupt":         turn,
		"SessionEnd":        {"reason"},
		"PermissionRequest": slices.Concat(turn, []string{"tool_input", "tool_name"}),
	}
	files := map[string]struct{ event, tool string }{
		"session-start":             {"SessionStart", ""},
		"prompt-submit":             {"UserPromptSubmit", ""},
		"stop":                      {"Stop", ""},
		"post-tool-bash":            {"PostToolUse", "Bash"},
		"interrupt":                 {"Interrupt", ""},
		"session-end":               {"SessionEnd", ""},
		"permission-bash":           {"PermissionRequest", "Bash"},
		"permission-bash-escalated": {"PermissionRequest", "Bash"},
		"permission-bash-network":   {"PermissionRequest", "Bash"},
		"permission-patch":          {"PermissionRequest", "apply_patch"},
		"permission-permissions":    {"PermissionRequest", "request_permissions"},
		"permission-stdin":          {"PermissionRequest", "write_stdin"},
		"permission-mcp":            {"PermissionRequest", "mcp__github__create_issue"},
		"permission-unknown":        {"PermissionRequest", "publish_preview"},
		"permission-subagent":       {"PermissionRequest", "Bash"},
	}
	for _, file := range fixtures(t, "hooks/codex", len(files)) {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		want, listed := files[name]
		if !listed {
			t.Errorf("unknown test file %s", file)
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var in map[string]any
		if err := json.Unmarshal(data, &in); err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		keys := slices.Concat(always, fields[want.event])
		if name == "permission-subagent" {
			keys = append(keys, "agent_id", "agent_type")
		}
		slices.Sort(keys)
		if got := slices.Sorted(maps.Keys(in)); !slices.Equal(got, keys) {
			t.Errorf("%s: fields %v, want %v", file, got, keys)
		}
		if in["hook_event_name"] != want.event {
			t.Errorf("%s: event %v, want %s", file, in["hook_event_name"], want.event)
		}
		if tool, _ := in["tool_name"].(string); tool != want.tool {
			t.Errorf("%s: tool %q, want %q", file, tool, want.tool)
		}
	}
}

// What tells the kinds of request apart, and every line kind of a patch.
func TestCodexRequestFixtures(t *testing.T) {
	input := func(name string) map[string]any {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", "hooks", "codex", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var in struct {
			ToolInput map[string]any `json:"tool_input"`
		}
		if err := json.Unmarshal(data, &in); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return in.ToolInput
	}
	if got := input("permission-bash"); got["sandbox_permissions"] != nil {
		t.Errorf("a plain command has sandbox_permissions %v", got["sandbox_permissions"])
	}
	if got := input("permission-bash-escalated")["sandbox_permissions"]; got != "require_escalated" {
		t.Errorf("sandbox_permissions = %v", got)
	}
	if got, _ := input("permission-bash-network")["description"].(string); !strings.HasPrefix(got, "network-access ") {
		t.Errorf("description of network access = %q", got)
	}
	if got := input("permission-permissions"); got["reason"] == nil || got["permissions"] == nil {
		t.Errorf("request_permissions has %v", slices.Sorted(maps.Keys(got)))
	}

	patch, _ := input("permission-patch")["command"].(string)
	lines := strings.Split(patch, "\n")
	for _, start := range []string{
		"*** Begin Patch", "*** Update File: ", "*** Add File: ", "*** Delete File: ", "*** Move to: ",
		"@@ ", "+", "-", " ", "*** End of File", "*** End Patch",
	} {
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, start) }) {
			t.Errorf("the patch has no line that starts with %q", start)
		}
	}
}
