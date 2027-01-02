package web

import (
	"regexp"
	"strings"
	"testing"
)

const (
	frameSheet = "extra/frame.css"
	frameFile  = "extra/frame.js"
	whyFile    = "extra/why.js"
)

// The frame's stylesheet lies in the phone's page beside the deck's, so every
// selector of it starts at a page of its own.
func TestFrame(t *testing.T) {
	rules := cssFile(t, frameSheet)
	if len(rules) == 0 {
		t.Fatal("frame.css has no rules")
	}
	own := regexp.MustCompile(`^\.fr([^\w]|$)`)
	for _, rule := range rules {
		for _, selector := range selectors(rule.selector) {
			if !own.MatchString(selector) {
				t.Errorf("frame.css: %q does not start at .fr", selector)
			}
		}
	}
}

// Rule 170, its first half: what is read counts as read only when the end mark
// is whole inside the part and inside what is on the screen, and has stood
// still there. Nothing else says that it was read.
func TestRule170(t *testing.T) {
	src := readFile(t, frameFile)
	inOrder(t, "the end mark", src, "function seen() {",
		"document.hidden",
		"const end = last.getBoundingClientRect();",
		"const part = box.getBoundingClientRect();",
		"const view = visualViewport;",
		"let top = Math.max(part.top, view.offsetTop);",
		"let left = Math.max(part.left, view.offsetLeft);",
		"let bottom = Math.min(part.bottom, view.offsetTop + view.height);",
		"let right = Math.min(part.right, view.offsetLeft + view.width);",
		"if (end.top < top - 2 || end.left < left - 2 || end.bottom > bottom + 2 || end.right > right + 2) return null;")
	// Its second half: nothing above the end mark was jumped over. The mark of
	// how far it has been seen stays where it is across a jump.
	inOrder(t, "the gap", src, "function track() {",
		"const to = place(far, all);",
		"const jumped = now.top > to + JUMP;",
		"if (!jumped && now.bottom > to) far = point(now.bottom, all) ?? far;",
		"onGap?.(gap);")
	inOrder(t, "the end behind a gap", src, "function seen() {", "if (place(far) < end.bottom - origin() - 2) return null;", "function read() {")
	// The rest: asked once more after it, and begun anew by whatever moves.
	if !strings.Contains(src, "const REST = 400;") {
		t.Error("the end does not have to rest for 400 ms")
	}
	inOrder(t, "the rest", src, "function stir() {", "clearTimeout(rest);", "const was = seen();", "const is = seen();", "read();", "}, REST);")
	inOrder(t, "what starts the rest anew", src, "const moved = () => {", "stir();",
		"[[document, 'scroll'], [window, 'resize'], [visualViewport, 'resize'], [visualViewport, 'scroll'],",
		"[document, 'visibilitychange']]", "target.addEventListener(type, moved, ")
	// read is the one way to onRead, and it runs only at rest or on opening.
	if calls := regexp.MustCompile(`\bonRead\??\.?\(`).FindAllString(src, -1); len(calls) != 1 {
		t.Errorf("frame.js calls onRead %d times, want once", len(calls))
	}
	inOrder(t, "onRead", src, "function read() {", "onRead?.();")
	if calls := regexp.MustCompile(`(^|[^\w.])read\(\)`).FindAllString(src, -1); len(calls) != 3 { // declared, at rest, on opening
		t.Errorf("read is named %d times, want 3", len(calls))
	}
	for _, name := range files(t, "phone", "shared", "extra") {
		if name != frameFile && strings.HasSuffix(name, ".js") && regexp.MustCompile(`\bonRead\??\.?\(`).MatchString(readFile(t, name)) {
			t.Errorf("%s calls onRead", name)
		}
	}
}

// A press is repeated from the page "why" only by a touch, and once.
func TestWhy(t *testing.T) {
	src := readFile(t, whyFile)
	if calls := regexp.MustCompile(`\bagain\(`).FindAllString(src, -1); len(calls) != 1 {
		t.Errorf("why.js calls again %d times, want once", len(calls))
	}
	inOrder(t, "again", src, "const go = () => {", "if (went) return;", "went = true;", "again();", "};")
	// go is only what a tap or a hold does. Comments and quoted words don't count.
	code := regexp.MustCompile(`(?m)^\s*//.*$|'(\\.|[^'\\\n])*'|const go = `).ReplaceAllString(src, "''")
	uses := regexp.MustCompile(`\bgo\b[^\n]*`).FindAllString(code, -1)
	want := []string{"go();", "go }, { net: true }));"}
	if len(uses) != len(want) {
		t.Fatalf("go is used as %q, want %q", uses, want)
	}
	for i, use := range uses {
		if use != want[i] {
			t.Errorf("go is used as %q, want %q", use, want[i])
		}
	}
	inOrder(t, "the buttons", src, "holdButton('fr-b fr-act', label, () => {", "go();", "button(", "label, { onTap: go }, { net: true }));")
	// What repeats a press, and "Stop", need the computer.
	if n := strings.Count(src, "{ net: true }"); n != 3 {
		t.Errorf("why.js has %d buttons that need the computer, want 3", n)
	}
}

