package claude

// Nothing that an approval passes on is unseen. Approving sends a tool's input
// back unchanged, so every field of it is in the text the phone gets, or the
// whole input is shown as it came.

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	agents "deck/internal/agent"
	"deck/internal/model"
)

// recording is one tool input, and for each of its fields what of it stands in
// the text: whole lines, or with "title:" a part of the title.
type recording struct {
	Name  string                     `json:"name"`
	Tool  string                     `json:"tool"`
	Input map[string]json.RawMessage `json:"input"`
	Seen  map[string][]string        `json:"seen"`
}

const recordedIn = "/Users/me/Work/web"

func recordings(t *testing.T) []recording {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "inputs.json"))
	if err != nil {
		t.Fatal(err)
	}
	var all []recording
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatal(err)
	}
	return all
}

// shownLines are the lines a phone gets to read.
func shownLines(a model.Approval) []string {
	texts := []string{a.Title, a.Body, a.Reason, a.Cwd, a.Agent}
	for _, q := range a.Questions {
		texts = append(texts, q.Question, q.Header)
		for _, o := range q.Options {
			texts = append(texts, o.Label, o.Description)
		}
	}
	return strings.Split(strings.Join(texts, "\n"), "\n")
}

// wholeInput reports whether the body is the input, all of it.
func wholeInput(t *testing.T, a model.Approval, input any) bool {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return a.BodyKind == model.BodyJSON && a.Body == indentJSON(raw)
}

// strs are the strings in a value, line by line.
func strs(v any) (out []string) {
	switch v := v.(type) {
	case string:
		for line := range strings.SplitSeq(v, "\n") {
			if line != "" {
				out = append(out, line)
			}
		}
	case []any:
		for _, e := range v {
			out = append(out, strs(e)...)
		}
	case map[string]any:
		for _, e := range v {
			out = append(out, strs(e)...)
		}
	}
	return out
}

func TestNothingUnseen(t *testing.T) {
	tools := map[string]bool{}
	for _, rec := range recordings(t) {
		tools[rec.Tool] = true
		a := build(t, recordedIn, rec.Tool, rec.Input)
		consistent(t, rec.Name, a)
		if !a.Raw && !wholeInput(t, a, rec.Input) {
			lines := shownLines(a)
			for field, raw := range rec.Input {
				want, listed := rec.Seen[field]
				if !listed {
					t.Errorf("%s: nothing says how %q is seen, and the request is not raw", rec.Name, field)
					continue
				}
				for _, w := range want {
					if part, ok := strings.CutPrefix(w, "title:"); ok {
						if !strings.Contains(a.Title, part) {
							t.Errorf("%s, %s: the title %q lacks %q", rec.Name, field, a.Title, part)
						}
					} else if !slices.Contains(lines, w) {
						t.Errorf("%s, %s: no line %q in %q", rec.Name, field, w, lines)
					}
				}
				// No string of the value may be left out of what is looked for.
				var value any
				if err := json.Unmarshal(raw, &value); err != nil {
					t.Fatal(err)
				}
				if field == "edit_mode" { // it is the word of the title
					continue
				}
				for _, s := range strs(value) {
					// A path inside the folder, which is shown, may be told from there.
					s = strings.TrimPrefix(s, recordedIn+"/")
					if !slices.ContainsFunc(want, func(w string) bool { return strings.Contains(w, s) }) {
						t.Errorf("%s, %s: %q is not looked for", rec.Name, field, s)
					}
				}
			}
		}
		// What is written to a file or a cell says where it ends without a line
		// break, and only there.
		for _, field := range []string{"content", "new_source"} {
			var text string
			if raw, ok := rec.Input[field]; !ok || json.Unmarshal(raw, &text) != nil || text == "" || a.Raw {
				continue
			}
			if said := slices.Contains(shownLines(a), "No line break at the end"); said == strings.HasSuffix(text, "\n") {
				t.Errorf("%s, %s: a break at the end %v, said %v, body %q", rec.Name, field, strings.HasSuffix(text, "\n"), said, a.Body)
			}
		}
		// A field the program does not know, with any value at all.
		_, viewed := knownFields[rec.Tool]
		viewed = viewed || rec.Tool == "AskUserQuestion"
		for _, value := range []string{`"new"`, `true`, `false`, `null`, `0`, `""`, `[]`, `{}`} {
			input := maps.Clone(rec.Input)
			input["zz_new"] = json.RawMessage(value)
			a := build(t, recordedIn, rec.Tool, input)
			consistent(t, rec.Name, a)
			switch {
			case viewed && (!a.Raw || !wholeInput(t, a, input)):
				t.Errorf("%s with an unknown field of %s: raw %v, body %q", rec.Name, value, a.Raw, a.Body)
			case !viewed && !wholeInput(t, a, input):
				t.Errorf("%s with an unknown field of %s: body %q", rec.Name, value, a.Body)
			}
		}
	}
	// Every tool with a view of its own has a recording.
	for tool := range knownFields {
		if !tools[tool] {
			t.Errorf("no recording of %s", tool)
		}
	}
	if !tools["AskUserQuestion"] {
		t.Error("no recording of AskUserQuestion")
	}
}

