// The library of the Deck view: what can be added to a page.

import { el, clear } from '/s/shared/dom.js';
import { symbol } from '/s/shared/symbols.js';
import { icon } from './icons.js';
import { iconButton } from './parts.js';
import { STARTERS } from './starters.js';
import { SYSTEM, TYPES, WIDGETS } from './kinds.js';

// The actions of the library, in order.
const ACTIONS = [
  ...Object.entries(SYSTEM).map(([op, [name]]) => ({ kind: 'action', type: 'system', op, name })),
  ...['input.keys', 'input.text', 'url', 'clipboard', 'shortcut', 'page', 'profile',
    'claude.approvals', 'claude.new', 'claude.prompt']
    .map((type) => ({ kind: 'action', type, name: TYPES[type][0] })),
];
const WIDGET_ITEMS = Object.keys(WIDGETS).map((type) => ({ kind: 'action', type, name: TYPES[type][0] }));

export function createLibrary(ed) {
  let query = '';
  let listed = ''; // what the groups were built from

  // What can be added. The search field stays while the groups below are built anew.
  const search = el('input', {
    type: 'search', placeholder: 'Search apps', 'aria-label': 'Search apps', 'data-focus': 'search', 'data-local': true,
  });
  search.value = query;
  const found = el('ul');
  const foundCount = el('span');
  const fill = () => {
    const wanted = query.trim().toLowerCase();
    const matches = (ed.apps ?? []).filter((a) => a.name.toLowerCase().includes(wanted));
    clear(found).append(...matches.map((a) => entry({ kind: 'app', id: a.id }, a.name,
      a.icon && el('img', { src: a.icon, alt: '', draggable: 'false' }))));
    foundCount.textContent = matches.length;
  };
  search.addEventListener('input', () => {
    query = search.value;
    fill();
  });
  const groups = el('div', { class: 'scroll' });
  const shelf = el('aside', { class: 'panel l-shelf p-list', 'aria-label': 'Add a key' },
    el('header', {}, el('h2', {}, 'Add a key'),
      // Only the drawer of a narrow window can be closed.
      el('span', { class: 'for-narrow end' }, iconButton('close', 'Close', () => ed.closeLibrary()))),
    el('div', { class: 'sect l-search' }, el('div', { class: 'search' }, icon('search'), search)),
    groups,
    el('div', { class: 'foot' },
      el('p', { class: 'hint' }, 'Drag onto the deck, or press Enter to add it to the first free place.')));

  function entry(item, name, picture, note) {
    return el('li', {}, el('button', {
      type: 'button',
      class: 'item l-item',
      draggable: 'true',
      title: note || undefined,
      'data-focus': `${item.kind}:${item.id ?? item.name}`,
      onClick: () => ed.place(item, null),
      onDragstart: (e) => ed.startDrag(e, { type: 'item', item }),
    }, el('span', { class: 'glyph' }, picture), el('span', {}, name)));
  }

  const group = (title, count, ...rest) => el('div', { class: 'group' }, el('h3', {}, title, count), ...rest);
  // A group whose entries have a symbol before their name.
  const listOf = (title, entries) => group(title, el('span', {}, entries.length), el('ul', {}, entries));
  const mini = (name) => symbol(name, 13);
  const actionEntry = (item) => entry(item, item.name,
    mini(item.type === 'system' ? SYSTEM[item.op][1] : TYPES[item.type][1]));

  // Only when what they list has changed, so that the scroll place and the focus stay.
  function render() {
    const mark = JSON.stringify([ed.apps, ed.appsError, ed.config.macros.map((m) => [m.id, m.name])]);
    if (mark === listed) return;
    listed = mark;
    const top = groups.scrollTop;
    const focused = groups.contains(document.activeElement) ? document.activeElement.dataset.focus : null;
    fill();
    groups.replaceChildren(
      group('Apps', foundCount, found, el('p', { class: 'error', role: 'alert' }, ed.appsError)),
      listOf('Actions', ACTIONS.map(actionEntry)),
      listOf('Widgets', WIDGET_ITEMS.map(actionEntry)),
      listOf('Macros', ed.config.macros.map((m) => entry({ kind: 'macro', id: m.id }, m.name, mini('run')))),
      listOf('Starters', STARTERS.map((s) => entry({ kind: 'starter', id: s.id }, s.name,
        mini(s.icon ?? 'terminal'), s.note))));
    groups.scrollTop = top;
    if (focused) groups.querySelector(`[data-focus="${CSS.escape(focused)}"]`)?.focus({ preventScroll: true });
  }

  return { node: shelf, render, focusSearch: () => search.focus() };
}
