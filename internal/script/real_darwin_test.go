package script

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"deck/internal/macro"
	"deck/internal/model"
)

// engine returns the real runner of commands. Its HOME is an empty temporary
// folder, which is also where the scripts of the tests run.
func engine(t *testing.T) (*macro.Engine, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home)
	return macro.New(macro.Env{Path: "/usr/bin:/bin", Home: home}, nil), home
}

// What scripts really print stays text within the limits.
func TestRule88Printed(t *testing.T) {
	e, _ := engine(t)
	for _, c := range []struct {
		script, lines string
	}{
		{`printf '\033[1;31mred\033[0m\n\033]0;title\aafter\r\n'`, "red|after"},
		{`printf 'a\000\007b\nno line break'`, "ab|no line break"},
		{`printf 'a\377b\n\342\200\256x\n'`, "a\ufffdb|\\u202Ex"},
		{`echo err >&2; echo out`, "out"},
		{`echo err >&2`, "Done"},
		{`printf '%0100000d' 1`, strings.Repeat("0", 80)},
		{`printf '@value %s\n@state bad\n' 3`, "Done"},
	} {
		o, err := e.RunScript(context.Background(), macro.Script{Text: c.script})
		if err != nil {
			t.Fatal(err)
		}
		v := Read(o)
		onlyText(t, c.script, v)
		if got := strings.Join(v.Lines, "|"); got != c.lines || v.Error != "" {
			t.Errorf("%s: %q, %q", c.script, got, v.Error)
		}
	}
}

// Quitting with three runs takes 4 s at most and leaves nothing behind, also if
// the scripts ignore the request to end.
func TestQuitEndsRuns(t *testing.T) {
	e, home := engine(t)
	r := New(Options{Run: e.RunScript, Active: func() bool { return true }})
	// Shell and child ignore the request. The ID is written once both do.
	stubborn := func(id string) string {
		return strings.ReplaceAll(`trap '' TERM; (trap '' TERM; echo > ready-ID; exec sleep 60) & child=$!
while [[ ! -s ready-ID ]]; do sleep 0.01; done; echo $child > ID; wait`, "ID", id)
	}
	keys := []Key{
		{ID: "a", Text: stubborn("a"), Every: time.Hour, Dir: home},
		{ID: "b", Text: stubborn("b"), Every: time.Hour, Dir: home},
		{ID: "c", Text: `sleep 60 & echo $! > c; wait`, Every: time.Hour, Project: &model.Project{Name: "P", Path: home}},
	}
	r.Set(keys)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()

	var pids []int
	for _, id := range []string{"a", "b", "c"} {
		pids = append(pids, pidFrom(t, filepath.Join(home, id)))
	}
	before := time.Now()
	cancel()
	<-done
	if took := time.Since(before); took < 2900*time.Millisecond || took > 4*time.Second {
		t.Errorf("Run returned after %v, want about 3 s", took)
	} else {
		t.Logf("Run returned after %v", took)
	}
	for _, pid := range pids {
		for tries := 0; syscall.Kill(pid, 0) == nil; tries++ {
			if tries == 200 {
				t.Errorf("process %d survived", pid)
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// A removed key's run ends with all it started.
func TestRemoveEndsRealRun(t *testing.T) {
	e, home := engine(t)
	r := New(Options{Run: e.RunScript})
	r.Set([]Key{{ID: "a", Text: `sleep 60 & echo $! > a; wait`, Dir: home}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	r.Press("a")
	pid := pidFrom(t, filepath.Join(home, "a"))
	r.Set(nil)
	for deadline := time.Now().Add(time.Minute / 2); syscall.Kill(pid, 0) == nil; {
		if time.Now().After(deadline) {
			t.Fatalf("process %d survived", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if v := r.Views(); len(v) != 0 {
		t.Errorf("views = %+v", v)
	}
}

// pidFrom waits for a script to write a process ID to path. The process is
// killed at the end of the test if it is still there.
func pidFrom(t *testing.T, path string) int {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; {
		data, err := os.ReadFile(path)
		if err == nil && strings.HasSuffix(string(data), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err != nil || pid <= 1 {
				t.Fatalf("not a process ID: %q", data)
			}
			t.Cleanup(func() {
				if syscall.Kill(pid, 0) == nil {
					syscall.Kill(pid, syscall.SIGKILL)
				}
			})
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatal("no process ID was written")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
