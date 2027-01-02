package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Rule 138: a value that was refused is never saved, and the person is told
// which it was. What is sent after a refusal is a copy in which the refused
// thing is as it was last saved, made without the page; the page's own
// configuration keeps what was typed.
func TestRule138(t *testing.T) {
	salvage := bodyOf(t, "admin/save.js", "export function salvage(")
	if !strings.Contains(salvage, "structuredClone(config)") {
		t.Error("salvage does not work on a copy")
	}
	for _, page := range []string{"document", "window", "el(", "config."} {
		if strings.Contains(salvage, page) {
			t.Errorf("salvage has %q: it is pure and leaves the page's configuration", page)
		}
	}
	src := readFile(t, "admin/save.js")
	// A key that was saved before is not taken out of the file because it names
	// something left out: it is saved as it was. Only a key that was never saved
	// goes with what it names.
	left := bodyOf(t, "admin/save.js", "function dropKeys(")
	for _, want := range []string{"keyOf(accepted, key.id)", "was ? [structuredClone(was)] : []"} {
		if !strings.Contains(left, want) {
			t.Errorf("save.js: dropKeys does not have %s", want)
		}
	}
	// Nor is one taken out because it was moved onto a page or profile that is
	// left out: it goes back to its place, and if that is gone nothing is sent.
	back := bodyOf(t, "admin/save.js", "function bringBack(")
	for _, want := range []string{"if (!home) return false;", "home.keys.splice(was.at, 0, structuredClone(was.key));"} {
		if !strings.Contains(back, want) {
			t.Errorf("save.js: bringBack does not have %s", want)
		}
	}
	for _, want := range []string{
		"if (!bringBack(next, accepted, lost)) return false;",
		"if (!restoreInDeck(next, accepted, way)) return null;",
		"dropKeys(next, accepted, LISTS[list], item.id)",
		"dropKeys(next, accepted, page ? 'page' : 'profile', thing.id)",
		"const MOST = 5;",
		"refusals.length <= MOST ? salvage(body, accepted, err.path) : null",
		// What was sent is what counts as saved, not what the page holds.
		"accepted = body;",
		"invalid: refusals[0]",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("save.js does not have %s", want)
		}
	}
	shell := readFile(t, "admin/admin.js")
	if !strings.Contains(shell, "new CustomEvent('deck:invalid'") {
		t.Error("admin.js does not tell the views what was refused")
	}
}

// Rule 139: a newer version from another window is overwritten only after a
// question. Nothing is sent while the choice is open, and only the answer to
// the question takes the newer version's revision.
func TestRule139(t *testing.T) {
	if !strings.Contains(bodyOf(t, "admin/save.js", "function flush("), "conflict") {
		t.Error("flush sends although the other window's version has not been answered for")
	}
	src := readFile(t, "admin/save.js")
	for _, head := range []string{"function start(", "async function overwrite("} {
		if !strings.Contains(bodyOf(t, "admin/save.js", head), "conflict = false;") {
			t.Errorf("save.js: %s does not end the conflict", head)
		}
	}
	// The declaration and those two.
	if n := strings.Count(src, "conflict = false"); n != 3 {
		t.Errorf("save.js ends a conflict in %d places, want 3", n)
	}

	calls := 0
	for _, name := range files(t, "admin") {
		if strings.HasSuffix(name, ".js") && name != "admin/save.js" {
			calls += len(regexp.MustCompile(`\boverwrite\(`).FindAllString(readFile(t, name), -1))
		}
	}
	shell := readFile(t, "admin/admin.js")
	question := regexp.MustCompile(`(?s)ask\(\{\s*title: 'Overwrite the newer version\?'.{0,400}?onGo: \(\) => saver\.overwrite\(\)`)
	if calls != 1 || !question.MatchString(shell) {
		t.Errorf("overwrite is called in %d places; want only as the answer to the question in admin.js", calls)
	}
}

