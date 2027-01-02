package codex

// What a request of Codex says about itself: what was cut, why it takes a hold,
// what happens to its files and where hidden characters were written out.

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	agents "deck/internal/agent"
	"deck/internal/model"
)

var long = strings.Repeat("x", agents.MaxShown+1)

// patch is the input of apply_patch with these lines between its marks.
func patch(lines ...string) map[string]any {
	return map[string]any{"command": wrap(strings.Join(lines, "\n"))}
}

// headers counts the lines of a diff that name a file.
func headers(body string) (n int) {
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "@ ") {
			n++
		}
	}
	return n
}

// A request of which any part was cut can't be allowed, and it names the part.
func TestRule169(t *testing.T) {
	bash := func(command, description string) map[string]any {
		return map[string]any{"command": command, "description": description}
	}
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			name, tool, cwd, agent string
			input                  any
			cut                    []string
		}{
			{"nothing", toolBash, "/w", "", bash("ls", "d"), nil},
			{"the name of the tool", "mcp__s__" + long, "/w", "", map[string]any{}, []string{"title"}},
			{"the command", toolBash, "/w", "", bash(long, ""), []string{"body"}},
			{"the patch", toolPatch, "/w", "", patch("*** Add File: a", "+"+long), []string{"body"}},
			{"the reason", toolBash, "/w", "", bash("ls", long), []string{"reason"}},
			{"the folder", toolBash, "/" + long + "/web", "", bash("ls", ""), []string{"folder"}},
			{"the agent", toolBash, "/w", long, bash("ls", ""), []string{"agent"}},
			{"all of a command", toolBash, "/" + long + "/web", long, bash(long, long), []string{"body", "reason", "folder", "agent"}},
		} {
			h := newHarness(t)
			c, a := h.holdRequest(Source, with(t, "permission-bash", map[string]any{
				"tool_name": tc.tool, "tool_input": tc.input, "cwd": tc.cwd, "agent_type": tc.agent,
			}))
			if !slices.Equal(a.Cut, tc.cut) || a.Truncated != (tc.cut != nil) {
				t.Errorf("%s: cut=%v truncated=%v", tc.name, a.Cut, a.Truncated)
			}
			if tc.cut != nil {
				zero := 0
				for _, d := range []model.Decision{
					{Choice: "allow", Held: true}, {Choice: "always", Held: true, Suggestion: &zero},
					{Choice: "answer", Held: true, Answers: map[string]string{"Q": "A"}},
				} {
					if err := h.b.Decide(a.ID, d); err != agents.ErrInvalid {
						t.Errorf("%s, %s: %v", tc.name, d.Choice, err)
					}
				}
			}
			h.b.ReleaseAll()
			c.reply(t)
		}
	})
}

// Whatever is long and wherever, a request that is cut names a part and one
// that is not names none. Each line of a diff that names a file has its word,
// also when lines were cut off.
func TestRule169Made(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	value := func() string {
		text := []string{"a", "ls", "x\u202Ey", "é🎉\u00a0", "x (new)"}[r.IntN(5)]
		if r.IntN(10) == 0 {
			return strings.Repeat(text+"y", agents.MaxShown/len(text+"y")+1)
		}
		return text
	}
	var cut, whole, fewer int
	for range 200 {
		tool := []string{toolBash, toolPatch, toolPermissions, toolStdin, "mcp__s__t", "publish"}[r.IntN(6)]
		input := map[string]any{"command": value()}
		if tool == toolPatch {
			var lines []string
			for range 1 + r.IntN(3) {
				lines = append(lines, "*** Update File: "+value(), "-a", "+"+value())
				if r.IntN(6) == 0 {
					for range agents.MaxLines {
						lines = append(lines, "+b")
					}
				}
			}
			input = patch(lines...)
		}
		if r.IntN(2) == 0 {
			input["description"] = value()
		}
		if r.IntN(10) == 0 {
			input["extra"] = value()
		}
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		a := shownFor(t, hookInput{ToolName: tool, Cwd: "/w/" + value(), AgentType: value()}, json.RawMessage(raw))
		if a.Truncated != (len(a.Cut) > 0) {
			t.Errorf("%s: truncated=%v cut=%v", tool, a.Truncated, a.Cut)
		}
		if a.Truncated != (a.Why == "") || a.Tier != model.TierHold {
			t.Errorf("%s: truncated=%v why %q tier %s", tool, a.Truncated, a.Why, a.Tier)
		}
		if a.BodyKind == model.BodyDiff && len(a.Files) != headers(a.Body) ||
			a.BodyKind != model.BodyDiff && a.Files != nil {
			t.Errorf("%s: %s body, %d lines name a file, words %q", tool, a.BodyKind, headers(a.Body), a.Files)
		}
		if a.Truncated {
			cut++
		} else {
			whole++
		}
		if tool == toolPatch && a.BodyKind == model.BodyDiff && headers(a.Body) < strings.Count(input["command"].(string), "*** Update File: ") {
			fewer++
		}
	}
	if cut < 30 || whole < 30 || fewer == 0 {
		t.Errorf("%d cut, %d whole, %d diffs that lost a name: too few of one kind", cut, whole, fewer)
	}
}

