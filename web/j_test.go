package web

import (
	"regexp"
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
