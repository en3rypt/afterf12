package agent

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

var lineMarks = strings.NewReplacer("\n", `\u000A`, "\t", `\u0009`)

// OneLine is Visible for a value that must stay on its line, such as a path in
// a diff: a line break and a tab are written out too.
func OneLine(s string) string { return lineMarks.Replace(Visible(s)) }

// Visible returns s with hidden characters written as escapes, so that what is
// approved is what is seen. Newline, tab and the normal space are kept.
func Visible(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			b.WriteString(`\uFFFD`)
		case r == '\n' || r == '\t' || r == ' ':
			b.WriteRune(r)
		case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Zs):
			if r <= 0xFFFF {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				fmt.Fprintf(&b, `\U%08X`, r)
			}
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}
