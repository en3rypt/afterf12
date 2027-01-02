package web

import (
	"regexp"
	"strings"
	"testing"
)

const (
	q7File  = "extra/question.js"
	q7Sheet = "extra/question.css"
)

// q7Body is the body of a function inside mountQuestion.
func q7Body(t *testing.T, src, name string) string {
	t.Helper()
	_, rest, found := strings.Cut(src, "\n  function "+name+"(")
	body, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatalf("question.js has no function %s", name)
	}
	return body
}

// q7Code is question.js without its comment lines.
func q7Code(t *testing.T) string {
	t.Helper()
	return regexp.MustCompile(`(?m)^\s*//.*$|\s//\s.*$`).ReplaceAllString(readFile(t, q7File), "")
}

func q7Count(src, pattern string) int {
	return len(regexp.MustCompile(pattern).FindAllString(src, -1))
}

// An answer is sent once, at the end, through parts.send, from the large button
// and from nowhere else.
func TestRule173Question(t *testing.T) {
	src := q7Code(t)
	if found := regexp.MustCompile(`tools\.(act|settle)\b|\bact\(|\bfetch\(|/api/`).FindString(src); found != "" {
		t.Errorf("question.js has %q: everything leaves through parts.send", found)
	}
	if n := q7Count(src, `parts\.send\('answer'`); n != 1 {
		t.Errorf("question.js answers in %d places, want 1", n)
	}
	inOrder(t, "send", q7Body(t, src, "send"), "parts.send('answer', { answers: all, held: item.raw === true });")
	// send is declared, and is what the large button does after the last question.
	if n := q7Count(src, `\bsend\(\)`); n != 1 {
		t.Errorf("send() stands %d times, want only where it is declared", n)
	}
	if n := q7Count(src, `guarded\(send\)`); n != 1 {
		t.Errorf("send is given to %d buttons, want 1", n)
	}
	inOrder(t, "the large button", q7Body(t, src, "large"),
		"if (!kept.reads[step]) {", "shut: true",
		"if (!chosen().length) return", "shut: true",
		"if (!last) return", "turn(step + 1)",
		"act: guarded(send)")
	// The other ways out give no answer, each from a touch.
	buttons := q7Body(t, src, "buttons")
	for _, way := range []string{
		"parts.send('deny', { interrupt: true, held: true });",
		"{ onTap: guarded(() => parts.send('release', {})) }",
		"{ onTap: guarded(() => parts.send('deny', {})) }",
	} {
		if !strings.Contains(buttons, way) {
			t.Errorf("the buttons have no %s", way)
		}
	}
	if n := q7Count(src, `parts\.send\(`); n != 4 {
		t.Errorf("question.js calls parts.send %d times, want 4", n)
	}
	// A page that turns is deaf, so that a second tap answers nothing.
	inOrder(t, "turn", q7Body(t, src, "turn"), "deafUntil = performance.now() + DEAF;", "render();")
}

// Nothing is chosen for the person: a choice is written only by a touch on an
// option, and the arrow keys only move.
func TestQ7NothingChosen(t *testing.T) {
	src := q7Code(t)
	if n, inside := q7Count(src, `kept\.chosen(\[[^\]]*\])? =[^=]`), q7Count(q7Body(t, src, "choose"), `kept\.chosen\[step\] =`); n != inside || n != 2 {
		t.Errorf("kept.chosen is written %d times, %d of them in choose, want 2 and 2", n, inside)
	}
	if n := q7Count(src, `\bchoose\(`); n != 2 { // declared, and the tap
		t.Errorf("choose stands %d times, want 2", n)
	}
	inOrder(t, "an option", q7Body(t, src, "option"), "'aria-checked': 'false'", "attachPress(node, { onTap: () => choose(i) });")
	if found := regexp.MustCompile(`choose|kept|\.click\(`).FindString(q7Body(t, src, "arrows")); found != "" {
		t.Errorf("the arrow keys reach %q", found)
	}
	if found := regexp.MustCompile(`\.click\(|\.checked\s*=|'aria-checked': 'true'`).FindString(src); found != "" {
		t.Errorf("question.js has %q", found)
	}
}

