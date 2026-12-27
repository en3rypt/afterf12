package hookfile

// Putting our command around one the user wrote: the "command" text of a member
// such as "statusLine". Only the content of that text is edited, and the user's
// own bytes in it stay as they are.

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

var (
	// ErrEdited means our part of the command was changed by someone else.
	ErrEdited = errors.New("Your status line was changed by hand, so it can't be restored here. In settings.json, remove the part around your own command that names 127.0.0.1.")
	// ErrUnusable means the member isn't a command we know how to wrap.
	ErrUnusable = errors.New("This status line has an unexpected form and is left alone.")
)

// Wrap is what goes around the user's command.
type Wrap struct {
	Prefix, Suffix string
	Ours           *regexp.Regexp // matches the prefix of every version, port and token file
}

// none is the command of a member that we added, where there was none.
const none = ":"

// address names us in a command, whatever the port.
var address = regexp.MustCompile(`127\.0\.0\.1:[0-9]+/hook/v1/usage`)

// wrappable is a file and what it says about the member.
type wrappable struct {
	before  []byte // the file, nil if there is none
	doc     []byte
	root    *node
	member  *node  // nil if there is none
	value   *node  // the command text, nil if the member has an unexpected form
	command string // what value says
}

func readWrappable(path, member string) (wrappable, error) {
	before, err := readSettings(path)
	if err != nil {
		return wrappable{}, err
	}
	doc := document(before)
	root, err := parseJSON(doc)
	if err != nil {
		return wrappable{}, err
	}
	if root.kind != '{' {
		return wrappable{}, ErrShape
	}
	f := wrappable{before: before, doc: doc, root: root, member: root.get(member)}
	if v := f.member.get("command"); v != nil && v.kind == '"' && text(doc, f.member, "type") == "command" {
		f.value, f.command = v, text(doc, f.member, "command")
	}
	return f, nil
}

func (f wrappable) state(w Wrap) string {
	switch {
	case f.member == nil:
		return "off"
	case f.value == nil:
		return "unusable"
	}
	if rest, ok := strings.CutPrefix(f.command, w.Prefix); ok && strings.HasSuffix(rest, w.Suffix) {
		return "on"
	}
	// A whole wrap of ours for another port or token file counts as off.
	if _, ok := outer(f.command, w); !ok && address.MatchString(f.command) {
		return "edited"
	}
	return "off"
}

// refusal returns why the member must not be written, or nil.
func (f wrappable) refusal(w Wrap) error {
	switch f.state(w) {
	case "edited":
		return ErrEdited
	case "unusable":
		return ErrUnusable
	}
	return nil
}

// raw returns what stands between the quotes of the command in the file.
func (f wrappable) raw() []byte {
	return f.doc[f.value.start+1 : f.value.end-1]
}

// with returns the file with raw between the quotes of the command.
func (f wrappable) with(raw []byte) []byte {
	return splice(f.doc, f.value.start, f.value.end, quoted(raw))
}

// outer returns the prefix of ours that command begins with, and whether the
// suffix ends it too.
func outer(command string, w Wrap) (prefix string, ok bool) {
	prefix = w.Prefix
	if !strings.HasPrefix(command, prefix) {
		at := w.Ours.FindStringIndex(command)
		if at == nil || at[0] != 0 {
			return "", false
		}
		prefix = command[:at[1]]
	}
	return prefix, strings.HasSuffix(command[len(prefix):], w.Suffix)
}

// peel takes our wraps off a command. raw is what stands between the quotes in
// the file and command is what it says. n is how many wraps there were.
func peel(raw []byte, command string, w Wrap) (innerRaw []byte, inner string, n int) {
	for {
		prefix, ok := outer(command, w)
		if !ok {
			return raw, command, n
		}
		command = command[len(prefix) : len(command)-len(w.Suffix)]
		raw = cut(raw, inJSON(prefix), inJSON(w.Suffix), command)
		n++
	}
}

// cut takes prefix and suffix off raw by their bytes. If the file was written
// anew, so that the bytes differ, inner is encoded again.
func cut(raw, prefix, suffix []byte, inner string) []byte {
	if rest, ok := bytes.CutPrefix(raw, prefix); ok {
		if rest, ok = bytes.CutSuffix(rest, suffix); ok {
			var says string
			if json.Unmarshal(quoted(rest), &says) == nil && says == inner {
				return rest
			}
		}
	}
	return inJSON(inner)
}

func quoted(raw []byte) []byte {
	return slices.Concat([]byte(`"`), raw, []byte(`"`))
}

// inJSON returns s as it is written between the quotes of a JSON text.
func inJSON(s string) []byte {
	b, _ := encode(s) // a string always encodes
	return b[1 : len(b)-1]
}

// PlanWrap works out how the file at path changes when w is put around the
// command of member. before and after are the command alone; before is "" if
// there is no such member. An older wrap of ours is taken off first. It writes
// nothing, and Install makes the change.
func PlanWrap(path, member string, w Wrap) (p Plan, before, after string, err error) {
	f, err := readWrappable(path, member)
	if err != nil {
		return Plan{}, "", "", err
	}
	if err := f.refusal(w); err != nil {
		return Plan{}, "", "", err
	}
	var doc []byte
	if f.member == nil {
		after = w.Prefix + none + w.Suffix
		value, err := encode(struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		}{"command", after})
		if err != nil {
			return Plan{}, "", "", err
		}
		if doc, err = appendItem(f.doc, f.root, 0, layoutOf(f.doc), member, value); err != nil {
			return Plan{}, "", "", err
		}
	} else {
		raw, inner, _ := peel(f.raw(), f.command, w)
		before, after = f.command, w.Prefix+inner+w.Suffix
		doc = f.with(slices.Concat(inJSON(w.Prefix), raw, inJSON(w.Suffix)))
	}
	return Plan{Path: path, Before: f.before, After: doc}, before, after, nil
}

// Unwrap takes our wrap off the command of member. If nothing but the command
// we put into a new member is left, the member goes. removed is false if there
// was no wrap of ours.
func Unwrap(path, member string, w Wrap) (removed bool, err error) {
	f, err := readWrappable(path, member)
	if err != nil || f.member == nil {
		return false, err
	}
	if err := f.refusal(w); err != nil {
		return false, err
	}
	raw, inner, n := peel(f.raw(), f.command, w)
	if n == 0 {
		return false, nil
	}
	var doc []byte
	if inner == none {
		i := slices.IndexFunc(f.root.items, func(it item) bool { return it.val == f.member })
		doc = removeItem(f.doc, f.root, i)
	} else {
		doc = f.with(raw)
	}
	if _, err := writeSettings(path, f.before, doc); err != nil {
		return false, err
	}
	return true, nil
}

// WrapState says whether w is around the command of member: "off", "on",
// "edited" or "unusable". exists says whether there is such a member.
func WrapState(path, member string, w Wrap) (state string, exists bool, err error) {
	f, err := readWrappable(path, member)
	if err != nil {
		return "", false, err
	}
	return f.state(w), f.member != nil, nil
}
