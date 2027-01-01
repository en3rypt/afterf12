package web

import (
	"strings"
	"testing"
)

// The card takes the first thing that fits, so the order in which it asks is the
// order of what wins, and what gave way comes back once the other is gone.
func TestCardOrder(t *testing.T) {
	card := readFile(t, "shared/card.js")
	of := jsBody(t, card, "export function cardOf(data, {\n  can, now, lasted, seen,\n}) {")
	inOrder(t, "cardOf", of,
		"kind: 'request'", "return { kind: data.refused", "return { kind: link,", "kind: 'connecting'", "kind: 'back'",
		"told(data, now, seen)", "kind: 'elsewhere'", "kind: 'news'", "kind: 'waits'", "kind: 'calm'")
	inOrder(t, "told", jsBody(t, card, "function told(data, now, seen) {"),
		"kind: 'old'", "kind: 'step'", "kind: 'view'", "kind: 'changed'", "kind: 'encrypt'", "kind: 'ends'")
	// Only these two refusals have a card; the others read as a lost connection.
	if !strings.Contains(of, "if (data.refused === 'full' || data.refused === 'network') return") {
		t.Error("another refusal has a card of its own")
	}
	// A card that was put away stays away: each of these asks what was seen.
	for _, want := range []string{"seen('view') !== device.id", "seen('changed')", "seen('encrypt') !== String(state.setup)",
		"seen('ends') !== key"} {
		if !strings.Contains(card, want) {
			t.Errorf("card.js does not have %q", want)
		}
	}
}

// A button of a card puts something away, loads the page or asks again. None of
// them sends a press or opens a request, and the page is loaded again only by a
// tap.
func TestCardButtons(t *testing.T) {
	card := readFile(t, "shared/card.js")
	acts := part(t, "the buttons", card, "\n  const ACTS = {\n", "\n  };\n")
	for _, never := range []string{"openApproval", "press(", "openSession"} {
		if strings.Contains(acts, never) {
			t.Errorf("a button of a card calls %s", never)
		}
	}
	if !strings.Contains(acts, "old: () => [() => location.reload()],") || strings.Count(card, "location.reload") != 1 {
		t.Error("the page is loaded again by something else than its button")
	}
	inOrder(t, "wire", card, "else if (ACTS[view.kind]) {", "press(buttons[i], onTap, false)",
		"addEventListener('click', (e) => { if (tools.deaf()) e.preventDefault(); });")
}

// The last request stands on the card of a phone that may answer, and no other.
// One that also waits at the computer counts no time down.
func TestCardLast(t *testing.T) {
	card := readFile(t, "shared/card.js")
	inOrder(t, "cardOf", card, "if (!can('approve')) return { kind: 'calm', blind: true };",
		"const { last } = data.approvals;")
	for _, want := range []string{
		"const WHERE = { here: 'on this phone', phone: 'on another phone', computer: 'at the computer' };",
		"choice === 'handed' ? 'went to the computer'",
		"'This phone may not read or answer requests.'",
		"!view.both && el('time')", "!view.both && el('div', { class: 'strip' }, el('i'))",
		"if (view.kind !== 'request' || view.both) return;",
	} {
		if !strings.Contains(card, want) {
			t.Errorf("card.js does not have %q", want)
		}
	}
	// The title on the card is the short one; the rest is read on the request.
	inOrder(t, "headed", card, "export const headed = (title) => {", "const [what] = title.split(', ');", "SHORT[what]")
	if !strings.Contains(card, "export function asks(item) {") {
		t.Error("card.js does not give asks to other pages")
	}
}

// With requests waiting, the Approvals key has the arrow and opens the list of
// them; a session with several says how many.
func TestApprovalsKey(t *testing.T) {
	deck := readFile(t, "phone/deck.js")
	for _, want := range []string{
		"case 'claude.approvals': return { onTap: () => items().length && openPage('waiting') };",
		"`${n} ${n === 1 ? 'waits' : 'wait'}`, opens: true,",
		"const several = theirs.length > 1 && `${theirs.length} requests`;",
	} {
		if !strings.Contains(deck, want) {
			t.Errorf("deck.js does not have %q", want)
		}
	}
}

// "New session" takes only the last place of the sessions, only while it is free,
// and only for a phone that can start one that was prepared.
func TestNewSessionKey(t *testing.T) {
	deck := readFile(t, "phone/deck.js")
	for _, want := range []string{
		"const startable = () => can('sessions') && !!data.layout.starts?.length;",
		"last: page.n === count - 1 && i === TILES.length - 1,",
		"if (!session && record.last && startable()) holds = 'new';",
	} {
		if !strings.Contains(deck, want) {
			t.Errorf("deck.js does not have %q", want)
		}
	}
	// What replaces it under a finger takes no touch for a moment.
	inOrder(t, "patchTile", deck, "function patchTile(record) {",
		"if (record.holds && (record.holds === 'new' || holds === 'new')) hush();", "record.node.replaceWith(node);")
	// It opens a page and starts nothing.
	inOrder(t, "newNode", deck, "function newNode() {", "touch(node, () => openPage('starts'));")
}

// A page that presses a key sends once, and the key says what became of it.
func TestPagePress(t *testing.T) {
	deck := readFile(t, "phone/deck.js")
	pressFor := part(t, "pressFor", deck, "\n  async function pressFor(of, held) {\n", "\n  }\n")
	if n := strings.Count(pressFor, "press(key.id, held)"); n != 1 {
		t.Errorf("a page's press is sent in %d places, want one", n)
	}
	inOrder(t, "pressFor", pressFor, "return await attempt(key,", "answered(key, answer)", "throw error;")
	attempt := part(t, "attempt", deck, "\n  async function attempt(key, call, done) {\n", "\n  }\n")
	if n := strings.Count(attempt, "await call()"); n != 1 {
		t.Errorf("a press is sent %d times, want once", n)
	}
}
