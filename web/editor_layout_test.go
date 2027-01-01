package web

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The deck view has room for three parts from 1,370 px and one column below,
// no number of a grid stands in its scripts, the box of the phone takes no size
// from the phone, and what the right panel shows with nothing chosen is said in
// one place.
func TestLayoutParts(t *testing.T) {
	sheet := cssFile(t, "admin/layout.css")
	// value is what the last rule of the selector sets, inside the at-rule or in none.
	value := func(at, selector, property string) string {
		found := ""
		for _, rule := range sheet {
			if rule.at != at || rule.selector != selector {
				continue
			}
			for _, decl := range rule.decls {
				if decl[0] == property {
					found = decl[1]
				}
			}
		}
		return found
	}
	wide := "@media (min-width: 1370px)"
	if got := value(wide, ".layout", "grid-template-columns"); got != "272px minmax(0, 1fr) 320px" {
		t.Errorf("layout.css: from 1,370 px .layout has the columns %q", got)
	}
	// Below, the panel goes under the phone, as editor.css has it: no rule of
	// this view sets columns there, or for every width.
	for _, rule := range sheet {
		if rule.at == wide || (rule.selector != ".layout" && !strings.HasPrefix(rule.selector, ".work.layout")) {
			continue
		}
		for _, decl := range rule.decls {
			if decl[0] == "grid-template" || decl[0] == "grid-template-columns" {
				t.Errorf("layout.css: %s %s has %s: %q", rule.at, rule.selector, decl[0], decl[1])
			}
		}
	}
	// The sheet under the phone is there from 560 px of height, where editor.css
	// has the view in parts. Lower, the whole view scrolls.
	narrow := "@media (max-width: 1369.98px) and (min-height: 560px)"
	if got := value(narrow, ".work.layout:has(> .p-side:not([hidden]))", "grid-template-rows"); got != "fit-content(46vh) minmax(260px, 1fr)" {
		t.Errorf("layout.css: below 1,370 px .layout has the rows %q", got)
	}
	// Laid over a small window's stage, what was done would cover a control.
	small := "@media (max-width: 959.98px), (max-height: 839.98px)"
	if got := value(small, ".layout > .stage > .e-said-place", "position"); got != "static" {
		t.Errorf("layout.css: in a narrow or low window .e-said-place has position %q", got)
	}

	script := readFile(t, "admin/layout.js")
	own := regexp.MustCompile(`(?m)^const (COLUMNS|ROWS|SLOTS|FREE|GAP|KEPT) = [\d{]`)
	for _, name := range []string{"admin/layout.js", "admin/stage.js"} {
		src := readFile(t, name)
		if found := own.FindString(src); found != "" {
			t.Errorf("%s says %q: the numbers of a page are those of places.js", name, found)
		}
		if !strings.Contains(src, "from './places.js';") {
			t.Errorf("%s does not take its numbers from places.js", name)
		}
	}

	// preview.js fits the phone to its box, so the box's height is worked out from
	// the width there is and the size of the device, never from the phone.
	if got := value("", ".layout .canvas > .l-fit", "flex"); got != "0 1 var(--basis)" {
		t.Errorf("layout.css: the box of the phone has flex %q", got)
	}
	sizes := regexp.MustCompile(`(side|up|wide): \[(\d+), (\d+)\]`).FindAllStringSubmatch(readFile(t, "admin/preview.js"), -1)
	if len(sizes) != 3 {
		t.Fatalf("preview.js has %d devices", len(sizes))
	}
	for _, m := range sizes {
		got := value("", fmt.Sprintf(`.layout .l-fit[data-kind="%s"]`, m[1]), "--basis")
		if want := fmt.Sprintf("(100cqw - 18px) * %s / %s + 18px", m[3], m[2]); !strings.Contains(got, want) {
			t.Errorf("layout.css: the box for %s has the height %q, want %q in it", m[1], got, want)
		}
	}

	// The editor's colour --down must not reach the deck's grid, where a wide key
	// would be drawn one place wide.
	// So in the picture of the phone and in that of a tested script key.
	cleared := map[string]bool{}
	for _, rule := range cssFile(t, "admin/preview.css") {
		for _, decl := range rule.decls {
			if decl == [2]string{"--down", "initial"} {
				for _, selector := range selectors(rule.selector) {
					cleared[selector] = true
				}
			}
		}
	}
	for _, grid := range []string{".device .grid", ".k-preview .grid"} {
		if !cleared[grid] {
			t.Errorf("preview.css: %s keeps the editor's --down", grid)
		}
	}

	if n := strings.Count(script, "selection ?? { type: 'page'"); n != 1 {
		t.Errorf("layout.js says %d times what stands for no selection, want 1", n)
	}
}

