//go:build e2e

package e2e

// The tests of what each phone may do (section 41).

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// allRights is what "Full control" gives (section 41.1).
var allRights = []string{"keys", "macros", "approve", "sessions"}

// The macro's key and the background session that mayDeck adds.
const (
	proofKey  = "k_may"
	sessionID = "session-one"
	shortID   = "abcd1234"
)

// mayDeck starts a deck with something for every right to act on: hooks for a
// request, a key whose macro writes a line into proof, and a session that can
// be stopped.
func mayDeck(t *testing.T) (d *deck, proof string) {
	t.Helper()
	d = startDeck(t)
	d.installHooks(t)
	proof = filepath.Join(t.TempDir(), "proof.txt")
	d.addPage(t,
		[]map[string]any{key(proofKey, 2, false, map[string]any{"type": "macro", "macro": "m_may"})},
		[]map[string]any{macro("m_may", map[string]any{"type": "shell", "script": "echo ran >> '" + proof + "'"})})
	roster, err := json.Marshal([]map[string]any{{
		"id": shortID, "cwd": "/Users/me/Work/api", "kind": "background",
		"startedAt": time.Now().UnixMilli(), "sessionId": sessionID, "state": "working",
	}})
	if err != nil {
		t.Fatal(err)
	}
	d.setRoster(t, string(roster))
	return d, proof
}

func awaitSession(t *testing.T, s *stream) {
	t.Helper()
	await(t, s, "state", "the session", func(st stateEvent) bool {
		return len(st.Sessions) == 1 && st.Sessions[0].ID == sessionID && st.Sessions[0].CanStop
	})
}

// stopSession asks to stop the session.
func (p *phone) stopSession(t *testing.T) (int, []byte) {
	t.Helper()
	return p.call(t, "POST", "/api/session",
		map[string]any{"rid": newRID(), "sessionId": sessionID, "op": "stop", "held": true})
}

// wantForbidden checks that an answer is the refusal of a missing right.
func wantForbidden(t *testing.T, status int, data []byte) {
	t.Helper()
	wantError(t, status, data, http.StatusForbidden, "forbidden")
}

// tryPress presses a key and returns the answer as it is.
func (p *phone) tryPress(t *testing.T, keyID string) (int, []byte) {
	t.Helper()
	return p.call(t, "POST", "/api/press", map[string]any{"rid": newRID(), "keyId": keyID, "held": false})
}

// volumeNow opens Calendar, waits until the stream shows it in front and
// returns the volume of that state, which every earlier press has gone into.
func volumeNow(t *testing.T, p *phone, s *stream) int {
	t.Helper()
	p.press(t, newRID(), calendarKey, false)
	return await(t, s, "state", "Calendar in front", func(st stateEvent) bool { return st.Front == calendarID }).Audio.Volume
}

// worksFully uses the rights keys, macros and sessions, and checks that each
// thing happened exactly once since the deck was started: an earlier press or
// stop that was refused has left no trace.
func worksFully(t *testing.T, d *deck, p *phone, s *stream, proof string) {
	t.Helper()
	awaitSession(t, s)

	p.press(t, newRID(), quieterKey, false)
	if volume := volumeNow(t, p, s); volume != startVolume-volumeStep {
		t.Fatalf("volume %d, want %d", volume, startVolume-volumeStep)
	}

	answer := p.press(t, newRID(), proofKey, false)
	if answer.Status != "started" || answer.RunID == "" {
		t.Fatalf("the macro's key: %+v", answer)
	}
	state := await(t, s, "state", "the run ends", func(st stateEvent) bool {
		return slices.ContainsFunc(st.Runs, func(r runView) bool { return r.ID == answer.RunID && r.Status != "running" })
	})
	if len(state.Runs) != 1 || state.Runs[0].Status != "ok" {
		t.Fatalf("runs: %+v", state.Runs)
	}
	if got, err := os.ReadFile(proof); err != nil || string(got) != "ran\n" {
		t.Fatalf("the script's file: %q, %v", got, err)
	}

	if status, data := p.stopSession(t); status != http.StatusOK {
		t.Fatalf("stop: %d %s", status, data)
	}
	if got, err := os.ReadFile(d.roster + ".stopped"); err != nil || string(got) != shortID+"\n" {
		t.Fatalf("sessions stopped: %q, %v", got, err)
	}
}

