//go:build e2e

package e2e

// Keyboard shortcuts, stored text and media keys (sections 75 and 91) from end
// to end.
//
// No key is sent and nothing asks for a permission. The program runs with -fake
// and -input-file: its made-up system only writes what would be sent into a file
// in the test's own folder. The program refuses -input-file without -fake, so
// this test cannot start one that sends. It never has the program ask for the
// permission, which would be a line in that file.

import (
	"bytes"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"deck/internal/model"
)

const (
	// The stored text has 60 characters, with an accent, an emoji and a line
	// break. It and the stored shortcut occur nowhere else.
	storedText  = "MARK-typed: café 🚀 now\nMARK-second line, and then Return key"
	storedKeys  = "cmd+alt+f7"
	storedSigns = "⌘⌥F7" // what a phone is shown of the shortcut

	frontID = "com.apple.Notes"    // in front on the made-up system
	otherID = "com.apple.TextEdit" // another app of it, not in front

	// The lines of the file, as the program writes them.
	textLine  = `{"text":"MARK-typed: café 🚀 now\nMARK-second line, and then Return key","enter":true,"app":"` + frontID + `"}`
	keysLine  = `{"keys":"` + storedKeys + `","app":"*"}`
	playLine  = `{"media":"media.play"}`
	macroLine = `{"media":"media.next"}`

	msgNoRight      = "Not allowed on this phone"
	msgNotEncrypted = "Needs an encrypted connection"
	msgNotOnThisMac = "Not allowed on this Mac"
	msgOnlyInOther  = "Only in TextEdit"
)

// The keys of TestInput.
const (
	textKey  = "k_text"  // types the text, only in the app in front
	keysKey  = "k_keys"  // presses the shortcut, in any app
	mediaKey = "k_media" // play or pause
	stepKey  = "k_step"  // a macro with a media step
	otherKey = "k_other" // types the text, only in another app
	offKey   = "k_off"   // the shortcut, switched off
)

// switchInput turns "Let keys type and press shortcuts" on or off, as the editor
// does.
func (d *deck) switchInput(t *testing.T, on bool) {
	t.Helper()
	d.changeConfig(t, func(config map[string]any) {
		config["settings"].(map[string]any)["input"] = map[string]any{"on": on}
	})
}

// everything reads a stream to its end and returns what all its events held.
func everything(t *testing.T, s *stream) []byte {
	t.Helper()
	for {
		if _, ok := s.next(patience); !ok {
			break
		}
	}
	select {
	case <-s.done:
	case <-time.After(patience):
		t.Fatalf("the stream has not ended after %v", patience)
	}
	var all []byte
	for _, ev := range s.all {
		all = append(append(all, ev.data...), '\n')
	}
	return all
}

