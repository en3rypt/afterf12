// The Deck view (address deck): profiles, pages, the grid of keys and the panel
// beside it. The two views of templates (templates.js) stand in its place while
// they are open. library.js holds what can be added, keypanel.js the panel of a key,
// pages.js the rest of the panels and what is done to pages, profiles and
// several keys, and kinds.js the kinds of keys.

import { el, clear, clamp, newId } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { iconButton, drawer, menu, said } from './parts.js';
import { takeAsked } from './open.js';
import { STARTERS } from './starters.js';
import { isOff, offCount, offText, offList, templatesView } from './templates.js';
import { STEP_TYPES, CONTROLS } from './macros.js';
import { parseKeys } from './typing.js';
import { TYPES, WIDGETS, NEEDS, RUNS, TOO_MANY, isWidget, short, autoHold, newAction } from './kinds.js';
import { createLibrary } from './library.js';
import { createKeyPanel, artOf, drawArt } from './keypanel.js';
import { createPages, createDragNote, pageLimit } from './pages.js';

const COLUMNS = 4;
const ROWS = 6;
const SLOTS = COLUMNS * ROWS;
const GAP = 6; // px between cells, as in layout.css
const MAX_PROFILES = 8;
const MAX_PAGES = 10;
const MAX_MACROS = 64;
const MAX_SCRIPTS = 16; // script keys, across the configuration
const MAX_UNDO = 50;
const HOVER = 600; // ms a dragged key stays over a tab before its page shows
const SAVED_AFTER = 600; // ms after a change before asking whether it was saved


const ARROWS = {
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
};

// True when a validation path is the field or lies inside it.
const covers = (name, path) => path === name
  || path.startsWith(`${name}.`) || path.startsWith(`${name}[`);

