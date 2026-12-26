package claudecli

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

var (
	// ErrInvalidJSON means the settings file cannot be read as JSON.
	ErrInvalidJSON = errors.New("This settings file isn't valid JSON")
	// ErrShape means the settings file is JSON but not laid out as expected.
	ErrShape = errors.New("This settings file has an unexpected hooks section")
)

// node is one JSON value and the bytes it covers. The file is edited by byte
// ranges and never re-encoded.
type node struct {
	kind       byte // '{', '[', '"', or 'v' for any other value
	start, end int
	items      []item
}

// item is a member of an object or an element of an array. It starts at its key
// or value and ends where its value ends.
type item struct {
	key   string
	start int
	val   *node
}

// get returns the value of the last member called key, or nil.
func (n *node) get(key string) *node {
	if n == nil || n.kind != '{' {
		return nil
	}
	for i := len(n.items) - 1; i >= 0; i-- {
		if n.items[i].key == key {
			return n.items[i].val
		}
	}
	return nil
}

func parseJSON(data []byte) (*node, error) {
	if !json.Valid(data) {
		return nil, ErrInvalidJSON
	}
	s := &scanner{data: data}
	return s.value(), nil
}

// scanner finds the spans in data that json.Valid has accepted.
type scanner struct {
	data []byte
	pos  int
}

func (s *scanner) space() {
	for s.pos < len(s.data) && strings.IndexByte(" \t\r\n", s.data[s.pos]) >= 0 {
		s.pos++
	}
}

func (s *scanner) str() {
	for s.pos++; s.data[s.pos] != '"'; s.pos++ {
		if s.data[s.pos] == '\\' {
			s.pos++
		}
	}
	s.pos++
}

func (s *scanner) value() *node {
	s.space()
	n := &node{start: s.pos, kind: s.data[s.pos]}
	switch n.kind {
	case '{', '[':
		closing := byte('}')
		if n.kind == '[' {
			closing = ']'
		}
		s.pos++
		for s.space(); s.data[s.pos] != closing; s.space() {
			if s.data[s.pos] == ',' {
				s.pos++
				continue
			}
			it := item{start: s.pos}
			if n.kind == '{' {
				s.str()
				// The key is a valid JSON string, so this cannot fail.
				_ = json.Unmarshal(s.data[it.start:s.pos], &it.key)
				s.space()
				s.pos++ // the colon
			}
			it.val = s.value()
			n.items = append(n.items, it)
		}
		s.pos++
	case '"':
		s.str()
	default:
		n.kind = 'v'
		for s.pos < len(s.data) && strings.IndexByte(" \t\r\n,]}", s.data[s.pos]) < 0 {
			s.pos++
		}
	}
	n.end = s.pos
	return n
}

// layout is how new text is written so that it matches the file.
type layout struct {
	compact bool
	unit    string
}

// layoutOf copies the file's first indented line. A one-line file gets compact
// text, unless its root object is empty.
func layoutOf(data []byte) layout {
	if !bytes.ContainsRune(bytes.TrimSpace(data), '\n') {
		// Invalid JSON is reported by the caller's own parse.
		if root, err := parseJSON(data); err == nil && len(root.items) > 0 {
			return layout{compact: true}
		}
	}
	lines := bytes.Split(data, []byte("\n"))
	for _, line := range lines[1:] {
		rest := bytes.TrimLeft(line, " \t")
		if len(rest) < len(line) && len(bytes.TrimSpace(rest)) > 0 {
			return layout{unit: string(line[:len(line)-len(rest)])}
		}
	}
	return layout{unit: "  "}
}

func splice(data []byte, from, to int, text []byte) []byte {
	return slices.Concat(data[:from], text, data[to:])
}

// removeItem deletes item i of c: from the end of the previous sibling, else up
// to the start of the next, else everything inside c.
func removeItem(data []byte, c *node, i int) []byte {
	switch {
	case i > 0:
		return splice(data, c.items[i-1].val.end, c.items[i].val.end, nil)
	case len(c.items) > 1:
		return splice(data, c.items[0].start, c.items[1].start, nil)
	default:
		return splice(data, c.start+1, c.end-1, nil)
	}
}

// appendItem adds value, which is compact JSON, at the end of c. depth is the
// nesting level of c, the root being 0. key is used only if c is an object.
func appendItem(data []byte, c *node, depth int, l layout, key string, value []byte) ([]byte, error) {
	var text bytes.Buffer
	if c.kind == '{' {
		name, err := encode(key)
		if err != nil {
			return nil, err
		}
		text.Write(name)
		text.WriteByte(':')
		if !l.compact {
			text.WriteByte(' ')
		}
	}
	var newline, inner, outer string
	if l.compact {
		text.Write(value)
	} else {
		newline = "\n"
		outer = strings.Repeat(l.unit, depth)
		inner = outer + l.unit
		if err := json.Indent(&text, value, inner, l.unit); err != nil {
			return nil, err
		}
	}
	if n := len(c.items); n > 0 {
		at := c.items[n-1].val.end
		return splice(data, at, at, slices.Concat([]byte(","+newline+inner), text.Bytes())), nil
	}
	body := slices.Concat([]byte(newline+inner), text.Bytes(), []byte(newline+outer))
	return splice(data, c.start+1, c.end-1, body), nil
}

// encode returns v as compact JSON without HTML escaping, so that commands stay
// readable.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
