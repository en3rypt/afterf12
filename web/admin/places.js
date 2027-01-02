// The places of a page of keys, as the program has them (internal/model). No page, no node.

export const COLUMNS = 6;
export const ROWS = 3;
export const FREE = 14; // places for keys; four are kept for requests

const UPRIGHT_COLUMNS = 3;
const UPRIGHT_ROWS = 6; // a page with many wide keys has more
const UPRIGHT_MOST = 9;

// The place of the request: two by two at the top left, in every arrangement.
export const covered = (columns, cell) => cell % columns < 2 && Math.floor(cell / columns) < 2;

// Each key, taken in this order, gets the first cell, row by row, where all its cells are free. null if one finds none.
function firstFit(columns, rows, keys, order) {
  const taken = Array.from({ length: columns * rows }, (_, cell) => covered(columns, cell));
  const free = ({ w, h }, cell) => {
    if ((cell % columns) + w > columns || Math.floor(cell / columns) + h > rows) return false;
    for (let y = 0; y < h; y++) {
      for (let x = 0; x < w; x++) if (taken[cell + y * columns + x]) return false;
    }
    return true;
  };
  const cells = Array(keys.length).fill(0);
  for (const i of order) {
    const cell = taken.findIndex((_, at) => free(keys[i], at));
    if (cell < 0) return null;
    cells[i] = cell;
    for (let y = 0; y < keys[i].h; y++) {
      for (let x = 0; x < keys[i].w; x++) taken[cell + y * columns + x] = true;
    }
  }
  return cells;
}

// 2×2, then 1×2, then 2×1, then 1×1, as width × height.
const rank = ({ w, h }) => 2 * (2 - h) + (2 - w);

// As model.Upright: keys are {w, h} in the order of their slots. cells has the cell of each key, of 3 in a row.
export function upright(keys) {
  const inOrder = keys.map((_, i) => i);
  const large = [...inOrder].sort((a, b) => rank(keys[a]) - rank(keys[b]));
  let cells = null;
  let rows = 0;
  // The order of the slots, but the large ones first if that takes fewer rows.
  for (const order of [inOrder, large]) {
    const found = firstFit(UPRIGHT_COLUMNS, UPRIGHT_MOST, keys, order);
    if (!found) continue;
    const need = found.reduce((most, cell, i) => Math.max(most, Math.floor(cell / UPRIGHT_COLUMNS) + keys[i].h),
      UPRIGHT_ROWS);
    if (!cells || need < rows) [cells, rows] = [found, need];
  }
  // Not reached with a page that the program takes.
  return cells ? { cells, rows } : { cells: keys.map(() => 0), rows: UPRIGHT_MOST };
}