// The Deck view is in eight files. Its state is in layout.js, which the other
// seven never read or write.
func TestLayoutSplit(t *testing.T) {
	for name, limit := range map[string]int{
		"layout.js": 1300, "library.js": 900, "keypanel.js": 900, "pages.js": 900, "kinds.js": 900,
		"history.js": 900, "stage.js": 900, "drag.js": 900,
	} {
		src := readFile(t, "admin/"+name)
		if n := strings.Count(src, "\n"); n >= limit {
			t.Errorf("%s has %d lines, want fewer than %d", name, n, limit)
		}
		if name != "layout.js" && strings.Contains(src, "'./layout.js'") {
			t.Errorf("%s imports layout.js", name)
		}
	}
}

// Upright the program places the keys: nothing is moved or made larger there,
// by a drag, by the corner, by the keyboard or by a size of the panel.
func TestLayoutUpright(t *testing.T) {
	for _, c := range []struct{ file, head, want string }{
		{"admin/drag.js", "function start(", "payload.type === 'key' && ed.upright"},
		{"admin/layout.js", "function makeCorner(", "if (stage.upright) {"},
		{"admin/layout.js", "function onKeydown(", "if (by && e.altKey && stage.upright) {"},
		{"admin/layout.js", "function unfit(", "if (stage.upright && (w > key.w || h > key.h)) return SIDEWAYS_SAYS;"},
		// A thing of the library goes to the first free place.
		{"admin/drag.js", "function dropOnGrid(", "ed.place(dropped.item, upright ? null :"},
	} {
		if !strings.Contains(bodyOf(t, c.file, c.head), c.want) {
			t.Errorf("%s: %s has no %q", c.file, c.head, c.want)
		}
	}
	if !strings.Contains(readFile(t, "admin/layout.js"), "const SIDEWAYS_SAYS = 'Places are set on the sideways phone.';") {
		t.Error("layout.js does not say where places are set")
	}
}

// The banner of keys that moved counts them, one and several, on the page they
// left and on the one they came to, and "Got it" is one step for all pages that
// took keys of one.
func TestMovedSaid(t *testing.T) {
	banner := bodyOf(t, "admin/stage.js", "function paintMoved(")
	for _, want := range []string{
		"const n = page.keys.length;", "n === 1 ? 'This key' : `These ${n} keys`", "stood on “",
		"const n = to.reduce((sum, p) => sum + p.keys.length, 0);",
		"' One key stood in a place that no longer exists. It moved to '",
		"keys stood in places that no longer exist. They moved to ", "A page now has 18 places. This one had 24.",
		"gotIt(page.moved)", "gotIt(page.id)",
	} {
		if !strings.Contains(banner, want) {
			t.Errorf("stage.js: paintMoved has no %q", want)
		}
	}
	seen := bodyOf(t, "admin/layout.js", "seen: (from) => {")
	if strings.Count(seen, "change(") != 1 || !strings.Contains(seen, "if (on.moved === from) delete on.moved;") {
		t.Error(`layout.js: "Got it" is not one step for every page that took keys of one`)
	}
}

