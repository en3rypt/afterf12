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
