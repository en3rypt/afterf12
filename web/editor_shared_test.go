package web

import (
	"path"
	"strings"
	"testing"
)

// Projects, prompts and reasons have the Shared view, and Macros has given them
// up. What is not saved yet still says so, in both views.
func TestSharedLeavesMacros(t *testing.T) {
	macros, shared := readFile(t, "admin/macros.js"), readFile(t, "admin/shared.js")
	if strings.Contains(macros, "reasons") {
		t.Error("macros.js names the reasons, which are on the Shared view")
	}
	if !strings.Contains(shared, "'Saved once it is filled in'") {
		t.Error("shared.js does not say when a new item is saved")
	}
	if !strings.Contains(macros, "'Not filled in'") {
		t.Error("macros.js does not say that a new step is not filled in")
	}
	limits := 0
	for _, name := range files(t, "admin") {
		if path.Ext(name) == ".js" {
			limits += strings.Count(readFile(t, name), "MAX_REASONS = 12")
		}
	}
	if limits != 1 {
		t.Errorf("MAX_REASONS = 12 is in %d places, want 1", limits)
	}
}
