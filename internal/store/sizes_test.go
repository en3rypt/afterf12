package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"deck/internal/model"
)

// onePage returns the default configuration with keys as the keys of its first
// page.
func onePage(t *testing.T, keys ...model.Key) model.Config {
	t.Helper()
	c := defaults(t)
	c.Profiles[0].Pages[0].Keys = keys
	return c
}

// sized returns a key at slot that is w cells wide and h high.
func sized(id string, slot, w, h int) model.Key {
	return model.Key{
		ID: id, Slot: slot, W: w, H: h,
		Icon:   model.Icon{Type: model.IconAuto},
		Action: model.Action{Type: model.ActWidgetClock},
	}
}

func slider(slot, w, h int) model.Key {
	k := sized("k_slider", slot, w, h)
	k.Action.Type = model.ActSliderVolume
	return k
}

// Rule 63: only the four sizes are stored. No key leaves the grid, stands on the
// card's place or overlaps another, and a slider is two high.
func TestRule63(t *testing.T) {
	const (
		badSize = "Not a valid size"
		noFit   = "The key doesn't fit there"
		taken   = "Slot is taken"
		kept    = "This place is kept for requests"
		short   = "A slider is two keys high"
	)
	path := func(i int, field string) string {
		return fmt.Sprintf("profiles[0].pages[0].keys[%d].%s", i, field)
	}
	// refused saves c and wants the problem at path, with nothing written.
	refused := func(t *testing.T, c model.Config, path, message string) {
		t.Helper()
		dir := t.TempDir()
		s := open(t, dir)
		_, rev := s.Config()
		_, err := s.SaveConfig(c, rev)
		var verr *ValidationError
		if !errors.As(err, &verr) || verr.Path != path || verr.Message != message {
			t.Errorf("SaveConfig: %v, want %s: %s", err, path, message)
		}
		if exists(dir, configName) {
			t.Error("the configuration was written")
		}
	}
	stored := func(t *testing.T, keys ...model.Key) {
		t.Helper()
		c := onePage(t, keys...)
		dir := t.TempDir()
		save(t, open(t, dir), c)
		got, _ := open(t, dir).Config()
		if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("%+v read back as %+v", keys, got.Profiles[0].Pages[0].Keys)
		}
	}

	// Every size at every slot: stored exactly if it stays inside 6 by 3 and off
	// the four places of the card.
	t.Run("grid", func(t *testing.T) {
		for w := 1; w <= 2; w++ {
			for h := 1; h <= 2; h++ {
				fits := 0
				for slot := range model.SlotsPerPage {
					c := onePage(t, sized("k_1", slot, w, h))
					err := Validate(c)
					want := ""
					switch {
					case slot%6+w > 6 || slot/6+h > 3:
						want = noFit
					case slot%6 < 2 && slot/6 < 2:
						// The card is at the top left, so a key reaches into it only if
						// it starts there.
						want = kept
					default:
						fits++
					}
					if want == "" && err != nil || want != "" && (err == nil || err.Path != path(0, "slot") || err.Message != want) {
						t.Errorf("%d×%d at %d: %v, want %q", w, h, slot, err, want)
					}
				}
				// Every place inside the grid but the four that start on the card's.
				if want := (7-w)*(4-h) - 4; fits != want {
					t.Errorf("%d×%d fits at %d slots, want %d", w, h, fits, want)
				}
			}
		}
		stored(t, sized("k_1", 2, 2, 2), sized("k_2", 4, 2, 1), sized("k_3", 10, 1, 2),
			sized("k_4", 11, 1, 1), sized("k_5", 12, 2, 1))
		stored(t, sized("k_1", 8, 2, 2))
		stored(t, slider(3, 1, 2))
		stored(t, slider(10, 2, 2))
	})

	t.Run("sizes", func(t *testing.T) {
		for _, size := range []int{-1, 0, 3, 4, 6} {
			refused(t, onePage(t, sized("k_1", 0, size, 1)), path(0, "w"), badSize)
			refused(t, onePage(t, sized("k_1", 0, 1, size)), path(0, "h"), badSize)
		}
		refused(t, onePage(t, sized("k_1", 0, 3, 3)), path(0, "w"), badSize)
	})

	t.Run("leaves the grid", func(t *testing.T) {
		refused(t, onePage(t, sized("k_1", 5, 2, 1)), path(0, "slot"), noFit)
		refused(t, onePage(t, sized("k_1", 14, 1, 2)), path(0, "slot"), noFit)
		refused(t, onePage(t, sized("k_1", 17, 2, 2)), path(0, "slot"), noFit)
	})

	// Every pair of sizes and places, against cells counted by hand.
	t.Run("overlap", func(t *testing.T) {
		var places []model.Key
		for slot := range model.SlotsPerPage {
			for w := 1; w <= 2; w++ {
				for h := 1; h <= 2; h++ {
					if slot%6+w <= 6 && slot/6+h <= 3 && (slot%6 >= 2 || slot/6 >= 2) {
						places = append(places, sized("k_1", slot, w, h))
					}
				}
			}
		}
		base := onePage(t)
		for _, a := range places {
			for _, b := range places {
				b.ID = "k_2"
				base.Profiles[0].Pages[0].Keys = model.List[model.Key]{a, b}
				apart := a.Slot%6+a.W <= b.Slot%6 || b.Slot%6+b.W <= a.Slot%6 ||
					a.Slot/6+a.H <= b.Slot/6 || b.Slot/6+b.H <= a.Slot/6
				err := Validate(base)
				if apart && err != nil || !apart && (err == nil || err.Path != path(1, "slot") || err.Message != taken) {
					t.Fatalf("%d×%d at %d and %d×%d at %d: %v", a.W, a.H, a.Slot, b.W, b.H, b.Slot, err)
				}
			}
		}
		// A covered cell is taken, not only the top left one.
		refused(t, onePage(t, sized("k_1", 2, 2, 2), sized("k_2", 9, 1, 1)), path(1, "slot"), taken)
		refused(t, onePage(t, sized("k_1", 9, 1, 1), sized("k_2", 2, 2, 2)), path(1, "slot"), taken)
	})

	t.Run("slider", func(t *testing.T) {
		refused(t, onePage(t, slider(2, 1, 1)), path(0, "h"), short)
		refused(t, onePage(t, slider(2, 2, 1)), path(0, "h"), short)
	})

	// The first problem of a key is the one reported, in the order of section 51.
	t.Run("order", func(t *testing.T) {
		sessions := onePage(t)
		sessions.Profiles[0].Pages[2].Keys = model.List[model.Key]{sized("k_1", 99, 3, 3)}
		refused(t, sessions, "profiles[0].pages[2].keys[0].slot", "This page fills itself")
		refused(t, onePage(t, sized("k_1", 18, 3, 3)), path(0, "slot"), "Not a valid slot")
		refused(t, onePage(t, sized("k_1", 17, 3, 3)), path(0, "w"), badSize)
		refused(t, onePage(t, sized("k_1", 17, 2, 3)), path(0, "h"), badSize)
		refused(t, onePage(t, sized("k_1", 2, 1, 1), sized("k_2", 2, 2, 1), sized("k_3", 5, 2, 1)),
			path(1, "slot"), taken)
		refused(t, onePage(t, sized("k_1", 2, 1, 1), slider(5, 2, 1)), path(1, "slot"), noFit)
		refused(t, onePage(t, sized("k_1", 2, 1, 1), slider(0, 2, 1)), path(1, "slot"), kept)
		refused(t, onePage(t, sized("k_1", 2, 1, 1), slider(2, 1, 1)), path(1, "slot"), taken)
		// The size comes before the label, the icon and the action.
		bad := slider(2, 1, 1)
		bad.Icon.Type, bad.Action.App = "", "x"
		refused(t, onePage(t, bad), path(0, "h"), short)
	})

	// A file that breaks the rule is not taken.
	t.Run("file", func(t *testing.T) {
		data, err := json.Marshal(onePage(t, slider(2, 1, 1)))
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		write(t, dir, configName, string(data))
		if s := open(t, dir); !s.Fresh() || len(brokenFiles(t, dir, configName)) != 1 {
			t.Error("a slider of one row was taken from the file")
		}
	})
}

