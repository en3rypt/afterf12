package input

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"deck/internal/model"
	"deck/internal/platform"
)

const iTerm, textEdit = "com.googlecode.iterm2", "com.apple.TextEdit"

// world is the stand-in for the Mac: its state, its time and the events that
// would have been sent.
type world struct {
	on, allowed, password bool
	front                 string
	heldUntil             time.Duration // keys are held before this time
	layout                Layout
	layoutErr             error
	layoutReads           int

	now    time.Duration
	sleeps []time.Duration
	events []Event
	at     []time.Duration // when each event was posted
	fail   int             // the number of the event that fails, from 1
	after  func(n int)     // runs after the n-th event, from 1
}

func newWorld() *world {
	return &world{on: true, allowed: true, front: iTerm, layout: us}
}

func (w *world) Now() time.Time { return time.Unix(1000, 0).Add(w.now) }

func (w *world) Sleep(d time.Duration) {
	w.sleeps = append(w.sleeps, d)
	w.now += d
}

func (w *world) sender() *Sender {
	return New(Options{
		On:       func() bool { return w.on },
		Allowed:  func() bool { return w.allowed },
		Password: func() bool { return w.password },
		Held:     func() bool { return w.now < w.heldUntil },
		Front:    func() (App, bool) { return App{ID: w.front}, w.front != "" },
		Name: func(id string) string {
			return map[string]string{iTerm: "iTerm", textEdit: "TextEdit"}[id]
		},
		Layout: func() (Layout, error) {
			w.layoutReads++
			return w.layout, w.layoutErr
		},
		Clock: w,
		Post: func(e Event) error {
			w.events = append(w.events, e)
			w.at = append(w.at, w.now)
			var err error
			if len(w.events) == w.fail {
				err = platform.ErrInputFailed
			}
			if w.after != nil {
				w.after(len(w.events))
			}
			return err
		},
	})
}

// held makes the keys held from now for d; d < 0 is for ever.
func (w *world) held(d time.Duration) {
	if d < 0 {
		d = 1000 * time.Hour
	}
	w.heldUntil = w.now + d
}

// The prepared layouts: rows of the main block, by key code.

var rowCodes = [][]uint16{
	{50, 18, 19, 20, 21, 23, 22, 26, 28, 25, 29, 27, 24},
	{12, 13, 14, 15, 17, 16, 32, 34, 31, 35, 33, 30},
	{0, 1, 2, 3, 5, 4, 38, 40, 37, 41, 39, 42},
	{6, 7, 8, 9, 11, 45, 46, 43, 47, 44},
}

func table(rows ...string) map[uint16]rune {
	m := map[uint16]rune{}
	for i, row := range rows {
		for j, r := range []rune(row) {
			m[rowCodes[i][j]] = r
		}
	}
	return m
}

// pad adds the number pad, which gives the same characters as keys of the main
// block and must never be chosen.
func pad(m map[uint16]rune) map[uint16]rune {
	for code, r := range map[uint16]rune{65: '.', 67: '*', 69: '+', 75: '/', 78: '-', 81: '=', 83: '1'} {
		m[code] = r
	}
	return m
}

func layoutOf(plain, shift [4]string) Layout {
	p := pad(table(plain[:]...))
	s := pad(table(shift[:]...))
	return Layout{Plain: p, Shift: s, Command: p, CommandShift: s}
}

var (
	us = layoutOf(
		[4]string{"`1234567890-=", "qwertyuiop[]", "asdfghjkl;'\\", "zxcvbnm,./"},
		[4]string{"~!@#$%^&*()_+", "QWERTYUIOP{}", "ASDFGHJKL:\"|", "ZXCVBNM<>?"})
	french = layoutOf(
		[4]string{"@&é\"'(§è!çà)-", "azertyuiop^$", "qsdfghjklmù`", "wxcvbn,;:="},
		[4]string{"#1234567890°_", "AZERTYUIOP¨*", "QSDFGHJKLM%£", "WXCVBN?./+"})
	german = layoutOf(
		[4]string{"<1234567890ß´", "qwertzuiopü+", "asdfghjklöä#", "yxcvbnm,.-"},
		[4]string{">!\"§$%&/()=?`", "QWERTZUIOPÜ*", "ASDFGHJKLÖÄ'", "YXCVBNM;:_"})
	// Cyrillic as it is, Latin with Command.
	russian = func() Layout {
		l := layoutOf(
			[4]string{"]1234567890-=", "йцукенгшщзхъ", "фывапролджэё", "ячсмитьбю/"},
			[4]string{"[!\"№%:,.;()_+", "ЙЦУКЕНГШЩЗХЪ", "ФЫВАПРОЛДЖЭЁ", "ЯЧСМИТЬБЮ?"})
		l.Command, l.CommandShift = us.Plain, us.Shift
		return l
	}()
)

