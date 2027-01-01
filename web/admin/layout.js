// The Deck view (address deck): profiles, pages, the grid of keys and the panel
// beside it. The two views of templates (templates.js) stand in its place while
// they are open. library.js holds what can be added, keypanel.js the panel of a key,
// pages.js the rest of the panels and what is done to pages, profiles and
// several keys, history.js what was changed lately, and kinds.js the kinds of
// keys.

import { el, clear, clamp, newId } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { iconButton, drawer, menu, said } from './parts.js';
import { takeAsked } from './open.js';
import { isOff, offCount, offText, offList, templatesView } from './templates.js';
import { STEP_TYPES, CONTROLS } from './macros.js';
import { TYPES, RUNS, TOO_MANY, short, autoHold, missing, putKey } from './kinds.js';
import { createLibrary } from './library.js';
import { createKeyPanel, artOf, drawArt } from './keypanel.js';
import { createPages, createDrag, moveKey, pageLimit } from './pages.js';
import { createHistory } from './history.js';

const COLUMNS = 6;
const ROWS = 3;
const SLOTS = COLUMNS * ROWS;
const GAP = 6; // px between cells, as in layout.css
const MAX_PROFILES = 8;
const MAX_PAGES = 10;
const MAX_MACROS = 64;
const MAX_SCRIPTS = 16; // script keys, across the configuration
const MAX_UNDO = 50;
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

// The place of the request, at the top left of every page: no key stands on it.
const KEPT = { x: 0, y: 0, w: 2, h: 2 };
const kept = (area) => meets(area, KEPT);
const KEPT_SAYS = 'This place is kept for requests';

// What a drop on the area would do on the page: null where it is not allowed,
// else the slot and the key that is there. moved is the dragged key, if any.
function landing(on, area, moved) {
  if (!inside(area) || kept(area)) return null;
  const slot = area.y * COLUMNS + area.x;
  const met = touched(on.keys.filter((k) => k !== moved), area);
  const [there] = met;
  if (!there) return { slot };
  if (met.length > 1 || there.slot !== slot) return null;
  // A moved key swaps with one of its own size. A library item replaces the key.
  if (moved && (there.w !== moved.w || there.h !== moved.h)) return null;
  return { slot, there };
}

