package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	q5File  = "extra/request.js"
	q5Sheet = "extra/request.css"
)

// q5Code is request.js without its comment lines.
func q5Code(t *testing.T) string {
	t.Helper()
	return regexp.MustCompile(`(?m)^\s*//.*$|\s//\s.*$`).ReplaceAllString(readFile(t, q5File), "")
}

// q5Body is the body of a function inside mount.
func q5Body(t *testing.T, src, head string) string {
	t.Helper()
	return part(t, head, src, "\n  "+head, "\n  }\n")
}

func q5Count(src, pattern string) int {
	return len(regexp.MustCompile(pattern).FindAllString(src, -1))
}

// Rule 170, the page's half: an approving button is made only once the text was
// read, a cut request comes before that, and only the frame's onRead says "read".
func TestRule170Request(t *testing.T) {
	src := q5Code(t)
	if n := q5Count(src, `\.read\s*=[^=]`); n != 1 {
		t.Errorf("request.js marks a request as read in %d places, want 1", n)
	}
	reading := part(t, "what is read", src, "const text = reading(", "...read(of, state));")
	inOrder(t, "the gate", reading, "gate: !of.truncated && !k.read,", "onRead: () => {", "if (styled) k.read = true;", "onGap:")
	inOrder(t, "the large button", src, "const approve = () => {",
		"if (!k.read) return {", "text.gap ? 'Some lines went by unseen' : 'Read to the end first', shut: true",
		"act: () => send(of, 'allow', { held: hold })")
	// A cut request is answered before the view is asked what the button says: no approving button is made.
	inOrder(t, "a cut request", q5Body(t, src, "function instead(of) {"),
		"if (of.truncated || !styled) {", "release: true, act: () => send(of, 'release')")
	inOrder(t, "the order", src, "large(() => instead(find(of.id) ?? of) ?? get(),")
	inOrder(t, "send", q5Body(t, src, "async function send(of, decision, more = {}) {"),
		"if (allows && (!k.read || !styled)) return;", "if (allows && now.truncated) return;", "await tools.act('/api/approval',")
	// Without its rules a line could run out of sight.
	inOrder(t, "the rules", src, "const rules = () => load('/s/extra/request.css').then((there) => { styled = there; });")
	// Every part of the text wraps, and nothing of the sheet cuts one off.
	css := cssComments.ReplaceAllString(readFile(t, q5Sheet), "")
	for _, want := range []string{
		".fr .req .fr-read { overflow-wrap: anywhere; }",
		".fr .codebox .ln > span + span { min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; }",
		".fr .rd-raw { white-space: pre-wrap; overflow-wrap: anywhere; }",
		".fr .rd-step > :is(b, span) { min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("request.css does not have %s", want)
		}
	}
	if found := regexp.MustCompile(`text-overflow|line-clamp|overflow(-[xy])?:\s*(hidden|clip)|max-height`).FindString(css); found != "" {
		t.Errorf("request.css has %q: nothing of a request is cut off", found)
	}
}

