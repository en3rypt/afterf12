package model

import (
	"slices"
	"unicode"
)

// hidden reports whether r does not show where it stands, or turns around what
// is shown: a control character but line break and tab, a reversing or a
// zero-width character, or a variation selector.
func hidden(r rune) bool {
	return r != '\n' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp,
		unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

const (
	joiner   = 0x200D // joins two emoji into one
	selector = 0xFE0F // asks for the coloured form of the sign before it
	keycap   = 0x20E3
)

// emoji reports whether r is a sign that a joiner or the selector can belong to.
func emoji(r rune) bool {
	return r >= 0x1F000 && r <= 0x1FAFF || r > 0x7F && unicode.In(r, unicode.So, unicode.Sm) ||
		slices.Contains([]rune{0x203C, 0x2049, 0x2139, 0x3030}, r)
}

// HasHidden reports whether s holds a hidden character. The two that belong to
// emoji are none in their place: what they do is seen.
func HasHidden(s string) bool {
	runes := []rune(s)
	at := func(i int) rune {
		if i < 0 || i >= len(runes) {
			return 0
		}
		return runes[i]
	}
	for i, r := range runes {
		if !hidden(r) {
			continue
		}
		before, after := at(i-1), at(i+1)
		sign := before >= '0' && before <= '9' || before == '#' || before == '*'
		switch {
		case r == selector && (emoji(before) || sign && after == keycap):
		case r == joiner && emoji(after) && (emoji(before) || before == selector && emoji(at(i-2))):
		default:
			return true
		}
	}
	return false
}
