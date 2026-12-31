// The Style view: a preview of the deck in the frame of a phone, and at its side
// the styles and the themes.
// The keys are real ones, dressed by shared/keys.css and extra/look.css.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { symbol } from '/s/shared/symbols.js';
import { note } from './parts.js';

// word, name, dim line
const STYLES = [
  ['matte', 'Matte', 'Solid keys, dark seams'],
  ['soft', 'Soft', 'Slightly raised, light edge'],
  ['glass', 'Glass', 'Clear keys, soft colour'],
  ['contrast', 'Contrast', 'Strong outlines, no shades'],
];
const THEMES = [
  ['graphite', 'Graphite', 'Neutral, on black'],
  ['midnight', 'Midnight', 'Dark blue'],
  ['moss', 'Moss', 'Dark green'],
  ['paper', 'Paper', 'Light, for bright rooms'],
];

// The keys of the preview, each in the state the phone would give it. A macro
// key also takes a hold, as on the phone.
const KEYS = [
  { label: 'Browser', art: { text: 'Br' }, lamp: 'full' },
  { label: 'Mail', art: { text: 'Ma' }, lamp: 'short' },
  { label: 'Notes', art: { text: 'No' } },
  { label: 'Lock', art: { symbol: 'lock' } },
  { label: 'Mute', art: { symbol: 'vol-mute' }, fill: 'on' },
  { label: 'Approvals', art: { count: 2 }, fill: 'call' },
  {
    label: 'Start day', art: { symbol: 'day' }, lamp: 'busy', steps: 3, done: 1, holdable: true, macro: true,
  },
  { label: 'Deploy', art: { symbol: 'run' }, lamp: 'bad', macro: true },
  { name: 'web', word: 'Working', project: 'Claude', lamp: 'busy' },
  { name: 'api', word: 'Done', project: 'Codex', lamp: 'ok' },
  { name: 'docs', word: 'At computer', project: 'Claude', lamp: 'call' },
  { label: 'Mic', art: { symbol: 'mic' }, fill: 'well' },
];

// draw and makeKey are the parts of phone/deck.js that make a key's elements.
function draw(art) {
  if (art.symbol) return symbol(art.symbol);
  return el('b', { class: art.count ? 'count' : null }, art.count ?? art.text);
}

function makeKey(key) {
  const session = key.name !== undefined;
  const parts = session ? ['lamp', 'fill', 'name', 'word', 'project'] : ['lamp', 'fill', 'art', 'label'];
  const node = el('button', {
    class: 'key',
    type: 'button',
    tabindex: '-1',
    'data-fill': key.fill ?? 'normal',
    'data-lamp': key.lamp ?? 'none',
    'data-holdable': key.holdable,
    disabled: key.fill === 'well',
  }, parts.map((part) => el('span', { class: part })));
  const part = (name) => node.querySelector(`.${name}`);
  if (session) {
    for (const name of ['name', 'word', 'project']) part(name).textContent = key[name];
  } else {
    part('lamp').append(...Array.from({ length: key.steps ?? 0 }, (_, i) => el('i', { 'data-on': i < key.done })));
    if (key.art) part('art').append(draw(key.art));
    part('label').textContent = key.label;
  }
  return node;
}

// The file with the looks is loaded the first time a preview shows.
let looks;
export function loadLooks() {
  looks ??= document.head.appendChild(el('link', { rel: 'stylesheet', href: '/s/extra/look.css' }));
}

export function mount(root, { config: given, save }) {
  loadLooks();

  let config = given;
  let look = config.settings.look;
  const keys = KEYS.map(makeKey);
  // The preview's keys can be pressed with the mouse, and nothing comes of it.
  const detach = keys.map((node, i) => attachPress(node, {
    onTap: () => {},
    onHold: KEYS[i].macro ? () => {} : undefined,
    enabled: () => node.dataset.fill !== 'well',
  }));
  const preview = el('div', {
    class: 'look-preview deck wall',
    'aria-hidden': 'true',
    // A press must not move the focus into the preview.
    onMousedown: (e) => e.preventDefault(),
  }, keys);

  const boxes = []; // {box, set, word} of every choice
  const inputs = []; // {input, set, word}
  const glass = note('', 'Phones that ask for less transparency show solid keys.');

  // Dresses the preview and every choice in what is chosen.
  function show() {
    Object.assign(preview.dataset, { style: look.style, theme: look.theme });
    for (const { box, set, word } of boxes) {
      Object.assign(box.dataset, { style: look.style, theme: look.theme, [set]: word });
    }
    glass.hidden = look.style !== 'glass';
  }

  function group(set, title, choices) {
    const radios = choices.map(([word, name, line]) => {
      const about = `look-${word}`;
      const input = el('input', {
        type: 'radio',
        name: `look-${set}`,
        value: word,
        'aria-label': name,
        'aria-describedby': about,
      });
      input.checked = look[set] === word;
      inputs.push({ input, set, word });
      input.addEventListener('change', () => {
        look[set] = word;
        show();
        save(config);
      });
      // inert: the key is only a picture of the choice
      const box = el('span', { class: 'look-box deck wall', inert: true }, makeKey({ label: name }));
      boxes.push({ box, set, word });
      return el('label', { class: 'look-choice' },
        el('span', { class: 'look-frame' }, input, box),
        el('span', { class: 'dim', id: about }, line));
    });
    return el('div', { class: 'sect' },
      el('h3', { id: `look-${set}` }, title),
      el('div', { class: 'look-choices', role: 'radiogroup', 'aria-labelledby': `look-${set}` }, radios));
  }

  const page = el('div', { class: 'work look' },
    el('section', { class: 'stage' },
      el('div', { class: 'canvas' },
        el('div', { class: 'device' }, preview),
        el('div', { class: 'look-notes' },
          note('', 'Orange means that something needs you, in every look.'),
          glass))),
    el('aside', { class: 'panel look-side p-side', 'aria-label': 'Style' },
      el('header', {}, el('h2', {}, 'Style and theme')),
      el('div', { class: 'scroll' },
        group('style', 'Style', STYLES),
        group('theme', 'Theme', THEMES))));
  show();
  root.append(page);

  return {
    // A newer version of the deck is shown where the person is.
    update(next) {
      config = next;
      look = next.settings.look;
      for (const { input, set, word } of inputs) input.checked = look[set] === word;
      show();
    },
    destroy() {
      for (const off of detach) off();
      page.remove();
    },
  };
}
