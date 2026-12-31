package web

import (
	"regexp"
	"strings"
	"testing"
)

// Every type of step has a picture of its own on its row, and a test run says
// in a word what it made of a step, not only with a colour.
func TestMacroPictures(t *testing.T) {
	src := readFile(t, "admin/macros.js")
	part := func(start, end string) string {
		t.Helper()
		_, rest, found := strings.Cut(src, start)
		block, _, closed := strings.Cut(rest, end)
		if !found || !closed {
			t.Fatalf("macros.js: %q not found", start)
		}
		return block
	}

	// One entry to a line, as name: value, with or without quotes.
	entry := regexp.MustCompile(`(?m)^\s*'?([a-z]+(?:\.[a-z]+)?)'?:\s*(?:'([a-z-]+)'|\[)`)
	types := entry.FindAllStringSubmatch(part("const TYPES = {", "\n};"), -1)
	if len(types) == 0 {
		t.Fatal("TYPES has no entries")
	}
	pictures := map[string]string{}
	for _, m := range entry.FindAllStringSubmatch(part("const PICTURES = {", "\n};"), -1) {
		pictures[m[1]] = m[2]
	}
	icons := readFile(t, "admin/icons.js")
	for _, m := range types {
		name := pictures[m[1]]
		if name == "" {
			t.Errorf("the step type %s has no picture", m[1])
		} else if !regexp.MustCompile(`(?m)^\s*` + name + `:\s*\[`).MatchString(icons) {
			t.Errorf("the picture %q of the step type %s is not in icons.js", name, m[1])
		}
	}

	paint := part("function paint() {", "\n  }\n")
	for _, word := range []string{"'Passed'", "'Failed'", "'Running'"} {
		if !strings.Contains(paint, word) {
			t.Errorf("paint does not have the word %s", word)
		}
	}
}

// The three kinds of step that have no time limit are those that the program
// runs without one or at once: a pause, Copy text and System control.
func TestStepsWithoutLimit(t *testing.T) {
	src := readFile(t, "admin/steps.js")
	if !strings.Contains(src, "const NO_LIMIT = ['delay', 'clipboard.set', 'system'];") {
		t.Error("steps.js: the kinds without a time limit are not delay, clipboard.set and system")
	}
}

// macroFunction is the text of a function of the page, from its head to its end.
func macroFunction(t *testing.T, head string) string {
	t.Helper()
	_, rest, found := strings.Cut(readFile(t, "admin/macros.js"), head)
	body, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatalf("macros.js: %q not found", head)
	}
	return body
}

// A copy of a macro that is switched off is switched off: the whole of it is
// copied, and nothing is said about off.
func TestMacroCopiesOff(t *testing.T) {
	body := macroFunction(t, "function duplicate(macro) {")
	if !strings.Contains(body, "structuredClone(macro)") {
		t.Error("duplicate does not copy the whole macro")
	}
	if regexp.MustCompile(`\boff\b`).MatchString(body) {
		t.Error("duplicate touches off")
	}
}

// A copy of something that is off is off (the rule's half for macros).
func TestRule130Macros(t *testing.T) {
	src := readFile(t, "admin/macros.js")
	if regexp.MustCompile(`delete\s+\w+\.off\b|\.off\s*=[^=]`).MatchString(src) {
		t.Error("macros.js changes off")
	}
}

// A macro is in use when any key runs it, with or without a label, and every
// step that goes is said with the way back.
func TestMacroRemovals(t *testing.T) {
	src := readFile(t, "admin/macros.js")
	_, rest, found := strings.Cut(src, "const usersOf = (macro) =>")
	body, _, closed := strings.Cut(rest, ";\n")
	if !found || !closed {
		t.Fatal("usersOf not found")
	}
	if !strings.Contains(body, "key.action.macro === macro.id") || strings.Contains(body, "label") {
		t.Error("usersOf does not count every key that runs the macro")
	}
	for _, head := range []string{"function remove(macro) {", "function removeStep(macro, step) {"} {
		if body := macroFunction(t, head); !strings.Contains(body, "done.say(") || !strings.Contains(body, "travel(past, future)") {
			t.Errorf("%s does not say what was done with Undo", head)
		}
	}
}
