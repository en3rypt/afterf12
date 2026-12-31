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

	state := part("function stepState(test, i) {", "\n}\n")
	for _, word := range []string{"'Passed'", "'Failed'", "'Running'", "'Stopped'", "'Waiting'", "'Not run'", "'Skipped'"} {
		if !strings.Contains(state, word) {
			t.Errorf("stepState does not have the word %s", word)
		}
	}
	if !strings.Contains(state, "'its port was open already'") {
		t.Error("a skipped step does not say why")
	}
}

// A test run says how long each step took, how long the run took up to where it
// failed, and under a failed step what the program said and what a command that
// was left running printed last. None of the times is read out again and again:
// the announced line has no time that still goes on.
func TestMacroTimeAndCause(t *testing.T) {
	src := readFile(t, "admin/macros.js")
	for _, want := range []string{
		"`${(tenths / 10).toFixed(1)} s`",
		"padStart(2, '0')",
		"`Failed at step ${at} of ${of},`",
		"` after ${spent(",
		"`The last lines from step ${why.from}, which was left running:`",
		"class: 'code wrap'",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("macros.js does not have %s", want)
		}
	}
	last := macroFunction(t, "function paintLast(macro, test) {")
	if !strings.Contains(last, "const all = state === 'passed' || state === 'failed' ?") {
		t.Error("the announced line may be rebuilt while the run goes on")
	}
	if !strings.Contains(last, "result.classList.toggle('m-heard'") {
		t.Error("the error that stands under its step is not kept for a screen reader")
	}
}

// Of what a command printed before a wait failed, the last line is the error
// and is drawn in red.
func TestMacroErrorLine(t *testing.T) {
	cause := macroFunction(t, "function paintCause(item, why) {")
	if !strings.Contains(cause, "class: 'm-err'") || !strings.Contains(cause, "why.lines.at(-1)") {
		t.Error("macros.js does not mark the last printed line")
	}
	// The line that says how the run went has the class m-last and its box.
	if strings.Contains(cause, "m-last") {
		t.Error("macros.js gives a printed line the look of the result")
	}
	marked := false
	for _, rule := range cssFile(t, "admin/macros.css") {
		if rule.selector == ".m-why .m-err" {
			for _, decl := range rule.decls {
				marked = marked || decl == [2]string{"color", "var(--e-bad-ink)"}
			}
		}
	}
	if !marked {
		t.Error("macros.css does not draw the last printed line in red")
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
