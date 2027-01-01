package model

import "slices"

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
