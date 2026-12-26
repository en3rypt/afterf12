package macro

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// newGroup makes cmd the leader of a process group of its own.
func newGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// newSession makes cmd the leader of a session of its own.
func newSession(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// group ends a command together with everything it started.
type group struct {
	mu     sync.Mutex
	err    error
	timer  *time.Timer // set once SIGTERM was sent
	killed chan struct{}
}

// terminate sends SIGTERM to the group of p, and SIGKILL 3 s later. Only the
// first call signals.
func (g *group) terminate(p *os.Process) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.timer != nil {
		return g.err
	}
	g.err = syscall.Kill(-p.Pid, syscall.SIGTERM)
	if errors.Is(g.err, syscall.ESRCH) {
		g.err = os.ErrProcessDone
	}
	g.timer = time.AfterFunc(killAfter, func() {
		syscall.Kill(-p.Pid, syscall.SIGKILL)
		close(g.killed)
	})
	return g.err
}

// end terminates the group and returns when it is empty or was killed.
func (g *group) end(p *os.Process) {
	g.terminate(p)
	defer g.timer.Stop()
	for syscall.Kill(-p.Pid, 0) == nil {
		select {
		case <-g.killed:
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
}
