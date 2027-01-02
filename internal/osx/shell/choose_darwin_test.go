package shell

import (
	"context"
	"errors"
	"testing"
	"time"

	"deck/internal/platform"
)

// noWindow puts functions in place of the window, so that none is shown, and
// says whether the loop runs.
func noWindow(t *testing.T, running bool, open, closed func(token uint64)) {
	t.Helper()
	oldOpen, oldClose, oldRunning := openPanel, closePanel, loop.running.Load()
	t.Cleanup(func() {
		openPanel, closePanel = oldOpen, oldClose
		loop.running.Store(oldRunning)
	})
	openPanel, closePanel = open, closed
	loop.running.Store(running)
}

func never(t *testing.T) func(uint64) {
	return func(uint64) { t.Error("the window was touched") }
}

func TestChooseFolder(t *testing.T) {
	// The end of a window reaches the call that opened it: its path, or "".
	for _, path := range []string{"/Users/me/Work", ""} {
		noWindow(t, true, func(token uint64) {
			go func() {
				chose(token+100, "/another") // of a window nobody waits for
				chose(token, path)
				chose(token, "/twice")
			}()
		}, never(t))
		if got, err := ChooseFolder(t.Context()); got != path || err != nil {
			t.Errorf("%q: %q %v", path, got, err)
		}
	}

	// A context that ends closes the window it opened.
	ctx, cancel := context.WithCancel(t.Context())
	var opened, closed uint64
	noWindow(t, true, func(token uint64) { opened = token; cancel() }, func(token uint64) { closed = token })
	if got, err := ChooseFolder(ctx); got != "" || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %q %v", got, err)
	}
	if opened == 0 || closed != opened {
		t.Errorf("opened %d, closed %d", opened, closed)
	}
	chose(opened, "/late") // the end of a closed window blocks nothing
	if len(chooser.waiting) != 0 {
		t.Errorf("%d calls still waiting", len(chooser.waiting))
	}

	// One that has ended opens none.
	noWindow(t, true, never(t), never(t))
	if _, err := ChooseFolder(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("ended before: %v", err)
	}
	// Nor is one opened while nothing runs that could show it.
	noWindow(t, false, never(t), never(t))
	if _, err := ChooseFolder(t.Context()); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without the loop: %v", err)
	}
}

// Shows the window for 3 s, after which it is closed. Nobody has to touch it.
func TestChooseFolderWindow(t *testing.T) {
	if !manual {
		t.Skip("set DECK_UI_TESTS=1 to show the window for choosing a folder for 3 s")
	}
	old := loop.running.Load()
	loop.running.Store(true)
	defer loop.running.Store(old)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan struct{})
	onMain <- func() {
		defer close(done)
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			drain()
		}
	}
	if _, err := ChooseFolder(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
	<-done
}
