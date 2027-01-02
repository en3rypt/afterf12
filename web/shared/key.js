// Draws a key: on the phone, and as a picture in the editor. Importing it does nothing.

import { el } from '/s/shared/dom.js';
import { symbol, mark } from '/s/shared/symbols.js';

export const COLOURS = ['blue', 'sky', 'violet', 'teal', 'pink', 'slate'];

// The colour of a key that has none of its own, by what it does.
const AUTO = {
  url: 'teal', macro: 'blue', clipboard: 'blue', shortcut: 'violet', page: 'sky', profile: 'sky',
  'claude.new': 'violet', 'claude.prompt': 'violet',
};
export const colourOf = ({ colour, kind, ref }) => (COLOURS.includes(colour) && colour)
  || (ref === 'mic.mute' ? 'pink' : AUTO[kind] ?? 'slate');

// Numbers of a profile's pages, from F13. The card is the first key of each page of keys.
// pages: [{ keys: n } | { sessions: true }]
export function numbers(pages) {
  let next = 13;
  return pages.map((page) => {
    const first = next;
    next += page.sessions ? 8 : page.keys + 1;
    return { first, last: next - 1 };
  });
}

// A key with its parts and nothing in them. With tag 'span' it is a picture.
export function makeKey({ w = 1, h = 1, tag = 'button', hold = false } = {}) {
  const node = el(tag, { type: tag === 'button' && 'button', class: 'key' },
    el('span', { class: 'chip', 'aria-hidden': 'true' }),
    el('span', { class: 'badge', 'aria-hidden': 'true' }, '!'),
    el('span', { class: 'label' }, el('bdi', { class: 'name' }), el('span', { class: 'state' })),
    el('span', { class: 'strip', hidden: true }, el('i')));
  if (w === 2) node.classList.add('w2');
  if (h === 2) node.classList.add('h2');
  if (hold) { node.classList.add('hold'); node.append(sig()); }
  return node;
}

// Where a look draws a hold as a line or as the whole key. Always the last part.
const sig = () => el('span', { class: 'sig', 'aria-hidden': 'true' });

// A letter as wide as it is high, as in Chinese, Japanese and Korean: two of them don't fit on a plate.
const full = (letter) => letter > '\u2e80';

// art: { app: address } | { symbol: name } | { text } | { count }
function drawArt(chip, { app, symbol: name, text, count }) {
  let letters = String(count ?? text ?? '');
  if (count === undefined && [...letters].some(full)) [letters] = letters;
  chip.classList.toggle('pic', !!app);
  chip.classList.toggle('letters', !app && !name);
  chip.classList.toggle('three', !app && !name && [...letters].length >= 3);
  if (app) chip.replaceChildren(el('img', { src: app, alt: '', draggable: 'false' }));
  else chip.replaceChildren(name ? symbol(name) : letters);
}

// The line of state: a mark, the word, and the arrow when a tap opens something.
function stateOf({ mark: kind, tone, word = '', opens }) {
  const kids = [];
  if (kind === 'dot' || kind === 'ring' || kind === 'ring2') {
    const ring = kind !== 'dot';
    const plain = kind === 'ring2' ? 'ring2' : ring ? 'weak' : 'ink';
    kids.push(el('i', { class: ring && 'ring', 'data-tone': tone ?? plain }));
  } else if (kind) {
    const drawing = mark(kind);
    drawing.classList.add('pre');
    const colour = tone ?? (kind === 'tick' ? 'ok' : null);
    if (colour) drawing.dataset.tone = colour;
    kids.push(drawing);
  }
  kids.push(word);
  if (opens) kids.push(mark('opens'));
  return kids;
}

const drawn = new WeakMap(); // key node → what it shows, as text

// view: { name, n, art, colour, hold, lit, off, failed, unsure, two, mark, opens, tone, word, progress, reader }.
// It sets everything that can change, and draws anew only what differs.
export function paintKey(node, view) {
  const all = JSON.stringify(view);
  const was = drawn.get(node) ?? {};
  if (was.all === all) return;
  const art = JSON.stringify(view.art ?? null);
  const said = JSON.stringify([view.mark, view.tone, view.word, view.opens]);
  drawn.set(node, { all, art, said });

  const [chip, , label, strip] = node.children;
  const [name, state] = label.children;
  const classes = {
    hold: view.hold, tog: view.lit !== undefined, on: view.lit, off: view.off,
    failed: view.failed, unsure: view.unsure, two: view.two,
    worded: view.word === 'Hold', // the word says that a hold is needed
  };
  for (const [cls, on] of Object.entries(classes)) node.classList.toggle(cls, !!on);
  node.dataset.c = view.colour ?? 'slate';
  if (view.n) node.dataset.n = view.n;
  else delete node.dataset.n;

  if (art !== was.art) drawArt(chip, view.art ?? {});
  if (name.textContent !== view.name) name.textContent = view.name;
  state.classList.toggle('wrap', !!view.two);
  if (said !== was.said) state.replaceChildren(...stateOf(view));

  const going = typeof view.progress === 'number';
  strip.hidden = !going;
  strip.firstChild.className = view.tone === 'busy' ? 'busy' : '';
  if (going) strip.firstChild.style.setProperty('--v', `${view.progress * 100}%`);

  const line = node.querySelector(':scope > .sig');
  if (!view.hold) line?.remove();
  else if (!line) node.append(sig());

  const heard = view.reader ?? view.word;
  const first = heard ? `${view.name}, ${heard}` : view.name;
  node.setAttribute('aria-label', view.hold ? `${first}. Needs a hold. Activate twice.` : first);
  // Only a button can be pressed or not.
  if (node.localName === 'button' && view.lit !== undefined) node.setAttribute('aria-pressed', String(!!view.lit));
  else node.removeAttribute('aria-pressed');
}

// A name too long for one line takes two smaller ones.
export function fitKey(node) {
  node.classList.remove('long');
  const name = node.querySelector('.name');
  if (name && name.scrollWidth > name.clientWidth) node.classList.add('long');
}
