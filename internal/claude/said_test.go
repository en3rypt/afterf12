package claude

// What a request says about itself: what was cut, why it takes a tap or a
// hold, what happens to its files and where hidden characters were written out.

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"unicode/utf16"

	agents "deck/internal/agent"
	"deck/internal/model"
)

var long = strings.Repeat("x", agents.MaxShown+1)

// consistent checks what holds for every request, whatever is in it.
func consistent(t *testing.T, what string, a model.Approval) {
	t.Helper()
	if a.Truncated != (len(a.Cut) > 0) {
		t.Errorf("%s: truncated=%v, cut=%v", what, a.Truncated, a.Cut)
	}
	order := []string{"title", "body", "reason", "folder", "session", "question", "agent", "rule"}
	at := -1
	for _, part := range a.Cut {
		if i := slices.Index(order, part); i <= at {
			t.Errorf("%s: cut=%v", what, a.Cut)
		} else {
			at = i
		}
	}
	switch a.Why {
	case "harmless", "inside":
		if a.Tier != model.TierTap {
			t.Errorf("%s: %s with tier %s", what, a.Why, a.Tier)
		}
	case "plan", "search", "":
	default:
		if a.Tier != model.TierHold {
			t.Errorf("%s: %s with tier %s", what, a.Why, a.Tier)
		}
	}
	if a.Truncated && a.Why != "" {
		t.Errorf("%s: a cut request says %q", what, a.Why)
	}
	if a.Raw && (a.BodyKind != model.BodyJSON || a.Tier != model.TierHold || a.Why != "unknown" && !a.Truncated) {
		t.Errorf("%s: raw with kind %s, tier %s, why %q", what, a.BodyKind, a.Tier, a.Why)
	}
	if a.BodyKind != model.BodyDiff && a.Files != nil {
		t.Errorf("%s: %s body with files %v", what, a.BodyKind, a.Files)
	}
	if a.BodyKind == model.BodyDiff && len(a.Files) != headers(a.Body) {
		t.Errorf("%s: files %v for %d lines", what, a.Files, headers(a.Body))
	}
	for part, starts := range a.Hidden {
		text, ok := map[string]string{"body": a.Body, "reason": a.Reason, "folder": a.Cwd}[part]
		if !ok || len(starts) == 0 || len(starts) > 200 {
			t.Errorf("%s: %d starts of %q", what, len(starts), part)
			continue
		}
		pointsAtEscapes(t, what+", "+part, text, starts)
	}
}

// pointsAtEscapes checks the starts as a page counts them, in UTF-16 units.
func pointsAtEscapes(t *testing.T, what, text string, starts []int) {
	t.Helper()
	units := utf16.Encode([]rune(text))
	last := -1
	for _, i := range starts {
		// A cut can split the last one: what is left of it is marked.
		if i <= last || i >= len(units) || units[i] != '\\' || i+1 < len(units) && units[i+1] != 'u' && units[i+1] != 'U' {
			t.Errorf("%s: no escape at %d of %d", what, i, len(units))
			return
		}
		last = i
	}
}