// An area is {x, y, w, h} in cells of the grid.
const ONE = { w: 1, h: 1 };
const column = (slot) => slot % COLUMNS;
const row = (slot) => Math.floor(slot / COLUMNS);
const areaOf = (slot, { w, h }) => ({ x: column(slot), y: row(slot), w, h });
const gridArea = ({ x, y, w, h }) => `${y + 1} / ${x + 1} / span ${h} / span ${w}`;
const inside = ({ x, y, w, h }) => x >= 0 && y >= 0 && x + w <= COLUMNS && y + h <= ROWS;
const meets = (a, b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
const touched = (keys, area) => keys.filter((k) => meets(area, areaOf(k.slot, k)));

// What a new key of a library item is large.
const sizeOf = (item) => ({ w: 1, h: item.type === 'slider.volume' ? 2 : 1 });

// What a drop on the area would do on the page: null where it is not allowed,
// else the slot and the key that is there. moved is the dragged key, if any.
function landing(on, area, moved) {
  if (!inside(area)) return null;
  const slot = area.y * COLUMNS + area.x;
  const met = touched(on.keys.filter((k) => k !== moved), area);
  const [there] = met;
  if (!there) return { slot };
  if (met.length > 1 || there.slot !== slot) return null;
  // A moved key swaps with one of its own size. A library item replaces the key.
  if (moved && (there.w !== moved.w || there.h !== moved.h)) return null;
  return { slot, there };
}

// The cell beyond a key in the direction, or the key's own at the grid's edge.
function beyond(slot, { w, h }, [dx, dy]) {
  const x = column(slot) + (dx > 0 ? w : dx);
  const y = row(slot) + (dy > 0 ? h : dy);
  return x >= 0 && x < COLUMNS && y >= 0 && y < ROWS ? y * COLUMNS + x : slot;
}

// The profile and page shown last, so that the next mount opens on them.
let last = {};

export function mount(root, { api, config: given, save, whenSaved, tools, facts }) {
  let config = given;
  let alive = true;
  let apps = null; // null until /admin/apps has answered
  let appsError = '';
  let profileId = last.profile;
  let pageId = last.page;
  // null shows the library. Else {type: 'key'|'page'|'profile', id}, or
  // {type: 'project', starter, slot, name, path} while a starter asks for one,
  // or {type: 'off'}: the list of what is off.
  let selection = null;
  let templates = null; // the view of templates that stands in place of the deck
  let past = [];
  let future = [];
  let typing = null; // the field whose typing is the newest undo step
  let lost = null; // the step that fell out when the present edit began
  let draft = null; // {key, page}: a key that lacks its value, kept out of config
  let invalid = null; // {type, id, field, message} of the last refused save
  let newest = 0; // counts the changes
  let waiting = 0; // the timer that asks whether the newest change was saved
  let removing = false; // a dragged key is where a drop removes it
  let notice = ''; // why nothing was placed
  let inUse = ''; // why nothing was deleted
  let drag = null; // {type: 'item', item} or {type: 'key', id, from: page ID, grab}
  let grabbed = { x: 0, y: 0 }; // the cell of a key where the pointer went down
  let sizing = null; // {pointer, key, w, h} while a key's corner is dragged
  let hover = null; // {id, timer} of the tab under a dragged key
  let fields = []; // {name, error} of the panel on screen
  let other = null; // where a message without a field goes
  let shown = ''; // which panel is on screen
  let inView = ''; // the page whose tab was last scrolled into view
  let saidOn = ''; // the page on which what was done was last said

  // The profile shown, and the button of the menu of profiles.
  const profileName = el('span');
  const profileButton = el('button', { type: 'button', class: 'btn l-profile' }, profileName, icon('chev'));
  const pick = el('span', { class: 'l-pick' }, profileButton); // carries the red lamp
  const follows = el('span', { class: 'about faint', hidden: true });
  const tabs = el('div', { class: 'tabs l-tabs' });
  const newPage = iconButton('plus', 'New page', () => pages.addPage());
  const limitPages = pageLimit(newPage, MAX_PAGES);
  const undo = iconButton('undo', 'Undo', () => travel(past, future), { 'data-after-undo': true });
  const redo = iconButton('redo', 'Redo', () => travel(future, past));
  const cells = Array.from({ length: SLOTS }, (_, slot) => makeCell(slot));
  const frame = el('div', { class: 'l-drop', hidden: true }); // where a key would be
  const corner = makeCorner(); // of the selected key
  const grid = el('div', { class: 'l-grid deck' }, cells, frame, corner);
  grid.addEventListener('dragover', onGridDragover);
  grid.addEventListener('dragleave', (e) => {
    if (grid.contains(e.relatedTarget)) return;
    showFrame(null);
    if (drag) dragNote.away();
  });
  grid.addEventListener('drop', dropOnGrid);
  const sessions = el('p', { class: 'empty', hidden: true }, 'This page fills itself with your sessions.');
  const board = el('div', { class: 'l-board' }, grid, sessions);
  const full = el('p', { class: 'error l-say', role: 'alert' });
  const message = said(); // what was done, with the way back
  const tally = el('span', { class: 'l-tally', role: 'status' }); // how many keys are chosen
  const offCounted = el('span', { role: 'status' });
  const offLine = el('div', { class: 'l-off', hidden: true }, offCounted,
    el('button', { type: 'button', class: 'btn', onClick: () => showOff() }, 'Look at them'));
  // The panel at the right: what is chosen, or else the page.
  const kind = el('span', { class: 'tag' });
  const heading = el('h2');
  // As Escape does: the focus goes to the key that was open, else to the page's tab.
  const close = iconButton('close', 'Close', () => {
    const key = selectedKey() ?? chosenKeys()[0];
    select(null);
    (cells[key?.slot] ?? tabs.querySelector('[aria-current]'))?.focus();
  });
  const inner = el('div', { class: 'scroll', 'data-scroll': true });
  const foot = el('div', { class: 'foot' });
  const panel = el('aside', { class: 'panel l-side p-side' },
    el('header', {}, kind, heading, el('div', { class: 'right' }, close)), inner, foot);
  let gates = []; // each looks whether what is above its "Turn on" has been in view
  const lookAtGates = () => gates.forEach((look) => look());
  inner.addEventListener('scroll', lookAtGates, { passive: true });
  const panelSize = new ResizeObserver(lookAtGates);
  panelSize.observe(inner);
  // The preview of a test follows what is typed or chosen.
  for (const type of ['input', 'change']) panel.addEventListener(type, () => keys.paintTest());
  // What the parts of the view share. No other file reads or writes its state.
  const ed = {
    api,
    facts,
    get alive() { return alive; },
    get config() { return config; },
    get apps() { return apps; },
    get appsError() { return appsError; },
    get profile() { return profile(); },
    get page() { return page(); },
    get selection() { return selection; },
    get chosen() { return chosen(); },
    get draft() { return draft; },
    selectedKey: () => selectedKey(),
    change,
    endTyping: () => { typing = null; },
    render,
    renderBar,
    renderGrid,
    select,
    place: add,
    startDrag,
    field,
    errorLine,
    textField,
    selectField,
    button,
    clearInvalid,
    say,
    unfit,
    keyName: (key) => keyName(key),
    noScript: (but) => noScript(but),
    showOff,
    openKey,
    removeKey: (id) => pages.removeKeys(page(), [id]),
    remove: (key) => pages.removeKeys(page(), [key.id]),
    duplicate: (key) => pages.duplicateKeys([key]),
    moveTo: (key, id) => pages.moveKeys([key.id], id),
    done,
    addStarter,
    closeLibrary: () => addDrawer.close(),
    // What pages.js reads and does.
    limits: { profiles: MAX_PROFILES, pages: MAX_PAGES, slots: SLOTS },
    get chosenKeys() { return chosenKeys(); },
    get chosenIds() { return chosenIds(); },
    keyAt: (slot) => keyAt(slot),
    keyOver: (slot) => keyOver(slot),
    beyond: (slot, size, by) => beyond(slot, size, by),
    dropDraft: () => dropDraft(),
    freeSlot,
    scriptRoom: (copied) => scriptRoom(copied),
    holdsFocus: () => grid.contains(document.activeElement) || panel.contains(document.activeElement),
    focusCell: (slot) => cells[slot].focus(),
    focusTab: () => tabs.querySelector('[aria-current]').focus(),
    focusMenu: () => profileButton.focus(),
    turnTo,
    showPage,
    showTab: () => { inView = null; },
    chooseProfile,
    openTemplates,
    refuse,
    undoLast: () => undoLast(),
    undoTo,
  };
  const library = createLibrary(ed);
  const keys = createKeyPanel(ed);
  const pages = createPages(ed);
  const profileMenu = menu(profileButton, () => pages.profileItems(), 'Profiles');
  const dragNote = createDragNote(ed);
  // Under the phone. Its room is always there, so that nothing jumps.
  const below = el('div', { class: 'l-under' }, dragNote.node, limitPages.node, full);

  // In a narrow window the library is a drawer, opened from the bar.
  const adder = el('button', { type: 'button', class: 'btn for-narrow', onClick: openLibrary }, icon('plus'), 'Add a key');
  const addDrawer = drawer(library.node, { name: 'Add a key', opener: adder, kind: 'list' });

  const box = el('div', { class: 'work layout' },
    library.node,
    el('section', { class: 'stage', 'aria-label': 'Page' },
      el('div', { class: 'bar l-bar' }, adder, el('span', { class: 'sep for-narrow' }), tabs, newPage, el('div', { class: 'end l-undo' }, undo, redo)),
      el('div', { class: 'canvas' },
        el('div', { class: 'device' }, el('div', { class: 'screen deck' }, board)),
        offLine,
        below),
      message.node,
      tally),
    panel);

  // --- The configuration ---

  const profile = () => config.profiles.find((p) => p.id === profileId) ?? config.profiles[0];
  const page = () => profile().pages.find((p) => p.id === pageId) ?? profile().pages[0];
  // The keys of the page on screen. A draft is drawn in its place, over what
  // the configuration has there.
  const shownKeys = () => {
    const on = page();
    const keys = on.kind === 'keys' ? on.keys : [];
    if (draft?.page !== on.id) return keys;
    return [...keys.filter((k) => k.slot !== draft.key.slot), draft.key];
  };
  // The key that starts at a slot, and the one that covers it.
  const keyAt = (slot) => shownKeys().find((k) => k.slot === slot);
  const keyOver = (slot) => touched(shownKeys(), areaOf(slot, ONE))[0];
  const selectedKey = () => {
    if (selection?.type !== 'key') return undefined;
    if (draft?.key.id === selection.id) return draft.key;
    return page().keys.find((k) => k.id === selection.id);
  };
  const appById = (id) => apps?.find((a) => a.id === id);
  const macroById = (id) => config.macros.find((m) => m.id === id);
  const keyName = (key) => key.label || TYPES[key.action.type]?.[0] || key.action.type;
  // What the right panel shows. With nothing chosen that is the page, and
  // selection stays null, so that Escape, Delete and the arrows do as before.
  const chosen = () => selection ?? { type: 'page', id: page().id };
  const chosenIds = () => {
    if (selection?.type === 'keys') return selection.ids;
    return selection?.type === 'key' ? [selection.id] : [];
  };
  // The chosen keys of the page, as they stand on it.
  const chosenKeys = () => shownKeys().filter((k) => chosenIds().includes(k.id)).sort((a, b) => a.slot - b.slot);

  // True where there is no room for one more script key. but is a key that
  // would go or change.
  const scripts = (list) => list.filter((k) => k.action.type === 'widget.script').length;
  const allKeys = () => config.profiles.flatMap((p) => p.pages).flatMap((p) => p.keys);
  const noScript = (but) => scripts(allKeys().filter((k) => k !== but)) >= MAX_SCRIPTS;
  // True where copies of the keys would not be too many script keys.
  const scriptRoom = (copied) => !scripts(copied) || scripts(allKeys()) + scripts(copied) <= MAX_SCRIPTS;

  function freeSlot(on, size) {
    if (on.kind !== 'keys') return null;
    const slot = cells.findIndex((_, i) => {
      const area = areaOf(i, size);
      return inside(area) && !touched(on.keys, area).length;
    });
    return slot < 0 ? null : slot;
  }

  // Why a key cannot have this size where it is, or ''.
  function unfit(key, w, h) {
    const area = areaOf(key.slot, { w, h });
    if (!inside(area)) return 'The key would leave the page';
    if (touched(shownKeys().filter((k) => k !== key), area).length) return 'Another key is in the way';
    if (key.action.type === 'slider.volume' && h < 2) return 'A slider is two keys high';
    return '';
  }

  // --- Undo ---

  // Only a step that may add projects puts them back too.
  const snapshot = (projects) => structuredClone({
    profiles: config.profiles, macros: config.macros, prompts: config.prompts,
    ...(projects && { projects: config.projects }),
  });

  const lacks = ({ action }) => (action.type === 'input.keys' ? !parseKeys(action.keys).key
    : [NEEDS[action.type]].flat().some((name) => name && !action[name]));

  function dropDraft(keepId) {
    if (!draft || draft.key.id === keepId) return;
    draft = null;
    typing = null;
  }

  // Returns the step that fell out of a full history.
  function remember(projects) {
    past.push(snapshot(projects));
    future = [];
    return past.length > MAX_UNDO ? past.shift() : null;
  }

  // Not disabled, so that the focus of the keyboard stays.
  function paintHistory() {
    for (const [node, none] of [[undo, !draft && !past.length], [redo, !future.length]]) {
      if (none) node.setAttribute('aria-disabled', 'true');
      else node.removeAttribute('aria-disabled');
    }
  }

  function commit() {
    paintHistory();
    notice = '';
    inUse = '';
    clearTimeout(waiting);
    const mine = ++newest;
    save(config);
    // A save that succeeds takes the red lamp away. whenSaved sends at once,
    // so the autosave goes first.
    waiting = setTimeout(() => whenSaved().then(() => {
      if (mine === newest) clearMark();
    }, () => {}), SAVED_AFTER);
  }

  // What was done stays said until the next change, or until another page shows.
  function done(text, undoIt) {
    saidOn = page().id;
    message.say(text, undoIt);
  }

  function hush() {
    saidOn = '';
    message.hush();
  }

  const undoLast = () => travel(past, future);

  // Takes a deletion back and shows what came back.
  function undoTo(profileShown, pageShown) {
    travel(past, future);
    turnTo(profileShown, pageShown);
    select(null);
  }

  function sayReplaced(old, key) {
    if (old) done(`${keyName(old)} was replaced by ${keyName(key)}.`, undoLast);
  }

  // Every change goes through here. Typing in one field is one step until blur.
  function change(apply, field = null) {
    hush();
    notice = '';
    inUse = '';
    if (draft) {
      apply(); // it edits the draft, which is not in config
      typing = field;
      if (lacks(draft.key)) return;
      const { key, page: id } = draft;
      draft = null;
      lost = remember();
      const on = profile().pages.find((p) => p.id === id);
      const there = on.keys.find((k) => k.slot === key.slot && k.id !== key.id);
      put(on, key);
      commit();
      sayReplaced(there, key);
      return;
    }
    const redo = future;
    const first = !field || field !== typing;
    if (first) lost = remember();
    typing = field;
    apply();
    const key = selectedKey();
    if (key && lacks(key)) {
      // Config goes back to before this edit; the key waits outside it.
      draft = { key, page: pageId };
      Object.assign(config, past.pop());
      if (lost) past.unshift(lost);
      lost = null;
      future = redo;
      if (!first) save(config); // earlier letters of this edit may have been saved
      paintHistory();
      return;
    }
    commit();
  }

  function travel(from, to) {
    hush();
    if (draft) {
      draft = null;
      typing = null;
      // The first undo closes the draft. A redo with nothing to redo shows that it is gone.
      if (from === past || !from.length) {
        render();
        return;
      }
    }
    if (!from.length) return;
    to.push(snapshot('projects' in from.at(-1)));
    Object.assign(config, from.pop());
    typing = null;
    invalid = null;
    notice = '';
    inUse = '';
    save(config);
    render();
  }

  // --- Templates and what is switched off ---

  // Turning on is the usual save without "off" on the thing itself, as one step.
  // apply takes it away: templates.js alone does that.
  function turnOn(apply) {
    change(apply);
    render();
  }

  // In the list. No button gets the focus, so that a key held down turns on
  // nothing more, and a row whose start was passed is shown from its start.
  function turnOnListed(apply, row) {
    const rows = () => [...inner.querySelectorAll('.off-item')];
    const at = rows().indexOf(row);
    const passed = row.getBoundingClientRect().top < inner.getBoundingClientRect().top;
    turnOn(apply);
    if (selection?.type !== 'off') {
      profileButton.focus();
      return;
    }
    const next = rows()[Math.min(at, rows().length - 1)];
    // The first row of its kind comes with the heading.
    if (passed) (next.previousElementSibling ? next : next.closest('section')).scrollIntoView({ block: 'start' });
    next.focus({ preventScroll: true });
  }

  // One step that may add projects, pages, macros and prompts. apply() does it
  // and returns the profile and page to show; text says what was done.
  function addTemplate(apply, text) {
    closeTemplates();
    lost = remember(true);
    typing = null;
    const shownNext = apply();
    commit();
    profileId = shownNext.profile;
    pageId = shownNext.page;
    inView = null;
    render();
    done(text, undoLast);
  }

  // what is 'make' or 'use'. The view stands in place of the deck until it is
  // left, and its way out is in the top line.
  function openTemplates(what) {
    addDrawer.close();
    select(null);
    hush();
    const view = templatesView({
      what, api, profile, keyName, whenSaved, stepTypes: STEP_TYPES, controls: CONTROLS,
      config: () => config,
      apps: () => (appsError ? null : apps),
      art: (key, macros) => drawArt(artOf({ apps, config: { macros } }, key)),
      limits: { profiles: MAX_PROFILES, pages: MAX_PAGES, macros: MAX_MACROS, scripts: MAX_SCRIPTS },
      current: () => alive && templates === view,
      add: addTemplate,
      close: closeTemplates,
    });
    templates = view;
    box.hidden = true;
    pick.remove();
    follows.remove();
    tools.append(...view.top);
    root.append(view.node);
    view.refresh();
    view.focus();
  }

  // Back to the deck, with the focus on the button that leads to the view.
  function closeTemplates() {
    if (!templates) return;
    const view = templates;
    templates = null;
    view.destroy();
    for (const node of [view.node, ...view.top]) node.remove();
    tools.append(pick, follows);
    box.hidden = false;
    inView = null;
    render();
    profileButton.focus();
  }

  function showOff(id) {
    select({ type: 'off' });
    inner.scrollTop = 0;
    const row = id && inner.querySelector(`[data-focus="${CSS.escape(`off:${id}`)}"]`);
    row?.scrollIntoView({ block: 'start' });
    (row || inner.querySelector('.off-item'))?.focus({ preventScroll: true });
  }

  const offPanel = () => offList({
    config,
    apps: appsError ? null : apps,
    keyName,
    stepTypes: STEP_TYPES,
    controls: CONTROLS,
    runs: RUNS,
    turnOn: turnOnListed,
    gates,
  });

  // --- Keys ---

  function newKey(item, slot) {
    let label = item.name;
    let action;
    if (item.kind === 'app') {
      label = appById(item.id)?.name ?? item.id;
      action = { type: 'app', app: item.id };
    } else if (item.kind === 'macro') {
      label = macroById(item.id).name;
      action = { type: 'macro', macro: item.id };
    } else {
      action = newAction(ed, item.type, item.op);
    }
    if (isWidget(item.type)) label = WIDGETS[item.type];
    const key = {
      id: newId('k'), slot, ...sizeOf(item), label: short(label, 40), icon: { type: 'auto' }, hold: false, action,
    };
    autoHold(key, config);
    return key;
  }

  function put(on, key) {
    on.keys = [...on.keys.filter((k) => k.slot !== key.slot), key];
  }

  // Puts a library item into a slot, or into the first free one.
  function place(item, slot) {
    dropDraft();
    const on = page();
    const size = sizeOf(item);
    const target = slot ?? freeSlot(on, size);
    if (target === null) {
      notice = size.w * size.h > 1 ? 'No room for this size' : 'This page is full';
      render();
      return;
    }
    const spot = slot !== null ? landing(on, areaOf(slot, size)) : undefined;
    if (spot === null) {
      notice = "It doesn't fit there";
      render();
      return;
    }
    if (item.type === 'widget.script' && noScript(spot?.there)) {
      notice = TOO_MANY;
      render();
      return;
    }
    if (item.kind === 'starter') {
      placeStarter(item.id, slot);
      return;
    }
    const key = newKey(item, target);
    // These two have nothing that could be typed into the panel.
    if (lacks(key) && (key.action.type === 'claude.new' || key.action.type === 'claude.prompt')) {
      notice = key.action.type === 'claude.new'
        ? 'Add a project under Shared first' : 'Add a prompt under Shared first';
      render();
      return;
    }
    // A key that cannot be saved yet opens, so that its field can be filled.
    if (lacks(key)) selection = { type: 'key', id: key.id };
    change(() => put(on, key));
    render();
    if (!draft) sayReplaced(spot?.there, key);
  }

  // A click on a library entry. Out of the drawer, the new key gets the focus.
  function add(item, slot) {
    if (!addDrawer.isOpen) {
      place(item, slot);
      return;
    }
    const before = new Set(shownKeys().map((k) => k.id));
    addDrawer.close();
    place(item, slot);
    const made = shownKeys().find((k) => !before.has(k.id));
    if (made) cells[made.slot].focus();
  }

  function openLibrary() {
    addDrawer.open(); // nothing where the library stands in the page
    library.focusSearch();
  }

  function placeStarter(id, slot) {
    dropDraft();
    const starter = STARTERS.find((s) => s.id === id);
    if (starter.needsProject && config.projects.length !== 1) {
      select({
        type: 'project', starter: id, slot, name: '', path: '', project: config.projects[0]?.id,
      });
      panel.querySelector('input, select')?.focus();
      return;
    }
    addStarter(starter, slot, starter.needsProject ? config.projects[0].id : undefined);
  }

  function addStarter(starter, slot, projectId, project) {
    const on = page();
    // The page may have changed while the starter asked for a project.
    const spot = slot !== null ? landing(on, areaOf(slot, ONE)) : undefined;
    if (spot === null) {
      notice = "It doesn't fit there";
      renderGrid();
      return;
    }
    const target = slot ?? freeSlot(on, ONE);
    const made = starter.build({ projectId, apps: apps ?? [], newId });
    let tooMany = made.macro && config.macros.length >= MAX_MACROS && 'Too many macros';
    if (made.action.type === 'widget.script' && noScript(spot?.there)) tooMany = TOO_MANY;
    if (target === null || tooMany) {
      notice = tooMany || 'This page is full';
      renderGrid();
      return;
    }
    const key = {
      id: newId('k'), slot: target, ...ONE, label: made.label, icon: { type: 'auto' }, hold: made.hold,
      action: made.action,
    };
    change(() => {
      if (project) config.projects.push(project);
      if (made.macro) config.macros.push(made.macro);
      if (made.prompt) config.prompts.push(made.prompt);
      autoHold(key, config); // it looks into the macro, so after that is in
      put(on, key);
    });
    selection = null;
    render();
    sayReplaced(spot?.there, key);
  }

  function moveKey(from, key, to, slot) {
    const there = to.keys.find((k) => k.slot === slot && k !== key);
    if (from !== to) {
      from.keys = from.keys.filter((k) => k !== key);
      to.keys = [...to.keys.filter((k) => k !== there), key];
      if (there) from.keys.push(there);
    }
    if (there) there.slot = key.slot;
    key.slot = slot;
  }

  // Gives the selected key another size, as one step.
  function resize(key, w, h) {
    if (w === key.w && h === key.h) return;
    const why = unfit(key, w, h);
    if (why) {
      notice = why;
      paintSay();
      return;
    }
    change(() => Object.assign(key, { w, h }));
    render();
  }

  // --- Pages and profiles ---

  // A page or profile that a key leads to stays until the key is gone.
  function refuse(user) {
    if (!user) return false;
    inUse = `Used by ${user.label || TYPES[user.action.type][0]}. Remove it there first.`;
    renderPanel();
    return true;
  }

  // --- Selection ---

  function select(next) {
    dropDraft(next?.id);
    selection = next;
    typing = null;
    notice = '';
    inUse = '';
    render();
  }

  // Chooses a key, on whichever page and profile it is.
  function openKey(id) {
    for (const owner of config.profiles) {
      const on = owner.pages.find((p) => p.keys.some((k) => k.id === id));
      if (!on) continue;
      dropDraft(id);
      profileId = owner.id;
      pageId = on.id;
      select({ type: 'key', id });
      cells[selectedKey().slot].focus();
      return;
    }
  }

  // Chooses what is on screen, without drawing it.
  function turnTo(profileShown, pageShown = null) {
    profileId = profileShown;
    pageId = pageShown;
  }

  // The panel of a profile. The one that is shown keeps its page.
  function chooseProfile(id) {
    if (id !== profile().id) turnTo(id);
    select({ type: 'profile', id });
  }

  function openProfile(id) {
    if (!config.profiles.some((p) => p.id === id)) return;
    chooseProfile(id);
    profileButton.focus();
  }

  function showPage(id) {
    hush();
    pageId = id;
    select({ type: 'page', id });
  }

  // Drops a selection that is no longer on screen.
  function normalize() {
    profileId = profile().id;
    pageId = page().id;
    last = { profile: profileId, page: pageId };
    if (!selection) return;
    const { type, id, ids } = selection;
    if (type === 'keys') {
      const left = ids.filter((other) => page().keys.some((k) => k.id === other));
      if (left.length === ids.length) return;
      if (left.length > 1) selection = { type: 'keys', ids: left };
      else selection = left.length ? { type: 'key', id: left[0] } : null;
      return;
    }
    const there = (type === 'key' && (page().keys.some((k) => k.id === id)
      || (draft?.key.id === id && draft.page === pageId)))
      || (type === 'page' && id === pageId)
      || (type === 'profile' && id === profileId)
      || type === 'project'
      || (type === 'off' && offCount(config) > 0);
    if (!there) selection = null;
  }

  // --- The toolbar and the grid ---

  function makeTab() {
    const tab = el('button', { type: 'button', class: 'l-tab' }, el('span'));
    tab.addEventListener('click', () => showPage(tab.dataset.id));
    // The browser leaves a tab that is partly in view where it is, and the
    // keyboard's line would be cut. Not for a click, which would miss the tab.
    tab.addEventListener('focus', () => {
      if (tab.matches(':focus-visible')) tab.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    });
    tab.addEventListener('dragover', () => enterTab(tab.dataset.id));
    tab.addEventListener('dragleave', (e) => {
      if (!tab.contains(e.relatedTarget)) leaveTab();
    });
    return tab;
  }

  function renderBar() {
    const { name, pages: tabbed } = profile();
    if (profileName.textContent !== name) profileName.textContent = name;
    profileButton.setAttribute('aria-label', `Profile: ${name}`);
    profileButton.title = `Profile: ${name}`;
    pages.paintFollows(follows);
    if (saidOn && page().id !== saidOn) hush();
    // Tabs are reused, so that one under a dragged key stays in place.
    while (tabs.children.length > tabbed.length) tabs.lastChild.remove();
    while (tabs.children.length < tabbed.length) tabs.append(makeTab());
    const current = page().id;
    tabbed.forEach((p, i) => {
      const tab = tabs.children[i];
      tab.dataset.id = p.id;
      if (tab.firstChild.textContent !== p.name) tab.firstChild.textContent = p.name;
      if (tab.title !== p.name) tab.title = p.name;
      if (p.id === current) tab.setAttribute('aria-current', 'page');
      else tab.removeAttribute('aria-current');
    });
    limitPages.paint(tabbed.length);
    paintHistory();
    writeHeading();
    markLamps();
    if (current !== inView && !drag) {
      inView = current;
      tabs.querySelector('[aria-current]').scrollIntoView({ block: 'nearest', inline: 'nearest' });
    }
  }

  // The title of the panel on screen follows what is typed into it.
  function writeHeading() {
    const { type, id } = chosen();
    if (shown !== `${type} ${id}`) return;
    const key = type === 'key' && selectedKey();
    if (key) heading.textContent = keyName(key);
    else if (type === 'page') heading.textContent = page().name;
    else if (type === 'profile') heading.textContent = profile().name;
  }

  // The red lamps: where a refused field is, also when it is off screen.
  function markLamps() {
    const key = invalid?.type === 'key' ? invalid.id : null;
    cells.forEach((cell, slot) => {
      cell.toggleAttribute('data-bad', key !== null && keyAt(slot)?.id === key);
    });
    for (const tab of tabs.children) {
      const its = profile().pages.find((p) => p.id === tab.dataset.id);
      tab.toggleAttribute('data-bad', (invalid?.type === 'page' && invalid.id === tab.dataset.id)
        || !!its?.keys.some((k) => k.id === key));
    }
    // Also when what was refused is in a profile that is not shown.
    const owner = invalid && config.profiles.find((p) => p.id === invalid.id
      || p.pages.some((g) => g.id === invalid.id || g.keys.some((k) => k.id === invalid.id)));
    pick.toggleAttribute('data-bad', !!owner && (invalid.type === 'profile' || owner !== profile()));
  }

  // Says under the grid why something was not done, until the next change.
  function say(text) {
    notice = text;
    paintSay();
  }

  // The lines under the grid.
  // A save refused for the number of script keys stays said until one is saved.
  function paintSay() {
    const text = removing ? 'Release to remove' : notice || (invalid?.message === TOO_MANY ? TOO_MANY : '');
    if (full.textContent === text) return;
    full.textContent = text;
    if (text) hush(); // what was not done is not to be covered
  }

  // The cell under the pointer, also when that is a gap between cells.
  function under(e) {
    const rect = grid.getBoundingClientRect();
    return {
      x: clamp(Math.floor((e.clientX - rect.left) / ((rect.width + GAP) / COLUMNS)), 0, COLUMNS - 1),
      y: clamp(Math.floor((e.clientY - rect.top) / ((rect.height + GAP) / ROWS)), 0, ROWS - 1),
    };
  }

  // Shows where a dragged or resized key would be, or nothing.
  function showFrame(area, fits) {
    frame.hidden = !area;
    if (!area) return;
    // What lies outside the grid is not drawn.
    const x = Math.max(area.x, 0);
    const y = Math.max(area.y, 0);
    frame.style.gridArea = gridArea({
      x, y, w: Math.min(area.x + area.w, COLUMNS) - x, h: Math.min(area.y + area.h, ROWS) - y,
    });
    frame.toggleAttribute('data-bad', !fits);
  }

  // --- Resizing with the pointer ---

  // The size for where the pointer is: it snaps to the nearest corner.
  function measure(e) {
    const rect = grid.getBoundingClientRect();
    const width = (rect.width - (COLUMNS - 1) * GAP) / COLUMNS;
    const height = (rect.height - (ROWS - 1) * GAP) / ROWS;
    const at = cells[sizing.key.slot].getBoundingClientRect();
    sizing.w = e.clientX - at.left > 1.5 * width ? 2 : 1;
    sizing.h = e.clientY - at.top > 1.5 * height ? 2 : 1;
    showFrame(areaOf(sizing.key.slot, sizing), !unfit(sizing.key, sizing.w, sizing.h));
  }

  function endSizing() {
    if (!sizing) return;
    sizing = null;
    showFrame(null);
    box.removeAttribute('data-dragging');
  }

  function makeCorner() {
    const node = el('button', {
      type: 'button', class: 'l-size', tabindex: '-1', 'aria-hidden': 'true', hidden: true,
    });
    node.addEventListener('pointerdown', (e) => {
      const key = selectedKey();
      if (sizing || !key || e.button !== 0) return;
      e.preventDefault(); // the focus stays where it is
      node.setPointerCapture(e.pointerId);
      sizing = { pointer: e.pointerId, key, w: key.w, h: key.h };
      box.setAttribute('data-dragging', '');
      showFrame(areaOf(key.slot, key), true);
    });
    node.addEventListener('pointermove', (e) => {
      if (e.pointerId === sizing?.pointer) measure(e);
    });
    node.addEventListener('pointerup', (e) => {
      if (e.pointerId !== sizing?.pointer) return;
      measure(e);
      const { key, w, h } = sizing;
      endSizing();
      resize(key, w, h);
    });
    for (const type of ['pointercancel', 'lostpointercapture']) {
      node.addEventListener(type, (e) => {
        if (e.pointerId === sizing?.pointer) endSizing();
      });
    }
    return node;
  }

  function makeCell(slot) {
    const cell = el('button', { type: 'button', class: 'cell', 'data-slot': slot, draggable: 'true' });
    cell.addEventListener('pointerdown', (e) => {
      const { x, y } = under(e);
      grabbed = { x: x - column(slot), y: y - row(slot) };
    });
    cell.addEventListener('click', (e) => {
      const key = keyAt(slot);
      if (e.metaKey || e.ctrlKey || e.shiftKey) {
        if (key) pages.toggleChosen(key.id);
      } else select(key ? { type: 'key', id: key.id } : null);
    });
    cell.addEventListener('dragstart', (e) => {
      const key = keyAt(slot);
      // A draft cannot be moved.
      if (key && key !== draft?.key) {
        startDrag(e, { type: 'key', id: key.id, from: page().id, grab: grabbed });
        // Only this one is dragged, which ends a choice of several.
        if (drag && selection?.type === 'keys' && selection.ids.includes(key.id)) {
          selection = { type: 'key', id: key.id };
          // Not while the browser is still taking the picture of the key.
          setTimeout(() => {
            if (!alive) return;
            renderGrid();
            renderPanel();
          });
        }
      } else e.preventDefault();
    });
    return cell;
  }

  function renderGrid() {
    const keys = page().kind === 'keys';
    grid.hidden = !keys;
    sessions.hidden = keys;
    paintSay();
    cells.forEach((cell, slot) => {
      const key = keyAt(slot);
      cell.hidden = !key && !!keyOver(slot); // a larger key covers it
      cell.style.gridArea = gridArea(areaOf(slot, key ?? ONE));
      if (key) Object.assign(cell.dataset, { w: key.w, h: key.h });
      else {
        delete cell.dataset.w;
        delete cell.dataset.h;
      }
      const selected = !!key && chosenIds().includes(key.id);
      cell.toggleAttribute('data-many', selected && selection.type === 'keys');
      cell.toggleAttribute('data-key', !!key);
      cell.toggleAttribute('data-off', !!key && isOff(config, key));
      cell.toggleAttribute('data-selected', selected);
      if (selected) cell.setAttribute('aria-current', 'true');
      else cell.removeAttribute('aria-current');
      cell.setAttribute('aria-label', key ? key.label || TYPES[key.action.type]?.[0] : `Empty slot ${slot + 1}`);
      const view = key ? { art: artOf(ed, key), label: key.label } : null;
      const mark = JSON.stringify(view);
      if (cell.dataset.view === mark) return;
      cell.dataset.view = mark;
      clear(cell);
      if (view) {
        cell.append(el('span', { class: 'art' }, drawArt(view.art)), el('span', { class: 'label' }, view.label));
      }
    });
    const several = selection?.type === 'keys' ? `${selection.ids.length} keys chosen` : '';
    if (tally.textContent !== several) tally.textContent = several;
    const off = offCount(config);
    offLine.hidden = !off;
    const counted = off ? offText(off) : '';
    if (offCounted.textContent !== counted) offCounted.textContent = counted;
    const held = selectedKey();
    corner.hidden = !held || held === draft?.key;
    if (!corner.hidden) corner.style.gridArea = gridArea(areaOf(held.slot, held));
    markLamps();
  }

  // --- Panel controls ---

  // Where the message of a refused save of name stands.
  function errorLine(name) {
    const error = el('p', { class: 'error', role: 'alert' });
    fields.push({ name, error });
    return error;
  }

  // A labelled control with room for the message of a refused save.
  function field(name, label, control) {
    control.id = `l-${name.replace('.', '-')}`;
    control.dataset.focus = name;
    return el('div', { class: 'field' }, el('label', { for: control.id }, label), control, errorLine(name));
  }

  function textField(name, label, value, apply, { multiline = false, max, chars } = {}) {
    const input = multiline
      ? el('textarea', { rows: 4, maxlength: max })
      : el('input', { type: 'text', maxlength: max, autocomplete: 'off' });
    input.value = value;
    const step = `${chosen().id} ${name}`;
    input.addEventListener('input', () => {
      if (chars && Array.from(input.value).length > chars) input.value = short(input.value, chars);
      change(() => apply(input.value), step);
      clearInvalid(name);
      renderBar();
      renderGrid();
    });
    input.addEventListener('blur', () => { typing = null; });
    return field(name, label, input);
  }

  // list holds [value, text] pairs. The panel is rebuilt only when the choice
  // changes other fields, so that typing ahead in a long list still works.
  // cleared names the fields that the choice replaces.
  // refuse gives why a choice is not taken, or nothing.
  function selectField(name, label, value, list, apply, { rebuild = false, cleared = name, refuse: why } = {}) {
    const control = el('select', {}, list.map(([v, text]) => el('option', { value: v }, text)));
    if (value && !list.some(([v]) => v === value)) control.append(el('option', { value }, value));
    control.value = value ?? '';
    control.addEventListener('change', () => {
      const refused = why?.(control.value);
      if (refused) {
        control.value = value ?? '';
        notice = refused;
        paintSay();
        return;
      }
      change(() => apply(control.value));
      clearInvalid(cleared);
      if (rebuild) render();
      else {
        renderBar();
        renderGrid();
      }
    });
    return field(name, label, control);
  }

  function button(focus, text, onClick, attrs = {}) {
    return el('button', { type: 'button', class: 'btn', 'data-focus': focus, onClick, ...attrs }, text);
  }

  function markInvalid() {
    markLamps();
    paintSay();
    for (const { error } of fields) error.textContent = '';
    if (other) other.textContent = inUse;
    sayRefused();
    if (other) other.parentElement.hidden = !other.textContent; // its section
  }

  // What the server refused, under its field in the panel.
  function sayRefused() {
    if (!invalid || invalid.message === TOO_MANY) return; // that one stands under the grid
    if (invalid.type !== chosen().type || invalid.id !== chosen().id) return;
    const match = fields.find((f) => f.name === invalid.field)
      ?? fields.find((f) => covers(f.name, invalid.field) || covers(invalid.field, f.name));
    const node = match?.error ?? other;
    if (node) node.textContent = invalid.message;
  }

  function clearInvalid(name) {
    if (invalid && invalid.type === chosen().type && invalid.id === chosen().id
      && (covers(name, invalid.field) || covers(invalid.field, name))) invalid = null;
    markInvalid();
  }

  function clearMark() {
    if (!alive || !invalid) return;
    invalid = null;
    markInvalid();
  }

  function renderPanel() {
    normalize();
    keys.dropTest();
    const { type, id, starter } = chosen();
    const view = `${type} ${id ?? starter}`;
    const same = view === shown;
    const scroll = same ? [inner.scrollTop, inner.querySelector('.l-apps')?.scrollTop ?? 0] : [0, 0];
    // Only within one panel: after "Delete page" the button of the next page
    // must not have the focus.
    const focused = same && panel.contains(document.activeElement) ? document.activeElement.dataset.focus : null;
    fields = [];
    gates = [];
    other = el('p', { class: 'error', role: 'alert' });
    const build = {
      key: () => keys.build(selectedKey()),
      keys: pages.keysPanel,
      page: pages.pagePanel,
      profile: () => pages.profilePanel(!same),
      project: pages.projectForm,
      off: () => ({ title: 'Switched off', body: offPanel() }),
    };
    const made = build[type]();
    heading.textContent = made.title;
    kind.textContent = made.kind ?? '';
    kind.hidden = !made.kind;
    close.hidden = !selection;
    // Lists that are read from top to bottom are not put side by side (editor.css).
    inner.toggleAttribute('data-long', type === 'off');
    inner.replaceChildren(...made.body.filter(Boolean), el('div', { class: 'sect' }, other));
    foot.replaceChildren(...made.foot ?? []);
    foot.hidden = !made.foot;
    shown = view;
    keys.paintTest();
    keys.paintUsable(!same);
    inner.scrollTop = scroll[0];
    const list = inner.querySelector('.l-apps');
    if (list) list.scrollTop = scroll[1];
    const node = focused && panel.querySelector(`[data-focus="${CSS.escape(focused)}"]`);
    if (node) {
      node.focus({ preventScroll: true });
      // A field that was rebuilt keeps the caret at its end.
      if (node.matches('textarea, input[type="text"], input[type="search"]')) {
        node.setSelectionRange(node.value.length, node.value.length);
      }
    }
    markInvalid();
    requestAnimationFrame(lookAtGates);
  }

  function render() {
    normalize();
    const onGrid = cells.includes(document.activeElement);
    renderBar();
    renderGrid();
    library.render();
    renderPanel();
    templates?.refresh();
    // The focus ring follows the selected key.
    const key = selectedKey();
    if (key && onGrid) cells[key.slot].focus();
  }

  // --- Drag and drop ---

  function startDrag(e, payload) {
    // Nothing is dragged out of the drawer: the deck behind it takes no drop.
    if (addDrawer.isOpen) {
      e.preventDefault();
      return;
    }
    drag = payload;
    // Some browsers start no drag without data. The payload stays in `drag`.
    e.dataTransfer.setData('text/plain', '');
    e.dataTransfer.effectAllowed = payload.type === 'key' ? 'move' : 'copy';
    box.setAttribute('data-dragging', '');
  }

  function enterTab(id) {
    if (drag?.type !== 'key' || hover?.id === id) return;
    leaveTab();
    hover = {
      id,
      timer: setTimeout(() => {
        dropDraft();
        pageId = id;
        renderBar();
        renderGrid();
      }, HOVER),
    };
  }

  function leaveTab() {
    clearTimeout(hover?.timer);
    hover = null;
  }

  function endDrag() {
    drag = null;
    dragNote.end();
    removing = false;
    inView = null; // the next render brings the current tab into view
    paintSay();
    leaveTab();
    showFrame(null);
    box.removeAttribute('data-dragging');
  }

  // Where a drag points now: the area on the page, what a drop there would do,
  // and the dragged key, if it is one.
  function aim(e) {
    const key = drag.type === 'key'
      ? profile().pages.find((p) => p.id === drag.from)?.keys.find((k) => k.id === drag.id) : undefined;
    const cell = under(e);
    const grab = drag.grab ?? { x: 0, y: 0 };
    const { w, h } = key ?? (drag.type === 'item' ? sizeOf(drag.item) : ONE);
    const area = { x: cell.x - grab.x, y: cell.y - grab.y, w, h };
    return { area, key, spot: landing(page(), area, key) };
  }

  function onGridDragover(e) {
    if (!drag) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = drag.type === 'key' ? 'move' : 'copy';
    const { area, key, spot } = aim(e);
    showFrame(area, !!spot);
    dragNote.over(drag.item, key, spot);
  }

  function dropOnGrid(e) {
    if (!drag) return;
    e.preventDefault();
    const dropped = drag;
    const { area, key, spot } = aim(e);
    endDrag();
    dropDraft();
    if (dropped.type === 'item') {
      // An item is grabbed at its first cell, so the area starts in the grid.
      place(dropped.item, area.y * COLUMNS + area.x);
      return;
    }
    const from = profile().pages.find((p) => p.id === dropped.from);
    const to = page();
    const moves = key && spot && (from !== to || key.slot !== spot.slot);
    if (moves) change(() => moveKey(from, key, to, spot.slot));
    else if (key && !spot) notice = "It doesn't fit there";
    render();
    // A move within the page says nothing.
    if (moves && from !== to) done(`Moved ${keyName(key)} to the page ${to.name}.`, undoLast);
  }

  // A dragged key moves to a tab's page, or is removed on the panel and in the
  // free space around the grid. The grid handles its own drops.
  const elementOf = (node) => (node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement);
  const tabAt = (node) => elementOf(node)?.closest('.l-tab');
  const removes = (node) => box.contains(node) && !board.contains(node)
    && !elementOf(node).closest('.l-bar');

  function onDragover(e) {
    if (!drag) return;
    notice = '';
    if (!grid.contains(e.target)) dragNote.away();
    if (drag.type !== 'key') {
      paintSay();
      return;
    }
    const tab = tabAt(e.target);
    if (!tab) leaveTab();
    removing = removes(e.target);
    paintSay();
    if (!tab && !removing) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
  }

  // The drag has left the window.
  function onDragleave(e) {
    if (e.relatedTarget) return;
    removing = false;
    paintSay();
  }

  function onDrop(e) {
    if (drag?.type !== 'key') return;
    e.preventDefault();
    const tab = tabAt(e.target);
    if (!tab && !removes(e.target)) return;
    const { id, from } = drag;
    endDrag();
    dropDraft();
    const source = profile().pages.find((p) => p.id === from);
    if (!source?.keys.some((k) => k.id === id)) render();
    else if (!tab) pages.removeKeys(source, [id]);
    else pages.moveKeys([id], tab.dataset.id, source);
  }

  // A drag that was given up.
  function onDragend() {
    if (!drag) return;
    endDrag();
    render();
  }

  // --- Keyboard ---

  function onKeydown(e) {
    if (e.isComposing) return;
    // In a view of templates the keyboard of the grid does nothing.
    if (templates) {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      closeTemplates();
      return;
    }
    // While a corner is dragged, Escape drops it and other keys do nothing.
    if (sizing) {
      if (e.key === 'Escape') {
        e.preventDefault();
        endSizing();
      }
      return;
    }
    const control = e.target.closest?.('input, textarea, select');
    const command = e.metaKey || e.ctrlKey;
    if (command && !e.altKey && e.key.toLowerCase() === 'z') {
      // Fields that are not part of the configuration keep their own undo.
      if (control?.dataset.local !== undefined) return;
      e.preventDefault();
      if (e.shiftKey) travel(future, past);
      else travel(past, future);
      return;
    }
    // Behind the open drawer no key of the deck is moved or removed.
    if (command || addDrawer.isOpen) return;
    if (e.key === 'Escape') {
      if (control?.type === 'search' && control.value) return;
      const inPanel = panel.contains(document.activeElement);
      let key = selectedKey();
      if (selection?.type === 'keys') {
        // First the choice of several ends: the key with the keyboard stays chosen.
        const at = e.target.closest?.('.cell');
        const held = at && keyAt(Number(at.dataset.slot));
        key = chosenKeys().find((k) => k === held) ?? chosenKeys()[0];
        pages.choose([key.id]);
      } else select(null);
      if (key && inPanel) cells[key.slot].focus();
      return;
    }
    const cell = e.target.closest?.('.cell');
    if ((e.key === 'Delete' || e.key === 'Backspace') && selection?.type === 'keys'
      && !control && (cell || e.target === document.body)) {
      e.preventDefault();
      pages.removeKeys(page(), selection.ids);
      return;
    }
    if (control || (!cell && e.target !== document.body) || page().kind !== 'keys') return;
    const at = cell ? Number(cell.dataset.slot) : selectedKey()?.slot;
    if (at === undefined) return;
    const key = keyAt(at);
    const by = ARROWS[e.key];
    if (by && e.shiftKey && e.altKey) {
      e.preventDefault();
      if (!key || key !== selectedKey()) return;
      // Right: two wide, Left: one wide, Down: two high, Up: one high.
      const [dx, dy] = by;
      resize(key, dx ? (dx > 0 ? 2 : 1) : key.w, dy ? (dy > 0 ? 2 : 1) : key.h);
    } else if (by && e.shiftKey) {
      e.preventDefault();
      pages.extend(at, by);
    } else if (by && !e.altKey) {
      e.preventDefault();
      const next = beyond(at, key ?? ONE, by);
      // A draft that is left goes, and what it lay over shows again.
      dropDraft(keyOver(next)?.id);
      renderGrid();
      const there = keyOver(next);
      cells[there?.slot ?? next].focus();
      select(there ? { type: 'key', id: there.id } : null);
    } else if (by) {
      e.preventDefault();
      const x = column(at) + by[0];
      const y = row(at) + by[1];
      // By one cell; a key at the grid's edge stays.
      if (!key || key === draft?.key || x < 0 || x >= COLUMNS || y < 0 || y >= ROWS) return;
      dropDraft();
      const on = page();
      const moved = keyAt(at);
      const spot = landing(on, { x, y, w: moved.w, h: moved.h }, moved);
      if (!spot) {
        notice = "It doesn't fit there";
        render();
        return;
      }
      change(() => moveKey(on, moved, on, spot.slot));
      selection = { type: 'key', id: moved.id };
      render();
      cells[spot.slot].focus();
    } else if ((e.key === 'Delete' || e.key === 'Backspace') && key) {
      e.preventDefault();
      pages.removeKeys(page(), [key.id]);
    } else if (e.key === 'Enter' && cell) {
      e.preventDefault();
      select(key ? { type: 'key', id: key.id } : null);
      // Into the key's first field; from an empty place to what can be added.
      if (key) inner.querySelector('input, select, textarea')?.focus();
      else openLibrary();
    }
  }

  // Marks the field that the server refused.
  function onInvalid({ detail: { path, message } }) {
    const match = /^profiles\[(\d+)\](?:\.pages\[(\d+)\](?:\.keys\[(\d+)\])?)?(?:\.(.+))?$/.exec(path);
    if (!match) return;
    const [, p, g, k, name = ''] = match;
    let type = 'profile';
    let item = config.profiles[p];
    if (g !== undefined) [type, item] = ['page', item?.pages[g]];
    if (k !== undefined) [type, item] = ['key', item?.keys[k]];
    invalid = item ? { type, id: item.id, field: name, message } : null;
    markInvalid();
  }

  const listeners = {
    keydown: onKeydown,
    dragover: onDragover,
    dragleave: onDragleave,
    drop: onDrop,
    dragend: onDragend,
    'deck:invalid': onInvalid,
  };
  for (const [type, fn] of Object.entries(listeners)) document.addEventListener(type, fn);

  tools.append(pick, follows);
  // In a very low window the whole view scrolls, not the panel.
  box.addEventListener('scroll', lookAtGates, { passive: true });
  root.append(box);
  render();
  // What another view asked to be shown. asked is the ID of a switched-off thing.
  const wish = takeAsked('deck');
  const asked = typeof wish?.off === 'string' ? wish.off : null;
  if (wish?.off) showOff(asked);
  else if (wish?.key) openKey(wish.key);
  else if (wish?.profile) openProfile(wish.profile);

  // The names of the apps make the rows higher, so the one asked for is shown
  // again, unless the user has gone on meanwhile.
  function ready() {
    render();
    if (asked && selection?.type === 'off' && document.activeElement?.dataset.focus === `off:${asked}`) showOff(asked);
  }

  api.get('/admin/apps').then((list) => {
    if (!alive) return;
    apps = list;
    ready();
  }, (err) => {
    if (!alive) return;
    apps = [];
    appsError = err.message;
    ready();
  });

  return {
    update(next) {
      config = next;
      past = [];
      future = [];
      typing = null;
      draft = null;
      invalid = null;
      hush();
      endSizing();
      render();
    },
    destroy() {
      dropDraft();
      alive = false;
      panelSize.disconnect();
      keys.destroy();
      templates?.destroy();
      templates?.node.remove();
      addDrawer.destroy();
      profileMenu.close();
      clearTimeout(waiting);
      leaveTab();
      for (const [type, fn] of Object.entries(listeners)) document.removeEventListener(type, fn);
      box.remove();
    },
  };
}
