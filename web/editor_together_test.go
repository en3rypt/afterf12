package web

import (
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// mustHave fails for each of wants that the file does not hold.
func mustHave(t *testing.T, name string, wants ...string) {
	t.Helper()
	src := readFile(t, name)
	for _, want := range wants {
		if !strings.Contains(src, want) {
			t.Errorf("%s does not have %q", name, want)
		}
	}
}

// What the help guide quotes is what the phone shows, word for word. The words
// come from the program and from the phone's page, so they are read there.
func TestHelpQuotesThePhone(t *testing.T) {
	help := readFile(t, "admin/help.js")
	_, rest, found := strings.Cut(help, "const ANSWERS = [")
	block, _, closed := strings.Cut(rest, "\n];")
	if !found || !closed {
		t.Fatal("ANSWERS not found")
	}
	var shown string
	for _, name := range []string{
		"../internal/actions/actions.go", "../internal/platform/input.go",
		"../internal/claudecli/cli.go", "../internal/httpd/repos_test.go",
	} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		shown += string(data)
	}
	answers := regexp.MustCompile(`(?m)^\s*\['([^']+)',`).FindAllStringSubmatch(block, -1)
	if len(answers) == 0 {
		t.Fatal("no answer is quoted")
	}
	for _, m := range answers {
		// App not found is also what a key of another system says.
		if !strings.Contains(shown, `"`+m[1]+`"`) {
			t.Errorf("no key answers %q", m[1])
		}
	}
	// There is no short code: what is typed is longer than the picture is.
	if strings.Contains(help, "short code") {
		t.Error("help.js calls the typed code short")
	}
	// The picture of a key after a press says what the phone's key says.
	deck := readFile(t, "phone/deck.js")
	cure := regexp.MustCompile(`(?m)^const CURE = (.*);$`).FindStringSubmatch(deck)
	if cure == nil || !strings.Contains(help, "const CURE = "+cure[1]+";") {
		t.Error("help.js does not tell At the computer from Failed as the phone does")
	}
	picture := jsBody(t, help, "function pressedKey({ result, message }, name) {")
	for _, word := range []string{"'Let go too early'", "'At the computer'", "'Failed'"} {
		if !strings.Contains(picture, word) || !strings.Contains(deck, word) {
			t.Errorf("the picture of a key does not say %s as the phone does", word)
		}
	}
	if strings.Contains(help, "Hold to run") || strings.Contains(help, "in place of its name") {
		t.Error("help.js pictures a key that the phone no longer shows")
	}
	for _, quoted := range []string{"Let go too early", "Notify when locked", "Follow the app in front", "Needs the new page"} {
		var held bool
		for _, name := range files(t, "phone", "extra") {
			if path.Ext(name) == ".js" && strings.Contains(readFile(t, name), "'"+quoted+"'") {
				held = true
			}
		}
		if !held || !strings.Contains(help, "“"+quoted+"”") {
			t.Errorf("%q is not quoted as the phone shows it", quoted)
		}
	}
}

// A view that asks Phones for a code gets one: the help guide's "Show a new
// code" and "Type a code instead", and the first start's "No camera?".
func TestPhonesShowsAnAskedCode(t *testing.T) {
	mustHave(t, "admin/phones.js",
		"const wish = takeAsked('phones') ?? {};",
		"let wanted = wish.code ? { typed: Boolean(wish.typed) } : null;",
		// While a certificate is set up only the picture works.
		"showWanted(typed && !state.setup)",
		"await codes.show(typed);",
		"codes.focus();",
	)
	mustHave(t, "admin/first.js", "openAt('phones', { code: true, typed: true })")
}

// Each way into the help guide leads to a question that it has.
func TestWaysIntoHelp(t *testing.T) {
	mustHave(t, "admin/first.js", "'More help'", "href: '#help/connect'")
	mustHave(t, "admin/phones.js", "'How'", "location.hash = 'help/notify';")
	mustHave(t, "admin/overview.js",
		"'If something does not work'", "'Start from what you see.'", "QUESTIONS.slice(0, 3)", "location.hash = `help/${id}`;")
	questions := []string{"connect", "key", "request", "notify", "old"}
	link := regexp.MustCompile(`[#'` + "`" + `]help/([a-z]+)`)
	for _, name := range files(t, "admin") {
		if path.Ext(name) != ".js" {
			continue
		}
		for _, m := range link.FindAllStringSubmatch(readFile(t, name), -1) {
			if !slices.Contains(questions, m[1]) {
				t.Errorf("%s leads to help/%s, which is no question", name, m[1])
			}
		}
	}
}