// No end mark is as wide as its part: under two fingers that have zoomed in, a
// wider one would never be whole on the screen, and nothing could be approved.
func TestEndMarksAreNarrow(t *testing.T) {
	inOrder(t, "a request", readFile(t, "extra/request.js"), "el('div', { class: 'end' }, el('span', { 'data-end': true }, `End of the ${word}`));")
	more := readFile(t, "extra/more.js")
	inOrder(t, "a rule", more, "el('div', { class: 'end' }, el('span', { 'data-end': '' }, 'End of the command'))",
		"el('i', { class: 'an-end', 'data-end': '' })")
	if n := strings.Count(more, "'data-end'"); n != 2 {
		t.Errorf("more.js has %d end marks, want 2", n)
	}
	for sheet, selector := range map[string]string{"extra/answer.css": ".fr .an-end", "extra/question.css": ".fr .an-opts + i"} {
		narrow := false
		for _, rule := range sheetRules(t, sheet) {
			for _, decl := range rule.decls {
				narrow = narrow || rule.selector == selector && decl[0] == "width" && decl[1] == "1px"
			}
		}
		if !narrow {
			t.Errorf("%s: %s is not narrow", sheet, selector)
		}
	}
}

// Rule 170 where the whole page scrolls: the bar comes for the way back, which
// then moves what scrolls. A page has one heading of the first level.
func TestFlatWayBackAndHeading(t *testing.T) {
	src := readFile(t, frameFile)
	inOrder(t, "the gap", src, "function track() {", "gap = jumped;", "if (!longer()) bar.hidden = !gap;", "tell();")
	inOrder(t, "the bar", src, "function fit() {", "const more = longer();", "bar.hidden = !(more || gap);")
	inOrder(t, "the way back", src, "function bring(y) {", "const by = scroller();", "else by.scrollTop += origin() + y - ")
	inOrder(t, "zoomed, the screen can be moved", src, "const zoomed = () => {", "roam(is);")
	inOrder(t, "one heading", src, "const rank = () => {", "if (main.querySelector('h1')) heading.setAttribute('aria-level', '2');",
		"else heading.removeAttribute('aria-level');")
}

// The way back to what was missed must get clear of a line that stays. Where
// its section ends just below the place, that line is pushed up and comes down
// again as the text does: stepping by what it covers never gets there, and the
// one tap that is offered leads nowhere. Back by the rest of the line's height
// it is clear; by more, the kept line would move up at every turn of the phone.
func TestWayBackClearsAStayingLine(t *testing.T) {
	inOrder(t, "the way back", readFile(t, frameFile), "function bring(y) {",
		"const covered = () => (view()?.top ?? y) - y;",
		"const first = covered();",
		"if (first > 1) by.scrollTop -= first;",
		"if (left > 1) by.scrollTop -= left > JUMP ? Math.max(stays() - first, left) : left;",
		"function turned() {")
}

// A place that is reached is kept as a character of a line, not as a height: a
// turn breaks the lines anew, and a body that is one high element (a request
// shown as it arrived) would else count rows as seen that never were.
func TestPlaceIsKeptByItsCharacter(t *testing.T) {
	src := readFile(t, frameFile)
	inOrder(t, "a point", src, "function point(y, all = tops()) {", "const own = charBox(node, mid);",
		"char: first,", "width: box.clientWidth,")
	inOrder(t, "where it lies", src, "function place(at, all = tops()) {",
		"const same = at.width === box.clientWidth;",
		"const own = charBox(at.node, at.char);",
		"if (own) return own.top - origin() + (same ? at.into : 0);")
	// A kept place holds all of the point, so that a page opened again turned finds it.
	inOrder(t, "a kept place", src, "const { node, ...where } = at;", "return { ...where, line: lines().indexOf(node), text: node.textContent };",
		"return line ? { node: line, ...where } : null;")
}

// The pill "1 waits" stands in the bar: it is a button of the larger kind too,
// and must not take that kind's height, or it lies on what stands under the bar.
func TestPillKeepsTheBar(t *testing.T) {
	css := readFile(t, frameSheet)
	for _, want := range []string{
		".fr .btn.fr-waits { flex: none; gap: var(--s2); height: 44px; min-height: 44px;",
		".btn.fr-waits { height: 56px; min-height: 56px; }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("frame.css does not have %q", want)
		}
	}
}
