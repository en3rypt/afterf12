package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every page that app.js opens over the deck is the file of its name in
// web/extra, with mount(box, tools, args). No other file there has such a
// mount, and a page is opened in one place.
func TestPages(t *testing.T) {
	app := readFile(t, "phone/app.js")
	block := part(t, "PAGES", app, "\nconst PAGES = {\n", "\n};")
	var pages []string
	for _, m := range regexp.MustCompile(`(?m)^  ([a-z]+): \{`).FindAllStringSubmatch(block, -1) {
		pages = append(pages, "extra/"+m[1]+".js")
	}
	if len(pages) == 0 {
		t.Fatal("PAGES names no page")
	}
	mounts := regexp.MustCompile(`(?m)^export (async )?function mount\(|^export const mount\b|^export \{[^}]*\bmount\b[^}]*\}`)
	there := files(t, "extra")
	for _, name := range pages {
		switch {
		case !slices.Contains(there, name):
			t.Errorf("%s is not there", name)
		case !mounts.MatchString(readFile(t, name)):
			t.Errorf("%s exports no mount", name)
		}
	}
	for _, name := range there {
		if strings.HasSuffix(name, ".js") && !slices.Contains(pages, name) && mounts.MatchString(readFile(t, name)) {
			t.Errorf("%s exports mount and is no page of PAGES", name)
		}
	}
	if n := strings.Count(app, "module.mount("); n != 1 {
		t.Errorf("app.js mounts a page in %d places, want one", n)
	}
}

// pageSheet holds the stylesheet of a page to the rules of the frame: every
// selector starts at a page of its own, no colour is written but as a token,
// there is no address, and every class it names is one that is given.
func pageSheet(t *testing.T, name string) {
	t.Helper()
	rules := sheetRules(t, name)
	if len(rules) == 0 {
		t.Fatalf("%s has no rules", name)
	}
	own := regexp.MustCompile(`^\.fr([^\w]|$)`)
	if found := regexp.MustCompile(`(?i)url\(|@import`).FindString(cssComments.ReplaceAllString(readFile(t, name), "")); found != "" {
		t.Errorf("%s has %q", name, found)
	}
	for _, rule := range rules {
		// The steps of an animation are no selectors.
		if strings.HasPrefix(rule.at, "@keyframes") {
			continue
		}
		for _, selector := range selectors(rule.selector) {
			if !own.MatchString(selector) {
				t.Errorf("%s: %q does not start at .fr", name, selector)
			}
		}
		for _, decl := range rule.decls {
			if found := writtenColour.FindString(thinWhite.ReplaceAllString(decl[1], "")); found != "" {
				t.Errorf("%s: %s writes %s: %s", name, rule.selector, decl[0], decl[1])
			}
		}
	}
	deadClasses(t, name)
}
