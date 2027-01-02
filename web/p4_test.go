package web

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const restSheet = "extra/rest.css"

// Rule 177: nothing but rest.js closes a page that the person did not close, and
// never one that keeps. It does so after two minutes without a touch.
func TestRule177(t *testing.T) {
	for _, name := range files(t, "phone", "shared", "extra") {
		if !strings.HasSuffix(name, ".js") || name == "phone/app.js" || name == "extra/rest.js" {
			continue
		}
		// Elsewhere it is what a person's tap does, as "Back to the deck".
		for _, line := range strings.Split(readFile(t, name), "\n") {
			if strings.Contains(line, "closePages") && !strings.Contains(line, "onTap: () => tools.closePages()") {
				t.Errorf("%s closes pages without a touch: %s", name, strings.TrimSpace(line))
			}
		}
	}
	inOrder(t, "closePages", readFile(t, "phone/app.js"), "function closePages() {",
		"layers.findLastIndex(({ handle }) => handle?.keep?.()) + 1", "if (first) closeLayer(first);")
	rest := readFile(t, "extra/rest.js")
	if n := strings.Count(rest, "tools.closePages()"); n != 1 {
		t.Errorf("rest.js closes the pages in %d places, want one", n)
	}
	inOrder(t, "the two minutes", rest, "const QUIET = 2 * 60000;", "const idle = performance.now() - touched;",
		"if (idle >= QUIET && (!left || (next && !stage))) {", "tools.closePages();")
	// The one clock begins anew with a touch, the wheel, a key and coming back.
	inOrder(t, "a touch", rest, "function touch() {", "touched = performance.now();", "left = false;", "settle();")
	inOrder(t, "what is a touch", rest, "addEventListener('pointerdown',", "else touch();",
		"addEventListener('wheel', touch,", "addEventListener('keydown',", "touch();",
		"addEventListener('visibilitychange',", "else touch();")
}

// Rule 178: rest is off until it is switched on, shows nothing that anybody is
// called, and its first touch reaches no key.
func TestRule178(t *testing.T) {
	if !strings.Contains(readFile(t, "phone/feel.js"), "rest: choice('deck.rest', false)") {
		t.Error("rest is not off at first")
	}
	rest := readFile(t, "extra/rest.js")
	if found := regexp.MustCompile(`\.(name|project|session|repo)\b`).FindString(rest); found != "" {
		t.Errorf("the rest view reads %q", found)
	}
	// One way into rest, and the switch is part of it, as is a screen that is
	// kept on.
	inOrder(t, "what rests", rest, "const switched = tools.choices.rest.on();",
		"const rests = idle >= REST && switched && !!data.hello?.keepAwake && tools.awake.ok",
		"if (!rests) next = 'quiet';", "else next = gone ? 'away' : 'rest';")
	// The view takes a touch whole, a key does nothing else, and the keys that
	// come back are deaf for a moment.
	inOrder(t, "a finger", rest, "if (resting()) down = true;", "else touch();", "down && touch()")
	inOrder(t, "a key", rest, "if (resting()) {", "e.preventDefault();", "e.stopImmediatePropagation();")
	inOrder(t, "waking", rest, "view.hidden = true;", "tools.hushDeck();")
	for _, never := range []string{"tools.press", "tools.act", "tools.open", ".click()", "openApproval"} {
		if strings.Contains(rest, never) {
			t.Errorf("rest.js has %q: rest presses nothing", never)
		}
	}
	// It lies over the deck and over a page, and the deck under it is not there
	// for a finger, the keyboard or a screen reader.
	want := map[string][2]string{
		`.dk.restview`: {"z-index", "3"},
		`.dk.dk[data-rest="rest"] .deck, .dk.dk[data-rest="away"] .deck`: {"visibility", "hidden"},
	}
	for _, rule := range sheetRules(t, restSheet) {
		if decl, ok := want[rule.selector]; ok && slices.Contains(rule.decls, decl) {
			delete(want, rule.selector)
		}
	}
	for selector, decl := range want {
		t.Errorf("rest.css: %s does not set %s: %s", selector, decl[0], decl[1])
	}
}

