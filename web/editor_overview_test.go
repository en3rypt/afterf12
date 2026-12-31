package web

import (
	"regexp"
	"strings"
	"testing"
)

// Overview says what isn't known, claims nothing that the program doesn't keep,
// and changes nothing.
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
	if found := regexp.MustCompile(`\bapi\.(put|post|patch|del)\b`).FindString(src); found != "" {
		t.Errorf("overview.js calls %s", found)
	}
}