// TestViewOnly: a phone paired with a "View only" code can do nothing on the
// computer and sees no text of a request.
func TestViewOnly(t *testing.T) {
	d, proof := mayDeck(t)
	viewer := pairOffered(t, d.offerMay(t))
	if got := d.devices(t); len(got) != 1 || got[0].May == nil || len(got[0].May) != 0 {
		t.Fatalf("devices: %+v", got)
	}
	seen := viewer.open(t)
	if may := decode[helloEvent](t, seen.last["hello"]).Device.May; may == nil || len(may) != 0 {
		t.Fatalf("hello: %s", seen.last["hello"])
	}
	awaitSession(t, seen)

	status, data := viewer.tryPress(t, quieterKey)
	wantForbidden(t, status, data)
	status, data = viewer.tryPress(t, proofKey)
	wantForbidden(t, status, data)
	status, data = viewer.stopSession(t)
	wantForbidden(t, status, data)
	for _, made := range []string{proof, d.roster + ".stopped"} {
		if _, err := os.Stat(made); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("something was done: %s (%v)", filepath.Base(made), err)
		}
	}

	// Only this phone: the request goes back to the computer without waiting.
	h := d.hook(t, "PermissionRequest", "permission-bash")
	// The bound is what is checked.
	out := h.finish(t, noHold)
	took(t, "a hook with only a view-only phone", h.ended.Sub(h.started), noHold)
	wantOutput(t, out, nil)
	// An agent that was not reached would give the same empty output.
	eventually(t, "the request in the log", func() bool {
		return strings.Contains(d.errOut.String(), "event=PermissionRequest")
	})

	// With a phone that may answer, the request is held and shown to it alone.
	full := d.pair(t)
	answering := full.open(t)
	h = d.hook(t, "PermissionRequest", "permission-bash")
	item := awaitItem(t, answering)
	rev := decode[approvalsEvent](t, answering.last["approvals"]).Rev
	theirs := await(t, seen, "approvals", "the list with the request's number",
		func(a approvalsEvent) bool { return a.Rev == rev })
	if len(theirs.Items) != 0 {
		t.Fatalf("the view-only phone got %d requests", len(theirs.Items))
	}
	// Nor can it answer one whose ID it knows.
	status, data = viewer.decide(t, item.ID, "allow", false, nil)
	wantForbidden(t, status, data)
	if !h.running() {
		t.Fatalf("the hook did not wait: %q", h.out.String())
	}
	full.mustDecide(t, item.ID, "allow", false, nil)
	wantOutput(t, h.finish(t, patience), golden(t, "allow"))
	awaitNoItem(t, answering)

	// What was refused had no effect: with the other phone, each happens once.
	worksFully(t, d, full, answering, proof)
}

// wantKicked checks that the program ends the stream.
func wantKicked(t *testing.T, s *stream, started time.Time) {
	t.Helper()
	// The bound is what is checked.
	select {
	case <-s.done:
		took(t, "end of the stream after a change of rights", s.ended.Sub(started), streamEnd)
	case <-time.After(streamEnd):
		t.Fatalf("the stream is still open %v after a change of rights", time.Since(started))
	}
}

