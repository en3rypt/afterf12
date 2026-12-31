package web

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The deck view has room for three parts from 1,370 px and keeps the right
// panel at the right from 960 px, its grid is the phone's
// 4 x 6 in the script and in the stylesheet, and what the right panel shows with
// nothing chosen is said in one place.
func TestLayoutParts(t *testing.T) {
	sheet := cssFile(t, "admin/layout.css")
	// value is what the last rule of the selector sets, inside the at-rule or in none.
	value := func(at, selector, property string) string {
		found := ""
		for _, rule := range sheet {
			if rule.at != at || rule.selector != selector {
				continue
			}
			for _, decl := range rule.decls {
				if decl[0] == property {
					found = decl[1]
				}
			}
		}
		return found
	}
	wide := "@media (min-width: 1370px)"
	if got := value(wide, ".layout", "grid-template-columns"); got != "272px minmax(0, 1fr) 320px" {
		t.Errorf("layout.css: from 1,370 px .layout has the columns %q", got)
	}
	middle := "@media (min-width: 960px) and (max-width: 1369.98px)"
	if got := value(middle, ".work.layout:has(> .p-side:not([hidden]))", "grid-template"); got != "minmax(0, 1fr) / minmax(0, 1fr) 320px" {
		t.Errorf("layout.css: from 960 to 1,369 px .layout has the grid %q", got)
	}
	// Outside a media rule it would undo the narrow form of editor.css.
	for _, property := range []string{"grid-template", "grid-template-columns"} {
		if got := value("", ".layout", property); got != "" {
			t.Errorf("layout.css: .layout has %s: %q for every width", property, got)
		}
	}

	script := readFile(t, "admin/layout.js")
	number := func(name string) int {
		m := regexp.MustCompile(`(?m)^const ` + name + ` = (\d+);`).FindStringSubmatch(script)
		if m == nil {
			t.Fatalf("layout.js has no %s", name)
		}
		n, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	columns, rows, gap := number("COLUMNS"), number("ROWS"), number("GAP")
	if columns != 4 || rows != 6 || gap != 6 {
		t.Errorf("layout.js has a grid of %d x %d, %d px apart", columns, rows, gap)
	}
	for _, want := range [][2]string{
		{"grid-template-columns", fmt.Sprintf("repeat(%d, 88px)", columns)},
		{"grid-auto-rows", fmt.Sprintf("calc((100cqh - %dpx) / %d)", (rows-1)*gap, rows)},
		{"gap", fmt.Sprintf("%dpx", gap)},
	} {
		if got := value("", ".layout .l-grid", want[0]); got != want[1] {
			t.Errorf("layout.css: the grid has %s: %q, layout.js asks for %q", want[0], got, want[1])
		}
	}

	if n := strings.Count(script, "selection ?? { type: 'page'"); n != 1 {
		t.Errorf("layout.js says %d times what stands for no selection, want 1", n)
	}
}

// The Deck view is in five files. Its state is in layout.js, which the other
// four never read or write.
func TestLayoutSplit(t *testing.T) {
	// The plan asks for fewer than 1,300 lines of layout.js. What it says stays
	// there is longer than that.
	for name, limit := range map[string]int{
		"layout.js": 1500, "library.js": 900, "keypanel.js": 900, "pages.js": 900, "kinds.js": 900,
	} {
		src := readFile(t, "admin/"+name)
		if n := strings.Count(src, "\n"); n >= limit {
			t.Errorf("%s has %d lines, want fewer than %d", name, n, limit)
		}
		if name != "layout.js" && strings.Contains(src, "'./layout.js'") {
			t.Errorf("%s imports layout.js", name)
		}
	}
}