// Quiet changes how the deck looks and nothing of what it does: every key stays
// where it is and takes its first touch. A request that waits ends it, and on a
// light look the ground stays light.
func TestRestQuiet(t *testing.T) {
	rest := readFile(t, "extra/rest.js")
	inOrder(t, "what waits", rest, "return state === 'on' && approvals.items.length > 0 && tools.can('approve');",
		"if (styled && idle >= QUIET && !asked()) {")
	inOrder(t, "a finger", rest, "addEventListener('pointerdown',", "else touch();", "}, heard);")
	moves := regexp.MustCompile(`^(display|visibility|pointer-events|position|width|height|margin|padding|transform)`)
	walls := map[string]string{}
	for _, rule := range sheetRules(t, restSheet) {
		if !strings.Contains(rule.selector, `[data-rest="quiet"]`) {
			continue
		}
		for _, decl := range rule.decls {
			if moves.MatchString(decl[0]) {
				t.Errorf("rest.css: %s sets %s", rule.selector, decl[0])
			}
			if decl[0] == "--wall" {
				walls[rule.selector] = decl[1]
			}
		}
	}
	want := map[string]string{
		`.dk.dk[data-rest="quiet"]`:             "rgb(0 0 0)",
		`.dk.dk[data-light][data-rest="quiet"]`: "var(--ground)",
	}
	if !maps.Equal(walls, want) {
		t.Errorf("the ground of a quiet deck is %v, want %v", walls, want)
	}
}

// rest.css is no sheet of a page: it starts at the deck or the rest view, and
// writes colours only in its token blocks, so that rest is the same in every
// look.
func TestRestSheet(t *testing.T) {
	own := regexp.MustCompile(`^\.(dk|restview)([^\w-]|$)`)
	tokens := regexp.MustCompile(`^(\.dk\.dk(\[data-light\])?\[data-rest="quiet"\]|\.restview)$`)
	for _, rule := range sheetRules(t, restSheet) {
		for _, selector := range selectors(rule.selector) {
			if !own.MatchString(selector) {
				t.Errorf("rest.css: %q starts at neither .dk nor .restview", selector)
			}
		}
		if tokens.MatchString(rule.selector) && onlyTokens(rule) {
			continue
		}
		for _, decl := range rule.decls {
			if found := writtenColour.FindString(decl[1]); found != "" || strings.Contains(decl[0], "shadow") {
				t.Errorf("rest.css: %s writes %s: %s", rule.selector, decl[0], decl[1])
			}
		}
	}
	deadClasses(t, restSheet)
	// The view is given no look: app.js dresses the layers and the body only.
	inOrder(t, "the view", readFile(t, "extra/rest.js"), "class: 'restview dk',", "body.append(view);")
}

