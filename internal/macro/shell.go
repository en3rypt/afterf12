package macro

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"deck/internal/model"
)

const (
	shellPath = "/bin/zsh"
	killAfter = 3 * time.Second // from SIGTERM to SIGKILL
	waitDelay = 4 * time.Second
	logTail   = 64 << 10 // how much of a failed detached command's log is shown
)

// detachWait is how long a detached command is watched: one that is still
// running after it counts as started. A variable only so that a test can raise it.
var detachWait = 300 * time.Millisecond

// errSkipped is what shell returns for a command that it did not start, because
// the port of the step was open.
var errSkipped = errors.New("skipped")

// shell runs the script of a shell step. The script is passed on exactly as
// written: project values reach it only through the environment.
func (e *Engine) shell(ctx context.Context, r *run, n int, s model.Step) error {
	if s.UnlessPort > 0 && portOpen(ctx, s.UnlessPort) {
		return errSkipped
	}
	var dir string
	switch {
	case s.Cwd != "":
		var err error
		if dir, err = e.path(r, s.Cwd); err != nil {
			return err
		}
	case r.project != nil:
		dir = e.home(r.project.Path)
	default:
		dir = e.env.Home
	}
	if err := folder(dir); err != nil {
		return err
	}
	if s.Detach {
		return e.detach(ctx, r, n, s.Script, dir)
	}

	cmd := exec.CommandContext(ctx, shellPath, "-c", s.Script)
	cmd.Dir, cmd.Env = dir, e.environ(r.project)
	out := &cleaner{out: r.out}
	cmd.Stdout, cmd.Stderr = out, out // one pipe for both
	newGroup(cmd)
	procs := &group{killed: make(chan struct{})}
	cmd.Cancel = func() error { return procs.terminate(cmd.Process) }
	cmd.WaitDelay = waitDelay
	if err := cmd.Start(); err != nil {
		return err
	}
	// exec no longer calls Cancel once the shell has exited, but what it left
	// behind may still hold the output open.
	stop := context.AfterFunc(ctx, func() { procs.terminate(cmd.Process) })
	err := cmd.Wait()
	stop()
	if ctx.Err() != nil {
		procs.end(cmd.Process)
	}
	out.flush()

	code := cmd.ProcessState.ExitCode() // -1 if a signal ended it
	if code >= 0 {
		e.setExitCode(r, code)
	}
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.Success() {
		err = nil
	}
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case code > 0:
		return exitFailure(code)
	}
	return err
}

// detach starts the script in a session of its own, with its output in a log
// file. It outlives the run and the engine.
func (e *Engine) detach(ctx context.Context, r *run, n int, script, dir string) error {
	if err := os.MkdirAll(e.env.LogDir, 0o700); err != nil {
		return err
	}
	path := e.logPath(r, n)
	log, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer log.Close() // the child has its own handle
	if err := log.Chmod(0o600); err != nil {
		return err
	}

	cmd := exec.Command(shellPath, "-c", script)
	cmd.Dir, cmd.Env = dir, e.environ(r.project)
	cmd.Stdout, cmd.Stderr = log, log
	newSession(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		code := cmd.ProcessState.ExitCode()
		if code >= 0 {
			e.setExitCode(r, code)
		}
		if err != nil {
			e.copyLog(path, r.out)
		}
		if code > 0 {
			return exitFailure(code)
		}
		return err
	case <-time.After(detachWait):
		r.left = n
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// logPath is the file with the output of the command that step n leaves running.
func (e *Engine) logPath(r *run, n int) string {
	return filepath.Join(e.env.LogDir, r.view.MacroID+"-"+strconv.Itoa(n)+".log")
}

// copyLog puts the end of a log file into the output of a run.
func (e *Engine) copyLog(path string, out *ring) {
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		var info os.FileInfo
		if info, err = f.Stat(); err == nil {
			start := max(info.Size()-logTail, 0)
			c := &cleaner{out: out}
			_, err = io.Copy(c, io.NewSectionReader(f, start, info.Size()-start))
			c.flush()
		}
	}
	if err != nil {
		e.env.Log.Warn("cannot read the log of a detached command", "error", err)
	}
}

func exitFailure(code int) *failure { return fail("Exit code " + strconv.Itoa(code)) }

// environ is this program's environment without CLAUDE* and DECK_PROJECT_*,
// with the resolved PATH and, if there is a project, the project.
func (e *Engine) environ(project *model.Project) []string {
	var env []string
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "CLAUDE") || strings.HasPrefix(v, "DECK_PROJECT_") || strings.HasPrefix(v, "PATH=") {
			continue
		}
		env = append(env, v)
	}
	// Of two values of one name, exec keeps the later one.
	env = append(env, "PATH="+e.env.Path, "NO_COLOR=1", "TERM=dumb")
	if project != nil {
		env = append(env,
			"DECK_PROJECT_PATH="+e.home(project.Path),
			"DECK_PROJECT_NAME="+project.Name)
	}
	return env
}
