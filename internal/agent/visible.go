package agent

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxHidden is how many hidden characters of one part are marked.
const maxHidden = 200

// OneLine is Visible for a value that must stay on its line, such as a path in
// a diff: a line break and a tab are written out too.
func OneLine(s string) string {
	v, _ := OneLineAt(s)
	return v
}

// OneLineAt is OneLine that also says where each escape starts, in bytes.
func OneLineAt(s string) (string, []int) { return write(s, true, nil) }

// Visible returns s with hidden characters written as escapes, so that what is
// approved is what is seen. Newline, tab and the normal space are kept.
func Visible(s string) string {
	v, _ := visibleAt(s)
	return v
}

// visibleAt is Visible that also says where each escape starts, in bytes.
func visibleAt(s string) (string, []int) { return write(s, false, nil) }

// write is the one way a character is written out; with oneLine a line break and
// a tab are written out too. It returns where the first maxHidden escapes of the
// result start. done are places in s, in order, where an escape stands already:
// they are counted with the rest.
func write(s string, oneLine bool, done []int) (string, []int) {
	var b strings.Builder
	var at []int
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		hidden := r == utf8.RuneError && n == 1 // written as \uFFFD
		if !hidden && r != ' ' && (oneLine || r != '\n' && r != '\t') {
			hidden = unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Zs)
		}
		written := len(done) > 0 && done[0] == i
		if written {
			done = done[1:]
		}
		if (hidden || written) && len(at) < maxHidden {
			at = append(at, b.Len())
		}
		switch {
		case !hidden:
			b.WriteString(s[i : i+n])
		case r <= 0xFFFF:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			fmt.Fprintf(&b, `\U%08X`, r)
		}
		i += n
	}
	return b.String(), at
}
