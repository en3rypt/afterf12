package web

// The program sends no comments: of a script it leaves out the lines that begin
// with //, of a stylesheet what stands between /* and */ (internal/httpd,
// withoutComments). It knows nothing of either language, so no file may have
// those marks where they are not a comment.

import (
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestNoFalseComments, rule 181: nothing that the program leaves out of a page
// file is part of what the file does.
func TestNoFalseComments(t *testing.T) {
	read := 0
	err := fs.WalkDir(FS, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		var check func(string) []string
		switch path.Ext(name) {
		case ".js":
			check = falseScriptComments
		case ".css":
			check = falseSheetComments
		default:
			return nil
		}
		src, err := fs.ReadFile(FS, name)
		if err != nil {
			return err
		}
		read++
		for _, fault := range check(string(src)) {
			t.Errorf("%s: %s", name, fault)
		}
		return nil
	})
	if err != nil || read < 20 {
		t.Fatalf("%d files read: %v", read, err)
	}
}

// The checks find what they are for, and leave alone what is a comment.
func TestFalseCommentsFound(t *testing.T) {
	for _, c := range []struct {
		src   string
		found bool
	}{
		{"// a comment\n  // another `with a tick` and /* a mark\nconst a = 1;\n", false},
		{"const a = `one\n// two\nthree`;\n", true},
		{"const a = `one ${b(() => {\n  // in the code of a template\n  return `${c}`;\n})}\ntwo`;\n", false},
		{"const a = `one ${b}\n  // two`;\n", true},
		{"const a = 'one \\\n// two';\n", true},
		{"/*\n// closes */ run();\n", true},
		{"/*\n// still a comment\n*/\n", false},
		{"const a = /[`'\"/]+/g, b = x / 2;\n// after a pattern\n", false},
		{"const url = 'http://x'; // \"\n// after\n", false},
		{"const a = `\\`\n// in the text`;\n", true},
		{"const a = `open\n", true}, // what can't be followed is not passed
	} {
		if got := falseScriptComments(c.src); (got != nil) != c.found {
			t.Errorf("%q: %q", c.src, got)
		}
	}
	for _, c := range []struct {
		src   string
		found bool
	}{
		{"/* it's \"quoted\" */\na { content: \"x\"; }\n", false},
		{"a { content: \"/*\"; }\n", true},
		{"a { content: '\\'/* '; }\n", true},
		{"a { margin: 1px /* why */ 2px;/* why */ }\n", false},
		{"a { margin: 1px/* why */2px; }\n", true},
		{"a { font: bold/**/serif; }\n", true},
		{"/* open\n", true},
	} {
		if got := falseSheetComments(c.src); (got != nil) != c.found {
			t.Errorf("%q: %q", c.src, got)
		}
	}
}

// falseScriptComments follows a script far enough to know, at the start of each
// line, whether it is code, and names each line that begins with // and is not.
func falseScriptComments(src string) []string {
	var faults []string
	// braces counts the open ones of the code; templates holds the count at
	// which each ${ was opened, so that its } goes back into the text.
	var templates []int
	braces, state, class := 0, byte(0), false
	last := "" // the last sign or word of the code, to tell a pattern from a division
	line := 1
	for i := 0; i < len(src); i++ {
		if i == 0 || src[i-1] == '\n' {
			text, _, _ := strings.Cut(src[i:], "\n")
			if strings.HasPrefix(strings.TrimLeft(text, " \t"), "//") {
				switch {
				case state == '`' || state == '\'' || state == '"':
					faults = append(faults, lineNote(line, "begins with // inside a text"))
				case state == '*' && strings.Contains(text, "*/"):
					faults = append(faults, lineNote(line, "begins with // and ends a comment"))
				}
			}
		}
		c := src[i]
		if c == '\n' {
			line++
		}
		next := byte(0)
		if i+1 < len(src) {
			next = src[i+1]
		}
		switch state {
		case '/': // a comment to the end of the line
			if c == '\n' {
				state = 0
			}
		case '*':
			if c == '*' && next == '/' {
				state, i = 0, i+1
			}
		case '\'', '"', '`':
			switch {
			case c == '\\':
				i++
				if next == '\n' {
					line++
					// The line that goes on is looked at too.
					text, _, _ := strings.Cut(src[i+1:], "\n")
					if strings.HasPrefix(strings.TrimLeft(text, " \t"), "//") {
						faults = append(faults, lineNote(line, "begins with // inside a text"))
					}
				}
			case c == state:
				state, last = 0, ")"
			case state == '`' && c == '$' && next == '{':
				templates = append(templates, braces)
				braces++
				state, last, i = 0, "{", i+1
			}
		case 'r': // a pattern
			switch {
			case c == '\\':
				i++
			case c == '[':
				class = true
			case c == ']':
				class = false
			case c == '/' && !class:
				state, last = 0, ")"
			case c == '\n':
				return append(faults, lineNote(line, "can't be followed"))
			}
		default:
			switch {
			case c == '/' && next == '/':
				state, i = '/', i+1
			case c == '/' && next == '*':
				state, i = '*', i+1
			case c == '/' && patternAfter(last):
				state = 'r'
			case c == '\'' || c == '"' || c == '`':
				state = c
			case c == '{':
				braces++
				last = "{"
			case c == '}':
				braces--
				last = "}"
				if n := len(templates); n > 0 && templates[n-1] == braces {
					templates, state = templates[:n-1], '`'
				}
			case wordByte(c):
				j := i
				for j+1 < len(src) && wordByte(src[j+1]) {
					j++
				}
				last, i = src[i:j+1], j
			case c != ' ' && c != '\t' && c != '\r' && c != '\n':
				last = string(c)
			}
		}
	}
	if state != 0 && state != '/' || len(templates) != 0 {
		faults = append(faults, "ends inside a text, a pattern or a comment")
	}
	return faults
}

// patternAfter reports whether a "/" after the sign or word begins a pattern.
func patternAfter(last string) bool {
	if last == "" || len(last) == 1 && strings.Contains("(,=:[!&|?{};+-*%<>^~", last) {
		return true
	}
	return slices.Contains([]string{"return", "typeof", "case", "of", "in", "delete", "void", "throw",
		"new", "else", "do", "yield", "await", "instanceof"}, last)
}

func wordByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// falseSheetComments names what a stylesheet would lose beside its comments: a
// /* in a quoted text, and a comment that alone keeps two words apart.
func falseSheetComments(src string) []string {
	var faults []string
	quote, line := byte(0), 1
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '\n':
			line++
		case quote != 0 && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			if c == '/' && strings.HasPrefix(src[i:], "/*") {
				faults = append(faults, lineNote(line, "has /* in a quoted text"))
			}
		case c == '\'' || c == '"':
			quote = c
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return append(faults, lineNote(line, "opens a comment that never ends"))
			}
			after := i + 2 + end + 2
			if i > 0 && sheetWord(src[i-1]) && after < len(src) && sheetWord(src[after]) {
				faults = append(faults, lineNote(line, "has a comment in place of a space"))
			}
			line += strings.Count(src[i:after], "\n")
			i = after - 1
		}
	}
	return faults
}

func sheetWord(c byte) bool { return c == '-' || wordByte(c) }

func lineNote(line int, what string) string {
	return "line " + strconv.Itoa(line) + " " + what
}
