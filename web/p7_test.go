package web

import (
	"regexp"
	"strings"
	"testing"
)

func TestStartSheet(t *testing.T) {
	pageSheet(t, "extra/start.css")
}

// The page of a phone that is not paired, with the words of the design.
func TestStartPage(t *testing.T) {
	src := readFile(t, "extra/start.js")
	inOrder(t, "showStart", jsBody(t, src, "function showStart(ask) {"),
		"'Scan the code on the computer'",
		"`Click the ${product} icon near the clock.`", "`No icon? Open ${product} again on the computer.`",
		"'Choose Connect a phone.'",
		"'Open this phone\\'s camera and point it at the code.'", "'It works for two minutes and for one phone.'",
		"'Type the code'", "'26 letters and digits. On the computer: No camera?, beside the picture.'",
		// Only a connection that is not encrypted is warned of.
		"!SECURE && note('warn', 'Wi-Fi is not encrypted. Use it only on a network you trust.')",
		"new: 'This phone is not paired yet'", "removed: 'This phone was removed on the computer'",
		"left: 'This phone is disconnected'", "'No camera?'")
}

// Each line of the pairing page is ticked when it is done, and "Stop" ends it:
// nothing more is sent.
func TestPairingPage(t *testing.T) {
	src := readFile(t, "extra/start.js")
	shown := jsBody(t, src, "function showPairing(stop) {")
	inOrder(t, "showPairing", shown,
		"'Connecting to the computer'", "line(find, 'Find the computer', 'now')", "'Check the code'", "'Open your deck'",
		"'This takes longer than usual. Stay on the same Wi-Fi as the computer.'",
		"'Stop'", "stop.abort();", "strip();", "showStart();",
		"'This phone'", "deviceName()", "'Connection'", "'Private, encrypted' : 'Wi-Fi, not encrypted'",
		"}, SLOW);", "found(local) {", "'Connecting to '", "'done'", "line(check, 'Check the code', 'now')")
	if !strings.Contains(src, "const SLOW = 5000;") {
		t.Error("the page does not say after 5 s that it takes long")
	}
	// Every request of a pairing ends with "Stop", and none is begun after it.
	pairing := jsBody(t, src, "export async function pair(pairId, secret, hash = '') {")
	for _, want := range []string{
		"ping('', 10000, stop.signal)", "toName(first, hash, stop.signal)",
	} {
		if !strings.Contains(pairing, want) {
			t.Errorf("pair does not have %q", want)
		}
	}
	// "Stop" before the code has left sends nothing. Once it has left, its answer is heard to the end, and the
	// computer is told to forget the phone it may have stored.
	inOrder(t, "stopped before", pairing, "if (stop.signal.aborted) return null;", "sent = true;", "fetch('/api/pair'",
		"signal: limit(10000),", "if (stop.signal.aborted) {", "await forget(", "return null;", "save(device);",
		"} catch (error) {", "if (stop.signal.aborted) {", "if (sent) await forget(null, offset);")
	inOrder(t, "forget", jsBody(t, src, "async function forget(device, offset) {"),
		"'/api/unpair'", ".ok) return;", "'The computer may still list this phone. Remove it there, under Phones.'")
	inOrder(t, "limit", jsBody(t, src, "function limit(ms, stop) {"),
		"AbortSignal.timeout(ms)", "if (signal.aborted) both.abort();", "addEventListener('abort'")
	inOrder(t, "toName", jsBody(t, src, "async function toName({ local, inst }, hash, stop) {"),
		"!stop?.aborted", "location.replace(")
}

