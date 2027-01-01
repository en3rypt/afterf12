package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every page that the deck opens takes these from the frame. It also serves the
// setup page, whose port has nothing of the phone's own folder.
func TestFrameExports(t *testing.T) {
	src := readFile(t, frameFile)
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^export (?:const|function) (\w+)`).FindAllStringSubmatch(src, -1) {
		names = append(names, m[1])
	}
	want := []string{"agent", "button", "holdButton", "note", "outcome", "page", "panel", "reading", "ready", "row", "say",
		"steps", "switchRow", "when"}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("frame.js exports %v, want %v", names, want)
	}
	if !strings.Contains(src, "export { named } from '/s/shared/card.js';") {
		t.Error("frame.js does not pass named on")
	}
	for _, m := range regexp.MustCompile(`(?m)\bfrom '([^']+)'|\bimport\(([^)]*)\)`).FindAllStringSubmatch(src, -1) {
		if !strings.HasPrefix(m[1], "/s/shared/") {
			t.Errorf("frame.js imports %q, which is not in web/shared", m[1]+m[2])
		}
	}
}

// Rule 170, its second half: nothing above the end was jumped over. The mark of
// how far it has been seen moves only without a gap, over what is below a line
// that stays, and only while the part is what the person sees.
func TestRule170Gap(t *testing.T) {
	src := readFile(t, frameFile)
	for _, line := range []string{
		"const MARKED = '.ln, .rd-path, .rd-step, .rd-raw, .ru-line, .an-opt, .fr-where, h1, p, .fr-note, .end';",
		"const JUMP = 4;",
		"let far = null;",
		"let rested = false;",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("frame.js does not have %q", line)
		}
	}
	inOrder(t, "the mark", src, "function track() {",
		"if (ended.signal.aborted || !rested || document.hidden || !front()) return;",
		"const now = view();",
		"const jumped = now.top > to + JUMP;",
		"if (!jumped && now.bottom > to) far = point(now.bottom, all) ?? far;",
		"gap = jumped;",
		"onGap?.(gap);")
	// A layer above, or one that is leaving, hides the part.
	inOrder(t, "what is in front", src, "const front = () => {",
		"!layer.classList.contains('out') && !layer.nextElementSibling")
	// What lies under a line that stays is not on the screen.
	inOrder(t, "a line that stays", src, "function view() {",
		"within(box, [Math.max(part.top, screen.offsetTop)",
		"for (const line of box.querySelectorAll('.fr-stuck')) {",
		"next.getBoundingClientRect().top < over.bottom - 1",
		"top = over.bottom;")
	// The end is not read while the mark has not reached it.
	inOrder(t, "the end", src, "function seen() {",
		"!rested || !front()",
		"if (place(far) < end.bottom - origin() - 2) return null;",
		"return under ? null :")
	// Nothing else moves the mark: looking, and a place that was kept.
	sets := regexp.MustCompile(`(?m)^.*(^|[^\w.])far = [^\n]*$`).FindAllString(src, -1)
	if len(sets) != 3 { // declared, looking, kept
		t.Errorf("the mark is set in %d places, want 3: %q", len(sets), sets)
	}
	inOrder(t, "the way back", src, "if (gap) bring(place(far));")
	inOrder(t, "the bar's words", src, "if (gap) {", "'Back to what you missed'")
	// Nothing is noted before the layer has come to rest.
	inOrder(t, "the rest of the layer", src, "async function opened() {",
		"await Promise.allSettled(", "rested = true;", "track();", "seen()")
	if n := strings.Count(src, "rested = true;"); n != 1 {
		t.Errorf("frame.js says %d times that the page has come to rest, want once", n)
	}
}

// The request that waits is opened by a tap and by nothing else, and what needs
// the computer goes flat, the pill included.
func TestFrameWaits(t *testing.T) {
	src := readFile(t, frameFile)
	if calls := regexp.MustCompile(`openApproval\(`).FindAllString(src, -1); len(calls) != 1 {
		t.Errorf("frame.js calls openApproval %d times, want once", len(calls))
	}
	inOrder(t, "the pill", src, "function paintWaits(items) {",
		"waits && !turn && items.length && tools.can('approve')",
		"'data-net': true",
		"attachPress(pill, { onTap: () => tools.openApproval(",
		"enabled: usable(pill)")
	// The page is deaf when buttons change under a finger.
	inOrder(t, "the update", src, "function update() {",
		"if (paintWaits(data.approvals?.items ?? [])) changed = true;",
		"flatten();",
		"if (changed && painted) hush(node);")
	inOrder(t, "the way back", src, "attachPress(leave, { onTap: () => tools.back(), enabled: usable(leave) });")
}

// What a page writes by itself: nothing but text goes in, and an outcome gives
// the control its own words back.
func TestFrameOutcome(t *testing.T) {
	src := readFile(t, frameFile)
	inOrder(t, "outcome", src, "export function outcome(control, text, { bad = false, ms = bad ? 60000 : 2000 } = {}) {",
		"outcomes.get(control)?.();",
		"el('small', { class: 'fr-bad fr-failed' }, mark('cross'), el('span', {}, text))",
		"document.createTextNode(text)",
		"setTimeout(restore, ms)")
	if strings.Contains(src[strings.Index(src, "export function outcome("):], "disabled") {
		t.Error("an outcome switches a control off")
	}
}

// The marks of all pages are drawn once, in symbols.js.
func TestFrameMarks(t *testing.T) {
	src := readFile(t, "shared/symbols.js")
	_, rest, _ := strings.Cut(src, "export const MARKS = {")
	block, _, _ := strings.Cut(rest, "\n};")
	for _, name := range []string{"next", "menu", "stop", "skip", "phone", "hand", "talk", "front", "send", "bell", "home",
		"full", "deck", "person", "key", "share", "dots", "ask"} {
		if !regexp.MustCompile(`(?m)^  ` + name + `: '[M|]`).MatchString(block) {
			t.Errorf("MARKS does not draw %s", name)
		}
	}
	inOrder(t, "a mark", src, "export function mark(name) {", "paint(drawing(), MARKS[")
	inOrder(t, "a drawing", src, "function paint(svg, drawn, width) {", "drawn.split('|')")
}

// A request's changed lines have a ground of their own in the light version too.
func TestFrameLight(t *testing.T) {
	light := lightTokens(t)
	for name, want := range map[string]string{
		"--add-bg": "rgb(18 107 60 / .05)", "--del-bg": "rgb(201 49 38 / .05)",
	} {
		if light[name] != want {
			t.Errorf("light.css sets %s to %q, want %q", name, light[name], want)
		}
	}
}

// The form of the window is shared: the setup page asks it too.
func TestFrameForm(t *testing.T) {
	if !strings.Contains(readFile(t, "shared/form.js"), "export function watchForm(changed) {") {
		t.Error("shared/form.js has no watchForm")
	}
	for _, name := range files(t, "phone", "shared", "extra", "setup") {
		if strings.HasSuffix(name, ".js") && regexp.MustCompile(`from '(\./|/s/phone/)form\.js'`).MatchString(readFile(t, name)) {
			t.Errorf("%s imports the form from the phone's folder", name)
		}
	}
}