// A profile can have more pages than the editor makes, since the move to 18
// places: the count says how many there are, and how many to delete.
func TestLayoutTooManyPages(t *testing.T) {
	pages := readFile(t, "admin/pages.js")
	for _, want := range []string{
		"`A profile can have ${max}. These came from the move to 18 places. Delete ${pages - max + 1} to ${what}.`",
		"`${pages} pages`",
	} {
		if !strings.Contains(pages, want) {
			t.Errorf("pages.js has no %s", want)
		}
	}
	if !strings.Contains(bodyOf(t, "admin/history.js", "function paintDeleted("), "pagesSaid(") {
		t.Error("history.js says a limit of pages of its own")
	}
}

// bodyOf is what stands between the head of a function and the brace that closes
// it at the head's own indent.
func bodyOf(t *testing.T, name, head string) string {
	t.Helper()
	src := readFile(t, name)
	start := strings.Index(src, head)
	if start < 0 {
		t.Fatalf("%s has no %q", name, head)
	}
	line := src[strings.LastIndex(src[:start], "\n")+1 : start]
	indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
	end := strings.Index(src[start:], "\n"+indent+"}")
	if end < 0 {
		t.Fatalf("%s: %q is not closed", name, head)
	}
	return src[start : start+end]
}

// Rule 127: every new key that runs a command starts with a hold. autoHold knows
// the cases, and every way to make a key or to change what it does calls it.
func TestRule127(t *testing.T) {
	kinds := readFile(t, "admin/kinds.js")
	runs := regexp.MustCompile(`(?s)export const runsCommand = .*?;\n`).FindString(kinds)
	for _, want := range []string{"'widget.script'", "'macro'", "'shell'"} {
		if !strings.Contains(runs, want) {
			t.Errorf("kinds.js: runsCommand has no case for %s", want)
		}
	}
	hold := bodyOf(t, "admin/kinds.js", "function autoHold(")
	for _, want := range []string{"'input.text'", "enter", "runsCommand(", "key.hold = true"} {
		if !strings.Contains(hold, want) {
			t.Errorf("kinds.js: autoHold has no %s", want)
		}
	}
	for _, c := range []struct{ file, head, call string }{
		{"admin/library.js", "function newKey(", "autoHold(key, ed.config)"},
		{"admin/layout.js", "function addStarter(", "autoHold(key, config)"},
	} {
		if !strings.Contains(bodyOf(t, c.file, c.head), c.call) {
			t.Errorf("%s: %s does not call autoHold", c.file, c.head)
		}
	}
	if !strings.Contains(readFile(t, "admin/keypanel.js"), "autoHold(key, ed.config)") {
		t.Error("keypanel.js does not call autoHold when a key's action changes")
	}
}

// What was taken away is said, with the way back.
func TestLayoutSaid(t *testing.T) {
	for _, c := range []struct{ file, head, call, back string }{
		{"admin/pages.js", "function removeKeys(", "ed.done(", "ed.undoLast"},
		{"admin/pages.js", "function moveKeys(", "ed.done(", "ed.undoLast"},
		{"admin/pages.js", "function deletePage(", "ed.done(", "ed.undoTo("},
		{"admin/pages.js", "function deleteProfile(", "ed.done(", "ed.undoTo("},
		{"admin/layout.js", "function sayReplaced(", "done(", "undoLast"},
	} {
		body := bodyOf(t, c.file, c.head)
		if !strings.Contains(body, c.call) || !strings.Contains(body, c.back) {
			t.Errorf("%s: %s does not say what it did with a way back", c.file, c.head)
		}
	}
	// A key that another one takes the place of is gone too.
	for _, c := range [][2]string{
		{"admin/library.js", "function place("},
		{"admin/layout.js", "function addStarter("},
	} {
		if !strings.Contains(bodyOf(t, c[0], c[1]), "sayReplaced(") {
			t.Errorf("%s: %s does not say which key was replaced", c[0], c[1])
		}
	}
}

