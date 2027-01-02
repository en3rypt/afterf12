package web

import (
	"regexp"
	"strings"
	"testing"
)

const (
	q6More  = "extra/more.js"
	q6After = "extra/after.js"
	q6Sheet = "extra/answer.css"
)

// q6Code is a script without its comment lines.
func q6Code(t *testing.T, name string) string {
	t.Helper()
	return regexp.MustCompile(`(?m)^\s*//.*$|\s//\s.*$`).ReplaceAllString(readFile(t, name), "")
}

// q6Body is the body of a function that stands indented by two spaces.
func q6Body(t *testing.T, src, name string) string {
	t.Helper()
	_, rest, found := strings.Cut(src, "\n  function "+name+"(")
	body, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatalf("no function %s", name)
	}
	return body
}

func q6Count(src, pattern string) int {
	return len(regexp.MustCompile(pattern).FindAllString(src, -1))
}

// An answer is sent once, through parts.send, never by a path of its own, and
// only from a tap or a hold.
func TestRule173More(t *testing.T) {
	more, after := q6Code(t, q6More), q6Code(t, q6After)
	own := regexp.MustCompile(`tools\.(act|get|settle|press)\b|\bact\(|\bsettle\(|\bfetch\(|XMLHttpRequest|sendBeacon|WebSocket|/api/|net\.js`)
	for name, src := range map[string]string{q6More: more, q6After: after} {
		if found := own.FindString(src); found != "" {
			t.Errorf("%s has %q: everything leaves through parts.send", name, found)
		}
	}
	if n := q6Count(more, `parts\.send\b`); n != 1 {
		t.Errorf("more.js names parts.send %d times, want once", n)
	}
	inOrder(t, "send", more, "async function send(decision, more) {", "const sent = parts.send(decision, more);")
	inOrder(t, "without a reason", more,
		"button('fr-b', 'Keep planning', { onTap: () => send('deny') })",
		"button('no', 'Deny without a reason', { onTap: () => send('deny') })")
	inOrder(t, "a reason", more, "const node = row(", "onTap: async () => {",
		"const refused = await send('deny', { reasonId: id });", "if (refused?.code !== 'notfound') {",
		"node.querySelector('.what').textContent = refused.message;", "draw();", "}, SAID);")
	inOrder(t, "one rule", more, "parts.big(", "hold: true,", "act: () => send('always', { held: true, suggestion: rule.index }),")
	inOrder(t, "several rules", more, "holdButton('an-rule', words, () => {", "if (whole(node)) held('always', { suggestion: rule.index });")
	// These and no other: send is declared, hands on, and is used by held, by two
	// taps without a reason, by a reason and by the large button.
	if n := q6Count(more, `\bsend\(`); n != 7 {
		t.Errorf("send( stands %d times in more.js, want 7", n)
	}
	if n := q6Count(more, `\bheld\(`); n != 2 {
		t.Errorf("held( stands %d times in more.js, want 2", n)
	}
	// Nothing that runs without a touch sends.
	for _, name := range []string{"paint", "deny", "one", "several"} {
		body := q6Body(t, more, name)
		for _, late := range regexp.MustCompile(`(?s)(setTimeout|setInterval|requestAnimationFrame|new MutationObserver)\(.*?\}(, \d+)?\);`).FindAllString(body, -1) {
			if regexp.MustCompile(`\b(send|held)\(`).MatchString(late) {
				t.Errorf("%s sends by itself: %s", name, late)
			}
		}
	}
	_, ending, found := strings.Cut(more, "\n  const { title, draw } =")
	if !found || regexp.MustCompile(`\b(send|held)\b`).MatchString(ending) {
		t.Error("mounting, update or destroy sends")
	}
}

// "Deny and stop" needs its hold: nothing else interrupts.
func TestQ6StopNeedsHold(t *testing.T) {
	src := q6Code(t, q6More)
	if n := q6Count(src, `interrupt`); n != 1 {
		t.Errorf("more.js says interrupt %d times, want once", n)
	}
	inOrder(t, "stop", src, "if (item.stop) {", "`Deny and stop ${name}`",
		"stop = holdButton('fr-b fr-red', label, () => held('deny', { interrupt: true }));")
	inOrder(t, "a hold says so", src, "const held = (decision, more) => {", "send(decision, { held: true, ...more });")
}

// The page of what happened stays until a touch, and never opens the next
// request by itself.
func TestQ6StaysUntilTouch(t *testing.T) {
	src := q6Code(t, q6After)
	if n := q6Count(src, `\bturn\(`); n != 1 {
		t.Errorf("after.js turns in %d places, want 1", n)
	}
	inOrder(t, "the next one", src, "button('fr-need fr-grow an-read fr-big', 'Read the next one', { onTap: () => turn(other.id) })")
	if n := q6Count(src, `tools\.close\w*\(`); n != 1 {
		t.Errorf("after.js closes in %d places, want 1", n)
	}
	inOrder(t, "the deck", src, "button(kind, 'Back to the deck', { onTap: () => tools.closePages() })")
	if found := regexp.MustCompile(`setTimeout|tools\.(open\w*|back|step)\b|\.click\(`).FindString(src); found != "" {
		t.Errorf("after.js has %q", found)
	}
	// The one clock only keeps the column up to date.
	if n := q6Count(src, `setInterval\(`); n != 1 || !strings.Contains(src, "setInterval(update, 500)") {
		t.Error("after.js has another clock than the one of update")
	}
	inOrder(t, "destroy", src, "destroy() {", "clearInterval(tick);")
}

