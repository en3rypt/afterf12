//go:build e2e

package e2e

// The test of the script key (section 68). Its commands are written here. They
// write only into a temporary folder of the test, and run with the program's
// home folder, which is an empty one of the test's own.

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

type widgetView struct {
	Lines   []string `json:"lines"`
	Value   *int     `json:"value"`
	State   string   `json:"state"`
	Error   string   `json:"error"`
	At      int64    `json:"at"`
	Running bool     `json:"running"`
}

type widgetsEvent struct {
	Rev   int                   `json:"rev"`
	Items map[string]widgetView `json:"items"`
}

// TestScript: a script key runs when a phone with macros connects and on a tap,
// which the script is told, and not without such a phone; a phone without macros
// gets no items and can't tap it; quitting ends a script that still runs.
func TestScript(t *testing.T) {
	const counterKey, sleepKey = "k_count", "k_sleep"
	d := startDeck(t)
	folder := t.TempDir()
	runs := filepath.Join(folder, "runs")
	connecting := filepath.Join(folder, "connecting")
	pidFile := filepath.Join(folder, "pid")

	// Each run adds a line to runs: whether a tap started it, and whether the
	// phone with macros had begun to connect. It shows how many lines there are.
	counter := strings.Join([]string{
		"cd '" + folder + "' || exit 1",
		"phone=no; [ -e connecting ] && phone=yes",
		`echo "pressed=$DECK_PRESSED phone=$phone" >> runs`,
		`n=$(/usr/bin/wc -l < runs | /usr/bin/tr -d ' ')`,
		`echo "run $n"`,
		`echo "pressed=$DECK_PRESSED"`,
		`echo "@value $((n * 10))"`,
		`if [ "$DECK_PRESSED" = 1 ]; then echo '@state bad'; else echo '@state ok'; fi`,
	}, "\n")
	// The shell becomes the sleep, so the number it notes is the sleep's. It
	// lasts far longer than the test waits for it to be gone.
	sleeper := "echo $$ > '" + pidFile + ".new'; /bin/mv '" + pidFile + ".new' '" + pidFile + "'; exec /bin/sleep 600"

	d.addPage(t, []map[string]any{
		// An interval so long that no second run by itself falls into the test.
		key(counterKey, 0, false, map[string]any{"type": "widget.script", "script": counter, "every": 3600}),
		key(sleepKey, 1, false, map[string]any{"type": "widget.script", "script": sleeper}),
	}, nil)
	for _, part := range []string{`"` + counterKey + `"`, `"` + sleepKey + `"`, "/bin/sleep 600"} {
		if saved := d.admin(t, "GET", "/admin/config", nil); !strings.Contains(string(saved), part) {
			t.Fatalf("the saved configuration has no %s: %s", part, saved)
		}
	}
	notRun := func(when string) {
		t.Helper()
		if got, err := os.ReadFile(runs); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("the script ran %s: %q (%v)", when, got, err)
		}
	}
	ran := func(want string) {
		t.Helper()
		if got, err := os.ReadFile(runs); err != nil || string(got) != want {
			t.Fatalf("the runs: %q (%v), want %q", got, err, want)
		}
	}

	viewer := pairOffered(t, d.offerMay(t, "keys"))
	full := d.pair(t)
	notRun("before a phone was connected")
	seen := viewer.open(t)
	await(t, seen, "widgets", "the event of the phone without macros", func(widgetsEvent) bool { return true })
	notRun("with only a phone without macros")

	// shows waits for the run that shows head as its first line, and checks the
	// whole of what the key then holds.
	var s *stream
	shows := func(head, pressed, state string, value int) widgetsEvent {
		t.Helper()
		w := await(t, s, "widgets", "the key shows "+head, func(w widgetsEvent) bool {
			v := w.Items[counterKey]
			return !v.Running && len(v.Lines) > 0 && v.Lines[0] == head
		})
		v := w.Items[counterKey]
		if !slices.Equal(v.Lines, []string{head, pressed}) || v.Value == nil || *v.Value != value ||
			v.State != state || v.Error != "" || v.At <= 0 {
			t.Fatalf("the key: %s", s.last["widgets"])
		}
		return w
	}

	if err := os.WriteFile(connecting, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s = full.open(t)
	shows("run 1", "pressed=", "ok", 10)
	ran("pressed= phone=yes\n")

	if answer := full.press(t, newRID(), counterKey, false); answer.Status != "started" {
		t.Fatalf("press: %+v", answer)
	}
	tapped := shows("run 2", "pressed=1", "bad", 20)
	ran("pressed= phone=yes\npressed=1 phone=yes\n")

	// The phone without macros is sent the events too, each without items.
	await(t, seen, "widgets", "the event after the tap", func(w widgetsEvent) bool { return w.Rev >= tapped.Rev })
	for _, ev := range seen.all {
		if ev.name != "widgets" {
			continue
		}
		if w := decode[widgetsEvent](t, ev.data); w.Items == nil || len(w.Items) != 0 {
			t.Fatalf("the phone without macros got %s", ev.data)
		}
	}
	status, data := viewer.tryPress(t, counterKey)
	wantError(t, status, data, http.StatusForbidden, "forbidden")
	if got := decode[apiError](t, data).Message; got != "Not allowed on this phone" {
		t.Fatalf("the refusal says %q", got)
	}

	if answer := full.press(t, newRID(), sleepKey, false); answer.Status != "started" {
		t.Fatalf("press: %+v", answer)
	}
	var pid int
	eventually(t, "the sleep runs", func() bool {
		text, err := os.ReadFile(pidFile)
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(text)))
		return err == nil && pid > 1
	})
	gone := func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	t.Cleanup(func() {
		if t.Failed() && !gone() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	// Else its end would say nothing about quitting.
	if gone() {
		t.Fatal("the sleep ended before the program was asked to quit")
	}
	d.stop(t)
	eventually(t, "the sleep is gone", gone)
	// The program has ended: the refused tap added no run, then or later.
	ran("pressed= phone=yes\npressed=1 phone=yes\n")
}
