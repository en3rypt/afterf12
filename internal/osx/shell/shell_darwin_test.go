package shell

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"deck/internal/platform"
)

// manual is set to run the tests that show the menu bar item or write the
// clipboard.
var manual = os.Getenv("DECK_UI_TESTS") == "1"

// onMain carries work to the main thread, where TestMain runs it.
var onMain = make(chan func())

// init keeps TestMain on the main thread.
func init() { runtime.LockOSThread() }

func TestMain(m *testing.M) {
	if !manual {
		os.Exit(m.Run())
	}
	done := make(chan int)
	go func() { done <- m.Run() }()
	for {
		select {
		case f := <-onMain:
			f()
		case code := <-done:
			os.Exit(code)
		}
	}
}

// Nothing is shown: the call is refused before AppKit is used.
func TestRunOffMainThread(t *testing.T) {
	if onMainThread() {
		t.Fatal("the test is on the main thread")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := Run(ctx, func(platform.UI) { t.Error("ready was called") }, func(string) {})
	if !errors.Is(err, errNotMainThread) || err.Error() != "Run must be called on the main thread" {
		t.Errorf("err = %v", err)
	}
	if loop.started.Load() {
		t.Error("the refused call counts as the one Run")
	}
}

func TestMenuJSON(t *testing.T) {
	got := string(menuJSON([]platform.MenuItem{
		{ID: "status", Title: `A "b" …`, Disabled: true},
		{Separator: true},
		{ID: "login", Title: "Start at login", Checked: true},
	}))
	want := `[{"id":"status","title":"A \"b\" …","checked":false,"disabled":true,"separator":false},` +
		`{"id":"","title":"","checked":false,"disabled":false,"separator":true},` +
		`{"id":"login","title":"Start at login","checked":true,"disabled":false,"separator":false}]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := string(menuJSON(nil)); got != "[]" {
		t.Errorf("empty menu = %s", got)
	}
}

// A click must not wait for its handler: it arrives on the main thread.
func TestClickedRunsInGoroutine(t *testing.T) {
	old := onMenuClick
	t.Cleanup(func() { onMenuClick = old })
	release := make(chan struct{})
	got := make(chan string)
	onMenuClick = func(id string) {
		<-release
		got <- id
	}
	clicked("quit")
	close(release)
	select {
	case id := <-got:
		if id != "quit" {
			t.Errorf("id = %q", id)
		}
	case <-time.After(time.Second):
		t.Fatal("onMenu was not called")
	}
}

// The delegate is asked directly: nothing is shown and no loop runs.
func TestReopenCallsMenu(t *testing.T) {
	old := onMenuClick
	t.Cleanup(func() { onMenuClick = old })
	got := make(chan string, 1)
	onMenuClick = func(id string) { got <- id }
	if reopen() {
		t.Error("AppKit is told to go on with the reopen")
	}
	select {
	case id := <-got:
		if id != platform.MenuReopen {
			t.Errorf("id = %q, want %q", id, platform.MenuReopen)
		}
	case <-time.After(time.Second):
		t.Fatal("onMenu was not called")
	}
}

// The function is looked up and not called.
func TestLockSymbolFound(t *testing.T) {
	if !lockFound() {
		t.Error("SACLockScreenImmediate is missing; Lock would only put the display to sleep")
	}
}

// draw renders a matrix as a grey image of scale pixels per module with a light
// border.
func draw(matrix [][]bool, scale, border int) (grey []byte, side int) {
	side = (len(matrix) + 2*border) * scale
	grey = make([]byte, side*side)
	for i := range grey {
		grey[i] = 255
	}
	for row, cells := range matrix {
		for column, dark := range cells {
			if !dark {
				continue
			}
			for y := range scale {
				start := ((row+border)*scale+y)*side + (column+border)*scale
				clear(grey[start : start+scale])
			}
		}
	}
	return grey, side
}

func TestQRRoundTrip(t *testing.T) {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_."
	for i := range 20 {
		size := 20 + i*180/19
		url := []byte("http://h.local/#")
		for j := len(url); j < size; j++ {
			url = append(url, alphabet[(i*7+j*13)%len(alphabet)])
		}
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			matrix, err := QRMatrix(string(url))
			if err != nil {
				t.Fatal(err)
			}
			grey, side := draw(matrix, 8, 4)
			got, ok := decodeQR(grey, side, side)
			if !ok || got != string(url) {
				t.Errorf("decoded %q, %v\nwant %q", got, ok, url)
			}
		})
	}
}

// finder reports whether the 7×7 finder pattern has its top left corner at the
// given module.
func finder(matrix [][]bool, row, column int) bool {
	for y := range 7 {
		for x := range 7 {
			ring := max(max(y-3, 3-y), max(x-3, 3-x))
			if matrix[row+y][column+x] != (ring != 2) {
				return false
			}
		}
	}
	return true
}

func TestQRSquare(t *testing.T) {
	for _, text := range []string{"a", "http://192.168.0.10:47800/#p=abc.def", strings.Repeat("é", 100)} {
		matrix, err := QRMatrix(text)
		if err != nil {
			t.Fatal(err)
		}
		n := len(matrix)
		// Every QR code has 21 + 4k modules a side.
		if n < 21 || (n-21)%4 != 0 {
			t.Fatalf("%q: %d rows", text, n)
		}
		for i, row := range matrix {
			if len(row) != n {
				t.Fatalf("%q: row %d has %d columns, want %d", text, i, len(row), n)
			}
		}
		// Three corners have the pattern, so the matrix is neither turned nor
		// mirrored, and no border is left.
		if !finder(matrix, 0, 0) || !finder(matrix, 0, n-7) || !finder(matrix, n-7, 0) || finder(matrix, n-7, n-7) {
			t.Errorf("%q: finder patterns are not at top left, top right and bottom left", text)
		}
	}
}

func TestQRErrors(t *testing.T) {
	if _, err := QRMatrix(""); !errors.Is(err, errNoText) {
		t.Errorf("empty: err = %v", err)
	}
	if _, err := QRMatrix(strings.Repeat("x", 5000)); !errors.Is(err, errQR) {
		t.Errorf("too long: err = %v", err)
	}
}

func TestKeepResponsiveTwice(t *testing.T) {
	t.Cleanup(func() { KeepResponsive(false) })
	for i, step := range []struct{ on, changed bool }{
		{false, false}, {true, true}, {true, false}, {false, true}, {false, false}, {true, true},
	} {
		if got := keepResponsive(step.on); got != step.changed {
			t.Errorf("step %d: keepResponsive(%v) changed = %v, want %v", i, step.on, got, step.changed)
		}
	}
}

// The text is refused before the clipboard is touched.
func TestClipboardNotText(t *testing.T) {
	if err := SetClipboard("\xff"); !errors.Is(err, errNotText) {
		t.Errorf("err = %v", err)
	}
}

func pasted(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("/usr/bin/pbpaste")
	cmd.Env = append(os.Environ(), "LC_ALL=en_US.UTF-8")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestClipboard(t *testing.T) {
	if !manual {
		t.Skip("set DECK_UI_TESTS=1 to write the clipboard")
	}
	old := pasted(t)
	if old == "" {
		// It may hold a picture or a file, which could not be put back.
		t.Skip("the clipboard holds no text to restore; copy some text and run again")
	}
	t.Cleanup(func() {
		if err := SetClipboard(old); err != nil {
			t.Errorf("the old text was not restored: %v", err)
		}
	})
	want := "deck clipboard test: é ✓ \"quoted\"\nsecond line"
	if err := SetClipboard(want); err != nil {
		t.Fatal(err)
	}
	if got := pasted(t); got != want {
		t.Errorf("clipboard = %q, want %q", got, want)
	}
}

func TestMenuManual(t *testing.T) {
	if !manual {
		t.Skip("set DECK_UI_TESTS=1 to show the menu bar item for 5 s")
	}
	const run = 5 * time.Second
	ctx, cancel := context.WithTimeout(t.Context(), run)
	defer cancel()

	shown := make(chan struct{})
	clicks := make(chan string, 16)
	ready := func(ui platform.UI) {
		ui.SetMenu([]platform.MenuItem{
			{ID: "test", Title: "Test item (click me)", Checked: true},
			{ID: "off", Title: "Disabled item", Disabled: true},
		})
		close(shown)
		time.Sleep(run / 2)
		ui.SetAttention(true)
	}
	runOnMain := func() error {
		result := make(chan error, 1)
		onMain <- func() {
			result <- Run(ctx, ready, func(id string) { clicks <- id })
		}
		return <-result
	}

	start := time.Now()
	if err := runOnMain(); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < run || took > run+3*time.Second {
		t.Errorf("Run took %v, want about %v", took, run)
	}
	select {
	case <-shown:
	default:
		t.Error("ready was not called")
	}
	for {
		select {
		case id := <-clicks:
			t.Logf("clicked %q", id)
			if id != "test" {
				t.Errorf("a click gave %q", id)
			}
			continue
		case <-time.After(100 * time.Millisecond):
		}
		break
	}
	if err := runOnMain(); !errors.Is(err, errRunTwice) {
		t.Errorf("second Run: err = %v", err)
	}
}
