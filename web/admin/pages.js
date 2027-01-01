// The parts of the Deck view that are not of one key: the panels of the page, of
// the profile and of several keys, the project that a starter asks for, the
// entries of the profile menu, what is done to whole keys, pages and profiles,
// and the note under the phone while something is dragged. The state is in
// layout.js; everything here reads and changes it through ed. The drag of a key
// or of a thing of the library is here too.

import { el, newId } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { iconButton, sect, note, toggle, menu, count, limit } from './parts.js';
import { STARTERS } from './starters.js';
import { folderChooser } from './choose.js';
import { TOO_MANY, isWidget, short, sizeOf } from './kinds.js';
import { part, artOf, drawArt } from './keypanel.js';

// As many as a profile can hold: the editor makes 10, the move to 18 places up to 30.
const ORDINALS = ['First', 'Second', 'Third', 'Fourth', 'Fifth', 'Sixth', 'Seventh', 'Eighth', 'Ninth', 'Tenth',
  'Eleventh', 'Twelfth', 'Thirteenth', 'Fourteenth', 'Fifteenth', 'Sixteenth', 'Seventeenth', 'Eighteenth',
  'Nineteenth', 'Twentieth', 'Twenty-first', 'Twenty-second', 'Twenty-third', 'Twenty-fourth', 'Twenty-fifth',
  'Twenty-sixth', 'Twenty-seventh', 'Twenty-eighth', 'Twenty-ninth', 'Thirtieth'];
const HOVER = 600; // ms a dragged key stays over a tab before its page shows
const NUMBERS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten'];

