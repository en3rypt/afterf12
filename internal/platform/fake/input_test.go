package fake

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"deck/internal/platform"
)

// The fake only notes what would be sent.
func TestInput(t *testing.T) {
	f := New()
	if !f.CanInput() {
		t.Error("a new fake may not send")
	}
	f.SetCanInput(false)
	if f.CanInput() {
		t.Error("SetCanInput(false) did nothing")
	}
	if got := f.Calls(); len(got) != 0 {
		t.Errorf("asking whether it may send is recorded: %v", got)
	}
	f.AskInput()
	if f.CanInput() {
		t.Error("asking gave the permission")
	}

	ctx := context.Background()
	if err := errors.Join(
		f.SendKeys(ctx, "cmd+shift+p", "*"),
		f.SendText(ctx, "a\nb", true, "com.apple.TextEdit"),
		f.SendMedia("media.play"),
	); err != nil {
		t.Fatal(err)
	}
	want := []Call{
		{Method: "AskInput"},
		{Method: "SendKeys", Args: []any{"cmd+shift+p", "*"}},
		{Method: "SendText", Args: []any{"a\nb", true, "com.apple.TextEdit"}},
		{Method: "SendMedia", Args: []any{"media.play"}},
	}
	if got := f.Calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls %v, want %v", got, want)
	}

	boom := errors.New("boom")
	for _, method := range []string{"SendKeys", "SendText", "SendMedia"} {
		f.Fail(method, boom)
	}
	for name, err := range map[string]error{
		"SendKeys":  f.SendKeys(ctx, "cmd+p", ""),
		"SendText":  f.SendText(ctx, "x", false, "*"),
		"SendMedia": f.SendMedia("media.next"),
	} {
		if !errors.Is(err, boom) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUnsupportedInput(t *testing.T) {
	var p platform.Unsupported
	ctx := context.Background()
	p.AskInput()
	if p.CanInput() {
		t.Error("may send")
	}
	for name, err := range map[string]error{
		"SendKeys":  p.SendKeys(ctx, "cmd+p", "*"),
		"SendText":  p.SendText(ctx, "x", false, "*"),
		"SendMedia": p.SendMedia("media.play"),
	} {
		if !errors.Is(err, platform.ErrUnsupported) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
