// What a key of the configuration looks like at rest, drawn with the phone's own files: its name, its mark and its
// number, and never a reading.

import { el } from '/s/shared/dom.js';
// The card at rest, for the place that is kept for requests: the phone's own.
export { restingCard } from '/s/shared/card.js';
import {
  colourOf, makeKey, numbers, paintKey,
} from '/s/shared/key.js';
import { artOf } from './keypanel.js';

const OPENS = ['url', 'page', 'profile', 'claude.prompt']; // what a tap opens something for
const LIVE = /^(slider|widget)\./;

// The words at rest, in the phone's order. What depends on the computer or on the phone is not known here.
function atRest({ draft, off, hold, action }) {
  if (draft) return { word: 'Not finished' };
  if (off) return { word: 'Off in the editor' };
  if (action.type === 'claude.approvals') return { word: 'Nothing waits' };
  if (OPENS.includes(action.type)) return { opens: true, word: 'Opens' };
  return { word: hold ? 'Hold' : '' };
}

// The view of a key for paintKey(). ed has config and, once they are known, apps. n is the key's number.
export function faceOf(ed, key, n) {
  const art = artOf(ed, key);
  // An app without a picture has letters, as on the phone.
  const drawn = 'img' in art && !art.img ? { text: [...key.label].slice(0, 2).join('') } : art;
  const unusable = !!(key.draft || key.off);
  return {
    name: key.label,
    n,
    art: drawn.img ? { app: drawn.img } : drawn,
    colour: colourOf({ colour: key.colour, kind: key.action.type, ref: key.action.op }),
    hold: !!key.hold && !unusable, // a key that can't be used has nothing to hold
    opens: false,
    off: unusable,
    ...atRest(key),
  };
}

// The live tiles are the phone's file, with its stylesheet: brought the first time one is drawn.
let tiles = null;
let asked = null;
export function bringTiles() {
  asked ??= import('/s/extra/tiles.js').then(async (module) => {
    await module.ready;
    tiles = module;
    return module;
  }).catch((error) => {
    asked = null; // asked for again with the next tile
    throw error;
  });
  return asked;
}

const sizes = ({ w, h }) => [w === 2 && 'w2', h === 2 && 'h2'];
const classes = (...names) => names.filter(Boolean).join(' ');

// A tile at rest, in place of what stands in node. Its caption is the key's own name, as on the phone.
function rest(node, key, view, { resting }) {
  const { type, agent } = key.action;
  const made = resting(type, { w: key.w, h: key.h, label: key.label, ref: agent });
  const cap = made.querySelector('.cap');
  if (cap && key.label) {
    if (type === 'slider.volume') cap.textContent = key.label;
    else cap.replaceChildren(el('bdi', { class: 'nm' }, key.label));
  }
  // A slider that can't be used says why where its speaker stands.
  if (view.off) {
    made.classList.add('off');
    made.querySelector(':scope > svg')?.remove();
    made.append(el('div', { class: 'foot state' }, view.word));
  }
  node.className = made.className;
  node.replaceChildren(...made.childNodes);
  holdOn(node, key);
}

function holdOn(node, key) {
  if (!key.hold) return;
  node.classList.add('hold');
  node.append(el('span', { class: 'sig', 'aria-hidden': 'true' }));
}

function drawTile(key, view) {
  const word = view.off ? view.word : '';
  const about = { 'data-n': view.n, 'data-c': view.colour, 'aria-label': word ? `${key.label}: ${word}` : key.label };
  // Switched off or unfinished, a tile is its name and why. The slider keeps its own shape.
  if (view.off && key.action.type !== 'slider.volume') {
    const node = el('div', { class: classes('key', ...sizes(key), 'off', 'ti-off'), ...about },
      el('span', { class: 'label' }, el('bdi', { class: 'name' }, key.label), el('span', { class: 'state' }, word)));
    holdOn(node, key);
    return node;
  }
  // Until the tiles are here, its name, as on the phone.
  const node = el('div', { class: classes('key', ...sizes(key), 'show', 'live'), ...about },
    el('span', { class: 'label' }, el('bdi', { class: 'name' }, key.label)));
  if (tiles) rest(node, key, view, tiles);
  else bringTiles().then((module) => rest(node, key, view, module), () => {}); // the name stays
  return node;
}

// A picture of a key, n its number. The caller puts it in a .dk; fit() of preview.js then gives long names two lines.
export function drawKey(ed, key, n) {
  const view = faceOf(ed, key, n);
  if (LIVE.test(key.action.type)) return drawTile(key, view);
  const node = makeKey({ w: key.w, h: key.h, tag: 'span' });
  paintKey(node, view);
  return node;
}

// The numbers of a profile's pages, from the pages of the configuration.
export const ranges = (pages) => numbers(pages.map((page) => (page.kind === 'sessions'
  ? { sessions: true } : { keys: page.keys.length })));

export const span = ({ first, last }) => (first === last ? `F${first}` : `F${first}–${last}`);
