package native

// These tests build the platform by hand. New is not called, because it
// registers with the system, and nothing here reaches the system either.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"deck/internal/platform"
)

// standIn returns a platform whose shortcuts program is a script. The script
// writes its arguments to the file args and ends with the status.
func standIn(t *testing.T, status string) (d *darwin, args string) {
	t.Helper()
	start := time.Now()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("took %v", time.Since(start))
		}
	})
	dir := t.TempDir()
	args = filepath.Join(dir, "args")
	bin := filepath.Join(dir, "shortcuts")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + args + "'\nexit " + status + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return &darwin{shortcuts: bin}, args
}

// run runs a shortcut, and gives up if the script hangs.
func run(t *testing.T, d *darwin, name string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	return d.RunShortcut(ctx, name)
}

func wantArgs(t *testing.T, file, want string) {
	t.Helper()
	got, err := os.ReadFile(file)
	if err != nil || string(got) != want {
		t.Errorf("arguments %q, %v, want %q", got, err, want)
	}
}

func TestShortcutDash(t *testing.T) {
	d, args := standIn(t, "0")
	for _, name := range []string{"-", "-h", "--help"} {
		if err := run(t, d, name); !errors.Is(err, errDashName) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := os.Stat(args); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("something was started: %v", err)
	}
}

func TestShortcutRuns(t *testing.T) {
	d, args := standIn(t, "0")
	// The name is one argument, whatever it holds.
	if err := run(t, d, "Start the day; touch x"); err != nil {
		t.Fatal(err)
	}
	wantArgs(t, args, "run\nStart the day; touch x\n")
}

func TestShortcutFails(t *testing.T) {
	d, args := standIn(t, "1")
	err := run(t, d, "Broken")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("error = %v", err)
	}
	wantArgs(t, args, "run\nBroken\n")
}

func TestEventsReachSubscribers(t *testing.T) {
	d := &darwin{}
	d.emit(platform.Woke) // nobody is listening yet

	var first, second []platform.EventKind
	d.Subscribe(func(k platform.EventKind) { first = append(first, k) })
	d.Subscribe(func(k platform.EventKind) { second = append(second, k) })
	want := []platform.EventKind{platform.AppsChanged, platform.FrontChanged, platform.AudioChanged, platform.Woke}
	for _, k := range want {
		d.emit(k)
	}
	if !slices.Equal(first, want) || !slices.Equal(second, want) {
		t.Errorf("subscribers got %v and %v, want %v", first, second, want)
	}
}
