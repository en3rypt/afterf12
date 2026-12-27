package input

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"deck/internal/model"
	"deck/internal/platform"
)

// Layout is the character each key of one keyboard layout gives, by key code.
type Layout struct {
	Plain, Shift          map[uint16]rune
	Command, CommandShift map[uint16]rune // with Command held, which some layouts answer differently
}

// The modifiers in the order in which they are written and go down.
var modifiers = []struct {
	name string
	flag Flags
	code uint16
}{
	{"cmd", Command, 55},
	{"shift", Shift, 56},
	{"alt", Alternate, 58},
	{"ctrl", Control, 59},
}

const (
	returnKey = 36
	tabKey    = 48
)

type key struct {
	code  uint16
	flags Flags // what the keyboard itself sets for this key
}

// namedKeys are the keys with a name. Their codes are the same on every layout.
var namedKeys = func() map[string]key {
	const arrow = NumericPad | Function
	keys := map[string]key{
		"return": {returnKey, 0}, "tab": {tabKey, 0}, "space": {49, 0},
		"delete": {51, 0}, "forwarddelete": {117, Function}, "escape": {53, 0},
		"left": {123, arrow}, "right": {124, arrow}, "down": {125, arrow}, "up": {126, arrow},
		"home": {115, Function}, "end": {119, Function}, "pageup": {116, Function}, "pagedown": {121, Function},
	}
	// F1 to F20.
	for i, code := range []uint16{122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111, 105, 107, 113, 106, 64, 79, 80, 90} {
		keys["f"+strconv.Itoa(i+1)] = key{code, Function}
	}
	return keys
}()

// mainKeys are the codes a character is looked for in: the main block of the
// keyboard, with the extra keys of Japanese ones. Never the number pad, whose
// keys are others to an app.
var mainKeys = func() []uint16 {
	var codes []uint16
	for code := range uint16(51) {
		if code != returnKey && code != tabKey && code != 49 {
			codes = append(codes, code)
		}
	}
	return append(codes, 93, 94)
}()

// shortcut is what the "keys" of an action say: either a named key or a
// character.
type shortcut struct {
	mods  Flags
	named key
	char  rune // 0 for a named key
}

// CheckKeys reports whether keys is a shortcut: any of cmd, shift, alt and ctrl
// in this order, then a named key or a visible character in lower case, joined
// by "+". A character needs cmd, alt or ctrl.
func CheckKeys(keys string) error {
	_, err := parseKeys(keys)
	return err
}

func parseKeys(keys string) (shortcut, error) {
	var s shortcut
	rest := keys
	for _, m := range modifiers {
		if after, ok := strings.CutPrefix(rest, m.name+"+"); ok {
			s.mods |= m.flag
			rest = after
		}
	}
	if named, ok := namedKeys[rest]; ok {
		s.named = named
		return s, nil
	}
	r, n := utf8.DecodeRuneInString(rest)
	switch {
	case n == 0 || n != len(rest) || r == utf8.RuneError && n == 1:
	case !unicode.IsGraphic(r) || unicode.IsSpace(r) || model.HasHidden(rest) || unicode.ToLower(r) != r:
	case s.mods&(Command|Alternate|Control) == 0:
	default:
		s.char = r
		return s, nil
	}
	return shortcut{}, platform.ErrInputKeys
}

// find returns the key that gives r: as it is, or else with Shift.
func (l Layout) find(r rune, command bool) (code uint16, shift, ok bool) {
	plain, shifted := l.Plain, l.Shift
	if command {
		plain, shifted = l.Command, l.CommandShift
	}
	for _, code := range mainKeys {
		if plain[code] == r {
			return code, false, true
		}
	}
	for _, code := range mainKeys {
		if shifted[code] == r {
			return code, true, true
		}
	}
	return 0, false, false
}