// The codes of the modifiers, the order in which they go down.
func press(code uint16, extra Flags, mods ...Flags) []Event {
	codes := map[Flags]uint16{Command: 55, Shift: 56, Alternate: 58, Control: 59}
	var out []Event
	var flags Flags
	for _, m := range mods {
		flags |= m
		out = append(out, Event{Kind: KeyEvent, Code: codes[m], Down: true, Flags: flags})
	}
	out = append(out,
		Event{Kind: KeyEvent, Code: code, Down: true, Flags: flags | extra},
		Event{Kind: KeyEvent, Code: code, Flags: flags | extra})
	for i := len(mods) - 1; i >= 0; i-- {
		flags &^= mods[i]
		out = append(out, Event{Kind: KeyEvent, Code: codes[mods[i]], Flags: flags})
	}
	return out
}

// typed checks that the events are whole down and up pairs without modifiers,
// and returns what they type, one string for each pair.
func typed(t *testing.T, events []Event) []string {
	t.Helper()
	if len(events)%2 != 0 {
		t.Fatalf("%d events: a key was not let go", len(events))
	}
	var out []string
	for i := 0; i < len(events); i += 2 {
		down, up := events[i], events[i+1]
		want := down
		want.Down = false
		if !down.Down || up != want || down.Flags != 0 {
			t.Fatalf("events %d and %d are no pair: %+v %+v", i, i+1, down, up)
		}
		switch {
		case down.Kind == TextEvent && down.Code == 0:
			if n := len(utf16.Encode([]rune(down.Text))); n < 1 || n > 20 || !utf8.ValidString(down.Text) {
				t.Fatalf("a piece of %d units: %q", n, down.Text)
			}
			if strings.ContainsAny(down.Text, "\n\t") {
				t.Fatalf("a line break or tab in a piece: %q", down.Text)
			}
			out = append(out, down.Text)
		case down.Kind == KeyEvent && down.Code == 36 && down.Text == "":
			out = append(out, "\n")
		case down.Kind == KeyEvent && down.Code == 48 && down.Text == "":
			out = append(out, "\t")
		default:
			t.Fatalf("a text sent %+v", down)
		}
	}
	return out
}

