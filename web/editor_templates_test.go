package web

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// "Turn on" waits until all above it has been in view. That holds only if the
// gate looks at the box that scrolls, and no text above it scrolls by itself.
func TestGateSeesAll(t *testing.T) {
	script := readFile(t, "admin/templates.js")
	// scrollerOf finds it, and the gate asks it twice: to look, and to scroll.
	if n := strings.Count(script, "closest('[data-scroll]')"); n != 1 {
		t.Errorf("templates.js has closest('[data-scroll]') %d times, want 1", n)
	}
	if n := strings.Count(script, "= scrollerOf(box)"); n != 2 {
		t.Errorf("templates.js asks scrollerOf(box) %d times, want 2", n)
	}
	if strings.Contains(script, "closest('.panel')") {
		t.Error("templates.js has closest('.panel'): the box that scrolls has data-scroll")
	}
	// The list of a file that is not added yet stands in the view's own panel at
	// the right, which is such a box. What was seen there does not count for the
	// deck.
	for _, want := range []string{
		"const side = el('div', { class: 'scroll', 'data-scroll': true, 'data-long': true });",
		"ui.side.replaceChildren(...(n ? [", "prefix: 'tpl-',",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("templates.js does not have %q", want)
		}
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

// Nothing that arrived switched off is turned on before its whole text has been
// in view, wherever that is done: one function takes "off" away, and only a gate
// calls it, after it has seen all.
func TestRule129(t *testing.T) {
	taken := regexp.MustCompile(`delete\s+[\w.?]+\.off\b|delete\s+[\w.?]+\[['"]off['"]\]|\.off\s*=[^=]|\boff:\s*false\b`)
	var got []string
	for _, name := range files(t, "admin") {
		if path.Ext(name) != ".js" {
			continue
		}
		for _, found := range taken.FindAllString(readFile(t, name), -1) {
			got = append(got, name+": "+found)
		}
	}
	if want := []string{"admin/templates.js: delete item.off"}; !slices.Equal(got, want) {
		t.Errorf("off is taken away here: %q, want %q", got, want)
	}

	script := readFile(t, "admin/templates.js")
	if n := strings.Count(script, "unswitch("); n != 2 {
		t.Errorf("templates.js names unswitch( %d times, want its function and one call", n)
	}
	gate := bodyOf(t, "admin/templates.js", "function gate(")
	seen, call := strings.Index(gate, "if (state.done) {"), strings.Index(gate, "write(() => unswitch(items));")
	if seen < 0 || call < seen {
		t.Error("gate does not turn on only after all has been seen")
	}
}

// A template file with a marked line is not saved or copied until each such line
// is left in.
func TestMarkedLinesFirst(t *testing.T) {
	for _, head := range []string{"function saveFile(", "async function copy("} {
		body := bodyOf(t, "admin/templates.js", head)
		_, first, _ := strings.Cut(body, "{\n")
		if first = strings.TrimSpace(first); !strings.HasPrefix(first, "if (!file || undecided()) return;") {
			t.Errorf("%s does not return first while a line is not decided", head)
		}
	}
}

// A refused file says what was looked at: the five things in the order of the
// program's checks, each passed, failed or not reached, in words too.
func TestWhatWasChecked(t *testing.T) {
	script := readFile(t, "admin/templates.js")
	at := 0
	for _, want := range []string{
		"'It can be read',", "`It is a template of ${", "'It is not from a newer version',",
		"'It is not damaged',", "'It holds no hidden characters',",
	} {
		i := strings.Index(script[at:], want)
		if i < 0 {
			t.Fatalf("templates.js does not have %q in the order of the checks", want)
		}
		at += i + len(want)
	}
	body := bodyOf(t, "admin/templates.js", "function checkList(")
	for _, want := range []string{
		"icon('check'), 'Passed'", "icon('x'), 'Failed'", "icon('dash'), 'Not checked'", "'aria-label': 'What was looked at'",
		"removeAttribute('aria-hidden')",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("checkList does not have %q", want)
		}
	}
	if !strings.Contains(script, "refuse(err.message, err.checks,") {
		t.Error("what the program says was checked does not reach the list")
	}
}

// The keys that are left out are named, each with why the program gives.
func TestKeysLeftOutByName(t *testing.T) {
	script := readFile(t, "admin/templates.js")
	body := bodyOf(t, "admin/templates.js", "function leftOutNote(")
	for _, want := range []string{"is left out.", "are left out."} {
		if !strings.Contains(body, want) {
			t.Errorf("leftOutNote does not say %q", want)
		}
	}
	for _, why := range []string{"kind", "field", "macro", "target"} {
		if !strings.Contains(script, "\n  "+why+": ['") {
			t.Errorf("templates.js has no words for a key left out for its %s", why)
		}
	}
	if !strings.Contains(script, "leftOutNote(parts)") {
		t.Error("the preview does not show what is left out")
	}
}

// A marked line says what it is part of, and leads to a macro, prompt or key.
func TestMarkedLineLeads(t *testing.T) {
	body := bodyOf(t, "admin/templates.js", "function leadTo(")
	for _, want := range []string{
		"openAt('macros', { macro: id })", "openAt('shared', { item: id })", "close({ key: id })",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("leadTo does not have %q", want)
		}
	}
	if !strings.Contains(readFile(t, "admin/templates.js"), "'Open it'") {
		t.Error(`templates.js has no "Open it"`)
	}
}
