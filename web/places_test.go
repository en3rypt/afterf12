package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// Rule 149: no way of the editor puts a key on the place that is kept for
// requests. Every way to a slot asks covered() of places.js, whose numbers are
// the model's (TestPlacesCopy).
func TestRule149(t *testing.T) {
	layout := readFile(t, "admin/layout.js")
	if !strings.Contains(layout, "const kept = ({ x, y }, columns = COLUMNS) => covered(columns, Math.max(y, 0) * columns + Math.max(x, 0));") {
		t.Error("layout.js: kept does not ask covered")
	}
	for _, c := range []struct{ file, head, asks string }{
		{"admin/layout.js", "function landing(", "kept(area)"},
		{"admin/layout.js", "function freeSlot(", "kept(area)"},
		{"admin/layout.js", "function unfit(", "kept(area)"},
		// Copies and moves to another page.
		{"admin/pages.js", "function places(", "ed.freeSlot("},
		// The library, and a starter.
		{"admin/library.js", "function place(", "ed.freeSlot("},
		{"admin/library.js", "function place(", "ed.landing("},
		{"admin/layout.js", "function addStarter(", "landing("},
		{"admin/layout.js", "function addStarter(", "freeSlot("},
		// What is dragged, and the keyboard.
		{"admin/drag.js", "function aim(", "ed.keptSays("},
		{"admin/drag.js", "function aim(", "ed.landing("},
		{"admin/layout.js", "function onKeydown(", "landing("},
		// The empty places of the picture.
		{"admin/stage.js", "function arrange(", "covered("},
	} {
		if !strings.Contains(bodyOf(t, c.file, c.head), c.asks) {
			t.Errorf("%s: %s does not ask %s", c.file, c.head, c.asks)
		}
	}
}

// A page's panel names the pages a profile can hold, and the editor offers the
// colours that the program takes.
func TestEditorPlaces(t *testing.T) {
	// A page's panel says which of the profile's pages it is, up to the last one
	// a profile can hold.
	places := regexp.MustCompile(`(?s)const ORDINALS = \[(.*?)\];`).FindStringSubmatch(readFile(t, "admin/pages.js"))
	if places == nil {
		t.Fatal("pages.js has no ORDINALS")
	}
	if n := len(regexp.MustCompile(`'[A-Za-z-]+'`).FindAllString(places[1], -1)); n != model.MaxPages {
		t.Errorf("pages.js names %d places of a page, a profile can hold %d pages", n, model.MaxPages)
	}

	list := regexp.MustCompile(`(?s)const COLOURS = \[(.*?)\n\];`).FindStringSubmatch(readFile(t, "admin/keypanel.js"))
	if list == nil {
		t.Fatal("keypanel.js has no COLOURS")
	}
	var words []string
	for _, m := range regexp.MustCompile(`\['([a-z]*)', '[A-Z][a-z]+'\]`).FindAllStringSubmatch(list[1], -1) {
		words = append(words, m[1])
	}
	// The first is "Automatic", which saves no word.
	if want := append([]string{""}, model.Colours...); !slices.Equal(words, want) {
		t.Errorf("keypanel.js offers the colours %q, want %q", words, want)
	}
}
