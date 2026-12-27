package input

import (
	"context"
	"sync"
	"time"

	"deck/internal/model"
	"deck/internal/platform"
)

// mediaKeys are the numbers of the media keys in ev_keymap.h.
var mediaKeys = map[string]uint16{model.OpMediaPlay: 16, model.OpMediaNext: 17, model.OpMediaBack: 18}

// lockScreen is in front while the Mac is locked.
const lockScreen = "com.apple.loginwindow"

const (
	keyGap   = 8 * time.Millisecond  // between the events of a shortcut, and after a piece of text
	enterGap = 30 * time.Millisecond // before the Return at the end of a text
	heldFor  = time.Second           // how long held keys are waited for
	heldPoll = 20 * time.Millisecond
)

// App is an application, so that apps.Front serves as Options.Front.
type App = platform.App

// Clock is the time that sending takes.
type Clock interface {
	Now() time.Time
	Sleep(time.Duration)
}

type realClock struct{}

func (realClock) Now() time.Time        { return time.Now() }
func (realClock) Sleep(d time.Duration) { time.Sleep(d) }

// Options is what a Sender asks and uses. Without On nothing is sent, and without
// Front no shortcut and no text. Each field but these two and Name that is nil is
// macOS's own. The functions are called from the goroutine that sends.
type Options struct {
	On       func() bool            // whether the user's switch is on
	Front    func() (App, bool)     // the app in front
	Name     func(id string) string // an app's name for "Only in …"; "" or nil: the identifier
	Allowed  func() bool            // whether macOS lets the program send
	Password func() bool            // whether a password field is active
	Held     func() bool            // whether ⌘, ⇧, ⌥ or ⌃ is held
	Layout   func() (Layout, error) // the present keyboard layout
	Clock    Clock                  // the time
	Post     func(Event) error      // sends one event
}

// Sender sends keys. It may be used from any goroutine. Only one thing is sent
// at a time in the whole program, by all Senders: a second is refused with
// platform.ErrInputBusy. Its errors are platform.InputError, except those of a
// context that has ended and of a Post that was given.
type Sender struct{ o Options }

var sending sync.Mutex

// New returns a Sender.
func New(o Options) *Sender {
	if o.Allowed == nil {
		o.Allowed = Allowed
	}
	if o.Password == nil {
		o.Password = passwordField
	}
	if o.Held == nil {
		o.Held = held
	}
	if o.Layout == nil {
		o.Layout = readLayout
	}
	if o.Clock == nil {
		o.Clock = realClock{}
	}
	if o.Post == nil {
		o.Post = post
	}
	return &Sender{o}
}

// Keys presses the shortcut keys, such as "cmd+shift+p", while app is in front.
// An app of "" or model.AnyApp is any. A character is looked up in the keyboard
// layout of this moment.
func (s *Sender) Keys(ctx context.Context, keys, app string) error {
	what, err := parseKeys(keys)
	if err != nil {
		return err
	}
	if !sending.TryLock() {
		return platform.ErrInputBusy
	}
	defer sending.Unlock()

	// Looked up before the checks, so that nothing lies between them and the
	// first key.
	mods, pressed := what.mods, what.named
	found := true
	if what.char != 0 {
		var shift bool
		layout, err := s.o.Layout()
		if err == nil {
			pressed.code, shift, found = layout.find(what.char, mods&Command != 0)
		} else {
			found = false
		}
		if shift {
			mods |= Shift
		}
	}
	if _, err := s.check(ctx, app, nil); err != nil {
		return err
	}
	if !found {
		return platform.ErrInputNoKey
	}
	return s.press(mods, pressed)
}

// Text types text while app is in front, or whatever is with model.AnyApp, and
// with enter presses Return at the end. It stops when another app comes forward,
// a check fails or ctx ends, and then returns why: what was sent stays sent.
func (s *Sender) Text(ctx context.Context, text string, enter bool, app string) error {
	if err := CheckText(text, enter); err != nil {
		return err
	}
	if app == "" {
		return platform.ErrInputApp
	}
	if !sending.TryLock() {
		return platform.ErrInputBusy
	}
	defer sending.Unlock()

	var typingIn *string // the app in front at the first piece
	send := func(p part) error {
		front, err := s.check(ctx, app, typingIn)
		if err != nil {
			return err
		}
		typingIn = &front
		e := Event{Kind: TextEvent, Text: p.text}
		if p.text == "" {
			e = Event{Kind: KeyEvent, Code: p.key}
		}
		return s.tap(e)
	}
	for _, p := range parts(text) {
		if err := send(p); err != nil {
			return err
		}
		s.o.Clock.Sleep(keyGap)
	}
	if !enter {
		return nil
	}
	s.o.Clock.Sleep(enterGap)
	return send(part{key: returnKey})
}

