// The Shared view: the projects and stored prompts that macros and keys use, and
// the reasons for a denial. A list at the left, the chosen one in the middle,
// and who uses it at the right.

import { el, newId } from '/s/shared/dom.js';
import { icon } from './icons.js';
import {
  iconButton, card, note, tile, empty, twoLines, drawer, said, count, limit, search, fold, marked,
} from './parts.js';
import { openAt, takeAsked } from './open.js';
import { offBlock } from './templates.js';
import { KEY_NAMES } from './macros.js';
import { short } from './kinds.js';

const MAX_REASONS = 12;
const MAX_UNDO = 50;
const MAX_REASON = 200; // letters
const MAX_NAME = 40;
const PATH_DELAY = 600; // ms after the last letter of a folder
const HEARD_DELAY = 500; // ms after the last letter of a search
const LOST_DELAY = 100; // ms for a screen reader to find the message's place
const CHOOSE_LIMIT = 5 * 60_000; // ms for choosing a folder; the program gives up after as long

const FULL = `${MAX_REASONS} reasons is the most. Delete one to add another.`;
const NOT_SAVED = "It wasn't filled in, so it isn't saved.";

const EXAMPLES = [
  'Explain first what this does and why.',
  'Find a way that changes fewer files.',
  "Don't install anything new.",
];

// The fields without which a new project, prompt or reason is not saved.
const NEEDED = { projects: ['name', 'path'], prompts: ['name', 'text'], reasons: ['text'] };
const lacks = (item, names) => names.some((name) => !item[name]);
// What a search looks in.
const SEARCHED = { projects: ['name', 'path'], prompts: ['name', 'text'], reasons: ['text'] };

// The three kinds, in the order of the list.
const KINDS = {
  projects: {
    title: 'Projects', one: 'project', kind: 'Project', none: 'No project yet', add: 'New project', first: 'name',
    mark: () => tile('shared'), make: () => ({ id: newId('pj'), name: 'New project', path: '' }),
  },
  prompts: {
    title: 'Prompts', one: 'prompt', kind: 'Prompt', none: 'No prompt yet', add: 'New prompt', first: 'name',
    mark: () => tile('type'), make: () => ({ id: newId('pr'), name: 'New prompt', text: '' }),
  },
  reasons: {
    title: 'Reasons for denying', one: 'reason', kind: 'Reason', none: 'No reason yet', add: 'New reason', first: 'text',
    mark: () => tile('x'), make: () => ({ id: newId('rs'), text: '' }),
  },
};
const LISTS = Object.keys(KINDS);

const firstLine = (text) => String(text ?? '').split('\n')[0];

// Numbers for the things on screen. One keeps its number through undo.
const uids = new WeakMap();
let lastUid = 0;
function uid(item) {
  if (!uids.has(item)) uids.set(item, ++lastUid);
  return uids.get(item);
}

let last = null; // ID of the chosen one; it outlives the page
let lost = false; // the page was left with a new item that nobody was told about
let unable = false; // the program has no window for choosing a folder here