// A request of which any part was cut can't be allowed, and it names the part.
func TestRule169(t *testing.T) {
	bash := func(cwd, agent, command, description string) []byte {
		return with(t, "permission-bash", map[string]any{
			"cwd": cwd, "agent_type": agent,
			"tool_input": map[string]any{"command": command, "description": description},
		})
	}
	const cwd = "/Users/me/Work/web"
	rule := func(content string) []byte {
		return with(t, "permission-bash", map[string]any{
			"tool_input": map[string]any{"command": "ls \u200B"},
			"permission_suggestions": []any{map[string]any{
				"type": "addRules", "behavior": "allow", "destination": "session",
				"rules": []any{map[string]any{"toolName": "Read", "ruleContent": content}},
			}},
		})
	}
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			name string
			body []byte
			cut  []string
		}{
			{"nothing", bash(cwd, "", "ls", "List"), nil},
			{"the name of the tool", request(t, "mcp__s__"+long, map[string]any{}), []string{"title"}},
			{"the command", bash(cwd, "", long, ""), []string{"body"}},
			{"the lines of the command", bash(cwd, "", strings.Repeat("x\n", agents.MaxLines), ""), []string{"body"}},
			{"the reason", bash(cwd, "", "ls", long), []string{"reason"}},
			{"the folder", bash("/"+long+"/web", "", "ls", ""), []string{"folder"}},
			{"the project, from the folder", bash("/Users/"+long, "", "ls", ""), []string{"folder", "session"}},
			{"the agent", bash(cwd, long, "ls", ""), []string{"agent"}},
			{"a question", request(t, "AskUserQuestion", map[string]any{"questions": []any{
				map[string]any{"question": "Q", "options": []any{map[string]any{"label": long}}},
			}}), []string{"question"}},
			// A rule has a word of its own: the body under it is whole.
			{"a rule", rule("/" + long + "\u200B"), []string{"rule"}},
			{"all of a command", bash("/"+long+"/web", long, long, long), []string{"body", "reason", "folder", "agent"}},
			{"all of a tool", with(t, "permission-bash", map[string]any{
				"tool_name": "mcp__s__" + long, "agent_type": long, "cwd": "/" + long + "/web",
				"tool_input": map[string]any{"x": long}, "permission_suggestions": nil,
			}), []string{"title", "body", "folder", "agent"}},
		} {
			h := newHarness(t)
			c, a := h.holdRequest(tc.body)
			consistent(t, tc.name, a)
			if !slices.Equal(a.Cut, tc.cut) || a.Truncated != (tc.cut != nil) {
				t.Errorf("%s: cut=%v truncated=%v", tc.name, a.Cut, a.Truncated)
			}
			if tc.cut != nil {
				zero := 0
				for _, d := range []model.Decision{
					{Choice: "allow", Held: true}, {Choice: "always", Held: true, Suggestion: &zero},
					{Choice: "answer", Held: true, Answers: map[string]string{"Q": long[:agents.MaxShown]}},
				} {
					if err := h.b.Decide(a.ID, d); err != agents.ErrInvalid {
						t.Errorf("%s, %s: %v", tc.name, d.Choice, err)
					}
				}
			}
			// What is in a rule is not marked as part of the body.
			if tc.name == "a rule" && !slices.Equal(a.Hidden["body"], []int{3}) {
				t.Errorf("%s: hidden %v", tc.name, a.Hidden)
			}
			h.b.ReleaseAll()
			c.reply(t)
		}
	})
}

