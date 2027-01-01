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
