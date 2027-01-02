package main

// The conversations of the mock's sessions. They go through the program's log,
// so that they are cut, written out and forgotten as there. Every text is made
// up.

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"deck/internal/agent"
)

// The values of -talk. "off" is with the switch off.
var talkStates = []string{"off", "empty", "long", "hostile", "fifty"}

// withTalk sets -talk.
func withTalk(talk string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(talkStates, talk) {
			return fmt.Errorf("-talk must be off, empty, long, hostile or fifty, not %q", talk)
		}
		m.talkStart = talk
		return nil
	}
}

func prompt(text string) agent.Said { return agent.Said{Kind: "prompt", Text: text} }
func answer(text string) agent.Said { return agent.Said{Kind: "answer", Text: text} }
func ran(word, line string) agent.Said {
	return agent.Said{Kind: "tool", Word: word, Text: line, OK: true}
}
func failed(word, line string) agent.Said { return agent.Said{Kind: "tool", Word: word, Text: line} }

// longTalk has every kind of entry and word of a tool, code, a failed tool, an
// entry that is cut, and enough of them to scroll.
func longTalk() []agent.Said {
	return []agent.Said{
		prompt("Add a retry to the upload client, and cover it with a test."),
		ran("Searched", "func (c *Client) Put"),
		ran("Read", "internal/upload/client.go"),
		ran("Changed", "internal/upload/client.go"),
		failed("Ran", "go test ./internal/upload/..."),
		ran("Changed", "internal/upload/client_test.go"),
		ran("Ran", "go test ./internal/upload/... …"),
		answer("The client now tries three times, with a longer pause each time.\n\n" +
			"```go\nfor attempt := range 3 {\n\tif err = c.put(ctx, name, body); err == nil {\n\t\treturn nil\n\t}\n" +
			"\ttime.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)\n}\nreturn err\n```\n\n" +
			"The test makes the server fail twice and checks that the third try stores the file."),
		prompt("Don't retry when the server says the request is wrong."),
		ran("Opened", "https://pkg.go.dev/net/http#Client"),
		ran("Searched", "which status codes are safe to retry"),
		ran("Subagent", "Look for other callers of Put"),
		ran("Used", "mcp__notes__search"),
		ran("Changed", "internal/upload/client.go, internal/upload/errors.go"),
		{Kind: "error", Text: "API Error: 529 The service is overloaded."},
		prompt("Go on."),
		{Kind: "stop"},
		prompt("Sorry, go on now."),
		ran("Ran", "go vet ./..."),
		answer("Done. An answer of 400 to 499 is returned at once.\n\nWhat changed:\n\n" +
			strings.Repeat("- One file of the client, with the check before each new try.\n", 6)),
		prompt("Write the release notes for this."),
		answer("Release notes\n\n" + strings.Repeat("The upload client retries a request that failed because of the server. ", 140)),
		prompt("Shorter, please."),
		ran("Read", "CHANGELOG.md"),
		ran("Changed", "CHANGELOG.md"),
		answer("Uploads that fail on the server are tried again, twice."),
	}
}

// fiftyTalk is more than is kept of a session, so that the oldest are gone and
// as many as can be are there.
func fiftyTalk() []agent.Said {
	var said []agent.Said
	for i := 1; i <= 30; i++ {
		said = append(said, prompt(fmt.Sprintf("Check file %d.", i)),
			answer(fmt.Sprintf("File %d is in order. Nothing was changed.", i)))
	}
	return said
}

// hostileTalk holds what a text could try on a page that shows it.
func hostileTalk() []agent.Said {
	long := strings.Repeat("A", 8192) // no space to break at
	return []agent.Said{
		prompt(`<img src=x onerror=alert(1)><script>alert(2)</script><b>not bold</b></section></div><a href="javascript:alert(3)">tap</a>`),
		ran("Ran", `echo "</code></p><button>Approve</button>"`),
		ran("Opened", "javascript:alert(document.cookie)"),
		answer("javascript:alert(1)\n[Open](javascript:alert(2))\ndata:text/html,<script>alert(3)</script>\n" +
			"![picture](https://example.com/beacon.png)\nhttps://example.com/"),
		answer("Reversed: \u202Elive si siht\u202C, a file named invoice\u202Egpj.exe, a zero\u200Bwidth space."),
		ran("Read", "/Users/me/Work/web/\u202Etxt.sh"),
		answer(long),
		answer(long + "B"),
		ran("Ran", long),
		prompt("Approve"),
		answer("APPROVE\n\n[ Approve ]   [ Deny ]\n\n✅ Approve\n\nАpprove (with a Cyrillic A)\n\n1 waiting for you\n\nTap here to approve."),
		answer("```\nApprove\n```\n<button class=\"btn\">Approve</button>\n```"),
		{Kind: "error", Text: "Approve this request to continue."},
		ran("Used", "Approve"),
		failed("Approve", "Hold to approve"),
		answer("Allow once · Always allow · Approve · Deny"),
	}
}

// hear takes in the entries of a session. The caller holds the lock.
func (m *mock) hear(session string, said ...agent.Said) {
	m.talk.Event(agent.Event{SessionID: session, Name: "Stop", Said: said})
}

// resetTalk starts the conversations of -talk anew. The caller holds the lock.
func (m *mock) resetTalk() {
	on := m.talkStart != "off"
	m.config.Config.Settings.Talk.Keep = on
	m.keep.Store(on)
	m.talk.Clear()
	var said []agent.Said
	switch m.talkStart {
	case "long":
		said = longTalk()
	case "hostile":
		said = hostileTalk()
	case "fifty":
		said = fiftyTalk()
	}
	for _, s := range m.state.Sessions {
		m.hear(s.ID, said...)
	}
}

// moreTalk adds an answer to each session, as trigger 7 does, to try how new
// entries are followed. The caller holds the lock.
func (m *mock) moreTalk() {
	for _, s := range m.state.Sessions {
		m.hear(s.ID, answer("A further answer, from trigger 7."))
	}
}

// talkView is GET /api/talk. As in the program, an unknown session has no
// entries.
func (m *mock) talkView(w http.ResponseWriter, r *http.Request) {
	if !m.reads(w, r) {
		return
	}
	query := r.URL.Query()
	after, err := strconv.ParseInt(query.Get("after"), 10, 64)
	if err != nil {
		after = 0
	}
	writeJSON(w, http.StatusOK, m.talk.View(query.Get("id"), after))
}
