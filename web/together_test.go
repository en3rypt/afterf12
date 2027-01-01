package web

import (
	"path"
	"regexp"
	"strings"
	"testing"
)

// part is what stands in src from the first start to the next end after it.
func part(t *testing.T, what, src, start, end string) string {
	t.Helper()
	_, rest, found := strings.Cut(src, start)
	out, _, closed := strings.Cut(rest, end)
	if !found || !closed {
		t.Fatalf("%s not found", what)
	}
	return out
}

// While a key carries the arrow after "Failed", "Not sure" or "At the computer",
// no gesture presses it: a tap, a hold and an early end all open the reason.
func TestArrowNoPress(t *testing.T) {
	deck := readFile(t, "phone/deck.js")
	handlers := part(t, "handlers", deck, "\n  function handlers(key, node) {\n", "\n  }\n")
	inOrder(t, "the guard", part(t, "guard", deck, "\n  function guard(key, node) {\n", "\n  }\n"),
		"shut = !!reason(key);", "return (act) => () => {", "const open = reason(key);", "if (open) open();", "else if (!shut) act();")
	// After the kinds that send no press, every handler of a key goes through the guard.
	_, presses, found := strings.Cut(handlers, "const unless = guard(key, node);")
	if !found {
		t.Fatal("no guard")
	}
	found2 := regexp.MustCompile(`\bon(Tap|Hold|Early): (\w*)`).FindAllStringSubmatch(presses, -1)
	if len(found2) != 5 {
		t.Errorf("%d handlers of a press, want 5", len(found2))
	}
	for _, m := range found2 {
		if m[2] != "unless" {
			t.Errorf("on%s presses past the arrow", m[1])
		}
	}
	// A hold that the connection cuts short must not take the outcome away.
	if !strings.Contains(handlers, "if (data.link !== 'on' && !reason(key)) note(") {
		t.Error("a cut hold overwrites the outcome of the press before")
	}
	// With the arrow there is nothing to hold: no ring and no strip.
	face := part(t, "face", deck, "\n  function face(key, node) {\n", "\n  }\n")
	inOrder(t, "face", face, "if (outcome?.sent) {", "hold: false,",
		"return reason(key) ? { ...shown, hold: false } : shown;")
}

// A script tile whose press got no answer is a key in that: it says "Not sure"
// with the arrow until it is known, and no gesture runs it.
func TestScriptNotSure(t *testing.T) {
	tiles := readFile(t, "extra/tiles.js")
	inOrder(t, "the script tile", part(t, "the script tile", tiles, "\nfunction script(", "\n}\n"),
		"return [warn, 'Not sure', mark('opens')];", "if (doubt) {", "...unsure()", "if (view.error || doubt) room = 1;",
		"if (doubt) last = ")
	inOrder(t, "a tile", part(t, "a tile", tiles, "\nfunction mountTile(", "\n}\n"),
		"const doubt = runs && !!tools.reason(key);",
		// The word stays: it is not one of the notes that go after 3 s.
		"if (error.code === 'unsure') tools.doubt(", "else say(error.message, 3000);",
		"!!tools.reason(key) || (!!tap && data?.link === 'on')",
		"const unless = tools.guard(key, node);",
		"for (const kind of ['onTap', 'onHold', 'onEarly']) if (press[kind]) press[kind] = unless(press[kind]);",
		"attachPress(node, { ...press, enabled });")
}

// What can never be learned has a way out: the page says to look, and "Got it"
// sends nothing and puts the key back at rest.
func TestNotSureForGood(t *testing.T) {
	net := readFile(t, "phone/net.js")
	inOrder(t, "settle", part(t, "settle", net, "\n  async function settle({ rid, at }) {\n", "\n  }\n"),
		"if (started > at || now() - at > ASKABLE) return 'never';", "return lost ? 'never' : 'unsent';", "return 'unknown';")
	why := readFile(t, whyFile)
	inOrder(t, "settled", why, "function settled(end) {", "if (end === 'never') {",
		"head('Not sure', el('bdi', {}, name), ' may or may not have run. Look at ', there(), ' to see.')",
		"offer(button('fr-b fr-prime', 'Got it', { onTap: () => { close(); forget(); } }));",
		"} else if (end === 'unsent') {")
	deck := readFile(t, "phone/deck.js")
	if !strings.Contains(deck, "forget: () => { if (overrides.get(key.id) === doubt) setOver(key.id); },") {
		t.Error("\"Got it\" does not put the key back at rest")
	}
	// A page that is open when the time to ask runs out is told.
	inOrder(t, "follow", part(t, "follow", deck, "\n  function follow(doubt, tell) {\n", "\n  }\n"),
		"late = setTimeout(() => ask(doubt), ", "clearTimeout(late);")
}