func TestRule103(t *testing.T) {
	a := func(n int) string { return strings.Repeat("a", n) }
	family := "👨\u200d👩\u200d👧\u200d👦" // four emoji and three joiners: 11 units
	for _, tt := range []struct {
		name, text string
		enter      bool
		pieces     []string // nil: only their sum is checked
	}{
		{"one letter", "x", false, []string{"x"}},
		{"accents", "é à ü ñ ç — Ŝ ß", false, []string{"é à ü ñ ç — Ŝ ß"}},
		{"20 characters", a(20), false, []string{a(20)}},
		{"21 characters", a(21), false, []string{a(20), "a"}},
		{"2,000 characters", strings.Repeat("abcdefghij", 200), false, nil},
		{"2,000 emoji", strings.Repeat("😀", 2000), false, nil},
		{"an emoji at the edge", a(19) + "😀b", false, []string{a(19), "😀b"}},
		{"an emoji that just fits", a(18) + "😀b", false, []string{a(18) + "😀", "b"}},
		{"a combining accent at the edge", a(19) + "e\u0301", false, []string{a(19), "e\u0301"}},
		{"joined emoji at the edge", a(10) + family, false, []string{a(10), family}},
		{"a skin tone at the edge", a(17) + "👍🏽", false, []string{a(17), "👍🏽"}},
		{"two flags at the edge", a(14) + "🇩🇪🇫🇷", false, []string{a(14) + "🇩🇪", "🇫🇷"}},
		{"a flag at the edge", a(18) + "🇩🇪", false, []string{a(18), "🇩🇪"}},
		{"a keycap at the edge", a(18) + "1\ufe0f\u20e3", false, []string{a(18), "1\ufe0f\u20e3"}},
		{"a selector at the edge", a(19) + "❤\ufe0f", false, []string{a(19), "❤\ufe0f"}},
		{"more accents than an event carries", "e" + strings.Repeat("\u0301", 24), false,
			[]string{"e" + strings.Repeat("\u0301", 19), strings.Repeat("\u0301", 5)}},
		{"tabs", "a\tb\t\t", false, []string{"a", "\t", "b", "\t", "\t"}},
		{"line breaks", "one\n\ntwo\n", true, []string{"one", "\n", "\n", "two", "\n", "\n"}},
		{"only a line break", "\n", true, []string{"\n", "\n"}},
		{"return at the end", "ls -la ~/x && echo \"$HOME\"", true,
			[]string{"ls -la ~/x && echo \"", "$HOME\"", "\n"}},
		{"a mark after a line break", "a\n\u0301", true, []string{"a", "\n", "\u0301", "\n"}},
		{"right to left letters", "שלום مرحبا", false, []string{"שלום مرحبا"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			if err := w.sender().Text(t.Context(), tt.text, tt.enter, model.AnyApp); err != nil {
				t.Fatal(err)
			}
			got := typed(t, w.events)
			want := tt.text
			if tt.enter {
				want += "\n"
			}
			if sum := strings.Join(got, ""); sum != want {
				t.Errorf("typed  %q\nwanted %q", sum, want)
			}
			if tt.pieces != nil && !reflect.DeepEqual(got, tt.pieces) {
				t.Errorf("pieces %q\nwant   %q", got, tt.pieces)
			}
		})
	}

	t.Run("2,000 characters are 100 pieces", func(t *testing.T) {
		w := newWorld()
		if err := w.sender().Text(t.Context(), a(2000), false, iTerm); err != nil {
			t.Fatal(err)
		}
		if len(w.events) != 200 || w.now != 800*time.Millisecond {
			t.Errorf("%d events in %v", len(w.events), w.now)
		}
	})

	// A piece never begins with what belongs to the character before it.
	t.Run("whole characters wherever the edge falls", func(t *testing.T) {
		text := strings.Repeat("e\u0301"+family+"x👍🏽🇩🇪", 40)
		for start := range 20 {
			w := newWorld()
			if err := w.sender().Text(t.Context(), a(start)+text, false, model.AnyApp); start > 0 && err != nil {
				t.Fatal(err)
			}
			got := typed(t, w.events)
			if strings.Join(got, "") != a(start)+text {
				t.Fatalf("start %d: another text", start)
			}
			for _, p := range got {
				r, _ := utf8.DecodeRuneInString(p)
				if unicode.IsMark(r) || r == joiner || r >= 0x1F3FB && r <= 0x1F3FF || strings.HasSuffix(p, "\u200d") {
					t.Fatalf("start %d: a character is cut at %q", start, p)
				}
			}
		}
	})

	layouts := map[string]Layout{"us": us, "french": french, "german": german, "russian": russian}
	for _, tt := range []struct {
		layout, keys string
		want         []Event // nil: not on this keyboard
	}{
		{"us", "cmd+p", press(35, 0, Command)},
		{"us", "cmd+shift+p", press(35, 0, Command, Shift)},
		{"us", "cmd+shift+alt+ctrl+z", press(6, 0, Command, Shift, Alternate, Control)},
		{"us", "ctrl+c", press(8, 0, Control)},
		{"us", "alt+1", press(18, 0, Alternate)},
		{"us", "cmd+?", press(44, 0, Command, Shift)},
		{"us", "cmd++", press(24, 0, Command, Shift)}, // not the number pad's +
		{"us", "cmd+-", press(27, 0, Command)},
		{"us", "cmd+é", nil},

		{"french", "cmd+a", press(12, 0, Command)},
		{"french", "cmd+q", press(0, 0, Command)},
		{"french", "cmd+z", press(13, 0, Command)},
		{"french", "cmd+1", press(18, 0, Command, Shift)},
		{"french", "cmd+é", press(19, 0, Command)},
		{"french", "ctrl+?", press(46, 0, Shift, Control)},
		{"french", "cmd+[", nil},

		{"german", "cmd+z", press(16, 0, Command)},
		{"german", "cmd+y", press(6, 0, Command)},
		{"german", "cmd+ö", press(41, 0, Command)},
		{"german", "cmd+/", press(26, 0, Command, Shift)},
		{"german", "cmd++", press(30, 0, Command)},

		{"russian", "cmd+p", press(35, 0, Command)},
		{"russian", "cmd+shift+p", press(35, 0, Command, Shift)},
		{"russian", "ctrl+з", press(35, 0, Control)},
		{"russian", "ctrl+p", nil},
	} {
		t.Run(tt.layout+" "+tt.keys, func(t *testing.T) {
			w := newWorld()
			w.layout = layouts[tt.layout]
			err := w.sender().Keys(t.Context(), tt.keys, "")
			if tt.want == nil {
				if err != platform.ErrInputNoKey || len(w.events) != 0 {
					t.Errorf("err %v, %d events", err, len(w.events))
				}
				return
			}
			if err != nil || !reflect.DeepEqual(w.events, tt.want) {
				t.Errorf("err %v\ngot  %+v\nwant %+v", err, w.events, tt.want)
			}
		})
	}

	t.Run("named keys", func(t *testing.T) {
		const arrow = NumericPad | Function
		want := map[string]key{
			"return": {36, 0}, "tab": {48, 0}, "space": {49, 0}, "delete": {51, 0}, "forwarddelete": {117, Function},
			"escape": {53, 0}, "left": {123, arrow}, "right": {124, arrow}, "down": {125, arrow}, "up": {126, arrow},
			"home": {115, Function}, "end": {119, Function}, "pageup": {116, Function}, "pagedown": {121, Function},
			"f1": {122, Function}, "f2": {120, Function}, "f3": {99, Function}, "f4": {118, Function},
			"f5": {96, Function}, "f6": {97, Function}, "f7": {98, Function}, "f8": {100, Function},
			"f9": {101, Function}, "f10": {109, Function}, "f11": {103, Function}, "f12": {111, Function},
			"f13": {105, Function}, "f14": {107, Function}, "f15": {113, Function}, "f16": {106, Function},
			"f17": {64, Function}, "f18": {79, Function}, "f19": {80, Function}, "f20": {90, Function},
		}
		if len(namedKeys) != len(want) {
			t.Errorf("%d named keys, want %d", len(namedKeys), len(want))
		}
		for name, k := range want {
			w := newWorld()
			w.layoutErr = errors.New("no layout is needed")
			if err := w.sender().Keys(t.Context(), name, model.AnyApp); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !reflect.DeepEqual(w.events, press(k.code, k.flags)) || w.layoutReads != 0 {
				t.Errorf("%s: %+v, %d reads of the layout", name, w.events, w.layoutReads)
			}
		}
		w := newWorld()
		if err := w.sender().Keys(t.Context(), "cmd+shift+left", iTerm); err != nil ||
			!reflect.DeepEqual(w.events, press(123, arrow, Command, Shift)) {
			t.Errorf("err %v, %+v", err, w.events)
		}
	})

	t.Run("media keys", func(t *testing.T) {
		for op, code := range map[string]uint16{model.OpMediaPlay: 16, model.OpMediaNext: 17, model.OpMediaBack: 18} {
			w := newWorld()
			if err := w.sender().Media(op); err != nil {
				t.Fatal(err)
			}
			want := []Event{{Kind: MediaEvent, Code: code, Down: true}, {Kind: MediaEvent, Code: code}}
			if !reflect.DeepEqual(w.events, want) {
				t.Errorf("%s: %+v", op, w.events)
			}
		}
	})

	t.Run("the layout is read at each press", func(t *testing.T) {
		w := newWorld()
		s := w.sender()
		for _, l := range []Layout{us, french} {
			w.layout = l
			if err := s.Keys(t.Context(), "cmd+a", ""); err != nil {
				t.Fatal(err)
			}
		}
		want := append(press(0, 0, Command), press(12, 0, Command)...)
		if w.layoutReads != 2 || !reflect.DeepEqual(w.events, want) {
			t.Errorf("%d reads, %+v", w.layoutReads, w.events)
		}
	})

	t.Run("a failed post lets every key go", func(t *testing.T) {
		all := press(35, 0, Command, Shift)
		for fail := 1; fail <= len(all); fail++ {
			w := newWorld()
			w.fail = fail
			if err := w.sender().Keys(t.Context(), "cmd+shift+p", ""); err != platform.ErrInputFailed {
				t.Fatalf("event %d: err %v", fail, err)
			}
			down := map[uint16]bool{}
			for i, e := range w.events {
				down[e.Code] = e.Down
				if e.Down && i >= fail {
					t.Errorf("event %d failed, and %+v still went down", fail, e)
				}
			}
			for code, held := range down {
				if held {
					t.Errorf("event %d failed: key %d stays down", fail, code)
				}
			}
		}
		w := newWorld()
		w.fail = 1
		if err := w.sender().Text(t.Context(), strings.Repeat("a", 30), true, model.AnyApp); err != platform.ErrInputFailed || len(w.events) != 2 {
			t.Errorf("text: err %v, %d events", err, len(w.events))
		}
	})
}