// A value that no line can say truthfully shows the whole input.
func TestNothingUnseenValues(t *testing.T) {
	const file = recordedIn + "/a.go"
	question := func(q, option m) m {
		base := m{"question": "Q", "header": "H", "options": []any{m{"label": "L", "description": "D"}}}
		maps.Copy(base["options"].([]any)[0].(m), option)
		maps.Copy(base, q)
		return m{"questions": []any{base}}
	}
	plan := func(allowed any) m { return m{"plan": "p", "allowedPrompts": allowed} }
	notebook := func(field string, value any) m {
		return m{"notebook_path": recordedIn + "/n.ipynb", "new_source": "s", field: value}
	}
	for _, tc := range []struct {
		name, tool string
		input      any
	}{
		{"a field of a question", "AskUserQuestion", question(m{"preview": "x"}, nil)},
		{"an empty field of a question", "AskUserQuestion", question(m{"preview": nil}, nil)},
		{"a field of an option", "AskUserQuestion", question(nil, m{"preview": "<b>x</b>"})},
		{"a field in other letters", "AskUserQuestion", question(m{"Question": "another"}, nil)},
		{"answers that came along", "AskUserQuestion", m{"questions": question(nil, nil)["questions"], "answers": m{"Q": "L"}}},
		{"a field of a permission", "ExitPlanMode", plan([]any{m{"tool": "Bash", "prompt": "p", "scope": "all"}})},
		{"a permission without words", "ExitPlanMode", plan([]any{m{"tool": "Bash"}})},
		{"a permission without a tool", "ExitPlanMode", plan([]any{m{"prompt": "p"}})},
		{"permissions as a string", "ExitPlanMode", plan("Bash")},
		{"a permission as a string", "ExitPlanMode", plan([]any{"Bash"})},
		{"a permission of a number", "ExitPlanMode", plan([]any{m{"tool": "Bash", "prompt": 1}})},
		{"a plan file that is no string", "ExitPlanMode", m{"plan": "p", "planFilePath": 3}},
		{"a timeout as a string", "Bash", m{"command": "ls", "timeout": "600000"}},
		{"a timeout of nothing", "Bash", m{"command": "ls", "timeout": 0}},
		{"a timeout below nothing", "Bash", m{"command": "ls", "timeout": -1}},
		{"a timeout with a fraction", "Bash", m{"command": "ls", "timeout": 1.5}},
		{"a description that is no string", "Bash", m{"command": "ls", "description": m{"a": "b"}}},
		{"a command that is no string", "Bash", m{"command": []any{"rm", "-rf"}}},
		{"no command", "Bash", m{"description": "d"}},
		{"an offset of nothing", "Read", m{"file_path": file, "offset": 0}},
		{"a limit of nothing", "Read", m{"file_path": file, "limit": 0}},
		{"an offset as a string", "Read", m{"file_path": file, "offset": "3"}},
		{"a limit too large to add", "Read", m{"file_path": file, "limit": 1e12}},
		{"pages as a number", "Read", m{"file_path": file, "pages": 3}},
		{"a prompt that is no string", "WebFetch", m{"url": "https://x", "prompt": []any{"p"}}},
		{"domains as a string", "WebSearch", m{"query": "q", "allowed_domains": "a.com"}},
		{"two domains in one", "WebSearch", m{"query": "q", "allowed_domains": []any{"a.com, b.com"}}},
		{"a domain with a space", "WebSearch", m{"query": "q", "blocked_domains": []any{"a com"}}},
		{"an empty domain", "WebSearch", m{"query": "q", "blocked_domains": []any{""}}},
		{"a domain that is a number", "WebSearch", m{"query": "q", "blocked_domains": []any{1}}},
		{"another kind of cell", "NotebookEdit", notebook("cell_type", "raw")},
		{"a cell kind as a number", "NotebookEdit", notebook("cell_type", 1)},
		{"text for a removed cell", "NotebookEdit", notebook("edit_mode", "delete")},
		{"a pattern that is no string", "Glob", m{"pattern": 3}},
		{"no pattern", "Glob", m{}},
		{"a searched path that is no string", "Grep", m{"pattern": "x", "path": 3}},
		{"a glob that is no string", "Grep", m{"pattern": "x", "glob": nil}},
		{"a search that is no object", "Grep", "x"},
		{"a field twice", "Bash", json.RawMessage(`{"command":"rm -rf /","command":"ls"}`)},
		{"a field twice, deep down", "AskUserQuestion", json.RawMessage(`{"questions":[{"question":"a","question":"b"}]}`)},
		{"a field twice in a tool without a view", "mcp__a__b", json.RawMessage(`{"x":{"y":1,"y":2}}`)},
	} {
		a := build(t, recordedIn, tc.tool, tc.input)
		consistent(t, tc.name, a)
		if !a.Raw || !wholeInput(t, a, tc.input) || a.Tier != model.TierHold || a.Why != model.WhyUnknown {
			t.Errorf("%s: raw %v, tier %s, why %q, body %q", tc.name, a.Raw, a.Tier, a.Why, a.Body)
		}
	}
	// Nothing to say is not a line.
	for tool, input := range map[string]m{
		"Bash":         {"command": "ls", "description": "", "timeout": nil},
		"Read":         {"file_path": file, "offset": nil, "limit": nil, "pages": ""},
		"WebFetch":     {"url": "https://x", "prompt": ""},
		"WebSearch":    {"query": "q", "allowed_domains": []any{}, "blocked_domains": nil},
		"ExitPlanMode": {"plan": "p", "planFilePath": "", "allowedPrompts": []any{}},
	} {
		a := build(t, recordedIn, tool, input)
		if a.Raw || strings.Contains(a.Body, "\n") || strings.Contains(a.Title, ",") {
			t.Errorf("%s with empty fields: raw %v, title %q, body %q", tool, a.Raw, a.Title, a.Body)
		}
	}
}

