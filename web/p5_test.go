package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A phone is not given the command of a macro's step, and the page of a macro
// reads nothing of a step but what the program tells a phone.
func TestMacroStepsNoCommand(t *testing.T) {
	why := readFile(t, whyFile)
	reads := regexp.MustCompile(`\bstep\.(\w+)`).FindAllStringSubmatch(why, -1)
	if len(reads) == 0 {
		t.Fatal("why.js reads nothing of a step")
	}
	for _, m := range reads {
		if !slices.Contains([]string{"label", "status", "ms", "error"}, m[1]) {
			t.Errorf("why.js reads step.%s", m[1])
		}
	}
	if found := regexp.MustCompile(`\.(command|cmd|shell|url|path)\b`).FindString(why); found != "" {
		t.Errorf("why.js names %q", found)
	}
}

// Nothing lies over a name on a key. A key that is off says why on two lines,
// so its mark takes what those leave and a long name keeps to one line; with
// larger text the marks go down to what a low or a tall phone has room for, and
// the number of a limit of one place stays under its caption.
func TestKeyTextClear(t *testing.T) {
	limit := `.key:not(.w2, .h2, .script):has(> .strip) > .foot > `
	for sheet, rules := range map[string][][3]string{
		deckSheet: {
			{`.key.off`, "--off-chip", "clamp(12px, calc(100% - 2 * var(--pad) - 50px), 28px)"},
			{`.dk:where([data-form="wide"], [data-form="tall"]) .key.off`, "--off-chip", "clamp(12px, calc(100% - 2 * var(--pad) - 60px), 28px)"},
			{`.dk:where([data-far][data-form="wide"], [data-far][data-form="tall"]) .key.off`, "--off-chip", "clamp(12px, calc(100% - 2 * var(--pad) - 72px), 28px)"},
			{`.key.off .chip`, "height", "var(--off-chip)"},
			{`.key.off.long:not(.h2) .name`, "-webkit-line-clamp", "1"},
			{`.dk:where([data-low], [data-far][data-form="side"], [data-far][data-form="up"]) .key.long .chip.letters`, "box-shadow", "none"},
			{`.dk:where([data-low], [data-far][data-form="side"], [data-far][data-form="up"]) .key.off:not(.w2, .h2) .state`, "line-height", "14px"},
		},
		appSheet: {
			{`.dk:where([data-far][data-form="side"], [data-far][data-form="up"]) .key.long .chip`, "--chip", "clamp(16px, calc(var(--u) - 2 * var(--pad) - 52px), 32px)"},
			{`.dk:where([data-far][data-form="side"], [data-far][data-form="up"]) .key.long .chip.letters`, "line-height", "16px"},
			{`.dk:where([data-far][data-form="wide"], [data-far][data-form="tall"]) :is(.deck, .page)`, "--chip", "min(46px, calc(var(--u) - 2 * var(--pad) - 52px))"},
		},
		monoSheet: {
			{`.dk[data-mark="plain"] .key.off .chip`, "height", "min(24px, var(--off-chip))"},
			{`.dk[data-look="mono"][data-low] ` + limit + `.val`, "font", "400 20px/20px var(--font)"},
		},
		"extra/tiles.css": {
			{`.dk:where([data-low]) ` + limit + `.val`, "line-height", "20px"},
			{`.dk:where([data-far][data-form="tall"], [data-far][data-short]) ` + limit + `.val`, "font-size", "22px"},
			{`.dk:where([data-far][data-form="tall"], [data-far][data-short]) ` + limit + `.sub`, "line-height", "20px"},
		},
	} {
		got := map[string]string{}
		for _, rule := range sheetRules(t, sheet) {
			if rule.at != "" {
				continue
			}
			for _, decl := range rule.decls {
				got[rule.selector+" | "+decl[0]] = decl[1]
			}
		}
		for _, want := range rules {
			if value := got[want[0]+" | "+want[1]]; value != want[2] {
				t.Errorf("%s: %s sets %s to %q, want %q", sheet, want[0], want[1], value, want[2])
			}
		}
	}
}

// A macro's page sends "Run again" once for a touch, through the deck, and
// stays. It offers that only when the outcome is known: a run that goes on has
// "Stop" in its place, which needs a hold, and an unknown outcome has neither.
func TestMacroPageButtons(t *testing.T) {
	why := readFile(t, whyFile)
	if n := strings.Count(why, "tools.press(key, Boolean(hold))"); n != 1 {
		t.Errorf("why.js sends a press in %d places, want one", n)
	}
	if n := len(regexp.MustCompile(`(^|[^\w ])rerun\(\)|\) rerun\(\)`).FindAllString(why, -1)); n != 1 {
		t.Errorf("why.js runs again from %d places, want one", n)
	}
	inOrder(t, "go", why, "const go = () => {", "if (went) return;", "if (macro) rerun();", "close();")
	if rerun := part(t, "rerun", why, "\n  async function rerun() {\n", "\n  }\n"); strings.Contains(rerun, "close(") {
		t.Error("\"Run again\" closes the page")
	}

	stop := part(t, "stopButton", why, "\n  function stopButton() {\n", "\n  }\n")
	inOrder(t, "stopButton", stop, "const stop = holdButton('fr-b fr-act fr-red', 'Stop', () => {",
		"tools.act('/api/run/cancel', { runId })", "}, { net: true });")
	if n := strings.Count(why, "/api/run/cancel"); n != 1 {
		t.Errorf("why.js stops a run in %d places, want one", n)
	}
	inOrder(t, "render", why, "offer(pane, buttonFor(running ? 'stop' : 'run'));")
	inOrder(t, "buttonFor", why, "function buttonFor(want) {", "want === 'stop' ? stopButton() : control('Run again')")

	unknown := part(t, "an unknown outcome", why, "\n    if (word === 'unsure') {\n", "\n    } else {\n")
	if !strings.Contains(unknown, "offer();") || strings.Contains(unknown, "control(") || strings.Contains(unknown, "buttonFor(") {
		t.Error("a press of which nothing is known can be repeated")
	}
}

