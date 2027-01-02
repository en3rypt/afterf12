package actions

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"reflect"
	"strconv"
	"testing"

	"deck/internal/model"
	"deck/internal/platform/fake"
	"deck/internal/store"
)

// checkPlaces fails unless the layout names the keys of a page of keys in the
// order of their slots with their own sizes, every slot is off the card's place,
// and every key has its place upright inside three columns and at most nine
// rows, without overlap and off the card's place.
func checkPlaces(t *testing.T, name string, keys []model.Key, page model.PageView) {
	t.Helper()
	if len(page.Keys) != len(keys) {
		t.Fatalf("%s: %d keys in the layout, %d configured", name, len(page.Keys), len(keys))
	}
	configured := map[string]model.Key{}
	for _, key := range keys {
		configured[key.ID] = key
	}
	taken := map[int]bool{}
	last, rows := -1, model.UprightRows
	for _, v := range page.Keys {
		key := configured[v.ID]
		if v.Slot != key.Slot || v.W != key.W || v.H != key.H || v.Colour != key.Colour {
			t.Fatalf("%s: key %s is %d×%d at slot %d in the layout, configured %d×%d at %d",
				name, v.ID, v.W, v.H, v.Slot, key.W, key.H, key.Slot)
		}
		if v.Slot <= last {
			t.Fatalf("%s: slot %d after slot %d", name, v.Slot, last)
		}
		last = v.Slot
		x, y := v.Up%3, v.Up/3
		if v.Up < 0 || x+v.W > 3 || y+v.H > 9 {
			t.Fatalf("%s: key %s leaves the grid: up %d, %d×%d", name, v.ID, v.Up, v.W, v.H)
		}
		rows = max(rows, y+v.H)
		for dy := range v.H {
			for dx := range v.W {
				slot := v.Slot + dy*model.Columns + dx
				if model.CardCovers(model.Columns, slot) {
					t.Fatalf("%s: key %s is on the card's place sideways: slot %d, %d×%d", name, v.ID, v.Slot, v.W, v.H)
				}
				cell := v.Up + dy*3 + dx
				if model.CardCovers(3, cell) || taken[cell] {
					t.Fatalf("%s: key %s covers the card or another: up %d, %d×%d", name, v.ID, v.Up, v.W, v.H)
				}
				taken[cell] = true
			}
		}
	}
	if page.Rows != rows {
		t.Fatalf("%s: %d rows, the keys take %d", name, page.Rows, rows)
	}
}

// randomPage fills a valid page of 6 by 3 with keys of random sizes until about
// fill places are covered. Each free place, taken in random order, gets one of
// the sizes that fit there. The keys are not in the order of their slots.
func randomPage(r *rand.Rand, fill int) []model.Key {
	var taken [model.Rows][model.Columns]bool
	fits := func(x, y, w, h int) bool {
		if x+w > model.Columns || y+h > model.Rows {
			return false
		}
		for dy := range h {
			for dx := range w {
				if taken[y+dy][x+dx] || x+dx < 2 && y+dy < 2 {
					return false
				}
			}
		}
		return true
	}
	var keys []model.Key
	covered := 0
	for _, slot := range r.Perm(model.SlotsPerPage) {
		x, y := slot%model.Columns, slot/model.Columns
		var sizes [][2]int
		for _, size := range [][2]int{{1, 1}, {2, 1}, {1, 2}, {2, 2}} {
			if fits(x, y, size[0], size[1]) {
				sizes = append(sizes, size)
			}
		}
		if covered >= fill || len(sizes) == 0 {
			continue
		}
		size := sizes[r.IntN(len(sizes))]
		w, h := size[0], size[1]
		for dy := range h {
			for dx := range w {
				taken[y+dy][x+dx] = true
			}
		}
		covered += w * h
		action := model.ActWidgetClock
		if h == 2 && r.IntN(4) == 0 {
			action = model.ActSliderVolume
		}
		keys = append(keys, model.Key{ID: "k" + strconv.Itoa(len(keys)), Slot: slot, W: w, H: h,
			Icon: model.Icon{Type: model.IconAuto}, Action: model.Action{Type: action}})
	}
	return keys
}

// Rule 64: every key of every valid page keeps off the card's place, and has a
// place upright inside three columns, without overlap, in at most nine rows.
func TestRule64(t *testing.T) {
	noIcon := func(string) string { return "" }

	t.Run("test data", func(t *testing.T) {
		c := fixture(t)
		layout := BuildLayout(c, 1, noIcon)
		for i, profile := range c.Profiles {
			for j, page := range profile.Pages {
				view := layout.Profiles[i].Pages[j]
				if page.Kind == model.PageSessions {
					if view.Rows != 0 || len(view.Keys) != 0 {
						t.Errorf("%s: a page of sessions has %d rows", page.ID, view.Rows)
					}
					continue
				}
				checkPlaces(t, page.ID, page.Keys, view)
			}
		}
	})

	t.Run("random pages", func(t *testing.T) {
		c := fixture(t)
		c.Profiles = c.Profiles[:1]
		c.Profiles[0].Pages = model.List[model.Page]{{ID: "p", Name: "Page", Kind: model.PageKeys}}
		r := rand.New(rand.NewPCG(51, 3))
		const pages = 20000
		taller := 0 // pages of more than six rows
		for n := range pages {
			// From a few keys to a page with no free place.
			keys := randomPage(r, 1+n%(model.SlotsPerPage-4))
			c.Profiles[0].Pages[0].Keys = keys
			if err := store.Validate(c); err != nil {
				t.Fatalf("page %d is not valid: %v", n, err)
			}
			name := "page " + strconv.Itoa(n)
			page := BuildLayout(c, 1, noIcon).Profiles[0].Pages[0]
			checkPlaces(t, name, keys, page)
			if page.Rows > model.UprightRows {
				taller++
			}
		}
		t.Logf("%d of %d pages have more than six rows", taller, pages)
		if taller == 0 {
			t.Error("no page of more than six rows")
		}
	})
}

// events/layout.json is what BuildLayout gives for config/full.json.
func TestLayoutFixture(t *testing.T) {
	apps, err := fake.New().InstalledApps()
	if err != nil {
		t.Fatal(err)
	}
	icon := func(id string) string {
		for _, a := range apps {
			if a.ID == id {
				return "/icon/" + fake.Slug(a.Name) + ".png"
			}
		}
		return ""
	}
	data, err := os.ReadFile("../model/testdata/events/layout.json")
	if err != nil {
		t.Fatal(err)
	}
	built, err := json.Marshal(BuildLayout(fixture(t), 1, icon))
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(built, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events/layout.json is not the layout of config/full.json:\n%s", built)
	}
}