// Media presses the media key of op, one of model.OpMediaPlay, OpMediaNext and
// OpMediaBack. Only the switch and the permission are looked at: a media key
// does no harm on a locked Mac, in a password field or beside held keys.
func (s *Sender) Media(op string) error {
	code, ok := mediaKeys[op]
	if !ok {
		return platform.ErrInputMedia
	}
	if !sending.TryLock() {
		return platform.ErrInputBusy
	}
	defer sending.Unlock()
	if s.o.On == nil || !s.o.On() || !s.o.Allowed() {
		return platform.ErrInputNotAllowed
	}
	return s.tap(Event{Kind: MediaEvent, Code: code})
}

// check is what comes before every key of a shortcut or a text, in this order:
// the switch, the permission, a locked Mac, the app, a password field and held
// keys. Held keys are waited for up to a second, and then everything is judged
// anew. typingIn is the app a text is being typed into, nil before its first key.
// It returns the app in front.
func (s *Sender) check(ctx context.Context, app string, typingIn *string) (string, error) {
	var heldSince time.Time
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if s.o.On == nil || !s.o.On() || !s.o.Allowed() || s.o.Front == nil {
			return "", platform.ErrInputNotAllowed
		}
		front := ""
		if a, ok := s.o.Front(); ok {
			front = a.ID
		}
		switch {
		case front == lockScreen:
			return "", platform.ErrInputLocked
		case typingIn != nil && front != *typingIn:
			return "", platform.ErrInputStopped
		case app != "" && app != model.AnyApp && front != app:
			return "", s.onlyIn(app)
		case s.o.Password():
			return "", platform.ErrInputPassword
		case !s.o.Held():
			// The answers above took time, and ctx may have ended in it.
			return front, ctx.Err()
		}
		now := s.o.Clock.Now()
		if heldSince.IsZero() {
			heldSince = now
		} else if now.Sub(heldSince) > heldFor {
			return "", platform.ErrInputHeld
		}
		s.o.Clock.Sleep(heldPoll)
	}
}

func (s *Sender) onlyIn(id string) error {
	name := ""
	if s.o.Name != nil {
		name = s.o.Name(id)
	}
	if name == "" {
		name = id
	}
	return platform.OnlyIn(name)
}

// tap sends e down and up. Up is sent whatever down gave, so that nothing stays
// held.
func (s *Sender) tap(e Event) error {
	e.Down = true
	down := s.o.Post(e)
	e.Down = false
	if up := s.o.Post(e); down == nil {
		return up
	}
	return down
}

// press sends the modifiers down, the key down and up and the modifiers up,
// 8 ms apart. A shortcut that has begun is finished, and after a failure what
// went down is still sent up.
func (s *Sender) press(mods Flags, k key) error {
	var events []Event
	var flags Flags
	add := func(code uint16, down bool, flags Flags) {
		events = append(events, Event{Kind: KeyEvent, Code: code, Down: down, Flags: flags})
	}
	for _, m := range modifiers {
		if mods&m.flag != 0 {
			flags |= m.flag
			add(m.code, true, flags)
		}
	}
	add(k.code, true, flags|k.flags)
	add(k.code, false, flags|k.flags)
	for i := len(modifiers) - 1; i >= 0; i-- {
		if m := modifiers[i]; mods&m.flag != 0 {
			flags &^= m.flag
			add(m.code, false, flags)
		}
	}

	var failed error
	for i, e := range events {
		if failed != nil && e.Down {
			continue
		}
		if i > 0 {
			s.o.Clock.Sleep(keyGap)
		}
		if err := s.o.Post(e); err != nil && failed == nil {
			failed = err
		}
	}
	return failed
}
