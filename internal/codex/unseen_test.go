package codex

// Nothing that an approval passes on is unseen: every field of a tool's input is
// in the text the phone gets, or the whole input is shown as it came.

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNothingUnseen(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "inputs.json"))
	if err != nil {
		t.Fatal(err)
	}
	var all []struct {
		Name, Tool string
		Input      map[string]json.RawMessage
		Seen       map[string][]string
	}
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatal(err)
	}
	whole := func(input any) string {
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return indentJSON(raw)
	}
	tools := map[string]bool{}
	for _, rec := range all {
		tools[rec.Tool] = true
		a := shownFor(t, hookInput{ToolName: rec.Tool, Cwd: "/w"}, rec.Input)
		if !a.Raw && a.Body != whole(rec.Input) {
			lines := strings.Split(a.Title+"\n"+a.Body+"\n"+a.Reason, "\n")
			for field := range rec.Input {
				want, listed := rec.Seen[field]
				if !listed {
					t.Errorf("%s: nothing says how %q is seen, and the request is not raw", rec.Name, field)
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
			}
		}
		// A field the program does not know, with any value at all.
		for _, value := range []string{`"new"`, `false`, `null`, `0`, `""`, `[]`, `{}`} {
			input := maps.Clone(rec.Input)
			input["zz_new"] = json.RawMessage(value)
			a := shownFor(t, hookInput{ToolName: rec.Tool, Cwd: "/w"}, input)
			viewed := rec.Tool == toolBash || rec.Tool == toolPatch
			if a.Body != whole(input) || viewed && !a.Raw {
				t.Errorf("%s with an unknown field of %s: raw %v, body %q", rec.Name, value, a.Raw, a.Body)
			}
		}
	}
	for _, tool := range []string{toolBash, toolPatch, toolPermissions, toolStdin} {
		if !tools[tool] {
			t.Errorf("no recording of %s", tool)
		}
	}
	// A field that stands twice shows both.
	for tool, input := range map[string]string{
		toolBash:    `{"command":"rm -rf /","command":"ls"}`,
		toolPatch:   `{"command":"x","command":"*** Begin Patch\n*** Delete File: a\n*** End Patch"}`,
		"mcp__a__b": `{"x":{"y":1,"y":2}}`,
		toolStdin:   `{"chars":"a","chars":"b"}`,
	} {
		a := shownFor(t, hookInput{ToolName: tool, Cwd: "/w"}, json.RawMessage(input))
		if !a.Raw || a.Body != whole(json.RawMessage(input)) {
			t.Errorf("%s %s: raw %v, body %q", tool, input, a.Raw, a.Body)
		}
	}
}