// Rule 175, the editor's part: settings that the program could not use are kept
// under another name, and a bar says so once, under the top line, until "Got
// it". A save that failed and a conflict come before it, and only the sign-in
// says the name.
func TestRule175(t *testing.T) {
	bar := bodyOf(t, "admin/admin.js", "function keptBar(")
	for _, want := range []string{
		"`The settings could not be read, so ${NAME} started with new ones and kept the file in its data folder as `,",
		// The name stands in an element of its own.
		"el('code', {}, kept), '.');",
		"}, 'Got it')",
		"kept = '';",
		"place(null);",
		"el('div', { class: 'er-bar' }",
		// The words go, a moment later, into a live region that is there
		// already: a region that comes with its words may not be read out.
		"setTimeout(",
		"heard.textContent = words.textContent;",
	} {
		if !strings.Contains(bar, want) {
			t.Errorf("admin.js: keptBar has no %q", want)
		}
	}
	inOrder(t, "what stands under the top line", bodyOf(t, "admin/admin.js", "function paintUnder("),
		"if (status.kind === 'failed') {",
		"else if (status.kind === 'conflict') place(conflictBar());",
		"else if (kept) {",
		"if (under?.text !== kept) place(keptBar(), kept);",
		"} else place(null);")

	inOrder(t, "the shell", bodyOf(t, "admin/admin.js", "function build("),
		"heard = el('p', { class: 'er-heard', role: 'status' });", "heard,", "show();")
	if strings.Contains(bar, "role:") {
		t.Error("admin.js: the bar of a kept file is a live region itself, and would be read twice")
	}

	shell := readFile(t, "admin/admin.js")
	sets := regexp.MustCompile(`\bkept = [^;]+;`).FindAllString(shell, -1)
	if want := []string{"kept = '';", "kept = '';", "kept = answer.kept ?? '';"}; !slices.Equal(sets, want) {
		t.Errorf("admin.js sets kept with %v, want the declaration, \"Got it\" and the sign-in: %v", sets, want)
	}
	start := bodyOf(t, "admin/admin.js", "async function start(")
	inOrder(t, "the sign-in", start,
		"api.post('/admin/login'", "kept = answer.kept ?? '';", "build();", "if (kept) paint();")
	for _, name := range files(t, "admin") {
		if name != "admin/admin.js" && strings.Contains(readFile(t, name), "answer.kept") {
			t.Errorf("%s reads the name of the kept file: only the sign-in does", name)
		}
	}
	if !strings.Contains(readFile(t, "admin/shell.css"), ".er-bar code { overflow-wrap: anywhere;") {
		t.Error("shell.css: the name of the kept file does not break")
	}
}

// A deck that could not be loaded is told under the view that was asked for,
// with Deck's panels on Deck alone.
func TestNotLoadedKeepsTheView(t *testing.T) {
	show := bodyOf(t, "admin/admin.js", "function show(")
	if !strings.Contains(show, "view.replaceChildren(notLoaded(blocked, retry, id === 'deck'));") {
		t.Error("admin.js does not draw the failed load for the view that was asked for")
	}
	if strings.Contains(show, "key === 'deck'") {
		t.Error("admin.js shows Deck's name for another view")
	}
}

// The keyboard is not left nowhere when what had it goes: the box or the bar
// about saving, the view behind the page that says the program is gone, that
// page once the program answers, and "Try again" of a deck that was not loaded.
func TestShellKeepsTheFocus(t *testing.T) {
	for head, wants := range map[string][]string{
		"function place(":          {"under?.node.contains(document.activeElement)", "title).focus();"},
		"function goAway(":         {"const held = document.activeElement;", "heading.focus();"},
		"async function askAgain(": {"away.node.contains(document.activeElement)", "title).focus();"},
		"function loadFailed(":     {"title.focus();"},
		"function build(":          {"el('h1', { tabindex: '-1' })"},
	} {
		body := bodyOf(t, "admin/admin.js", head)
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("admin.js: %s has no %q", head, want)
			}
		}
	}
}

// A refused template says which of its checks it passed, and the Templates view
// lists them. api.js must hand them on with the refusal.
func TestRefusalKeepsChecks(t *testing.T) {
	if !strings.Contains(bodyOf(t, "admin/api.js", "async function call("), "checks: data?.checks,") {
		t.Error("api.js drops the checks of a refused request")
	}
}