// The words of both stages keep 4.5:1.
func TestRestContrast(t *testing.T) {
	need := func(what string, text, back colour) {
		t.Helper()
		if ratio := contrast(text.over(back), back); ratio < 4.5 {
			t.Errorf("%s is %.2f, under 4.5", what, ratio)
		}
	}
	greys := map[string]string{}
	for _, rule := range sheetRules(t, restSheet) {
		if rule.selector == ".restview" && rule.at == "" {
			for _, decl := range rule.decls {
				greys[decl[0]] = decl[1]
			}
		}
	}
	black := cssColour(t, greys["--r-bg"])
	need("the first grey of rest", cssColour(t, greys["--r-1"]), black)
	need("the second grey of rest", cssColour(t, greys["--r-2"]), black)

	// A token may stand for another one of its block.
	token := func(vars map[string]string, name string) colour {
		t.Helper()
		value := vars[name]
		for range 3 {
			if other, found := strings.CutPrefix(value, "var("); found {
				value = vars[strings.TrimSuffix(other, ")")]
			}
		}
		return cssColour(t, value)
	}
	light := deckTokens(t, ".dk")
	maps.Copy(light, lightTokens(t))
	for look, vars := range map[string]map[string]string{
		"tide": deckTokens(t, ".dk"), "graphite": deckTokens(t, ".dk", `.dk[data-look="graphite"]`),
	} {
		// The faint fill of a quiet key over black.
		fill := colour{255, 255, 255, .03}.over(black)
		for _, name := range []string{"--ink-2", "--ink-3", "--bad-ink", "--need-ink", "--lit"} {
			need(look+": "+name+" on a quiet key", token(vars, name), fill)
		}
	}
	ground := token(light, "--ground")
	for _, name := range []string{"--ink-2", "--ink-3", "--bad-ink", "--need-ink", "--lit"} {
		need("light: "+name+" on the quiet ground", token(light, name), ground)
	}

	// A dot is a mark: it keeps 3:1 as far as it steps back, dark and light.
	dim := map[string]float64{}
	for _, rule := range sheetRules(t, restSheet) {
		selector, found := strings.CutSuffix(rule.selector, ` .deck :is(.state, .sub, .rows .r, .se-word) i`)
		for _, decl := range rule.decls {
			if found && decl[0] == "opacity" {
				n, err := strconv.ParseFloat(decl[1], 64)
				if err != nil {
					t.Fatalf("rest.css: opacity %q", decl[1])
				}
				dim[selector] = n
			}
		}
	}
	dark, onLight := dim[`.dk.dk[data-rest="quiet"]`], dim[`.dk.dk[data-light][data-rest="quiet"]`]
	if dark == 0 || onLight == 0 {
		t.Fatalf("rest.css dims the dots of a quiet deck by %v, want a dark and a light value", dim)
	}
	marks := func(what string, vars map[string]string, opacity float64, back colour) {
		t.Helper()
		for _, name := range []string{"--ok", "--bad", "--busy", "--need"} {
			c := token(vars, name)
			c.a *= opacity
			if ratio := contrast(c.over(back), back); ratio < 3 {
				t.Errorf("%s: a dot in %s has %.2f, under 3", what, name, ratio)
			}
		}
	}
	marks("quiet", deckTokens(t, ".dk"), dark, colour{255, 255, 255, .03}.over(black))
	marks("quiet on a light ground", light, onLight, ground)
}

// "Alerts and rest screen": the words of the design, and switches that show what
// is so now.
func TestPhoneAlerts(t *testing.T) {
	src := readFile(t, "extra/phone.js")
	for _, words := range []string{
		"'Alerts and rest screen'", "'on this phone only'", "'Alerts'", "'Vibration'", "'Sound'",
		`"An iPhone's browser can't vibrate"`, "'Alert when done'", "'Alerts work while the deck is open.'",
		"'When nobody touches the deck'", "'Goes quiet after 2 minutes'",
		"'The keys dim and stay where they are. They work at the first touch.'", "'Always'",
		"'Rest screen after 20 minutes'",
		"'The keys give way to a large clock and the counts of your sessions. A touch brings the keys back and presses nothing.'",
		"'Rest needs the screen kept on.'", "' This phone allows it.'", "' This phone does not allow it.'",
	} {
		if !strings.Contains(src, words) {
			t.Errorf("phone.js does not say %s", words)
		}
	}
	inOrder(t, "what is shown", src, "function paint() {",
		"node.setAttribute('aria-checked', String(chosen.on()));",
		"const allowed = tools.awake.ok;",
		"rest.disabled = !(asked && allowed);",
		"rest.setAttribute('aria-checked', String(!rest.disabled && choices.rest.on()));")
	inOrder(t, "being told", src, "update() {", "frame.update();", "paint();")
	for _, want := range []string{
		"canBuzz() && choice(choices.buzz, 'Vibration'),",
		"on && tools.play('call')",
		"push.agree({ hello: tools.data().hello, act: tools.act, done: choices.done.on() })",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("phone.js does not have %q", want)
		}
	}
	if strings.Contains(src, "requestPermission") {
		t.Error("the switches ask the browser for a permission")
	}
}
