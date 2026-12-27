package claude

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	agents "deck/internal/agent"
)

// parsed reads a hook file with some fields replaced and returns its event.
func parsed(t *testing.T, event, file string, fields map[string]any) agents.Event {
	t.Helper()
	c, ok := Adapter{}.Parse(event, with(t, file, fields), http.Header{})
	if !ok {
		t.Fatalf("%s %v was refused", event, fields)
	}
	return c.Event
}

// after returns the events of a Bash call that succeeded and of one that failed.
func after(t *testing.T, input map[string]any) (success, failure agents.Event) {
	t.Helper()
	return parsed(t, evPostToolUse, "post-tool-bash", map[string]any{"tool_input": input}),
		parsed(t, evPostToolUseFailure, "post-tool-failure", map[string]any{
			"tool_input": input, "error": "Exit code 1\nPRIVATE-OUTPUT",
		})
}

// A test result is shown only for one plain test command whose exit code is
// known. The commands are those of internal/agent.
func TestRule61(t *testing.T) {
	data, err := os.ReadFile("../agent/testdata/testcommands.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Command, Name string
		Background    bool
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 40 {
		t.Fatalf("%d commands", len(rows))
	}
	for _, r := range rows {
		input := map[string]any{"command": r.Command}
		if r.Background {
			input["run_in_background"] = true
		}
		var passed, failed *agents.TestRun
		if r.Name != "" {
			passed, failed = &agents.TestRun{Name: r.Name, OK: true}, &agents.TestRun{Name: r.Name}
		}
		success, failure := after(t, input)
		if !reflect.DeepEqual(success.Test, passed) || !reflect.DeepEqual(failure.Test, failed) {
			t.Errorf("%q, background %v: %+v and %+v, want %q", r.Command, r.Background, success.Test, failure.Test, r.Name)
		}
	}

	test := map[string]any{"command": "npm test", "run_in_background": false}
	passed, failed := &agents.TestRun{Name: "npm test", OK: true}, &agents.TestRun{Name: "npm test"}
	for _, tc := range []struct {
		title, event string
		fields       map[string]any
		want         *agents.TestRun
	}{
		{"passed", evPostToolUse, map[string]any{"tool_response": map[string]any{"interrupted": false}}, passed},
		{"no response", evPostToolUse, map[string]any{"tool_response": nil}, passed},
		{"interrupted", evPostToolUse, map[string]any{"tool_response": map[string]any{"interrupted": true}}, nil},
		{"moved to the background", evPostToolUse, map[string]any{
			"tool_response": map[string]any{"interrupted": false, "backgroundTaskId": "b1"},
		}, nil},
		{"the response is an error text", evPostToolUse, map[string]any{"tool_response": "Exit code 1"}, nil},
		{"interrupted is no boolean", evPostToolUse, map[string]any{"tool_response": map[string]any{"interrupted": "yes"}}, nil},
		{"failed", evPostToolUseFailure, map[string]any{"error": "Exit code 1\nFAIL", "is_interrupt": false}, failed},
		{"failed, interrupted", evPostToolUseFailure, map[string]any{"error": "Exit code 130", "is_interrupt": true}, nil},
		{"is_interrupt is no boolean", evPostToolUseFailure, map[string]any{"error": "Exit code 1", "is_interrupt": "no"}, nil},
		{"exit code 2", evPostToolUseFailure, map[string]any{"error": "Exit code 2"}, failed},
		{"exit code 125", evPostToolUseFailure, map[string]any{"error": "Exit code 125"}, failed},
		{"exit code 126", evPostToolUseFailure, map[string]any{"error": "Exit code 126"}, nil},
		{"exit code 127", evPostToolUseFailure, map[string]any{"error": "Exit code 127"}, nil},
		{"exit code 130", evPostToolUseFailure, map[string]any{"error": "Exit code 130"}, nil},
		{"no exit code line", evPostToolUseFailure, map[string]any{"error": "spawn /bin/zsh ENOENT"}, nil},
		{"no error", evPostToolUseFailure, map[string]any{"error": nil}, nil},
	} {
		file := "post-tool-bash"
		if tc.event == evPostToolUseFailure {
			file = "post-tool-failure"
		}
		tc.fields["tool_input"] = test
		if got := parsed(t, tc.event, file, tc.fields).Test; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, want %+v", tc.title, got, tc.want)
		}
	}

	// Only the two events that end a call, and only Bash.
	for _, event := range []string{evPreToolUse, evPermissionRequest} {
		file := map[string]string{evPreToolUse: "pre-tool-bash", evPermissionRequest: "permission-bash"}[event]
		if got := parsed(t, event, file, map[string]any{"tool_input": test}).Test; got != nil {
			t.Errorf("%s: %+v", event, got)
		}
	}
	for _, tool := range []string{"PowerShell", "Monitor", "Read"} {
		if got := parsed(t, evPostToolUse, "post-tool-bash", map[string]any{"tool_name": tool}).Test; got != nil {
			t.Errorf("%s: %+v", tool, got)
		}
	}
}

func TestEditedAndPushed(t *testing.T) {
	for tool, edits := range map[string]bool{
		"Edit": true, "Write": true, "NotebookEdit": true, "Read": false, toolBash: false, "mcp__a__Write": false,
	} {
		fields := map[string]any{"tool_name": tool}
		if got := parsed(t, evPostToolUse, "post-tool-bash", fields); got.Edited != edits || got.Pushed {
			t.Errorf("%s: %+v", tool, got)
		}
		if got := parsed(t, evPostToolUseFailure, "post-tool-failure", fields); got.Edited || got.Pushed {
			t.Errorf("%s failed: %+v", tool, got)
		}
		if got := parsed(t, evPreToolUse, "pre-tool-bash", fields); got.Edited {
			t.Errorf("%s before: %+v", tool, got)
		}
	}
	for command, pushes := range map[string]bool{
		"git push": true, "cd web && gh pr create --fill 2>&1": true, "git push && echo ok": true, "git status": false,
		"git add -A && git commit -m x && git push": true, "git -C web push": true,
		"gh pr create --body \"$(cat <<EOF\nWhat changed.\nEOF\n)\"": true,
		"git stash push": false, "git pushed": false, "mygit push": false, "gh pr view": false, "gh pr checks --watch": false,
	} {
		// A push that failed ran all the same.
		success, failure := after(t, map[string]any{"command": command})
		if success.Pushed != pushes || failure.Pushed != pushes || success.Edited || failure.Edited {
			t.Errorf("%q: %+v and %+v", command, success, failure)
		}
	}
	if got := parsed(t, evPreToolUse, "pre-tool-bash", map[string]any{"tool_input": map[string]any{"command": "git push"}}); got.Pushed {
		t.Errorf("before: %+v", got)
	}
}

// The event of a finished command holds neither the command nor its output.
func TestEventHoldsNoCommand(t *testing.T) {
	success, failure := after(t, map[string]any{"command": "SECRET=PRIVATE-COMMAND go test ./..."})
	for _, ev := range []agents.Event{success, failure} {
		// Only the conversation names the command (spec 55.2), and no output.
		if len(ev.Said) != 1 || ev.Said[0].Text != "SECRET=PRIVATE-COMMAND go test ./..." {
			t.Errorf("said %+v", ev.Said)
		}
		ev.Said = nil
		data, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		if ev.Test == nil || strings.Contains(string(data), "PRIVATE") {
			t.Errorf("%s", data)
		}
	}
}
