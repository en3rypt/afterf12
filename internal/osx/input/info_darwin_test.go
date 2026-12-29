package input

import (
	"syscall"
	"testing"
)

// What the editor is told on this Mac, for the test program. It is only read.
func TestInfo(t *testing.T) {
	version, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		t.Fatal(err)
	}
	got := Info()
	t.Logf("macOS %s: %+v", version, got)
	if got.Pane != paneName(version) {
		t.Errorf("Pane = %q on macOS %s", got.Pane, version)
	}
	// The test program is signed ad hoc, if at all, and is no app.
	if got.Stable {
		t.Error("the signature of the test program counts as lasting")
	}
	if got.App {
		t.Error("the test program counts as an app")
	}
	if again := Info(); again != got {
		t.Errorf("then %+v", again)
	}
}

func TestPaneName(t *testing.T) {
	const old, middle, newest = "Accessibility", "Device Control and Data Access", "System & App Protection Override"
	for version, want := range map[string]string{
		"26.7.3": old,
		"27.0":   middle,
		"27.2.1": middle,
		"27.3":   newest,
		"28.0":   newest,
		"":       old, // not readable
		"15.5":   old,
		"27":     middle,
		"27.10":  newest,
		"x.y":    old,
	} {
		if got := paneName(version); got != want {
			t.Errorf("paneName(%q) = %q, want %q", version, got, want)
		}
	}
}

func TestInBundle(t *testing.T) {
	for program, want := range map[string]bool{
		"/Applications/AfterF12.app/Contents/MacOS/afterf12":     true,
		"/Users/me/My Apps/AfterF12.app/Contents/MacOS/afterf12": true,
		"/Users/me/bin/afterf12":                                 false,
		"/Applications/AfterF12.app/Contents/MacOS/x/afterf12":   false,
		"/Applications/AfterF12.app/Contents/Resources/afterf12": false,
		"/Applications/AfterF12/Contents/MacOS/afterf12":         false,
		"": false,
	} {
		if got := inBundle(program); got != want {
			t.Errorf("inBundle(%q) = %v", program, got)
		}
	}
}