// A choice made while the connection is away is kept and in sight, and nothing
// sends it by itself: no clock, no event, no repaint.
func TestQ7KeptWhileAway(t *testing.T) {
	src := q7Code(t)
	inOrder(t, "locked", src, "const locked = () => item.truncated || (tools.data().link === 'on' && !parts.free());")
	inOrder(t, "paint", q7Body(t, src, "paint"), "const set = chosen();", "'aria-checked'", "const free = parts.free();", "for (const node of others)")
	inOrder(t, "render", q7Body(t, src, "render"), "buttons();", "update();")
	for _, name := range []string{"update", "render", "paint", "turn", "choose"} {
		if found := regexp.MustCompile(`\bsend\b`).FindString(q7Body(t, src, name)); found != "" {
			t.Errorf("%s sends", name)
		}
	}
	if found := regexp.MustCompile(`setTimeout|setInterval|addEventListener\('(online|visibilitychange)'`).FindString(src); found != "" {
		t.Errorf("question.js has %q", found)
	}
}

// A request shown as it arrived is answered by a hold only, and shows what
// arrived in the part that has to be read.
func TestQ7RawNeedsHold(t *testing.T) {
	src := q7Code(t)
	inOrder(t, "the large button", q7Body(t, src, "large"), "hold: item.raw === true, act: guarded(send)")
	if n := q7Count(src, `\bact:`); n != 2 { // "Next" and the answer
		t.Errorf("the large button has %d acts, want 2", n)
	}
	// An option only chooses: no tap on one is an answer.
	if found := regexp.MustCompile(`\bsend\b`).FindString(q7Body(t, src, "option") + q7Body(t, src, "choose")); found != "" {
		t.Error("an option sends")
	}
	inOrder(t, "what is read", q7Body(t, src, "content"),
		"const raw = item.raw && step === 0", "'rd-raw'", "marked(item.body, item.hidden?.body)",
		"raw && note('ask', RAW),", "raw,", "group,", "el('i', { 'data-end': true }),")
	inOrder(t, "the gate", q7Body(t, src, "render"), "gate: !kept.reads[at],", "onRead:", "kept.reads[at] = true;", "content(questions[at])")
}

// The text of a request gets into the page as text nodes only.
func TestRule174Question(t *testing.T) {
	src := q7Code(t)
	other := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacent|createElement|DOMParser|dataset|srcdoc|\.(href|src|title|style|className|id)\s*=[^=]`)
	if found := other.FindString(src); found != "" {
		t.Errorf("question.js has %q", found)
	}
	// No attribute takes a text of the request.
	attr := regexp.MustCompile(`(class|id|role|type|title|href|src|'aria-[\w-]+'|'data-[\w-]+'):\s*(asked\.question|label|description|folder|item\.\w+)\s*[,}\n]`)
	if found := attr.FindString(src); found != "" {
		t.Errorf("question.js sets %q", found)
	}
	for _, set := range regexp.MustCompile(`setAttribute\([^,]*`).FindAllString(src, -1) {
		if set != "setAttribute('aria-checked'" && set != "setAttribute('aria-disabled'" {
			t.Errorf("question.js has %s", set)
		}
	}
}

// The stylesheet of the page is a page's: its selectors, no colour of its own,
// and no class that no page wears.
func TestQ7Sheet(t *testing.T) {
	pageSheet(t, q7Sheet)
}

// Nothing that goes back with an answer is unread: every text of a question that
// the phone is sent is on its page, the short heading with who asks.
func TestQ7AllOfAQuestionShown(t *testing.T) {
	src := q7Code(t)
	inOrder(t, "the heading", q7Body(t, src, "content"), "const heading = asked.header && [' · ', el('bdi', {}, asked.header)];",
		"el('span', {}, by, heading, many &&", "asked.question)")
	inOrder(t, "an option", q7Body(t, src, "option"), "el('bdi', {}, label)", "el('bdi', {}, description)")
}

// While an answer is on its way or not known, the options are flat like every
// other control.
func TestQ7OptionsFlatWhileNotKnown(t *testing.T) {
	inOrder(t, "paint", q7Body(t, q7Code(t), "paint"), "node.classList.toggle('fr-dim', locked());",
		"node.setAttribute('aria-disabled', String(locked()));")
}
