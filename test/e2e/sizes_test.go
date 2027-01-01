//go:build e2e

package e2e

// The tests of key sizes and of the volume slider (section 51).

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// version4 is a config.json as a program before the sizes left it: its keys have
// no "w" and no "h". They are not listed in the order of their slots.
const version4 = `{
  "version": 4,
  "settings": {
    "port": 50000, "adminPort": 50001, "followApp": true, "keepAwake": true, "extraHosts": [],
    "claude": {"hold": "handoff", "claudePath": ""}, "codex": {"ask": true},
    "look": {"style": "matte", "theme": "graphite"}, "git": {"show": true, "github": false}
  },
  "projects": [], "prompts": [], "macros": [],
  "profiles": [{"id": "main", "name": "Main", "apps": [], "pages": [{"id": "apps", "name": "Apps", "kind": "keys", "keys": [
    {"id": "k_one", "slot": 0, "label": "One", "icon": {"type": "auto"}, "hold": false, "action": {"type": "system", "op": "volume.down"}},
    {"id": "k_two", "slot": 1, "label": "Two", "icon": {"type": "auto"}, "hold": false, "action": {"type": "system", "op": "volume.up"}},
    {"id": "k_three", "slot": 4, "label": "Three", "icon": {"type": "auto"}, "hold": false, "action": {"type": "system", "op": "volume.mute"}},
    {"id": "k_four", "slot": 2, "label": "Four", "icon": {"type": "auto"}, "hold": false, "action": {"type": "system", "op": "mic.mute"}}
  ]}]}]
}
`

// sizedKey is what a test of the sizes looks at in a key, stored or shown to a
// phone. A stored key has no place upright.
type sizedKey struct {
	ID   string `json:"id"`
	Slot int    `json:"slot"`
	Up   int    `json:"up"`
	W    int    `json:"w"`
	H    int    `json:"h"`
}

type sizedProfiles []struct {
	Pages []struct {
		Keys []sizedKey `json:"keys"`
	} `json:"pages"`
}

type sizedLayout struct {
	Profiles sizedProfiles `json:"profiles"`
}

// firstPage is the keys of the first page of the first profile.
func (p sizedProfiles) firstPage(t *testing.T) []sizedKey {
	t.Helper()
	if len(p) == 0 || len(p[0].Pages) == 0 {
		t.Fatalf("there is no page: %+v", p)
	}
	return p[0].Pages[0].Keys
}

