package main

// A switched-off script key in the whole program, spec 72.3. The script is a
// short command written here; it runs in a temporary folder, with an empty
// temporary folder as the home folder.

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"deck/internal/model"
)

// A switched-off script neither runs by itself nor on a tap. Turned on by a save,
// one with an interval runs at once.
func TestScriptKeyOff(t *testing.T) {
	logDuration(t)
	g := startAgent(t)
	token := editorToken(t, g)
	folder := t.TempDir()
	full := pairPhone(t, g.editor, token)
	// An hour: a second run comes from the save alone.
	scriptKeysSaved(t, g, token, folder, model.Action{Script: `echo run >> runs; echo ran`, Every: 3600})
	turn := func(off bool) {
		t.Helper()
		config := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
		pages := config.Config.Profiles[0].Pages
		pages[len(pages)-1].Keys[0].Off = off
		saveConfig(t, g.editor, token, config)
	}
	turn(true)
	runs := func() string {
		data, _ := os.ReadFile(filepath.Join(folder, "runs"))
		return string(data)
	}

	answering := full.stream(t)
	event(t, answering, model.EvWidgets, func(w model.Widgets) bool { _, ok := w.Items["k_script0"]; return ok })
	body := `{"rid":"off","keyId":"k_script0","held":false}`
	status, data := call(t, http.MethodPost, full.base+"/api/press", body,
		"X-Deck-Auth", signature(full.id, full.key, http.MethodPost, "/api/press", body))
	if status != http.StatusConflict {
		t.Errorf("a press: %d %s", status, data)
	}
	// Longer than a start takes: that nothing starts cannot be waited for.
	time.Sleep(500 * time.Millisecond)
	if got := runs(); got != "" {
		t.Fatalf("ran while off: %q", got)
	}

	turn(false)
	event(t, answering, model.EvWidgets, func(w model.Widgets) bool {
		v := w.Items["k_script0"]
		return v.At > 0 && len(v.Lines) == 1 && v.Lines[0] == "ran"
	})
	if got := runs(); got != "run\n" {
		t.Errorf("runs = %q", got)
	}
}