// Whatever is long and wherever, a request that is cut names a part and one
// that is not names none.
func TestRule169Made(t *testing.T) {
	cwd := t.TempDir()
	r := rand.New(rand.NewPCG(1, 2))
	value := func() string {
		text := []string{"a", "ls", "go test ./...", "x\u202Ey", "one\ntwo\n", "é🎉\u00a0", "", "../x", ".env"}[r.IntN(9)]
		switch r.IntN(12) {
		case 0:
			return strings.Repeat(text+"y", agents.MaxShown/len(text+"y")+1)
		case 1:
			return strings.Repeat(text+"\n", agents.MaxLines+r.IntN(2))
		}
		return text
	}
	fields := []string{"command", "description", "file_path", "old_string", "new_string", "content", "plan", "url", "query", "notebook_path", "new_source", "pattern", "path"}
	tools := []string{"Bash", "PowerShell", "Edit", "Write", "NotebookEdit", "Read", "Glob", "Grep", "WebFetch", "WebSearch", "ExitPlanMode", "Task", "mcp__s__t", "AskUserQuestion"}
	var cut, whole int
	for n := range 200 {
		tool := tools[r.IntN(len(tools))]
		in := m{}
		switch {
		case tool == "AskUserQuestion":
			in["questions"] = []any{m{"question": value() + "?", "header": value(), "options": []any{m{"label": value(), "description": value()}}}}
		default:
			names := knownFields[tool]
			if names == nil {
				names = []string{"pattern", "path"}
			}
			for _, name := range names {
				if r.IntN(8) > 0 && slices.Contains(fields, name) {
					in[name] = value()
				}
			}
			if path, ok := in["file_path"].(string); ok && r.IntN(2) == 0 {
				in["file_path"] = cwd + "/" + path
			}
			if r.IntN(15) == 0 {
				in["extra"] = value()
			}
		}
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		folder, agent, name := cwd, "", tool
		if r.IntN(10) == 0 {
			folder = cwd + "/" + value()
		}
		if r.IntN(10) == 0 {
			agent = value()
		}
		if strings.HasPrefix(tool, "mcp__") && r.IntN(5) == 0 {
			name = tool + value()
		}
		q, ok := newRequest(model.HookInput{Cwd: folder, AgentType: agent, ToolName: name, ToolInput: raw})
		if !ok {
			t.Fatalf("%d: %s not built", n, tool)
		}
		consistent(t, tool, q.Approval)
		if q.Approval.Truncated {
			cut++
		} else {
			whole++
		}
	}
	if cut < 30 || whole < 30 {
		t.Errorf("%d cut and %d whole: too few of one kind", cut, whole)
	}
	files, err := filepath.Glob(filepath.Join("..", "model", "testdata", "hooks", "permission-*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("%d fixtures, %v", len(files), err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var in model.HookInput
		if err := json.Unmarshal(data, &in); err != nil {
			t.Fatal(err)
		}
		q, ok := newRequest(in)
		if !ok {
			t.Fatalf("%s: not built", file)
		}
		consistent(t, filepath.Base(file), q.Approval)
	}
}

func TestWhy(t *testing.T) {
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "old.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	in := func(name string) string { return filepath.Join(cwd, name) }
	edit := func(path string) m { return m{"file_path": path, "old_string": "a", "new_string": "b"} }
	for _, tc := range []struct {
		tool      string
		input     m
		why, tier string
		raw       bool
	}{
		{"Bash", m{"command": "ls"}, "harmless", "tap", false},
		{"Bash", m{"command": "ls", "run_in_background": true}, "harmless", "tap", false},
		{"Bash", m{"command": "rm x"}, "listed", "hold", false},
		{"PowerShell", m{"command": "ls"}, "listed", "hold", false},
		{"Monitor", m{"command": "ls"}, "listed", "hold", false},
		{"Bash", m{"command": "ls", "dangerouslyDisableSandbox": true}, "sandbox", "hold", false},
		{"Edit", edit(in("old.txt")), "inside", "tap", false},
		{"Edit", edit("/etc/x"), "outside", "hold", false},
		{"Edit", clone(edit(in("old.txt")), "replace_all", true), "simple", "hold", false},
		{"Write", m{"file_path": in("new.txt"), "content": "c"}, "inside", "tap", false},
		{"Write", m{"file_path": "/etc/new", "content": "c"}, "outside", "hold", false},
		{"Read", m{"file_path": in("old.txt")}, "inside", "tap", false},
		{"Read", m{"file_path": "/etc/hosts"}, "outside", "hold", false},
		{"Glob", m{"pattern": "*.go"}, "inside", "tap", false},
		{"Grep", m{"path": "/etc", "pattern": "x"}, "outside", "hold", false},
		{"NotebookEdit", m{"notebook_path": in("n.ipynb"), "new_source": "s"}, "simple", "hold", false},
		{"WebFetch", m{"url": "https://example.com"}, "web", "hold", false},
		{"WebSearch", m{"query": "q"}, "search", "tap", false},
		{"mcp__a__b", m{}, "service", "hold", false},
		{"mcp__odd", m{}, "service", "hold", false},
		{"ExitPlanMode", m{"plan": "p"}, "plan", "tap", false},
		{"ExitPlanMode", m{"plan": "p", "allowedPrompts": []any{}}, "plan", "tap", false},
		{"ExitPlanMode", m{"plan": "p", "allowedPrompts": nil}, "plan", "tap", false},
		{"ExitPlanMode", m{"plan": "p", "allowedPrompts": []any{m{"tool": "Bash", "prompt": "run tests"}}}, "grants", "hold", false},
		{"AskUserQuestion", m{"questions": []any{m{"question": "Q"}}}, "", "tap", false},
		{"Task", m{"prompt": "p"}, "unknown", "hold", false},
		{"Bash", m{"command": 1}, "unknown", "hold", true},
		{"Bash", m{"description": "d"}, "unknown", "hold", true},
		{"Monitor", m{"command": []any{"ls"}}, "unknown", "hold", true},
		// Shown as it arrived.
		{"Bash", m{"command": "ls", "x": "y"}, "unknown", "hold", true},
		{"Bash", m{"command": "ls", "dangerouslyDisableSandbox": true, "x": "y"}, "unknown", "hold", true},
		{"Edit", m{"file_path": in("old.txt")}, "unknown", "hold", true},
		{"Write", m{"file_path": in("new.txt")}, "unknown", "hold", true},
		{"NotebookEdit", m{"notebook_path": in("n.ipynb"), "new_source": "s", "edit_mode": "move"}, "unknown", "hold", true},
		{"Read", m{}, "unknown", "hold", true},
		{"WebFetch", m{}, "unknown", "hold", true},
		{"WebSearch", m{"query": "q", "x": 1}, "unknown", "hold", true},
		{"ExitPlanMode", m{}, "unknown", "hold", true},
		// A request that was cut has no button, and so no reason for one.
		{"Bash", m{"command": "go test" + strings.Repeat(" a", agents.MaxShown/2)}, "", "hold", false},
	} {
		a := build(t, cwd, tc.tool, tc.input)
		consistent(t, tc.tool, a)
		if a.Why != tc.why || a.Tier != tc.tier || a.Raw != tc.raw {
			t.Errorf("%s %.80v: why %q tier %s raw %v, want %q %s %v", tc.tool, tc.input, a.Why, a.Tier, a.Raw, tc.why, tc.tier, tc.raw)
		}
	}
}

// The computer asks too when the request is held beside its own prompt.
func TestBoth(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for hold, both := range map[string]bool{model.HoldRace: true, model.HoldHandoff: false} {
			h := newHarness(t)
			h.set(hold, 1)
			c, a := h.holdRequest(fixture(t, "permission-bash"))
			if a.Both != both {
				t.Errorf("%s: both = %v", hold, a.Both)
			}
			h.b.ReleaseAll()
			c.reply(t)
		}
	})
}