// sends are the three ways to send, each with what it needs.
var sends = map[string]func(context.Context, *Sender, string) error{
	"shortcut": func(ctx context.Context, s *Sender, app string) error { return s.Keys(ctx, "cmd+p", app) },
	"text":     func(ctx context.Context, s *Sender, app string) error { return s.Text(ctx, "hello", true, app) },
	"media":    func(_ context.Context, s *Sender, _ string) error { return s.Media(model.OpMediaPlay) },
}

func TestRule102(t *testing.T) {
	// Each bad state, in the order of the checks.
	states := []struct {
		name string
		set  func(*world)
		want string
	}{
		{"switch off", func(w *world) { w.on = false }, "Not allowed on this Mac"},
		{"no permission", func(w *world) { w.allowed = false }, "Not allowed on this Mac"},
		{"locked", func(w *world) { w.front = "com.apple.loginwindow" }, "The Mac is locked"},
		{"another app", func(w *world) { w.front = textEdit }, "Only in iTerm"},
		{"password field", func(w *world) { w.password = true }, "A password field is active"},
		{"held keys", func(w *world) { w.held(-1) }, "A key is held on the Mac"},
	}

	t.Run("before the first key", func(t *testing.T) {
		for _, state := range states {
			for name, send := range sends {
				w := newWorld()
				state.set(w)
				err := send(t.Context(), w.sender(), iTerm)
				if name == "media" && state.name != "switch off" && state.name != "no permission" {
					// A media key is checked for the switch and the permission only.
					if err != nil || len(w.events) != 2 || w.now != 0 {
						t.Errorf("media, %s: %v, %d events at %v", state.name, err, len(w.events), w.now)
					}
					continue
				}
				if err == nil || err.Error() != state.want || len(w.events) != 0 {
					t.Errorf("%s, %s: err %v, %d events", state.name, name, err, len(w.events))
				}
			}
		}
		for _, name := range []string{"shortcut", "text"} {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			w := newWorld()
			if err := sends[name](ctx, w.sender(), iTerm); !errors.Is(err, context.Canceled) || len(w.events) != 0 {
				t.Errorf("quitting, %s: err %v, %d events", name, err, len(w.events))
			}
		}
	})

	t.Run("in this order", func(t *testing.T) {
		// Of all the states from the i-th on, the i-th is named. "Locked" and
		// "another app" both set the front app, so the later one is left out
		// where the earlier one applies.
		for i, first := range states {
			w := newWorld()
			for j := len(states) - 1; j >= i; j-- {
				states[j].set(w)
			}
			err := w.sender().Text(t.Context(), "x", false, iTerm)
			if err == nil || err.Error() != first.want {
				t.Errorf("from %q on: %v", first.name, err)
			}
		}
	})

	t.Run("a media key looks at the switch and the permission only", func(t *testing.T) {
		for op := range mediaKeys {
			// A locked Mac, a password field and held keys at once.
			w := newWorld()
			w.front, w.password = lockScreen, true
			w.held(-1)
			if err := w.sender().Media(op); err != nil || len(w.events) != 2 || w.now != 0 {
				t.Errorf("%s: %v, %d events at %v", op, err, len(w.events), w.now)
			}
			for _, off := range []func(*world){func(w *world) { w.on = false }, func(w *world) { w.allowed = false }} {
				w := newWorld()
				off(w)
				if err := w.sender().Media(op); err != platform.ErrInputNotAllowed || len(w.events) != 0 {
					t.Errorf("%s: %v, %d events", op, err, len(w.events))
				}
			}
			w = newWorld()
			s := w.sender()
			s.o.Front = nil
			if err := s.Media(op); err != nil || len(w.events) != 2 {
				t.Errorf("%s without Front: %v, %d events", op, err, len(w.events))
			}
		}
		w := newWorld()
		s := w.sender()
		s.o.On = nil
		if err := s.Media(model.OpMediaPlay); err != platform.ErrInputNotAllowed || len(w.events) != 0 {
			t.Errorf("without On: %v, %d events", err, len(w.events))
		}
	})

	t.Run("nothing without On and Front", func(t *testing.T) {
		for _, drop := range []func(*Options){func(o *Options) { o.On = nil }, func(o *Options) { o.Front = nil }} {
			w := newWorld()
			s := w.sender()
			drop(&s.o)
			if err := s.Keys(t.Context(), "escape", ""); err != platform.ErrInputNotAllowed || len(w.events) != 0 {
				t.Errorf("err %v, %d events", err, len(w.events))
			}
		}
	})

	// A text of five pieces and Return: the state changes after each piece.
	const text = "aaaaaaaaaaaaaaaaaaaabbbbbbbbbbbbbbbbbbbbcc\tdd"
	wantPieces := []string{"aaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbb", "cc", "\t", "dd", "\n"}
	changes := []struct {
		name string
		do   func(*world, context.CancelFunc)
		want error
	}{
		{"another app", func(w *world, _ context.CancelFunc) { w.front = textEdit }, platform.ErrInputStopped},
		{"no front app", func(w *world, _ context.CancelFunc) { w.front = "" }, platform.ErrInputStopped},
		{"locked", func(w *world, _ context.CancelFunc) { w.front = lockScreen }, platform.ErrInputLocked},
		{"password field", func(w *world, _ context.CancelFunc) { w.password = true }, platform.ErrInputPassword},
		{"quitting", func(_ *world, quit context.CancelFunc) { quit() }, context.Canceled},
		{"held keys", func(w *world, _ context.CancelFunc) { w.held(-1) }, platform.ErrInputHeld},
		{"switch off", func(w *world, _ context.CancelFunc) { w.on = false }, platform.ErrInputNotAllowed},
		{"permission gone", func(w *world, _ context.CancelFunc) { w.allowed = false }, platform.ErrInputNotAllowed},
	}
	for _, change := range changes {
		for _, app := range []string{iTerm, model.AnyApp} {
			t.Run(change.name+" between pieces, "+app, func(t *testing.T) {
				for after := 1; after < len(wantPieces); after++ {
					ctx, cancel := context.WithCancel(t.Context())
					w := newWorld()
					w.after = func(n int) {
						if n == 2*after {
							change.do(w, cancel)
						}
					}
					err := w.sender().Text(ctx, text, true, app)
					cancel()
					if !errors.Is(err, change.want) {
						t.Errorf("after piece %d: err %v", after, err)
					}
					if got := typed(t, w.events); !reflect.DeepEqual(got, wantPieces[:after]) {
						t.Errorf("after piece %d: typed %q", after, got)
					}
				}
			})
		}
	}

	// The states can change between down and up too: the key is still let go,
	// and nothing follows.
	t.Run("between down and up", func(t *testing.T) {
		w := newWorld()
		w.after = func(n int) {
			if n == 1 {
				w.password = true
			}
		}
		if err := w.sender().Text(t.Context(), text, true, model.AnyApp); err != platform.ErrInputPassword {
			t.Errorf("err %v", err)
		}
		if got := typed(t, w.events); len(got) != 1 {
			t.Errorf("typed %q", got)
		}
	})

	t.Run("a shortcut that has begun is finished", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w := newWorld()
		w.after = func(n int) {
			if n == 1 {
				cancel()
				w.front, w.password, w.on = textEdit, true, false
			}
		}
		if err := w.sender().Keys(ctx, "cmd+shift+p", iTerm); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(w.events, press(35, 0, Command, Shift)) {
			t.Errorf("%+v", w.events)
		}
	})

	t.Run("held keys are waited for up to a second", func(t *testing.T) {
		for name, send := range sends {
			if name == "media" {
				continue // not looked at for a media key
			}
			for _, tt := range []struct {
				held time.Duration
				sent bool
			}{
				{10 * time.Millisecond, true}, {time.Second, true},
				{time.Second + time.Millisecond*30, false}, {-1, false},
			} {
				w := newWorld()
				w.held(tt.held)
				err := send(t.Context(), w.sender(), iTerm)
				// The keys are looked at every 20 ms.
				first := (tt.held + 20*time.Millisecond - 1).Truncate(20 * time.Millisecond)
				if tt.sent && (err != nil || len(w.events) == 0 || w.at[0] != first) {
					t.Errorf("%s, held %v: err %v, first key at %v", name, tt.held, err, w.at)
				}
				if !tt.sent && (err != platform.ErrInputHeld || len(w.events) != 0 || w.now > 1100*time.Millisecond || w.now <= time.Second) {
					t.Errorf("%s, held %v: err %v, %d events at %v", name, tt.held, err, len(w.events), w.now)
				}
			}
		}
	})

	t.Run("held keys between pieces that are let go", func(t *testing.T) {
		w := newWorld()
		w.after = func(n int) {
			if n == 2 {
				w.held(500 * time.Millisecond)
			}
		}
		if err := w.sender().Text(t.Context(), text, true, iTerm); err != nil {
			t.Fatal(err)
		}
		if got := typed(t, w.events); !reflect.DeepEqual(got, wantPieces) {
			t.Errorf("typed %q", got)
		}
	})

	// What changes while held keys are waited for is judged too.
	t.Run("judged anew after the wait", func(t *testing.T) {
		for _, app := range []string{iTerm, model.AnyApp} {
			w := newWorld()
			w.held(200 * time.Millisecond)
			s := w.sender()
			s.o.Password = func() bool { return w.now >= 100*time.Millisecond }
			if err := s.Text(t.Context(), "x", false, app); err != platform.ErrInputPassword || len(w.events) != 0 {
				t.Errorf("password during the wait: %v, %d events", err, len(w.events))
			}
		}
		// Before the first key another app is no "came forward": with any app
		// the text goes to the one in front when the keys are let go.
		w := newWorld()
		w.held(200 * time.Millisecond)
		s := w.sender()
		s.o.Front = func() (App, bool) {
			if w.now < 100*time.Millisecond {
				return App{ID: iTerm}, true
			}
			return App{ID: textEdit}, true
		}
		if err := s.Text(t.Context(), "x", false, model.AnyApp); err != nil || len(w.events) != 2 {
			t.Errorf("any app: %v, %d events", err, len(w.events))
		}
	})

	t.Run("quitting while held keys are waited for", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w := newWorld()
		w.held(-1)
		s := w.sender()
		s.o.Password = func() bool {
			if w.now >= 100*time.Millisecond {
				cancel()
			}
			return false
		}
		if err := s.Text(ctx, "x", false, model.AnyApp); !errors.Is(err, context.Canceled) || w.now > 200*time.Millisecond {
			t.Errorf("err %v at %v", err, w.now)
		}
	})
}

