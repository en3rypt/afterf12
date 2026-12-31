// The library of the Deck view: what can be added to a page, the search in that
// and in the keys of the deck, and how a thing of it is put on the page.

import { el, newId } from '/s/shared/dom.js';
import { symbol } from '/s/shared/symbols.js';
import { iconButton, search, empty, fold, marked } from './parts.js';
import { STARTERS } from './starters.js';
import {
  SYSTEM, TYPES, WIDGETS, TOO_MANY, isWidget, short, sizeOf, putKey, newAction, autoHold, missing,
} from './kinds.js';


const SHOWN = 8; // of a group, until "Show all"
const LATELY = 3;
const RESTS = 500; // ms without typing before the results are announced

// The actions of the library, in order.
const ACTIONS = [
  ...Object.entries(SYSTEM).map(([op, [name]]) => ({ kind: 'action', type: 'system', op, name })),
  ...['input.keys', 'input.text', 'url', 'clipboard', 'shortcut', 'page', 'profile',
    'claude.approvals', 'claude.new', 'claude.prompt']
    .map((type) => ({ kind: 'action', type, name: TYPES[type][0] })),
];
const WIDGET_ITEMS = Object.keys(WIDGETS).map((type) => ({ kind: 'action', type, name: TYPES[type][0] }));
// The starters that make a macro.
const MACRO_STARTERS = new Set(STARTERS.filter((s) => s.build({ apps: [], newId: () => '' }).macro).map((s) => s.id));

// Kept while the editor is open, and not stored.
const opened = new Set(); // the groups that are shown in full
const lately = []; // what was placed last, the newest first

// What of a key is searched. What it keeps to type, copy or send is not among
// it: that may be private, and a hit would show it on screen.
export function keyTexts(key, macros) {
  const { action } = key;
  const macro = action.type === 'macro' ? macros.find((m) => m.id === action.macro) : undefined;
  return {
    name: key.label || TYPES[action.type]?.[0] || action.type,
    others: [
      TYPES[action.type]?.[0],
      isWidget(action.type) && 'widget',
      action.type === 'system' && SYSTEM[action.op]?.[0],
      action.type === 'url' && action.url,
      action.type === 'shortcut' && action.name,
      macro?.name,
    ].filter(Boolean),
    // The first line of each script that a press runs.
    commands: [action.script, ...(macro?.steps ?? []).map((step) => step.script)]
      .map((script) => script?.trim().split('\n')[0].trim())
      .filter(Boolean),
  };
}

const mini = (name) => symbol(name, 13);
const picture = (image) => el('img', { src: image, alt: '', draggable: 'false' });
const two = (name, below) => el('span', { class: 'l-two' },
  el('span', { class: 'l-name' }, name), el('small', {}, below));
const kbd = (sign) => el('span', { class: 'kbd' }, sign);

