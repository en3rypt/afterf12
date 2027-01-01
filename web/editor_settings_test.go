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

// The row "Clock" has three buttons, and saves what the program knows.
func TestClockRow(t *testing.T) {
	src := readFile(t, "admin/settings.js")
	for _, want := range []string{
		"const CLOCKS = [['', 'As the phone'], ['12', '12-hour'], ['24', '24-hour']];",
		"'Clock'", "'For every time the deck shows.'",
		"current.settings.clock = value;", "'aria-pressed'",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("settings.js does not have %q", want)
		}
	}
}

// The card Backup asks before each loss with ask of parts.js, and has the shell
// load the configuration anew after each of its four changes.
func TestBackupCard(t *testing.T) {
	src := readFile(t, "admin/settings.js")
	for _, want := range []string{
		"card('Backup'",
		// The shell reads the configuration anew after a change.
		"await reload()",
		"api.get('/admin/backup')", "'/admin/backup/read'", "'/admin/backup/restore'",
		"'/admin/history/back'", "api.del('/admin/history')", "'/admin/reset'",
		// The program takes no larger file, so none is sent.
		"MAX_BACKUP = 4 * 1024 * 1024",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("settings.js does not have %q", want)
		}
	}
	// The third way of "Start again?" is the question's own.
	if !strings.Contains(src, "other: { label: 'Save a backup first', run: saveFile },") {
		t.Error(`settings.js does not give "Save a backup first" to ask`)
	}
	if strings.Contains(src, "querySelector('.acts')") {
		t.Error("settings.js puts a button into the question itself")
	}
	if strings.Contains(src, "fill-bad") {
		t.Error("settings.js has a red button of its own: ask with ask of parts.js")
	}
	// Its own definition, then restore, go back, delete and reset.
	if n := strings.Count(src, "anew("); n != 5 {
		t.Errorf("settings.js has %d calls of anew, want 5", n)
	}
}