// What the computer answers decides which page says what helps. Why a code was
// refused is shown on the computer only (rule 143).
func TestPairFailedPages(t *testing.T) {
	src := readFile(t, "extra/start.js")
	inOrder(t, "turnedAway", jsBody(t, src, "async function turnedAway(res, other) {"),
		"{ 403: 'refused', 429: 'many' }[res.status] ?? other")
	inOrder(t, "pair", jsBody(t, src, "export async function pair(pairId, secret, hash = '') {"),
		"turnedAway(res, res.status < 500 ? 'code' : 'server')", "error.why ?? 'away'",
		// A phone that the computer has removed is not told that it is paired: the computer is asked.
		"if (why === 'code' && paired() && !await holds(offset)) from = 'removed';",
		// A typed code that was refused, or never arrived, is said at its field.
		"!hash && (why === 'code' || why === 'away')", "await showCode(why);", "showFailed(")
	inOrder(t, "holds", jsBody(t, src, "async function holds(offset) {"),
		"const device = stored();", "'/api/outcome'", "offset)).ok;", "catch {", "return false;")
	inOrder(t, "showFailed", jsBody(t, src, "function showFailed(why, cause, local, retry) {"),
		"cause === 'address'",
		"'The computer refused this phone', 'It doesn\\'t answer at this address.', 'Scan the code on the computer again.'",
		"'It accepts only phones on its own network.'", "'Join the Wi-Fi the computer is on. Then try again.'",
		"'Too many tries', 'The computer takes no more codes for a minute.', 'Wait, then click Show a new code on the computer.'",
		"'The computer couldn\\'t pair this phone', '', 'Try again with a new code.'",
		"why === 'code' && known",
		"'This code doesn\\'t work any more', 'This phone is paired already. Nothing is lost.'", "'Open the deck'",
		"'This code doesn\\'t work any more', 'A code works for a few minutes and for one phone.'",
		"'Click Show a new code on the computer, then scan it.'",
		"TAILNET", "'This address works only with Tailscale.'",
		"'Turn Tailscale on, on this phone and on the computer.'",
		"`Nothing answered at ${location.hostname}.`",
		"'Join the same Wi-Fi.'", "'Not mobile data, not a guest network.'",
		"'Wake the computer.'", "'A sleeping computer doesn\\'t answer.'",
		"`Allow ${product} in its firewall.`", "'The computer may have asked once.'",
		"'Pairing stopped'")
	quoted := regexp.MustCompile("'(?:[^'\\\\\n]|\\\\.)*'|\"(?:[^\"\\\\\n]|\\\\.)*\"|`[^`]*`")
	for _, name := range []string{"extra/start.js", "extra/code.js", "phone/pair.js"} {
		for _, said := range quoted.FindAllString(readFile(t, name), -1) {
			if found := regexp.MustCompile(`(?i)\b(used|ran out|run out|expired)\b`).FindString(said); found != "" {
				t.Errorf("%s says why a code was refused: %s", name, said)
			}
		}
	}
}

// A refused or failed pairing never ends the pairing a phone has, and "Pair
// again" stays on this address, where that pairing is stored (rule 182).
func TestPairAgainKeeps(t *testing.T) {
	pair, start := readFile(t, "phone/pair.js"), readFile(t, "extra/start.js")
	code := readFile(t, "extra/code.js")
	for name, src := range map[string]string{"pair.js": pair, "start.js": start, "code.js": code} {
		if strings.Contains(src, "'deck.device', null") || strings.Contains(src, "removeItem('deck") {
			t.Errorf("%s ends a pairing", name)
		}
	}
	// What is stored is what a pairing that was answered brought.
	inOrder(t, "pair", jsBody(t, start, "export async function pair(pairId, secret, hash = '') {"),
		"if (!res.ok) {", "throw await turnedAway(", "await res.json()", "save(device);", "} catch (error) {")
	if n := strings.Count(start, "save("); n != 1 {
		t.Errorf("start.js stores a device in %d places, want one", n)
	}
	inOrder(t, "save", jsBody(t, pair, "export function save(device) {"),
		"keep(device);", "sessionStorage.setItem('deck.new', '1')")
	// Once the new pairing is stored, the one it replaces is ended on the computer with its own key, once, and nothing
	// is said of a failure. Nothing else ends it.
	inOrder(t, "the former pairing", jsBody(t, start, "export async function pair(pairId, secret, hash = '') {"),
		"const former = stored();", "save(device);", "await endFormer(former, made.inst, offset);", "close();",
		"} catch (error) {")
	end := jsBody(t, start, "async function endFormer(former, inst, offset) {")
	inOrder(t, "endFormer", end, "if (!former || (former.inst && former.inst !== inst)) return;",
		"b64uDecode(former.key)", "'/api/unpair'", "catch {")
	if strings.Contains(end, "note(") || strings.Count(start, "endFormer(") != 2 {
		t.Error("the former pairing is ended in more than one place, or a failure of it is said")
	}
	// A device that came in the address was paired before: no first minute. It does not undo a pairing that was made
	// since, in the app that the icon opens.
	inOrder(t, "loadDevice", jsBody(t, pair, "export async function loadDevice() {"),
		"mode === 'd'", "if (!stored()) keep({ id, key: secret });")
	// Only the first page of the way in asks the computer's name, and "Pair
	// again" goes straight to the code.
	inOrder(t, "start", jsBody(t, start, "export async function start(how, take) {"),
		"if (how === 'again') await showCode();", "else showStart(true);")
	if n := strings.Count(start, "offerCode("); n != 2 {
		t.Errorf("start.js asks the name in %d places, want only showStart(true)", n-1)
	}
	inOrder(t, "toDeck", jsBody(t, start, "function toDeck() {"), "strip();", "again();")
}