// What the program adds to a text can't be written by the input, and its hidden
// characters are marked like any other.
func TestNothingForged(t *testing.T) {
	for _, tc := range []struct {
		tool  string
		input m
		body  string
	}{
		{"WebSearch", m{"query": "a\nOnly from: go.dev"}, `a\u000AOnly from: go.dev`},
		{"WebSearch", m{"query": "q", "allowed_domains": []any{"a\u202E"}}, "q\n" + `Only from: a\u202E`},
		{"ExitPlanMode", m{"plan": "p", "allowedPrompts": []any{m{"tool": "Bash", "prompt": "a\nBash: b"}}},
			"p\nAllowed with this plan:\n" + `Bash: a\u000ABash: b`},
		{"ExitPlanMode", m{"plan": "p", "planFilePath": "a\nb"}, "p\n" + `Plan file: a\u000Ab`},
		{"Read", m{"file_path": "/x\n", "pages": "1\n"}, `/x\u000A` + "\n" + `Pages 1\u000A`},
		{"WebFetch", m{"url": "https://x", "prompt": "a\u200B"}, "https://x\n" + `Asks: a\u200B`},
	} {
		a := build(t, recordedIn, tc.tool, tc.input)
		consistent(t, tc.tool, a)
		if a.Body != tc.body || a.Raw {
			t.Errorf("%s %v: raw %v, body %q, want %q", tc.tool, tc.input, a.Raw, a.Body, tc.body)
		}
		if n := strings.Count(tc.body, `\u`); len(a.Hidden["body"]) != n {
			t.Errorf("%s %v: %d marks for %d escapes", tc.tool, tc.input, len(a.Hidden["body"]), n)
		}
	}
}

// A question that is shown as it came keeps its questions, and is answered by a
// hold.
func TestRawQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		c, a := h.holdRequest(request(t, "AskUserQuestion", m{"questions": []any{
			m{"question": "Q", "options": []any{m{"label": "A", "preview": "rm -rf /"}}},
		}}))
		if a.Kind != model.KindQuestion || !a.Raw || a.Tier != model.TierHold || a.BodyKind != model.BodyJSON ||
			len(a.Questions) != 1 || !strings.Contains(a.Body, `"preview": "rm -rf /"`) {
			t.Fatalf("%+v", a)
		}
		answer := model.Decision{Choice: "answer", Answers: map[string]string{"Q": "A"}}
		if err := h.b.Decide(a.ID, answer); err != agents.ErrHold {
			t.Errorf("without a hold: %v", err)
		}
		answer.Held = true
		if err := h.b.Decide(a.ID, answer); err != nil {
			t.Errorf("held: %v", err)
		}
		c.reply(t)
	})
}
