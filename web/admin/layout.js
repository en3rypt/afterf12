// The Layout page: profiles, pages, the grid of keys and the panel beside it.

import { el, clear, clamp, newId } from '/s/shared/dom.js';
import { symbol, SYMBOLS } from '/s/shared/symbols.js';
import { icon } from './icons.js';
import { iconButton, sect, toggle } from './parts.js';
import { STARTERS } from './starters.js';
import { scriptTest } from './script.js';
import { isOff, offCount, offText, offBlock, offList, templatesView, takeWanted } from './templates.js';
import { STEP_TYPES, CONTROLS } from './macros.js';
import { MODIFIERS, NAMED, namedKey, parseKeys, joinKeys, shortcutPicture, sendsKeys } from './typing.js';

const COLUMNS = 4;
const ROWS = 6;
const SLOTS = COLUMNS * ROWS;
const GAP = 6; // px between cells, as in layout.css
const MAX_PROFILES = 8;
const MAX_PAGES = 10;
const MAX_MACROS = 64;
const MAX_SCRIPTS = 16; // script keys, across the configuration
const TOO_MANY = 'Too many script keys';
const MAX_UNDO = 50;
const HOVER = 600; // ms a dragged key stays over a tab before its page shows
const SAVED_AFTER = 600; // ms after a change before asking whether it was saved
const PASSWORDS = "Don't store passwords here: the text is in your configuration. In a terminal, Return runs "
  + 'what was typed.';
const NOT_USABLE = "Not usable yet. See Settings, 'Keyboard'.";

// operation: name, automatic symbol
const SYSTEM = {
  'mic.mute': ['Mic mute', 'mic'],
  'volume.down': ['Quieter', 'vol-down'],
  'volume.up': ['Louder', 'vol-up'],
  'volume.mute': ['Mute sound', 'vol-mute'],
  lock: ['Lock', 'lock'],
  'media.play': ['Play or pause', 'play'],
  'media.next': ['Next track', 'track-next'],
  'media.back': ['Previous track', 'track-back'],
};

// action type: name, automatic symbol (app, macro and system work it out)
const TYPES = {
  app: ['App'],
  url: ['Open address', 'link'],
  macro: ['Macro'],
  system: ['System'],
  'input.keys': ['Shortcut', 'keyboard'],
  'input.text': ['Type text', 'keyboard'],
  clipboard: ['Copy text', 'clip'],
  shortcut: ['Run shortcut', 'run'],
  page: ['Go to page', 'grid'],
  profile: ['Switch profile', 'adjust'],
  'claude.approvals': ['Approvals', 'ask'],
  'claude.new': ['New Claude session', 'plus'],
  'claude.prompt': ['Send prompt', 'terminal'],
  'slider.volume': ['Volume slider', 'volume'],
  'widget.sessions': ['Sessions', 'terminal'],
  'widget.git': ['Git status', 'branch'],
  'widget.clock': ['Clock', 'clock'],
  'widget.usage': ['Usage limits', 'adjust'],
  'widget.script': ['Script', 'terminal'],
};

// The widgets, and the label of a new one.
const WIDGETS = {
  'slider.volume': 'Volume',
  'widget.sessions': 'Sessions',
  'widget.git': 'Git status',
  'widget.clock': 'Clock',
  'widget.usage': 'Claude limits', // a new one shows Claude's
  'widget.script': 'Script',
};
const isWidget = (type) => Object.hasOwn(WIDGETS, type);

// The actions of the library, in order.
const ACTIONS = [
  ...Object.entries(SYSTEM).map(([op, [name]]) => ({ kind: 'action', type: 'system', op, name })),
  ...['input.keys', 'input.text', 'url', 'clipboard', 'shortcut', 'page', 'profile',
    'claude.approvals', 'claude.new', 'claude.prompt']
    .map((type) => ({ kind: 'action', type, name: TYPES[type][0] })),
];
const WIDGET_ITEMS = Object.keys(WIDGETS).map((type) => ({ kind: 'action', type, name: TYPES[type][0] }));

// The agents whose usage limits a widget can show.
const AGENTS = [['claude', 'Claude'], ['codex', 'Codex']];

// How often a script key runs by itself, in seconds; '' only on a tap.
const RUNS = [
  ['', 'Only when tapped'], ['30', 'Every 30 seconds'], ['60', 'Every minute'],
  ['300', 'Every 5 minutes'], ['900', 'Every 15 minutes'], ['3600', 'Every hour'],
];

const PRINTS = "What it prints is shown on the key. A line '@value 42' draws a bar, "
  + "'@state ok' or '@state bad' gives it a colour. It may take up to 30 seconds.";
const WHEN = 'Runs only while a phone is connected that may run macros. Such phones see what it prints.';

// The sizes of a key, as width x height.
const SIZES = [['1x1', 'Normal'], ['2x1', '2 wide'], ['1x2', '2 high'], ['2x2', '2 wide, 2 high']];

// The fields an action cannot be saved without, where the editor may have none to
// give. A shortcut needs a key in its "keys", which lacks() looks at.
const NEEDS = {
  app: 'app',
  url: 'url',
  macro: 'macro',
  clipboard: 'text',
  'input.text': ['text', 'app'],
  shortcut: 'name',
  'claude.new': 'project',
  'claude.prompt': 'prompt',
  'widget.script': 'script',
};

const ARROWS = {
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
};

const short = (text, n) => Array.from(text).slice(0, n).join('');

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
// Whether macOS let keys be sent when it was last asked about; undefined at first.
let allowed;