// Rule 173: an answer leaves from one place, once, from a touch. What is not
// known is asked about, never sent again, and no button answers until then.
func TestRule173(t *testing.T) {
	src := q5Code(t)
	var sends []string
	for _, name := range files(t, "phone", "shared", "extra") {
		if !strings.HasSuffix(name, ".js") {
			continue
		}
		for _, line := range strings.Split(readFile(t, name), "\n") {
			if regexp.MustCompile(`['"\x60]/api/approval\b`).MatchString(line) {
				sends = append(sends, name+": "+strings.TrimSpace(line))
			}
		}
	}
	if want := []string{q5File + ": await tools.act('/api/approval', {"}; !slices.Equal(sends, want) {
		t.Errorf("an answer is sent by\n%s\nwant\n%s", strings.Join(sends, "\n"), strings.Join(want, "\n"))
	}
	send := q5Body(t, src, "async function send(of, decision, more = {}) {")
	inOrder(t, "the conditions", send,
		"if (k.sending || k.sent) return;",
		"if (data().link !== 'on') return;",
		"if (!now || !tools.can('approve')) return;",
		"if (allows && (!k.read || !styled)) return;",
		"if (allows && now.truncated) return;",
		"k.sending = true;", "await tools.act(", "k.sending = false;",
		"failed.code === 'unsure'", "k.sent = { rid: failed.rid, at: failed.at, how };", "settle(of);")
	if found := regexp.MustCompile(`setTimeout|setInterval|\bfor\b|\bwhile\b|\bsend\(`).FindString(send); found != "" {
		t.Errorf("send has %q: an answer is sent once", found)
	}
	// Who calls send: the taps and holds of the buttons, and the parts of the other views.
	var calls []string
	for _, line := range strings.Split(src, "\n") {
		if line = strings.TrimSpace(line); regexp.MustCompile(`(^|[^\w.])send\(`).MatchString(line) {
			calls = append(calls, line)
		}
	}
	want := []string{
		"async function send(of, decision, more = {}) {",
		"return { label: 'Answer at the computer', release: true, act: () => send(of, 'release') };",
		"send: (decision, more) => send(of, decision, more),",
		"act: () => send(of, 'allow', { held: hold }),",
		"const no = button(of.kind === 'plan' ? 'fr-b' : 'no', word, { onTap: () => send(of, 'deny') });",
		"const desk = !of.truncated && button('sm', 'Answer at the computer', { onTap: () => send(of, 'release') });",
	}
	if !slices.Equal(calls, want) {
		t.Errorf("send is called by\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	// An act runs from a finger alone, and asks again what the button says now.
	inOrder(t, "a tap", src, "const onTap = () => {", "const is = now();", "if (!is.shut && !is.hold) is.act?.();")
	inOrder(t, "a hold", src, "onHold: () => {", "const is = now();", "if (is.shut || !is.hold) return;", "is.act?.();")
	if n := q5Count(src, `\.act\?\.\(\)`); n != 2 {
		t.Errorf("request.js runs a button's act in %d places, want 2", n)
	}
	// Not known: no button answers, and only the question about it goes out.
	inOrder(t, "the state", q5Body(t, src, "function stateOf(of) {"), "if (k.sent) return 'unsure';")
	inOrder(t, "free", src, "const free = (of) => !stateOf(of) && !!find(of.id) && tools.can('approve');")
	inOrder(t, "the large button", q5Body(t, src, "function instead(of) {"),
		"if (state === 'unsure') return { label: 'Not sure', small: 'Look at the computer', shut: true };")
	settle := q5Body(t, src, "async function settle(of) {")
	inOrder(t, "settle", settle, "await tools.settle(sent);", "end === 'unsent'", "else k.sent = null;")
	if found := regexp.MustCompile(`tools\.act|\bsend\(`).FindString(settle); found != "" {
		t.Errorf("settle has %q: nothing is sent a second time", found)
	}
}

// Nothing opens or moves on by itself after an answer: the page of what happened
// stays, and another request is shown only by a touch.
func TestQ5StaysUntilTouch(t *testing.T) {
	src := q5Code(t)
	// show is declared, handed to the page of what happened, and called by the arrows.
	if n := q5Count(strings.Replace(src, "show() {},", "", 1), `(^|[^\w.])show\(`); n != 2 {
		t.Errorf("show stands with a bracket %d times, want its declaration and the arrows", n)
	}
	inOrder(t, "the arrows", src, "attachPress(node, { onTap: () => show(order[order.indexOf(item.id) + by]),")
	inOrder(t, "what happened", q5Body(t, src, "function happened(of, how) {"),
		"if (!alive || item.id !== of.id || view === 'after') return;", "view = 'after';", "item: of, how, next, turn: show,")
	// Nothing but a touch leaves that page: a change of the list does not, and only the lost right brings it.
	inOrder(t, "the list", q5Body(t, src, "function listed() {"), "else if (view !== 'after' &&", "wentAway(item);")
	// What the computer's events run.
	for head, body := range map[string]string{
		"listed":  q5Body(t, src, "function listed() {"),
		"refresh": q5Body(t, src, "function refresh() {"),
		"update":  part(t, "update", src, "\n    update(what) {", "\n    },\n"),
	} {
		if found := regexp.MustCompile(`\b(draw|show|send)\(|tools\.open|openApproval|tools\.close`).FindString(body); found != "" {
			t.Errorf("%s has %q", head, found)
		}
	}
	if found := regexp.MustCompile(`openApproval|tools\.closePages`).FindString(src); found != "" {
		t.Errorf("request.js has %q", found)
	}
}

// A request looks the same whatever style the deck wears: neither the script nor
// any sheet of its pages asks for one, and the request's writes no colour.
func TestQ5OneLook(t *testing.T) {
	pageSheet(t, q5Sheet)
	for _, sheet := range []string{q5Sheet, q6Sheet, q7Sheet, frameSheet} {
		css := cssComments.ReplaceAllString(readFile(t, sheet), "")
		if found := regexp.MustCompile(`data-(look|mark|hold|light)|\.dk\b`).FindString(css); found != "" {
			t.Errorf("%s has %q", sheet, found)
		}
	}
	if found := regexp.MustCompile(`data-(look|mark|hold|light)|\.look\b|\.theme\b|document\.body|mono\.css|light\.css`).FindString(q5Code(t)); found != "" {
		t.Errorf("request.js has %q", found)
	}
}

// Rule 174: the text of a request gets into the page as text nodes only. The one
// element made by hand is the ring of a hold, which takes nothing of a request.
func TestRule174(t *testing.T) {
	src := q5Code(t)
	ring := part(t, "ringMark", src, "\nfunction ringMark() {", "\n}\n")
	if found := regexp.MustCompile(`item|\bof\.|\.body|title`).FindString(ring); found != "" {
		t.Errorf("ringMark has %q", found)
	}
	rest := strings.Replace(src, ring, "", 1)
	other := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacent|createElement|DOMParser|dataset\.\w+\s*=[^=]|srcdoc|` +
		`toggleAttribute|\.(href|src|title|style|className|id|on[a-z]+)\s*=[^=]`)
	for _, found := range other.FindAllString(strings.ReplaceAll(rest, "node.className = cls;", ""), -1) {
		t.Errorf("request.js has %q", found)
	}
	for _, set := range regexp.MustCompile(`setAttribute\([^,]*`).FindAllString(rest, -1) {
		if set != "setAttribute('aria-label'" {
			t.Errorf("request.js has %s", set)
		}
	}
	// No attribute of an element takes a text of the request.
	attr := regexp.MustCompile(`(class|role|href|src|'aria-[\w-]+'|'data-[\w-]+'):\s*(item|of|now|line|part|path|rest|sign|piece|tool|folder)\b[\w.?\[\]]*\s*[,}\n]`)
	if found := attr.FindString(rest); found != "" {
		t.Errorf("request.js sets %q", found)
	}
	if found := regexp.MustCompile(`\bel\([^)]*\b(title|id):`).FindString(rest); found != "" {
		t.Errorf("request.js sets %q", found)
	}
}

// Rule 168 for the two grounds of a change: the words of a line that was added or
// taken away, on their tint over what is sunk, in the dark and in the light
// request.
func TestRule168Request(t *testing.T) {
	light := deckTokens(t, ".dk")
	for name, value := range lightTokens(t) {
		light[name] = value
	}
	for look, vars := range map[string]map[string]string{"tide": deckTokens(t, ".dk"), "a light request": light} {
		ref := regexp.MustCompile(`^var\((--[\w-]+)\)$`)
		value := func(name string) string {
			v := vars[name]
			for m := ref.FindStringSubmatch(v); m != nil; m = ref.FindStringSubmatch(v) {
				v = vars[m[1]]
			}
			if v == "" {
				t.Fatalf("%s: %s is not set", look, name)
			}
			return v
		}
		literals := func(name string) []colour {
			var out []colour
			for _, found := range colourLiteral.FindAllString(value(name), -1) {
				out = append(out, cssColour(t, found))
			}
			return out
		}
		for _, pair := range [][2]string{{"--ok", "--add-bg"}, {"--bad-ink", "--del-bg"}} {
			ink, tint := cssColour(t, value(pair[0])), cssColour(t, value(pair[1]))
			for _, ground := range literals("--ground") {
				for _, sunk := range literals("--sunk-bg") {
					behind := tint.over(sunk.over(ground))
					if got := contrast(ink.over(behind), behind); got < 4.5 {
						t.Errorf("%s: %s on %s is %.2f, under 4.5", look, pair[0], pair[1], got)
					}
				}
			}
		}
	}
}

// A mark of a plan stands in a narrow gutter only if it fits there: a long one
// would lie over the words of its line.
func TestQ5PlanMarksFit(t *testing.T) {
	if !strings.Contains(q5Code(t), "const STEP = /^(#{1,3}|\\d{1,3}\\.|-) (.*)$/;") {
		t.Error("a plan's mark of any length goes to the gutter")
	}
}

// In a window so low that the whole page scrolls, a new view begins at the top:
// one that began further down would count its first lines as gone by.
func TestQ5NewViewBeginsAtTop(t *testing.T) {
	inOrder(t, "leaving a view", q5Body(t, q5Code(t), "function leave() {"), "pg.main.replaceChildren();", "pg.node.scrollTop = 0;")
	inOrder(t, "the next question", q7Body(t, q7Code(t), "turn"), "main.closest('.fr').scrollTop = 0;", "render();")
}

// A look is worn by the deck, and the layer of a request lies inside the deck's
// page: a rule of a look that reaches down to what a request is made of must
// leave the request out.
func TestQ5LooksLeaveRequestAlone(t *testing.T) {
	page := regexp.MustCompile(`\.(fr|bar|status|back|sheet|pane|cap|btn|codebox|waits|answers|ctx)\b`)
	for _, sheet := range []string{"shared/deck.css", "extra/mono.css"} {
		css := cssComments.ReplaceAllString(readFile(t, sheet), "")
		for _, head := range regexp.MustCompile(`[^{};]+\{`).FindAllString(css, -1) {
			for _, selector := range selectors(strings.TrimSpace(strings.TrimSuffix(head, "{"))) {
				if !regexp.MustCompile(`\[data-(look|mark|hold|light)`).MatchString(selector) {
					continue
				}
				_, under, found := strings.Cut(selector, " ")
				// What is under a key, the rail or the board is not on a request's page.
				if found && page.MatchString(under) && !regexp.MustCompile(`\.(key|rail|now|page|deck)\b`).MatchString(under) &&
					!strings.Contains(under, ":not([data-plain] *)") {
					t.Errorf("%s: %q styles a request", sheet, selector)
				}
			}
		}
	}
}
