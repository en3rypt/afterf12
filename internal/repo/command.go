package repo

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"
)

// pipeDelay bounds the wait for output still held open by a child.
const pipeDelay = time.Second

// capped keeps at most max bytes and calls stop when more arrive.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
	stop func()
}

func (c *capped) Write(p []byte) (int, error) {
	if c.over || c.buf.Len()+len(p) > c.max {
		c.over = true
		c.stop()
	} else {
		c.buf.Write(p)
	}
	return len(p), nil
}

// command runs a program in dir with exactly the environment env. The code is
// -1 if it didn't run, took longer than limit or printed more than max bytes.
func (w *Watcher) command(ctx context.Context, limit time.Duration, max int, dir string, env []string, name string, args ...string) (stdout, stderr []byte, code int) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out := &capped{max: max, stop: cancel}
	errOut := &capped{max: max, stop: cancel}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, out, errOut
	cmd.WaitDelay = pipeDelay
	err := w.run(cmd)
	switch {
	case ctx.Err() != nil:
		code = -1
	case err == nil || errors.Is(err, exec.ErrWaitDelay):
	case cmd.ProcessState != nil:
		code = cmd.ProcessState.ExitCode()
	default:
		code = -1
	}
	return out.buf.Bytes(), errOut.buf.Bytes(), code
}