func TestTiming(t *testing.T) {
	ms := func(n ...int) []time.Duration {
		var out []time.Duration
		for _, v := range n {
			out = append(out, time.Duration(v)*time.Millisecond)
		}
		return out
	}
	for _, tt := range []struct {
		name string
		send func(*Sender) error
		at   []time.Duration
		end  time.Duration
	}{
		{"shortcut", func(s *Sender) error { return s.Keys(context.Background(), "cmd+shift+p", "") },
			ms(0, 8, 16, 24, 32, 40), 40 * time.Millisecond},
		{"text", func(s *Sender) error { return s.Text(context.Background(), "a\tb", false, model.AnyApp) },
			ms(0, 0, 8, 8, 16, 16), 24 * time.Millisecond},
		{"text with Return", func(s *Sender) error { return s.Text(context.Background(), "a\tb", true, model.AnyApp) },
			ms(0, 0, 8, 8, 16, 16, 54, 54), 54 * time.Millisecond},
		{"media", func(s *Sender) error { return s.Media(model.OpMediaNext) }, ms(0, 0), 0},
	} {
		w := newWorld()
		if err := tt.send(w.sender()); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(w.at, tt.at) || w.now != tt.end {
			t.Errorf("%s: events at %v, end %v", tt.name, w.at, w.now)
		}
	}
}

