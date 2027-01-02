// The colours of keys: the seven choices as one control, in the panel of a key (keypanel.js) and in that of several
// chosen keys (pages.js).

import { el } from '/s/shared/dom.js';
import { colourOf } from '/s/shared/key.js';
import { sect } from './parts.js';

// The colours a key can have, and "" for the colour of what it does.
export const COLOURS = [
  ['', 'Automatic'], ['blue', 'Blue'], ['sky', 'Sky'], ['violet', 'Violet'], ['teal', 'Teal'], ['pink', 'Pink'],
  ['slate', 'Grey'],
];

const NAMES = new Map(COLOURS);
const STEP = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 };
const HOW_MANY = ['none', 'one', 'both', 'all three', 'all four', 'all five', 'all six', 'all seven', 'all eight'];

// The colour that "Automatic" gives a key.
export const autoColour = ({ action }) => colourOf({ kind: action.type, ref: action.op });

// A colour is only seen, so each says its name, and "Automatic" which colour it is. auto is that colour, or undefined
// where the keys that are meant would get different ones.
export function nameSwatch(node, [word, name], auto) {
  const said = word || !auto ? name : `${name} (${NAMES.get(auto).toLowerCase()})`;
  node.setAttribute('aria-label', said);
  node.title = said;
  const shown = word || auto;
  if (shown) node.dataset.c = shown;
  else delete node.dataset.c;
}

// The seven colours as one choice. The arrow keys move and choose. chosen is the word that is checked, "" for
// "Automatic", and undefined where the keys differ: then none is checked and the keyboard comes to the first.
export function swatches({ chosen, auto, choose }) {
  const buttons = COLOURS.map((colour, i) => {
    const [word] = colour;
    const own = word === chosen;
    const reached = own || (chosen === undefined && !i);
    const node = el('button', {
      type: 'button',
      class: word ? 'k-swatch' : 'k-swatch auto',
      role: 'radio',
      'aria-checked': String(own),
      tabindex: reached ? '0' : '-1',
      // The focus goes with the chosen one, also after an undo.
      'data-focus': reached && 'colour',
      onClick: () => choose(word),
    });
    nameSwatch(node, colour, auto);
    return node;
  });
  return el('div', {
    class: 'k-swatches',
    role: 'radiogroup',
    'aria-label': 'Colour',
    onKeydown: (e) => {
      const by = STEP[e.key];
      if (!by || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
      e.preventDefault();
      const next = buttons[(buttons.indexOf(e.target) + by + buttons.length) % buttons.length];
      next.focus();
      next.click();
    },
  }, buttons);
}

const same = (values) => (values.every((value) => value === values[0]) ? values[0] : undefined);
const inWords = (n) => HOW_MANY[n] ?? `all ${n}`;
const COUNTS = ['One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten'];
const without = (n) => n > 0 && `${COUNTS[n - 1] ?? n} can't have a colour.`;

// "Colour" for several chosen keys. Only a key with an "Icon" can have one (marked says which has), and it does not
// show on an app's own picture. A choice is one step of undo.
export function severalColours(ed, keys, { marked, picture }) {
  const icons = keys.filter(marked);
  const some = icons.filter((key) => !picture(key));
  const others = keys.length - some.length;
  if (!some.length) {
    // Where no key has an "Icon", there is nothing to say.
    return icons.length ? sect('Colour', el('p', {}, "An app's own picture keeps its colours.")) : null;
  }
  const chosen = same(some.map((key) => key.colour ?? ''));

  function choose(word) {
    const changed = some.filter((key) => (key.colour ?? '') !== word);
    if (!changed.length) return;
    ed.change(() => {
      for (const key of changed) {
        if (word) key.colour = word;
        else delete key.colour;
      }
    });
    ed.render();
    ed.box.querySelector('.p-side [data-focus="colour"]')?.focus({ preventScroll: true });
    const left = others ? ` ${others} can't have a colour.` : '';
    ed.done(`Changed the colour of ${changed.length} ${changed.length === 1 ? 'key' : 'keys'}.${left}`, ed.undoLast);
  }

  const words = [
    chosen === undefined && `They have different colours. Choose one to give it to ${inWords(some.length)}.`,
    without(others),
  ].filter(Boolean).join(' ');
  return sect('Colour',
    swatches({ chosen, auto: same(some.map(autoColour)), choose }),
    words && el('p', {}, words));
}
