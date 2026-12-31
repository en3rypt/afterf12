package web

import (
	"regexp"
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
