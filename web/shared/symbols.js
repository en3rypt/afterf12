// Built-in symbols, specification section 4.9. What stands after "|" is filled.

export const SYMBOLS = {
  mic: 'M5.5 11.5a6.5 6.5 0 0 0 13 0M12 18v3|M9 6a3 3 0 0 1 6 0v5a3 3 0 0 1-6 0z',
  'mic-off': 'M5.5 11.5a6.5 6.5 0 0 0 13 0M12 18v3M4 3l16 18|M9 6a3 3 0 0 1 6 0v5a3 3 0 0 1-6 0z',
  'vol-down': 'M16 12h5|M4 9.5h3l4.5-3.8v12.6L7 14.5H4z',
  'vol-up': 'M16 12h5M18.5 9.5v5|M4 9.5h3l4.5-3.8v12.6L7 14.5H4z',
  'vol-mute': 'M16 9.5l5 5M21 9.5l-5 5|M4 9.5h3l4.5-3.8v12.6L7 14.5H4z',
  lock: 'M8.5 10.5V8a3.5 3.5 0 0 1 7 0v2.5|M8 10.5h8a3 3 0 0 1 3 3v4a3 3 0 0 1-3 3H8a3 3 0 0 1-3-3v-4a3 3 0 0 1 3-3z',
  run: '|M8.5 6v12l9.5-6z',
  stop: '|M9.5 7h5A2.5 2.5 0 0 1 17 9.5v5a2.5 2.5 0 0 1-2.5 2.5h-5A2.5 2.5 0 0 1 7 14.5v-5A2.5 2.5 0 0 1 9.5 7z',
  terminal: 'M3 5h18v14H3z M7 9l3 3-3 3 M12 15h5',
  check: 'M4 12l5 5L20 6',
  cross: 'M6 6l12 12 M18 6L6 18',
  next: 'M9 5l7 7-7 7',
  back: 'M15 5l-7 7 7 7',
  link: 'M20.5 12a8.5 8.5 0 1 1-17 0a8.5 8.5 0 0 1 17 0M3.5 12h17M12 3.5c2.6 2.4 3.9 5.2 3.9 8.5s-1.3 6.1-3.9 8.5c-2.6-2.4-3.9-5.2-3.9-8.5s1.3-6.1 3.9-8.5z',
  clip: 'M6 5h12v16H6z M9 3h6v4H9z',
  folder: 'M3 6h6l2 3h10v10H3z',
  branch: 'M7 4v16 M7 14c0-4 10-2 10-7 M17 7V4',
  test: 'M9.5 3.5h5M10.5 3.5v5.2L5.6 17.6a2 2 0 0 0 1.75 3h9.3a2 2 0 0 0 1.75-3L13.5 8.7V3.5M8.2 14.5h7.6',
  day: 'M12 8a4 4 0 1 0 0 8a4 4 0 0 0 0-8z M12 2v3 M12 19v3 M2 12h3 M19 12h3',
  meet: '|M6 6.5h6.5a3 3 0 0 1 3 3v5a3 3 0 0 1-3 3H6a3 3 0 0 1-3-3v-5a3 3 0 0 1 3-3zM16 10.6l4.6-2.8v8.4L16 13.4z',
  plus: 'M12 4v16 M4 12h16',
  grid: 'M4 4h7v7H4z M13 4h7v7h-7z M4 13h7v7H4z M13 13h7v7h-7z',
  ask: 'M8 8a4 4 0 1 1 5 4c-1 .5-1 1-1 2 M12 17v3',
  warn: 'M12 4l9 16H3z M12 10v5 M12 16.5v2',
  phone: 'M7 2h10v20H7z M11 18h2',
  adjust: 'M4 7h10 M18 7h2 M16 4v6 M4 17h2 M10 17h10 M8 14v6',
  clock: 'M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18M12 7v5l3 2',
  volume: 'M15.5 9a4.2 4.2 0 0 1 0 6M18.2 6.6a7.6 7.6 0 0 1 0 10.8|M4 9.5h3l4.5-3.8v12.6L7 14.5H4z',
  keyboard: 'M2 6h20v12H2z M5 10h2 M9 10h2 M13 10h2 M17 10h2 M8 14h8',
  play: '|M8.5 6v12l9.5-6z',
  'track-next': 'M18.5 6v12|M6 6v12l9-6z',
  'track-back': 'M5.5 6v12|M18 6v12l-9-6z',
};