// When the outcome is not known the page offers nothing that sends: the page of
// what happened never does, and the second page of an answer is flat while the
// request's page takes no answer.
func TestQ6NothingToSend(t *testing.T) {
	after := q6Code(t, q6After)
	if found := regexp.MustCompile(`\bparts\b|\bsend\b|\bheld\b|holdButton`).FindString(after); found != "" {
		t.Errorf("after.js has %q", found)
	}
	inOrder(t, "not known", after, "default:", "'No longer waiting', [NOTHING]")
	more := q6Code(t, q6More)
	inOrder(t, "paint", q6Body(t, more, "paint"), "const free = parts.free();", "for (const control of sending)",
		"const flat = !free", "control.disabled = flat;", "const next = parts.note();", "sheet.prepend(note)")
	for _, control := range []string{"sending.add(without);", "sending.add(stop);", "sending.add(node);"} {
		if !strings.Contains(more, control) {
			t.Errorf("more.js has no %s", control)
		}
	}
}

// A rule is offered only when it can be read whole, and is called the exact
// command only when it is the command that was read.
func TestQ6Rules(t *testing.T) {
	src := q6Code(t, q6More)
	inOrder(t, "a cut rule", src, "const rules = item.truncated || item.cut?.includes('rule') ? [] : item.always;",
		"'The rule is too long to show whole.'")
	inOrder(t, "exact", src, "const exact = item.bodyKind === 'command' && label === item.body;",
		"if (exact) under = ['Exactly this command'];")
	// One rule: shut until its end was on the screen.
	inOrder(t, "the gate", q6Body(t, src, "one"), "let read = false;", "gate: true,", "read = true;",
		"parts.big(() => (read ? {", "'Read to the end first'", "shut: true,")
	// Several: partly out of sight, a finger or a key starts nothing.
	inOrder(t, "whole", q6Body(t, src, "several"), "const whole = (node) => {", "['pointerdown', 'click']",
		"if (!node || whole(node)) return;", "e.stopPropagation();", "node.scrollIntoView({ block: 'nearest' });", "}, true);")
}

// The words of the design's page of what happened.
func TestQ6Words(t *testing.T) {
	src := readFile(t, q6After)
	for _, words := range []string{
		"'Approved'", "'Denied'", "'Denied, with your reason'", "'Denied and stopped'", "'Sent back'", "'Answer sent'",
		"'Sent to the computer'", "'Answered at the computer'", "'Answered on another phone'", "'The time is up'",
		"'The session ended'", "'Skipped'", "'This phone may not answer any more'", "'No longer waiting'",
		"'Nothing was sent from this phone.'", "'It asks there now. Nothing was decided.'",
		"'The computer asks now. Nothing was decided.'", "'Its request is gone.'", "'That was changed on '",
		"'Nothing else waits'", "'Answer at the computer'", "'Read the next one'", "'Back to the deck'",
		"goes on without it. It may ask again.", "has stopped. You go on at the computer.", "keeps planning.",
		"goes on without an answer.", "starts to work.", "goes on.", "' It won\\'t ask for this again in this session.'",
	} {
		if !strings.Contains(src, words) {
			t.Errorf("after.js has no %s", words)
		}
	}
}

// The stylesheet of the two pages keeps the rules of the frame.
func TestQ6Sheet(t *testing.T) {
	pageSheet(t, q6Sheet)
}

// Without a connection nobody knows when a request goes to the computer: no
// time counts down, neither for the next one nor on the list.
func TestNoCountdownWhileAway(t *testing.T) {
	inOrder(t, "the next one", q6Code(t, q6After),
		"time.parentElement.style.setProperty('visibility', tools.data().link === 'on' ? '' : 'hidden');")
	inOrder(t, "the list", readFile(t, "extra/waiting.js"), "function tick() {",
		"const known = tools.data().link === 'on';", "it.time.style.setProperty('visibility', known ? '' : 'hidden');")
}

// Beside the reasons stands what is denied in words of a person: a plan by its
// first line, a change by its files, and the next request by its short title.
func TestQ6WhatIsDenied(t *testing.T) {
	inOrder(t, "denying", q6Code(t, q6More), "function denying(item) {", "if (item.kind === 'plan')",
		".replace(/^#{1,6} /, '')", "if (item.bodyKind !== 'diff') return item.body;", "line.startsWith('@ ')",
		"el('bdi', {}, denying(item))")
	inOrder(t, "next", q6Code(t, q6After), "el('bdi', {}, headed(other.title))")
}
