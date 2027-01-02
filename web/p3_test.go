package web

// Prompts, choosing a session for one, and a new session.

import (
	"regexp"
	"strings"
	"testing"

	"deck/internal/claudecli"
)

const (
	p3Prompts = "extra/prompts.js"
	p3Choose  = "extra/choose.js"
	p3Starts  = "extra/starts.js"
	p3Sheet   = "extra/run.css"
)

// p3Code is a script without its comments.
func p3Code(t *testing.T, name string) string {
	t.Helper()
	return regexp.MustCompile(`(?m)^\s*//.*$|\s//\s.*$`).ReplaceAllString(readFile(t, name), "")
}

// A prompt is sent to a session only by a hold on its row: op 'follow' stands in
// one place, and it is taken only for the row that was made to be held.
func TestRule173Prompt(t *testing.T) {
	var found []string
	for _, name := range files(t, "extra", "phone", "shared") {
		if strings.HasSuffix(name, ".js") {
			for range strings.Count(p3Code(t, name), `'follow'`) {
				found = append(found, name)
			}
		}
	}
	if len(found) != 1 || found[0] != p3Prompts {
		t.Fatalf("op 'follow' stands in %v, want once in %s", found, p3Prompts)
	}
	prompts, choose := p3Code(t, p3Prompts), p3Code(t, p3Choose)
	inOrder(t, "deliver", prompts, "export function deliver(tools, { sessionId, promptId, hold }, tell) {",
		"tools.act('/api/session', hold\n    ? { sessionId, op: 'follow', promptId, held: true }\n    : { sessionId, op: 'prompt', promptId, held: false })")
	// A row that is held acts from its hold alone, and any other row is a tap's.
	inOrder(t, "sendRow", prompts, "export function sendRow(tools, hold, press) {",
		"const node = hold\n    ? holdButton('row', 'Row', () => {\n      tools.buzz('hold');\n      press();\n    })\n    : row('', { onTap: press });")
	if n := strings.Count(prompts, "press();"); n != 1 {
		t.Errorf("prompts.js calls press %d times, want from the hold only", n)
	}
	// What is sent goes the way of the row that was pressed.
	inOrder(t, "the prompts", prompts, "sendRow(tools, hold, () => send(prompt.id))",
		"deliver(tools, { sessionId: id, promptId, hold }")
	inOrder(t, "the chooser", choose, "entry = { row: sendRow(tools, hold, () => send(session.id))",
		"deliver(tools, { sessionId, promptId, hold: entry.row.hold }")
	for name, src := range map[string]string{p3Choose: choose, p3Starts: p3Code(t, p3Starts)} {
		if strings.Contains(src, "tools.act(") || strings.Contains(src, "/api/") {
			t.Errorf("%s sends by itself", name)
		}
	}
	if n := strings.Count(prompts, "tools.act("); n != 1 {
		t.Errorf("prompts.js sends in %d places, want 1", n)
	}
}

// One send at a time, from a row that still takes it, and one without an answer
// is asked about and never sent again.
func TestP3Once(t *testing.T) {
	prompts, choose := p3Code(t, p3Prompts), p3Code(t, p3Choose)
	inOrder(t, "send of the prompts", part(t, "send", prompts, "\n  function send(promptId) {\n", "\n  }\n"),
		"if (pending || !prompt || one.row.node.disabled || (hold && !session.canFollow)) return;",
		"pending = { id: promptId };", "deliver(")
	inOrder(t, "send of the chooser", part(t, "send", choose, "\n  function send(sessionId) {\n", "\n  }\n"),
		"if (pending || entry.row.node.disabled || !entry.there || (entry.row.hold && !entry.session.canFollow)) return;",
		"pending = { entry };", "deliver(")
	inOrder(t, "deliver", prompts, "if (error.code !== 'unsure') {", "tell('unsure');", "doubt = settling(tools, error,")
	inOrder(t, "settling", prompts, "export function settling(", "await tools.settle({ rid, at })", "end === 'unknown'")
}

