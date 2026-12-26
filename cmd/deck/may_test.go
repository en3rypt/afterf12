package main

import (
	"net/http"
	"testing"

	"deck/internal/model"
)

// An agent is held only while a phone that may answer is connected (rule 42).
//
// The list of requests gets a new number whenever it changes, and a new stream
// gets the present one first. So a number that has not grown shows that a
// request was never held, however soon it went back to the computer.
func TestRule42(t *testing.T) { rule42(t, askPermission) }

func TestRule42Codex(t *testing.T) { rule42(t, askCodex) }

// rule42 is rule 42 for the agent whose permission hook askAgent calls.
func rule42(t *testing.T, askAgent func(t *testing.T, editor, data, session, command string) *held) {
	g := startAgent(t)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	setMay := func(p phone, may string) {
		t.Helper()
		status, data := call(t, http.MethodPatch, g.editor+"/admin/devices/"+p.id, `{"may":`+may+`}`,
			"Authorization", "Bearer "+token)
		if status != http.StatusOK {
			t.Fatalf("rights %s: %d %s", may, status, data)
		}
	}
	viewer := pairPhone(t, g.editor, token)
	setMay(viewer, `[]`)
	full := pairPhone(t, g.editor, token)

	// list waits until the phone's stream has the list with this number.
	list := func(s *stream, rev, items int) model.Approvals {
		t.Helper()
		return event(t, s, model.EvApprovals, func(a model.Approvals) bool { return a.Rev == rev && len(a.Items) == items })
	}
	// present checks the number of the list a new stream is given.
	present := func(what string, s *stream, rev int) {
		t.Helper()
		if a := event(t, s, model.EvApprovals, func(model.Approvals) bool { return true }); a.Rev != rev {
			t.Fatalf("%s: the list is at number %d, want %d: the request was held", what, a.Rev, rev)
		}
	}
	ask := func(session string) *held {
		t.Helper()
		return askAgent(t, g.editor, g.data, session, "make deploy")
	}
	waits := func(h *held) {
		t.Helper()
		select {
		case <-h.done:
			t.Fatal("the request was not held")
		default:
		}
	}
	// givenUp waits until a held request goes back because no phone may answer
	// it any more. It goes back when its time runs out too, which is later.
	givenUp := func(h *held, shown model.Approvals) {
		t.Helper()
		h.released(t)
		if model.Ms(h.at) >= shown.Items[0].ExpiresAt {
			t.Fatal("the request was held until its time ran out")
		}
	}

	seen := viewer.stream(t)
	list(seen, 1, 0)
	ask("sess-view").released(t)

	answering := full.stream(t)
	present("a view-only phone alone", answering, 1)

	// Both: held, and only the phone that may answer is shown the request.
	hook := ask("sess-both")
	shown := list(answering, 2, 1)
	list(seen, 2, 0)
	waits(hook)

	// The phone that may answer leaves, the view-only one stays.
	answering.close()
	givenUp(hook, shown)
	list(seen, 3, 0)
	ask("sess-left").released(t)
	answering = full.stream(t)
	present("after the full phone left", answering, 3)

	// The right to answer is taken away.
	hook = ask("sess-taken")
	shown = list(answering, 4, 1)
	waits(hook)
	setMay(full, `["keys","macros","sessions"]`)
	wantEnded(t, "a changed phone", answering)
	givenUp(hook, shown)
	list(seen, 5, 0)
	list(full.stream(t), 5, 0) // it connects again, as a phone does
	ask("sess-without").released(t)
	present("without the right", viewer.stream(t), 5)
}
