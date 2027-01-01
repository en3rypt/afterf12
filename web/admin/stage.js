// The phone in the middle of the Deck view: the page as the phone draws it, on one of three devices, with its places,
// the frame of a drag, the board of a tablet, and what is said over and under it. The state is in layout.js;
// everything here reads it through ed and changes none of it.

import { el, clamp } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { sect } from './parts.js';
import { createPhone } from './preview.js';
import { COLUMNS, ROWS, covered, upright } from './places.js';
import { bringTiles, drawKey, faceOf, ranges, restingCard } from './face.js';
import { isOff } from './templates.js';
import { TYPES } from './kinds.js';

const SLOTS = COLUMNS * ROWS;
const UP_COLUMNS = 3;
const UP_ROWS = 6; // upright without scrolling; a page with many large keys has up to 9
const SEATS = SLOTS + (9 - UP_ROWS) * UP_COLUMNS; // the cells there can be: upright has more empty ones than sideways
const DRAWN = ['tide', 'graphite', 'mono']; // the looks that the phone has in its own files
const TIDE = { theme: 'tide', style: 'glass', values: {} };
const DEVICES = {
  side: { name: 'Phone, sideways', line: 'Phone, sideways', size: '844 × 390' },
  up: { name: 'Phone, upright', line: 'Phone, upright', size: '390 × 844' },
  wide: { name: 'Tablet', line: 'Tablet, sideways', size: '1180 × 820' },
};
// The three parts of a tablet's board, and what each shows.
const READOUTS = [
  ['The time and usage', 'The clock, the date, and how much of the limit is used'],
  ['Sessions', 'Each session with its state, the one that needs you first'],
  ['Limits used', 'How much of each agent’s limits is used'],
];
const WHERE = [
  ['Tablet, sideways', 'Above the keys, three side by side'],
  ['Tablet, upright', 'Above the keys, in three bands'],
];

// What a place says of the key on it.
const STATES = [
  'data-w', 'data-h', 'data-key', 'data-off', 'data-draft', 'data-differs', 'data-many', 'data-selected', 'aria-current',
  'aria-disabled', 'aria-description',
];

// The device shown, kept while the editor is open and not stored.
let shownOn = 'side';

const gridArea = ({ x, y, w, h }) => `${y + 1} / ${x + 1} / span ${h} / span ${w}`;
const bySlot = (keys) => [...keys].sort((a, b) => a.slot - b.slot);
const holds = (seat, x, y) => x >= seat.x && x < seat.x + seat.w && y >= seat.y && y < seat.y + seat.h;

// The number of the key at a place in the order of its page: the last number of the profile if the page ended there.
const numberAt = (pages, at, keys, i) => ranges([...pages.slice(0, at), { keys: keys.slice(0, i + 1) }])[at].last;

// The number of a key wherever it is, as the phone counts it: after the card of its page, in the order of the places.
export function numberOf(config, key) {
  for (const { pages } of config.profiles) {
    const at = pages.findIndex((page) => page.keys.some((k) => k.id === key.id));
    if (at < 0) continue;
    const keys = bySlot(pages[at].keys);
    return numberAt(pages, at, keys, keys.findIndex((k) => k.id === key.id));
  }
  return undefined;
}

