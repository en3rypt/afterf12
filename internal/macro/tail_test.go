package macro

import (
	"slices"
	"strings"
	"testing"
)

func TestCleaner(t *testing.T) {
	for in, want := range map[string][]string{
		"":                          nil,
		"one\ntwo":                  {"one", "two"},
		"one\n\ntwo\n":              {"one", "", "two"},
		"a\tb\r\n":                  {"a\tb"},
		"a\x00\x07\x08\x7f\u009bb":  {"ab"},
		"\x1b[38;5;196mred\x1b[0m":  {"red"},
		"\x1b[?25lhidden\x1b[2K":    {"hidden"},
		"\x1b(Bplain\x1b7\x1b=":     {"plain"},
		"\x1b]8;;http://x\x07link":  {"link"},
		"\x1b]0;title\x1b\\after":   {"after"},
		"\x1b]0;title\x1b[1mbold":   {"bold"},
		"\x1b]0;never ends\nnext":   {"", "next"},
		"é😀 \u202e":                 {"é😀 \u202e"},
		"bad \xff byte":             {"bad \ufffd byte"},
		"cut off \xc3":              {"cut off \ufffd"},
		strings.Repeat("é", 501):    {strings.Repeat("é", 500)},
		strings.Repeat("x", 100000): {strings.Repeat("x", 500)},
	} {
		// In one piece and byte by byte.
		for _, size := range []int{len(in) + 1, 1} {
			out := &ring{}
			c := &cleaner{out: out}
			for rest := []byte(in); len(rest) > 0; {
				n := min(size, len(rest))
				if got, err := c.Write(rest[:n]); got != n || err != nil {
					t.Fatalf("Write = %d, %v", got, err)
				}
				rest = rest[n:]
			}
			c.flush()
			if got := out.last(tailLines); !slices.Equal(got, want) {
				t.Errorf("%.40q in pieces of %d: %.80q, want %.80q", in, size, got, want)
			}
		}
	}
}

func TestRingKeepsTheLast(t *testing.T) {
	r := &ring{}
	for i := range 1000 {
		r.push(strings.Repeat("a", i%3))
	}
	r.push("last")
	if lines := r.last(1000); len(lines) != 200 || lines[199] != "last" {
		t.Errorf("%d lines", len(lines))
	}
	if lines := r.last(20); len(lines) != 20 || lines[19] != "last" {
		t.Errorf("%d lines", len(lines))
	}
}
