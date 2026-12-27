//go:build e2e

package e2e

// The test of the conversation of a session (section 55). No Claude Code runs:
// cmd/fakehook runs the installed hooks with prepared inputs. The phones reach
// the program over TLS with its own certificate, then over Wi-Fi.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"deck/internal/model"
)

const (
	talkSession = "33333333-3333-4333-8333-333333333333"
	talkMarker  = "talk-marker" // in every text of the conversation
	msgNotMay   = "Not allowed on this phone"
	msgNotTLS   = "Needs an encrypted connection"
)

// say runs the hooks of one turn: a prompt, a tool and an answer, whose texts
// are marked and name the turn.
func (d *deck) say(t *testing.T, turn string) {
	t.Helper()
	text := talkMarker + "-" + turn
	for _, hook := range []struct {
		event string
		more  map[string]any
	}{
		{"UserPromptSubmit", map[string]any{"prompt": text + "-prompt"}},
		{"PostToolUse", map[string]any{
			"tool_name":     "Bash",
			"tool_input":    map[string]any{"command": "echo " + text + "-tool"},
			"tool_response": map[string]any{"stdout": text + "-output"},
		}},
		{"Stop", map[string]any{"last_assistant_message": text + "-answer"}},
	} {
		payload := map[string]any{
			"session_id": talkSession, "transcript_path": filepath.Join(d.home, "t.jsonl"),
			"cwd": "/Users/me/Work/web", "hook_event_name": hook.event, "permission_mode": "default",
		}
		for k, v := range hook.more {
			payload[k] = v
		}
		path := filepath.Join(t.TempDir(), "payload.json")
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		wantOutput(t, d.runHook(t, d.settings, hook.event, path).finish(t, patience), nil)
	}
}

// askTalk asks for the conversation's entries above after.
func (p *phone) askTalk(t *testing.T, after int64) (int, []byte) {
	t.Helper()
	return p.call(t, "GET", "/api/talk?id="+talkSession+"&after="+strconv.FormatInt(after, 10), nil)
}

// talk is askTalk for a phone that may read.
func (p *phone) talk(t *testing.T, after int64) model.TalkView {
	t.Helper()
	status, data := p.askTalk(t, after)
	if status != http.StatusOK {
		t.Fatalf("talk: %d %s", status, data)
	}
	return decode[model.TalkView](t, data)
}

// wantTurn waits for the three entries of a turn and checks that there is
// nothing else.
func (p *phone) wantTurn(t *testing.T, turn string) []model.TalkEntry {
	t.Helper()
	var view model.TalkView
	eventually(t, "the entries of the turn "+turn, func() bool {
		view = p.talk(t, 0)
		return len(view.Entries) >= 3
	})
	text := talkMarker + "-" + turn
	want := []model.TalkEntry{
		{Kind: "prompt", Text: text + "-prompt"},
		{Kind: "tool", Word: "Ran", Text: "echo " + text + "-tool", OK: true},
		{Kind: "answer", Text: text + "-answer"},
	}
	got := slices.Clone([]model.TalkEntry(view.Entries))
	for i := range got {
		if got[i].At < view.Since || i > 0 && got[i].N <= got[i-1].N {
			t.Errorf("turn %s, entry %d: n %d, at %d, kept since %d", turn, i, got[i].N, got[i].At, view.Since)
		}
		got[i].N, got[i].At = 0, 0
	}
	if !view.Kept || view.Since <= 0 || !slices.Equal(got, want) {
		t.Fatalf("turn %s: kept %v since %d, entries %+v, want %+v", turn, view.Kept, view.Since, got, want)
	}
	return view.Entries
}

// wantNothing checks that no entry is there, and whether texts are kept.
func (p *phone) wantNothing(t *testing.T, when string, kept bool) {
	t.Helper()
	if view := p.talk(t, 0); view.Kept != kept || len(view.Entries) != 0 {
		t.Fatalf("%s: %+v, want kept %v and no entry", when, view, kept)
	}
}

// wantSilent makes a change and waits for it on every stream, so that each has
// been sent all that came before. Then no event of any may hold a text.
func wantSilent(t *testing.T, by *phone, volume int, streams ...*stream) {
	t.Helper()
	by.press(t, newRID(), quieterKey, false)
	for _, s := range streams {
		await(t, s, "state", "one step quieter", func(st stateEvent) bool { return st.Audio.Volume == volume })
		wantNoText(t, s)
	}
}

func wantNoText(t *testing.T, s *stream) {
	t.Helper()
	for _, ev := range s.all {
		if bytes.Contains(ev.data, []byte(talkMarker)) {
			t.Errorf("a %s event of a stream holds a text of the conversation", ev.name)
		}
	}
}

// wantNoTextToEnd reads a stream that the program ends to its end, and checks
// every event of it.
func wantNoTextToEnd(t *testing.T, s *stream) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(patience):
		t.Fatalf("the stream is still open after %v", patience)
	}
	for {
		if _, ok := s.next(patience); !ok {
			break
		}
	}
	wantNoText(t, s)
}

// TestTalk: the conversation is told to a phone that reads over an encrypted
// connection and to no other, no stream holds it, and nothing is left of it once
// it is no longer kept.
func TestTalk(t *testing.T) {
	logTime(t)
	d := startDeck(t)
	d.installHooks(t)
	client, _, _ := d.goOwn(t)
	read := append(slices.Clone(allRights), "read")
	reader := pairOffered(t, d.offerWith(t, d.tlsURL(""), client, map[string]any{"may": read}))
	other := pairOffered(t, d.offerWith(t, d.tlsURL(""), client, map[string]any{"may": allRights}))
	readers, others := reader.open(t), other.open(t)

	keep := func(on bool) {
		t.Helper()
		if was := d.setSetting(t, "talk", "keep", on); was != !on {
			t.Fatalf("keeping was %v before it was set to %v", was, on)
		}
	}
	keep(true)
	d.say(t, "first")
	entries := reader.wantTurn(t, "first")
	if later := reader.talk(t, entries[0].N); !slices.Equal(later.Entries, entries[1:]) {
		t.Fatalf("after the first entry: %+v", later.Entries)
	}
	status, data := other.askTalk(t, 0)
	wantRefused(t, "without read", status, data, msgNotMay)
	wantSilent(t, reader, startVolume-volumeStep, readers, others)

	// Switched off: what was there is gone and what is said is not kept.
	keep(false)
	reader.wantNothing(t, "switched off", false)
	d.say(t, "off")
	reader.wantNothing(t, "an answer while off", false)
	keep(true)
	reader.wantNothing(t, "switched on again", true)

	// The same with no request while it is off.
	d.say(t, "second")
	reader.wantTurn(t, "second")
	keep(false)
	keep(true)
	reader.wantNothing(t, "switched off and on", true)

	d.say(t, "third")
	reader.wantTurn(t, "third")
	wantSilent(t, reader, startVolume-2*volumeStep, readers, others)

	// Back to Wi-Fi: the same texts are there, but not for a plain connection.
	d.ownDo(t, "off")
	wantNoTextToEnd(t, readers)
	wantNoTextToEnd(t, others)
	wifi := pairOffered(t, d.offerWith(t, d.phoneURL(""), d.client, map[string]any{"may": read}))
	s := wifi.open(t)
	d.say(t, "wifi")
	status, data = wifi.askTalk(t, 0)
	wantRefused(t, "over plain Wi-Fi", status, data, msgNotTLS)
	wantSilent(t, wifi, startVolume-3*volumeStep, s)
}
