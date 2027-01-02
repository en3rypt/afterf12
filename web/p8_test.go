package web

import (
	"regexp"
	"strings"
	"testing"
)

const (
	checkFile   = "extra/check.js"
	welcomeFile = "extra/welcome.js"
	setupScript = "setup/setup.js"
)

// The certificate's pages weaken no check: nothing is typed on the page that is
// not encrypted, the check counts a good answer over HTTPS and nothing else,
// the numbers are compared whole and by the person, and no step past the
// comparing is reached without a touch.
func TestP8CertificateCheck(t *testing.T) {
	typed := regexp.MustCompile(`(?i)<(input|textarea|form)\b|el\('(input|textarea|form|select)'|contenteditable|` +
		`code\.js|start\.js|pair\.js|/api/`)
	ticked := regexp.MustCompile(`(?i)aria-checked|\.checked\b|checkbox|no-cors|mode:`)
	for _, name := range files(t, "setup") {
		src := readFile(t, name)
		for _, banned := range []*regexp.Regexp{typed, ticked} {
			if found := banned.FindString(src); found != "" {
				t.Errorf("%s has %q", name, found)
			}
		}
	}
	src := readFile(t, setupScript)
	if n := strings.Count(src, "Compare all 32 pairs with the ones on the computer."); n != 2 {
		t.Errorf("setup.js asks for all 32 pairs in %d places, want one for each system", n)
	}
	inOrder(t, "the check", src, "if ((await get(check)).ok) {", "trusted = true;", "go('compare')")
	// By itself the page goes to the comparing and no further.
	if calls := regexp.MustCompile(`\bgo\('[a-z]+'\)`).FindAllString(src, -1); len(calls) != 1 || calls[0] != "go('compare')" {
		t.Errorf("the page goes on by itself by %q", calls)
	}
	if n := strings.Count(src, ", 'connect')"); n != 1 || !strings.Contains(src, "onward('All the same', 'connect')") {
		t.Errorf("the last step is reached in %d places, want only by \"All the same\"", n)
	}
	// Another certificate starts at the download: it was compared with nothing.
	inOrder(t, "another certificate", src, "about.tag !== tag || about.file !== file",
		"step = 'download';", "trusted = false;")
	// A code typed on this page would travel unencrypted.
	_, last, found := strings.Cut(src, "\n  connect: () =>")
	last, _, closed := strings.Cut(last, "\n};")
	if !found || !closed || regexp.MustCompile(`button|onward|foot\(|<a|download`).MatchString(last) {
		t.Errorf("the last step of the certificate has something to press: %q", last)
	}
	inOrder(t, "the last step", last, "It then shows a new code.", "Scan it with this phone's camera.")
}

// "Pair again" only opens the page with the code: the pairing of now is kept
// until a new one has succeeded.
func TestP8PairAgain(t *testing.T) {
	src := readFile(t, checkFile)
	if n := strings.Count(src, "openStart('again')"); n != 1 {
		t.Errorf("check.js opens the start page in %d places, want 1", n)
	}
	gone := regexp.MustCompile(`store\b|Storage|deck\.device|unpair|disconnect|\bsave\(`)
	if found := gone.FindString(src); found != "" {
		t.Errorf("check.js has %q", found)
	}
	// While the computer is away the page of the code can't be had. The page says so where it stands, with what to do:
	// no sentence is laid over it.
	inOrder(t, "check.js", src, "Scan a new code from the computer", "This phone stays paired until then.",
		"openStart('again').catch(() => {", "unhad = true;", "el('p', {}, AWAY)")
	inOrder(t, "openStart", jsBody(t, readFile(t, "phone/pair.js"), "export function openStart(how, taken = again) {"),
		"if (how === 'again') return opened;", "return opened.catch(")
}

// The first minute names a key by its own label, and only one that it found on
// the page: no name is written into it.
func TestP8FirstMinuteKeys(t *testing.T) {
	src := readFile(t, welcomeFile)
	if found := regexp.MustCompile(`['"\x60](Tap )?(Quieter|Louder|Lock)\b`).FindString(src); found != "" {
		t.Errorf("welcome.js writes the name of a key: %q", found)
	}
	inOrder(t, "the keys", src, "const shown = ", "shown?.keys", "!key.off && !key.draft", "tools.can(key.need)")
	inOrder(t, "the key to tap", src, "function tapKey() {", "!key.hold", "'volume.down'", "'volume.up'", "ACTS.includes(key.kind)")
	inOrder(t, "its step", src, "const key = tapKey();", "name(key.label,", "mark: key.id,")
	if !strings.Contains(src, "[tapKey() && 'tap',") {
		t.Error("the first step is not left out without a key for it")
	}
}

// The lesson about a hold marks a key only together with what that key does,
// and only the key that the sentence is about.
func TestP8HoldLesson(t *testing.T) {
	src := readFile(t, welcomeFile)
	inOrder(t, "the hold", src, "hold: () => {",
		"system(keys().filter((key) => key.hold), 'lock')",
		"name(lock.label,", "' locks '",
		"'Keep the finger down until the line is full.', ...does",
		"mark: lock?.id ?? null,")
}

// "Skip" and "Got it" end the first minute for good, and the card about a phone
// that may only look does not say it a second time.
func TestP8FirstMinuteEnds(t *testing.T) {
	src := readFile(t, welcomeFile)
	inOrder(t, "the mark", src, "const KEPT = 'deck.new';", "function end() {", "over = true;", "sessionStorage.removeItem(KEPT)")
	for _, want := range []string{"{ label: 'Skip', act: end }", "{ label: 'Got it', act: end }"} {
		if !strings.Contains(src, want) {
			t.Errorf("welcome.js does not have %q", want)
		}
	}
	inOrder(t, "to look only", src, "look: () => {", "end();", "tools.seen('view', device.id);")
	inOrder(t, "the view", src, "function view() {", "if (over) return null;")
}

func TestP8Sheet(t *testing.T) {
	pageSheet(t, "extra/link.css")
}
