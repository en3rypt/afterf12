package model

import (
	"encoding/json"
	"flag"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"testing"
)

var update = flag.Bool("update", false, "write testdata/places.json anew")

// cellsOf fails unless every key has all its cells inside the grid, off the
// card's place and off the other keys, and returns the rows that are used.
func cellsOf(t *testing.T, columns, rows int, keys []Size, cells []int) int {
	t.Helper()
	if len(cells) != len(keys) {
		t.Fatalf("%d cells for %d keys", len(cells), len(keys))
	}
	taken, used := map[int]bool{}, 0
	for i, k := range keys {
		x, y := cells[i]%columns, cells[i]/columns
		if cells[i] < 0 || x+k.W > columns || y+k.H > rows {
			t.Fatalf("key %d of %v leaves the grid: cell %d", i, keys, cells[i])
		}
		for dy := range k.H {
			for dx := range k.W {
				c := cells[i] + dy*columns + dx
				if CardCovers(columns, c) || taken[c] {
					t.Fatalf("key %d of %v: cell %d is the card's or taken", i, keys, c)
				}
				taken[c] = true
			}
		}
		used = max(used, y+k.H)
	}
	return used
}

func TestCardCovers(t *testing.T) {
	for _, columns := range []int{Columns, UprightColumns} {
		var covered []int
		for cell := range columns * 9 {
			if CardCovers(columns, cell) {
				covered = append(covered, cell)
			}
		}
		if want := []int{0, 1, columns, columns + 1}; !slices.Equal(covered, want) {
			t.Errorf("%d columns: the card has the cells %v, want %v", columns, covered, want)
		}
	}
}

func TestUpright(t *testing.T) {
	var (
		one  = Size{1, 1}
		wide = Size{2, 1}
		high = Size{1, 2}
		big  = Size{2, 2}
	)
	for name, c := range map[string]struct {
		keys  []Size
		cells []int
		rows  int
	}{
		"none": {nil, []int{}, 6},
		"single keys: the order of the slots": {
			slices.Repeat([]Size{one}, 14),
			[]int{2, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17},
			6,
		},
		"seven wide keys": {slices.Repeat([]Size{wide}, 7), []int{6, 9, 12, 15, 18, 21, 24}, 9},
		// In the order of the slots this takes seven rows.
		"large keys first when that saves a row": {[]Size{one, high, one, big, big}, []int{8, 2, 11, 6, 12}, 6},
		// Both ways take six rows.
		"at a tie, the order of the slots": {[]Size{one, high}, []int{2, 5}, 6},
	} {
		cells, rows := Upright(c.keys)
		if !slices.Equal(cells, c.cells) || rows != c.rows {
			t.Errorf("%s: %v in %d rows, want %v in %d", name, cells, rows, c.cells, c.rows)
		}
	}

	// Every set of sizes that a page of 14 free places could hold, which is more
	// than every valid page: it has a place upright in at most nine rows, whatever
	// the order of its slots, because large keys first is one of the two tries.
	free := Columns*Rows - 4
	sets := 0
	for bigs := 0; 4*bigs <= free; bigs++ {
		for highs := 0; 4*bigs+2*highs <= free; highs++ {
			for wides := 0; 4*bigs+2*(highs+wides) <= free; wides++ {
				for ones := 0; 4*bigs+2*(highs+wides)+ones <= free; ones++ {
					keys := slices.Concat(slices.Repeat([]Size{one}, ones), slices.Repeat([]Size{wide}, wides),
						slices.Repeat([]Size{high}, highs), slices.Repeat([]Size{big}, bigs))
					cells, rows := Upright(keys)
					used := cellsOf(t, UprightColumns, rows, keys, cells)
					if rows > 9 || rows != max(UprightRows, used) {
						t.Fatalf("%v: %d rows, %d used", keys, rows, used)
					}
					sets++
				}
			}
		}
	}
	if sets < 100 {
		t.Fatalf("only %d sets were tried", sets)
	}
}

// A page of testdata/places.json: keys in the order of their slots, and what
// Upright gives for them. The editor's copy of Upright is held to the same file.
type uprightPage struct {
	Keys  []uprightKey `json:"keys"`
	Cells []int        `json:"cells"`
	Rows  int          `json:"rows"`
}

type uprightKey struct {
	Slot int `json:"slot"`
	W    int `json:"w"`
	H    int `json:"h"`
}

// randomPlaces is a page of 6 by 3 with keys of random sizes until about fill
// places are covered, in the order of their slots.
func randomPlaces(r *rand.Rand, fill int) []uprightKey {
	g := newGrid(Columns, Rows)
	keys, covered := []uprightKey{}, 0
	for _, slot := range r.Perm(SlotsPerPage) {
		var fit []Size
		for _, s := range []Size{{1, 1}, {1, 2}, {2, 2}, {2, 1}} {
			if g.free(s, slot) {
				fit = append(fit, s)
			}
		}
		if covered >= fill || len(fit) == 0 {
			continue
		}
		s := fit[r.IntN(len(fit))]
		for y := range s.H {
			for x := range s.W {
				g.taken[slot+y*Columns+x] = true
			}
		}
		covered += s.W * s.H
		keys = append(keys, uprightKey{slot, s.W, s.H})
	}
	slices.SortFunc(keys, func(a, b uprightKey) int { return a.Slot - b.Slot })
	return keys
}

// widePlaces is a full page of seven keys two cells wide, of which split, taken
// at random, are two single keys instead. Random pages hardly ever need more
// than six rows upright; these do.
func widePlaces(r *rand.Rand, split int) []uprightKey {
	slots := []int{2, 4, 8, 10, 12, 14, 16}
	single := r.Perm(len(slots))[:split]
	keys := []uprightKey{}
	for i, slot := range slots {
		if slices.Contains(single, i) {
			keys = append(keys, uprightKey{slot, 1, 1}, uprightKey{slot + 1, 1, 1})
		} else {
			keys = append(keys, uprightKey{slot, 2, 1})
		}
	}
	return keys
}

const placesFile = "testdata/places.json"

func TestUprightTable(t *testing.T) {
	if *update {
		r := rand.New(rand.NewPCG(111, 2))
		var pages []uprightPage
		for n := range 200 {
			var p uprightPage
			if n < 180 {
				p.Keys = randomPlaces(r, 1+n%14)
			} else {
				p.Keys = widePlaces(r, n%5)
			}
			p.Cells, p.Rows = Upright(sizesOf(p.Keys))
			pages = append(pages, p)
		}
		data, err := json.Marshal(pages)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(placesFile, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	data, err := os.ReadFile(placesFile)
	if err != nil {
		t.Fatal(err)
	}
	var pages []uprightPage
	if err := json.Unmarshal(data, &pages); err != nil {
		t.Fatal(err)
	}
	if len(pages) != 200 {
		t.Fatalf("%d pages, want 200", len(pages))
	}
	rows := map[int]bool{}
	for i, p := range pages {
		cells, n := Upright(sizesOf(p.Keys))
		if !reflect.DeepEqual(cells, p.Cells) || n != p.Rows {
			t.Errorf("page %d: %v in %d rows, the file says %v in %d", i, cells, n, p.Cells, p.Rows)
		}
		rows[n] = true
	}
	for n := UprightRows; n <= 9; n++ {
		if !rows[n] {
			t.Errorf("no page of %d rows", n)
		}
	}
}

func sizesOf(keys []uprightKey) []Size {
	sizes := make([]Size, len(keys))
	for i, k := range keys {
		sizes[i] = Size{k.W, k.H}
	}
	return sizes
}
