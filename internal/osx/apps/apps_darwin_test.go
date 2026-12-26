package apps

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/platform"
)

const notes = "com.apple.Notes"

// manual is set to run the tests that open apps and change focus.
var manual = os.Getenv("DECK_UI_TESTS") == "1"

// init keeps TestMain on the main thread.
func init() { runtime.LockOSThread() }

// envChild marks the copy of this test binary that TestProcessEnv starts and
// reads the environment of.
const envChild = "DECK_T_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(envChild) == "1" {
		// Say that the program runs, and wait to be let go.
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if !manual {
		os.Exit(m.Run())
	}
	// The front app is only kept up to date while the main run loop runs.
	done := make(chan int)
	go func() { done <- m.Run() }()
	for {
		select {
		case code := <-done:
			os.Exit(code)
		default:
			pumpRunLoop(50 * time.Millisecond)
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func installedNotes(t *testing.T) platform.App {
	t.Helper()
	list, err := Installed()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(a platform.App) bool { return a.ID == notes })
	if i < 0 {
		t.Fatalf("Notes is not among %d installed apps", len(list))
	}
	return list[i]
}

func TestInstalledHasNotes(t *testing.T) {
	app := installedNotes(t)
	if app.Name == "" || strings.HasSuffix(app.Name, ".app") || !strings.HasSuffix(app.Path, ".app") {
		t.Errorf("odd record: %+v", app)
	}
}

func TestInstalledUniqueIDs(t *testing.T) {
	list, err := Installed()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, a := range list {
		if other, ok := seen[a.ID]; ok {
			t.Errorf("%s is listed at %s and %s", a.ID, other, a.Path)
		}
		seen[a.ID] = a.Path
	}
}

func TestPinnedNotEmpty(t *testing.T) {
	list, err := Pinned()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 {
		t.Fatal("no pinned apps")
	}
	for _, a := range list {
		if _, err := os.Stat(a.Path); err != nil || a.ID == "" || a.Name == "" {
			t.Errorf("bad record %+v: %v", a, err)
		}
	}
}

func TestIconIs180PNG(t *testing.T) {
	data, err := IconPNG(installedNotes(t).Path, 180)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if size := img.Bounds().Size(); size.X != 180 || size.Y != 180 {
		t.Errorf("size = %v, want 180x180", size)
	}
	if _, _, _, a := img.At(90, 90).RGBA(); a == 0 {
		t.Error("the middle of the icon is transparent")
	}
}

func TestIconMissing(t *testing.T) {
	_, err := IconPNG(filepath.Join(t.TempDir(), "No.app"), 180)
	if !errors.Is(err, ErrNotFound) || !errors.Is(err, platform.ErrAppNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestIconSize(t *testing.T) {
	for _, px := range []int{0, 15, 513} {
		if _, err := IconPNG(finderPath, px); !errors.Is(err, errIconSize) {
			t.Errorf("px %d: err = %v, want errIconSize", px, err)
		}
	}
}

// Nothing is opened: the identifier belongs to no app.
func TestOpenUnknown(t *testing.T) {
	err := Open(t.Context(), "invalid.deck.no-such-app")
	if !errors.Is(err, platform.ErrAppNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// Nothing is opened: the path does not exist.
func TestOpenPathMissing(t *testing.T) {
	err := OpenPath(t.Context(), filepath.Join(t.TempDir(), "nothing"), "")
	if !errors.Is(err, platform.ErrFileNotFound) {
		t.Errorf("err = %v, want platform.ErrFileNotFound", err)
	}
}

func TestBundlePaths(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{
		"A.app/Contents/Inner.app",
		"Utilities/B.app",
		"Utilities/Deeper/TooDeep.app",
		".hidden/C.app",
	} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	got, err := bundlePaths([]string{root, filepath.Join(root, "missing")})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(root, "A.app"), filepath.Join(root, "Utilities/B.app")}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestOwnerFrom(t *testing.T) {
	const iterm = `    1     0 /sbin/launchd
  100     1 /Applications/iTerm.app/Contents/MacOS/iTerm2
  101   100 /Users/me/Library/Application Support/iTerm2/iTermServer-3.5.0 /tmp/iterm.sock
  102   101 login -fp me
  103   102 -zsh
  104   103 claude
`
	const cursor = `    1     0 /sbin/launchd
  200     1 /Applications/Cursor.app/Contents/MacOS/Cursor
  201   200 Cursor Helper: extension-host (user) typescript
  202   201 claude
`
	const helper = `    1     0 /sbin/launchd
  300     1 /Applications/My Editor.app/Contents/MacOS/My Editor --flag
  301   300 /Applications/My Editor.app/Contents/Frameworks/Helper (Plugin).app/Contents/MacOS/Helper (Plugin)
  302   301 claude
`
	const loop = `  400   401 claude
  401   402 -zsh
  402   401 login -fp me
`
	tests := []struct {
		name    string
		ps      string
		pid     int
		cwd     string
		path    string
		openCwd bool
		ok      bool
	}{
		{"iTerm", iterm, 104, "/Users/me/typescript", "/Applications/iTerm.app", false, true},
		{"Cursor", cursor, 202, "/Users/me/typescript", "/Applications/Cursor.app", true, true},
		{"Cursor, other folder", cursor, 202, "/Users/me/website", "/Applications/Cursor.app", false, true},
		{"Cursor, no folder", cursor, 202, "", "/Applications/Cursor.app", false, true},
		{"outermost app", helper, 302, "/tmp/x", "/Applications/My Editor.app", false, true},
		{"loop", loop, 400, "/tmp/x", "", false, false},
		{"unknown pid", iterm, 999, "/tmp/x", "", false, false},
		{"no parents", iterm, 1, "/tmp/x", "", false, false},
		{"empty output", "", 104, "/tmp/x", "", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, openCwd, ok := ownerFrom(tt.ps, tt.pid, tt.cwd)
			if path != tt.path || openCwd != tt.openCwd || ok != tt.ok {
				t.Errorf("got %q %v %v, want %q %v %v", path, openCwd, ok, tt.path, tt.openCwd, tt.ok)
			}
		})
	}
}

func TestHostname(t *testing.T) {
	name := Hostname()
	if !strings.HasSuffix(name, ".local") || name == ".local" || name != strings.ToLower(name) {
		t.Errorf("Hostname() = %q", name)
	}
}

// Opens Notes twice, then brings the previous front app back.
func TestOpenNotes(t *testing.T) {
	if !manual {
		t.Skip("opens Notes and changes focus; set DECK_UI_TESTS=1 to run")
	}
	if previous, ok := Front(); ok {
		t.Cleanup(func() {
			if err := Open(context.Background(), previous.ID); err != nil {
				t.Errorf("reopening %s: %v", previous.Name, err)
				return
			}
			waitFront(t, previous.ID)
		})
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if err := Open(t.Context(), notes); err != nil {
			t.Fatalf("open %d: %v", attempt, err)
		}
		if !waitFront(t, notes) {
			t.FailNow()
		}
		// Long enough for a person to see it.
		time.Sleep(time.Second)
	}
}

func waitFront(t *testing.T, id string) bool {
	t.Helper()
	var front platform.App
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if front, _ = Front(); front.ID == id {
			return true
		}
	}
	t.Errorf("front app is %q after 5 s, want %q", front.ID, id)
	return false
}

// startChild starts a copy of this test binary that has exactly the variables
// env, and returns once it runs. A program of the system would not do: macOS
// hides its environment. stop ends it and waits for it.
func startChild(t *testing.T, env []string, args ...string) (pid int, stop func()) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
	cmd.Env = append([]string{envChild + "=1"}, env...)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop = sync.OnceFunc(func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("child: %v", err)
		}
	})
	t.Cleanup(stop)
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("child said %q, %v", line, err)
	}
	return cmd.Process.Pid, stop
}

