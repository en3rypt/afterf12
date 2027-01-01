package web

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/auth"
)

// The phone reads a typed code as the program writes it, and names the offer as
// the program does. The code stays in the field.
func TestTypedCode(t *testing.T) {
	src := readFile(t, "extra/code.js")
	find := func(pattern string) string {
		t.Helper()
		m := regexp.MustCompile(pattern).FindStringSubmatch(src)
		if m == nil {
			t.Fatalf("code.js has nothing like %s", pattern)
		}
		return m[1]
	}

	// These 20 bytes are the 32 values of a letter, in their order.
	every, err := hex.DecodeString("00443214c74254b635cf84653a56d7c675be77df")
	if err != nil {
		t.Fatal(err)
	}
	letters := find(`(?m)^const LETTERS = '([^']*)';$`)
	if want := strings.ReplaceAll(auth.Spell(every), "-", ""); letters != want {
		t.Errorf("code.js reads the letters %s, the program writes %s", letters, want)
	}

	id, secretB64, _ := auth.NewPairing(nil).New(nil, time.Minute)
	secret, err := base64.RawURLEncoding.DecodeString(secretB64)
	if err != nil {
		t.Fatal(err)
	}
	label := find(`(?m)^const LABEL = '([^'\\]*)\\n';$`) + "\n"
	digits, err := strconv.Atoi(find(`hex\(sha256\(.*\)\)\.slice\(0, (\d+)\)`))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(append([]byte(label), secret...))
	if got := "p_" + hex.EncodeToString(sum[:])[:digits]; got != id {
		t.Errorf("code.js names the offer %d characters long, unlike the program's %d", len(got), len(id))
	}

	kept := regexp.MustCompile(`\b(localStorage|sessionStorage|indexedDB|cookie|location|history|console)\b`)
	for _, found := range kept.FindAllString(src, -1) {
		t.Errorf("code.js has %q", found)
	}
}

// The unpaired page offers to type the code, with the words and the field that
// the design names, and what became of a code is said at the field.
func TestTypedCodeOnThePhone(t *testing.T) {
	page, form := readFile(t, "phone/pair.js"), readFile(t, "extra/code.js")
	pairing := readFile(t, "extra/start.js")
	offered := jsBody(t, pairing, "export async function offerCode(take, words) {")
	if !strings.Contains(offered, "typing().then((m) => m.offer(words, () => showCode())).catch(") {
		t.Error("offerCode does not give the words and the way to the field to code.js, or keeps no page without it")
	}
	for _, want := range []string{
		"'Type the code'", "'The code on the computer'", "'Connect'",
		"autocapitalize: 'characters'", "autocomplete: 'off'", "autocorrect: 'off'", "spellcheck: 'false'",
		"enterkeyhint: 'go'",
		`"This code isn't complete. It has 26 letters and digits."`,
		`"This code doesn't work. Compare it with the computer, or show a new one."`,
	} {
		if !strings.Contains(form, want) {
			t.Errorf("code.js does not have %s", want)
		}
	}
	// No answer and a refused code are told apart, each by its sentence.
	if !strings.Contains(form, "refuse(reason === 'away' ? NETWORK : REFUSED);") ||
		!strings.Contains(page, "const NETWORK = `Can't reach ") ||
		!strings.Contains(pairing, "const why = error.why ?? 'away';") {
		t.Error("code.js and what says why a pairing failed do not fit")
	}
}

// jsBody is the body of the function of src whose first line is head.
func jsBody(t *testing.T, src, head string) string {
	t.Helper()
	_, rest, found := strings.Cut(src, "\n"+head+"\n")
	body, _, closed := strings.Cut(rest, "\n}")
	if !found || !closed {
		t.Fatalf("%s not found", head)
	}
	return body
}

// inOrder checks that src has all of parts, each after the one before.
func inOrder(t *testing.T, what, src string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		_, rest, found := strings.Cut(src, part)
		if !found {
			t.Errorf("%s does not have %s after what comes before it", what, part)
			return
		}
		src = rest
	}
}