// A "Not sure" page that is open follows the outcome. Only when nothing arrived
// does it offer to press again.
func TestNotSureFollows(t *testing.T) {
	why := readFile(t, whyFile)
	// What the page starts with: no control for an outcome that isn't known.
	if !strings.Contains(why, "if (kind !== 'unsure') offer(control(") {
		t.Error("why.js offers a press before it knows what became of the last one")
	}
	if n := strings.Count(why, "'Press again'"); n != 1 {
		t.Errorf("why.js offers to press again in %d places, want once", n)
	}
	inOrder(t, "settled", why, "function settled(end) {", "if (end === 'unsent') {", "offer(control('Press again'));",
		"} else if (end.ok) {", "} else {")
	settled := part(t, "settled", why, "} else if (end.ok) {", "\n  }\n")
	if strings.Contains(settled, "control(") || strings.Contains(settled, "offer(") {
		t.Error("an answer leaves a control that presses")
	}

	deck := readFile(t, "phone/deck.js")
	ask := part(t, "ask", deck, "\n  async function ask(doubt) {\n", "\n  }\n")
	// The page is told before the key is looked at, and never of "unknown".
	inOrder(t, "ask", ask, "if (end === 'unknown') return;", "doubt.end = end;", "doubt.told?.(end);",
		"if (end === 'never' || overrides.get(key.id) !== doubt) return;")
}

// A script that says it is bad shows it with a mark, not by its colour alone.
func TestScriptCross(t *testing.T) {
	tiles := readFile(t, "extra/tiles.js")
	script := part(t, "the script tile", tiles, "\nfunction script(", "\n}\n")
	inOrder(t, "the script tile", script, "const bad = view.state === 'bad' && !old;", "const cross = bad && mark('cross');",
		"'ti-high'")
}

// Without the computer a wide sessions tile has its age in the caption, in the
// place of what waits. Under the caption it lay over the counts of a low key.
func TestLostSessionsTile(t *testing.T) {
	tiles := readFile(t, "extra/tiles.js")
	sessions := part(t, "the sessions tile", tiles, "\nfunction sessions(", "\n}\n")
	inOrder(t, "the sessions tile", sessions, "wide && (lost ? span('cn-age', since) : waitsLine)",
		"const old = lost && !wide && div('sub ti-age', since);")
}

// A name too long for one line takes two. It can be measured only once it is on
// its key, so after the keys of a page drawn anew have been painted.
func TestNamesFitted(t *testing.T) {
	deck := readFile(t, "phone/deck.js")
	update := part(t, "update", deck, "\n  function update(next) {\n", "\n  }\n")
	inOrder(t, "update", update, "const drawn = rebuild();", "keys.forEach(patch);", "if (drawn) fitNames();")
	if strings.Contains(part(t, "rebuild", deck, "\n  function rebuild() {\n", "\n  }\n"), "fitNames()") {
		t.Error("rebuild measures the names of keys that are not painted yet")
	}
	// On a key too low for the mark and two lines, as with text at 200%, it keeps to one.
	if !strings.Contains(readFile(t, appSheet), ".dk:where([data-tiny]) .key.long .name { -webkit-line-clamp: 1; }") {
		t.Error("a long name of a tiny key reaches its mark")
	}
}

// A look draws the filled part of a symbol as a line too: its corners stay round.
func TestFilledJoin(t *testing.T) {
	if !strings.Contains(readFile(t, "shared/symbols.js"),
		"path(filled, { fill: 'currentColor', stroke: 'none', 'stroke-linejoin': 'round' })") {
		t.Error("a filled symbol gets sharp corners when it is drawn as a line")
	}
}

// A stale tile and a pane of the board wear the class "old" too. The sheets of
// before start at their layer, so that none of their rules reaches a tile.
func TestOldSheetsStayInTheirLayer(t *testing.T) {
	rules := sheetRules(t, oldSheet)
	if len(rules) == 0 {
		t.Fatal("sheets.css has no rules")
	}
	for _, rule := range rules {
		for _, selector := range selectors(rule.selector) {
			if !strings.HasPrefix(selector, ":where(.layer) > .old") {
				t.Errorf("sheets.css: %q also reaches a stale tile of the deck", selector)
			}
		}
	}
}

// Every class that a stylesheet of the deck names is one that a script or a page
// gives: a rule for none of them is loaded for nothing.
func TestNoDeadClasses(t *testing.T) {
	var source strings.Builder
	for _, name := range files(t, "phone", "shared", "extra") {
		if ext := path.Ext(name); ext == ".js" || ext == ".html" {
			source.WriteString(readFile(t, name))
		}
	}
	class := regexp.MustCompile(`\.([A-Za-z][\w-]*)`)
	for _, sheet := range []string{deckSheet, appSheet, "extra/tiles.css", oldSheet} {
		for _, rule := range sheetRules(t, sheet) {
			for _, m := range class.FindAllStringSubmatch(rule.selector, -1) {
				if !regexp.MustCompile(`(^|[^\w-])` + regexp.QuoteMeta(m[1]) + `($|[^\w-])`).MatchString(source.String()) {
					t.Errorf("%s: %s: nothing gives the class %s", sheet, rule.selector, m[1])
				}
			}
		}
	}
}
