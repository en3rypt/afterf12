package web

import (
	"regexp"
	"strings"
	"testing"
)

const (
	p1File  = "extra/session.js"
	p1Sheet = "extra/sessions.css"
)

// p1Code is session.js without its comment lines.
func p1Code(t *testing.T) string {
	t.Helper()
	return regexp.MustCompile(`(?m)^\s*//.*$|\s//\s.*$`).ReplaceAllString(readFile(t, p1File), "")
}

// p1Body is the body of a function inside mount.
func p1Body(t *testing.T, src, name string) string {
	t.Helper()
	_, rest, found := strings.Cut(src, "function "+name+"(")
	body, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatalf("session.js has no function %s", name)
	}
	return body
}

// "Stop the session" says what it stops, needs a hold, and leaves from the hold
// and from nowhere else.
func TestStopNeedsHold(t *testing.T) {
	src := p1Code(t)
	stop := p1Body(t, src, "stopButton")
	inOrder(t, "stopButton", stop,
		"holdButton('fr-b fr-act fr-red', 'Stop the session', () => {",
		"if (!session.canStop || session.stopping) return;",
		"tools.buzz('hold');",
		"send('stop', node, '', true);",
		"{ icon: 'stop', net: true }")
	if n := strings.Count(src, "send('stop'"); n != 1 {
		t.Errorf("a stop is sent from %d places, want one", n)
	}
	if !strings.Contains(stop, "'Stops at the next step'") {
		t.Error("a session that stops does not say so")
	}
	// While it stops, and on a phone that may not, there is nothing to hold.
	if n := strings.Count(src, "holdButton("); n != 1 {
		t.Errorf("session.js makes %d buttons with a hold, want one", n)
	}
}

// One touch sends once, and nothing is sent again by itself.
func TestSessionSendsOnce(t *testing.T) {
	src := p1Code(t)
	inOrder(t, "send", p1Body(t, src, "send"), "if (busy.has(op)) return;", "busy.add(op);",
		"await tools.act('/api/session', { sessionId: id, op, held });", "busy.delete(op);")
	if n := strings.Count(src, "tools.act("); n != 2 { // a press, and "seen"
		t.Errorf("session.js sends from %d places, want 2", n)
	}
	// A finished session is said to be seen once, when it is first found.
	inOrder(t, "paint", p1Body(t, src, "paint"), "const first = !session;",
		"if (first && found.status === 'done' && tools.can('sessions')) {", "op: 'ack'")
}

// A control that can't be used is flat and says why. Only the pull request's
// button is left out, where there is none.
func TestSessionCannot(t *testing.T) {
	src := p1Code(t)
	inOrder(t, "flat", part(t, "flat", src, "\nfunction flat(", "\n}\n"), "fr-dim", "small: why", "'se-why'", "node.disabled = true;")
	controls := p1Body(t, src, "controls")
	inOrder(t, "controls", controls,
		"if (!read) why = NOT_ALLOWED;", "else if (!SECURE) why = 'Needs a private connection';",
		"flat('fr-b fr-act', 'Conversation', why, 'talk')",
		"'Copies it, to paste there'", "flat('fr-b fr-act', 'Send a prompt', NOT_ALLOWED, 'send')",
		"flat('fr-b fr-act', 'Bring to the front', NOT_ALLOWED, 'front')",
		"if (pr) {", "flat('fr-b fr-act', 'Pull request', NOT_ALLOWED, 'opens')")
	inOrder(t, "stopButton", p1Body(t, src, "stopButton"), "flat('fr-b fr-act se-wide', 'Stop the session', NOT_ALLOWED, 'stop')")
	for _, want := range []string{
		"const NOT_ALLOWED = 'Not allowed on this phone';",
		"const copies = !session.canFollow;",
		"'Codex can be stopped only at the computer.'",
		// One element holds the sentence, so that the name and the full stop stay in it.
		"el('div', {}, 'This phone may only look. To stop or answer a session, change it on the computer: Phones, then '",
		"if (!keys && !sessions && !read && !theirs.length) {",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("session.js does not have %q", want)
		}
	}
}

// Why something failed, and why something can't be done, is in sight in every
// window.
func TestSessionFailureShown(t *testing.T) {
	src := p1Code(t)
	inOrder(t, "send", p1Body(t, src, "send"), "catch (error) {", "outcome(node, error.message, { bad: true });")
	var hides int
	for _, rule := range sheetRules(t, p1Sheet) {
		for _, decl := range rule.decls {
			if decl[0] != "display" || decl[1] != "none" || !strings.Contains(rule.selector, "small") {
				continue
			}
			hides++
			// The words of "done" give way to what was done; a failure takes that mark off first.
			if !strings.Contains(rule.selector, ".se-did") && !strings.Contains(rule.selector, ":not(.fr-bad, .se-why)") {
				t.Errorf("sessions.css: %q can hide why", rule.selector)
			}
		}
	}
	if hides == 0 {
		t.Error("sessions.css hides no small line: this test no longer looks at anything")
	}
	inOrder(t, "send", p1Body(t, src, "send"), "unsaid(node);", "outcome(node, error.message")
}

