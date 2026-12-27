package macro

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"deck/internal/model"
)

const (
	scriptKept  = 64 << 10 // bytes of each output of a script that are kept
	scriptFlood = 1 << 20  // bytes, both outputs together, after which a script is ended
)

// scriptLimit is how long a script may take. A variable only so that a test can
// shorten it.
var scriptLimit = 30 * time.Second

// Script is the command of a script key.
type Script struct {
	Text    string
	Dir     string         // the folder; "" is the project's, else the home folder
	Project *model.Project // nil if the key has none
	Pressed bool           // a tap started it
}

// Output is what a script printed and how it ended.
type Output struct {
	Out, Err []string // the lines, without colour codes and control characters
	Code     int      // -1 if a signal ended it
	TimedOut bool     // it was ended after 30 s
	Flooded  bool     // it was ended because it printed too much
}

// RunScript runs s and returns when it and everything it started in its process
// group has ended: after 30 s at most, then first asked and 3 s later killed.
// It fails if s can't be started, with the short text of the reason, and with
// ctx's error if ctx ends first.
func (e *Engine) RunScript(ctx context.Context, s Script) (Output, error) {
	if err := ctx.Err(); err != nil {
		return Output{}, err
	}
	dir := e.env.Home
	switch {
	case s.Dir != "":
		dir = e.home(s.Dir)
	case s.Project != nil:
		dir = e.home(s.Project.Path)
	}
	if err := folder(dir); err != nil {
		return Output{}, err
	}

	// Ends with ctx, after the limit, or when too much was printed.
	limited, end := context.WithTimeout(ctx, scriptLimit)
	defer end()
	cmd := exec.CommandContext(limited, shellPath, "-c", s.Text)
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(e.environ(s.Project), func(v string) bool { return strings.HasPrefix(v, "DECK_PRESSED=") })
	if s.Pressed {
		cmd.Env = append(cmd.Env, "DECK_PRESSED=1")
	}
	var total atomic.Int64
	stdout, stderr := &printed{total: &total, flood: end}, &printed{total: &total, flood: end}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	newGroup(cmd)
	procs := &group{killed: make(chan struct{})}
	cmd.Cancel = func() error { return procs.terminate(cmd.Process) }
	cmd.WaitDelay = waitDelay
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return Output{}, ctx.Err()
		}
		return Output{}, fail(msgOther) // the error itself would name the folder
	}
	// As in shell: what the shell left behind may hold the output open.
	stop := context.AfterFunc(limited, func() { procs.terminate(cmd.Process) })
	cmd.Wait() // how it ended is in ProcessState and in the contexts
	stop()
	timedOut := errors.Is(limited.Err(), context.DeadlineExceeded)
	// Also after a good end: nothing a script started stays.
	procs.end(cmd.Process)

	o := Output{
		Out: stdout.lines(), Err: stderr.lines(),
		Code:     cmd.ProcessState.ExitCode(),
		TimedOut: timedOut,
		Flooded:  total.Load() > scriptFlood,
	}
	return o, ctx.Err()
}

// printed takes one output of a script: the start is kept, the rest is only
// counted.
type printed struct {
	kept  []byte
	total *atomic.Int64 // of both outputs
	flood func()        // may be called more than once
}

// Write never fails, so that the script is not stopped by a full pipe.
func (p *printed) Write(b []byte) (int, error) {
	p.kept = append(p.kept, b[:min(len(b), scriptKept-len(p.kept))]...)
	if p.total.Add(int64(len(b))) > scriptFlood {
		p.flood()
	}
	return len(b), nil
}

// lines is what was kept, cleaned like the output of a macro's command.
func (p *printed) lines() []string {
	var l lines
	c := &cleaner{out: &l}
	c.Write(p.kept)
	c.flush()
	return l
}

type lines []string

func (l *lines) push(line string) { *l = append(*l, line) }
