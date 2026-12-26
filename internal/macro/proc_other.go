//go:build !darwin

package macro

import (
	"os"
	"os/exec"
)

// There are no process groups here: only the command itself is ended.

func newGroup(*exec.Cmd) {}

func newSession(*exec.Cmd) {}

type group struct {
	killed chan struct{}
}

func (g *group) terminate(p *os.Process) error { return p.Kill() }

func (g *group) end(*os.Process) {}