// The new kinds of key take only their own fields.
func TestLiveActions(t *testing.T) {
	path := actPath(0, "")
	for _, c := range []struct {
		name    string
		action  model.Action
		path    string
		message string
	}{
		{"slider", model.Action{Type: model.ActSliderVolume}, "", ""},
		{"sessions", model.Action{Type: model.ActWidgetSessions}, "", ""},
		{"clock", model.Action{Type: model.ActWidgetClock}, "", ""},
		{"git", model.Action{Type: model.ActWidgetGit}, "", ""},
		{"git of a project", model.Action{Type: model.ActWidgetGit, Project: "web"}, "", ""},
		{"git of no project", model.Action{Type: model.ActWidgetGit, Project: "nope"}, path + "project", "No longer exists"},
		{"slider with a project", model.Action{Type: model.ActSliderVolume, Project: "web"}, path + "project", "Not used here"},
		{"sessions with a project", model.Action{Type: model.ActWidgetSessions, Project: "web"}, path + "project", "Not used here"},
		{"clock with an op", model.Action{Type: model.ActWidgetClock, Op: model.OpLock}, path + "op", "Not used here"},
		{"git with a mode", model.Action{Type: model.ActWidgetGit, Mode: model.ModeTerminal}, path + "mode", "Not used here"},
		{"usage without an agent", model.Action{Type: model.ActWidgetUsage}, path + "agent", "Missing"},
	} {
		config := full(t)
		k := key(&config, 0)
		k.Action = c.action
		// Two high, which every kind may be. The cell below must be free.
		k.H = 2
		config.Profiles[0].Pages[macrosPage].Keys = model.List[model.Key]{*k}
		switch err := Validate(config); {
		case c.path == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.path != "" && (err == nil || err.Path != c.path || err.Message != c.message):
			t.Errorf("%s: %v, want %s: %s", c.name, err, c.path, c.message)
		}
	}
}
