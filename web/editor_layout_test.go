package web

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The deck view has room for three parts from 1,370 px, its grid is the phone's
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
