package agent

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"deck/internal/model"
)

const (
	MaxShown = 64 << 10 // bytes of a shown string
	MaxLines = 2000     // lines of a shown body
)

// partOrder is the order of model.Approval.Cut.
var partOrder = []string{
	model.PartTitle, model.PartBody, model.PartReason, model.PartFolder,
	model.PartSession, model.PartQuestion, model.PartAgent, model.PartRule,
}

// Shower prepares strings for the phone, and remembers what it cut and where it
// wrote hidden characters out.
type Shower struct {
	Cut    bool
	Parts  []string                   // what was cut, as model.Approval.Cut
	Hidden map[string]model.List[int] // as model.Approval.Hidden
	part   string                     // of what is shown next
}

// At names the part of a request, model.Part*, that is shown next.
func (s *Shower) At(part string) *Shower {
	s.part = part
	return s
}

// Show returns v with hidden characters written out, cut to MaxShown bytes.
func (s *Shower) Show(v string) string {
	v, at := visibleAt(v)
	v = s.fit(v)
	s.mark(v, at)
	return v
}

// ShowLine is Show for a value that must stay on its line.
func (s *Shower) ShowLine(v string) string {
	v, at := OneLineAt(v)
	v = s.fit(v)
	s.mark(v, at)
	return v
}

// ShowBody is Show for a body, which is also cut after MaxLines lines. written
// are the places in v, in bytes and in order, where a hidden character is
// written out already, as OneLineAt gives them.
func (s *Shower) ShowBody(v string, written ...int) string {
	v, at := write(v, false, written)
	v = s.fit(v)
	end := 0
	for range MaxLines {
		i := strings.IndexByte(v[end:], '\n')
		if i < 0 {
			s.mark(v, at)
			return v
		}
		end += i + 1
	}
	s.cut()
	v = v[:end-1]
	s.mark(v, at)
	return v
}

// fit cuts v to MaxShown bytes.
func (s *Shower) fit(v string) string {
	if len(v) <= MaxShown {
		return v
	}
	s.cut()
	n := MaxShown
	for n > 0 && !utf8.RuneStart(v[n]) {
		n--
	}
	return v[:n]
}

// cut notes that what is being shown was cut.
func (s *Shower) cut() {
	s.Cut = true
	s.Parts = inOrder(s.Parts, []string{s.part})
}

// mark notes where the escapes in v, a text as it is sent, start. at are their
// places in bytes. One that a cut took whole is left out; one that it split is
// marked where what is left of it begins.
func (s *Shower) mark(v string, at []int) {
	if s.part != model.PartBody && s.part != model.PartReason && s.part != model.PartFolder {
		return
	}
	var starts model.List[int]
	units, from := 0, 0
	for _, i := range at {
		if i >= len(v) {
			break
		}
		// The page counts a text as JavaScript does.
		for _, r := range v[from:i] {
			units += utf16.RuneLen(r)
		}
		from = i
		starts = append(starts, units)
	}
	if starts == nil {
		return
	}
	if s.Hidden == nil {
		s.Hidden = map[string]model.List[int]{}
	}
	s.Hidden[s.part] = starts
}

// Repeats reports whether an object in the JSON text raw names a field twice. A
// view made of the fields shows the last one alone.
func Repeats(raw []byte) bool { return repeats(json.NewDecoder(bytes.NewReader(raw))) }

// repeats is Repeats of the next value. The hook's decoding has bounded how deep
// one goes.
func repeats(dec *json.Decoder) bool {
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') && token != json.Delim('[') {
		return false
	}
	named := map[string]bool{}
	for dec.More() {
		if token == json.Delim('{') {
			name, err := dec.Token()
			key, ok := name.(string)
			if err != nil || !ok || named[key] {
				return ok && named[key]
			}
			named[key] = true
		}
		if repeats(dec) {
			return true
		}
	}
	_, _ = dec.Token() // the end of the object or array
	return false
}

// inOrder returns the parts of both lists, each once, in the order of
// model.Approval.Cut.
func inOrder(a, b []string) []string {
	var out []string
	for _, part := range partOrder {
		if slices.Contains(a, part) || slices.Contains(b, part) {
			out = append(out, part)
		}
	}
	return out
}
