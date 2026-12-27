package fake

import (
	"bytes"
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

	// What is noted below needs the permission and the app that the text names.
	f.SetCanInput(true)
	f.SetFront("com.apple.TextEdit")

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

// The fake refuses as the real platform does, and a refused call is neither
// recorded nor written.
func TestInputRefused(t *testing.T) {
	ctx := context.Background()
	const notAllowed = platform.ErrInputNotAllowed
	for _, c := range []struct {
		name              string
		set               func(*Fake)
		app               string
		keys, text, media error
	}{
		{"switch off", func(f *Fake) { f.SetInputOn(func() bool { return false }) }, "*", notAllowed, notAllowed, notAllowed},
		{"no permission", func(f *Fake) { f.SetCanInput(false) }, "*", notAllowed, notAllowed, notAllowed},
		{"the switch before the app", func(f *Fake) { f.SetInputOn(func() bool { return false }) }, "com.apple.TextEdit", notAllowed, notAllowed, notAllowed},
		{"another app", func(*Fake) {}, "com.apple.TextEdit", platform.OnlyIn("TextEdit"), platform.OnlyIn("TextEdit"), nil},
		{"an app that the fake has not", func(*Fake) {}, "com.example.other", platform.OnlyIn(""), platform.OnlyIn(""), nil},
		{"no front app", func(f *Fake) { f.SetFront("") }, "com.apple.Notes", platform.OnlyIn("Notes"), platform.OnlyIn("Notes"), nil},
	} {
		f := New()
		var log bytes.Buffer
		f.NoteInput(&log)
		c.set(f)
		// What Fail was given comes after the checks.
		boom := errors.New("boom")
		for _, method := range []string{"SendKeys", "SendText"} {
			f.Fail(method, boom)
		}
		if c.media != nil {
			f.Fail("SendMedia", boom)
		}
		for name, got := range map[string][2]error{
			"SendKeys":  {f.SendKeys(ctx, "cmd+p", c.app), c.keys},
			"SendText":  {f.SendText(ctx, "x", true, c.app), c.text},
			"SendMedia": {f.SendMedia("media.play"), c.media},
		} {
			if got[0] != got[1] {
				t.Errorf("%s, %s: %v, want %v", c.name, name, got[0], got[1])
			}
		}
		want := 0
		if c.media == nil {
			want = 1 // a media key names no app
		}
		if got := len(f.Calls()); got != want || bytes.Count(log.Bytes(), []byte("\n")) != want {
			t.Errorf("%s: %d calls, written %q", c.name, got, log.String())
		}
	}

	// A call that fails is not noted either.
	f := New()
	var log bytes.Buffer
	f.NoteInput(&log)
	boom := errors.New("boom")
	f.Fail("SendKeys", boom)
	if err := f.SendKeys(ctx, "cmd+p", ""); err != boom || len(f.Calls()) != 0 || log.Len() != 0 {
		t.Errorf("%v, calls %v, written %q", err, f.Calls(), log.String())
	}
}

// A text that names no app is refused before the other checks, and is neither
// recorded nor written.
func TestInputTextWithoutApp(t *testing.T) {
	f := New()
	var log bytes.Buffer
	f.NoteInput(&log)
	f.SetCanInput(false)
	f.SetInputOn(func() bool { return false })
	f.Fail("SendText", errors.New("boom"))
	if err := f.SendText(context.Background(), "x", false, ""); err != platform.ErrInputApp ||
		len(f.Calls()) != 0 || log.Len() != 0 {
		t.Errorf("%v, calls %v, written %q", err, f.Calls(), log.String())
	}
}

// The file of the end-to-end test, line for line.
func TestInputNoted(t *testing.T) {
	ctx := context.Background()
	f := New()
	// Without NoteInput nothing is written, and the call is recorded.
	if err := f.SendMedia("media.next"); err != nil || len(f.Calls()) != 1 {
		t.Fatal(err, f.Calls())
	}

	var log bytes.Buffer
	f.NoteInput(&log)
	// The switch may ask the fake.
	f.SetInputOn(func() bool { return f.CanInput() })
	if err := f.SendKeys(ctx, "cmd+shift+p", "*"); err != nil {
		t.Fatal(err)
	}
	f.SetFront("com.apple.TextEdit")
	if err := errors.Join(
		f.SendText(ctx, "a\nb", true, "com.apple.TextEdit"),
		f.SendText(ctx, "é 😀", false, "*"),
		f.SendKeys(ctx, "escape", ""),
		f.SendMedia("media.play"),
	); err != nil {
		t.Fatal(err)
	}
	f.AskInput()
	const want = `{"keys":"cmd+shift+p","app":"*"}
{"text":"a\nb","enter":true,"app":"com.apple.TextEdit"}
{"text":"é 😀","enter":false,"app":"*"}
{"keys":"escape","app":""}
{"media":"media.play"}
{"ask":true}
`
	if log.String() != want {
		t.Errorf("written:\n%s\nwant:\n%s", log.String(), want)
	}
}

func TestInputInfo(t *testing.T) {
	f := New()
	if got, want := f.InputInfo(), (platform.InputInfo{Pane: "Accessibility", Stable: true, App: true}); got != want {
		t.Errorf("a new fake: %+v", got)
	}
	other := platform.InputInfo{Pane: "System & App Protection Override"}
	f.SetInputInfo(other)
	if got := f.InputInfo(); got != other {
		t.Errorf("%+v", got)
	}
	if got := f.Calls(); len(got) != 0 {
		t.Errorf("asking is recorded: %v", got)
	}
}
