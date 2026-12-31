package web

import (
	"regexp"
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
	// What full control is comes from rights.js, where TestRights reads it.
	if want := "import { FULL, "; !strings.Contains(src, want) {
		t.Errorf("phones.js does not take FULL from rights.js")
	}
}

// A right is given at once, from one place, and a right is not shown as given
// before the program has said so: the controls are drawn again from what it last
// said before and after the request.
func TestRightsAtOnce(t *testing.T) {
	src := readFile(t, "admin/phones.js")
	send := regexp.MustCompile(`api\.patch\([^;]*\bmay\b[^;]*;`)
	if n := len(send.FindAllString(src, -1)); n != 1 {
		t.Fatalf("phones.js sends may with a PATCH in %d places, want 1", n)
	}
	_, rest, found := strings.Cut(src, "async function allow(")
	body, _, closed := strings.Cut(rest, "\n  }\n")
	at := send.FindStringIndex(body)
	if !found || !closed || at == nil {
		t.Fatal("the PATCH with may is not inside allow")
	}
	if !strings.Contains(body[:at[0]], "drawSide();") || !strings.Contains(body[at[1]:], "drawSide();") {
		t.Error("allow does not draw the controls again before and after the PATCH")
	}
}
