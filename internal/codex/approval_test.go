package codex

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	agents "deck/internal/agent"
	"deck/internal/model"
)

// inputOf is the tool input of a test file, laid out as the phone shows it.
func inputOf(t *testing.T, name string) string {
	t.Helper()
	var in struct {
		ToolInput json.RawMessage `json:"tool_input"`
	}
	if err := json.Unmarshal(fixture(t, name), &in); err != nil {
		t.Fatal(err)
	}
	var compact, out bytes.Buffer
	if err := json.Compact(&compact, in.ToolInput); err != nil {
		t.Fatal(err)
	}
	if err := json.Indent(&out, compact.Bytes(), "", "  "); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

const patchFileDiff = `@ docs/notes.md (new)
+# Notes
+The port can be set with PORT.
@ src/server.ts
@ moved to src/http/server.ts
 @@ import { router } from "./router";
 
-const port = 3000;
+const port = Number(process.env.PORT ?? 3000);
 createServer(router).listen(port);
 *** End of File
@ src/old.ts (deleted)`

// Every kind of request of spec 43.5, from the test files.
func TestPermissionFixtures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		base := func(a model.Approval) model.Approval {
			a.SessionID, a.Source, a.Session, a.Project = session, "codex", "web", "Codex"
			a.Cwd, a.Kind, a.Tier = "/Users/me/Work/web", model.KindTool, model.TierHold
			if a.Why == "" {
				a.Why = "codex"
			}
			a.CreatedAt, a.ExpiresAt = model.Ms(now), model.Ms(now.Add(agents.HandoffHold))
			return a
		}
		bash := model.Approval{
			Tool: "Bash", Title: "Run a command", Body: "npm test", BodyKind: "command", Reason: "Run test suite",
		}
		subagent := bash
		subagent.Agent = "explorer"
		want := map[string]model.Approval{
			"permission-bash": bash,
			"permission-bash-escalated": {
				Tool: "Bash", Title: "Run a command outside the sandbox", Body: "touch /Users/me/Work/notes.txt",
				BodyKind: "command", Reason: "Create a file outside the project", Why: "sandbox",
			},
			"permission-bash-network": {
				Tool: "Bash", Title: "Run a command with network access", Body: "curl https://example.com/status",
				BodyKind: "command", Reason: "network-access https://example.com:443", Why: "network",
			},
			"permission-patch": {
				Tool: "apply_patch", Title: "Change 3 files", Body: patchFileDiff, BodyKind: "diff",
				Files: model.List[string]{"new", "", "moved", "deleted"},
			},
			"permission-permissions": {
				Tool: "request_permissions", Title: "Give more permissions", BodyKind: "json",
				Body: inputOf(t, "permission-permissions"), Reason: "Write the build output next to the project",
			},
			"permission-stdin": {
				Tool: "write_stdin", Title: "Type into a running command", BodyKind: "json",
				Body: inputOf(t, "permission-stdin"),
			},
			"permission-mcp": {
				Tool: "mcp__github__create_issue", Title: "Use github: create_issue", BodyKind: "json",
				Body: inputOf(t, "permission-mcp"),
			},
			"permission-unknown": {
				Tool: "publish_preview", Title: "Use publish_preview", BodyKind: "json",
				Body: inputOf(t, "permission-unknown"),
			},
			"permission-subagent": subagent,
		}
		if len(want) != len(permissionFiles) {
			t.Fatalf("%d expected approvals for %d files", len(want), len(permissionFiles))
		}
		for _, file := range permissionFiles {
			h := newHarness(t)
			c, got := h.holdRequest(Source, fixture(t, file))
			expected := base(want[file])
			expected.ID = got.ID
			if !reflect.DeepEqual(got, expected) {
				a, _ := json.Marshal(got)
				b, _ := json.Marshal(expected)
				t.Errorf("%s\n got %s\nwant %s", file, a, b)
			}
			h.b.ReleaseAll()
			c.reply(t)
		}
	})
}

