package input

import "errors"

// Why nothing was sent, or not all. Each text is the one for the key.
var (
	ErrNotAllowed = errors.New("Not allowed on this Mac") // the switch or the permission
	ErrPassword   = errors.New("A password field is active")
	ErrLocked     = errors.New("The Mac is locked")
	ErrHeld       = errors.New("A key is held on the Mac")
	ErrStopped    = errors.New("Stopped. Another app came forward")
	ErrNoKey      = errors.New("Not on this keyboard")
	ErrBusy       = errors.New("Still typing")
)

// What is wrong with a stored key. The configuration is to refuse these first.
var (
	ErrLineBreak = errors.New("A line break presses Return. Turn on 'Press Return at the end' to allow it.")
	ErrBadKeys   = errors.New("Not a shortcut")
	ErrBadText   = errors.New("Not a text that can be typed")
	ErrNoApp     = errors.New("Choose where it may type")
	ErrBadMedia  = errors.New("Not a media key")
)

// ErrSend means macOS could not make the event.
var ErrSend = errors.New("Could not send the key")

// OnlyInError means that another app is in front than the one the key names.
type OnlyInError struct {
	ID   string // the bundle identifier the key names
	Name string // that app's name, or its identifier when it has none
}

func (e *OnlyInError) Error() string { return "Only in " + e.Name }
