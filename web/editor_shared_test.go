package web

import (
	"path"
	"strings"
	"testing"
)

// Projects, prompts and reasons have the Shared view, and Macros has given them
// up. What is not saved yet still says so, in both views.
func TestSharedLeavesMacros(t *testing.T) {
	macros, shared := readFile(t, "admin/macros.js"), readFile(t, "admin/shared.js")
	if strings.Contains(macros, "reasons") {
		t.Error("macros.js names the reasons, which are on the Shared view")
	}
	if !strings.Contains(shared, "'Saved once it is filled in'") {
		t.Error("shared.js does not say when a new item is saved")
	}
	if !strings.Contains(macros, "'Not filled in'") {
		t.Error("macros.js does not say that a new step is not filled in")
	}
	limits := 0
	for _, name := range files(t, "admin") {
		if path.Ext(name) == ".js" {
			limits += strings.Count(readFile(t, name), "MAX_REASONS = 12")
		}
	}
	if limits != 1 {
		t.Errorf("MAX_REASONS = 12 is in %d places, want 1", limits)
	}
}

// A project or a prompt is in use when any macro or key uses it, also a key
// that has no label and no name of its kind: the two come from one list.
func TestSharedCountsEveryUser(t *testing.T) {
	_, rest, found := strings.Cut(readFile(t, "admin/shared.js"), "function userOf(list, item) {")
	body, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatal("userOf not found")
	}
	if !strings.Contains(body, "users(list, item)") {
		t.Error("userOf does not count what users(list, item) lists")
	}
}

// What the Shared view says about a search, a limit, a removal and an item
// that is left unfilled.
func TestSharedSays(t *testing.T) {
	shared := readFile(t, "admin/shared.js")
	for _, want := range []string{
		"projects: ['name', 'path'], prompts: ['name', 'text'], reasons: ['text'] };",
		"reasons is the most. Delete one to add another.",
		"Three good ones are easier to choose from on a phone than twelve.",
		"`Deleted a ${one}.`", "`Deleted the ${one} `",
		`"It wasn't filled in, so it isn't saved."`,
		"'Duplicate'",
	} {
		if !strings.Contains(shared, want) {
			t.Errorf("shared.js does not have %s", want)
		}
	}
}

// "Choose" beside a project's folder asks the program, which shows the computer's
// own window. The answer may take as long as the person does.
func TestSharedChoosesAFolder(t *testing.T) {
	choose := readFile(t, "admin/choose.js")
	for _, want := range []string{
		"api.post('/admin/choose', undefined, left.signal)",
		"const CHOOSE_LIMIT = 5 * 60_000;",
		"setTimeout(() => left.abort(), CHOOSE_LIMIT)",
		"'Choosing' : 'Choose'",
		"'unsupported'",
	} {
		if !strings.Contains(choose, want) {
			t.Errorf("choose.js does not have %s", want)
		}
	}
	// One flag for the three places, so that none of them offers it again.
	if !strings.Contains(choose, "\nlet unable = false;") {
		t.Error("choose.js does not keep for every place that no folder can be chosen")
	}
	// Shared, and both forms that ask for a project.
	for _, name := range []string{"admin/shared.js", "admin/macros.js", "admin/pages.js"} {
		src := readFile(t, name)
		for _, want := range []string{"folderChooser(api, ", ".beside(", "chooser.end()"} {
			if !strings.Contains(src, want) {
				t.Errorf("%s does not have %s", name, want)
			}
		}
		if strings.Contains(src, "'/admin/choose'") {
			t.Errorf("%s asks for a folder itself: use choose.js", name)
		}
	}
	if !strings.Contains(readFile(t, "admin/layout.js"), "pages.destroy();") {
		t.Error("layout.js leaves the window's request open when Deck is left")
	}
}

// A newer version of the deck is shown where the person was: Shared is not built
// anew, which would lose the place in its lists.
func TestSharedTakesANewerDeck(t *testing.T) {
	src := readFile(t, "admin/shared.js")
	update := bodyOf(t, "admin/shared.js", "update(next) {")
	for _, want := range []string{"config = next;", "past = [];", "future = [];", "uids.set(", "render();"} {
		if !strings.Contains(update, want) {
			t.Errorf("shared.js: update has no %q", want)
		}
	}
	if strings.Contains(src, "const config = given;") {
		t.Error("shared.js keeps the deck it was built with")
	}
}