// cell(slot) makes the button of a place with what is done with it (layout.js). corner resizes the chosen key.
export function createStage(ed, { cell, corner }) {
  let looks = null; // of GET /admin/style, once a visit
  let look = TIDE; // what the deck wears: what preview.wear takes, with the values of a made look
  let wanted = ''; // what was asked to be worn
  let seats = new Map(); // slot of a cell → {x, y, w, h, key}
  let readouts = null; // what stands for the board of a tablet while it shows
  let banner = ''; // what the banner of moved keys says
  let rows = ROWS; // of the grid on screen

  const phone = createPhone({ name: 'The deck', onScale: () => paintSize() });
  const { grid } = phone;
  grid.classList.add('l-grid');
  const cells = Array.from({ length: SEATS }, (_, slot) => cell(slot));
  const card = restingCard();
  const kept = el('div', {
    class: 'l-kept', role: 'img', 'aria-label': 'Kept for requests', onClick: () => ed.clickKept(),
  }, card);
  const sessions = el('p', { class: 'l-sessions', hidden: true }, 'This page fills itself with your sessions.');
  const frame = el('div', { class: 'l-drop', hidden: true }); // where a key would be
  grid.append(...cells, kept, sessions, frame, corner);

  // --- Over and under the phone ---

  const line = [el('span'), el('span', { class: 'l-mono' }), el('span')];
  const sizeLine = el('p', { class: 'l-size-line' }, line);
  const holder = el('div', { class: 'l-fit' }, phone.node);
  const kbd = (sign) => el('span', { class: 'kbd' }, sign);
  const keysHint = el('p', { class: 'l-hint l-keys' },
    el('span', {}, kbd('←'), kbd('→'), kbd('↑'), kbd('↓'), ' choose a key'),
    el('span', {}, kbd('⌥'), ' + arrows move it'),
    el('span', {}, kbd('⌫'), ' remove'),
    el('span', {}, kbd('⌘Z'), ' undo'));
  const scrolls = el('span');
  const upNote = el('p', { class: 'l-hint l-upright' },
    el('span', {}, 'Upright, the same keys stand three by six. Their order and their numbers stay.'), scrolls);
  // Keys that moved when a page became 18 places, on the page they left and on the one they came to.
  const movedText = el('p', { role: 'status' });
  const movedActs = el('div', { class: 'l-moved-acts' });
  const moved = el('div', { class: 'l-moved', hidden: true }, icon('chev'), movedText, movedActs);

  // The choice of the device, in the bar.
  const device = (kind, picture) => el('button', {
    type: 'button',
    'aria-label': DEVICES[kind].name,
    title: DEVICES[kind].name,
    'aria-pressed': String(kind === shownOn),
    'data-device': kind,
    onClick: () => show(kind),
  }, picture);
  const seg = el('div', { class: 'seg l-devices', role: 'group', 'aria-label': 'Shown on' },
    device('side', icon('side')), device('up', icon('up')), device('wide', icon('tablet')));

  function show(kind) {
    if (kind === shownOn) return;
    shownOn = kind;
    for (const button of seg.children) button.setAttribute('aria-pressed', String(button.dataset.device === kind));
    ed.shownOnChanged();
  }

  function paintSize() {
    const { line: name, size } = DEVICES[shownOn];
    const texts = [name, size, `shown at ${Math.round(phone.scale * 100)}%`];
    line.forEach((node, i) => { if (node.textContent !== texts[i]) node.textContent = texts[i]; });
  }

  // --- The look of the deck ---

  function wear(next) {
    look = next;
    phone.wear(next, next.values);
  }

  // Wears what the settings name: a drawn look by its words, everything else as the program works it out.
  function dress() {
    const { look: set } = ed.config.settings;
    let made = set.wear ? ed.config.styles?.find((s) => s.id === set.wear) : undefined;
    if (!made && !DRAWN.includes(set.theme)) {
      const ready = looks?.find((l) => l.id === set.theme);
      if (ready) made = { ...ready.style, ...(set.style === 'contrast' && { surface: 'contrast' }) };
    }
    const mark = JSON.stringify(made ?? [DRAWN.includes(set.theme) ? set.theme : TIDE.theme, set.style]);
    if (mark === wanted) return;
    wanted = mark;
    if (!made) {
      wear({ theme: DRAWN.includes(set.theme) ? set.theme : TIDE.theme, style: set.style, values: {} });
      return;
    }
    // Until it is there, and if it can't be had, the deck wears what it wore, or Tide.
    ed.api.post('/admin/style/resolve', { style: made }).then((r) => {
      if (!ed.alive || wanted !== mark) return;
      wear({ theme: 'made', style: set.style, light: r.light, mark: r.mark, hold: r.hold, values: r.values });
    }, () => {
      if (ed.alive && wanted === mark) wear(TIDE);
    });
  }

  ed.api.get('/admin/style').then((list) => {
    if (!ed.alive) return;
    looks = list.looks;
    dress();
  }, () => {});

  // The computer's name as the phone has it, if the program has said it.
  const host = () => ed.facts.now.system?.addresses.find((a) => a.endsWith('.local'))?.slice(0, -6) || 'This computer';

  // --- The places ---

  // Where every key and empty place of the page stands, in the device on screen, by the slot of its cell. Upright
  // the empty places take the slots that are free sideways, and the rows that sideways hasn't, numbers of their own.
  function arrange(keys) {
    const up = shownOn === 'up';
    const columns = up ? UP_COLUMNS : COLUMNS;
    const plan = up ? upright(keys) : null;
    rows = up ? UP_ROWS : ROWS;
    const found = new Map(keys.map((key, i) => {
      const at = up ? plan.cells[i] : key.slot;
      return [key.slot, { x: at % columns, y: Math.floor(at / columns), w: key.w, h: key.h, key }];
    }));
    if (ed.page.kind !== 'keys') return found;
    if (up) rows = plan.rows;
    const taken = [...found.values()];
    const free = Array.from({ length: columns * rows }, (_, at) => at)
      .filter((at) => !covered(columns, at) && !taken.some((s) => holds(s, at % columns, Math.floor(at / columns))));
    const spare = up ? Array.from({ length: SLOTS }, (_, slot) => slot).filter((slot) => !covered(COLUMNS, slot)
      && !keys.some((k) => holds({ x: k.slot % COLUMNS, y: Math.floor(k.slot / COLUMNS), w: k.w, h: k.h },
        slot % COLUMNS, Math.floor(slot / COLUMNS)))) : free;
    free.forEach((at, i) => {
      found.set(spare[i] ?? SLOTS + i - spare.length, { x: at % columns, y: Math.floor(at / columns), w: 1, h: 1 });
    });
    return found;
  }

  // A place that the device or the page doesn't have says nothing of a key that stood there.
  function clearCell(node) {
    for (const name of STATES) node.removeAttribute(name);
    delete node.dataset.view;
    node.replaceChildren();
  }

  function paintCell(node, slot, seat, { earlier, marked, n, empty }) {
    const key = seat.key;
    node.style.setProperty('grid-area', gridArea(seat));
    if (key) Object.assign(node.dataset, { w: key.w, h: key.h });
    else {
      delete node.dataset.w;
      delete node.dataset.h;
    }
    const selected = !!key && ed.chosenIds.includes(key.id);
    const off = !!key && isOff(ed.config, key);
    node.toggleAttribute('data-many', selected && ed.selection.type === 'keys');
    node.toggleAttribute('data-key', !!key);
    node.toggleAttribute('data-off', off);
    node.toggleAttribute('data-draft', !!key?.draft);
    node.toggleAttribute('data-differs', marked.has(slot));
    if (earlier) node.setAttribute('aria-disabled', 'true');
    else node.removeAttribute('aria-disabled');
    node.toggleAttribute('data-selected', selected);
    if (selected) node.setAttribute('aria-current', 'true');
    else node.removeAttribute('aria-current');
    const name = key ? key.label || TYPES[key.action.type]?.[0] : `Empty place ${empty}`;
    node.setAttribute('aria-label',
      `${name}${key?.draft ? ', not finished' : ''}${marked.has(slot) ? ', differs from now' : ''}`);
    if (key) node.setAttribute('aria-description', `F${n}`);
    else node.removeAttribute('aria-description');
    node.title = key ? name : '';

    // Drawn anew only when what it shows is another.
    const drawn = key && off && !key.off ? { ...key, off: true } : key;
    const view = key ? JSON.stringify([faceOf(ed, drawn, n), key.w, key.h, key.action.type, key.action.agent]) : 'empty';
    if (node.dataset.view === view) return;
    node.dataset.view = view;
    if (key) {
      node.replaceChildren(drawKey(ed, drawn, n));
      // A tile has its words once the phone's file is here: its name is then measured again.
      if (/^(slider|widget)\./.test(key.action.type)) bringTiles().then(() => { if (ed.alive) phone.fit(); }, () => {});
    } else {
      node.replaceChildren(el('div', { class: 'key empty', 'aria-hidden': 'true' }), icon('plus'));
    }
  }

  // keys are those on screen, earlier those of an earlier state, marked the slots where it differs from now.
  function draw({ keys: given, earlier, marked }) {
    const { profile, page, config } = ed;
    const keys = bySlot(given);
    const at = profile.pages.indexOf(page);
    phone.form(shownOn);
    holder.dataset.kind = shownOn;
    dress();
    phone.frame({ profile, pages: profile.pages, current: page.id, host: host(), clock: config.settings.clock });
    seats = arrange(keys);
    // A page of 7 to 9 rows upright has smaller keys, and scrolls.
    const long = rows > UP_ROWS;
    if (long) grid.style.setProperty('--rows', rows);
    else grid.style.removeProperty('--rows');

    card.dataset.n = ranges(profile.pages)[at].first;
    kept.style.setProperty('grid-area', gridArea({ x: 0, y: 0, w: 2, h: 2 }));
    sessions.hidden = page.kind === 'keys';
    grid.toggleAttribute('data-self', page.kind !== 'keys');
    sessions.style.setProperty('grid-area', shownOn === 'up' ? '3 / 1 / span 2 / span 3' : '1 / 3 / span 2 / span 4');
    // Empty places are counted from 1, in the order in which they are seen.
    const empties = [...seats].filter(([, s]) => !s.key).map(([slot]) => slot);
    cells.forEach((node, slot) => {
      const seat = seats.get(slot);
      node.hidden = !seat;
      if (!seat) {
        clearCell(node);
        return;
      }
      paintCell(node, slot, seat, {
        earlier, marked, n: seat.key && numberAt(profile.pages, at, keys, keys.indexOf(seat.key)),
        empty: empties.indexOf(slot) + 1,
      });
    });

    const held = ed.selectedKey();
    const chosen = held && !earlier && seats.get(held.slot);
    corner.hidden = !chosen;
    if (chosen) corner.style.setProperty('grid-area', gridArea(chosen));

    paintBoard();
    paintSize();
    keysHint.hidden = !(page.kind === 'keys' && shownOn !== 'up' && !earlier);
    upNote.hidden = !(page.kind === 'keys' && shownOn === 'up');
    scrolls.textContent = long ? `This page needs ${rows} rows upright, so it scrolls there.` : '';
    scrolls.hidden = !long;
    paintMoved(earlier);
  }

  // --- The board of a tablet ---

  function paintBoard() {
    const node = phone.board(shownOn === 'wide');
    if (node && node !== readouts) {
      // preview.js makes a new one each time the board comes back.
      node.classList.add('l-readout');
      node.setAttribute('role', 'button');
      node.setAttribute('tabindex', '0');
      node.setAttribute('aria-label', 'Readouts');
      node.addEventListener('click', () => ed.clickBoard());
      node.addEventListener('keydown', (e) => {
        if (e.key !== 'Enter' && e.key !== ' ') return;
        e.preventDefault();
        ed.clickBoard();
      });
    }
    readouts = node;
    if (!node) return;
    const chosen = ed.selection?.type === 'board';
    node.toggleAttribute('data-selected', chosen);
    if (chosen) node.setAttribute('aria-pressed', 'true');
    else node.removeAttribute('aria-pressed');
  }

  const boardPanel = () => ({
    title: 'Readouts',
    kind: 'board',
    body: [
      sect('What it shows', el('ul', { class: 'l-readouts' },
        READOUTS.map(([title, small]) => el('li', {}, title, el('small', {}, small))))),
      sect('Where it shows',
        WHERE.map(([where, how]) => el('div', { class: 'line l-where' }, el('span', {}, where), el('span', {}, how))),
        el('p', {}, 'A phone has no room for it. There the same readings sit on keys.'),
        el('p', {}, 'It shows on windows of 880 by 640 px or more, and upright from 740 by 900.')),
    ],
  });

  // --- Keys that moved ---

  const numbers = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten'];
  const named = (page) => el('span', { class: 'l-name', title: page.name }, page.name);
  const showButton = (page) => el('button', { type: 'button', class: 'btn', onClick: () => ed.showPage(page.id) },
    el('span', {}, 'Show ', named(page)));
  const gotIt = (from) => el('button', {
    type: 'button', class: 'btn quiet', 'data-focus': 'got-it', onClick: () => ed.seen(from),
  }, 'Got it');

  function paintMoved(earlier) {
    const { page, profile } = ed;
    let text = null;
    let acts = [];
    let mark = '';
    if (!earlier && page.moved && page.keys.length) {
      // The keys came to this page.
      const from = profile.pages.find((p) => p.id === page.moved);
      const n = page.keys.length;
      const these = n === 1 ? 'This key' : `These ${n} keys`;
      const they = n === 1 ? 'it' : 'they';
      text = from
        ? [el('b', {}, `${these} stood on “`, named(from), '”.'), ` A page now has 18 places, so ${they} moved here.`
          + ' Nothing was removed.']
        : [el('b', {}, `${these} moved here.`), ' A page now has 18 places. Nothing was removed.'];
      acts = [from && showButton(from), gotIt(page.moved)];
      mark = JSON.stringify(['came', page.id, from?.name, n]);
    } else if (!earlier) {
      // The keys left this page.
      const to = profile.pages.filter((p) => p.moved === page.id && p.keys.length);
      const n = to.reduce((sum, p) => sum + p.keys.length, 0);
      if (n) {
        const names = to.flatMap((p, i) => [i ? (i === to.length - 1 ? ' and ' : ', ') : '', '“', named(p), '”']);
        text = [el('b', {}, 'A page now has 18 places. This one had 24.'),
          n === 1 ? ' One key stood in a place that no longer exists. It moved to '
            : ` ${numbers[n] ?? n} keys stood in places that no longer exist. They moved to `,
          ...names, ', in the same order. Nothing was removed.'];
        acts = [showButton(to[0]), gotIt(page.id)];
        mark = JSON.stringify(['left', page.id, to.map((p) => [p.id, p.name]), n]);
      }
    }
    moved.hidden = !text;
    // Said once, not with every drawing.
    if (mark === banner) return;
    banner = mark;
    movedText.replaceChildren(...text ?? []);
    movedActs.replaceChildren(...acts.filter(Boolean));
  }

  // --- The pointer and the keyboard ---

  // The deck's own pixels of one place and of the room between two.
  function metrics() {
    const css = getComputedStyle(grid);
    return {
      u: parseFloat(css.gridTemplateColumns), gap: parseFloat(css.columnGap), columns: shownOn === 'up' ? UP_COLUMNS : COLUMNS,
    };
  }

  // The place under the pointer, also when that is a gap between places.
  function under(e) {
    const rect = grid.getBoundingClientRect();
    const { u, gap, columns } = metrics();
    const at = (pointer, edge, most) => clamp(Math.floor((pointer - edge) / phone.scale / (u + gap)), 0, most - 1);
    return { x: at(e.clientX, rect.left, columns), y: at(e.clientY, rect.top, rows) };
  }

  // Shows where a dragged or resized key would be, or nothing. What lies outside the grid is not drawn.
  function showFrame(area, fits) {
    frame.hidden = !area;
    if (!area) return;
    const { columns } = metrics();
    const x = Math.max(area.x, 0);
    const y = Math.max(area.y, 0);
    frame.style.setProperty('grid-area', gridArea({
      x, y, w: Math.min(area.x + area.w, columns) - x, h: Math.min(area.y + area.h, rows) - y,
    }));
    frame.toggleAttribute('data-bad', !fits);
  }

  // The size for where the pointer is, from the key at slot: it snaps to the nearest corner.
  function sizeAt(e, slot) {
    const { u } = metrics();
    const at = cells[slot].getBoundingClientRect();
    const two = (pointer, edge) => (pointer - edge) / phone.scale > 1.5 * u;
    return { w: two(e.clientX, at.left) ? 2 : 1, h: two(e.clientY, at.top) ? 2 : 1 };
  }

  // Where a new key of that size and slot stands upright, with the keys of the page.
  function uprightArea(slot, size) {
    const keys = bySlot([...ed.page.keys, { slot, ...size }]);
    const at = upright(keys).cells[keys.findIndex((k) => k.slot === slot)];
    return { x: at % UP_COLUMNS, y: Math.floor(at / UP_COLUMNS), ...size };
  }

  // The slot of the place beyond one in the direction, or its own at the grid's edge and beside the kept place.
  function beyond(slot, [dx, dy]) {
    const seat = seats.get(slot);
    if (!seat) return slot;
    const x = seat.x + (dx > 0 ? seat.w : dx);
    const y = seat.y + (dy > 0 ? seat.h : dy);
    const there = [...seats].find(([, s]) => holds(s, x, y));
    return there ? there[0] : slot;
  }

  // The cell of a slot, or else the first one that is shown.
  function focusCell(slot) {
    (cells[slot]?.hidden === false ? cells[slot] : cells.find((node) => !node.hidden))?.focus();
  }

  return {
    grid,
    node: phone.node,
    cells,
    seg,
    moved,
    sizeLine,
    holder,
    hints: [keysHint, upNote],
    draw,
    // Once all of the view is drawn: a line that went and one that came leave the box as high as it was, which no
    // observer sees.
    fit: () => phone.fit(),
    boardPanel,
    under,
    showFrame,
    sizeAt,
    uprightArea,
    beyond,
    focusCell,
    focusBoard: () => readouts?.focus(),
    get upright() { return shownOn === 'up'; },
    get tablet() { return shownOn === 'wide'; },
    get look() { return look; },
    destroy: () => phone.destroy(),
  };
}
