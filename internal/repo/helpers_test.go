package repo

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/agent"
	"deck/internal/model"
)

// ran is one program the Watcher started.
type ran struct {
	at        time.Time
	name, dir string
	args, env []string
}

// harness is a Watcher with everything it is given in the test's hands. Git is a
// script that stands in for sandbox-exec and prints the file .status of the
// folder it runs in; gh is a script that prints the files .gh and .gherr.
type harness struct {
	t *testing.T
	w *Watcher

	home, logDir     string
	standIn, ghStand string

	mu        sync.Mutex
	list      []Session
	active    bool
	set       model.GitSettings
	gitPath   string
	gh        string
	lookups   int // of gh
	changes   int
	runs      []ran
	now, most int // programs of one kind running at once
}

const gitStandIn = `#!/bin/sh
[ -f .status ] && /bin/cat .status
[ -f .sleep ] && exec /bin/sleep 60
[ -f .big ] && exec /bin/dd if=/dev/zero bs=1024 count="$(/bin/cat .big)" 2>/dev/null
[ -f .exit ] && exit "$(/bin/cat .exit)"
exit 0
`

const ghStandIn = `#!/bin/sh
printf '%s\n' "$@" >>LOG/args
/usr/bin/env >LOG/env
pwd >>LOG/calls
[ -f .gh ] && /bin/cat .gh
[ -f .gherr ] && /bin/cat .gherr >&2
[ -f .sleep-gh ] && exec /bin/sleep 60
[ -f .big-gh ] && exec /bin/dd if=/dev/zero bs=1024 count="$(/bin/cat .big-gh)" 2>/dev/null
[ -f .ghexit ] && exit "$(/bin/cat .ghexit)"
exit 0
`

// tempDir is t.TempDir with links resolved, as the Watcher sees folders.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// newHarness must be called inside the bubble when the test uses synctest.
func newHarness(t *testing.T) *harness {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	h := &harness{t: t, home: tempDir(t), logDir: tempDir(t), active: true, set: model.GitSettings{Show: true}}
	bin := tempDir(t)
	h.standIn, h.ghStand = filepath.Join(bin, "sandbox"), filepath.Join(bin, "gh")
	write(t, h.standIn, gitStandIn, 0o755)
	write(t, h.ghStand, strings.ReplaceAll(ghStandIn, "LOG", h.logDir), 0o755)
	h.gitPath, h.gh = "/stand-in/git", h.ghStand
	h.w = New(Options{
		Git:  func() string { h.mu.Lock(); defer h.mu.Unlock(); return h.gitPath },
		GH:   func() string { h.mu.Lock(); defer h.mu.Unlock(); h.lookups++; return h.gh },
		Path: "/usr/bin:/bin",
		Home: h.home,
		Sessions: func() []Session {
			h.mu.Lock()
			defer h.mu.Unlock()
			return slices.Clone(h.list)
		},
		Active:   func() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.active },
		Settings: func() model.GitSettings { h.mu.Lock(); defer h.mu.Unlock(); return h.set },
		OnChange: func() { h.mu.Lock(); defer h.mu.Unlock(); h.changes++ },
	})
	h.w.sandbox = h.standIn
	h.w.run = func(cmd *exec.Cmd) error {
		h.mu.Lock()
		h.runs = append(h.runs, ran{time.Now(), cmd.Path, cmd.Dir, slices.Clone(cmd.Args), slices.Clone(cmd.Env)})
		if cmd.Path != h.ghStand {
			h.now++
			h.most = max(h.most, h.now)
		}
		h.mu.Unlock()
		err := cmd.Run()
		if cmd.Path != h.ghStand {
			h.mu.Lock()
			h.now--
			h.mu.Unlock()
		}
		return err
	}
	return h
}

// start runs the Watcher until the test ends.
func (h *harness) start() {
	ctx, cancel := context.WithCancel(h.t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.w.Run(ctx)
	}()
	h.t.Cleanup(func() {
		cancel()
		<-done
	})
}

// textLog logs everything to w.
func textLog(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// pass lets d of the bubble's time go by.
func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func (h *harness) change(f func()) {
	h.mu.Lock()
	f()
	h.mu.Unlock()
}

// repo makes a folder that looks like a repository to the Watcher, and gives
// the stand-ins what to print in it.
func (h *harness) repo(status string) string {
	h.t.Helper()
	dir := tempDir(h.t)
	write(h.t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/.invalid\n", 0o644)
	for _, sub := range []string{"objects", "refs"} {
		if err := os.Mkdir(filepath.Join(dir, ".git", sub), 0o755); err != nil {
			h.t.Fatal(err)
		}
	}
	write(h.t, filepath.Join(dir, ".status"), status, 0o644)
	return dir
}

// statusOf is what git status prints on a branch, with more parts.
func statusOf(branch string, more ...string) string {
	parts := append([]string{"# branch.oid 1a2b3c4d5e6f", "# branch.head " + branch}, more...)
	return strings.Join(parts, "\x00") + "\x00"
}

// started returns the runs of Git (gh false) or of gh.
func (h *harness) started(gh bool) []ran {
	h.mu.Lock()
	defer h.mu.Unlock()
	var list []ran
	for _, r := range h.runs {
		if (r.name == h.ghStand) == gh {
			list = append(list, r)
		}
	}
	return list
}

func (h *harness) git() []ran { return h.started(false) }
func (h *harness) ghs() []ran { return h.started(true) }

func (h *harness) reset() { h.change(func() { h.runs = nil }) }

func (h *harness) event(id string, e agent.Event) {
	e.SessionID = id
	h.w.Event(e)
}

// testEvent is the event of a test command that ran.
func testEvent(name string, ok bool) agent.Event {
	return agent.Event{Test: &agent.TestRun{Name: name, OK: ok}}
}

// fill returns the session id as Fill sets it.
func (h *harness) fill(id string) model.Session {
	list := []model.Session{{ID: id}}
	h.w.Fill(list)
	return list[0]
}
