package claude

// Rules 109 to 111, for what a code scan found (spec 97).

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"deck/internal/model"
)

var commandTools = []string{"Bash", "PowerShell", "Monitor"}

// suggestion is one "addRules" suggestion with a rule of tool for each content.
func suggestion(tool string, contents ...string) model.PermissionUpdate {
	u := model.PermissionUpdate{Type: "addRules", Behavior: "allow", Destination: "localSettings"}
	for _, c := range contents {
		u.Rules = append(u.Rules, model.PermissionRule{ToolName: tool, RuleContent: c})
	}
	return u
}

// offered returns the labels of the "always" choices for a request, and for each
// the rules that Claude is sent when it is taken. No rule for a command tool
// that is sent may hold a "*".
func offered(t *testing.T, tool string, input any, suggestions ...model.PermissionUpdate) (labels []string, sent []model.PermissionRule) {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	q, ok := newRequest(model.HookInput{Cwd: "/w", ToolName: tool, ToolInput: raw, Suggestions: suggestions})
	if !ok {
		t.Fatalf("%s %s: not built", tool, raw)
	}
	for _, choice := range q.Approval.Always {
		body, ok := q.Always(choice.Index)
		if !ok {
			t.Fatalf("no reply for %q", choice.Label)
		}
		var reply permissionReply
		if err := json.Unmarshal(body, &reply); err != nil {
			t.Fatal(err)
		}
		for _, u := range reply.HookSpecificOutput.Decision.UpdatedPermissions {
			if u.Destination != "session" {
				t.Errorf("destination %q", u.Destination)
			}
			for _, r := range u.Rules {
				if slices.Contains(commandTools, r.ToolName) && strings.Contains(r.RuleContent, "*") {
					t.Errorf("%s %s: Claude is sent %q for %s", tool, raw, r.RuleContent, r.ToolName)
				}
				sent = append(sent, r)
			}
		}
		labels = append(labels, choice.Label)
	}
	return labels, sent
}