// One at a time for the whole program: what is pressed while something is sent,
// by this Sender or another, is told "Still typing".
func TestOneAtATime(t *testing.T) {
	for name, first := range sends {
		w, other := newWorld(), newWorld()
		s := w.sender()
		w.after = func(n int) {
			if n != 1 {
				return
			}
			for second, send := range sends {
				for _, sender := range []*Sender{s, other.sender()} {
					if err := send(t.Context(), sender, iTerm); err != platform.ErrInputBusy || err.Error() != "Still typing" {
						t.Errorf("%s during %s: %v", second, name, err)
					}
				}
			}
		}
		if err := first(t.Context(), s, iTerm); err != nil {
			t.Fatal(err)
		}
		if len(other.events) != 0 {
			t.Errorf("%d events beside %s", len(other.events), name)
		}
		// Afterwards the next one is let in, also after a refusal.
		other.allowed = false
		if err := first(t.Context(), other.sender(), iTerm); err != platform.ErrInputNotAllowed {
			t.Errorf("after %s: %v", name, err)
		}
		if err := first(t.Context(), newWorld().sender(), iTerm); err != nil {
			t.Errorf("after %s: %v", name, err)
		}
	}
}

func TestErrorTexts(t *testing.T) {
	// The app without a name is named by its identifier, and an unknown front
	// app is not the named one.
	w := newWorld()
	w.front = ""
	err := w.sender().Keys(t.Context(), "escape", "com.example.unnamed")
	if err != platform.OnlyIn("com.example.unnamed") || err.Error() != "Only in com.example.unnamed" {
		t.Errorf("err %v", err)
	}
	s := w.sender()
	s.o.Name = nil
	if err := s.Text(t.Context(), "x", false, iTerm); err == nil || err.Error() != "Only in "+iTerm || len(w.events) != 0 {
		t.Errorf("err %v", err)
	}

	// A layout that cannot be read has no key.
	w = newWorld()
	w.layoutErr = errors.New("unreadable")
	if err := w.sender().Keys(t.Context(), "cmd+p", ""); err != platform.ErrInputNoKey || len(w.events) != 0 {
		t.Errorf("err %v", err)
	}
	// But the checks come first.
	w.on = false
	if err := w.sender().Keys(t.Context(), "cmd+p", ""); err != platform.ErrInputNotAllowed {
		t.Errorf("err %v", err)
	}
}