// TestInput: what a press sends is noted exactly, and what is refused is not.
func TestInput(t *testing.T) {
	logTime(t)
	if n := utf8.RuneCountInString(storedText); n != 60 {
		t.Fatalf("the text has %d characters, want 60", n)
	}
	sent := filepath.Join(t.TempDir(), "sent")
	ts := newTailscale(t)
	d := startDeck(t, "-tailscale", ts.bin, "-input-file", sent)

	text := func(app string) map[string]any {
		return map[string]any{"type": "input.text", "text": storedText, "enter": true, "app": app}
	}
	shortcut := map[string]any{"type": "input.keys", "keys": storedKeys, "app": "*"}
	off := key(offKey, 5, false, shortcut)
	off["off"] = true
	d.addPage(t,
		[]map[string]any{
			// A text that presses Return is held, as the editor saves it.
			key(textKey, 0, true, text(frontID)),
			key(keysKey, 1, false, shortcut),
			key(mediaKey, 2, false, map[string]any{"type": "system", "op": "media.play"}),
			key(stepKey, 3, false, map[string]any{"type": "macro", "macro": "m_step"}),
			key(otherKey, 4, true, text(otherID)),
			off,
		},
		[]map[string]any{macro("m_step", map[string]any{"type": "system", "op": "media.next"})})
	d.switchInput(t, true)

	// The file is compared as a whole after every press.
	var want string
	wantSent := func(when string) {
		t.Helper()
		got, err := os.ReadFile(sent)
		if err != nil || string(got) != want {
			t.Fatalf("%s, the file (read error: %v):\n%swant:\n%s", when, err, got, want)
		}
	}
	var answers bytes.Buffer
	press := func(p *phone, keyID string) (int, []byte) {
		t.Helper()
		status, data := p.call(t, "POST", "/api/press", map[string]any{"rid": newRID(), "keyId": keyID, "held": true})
		answers.Write(data)
		return status, data
	}
	sends := func(p *phone, keyID, line string) {
		t.Helper()
		status, data := press(p, keyID)
		if status != http.StatusOK || decode[actionResponse](t, data).Status != "ok" {
			t.Fatalf("%s: %d %s", keyID, status, data)
		}
		want += line + "\n"
		wantSent("after " + keyID)
	}
	refused := func(what string, p *phone, keyID string, wantStatus int, code, message string) {
		t.Helper()
		status, data := press(p, keyID)
		got := decode[apiError](t, data)
		if status != wantStatus || got.Error != code || got.Message != message {
			t.Fatalf("%s, %s: %d %s, want %d %q %q", what, keyID, status, data, wantStatus, code, message)
		}
		wantSent(what + ", " + keyID)
	}
	// open opens a phone's deck and checks whether it is told that it may type.
	open := func(p *phone, mayType bool) *stream {
		t.Helper()
		s := p.open(t)
		hello := decode[helloEvent](t, s.last["hello"])
		if slices.Contains(hello.Device.May, model.MayType) != mayType ||
			!slices.Contains(hello.Device.May, model.MayKeys) {
			t.Fatalf("the hello gives the rights %v; type wanted: %v", hello.Device.May, mayType)
		}
		return s
	}

	// Plain Wi-Fi, with one phone that has the right to type and one that has
	// only that to the keys.
	typist := pairOffered(t, d.offerMay(t, model.MayKeys, model.MayType))
	viewer := pairOffered(t, d.offerMay(t, model.MayKeys))
	// Over a plain connection the right to type is left out of the hello.
	typistPlain, viewerPlain := open(typist, false), open(viewer, false)
	await(t, typistPlain, "state", "Notes in front", func(st stateEvent) bool { return st.Front == frontID })
	wantSent("before any press")

	refused("over plain Wi-Fi", typist, textKey, http.StatusForbidden, "forbidden", msgNotEncrypted)
	refused("over plain Wi-Fi", typist, keysKey, http.StatusForbidden, "forbidden", msgNotEncrypted)
	refused("without the right", viewer, textKey, http.StatusForbidden, "forbidden", msgNoRight)
	refused("without the right", viewer, keysKey, http.StatusForbidden, "forbidden", msgNoRight)
	// A media key needs only the right to the keys, and no encryption.
	sends(viewer, mediaKey, playLine)

	// The private connection: TLS through the stand-in for Tailscale. Switching
	// to it removes the phones, so two are paired anew.
	d.goPrivate(t)
	client := startProxy(t, d.port)
	full := pairOffered(t, d.offerWith(t, privateURL, client,
		map[string]any{"may": []string{model.MayKeys, model.MayMacros, model.MayType}}))
	// Without a body a phone gets "Full control", which does not hold "type".
	other := pairOffered(t, d.offerAt(t, privateURL, client))
	fullDeck, otherDeck := open(full, true), open(other, false)

	sends(full, textKey, textLine)
	sends(full, keysKey, keysLine)

	// A macro answers before its step has run.
	status, data := press(full, stepKey)
	if status != http.StatusOK || decode[actionResponse](t, data).Status != "started" {
		t.Fatalf("%s: %d %s", stepKey, status, data)
	}
	want += macroLine + "\n"
	eventually(t, "the macro's step is noted", func() bool {
		got, err := os.ReadFile(sent)
		return err == nil && len(got) >= len(want)
	})
	wantSent("after the macro")

	refused("without the right", other, textKey, http.StatusForbidden, "forbidden", msgNoRight)
	refused("without the right", other, keysKey, http.StatusForbidden, "forbidden", msgNoRight)
	// Notes is in front.
	refused("only in another app", full, otherKey, http.StatusInternalServerError, "failed", msgOnlyInOther)
	refused("key switched off", full, offKey, http.StatusConflict, "conflict", msgOff)

	d.switchInput(t, false)
	for _, keyID := range []string{textKey, keysKey, mediaKey} {
		refused("switch off", full, keyID, http.StatusInternalServerError, "failed", msgNotOnThisMac)
	}

	// The program was never asked to ask macOS.
	input := decode[model.InputStatus](t, d.admin(t, "GET", "/admin/input", nil))
	if input.On || input.Asked {
		t.Fatalf("at the end: %+v", input)
	}

	// Once the program has ended, its file, its log and the streams are whole.
	d.stop(t)
	wantSent("at the end")
	if strings.Contains(want, `"ask"`) {
		t.Fatal("the file has an ask")
	}
	if info, err := os.Stat(sent); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the file: %v, %v", info, err)
	}

	log := d.out.String() + d.errOut.String()
	err := filepath.WalkDir(filepath.Join(d.data, "logs"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		log += string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var events []byte
	for _, s := range []*stream{typistPlain, viewerPlain, fullDeck, otherDeck} {
		events = append(events, everything(t, s)...)
	}
	// Else a search that finds nothing would say nothing.
	if !strings.Contains(log, "action failed") || !strings.Contains(log, msgOnlyInOther) {
		t.Fatalf("the refused presses are not in the log:\n%s", log)
	}
	if !bytes.Contains(events, []byte(`"text":"`+storedSigns+`"`)) {
		t.Fatal("no event shows the shortcut's signs")
	}
	for _, mark := range []string{"MARK-typed", "MARK-second", storedKeys} {
		for where, held := range map[string]string{
			"the log": log, "an event": string(events), "an answer to a press": answers.String(),
		} {
			if strings.Contains(held, mark) {
				t.Errorf("%s holds %q", where, mark)
			}
		}
	}
}