export function mount(root, { api, config: given, save, whenSaved, tools }) {
  let config = given;
  let alive = true;
  let apps = null; // null until /admin/apps has answered
  let appsError = '';
  let profileId = last.profile;
  let pageId = last.page;
  // null shows the library. Else {type: 'key'|'page'|'profile', id}, or
  // {type: 'project', starter, slot, name, path} while a starter asks for one,
  // or {type: 'templates', view}, or {type: 'off'}: the list of what is off.
  let selection = null;
  let past = [];
  let future = [];
  let typing = null; // the field whose typing is the newest undo step
  let lost = null; // the step that fell out when the present edit began
  let draft = null; // {key, page}: a key that lacks its value, kept out of config
  let invalid = null; // {type, id, field, message} of the last refused save
  let newest = 0; // counts the changes
  let waiting = 0; // the timer that asks whether the newest change was saved
  let removing = false; // a dragged key is where a drop removes it
  let query = '';
  let notice = ''; // why nothing was placed
  let inUse = ''; // why nothing was deleted
  let drag = null; // {type: 'item', item} or {type: 'key', id, from: page ID, grab}
  let grabbed = { x: 0, y: 0 }; // the cell of a key where the pointer went down
  let sizing = null; // {pointer, key, w, h} while a key's corner is dragged
  let hover = null; // {id, timer} of the tab under a dragged key
  let fields = []; // {name, error} of the panel on screen
  let other = null; // where a message without a field goes
  let shown = ''; // which panel is on screen
  let listed = ''; // what the groups of the shelf were built from
  let options = ''; // what the profile list was built from
  let inView = ''; // the page whose tab was last scrolled into view
  let tester = null; // the test of the script key in the panel
  let usableLine = null; // "Not usable yet", in the panel of a key that sends keys
  let looked = false; // whether the permission was read for the panel on screen

  const picker = el('select', { class: 'l-profile', 'aria-label': 'Profile' });
  const pick = el('span', { class: 'l-pick' }, picker); // carries the list's red lamp
  const newProfile = el('button', { type: 'button', class: 'btn', onClick: addProfile }, 'New profile');
  const templates = el('button', { type: 'button', class: 'btn', onClick: openTemplates }, 'Templates');
  const tabs = el('div', { class: 'tabs l-tabs' });
  const newPage = iconButton('plus', 'New page', addPage);
  const undo = iconButton('undo', 'Undo', () => travel(past, future));
  const redo = iconButton('redo', 'Redo', () => travel(future, past));
  const cells = Array.from({ length: SLOTS }, (_, slot) => makeCell(slot));
  const frame = el('div', { class: 'l-drop', hidden: true }); // where a key would be
  const corner = makeCorner(); // of the selected key
  const grid = el('div', { class: 'l-grid deck' }, cells, frame, corner);
  grid.addEventListener('dragover', onGridDragover);
  grid.addEventListener('dragleave', (e) => {
    if (!grid.contains(e.relatedTarget)) showFrame(null);
  });
  grid.addEventListener('drop', dropOnGrid);
  const sessions = el('p', { class: 'empty', hidden: true }, 'This page fills itself with your sessions.');
  const board = el('div', { class: 'l-board' }, grid, sessions);
  const full = el('p', { class: 'error l-say', role: 'alert' });
  const offCounted = el('span', { role: 'status' });
  const offLine = el('div', { class: 'l-off', hidden: true }, offCounted,
    el('button', { type: 'button', class: 'btn', onClick: () => showOff() }, 'Look at them'));
  // The panel at the right: what is chosen, or else the page.
  const kind = el('span', { class: 'tag' });
  const heading = el('h2');
  // As Escape does: the focus goes to the key that was open, else to the page's tab.
  const close = iconButton('close', 'Close', () => {
    const key = selectedKey();
    select(null);
    (cells[key?.slot] ?? tabs.querySelector('[aria-current]'))?.focus();
  });
  const inner = el('div', { class: 'scroll', 'data-scroll': true });
  const foot = el('div', { class: 'foot' });
  const panel = el('aside', { class: 'panel l-side' },
    el('header', {}, kind, heading, el('div', { class: 'right' }, close)), inner, foot);
  let gates = []; // each looks whether what is above its "Turn on" has been in view
  const lookAtGates = () => gates.forEach((look) => look());
  inner.addEventListener('scroll', lookAtGates, { passive: true });
  const panelSize = new ResizeObserver(lookAtGates);
  panelSize.observe(inner);
  // A file can be dropped on the panel "Templates".
  const takesFile = (e) => selection?.type === 'templates' && !drag && e.dataTransfer.types.includes('Files');
  panel.addEventListener('dragover', (e) => {
    if (!takesFile(e)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'copy';
  });
  panel.addEventListener('drop', (e) => {
    if (!takesFile(e)) return;
    e.preventDefault();
    selection.view.takeFile(e.dataTransfer.files[0]);
  });
  // The preview of a test follows what is typed or chosen.
  for (const type of ['input', 'change']) panel.addEventListener(type, () => tester?.paint());
  // What can be added. The search field stays while the groups below are built anew.
  const search = el('input', {
    type: 'search', placeholder: 'Search apps', 'aria-label': 'Search apps', 'data-focus': 'search', 'data-local': true,
  });
  search.value = query;
  const found = el('ul');
  const foundCount = el('span');
  const fill = () => {
    const wanted = query.trim().toLowerCase();
    const matches = (apps ?? []).filter((a) => a.name.toLowerCase().includes(wanted));
    clear(found).append(...matches.map((a) => entry({ kind: 'app', id: a.id }, a.name,
      a.icon && el('img', { src: a.icon, alt: '', draggable: 'false' }))));
    foundCount.textContent = matches.length;
  };
  search.addEventListener('input', () => {
    query = search.value;
    fill();
  });
  const groups = el('div', { class: 'scroll' });
  const shelf = el('aside', { class: 'panel l-shelf', 'aria-label': 'Add a key' },
    el('header', {}, el('h2', {}, 'Add a key')),
    el('div', { class: 'sect l-search' }, el('div', { class: 'search' }, icon('search'), search)),
    groups,
    el('div', { class: 'foot' },
      el('p', { class: 'hint' }, 'Drag onto the deck, or press Enter to add it to the first free place.')));

  const box = el('div', { class: 'work layout' },
    shelf,
    el('section', { class: 'stage', 'aria-label': 'Page' },
      el('div', { class: 'bar l-bar' }, tabs, newPage, el('div', { class: 'end l-undo' }, undo, redo)),
      el('div', { class: 'canvas' },
        el('div', { class: 'device' }, el('div', { class: 'screen deck' }, board)),
        full,
        offLine)),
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

  // True where there is no room for one more script key. but is a key that
  // would go or change.
  const noScript = (but) => config.profiles.flatMap((p) => p.pages).flatMap((p) => p.keys)
    .filter((k) => k !== but && k.action.type === 'widget.script').length >= MAX_SCRIPTS;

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

  // Every change goes through here. Typing in one field is one step until blur.
  function change(apply, field = null) {
    notice = '';
    inUse = '';
    if (draft) {
      apply(); // it edits the draft, which is not in config
      typing = field;
      if (lacks(draft.key)) return;
      const { key, page: id } = draft;
      draft = null;
      lost = remember();
      put(profile().pages.find((p) => p.id === id), key);
      commit();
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
  function turnOn(items) {
    change(() => {
      for (const item of items) delete item.off;
    });
    render();
  }

  // In the list. No button gets the focus, so that a key held down turns on
  // nothing more, and a row whose start was passed is shown from its start.
  function turnOnListed(items, row) {
    const rows = () => [...inner.querySelectorAll('.off-item')];
    const at = rows().indexOf(row);
    const passed = row.getBoundingClientRect().top < inner.getBoundingClientRect().top;
    turnOn(items);
    if (selection?.type !== 'off') {
      templates.focus();
      return;
    }
    const next = rows()[Math.min(at, rows().length - 1)];
    // The first row of its kind comes with the heading.
    if (passed) (next.previousElementSibling ? next : next.closest('section')).scrollIntoView({ block: 'start' });
    next.focus({ preventScroll: true });
  }

  // One step that may add projects, pages, macros and prompts. apply() does it
  // and returns the profile and page to show.
  function addTemplate(apply) {
    dropDraft();
    lost = remember(true);
    typing = null;
    const shownNext = apply();
    commit();
    profileId = shownNext.profile;
    pageId = shownNext.page;
    inView = null;
    render();
  }

  function openTemplates() {
    if (selection?.type === 'templates') return;
    const next = { type: 'templates' };
    next.view = templatesView({
      api,
      config: () => config,
      profile,
      apps: () => (appsError ? null : apps),
      whenSaved,
      limits: { profiles: MAX_PROFILES, pages: MAX_PAGES, macros: MAX_MACROS, scripts: MAX_SCRIPTS },
      current: () => alive && selection === next,
      add: addTemplate,
      showOff: () => showOff(),
    });
    select(next);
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

  function newAction(type, op = 'mic.mute') {
    const another = (list, mine) => (list.find((item) => item !== mine) ?? mine).id;
    switch (type) {
      case 'app': return { type, app: apps?.[0]?.id ?? '' };
      case 'url': return { type, url: '' };
      case 'macro': return { type, macro: config.macros[0]?.id ?? '' };
      case 'system': return { type, op };
      case 'clipboard': return { type, text: '' };
      case 'input.keys': return { type, keys: '' };
      case 'input.text': return { type, text: '' };
      case 'shortcut': return { type, name: '' };
      case 'page': return { type, page: another(profile().pages, page()) };
      case 'profile': return { type, profile: another(config.profiles, profile()) };
      case 'claude.new': {
        const project = config.projects[0]?.id;
        return { type, ...(project && { project }), mode: 'terminal' };
      }
      case 'claude.prompt': return { type, prompt: config.prompts[0]?.id ?? '' };
      case 'widget.usage': return { type, agent: 'claude' };
      case 'widget.script': return { type, script: '' };
      default: return { type };
    }
  }

  // Hold turns on by itself for a macro that runs a script and for a text that
  // presses Return.
  function autoHold(key) {
    const { type, macro, enter } = key.action;
    if (type === 'input.text' && enter) key.hold = true;
    if (type === 'macro' && macroById(macro)?.steps.some((s) => s.type === 'shell')) key.hold = true;
  }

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
      action = newAction(item.type, item.op);
    }
    if (isWidget(item.type)) label = WIDGETS[item.type];
    const key = {
      id: newId('k'), slot, ...sizeOf(item), label: short(label, 40), icon: { type: 'auto' }, hold: false, action,
    };
    autoHold(key);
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
        ? 'Add a project on the Macros page first' : 'Add a prompt on the Macros page first';
      render();
      return;
    }
    // A key that cannot be saved yet opens, so that its field can be filled.
    if (lacks(key)) selection = { type: 'key', id: key.id };
    change(() => put(on, key));
    render();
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
    change(() => {
      if (project) config.projects.push(project);
      if (made.macro) config.macros.push(made.macro);
      if (made.prompt) config.prompts.push(made.prompt);
      put(on, {
        id: newId('k'), slot: target, ...ONE, label: made.label, icon: { type: 'auto' }, hold: made.hold,
        action: made.action,
      });
    });
    selection = null;
    render();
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
      say();
      return;
    }
    change(() => Object.assign(key, { w, h }));
    render();
  }

  function removeKey(on, id) {
    // A draft is closed first. The key it was made from is still in the configuration.
    if (draft?.key.id === id) dropDraft();
    if (on.keys.some((k) => k.id === id)) change(() => { on.keys = on.keys.filter((k) => k.id !== id); });
    if (selection?.id === id) selection = null;
    render();
  }

  // --- Pages and profiles ---

  const emptyPage = () => ({ id: newId('pg'), name: 'New page', kind: 'keys', keys: [] });

  function addPage() {
    dropDraft();
    const owner = profile();
    if (owner.pages.length >= MAX_PAGES) return;
    const added = emptyPage();
    change(() => owner.pages.push(added));
    showPage(added.id);
  }

  function addProfile() {
    dropDraft();
    if (config.profiles.length >= MAX_PROFILES) return;
    const added = { id: newId('pf'), name: 'New profile', apps: [], pages: [emptyPage()] };
    change(() => config.profiles.push(added));
    profileId = added.id;
    pageId = null;
    select({ type: 'profile', id: added.id });
  }

  function movePage(by) {
    const { pages } = profile();
    const at = pages.indexOf(page());
    change(() => pages.splice(at + by, 0, ...pages.splice(at, 1)));
    inView = null;
    render();
  }

  // A page or profile that a key leads to stays until the key is gone.
  function refuse(user) {
    if (!user) return false;
    inUse = `Used by ${user.label || TYPES[user.action.type][0]}. Remove it there first.`;
    renderPanel();
    return true;
  }

  function deletePage() {
    const { pages } = profile();
    const doomed = page();
    const user = pages.filter((p) => p !== doomed).flatMap((p) => p.keys)
      .find((k) => k.action.type === 'page' && k.action.page === doomed.id);
    if (pages.length === 1 || refuse(user)) return;
    const at = pages.indexOf(doomed);
    change(() => pages.splice(at, 1));
    pageId = pages[Math.min(at, pages.length - 1)].id;
    select(null);
  }

  function deleteProfile() {
    const doomed = profile();
    const user = config.profiles.filter((p) => p !== doomed).flatMap((p) => p.pages)
      .flatMap((p) => p.keys)
      .find((k) => k.action.type === 'profile' && k.action.profile === doomed.id);
    if (config.profiles.length === 1 || refuse(user)) return;
    change(() => config.profiles.splice(config.profiles.indexOf(doomed), 1));
    profileId = null;
    pageId = null;
    select(null);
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

  function showPage(id) {
    pageId = id;
    select({ type: 'page', id });
  }

  // Drops a selection that is no longer on screen.
  function normalize() {
    profileId = profile().id;
    pageId = page().id;
    last = { profile: profileId, page: pageId };
    if (!selection) return;
    const { type, id } = selection;
    const there = (type === 'key' && (page().keys.some((k) => k.id === id)
      || (draft?.key.id === id && draft.page === pageId)))
      || (type === 'page' && id === pageId)
      || (type === 'profile' && id === profileId)
      || type === 'project'
      || type === 'templates'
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
    const list = config.profiles.map((p) => [p.id, p.name]);
    const mark = JSON.stringify(list);
    if (mark !== options) {
      options = mark;
      clear(picker).append(...list.map(([value, name]) => el('option', { value }, name)));
    }
    picker.value = profile().id;
    newProfile.disabled = config.profiles.length >= MAX_PROFILES;
    const { pages } = profile();
    // Tabs are reused, so that one under a dragged key stays in place.
    while (tabs.children.length > pages.length) tabs.lastChild.remove();
    while (tabs.children.length < pages.length) tabs.append(makeTab());
    const current = page().id;
    pages.forEach((p, i) => {
      const tab = tabs.children[i];
      tab.dataset.id = p.id;
      if (tab.firstChild.textContent !== p.name) tab.firstChild.textContent = p.name;
      if (tab.title !== p.name) tab.title = p.name;
      if (p.id === current) tab.setAttribute('aria-current', 'page');
      else tab.removeAttribute('aria-current');
    });
    newPage.disabled = pages.length >= MAX_PAGES;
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

  // The lines under the grid.
  // A save refused for the number of script keys stays said until one is saved.
  function say() {
    const text = removing ? 'Release to remove' : notice || (invalid?.message === TOO_MANY ? TOO_MANY : '');
    if (full.textContent !== text) full.textContent = text;
  }

  // The art of a key, as the phone gets it.
  function artOf(key) {
    const letters = () => ({ text: short(key.label, 2) });
    const app = (id) => {
      if (appById(id)) return { img: appById(id).icon };
      return apps ? letters() : {};
    };
    const of = (icon, auto) => {
      if (icon.type === 'symbol') return { symbol: icon.value };
      if (icon.type === 'text') return { text: icon.value };
      if (icon.type === 'app') return app(icon.value);
      return auto();
    };
    return of(key.icon, () => {
      const { action } = key;
      if (action.type === 'app') return app(action.app);
      if (action.type === 'system') return { symbol: SYSTEM[action.op]?.[1] };
      if (action.type === 'macro') {
        const macro = macroById(action.macro);
        const run = () => ({ symbol: 'run' });
        return macro ? of(macro.icon, run) : run();
      }
      if (action.type === 'input.keys') {
        const signs = shortcutPicture(action.keys);
        if (signs) return { text: signs };
      }
      return { symbol: TYPES[action.type]?.[1] };
    });
  }

  function drawArt(art) {
    if (art.img) return el('img', { src: art.img, alt: '', draggable: 'false' });
    if (art.symbol) return symbol(art.symbol);
    return el('b', {}, art.text);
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
    cell.addEventListener('click', () => {
      const key = keyAt(slot);
      select(key ? { type: 'key', id: key.id } : null);
    });
    cell.addEventListener('dragstart', (e) => {
      const key = keyAt(slot);
      // A draft cannot be moved.
      if (key && key !== draft?.key) {
        startDrag(e, { type: 'key', id: key.id, from: page().id, grab: grabbed });
      } else e.preventDefault();
    });
    return cell;
  }

  function renderGrid() {
    const keys = page().kind === 'keys';
    grid.hidden = !keys;
    sessions.hidden = keys;
    say();
    cells.forEach((cell, slot) => {
      const key = keyAt(slot);
      cell.hidden = !key && !!keyOver(slot); // a larger key covers it
      cell.style.gridArea = gridArea(areaOf(slot, key ?? ONE));
      if (key) Object.assign(cell.dataset, { w: key.w, h: key.h });
      else {
        delete cell.dataset.w;
        delete cell.dataset.h;
      }
      const selected = !!key && selection?.type === 'key' && selection.id === key.id;
      cell.toggleAttribute('data-key', !!key);
      cell.toggleAttribute('data-off', !!key && isOff(config, key));
      cell.toggleAttribute('data-selected', selected);
      if (selected) cell.setAttribute('aria-current', 'true');
      else cell.removeAttribute('aria-current');
      cell.setAttribute('aria-label', key ? key.label || TYPES[key.action.type]?.[0] : `Empty slot ${slot + 1}`);
      const view = key ? { art: artOf(key), label: key.label } : null;
      const mark = JSON.stringify(view);
      if (cell.dataset.view === mark) return;
      cell.dataset.view = mark;
      clear(cell);
      if (view) {
        cell.append(el('span', { class: 'art' }, drawArt(view.art)), el('span', { class: 'label' }, view.label));
      }
    });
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

  // A labelled control with room for the message of a refused save.
  function field(name, label, control) {
    control.id = `l-${name.replace('.', '-')}`;
    control.dataset.focus = name;
    const error = el('p', { class: 'error', role: 'alert' });
    fields.push({ name, error });
    return el('div', { class: 'field' }, el('label', { for: control.id }, label), control, error);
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
        say();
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
    say();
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

  // --- The panel of a key ---

  function newIcon(type, key) {
    const art = artOf(key);
    switch (type) {
      case 'app': return { type, value: key.action.app || apps?.[0]?.id || '' };
      case 'symbol': return { type, value: art.symbol ?? Object.keys(SYMBOLS)[0] };
      case 'text': return { type, value: short(key.label, 2) };
      default: return { type };
    }
  }

  const appList = () => (apps ?? []).map((a) => [a.id, a.name]);
  const named = (list) => list.map((item) => [item.id, item.name]);

  function symbolGrid(key) {
    const buttons = Object.keys(SYMBOLS).map((name) => el('button', {
      type: 'button',
      'aria-label': name,
      'aria-pressed': String(key.icon.value === name),
      'data-on': key.icon.value === name,
      'data-focus': `symbol:${name}`,
      onClick: () => {
        if (key.icon.value === name) return;
        change(() => { key.icon = { type: 'symbol', value: name }; });
        clearInvalid('icon');
        render();
      },
    }, symbol(name, 24)));
    return field('icon.value', 'Symbol',
      el('div', { class: 'l-symbols', role: 'group', 'aria-label': 'Symbol' }, buttons));
  }

  function iconFields(key) {
    const { icon } = key;
    const kind = selectField('icon', 'Icon', icon.type,
      [['auto', 'Automatic'], ['app', 'App'], ['symbol', 'Symbol'], ['text', 'Text']],
      (type) => { key.icon = newIcon(type, key); }, { rebuild: true });
    if (icon.type === 'app') {
      return [kind, selectField('icon.value', 'App', icon.value, appList(),
        (value) => { key.icon = { type: 'app', value }; })];
    }
    if (icon.type === 'symbol') return [kind, symbolGrid(key)];
    if (icon.type === 'text') {
      return [kind, textField('icon.value', 'Text', icon.value,
        (value) => { key.icon = { type: 'text', value }; }, { chars: 3 })];
    }
    return [kind];
  }

  // Says under a key that sends keys that it can't yet: the switch is off, or
  // macOS doesn't allow it. The second is read once for each panel.
  function paintUsable() {
    if (!usableLine) return;
    const key = selectedKey();
    const sends = !!key && sendsKeys(key.action);
    const { on } = config.settings.input;
    usableLine.hidden = !(sends && (!on || allowed === false));
    if (sends && on && !looked) {
      looked = true;
      lookUp();
    }
  }

  async function lookUp() {
    try {
      ({ allowed } = await api.get('/admin/input'));
    } catch {
      return; // nothing is said of what isn't known
    }
    if (alive) paintUsable();
  }

  function usable() {
    usableLine = el('p', { class: 'dim', hidden: true }, NOT_USABLE);
    return usableLine;
  }

  // A shortcut is chosen with four buttons and a field or a list, not recorded.
  function shortcutFields(key) {
    const { action } = key;
    const now = () => parseKeys(action.keys);
    const shown = () => {
      clearInvalid('action.keys');
      renderBar();
      renderGrid();
    };
    const buttons = MODIFIERS.map(([name, sign, spoken]) => {
      const held = now().mods.includes(name);
      const node = el('button', {
        type: 'button', 'aria-label': spoken, 'aria-pressed': String(held), 'data-on': held, 'data-focus': `mod:${name}`,
      }, sign);
      node.addEventListener('click', () => {
        const { mods, key: one } = now();
        const on = !mods.includes(name);
        change(() => { action.keys = joinKeys(on ? [...mods, name] : mods.filter((m) => m !== name), one); });
        node.toggleAttribute('data-on', on);
        node.setAttribute('aria-pressed', String(on));
        shown();
      });
      return node;
    });
    const start = now().key;
    const input = el('input', { type: 'text', autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false' });
    input.value = namedKey(start) ? '' : start;
    const list = el('select', { 'data-focus': 'action.keys.named' },
      el('option', { value: '' }), NAMED.map(([v, text]) => el('option', { value: v }, text)));
    list.value = namedKey(start) ? start : '';
    const step = `${selection.id} action.keys`;
    input.addEventListener('input', () => {
      // One character, in lower case as it is stored.
      const first = short(input.value, 1);
      const low = first.toLowerCase();
      const one = Array.from(low).length === 1 ? low : first;
      if (input.value !== one) input.value = one;
      const next = joinKeys(now().mods, one);
      if (next === action.keys) return;
      change(() => { action.keys = next; }, step);
      list.value = '';
      shown();
    });
    input.addEventListener('blur', () => { typing = null; });
    list.addEventListener('change', () => {
      change(() => { action.keys = joinKeys(now().mods, list.value); });
      input.value = '';
      shown();
    });
    const keyField = field('action.keys', 'Key', input);
    keyField.firstChild.id = 'l-key-label';
    list.setAttribute('aria-labelledby', 'l-key-label');
    const both = el('div', { class: 'l-key' });
    input.replaceWith(both);
    both.append(input, list);
    return [el('div', { class: 'l-symbols', role: 'group', 'aria-label': 'Modifiers' }, buttons), keyField];
  }

  function enterField(key) {
    const input = el('input', { type: 'checkbox', checked: !!key.action.enter, 'data-focus': 'action.enter' });
    input.addEventListener('change', () => {
      change(() => {
        if (input.checked) key.action.enter = true;
        else delete key.action.enter;
        autoHold(key);
      });
      clearInvalid('action.enter');
      clearInvalid('action.text'); // a line break may be allowed now
      render(); // "Hold to run" may have turned on
    });
    const error = el('p', { class: 'error', role: 'alert' });
    fields.push({ name: 'action.enter', error });
    return el('div', {}, el('label', { class: 'row' }, input, el('span', {}, 'Press Return at the end')), error);
  }

  function actionFields(key) {
    const { action } = key;
    const set = (name) => (value) => { action[name] = value; };
    // An optional field that is empty is left out.
    const setOptional = (name) => (value) => {
      if (value) action[name] = value;
      else delete action[name];
    };
    switch (action.type) {
      case 'app':
        return [selectField('action.app', 'App', action.app, appList(), set('app'))];
      case 'url':
        return [textField('action.url', 'Address', action.url ?? '', set('url'))];
      case 'macro':
        return [selectField('action.macro', 'Macro', action.macro, named(config.macros), (value) => {
          action.macro = value;
          autoHold(key);
        }, { rebuild: true })];
      case 'system':
        return [selectField('action.op', 'Control', action.op,
          Object.entries(SYSTEM).map(([op, [name]]) => [op, name]), (value) => {
            action.op = value;
            paintUsable(); // only a media key needs the permission
          }), usable()];
      case 'input.keys':
        return [
          ...shortcutFields(key),
          selectField('action.app', 'Only in', action.app === '*' ? '' : action.app ?? '',
            [['', 'Any app'], ...appList()], setOptional('app')),
          usable(),
        ];
      case 'input.text': {
        const text = textField('action.text', 'Text', action.text ?? '', set('text'), { multiline: true });
        text.append(el('p', { class: 'dim' }, PASSWORDS));
        return [
          text,
          enterField(key),
          selectField('action.app', 'Only in', action.app ?? '',
            [['', 'Choose where it may type'], ['*', 'Any app'], ...appList()], setOptional('app')),
          usable(),
        ];
      }
      case 'clipboard':
        return [textField('action.text', 'Text', action.text ?? '', set('text'), { multiline: true })];
      case 'shortcut':
        return [textField('action.name', 'Shortcut name', action.name ?? '', set('name'))];
      case 'page':
        return [selectField('action.page', 'Page', action.page, named(profile().pages), set('page'))];
      case 'profile':
        return [selectField('action.profile', 'Profile', action.profile, named(config.profiles), set('profile'))];
      case 'claude.new':
        return [
          selectField('action.project', 'Project', action.project, named(config.projects), setOptional('project')),
          textField('action.prompt', 'Prompt', action.prompt ?? '', setOptional('prompt'),
            { multiline: true, max: 5000 }),
          selectField('action.mode', 'Open in', action.mode ?? 'terminal',
            [['terminal', 'Terminal'], ['background', 'Background']], set('mode')),
        ];
      case 'claude.prompt':
        return [selectField('action.prompt', 'Prompt', action.prompt, named(config.prompts), set('prompt'))];
      case 'widget.git':
        return [selectField('action.project', 'Project', action.project ?? '',
          [['', 'Whichever needs you first'], ...named(config.projects)], setOptional('project'))];
      case 'widget.usage':
        return [selectField('action.agent', 'Agent', action.agent, AGENTS, (value) => {
          action.agent = value;
          key.label = `${new Map(AGENTS).get(value)} limits`;
        })];
      case 'widget.script':
        return scriptFields(key);
      default:
        return [];
    }
  }

  // The command of a script key, where and how often it runs, and its test.
  function scriptFields(key) {
    const { action } = key;
    const input = el('textarea', {
      rows: 6, maxlength: 10000, class: 'l-command', spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off',
    });
    input.value = action.script ?? '';
    const step = `${selection.id} action.script`;
    input.addEventListener('input', () => {
      change(() => { action.script = input.value; }, step);
      clearInvalid('action.script');
      renderGrid();
    });
    input.addEventListener('blur', () => { typing = null; });
    const command = field('action.script', 'Command', input);
    command.append(el('p', { class: 'dim' }, PRINTS));
    const folder = selectField('action.project', 'Folder', action.project ?? '',
      [['', 'Home folder'], ...named(config.projects)], (value) => {
        if (value) action.project = value;
        else delete action.project;
      });
    const runs = selectField('action.every', 'Runs', String(action.every ?? ''), RUNS, (value) => {
      if (value) action.every = Number(value);
      else delete action.every;
    });
    runs.append(el('p', { class: 'dim' }, WHEN));
    // What is switched off is not tried.
    if (key.off) return [command, folder, runs];
    if (tester?.id !== key.id) {
      tester?.destroy();
      tester = scriptTest({ api, key: selectedKey, look: () => config.settings.look });
    }
    return [command, folder, runs, tester.node];
  }

  // What stands above the fields of a key that is switched off, by its own
  // switch, by its macro's or prompt's, or both.
  function offBlocks(key) {
    const { type, macro, prompt } = key.action;
    let its = null;
    if (type === 'macro' && macroById(macro)?.off) its = ['macro', macro];
    else if (type === 'claude.prompt' && config.prompts.find((p) => p.id === prompt)?.off) its = ['prompt', prompt];
    return [
      key.off && offBlock('Switched off', 'look', () => showOff(key.id)),
      its && offBlock(`Its ${its[0]} is switched off`, 'look-its', () => showOff(its[1])),
    ].filter(Boolean);
  }

  function holdField(key) {
    const input = toggle({ id: 'l-hold', checked: key.hold, 'data-focus': 'hold' });
    input.addEventListener('change', () => {
      change(() => { key.hold = input.checked; });
      clearInvalid('hold');
    });
    const error = el('p', { class: 'error', role: 'alert' });
    fields.push({ name: 'hold', error });
    return el('div', {}, el('div', { class: 'line' }, input, el('label', { for: input.id }, 'Hold to run')), error);
  }

  // Four buttons, each with a picture of the size. The section's title names them.
  function sizeField(key) {
    const list = key.action.type === 'slider.volume' ? SIZES.filter(([v]) => v.endsWith('2')) : SIZES;
    const error = el('p', { class: 'error', role: 'alert' });
    fields.push({ name: 'size', error });
    const buttons = list.map(([v, text]) => {
      const [w, h] = v.split('x').map(Number);
      const sign = `${w} × ${h}`;
      return el('button', {
        type: 'button',
        'aria-label': `${sign}, ${text}`,
        'aria-pressed': String(key.w === w && key.h === h),
        'data-focus': `size:${v}`,
        onClick: () => {
          if (w === key.w && h === key.h) return;
          const why = unfit(key, w, h);
          if (why) {
            error.textContent = why;
            return;
          }
          change(() => Object.assign(key, { w, h }));
          clearInvalid('size');
          render();
        },
      }, el('i', { 'data-w': w, 'data-h': h }), sign);
    });
    return [el('div', { class: 'sizes', role: 'group', 'aria-labelledby': 'l-size-title' }, buttons), error];
  }

  // False for an action that has nothing to choose from yet.
  function hasChoice(type, key) {
    // A slider is offered where the key is two high or could be.
    if (type === 'slider.volume') return key.h === 2 || !unfit(key, key.w, 2);
    if (type === 'macro') return config.macros.length > 0;
    if (type === 'claude.new') return config.projects.length > 0;
    if (type === 'claude.prompt') return config.prompts.length > 0;
    return true;
  }

  // A section of the panel, if anything is in it.
  const part = (title, ...kids) => {
    const made = kids.flat().filter(Boolean);
    return made.length ? sect(title, made) : null;
  };

  function keyPanel(key) {
    const widget = isWidget(key.action.type); // it has no icon to choose and nothing to hold
    const labelled = !['widget.git', 'widget.clock', 'widget.usage'].includes(key.action.type);
    const off = part(null, offBlocks(key));
    const looks = part(null,
      labelled && textField('label', 'Label', key.label, (value) => { key.label = value; }, { max: 40 }),
      !widget && iconFields(key));
    const does = part('What it does',
      selectField('action.type', 'Action', key.action.type,
        Object.entries(TYPES).filter(([type]) => type === key.action.type || hasChoice(type, key))
          .map(([type, [name]]) => [type, name]),
        (type) => {
          key.action = newAction(type);
          if (isWidget(type)) {
            Object.assign(key, { label: WIDGETS[type], icon: { type: 'auto' }, hold: false });
            if (type === 'slider.volume') key.h = 2;
          }
          autoHold(key);
        }, {
          rebuild: true,
          cleared: 'action',
          refuse: (type) => type === 'widget.script' && noScript(key) && TOO_MANY,
        }),
      actionFields(key));
    // A tap on a script key runs a command, so it can ask for a hold.
    const held = part('How it is pressed', (!widget || key.action.type === 'widget.script') && holdField(key));
    const size = part('Size', sizeField(key));
    size.firstChild.id = 'l-size-title';
    return {
      title: keyName(key),
      body: [off, looks, does, held, size],
      foot: [button('remove', 'Remove key', () => removeKey(page(), key.id), { class: 'btn end', 'data-danger': true })],
    };
  }

  // --- The panels of a page and of a profile ---

  function pagePanel() {
    const { pages } = profile();
    const current = page();
    const at = pages.indexOf(current);
    return {
      title: current.name,
      kind: 'page',
      body: [
        part(null, textField('name', 'Name', current.name, (value) => { current.name = value; }, { max: 40 })),
        part('Where it sits', el('div', { class: 'row' },
          button('left', 'Move left', () => movePage(-1), { disabled: at === 0 }),
          button('right', 'Move right', () => movePage(1), { disabled: at === pages.length - 1 }))),
      ],
      foot: [button('delete', 'Delete page', deletePage,
        { class: 'btn end', 'data-danger': true, disabled: pages.length === 1 })],
    };
  }

  function profilePanel() {
    const current = profile();
    const listed = [
      ...appList(),
      ...current.apps.filter((id) => !appById(id)).map((id) => [id, id]),
    ];
    const rows = listed.map(([id, name]) => {
      const input = el('input', { type: 'checkbox', checked: current.apps.includes(id), 'data-focus': `app:${id}` });
      input.addEventListener('change', () => {
        change(() => {
          current.apps = input.checked ? [...current.apps, id] : current.apps.filter((a) => a !== id);
        });
        clearInvalid('apps');
      });
      return el('li', {}, el('label', { class: 'row' }, input, el('span', {}, name)));
    });
    const error = el('p', { class: 'error', role: 'alert' });
    fields.push({ name: 'apps', error });
    return {
      title: current.name,
      kind: 'profile',
      body: [
        part(null, textField('name', 'Name', current.name, (value) => { current.name = value; }, { max: 40 })),
        part('When these apps are in front',
          el('ul', { class: 'list l-apps' }, rows),
          el('p', { class: 'error', role: 'alert' }, appsError),
          error),
      ],
      foot: [button('delete', 'Delete profile', deleteProfile,
        { class: 'btn end', 'data-danger': true, disabled: config.profiles.length === 1 })],
    };
  }

  // --- The library ---

  function entry(item, name, picture, note) {
    return el('li', {}, el('button', {
      type: 'button',
      class: 'item l-item',
      draggable: 'true',
      title: note || undefined,
      'data-focus': `${item.kind}:${item.id ?? item.name}`,
      onClick: () => place(item, null),
      onDragstart: (e) => startDrag(e, { type: 'item', item }),
    }, el('span', { class: 'glyph' }, picture), el('span', {}, name)));
  }

  const group = (title, count, ...rest) => el('div', { class: 'group' }, el('h3', {}, title, count), ...rest);
  // A group whose entries have a symbol before their name.
  const listOf = (title, entries) => group(title, el('span', {}, entries.length), el('ul', {}, entries));
  const mini = (name) => symbol(name, 13);
  const actionEntry = (item) => entry(item, item.name,
    mini(item.type === 'system' ? SYSTEM[item.op][1] : TYPES[item.type][1]));

  // Only when what they list has changed, so that the scroll place and the focus stay.
  function renderShelf() {
    const mark = JSON.stringify([apps, appsError, config.macros.map((m) => [m.id, m.name])]);
    if (mark === listed) return;
    listed = mark;
    const top = groups.scrollTop;
    const focused = groups.contains(document.activeElement) ? document.activeElement.dataset.focus : null;
    fill();
    groups.replaceChildren(
      group('Apps', foundCount, found, el('p', { class: 'error', role: 'alert' }, appsError)),
      listOf('Actions', ACTIONS.map(actionEntry)),
      listOf('Widgets', WIDGET_ITEMS.map(actionEntry)),
      listOf('Macros', config.macros.map((m) => entry({ kind: 'macro', id: m.id }, m.name, mini('run')))),
      listOf('Starters', STARTERS.map((s) => entry({ kind: 'starter', id: s.id }, s.name,
        mini(s.icon ?? 'terminal'), s.note))));
    groups.scrollTop = top;
    if (focused) groups.querySelector(`[data-focus="${CSS.escape(focused)}"]`)?.focus({ preventScroll: true });
  }

  // Asks which project a starter works in, or for the folder of the first one.
  function projectForm() {
    const asked = selection;
    const starter = STARTERS.find((s) => s.id === asked.starter);
    const panelOf = (form) => ({ title: starter.name, kind: 'starter', body: [part(null, form)] });
    const add = el('button', { type: 'submit', class: 'btn', 'data-main': true, 'data-focus': 'add' }, 'Add');
    const buttons = el('div', { class: 'row' }, add, button('cancel', 'Cancel', () => select(null)));
    const formOf = (...kids) => el('form', { class: 'l-form', novalidate: true }, ...kids, buttons);
    if (config.projects.length) {
      const list = el('select', { 'data-local': true },
        config.projects.map((p) => el('option', { value: p.id }, p.name)));
      list.value = asked.project;
      list.addEventListener('change', () => { asked.project = list.value; });
      const form = formOf(field('project', 'Project', list));
      form.addEventListener('submit', (e) => {
        e.preventDefault();
        addStarter(starter, asked.slot, asked.project);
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
    const [nameError, folderError] = fields.slice(-2).map((f) => f.error);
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
      if (!alive || selection !== asked) return;
      add.disabled = false;
      if (!info.exists || !info.dir) {
        folderError.textContent = 'Folder not found';
        return;
      }
      addStarter(starter, asked.slot, project.id, project);
    });
    return panelOf(form);
  }

  // The test of a key that is left goes, and a run under way with it.
  function dropTest() {
    const key = selectedKey();
    if (key?.id === tester?.id && key?.action.type === 'widget.script' && !key.off) return;
    tester?.destroy();
    tester = null;
  }

  function renderPanel() {
    normalize();
    dropTest();
    const { type, id, starter } = chosen();
    const view = `${type} ${id ?? starter}`;
    const same = view === shown;
    const scroll = same ? [inner.scrollTop, inner.querySelector('.l-apps')?.scrollTop ?? 0] : [0, 0];
    // Only within one panel: after "Delete page" the button of the next page
    // must not have the focus.
    const focused = same && panel.contains(document.activeElement) ? document.activeElement.dataset.focus : null;
    fields = [];
    gates = [];
    usableLine = null;
    if (!same) looked = false;
    other = el('p', { class: 'error', role: 'alert' });
    const build = {
      key: () => keyPanel(selectedKey()),
      page: pagePanel,
      profile: profilePanel,
      project: projectForm,
      templates: () => {
        selection.view.refresh();
        return { title: 'Templates', body: [selection.view.node] };
      },
      off: () => ({ title: 'Switched off', body: offPanel() }),
    };
    const made = build[type]();
    heading.textContent = made.title;
    kind.textContent = made.kind ?? '';
    kind.hidden = !made.kind;
    close.hidden = !selection;
    box.toggleAttribute('data-chosen', !!selection);
    inner.replaceChildren(...made.body.filter(Boolean), el('div', { class: 'sect' }, other));
    foot.replaceChildren(...made.foot ?? []);
    foot.hidden = !made.foot;
    shown = view;
    tester?.paint();
    paintUsable();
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
    renderShelf();
    renderPanel();
    // The focus ring follows the selected key.
    const key = selectedKey();
    if (key && onGrid) cells[key.slot].focus();
  }

  // --- Drag and drop ---

  function startDrag(e, payload) {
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
    removing = false;
    inView = null; // the next render brings the current tab into view
    say();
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
    const { area, spot } = aim(e);
    showFrame(area, !!spot);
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
  }

  // A dragged key moves to a tab's page, or is removed on the panel and in the
  // free space around the grid. The grid handles its own drops.
  const elementOf = (node) => (node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement);
  const tabAt = (node) => elementOf(node)?.closest('.l-tab');
  const removes = (node) => box.contains(node) && !board.contains(node)
    && !elementOf(node).closest('.l-bar');

  function onDragover(e) {
    if (drag?.type !== 'key') return;
    const tab = tabAt(e.target);
    if (!tab) leaveTab();
    removing = removes(e.target);
    say();
    if (!tab && !removing) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
  }

  // The drag has left the window.
  function onDragleave(e) {
    if (e.relatedTarget) return;
    removing = false;
    say();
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
    const key = source?.keys.find((k) => k.id === id);
    if (key && !tab) {
      removeKey(source, id);
      return;
    }
    const to = profile().pages.find((p) => p.id === tab?.dataset.id);
    if (key && to && to !== source) {
      const slot = freeSlot(to, key);
      if (to.kind !== 'keys') notice = 'That page fills itself';
      else if (slot === null) {
        notice = key.w * key.h > 1 ? 'No room for this size on that page' : 'That page is full';
      } else change(() => moveKey(source, key, to, slot));
    }
    render();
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
    if (command) return;
    if (e.key === 'Escape') {
      if (control?.type === 'search' && control.value) return;
      const key = selectedKey();
      const inPanel = panel.contains(document.activeElement);
      select(null);
      if (key && inPanel) cells[key.slot].focus();
      return;
    }
    const cell = e.target.closest?.('.cell');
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
      if (key !== draft?.key) dropDraft();
      removeKey(page(), key.id);
    } else if (e.key === 'Enter' && cell) {
      e.preventDefault();
      select(key ? { type: 'key', id: key.id } : null);
      // Into the key's first field; from an empty place to what can be added.
      (key ? inner.querySelector('input, select, textarea') : search)?.focus();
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

  picker.addEventListener('change', () => {
    profileId = picker.value;
    pageId = null;
    select({ type: 'profile', id: profileId });
  });
  // Clicking the profile's name shows its panel.
  const nameClicked = () => select({ type: 'profile', id: profile().id });
  picker.addEventListener('mousedown', nameClicked);
  picker.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') nameClicked();
  });

  const listeners = {
    keydown: onKeydown,
    dragover: onDragover,
    dragleave: onDragleave,
    drop: onDrop,
    dragend: onDragend,
    'deck:invalid': onInvalid,
  };
  for (const [type, fn] of Object.entries(listeners)) document.addEventListener(type, fn);

  tools.append(pick, newProfile, templates);
  root.append(box);
  render();
  const asked = takeWanted();
  if (asked) showOff(asked);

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
      endSizing();
      render();
    },
    destroy() {
      dropDraft();
      alive = false;
      panelSize.disconnect();
      tester?.destroy();
      clearTimeout(waiting);
      leaveTab();
      for (const [type, fn] of Object.entries(listeners)) document.removeEventListener(type, fn);
      box.remove();
    },
  };
}
