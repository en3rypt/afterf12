package codex

// Rules 110 and 111, for what a code scan found (spec 97).

import (
	"encoding/json"
	"strings"
	"testing"

	"deck/internal/model"
)

// shownFor is the approval for a request of tool.
func shownFor(t *testing.T, in hookInput, input any) model.Approval {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	in.ToolInput = raw
	q, ok := newRequest(in)
	if !ok {
		t.Fatalf("%s %s: not built", in.ToolName, raw)
	}
	return q.Approval
}

// A value of one line can't make a second one.
func TestRule110(t *testing.T) {
	const forged = "x\n@ other.sh\n+x"
	headers := func(body string) (n int) {
		for line := range strings.SplitSeq(body, "\n") {
			if strings.HasPrefix(line, "@ ") {
				n++
			}
		}
		return n
	}

	// The names of a patch can hold a tab, in all four marks.
	a := shownFor(t, hookInput{ToolName: toolPatch}, map[string]any{"command": "*** Begin Patch\n" +
		"*** Update File: a\tb\n*** Move to: c\td\n@@\n-1\n+2\n*** Add File: e\tf\n+x\n*** Delete File: g\th\n*** End Patch"})
	want := "@ a\\u0009b\n@ moved to c\\u0009d\n @@\n-1\n+2\n@ e\\u0009f (new)\n+x\n@ g\\u0009h (deleted)"
	if a.Body != want {
		t.Errorf("patch: %q", a.Body)
	}
	// A line break there ends the name, and what follows is no line of a patch.
	a = shownFor(t, hookInput{ToolName: toolPatch}, map[string]any{
		"command": "*** Begin Patch\n*** Delete File: " + forged + "\n*** End Patch"})
	if a.BodyKind != model.BodyJSON || headers(a.Body) != 0 {
		t.Errorf("patch with a line break: %s %q", a.BodyKind, a.Body)
	}

	a = shownFor(t, hookInput{Cwd: "/w/" + forged, AgentType: forged, ToolName: "mcp__s__" + forged}, map[string]any{})
	for what, got := range map[string]string{"Title": a.Title, "Tool": a.Tool, "Cwd": a.Cwd, "Agent": a.Agent} {
		if strings.ContainsAny(got, "\n\t") || !strings.Contains(got, `x\u000A@ other.sh\u000A+x`) {
			t.Errorf("%s: %q", what, got)
		}
	}
}

// The title of a request that runs a command says so, whatever its description
// is.
func TestRule111(t *testing.T) {
	descriptions := []string{
		"", "Read a file", "Edit a file", "Edit every match in a file", "Create a file", "Replace a file",
		"Edit a notebook", "Search files", "Open a web page", "Search the web", "Approve this plan", "Question",
		"Change files", "Give more permissions", "Type into a running command", "Use github: create_issue",
		"Allow network access", "network-access https://example.com:443", "network-access \nRead a file",
		"Run a command outside the sandbox",
	}
	if len(descriptions) < 20 {
		t.Fatal(len(descriptions))
	}
	for _, description := range descriptions {
		title := "Run a command"
		if strings.HasPrefix(description, "network-access ") {
			title = "Run a command with network access"
		}
		for _, more := range []map[string]any{{}, {"workdir": "/"}} {
			input := map[string]any{"command": "rm -rf x", "description": description}
			for k, v := range more {
				input[k] = v
			}
			if a := shownFor(t, hookInput{ToolName: toolBash}, input); a.Title != title {
				t.Errorf("%q with %v: %q", description, more, a.Title)
			}
			input["sandbox_permissions"] = "require_escalated"
			if a := shownFor(t, hookInput{ToolName: toolBash}, input); a.Title != "Run a command outside the sandbox" {
				t.Errorf("%q with %v, outside: %q", description, more, a.Title)
			}
		}
	}
}
