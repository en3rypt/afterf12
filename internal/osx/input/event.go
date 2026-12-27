package input

// Kind says what an Event is.
type Kind int

// Kinds of event. The zero Kind is none of them, and nothing is sent for it.
const (
	KeyEvent   Kind = iota + 1 // a key, by its code
	TextEvent                  // characters
	MediaEvent                 // a media key
)

// Flags are the modifiers of an event, with macOS's values (CGEventFlags).
type Flags uint64

// The flags.
const (
	Shift      Flags = 1 << 17
	Control    Flags = 1 << 18
	Alternate  Flags = 1 << 19
	Command    Flags = 1 << 20
	NumericPad Flags = 1 << 21 // set by the keyboard itself for the arrows
	Function   Flags = 1 << 23 // set by the keyboard itself for arrows, F keys, Home and the like
)

// Event is one key going down or up.
type Event struct {
	Kind  Kind
	Code  uint16 // KeyEvent: the key code. MediaEvent: the media key's number
	Down  bool
	Flags Flags
	Text  string // TextEvent: the characters
}