export function mount(root, { api, config: given, save }) {
  const config = given;
  const asked = takeAsked('shared');
  let alive = true;
  let chosen = asked?.item ?? last;
  let past = [];
  let future = [];
  let typing = null; // the field whose typing is the newest undo step
  let invalid = null; // {id, field, message} of the last refused save
  let revealed = ''; // the refusal whose field was last brought into view
  let dragged = null; // ID of the reason being dragged
  let folder = {}; // {id, path} of the project whose folder was asked about
  let timer = 0;
  let sent; // the items of the last save, in its order
  const fresh = new Set(); // numbers of items added since the page was opened
  const told = new Set(); // numbers of the new items said not to be saved
  let open = null; // {list, n}: the one shown last
  let wanted = ''; // what is searched
  let soon = 0; // until the number found is read out
  let late = 0; // until the message of a lost item is shown
  let byKey = false; // the last thing pressed was Tab
  let choosing = null; // ends the request, while the window for a folder is open
  let unchosen = null; // {id, message}: why no folder was chosen for that project

  // The three parts are built once; render() fills them.
  const listScroll = el('div', { class: 'scroll' });
  const close = iconButton('close', 'Close', () => shelf.close());
  close.classList.add('for-narrow');
  const total = el('span', { class: 'tag' });
  const finder = search({
    label: 'Search shared',
    onInput: (value) => {
      wanted = value;
      renderList();
      listScroll.scrollTop = 0;
      announce();
    },
    onDown: () => listScroll.querySelector('li button')?.focus(),
  });
  const field = finder.querySelector('input');
  field.dataset.focus = 'search';
  const heard = el('p', { class: 's-heard', role: 'status' });
  const side = el('aside', { class: 'panel s-list', 'aria-label': 'Shared' },
    el('header', {}, el('h2', {}, 'Shared'), el('div', { class: 'right' }, total, close)),
    el('div', { class: 'sect' }, finder, heard),
    listScroll,
    el('div', { class: 'foot' }, el('p', { class: 'hint' },
      'A reason is offered when you deny a request on the phone. The agent gets it and goes on.')));
  const picker = el('button', {
    type: 'button', class: 'btn for-narrow m-pick', 'data-focus': 'picker', 'data-after-undo': true,
    onClick: () => shelf.open(),
  });
  const bar = el('div', { class: 'bar' });
  const flow = el('div', { class: 's-flow' });
  const flowScroll = el('div', { class: 's-scroll' }, flow);
  const toast = said();
  // The class of the macro editor brings the bar.
  const editor = el('section', { class: 'm-editor s-editor' }, bar, flowScroll, toast.node);
  const usedCount = el('span', { class: 'tag' });
  const usedScroll = el('div', { class: 'scroll' });
  const usedHint = el('p', { class: 'hint' });
  const usedFoot = el('div', { class: 'foot' }, usedHint);
  const used = el('aside', { class: 'panel p-side', 'aria-label': 'Used by' },
    el('header', {}, el('h2', {}, 'Used by'), usedCount), usedScroll, usedFoot);
  const box = el('div', { class: 'work shared' }, side, editor, used);
  const found = el('p', { class: 's-found', role: 'status' });
  const chooseError = el('p', { class: 'error', role: 'alert' });
  const undo = iconButton('undo', 'Undo', () => travel(past, future), {
    'data-focus': 'undo', 'data-after-undo': true,
  });
  const redo = iconButton('redo', 'Redo', () => travel(future, past), { 'data-focus': 'redo' });
  const shelf = drawer(side, { name: 'Shared', opener: picker, kind: 'list' });

  // Not disabled, so that the focus stays on them.
  function paintUndo() {
    undo.setAttribute('aria-disabled', String(!past.length));
    redo.setAttribute('aria-disabled', String(!future.length));
  }

  // --- The configuration ---

  // The one in the middle: the chosen one, else the first there is.
  function shown() {
    for (const list of LISTS) {
      const item = config[list].find((i) => i.id === chosen);
      if (item) return { list, item };
    }
    const list = LISTS.find((name) => config[name].length);
    return list ? { list, item: config[list][0] } : null;
  }

  // A key by its label or its kind; one with neither is "Key", told apart by
  // its place.
  const keyName = (key) => key.label || KEY_NAMES[key.action.type] || 'Key';
  const placeOf = ({ page, profile }) => `on the page ${page.name}${config.profiles.length > 1 ? `, ${profile.name}` : ''}`;

  // What still needs the item: the first macro or key that uses it, or nothing.
  function userOf(list, item) {
    if (list === 'reasons') return undefined; // only the phone's requests offer them
    const { macros, hits } = users(list, item);
    if (macros.length) return macros[0].macro.name;
    return hits.length ? `${keyName(hits[0].key)} ${placeOf(hits[0])}` : undefined;
  }

  // The macros and keys that use the item.
  function users(list, item) {
    const macros = list !== 'projects' ? [] : config.macros.flatMap((macro) => {
      if (macro.project === item.id) return [{ macro, how: 'its project' }];
      const steps = macro.steps.filter((s) => s.project === item.id).length;
      if (!steps) return [];
      return [{ macro, how: steps === 1 ? '1 step names it' : `${steps} steps name it` }];
    });
    const uses = ({ action }) => (list === 'projects'
      ? action.project === item.id : action.type === 'claude.prompt' && action.prompt === item.id);
    const hits = config.profiles.flatMap((profile) => profile.pages.flatMap((page) => page.keys.filter(uses)
      .map((key) => ({ key, page, profile }))));
    return { macros, hits };
  }

  // --- Items that are not filled in ---

  // A new one stays on screen, but is not saved yet.
  const heldItem = (list, item) => fresh.has(uid(item)) && lacks(item, NEEDED[list])
    && userOf(list, item) === undefined;

  // Saves everything but the new items that are not filled in yet.
  function publish() {
    const keep = (list) => config[list].filter((item) => !heldItem(list, item));
    sent = { projects: keep('projects'), prompts: keep('prompts'), reasons: keep('reasons') };
    save({ ...config, ...sent });
  }

  // --- Undo ---

  const snapshot = () => ({
    data: structuredClone({ projects: config.projects, prompts: config.prompts, reasons: config.reasons }),
    items: [...config.projects, ...config.prompts, ...config.reasons].map(uid),
  });

  // Every change goes through here. Typing in one field is one step until blur.
  function change(apply, step = null) {
    if (!step || step !== typing) {
      past.push(snapshot());
      if (past.length > MAX_UNDO) past.shift();
      future = [];
    }
    typing = step;
    toast.hush(); // its "Undo" would no longer take back what it says
    apply();
    // The server judges the whole configuration again, so old marks go.
    invalid = null;
    unchosen = null;
    chooseError.textContent = '';
    publish();
    paintUndo();
  }

  function travel(from, to) {
    if (!from.length) return;
    to.push(snapshot());
    const { data, items } = from.pop();
    [...data.projects, ...data.prompts, ...data.reasons].forEach((item, i) => uids.set(item, items[i]));
    Object.assign(config, data);
    typing = null;
    invalid = null;
    toast.hush();
    publish();
    render();
    paintUndo();
  }

  // --- Refused saves ---

  function markInvalid() {
    const nodes = [...box.querySelectorAll('[data-mark]')];
    for (const node of nodes) node.textContent = '';
    if (!invalid) return;
    const marked = (field) => nodes.find((n) => n.dataset.mark === `${invalid.id}:${field}`);
    const node = marked(invalid.field) ?? marked('*');
    if (node) node.textContent = invalid.message;
  }

  // Marks the field that the server refused. An item that is out of sight is
  // chosen once.
  function onInvalid({ detail: { path, message } }) {
    const match = /^(projects|prompts|reasons)\[(\d+)\](?:\.(\w+))?/.exec(path);
    // The reasons can be refused as a whole list too.
    if (!match && path !== 'reasons') return;
    const [, list = path, i, field = ''] = match ?? [];
    // The indexes count what was sent, which leaves out the items that are held.
    const item = match ? (sent ?? config)[list][i] : config.reasons[0];
    if (match && !item) return;
    invalid = { id: match ? uid(item) : 'list', field, message };
    const now = shown();
    const inSight = match ? now?.item === item : now?.list === list;
    if (revealed !== `${path} ${message}` && item && !inSight) {
      chosen = item.id;
      render();
    } else {
      markInvalid();
    }
    revealed = `${path} ${message}`;
  }

  // --- The folder of a project ---

  async function askFolder() {
    const wanted = folder;
    let info;
    try {
      info = await api.get(`/admin/path?p=${encodeURIComponent(wanted.path)}`);
    } catch {
      return; // it says nothing, and saving goes on as before
    }
    if (!alive || folder !== wanted) return;
    let state = ['check', 'Found.'];
    if (!info.exists) state = ['warn', "This folder isn't there."];
    else if (!info.dir) state = ['warn', 'This is a file, not a folder.'];
    found.className = `s-found ${state[0]}`;
    found.replaceChildren(icon(state[0]), state[1]);
  }

  // Asks when a project is shown, and a while after its folder has changed.
  function watchFolder() {
    const now = shown();
    const project = now?.list === 'projects' ? now.item : null;
    if (project?.id === folder.id && project?.path === folder.path) return;
    const typed = project && project.id === folder.id;
    clearTimeout(timer);
    folder = { id: project?.id, path: project?.path };
    found.replaceChildren();
    if (!folder.path) return;
    if (typed) timer = setTimeout(askFolder, PATH_DELAY);
    else askFolder();
  }

  // --- Choosing the folder ---

  // The Folder field with "Choose" beside it.
  function picking(project, control) {
    if (unable) return control;
    return el('div', { class: 's-pick' }, control, el('button', {
      type: 'button',
      class: 'btn',
      'data-focus': `${uid(project)}.choose`,
      'aria-describedby': `${control.id}-label`,
      // Not disabled, so that the focus stays on it.
      'aria-disabled': choosing ? 'true' : null,
      onClick: () => chooseFolder(project.id),
    }, choosing ? 'Choosing' : 'Choose'));
  }

  // The program shows the computer's own window and answers when it is closed.
  async function chooseFolder(id) {
    if (choosing) return;
    const left = new AbortController();
    choosing = left;
    unchosen = null;
    render();
    const late = setTimeout(() => left.abort(), CHOOSE_LIMIT);
    let path = ''; // stays empty if the person gives up
    try {
      ({ path } = await api.post('/admin/choose', undefined, left.signal));
    } catch (err) {
      // A request that was ended here is given up too.
      if (!left.signal.aborted) {
        unchosen = { id, message: err.message };
        unable = err.code === 'unsupported';
      }
    }
    clearTimeout(late);
    if (!alive) return;
    choosing = null;
    // It may have been deleted meanwhile, or undo may have replaced it.
    const project = config.projects.find((p) => p.id === id);
    if (path && project && project.path !== path) change(() => { project.path = path; });
    render();
    // The button that had the focus is gone: its field has it instead.
    if (unable && project && document.activeElement === document.body) {
      flow.querySelector(`[data-focus="${uid(project)}.path"]`)?.focus();
    }
  }

  // --- The search ---

  const sought = () => fold(wanted.trim());
  const matches = (list) => (item) => SEARCHED[list].some((name) => fold(item[name] ?? '').includes(sought()));
  // The line that has the hit, else the first.
  const lineOf = (text) => String(text ?? '').split('\n').find((l) => fold(l).includes(sought())) ?? firstLine(text);

  function clearSearch() {
    if (!field.value) return;
    field.value = '';
    field.dispatchEvent(new Event('input'));
  }

  // The number found, once the typing rests.
  function announce() {
    clearTimeout(soon);
    heard.textContent = '';
    if (!sought()) return;
    soon = setTimeout(() => {
      const n = listScroll.querySelectorAll('li').length;
      heard.textContent = n ? `${n} found` : 'Nothing found';
    }, HEARD_DELAY);
  }

  // --- What can be done ---

  function pick(id) {
    chosen = id;
    typing = null;
    unchosen = null;
    shelf.close();
    render();
    flowScroll.scrollTop = 0;
  }

  // The entry of an item, or the picker where the list is out of sight.
  // A search may leave it out of the list; then the search field has the focus.
  function focusList(selector) {
    const node = listScroll.querySelector(selector) ?? field;
    if (node.checkVisibility()) node.focus();
    else picker.focus();
  }

  function focusFirst(list, item) {
    const node = flow.querySelector(`[data-focus="${uid(item)}.${KINDS[list].first}"]`);
    node?.select();
    node?.scrollIntoView({ block: 'nearest' });
  }

  function add(list) {
    if (list === 'reasons' && config.reasons.length >= MAX_REASONS) return;
    const item = KINDS[list].make();
    fresh.add(uid(item));
    change(() => config[list].push(item));
    chosen = item.id;
    clearSearch();
    shelf.close();
    render();
    flowScroll.scrollTop = 0;
    focusFirst(list, item);
  }

  // A copy stands after the one it is made from. One that is off stays off.
  function duplicate(list, item) {
    const copy = {
      ...structuredClone(item), id: KINDS[list].make().id, name: `${short(item.name, MAX_NAME - 2)} 2`,
    };
    fresh.add(uid(copy));
    change(() => config[list].splice(config[list].indexOf(item) + 1, 0, copy));
    chosen = copy.id;
    clearSearch();
    render();
    flowScroll.scrollTop = 0;
    focusFirst(list, copy);
  }

  function addExamples() {
    const added = EXAMPLES.map((text) => ({ id: newId('rs'), text }));
    change(() => config.reasons.push(...added));
    chosen = added[0].id;
    render();
    focusList(`[data-id="${CSS.escape(chosen)}"]`);
  }

  function remove(list, item) {
    if (userOf(list, item) !== undefined) return;
    const at = config[list].indexOf(item);
    change(() => config[list].splice(at, 1));
    const next = config[list][Math.min(at, config[list].length - 1)];
    chosen = next?.id ?? null;
    render();
    focusList(next ? `[data-id="${CSS.escape(next.id)}"]` : `[data-focus="new-${list}"]`);
    sayDeleted(list, item);
  }

  function sayDeleted(list, item) {
    const { one } = KINDS[list];
    let text = `Deleted a ${one}.`;
    if (list !== 'reasons' && item.name) text = [`Deleted the ${one} `, el('span', {}, item.name), '.'];
    toast.say(text, () => {
      chosen = item.id;
      open = null; // the one beside it was not left by the person
      travel(past, future);
    });
  }

  // Says once that a new item which was left isn't saved.
  function sayLeft() {
    const was = open;
    const now = shown();
    open = now && { list: now.list, n: uid(now.item) };
    if (!was || was.n === open?.n || told.has(was.n)) return;
    const item = config[was.list].find((i) => uid(i) === was.n);
    if (!item || !heldItem(was.list, item)) return;
    told.add(was.n);
    toast.say(NOT_SAVED);
  }

  function move(from, to) {
    const { reasons } = config;
    if (from < 0 || to < 0 || to >= reasons.length || from === to) return;
    change(() => config.reasons.splice(to, 0, ...config.reasons.splice(from, 1)));
    render();
  }

  function markDrop(target) {
    for (const node of box.querySelectorAll('[data-reason]')) node.toggleAttribute('data-drop', node === target);
  }

  // A reason is dragged to another one's place.
  function sortable(node, reason) {
    node.setAttribute('draggable', 'true');
    node.setAttribute('data-reason', reason.id);
    node.addEventListener('dragstart', (e) => {
      dragged = reason.id;
      // Some browsers start no drag without data.
      e.dataTransfer.setData('text/plain', '');
      e.dataTransfer.effectAllowed = 'move';
    });
    node.addEventListener('dragend', () => {
      dragged = null;
      markDrop(null);
    });
    node.addEventListener('dragover', (e) => {
      if (dragged === null) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
      markDrop(node);
    });
    node.addEventListener('dragleave', (e) => {
      if (!node.contains(e.relatedTarget)) node.removeAttribute('data-drop');
    });
    node.addEventListener('drop', (e) => {
      if (dragged === null) return;
      e.preventDefault();
      const from = config.reasons.findIndex((r) => r.id === dragged);
      dragged = null;
      markDrop(null);
      move(from, config.reasons.indexOf(reason));
    });
    return node;
  }

  // --- The list ---

  function entry(list, item, now) {
    const hit = (text) => marked(text, wanted);
    const under = list === 'projects' ? item.path : lineOf(item.text);
    const node = el('button', {
      type: 'button',
      class: 'item tall',
      'data-focus': `entry-${item.id}`,
      'data-id': item.id,
      'aria-current': item === now?.item ? 'true' : null,
      'data-after-undo': item === now?.item,
      onClick: () => pick(item.id),
    }, KINDS[list].mark(), list === 'reasons'
      ? el('span', { class: 'dim', title: item.text }, hit(item.text || 'Not filled in'))
      : el('span', { class: 'two' },
        el('b', { title: item.name }, hit(item.name)), el('small', { title: under }, hit(under))));
    // A list that is searched is not in its order, so it can't be put in another one.
    return el('li', {}, list === 'reasons' && !sought() ? sortable(node, item) : node);
  }

  function group(list, now) {
    const kind = KINDS[list];
    const items = config[list];
    const found = sought() ? items.filter(matches(list)) : items;
    if (sought() && !found.length) return null;
    const full = list === 'reasons' && items.length >= MAX_REASONS;
    // Why "New reason" is off. Where the chosen reason's page says it, only a
    // drawer shows it here too.
    const why = full && limit(FULL);
    if (why && now?.list === 'reasons') why.classList.add('for-narrow');
    let number = el('span', {}, String(found.length));
    if (list === 'reasons' && !sought()) {
      number = full ? count(items.length, MAX_REASONS) : el('span', {}, `${items.length} of ${MAX_REASONS}`);
    }
    return el('div', { class: 'group' },
      el('h3', {}, kind.title, number, iconButton('plus', kind.add, () => add(list), {
        'data-focus': `new-${list}`, 'aria-disabled': full ? 'true' : null, 'aria-describedby': why ? why.id : null,
      })),
      why,
      found.length ? el('ul', {}, found.map((item) => entry(list, item, now))) : el('p', { class: 'hint' }, kind.none),
      list === 'reasons' && !items.length && el('button', {
        type: 'button', class: 'btn quiet', 'data-focus': 'examples', onClick: addExamples,
      }, 'Add examples'));
  }

  function renderList() {
    const now = shown();
    total.textContent = String(LISTS.reduce((n, list) => n + config[list].length, 0));
    const groups = LISTS.map((list) => group(list, now)).filter(Boolean);
    if (!groups.length) {
      groups.push(empty('search', ['Nothing has “', el('span', {}, wanted.trim()), '”'],
        'No name, folder or text has these words.',
        el('button', {
          type: 'button', class: 'btn', 'data-focus': 'wipe', onClick: () => { clearSearch(); field.focus(); },
        }, 'Clear the search')));
    }
    listScroll.replaceChildren(...groups);
  }

  // --- The bar ---

  function paintPicker(mark, kind, name) {
    picker.replaceChildren(mark, el('span', { title: name }, name), icon('chev'));
    picker.setAttribute('aria-label', kind ? `${kind}: ${name}` : name);
  }

  function renderBar() {
    const now = shown();
    if (!now) {
      paintPicker(tile('shared'), '', 'Shared');
      bar.replaceChildren(picker, el('div', { class: 'end' }, undo, redo));
      return;
    }
    const { list, item } = now;
    const kind = KINDS[list];
    const reason = list === 'reasons';
    const title = reason ? 'Reason for denying' : item.name;
    paintPicker(kind.mark(), kind.kind, reason ? item.text || 'Not filled in' : item.name);
    bar.replaceChildren(picker,
      el('h2', { title }, title),
      el('span', { class: 'tag' }, reason ? `${config.reasons.indexOf(item) + 1} of ${config.reasons.length}` : kind.one),
      el('div', { class: 'end' }, undo, redo, el('div', { class: 'sep' }), !reason && el('button', {
        type: 'button', class: 'btn quiet', 'data-focus': 'duplicate', onClick: () => duplicate(list, item),
      }, 'Duplicate'), el('button', {
        type: 'button',
        class: 'btn quiet',
        'data-focus': 'delete',
        'data-danger': true,
        'aria-disabled': userOf(list, item) === undefined ? null : 'true',
        onClick: () => remove(list, item),
      }, `Delete ${kind.one}`)));
  }

  // --- The middle ---

  const errorFor = (item, field) => el('p', { class: 'error', role: 'alert', 'data-mark': `${uid(item)}:${field}` });

  // The hint of a held item goes as soon as the item is complete.
  const heldHint = (list, item) => el('p', { class: 'hint s-held', hidden: !heldItem(list, item) },
    'Saved once it is filled in');

  // Tab into a box of several lines brings only its caret into view. This
  // brings the whole box, with room for the keyboard's line around it.
  function whole(control) {
    const wrap = el('div', { class: 's-box' }, control);
    control.addEventListener('focus', () => {
      if (byKey) requestAnimationFrame(() => wrap.scrollIntoView({ block: 'nearest' }));
    });
    return wrap;
  }

  // A control that is typed in, with room for the message of a refused save.
  function typed(list, item, name, label, control, ...about) {
    const id = `${uid(item)}.${name}`;
    control.id = `s-${id}`;
    control.dataset.focus = id;
    control.value = item[name];
    control.addEventListener('input', () => {
      change(() => { item[name] = control.value; }, id);
      markInvalid();
      paintTyped(list, item);
    });
    control.addEventListener('blur', () => { typing = null; });
    let boxed = control.matches('textarea') ? whole(control) : control;
    if (name === 'path') boxed = picking(item, control);
    return el('div', { class: 'field' }, el('label', { for: control.id, id: `${control.id}-label` }, label),
      boxed, ...about, errorFor(item, name));
  }

  const line = (attrs = {}) => el('input', { type: 'text', autocomplete: 'off', spellcheck: 'false', ...attrs });

  // Shows what is typed wherever else it stands, and leaves the field alone.
  function paintTyped(list, item) {
    renderList();
    renderBar();
    flow.querySelector('.s-held').hidden = !heldItem(list, item);
    for (const node of flow.querySelectorAll('[data-live]')) {
      const text = item[node.dataset.live];
      node.textContent = text;
      node.title = text;
    }
    const order = flow.querySelector(`[data-reason="${CSS.escape(item.id)}"] > span`);
    if (order) order.textContent = item.text;
    watchFolder();
  }

  const plain = (...kids) => el('div', { class: 'card' }, el('div', { class: 'body' }, ...kids));

  function projectCards(project) {
    const live = (name) => el('span', { 'data-live': name, title: project[name] }, project[name]);
    const word = (name, what) => el('div', { class: 's-word' }, el('span', { class: 'tag' }, name), what);
    chooseError.textContent = unchosen?.id === project.id ? unchosen.message : '';
    return [
      plain(
        typed('projects', project, 'name', 'Name', line({ maxlength: 40 })),
        typed('projects', project, 'path', 'Folder', line(), chooseError, found),
        heldHint('projects', project)),
      card('Words that stand for this project', {},
        word('${project.path}', live('path')),
        word('${project.name}', live('name')),
        word('$DECK_PROJECT_PATH', el('span', {}, 'the same folder, inside a command')),
        el('p', { class: 's-about' },
          'Use them in the paths, addresses and texts of steps and keys. A macro takes them from its project.')),
    ];
  }

  function promptCards(prompt) {
    const how = (text) => el('div', { class: 's-how' }, icon('check'), el('span', {}, text));
    return [
      plain(
        typed('prompts', prompt, 'name', 'Name', line({ maxlength: 40 })),
        typed('prompts', prompt, 'text', 'Text', el('textarea', { rows: 8 })),
        heldHint('prompts', prompt)),
      card('How it is sent', {},
        how('A key sends it to a session that has finished, or starts a new session with it.'),
        how('The agent then works with the permissions of that session, perhaps without asking.')),
      note('info', el('b', {}, "The phone can't change this text."), ' It only chooses which stored prompt to send.'),
    ];
  }

  function reasonCards(reason) {
    const control = el('textarea', { rows: 2, maxlength: MAX_REASON, 'aria-describedby': `s-${uid(reason)}-length` });
    // How much of the box is used. Not part of the field's name.
    const length = el('span', { id: `s-${uid(reason)}-length`, 'aria-hidden': 'true' });
    const measure = (text) => { length.textContent = `${text.length} of ${MAX_REASON}`; };
    measure(reason.text);
    // A reason is one line: a break that is typed or pasted becomes a blank.
    control.addEventListener('input', () => {
      if (!/[\n\u2028\u2029]/.test(control.value)) return;
      const at = control.selectionEnd;
      control.value = control.value.replace(/[\n\u2028\u2029]/g, ' ');
      control.setSelectionRange(at, at);
    });
    control.addEventListener('input', () => measure(control.value));
    return [
      plain(
        typed('reasons', reason, 'text', ['What the agent is told', length], control,
          el('p', { class: 'hint' }, 'One line. The agent reads it as your answer and tries again.')),
        heldHint('reasons', reason)),
      card('On the phone', {},
        el('p', { class: 's-about' }, 'After “Deny, with a reason” the phone offers your reasons in this order.'),
        config.reasons.length >= MAX_REASONS && limit(FULL),
        el('ol', { class: 's-order' }, config.reasons.map((r) => sortable(
          el('li', { 'aria-current': r === reason ? 'true' : null }, icon('grip'), el('span', {}, r.text)), r)))),
      el('p', { class: 'error', role: 'alert', 'data-mark': 'list:*' }),
      note('info', el('b', {}, `Up to ${MAX_REASONS} reasons.`),
        ' Three good ones are easier to choose from on a phone than twelve.'),
    ];
  }

  // Why it can't be deleted.
  function inUseNote(list, item) {
    if (userOf(list, item) === undefined) return null;
    const { macros, hits } = users(list, item);
    const count = (n, word) => (n ? [`${n} ${word}${n === 1 ? '' : 's'}`] : []);
    const who = [...count(macros.length, 'macro'), ...count(hits.length, 'key')].join(' and ');
    const single = macros.length + hits.length === 1;
    const { one } = KINDS[list];
    return note('info', el('b', {}, `This ${one} can't be deleted yet.`),
      ` ${who} ${single ? 'uses' : 'use'} it. Remove it there first, or give ${single ? 'it' : 'them'} another ${one}.`);
  }

  function renderMiddle() {
    const now = shown();
    if (!now) {
      flow.replaceChildren(empty('shared', 'Nothing shared yet',
        'A project is a folder that your macros and keys work in. '
        + 'Stored prompts and reasons for denying are written once here and used on the phone.',
        el('button', {
          type: 'button', class: 'btn', 'data-main': true, 'data-focus': 'first', onClick: () => add('projects'),
        }, 'New project')));
      return;
    }
    const { list, item } = now;
    const cards = { projects: projectCards, prompts: promptCards, reasons: reasonCards }[list];
    flow.replaceChildren(...[
      item.off && offBlock('Switched off', `${uid(item)}.off`, () => openAt('deck', { off: item.id })),
      errorFor(item, '*'),
      ...cards(item),
      inUseNote(list, item),
    ].filter(Boolean));
  }

  // --- Who uses it ---

  function renderUsed() {
    const now = shown();
    used.hidden = !now;
    if (!now) return;
    const { list, item } = now;
    const says = (text) => el('div', { class: 'sect' }, el('p', {}, text));
    usedFoot.hidden = true;
    if (list === 'reasons') {
      usedCount.textContent = 'all';
      usedScroll.replaceChildren(says('Reasons belong to every request. They are not tied to a key or a macro.'));
      return;
    }
    const { macros, hits } = users(list, item);
    const total = macros.length + hits.length;
    usedCount.textContent = String(total);
    const row = (focus, mark, title, text, go) => el('li', {}, el('button', {
      type: 'button', class: 'item tall', 'data-focus': focus, onClick: go,
    }, mark, twoLines(title, text), icon('chev')));
    const group = (title, rows) => rows.length > 0 && el('div', { class: 'group' },
      el('h3', {}, title, el('span', {}, String(rows.length))), el('ul', {}, rows));
    usedScroll.replaceChildren(...[
      group('Macros', macros.map(({ macro, how }) => row(`use-${macro.id}`, tile('macros'), macro.name, how,
        () => openAt('macros', { macro: macro.id })))),
      group('Keys', hits.map((hit) => row(`use-${hit.key.id}`, tile('key'), keyName(hit.key), placeOf(hit),
        () => openAt('deck', { key: hit.key.id })))),
      !total && says('Nothing uses it yet.'),
    ].filter(Boolean));
    usedFoot.hidden = !total;
    usedHint.textContent = list === 'projects' ? 'Open one to change which project it uses.'
      : "Delete it there first, or it can't be deleted here.";
  }

  // Rebuilds the page and puts the focus, the caret and the scroll back.
  function render() {
    chosen = shown()?.item.id ?? null;
    last = chosen;
    const active = box.contains(document.activeElement) ? document.activeElement : null;
    const focused = active?.dataset.focus;
    const caret = active?.matches('textarea, input[type="text"]')
      ? [active.selectionStart, active.selectionEnd] : null;
    const scrolls = [listScroll, flowScroll, usedScroll];
    const places = scrolls.map((node) => node.scrollTop);
    renderList();
    renderBar();
    renderMiddle();
    renderUsed();
    scrolls.forEach((node, i) => { node.scrollTop = places[i]; });
    const node = focused && box.querySelector(`[data-focus="${CSS.escape(focused)}"]`);
    if (node) {
      node.focus({ preventScroll: true });
      if (caret) node.setSelectionRange(...caret);
    }
    markInvalid();
    watchFolder();
    sayLeft();
  }

  // --- Page-wide input ---

  function onKeydown(e) {
    byKey = e.key === 'Tab';
    // In the search field the arrows and ⌘Z are the field's own.
    if (e.isComposing || e.target === field) return;
    if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === 'z') {
      e.preventDefault();
      if (e.shiftKey) travel(future, past);
      else travel(past, future);
      return;
    }
    const by = { ArrowUp: -1, ArrowDown: 1 }[e.key];
    const reason = by && e.altKey && e.target.closest?.('button[data-reason]');
    if (!reason) return;
    e.preventDefault();
    const at = config.reasons.findIndex((r) => r.id === reason.dataset.reason);
    move(at, at + by);
  }

  const listeners = { keydown: onKeydown, pointerdown: () => { byKey = false; }, 'deck:invalid': onInvalid };
  for (const [type, fn] of Object.entries(listeners)) document.addEventListener(type, fn);

  root.append(box);
  paintUndo();
  render();
  if (lost) late = setTimeout(() => toast.say(NOT_SAVED), LOST_DELAY);
  lost = false;
  // Who sent the person here for one of them has its first field ready.
  const now = shown();
  if (asked?.item && now?.item.id === asked.item) {
    flow.querySelector(`[data-focus="${uid(now.item)}.${KINDS[now.list].first}"]`)?.focus();
  }

  return {
    destroy() {
      alive = false;
      choosing?.abort(); // the window goes with the page
      // What is not filled in goes with the page.
      lost = LISTS.some((list) => config[list].some((item) => heldItem(list, item) && !told.has(uid(item))));
      for (const id of [timer, soon, late]) clearTimeout(id);
      for (const [type, fn] of Object.entries(listeners)) document.removeEventListener(type, fn);
      shelf.destroy();
      box.remove();
    },
  };
}