// A rule for commands allows exactly one command and the label shows it. Another
// rule allows at most one folder, never the home folder or above.
func TestRule109(t *testing.T) {
	t.Setenv("HOME", "/Users/me")

	t.Run("open rules for commands", func(t *testing.T) {
		for _, tool := range commandTools {
			for _, prefix := range []string{
				"npm test", "npm run", "go test", "go build", "git log", "git diff", "git status", "git commit",
				"cargo test", "make test", "pytest tests", "ls src", "npx foo", "docker run", "kubectl get",
				"python3 -m", "bash deploy.sh", "sudo ls", "find .", "git", "npm",
			} {
				for _, end := range []string{" *", ":*"} {
					rule := suggestion(tool, prefix+end)
					command := prefix + " --output=other.txt -f other.mk"
					labels, sent := offered(t, tool, m{"command": command}, rule)
					if !slices.Equal(labels, []string{command}) ||
						!reflect.DeepEqual(sent, []model.PermissionRule{{ToolName: tool, RuleContent: command}}) {
						t.Errorf("%s %q for %q: %q %+v", tool, prefix+end, command, labels, sent)
					}
					if rule.Rules[0].RuleContent != prefix+end {
						t.Errorf("the suggestion was changed to %q", rule.Rules[0].RuleContent)
					}
					for _, other := range []string{
						"cd x && " + command, command + " && rm -rf x", command + "; rm x", command + " | sh",
						command + " > f", command + ` "x"`, command + " 'x'", command + " $HOME", command + " `id`",
						command + " *", prefix + "  -x", command + "\nrm x", prefix + "x", "rm -rf x", "",
					} {
						if labels, _ := offered(t, tool, m{"command": other}, rule); labels != nil {
							t.Errorf("%s %q for %q: %q", tool, prefix+end, other, labels)
						}
					}
				}
			}
		}
	})

	t.Run("other rules with a star and empty ones", func(t *testing.T) {
		for _, tool := range commandTools {
			for _, content := range []string{
				"*", ":*", " *", "* *", "git *x", "git*", "git status*", "git * status", "git * status *",
				"git status * x", "npm test **", "npm * *", "*:*", "", "   ",
			} {
				for _, command := range []string{"npm test", "git status x", "git x status", "ls *", ""} {
					if labels, _ := offered(t, tool, m{"command": command}, suggestion(tool, content)); labels != nil {
						t.Errorf("%s %q for %q: %q", tool, content, command, labels)
					}
				}
			}
		}
	})

	t.Run("a command without a star is offered as it is", func(t *testing.T) {
		for _, command := range []string{"npm test", "bash deploy.sh", "npm test && rm -rf x"} {
			labels, sent := offered(t, "Bash", m{"command": "ls"}, suggestion("Bash", command))
			if !slices.Equal(labels, []string{command}) || len(sent) != 1 || sent[0].RuleContent != command {
				t.Errorf("%q: %q %+v", command, labels, sent)
			}
		}
	})

	t.Run("an open rule for another tool than the request's", func(t *testing.T) {
		for _, tool := range []string{"Read", "Monitor"} {
			if labels, _ := offered(t, tool, m{"command": "npm test -x", "file_path": "/w/a"}, suggestion("Bash", "npm test *")); labels != nil {
				t.Errorf("%s: %q", tool, labels)
			}
		}
		mixed := model.PermissionUpdate{Type: "addRules", Behavior: "allow", Rules: []model.PermissionRule{
			{ToolName: "Read", RuleContent: "src/**"}, {ToolName: "Bash", RuleContent: "npm test *"},
		}}
		if labels, _ := offered(t, "Bash", m{"command": "rm x"}, mixed); labels != nil {
			t.Errorf("mixed: %q", labels)
		}
		if labels, _ := offered(t, "Bash", m{"command": "npm test -x"}, mixed); !slices.Equal(labels, []string{"Read src/**, npm test -x"}) {
			t.Errorf("mixed: %q", labels)
		}
	})

	t.Run("the label names another tool", func(t *testing.T) {
		for _, tc := range []struct{ tool, ruleTool, content, label string }{
			{"Bash", "Read", "src/**", "Read src/**"},
			{"Read", "Bash", "npm test", "Bash npm test"},
			{"Read", "Read", "src/**", "src/**"},
			{"Bash", "WebSearch", "", "every WebSearch call"},
		} {
			labels, _ := offered(t, tc.tool, m{"command": "ls"}, suggestion(tc.ruleTool, tc.content))
			if !slices.Equal(labels, []string{tc.label}) {
				t.Errorf("%s with a rule for %s %q: %q", tc.tool, tc.ruleTool, tc.content, labels)
			}
		}
	})

	t.Run("at most one folder", func(t *testing.T) {
		yes := []string{"src/**", "~/notes/**", "//Users/me/work/**", "domain:example.com", "//srv/data/**", "src/a.go"}
		no := []string{
			"**/*.ts", "*/x/**", "../x/**", "~/**", "//Users/me/**", "//Users/**", "domain:*.com",
			"//users/ME/**", "//Users/me/work/../**", "//**", "/**", "**", "*", "./**", "domain:*",
			"a/../../**", "~/notes/../**", "~/./**", "src/?/**", "src/[a]/**", "src/*",
		}
		for _, tool := range []string{"Read", "Edit", "WebFetch"} {
			for _, content := range yes {
				labels, _ := offered(t, tool, m{}, suggestion(tool, content))
				if !slices.Equal(labels, []string{content}) {
					t.Errorf("%s %q: %q", tool, content, labels)
				}
			}
			for _, content := range no {
				if labels, _ := offered(t, tool, m{}, suggestion(tool, content)); labels != nil {
					t.Errorf("%s %q: %q", tool, content, labels)
				}
			}
		}
	})

	t.Run("no home folder", func(t *testing.T) {
		t.Setenv("HOME", "")
		if labels, _ := offered(t, "Read", m{}, suggestion("Read", "//srv/data/**")); labels != nil {
			t.Errorf("%q", labels)
		}
	})

	t.Run("rules without content", func(t *testing.T) {
		for tool, yes := range map[string]bool{
			"WebSearch": true, "mcp__github__create_issue": true,
			"Read": false, "Edit": false, "WebFetch": false, "mcp__github": false, "mcp__github__*": false,
			"Bash": false,
		} {
			labels, _ := offered(t, tool, m{}, suggestion(tool, ""))
			if (labels != nil) != yes {
				t.Errorf("%s: %q", tool, labels)
			}
		}
	})

	t.Run("a label is offered once", func(t *testing.T) {
		labels, _ := offered(t, "Bash", m{"command": "npm test --watch"},
			suggestion("Bash", "npm test *"), suggestion("Bash", "npm test:*"), suggestion("Bash", "npm test --watch"),
			suggestion("Read", "src/**"))
		if !slices.Equal(labels, []string{"npm test --watch", "Read src/**"}) {
			t.Errorf("%q", labels)
		}
	})

	// Check 4 of 97.9, through the broker.
	t.Run("the reply", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			c, a := h.holdRequest(with(t, "permission-bash", map[string]any{
				"tool_input":             map[string]any{"command": "npm test --watch"},
				"permission_suggestions": []any{suggestion("Bash", "npm test *")},
			}))
			if !reflect.DeepEqual(a.Always, model.List[model.AlwaysChoice]{{Index: 0, Label: "npm test --watch"}}) {
				t.Errorf("always %+v", a.Always)
				h.b.ReleaseAll()
				c.reply(t)
				return
			}
			zero := 0
			h.decide(a.ID, model.Decision{Choice: "always", Held: true, Suggestion: &zero})
			want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedPermissions":` +
				`[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"npm test --watch"}],"behavior":"allow","destination":"session"}]}}}`
			if got := c.reply(t); got != want {
				t.Errorf("got %s\nwant %s", got, want)
			}
		})
	})
}