// A name with a hidden character needs a hold; the same in the content does not.
func TestHiddenPath(t *testing.T) {
	cwd := t.TempDir()
	// The folder of a test can be reached through a link, and the names below
	// are shown from cwd.
	at := len("@ a")
	for what, mark := range map[string]string{"a line break": "\n", "a no-break space": "\u00a0", "a turned text": "\u202E"} {
		path := filepath.Join(cwd, "a"+mark+"b.txt")
		for tool, input := range map[string]m{
			"Edit":         {"file_path": path, "old_string": "a", "new_string": "b"},
			"Write":        {"file_path": path, "content": "c"},
			"Read":         {"file_path": path},
			"NotebookEdit": {"notebook_path": path, "new_source": "s"},
		} {
			a := build(t, cwd, tool, input)
			consistent(t, tool, a)
			want := at
			if tool == "Read" {
				want = len(cwd + "/a")
			}
			if a.Tier != "hold" || a.Why != "hidden" || !slices.Equal(a.Hidden["body"], []int{want}) {
				t.Errorf("%s, %s: tier %s why %q hidden %v, body %q", tool, what, a.Tier, a.Why, a.Hidden, a.Body)
			}
		}
		a := build(t, cwd, "Edit", m{"file_path": filepath.Join(cwd, "a"+mark+"b.txt"), "old_string": "a", "new_string": "b", "replace_all": true})
		if a.Why != "hidden" {
			t.Errorf("every match, %s: why %q", what, a.Why)
		}
		for tool, input := range map[string]m{
			"Edit":  {"file_path": filepath.Join(cwd, "ab.txt"), "old_string": "a" + mark, "new_string": "b" + mark},
			"Write": {"file_path": filepath.Join(cwd, "ab.txt"), "content": "c" + mark + "d"},
		} {
			if a := build(t, cwd, tool, input); a.Tier != "tap" || a.Why != "inside" {
				t.Errorf("%s with %s in the content: tier %s why %q", tool, what, a.Tier, a.Why)
			}
		}
	}
}