// A code is typed once: a page that moves to the computer's name would lose it,
// so the name is asked before the button is there.
func TestTypedCodeOnce(t *testing.T) {
	page, pairing := readFile(t, "phone/pair.js"), readFile(t, "extra/start.js")
	inOrder(t, "openStart", jsBody(t, page, "export function openStart(how, taken = again) {"),
		"import('/s/extra/start.js')", "m.start(how, taken)")
	inOrder(t, "start", jsBody(t, pairing, "export async function start(how, take) {"), "taken = take;", "showStart(true);")
	inOrder(t, "showStart", jsBody(t, pairing, "function showStart(ask) {"), "if (ask) offerCode(taken, words);")
	inOrder(t, "offerCode", jsBody(t, pairing, "export async function offerCode(take, words) {"),
		"await ping('', 3000)", "if (await toName(first, '')) return;", "catch", "typing()")
	// A typed code has no hash to take along, so pair() does not move with it.
	inOrder(t, "typed", jsBody(t, pairing, "async function typed(id, secret) {"), "await pair(id, secret)")
	inOrder(t, "showCode", jsBody(t, pairing, "async function showCode(why) {"), "m.codeForm(typed)", "strip();", "show(")
	if !strings.Contains(pairing, "if (location.hash && await toName(first, location.hash, stop.signal)) return null;") {
		t.Error("pair does not stay where the code was typed")
	}
	if n := strings.Count(pairing, "extra/code.js"); n != 1 || strings.Contains(page, "code.js") {
		t.Errorf("start.js loads code.js %d times, want once and pair.js never", n)
	}
}

// The deck of a typed code starts as that of a picture: loadDevice has waited for
// it. Only where nobody waits does the page start again.
func TestTypedCodeStartsWithoutLoad(t *testing.T) {
	page, pairing := readFile(t, "phone/pair.js"), readFile(t, "extra/start.js")
	load := jsBody(t, page, "export async function loadDevice() {")
	inOrder(t, "loadDevice", load, "new Promise(", "openStart('new', resolve)")
	if strings.Contains(load, "history.go") || strings.Contains(load, "again") {
		t.Error("loadDevice loads the page again")
	}
	inOrder(t, "offerCode", jsBody(t, pairing, "export async function offerCode(take, words) {"), "taken = take;", "showCode()")
	inOrder(t, "typed", jsBody(t, pairing, "async function typed(id, secret) {"),
		"await pair(id, secret)", "if (made) taken(made);")
	if n := strings.Count(page, "history.go("); n != 1 || strings.Contains(pairing, "history.go(") {
		t.Errorf("the page is loaded again in %d places of pair.js, want one and none in start.js", n)
	}
}

// For the picture's way the page asks as before, and takes the secret along when
// it moves to the computer's name.
func TestPictureAsBefore(t *testing.T) {
	page := readFile(t, "extra/start.js")
	// A picture's link goes to pairing with what it carries.
	inOrder(t, "loadDevice", jsBody(t, readFile(t, "phone/pair.js"), "export async function loadDevice() {"),
		"mode === 'p'", "paint('Connecting to your computer');", "import('/s/extra/start.js')", "m.pair(id, secret)",
		"paint(NETWORK);")
	inOrder(t, "pair", jsBody(t, page, "export async function pair(pairId, secret) {"),
		"ping('', 10000", "view.found(local);", "await toName(first, location.hash, stop.signal)) return null;",
		"fetch('/api/pair'", "limit(10000, stop.signal)")
	inOrder(t, "toName", jsBody(t, page, "async function toName({ local, inst }, hash, stop) {"),
		"location.hostname.toLowerCase()", "ping(origin, 1500, stop)", "ping(origin, 1500, stop)",
		"location.replace(`${origin}/${hash}`)", "return true;", "return false;")
}
