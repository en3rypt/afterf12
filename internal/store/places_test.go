package store

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"deck/internal/model"
)

// Rule 162: no key can be on the place of the card, whatever its size.
func TestKeptPlace(t *testing.T) {
	const kept = "This place is kept for requests"
	// Each of the four places, and with each size that fits the grid from there.
	for _, slot := range []int{0, 1, 6, 7} {
		for w := 1; w <= 2; w++ {
			for h := 1; h <= 2; h++ {
				err := Validate(onePage(t, sized("k_1", slot, w, h)))
				if err == nil || err.Path != "profiles[0].pages[0].keys[0].slot" || err.Message != kept {
					t.Errorf("%d×%d at %d: %v, want %q", w, h, slot, err, kept)
				}
			}
		}
	}
	// The places around it are free.
	for _, slot := range []int{2, 8, 12, 13} {
		if err := Validate(onePage(t, sized("k_1", slot, 1, 1))); err != nil {
			t.Errorf("at %d: %v", slot, err)
		}
	}
	// A full page of fourteen keys holds them all.
	var keys []model.Key
	for slot := range model.SlotsPerPage {
		if !model.CardCovers(model.Columns, slot) {
			keys = append(keys, sized(fmt.Sprintf("k_%d", slot), slot, 1, 1))
		}
	}
	if err := Validate(onePage(t, keys...)); len(keys) != 14 || err != nil {
		t.Errorf("%d keys: %v", len(keys), err)
	}
}

// A key has no colour or one of the six words.
func TestColour(t *testing.T) {
	for _, word := range []string{"", "blue", "sky", "violet", "teal", "pink", "slate"} {
		k := sized("k_1", 2, 1, 1)
		k.Colour = word
		c := onePage(t, k)
		dir := t.TempDir()
		save(t, open(t, dir), c)
		got, _ := open(t, dir).Config()
		if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("%q read back as %+v", word, got.Profiles[0].Pages[0].Keys)
		}
	}
	if !slices.Equal(model.Colours, []string{"blue", "sky", "violet", "teal", "pink", "slate"}) {
		t.Errorf("the colours are %v", model.Colours)
	}
	for _, word := range []string{"red", "green", "orange", "Blue", "grey", "#00f", " "} {
		k := sized("k_1", 2, 1, 1)
		k.Colour = word
		err := Validate(onePage(t, k))
		if err == nil || err.Path != "profiles[0].pages[0].keys[0].colour" || err.Message != "Unknown value" {
			t.Errorf("%q: %v, want Unknown value", word, err)
		}
	}
}