// A row stays on its side while the page is open: the side is the way the row
// was made, which nothing changes. A session that goes on says so.
func TestP3Sides(t *testing.T) {
	src := p3Code(t, p3Choose)
	inOrder(t, "the side", src, "let entry = rows.get(session.id);", "if (!entry) {",
		"const hold = !!session.canFollow && session.source !== 'codex';",
		"if (hold) waits.box.insertBefore(", "else rest.box.append(entry.row.node);")
	if regexp.MustCompile(`\.hold =[^=]|rows\.delete`).MatchString(src) {
		t.Error("choose.js moves a row")
	}
	for _, want := range []string{"busy: ['busy', 'Working']", "row.hold && !free", "faint('Not waiting')"} {
		if !strings.Contains(src, want) {
			t.Errorf("choose.js does not have %q", want)
		}
	}
}

// A new session is only what was prepared on the computer, by a hold. The page
// has no place to type.
func TestP3Prepared(t *testing.T) {
	src := p3Code(t, p3Starts)
	inOrder(t, "the rows", src, "tools.data().layout?.starts ?? []", "sendRow(tools, true, () => start(tools, key))")
	inOrder(t, "start", src, "if (underWay(kept.get(key)?.phase)) return;", "await tools.press(key, true);",
		"if (error.code !== 'unsure') {", "settling(tools, error,")
	if n := strings.Count(src, "tools.press("); n != 1 {
		t.Errorf("starts.js presses in %d places, want 1", n)
	}
	for _, name := range []string{p3Prompts, p3Choose, p3Starts} {
		if found := regexp.MustCompile(`'(input|textarea|select)'|contenteditable|\bprompt\(`).FindString(p3Code(t, name)); found != "" {
			t.Errorf("%s has a place to type: %s", name, found)
		}
	}
	// The sentence the page knows is the one the program says.
	if want := "const UNTRUSTED = '" + claudecli.ErrUntrusted.Error() + "';"; !strings.Contains(src, want) {
		t.Errorf("starts.js does not have %s", want)
	}
}

// The words are those of the design's pages.
func TestP3Words(t *testing.T) {
	labels := map[string]bool{"Sent": true, "Copy": true, "Copied": true, "Done": true, "Failed": true, "Working": true,
		"Codex": true, "Needs you": true, "Not waiting": true, "Starting": true, "Started": true, "New session": true,
		"No sessions": true}
	for name, words := range map[string][]string{
		p3Prompts: {
			"Send a prompt", "Stored prompts", "No prompts yet", "Write them on the computer, under Shared. They then appear here.",
			"This session waits for a prompt", "This session is busy", "Hold to send",
			"Claude Code starts at once, with the permissions of this session.", "Sent", "went to", "The agent is working.", "Tap to copy",
			"The prompt goes to the computer's clipboard and the session comes to the front. Paste it there.", "Copy", "Copied",
			"Paste it into the session at the computer.", "The session didn't open. Open it at the computer and paste.",
			"This session isn't waiting any more", "Nothing was sent. It went on without this prompt.",
			"The texts are written on the computer, under Shared.", "Back to the session",
		},
		p3Choose: {
			"Which session gets it?", "Waiting: hold to send", "The agent is working.", "No session waits for a prompt",
			"Copy it for one that is busy, or start a new session.", "New session", "Others: tap to copy",
			"Copied text is pasted at the computer.", "No other sessions.", "No sessions", "Start one here or at the computer.",
			"Failed", "Needs you", "Working", "Done", "Codex", "Not waiting",
		},
		p3Starts: {
			"New session", "prepared on the computer", "Hold to start", "Claude Code", "in a window", "in the background",
			", with a prompt", "Starting", "Started", "It appears on the page Sessions.", "Failed", "Starts on",
			"In the project's own folder, with your permissions there.",
			"In a window: you type at the computer. In the background: it works on its own and asks you here.",
			"Open Claude Code once in this folder", "It asks there whether you trust the folder. Then start again from here.",
			"Each one is a New session key you made in the editor.", "Nothing prepared yet",
			"Make a New session key on the computer. It then appears here too.",
		},
	} {
		// A comment says nothing to a person. A label is a text of its own: a word of it inside a longer sentence, or in a
		// name of the code, is not the label.
		src := strings.ReplaceAll(p3Code(t, name), `\'`, "'")
		for _, want := range words {
			if labels[want] {
				want = "'" + want + "'"
			}
			if !strings.Contains(src, want) {
				t.Errorf("%s does not say %q", name, want)
			}
		}
	}
}

func TestP3Sheet(t *testing.T) {
	pageSheet(t, p3Sheet)
}
