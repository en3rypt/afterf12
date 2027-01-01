package web

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
)

// The editor has the page of the model: as many columns and rows, and the same
// cells kept for requests. Nothing it places or moves lands on them, and the
// colours it offers are those the program takes.
func TestEditorPlaces(t *testing.T) {
	script := readFile(t, "admin/layout.js")
	numbers := func(pattern string) []int {
		m := regexp.MustCompile(pattern).FindStringSubmatch(script)
		if m == nil {
			t.Fatalf("layout.js has nothing like %s", pattern)
		}
		out := make([]int, len(m)-1)
		for i, s := range m[1:] {
			n, err := strconv.Atoi(s)
			if err != nil {
				t.Fatal(err)
			}
			out[i] = n
		}
		return out
	}
	columns := numbers(`(?m)^const COLUMNS = (\d+);`)[0]
	rows := numbers(`(?m)^const ROWS = (\d+);`)[0]
	if columns != model.Columns || rows != model.Rows {
		t.Errorf("layout.js has a page of %d x %d, the model of %d x %d", columns, rows, model.Columns, model.Rows)
	}
	kept := numbers(`(?m)^const KEPT = \{ x: (\d+), y: (\d+), w: (\d+), h: (\d+) \};`)
	for cell := range model.SlotsPerPage {
		x, y := cell%model.Columns, cell/model.Columns
		inside := x >= kept[0] && x < kept[0]+kept[2] && y >= kept[1] && y < kept[1]+kept[3]
		if want := model.CardCovers(model.Columns, cell); inside != want {
			t.Errorf("layout.js keeps cell %d: %v, the model: %v", cell, inside, want)
		}
	}
	for _, head := range []string{"function landing(", "function freeSlot(", "function unfit("} {
		if !strings.Contains(bodyOf(t, "admin/layout.js", head), "kept(area)") {
			t.Errorf("layout.js: %s does not ask whether the place is kept", head)
		}
	}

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
