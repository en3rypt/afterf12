package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// helpParts are the two halves of help.js: the rules, and the page.
func helpParts(t *testing.T) (rules, page string) {
	t.Helper()
	src := readFile(t, "admin/help.js")
	_, rest, found := strings.Cut(src, "// --- Words ---")
	rules, page, both := strings.Cut(rest, "// --- The page ---")
	if !found || !both {
		t.Fatal("help.js has not its two halves")
	}
	return rules, page
}

// The help guide calls something "The cause" only if the program knows it: one
// place words it, by what the rule says of itself, and what is guessed from
// nothing having happened says that it is a guess.
func TestRule148(t *testing.T) {
	rules, page := helpParts(t)
	src := readFile(t, "admin/help.js")
	if n := strings.Count(src, "'The cause'"); n != 1 || !strings.Contains(page, "c.sure ? 'The cause' : 'Most likely'") {
		t.Errorf("help.js has \"The cause\" %d times, want once, chosen by sure", n)
	}
	// Every cause says which it is, in words that are not computed.
	unsaid := regexp.MustCompile(`\bcause\(\s*(\w+)`)
	for _, m := range unsaid.FindAllStringSubmatch(rules, -1) {
		if m[1] != "true" && m[1] != "false" && m[1] != "sure" {
			t.Errorf("help.js has cause(%s…): say true or false", m[1])
		}
	}
	for _, guess := range []string{
		"'The phone is on another network'",
		"'Tailscale is off on the phone'",
		"'The deck isn\\'t open on the phone'",
		"'The phone\\'s page is old'",
		"'It follows the front app'",
	} {
		if !regexp.MustCompile(`cause\(false,\s*` + regexp.QuoteMeta(guess)).MatchString(rules) {
			t.Errorf("help.js does not call %s a guess", guess)
		}
		if regexp.MustCompile(`cause\(true,\s*` + regexp.QuoteMeta(guess)).MatchString(rules) {
			t.Errorf("help.js calls %s the cause", guess)
		}
	}
}

// The rules touch no page and ask nothing, so that a scene can give them any
// state. The page reads, and the one thing it sends opens the folder of the log.
func TestHelpRules(t *testing.T) {
	rules, page := helpParts(t)
	if found := regexp.MustCompile(`\b(document|window|location|localStorage|api|fetch|el|icon)\b\s*[.(]`).FindString(rules); found != "" {
		t.Errorf("the rules of help.js have %q", found)
	}
	writes := regexp.MustCompile(`\bapi\.(put|post|patch|del)\(([^)]*)\)|\bsave\(`).FindAllString(page, -1)
	if want := []string{"api.post('/admin/log/open')"}; !slices.Equal(writes, want) {
		t.Errorf("help.js writes %v, want %v", writes, want)
	}
}

// The five questions have the words of the design, and every one has its rules.
// The list, the address and the rules go by the same names.
func TestHelpQuestions(t *testing.T) {
	src := readFile(t, "admin/help.js")
	_, rest, found := strings.Cut(src, "export const QUESTIONS = [")
	block, _, closed := strings.Cut(rest, "\n];")
	if !found || !closed {
		t.Fatal("QUESTIONS not found")
	}
	var ids []string
	for _, m := range regexp.MustCompile(`(?m)^\s*\['([a-z]+)',`).FindAllStringSubmatch(block, -1) {
		ids = append(ids, m[1])
	}
	if want := []string{"connect", "key", "request", "notify", "old"}; !slices.Equal(ids, want) {
		t.Errorf("QUESTIONS holds %v, want %v", ids, want)
	}
	if !strings.Contains(src, "const CHECKS = {\n  connect, key, request, notify, old,\n};") {
		t.Error("CHECKS does not have a rule for each question")
	}
	for _, want := range []string{
		`'The phone can\'t connect', 'It shows nothing, or “Can\'t reach”'`,
		`'A key does nothing', 'It is pressed and nothing happens'`,
		`'A request doesn\'t arrive', 'The agent asks only at the computer'`,
		`'No notification arrives', 'While the phone is locked'`,
		`'The phone shows an old deck', 'Changes here don\'t appear there'`,
		"'The checks run on this computer. Nothing is sent anywhere.'",
		"'A key that needs a hold says “Let go too early” when it is tapped. That press isn\\'t in this list.'",
		"'Open the log. It holds what the program noted, without any of your data.'",
		"'A key that is no longer there'",
		"'It works again'",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("help.js does not have %s", want)
		}
	}
	if !strings.Contains(readFile(t, "admin/overview.js"), "iconButton('help', 'Help', ") {
		t.Error("overview.js has no link to Help")
	}
}
