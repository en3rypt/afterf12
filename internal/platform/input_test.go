package platform

import (
	"errors"
	"fmt"
	"testing"
)

// Each error has the text for the key, and is found however it is wrapped.
func TestInputErrorTexts(t *testing.T) {
	for _, c := range []struct {
		err  InputError
		text string
	}{
		{ErrInputNotAllowed, "Not allowed on this Mac"},
		{ErrInputPassword, "A password field is active"},
		{ErrInputLocked, "The Mac is locked"},
		{ErrInputHeld, "A key is held on the Mac"},
		{ErrInputStopped, "Stopped: another app came forward"},
		{ErrInputNoKey, "Not on this keyboard"},
		{ErrInputBusy, "Still typing"},
		{ErrInputFailed, "Couldn't send it"},
		{ErrInputKeys, "Not a shortcut"},
		{ErrInputText, "Not a text that can be typed"},
		{ErrInputApp, "Choose where it may type"},
		{ErrInputMedia, "Not a media key"},
		{OnlyIn("iTerm"), "Only in iTerm"},
		{OnlyIn(""), "App not found"},
	} {
		if c.err.Error() != c.text {
			t.Errorf("%q, want %q", c.err.Error(), c.text)
		}
		var got InputError
		if wrapped := fmt.Errorf("step 1: %w", c.err); !errors.Is(wrapped, c.err) || !errors.As(wrapped, &got) || got != c.err {
			t.Errorf("%q is not found when wrapped", c.text)
		}
	}
}

func TestUnsupportedInputInfo(t *testing.T) {
	if got := (Unsupported{}).InputInfo(); got != (InputInfo{}) {
		t.Errorf("%+v", got)
	}
}