func TestProcessEnv(t *testing.T) {
	pid, stop := startChild(t, []string{
		"DECK_T_FOUND=a value, with=signs",
		"DECK_T_EMPTY=",
		"DECK_T_LONGNAME=long",
		"DECK_T_BOTH=from the environment",
		"DECK_T_BIG=" + strings.Repeat("x", 3000),
		"DECK_T_LAST=last",
	}, "DECK_T_ARG=from the arguments", "DECK_T_BOTH=from the arguments", "")

	for _, tt := range []struct {
		what, name, value string
		ok                bool
	}{
		{"found", "DECK_T_FOUND", "a value, with=signs", true},
		{"the last one", "DECK_T_LAST", "last", true},
		{"missing", "DECK_T_MISSING", "", false},
		{"empty value", "DECK_T_EMPTY", "", true},
		{"the start of another name", "DECK_T_LONG", "", false},
		{"a longer name than a set one", "DECK_T_FOUND_MORE", "", false},
		{"only an argument", "DECK_T_ARG", "", false},
		{"also an argument", "DECK_T_BOTH", "from the environment", true},
		{"a long value is cut", "DECK_T_BIG", strings.Repeat("x", maxEnvValue), true},
		{"no name", "", "", false},
		{"a name with =", "DECK_T_FOUND=a value, with", "", false},
		{"a name with NUL", "DECK_T_FOUND\x00", "", false},
	} {
		if value, ok := ProcessEnv(pid, tt.name); value != tt.value || ok != tt.ok {
			t.Errorf("%s: got %q (%d bytes), %v; want %d bytes, %v", tt.what, value, len(value), ok, len(tt.value), tt.ok)
		}
	}

	// These two are not children with known values, so nothing that was read is
	// ever printed.
	stop()
	if _, ok := ProcessEnv(pid, "DECK_T_FOUND"); ok {
		t.Error("read a process that has ended")
	}
	if _, ok := ProcessEnv(1, "PATH"); ok {
		t.Error("read pid 1")
	}
	for _, pid := range []int{0, -1} {
		if _, ok := ProcessEnv(pid, "PATH"); ok {
			t.Errorf("read pid %d", pid)
		}
	}
}
