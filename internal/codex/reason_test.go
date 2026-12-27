package codex

import (
	"strings"
	"testing"
	"testing/synctest"

	agents "deck/internal/agent"
	"deck/internal/model"
)

// A stored reason reaches Codex as the message of the denial (spec 65.3). Codex
// has no plans and no questions, so every request of it is a tool.
func TestReasonDenial(t *testing.T) {
	const start = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"`
	const end = `"}}}`
	text := `Denied by the user: Don't install <anything> & say "why".`
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		for _, tc := range []struct {
			name     string
			decision model.Decision
			want     string
		}{
			{"a reason", model.Decision{Choice: "deny", ReasonID: "r_1", Message: text},
				start + `Denied by the user: Don't install <anything> & say \"why\".` + end},
			// The Mac's text has no line break, as a stored reason has none; the
			// broker doesn't look for one.
			{"a line break", model.Decision{Choice: "deny", Message: "one\ntwo"}, start + `one\ntwo` + end},
			{"a long text", model.Decision{Choice: "deny", Message: strings.Repeat("é", 600)},
				start + strings.Repeat("é", 500) + end},
			{"no text", model.Decision{Choice: "deny"}, wantDenied},
		} {
			c, a := h.holdRequest(Source, fixture(t, "permission-bash"))
			h.decide(a.ID, tc.decision)
			if got := c.reply(t); got != tc.want {
				t.Errorf("%s\n got %s\nwant %s", tc.name, got, tc.want)
			}
		}

		// Codex can't be told to stop, with a reason or without, and a reason
		// goes with a denial alone. The request stays held.
		c, a := h.holdRequest(Source, fixture(t, "permission-bash"))
		for _, d := range []model.Decision{
			{Choice: "deny", Interrupt: true, ReasonID: "r_1", Message: text},
			{Choice: "deny", Interrupt: true, Message: text},
			{Choice: "deny", Interrupt: true},
			{Choice: "allow", Held: true, ReasonID: "r_1"},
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
}
