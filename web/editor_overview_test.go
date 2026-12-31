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

// The first start stands in the overview's place while no phone is paired and it
// is not over. A list that isn't known is no empty list, and a reading made
// before the page came can't begin it, because it asks for a code.
func TestOverviewFirstStart(t *testing.T) {
	overview := readFile(t, "admin/overview.js")
	for _, want := range []string{
		"const paired = known.devices?.length;",
		"paired === 0 && !firstStartOver()",
		"facts.now.devices?.length === 0 && !firstStartOver()",
	} {
		if !strings.Contains(overview, want) {
			t.Errorf("overview.js does not have %q", want)
		}
	}

	first := readFile(t, "admin/first.js")
	for _, want := range []string{
		"import { codeCard } from './phones.js';",
		"'Turn your phone into a deck for this computer'",
		"'Good to know first'",
		"'Skip to the overview'",
	} {
		if !strings.Contains(first, want) {
			t.Errorf("first.js does not have %q", want)
		}
	}
	// The card is told what differs here, and nothing of it is changed from
	// outside; the top line is named by the shell.
	for _, want := range []string{"heading: 'Add your phone'", "onNoCamera:"} {
		if !strings.Contains(first, want) {
			t.Errorf("first.js does not give the code card %q", want)
		}
	}
	for _, reach := range []string{"codes.node.querySelector", "codes.node.addEventListener"} {
		if strings.Contains(first, reach) {
			t.Errorf("first.js has %q", reach)
		}
	}
	if !strings.Contains(overview, "retitle(toFirst ? 'Welcome' : '')") || strings.Contains(overview, "querySelector('h1')") {
		t.Error("overview.js does not name the title through the shell")
	}
	// One card and one code, which is the card's to ask for.
	for _, once := range []string{"codeCard({", "codes.show()"} {
		if n := strings.Count(first, once); n != 1 {
			t.Errorf("first.js has %q %d times, want 1", once, n)
		}
	}
	if strings.Contains(first, "api.") || strings.Contains(first, "/admin/") {
		t.Error("first.js asks the program itself")
	}
	// With a blocked storage the page is shown once more, and nothing else goes wrong.
	for _, call := range []string{"getItem", "setItem"} {
		guarded := regexp.MustCompile(`try \{[^{}]*localStorage\.` + call + `\([^{}]*\} catch \{`)
		if !guarded.MatchString(first) {
			t.Errorf("first.js calls %s outside a try", call)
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