export function createLibrary(ed) {
  let query = '';
  let found = null; // the results, while something is searched
  let listed = ''; // what the list was built from
  let pending = null; // {thing, had} what was chosen, until a key of it is on the deck
  let telling = 0; // the timer of the announcement

  const total = el('span', { class: 'tag' });
  const box = search({
    label: 'Search keys and widgets',
    onInput(value) {
      query = value;
      shelf.toggleAttribute('data-esc', query !== '');
      render();
      groups.scrollTop = 0;
      clearTimeout(telling);
      heard.textContent = '';
      if (found) {
        telling = setTimeout(() => {
          heard.textContent = `${found.keys.length} on your deck, ${found.things.length} to add`;
        }, RESTS);
      }
    },
    onDown: () => groups.querySelector('button')?.focus(),
  });
  const field = box.querySelector('input');
  field.setAttribute('data-focus', 'search');
  // A key may have got another name since the results were made.
  field.addEventListener('focus', () => render());
  box.append(el('span', { class: 'kbd l-slash', 'aria-hidden': 'true' }, '/'));

  const groups = el('div', { class: 'scroll' });
  const heard = el('p', { class: 'l-heard', role: 'status' });
  const foot = el('div', { class: 'foot' });
  const shelf = el('aside', { class: 'panel l-shelf p-list', 'aria-label': 'Add a key' },
    el('header', {}, el('h2', {}, 'Add a key'), el('div', { class: 'right' }, total,
      // Only the drawer of a narrow window can be closed.
      el('span', { class: 'for-narrow' }, iconButton('close', 'Close', () => ed.closeLibrary())))),
    el('div', { class: 'sect l-search' }, box),
    groups, heard, foot);

  // The foot of the list without a search, in the page and in the drawer, and
  // the keys of a search.
  const how = [
    el('p', { class: 'hint l-how' }, 'Drag onto the deck, or press ', kbd('Enter'),
      ' to add it to the first free place.'),
    el('p', { class: 'hint l-how-drawer' }, 'Tap a key to add it at the first free place.'),
  ];
  const goes = [el('span', {}, kbd('↑'), kbd('↓'), ' choose'), el('span', {}, kbd('Enter'), ' go to the key, or add it')];
  const clears = el('span', {}, kbd('Esc'), ' clear');

  function wipe() {
    field.value = '';
    field.dispatchEvent(new Event('input'));
    field.focus();
  }

  // Up and Down go through the list; Enter in the field takes the first result;
  // Escape clears the search from anywhere.
  shelf.addEventListener('keydown', (e) => {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    if (e.key === 'Escape' && query) wipe();
    else if (e.key === 'Enter' && e.target === field && !e.isComposing) {
      if (!e.repeat) groups.querySelector('[data-first]')?.click();
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const rows = [...groups.querySelectorAll('button')];
      const at = rows.indexOf(e.target);
      if (at < 0) return;
      if (e.key === 'ArrowDown') rows[at + 1]?.focus();
      else (at ? rows[at - 1] : field).focus();
    } else return;
    e.preventDefault();
    e.stopPropagation();
  });

  // "/" outside a field goes to the search.
  function onSlash(e) {
    if (e.key !== '/' || e.defaultPrevented || e.ctrlKey || e.metaKey || e.isComposing
      || e.target.closest?.('input, textarea, select, [contenteditable]')) return;
    // In a narrow window the drawer is opened first.
    if (shelf.checkVisibility()) field.focus();
    else if (!ed.openLibrary()) return;
    e.preventDefault();
  }
  document.addEventListener('keydown', onSlash);

  // --- What can be added ---

  // One thing that can be added. kind is the word that is searched, short the
  // one in "Used lately".
  const thing = (item, name, an, kind, more) => ({
    id: `${item.kind}:${item.id ?? item.name}`, item, name, an, kind, short: kind, ...more,
  });

  function sections() {
    const action = (item, an, kind) => thing(item, item.name, an, kind,
      { symbol: item.type === 'system' ? SYSTEM[item.op][1] : TYPES[item.type][1] });
    return [
      { title: 'Apps', things: (ed.apps ?? []).map((a) => thing({ kind: 'app', id: a.id }, a.name, 'An ', 'app',
        { image: a.icon, typed: true })) },
      { title: 'Actions', things: ACTIONS.map((item) => action(item, 'An ', 'action')) },
      { title: 'Widgets', things: WIDGET_ITEMS.map((item) => action(item, 'A ', 'widget')) },
      { title: 'Macros', things: ed.config.macros.map((m) => thing({ kind: 'macro', id: m.id }, m.name, 'A ', 'macro',
        { symbol: 'run', typed: true })) },
      { title: 'Starters', things: STARTERS.map((s) => thing({ kind: 'starter', id: s.id }, s.name, 'A ',
        MACRO_STARTERS.has(s.id) ? 'starter macro' : 'starter',
        { symbol: s.icon ?? 'terminal', note: s.note, short: 'starter' })) },
    ];
  }

  // The keys of the deck and the things to add that have wanted in them.
  function find(all, wanted) {
    const want = fold(wanted);
    const has = (text) => fold(text).includes(want);
    const { profiles, macros } = ed.config;
    const keys = profiles.flatMap((profile) => profile.pages.flatMap((page) => (page.keys ?? []).flatMap((key) => {
      const texts = keyTexts(key, macros);
      const command = texts.commands.find(has);
      if (!command && ![texts.name, ...texts.others].some(has)) return [];
      const { type, op, app } = key.action;
      return [{
        id: key.id, name: texts.name, command, page: page.name,
        profile: profiles.length > 1 ? profile.name : '',
        symbol: key.icon?.type === 'symbol' ? key.icon.value
          : type === 'system' ? SYSTEM[op]?.[1] : TYPES[type]?.[1] ?? (type === 'app' ? 'grid' : 'run'),
        image: type === 'app' && key.icon?.type !== 'symbol' ? ed.apps?.find((a) => a.id === app)?.icon : undefined,
      }];
    })));
    const things = all.flatMap((section) => section.things).filter((t) => [t.name, t.kind, t.note ?? ''].some(has));
    return { keys, things };
  }

  // --- What was placed last ---

  const deckKeys = () => ed.config.profiles.flatMap((p) => p.pages).flatMap((p) => p.keys ?? []);

  // Whether a key is what the library item makes. A starter makes what it likes.
  function isOf({ action }, item) {
    if (item.kind === 'app') return action.type === 'app' && action.app === item.id;
    if (item.kind === 'macro') return action.type === 'macro' && action.macro === item.id;
    if (item.kind === 'starter') return true;
    return action.type === item.type && (item.type !== 'system' || action.op === item.op);
  }

  function want(chosen) {
    pending = { thing: chosen, had: new Set(deckKeys().map((k) => k.id)) };
  }

  // Once its key is there, what was chosen counts as placed.
  function settle() {
    if (!pending) return;
    const { thing: chosen, had } = pending;
    if (!deckKeys().some((k) => !had.has(k.id) && isOf(k, chosen.item))) return;
    pending = null;
    const at = lately.indexOf(chosen.id);
    if (at >= 0) lately.splice(at, 1);
    lately.unshift(chosen.id);
    lately.length = Math.min(lately.length, LATELY);
  }

  // Forgets the choice, unless its key is still to come: one that lacks a value,
  // or a starter that asks for a project.
  function leave() {
    if (!ed.draft && ed.selection?.type !== 'project') pending = null;
  }

  // --- The list ---

  function row(entry, { focus = entry.id, below, small } = {}) {
    return el('li', {}, el('button', {
      type: 'button',
      class: below ? 'item tall l-item' : 'item l-item',
      draggable: 'true',
      title: entry.note ?? (entry.typed ? entry.name : undefined),
      'data-focus': focus,
      onClick: () => {
        want(entry);
        ed.place(entry.item, null);
        settle();
        leave();
      },
      onDragstart: (e) => {
        want(entry);
        ed.startDrag(e, { type: 'item', item: entry.item });
        if (e.defaultPrevented) pending = null;
      },
      onDragend: (e) => {
        if (e.dataTransfer.dropEffect === 'none') {
          pending = null;
          return;
        }
        settle();
        leave();
        render();
      },
    }, el('span', { class: 'glyph' }, entry.image ? picture(entry.image) : entry.symbol && mini(entry.symbol)),
    below ? two(marked(entry.name, query), below) : el('span', {}, entry.name),
    small && el('small', {}, small)));
  }

  // A key of the deck that was found: where it is, and the command that was hit.
  function keyRow(key) {
    const typed = (name) => el('span', {}, name);
    const below = ['on the page ', typed(key.page), key.profile && [', ', typed(key.profile)],
      key.command && [', runs ', ...marked(key.command, query)]];
    return el('li', {}, el('button', {
      type: 'button',
      class: 'item tall l-key',
      title: key.command ? `${key.name}: runs ${key.command}` : key.name,
      'data-focus': `deck:${key.id}`,
      'data-of': key.id,
      onClick: () => {
        ed.closeLibrary();
        ed.openKey(key.id);
      },
    }, el('span', { class: 'glyph' }, key.image ? picture(key.image) : key.symbol && mini(key.symbol)),
    two(marked(key.name, query), below)));
  }

  const group = (title, count, rows, ...rest) => el('div', { class: 'group', 'data-group': title },
    el('h3', {}, title, count !== null && el('span', {}, count)), el('ul', {}, rows), ...rest);

  function showAll(title, count) {
    return el('li', {}, el('button', {
      type: 'button',
      class: 'item l-all',
      'data-focus': `all:${title}`,
      onClick: () => {
        opened.add(title);
        render();
        // The first of those that have come.
        groups.querySelectorAll(`[data-group="${title}"] .l-item`)[SHOWN]?.focus();
      },
    }, `Show all ${count}`));
  }

  function browse(all) {
    const known = new Map(all.flatMap((section) => section.things).map((t) => [t.id, t]));
    const used = lately.map((id) => known.get(id)).filter(Boolean);
    return [
      used.length > 0 && group('Used lately', null,
        used.map((t) => row(t, { focus: `used:${t.id}`, small: t.short }))),
      ...all.map(({ title, things }) => {
        const whole = opened.has(title) || things.length <= SHOWN;
        return group(title, things.length,
          [(whole ? things : things.slice(0, SHOWN)).map((t) => row(t)), !whole && showAll(title, things.length)],
          title === 'Apps' && el('p', { class: 'error', role: 'alert' }, ed.appsError));
      }),
    ].filter(Boolean);
  }

  function results({ keys, things }) {
    if (!keys.length && !things.length) {
      return [empty('search', `Nothing is called “${query.trim()}”`,
        'No key, app or widget has this name. A command of your own is a macro.',
        el('button', { type: 'button', class: 'btn', onClick: wipe }, 'Clear the search'))];
    }
    // The hit is marked in the word for its kind too.
    const what = (t) => [t.an, ...marked(t.kind, query)];
    return [
      group('On your deck', keys.length, keys.map(keyRow)),
      group('To add', things.length, things.map((t) => row(t, { below: what(t) }))),
    ];
  }

  // Built anew only when what it shows has changed, so that the scroll place and
  // the focus stay.
  function render() {
    settle();
    const all = sections();
    const wanted = query.trim();
    found = wanted ? find(all, wanted) : null;
    // While something is searched, how many were found.
    total.textContent = found ? found.keys.length + found.things.length
      : all.reduce((sum, section) => sum + section.things.length, 0);
    const mark = JSON.stringify([query, found ?? [all, lately, [...opened]], ed.appsError]);
    if (mark !== listed) {
      listed = mark;
      const active = groups.contains(document.activeElement) ? document.activeElement : null;
      const top = groups.scrollTop;
      const at = active?.getBoundingClientRect().top;
      groups.replaceChildren(...(found ? results(found) : browse(all)));
      if (found) groups.querySelector('li button')?.setAttribute('data-first', '');
      groups.scrollTop = top;
      const again = active && groups.querySelector(`[data-focus="${CSS.escape(active.dataset.focus ?? '')}"]`);
      if (again) {
        groups.scrollTop += again.getBoundingClientRect().top - at; // the row stays under the pointer
        again.focus({ preventScroll: true });
      }
      const legend = found && el('div', { class: 'l-keys' }, found.keys.length + found.things.length > 0 && goes, clears);
      foot.replaceChildren(...(legend ? [legend] : how));
    }
    // The key that is open is marked among the results.
    const open = ed.selection?.type === 'key' ? ed.selection.id : null;
    for (const button of groups.querySelectorAll('[data-of]')) {
      if (button.dataset.of === open) button.setAttribute('aria-current', 'true');
      else button.removeAttribute('aria-current');
    }
  }

  // --- Putting a thing on the page ---

  function newKey(item, slot) {
    let label = item.name;
    let action;
    if (item.kind === 'app') {
      label = ed.apps?.find((a) => a.id === item.id)?.name ?? item.id;
      action = { type: 'app', app: item.id };
    } else if (item.kind === 'macro') {
      label = ed.config.macros.find((m) => m.id === item.id).name;
      action = { type: 'macro', macro: item.id };
    } else {
      action = newAction(ed, item.type, item.op);
    }
    if (isWidget(item.type)) label = WIDGETS[item.type];
    const key = {
      id: newId('k'), slot, ...sizeOf(item), label: short(label, 40), icon: { type: 'auto' }, hold: false, action,
    };
    autoHold(key, ed.config);
    return key;
  }

  // Why nothing was placed, under the grid.
  function refuse(why) {
    ed.say(why);
    ed.render();
  }

  // Puts a library item into a slot, or into the first free one.
  function place(item, slot) {
    ed.dropDraft();
    const on = ed.page;
    const size = sizeOf(item);
    const target = slot ?? ed.freeSlot(on, size);
    if (target === null) {
      refuse(size.w * size.h > 1 ? 'No room for this size' : 'This page is full');
      return;
    }
    const spot = slot !== null
      ? ed.landing(on, { x: slot % ed.limits.columns, y: Math.floor(slot / ed.limits.columns), ...size }) : undefined;
    if (spot === null) {
      refuse("It doesn't fit there");
      return;
    }
    if (item.type === 'widget.script' && ed.noScript(spot?.there)) {
      refuse(TOO_MANY);
      return;
    }
    if (item.kind === 'starter') {
      placeStarter(item.id, slot);
      return;
    }
    const key = newKey(item, target);
    const lacks = missing(key.action).length > 0;
    // These two have nothing that could be typed into the panel.
    if (lacks && (key.action.type === 'claude.new' || key.action.type === 'claude.prompt')) {
      refuse(key.action.type === 'claude.new'
        ? 'Add a project under Shared first' : 'Add a prompt under Shared first');
      return;
    }
    // A key that cannot be saved yet opens, so that its field can be filled.
    if (lacks) ed.openDraft(key.id);
    ed.change(() => putKey(on, key));
    ed.render();
    if (!ed.draft) ed.sayReplaced(spot?.there, key);
  }

  // A starter that works in a project asks for it, unless there is just one.
  function placeStarter(id, slot) {
    ed.dropDraft();
    const starter = STARTERS.find((s) => s.id === id);
    const { projects } = ed.config;
    if (starter.needsProject && projects.length !== 1) {
      ed.select({
        type: 'project', starter: id, slot, name: '', path: '', project: projects[0]?.id,
      });
      ed.focusPanel();
      return;
    }
    ed.addStarter(starter, slot, starter.needsProject ? projects[0].id : undefined);
  }

  return {
    node: shelf,
    render,
    place,
    focusSearch: () => field.focus(),
    destroy: () => document.removeEventListener('keydown', onSlash),
  };
}