// The cell beyond a key in the direction, or the key's own at the grid's edge and
// next to the kept place.
function beyond(slot, { w, h }, [dx, dy]) {
  const x = column(slot) + (dx > 0 ? w : dx);
  const y = row(slot) + (dy > 0 ? h : dy);
  const there = x >= 0 && x < COLUMNS && y >= 0 && y < ROWS && !kept({ x, y, ...ONE });
  return there ? y * COLUMNS + x : slot;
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
  // {type: 'off'}: the list of what is off, or {type: 'history'}: that of the page.
  let selection = null;
  let templates = null; // the view of templates that stands in place of the deck
  let past = [];
  let future = [];
  let typing = null; // the field whose typing is the newest undo step
  let invalid = null; // {type, id, field, message} of the last refused save
  let newest = 0; // counts the changes
  let waiting = 0; // the timer that asks whether the newest change was saved
  let notice = ''; // why nothing was placed
  let inUse = ''; // why nothing was deleted
  let grabbed = { x: 0, y: 0 }; // the cell of a key where the pointer went down
  let sizing = null; // {pointer, key, w, h} while a key's corner is dragged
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
  const grid = el('div', { class: 'l-grid deck' }, cells,
    el('div', { class: 'l-kept' }, 'Kept for requests'), frame, corner);
  const sessions = el('p', { class: 'empty', hidden: true }, 'This page fills itself with your sessions.');
  const board = el('div', { class: 'l-board' }, grid, sessions);
  const full = el('p', { class: 'error l-say', role: 'alert' });
  // Under the phone while the page has a key that is not finished, and the count
  // of them in the whole deck, in the top line.
  const draftLine = el('p', { class: 'hint l-drafts', hidden: true },
    'A key that is not finished stays on your deck as a draft. Phones show it as not usable.');
  const unfinished = el('span', { class: 'pill warn', hidden: true }, icon('warn'), el('span'));
  const restSaved = el('span', { class: 'l-rest', hidden: true }, 'Everything else is saved');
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
    const listed = selection?.type === 'history';
    select(null);
    if (listed) historyButton.focus();
    else (cells[key?.slot] ?? tabs.querySelector('[aria-current]'))?.focus();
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
    selectedKey: () => selectedKey(),
    change,
    endTyping: () => { typing = null; },
    render,
    renderBar,
    renderGrid,
    select,
    place: add,
    startDrag: (e, payload) => {
      // What is dragged in lands on the page as it is. Drawn once the browser has
      // taken its picture.
      if (timeline.keys()) setTimeout(() => alive && timeline.back());
      return drags.start(e, payload);
    },
    addStarter,
    // library.js: chooses a key that is about to be put on the page.
    openDraft: (id) => { selection = { type: 'key', id }; },
    focusPanel: () => panel.querySelector('input, select')?.focus(),
    sayReplaced: (old, key) => sayReplaced(old, key),
    // What pages.js needs while something is dragged.
    landing: (on, area, moved) => landing(on, area, moved),
    keptSays: (area) => (kept(area) ? KEPT_SAYS : ''),
    // "Got it" on a page that took keys when a page became 18 places.
    seen: (on) => {
      change(() => { delete on.moved; });
      render();
    },
    under: (e) => under(e),
    showFrame: (area, fits) => showFrame(area, fits),
    mark: (dragging) => box.toggleAttribute('data-dragging', dragging),
    get drawerOpen() { return addDrawer.isOpen; },
    get box() { return box; },
    get board() { return board; },
    get grid() { return grid; },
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
    closeLibrary: () => addDrawer.close(),
    // False where the library stands in the page, or the deck is not on screen.
    openLibrary: () => {
      if (!adder.checkVisibility()) return false;
      openLibrary();
      return true;
    },
    // What pages.js reads and does.
    limits: {
      profiles: MAX_PROFILES, pages: MAX_PAGES, columns: COLUMNS, slots: SLOTS - KEPT.w * KEPT.h, scripts: MAX_SCRIPTS,
    },
    get chosenKeys() { return chosenKeys(); },
    get chosenIds() { return chosenIds(); },
    keyAt: (slot) => keyAt(slot),
    keyOver: (slot) => keyOver(slot),
    beyond: (slot, size, by) => beyond(slot, size, by),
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
    // What history.js reads and does.
    whenSaved,
    done,
    deletedPages: (fresh) => timeline.deletedSection(profile().id, fresh),
    historyRead: () => { if (selection?.type === 'history') renderPanel(); },
    showEarlier: () => { renderGrid(); renderPanel(); },
    focusHistory: () => historyButton.focus(),
  };
  const timeline = createHistory(ed);
  const historyButton = el('button', {
    type: 'button', class: 'btn', 'aria-pressed': 'false', 'data-focus': 'history', onClick: () => timeline.toggle(),
  }, icon('history'), 'History');
  const library = createLibrary(ed);
  const keys = createKeyPanel(ed);
  const pages = createPages(ed);
  const profileMenu = menu(profileButton, () => pages.profileItems(), 'Profiles');
  const drags = createDrag(ed, pages);
  // Under the phone. Its room is always there, so that nothing jumps.
  const below = el('div', { class: 'l-under' }, drags.note, limitPages.node, full);
  const bar = el('div', { class: 'end l-undo' }, undo, redo, el('span', { class: 'sep' }), historyButton);

  // In a narrow window the library is a drawer, opened from the bar.
  const adder = el('button', { type: 'button', class: 'btn for-narrow', onClick: openLibrary }, icon('plus'), 'Add a key');
  const addDrawer = drawer(library.node, { name: 'Add a key', opener: adder, kind: 'list' });

  const box = el('div', { class: 'work layout' },
    library.node,
    el('section', { class: 'stage', 'aria-label': 'Page' },
      el('div', { class: 'bar l-bar' }, adder, el('span', { class: 'sep for-narrow' }), tabs, newPage, bar),
      el('div', { class: 'canvas' },
        timeline.banner,
        el('div', { class: 'device' }, el('div', { class: 'screen deck' }, board)),
        timeline.keeps,
        draftLine,
        offLine,
        below),
      message.node,
      tally),
    panel);

  // --- The configuration ---

  const profile = () => config.profiles.find((p) => p.id === profileId) ?? config.profiles[0];
  const page = () => profile().pages.find((p) => p.id === pageId) ?? profile().pages[0];
  // The keys on screen: those of the page, or of an earlier state of it.
  const shownKeys = () => timeline.keys() ?? (page().kind === 'keys' ? page().keys : []);
  // The key that starts at a slot, and the one that covers it.
  const keyAt = (slot) => shownKeys().find((k) => k.slot === slot);
  const keyOver = (slot) => touched(shownKeys(), areaOf(slot, ONE))[0];
  const selectedKey = () => (selection?.type === 'key' ? page().keys.find((k) => k.id === selection.id) : undefined);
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
      return inside(area) && !kept(area) && !touched(on.keys, area).length;
    });
    return slot < 0 ? null : slot;
  }

  // Why a key cannot have this size where it is, or ''.
  function unfit(key, w, h) {
    const area = areaOf(key.slot, { w, h });
    if (!inside(area)) return 'The key would leave the page';
    if (kept(area)) return KEPT_SAYS;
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

  const lacks = (key) => missing(key.action).length > 0;

  // A key that lacks its value is a draft: it is saved, and phones show it as
  // not usable.
  function judge(key) {
    if (lacks(key)) key.draft = true;
    else delete key.draft;
  }

  function remember(projects) {
    past.push(snapshot(projects));
    future = [];
    if (past.length > MAX_UNDO) past.shift();
  }

  // Not disabled, so that the focus of the keyboard stays.
  function paintHistory() {
    for (const [node, none] of [[undo, !past.length], [redo, !future.length]]) {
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
    timeline.changed();
    save(config);
    // A save that succeeds takes the red lamp away. whenSaved sends at once,
    // so the autosave goes first.
    waiting = setTimeout(() => whenSaved().then(() => {
      if (mine !== newest) return;
      clearMark();
      timeline.saved();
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
    if (!field || field !== typing) remember();
    typing = field;
    apply();
    const key = selectedKey();
    if (key) judge(key);
    commit();
  }

  function travel(from, to) {
    hush();
    if (!from.length) return;
    to.push(snapshot('projects' in from.at(-1)));
    Object.assign(config, from.pop());
    typing = null;
    invalid = null;
    commit();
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
    remember(true);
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
    unfinished.remove();
    restSaved.remove();
    tools.append(...view.top);
    root.append(view.node);
    view.refresh();
    view.focus();
  }

  // Back to the deck, with the focus on the button that leads to the view. wish
  // names a key that the view asks to be opened.
  function closeTemplates(wish) {
    if (!templates) return;
    const view = templates;
    templates = null;
    view.destroy();
    for (const node of [view.node, ...view.top]) node.remove();
    tools.append(pick, follows, unfinished, restSaved);
    box.hidden = false;
    inView = null;
    render();
    profileButton.focus();
    if (wish?.key) openKey(wish.key);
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

  // A click on a library entry. Out of the drawer, the new key gets the focus.
  function add(item, slot) {
    if (!addDrawer.isOpen) {
      library.place(item, slot);
      return;
    }
    const before = new Set(shownKeys().map((k) => k.id));
    addDrawer.close();
    library.place(item, slot);
    const made = shownKeys().find((k) => !before.has(k.id));
    if (made) cells[made.slot].focus();
  }

  function openLibrary() {
    addDrawer.open(); // nothing where the library stands in the page
    library.focusSearch();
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
      judge(key);
      if (project) config.projects.push(project);
      if (made.macro) config.macros.push(made.macro);
      if (made.prompt) config.prompts.push(made.prompt);
      autoHold(key, config); // it looks into the macro, so after that is in
      putKey(on, key);
    });
    selection = null;
    render();
    sayReplaced(spot?.there, key);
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
    if (next?.type !== 'history') timeline.leave();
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
    const there = (type === 'key' && page().keys.some((k) => k.id === id))
      || type === 'history'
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
    tab.addEventListener('dragover', () => drags.enterTab(tab.dataset.id));
    tab.addEventListener('dragleave', (e) => {
      if (!tab.contains(e.relatedTarget)) drags.leaveTab();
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
    historyButton.setAttribute('aria-pressed', String(selection?.type === 'history'));
    writeHeading();
    markLamps();
    if (current !== inView && !drags.going) {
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
    const text = drags.removing ? 'Release to remove' : notice || (invalid?.message === TOO_MANY ? TOO_MANY : '');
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
      if (timeline.keys()) return; // an earlier state is only looked at
      if (e.metaKey || e.ctrlKey || e.shiftKey) {
        if (key) pages.toggleChosen(key.id);
      } else select(key ? { type: 'key', id: key.id } : null);
    });
    cell.addEventListener('dragstart', (e) => {
      const key = keyAt(slot);
      if (key && !timeline.keys()) {
        const started = drags.start(e, { type: 'key', id: key.id, from: page().id, grab: grabbed });
        // Only this one is dragged, which ends a choice of several.
        if (started && selection?.type === 'keys' && selection.ids.includes(key.id)) {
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
    const earlier = !!timeline.keys();
    const marked = timeline.marks();
    let empty = 0; // the free places are counted from 1
    cells.forEach((cell, slot) => {
      const key = keyAt(slot);
      // The card's place has it, or a larger key covers it.
      cell.hidden = kept(areaOf(slot, ONE)) || (!key && !!keyOver(slot));
      if (!key && !cell.hidden) empty += 1;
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
      cell.toggleAttribute('data-draft', !!key?.draft);
      cell.toggleAttribute('data-differs', marked.has(slot));
      if (earlier) cell.setAttribute('aria-disabled', 'true');
      else cell.removeAttribute('aria-disabled');
      cell.toggleAttribute('data-selected', selected);
      if (selected) cell.setAttribute('aria-current', 'true');
      else cell.removeAttribute('aria-current');
      const name = key ? key.label || TYPES[key.action.type]?.[0] : `Empty place ${empty}`;
      cell.setAttribute('aria-label', `${name}${key?.draft ? ', not finished' : ''}${marked.has(slot) ? ', differs from now' : ''}`);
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
    corner.hidden = !held;
    if (!corner.hidden) corner.style.gridArea = gridArea(areaOf(held.slot, held));
    draftLine.hidden = earlier || !(keys && page().keys.some((k) => k.draft));
    const drafts = allKeys().filter((k) => k.draft).length;
    unfinished.hidden = !drafts;
    restSaved.hidden = !drafts;
    const counts = drafts ? `${drafts} key${drafts === 1 ? '' : 's'} not finished` : '';
    if (unfinished.lastChild.textContent !== counts) unfinished.lastChild.textContent = counts;
    timeline.paint();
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
    // A shortcut of modifiers alone: the panel says it in words under the field.
    if (invalid.field === 'action.keys' && lacks(selectedKey())) return;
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
      history: timeline.panel,
    };
    const made = build[type]();
    heading.textContent = made.title;
    kind.textContent = made.kind ?? '';
    kind.hidden = !made.kind;
    close.hidden = !selection;
    // Lists that are read from top to bottom are not put side by side (editor.css).
    inner.toggleAttribute('data-long', type === 'off' || type === 'history');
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
    // Nothing of an earlier state is moved or removed; Escape ends looking at it.
    if (timeline.keys() && !control) {
      if (e.key === 'Escape') {
        e.preventDefault();
        timeline.back();
        historyButton.focus();
      }
      return;
    }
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
      const there = keyOver(next);
      cells[there?.slot ?? next].focus();
      select(there ? { type: 'key', id: there.id } : null);
    } else if (by) {
      e.preventDefault();
      const x = column(at) + by[0];
      const y = row(at) + by[1];
      // By one cell; a key at the grid's edge stays.
      if (!key || x < 0 || x >= COLUMNS || y < 0 || y >= ROWS) return;
      const on = page();
      const moved = keyAt(at);
      const area = { x, y, w: moved.w, h: moved.h };
      const spot = landing(on, area, moved);
      if (!spot) {
        notice = kept(area) ? KEPT_SAYS : "It doesn't fit there";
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
    ...drags.onDocument,
    'deck:invalid': onInvalid,
  };
  for (const [type, fn] of Object.entries(listeners)) document.addEventListener(type, fn);

  tools.append(pick, follows, unfinished, restSaved);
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
  else if (wish?.history) timeline.show(wish.history);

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
      timeline.changed();
      invalid = null;
      hush();
      endSizing();
      render();
    },
    destroy() {
      alive = false;
      panelSize.disconnect();
      keys.destroy();
      pages.destroy();
      templates?.destroy();
      templates?.node.remove();
      addDrawer.destroy();
      profileMenu.close();
      clearTimeout(waiting);
      drags.leaveTab();
      library.destroy();
      for (const [type, fn] of Object.entries(listeners)) document.removeEventListener(type, fn);
      box.remove();
    },
  };
}