// What is listed as allowed is what was allowed for this session.
func TestSessionAllowed(t *testing.T) {
	src := p1Code(t)
	inOrder(t, "paint", p1Body(t, src, "paint"), "const may = tools.can('approve');",
		"const rules = may ? (data.approvals.allowed ?? []).filter((rule) => rule.session === id) : [];",
		"fill(facts, factsOf(rules));")
	inOrder(t, "factsOf", p1Body(t, src, "factsOf"), "row('Allowed'", "el('bdi', {}, label)", "'until this session ends'")
	if !strings.Contains(src, "note('ask', 'To take it back, end the session at the computer.')") {
		t.Error("the page does not say how a rule is taken back")
	}
}

// A request is opened by a touch on its button, and by nothing else.
func TestSessionRequestByTouch(t *testing.T) {
	src := p1Code(t)
	if n := strings.Count(src, "openApproval"); n != 1 {
		t.Errorf("session.js opens a request in %d places, want one", n)
	}
	inOrder(t, "requestButton", p1Body(t, src, "requestButton"), "'Read the request', {",
		"onTap: () => tools.openApproval(first.id),")
	if found := regexp.MustCompile(`\.click\(|tools\.open\('request'`).FindString(src); found != "" {
		t.Errorf("session.js has %q", found)
	}
}

// The words for a fact that is missing, each one the program can give.
func TestSessionMissing(t *testing.T) {
	src := readFile(t, p1File)
	for _, want := range []string{
		"off: 'Not read. Git status is off on the computer.',",
		"none: 'No Git in this folder',",
		"many: 'Not read. Too many folders are open.',",
		"off: 'Not read. GitHub is off on the computer.',",
		"tool: 'Not read. The GitHub tool is missing on the computer.',",
		"signedout: 'Not read. GitHub is signed out on the computer.',",
		`failed: 'Not read. GitHub didn\'t answer.',`,
		"elsewhere: 'Not on GitHub',",
		"wait: 'Not read yet',",
		"none: 'None yet',",
		"'This session is no longer listed'",
		"'It ended, or was silent for too long.'",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("session.js does not have %q", want)
		}
	}
}

// Opening a finished session makes it idle; its page goes on saying "Done" and
// since when, until the session does something again.
func TestSessionStaysDone(t *testing.T) {
	src := p1Code(t)
	inOrder(t, "paint", p1Body(t, src, "paint"), "session = found;", "if (found.status === 'done') finished = found.since ?? 0;",
		"else if (found.status !== 'idle') finished = null;")
	inOrder(t, "headOf", p1Body(t, src, "headOf"), "const seen = session.status === 'idle' && finished !== null;",
		"const status = seen ? 'done' : session.status;", "const since = seen ? finished : session.since;", "HEADS[status]", "}[status]?.();")
}

// The stop that was sent is read out: its button is replaced by one that cannot
// be used, which says nothing by itself.
func TestSessionStopReadOut(t *testing.T) {
	inOrder(t, "send", p1Body(t, p1Code(t), "send"), "await tools.act(", "if (done) said(node, done);",
		"else frame.node.querySelector(':scope > .fr-sr').textContent = 'Stops at the next step';", "catch (error) {")
}

// A keyboard whose button was taken away stands on the title, not nowhere.
func TestSessionKeepsPlace(t *testing.T) {
	inOrder(t, "paint", p1Body(t, p1Code(t), "paint"), "const held = side.contains(document.activeElement);",
		"arrange(side, controls(theirs))", "if (held && !side.contains(document.activeElement)) frame.node.querySelector('.ctx > h1')?.focus();")
}

// A name of a person, a title and the name of a check get into the page as text
// only, each in its own bdi.
func TestRule174Session(t *testing.T) {
	src := p1Code(t)
	other := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacent|createElement|DOMParser|dataset|srcdoc|` +
		`setAttribute|toggleAttribute|\.(href|src|title|style|id|on[a-z]+)\s*=[^=]`)
	if found := other.FindString(src); found != "" {
		t.Errorf("session.js has %q", found)
	}
	for _, want := range []string{
		"el('bdi', {}, detail.title)", "el('bdi', {}, c.name)", "el('bdi', {}, label)", "el('bdi', {}, repo.branch)",
		"el('bdi', {}, test.name)", "el('bdi', {}, project)", "el('bdi', {}, name)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("session.js does not have %q", want)
		}
	}
	// The title and the names are asked for only with the right, over an encrypted connection.
	inOrder(t, "ask", p1Body(t, src, "ask"), "pr && SECURE && tools.can('read')", "tools.get(`/api/repo?id=")
}

func TestSessionSheet(t *testing.T) {
	pageSheet(t, p1Sheet)
}
