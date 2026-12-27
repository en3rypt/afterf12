package input

/*
#cgo LDFLAGS: -framework Security
#include "input_darwin.h"
*/
import "C"

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"deck/internal/platform"
)

// Info is what the editor tells about the permission. It asks nobody.
func Info() platform.InputInfo { return info() }

// info is read at the first call and kept: none of it changes while the program
// runs.
var info = sync.OnceValue(func() platform.InputInfo {
	// A version that cannot be read is "", which paneName answers too.
	version, _ := syscall.Sysctl("kern.osproductversion")
	program, err := os.Executable()
	return platform.InputInfo{
		Pane:   paneName(version),
		Stable: C.deckInputStableSignature() != 0,
		// An app opened by the user is a child of launchd.
		App: err == nil && inBundle(program) && os.Getppid() == 1,
	}
})

// paneName is what System Settings calls the permission in the macOS of version,
// such as "26.7.3".
func paneName(version string) string {
	major, rest, _ := strings.Cut(version, ".")
	minor, _, _ := strings.Cut(rest, ".")
	// What cannot be read counts as 0.
	n, _ := strconv.Atoi(major)
	m, _ := strconv.Atoi(minor)
	switch {
	case n < 27:
		return "Accessibility"
	case n == 27 && m < 3:
		return "Device Control and Data Access"
	}
	return "System & App Protection Override"
}

// inBundle reports whether program is the program of an app.
func inBundle(program string) bool {
	return strings.HasSuffix(filepath.Dir(program), ".app/Contents/MacOS")
}
