package web

import (
	"slices"
	"strings"
	"testing"
)

// The code to pair stays readable in the light version and in the dark one, and
// a new phone starts with full control, which is every right but the last two.
func TestPhonesPaper(t *testing.T) {
	paper := slices.ContainsFunc(cssFile(t, "admin/phones.css"), func(rule cssRule) bool {
		return rule.at == "" && rule.selector == ".phones img" &&
			slices.Contains(rule.decls, [2]string{"background", "var(--e-paper)"})
	})
	if !paper {
		t.Error("phones.css: .phones img does not have background: var(--e-paper)")
	}

	src := readFile(t, "admin/phones.js")
	_, rest, found := strings.Cut(src, "const choice = el('select', {},")
	first, _, _ := strings.Cut(rest, "),")
	if !found || !strings.Contains(first, "value: 'full'") {
		t.Errorf("phones.js: the choice of a new phone's rights does not start with value: 'full'")
	}
	if want := "const FULL = RIGHTS.slice(0, -2)"; !strings.Contains(src, want) {
		t.Errorf("phones.js does not have %q", want)
	}
}