// The small marks of states, buttons and rows. They are no symbols of keys.
export const MARKS = {
  opens: 'M7.5 16.5l9-9M9 7.5h7.5V15',
  go: 'M5 12h13M12.5 6l6 6-6 6',
  back: 'M14.5 5.5L8 12l6.5 6.5',
  down: 'M5.5 9.5L12 16l6.5-6.5',
  up: 'M5.5 14.5L12 8l6.5 6.5',
  tick: 'M5 12.5l4.5 4.5L19 7',
  cross: 'M6.5 6.5l11 11M17.5 6.5l-11 11',
  warn: 'M12 4.5l8.5 15h-17zM12 10v4.5M12 17v.2',
  lost: 'M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1M4 4l16 16',
  computer: 'M5.5 5h13a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zM12 16v4M8.5 20h7',
  clock: 'M20.5 12a8.5 8.5 0 1 1-17 0a8.5 8.5 0 0 1 17 0M12 7.5V12l3 2',
  retry: 'M18.5 8A7.5 7.5 0 1 0 19.5 13M19 4v4.5h-4.5',
  sliders: 'M4 7h9M17 7h3M4 12h3M11 12h9M4 17h11M19 17h1M13 7a2 2 0 1 0 4 0a2 2 0 1 0-4 0M7 12a2 2 0 1 0 4 0a2 2 0 1 0-4 0M15 17a2 2 0 1 0 4 0a2 2 0 1 0-4 0',
  chevron: 'M6 9l6 6 6-6',
  letters: 'M3 18.5L8.5 5.5l5.5 13M5 14h7M15 18.5l3-7.5 3 7.5M16 16h4',
  next: 'M9.5 5.5L16 12l-6.5 6.5',
  menu: 'M6 9l6 6 6-6',
  stop: '|M9.5 7h5A2.5 2.5 0 0 1 17 9.5v5a2.5 2.5 0 0 1-2.5 2.5h-5A2.5 2.5 0 0 1 7 14.5v-5A2.5 2.5 0 0 1 9.5 7z',
  skip: 'M6 5.5l8 6.5-8 6.5zM17.5 5.5v13',
  phone: 'M9.5 3h5A2.5 2.5 0 0 1 17 5.5v13a2.5 2.5 0 0 1-2.5 2.5h-5A2.5 2.5 0 0 1 7 18.5v-13A2.5 2.5 0 0 1 9.5 3zM11 18h2',
  hand: 'M8 13V6a1.5 1.5 0 0 1 3 0v5V4.5a1.5 1.5 0 0 1 3 0V11V6a1.5 1.5 0 0 1 3 0v8a6.5 6.5 0 0 1-6.5 6.5c-2.5 0-4-1.2-5.2-3.2l-1.8-3.2a1.5 1.5 0 0 1 2.5-1.6l2 2',
  talk: 'M5 5.5h14A1.5 1.5 0 0 1 20.5 7v8a1.5 1.5 0 0 1-1.5 1.5h-7.5L7 20v-3.5H5A1.5 1.5 0 0 1 3.5 15V7A1.5 1.5 0 0 1 5 5.5z',
  front: 'M6 8h8a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2zM8.5 8V6.5A1.5 1.5 0 0 1 10 5h8.5A1.5 1.5 0 0 1 20 6.5v7a1.5 1.5 0 0 1-1.5 1.5H16',
  send: 'M12 19V6M6.5 11.5L12 6l5.5 5.5',
  bell: 'M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 1.5h-15zM10.5 21h3',
  home: 'M8 4h8a4 4 0 0 1 4 4v8a4 4 0 0 1-4 4H8a4 4 0 0 1-4-4V8a4 4 0 0 1 4-4zM12 8.5v7M8.5 12h7',
  full: 'M9 4.5H4.5V9M15 4.5h4.5V9M9 19.5H4.5V15M15 19.5h4.5V15',
  deck: 'M5 4.5h5v5H5zM14 4.5h5v5h-5zM5 14.5h5v5H5zM14 14.5h5v5h-5z',
  person: 'M16 8a4 4 0 1 1-8 0a4 4 0 0 1 8 0M4.5 20a7.5 7.5 0 0 1 15 0',
  key: 'M12 15a4 4 0 1 1-8 0a4 4 0 0 1 8 0M11 12l8.5-8.5M16 7l3 3M13.5 9.5l2 2',
  share: 'M12 14.5V4M8.5 7.5L12 4l3.5 3.5M7 10.5H5.5v9h13v-9H17',
  dots: 'M12 5.5v.1M12 12v.1M12 18.5v.1',
  ask: 'M20.5 12a8.5 8.5 0 1 1-17 0a8.5 8.5 0 0 1 17 0M9.8 9.6a2.3 2.3 0 1 1 3.3 2.1c-.8.4-1.1.9-1.1 1.7M12 16.4v.2',
};
const HEAVY = ['go', 'tick', 'cross', 'back', 'next', 'menu', 'dots'];

const ns = 'http://www.w3.org/2000/svg';

function drawing() {
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('aria-hidden', 'true');
  return svg;
}

function path(d, attrs) {
  const node = document.createElementNS(ns, 'path');
  for (const [key, value] of Object.entries({ d, ...attrs })) node.setAttribute(key, value);
  return node;
}

const line = (width) => ({
  fill: 'none', stroke: 'currentColor', 'stroke-width': width, 'stroke-linecap': 'round', 'stroke-linejoin': 'round',
});

function paint(svg, drawn, width) {
  const [lines, filled] = drawn.split('|');
  if (lines) svg.append(path(lines, line(width)));
  // Round corners also where a look draws the filled part as a line.
  if (filled) svg.append(path(filled, { fill: 'currentColor', stroke: 'none', 'stroke-linejoin': 'round' }));
  return svg;
}

export function symbol(name, size = 28) {
  const svg = drawing();
  svg.setAttribute('width', size);
  svg.setAttribute('height', size);
  return paint(svg, SYMBOLS[Object.hasOwn(SYMBOLS, name) ? name : 'warn'], '2');
}

// mark has no size of its own: the stylesheet gives it one.
export function mark(name) {
  return paint(drawing(), MARKS[Object.hasOwn(MARKS, name) ? name : 'warn'], HEAVY.includes(name) ? '2.6' : '2');
}