func TestForms(t *testing.T) {
	for _, keys := range []string{
		"cmd+p", "cmd+shift+p", "cmd+shift+alt+ctrl+p", "alt+p", "ctrl+p", "cmd+1", "cmd++", "cmd+shift++",
		"cmd+é", "cmd+ß", "ctrl+`", "return", "shift+tab", "space", "f1", "f20", "cmd+forwarddelete", "ctrl+up",
	} {
		if err := CheckKeys(keys); err != nil {
			t.Errorf("%q: %v", keys, err)
		}
	}
	for _, keys := range []string{
		"", "+", "p", "shift+p", "1", "cmd", "cmd+", "cmd+shift", "shift+cmd+p", "ctrl+alt+p", "cmd+cmd+p",
		"command+p", "Cmd+p", "cmd+P", "cmd+É", "cmd+pp", "cmd+f21", "cmd+F1", "cmd+enter", "cmd+ ", "cmd+\n",
		"cmd+\t", "cmd+\u200b", "cmd+\u202e", "cmd+\xff", "cmd-p", "cmd + p", "fn+p",
	} {
		if err := CheckKeys(keys); err != platform.ErrInputKeys {
			t.Errorf("%q: %v", keys, err)
		}
		w := newWorld()
		if err := w.sender().Keys(t.Context(), keys, ""); err != platform.ErrInputKeys || len(w.events) != 0 {
			t.Errorf("sending %q: %v", keys, err)
		}
	}

	for _, tt := range []struct {
		text  string
		enter bool
		want  error
	}{
		{"a", false, nil},
		{"a\tb", false, nil},
		{"a\nb", true, nil},
		{strings.Repeat("é", 2000), false, nil},
		{"👨\u200d👩\u200d👧 ❤\ufe0f 1\ufe0f\u20e3 🏳\ufe0f\u200d🌈", false, nil},
		{"", false, platform.ErrInputText},
		{"", true, platform.ErrInputText},
		{strings.Repeat("a", 2001), false, platform.ErrInputText},
		{"a\nb", false, platform.ErrInputText},
		{"ls\n", false, platform.ErrInputText},
		{"a\r\nb", true, platform.ErrInputText},
		{"a\x00b", true, platform.ErrInputText},
		{"a\x1bb", true, platform.ErrInputText},
		{"a\u007fb", true, platform.ErrInputText},
		{"a\u202eb", true, platform.ErrInputText},      // reversing
		{"a\u2066b", true, platform.ErrInputText},      // reversing
		{"a\u200fb", true, platform.ErrInputText},      // reversing
		{"a\u200bb", true, platform.ErrInputText},      // zero width
		{"a\u200db", true, platform.ErrInputText},      // a joiner that joins no emoji
		{"a\ufeffb", true, platform.ErrInputText},      // zero width
		{"a\u2028b", true, platform.ErrInputText},      // another line break
		{"a\ufe0fb", true, platform.ErrInputText},      // a selector after a letter
		{"a\U000E0041b", true, platform.ErrInputText},  // a tag
		{"a\xffb", true, platform.ErrInputText},        // not UTF-8
		{"a\xed\xa0\x80", true, platform.ErrInputText}, // half a surrogate pair
	} {
		if err := CheckText(tt.text, tt.enter); err != tt.want {
			t.Errorf("%.20q, %v: %v, want %v", tt.text, tt.enter, err, tt.want)
		}
		w := newWorld()
		if err := w.sender().Text(t.Context(), tt.text, tt.enter, model.AnyApp); err != tt.want || tt.want != nil && len(w.events) != 0 {
			t.Errorf("sending %.20q: %v, %d events", tt.text, err, len(w.events))
		}
	}

	w := newWorld()
	if err := w.sender().Text(t.Context(), "x", false, ""); err != platform.ErrInputApp || len(w.events) != 0 {
		t.Errorf("a text without an app: %v", err)
	}
	for _, op := range []string{"", "media.stop", "volume.mute", "play"} {
		if err := w.sender().Media(op); err != platform.ErrInputMedia || len(w.events) != 0 {
			t.Errorf("%q: %v", op, err)
		}
	}
}
