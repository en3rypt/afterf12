package agent

import (
	"strings"
	"unicode/utf8"
)

const (
	MaxShown = 64 << 10 // bytes of a shown string
	MaxLines = 2000     // lines of a shown body
)

// Shower prepares strings for the phone and remembers whether any was cut.
type Shower struct{ Cut bool }

// Show returns v with hidden characters written out, cut to MaxShown bytes.
func (s *Shower) Show(v string) string {
	v = Visible(v)
	if len(v) <= MaxShown {
		return v
	}
	s.Cut = true
	n := MaxShown
	for n > 0 && !utf8.RuneStart(v[n]) {
		n--
	}
	return v[:n]
}

// ShowLine is Show for a value that must stay on its line.
func (s *Shower) ShowLine(v string) string { return s.Show(OneLine(v)) }

// ShowBody is Show for a body, which is also cut after MaxLines lines.
func (s *Shower) ShowBody(v string) string {
	v = s.Show(v)
	at := 0
	for range MaxLines {
		i := strings.IndexByte(v[at:], '\n')
		if i < 0 {
			return v
		}
		at += i + 1
	}
	s.Cut = true
	return v[:at-1]
}