func TestWhy(t *testing.T) {
	const file = "*** Delete File: a"
	for _, tc := range []struct {
		name, tool string
		input      any
		why        string
		raw        bool
	}{
		{"a command", toolBash, map[string]any{"command": "ls"}, "codex", false},
		{"outside the sandbox", toolBash, map[string]any{"command": "ls", "sandbox_permissions": "require_escalated"}, "sandbox", false},
		{"with the network", toolBash, map[string]any{"command": "ls", "description": "network-access h"}, "network", false},
		{"a patch", toolPatch, patch(file), "codex", false},
		{"permissions", toolPermissions, map[string]any{"reason": "r"}, "codex", false},
		{"typing", toolStdin, map[string]any{"chars": "y"}, "codex", false},
		{"a service", "mcp__a__b", map[string]any{}, "codex", false},
		{"another tool", "publish", map[string]any{}, "codex", false},
		{"another field", toolBash, map[string]any{"command": "ls", "workdir": "/"}, "codex", true},
		{"no command", toolBash, map[string]any{}, "codex", true},
		{"not an object", toolBash, "ls", "codex", true},
		{"outside, with more", toolBash, map[string]any{"command": "ls", "sandbox_permissions": "require_escalated", "x": "y"}, "sandbox", true},
		{"network, with more", toolBash, map[string]any{"command": "ls", "description": "network-access h", "x": "y"}, "network", true},
		{"a broken patch", toolPatch, patch("rm -rf /"), "codex", true},
		{"a patch with more", toolPatch, map[string]any{"command": wrap(file), "workdir": "/"}, "codex", true},
		{"a command that was cut", toolBash, map[string]any{"command": long}, "", false},
	} {
		a := shownFor(t, hookInput{ToolName: tc.tool}, tc.input)
		if a.Why != tc.why || a.Raw != tc.raw || a.Tier != model.TierHold {
			t.Errorf("%s: why %q raw %v tier %s, want %q %v", tc.name, a.Why, a.Raw, a.Tier, tc.why, tc.raw)
		}
	}
}

func TestHiddenStarts(t *testing.T) {
	const (
		typed = `\u202E`
		real  = "\u202E"
		party = "🎉"
	)
	check := func(what string, a model.Approval, want map[string][]int) {
		t.Helper()
		ok := len(a.Hidden) == len(want)
		for part, at := range want {
			ok = ok && slices.Equal(a.Hidden[part], at)
		}
		if !ok {
			t.Errorf("%s: %v, want %v (body %q)", what, a.Hidden, want, a.Body)
		}
	}
	// "@ 🎉\u202E\u202E", "+\u200B", "@ a\u0009b", "@ moved to \u202E", " \u00A0":
	// the second of the first name was typed.
	a := shownFor(t, hookInput{ToolName: toolPatch, Cwd: "/" + party + real},
		patch("*** Add File: "+party+real+typed, "+\u200B", "*** Update File: a\tb", "*** Move to: "+real, " \u00a0"))
	check("a patch", a, map[string][]int{"body": {4, 24, 34, 53, 61}, "folder": {3}})
	a = shownFor(t, hookInput{ToolName: toolBash}, map[string]any{"command": typed + party + real, "description": real})
	check("a command", a, map[string][]int{"body": {8}, "reason": {0}})
	check("typed only", shownFor(t, hookInput{ToolName: toolBash}, map[string]any{"command": typed}), nil)
}

// The word for a file comes from the header of the patch, never from its name.
func TestFileWords(t *testing.T) {
	for _, tc := range []struct {
		lines []string
		want  []string
	}{
		{[]string{"*** Update File: x (new)", "+a"}, []string{""}},
		{[]string{"*** Update File: x (deleted)", "*** Move to: moved to y", "+a"}, []string{"", "moved"}},
		{[]string{"*** Add File: a", "+@ b", "*** Delete File: c"}, []string{"new", "deleted"}},
		{[]string{"rm -rf /"}, nil},
	} {
		a := shownFor(t, hookInput{ToolName: toolPatch}, patch(tc.lines...))
		if !slices.Equal(a.Files, tc.want) {
			t.Errorf("%q: %q, want %q", tc.lines, a.Files, tc.want)
		}
	}
}

// The title of a patch says how many files it changes.
func TestPatchTitle(t *testing.T) {
	for _, tc := range []struct {
		name, title string
		input       any
	}{
		{"one file", "Change a file", patch("*** Delete File: a")},
		{"one that is moved", "Change a file", patch("*** Update File: a", "*** Move to: b", "+1")},
		{"one in two parts", "Change a file", patch("*** Delete File: a", "*** Add File: a", "+1")},
		{"three", "Change 3 files", patch("*** Add File: a", "+1", "*** Update File: b", "*** Move to: c", "+1", "*** Delete File: d")},
		{"none", "Change files", patch()},
		{"not read", "Change files", patch("rm -rf /")},
		{"shown as it arrived", "Change files", map[string]any{"command": wrap("*** Delete File: a"), "x": "y"}},
	} {
		if a := shownFor(t, hookInput{ToolName: toolPatch}, tc.input); a.Title != tc.title {
			t.Errorf("%s: %q", tc.name, a.Title)
		}
	}
}
