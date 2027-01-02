package web

import (
	"regexp"
	"strings"
	"testing"
)

const (
	p2Talk    = "extra/talk.js"
	p2Waiting = "extra/waiting.js"
)

// p2Code is a script without its comments.
func p2Code(t *testing.T, name string) string {
	t.Helper()
	return regexp.MustCompile(`(?m)^\s*//.*$|\s//\s.*$`).ReplaceAllString(readFile(t, name), "")
}

// p2Body is the body of a function inside a page's mount.
func p2Body(t *testing.T, src, name string) string {
	t.Helper()
	_, rest, found := strings.Cut(src, "function "+name+"(")
	body, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatalf("no function %s", name)
	}
	return body
}

func p2Want(t *testing.T, what, src string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(src, want) {
			t.Errorf("%s does not have %q", what, want)
		}
	}
}

// A row of the waiting list opens its request by a touch only, and one that has
// just come or moved ignores touches for 0.4 s.
func TestWaitingTouch(t *testing.T) {
	src := p2Code(t, p2Waiting)
	// Two things open, each only as what a row's touch does.
	if n := len(regexp.MustCompile(`tools\.(openApproval|open)\(`).FindAllString(src, -1)); n != 2 {
		t.Errorf("waiting.js opens in %d places, want 2", n)
	}
	p2Want(t, p2Waiting, src,
		"const DEAF = 400;",
		"const it = touch(headed(item.title), () => tools.openApproval(item.id));",
		"const it = touch(name, () => tools.open('session', { id }));")
	inOrder(t, "a row", p2Body(t, src, "touch"),
		"performance.now() - it.since < DEAF",
		"if (!early && !deaf()) open();",
		"it.node.addEventListener('pointerdown', () => { it.early = deaf(); });")
	if n := len(regexp.MustCompile(`\bopen\(\)`).FindAllString(src, -1)); n != 1 {
		t.Errorf("a row's open is called in %d places, want 1", n)
	}
	if found := regexp.MustCompile(`\.click\(|dispatchEvent`).FindString(src); found != "" {
		t.Errorf("waiting.js has %q", found)
	}
	inOrder(t, "where a row stands", p2Body(t, src, "settle"),
		"it.node.offsetTop", "if (it.at !== undefined && it.at !== at) it.since = performance.now();")
	// A request that goes keeps its row, which is never taken out or moved.
	p2Want(t, "a row that is over", p2Body(t, src, "gone"),
		"it.node.disabled = true;", "it.node.removeAttribute('data-net');", "write(it.line, 'No longer waiting');")
	if n := len(regexp.MustCompile(`asked\.delete|there\.delete|there\.clear`).FindAllString(src, -1)); n != 0 {
		t.Errorf("waiting.js takes a row out in %d places", n)
	}
}

// The third place after the card and the deck that speaks of a request without
// its page: it shows a command only through asks().
func TestRule165Waiting(t *testing.T) {
	src := p2Code(t, p2Waiting)
	if found := regexp.MustCompile(`\.(body|bodyKind|reason|cwd|always|files|tool)\b`).FindString(src); found != "" {
		t.Errorf("waiting.js reads %s of a request", found)
	}
	p2Want(t, p2Waiting, src, "const about = asks(item);", "el('small', { class: 'se-cmd' }, about.code)",
		"alone ? item.questions[0].question : about.about",
		"const alone = item.kind === 'question' && !item.truncated && item.questions?.length === 1;")
}

// A conversation is read on the phone and is not kept by it.
func TestTalkNotKept(t *testing.T) {
	src := p2Code(t, p2Talk)
	if found := regexp.MustCompile(`localStorage|sessionStorage|indexedDB|document\.cookie|caches\b|\bstore\b`).FindString(src); found != "" {
		t.Errorf("talk.js has %q", found)
	}
	p2Want(t, p2Talk, src, "view.title('Conversation', ...(began ? ['since ', el('time', {}, began), ', not saved'] : []));")
	inOrder(t, "a hidden page", p2Body(t, src, "visibility"), "forget();", "paint();", "ask();")
	inOrder(t, "forget", p2Body(t, src, "forget"), "list = [];", "drawn.clear();", "log.replaceChildren();")
	inOrder(t, "a closed page", src, "destroy() {", "document.removeEventListener('visibilitychange', visibility);", "forget();")
	p2Want(t, "ask", p2Body(t, src, "ask"), "if (document.hidden || refused || !tools.can('read')) return;")
}

// While the connection is away the page says so, nothing is asked, and the way
// to the earlier entries is flat.
func TestTalkAway(t *testing.T) {
	src := p2Code(t, p2Talk)
	p2Want(t, p2Talk, src,
		"const earlier = button('se-earlier', '', { onTap: showEarlier }, { net: true });",
		"'Not connected. New entries appear when '",
		"const says = `Show ${before} earlier`;")
	inOrder(t, "ask", p2Body(t, src, "ask"), "if (tools.data().link === 'on' && ", "await tools.get(`/api/talk?id=")
	p2Want(t, "draw", p2Body(t, src, "draw"), "const away = tools.data().link !== 'on';", "lost.hidden = !away;")
}

// A phone without the right to read conversations or to answer requests is told
// so in a small line and is shown nothing of them.
func TestWithoutRight(t *testing.T) {
	talk := p2Code(t, p2Talk)
	if n := strings.Count(talk, "tools.get("); n != 1 {
		t.Errorf("talk.js asks in %d places, want 1", n)
	}
	inOrder(t, "ask", p2Body(t, talk, "ask"), "!tools.can('read')) return;", "tools.get(")
	inOrder(t, "update", talk, "update(what) {", "if (!tools.can('read')) forget();")
	p2Want(t, p2Talk, talk, "'Not allowed on this phone'", "'Needs a private connection'", "el('p', { class: 'fr-none' }, why)")

	waiting := p2Code(t, p2Waiting)
	if n := strings.Count(waiting, "data.approvals"); n != 2 {
		t.Errorf("waiting.js reads the requests' event in %d places, want 2", n)
	}
	p2Want(t, p2Waiting, waiting,
		"const items = may ? data.approvals.items : [];",
		"const last = may ? data.approvals.last : undefined;",
		"for (const it of asked.values()) it.node.remove();",
		"'This phone may not read or answer requests.'")
}

func TestTalkAndWaitingSheets(t *testing.T) {
	for _, name := range []string{"extra/talk.css", "extra/waiting.css"} {
		pageSheet(t, name)
		if strings.Contains(readFile(t, name), "box-shadow") {
			t.Errorf("%s has a shadow of its own", name)
		}
	}
	// A word of 8,192 letters breaks.
	css := readFile(t, "extra/talk.css")
	for _, part := range []string{".se-text {", ".se-block {", ".se-tools {"} {
		_, rule, _ := strings.Cut(css, part)
		rule, _, _ = strings.Cut(rule, "}")
		if !strings.Contains(rule, "overflow-wrap: anywhere;") {
			t.Errorf("%s does not break a long word", part)
		}
	}
}
