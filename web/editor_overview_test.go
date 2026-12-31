package web

import (
	"regexp"
	"strings"
	"testing"
)

// Overview says what isn't known, and claims nothing that the program doesn't
// keep.
func TestOverviewHonest(t *testing.T) {
	src := readFile(t, "admin/overview.js")
	if !strings.Contains(src, "Not known") {
		t.Error(`overview.js does not have "Not known"`)
	}
	if strings.Contains(src, "Running since") {
		t.Error(`overview.js has "Running since"`)
	}
	ago := regexp.MustCompile(`\bago\b`)
	for line := range strings.Lines(src) {
		if ago.MatchString(line) && !strings.Contains(line, "Last seen") {
			t.Errorf(`overview.js has "ago" outside "Last seen": %s`, strings.TrimSpace(line))
		}
	}
}

// Overview, a key's needs and what they are told by only read: nothing is
// written, and the facts are read only when a page asks, without a timer.
func TestRule122(t *testing.T) {
	writes := regexp.MustCompile(`\bapi\.(put|post|patch|del)\b|\bsave\(`)
	for _, name := range []string{"admin/facts.js", "admin/needs.js", "admin/overview.js"} {
		if found := writes.FindString(readFile(t, name)); found != "" {
			t.Errorf("%s calls %s", name, found)
		}
	}
	for _, name := range []string{"admin/facts.js", "admin/needs.js"} {
		if found := regexp.MustCompile(`\bset(Timeout|Interval)\b`).FindString(readFile(t, name)); found != "" {
			t.Errorf("%s has %s", name, found)
		}
	}
}

// "Recent changes" lists what the program keeps and restores nothing itself:
// "Restore" hands the entry and the page to Deck.
func TestOverviewRecentChanges(t *testing.T) {
	src := readFile(t, "admin/overview.js")
	for _, want := range []string{
		"api.get('/admin/history')",
		"openAt('deck', { history: { entry:",
		"openAt('deck', { history: {} });", // "All history" opens the panel
		"Restoring one page leaves the other pages and your phones as they are.",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("overview.js does not have %q", want)
		}
	}
	for _, path := range []string{"/admin/history/back", "/admin/history/page", "/admin/backup", "/admin/reset"} {
		if strings.Contains(src, path) {
			t.Errorf("overview.js has %q", path)
		}
	}
}
