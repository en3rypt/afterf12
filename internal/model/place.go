package model

import (
	"slices"
	"strconv"
)

// A Size is how many cells a key covers.
type Size struct{ W, H int }

// CardCovers reports whether a cell of a page belongs to the place of the
// request: two by two, at the top left, in every arrangement.
func CardCovers(columns, cell int) bool { return cell%columns < 2 && cell/columns < 2 }

// grid holds the cells of a page that are taken, row by row.
type grid struct {
	columns int
	taken   []bool
}

// newGrid is a page with no key on it: only the cells of the card are taken.
func newGrid(columns, rows int) grid {
	g := grid{columns: columns, taken: make([]bool, columns*rows)}
	for cell := range g.taken {
		g.taken[cell] = CardCovers(columns, cell)
	}
	return g
}

// free reports whether a key of this size can have its top left corner in cell.
func (g grid) free(s Size, cell int) bool {
	rows := len(g.taken) / g.columns
	if cell%g.columns+s.W > g.columns || cell/g.columns+s.H > rows {
		return false
	}
	for y := range s.H {
		for x := range s.W {
			if g.taken[cell+y*g.columns+x] {
				return false
			}
		}
	}
	return true
}

// take gives a key of this size the first cell, row by row, where all its cells
// are free, and takes them. ok is false if there is none.
func (g grid) take(s Size) (cell int, ok bool) {
	for cell = range g.taken {
		if !g.free(s, cell) {
			continue
		}
		for y := range s.H {
			for x := range s.W {
				g.taken[cell+y*g.columns+x] = true
			}
		}
		return cell, true
	}
	return 0, false
}

// FirstFit gives each key, taken in order, the first cell, row by row, where all
// its cells are free. rows is the most there may be. ok is false if one finds
// none. cells has the cell of each key at the key's own index.
func FirstFit(columns, rows int, keys []Size, order []int) (cells []int, ok bool) {
	g := newGrid(columns, rows)
	cells = make([]int, len(keys))
	for _, i := range order {
		if cells[i], ok = g.take(keys[i]); !ok {
			return nil, false
		}
	}
	return cells, true
}

// The most rows a page has upright: seven keys of two cells wide need them.
const maxUprightRows = 9

// Upright places the keys of a page, which are in the order of their slots, for a
// phone held upright, and says how many rows that takes: 6 to 9.
func Upright(keys []Size) (cells []int, rows int) {
	inOrder := make([]int, len(keys))
	for i := range inOrder {
		inOrder[i] = i
	}
	// Large keys first: 2×2, then 1×2, then 2×1, then 1×1 (width × height), each
	// in the order of their slots.
	large := slices.Clone(inOrder)
	slices.SortStableFunc(large, func(a, b int) int { return sizeRank(keys[a]) - sizeRank(keys[b]) })
	// The order of the slots, but the large ones first if that takes fewer rows.
	for _, order := range [][]int{inOrder, large} {
		try, ok := FirstFit(UprightColumns, maxUprightRows, keys, order)
		if !ok {
			continue
		}
		need := UprightRows
		for i, cell := range try {
			need = max(need, cell/UprightColumns+keys[i].H)
		}
		if cells == nil || need < rows {
			cells, rows = try, need
		}
	}
	if cells == nil { // not reached with a valid page
		return make([]int, len(keys)), maxUprightRows
	}
	return cells, rows
}

func sizeRank(s Size) int { return 2*(MaxSpan-s.H) + (MaxSpan - s.W) }

// Rearrange gives the keys of one page of 24 places, in the order of their slots,
// places on pages of today: page 0 is the page itself, 1 and 2 are new ones after
// it. On each page a key gets the first free place where it fits; those that find
// none go, in order, to the next page. Every size must be 1 or 2 each way.
func Rearrange(keys []Size) (page, cell []int) {
	page, cell = make([]int, len(keys)), make([]int, len(keys))
	left := make([]int, len(keys))
	for i := range left {
		left[i] = i
	}
	for n := 0; len(left) > 0; n++ {
		g := newGrid(Columns, Rows)
		var rest []int
		for _, i := range left {
			if c, ok := g.take(keys[i]); ok {
				page[i], cell[i] = n, c
			} else {
				rest = append(rest, i)
			}
		}
		if len(rest) == len(left) {
			break // a size that fits no page
		}
		left = rest
	}
	return page, cell
}

// MovedPage names the nth page, counted from the page itself, that takes keys
// for which the page with this ID and name has no place: newID is one that used
// does not hold, and is added to it.
func MovedPage(id, name string, nth int, used map[string]bool) (newID, newName string) {
	// Cut, so that both stay as short as an ID and a name may be.
	if len(id) > 28 {
		id = id[:28]
	}
	if r := []rune(name); len(r) > 37 {
		name = string(r[:37])
	}
	for n := 2; newID == "" || used[newID]; n++ {
		newID = id + "_" + strconv.Itoa(n)
	}
	used[newID] = true
	return newID, name + " " + strconv.Itoa(nth)
}