// With one paired phone Overview speaks of that phone, not of one of one.
func TestOverviewOnePhone(t *testing.T) {
	mustHave(t, "admin/overview.js", "'Your phone is online.'", `'Your phone isn\'t connected.'`, "else if (all === 1)")
}

// The first start speaks of the same Wi-Fi only where a phone has to be on it,
// and says nothing of a way that isn't settled.
func TestFirstStartWay(t *testing.T) {
	first := readFile(t, "admin/first.js")
	mustHave(t, "admin/first.js",
		"with Tailscale on the phone.",
		"kind === 'tailscale'",
		"'It takes about three minutes. The phone needs only its browser.'",
	)
	if n := strings.Count(first, "same Wi-Fi"); n != 2 {
		t.Errorf("first.js has \"same Wi-Fi\" %d times, want 2: the words for Wi-Fi alone", n)
	}
	if strings.Contains(first, "el('p', {}, 'It takes about three minutes. The phone needs only its browser, on the same Wi-Fi.')") {
		t.Error("first.js says the same Wi-Fi before it knows the way")
	}
}

// Each of the four changes of the card Backup says that it was made.
func TestBackupSaysWhatWasDone(t *testing.T) {
	mustHave(t, "admin/settings.js",
		"const done = said();",
		"done.say(words)",
		"'Restored from the file.'",
		"'Went back one change.'",
		"'The history is deleted.'",
		"'Started again.'",
	)
	if strings.Count(readFile(t, "admin/settings.js"), "onGo: () => anew(") < 3 {
		t.Error("settings.js does not make its changes through anew")
	}
}

// A line that is only read out is placed without room. Its card holds it: else
// it lengthens the document, and a scroll can push the whole editor up.
func TestPhonesCardsHoldTheirReadOutLines(t *testing.T) {
	held := slices.ContainsFunc(cssFile(t, "admin/phones.css"), func(rule cssRule) bool {
		return rule.at == "" && rule.selector == ".phones .card" &&
			slices.Contains(rule.decls, [2]string{"position", "relative"})
	})
	if !held {
		t.Error("phones.css: .phones .card does not have position: relative")
	}
}

// The line of status of the Deck view has the computer's name from the start:
// where no page has asked the program about itself yet, the view asks.
func TestDeckNamesTheComputer(t *testing.T) {
	mustHave(t, "admin/stage.js",
		"if (!nameIn(ed.facts.now.system)) {",
		"ed.api.get('/admin/system').then(",
		"ed.renderGrid();",
	)
}

// A look is never told by its dots alone: every button that chooses a look or a
// style holds the name beside the two dots.
func TestLooksAreNamed(t *testing.T) {
	look := readFile(t, "admin/look.js")
	if !strings.Contains(jsBody(t, look, "  function refill(box, kept, items) {"), "[swatch(colours), el('bdi', {}, name), ") {
		t.Error("look.js does not put a name beside the dots")
	}
	if strings.Contains(look, "bare") || strings.Contains(readFile(t, "admin/look.css"), "sy-only") {
		t.Error("the Style page can still show dots alone")
	}
}

// A command in a search result is never cut with dots: it wraps, and past three
// lines the words "and more" follow it.
func TestSearchCommandNeverCut(t *testing.T) {
	mustHave(t, "admin/library.js",
		"el('small', { class: 'l-cmd' }, 'runs ', ",
		"el('small', { class: 'l-more', hidden: true }, 'and more')",
		"target.scrollHeight <= target.clientHeight + 1",
		"long.observe(command)",
	)
	var decls [][2]string
	for _, rule := range cssFile(t, "admin/library.css") {
		if rule.selector == ".l-key .l-two > .l-cmd" {
			decls = rule.decls
		}
	}
	for _, want := range [][2]string{{"max-height", "3lh"}, {"text-overflow", "clip"}, {"-webkit-line-clamp", "none"}} {
		if !slices.Contains(decls, want) {
			t.Errorf("library.css: a command does not have %s: %s", want[0], want[1])
		}
	}
}
