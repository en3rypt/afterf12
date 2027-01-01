package style

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"testing"

	"deck/internal/model"
)

// golden.json holds the colours of the six looks and of twenty styles, worked
// out once by the script that the arithmetic was first tried in.
type golden struct {
	Name         string
	Style        model.DeckStyle
	Colours      map[string]string
	Dim, Accents bool
}

// filled gives a style of golden.json the settings that change no colour.
func filled(s model.DeckStyle) model.DeckStyle {
	s.Corners, s.Gap, s.Weight, s.Mark, s.Hold = 14, 8, 600, model.MarkPlate, model.SignalRing
	return s
}

func near(t *testing.T, got colour, want string) bool {
	t.Helper()
	n, err := strconv.ParseUint(want[1:], 16, 32)
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range []int{int(n >> 16), int(n >> 8 & 255), int(n & 255)} {
		if d := got.channel(i) - w; d < -1 || d > 1 {
			return false
		}
	}
	return true
}

func TestGolden(t *testing.T) {
	src, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var all []golden
	if err := json.Unmarshal(src, &all); err != nil {
		t.Fatal(err)
	}
	looks := Looks()
	if len(all) != len(looks)+20 {
		t.Fatalf("%d styles, want the looks and 20", len(all))
	}
	for i, g := range all {
		s := filled(g.Style)
		if i < len(looks) {
			s = looks[i].Style
			want := g.Style
			got := s
			got.Corners, got.Gap, got.Weight, got.Mark, got.Hold = 0, 0, 0, "", ""
			if got != want {
				t.Errorf("%s has %+v, the script had %+v", g.Name, got, want)
			}
		}
		p := work(s)
		colours := map[string]colour{
			"ground": p.ground, "key": p.key, "sunk": p.sunk, "down": p.down, "pa": p.pa, "pb": p.pb, "pc": p.pc,
			"ink": p.ink, "ink2": p.ink2, "ink3": p.ink3, "ok": p.ok, "busy": p.busy, "bad": p.bad,
			"badink": p.badInk, "lit": p.lit, "need": p.need,
		}
		want := len(colours)
		if !s.Pools {
			want -= 3
		}
		if len(g.Colours) != want {
			t.Errorf("%s: golden.json has %d colours, want %d", g.Name, len(g.Colours), want)
		}
		for name, hex := range g.Colours {
			if c, ok := colours[name]; !ok || !near(t, c, hex) {
				t.Errorf("%s: %s is %s, the script had %s", g.Name, name, c.hex(), hex)
			}
		}
		if p.dimMoved != g.Dim || p.accentMoved != g.Accents {
			t.Errorf("%s: dim moved %v and accents moved %v, the script had %v and %v", g.Name, p.dimMoved, p.accentMoved, g.Dim, g.Accents)
		}
		// The names carry these colours.
		l, err := Resolve(s)
		if err != nil {
			t.Fatalf("%s: %v", g.Name, err)
		}
		for name, c := range map[string]colour{
			"--ground": p.ground, "--ink": p.ink, "--ink-2": p.ink2, "--ink-3": p.ink3, "--ok": p.ok, "--busy": p.busy,
			"--bad": p.bad, "--bad-ink": p.badInk, "--busy-ink": p.busyInk, "--lit": p.lit, "--need-ink": p.need, "--solid": p.key,
		} {
			if got := value(l.Values, name); got != c.hex() {
				t.Errorf("%s: %s is %q, want %s", g.Name, name, got, c.hex())
			}
		}
	}
}

func value(values []Value, name string) string {
	i := slices.IndexFunc(values, func(v Value) bool { return v.Name == name })
	if i < 0 {
		return ""
	}
	return values[i].Value
}