func TestHiddenStarts(t *testing.T) {
	const (
		typed = `\u202E` // six letters that stand in the file
		real  = "\u202E" // one hidden character
		party = "🎉"      // two units in UTF-16
	)
	starts := func(what string, a model.Approval, want map[string][]int) {
		t.Helper()
		consistent(t, what, a)
		ok := len(a.Hidden) == len(want)
		for part, at := range want {
			ok = ok && slices.Equal(a.Hidden[part], at)
		}
		if !ok {
			t.Errorf("%s: %v, want %v (body %.60q)", what, a.Hidden, want, a.Body)
		}
	}
	a := build(t, "/w/"+party+real, "Bash", m{"command": "echo " + party + " " + typed + " " + real, "description": typed + real + party + "\x00\U000E0041"})
	starts("a command", a, map[string][]int{"body": {15}, "folder": {5}, "reason": {6, 14, 20}})

	starts("nothing hidden", build(t, "/w", "Bash", m{"command": "a\tb\n" + typed, "description": typed}), nil)

	a = build(t, "/w", "Edit", m{"file_path": "/w/" + party + real + typed, "old_string": party + real, "new_string": typed + "\u200B"})
	// "@ 🎉\u202E\u202E", "-🎉\u202E", "+\u202E\u200B": the second of the name
	// was typed, and so was the first of the new line.
	starts("a diff", a, map[string][]int{"body": {4, 20, 34}})

	a = build(t, "/w", "NotebookEdit", m{"notebook_path": "/w/" + real, "new_source": real, "cell_id": "a\nb"})
	// "@ \u202E", " cell a\u000Ab", "+\u202E"
	starts("a notebook", a, map[string][]int{"body": {2, 16, 25}})

	starts("a page", build(t, "/w", "WebFetch", m{"url": "https://x/" + real + "\n"}), map[string][]int{"body": {10, 16}})
	starts("a tool of a service", build(t, "/w", "mcp__a__b", m{"x": party + real + typed}), map[string][]int{"body": {12}})
	starts("a plan", build(t, "/w", "ExitPlanMode", m{"plan": real}), map[string][]int{"body": {0}})

	// At most 200 for each part, the first ones.
	a = build(t, "/w", "Bash", m{"command": strings.Repeat(real, 300), "description": strings.Repeat(real, 201)})
	if n, r := len(a.Hidden["body"]), len(a.Hidden["reason"]); n != 200 || r != 200 || a.Hidden["body"][199] != 199*6 {
		t.Errorf("%d and %d starts", n, r)
	}

	// What is behind a cut is dropped, and an escape that a cut splits is marked
	// where what is left of it begins.
	for _, room := range []int{0, 1, 3, 5, 6, 7} {
		a = build(t, "/w", "Bash", m{"command": real + strings.Repeat("x", agents.MaxShown-6-room) + real + real})
		consistent(t, "a cut", a)
		want := []int{0}
		if room > 0 {
			want = append(want, agents.MaxShown-room)
		}
		if room > 6 {
			want = append(want, agents.MaxShown-room+6)
		}
		if !slices.Equal(a.Hidden["body"], want) {
			t.Errorf("room for %d: %v, want %v", room, a.Hidden["body"], want)
		}
	}
	a = build(t, "/w", "Bash", m{"command": strings.Repeat("x\n", agents.MaxLines) + real})
	if len(a.Hidden) != 0 || !a.Truncated {
		t.Errorf("behind the last line: %v", a.Hidden)
	}
}

