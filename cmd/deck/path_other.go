//go:build !darwin

package main

import "os/exec"

// loginShell is "": the PATH of the program is used as it is.
const loginShell = ""

func ownSession(*exec.Cmd) {}