// Rule 130: a copy of something that is off is off. The copies are made from the
// whole of what they copy, and no line of them looks at "off" or takes it away.
func TestRule130Deck(t *testing.T) {
	src := readFile(t, "admin/pages.js")
	start, end := strings.Index(src, "// --- Copies ---"), strings.Index(src, "// --- Moving ---")
	if start < 0 || end < start {
		t.Fatal("pages.js has no part of the copies")
	}
	copies := src[start:end]
	for _, name := range []string{"copyKey", "copyPage", "copyProfile"} {
		made := regexp.MustCompile(name + `\b[^;{]*(=>|\{)`)
		if !made.MatchString(copies) {
			t.Errorf("pages.js: %s is not with the copies", name)
		}
	}
	// A copy of a page took no keys from another page.
	if !strings.Contains(bodyOf(t, "admin/pages.js", "const copyPage = "), "const { moved: _, ...copied } = structuredClone(page);") {
		t.Error(`pages.js: a copy of a page says that keys moved to it`)
	}
	if n := strings.Count(copies, "structuredClone("); n != 3 {
		t.Errorf("pages.js copies the whole of a thing %d times, want 3", n)
	}
	if m := regexp.MustCompile(`\.off\b|\boff\s*:|\bdelete\s`).FindString(src); m != "" {
		t.Errorf("pages.js says %q: a copy keeps \"off\" as it was", m)
	}
	for head, call := range map[string]string{
		"function duplicateKeys(": "copyKey(", "function duplicatePage(": "copyPage(",
		"function duplicateProfile(": "copyProfile(",
	} {
		if !strings.Contains(bodyOf(t, "admin/pages.js", head), call) {
			t.Errorf("pages.js: %s does not copy with %s", head, call)
		}
	}
}

// Rule 137 in the editor: a key that lacks its value is put into the
// configuration as a draft, is judged by what kinds.js says it lacks, and is
// kept out of nothing. Nothing drops it when it is left.
func TestLayoutDrafts(t *testing.T) {
	layout := readFile(t, "admin/layout.js")
	judge := bodyOf(t, "admin/layout.js", "function judge(")
	for _, want := range []string{"lacks(key)", "key.draft = true", "delete key.draft"} {
		if !strings.Contains(judge, want) {
			t.Errorf("layout.js: judge has no %q", want)
		}
	}
	if !strings.Contains(layout, "const lacks = (key) => missing(key.action).length > 0;") {
		t.Error("layout.js judges what a key lacks by something else than missing()")
	}
	for _, head := range []string{"function change(", "function addStarter("} {
		if !strings.Contains(bodyOf(t, "admin/layout.js", head), "judge(key)") {
			t.Errorf("layout.js: %s does not judge the key", head)
		}
	}
	if regexp.MustCompile(`\blet draft\b`).MatchString(layout) {
		t.Error("layout.js keeps a draft outside the configuration")
	}
	if strings.Contains(readFile(t, "admin/keypanel.js"), "on your deck.`") {
		t.Error("keypanel.js still says that an unfinished key is not on the deck")
	}
}

// Beside the count of unfinished keys the top line says that the rest is saved,
// and only while the save status has nothing else to say.
func TestLayoutRestSaved(t *testing.T) {
	grid := bodyOf(t, "admin/layout.js", "function renderGrid(")
	if !strings.Contains(grid, "restSaved.hidden = !drafts;") {
		t.Error("layout.js shows the sentence without an unfinished key")
	}
	if !strings.Contains(readFile(t, "admin/layout.js"), "'Everything else is saved'") {
		t.Error("layout.js does not say that everything else is saved")
	}
	hidden := false
	for _, rule := range cssFile(t, "admin/layout.css") {
		if rule.selector == ".top:has(> .right > .saved > :is(.pill, .faint, .dot)) .l-rest" {
			for _, decl := range rule.decls {
				hidden = hidden || decl == [2]string{"display", "none"}
			}
		}
	}
	if !hidden {
		t.Error("layout.css: the sentence stays while a save is under way, refused or failed")
	}
}

