package web

import (
	"strings"
	"testing"
)

// layout.js and the guide name the parts of Settings, so their titles stay, and
// every setting is a switch of parts.js.
func TestSettingsTitles(t *testing.T) {
	src := readFile(t, "admin/settings.js")
	for _, title := range []string{"Git", "Keyboard", "Addresses", "Version", "Menu bar"} {
		if !strings.Contains(src, "'"+title+"'") {
			t.Errorf("settings.js does not have the title %q", title)
		}
	}
	// Conversations is under Agents since the new map, with its switch.
	if strings.Contains(src, "'Conversations'") {
		t.Error("settings.js still has the title 'Conversations'")
	}
	if n := strings.Count(src, "check("); n != 6 {
		t.Errorf("settings.js has %d calls of check, want 6", n)
	}
	if !strings.Contains(src, "toggle()") {
		t.Error("settings.js makes no switch with toggle")
	}
	for _, other := range []string{"'switch'", "role=", "'checkbox'"} {
		if strings.Contains(src, other) {
			t.Errorf("settings.js has %s: take toggle of parts.js", other)
		}
	}
}
