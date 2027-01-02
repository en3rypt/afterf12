package fake

import (
	"context"
	"errors"
	"slices"
	"testing"

	"deck/internal/platform"
)

var _ platform.Platform = (*Fake)(nil)

func TestOpenAppEmitsEvents(t *testing.T) {
	f := New()
	var events []platform.EventKind
	f.Subscribe(func(k platform.EventKind) { events = append(events, k) })

	if err := f.OpenApp(context.Background(), "com.apple.Safari"); err != nil {
		t.Fatal(err)
	}
	if want := []platform.EventKind{platform.AppsChanged, platform.FrontChanged}; !slices.Equal(events, want) {
		t.Errorf("events = %v, want %v", events, want)
	}
	if front, ok := f.FrontApp(); !ok || front.ID != "com.apple.Safari" {
		t.Errorf("front = %v, %v", front, ok)
	}
	if !slices.ContainsFunc(f.RunningApps(), func(a platform.App) bool { return a.ID == "com.apple.Safari" }) {
		t.Error("Safari is not running")
	}
	if err := f.OpenApp(context.Background(), "no.such.app"); !errors.Is(err, platform.ErrAppNotFound) {
		t.Errorf("unknown app: err = %v", err)
	}
	if _, err := f.IconPNG("/Applications/None.app", 16); !errors.Is(err, platform.ErrAppNotFound) {
		t.Errorf("unknown icon: err = %v", err)
	}
	if got := len(f.CallsTo("OpenApp")); got != 2 {
		t.Errorf("recorded %d calls, want 2", got)
	}
}

func TestFail(t *testing.T) {
	f := New()
	boom := errors.New("boom")
	f.Fail("SetVolume", boom)
	if err := f.SetVolume(10); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if a, _ := f.Audio(); a.Volume != 38 {
		t.Errorf("a failed call changed the volume to %d", a.Volume)
	}
	if len(f.CallsTo("SetVolume")) != 1 {
		t.Error("a failed call was not recorded")
	}
	f.Fail("SetVolume", nil)
	if err := f.SetVolume(10); err != nil {
		t.Fatal(err)
	}
	f.Fail("Lock", boom)
	f.Reset()
	if err := f.Lock(); err != nil {
		t.Errorf("Reset kept the failure: %v", err)
	}
	if a, _ := f.Audio(); a.Volume != 10 {
		t.Errorf("Reset changed the state, volume = %d", a.Volume)
	}
	if got := len(f.Calls()); got != 1 {
		t.Errorf("calls after Reset = %d, want 1", got)
	}
}

func TestVolumeIsClamped(t *testing.T) {
	f := New()
	for in, want := range map[int]int{-5: 0, 0: 0, 55: 55, 100: 100, 140: 100} {
		if err := f.SetVolume(in); err != nil {
			t.Fatal(err)
		}
		if a, _ := f.Audio(); a.Volume != want {
			t.Errorf("SetVolume(%d) gave %d, want %d", in, a.Volume, want)
		}
	}
}

// A volume above 0 also unmutes, as on the real system (spec 58.3).
func TestVolumeUnmutes(t *testing.T) {
	for _, tt := range []struct {
		pct   int
		muted bool
	}{{40, false}, {0, true}, {-5, true}, {140, false}} {
		f := New()
		if err := f.SetMuted(true); err != nil {
			t.Fatal(err)
		}
		if err := f.SetVolume(tt.pct); err != nil {
			t.Fatal(err)
		}
		if a, _ := f.Audio(); a.Muted != tt.muted {
			t.Errorf("muted, then %d: muted = %v, want %v", tt.pct, a.Muted, tt.muted)
		}
	}
}

func TestHasVolume(t *testing.T) {
	f := New()
	if a, err := f.Audio(); err != nil || !a.HasVolume {
		t.Errorf("a new fake: %+v, %v, want HasVolume", a, err)
	}
	f.SetAudio(platform.Audio{Volume: 100})
	if a, _ := f.Audio(); a.HasVolume {
		t.Errorf("SetAudio did not take HasVolume away: %+v", a)
	}
}

func TestMenuClick(t *testing.T) {
	f := New()
	f.ClickMenu("early")

	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan platform.UI)
	done := make(chan error)
	var clicked []string
	go func() {
		done <- f.Run(ctx, func(u platform.UI) { ready <- u }, func(id string) { clicked = append(clicked, id) })
	}()
	u := <-ready
	u.SetMenu([]platform.MenuItem{{ID: "quit", Title: "Quit"}})
	u.SetAttention(true)
	f.ClickMenu("quit")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(clicked, []string{"quit"}) {
		t.Errorf("clicked = %v", clicked)
	}
	if m := f.Menu(); len(m) != 1 || m[0].ID != "quit" || !f.Attention() {
		t.Errorf("menu = %v, attention = %v", m, f.Attention())
	}
}

func TestSetEnv(t *testing.T) {
	f := New()
	if value, ok := f.ProcessEnv(100, "TMUX"); ok || value != "" {
		t.Errorf("before SetEnv: %q, %v", value, ok)
	}
	f.SetEnv(100, "TMUX", "")
	f.SetEnv(100, "TERM", "xterm")
	for _, tt := range []struct {
		pid         int
		name, value string
		ok          bool
	}{
		{100, "TMUX", "", true},
		{100, "TERM", "xterm", true},
		{100, "HOME", "", false},
		{200, "TERM", "", false},
	} {
		if value, ok := f.ProcessEnv(tt.pid, tt.name); value != tt.value || ok != tt.ok {
			t.Errorf("ProcessEnv(%d, %q) = %q, %v", tt.pid, tt.name, value, ok)
		}
	}
	if calls := f.Calls(); len(calls) != 0 {
		t.Errorf("reading is not a side effect: %v", calls)
	}
}

// No window is shown: the fake answers what it was given.
func TestChooseFolder(t *testing.T) {
	f := New()
	if got, err := f.ChooseFolder(context.Background()); got != "" || err != nil {
		t.Errorf("nothing set: %q %v", got, err)
	}
	f.SetFolder("/Users/me/Work")
	if got, err := f.ChooseFolder(context.Background()); got != "/Users/me/Work" || err != nil {
		t.Errorf("set: %q %v", got, err)
	}
	if n := len(f.CallsTo("ChooseFolder")); n != 2 {
		t.Errorf("%d calls", n)
	}
	broken := errors.New("broken")
	f.Fail("ChooseFolder", broken)
	if got, err := f.ChooseFolder(context.Background()); got != "" || err != broken {
		t.Errorf("failing: %q %v", got, err)
	}
	if _, err := (platform.Unsupported{}).ChooseFolder(context.Background()); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("unsupported: %v", err)
	}
}