const plural = (n, what) => `${n} ${what}${n === 1 ? '' : 's'}`;
const inWords = (n) => NUMBERS[n] ?? String(n);
const joinNames = (names) => (names.length < 2
  ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`);
// A widget has nothing to hold, but a script key runs a command when tapped.
const canHold = ({ action }) => !isWidget(action.type) || action.type === 'widget.script';

// --- Copies ---

// A copy has new IDs and is in all else what it was copied from: what was
// switched off stays off.
const copyName = (name) => `${short(name, 38).trimEnd()} 2`;
const copyKey = (key, slot = key.slot) => ({ ...structuredClone(key), id: newId('k'), slot });
const copyPage = (page) => ({ ...structuredClone(page), id: newId('pg'), keys: page.keys.map((key) => copyKey(key)) });

function copyProfile(profile) {
  const ids = new Map();
  const pages = profile.pages.map((page) => {
    const copy = copyPage(page);
    ids.set(page.id, copy.id);
    return copy;
  });
  // "Go to page" leads within one profile, so in the copy it leads to the copy.
  for (const { action } of pages.flatMap((page) => page.keys)) {
    if (action.type === 'page' && ids.has(action.page)) action.page = ids.get(action.page);
  }
  return { ...structuredClone(profile), id: newId('pf'), name: copyName(profile.name), pages };
}

// --- Moving ---

// A key to a slot of a page. A key that is there goes where the moved one was.
export function moveKey(from, key, to, slot) {
  const there = to.keys.find((k) => k.slot === slot && k !== key);
  if (from !== to) {
    from.keys = from.keys.filter((k) => k !== key);
    to.keys = [...to.keys.filter((k) => k !== there), key];
    if (there) from.keys.push(there);
  }
  if (there) there.slot = key.slot;
  key.slot = slot;
}

// --- Under the phone ---

// What letting go would do. It is written only when it changes, so that it does
// not flicker under a pointer that moves.
function createDragNote(ed) {
  const node = el('p', { class: 'l-note' });
  let shown = '';
  const name = (text) => el('span', { class: 'l-name', title: text }, text);

  function itemName(item) {
    if (item.kind === 'app') return ed.apps?.find((a) => a.id === item.id)?.name ?? item.id;
    if (item.kind === 'macro') return ed.config.macros.find((m) => m.id === item.id)?.name ?? '';
    if (item.kind === 'starter') return STARTERS.find((s) => s.id === item.id).name;
    return item.name;
  }

  function write(what) {
    const mark = JSON.stringify(what);
    if (mark === shown) return;
    shown = mark;
    if (!what) {
      node.replaceChildren();
      return;
    }
    const { no, put, swap, replaces } = what;
    let says = [];
    if (no) says = [el('b', {}, no)];
    else if (swap) says = [el('b', {}, 'Let go to swap ', name(swap[0]), ' and ', name(swap[1]), '.')];
    else if (put !== undefined) {
      says = [el('b', {}, 'Let go to put ', name(put), ' here.'),
        replaces !== undefined && el('span', {}, ' ', name(replaces), ' is replaced. Undo brings it back.')];
    }
    node.replaceChildren(el('span', {}, ...says), el('span', { class: 'l-esc' }, 'Esc puts it back'));
  }

  return {
    node,
    // Over the grid. item is the library's, key the dragged key; spot is where a
    // drop would put it, or null.
    over(item, key, spot) {
      if (!spot) write({ no: "It doesn't fit there." });
      else if (item?.type === 'widget.script' && ed.noScript(spot.there)) write({ no: TOO_MANY });
      else if (key && spot.there) write({ swap: [ed.keyName(key), ed.keyName(spot.there)] });
      else {
        write({ put: key ? ed.keyName(key) : itemName(item), ...(spot.there && { replaces: ed.keyName(spot.there) }) });
      }
    },
    away: () => write({}), // dragging, but not over the grid
    end: () => write(null),
  };
}

// --- Drag and drop ---

// A dragged thing of the library or key: where it may go and what a drop does.
// A dragged key moves to a tab's page, or is removed on the panel and in the free
// space around the grid. pages is what createPages gives.
export function createDrag(ed, pages) {
  const note = createDragNote(ed);
  let drag = null; // {type: 'item', item} or {type: 'key', id, from: page ID, grab}
  let removing = false; // a dragged key is where a drop removes it
  let hover = null; // {id, timer} of the tab under a dragged key

  // True if a drag has begun.
  function start(e, payload) {
    // Nothing is dragged out of the drawer: the deck behind it takes no drop.
    if (ed.drawerOpen) {
      e.preventDefault();
      return false;
    }
    drag = payload;
    // Some browsers start no drag without data. The payload stays in `drag`.
    e.dataTransfer.setData('text/plain', '');
    e.dataTransfer.effectAllowed = payload.type === 'key' ? 'move' : 'copy';
    ed.mark(true);
    return true;
  }

  function enterTab(id) {
    if (drag?.type !== 'key' || hover?.id === id) return;
    leaveTab();
    hover = {
      id,
      timer: setTimeout(() => {
        ed.turnTo(ed.profile.id, id);
        ed.renderBar();
        ed.renderGrid();
      }, HOVER),
    };
  }

  function leaveTab() {
    clearTimeout(hover?.timer);
    hover = null;
  }

  function end() {
    drag = null;
    note.end();
    removing = false;
    ed.showTab(); // the next render brings the current tab into view
    ed.say('');
    leaveTab();
    ed.showFrame(null);
    ed.mark(false);
  }

  // Where a drag points now: the area on the page, what a drop there would do,
  // and the dragged key, if it is one.
  function aim(e) {
    const key = drag.type === 'key'
      ? ed.profile.pages.find((p) => p.id === drag.from)?.keys.find((k) => k.id === drag.id) : undefined;
    const cell = ed.under(e);
    const grab = drag.grab ?? { x: 0, y: 0 };
    const { w, h } = key ?? (drag.type === 'item' ? sizeOf(drag.item) : { w: 1, h: 1 });
    const area = { x: cell.x - grab.x, y: cell.y - grab.y, w, h };
    return { area, key, spot: ed.landing(ed.page, area, key) };
  }

  function overGrid(e) {
    if (!drag) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = drag.type === 'key' ? 'move' : 'copy';
    const { area, key, spot } = aim(e);
    ed.showFrame(area, !!spot);
    note.over(drag.item, key, spot);
  }

  function leftGrid(e) {
    if (ed.grid.contains(e.relatedTarget)) return;
    ed.showFrame(null);
    if (drag) note.away();
  }

  function dropOnGrid(e) {
    if (!drag) return;
    e.preventDefault();
    const dropped = drag;
    const { area, key, spot } = aim(e);
    end();
    const kept = ed.keptSays(area); // why nothing comes to the place of the request
    if (dropped.type === 'item') {
      if (kept) {
        ed.say(kept);
        ed.render();
      } else {
        // An item is grabbed at its first cell, so the area starts in the grid.
        ed.place(dropped.item, area.y * ed.limits.columns + area.x);
      }
      return;
    }
    const from = ed.profile.pages.find((p) => p.id === dropped.from);
    const to = ed.page;
    const moves = key && spot && (from !== to || key.slot !== spot.slot);
    if (moves) ed.change(() => moveKey(from, key, to, spot.slot));
    else if (key && !spot) ed.say(kept || "It doesn't fit there");
    ed.render();
    // A move within the page says nothing.
    if (moves && from !== to) ed.done(`Moved ${ed.keyName(key)} to the page ${to.name}.`, ed.undoLast);
  }

  // Outside the grid, which handles its own drops.
  const elementOf = (node) => (node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement);
  const tabAt = (node) => elementOf(node)?.closest('.l-tab');
  const removes = (node) => ed.box.contains(node) && !ed.board.contains(node)
    && !elementOf(node).closest('.l-bar');

  const onDocument = {
    dragover(e) {
      if (!drag) return;
      if (!ed.grid.contains(e.target)) note.away();
      if (drag.type !== 'key') {
        ed.say('');
        return;
      }
      const tab = tabAt(e.target);
      if (!tab) leaveTab();
      removing = removes(e.target);
      ed.say('');
      if (!tab && !removing) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
    },
    // The drag has left the window.
    dragleave(e) {
      if (e.relatedTarget) return;
      removing = false;
      ed.say('');
    },
    drop(e) {
      if (drag?.type !== 'key') return;
      e.preventDefault();
      const tab = tabAt(e.target);
      if (!tab && !removes(e.target)) return;
      const { id, from } = drag;
      end();
      const source = ed.profile.pages.find((p) => p.id === from);
      if (!source?.keys.some((k) => k.id === id)) ed.render();
      else if (!tab) pages.removeKeys(source, [id]);
      else pages.moveKeys([id], tab.dataset.id, source);
    },
    // A drag that was given up.
    dragend() {
      if (!drag) return;
      end();
      ed.render();
    },
  };

  ed.grid.addEventListener('dragover', overGrid);
  ed.grid.addEventListener('dragleave', leftGrid);
  ed.grid.addEventListener('drop', dropOnGrid);

  return {
    note: note.node,
    start,
    enterTab,
    leaveTab,
    onDocument,
    get going() { return !!drag; },
    get removing() { return removing; },
  };
}

// --- A limit ---

// "New page" is off at the most. Why stands under the phone while the pointer or
// the keyboard is on the button.
export function pageLimit(button, max) {
  const node = limit(`${max} pages is the most. Delete one to add another.`);
  node.hidden = true;
  const look = () => {
    node.hidden = !(button.getAttribute('aria-disabled') === 'true'
      && (button.matches(':hover') || document.activeElement === button));
  };
  for (const type of ['pointerenter', 'pointerleave', 'focus', 'blur']) button.addEventListener(type, look);
  return {
    node,
    paint(pages) {
      const most = pages >= max;
      const label = most ? `New page. ${pages} of ${max} pages.` : 'New page';
      button.setAttribute('aria-label', label);
      button.title = label;
      if (most) {
        button.setAttribute('aria-disabled', 'true');
        button.setAttribute('aria-describedby', node.id);
      } else {
        button.removeAttribute('aria-disabled');
        button.removeAttribute('aria-describedby');
      }
      look();
    },
  };
}

export function createPages(ed) {
  const { api, field, errorLine, textField, button, clearInvalid, change, select } = ed;
  // The list of apps in the profile's panel: kept are the rows that stand there
  // without the whole list, so that a row does not jump when its switch is used.
  let picking = { id: null, kept: [], all: false };
  let pageDrag = null; // the page dragged in the list of the profile's panel
  const chooser = folderChooser(api, () => ed.render()); // of the starter's form

  const appName = (id) => ed.apps?.find((a) => a.id === id)?.name ?? id;
  const appNames = (profile) => profile.apps.map(appName);

  // --- The profile menu and what stands beside it ---

  const about = (profile) => {
    const pages = plural(profile.pages.length, 'page');
    return profile.apps.length ? `${pages} · comes forward with ${joinNames(appNames(profile))}` : pages;
  };

  function profileItems() {
    const { profiles } = ed.config;
    const max = ed.limits.profiles;
    return [
      ...profiles.map((p) => ({
        text: p.name, small: about(p), checked: p.id === ed.profile.id, run: () => ed.chooseProfile(p.id),
      })),
      '-',
      { text: 'New profile', disabled: profiles.length >= max, why: `${max} is the most`, run: addProfile },
      { text: 'New from a template…', run: () => ed.openTemplates('use') },
      { text: 'Make a template…', run: () => ed.openTemplates('make') },
      '-',
      `${profiles.length} of ${max} profiles`,
    ];
  }

  // "follows iTerm", once the names of the apps are known.
  function paintFollows(node) {
    const apps = ed.apps && !ed.appsError ? joinNames(appNames(ed.profile)) : '';
    if (node.dataset.apps === apps) return;
    node.dataset.apps = apps;
    node.replaceChildren(...(apps ? ['follows ', el('span', { title: apps }, apps)] : []));
    node.hidden = !apps;
  }

  // --- The choice of keys ---

  // One key is chosen as such, several as a choice of several.
  function choose(ids) {
    if (ids.length > 1) select({ type: 'keys', ids });
    else select(ids.length ? { type: 'key', id: ids[0] } : null);
  }

  // Takes keys that are gone out of the choice.
  function unchoose(ids) {
    const left = ed.chosenIds.filter((id) => !ids.includes(id));
    if (left.length === ed.chosenIds.length) ed.render();
    else choose(left);
  }

  const onPage = (id) => ed.page.keys.some((k) => k.id === id);

  // ⌘ or ⇧ with a click.
  function toggleChosen(id) {
    const now = ed.chosenIds.filter(onPage);
    choose(now.includes(id) ? now.filter((other) => other !== id) : [...now, id]);
  }

  // ⇧ with an arrow adds the next key in that direction to the choice.
  function extend(at, by) {
    const start = ed.keyAt(at) ?? ed.keyOver(at);
    let from = at;
    let next = ed.beyond(at, start ?? { w: 1, h: 1 }, by);
    while (next !== from && !ed.keyOver(next)) [from, next] = [next, ed.beyond(next, { w: 1, h: 1 }, by)];
    const there = ed.keyOver(next);
    if (!there || there === start) return;
    const ids = new Set(ed.chosenIds);
    if (start) ids.add(start.id);
    ids.add(there.id);
    choose([...ids].filter(onPage));
    ed.focusCell(there.slot);
  }

  // --- What is done to keys ---

  // The first free places of a page for the keys, one after the other, or null.
  function places(on, keys) {
    const taken = [...on.keys];
    const slots = [];
    for (const key of keys) {
      const slot = ed.freeSlot({ kind: on.kind, keys: taken }, key);
      if (slot === null) return null;
      taken.push({ ...key, slot });
      slots.push(slot);
    }
    return slots;
  }

  const large = (keys) => keys.some((k) => k.w * k.h > 1);

  function removeKeys(on, ids) {
    const gone = on.keys.filter((k) => ids.includes(k.id));
    const held = ed.holdsFocus();
    if (gone.length) change(() => { on.keys = on.keys.filter((k) => !ids.includes(k.id)); });
    unchoose(ids);
    if (!gone.length) return;
    ed.done(gone.length === 1 ? `Removed the key ${ed.keyName(gone[0])}.` : `Removed ${gone.length} keys.`,
      ed.undoLast);
    if (held && on === ed.page) ed.focusCell(gone[0].slot);
  }

  // A copy of each, in the first free place. A macro is shared, not copied.
  function duplicateKeys(keys) {
    const on = ed.page;
    const originals = keys.map((k) => on.keys.find((x) => x.id === k.id)).filter(Boolean);
    const slots = places(on, originals);
    let why = '';
    if (!ed.scriptRoom(originals)) why = TOO_MANY;
    else if (!slots) why = large(originals) ? 'No room for this size' : 'This page is full';
    if (why || !originals.length) {
      ed.render();
      ed.say(why);
      return;
    }
    const copies = originals.map((k, i) => copyKey(k, slots[i]));
    change(() => { on.keys = [...on.keys, ...copies]; });
    choose(copies.map((k) => k.id));
    ed.focusCell(slots[0]);
  }

  // To the first free places of another page.
  function moveKeys(ids, toId, from = ed.page) {
    const to = ed.profile.pages.find((p) => p.id === toId);
    const keys = from.keys.filter((k) => ids.includes(k.id));
    if (!to || to === from || !keys.length) {
      ed.render();
      return;
    }
    const slots = to.kind === 'keys' ? places(to, keys) : null;
    if (!slots) {
      ed.render();
      if (to.kind !== 'keys') ed.say('That page fills itself');
      else ed.say(large(keys) ? 'No room for this size on that page' : 'That page is full');
      return;
    }
    const held = ed.holdsFocus();
    const [first] = keys.map((k) => k.slot);
    change(() => {
      from.keys = from.keys.filter((k) => !ids.includes(k.id));
      keys.forEach((k, i) => { k.slot = slots[i]; });
      to.keys = [...to.keys, ...keys];
    });
    unchoose(ids);
    const what = keys.length === 1 ? ed.keyName(keys[0]) : `${keys.length} keys`;
    ed.done(`Moved ${what} to the page ${to.name}.`, ed.undoLast);
    if (held && from === ed.page) ed.focusCell(first);
  }

  // --- What is done to pages and profiles ---

  const emptyPage = () => ({ id: newId('pg'), name: 'New page', kind: 'keys', keys: [] });

  function addPage() {
    const owner = ed.profile;
    if (owner.pages.length >= ed.limits.pages) return;
    const added = emptyPage();
    change(() => owner.pages.push(added));
    ed.showPage(added.id);
  }

  function addProfile() {
    if (ed.config.profiles.length >= ed.limits.profiles) return;
    const added = { id: newId('pf'), name: 'New profile', apps: [], pages: [emptyPage()] };
    change(() => ed.config.profiles.push(added));
    ed.turnTo(added.id);
    select({ type: 'profile', id: added.id });
  }

  function movePageTo(id, to) {
    const { pages } = ed.profile;
    const at = pages.findIndex((p) => p.id === id);
    if (at < 0 || to < 0 || to >= pages.length || to === at) return;
    change(() => pages.splice(to, 0, ...pages.splice(at, 1)));
    ed.showTab();
    ed.render();
  }

  const movePage = (by) => movePageTo(ed.page.id, ed.profile.pages.indexOf(ed.page) + by);

  function duplicatePage() {
    const { pages } = ed.profile;
    const current = ed.page;
    if (pages.length >= ed.limits.pages) return;
    if (!ed.scriptRoom(current.keys)) {
      ed.say(TOO_MANY);
      return;
    }
    const copy = { ...copyPage(current), name: copyName(current.name) };
    change(() => pages.splice(pages.indexOf(current) + 1, 0, copy));
    ed.showPage(copy.id);
    ed.focusTab();
  }

  function duplicateProfile() {
    const current = ed.profile;
    if (ed.config.profiles.length >= ed.limits.profiles) return;
    if (!ed.scriptRoom(current.pages.flatMap((p) => p.keys))) {
      ed.say(TOO_MANY);
      return;
    }
    const copy = copyProfile(current);
    change(() => ed.config.profiles.push(copy));
    ed.turnTo(copy.id);
    select({ type: 'profile', id: copy.id });
    ed.focusMenu();
  }

  function deletePage() {
    const { pages } = ed.profile;
    const doomed = ed.page;
    const user = pages.filter((p) => p !== doomed).flatMap((p) => p.keys)
      .find((k) => k.action.type === 'page' && k.action.page === doomed.id);
    if (pages.length === 1 || ed.refuse(user)) return;
    const at = pages.indexOf(doomed);
    const owner = ed.profile.id;
    const held = ed.holdsFocus();
    change(() => pages.splice(at, 1));
    ed.turnTo(owner, pages[Math.min(at, pages.length - 1)].id);
    select(null);
    const n = doomed.keys.length;
    const keys = n ? ` with its ${n === 1 ? 'key' : `${n} keys`}` : '';
    ed.done(`Deleted the page ${doomed.name}${keys}.`, () => ed.undoTo(owner, doomed.id));
    if (held) ed.focusTab();
  }

  function deleteProfile() {
    const doomed = ed.profile;
    const { profiles } = ed.config;
    const user = profiles.filter((p) => p !== doomed).flatMap((p) => p.pages).flatMap((p) => p.keys)
      .find((k) => k.action.type === 'profile' && k.action.profile === doomed.id);
    if (profiles.length === 1 || ed.refuse(user)) return;
    const held = ed.holdsFocus();
    change(() => profiles.splice(profiles.indexOf(doomed), 1));
    ed.turnTo();
    select(null);
    const n = doomed.pages.length;
    ed.done(`Deleted the profile ${doomed.name} with its ${n === 1 ? 'page' : `${n} pages`}.`,
      () => ed.undoTo(doomed.id));
    if (held) ed.focusMenu();
  }

  // --- The panel of a page ---

  // A button that is off at a limit keeps the focus, and says why in its name.
  const atMost = (is, label, n, max, what) => (is
    ? { 'aria-disabled': 'true', 'aria-label': `${label}. ${n} of ${max} ${what}.` } : {});

  // A page that took the keys for which another had no place, until it is seen.
  function movedNote(current) {
    const n = current.keys.length;
    if (!current.moved || !n) return null;
    const from = ed.profile.pages.find((p) => p.id === current.moved);
    return part(null, note('info', el('p', {},
      `A page now has 18 places. ${n === 1 ? 'This key' : `These ${n} keys`} `,
      from && ['stood on “', el('span', { class: 'l-name', title: from.name }, from.name), '” and '],
      'moved here. Nothing was removed.')),
    button('got-it', 'Got it', () => {
      const held = ed.holdsFocus();
      ed.seen(current);
      if (held) ed.focusTab();
    }));
  }

  function pagePanel() {
    const { pages, name } = ed.profile;
    const current = ed.page;
    const at = pages.indexOf(current);
    const max = ed.limits.pages;
    const full = pages.length >= max;
    const used = current.keys.reduce((sum, k) => sum + k.w * k.h, 0);
    const fact = (label, value) => el('div', { class: 'line l-fact' }, el('span', {}, label), el('span', {}, value));
    const arrow = (side, label, to) => iconButton('chev', label, () => movePage(to - at), {
      'data-focus': side, // layout.css turns the arrow by it
      ...((to < 0 || to >= pages.length) && { 'aria-disabled': 'true' }),
    });
    return {
      title: current.name,
      kind: 'page',
      body: [
        movedNote(current),
        part(null, textField('name', 'Name', current.name, (value) => { current.name = value; }, { max: 40 })),
        current.kind === 'keys'
          ? part('Keys', fact('On this page', plural(current.keys.length, 'key')),
            fact('Places', `${used} of ${ed.limits.slots} used`),
            el('p', {}, 'A key can take one, two or four places.'))
          : part(null, el('p', {}, 'This page fills itself with your sessions.')),
        part('Where it sits', el('div', { class: 'line' },
          el('div', { class: 'grow' },
            pages.length === 1 ? 'The only page in ' : `${ORDINALS[at]} of ${pages.length} pages in `,
            el('span', { class: 'l-name', title: name }, name)),
          arrow('left', 'Move left', at - 1),
          arrow('right', 'Move right', at + 1))),
        sect(['Pages', count(pages.length, max)],
          full && limit(`${max} pages is the most. Delete one to add another.`)),
      ],
      foot: [
        button('duplicate', 'Duplicate page', duplicatePage,
          atMost(full, 'Duplicate page', pages.length, max, 'pages')),
        button('delete', 'Delete page', deletePage,
          { class: 'btn end', 'data-danger': true, disabled: pages.length === 1 }),
      ],
    };
  }

  // --- The panel of a profile ---

  // The apps that bring the profile forward: the chosen ones, and on request all.
  function appRows(current) {
    const known = (ed.apps ?? []).map((a) => a.id);
    const first = picking.all ? picking.kept : [...new Set([...picking.kept, ...current.apps])];
    const rest = picking.all
      ? [...new Set([...known, ...current.apps])].filter((id) => !first.includes(id)) : [];
    return [...first, ...rest].map((id) => {
      const app = ed.apps?.find((a) => a.id === id);
      const input = toggle({ checked: current.apps.includes(id), 'data-focus': `app:${id}` });
      input.addEventListener('change', () => {
        change(() => {
          current.apps = input.checked ? [...current.apps, id] : current.apps.filter((a) => a !== id);
        });
        clearInvalid('apps');
        ed.render();
      });
      return el('li', {}, el('label', { class: 'row' },
        el('span', { class: 'glyph' }, app?.icon && el('img', { src: app.icon, alt: '', draggable: 'false' })),
        el('span', { class: 'l-name', title: appName(id) }, appName(id)), input));
    });
  }

  function needs() {
    const link = el('a', { class: 'link act', href: '#settings' }, 'Settings');
    return part('What it also needs', ed.config.settings.followApp
      ? el('div', { class: 'line' }, icon('check'),
        el('div', { class: 'grow' }, '“Follow the front app” is on', el('small', {}, 'In Settings.')), link)
      : note('warn', el('b', {}, '“Follow the front app”'),
        el('p', {}, 'It is off, so no profile comes forward by itself. ', link)));
  }

  function pageRow(page, at, total) {
    return el('li', {}, el('button', {
      type: 'button',
      class: 'item',
      draggable: 'true',
      'data-focus': `page:${page.id}`,
      'aria-label': `${page.name}, page ${at + 1} of ${total}`,
      onClick: () => ed.showPage(page.id),
      onKeydown: (e) => {
        const by = { ArrowUp: -1, ArrowDown: 1 }[e.key];
        if (!by || !e.altKey || e.shiftKey || e.metaKey || e.ctrlKey) return;
        e.preventDefault();
        e.stopPropagation();
        movePageTo(page.id, at + by);
      },
      onDragstart: (e) => {
        pageDrag = page.id;
        e.dataTransfer.setData('text/plain', ''); // some browsers start no drag without data
        e.dataTransfer.effectAllowed = 'move';
      },
      onDragover: (e) => {
        if (!pageDrag) return;
        e.preventDefault();
        e.stopPropagation();
        e.dataTransfer.dropEffect = 'move';
      },
      onDrop: (e) => {
        if (!pageDrag) return;
        e.preventDefault();
        e.stopPropagation();
        const id = pageDrag;
        pageDrag = null;
        movePageTo(id, at);
      },
      onDragend: () => { pageDrag = null; },
    }, icon('grip'), el('span', { title: page.name }, page.name)));
  }

  // fresh: the panel was not on screen before.
  function profilePanel(fresh) {
    const current = ed.profile;
    if (fresh || picking.id !== current.id) picking = { id: current.id, kept: [...current.apps], all: false };
    const { pages } = current;
    const profiles = ed.config.profiles.length;
    const max = ed.limits.profiles;
    const error = errorLine('apps');
    const all = button('all-apps', picking.all ? 'Show only the chosen apps' : 'Choose from all apps', () => {
      picking.all = !picking.all;
      if (!picking.all) picking.kept = [...ed.profile.apps];
      ed.render();
    }, { class: 'btn quiet', 'aria-expanded': String(picking.all) });
    return {
      title: current.name,
      kind: 'profile',
      body: [
        part(null, textField('name', 'Name', current.name, (value) => { current.name = value; }, { max: 40 })),
        sect(['Comes forward with', el('span', {}, plural(current.apps.length, 'app'))],
          el('ul', { class: 'list l-apps' }, appRows(current)),
          all,
          el('p', { class: 'error', role: 'alert' }, ed.appsError),
          error,
          el('p', {}, 'When one of these is in front on this computer, the phone shows this profile.')),
        needs(),
        sect(['Pages', count(pages.length, ed.limits.pages)],
          el('ul', { class: 'l-pages' }, pages.map((page, at) => pageRow(page, at, pages.length))),
          pages.length > 1 && el('p', { class: 'hint' }, 'Drag, or press ⌥ with an arrow, to change the order.')),
        ed.deletedPages(fresh),
      ],
      foot: [
        button('duplicate', 'Duplicate profile', duplicateProfile,
          atMost(profiles >= max, 'Duplicate profile', profiles, max, 'profiles')),
        button('delete', 'Delete profile', deleteProfile,
          { class: 'btn end', 'data-danger': true, disabled: profiles === 1 }),
      ],
    };
  }

  // --- The panel of several keys ---

  function pressing(keys) {
    const held = keys.filter((k) => k.hold).length;
    const taps = keys.length - held;
    const choice = (text, hold) => el('button', {
      type: 'button',
      'aria-pressed': String(keys.every((k) => k.hold === hold)),
      'data-focus': `press:${text}`,
      onClick: () => {
        if (keys.every((k) => k.hold === hold)) return;
        change(() => { for (const key of keys) key.hold = hold; });
        ed.render();
      },
    }, text);
    const made = part('How they are pressed',
      el('div', { class: 'seg wide', role: 'group', 'aria-labelledby': 'l-press-title' },
        choice('Tap', false), choice('Hold', true)),
      held > 0 && taps > 0 && el('p', {}, `${inWords(held)} need${held === 1 ? 's' : ''} a hold, `
        + `${inWords(taps).toLowerCase()} a tap. Choose one to set ${keys.length === 2
          ? 'both' : `all ${inWords(keys.length).toLowerCase()}`}.`));
    made.firstChild.id = 'l-press-title';
    return made;
  }

  function moveMenu(keys) {
    const others = ed.profile.pages.filter((p) => p !== ed.page);
    const ids = keys.map((k) => k.id);
    const items = () => (others.length ? others.map((p) => ({
      text: p.name,
      disabled: p.kind !== 'keys' || !places(p, keys),
      why: p.kind !== 'keys' ? 'That page fills itself' : 'That page is full',
      run: () => moveKeys(ids, p.id),
    })) : ['No other page in this profile']);
    return menu(button('move', 'Move to…'), items, 'Move to a page').node;
  }

  function keysPanel() {
    const keys = ed.chosenKeys;
    const ids = keys.map((k) => k.id);
    return {
      title: `${keys.length} keys`,
      body: [
        part(null, el('ul', { class: 'l-chosen' }, keys.map((key) => {
          const name = ed.keyName(key);
          return el('li', { class: 'item' },
            el('span', { class: 'glyph', 'aria-hidden': 'true' }, drawArt(artOf(ed, key))),
            el('span', { title: name }, name));
        }))),
        keys.every(canHold) && pressing(keys),
        part('Size', el('p', {}, 'Size is set for one key at a time.')),
      ],
      foot: [
        moveMenu(keys),
        button('duplicate', 'Duplicate', () => duplicateKeys(keys)),
        button('remove', `Remove ${keys.length} keys`, () => removeKeys(ed.page, ids),
          { class: 'btn end', 'data-danger': true }),
      ],
    };
  }

  // Asks which project a starter works in, or for the folder of the first one.
  function projectForm() {
    const asked = ed.selection;
    const starter = STARTERS.find((s) => s.id === asked.starter);
    const panelOf = (form) => ({ title: starter.name, kind: 'starter', body: [part(null, form)] });
    const add = el('button', { type: 'submit', class: 'btn', 'data-main': true, 'data-focus': 'add' }, 'Add');
    const buttons = el('div', { class: 'row' }, add, button('cancel', 'Cancel', () => {
      chooser.end();
      select(null);
    }));
    const formOf = (...kids) => el('form', { class: 'l-form', novalidate: true }, ...kids, buttons);
    if (ed.config.projects.length) {
      const list = el('select', { 'data-local': true },
        ed.config.projects.map((p) => el('option', { value: p.id }, p.name)));
      list.value = asked.project;
      list.addEventListener('change', () => { asked.project = list.value; });
      const form = formOf(field('project', 'Project', list));
      form.addEventListener('submit', (e) => {
        e.preventDefault();
        ed.addStarter(starter, asked.slot, asked.project);
      });
      return panelOf(form);
    }
    const input = (name) => {
      const node = el('input', { type: 'text', autocomplete: 'off', 'data-local': true });
      node.value = asked[name];
      node.addEventListener('input', () => { asked[name] = node.value; });
      return node;
    };
    const name = input('name');
    name.setAttribute('maxlength', 40);
    const folder = input('path');
    const nameField = field('project.name', 'Name', name);
    const folderField = field('project.path', 'Folder', folder);
    const [nameError, folderError] = [nameField, folderField].map((f) => f.querySelector('.error'));
    folderField.querySelector('label').id = `${folder.id}-label`;
    // Its own line: the panel clears the field's after each drawing.
    folderError.before(chooser.beside(folder, {
      of: asked,
      label: `${folder.id}-label`,
      focus: 'project.path.choose',
      done: (path) => {
        if (path) asked.path = path;
        ed.render();
        return ed.box.querySelector('[data-focus="project.path"]');
      },
    }), el('p', { class: 'error', role: 'alert' }, chooser.why(asked)));
    const form = formOf(nameField, folderField);
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const project = { id: newId('pj'), name: asked.name.trim(), path: asked.path.trim() };
      nameError.textContent = project.name ? '' : 'Enter a name';
      folderError.textContent = '';
      if (!project.name) return;
      if (!/^~?\//.test(project.path)) {
        folderError.textContent = 'Enter a full path';
        return;
      }
      add.disabled = true;
      let info;
      try {
        info = await api.get(`/admin/path?p=${encodeURIComponent(project.path)}`);
      } catch (err) {
        folderError.textContent = err.message;
        add.disabled = false;
        return;
      }
      if (!ed.alive || ed.selection !== asked) return;
      add.disabled = false;
      if (!info.exists || !info.dir) {
        folderError.textContent = 'Folder not found';
        return;
      }
      chooser.end();
      ed.addStarter(starter, asked.slot, project.id, project);
    });
    return panelOf(form);
  }

  return {
    destroy: () => chooser.end(),
    pagePanel, profilePanel, keysPanel, projectForm,
    profileItems, paintFollows,
    choose, toggleChosen, extend,
    removeKeys, duplicateKeys, moveKeys,
    addPage, movePage, deletePage, deleteProfile,
  };
}
