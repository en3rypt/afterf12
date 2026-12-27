package actions

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"deck/internal/model"
	"deck/internal/store"
)

// checkPlaces fails unless every key of a page of keys has its place inside the
// grid of 6 by 4 that the phone shows sideways, without overlap, and the layout
// names the keys in the order of their slots with their own sizes.
func checkPlaces(t *testing.T, name string, keys []model.Key, views []model.KeyView) {
	t.Helper()
	if len(views) != len(keys) {
		t.Fatalf("%s: %d keys in the layout, %d configured", name, len(views), len(keys))
	}
	configured := map[string]model.Key{}
	for _, key := range keys {
		configured[key.ID] = key
	}
	var taken [4][6]bool
	last := -1
	for _, v := range views {
		key := configured[v.ID]
		if v.Slot != key.Slot || v.W != key.W || v.H != key.H {
			t.Fatalf("%s: key %s is %d×%d at slot %d in the layout, configured %d×%d at %d",
				name, v.ID, v.W, v.H, v.Slot, key.W, key.H, key.Slot)
		}
		if v.Slot <= last {
			t.Fatalf("%s: slot %d after slot %d", name, v.Slot, last)
		}
		last = v.Slot
		x, y := v.Side%6, v.Side/6
		if v.Side < 0 || x+v.W > 6 || y+v.H > 4 {
			t.Fatalf("%s: key %s leaves the grid: side %d, %d×%d", name, v.ID, v.Side, v.W, v.H)
		}
		for dy := range v.H {
			for dx := range v.W {
				if taken[y+dy][x+dx] {
					t.Fatalf("%s: key %s covers a cell of another: side %d, %d×%d", name, v.ID, v.Side, v.W, v.H)
				}
				taken[y+dy][x+dx] = true
			}
		}
	}
}

// randomPage fills a valid page of 4 by 6 with keys of random sizes until about
// fill cells are covered. Each free cell, taken in random order, gets one of the
// sizes that fit there. The keys are not in the order of their slots.
func randomPage(r *rand.Rand, fill int) []model.Key {
	var taken [6][4]bool
	fits := func(x, y, w, h int) bool {
		if x+w > 4 || y+h > 6 {
			return false
		}
		for dy := range h {
			for dx := range w {
				if taken[y+dy][x+dx] {
					return false
				}
			}
		}
		return true
	}
	var keys []model.Key
	covered := 0
	for _, slot := range r.Perm(model.SlotsPerPage) {
		x, y := slot%4, slot/4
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

// Rule 64: sideways, every key of every valid page has a place, inside the grid
// and without overlap.
func TestRule64(t *testing.T) {
	noIcon := func(string) string { return "" }

	t.Run("test data", func(t *testing.T) {
		c := fixture(t)
		layout := BuildLayout(c, 1, noIcon)
		for i, profile := range c.Profiles {
			for j, page := range profile.Pages {
				checkPlaces(t, page.ID, page.Keys, layout.Profiles[i].Pages[j].Keys)
			}
		}
	})

	t.Run("random pages", func(t *testing.T) {
		c := fixture(t)
		c.Profiles = c.Profiles[:1]
		c.Profiles[0].Pages = model.List[model.Page]{{ID: "p", Name: "Page", Kind: model.PageKeys}}
		r := rand.New(rand.NewPCG(51, 3))
		const pages = 20000
		second := 0 // pages on which the first try fails
		for n := range pages {
			// From a few keys to a page with no free cell.
			keys := randomPage(r, 1+n%model.SlotsPerPage)
			c.Profiles[0].Pages[0].Keys = keys
			if err := store.Validate(c); err != nil {
				t.Fatalf("page %d is not valid: %v", n, err)
			}
			name := "page " + strconv.Itoa(n)
			checkPlaces(t, name, keys, BuildLayout(c, 1, noIcon).Profiles[0].Pages[0].Keys)

			// Both tries, seen for themselves: a page that needs the second one must
			// get it, not the slots, which could happen to look like places.
			sorted := slices.Clone(keys)
			slices.SortFunc(sorted, func(a, b model.Key) int { return a.Slot - b.Slot })
			order := make([]int, len(sorted))
			for i := range order {
				order[i] = i
			}
			if _, ok := firstFit(sorted, order); ok {
				continue
			}
			second++
			slices.SortStableFunc(order, func(a, b int) int { return sizeRank(sorted[a]) - sizeRank(sorted[b]) })
			want, ok := firstFit(sorted, order)
			if !ok {
				t.Fatalf("%s: neither try finds a place for every key: %+v", name, sorted)
			}
			if got := sideways(sorted); !slices.Equal(got, want) {
				t.Fatalf("%s: sideways = %v, want %v", name, got, want)
			}
		}
		t.Logf("the first try failed on %d of %d pages", second, pages)
		if second == 0 {
			t.Error("no page on which the first try fails")
		}
	})
}

// The first try keeps the order of the slots. If it fails, the large keys come
// first, by size and then by slot.
func TestSideways(t *testing.T) {
	key := func(slot, w, h int) model.Key { return model.Key{Slot: slot, W: w, H: h} }
	for name, c := range map[string]struct {
		keys []model.Key
		want []int
	}{
		"none": {nil, []int{}},
		"in the order of the slots": {
			[]model.Key{key(0, 1, 1), key(1, 2, 2), key(3, 1, 2), key(4, 1, 1), key(8, 2, 1)},
			[]int{0, 1, 3, 4, 10},
		},
		// Six wide keys would leave no two rows for the large one.
		"large keys first": {
			[]model.Key{
				key(0, 2, 1), key(2, 2, 1), key(4, 2, 1), key(6, 2, 1), key(8, 2, 1), key(10, 2, 1), key(12, 2, 1),
				key(14, 2, 1), key(16, 2, 1), key(18, 2, 1), key(20, 2, 2),
			},
			[]int{2, 4, 8, 10, 12, 14, 16, 18, 20, 22, 0},
		},
	} {
		if got := sideways(c.keys); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
