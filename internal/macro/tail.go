package macro

import (
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	ringLines = 200
	tailLines = 20
	lineRunes = 500
)

// ring keeps the last lines of the output of a run.
type ring struct {
	mu    sync.Mutex
	lines []string
}

func (r *ring) push(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, line)
	if len(r.lines) > ringLines {
		r.lines = r.lines[len(r.lines)-ringLines:]
	}
}

// add puts text into the ring, cleaned like the output of a command.
func (r *ring) add(text string) {
	c := &cleaner{out: r}
	c.Write([]byte(text))
	c.flush()
}

func (r *ring) last(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.lines[max(len(r.lines)-n, 0):])
}

// Where a cleaner is inside an ANSI escape sequence.
const (
	inText   = iota
	inEscape // after ESC
	inShort  // in the intermediate bytes of a short sequence
	inCSI    // after ESC [
	inString // in a string such as ESC ] that sets the title
	inStringEscape
)

// sink takes the lines of a cleaner: the ring of a run, or the lines of a
// script.
type sink interface{ push(string) }

// cleaner splits output into lines, removes escape sequences and control
// characters except tab, and cuts long lines.
type cleaner struct {
	out   sink
	rest  []byte // the start of a character that is not complete yet
	line  strings.Builder
	runes int
	state int
}

// Write takes output in pieces of any size. It never fails.
func (c *cleaner) Write(p []byte) (int, error) {
	b := p
	if len(c.rest) > 0 {
		b = append(c.rest, p...)
	}
	for len(b) > 0 && utf8.FullRune(b) {
		r, size := utf8.DecodeRune(b)
		b = b[size:]
		c.put(r)
	}
	c.rest = append(c.rest[:0], b...)
	return len(p), nil
}

// flush ends a last line that has no line break.
func (c *cleaner) flush() {
	if len(c.rest) > 0 {
		c.rest = c.rest[:0]
		c.put(utf8.RuneError)
	}
	if c.runes > 0 {
		c.emit()
	}
	c.state = inText
}

func (c *cleaner) emit() {
	c.out.push(c.line.String())
	c.line.Reset()
	c.runes = 0
}

func (c *cleaner) put(r rune) {
	if r == '\n' { // also ends a sequence that was never finished
		c.emit()
		c.state = inText
		return
	}
	if r == 0x1b {
		if c.state == inString {
			c.state = inStringEscape
		} else {
			c.state = inEscape
		}
		return
	}
	switch c.state {
	case inText:
		if (r == '\t' || !unicode.IsControl(r)) && c.runes < lineRunes {
			c.line.WriteRune(r)
			c.runes++
		}
	case inEscape:
		switch {
		case r == '[':
			c.state = inCSI
		case strings.ContainsRune("]PX^_", r):
			c.state = inString
		case r >= 0x20 && r <= 0x2f:
			c.state = inShort
		default:
			c.state = inText
		}
	case inShort:
		if r < 0x20 || r > 0x2f {
			c.state = inText
		}
	case inCSI:
		if r < 0x20 || r > 0x3f {
			c.state = inText
		}
	case inString:
		if r == 0x07 {
			c.state = inText
		}
	case inStringEscape:
		if r == '\\' {
			c.state = inText
		} else {
			c.state = inEscape
			c.put(r)
		}
	}
}