// A "Not sure" page follows the outcome, also one that a press from the page
// itself led to, and gives "Got it" when it can never be known. Until it is
// known the page stays open.
func TestMacroNotSure(t *testing.T) {
	why := readFile(t, whyFile)
	inOrder(t, "a press from the page", why, "function refused(error) {", "notSure();", "offer();",
		"unfollow = error.follow?.(settled);")
	inOrder(t, "a press from the key", why, "notSure();", "unfollow = follow?.(settled);")
	inOrder(t, "settled", why, "function settled(end) {", "if (end === 'never') {", "'Got it'", "close(); forget();",
		"} else if (end === 'unsent') {", "doubtful = false;", "offer(control('Press again'));")
	inOrder(t, "the page stays", why, "keep: () => sending || doubtful,", "unfollow?.();")
}

// A keyboard whose button was taken away, as "Stop" gives way to "Run again",
// stands on the title, not nowhere.
func TestMacroKeepsPlace(t *testing.T) {
	offer := part(t, "offer", readFile(t, whyFile), "\n  function offer(...kids) {\n", "\n  }\n")
	inOrder(t, "offer", offer, "const held = side.contains(document.activeElement);", "side.insertBefore(",
		"if (held && !side.contains(document.activeElement)) frame.node.querySelector('.ctx > h1')?.focus();")
}

// A row of the board that has just changed places takes no touch for a moment,
// nor does one while the deck is deaf or the computer is away.
func TestBoardRowsDeaf(t *testing.T) {
	board := part(t, "the board", readFile(t, "extra/tiles.js"), "\nexport function mountBoard(", "\n}\n")
	inOrder(t, "a row", board, "const enabled = () => data.link === 'on' && !deaf() && performance.now() >= still;",
		"attachPress(button, {", "enabled,")
	inOrder(t, "a move", board, "if (order !== null && next !== order) still = performance.now() + DEAF;", "order = next;")
}

// On a tile that carries the arrow no gesture runs anything, and there is
// nothing to hold.
func TestArrowTiles(t *testing.T) {
	tile := part(t, "a tile", readFile(t, "extra/tiles.js"), "\nfunction mountTile(", "\n}\n")
	inOrder(t, "a tile", tile,
		"const hold = key.hold && !doubt;",
		"const unless = tools.guard(key, node);",
		"for (const kind of ['onTap', 'onHold', 'onEarly']) if (press[kind]) press[kind] = unless(press[kind]);",
		"attachPress(node, { ...press, enabled });")
}

// A script that failed carries its cross, and a slider that is turned up high
// says so to its style.
func TestTileMarks(t *testing.T) {
	tiles := readFile(t, "extra/tiles.js")
	script := part(t, "the script tile", tiles, "\nfunction script(", "\n}\n")
	if !strings.Contains(script, "el('div', { class: 'ti-x fr-bad' }, mark('cross'))") ||
		!strings.Contains(script, "div('sub fr-bad ti-fail', mark('cross'), span(null, failed))") {
		t.Error("a failed script has no cross")
	}
	inOrder(t, "the slider", tiles, "const HIGH = 53;", "function mountSlider(",
		"node.toggleAttribute('data-high', !flat && value >= HIGH);")
}

// On the page of the sessions the middle part of a tablet's board is "Needs
// you": the requests with their time, what waits at the computer and what
// failed, else "Nothing waits". It changes with the page, which the deck tells
// it of, and its rows open as they did.
func TestBoardNeedsYou(t *testing.T) {
	tiles := readFile(t, "extra/tiles.js")
	board := part(t, "the board", tiles, "\nexport function mountBoard(", "\n}\n")
	inOrder(t, "the board", board,
		"const waiting = data.approvals.items.find((a) => (request ? a.id : a.sessionId) === id);",
		"if (waiting) openApproval(waiting.id);",
		"else if (!request) openSession(id);",
		"countdown(item.expiresAt - time)",
		"if (!needs) return all.map((s) => ofSession(s));",
		"const requests = approve ? data.approvals.items : [];",
		"const there = approve ? ['waiting', 'failed'] : [...WAITING, 'failed'];",
		"needs ? 'Nothing waits' : none",
		"needs ? 'Needs you' : 'Sessions'",
		"update(next, page) {",
		"needs = !!page?.sessions;")
	if n := strings.Count(board, "needs = "); n != 2 { // declared, and told by the deck
		t.Errorf("the board changes its middle part in %d places", n-1)
	}
	if !strings.Contains(readFile(t, "phone/deck.js"), "board?.update(data, pages[index]);") {
		t.Error("the deck does not tell the board its page")
	}
}
