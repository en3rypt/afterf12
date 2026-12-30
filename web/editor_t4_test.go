package web

import (
	"slices"
	"strings"
	"testing"
)

// "Turn on" waits until all above it has been in view. That holds only if the
// gate looks at the box that scrolls, and no text above it scrolls by itself.
func TestGateSeesAll(t *testing.T) {
	script := readFile(t, "admin/templates.js")
	if n := strings.Count(script, "closest('[data-scroll]')"); n != 2 {
		t.Errorf("templates.js has closest('[data-scroll]') %d times, want 2", n)
	}
	if strings.Contains(script, "closest('.panel')") {
		t.Error("templates.js has closest('.panel'): the box that scrolls has data-scroll")
	}

	// .off-text also has the class .code, which is a scroll box of 320 px.
	set := map[string]bool{}
	for _, rule := range cssFile(t, "admin/templates.css") {
		if rule.at == "" && slices.Contains(selectors(rule.selector), ".off-text") {
			for _, decl := range rule.decls {
				set[decl[0]+": "+decl[1]] = true
			}
		}
	}
	for _, want := range []string{"max-height: none", "overflow: visible"} {
		if !set[want] {
			t.Errorf("templates.css does not set %s for .off-text", want)
		}
	}
}