// The view of templates can ask for a key when it gives the deck back, and that
// key is opened.
func TestLayoutTemplatesWish(t *testing.T) {
	if !strings.Contains(bodyOf(t, "admin/layout.js", "function closeTemplates("), "if (wish?.key) openKey(wish.key);") {
		t.Error("layout.js: closeTemplates does not open the key that is asked for")
	}
}

// The dashes of a draft, and of a place where an earlier state differs, lie on
// the phone's picture, which is dark in both versions, so their colour is the
// same in both.
func TestLayoutDraftDashOnThePhone(t *testing.T) {
	_, light, _, changed := themeBlocks(t)
	if light["--e-pick-warn"] != "#F2C66D" || slices.Contains(changed, "--e-pick-warn") {
		t.Error("theme.css: --e-pick-warn is not #F2C66D in both versions")
	}
	for _, mark := range []string{"data-draft", "data-differs"} {
		wanted := ".layout .l-cell[" + mark + "]::after"
		colour := ""
		for _, rule := range cssFile(t, "admin/layout.css") {
			if !slices.Contains(selectors(rule.selector), wanted) {
				continue
			}
			for _, decl := range rule.decls {
				if decl[0] == "border" || decl[0] == "border-color" {
					colour = decl[1]
				}
			}
		}
		if !strings.HasSuffix(colour, "var(--e-pick-warn)") {
			t.Errorf("layout.css: the dashes of %s are %q, not in --e-pick-warn", mark, colour)
		}
	}
}

// "All history" opens the History panel of the page on screen, and names no
// change to look at.
func TestLayoutHistoryWithoutAChange(t *testing.T) {
	if !strings.Contains(bodyOf(t, "admin/history.js", "function show("), "wanted = entry ? { entry, page } : null;") {
		t.Error("history.js: show takes a wish without a change for one that is no longer kept")
	}
}

// A removed page that Overview asked for is brought back on the profile's panel,
// whose "Deleted pages" stand at its end: the focus goes to its button.
func TestLayoutHistoryShowsDeletedPage(t *testing.T) {
	body := bodyOf(t, "admin/history.js", "function answer(")
	if !strings.Contains(body, "ed.box.querySelector(`[data-focus=\"bring:${page}\"]`)?.focus();") {
		t.Error("history.js: a removed page that was asked for is left out of sight")
	}
	// The section is drawn once more when the history is read.
	if !strings.Contains(bodyOf(t, "admin/history.js", "function paintDeleted("), "if (held) node.querySelector(") {
		t.Error(`history.js: "Deleted pages" loses the focus when it is drawn again`)
	}
}

// Looking back changes nothing until "Restore this page", which is one step
// with a way back and names every key that it leaves out.
func TestLayoutHistory(t *testing.T) {
	restore := bodyOf(t, "admin/history.js", "function restore(")
	if n := strings.Count(restore, "ed.change("); n != 1 {
		t.Errorf("history.js: restore changes %d times, want 1", n)
	}
	if !strings.Contains(restore, "ed.done(") || !strings.Contains(restore, "ed.undoLast") {
		t.Error("history.js: restore does not say what it did with a way back")
	}
	left := bodyOf(t, "admin/history.js", "function returning(")
	for _, want := range []string{"was left out: its", "newId('k')"} {
		if !strings.Contains(left, want) {
			t.Errorf("history.js: returning has no %q", want)
		}
	}
	lost := bodyOf(t, "admin/history.js", "function lost(")
	for _, kind := range []string{"'macro'", "'prompt'", "'project'", "'page'", "'profile'"} {
		if !strings.Contains(lost, "return "+kind) {
			t.Errorf("history.js: a key whose %s is gone would come back", kind)
		}
	}
	// Looking at an earlier state, the keyboard moves and removes nothing.
	keys := bodyOf(t, "admin/layout.js", "function onKeydown(")
	at, moves := strings.Index(keys, "timeline.keys()"), strings.Index(keys, "const by = ARROWS[e.key];")
	if at < 0 || moves < at {
		t.Error("layout.js: an earlier state can be changed with the keyboard")
	}
}
