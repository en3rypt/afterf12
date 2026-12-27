// Built-in symbols, specification section 4.9.

export const SYMBOLS = {
  mic: 'M9 4h6v9H9z M6 11v2a6 6 0 0 0 12 0v-2 M12 19v3',
  'mic-off': 'M9 4h6v9H9z M6 11v2a6 6 0 0 0 12 0v-2 M12 19v3 M4 3l16 18',
  'vol-down': 'M4 9h4l5-4v14l-5-4H4z M16 12h5',
  'vol-up': 'M4 9h4l5-4v14l-5-4H4z M16 12h5 M18.5 9.5v5',
  'vol-mute': 'M4 9h4l5-4v14l-5-4H4z M16 9.5l5 5 M21 9.5l-5 5',
  lock: 'M5 11h14v9H5z M8 11V8a4 4 0 0 1 8 0v3',
  run: 'M7 4l12 8-12 8z',
  stop: 'M6 6h12v12H6z',
  terminal: 'M3 5h18v14H3z M7 9l3 3-3 3 M12 15h5',
  check: 'M4 12l5 5L20 6',
  cross: 'M6 6l12 12 M18 6L6 18',
  next: 'M9 5l7 7-7 7',
  back: 'M15 5l-7 7 7 7',
  link: 'M14 4h6v6 M20 4l-9 9 M11 5H5v14h14v-6',
  clip: 'M6 5h12v16H6z M9 3h6v4H9z',
  folder: 'M3 6h6l2 3h10v10H3z',
  branch: 'M7 4v16 M7 14c0-4 10-2 10-7 M17 7V4',
  test: 'M9 3h6 M10 3v6L5 20h14L14 9V3',
  day: 'M12 8a4 4 0 1 0 0 8a4 4 0 0 0 0-8z M12 2v3 M12 19v3 M2 12h3 M19 12h3',
  meet: 'M3 7h12v10H3z M15 11l6-4v10l-6-4z',
  plus: 'M12 4v16 M4 12h16',
  grid: 'M4 4h7v7H4z M13 4h7v7h-7z M4 13h7v7H4z M13 13h7v7h-7z',
  ask: 'M8 8a4 4 0 1 1 5 4c-1 .5-1 1-1 2 M12 17v3',
  warn: 'M12 4l9 16H3z M12 10v5 M12 16.5v2',
  phone: 'M7 2h10v20H7z M11 18h2',
  adjust: 'M4 7h10 M18 7h2 M16 4v6 M4 17h2 M10 17h10 M8 14v6',
  clock: 'M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18M12 7v5l3 2',
  volume: 'M4 9h4l5-4v14l-5-4H4z M16 9a4.5 4.5 0 0 1 0 6 M18.5 6.5a8 8 0 0 1 0 11',
  keyboard: 'M2 6h20v12H2z M5 10h2 M9 10h2 M13 10h2 M17 10h2 M8 14h8',
  play: 'M3 6l9 6-9 6z M16 6v12 M20 6v12',
  'track-next': 'M5 6l10 6-10 6z M18 6v12',
  'track-back': 'M19 6L9 12l10 6z M6 6v12',
};

export function symbol(name, size = 28) {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('width', size);
  svg.setAttribute('height', size);
  svg.setAttribute('aria-hidden', 'true');
  const path = document.createElementNS(ns, 'path');
  const attrs = {
    d: SYMBOLS[Object.hasOwn(SYMBOLS, name) ? name : 'warn'],
    fill: 'none',
    stroke: 'currentColor',
    'stroke-width': '2',
    'stroke-linecap': 'butt',
    'stroke-linejoin': 'miter',
  };
  for (const [key, value] of Object.entries(attrs)) path.setAttribute(key, value);
  svg.append(path);
  return svg;
}
