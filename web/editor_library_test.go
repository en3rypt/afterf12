package web

import (
	"path"
	"regexp"
	"strings"
	"testing"
)

// What a key keeps to type, copy or send is not searched: a hit would show it on
// screen. The search reads a key only through keyTexts.
func TestSearchKeepsPrivate(t *testing.T) {
	script := readFile(t, "admin/library.js")
	_, rest, found := strings.Cut(script, "export function keyTexts(")
	body, _, closed := strings.Cut(rest, "\n}")
	if !found || !closed {
		t.Fatal("library.js has no function keyTexts")
	}
	// As a member, as a name in brackets and as a name taken apart.
	private := regexp.MustCompile(`\.(text|prompt|keys)\b|\[['"\x60](text|prompt|keys)['"\x60]\]|[{,]\s*(text|prompt|keys)\s*[,}:=]`)
	if m := private.FindString(body); m != "" {
		t.Errorf("keyTexts reads %q", m)
	}
	// The stored prompts are not searched at all.
	if strings.Contains(script, "prompts") {
		t.Errorf("library.js reads the stored prompts")
	}
	if n := strings.Count(script, "keyTexts(key, macros)"); n != 2 {
		t.Errorf("library.js names keyTexts(key, macros) %d times, want its function and one call", n)
	}
}

// A thing whose key lacks a value is added all the same, as a draft: also a
// session with no project and a prompt with none stored.
func TestLibraryAddsDrafts(t *testing.T) {
	place := bodyOf(t, "admin/library.js", "function place(")
	for _, refusal := range []string{"under Shared first", "claude.new", "claude.prompt"} {
		if strings.Contains(place, refusal) {
			t.Errorf("library.js: place keeps a key out by %q", refusal)
		}
	}
	// What held a draft outside the configuration is gone.
	for _, name := range []string{"admin/library.js", "admin/layout.js", "admin/keypanel.js"} {
		if m := regexp.MustCompile(`dropDraft|ed\.draft\b`).FindString(readFile(t, name)); m != "" {
			t.Errorf("%s still has %q", name, m)
		}
	}
}

// The list in the page says that a key can be dragged. The drawer, which takes
// no drag, says what a click does.
func TestLibraryHint(t *testing.T) {
	script := readFile(t, "admin/library.js")
	for _, want := range []string{
		"class: 'hint l-how' }, 'Drag onto the deck, or press '",
		"class: 'hint l-how-drawer' }, 'Tap a key to add it at the first free place.'",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("library.js does not have %s", want)
		}
	}
	shown := map[string]string{}
	for _, rule := range cssFile(t, "admin/library.css") {
		for _, decl := range rule.decls {
			if decl[0] == "display" && rule.at == "" {
				shown[rule.selector] = decl[1]
			}
		}
	}
	for selector, want := range map[string]string{
		".l-how-drawer":                    "none",
		".p-list[data-open] .l-how-drawer": "block",
		".p-list[data-open] .l-how":        "none",
	} {
		if shown[selector] != want {
			t.Errorf("library.css: %s has display %q, want %q", selector, shown[selector], want)
		}
	}
}

// Rule 156: a key has the same number in the editor as on the phone. The
// numbers are counted by numbers() of key.js alone: face.js takes the pages of
// the configuration to it, and nothing else of the editor counts by itself.
func TestRule156(t *testing.T) {
	imported := regexp.MustCompile(`import\s*\{[^}]*\bnumbers\b[^}]*\}\s*from\s*'/s/shared/key.js'`)
	own := regexp.MustCompile(`\bfirst\s*\+|[=+]\s*13\b|'F'\s*\+`)
	for _, name := range files(t, "admin") {
		if path.Ext(name) != ".js" {
			continue
		}
		src := readFile(t, name)
		if imported.MatchString(src) != (name == "admin/face.js") {
			t.Errorf("%s: numbers() of key.js is imported by face.js, and by it alone", name)
		}
		// sample.js is the sample deck of the Style page: its keys are nobody's.
		if found := own.FindString(src); found != "" && name != "admin/sample.js" {
			t.Errorf("%s counts numbers itself: %q", name, found)
		}
	}
	// The panel, its header and the library ask for a key's number.
	for _, name := range []string{"admin/keypanel.js", "admin/library.js"} {
		if !strings.Contains(readFile(t, name), "ed.numberOf(") {
			t.Errorf("%s does not ask ed.numberOf for a key's number", name)
		}
	}
}