// The word for a file is what happens to it, never what its name says.
func TestFileWords(t *testing.T) {
	cwd := t.TempDir()
	for _, name := range []string{"old.txt", "x (new)"} {
		if err := os.WriteFile(filepath.Join(cwd, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	in := func(name string) string { return filepath.Join(cwd, name) }
	for _, tc := range []struct {
		tool  string
		input m
		want  []string
	}{
		{"Edit", m{"file_path": in("old.txt"), "old_string": "a", "new_string": "b"}, []string{""}},
		{"Edit", m{"file_path": in("x (new)"), "old_string": "a", "new_string": "b"}, []string{""}},
		{"Write", m{"file_path": in("new.txt"), "content": "a\n@ b"}, []string{"new"}},
		{"Write", m{"file_path": in("old.txt"), "content": ""}, []string{"replaced"}},
		{"NotebookEdit", m{"notebook_path": in("n.ipynb"), "new_source": "s", "cell_id": "c"}, []string{""}},
		{"Write", m{"file_path": in("old.txt"), "content": "c", "x": 1}, nil},
		{"Edit", m{"file_path": in("old.txt")}, nil},
		{"Read", m{"file_path": in("old.txt")}, nil},
		{"Bash", m{"command": "@ x"}, nil},
	} {
		a := build(t, cwd, tc.tool, tc.input)
		consistent(t, tc.tool, a)
		if !slices.Equal(a.Files, tc.want) {
			t.Errorf("%s %v: files %q, want %q", tc.tool, tc.input, a.Files, tc.want)
		}
	}
}

// Why never says what is not so: "outside" only where the path, followed through
// its links, lies outside the session's folder. Every other cause has a word of
// its own, and each still needs a hold.
func TestWhyPlace(t *testing.T) {
	root := t.TempDir()
	cwd, outside := filepath.Join(root, "work"), filepath.Join(root, "outside")
	linkTree(t, root)
	in := func(name string) string { return cwd + "/" + name }
	for _, tc := range []struct{ cwd, path, why string }{
		{cwd, in("src/a.go"), "inside"},
		{cwd, filepath.Join(root, "linked", "a.go"), "inside"},
		{cwd, filepath.Join(outside, "a.go"), "outside"},
		{cwd, root, "outside"},
		{cwd, cwd + "-other/a.go", "outside"},
		{cwd, in("../outside/secret"), "outside"},
		{cwd, filepath.Join(outside, ".env"), "outside"},
		{cwd, in("out"), "link"},
		{cwd, in("out/a.go"), "link"},
		{cwd, in("out/new/a.go"), "link"},
		{cwd, in("outfile"), "link"},
		{cwd, "outfile", "link"},
		{cwd, in("broken"), "link"},
		{cwd, in("broken/a.go"), "link"},
		{cwd, in(".env"), "dotfile"},
		{cwd, in(".git/config"), "dotfile"},
		{cwd, in("src/.hidden/a"), "dotfile"},
		{cwd, in("hidden/config"), "dotfile"}, // a link to .git
		{cwd, in(".alias/a.go"), "dotfile"},
		{cwd, in("envlink"), "dotfile"}, // a link to .env
		// None of these leads out, and none of them is a hidden file.
		{cwd, in("src/../a.go"), "unchecked"},
		{cwd, in("dangling"), "unchecked"},
		{cwd, in("outfile/x"), "unchecked"},
		{cwd, "", "unchecked"},
		{"", in("a.go"), "unchecked"},
		{"relative", "a.go", "unchecked"},
	} {
		for tool, input := range map[string]m{
			"Edit":  {"file_path": tc.path, "old_string": "a", "new_string": "b"},
			"Write": {"file_path": tc.path, "content": "c"},
			"Read":  {"file_path": tc.path},
			"Grep":  {"path": tc.path, "pattern": "x"},
		} {
			want, tier := tc.why, model.TierHold
			if want == "inside" {
				tier = model.TierTap
			}
			// A search through a hidden folder reads what is hidden.
			if tool == "Grep" && want == "dotfile" {
				want = "secret"
			}
			a := build(t, tc.cwd, tool, input)
			consistent(t, tool, a)
			if a.Why != want || a.Tier != tier || a.Raw {
				t.Errorf("%s cwd=%q path=%q: why %q tier %s raw %v, want %q", tool, tc.cwd, tc.path, a.Why, a.Tier, a.Raw, want)
			}
		}
	}
	for _, tc := range []struct{ pattern, why string }{
		{"*.go", "inside"},
		{".env", "secret"},
		{".*", "secret"},
		{"{.env,a}", "secret"},
		{"a/.git/*", "secret"},
		{"/etc/*", "unchecked"},
		{"../*", "unchecked"},
		{"[.]env", "unchecked"},
		{"~/*", "unchecked"},
		{"", "unchecked"},
	} {
		for tool, input := range map[string]m{"Glob": {"pattern": tc.pattern}, "Grep": {"pattern": "x", "glob": tc.pattern}} {
			tier := model.TierHold
			if tc.why == "inside" {
				tier = model.TierTap
			}
			if a := build(t, cwd, tool, input); a.Why != tc.why || a.Tier != tier || a.Raw {
				t.Errorf("%s %q: why %q tier %s raw %v, want %q", tool, tc.pattern, a.Why, a.Tier, a.Raw, tc.why)
			}
		}
	}
	// A folder outside says more than what is searched for there.
	if a := build(t, cwd, "Glob", m{"path": outside, "pattern": ".env"}); a.Why != "outside" {
		t.Errorf("a hidden file outside: %q", a.Why)
	}
}

// Approving a plan that asks to be allowed something afterwards passes that on,
// so it needs a hold. To send it back takes none.
func TestPlanGrants(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		plan := m{"plan": "p", "allowedPrompts": []any{m{"tool": "Bash", "prompt": "run tests"}}}
		c, a := h.holdRequest(request(t, "ExitPlanMode", plan))
		if a.Kind != model.KindPlan || a.Tier != model.TierHold || a.Why != "grants" {
			t.Fatalf("%+v", a)
		}
		if err := h.b.Decide(a.ID, model.Decision{Choice: "allow"}); err != agents.ErrHold {
			t.Errorf("without a hold: %v", err)
		}
		if err := h.b.Decide(a.ID, model.Decision{Choice: "allow", Held: true}); err != nil {
			t.Errorf("held: %v", err)
		}
		c.reply(t)

		c, a = h.holdRequest(request(t, "ExitPlanMode", plan))
		if err := h.b.Decide(a.ID, model.Decision{Choice: "deny"}); err != nil {
			t.Errorf("sent back: %v", err)
		}
		c.reply(t)
	})
}
