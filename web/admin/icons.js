// The pictures of the editor, as strokes in a 24 x 24 box. The symbols of keys
// are in shared/symbols.js.

// A shape is 'r x y w h rx' for a rectangle, 'c x y r' for a circle, else the
// d of a path, which a leading '!' draws thicker.
const ICONS = {
  deck: ['r 3 5.5 18 13 3', 'M7 9.5h2M11 9.5h2M15 9.5h2M7.5 14.5h9'],
  style: ['M12 3.5c3.4 3.7 5.7 6.8 5.7 9.6a5.7 5.7 0 0 1-11.4 0c0-2.8 2.3-5.9 5.7-9.6z'],
  macros: ['M13 3.5 5.5 13.5H11l-1 7 7.5-10H12z'],
  phones: ['r 7 3 10 18 2.5', 'M11 17.5h2'],
  agents: ['r 3.5 5 17 14 3', 'm7.5 10 3 2.5-3 2.5M12.5 15h4'],
  settings: ['M4 7h9M17 7h3M4 12h3M11 12h9M4 17h11M19 17h1', 'c 15 7 2', 'c 9 12 2', 'c 17 17 2'],
  search: ['c 11 11 6.5', 'm16 16 4 4'],
  undo: ['M8.5 6 4 10.5 8.5 15M4.5 10.5H14a5 5 0 0 1 0 10h-3'],
  redo: ['M15.5 6 20 10.5 15.5 15M19.5 10.5H10a5 5 0 0 0 0 10h3'],
  plus: ['M12 5.5v13M5.5 12h13'],
  check: ['m5 12.5 4.5 4.5L19 7.5'],
  warn: ['M12 4 3 19.5h18zM12 10v4.5M12 17.2v.1'],
  close: ['m6.5 6.5 11 11M17.5 6.5l-11 11'],
  help: ['c 12 12 8.5', 'M9.6 9.6a2.5 2.5 0 1 1 3.6 2.3c-.8.4-1.2 1-1.2 1.8M12 16.8v.1'],
  grip: ['!M9 6h.1M15 6h.1M9 12h.1M15 12h.1M9 18h.1M15 18h.1'],
  port: ['c 12 12 3', 'M12 3.5v5.5M12 15v5.5M3.5 12H9M15 12h5.5'],
  app: ['r 4 4 16 16 4.5'],
  file: ['M7 3.5h7l4 4V19a1.5 1.5 0 0 1-1.5 1.5h-9.5A1.5 1.5 0 0 1 5.5 19V5A1.5 1.5 0 0 1 7 3.5zM14 3.5v4h4'],
  globe: ['c 12 12 8.5', 'M3.5 12h17M12 3.5c2.6 2.4 3.9 5.2 3.9 8.5s-1.3 6.1-3.9 8.5c-2.6-2.4-3.9-5.2-3.9-8.5s1.3-6.1 3.9-8.5z'],
  pause: ['M9 6.5v11M15 6.5v11'],
  copy: ['r 8 8 11 11 2.5', 'M5 15V7a2 2 0 0 1 2-2h8'],
  play: ['M8.5 6v12l9.5-6z'],
  overview: ['r 3.5 3.5 7 7 1.8', 'r 13.5 3.5 7 7 1.8', 'r 3.5 13.5 7 7 1.8', 'r 13.5 13.5 7 7 1.8'],
  shared: ['M3.5 7.5a2 2 0 0 1 2-2h4l2 2.5h7a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z'],
  type: ['M5 6.5h14M12 6.5v12M9 18.5h6'],
  key: ['r 4 6 16 12 3.5', 'M9 12h6'],
  chev: ['m7 10 5 5 5-5'],
  arrow: ['M5 12h13M12.5 6.5 18 12l-5.5 5.5'],
  more: ['!M6 12h.1M12 12h.1M18 12h.1'],
  lock: ['r 5 10.5 14 10 3', 'M8.5 10.5V8a3.5 3.5 0 0 1 7 0v2.5'],
  clock: ['c 12 12 8.5', 'M12 7.5V12l3 2'],
  git: ['c 7 6 2.2', 'c 7 18 2.2', 'c 17 9 2.2', 'M7 8.2v7.6M17 11.2c0 3-4 2.3-10 4.6'],
  vol: ['M4 9.5h3l4.5-3.8v12.6L7 14.5H4zM15.5 9a4.2 4.2 0 0 1 0 6M18.2 6.6a7.6 7.6 0 0 1 0 10.8'],
  mic: ['r 9 3 6 11 3', 'M5.5 11.5a6.5 6.5 0 0 0 13 0M12 18v3'],
  x: ['m7 7 10 10M17 7 7 17'],
};

const NS = 'http://www.w3.org/2000/svg';

function node(tag, attrs) {
  const made = document.createElementNS(NS, tag);
  for (const [name, value] of Object.entries(attrs)) made.setAttribute(name, value);
  return made;
}

function shape(text) {
  const [kind, ...n] = text.split(' ');
  if (kind === 'r') return node('rect', { x: n[0], y: n[1], width: n[2], height: n[3], rx: n[4] });
  if (kind === 'c') return node('circle', { cx: n[0], cy: n[1], r: n[2] });
  if (text.startsWith('!')) return node('path', { d: text.slice(1), 'stroke-width': '2.6' });
  return node('path', { d: text });
}

export function icon(name, size) {
  if (!Object.hasOwn(ICONS, name)) throw new Error('no icon ' + name);
  const svg = node('svg', { viewBox: '0 0 24 24', 'aria-hidden': 'true', class: size === 'lg' ? 'ic lg' : 'ic' });
  svg.append(...ICONS[name].map(shape));
  return svg;
}

// The product's mark. The stylesheet gives it its colour.
export function mark(name) {
  const svg = node('svg', { viewBox: '0 0 256 256', class: 'mark', role: 'img', 'aria-label': name });
  svg.append(
    node('path', { d: 'M58 44H136Q146 44 146 54V82Q146 92 136 92H92V112H152Q162 112 162 122V150Q162 160 152 160H92V218Q92 228 82 228H50Q40 228 40 218V62Q40 44 58 44Z' }),
    node('rect', { x: '166', y: '28', width: '50', height: '50', rx: '10', transform: 'rotate(12 191 53)' }),
  );
  return svg;
}
