package claude

import (
	"strings"
	"testing"
	"testing/synctest"

	agents "deck/internal/agent"
	"deck/internal/model"
)

// denial is what Claude is told when a request is denied, word for word.
func denial(message, interrupt string) string {
	return `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"` +
		message + `","interrupt":` + interrupt + `}}}`
}

// A stored reason reaches Claude as the message of the denial (spec 65.3).
func TestReasonDenial(t *testing.T) {
	const reason = `Denied by the user: Don't install <anything> & say \"why\".`
	text := `Denied by the user: Don't install <anything> & say "why".`
	long := strings.Repeat("é", 600)
	cut := strings.Repeat("é", 500)

	for _, tc := range []struct{ fixture, usual string }{
		{"permission-bash", "Denied from phone"},
		{"permission-plan", "Keep planning"},
		{"permission-question", "The user skipped this question"},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				// told answers one request with d and returns what Claude got.
				told := func(d model.Decision) string {
					t.Helper()
					c, a := h.holdRequest(fixture(t, tc.fixture))
					h.decide(a.ID, d)
					return c.reply(t)
				}
				for _, one := range []struct {
					name     string
					decision model.Decision
					want     string
				}{
					{"a reason", model.Decision{Choice: "deny", ReasonID: "r_1", Message: text}, denial(reason, "false")},
					// The Mac's text has no line break, as a stored reason has none;
					// the broker doesn't look for one.
					{"a line break", model.Decision{Choice: "deny", Message: "one\ntwo"}, denial(`one\ntwo`, "false")},
					{"a long text", model.Decision{Choice: "deny", Message: long}, denial(cut, "false")},
					{"no text", model.Decision{Choice: "deny"}, denial(tc.usual, "false")},
					// A stop from the phone has no reason.
					{"stopped", model.Decision{Choice: "deny", Interrupt: true}, denial(tc.usual, "true")},
				} {
					if got := told(one.decision); got != one.want {
						t.Errorf("%s\n got %s\nwant %s", one.name, got, one.want)
					}
				}

				// A reason with anything but a plain denial is refused, and the
				// request stays held.
				c, a := h.holdRequest(fixture(t, tc.fixture))
				for _, d := range []model.Decision{
					{Choice: "deny", Interrupt: true, ReasonID: "r_1", Message: text},
					{Choice: "deny", Interrupt: true, ReasonID: "r_1"},
					{Choice: "allow", ReasonID: "r_1"},
					{Choice: "allow", Held: true, ReasonID: "r_1"},
					{Choice: "always", Held: true, ReasonID: "r_1"},
					{Choice: "answer", ReasonID: "r_1", Answers: map[string]string{"Which framework?": "React"}},
					{Choice: "release", ReasonID: "r_1"},
				} {
					if err := h.b.Decide(a.ID, d); err != agents.ErrInvalid {
						t.Errorf("Decide(%+v): %v", d, err)
					}
				}
				if c.finished() || len(h.pending()) != 1 {
					t.Fatal("not held any more")
				}
				h.b.ReleaseAll()
				if got := c.reply(t); got != "" {
					t.Errorf("released: %s", got)
				}
			})
		})
	}
}
