package input

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework Carbon -framework CoreGraphics -framework Foundation
#include "input_darwin.h"
*/
import "C"

import (
	"errors"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"deck/internal/platform"
)

var errLayout = errors.New("cannot read the keyboard layout")

// post is the last step before macOS, and the only way to CGEventPost. In a test
// program it stops the test before anything of macOS is called.
func post(e Event) error {
	if testing.Testing() {
		panic("input: a test tried to send a key")
	}
	units := utf16.Encode([]rune(e.Text))
	var text *C.uint16_t
	if len(units) > 0 {
		text = (*C.uint16_t)(unsafe.Pointer(&units[0]))
	}
	down := C.int(0)
	if e.Down {
		down = 1
	}
	if C.deckInputSend(C.int(e.Kind), C.uint16_t(e.Code), down, C.uint64_t(e.Flags), text, C.int(len(units))) == 0 {
		return platform.ErrInputFailed
	}
	return nil
}

// Ask has macOS ask the user for the permission to send, and may show a dialog.
// Only the button in the editor leads here. In a test program it stops the test.
func Ask() {
	if testing.Testing() {
		panic("input: a test tried to ask for the permission")
	}
	C.deckInputAsk()
}

// Allowed reports whether macOS lets this program send keys. It asks nobody.
// The answer may stay as it was until the program starts again.
func Allowed() bool { return C.deckInputAllowed() != 0 }

func held() bool { return C.deckInputHeld() != 0 }

func passwordField() bool { return C.deckInputPasswordField() != 0 }

// readLayout reads the present keyboard layout, on the main thread.
func readLayout() (Layout, error) {
	var table [C.deckInputStates][C.deckInputCodes]C.uint32_t
	if C.deckInputLayout(&table[0][0]) == 0 {
		return Layout{}, errLayout
	}
	var states [C.deckInputStates]map[uint16]rune
	for state := range states {
		states[state] = map[uint16]rune{}
		for code, char := range table[state] {
			if char != 0 {
				states[state][uint16(code)] = rune(char)
			}
		}
	}
	return Layout{Plain: states[0], Shift: states[1], Command: states[2], CommandShift: states[3]}, nil
}

func onMainThread() bool { return C.deckInputOnMainThread() != 0 }

// pumpRunLoop runs the calling thread's run loop. The tests need it on the main
// thread, to serve what waits for that thread.
func pumpRunLoop(d time.Duration) { C.deckInputPumpRunLoop(C.double(d.Seconds())) }
