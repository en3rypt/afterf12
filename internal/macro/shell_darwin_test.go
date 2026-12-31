package macro

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"deck/internal/model"
)

func shell(script string) model.Step { return model.Step{Type: model.StepShell, Script: script} }

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// setDetachWait sets detachWait for one test and restores it at the end, also
// when the test fails. Call it before newRig, so that the value is restored after
// the rig's engine has stopped. No test of this package is parallel, so no other
// sees the value.
func setDetachWait(t *testing.T, d time.Duration) {
	old := detachWait
	t.Cleanup(func() { detachWait = old })
	detachWait = d
}

// pidFrom waits for a command to write a process ID to path. The process is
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
				if alive(pid) {
					syscall.Kill(pid, syscall.SIGKILL)
					waitGone(t, pid)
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

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitGone(t *testing.T, pid int) {
	t.Helper()
	for range 200 {
		if !alive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("process %d survived", pid)
}

func TestStepShell(t *testing.T) {
	r := newRig(t)
	d := r.run(shell("echo out; echo err >&2; read line; echo \"read $?\"; pwd -P"))
	wantOK(t, d)
	web, err := filepath.EvalSymlinks(r.web)
	if err != nil {
		t.Fatal(err)
	}
	// Standard input is empty, and the folder is the project's.
	if want := []string{"out", "err", "read 1", web}; !slices.Equal(d.Tail, want) {
		t.Errorf("tail = %q, want %q", d.Tail, want)
	}
	if d.ExitCode == nil || *d.ExitCode != 0 {
		t.Errorf("exit code = %v", d.ExitCode)
	}

	d = r.run(shell("echo why; exit 3"), shell("echo not reached"))
	wantFailed(t, d, "Exit code 3")
	if d.ExitCode == nil || *d.ExitCode != 3 || !slices.Equal(d.Tail, []string{"why"}) {
		t.Errorf("detail = %+v", d)
	}

	going := shell("exit 2")
	going.OnError = model.OnErrorContinue
	d = r.run(going, shell("echo reached"))
	wantOK(t, d)
	if d.ExitCode == nil || *d.ExitCode != 0 || !slices.Equal(d.Tail, []string{"Step 1 failed: Exit code 2", "reached"}) {
		t.Errorf("detail = %+v", d)
	}

	d = r.run(shell("kill -KILL $$"))
	wantFailed(t, d, "Didn't work")
	if d.ExitCode != nil || len(d.Tail) != 1 {
		t.Errorf("detail = %+v", d)
	}
}

func TestShellFolder(t *testing.T) {
	r := newRig(t)
	sub := filepath.Join(r.web, "Web")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(r.web, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	pwd := func(project, cwd string) model.RunDetail {
		s := shell("pwd -P")
		s.Cwd = cwd
		return r.finish(r.startMacro(model.Macro{ID: "f", Project: project, Steps: []model.Step{s}}))
	}
	real := func(dir string) []string {
		dir, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		return []string{dir}
	}
	for _, c := range []struct{ project, cwd, want string }{
		{"", "", r.home},
		{"web", "", r.web},
		{"web", "~/web/Web", sub},
		{"web", "${project.path}/${project.name}", sub},
		{"web", r.root, r.root},
	} {
		d := pwd(c.project, c.cwd)
		wantOK(t, d)
		if !slices.Equal(d.Tail, real(c.want)) {
			t.Errorf("project %q, cwd %q ran in %q", c.project, c.cwd, d.Tail)
		}
	}
	wantFailed(t, pwd("web", "~/nothing"), "File not found")
	wantFailed(t, pwd("web", file), "File not found")
	wantFailed(t, pwd("", "${project.path}"), "No project chosen")
	r.projects[0].Path = "~/nothing"
	wantFailed(t, pwd("web", ""), "File not found")
}

func TestCancelKillsChildren(t *testing.T) {
	r := newRig(t)
	id := r.start(shell("sleep 60 & echo $! > pid; wait"), shell("touch after"))
	pid := pidFrom(t, filepath.Join(r.web, "pid"))
	start := time.Now()
	if !r.e.Cancel(id) {
		t.Fatal("Cancel = false")
	}
	d := r.finish(id)
	if d.Status != model.RunCancelled || d.Error != "Cancelled" {
		t.Errorf("detail = %+v", d)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v", took)
	}
	waitGone(t, pid)
	if _, err := os.Stat(filepath.Join(r.web, "after")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a step ran after the cancel")
	}
}

// A child that ignores SIGTERM is killed 3 s later.
func TestCancelKillsStubbornChildren(t *testing.T) {
	for name, script := range map[string]string{
		"shell and child":      "trap '' TERM; (trap '' TERM; exec sleep 60) & echo $! > pid; wait",
		"child without output": "(trap '' TERM; exec sleep 60) >/dev/null 2>&1 & echo $! > pid; wait",
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			id := r.start(shell(script))
			pid := pidFrom(t, filepath.Join(r.web, "pid"))
			start := time.Now()
			r.e.Cancel(id)
			if d := r.finish(id); d.Status != model.RunCancelled {
				t.Errorf("detail = %+v", d)
			}
			if took := time.Since(start); took < 2900*time.Millisecond || took > 5*time.Second {
				t.Errorf("took %v, want about 3s", took)
			}
			waitGone(t, pid)
		})
	}
}

// The shell has ended, but what it left behind still holds the output open.
func TestCancelAfterTheShellExited(t *testing.T) {
	r := newRig(t)
	id := r.start(shell("sleep 60 & echo $! > pid"))
	pid := pidFrom(t, filepath.Join(r.web, "pid"))
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	r.e.Cancel(id)
	if d := r.finish(id); d.Status != model.RunCancelled {
		t.Errorf("detail = %+v", d)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v", took)
	}
	waitGone(t, pid)
}

func TestOpenOutputAfterSuccess(t *testing.T) {
	r := newRig(t)
	start := time.Now()
	id := r.start(shell("sleep 30 & echo $! > pid; echo done"))
	pidFrom(t, filepath.Join(r.web, "pid")) // killed by the test's cleanup
	d := r.finish(id)
	wantOK(t, d)
	if took := time.Since(start); took < 3900*time.Millisecond || took > 6*time.Second {
		t.Errorf("took %v, want about 4s", took)
	}
	if !slices.Equal(d.Tail, []string{"done"}) {
		t.Errorf("tail = %q", d.Tail)
	}
}

func TestStopKillsCommands(t *testing.T) {
	r := newRig(t)
	id := r.start(shell("sleep 60 & echo $! > pid; wait"))
	pid := pidFrom(t, filepath.Join(r.web, "pid"))
	r.e.Stop()
	if v := r.view(id); v.Status != model.RunCancelled {
		t.Errorf("run = %+v", v)
	}
	waitGone(t, pid)
}

func TestTimeout(t *testing.T) {
	r := newRig(t)
	s := shell("sleep 60 & echo $! > pid; wait")
	s.TimeoutMs = 500
	id := r.start(s)
	pid := pidFrom(t, filepath.Join(r.web, "pid"))
	wantFailed(t, r.finish(id), "Timed out")
	waitGone(t, pid)

	// A command that exits with 0 when told to stop still ran out of time.
	s = shell("trap 'exit 0' TERM; sleep 60 & wait")
	s.TimeoutMs = 500
	wantFailed(t, r.run(s), "Timed out")
}

// noFile fails if any of the names exists below dir.
func noFile(t *testing.T, dir string, names ...string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && slices.Contains(names, d.Name()) {
			t.Errorf("%s was created", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestInjection(t *testing.T) {
	setDetachWait(t, time.Minute) // the detached command ends by itself
	r := newRig(t)
	const (
		folderName = `a"; touch x; echo "$(touch x2)` + "`touch x3`" + `';touch x4;'`
		name       = `"; touch x5; $(touch x6)`
	)
	dir := filepath.Join(r.root, folderName)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	r.projects = []model.Project{{ID: "web", Name: name, Path: dir}}

	detached := shell(`echo "$DECK_PROJECT_PATH" > detached; echo $DECK_PROJECT_NAME >> detached`)
	detached.Detach = true
	d := r.run(
		shell(`echo "$DECK_PROJECT_PATH"; echo "$DECK_PROJECT_NAME"`),
		shell(`echo $DECK_PROJECT_PATH; echo $DECK_PROJECT_NAME`),
		// The script itself is never changed.
		shell(`echo '${project.path} ${project.name}'`),
		detached,
		model.Step{Type: model.StepPathOpen, Path: "${project.path}"},
		model.Step{Type: model.StepURLOpen, URL: "http://localhost/?n=${project.name}"},
		model.Step{Type: model.StepClipboard, Text: "${project.name}"},
	)
	wantOK(t, d)
	want := []string{dir, name, dir, name, "${project.path} ${project.name}"}
	if !slices.Equal(d.Tail, want) {
		t.Errorf("tail = %q, want %q", d.Tail, want)
	}
	if got := read(t, filepath.Join(dir, "detached")); got != dir+"\n"+name+"\n" {
		t.Errorf("detached command got %q", got)
	}
	noFile(t, r.root, "x", "x2", "x3", "x4", "x5", "x6")
}

func TestEnvClean(t *testing.T) {
	r := newRig(t)
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv("DECK_KEPT", "yes")
	t.Setenv("DECK_PROJECT_PATH", "/old/project")
	t.Setenv("DECK_PROJECT_NAME", "Old")
	t.Setenv("TERM", "xterm-256color")
	environment := func(project string) []string {
		d := r.finish(r.startMacro(model.Macro{ID: "e", Project: project, Steps: []model.Step{shell("/usr/bin/env > env.txt")}}))
		wantOK(t, d)
		dir := r.home
		if project != "" {
			dir = r.web
		}
		return strings.Split(strings.TrimSpace(read(t, filepath.Join(dir, "env.txt"))), "\n")
	}
	for _, project := range []string{"web", ""} {
		env := environment(project)
		for _, v := range env {
			if strings.HasPrefix(v, "CLAUDE") {
				t.Errorf("kept %s", strings.SplitN(v, "=", 2)[0])
			}
			if v == "DECK_PROJECT_PATH=/old/project" || v == "DECK_PROJECT_NAME=Old" {
				t.Errorf("project %q: kept the inherited %s", project, v)
			}
		}
		want := []string{"PATH=/usr/bin:/bin", "NO_COLOR=1", "TERM=dumb", "DECK_KEPT=yes"}
		if project != "" {
			want = append(want, "DECK_PROJECT_PATH="+r.web, "DECK_PROJECT_NAME=Web")
		}
		for _, v := range want {
			if !slices.Contains(env, v) {
				t.Errorf("project %q: %q is missing", project, v)
			}
		}
		if project == "" && slices.ContainsFunc(env, func(v string) bool { return strings.HasPrefix(v, "DECK_PROJECT_") }) {
			t.Error("a project variable without a project")
		}
	}
}

func TestTailLimits(t *testing.T) {
	r := newRig(t)
	id := r.start(shell(`i=0; while (( i++ < 300 )); do echo line$i; done
printf 'x%.0s' {1..600}; echo
printf 'é%.0s' {1..600}; echo
printf '\033[1;31mred\033[0m\a\tand\r\n\033]0;title\aafter\n'
printf 'no line break'`))
	d := r.finish(id)
	wantOK(t, d)
	if len(d.Tail) != 20 {
		t.Fatalf("%d lines, want 20", len(d.Tail))
	}
	want := []string{strings.Repeat("x", 500), strings.Repeat("é", 500), "red\tand", "after", "no line break"}
	if !slices.Equal(d.Tail[15:], want) {
		t.Errorf("last lines = %q", d.Tail[15:])
	}
	if d.Tail[0] != "line286" || d.Tail[14] != "line300" {
		t.Errorf("tail runs from %q to %q", d.Tail[0], d.Tail[14])
	}
	r.e.mu.Lock()
	out := r.e.findLocked(id).out
	r.e.mu.Unlock()
	if lines := out.last(1000); len(lines) != 200 || lines[0] != "line106" {
		t.Errorf("ring has %d lines from %q", len(lines), lines[0])
	}
}

func TestDetachSurvivesCancel(t *testing.T) {
	r := newRig(t)
	if err := os.MkdirAll(r.logs, 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(r.logs, "m-1.log")
	if err := os.WriteFile(log, []byte("from an earlier run, much longer than the new output\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := shell(`echo started; echo problem >&2; echo $$ > pid; exec sleep 30`)
	s.Detach = true
	id := r.start(s, delay(20000))
	pid := pidFrom(t, filepath.Join(r.web, "pid"))
	// Step 2 begins once the detached command counts as started.
	for deadline := time.Now().Add(time.Minute); r.view(id).Step != 2; {
		if time.Now().After(deadline) {
			t.Fatalf("run = %+v", r.view(id))
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.e.Cancel(id)
	if d := r.finish(id); d.Status != model.RunCancelled {
		t.Errorf("detail = %+v", d)
	}
	r.e.Stop()
	time.Sleep(100 * time.Millisecond)
	if !alive(pid) {
		t.Fatal("the detached command was stopped")
	}
	// It leads a session of its own.
	if group, err := syscall.Getpgid(pid); err != nil || group != pid {
		t.Errorf("group %d, %v", group, err)
	}
	if got := read(t, log); got != "started\nproblem\n" {
		t.Errorf("log = %q", got)
	}
	info, err := os.Stat(log)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode = %o", mode)
	}
}

func TestDetachResult(t *testing.T) {
	// Every command here ends by itself, so a long wait costs nothing and a slow
	// machine cannot make one count as still running.
	setDetachWait(t, time.Minute)
	r := newRig(t)
	s := shell("echo broken; exit 7")
	s.Detach = true
	s.Label = "Server"
	d := r.run(s)
	wantFailed(t, d, "Exit code 7")
	if d.ExitCode == nil || *d.ExitCode != 7 || !slices.Equal(d.Tail, []string{"broken"}) {
		t.Errorf("detail = %+v", d)
	}
	if got := read(t, filepath.Join(r.logs, "m-1.log")); got != "broken\n" {
		t.Errorf("log = %q", got)
	}
	// The copy is cleaned like any output.
	s.Script = `printf '\033[31mred\033[0m\a\n'; exit 1`
	if d = r.run(s); !slices.Equal(d.Tail, []string{"red"}) {
		t.Errorf("tail = %q", d.Tail)
	}

	// Only the last 64 KB of a long log: 65 lines of 1000 bytes and a part of one.
	s.Script = `printf '%0999d\n' {1..200}; exit 1`
	id := r.start(s)
	wantFailed(t, r.finish(id), "Exit code 1")
	r.e.mu.Lock()
	out := r.e.findLocked(id).out
	r.e.mu.Unlock()
	if lines := out.last(1000); len(lines) != 66 {
		t.Errorf("%d lines copied, want 66", len(lines))
	}

	s.Script = "true"
	wantOK(t, r.run(s))
}

// A macro whose project is not in the list does not run somewhere else.
func TestMissingProject(t *testing.T) {
	r := newRig(t)
	d := r.finish(r.startMacro(model.Macro{ID: "p", Project: "gone", Steps: []model.Step{
		shell("touch ran"),
		{Type: model.StepSystem, Op: model.OpLock},
	}}))
	wantFailed(t, d, "No project chosen")
	r.e.Stop() // whatever had been started is over now
	if calls := r.f.Calls(); len(calls) != 0 {
		t.Errorf("calls = %v", calls)
	}
	noFile(t, r.root, "ran")
}

func TestCancelWhileDetaching(t *testing.T) {
	setDetachWait(t, time.Minute) // so that the step's own 100 ms always end first
	r := newRig(t)
	s := shell("echo $$ > pid; exec sleep 30")
	s.Detach, s.TimeoutMs = true, 100
	id := r.start(s)
	pid := pidFrom(t, filepath.Join(r.web, "pid"))
	wantFailed(t, r.finish(id), "Timed out")
	if !alive(pid) {
		t.Error("the detached command was stopped")
	}
}

func TestUnlessPort(t *testing.T) {
	setDetachWait(t, time.Minute) // the detached command ends by itself
	for _, detach := range []bool{false, true} {
		t.Run("detach "+strconv.FormatBool(detach), func(t *testing.T) {
			r := newRig(t)
			s := shell("touch ran")
			s.Detach = detach
			ran := filepath.Join(r.web, "ran")

			s.UnlessPort = listen(t, "127.0.0.1:0")
			s.Cwd = "~/nothing" // a skipped step does not look at its folder
			wantOK(t, r.run(s))
			if _, err := os.Stat(ran); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("ran although the port answers")
			}

			s.UnlessPort, s.Cwd = freePort(t), ""
			wantOK(t, r.run(s))
			if _, err := os.Stat(ran); err != nil {
				t.Fatal("did not run although nothing listens")
			}
		})
	}
}

// A command left out because its port was open is told apart from one that ran.
func TestStepSkipped(t *testing.T) {
	r := newRig(t)
	open := shell("echo ran")
	open.UnlessPort = listen(t, "127.0.0.1:0")
	id := r.start(open, shell("echo after"))
	wantOK(t, r.finish(id))
	got := r.steps(id)
	if len(got) != 2 || got[0].Status != model.StatusSkipped || got[0].Error != "" || got[1].Status != model.RunOK {
		t.Errorf("steps = %+v", got)
	}
}

// Rule 140, the engine's part: what a command that was left running printed is
// in the editor's view of a run whose wait failed, and in nothing else.
func TestRule140(t *testing.T) {
	setDetachWait(t, 400*time.Millisecond)
	r := newRig(t)
	left := func(script string) model.Step {
		s := shell(script)
		s.Detach = true
		return s
	}
	wait := func(port int) model.Step {
		return model.Step{Type: model.StepWaitPort, Port: port, TimeoutMs: 200}
	}
	// The sleeps are short, so that nothing is left behind.
	long := `i=1; while (( i <= 30 )); do echo "marker $i"; (( i++ )); done; printf '\033[31mred\033[0m\n'; exec sleep 3`
	id := r.start(left("echo first; exec sleep 3"), left(long), left("echo quick"), wait(freePort(t)))
	d := r.finish(id)
	v, _ := r.e.Detail(id)
	if v.Because == nil || v.Because.Step != 2 {
		t.Fatalf("because = %+v", v.Because)
	}
	lines := v.Because.Lines
	if len(lines) != 20 || lines[0] != "marker 12" || lines[19] != "red" {
		t.Errorf("lines = %q", lines)
	}
	if strings.Contains(strings.Join(d.Tail, "\n")+d.Error, "marker") {
		t.Errorf("the output for phones: %q %q", d.Tail, d.Error)
	}

	// Waiting for a page says the same.
	id = r.start(left("echo page; exec sleep 3"),
		model.Step{Type: model.StepWaitHTTP, URL: "http://127.0.0.1:" + strconv.Itoa(freePort(t)), TimeoutMs: 200})
	r.finish(id)
	if v, _ := r.e.Detail(id); v.Because == nil || v.Because.Step != 1 || !slices.Equal(v.Because.Lines, []string{"page"}) {
		t.Errorf("wait.http: %+v", v.Because)
	}

	open := listen(t, "127.0.0.1:0")
	skipped := left("echo never")
	skipped.UnlessPort = open
	cancelled := r.start(left("exec sleep 3"), model.Step{Type: model.StepWaitPort, Port: freePort(t)})
	time.Sleep(time.Second)
	r.e.Cancel(cancelled)
	r.finish(cancelled)
	none := func(name, id string) {
		t.Helper()
		r.finish(id)
		if v, _ := r.e.Detail(id); v.Because != nil {
			t.Errorf("%s: %+v", name, v.Because)
		}
	}
	none("cancelled", cancelled)
	// One after the other: a macro runs once at a time.
	for name, steps := range map[string][]model.Step{
		"nothing left":  {left("echo quick"), wait(freePort(t))},
		"left out":      {skipped, wait(freePort(t))},
		"not a command": {wait(freePort(t))},
		"the wait went": {left("exec sleep 3"), wait(open)},
		"other failure": {left("exec sleep 3"), shell("exit 3")},
	} {
		none(name, r.start(steps...))
	}
}