// TestRightsChange: a change in the editor ends the phone's stream, and after
// reconnecting the phone has the new rights, fewer or more.
func TestRightsChange(t *testing.T) {
	d := startDeck(t)
	p := d.pair(t)
	s := p.open(t)

	// change sets the rights and returns the phone's next stream.
	change := func(may ...string) *stream {
		t.Helper()
		started := time.Now()
		d.setMay(t, p.id, may...)
		wantKicked(t, s, started)
		if got := d.devices(t); len(got) != 1 || !slices.Equal(got[0].May, may) {
			t.Fatalf("devices: %+v, want the rights %v", got, may)
		}
		next := p.open(t)
		told := decode[helloEvent](t, next.last["hello"]).Device.May
		if told == nil || !slices.Equal(told, may) {
			t.Fatalf("hello: %s, want the rights %v", next.last["hello"], may)
		}
		return next
	}

	p.press(t, newRID(), quieterKey, false)

	s = change()
	status, data := p.tryPress(t, quieterKey)
	wantForbidden(t, status, data)

	s = change(allRights...)
	p.press(t, newRID(), quieterKey, false)
	// Two presses counted, the refused one between them did not.
	if volume := volumeNow(t, p, s); volume != startVolume-2*volumeStep {
		t.Fatalf("volume %d, want %d", volume, startVolume-2*volumeStep)
	}
}

// deviceFile is what a test may know of devices.json: the file holds device
// keys, so nothing else of it is kept or shown.
type deviceFile struct {
	Version int `json:"version"`
	Devices []struct {
		May []string `json:"may"`
	} `json:"devices"`
}

func (d *deck) deviceFile(t *testing.T) deviceFile {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(d.data, "devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f deviceFile
	if json.Unmarshal(data, &f) != nil {
		t.Fatal("devices.json is not a device list")
	}
	return f
}

// toVersion1 rewrites devices.json as a program before the rights left it:
// version 1, without "may". The program must not run.
func (d *deck) toVersion1(t *testing.T) {
	t.Helper()
	path := filepath.Join(d.data, "devices.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]json.RawMessage
	var devices []map[string]json.RawMessage
	if json.Unmarshal(data, &file) != nil || json.Unmarshal(file["devices"], &devices) != nil || len(devices) == 0 {
		t.Fatal("devices.json is not a list of devices")
	}
	for _, device := range devices {
		if _, ok := device["may"]; !ok {
			t.Fatal(`a device without "may" in the file`)
		}
		delete(device, "may")
	}
	file["version"] = json.RawMessage("1")
	if file["devices"], err = json.Marshal(devices); err != nil {
		t.Fatal("the devices could not be written")
	}
	if data, err = json.Marshal(file); err != nil {
		t.Fatal("the file could not be written")
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestOldDevices: a phone paired before there were rights keeps all of them,
// and the file becomes version 2 at the next write.
func TestOldDevices(t *testing.T) {
	d, proof := mayDeck(t)
	p := d.pair(t)
	d.stop(t)
	d.toVersion1(t)
	d.restart(t)
	// Reading the file does not write it.
	if f := d.deviceFile(t); f.Version != 1 || len(f.Devices) != 1 || f.Devices[0].May != nil {
		t.Fatalf("devices.json after the start: %+v", f)
	}
	if got := d.devices(t); len(got) != 1 || got[0].ID != p.id || !slices.Equal(got[0].May, allRights) {
		t.Fatalf("devices: %+v", got)
	}

	again := p.at(d.phoneURL(""), d.client)
	// Opening a stream notes when the phone was seen: the next write.
	s := again.open(t)
	if told := decode[helloEvent](t, s.last["hello"]).Device.May; !slices.Equal(told, allRights) {
		t.Fatalf("hello: %s", s.last["hello"])
	}
	eventually(t, "devices.json as version 2", func() bool { return d.deviceFile(t).Version == 2 })
	if f := d.deviceFile(t); len(f.Devices) != 1 || !slices.Equal(f.Devices[0].May, allRights) {
		t.Fatalf("devices.json after the write: %+v", f)
	}

	worksFully(t, d, again, s, proof)
	h := d.hook(t, "PermissionRequest", "permission-bash")
	item := awaitItem(t, s)
	again.mustDecide(t, item.ID, "allow", false, nil)
	wantOutput(t, h.finish(t, patience), golden(t, "allow"))
}
