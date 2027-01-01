//go:build e2e

package e2e

// The looks of section 46: one saved in the editor reaches a phone's open
// stream, only the fixed words are accepted, and the files that dress a phone
// come from the phone's port and not from the setup page's.

import (
	"net/http"
	"testing"
	"time"
)

type lookWords struct {
	Theme string `json:"theme"`
}

// lookLayout is the part of a layout event that says how the deck looks.
type lookLayout struct {
	Rev  int       `json:"rev"`
	Look lookWords `json:"look"`
}

// saveLook saves the configuration with this look, a lookWords or what is not
// one, through the editor's route and returns the answer as it is.
func (d *deck) saveLook(t *testing.T, look any) (int, []byte) {
	t.Helper()
	envelope := decode[struct {
		Rev    int            `json:"rev"`
		Config map[string]any `json:"config"`
	}](t, d.admin(t, "GET", "/admin/config", nil))
	envelope.Config["settings"].(map[string]any)["look"] = look
	return d.adminTry(t, "PUT", "/admin/config", map[string]any{"rev": envelope.Rev, "config": envelope.Config})
}

// mustSaveLook is saveLook for a look that must be accepted. It returns the
// revision that was saved.
func (d *deck) mustSaveLook(t *testing.T, look lookWords) int {
	t.Helper()
	status, data := d.saveLook(t, look)
	if status != http.StatusOK {
		t.Fatalf("save %+v: %d %s", look, status, data)
	}
	return decode[struct {
		Rev int `json:"rev"`
	}](t, data).Rev
}

// storedLook is the revision and the look of the configuration that the editor
// is shown.
func (d *deck) storedLook(t *testing.T) lookLayout {
	t.Helper()
	envelope := decode[struct {
		Rev    int `json:"rev"`
		Config struct {
			Settings struct {
				Look lookWords `json:"look"`
			} `json:"settings"`
		} `json:"config"`
	}](t, d.admin(t, "GET", "/admin/config", nil))
	return lookLayout{Rev: envelope.Rev, Look: envelope.Config.Settings.Look}
}

// layoutAt reads an open stream up to the layout of revision rev and returns its
// look. A layout of an earlier revision must still have the look before, and a
// hello would mean that the stream had begun again.
func layoutAt(t *testing.T, s *stream, rev int, before lookWords) lookWords {
	t.Helper()
	started := time.Now()
	for {
		ev, ok := s.next(patience - time.Since(started))
		if !ok {
			t.Fatalf("no layout of revision %d after %v; newest layout event: %s", rev, time.Since(started), s.last["layout"])
		}
		switch ev.name {
		case "hello":
			t.Fatalf("a new hello while waiting for the layout of revision %d: %s", rev, ev.data)
		case "layout":
			layout := decode[lookLayout](t, ev.data)
			if layout.Rev == rev {
				return layout.Look
			}
			if layout.Rev > rev || layout.Look != before {
				t.Fatalf("waiting for revision %d with the look %+v before it: %s", rev, before, ev.data)
			}
		}
	}
}

func TestLook(t *testing.T) {
	d := startDeck(t)
	p := d.pair(t)
	s := p.open(t)

	plain := lookWords{Theme: "tide"}
	moss := lookWords{Theme: "moss"}
	// Moss has no files of its own: a phone is told of a made look.
	shown := lookWords{Theme: "made"}
	if first := decode[lookLayout](t, s.last["layout"]); first.Look != plain {
		t.Fatalf("the look of a new data folder: %+v, want %+v", first.Look, plain)
	}

	// Saved in the editor, it reaches the stream that is already open.
	rev := d.mustSaveLook(t, moss)
	if got := layoutAt(t, s, rev, plain); got != shown {
		t.Fatalf("the layout after saving: %+v, want %+v", got, shown)
	}

	// Only the fixed words are accepted.
	saved := d.storedLook(t)
	if saved.Rev != rev || saved.Look != moss {
		t.Fatalf("stored: %+v, want revision %d with %+v", saved, rev, moss)
	}
	for _, c := range []struct {
		look          any
		status        int
		message, path string
	}{
		{lookWords{Theme: "sepia"}, http.StatusUnprocessableEntity, "Unknown value", "settings.look.theme"},
		// A look has no style: a further field is refused with the whole request.
		{map[string]string{"theme": moss.Theme, "style": "glass"}, http.StatusBadRequest, "The request isn't valid", ""},
	} {
		status, data := d.saveLook(t, c.look)
		wantError(t, status, data, c.status, "invalid")
		answer := decode[struct {
			Message string `json:"message"`
			Path    string `json:"path"`
		}](t, data)
		if answer.Message != c.message || answer.Path != c.path {
			t.Fatalf("save %+v: %s, want %q at %q", c.look, data, c.message, c.path)
		}
		if got := d.storedLook(t); got != saved {
			t.Fatalf("after the refused %+v: %+v, want %+v", c.look, got, saved)
		}
	}

	// And back to the default. A layout that a refused save had sent would be
	// read on the way.
	rev = d.mustSaveLook(t, plain)
	if got := layoutAt(t, s, rev, shown); got != plain {
		t.Fatalf("the layout after saving the default again: %+v, want %+v", got, plain)
	}

	// The files that dress a phone are on its port.
	for _, path := range []string{"/s/extra/mono.css", "/s/extra/sheets.js", "/s/extra/session.js"} {
		if status, data := send(t, d.client, "GET", d.phoneURL(path), nil, nil); status != http.StatusOK {
			t.Errorf("phone port, %s: %d %.120s", path, status, data)
		}
	}
	// The setup page's port, open during a setup, has none of them. It does serve
	// the shared files, so it is the setup page's server that answers.
	if v := d.ownDo(t, "prepare"); v.State != "setup" || v.Setup == nil {
		t.Fatalf("prepare: %+v", v)
	}
	if status, data := send(t, d.client, "GET", d.setupURL("/s/shared/tokens.css"), nil, nil); status != http.StatusOK {
		t.Fatalf("setup port, tokens.css: %d %.120s", status, data)
	}
	status, data := send(t, d.client, "GET", d.setupURL("/s/extra/mono.css"), nil, nil)
	wantError(t, status, data, http.StatusNotFound, "notfound")
}