// storedConfig is what is stored: the editor's answer and the file.
func (d *deck) storedConfig(t *testing.T) (answer, file []byte) {
	t.Helper()
	file, err := os.ReadFile(filepath.Join(d.data, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return d.admin(t, "GET", "/admin/config", nil), file
}

// saveFirstPage saves the configuration with these keys on its first page
// through the editor's route and returns the answer as it is.
func (d *deck) saveFirstPage(t *testing.T, keys []map[string]any) (int, []byte) {
	t.Helper()
	envelope := decode[struct {
		Rev    int            `json:"rev"`
		Config map[string]any `json:"config"`
	}](t, d.admin(t, "GET", "/admin/config", nil))
	profile := envelope.Config["profiles"].([]any)[0].(map[string]any)
	profile["pages"].([]any)[0].(map[string]any)["keys"] = keys
	return d.adminTry(t, "PUT", "/admin/config", map[string]any{"rev": envelope.Rev, "config": envelope.Config})
}

// sized is key with another size.
func sized(id string, slot, w, h int, action map[string]any) map[string]any {
	k := key(id, slot, false, action)
	k["w"], k["h"] = w, h
	return k
}

// nextLayout reads an open stream up to the next layout event. A hello would
// mean that the stream had begun again.
func nextLayout(t *testing.T, s *stream) sizedLayout {
	t.Helper()
	started := time.Now()
	for {
		ev, ok := s.next(patience - time.Since(started))
		if !ok {
			t.Fatalf("no layout after %v; newest layout event: %s", time.Since(started), s.last["layout"])
		}
		switch ev.name {
		case "hello":
			t.Fatalf("a new hello while waiting for a layout: %s", ev.data)
		case "layout":
			return decode[sizedLayout](t, ev.data)
		}
	}
}

// TestSizes: a stored version 4 opens with every key 1×1 in the places of today,
// a larger key saved in the editor reaches an open stream, and a size or a place
// that isn't allowed is refused and changes nothing.
func TestSizes(t *testing.T) {
	d := startDeck(t)
	d.stop(t)
	if err := os.WriteFile(filepath.Join(d.data, "config.json"), []byte(version4), 0o600); err != nil {
		t.Fatal(err)
	}
	d.restart(t)

	stored := decode[struct {
		Config struct {
			Version  int           `json:"version"`
			Profiles sizedProfiles `json:"profiles"`
		} `json:"config"`
	}](t, d.admin(t, "GET", "/admin/config", nil))
	if stored.Config.Version != 13 {
		t.Fatalf("version %d, want 13", stored.Config.Version)
	}
	// Each takes the first free place off the card's, in the order of the old ones.
	want := []sizedKey{
		{ID: "k_one", Slot: 2, W: 1, H: 1},
		{ID: "k_two", Slot: 3, W: 1, H: 1},
		{ID: "k_three", Slot: 5, W: 1, H: 1},
		{ID: "k_four", Slot: 4, W: 1, H: 1},
	}
	if got := stored.Config.Profiles.firstPage(t); !slices.Equal(got, want) {
		t.Fatalf("keys of the version 4 file:\n%+v\nwant\n%+v", got, want)
	}

	// The phone gets them in the order of their slots, with their places upright.
	p := d.pair(t)
	s := p.open(t)
	shown := []sizedKey{
		{ID: "k_one", Slot: 2, Up: 2, W: 1, H: 1},
		{ID: "k_two", Slot: 3, Up: 5, W: 1, H: 1},
		{ID: "k_four", Slot: 4, Up: 6, W: 1, H: 1},
		{ID: "k_three", Slot: 5, Up: 7, W: 1, H: 1},
	}
	if got := decode[sizedLayout](t, s.last["layout"]).Profiles.firstPage(t); !slices.Equal(got, shown) {
		t.Fatalf("layout of the version 4 file:\n%+v\nwant\n%+v", got, shown)
	}

	// A 2×2 key saved in the editor reaches the stream that is already open.
	system := map[string]any{"type": "system", "op": "volume.mute"}
	keys := []map[string]any{
		sized("k_one", 2, 1, 1, system),
		sized("k_two", 3, 1, 1, system),
		sized("k_three", 5, 1, 1, system),
		sized("k_four", 4, 1, 1, system),
		sized("k_big", 8, 2, 2, system),
	}
	if status, data := d.saveFirstPage(t, keys); status != http.StatusOK {
		t.Fatalf("save a 2×2 key: %d %s", status, data)
	}
	// Upright it lies below the single keys, in the fourth row.
	shown = append(shown, sizedKey{ID: "k_big", Slot: 8, Up: 9, W: 2, H: 2})
	if got := nextLayout(t, s).Profiles.firstPage(t); !slices.Equal(got, shown) {
		t.Fatalf("layout after saving a 2×2 key:\n%+v\nwant\n%+v", got, shown)
	}

	answer, file := d.storedConfig(t)
	for _, c := range []struct {
		what          string
		key           map[string]any // added to keys, as the sixth
		path, message string
	}{
		// Slot 15 is the lower right cell of k_big.
		{"an overlap", sized("k_over", 15, 1, 1, system),
			"profiles[0].pages[0].keys[5].slot", "Slot is taken"},
		{"a slider one high", sized("k_low", 16, 1, 1, map[string]any{"type": "slider.volume"}),
			"profiles[0].pages[0].keys[5].h", "A slider is two keys high"},
	} {
		status, data := d.saveFirstPage(t, append(slices.Clone(keys), c.key))
		wantError(t, status, data, http.StatusUnprocessableEntity, "invalid")
		refusal := decode[struct {
			Message string `json:"message"`
			Path    string `json:"path"`
		}](t, data)
		if refusal.Message != c.message || refusal.Path != c.path {
			t.Fatalf("save %s: %s, want %q at %s", c.what, data, c.message, c.path)
		}
		nowAnswer, nowFile := d.storedConfig(t)
		if !bytes.Equal(nowAnswer, answer) || !bytes.Equal(nowFile, file) {
			t.Fatalf("after the refused %s the stored configuration is another:\n%s", c.what, nowAnswer)
		}
	}
}

// soundState is the part of a state event that says what the sound is.
type soundState struct {
	Front string `json:"front"`
	Audio struct {
		Volume int  `json:"volume"`
		Muted  bool `json:"muted"`
	} `json:"audio"`
}

// awaitSound waits until the stream says that the sound is like this.
func awaitSound(t *testing.T, s *stream, volume int, muted bool) {
	t.Helper()
	await(t, s, "state", fmt.Sprintf("volume %d, muted %v", volume, muted), func(st soundState) bool {
		return st.Audio.Volume == volume && st.Audio.Muted == muted
	})
}

// trySlide moves the slider of a key and returns the answer as it is. Without a
// value, the request has none.
func (p *phone) trySlide(t *testing.T, keyID string, value ...int) (int, []byte) {
	t.Helper()
	body := map[string]any{"rid": newRID(), "keyId": keyID}
	if len(value) > 0 {
		body["value"] = value[0]
	}
	return p.call(t, "POST", "/api/slide", body)
}

// slide is trySlide for a value that must be accepted.
func (p *phone) slide(t *testing.T, keyID string, value int) {
	t.Helper()
	status, data := p.trySlide(t, keyID, value)
	if status != http.StatusOK || decode[actionResponse](t, data).Status != "ok" {
		t.Fatalf("slide to %d: %d %s", value, status, data)
	}
}

// wantRefusal checks that an answer is the given failure with the given text.
func wantRefusal(t *testing.T, status int, data []byte, wantStatus int, code, message string) {
	t.Helper()
	wantError(t, status, data, wantStatus, code)
	if got := decode[apiError](t, data).Message; got != message {
		t.Fatalf("answer %s, want %q", data, message)
	}
}

// TestSlide: the slider sets the volume and unmutes above 0. What it refuses
// leaves the sound as it was.
func TestSlide(t *testing.T) {
	d := startDeck(t)
	d.addPage(t, []map[string]any{
		key("k_mute", 2, false, map[string]any{"type": "system", "op": "volume.mute"}),
		sized("k_slide", 3, 1, 2, map[string]any{"type": "slider.volume"}),
		key("k_git", 4, false, map[string]any{"type": "widget.git"}),
	}, nil)
	p := d.pair(t)
	s := p.open(t)
	awaitSound(t, s, startVolume, false)
	mute := func() { p.press(t, newRID(), "k_mute", false) }

	mute()
	awaitSound(t, s, startVolume, true)
	p.slide(t, "k_slide", 40)
	awaitSound(t, s, 40, false)

	mute()
	awaitSound(t, s, 40, true)
	p.slide(t, "k_slide", 0)
	awaitSound(t, s, 0, true)

	// Muted at a volume that is neither end, so that a refused request which
	// had an effect after all would show.
	p.slide(t, "k_slide", 25)
	awaitSound(t, s, 25, false)
	mute()
	awaitSound(t, s, 25, true)

	const invalid = "The request isn't valid"
	status, data := p.trySlide(t, "k_slide", 101)
	wantRefusal(t, status, data, http.StatusBadRequest, "invalid", invalid)
	status, data = p.trySlide(t, "k_slide", -1)
	wantRefusal(t, status, data, http.StatusBadRequest, "invalid", invalid)
	status, data = p.trySlide(t, "k_slide")
	wantRefusal(t, status, data, http.StatusBadRequest, "invalid", invalid)
	status, data = p.trySlide(t, "k_git", 60)
	wantRefusal(t, status, data, http.StatusBadRequest, "invalid", "This key isn't a slider")

	viewer := pairOffered(t, d.offerMay(t))
	status, data = viewer.trySlide(t, "k_slide", 60)
	wantRefusal(t, status, data, http.StatusForbidden, "forbidden", "Not allowed on this phone")

	// The state that shows Calendar in front was read after all of the above.
	p.press(t, newRID(), calendarKey, false)
	after := await(t, s, "state", "Calendar in front", func(st soundState) bool { return st.Front == calendarID })
	if after.Audio.Volume != 25 || !after.Audio.Muted {
		t.Fatalf("after the refused requests: %+v, want volume 25, muted", after.Audio)
	}
}