// Nothing of a typed code is written to storage, a log or the address: code.js
// has none of the words (TestTypedCode), and what it hands on is only paired with.
func TestTypedCodeKeptNowhere(t *testing.T) {
	start := readFile(t, "extra/start.js")
	for _, found := range regexp.MustCompile(`\b(localStorage|sessionStorage|indexedDB|cookie|console|sendBeacon)\b|store\.set\(`).FindAllString(start, -1) {
		t.Errorf("start.js has %q", found)
	}
	inOrder(t, "typed", jsBody(t, start, "async function typed(id, secret) {"), "await pair(id, secret)")
	inOrder(t, "showCode", jsBody(t, start, "async function showCode(why) {"), "m.codeForm(typed)", "strip();")
	// The secret goes only into the signature and the key.
	pairing := jsBody(t, start, "export async function pair(pairId, secret, hash = '') {")
	inOrder(t, "pair", pairing, "const S = b64uDecode(secret);", "JSON.stringify({ pairId, name: deviceName() })")
	if n := len(regexp.MustCompile(`\bsecret\b`).FindAllString(pairing, -1)); n != 2 {
		t.Errorf("pair names the secret %d times, want the decoding and the retry", n)
	}
}

// Nothing of a pairing stays in the address or the history once the page has it: the address is replaced as soon as it
// is read, before anything is asked, and a pairing that "Add to the home screen" put there goes with its entry.
func TestAddressTaken(t *testing.T) {
	load := jsBody(t, readFile(t, "phone/pair.js"), "export async function loadDevice() {")
	inOrder(t, "loadDevice", load, "const { hash } = location;", "if (mode) strip();", "mode === 'd'", "mode === 'p'")
	for _, before := range []string{"import(", "fetch(", "await "} {
		if first, _, _ := strings.Cut(load, "if (mode) strip();"); strings.Contains(first, before) {
			t.Errorf("loadDevice does %q before the address is clean", before)
		}
	}
	app := readFile(t, "phone/app.js")
	inOrder(t, "popstate", part(t, "popstate", app, "addEventListener('popstate', () => {", "\n  });\n"),
		"if (depth > entries.length) {", "goBack(depth - entries.length);", "return;", "scrub ||= layer.secret;",
		"if (scrub) {", "history.pushState({ depth: entries.length + 1 }, '', location.pathname + location.search);", "goBack(1);")
	inOrder(t, "fill", app, "const clean = !location.hash;", "module.mount(box, layer.tools, layer.args);",
		"layer.secret = clean && !!location.hash;")
	// A phone that is removed while that page is open goes back past its entry.
	inOrder(t, "leave", jsBody(t, app, "function start(device) {"),
		"function leave(how) {", "scrub ||= layer.secret;", "if (scrub && !going) goBack(back);", "openStart(how);")
}
