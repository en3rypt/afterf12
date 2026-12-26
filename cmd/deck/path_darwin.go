package main

import (
	"os/exec"
	"syscall"
)

// loginShell is the shell that is asked for the PATH.
const loginShell = "/bin/zsh"

// ownSession keeps an interactive shell away from this program's terminal, and
// ends it together with everything it started.
func ownSession(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
