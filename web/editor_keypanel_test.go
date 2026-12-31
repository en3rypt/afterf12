package web

import (
	"regexp"
	"strings"
	"testing"
)

// What a key needs is true, false or not known (null). Not known is never said
// to be missing, and the panel shows it as such.
func TestNeedsHonest(t *testing.T) {
	needs := readFile(t, "admin/needs.js")
	for _, want := range []string{
		"facts.input ? facts.input.allowed : null",
		"facts.claude ? facts.claude.follow : null",
		"if (!devices) return [row(null, all)];",
		"known ? false : null",
		"row(facts.encrypted,",
	} {
		if !strings.Contains(needs, want) {
			t.Errorf("needs.js does not have %q", want)
		}
	}
	for _, other := range []string{"!!", "Boolean(", "?? false", "|| false"} {
		if strings.Contains(needs, other) {
			t.Errorf("needs.js has %q, which makes not known into no", other)
		}
	}
	panel := readFile(t, "admin/keypanel.js")
	if !strings.Contains(panel, "null: ['help', 'unknown', '']") {
		t.Error("keypanel.js does not show what is not known with its own picture")
	}
}

// Every kind of key has a sentence on what it does, or is named as one without.
func TestKeySentences(t *testing.T) {
	block := func(file, open, end string) string {
		_, rest, found := strings.Cut(readFile(t, file), open)
		body, _, closed := strings.Cut(rest, end)
		if !found || !closed {
			t.Fatalf("%s has no %q", file, open)
		}
		return body
	}
	name := regexp.MustCompile(`(?m)^  '?([a-z]+(?:\.[a-z]+)?)'?:`)
	has := map[string]bool{}
	for _, m := range name.FindAllStringSubmatch(block("admin/keypanel.js", "const DOES = {", "\n};"), -1) {
		has[m[1]] = true
	}
	without := block("admin/keypanel.js", "const NO_SENTENCE = [", "];")
	types := name.FindAllStringSubmatch(block("admin/kinds.js", "export const TYPES = {", "\n};"), -1)
	if len(types) == 0 {
		t.Fatal("no types in kinds.js")
	}
	for _, m := range types {
		if !has[m[1]] && !strings.Contains(without, "'"+m[1]+"'") {
			t.Errorf("keypanel.js says nothing about what %s does", m[1])
		}
	}
}
