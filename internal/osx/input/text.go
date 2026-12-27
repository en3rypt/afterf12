package input

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	maxText  = 2000 // characters of a stored text
	maxPiece = 20   // UTF-16 units one event carries
)

// CheckText reports whether text can be typed: 1 to 2,000 characters, none of
// them hidden, and a line break only with enter.
func CheckText(text string, enter bool) error {
	switch n := utf8.RuneCountInString(text); {
	case !utf8.ValidString(text) || n < 1 || n > maxText || hasHidden(text):
		return ErrBadText
	case !enter && strings.Contains(text, "\n"):
		return ErrLineBreak
	}
	return nil
}

// What follows is the rule of package template for hidden characters.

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

// hasHidden reports whether s holds a hidden character. The two that belong to
// emoji are none in their place: what they do is seen.
func hasHidden(s string) bool {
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

// part is what is sent at once: a piece of text, or one key.
type part struct {
	text string
	key  uint16 // for text "", Return or Tab
}

// parts cuts text into pieces of at most 20 UTF-16 units, never through a
// character, and sets line breaks and tabs apart as their keys.
func parts(text string) []part {
	var out []part
	var piece strings.Builder
	units := 0
	flush := func() {
		if units > 0 {
			out = append(out, part{text: piece.String()})
			piece.Reset()
			units = 0
		}
	}
	add := func(s string) {
		n := unitsOf(s)
		if units+n > maxPiece {
			flush()
		}
		piece.WriteString(s)
		units += n
	}
	for _, c := range characters(text) {
		switch {
		case c == "\n":
			flush()
			out = append(out, part{key: returnKey})
		case c == "\t":
			flush()
			out = append(out, part{key: tabKey})
		case unitsOf(c) <= maxPiece:
			add(c)
		default:
			// Longer than an event carries, so it is cut between code points.
			for _, r := range c {
				add(string(r))
			}
		}
	}
	flush()
	return out
}

func unitsOf(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// characters cuts valid text into what a person sees as one character: a code
// point with the accents, selectors and skin tone after it, emoji joined into
// one, and the two letters of a flag.
func characters(text string) []string {
	var out []string
	start, flags := 0, 0
	var last rune
	for i, r := range text {
		letter := r >= 0x1F1E6 && r <= 0x1F1FF // half of a flag
		joined := unicode.IsMark(r) || r == joiner || last == joiner ||
			r >= 0x1F3FB && r <= 0x1F3FF || letter && flags%2 == 1
		if letter {
			flags++
		} else {
			flags = 0
		}
		last = r
		if i > 0 && !joined || r == '\n' || r == '\t' || i > 0 && (text[i-1] == '\n' || text[i-1] == '\t') {
			if i > start {
				out = append(out, text[start:i])
				start = i
			}
		}
	}
	if start < len(text) {
		out = append(out, text[start:])
	}
	return out
}