// A field that a view does not list, or one of another type, shows the whole
// input.
func TestWholeInput(t *testing.T) {
	const command = "Run a command"
	for name, tc := range map[string]struct {
		tool, input, title, kind string
	}{
		"listed fields":     {"Bash", `{"command":"ls","description":"d","sandbox_permissions":"require_escalated"}`, "Run a command outside the sandbox", "command"},
		"sandbox default":   {"Bash", `{"command":"ls","description":"d","sandbox_permissions":"use_default"}`, command, "json"},
		"sandbox with more": {"Bash", `{"command":"ls","sandbox_permissions":"with_additional_permissions"}`, command, "json"},
		"sandbox empty":     {"Bash", `{"command":"ls","sandbox_permissions":""}`, command, "json"},
		"sandbox null":      {"Bash", `{"command":"ls","sandbox_permissions":null}`, command, "json"},
		"sandbox and network": {"Bash", `{"command":"ls","description":"network-access h","sandbox_permissions":"use_default"}`,
			"Run a command with network access", "json"},
		"no description":       {"Bash", `{"command":"ls"}`, command, "command"},
		"another field":        {"Bash", `{"command":"ls","workdir":"/"}`, command, "json"},
		"another field, empty": {"Bash", `{"command":"ls","additional_permissions":null}`, command, "json"},
		"no command":           {"Bash", `{"description":"d"}`, command, "json"},
		"command as a list":    {"Bash", `{"command":["rm","-rf"]}`, command, "json"},
		"command null":         {"Bash", `{"command":null}`, command, "json"},
		"description a number": {"Bash", `{"command":"ls","description":1}`, command, "json"},
		"sandbox a boolean":    {"Bash", `{"command":"ls","sandbox_permissions":true}`, command, "json"},
		"not an object":        {"Bash", `"ls"`, command, "json"},
		"outside, with more": {"Bash", `{"command":"ls","sandbox_permissions":"require_escalated","x":1}`,
			"Run a command outside the sandbox", "json"},
		"network, with more": {"Bash", `{"command":"ls","description":"network-access h","x":1}`,
			"Run a command with network access", "json"},
		"outside and network": {"Bash", `{"command":"ls","description":"network-access h","sandbox_permissions":"require_escalated"}`,
			"Run a command outside the sandbox", "command"},
		"patch":                 {"apply_patch", `{"command":"*** Begin Patch\n*** Delete File: a\n*** End Patch"}`, "Change a file", "diff"},
		"patch with a reason":   {"apply_patch", `{"command":"*** Begin Patch\n*** Delete File: a\n*** End Patch","description":"d"}`, "Change a file", "diff"},
		"patch with more":       {"apply_patch", `{"command":"*** Begin Patch\n*** Delete File: a\n*** End Patch","workdir":"/"}`, "Change files", "json"},
		"broken patch":          {"apply_patch", `{"command":"*** Begin Patch\nx\n*** End Patch"}`, "Change files", "json"},
		"patch not a string":    {"apply_patch", `{"command":["apply_patch"]}`, "Change files", "json"},
		"patch with bare parts": {"apply_patch", `{"command":"*** Begin Patch\n*** Update File: a\n@@\n\n-1\n+2\n@@\n+3\n*** End Patch"}`, "Change a file", "diff"},
		"empty line after add":  {"apply_patch", `{"command":"*** Begin Patch\n*** Add File: a\n+1\n\n+2\n*** End Patch"}`, "Change files", "json"},
		"empty line after del":  {"apply_patch", `{"command":"*** Begin Patch\n*** Delete File: a\n\n*** End Patch"}`, "Change files", "json"},
		"mcp without its parts": {"mcp__alone", `{}`, "Use mcp__alone", "json"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				c, a := h.holdRequest(Source, request(t, tc.tool, json.RawMessage(tc.input)))
				if a.Title != tc.title || a.BodyKind != tc.kind {
					t.Errorf("title %q, kind %q", a.Title, a.BodyKind)
				}
				if a.Tier != model.TierHold {
					t.Errorf("tier %q", a.Tier)
				}
				if err := h.b.Decide(a.ID, model.Decision{Choice: "allow"}); err != agents.ErrHold {
					t.Errorf("allow without a hold: %v", err)
				}
				if tc.kind == "json" {
					var compact, out bytes.Buffer
					if err := json.Compact(&compact, []byte(tc.input)); err != nil {
						t.Fatal(err)
					}
					if json.Indent(&out, compact.Bytes(), "", "  ") != nil || a.Body != out.String() {
						t.Errorf("body %q, want the whole input", a.Body)
					}
				}
				h.b.ReleaseAll()
				c.reply(t)
			})
		})
	}
}

func TestHiddenCharacters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(Source, request(t, toolPatch,
			map[string]any{"command": "*** Begin Patch\n*** Add File: a\u202Eb\n+x\r\u200B\n*** End Patch"}))
		if want := "@ a\\u202Eb (new)\n+x\\u000D\\u200B"; a.Body != want {
			t.Errorf("body %q, want %q", a.Body, want)
		}
		h.b.ReleaseAll()
		c.reply(t)
	})
}
