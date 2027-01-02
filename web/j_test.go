package web

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The end of a question's options counts as seen only if its mark has a height:
// without one, no question could ever be answered.
func TestQuestionEndHasAHeight(t *testing.T) {
	inOrder(t, "question.js", readFile(t, "extra/question.js"), "group,", "el('i', { 'data-end': true }),")
	for _, rule := range sheetRules(t, q7Sheet) {
		if rule.selector == ".fr .an-opts + i" {
			for _, decl := range rule.decls {
				if decl[0] == "height" && decl[1] != "0" {
					return
				}
			}
		}
	}
	t.Error("question.css gives the end mark no height")
}

// A name that holds false where its thing is left out is not read with "?.",
// which stops for null and undefined only.
func TestNoOptionalReadOfFalse(t *testing.T) {
	made := regexp.MustCompile(`(?m)^\s*(?:const|let) (\w+) = [^;{\n]*\) && (?:el|note)\(|^\s*(?:const|let) (\w+) = !?\w+ && (?:el|note)\(`)
	for _, name := range files(t, "phone", "shared", "extra", "setup") {
		if !strings.HasSuffix(name, ".js") {
			continue
		}
		src := readFile(t, name)
		for _, m := range made.FindAllStringSubmatch(src, -1) {
			held := m[1] + m[2]
			if found := regexp.MustCompile(`(^|[^\w.])` + held + `\?\.`).FindString(src); found != "" {
				t.Errorf("%s reads %s with ?., and it can be false", name, held)
			}
		}
	}
}

// "What to check" is for a computer that can't be reached, so it is had before.
func TestCheckIsLoadedAhead(t *testing.T) {
	inOrder(t, "warm", readFile(t, "phone/app.js"), "function warm() {", "'check'", "function arrived() {")
}

// Only what must be there when the connection is gone or slow is fetched ahead: the frame, "Not sure", a request with
// its parts and "What to check". The Makefile counts those, and what runs by itself.
func TestOnlyTheNeededIsAhead(t *testing.T) {
	warm := part(t, "warm", readFile(t, "phone/app.js"), "\n  function warm() {\n", "\n  }\n")
	var fetched []string
	for _, list := range regexp.MustCompile(`\[('[a-z]+'(?:, '[a-z]+')*)\]\.forEach\(ahead\)|ahead\(('[a-z]+')\)`).
		FindAllStringSubmatch(warm, -1) {
		for _, name := range regexp.MustCompile(`[a-z]+`).FindAllString(list[1]+list[2], -1) {
			fetched = append(fetched, name)
		}
	}
	slices.Sort(fetched)
	if want := []string{"check", "frame", "request", "why"}; !slices.Equal(fetched, want) {
		t.Errorf("warm fetches %q, want %q", fetched, want)
	}
	src, err := os.ReadFile("../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(src), "\nAHEAD     :=")
	list, _, closed := strings.Cut(strings.ReplaceAll(rest, "\\\n", " "), "\n")
	if !found || !closed {
		t.Fatal("AHEAD not found in the Makefile")
	}
	counted := strings.Fields(list)
	slices.Sort(counted)
	want := strings.Fields("after.js alerts.js answer.css check.js frame.css frame.js link.css more.js question.css " +
		"question.js request.css request.js rest.css rest.js tiles.css tiles.js why.js")
	if !slices.Equal(counted, want) {
		t.Errorf("AHEAD has %q, want %q", counted, want)
	}
}