// forged would be a second file of a diff if its line breaks were kept.
const forged = "x\n@ other.sh\n+x"

// headers counts the lines of a diff that name a file.
func headers(body string) (n int) {
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "@ ") {
			n++
		}
	}
	return n
}

// A value of one line can't make a second one.
func TestRule110(t *testing.T) {
	oneLine := func(what, got string) {
		t.Helper()
		if strings.ContainsAny(got, "\n\t") || !strings.Contains(got, `x\u000A@ other.sh\u000A+x`) {
			t.Errorf("%s: %q", what, got)
		}
	}
	for name, input := range map[string]m{
		"Edit":         {"file_path": "/w/" + forged, "old_string": "a", "new_string": "b"},
		"Write":        {"file_path": "/w/" + forged, "content": "c"},
		"NotebookEdit": {"notebook_path": "/w/" + forged, "new_source": "s", "cell_id": forged},
	} {
		a := build(t, "/w", name, input)
		if a.BodyKind != model.BodyDiff || headers(a.Body) != 1 || !strings.Contains(a.Body, `x\u000A@ other.sh\u000A+x`) {
			t.Errorf("%s: %s %q", name, a.BodyKind, a.Body)
		}
		if name == "NotebookEdit" && !strings.Contains(a.Body, "\n cell x\\u000A@ other.sh\\u000A+x\n+s") {
			t.Errorf("the cell: %q", a.Body)
		}
	}
	oneLine("Read", build(t, "/w", "Read", m{"file_path": "/w/" + forged}).Body)
	oneLine("WebFetch", build(t, "/w", "WebFetch", m{"url": "https://example.com/" + forged}).Body)

	raw, err := json.Marshal(m{"command": "ls"})
	if err != nil {
		t.Fatal(err)
	}
	q, ok := newRequest(model.HookInput{Cwd: "/w/" + forged, AgentType: forged, ToolName: "mcp__s__" + forged, ToolInput: raw,
		Suggestions: []model.PermissionUpdate{
			suggestion("Bash", forged), suggestion("Read", forged), suggestion("mcp__a__"+forged, ""),
		}})
	if !ok {
		t.Fatal("not built")
	}
	a := q.Approval
	oneLine("Title", a.Title)
	oneLine("Tool", a.Tool)
	oneLine("Cwd", a.Cwd)
	oneLine("Agent", a.Agent)
	if len(a.Always) != 3 {
		t.Fatalf("always %+v", a.Always)
	}
	for _, choice := range a.Always {
		oneLine("label", choice.Label)
	}
	if got := build(t, "/w", "Read", m{"file_path": "/w/a\tb"}).Body; got != `/w/a\u0009b` {
		t.Errorf("a tab: %q", got)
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
	for _, tool := range commandTools {
		for _, description := range descriptions {
			a := build(t, "/w", tool, m{"command": "rm -rf x", "description": description})
			if a.Title != "Run a command" || a.Body != "rm -rf x" {
				t.Errorf("%s %q: %q %q", tool, description, a.Title, a.Body)
			}
		}
	}
}
