// The Macros page: the macros at the left, the steps of one and its test run in
// the middle, and at the right the chosen step, the macro itself, or the list of
// steps to add. The fields of the steps are in steps.js.

import { el, newId } from '/s/shared/dom.js';
import { symbol, SYMBOLS } from '/s/shared/symbols.js';
import { STARTERS } from './starters.js';
import { icon } from './icons.js';
import {
  iconButton, sect, note, empty, twoLines, drawer, said, cannot, count, limit, search, fold, marked, menu,
} from './parts.js';
import { openAt, takeAsked } from './open.js';
import { offBlock } from './templates.js';
import { createSteps, set } from './steps.js';
import { folderChooser } from './choose.js';

const MAX_MACROS = 64;
const MAX_STEPS = 30;
const MAX_UNDO = 50;
const POLL = 500; // ms between two looks at a test run

// step type: name, main field
const TYPES = {
  'app.open': ['Open an app', 'app'],
  'path.open': ['Open a file or folder', 'path'],
  'url.open': ['Open an address', 'url'],
  shell: ['Run a command', 'script'],
  'wait.port': ['Wait for a port', 'port'],
  'wait.http': ['Wait for a page', 'url'],
  'wait.app': ['Wait for an app', 'app'],
  delay: ['Pause', 'ms'],
  'clipboard.set': ['Copy text', 'text'],
  'shortcut.run': ['Run a shortcut', 'name'],
  system: ['System control', 'op'],
  'claude.new': ['Start an agent session', 'prompt'],
};

// step type: the picture on its row
const PICTURES = {
  'app.open': 'app',
  'path.open': 'file',
  'url.open': 'globe',
  shell: 'agents',
  'wait.port': 'port',
  'wait.http': 'globe',
  'wait.app': 'app',
  delay: 'pause',
  'clipboard.set': 'copy',
  'shortcut.run': 'play',
  system: 'settings',
  'claude.new': 'agents',
};

const SYSTEM = {
  'mic.mute': 'Mic mute',
  'volume.down': 'Quieter',
  'volume.up': 'Louder',
  'volume.mute': 'Mute sound',
  lock: 'Lock',
  'media.play': 'Play or pause',
  'media.next': 'Next track',
  'media.back': 'Previous track',
};

export { TYPES as STEP_TYPES, SYSTEM as CONTROLS, KEY_NAMES };

// The starters that are offered while there is no macro.
const FIRST = ['start', 'tests', 'gitpush', 'day'];

const lacks = (item, names) => names.some((name) => !item[name]);
const needs = (step) => [step.type === 'claude.new' ? 'project' : TYPES[step.type]?.[1]];

// What a key without a label is called.
const KEY_NAMES = {
  macro: 'Macro', 'claude.new': 'New Claude session', 'claude.prompt': 'Send prompt', 'widget.git': 'Git status',
};

// Numbers for the things on screen. A step keeps its number through undo, so
// that it stays chosen and keeps its lamp.
const uids = new WeakMap();
let lastUid = 0;
function uid(item) {
  if (!uids.has(item)) uids.set(item, ++lastUid);
  return uids.get(item);
}

// Test runs by macro ID. They outlive the page, so that a run can still be
// followed and stopped after a look at another page.
const tests = new Map();
let repaint = null; // shows the test run, while the page is on screen

const pause = () => new Promise((resolve) => { setTimeout(resolve, POLL); });

// Looks at a run until it has ended. Nothing is asked while the page is away.
async function follow(api, macroId, test) {
  while (test.running && tests.get(macroId) === test) {
    if (repaint) {
      try {
        const { run, detail, steps, because } = await api.get(`/admin/macro/run?id=${encodeURIComponent(test.runId)}`);
        test.run = run;
        test.views = steps;
        test.because = because;
        test.tail = detail.tail;
        test.failed = detail.failed;
        test.running = run.status === 'running';
        test.message = run.status === 'failed' ? run.error : '';
      } catch (err) {
        test.running = false;
        test.message = err.message;
      }
      repaint?.();
    }
    if (test.running) await pause();
  }
}

// How long something took: "1.2 s", and from a minute "1:20".
function took(ms) {
  const tenths = Math.round(ms / 100);
  if (tenths < 600) return `${(tenths / 10).toFixed(1)} s`;
  const seconds = Math.round(ms / 1000);
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
}
// The same in a sentence.
const spent = (ms) => took(ms).replace(/ s$/, ' seconds');
const lasted = (views) => views.reduce((sum, view) => sum + view.ms, 0);
const clock = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

// What a test run made of its step i, counted from 0: the lamp and the word on
// its row, and how long it took or why it was left out. Empty while there is
// nothing to say, and for a step that came after the run started.
function stepState(test, i) {
  const run = test?.run;
  const view = run && test.views[i];
  if (!view) return {};
  const time = took(view.ms);
  switch (view.status) {
    case 'running': return { lamp: 'busy', word: 'Running', time };
    case 'ok': return { lamp: 'ok', word: 'Passed', time };
    case 'skipped': return { word: 'Skipped', reason: 'its port was open already' };
    case 'failed':
      // The step that was under way when the run was stopped did not fail.
      if (run.status === 'cancelled' && view.error === 'Cancelled') return { word: 'Stopped', time, later: true };
      return { lamp: 'bad', word: 'Failed', time };
    default: return { word: run.status === 'running' ? 'Waiting' : 'Not run', later: true };
  }
}

const sentence = (text = '') => (!text || /[.!?]$/.test(text) ? text : `${text}.`);

// Under the step i, which failed: what the program said, and, under the wait
// that may have failed because of it, what a command that was left running
// printed last.
function causeOf({ views, because, waits }, i) {
  const last = views.findLastIndex((view, j) => waits[j] && view.status === 'failed');
  const lines = because && i === last ? because.lines : [];
  return { error: sentence(views[i].error), from: because?.step, lines };
}

// What a test run came to: running, failed, passed, stopped, or '' while there
// is nothing to say. A run that went on past a failed step has failed too.
function verdict(test) {
  const run = test?.run;
  if (test?.running) return 'running';
  if (!run) return '';
  if (run.status === 'failed' || (run.status === 'ok' && test.failed?.length)) return 'failed';
  if (run.status === 'ok') return 'passed';
  return run.status === 'cancelled' ? 'stopped' : '';
}

// The state of a macro's last test, on its entry in the list.
const STATES = { running: ['busy', 'Running'], failed: ['bad', 'Failed'], passed: ['ok', 'Passed'] };

const NUMBERS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten'];
const many = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;

// The steps after the one that stopped a run.
function skipped(at, of) {
  if (at >= of) return '';
  if (of - at === 1) return ` Step ${of} did not run.`;
  return ` Steps ${at + 1} ${of - at === 2 ? 'and' : 'to'} ${of} did not run.`;
}

const short = (text, n) => Array.from(text).slice(0, n).join('');
const copyName = (name) => `${short(name, 38)} 2`;
// A name that a person typed, which may be cut.
const named = (text, tag = 'span') => el(tag, { class: 'm-name', title: text }, text);

// The picture of a macro, as large as size.
function picture(macro, size) {
  const { type, value } = macro.icon;
  if (type === 'symbol' && Object.hasOwn(SYMBOLS, value)) return symbol(value, size);
  if (type === 'text') return el('span', { class: 'm-letters' }, value);
  return icon(type === 'app' ? 'app' : 'macros');
}

export function mount(root, { api, config: given, save, whenSaved }) {
  let config = given;
  let alive = true;
  let apps = null; // null until /admin/apps has answered
  let appsError = '';
  let selected = takeAsked('macros')?.macro ?? null; // ID of the macro in the middle
  let chosen = null; // number of the step whose fields are at the right
  let adding = false; // the list "Add a step" is at the right
  let shut = false; // the macro's own panel was closed
  let query = ''; // what the macros are searched for
  let asking = null; // {starter, name, path, project} while a starter asks for a project
  const chooser = folderChooser(api, () => render()); // of that form's folder
  let past = [];
  let future = [];
  let typing = null; // the field whose typing is the newest undo step
  let invalid = null; // {id, field, message} of the last refused save
  let revealed = ''; // the refusal whose field was last brought into view
  let refused = null; // ID of the macro that was not deleted, as keys run it
  let heldShown = ''; // what the box that says so was built from
  let lastShown = ''; // what the line about the test was built from
  let subject = null; // what the right panel shows
  let dragged = null; // number of the step being dragged
  let byTab = false; // the focus moves because of the Tab key
  const fresh = new Set(); // numbers of steps added since the page was opened
  let sent; // the macros of the last save, in its order

  // The parts are built once; render() fills them.
  const macroList = el('ul', { class: 'm-list' });
  const noneFound = el('div');
  const macroScroll = el('div', { class: 'scroll' }, macroList, noneFound);
  const finder = search({
    label: 'Search macros',
    onInput: (value) => {
      query = value;
      renderList();
      paintStates();
    },
    onDown: () => macroList.querySelector('.item')?.focus(),
  });
  const finderField = finder.querySelector('input');
  finderField.dataset.focus = 'macro-search';
  const asks = el('div', { class: 'sect m-asks', hidden: true });
  const newButton = el('button', { type: 'button', class: 'btn', 'data-focus': 'new-macro', onClick: addMacro },
    'New macro');
  const starterButton = el('button', { type: 'button', class: 'btn', 'data-focus': 'starters' }, 'From a starter');
  const starterMenu = menu(starterButton, starterItems, 'Starters');
  const macroLimit = limit(`${MAX_MACROS} macros is the most. Delete one to add another. `
    + 'A starter that adds a prompt still works.');
  const macroFoot = el('div', { class: 'foot' }, newButton, starterMenu.node);
  const total = el('span', { class: 'm-total' });
  const close = iconButton('close', 'Close', () => shelf.close());
  close.classList.add('for-narrow');
  const side = el('aside', { class: 'panel m-macros', 'aria-label': 'Macros' },
    el('header', {}, el('h2', {}, 'Macros'), el('div', { class: 'right' }, total, close)),
    el('div', { class: 'm-find' }, finder), macroScroll, asks, macroFoot);
  // In a narrow window the list is behind this button.
  const picker = el('button', {
    type: 'button', class: 'btn for-narrow m-pick', 'data-focus': 'picker', onClick: () => shelf.open(),
  });
  const bar = el('div', { class: 'bar' });
  const held = el('div', { class: 'm-held' }); // why a macro was not deleted
  const flow = el('div', { class: 'm-flow' });
  const flowScroll = el('div', { class: 'm-scroll' }, flow);
  const done = said();
  const editor = el('section', { class: 'm-editor' }, bar, held, flowScroll, done.node);
  // What the last test did. It stays one node, so that a change is announced.
  const lastMark = el('span', { class: 'm-mark' });
  const lastHead = el('p', { role: 'status' });
  const result = el('p', { class: 'error m-result', role: 'alert' });
  const lastWhen = el('span', { class: 'm-when' });
  const last = el('div', { class: 'm-last', hidden: true }, lastMark, el('div', {}, lastHead, result), lastWhen);
  const output = el('pre', { class: 'code wrap m-output', tabindex: '0', hidden: true });
  const stepLimit = limit(`A macro holds at most ${MAX_STEPS} steps.`);
  const panelHead = el('header');
  const panelFind = el('div', { class: 'm-find' });
  const panelScroll = el('div', { class: 'scroll' });
  const panelFoot = el('div', { class: 'foot' });
  const panel = el('aside', { class: 'panel p-side m-panel' }, panelHead, panelFind, panelScroll, panelFoot);
  const box = el('div', { class: 'work macros' }, side, editor, panel);
  const shelf = drawer(side, { name: 'Macros', opener: picker, kind: 'list' });
  // In a narrow window "Duplicate" and "Delete" are behind one button.
  const moreButton = iconButton('more', 'More: duplicate, delete', null, { 'data-focus': 'more' });
  const more = menu(moreButton, moreItems, 'Duplicate, delete');
  more.node.classList.add('for-narrow');
  const undo = iconButton('undo', 'Undo', () => travel(past, future), { 'data-focus': 'undo', 'data-after-undo': true });
  const redo = iconButton('redo', 'Redo', () => travel(future, past), { 'data-focus': 'redo' });

  const st = createSteps({
    get config() { return config; },
    get apps() { return apps; },
    types: TYPES,
    pictures: PICTURES,
    system: SYSTEM,
    uid,
    change,
    render,
    markInvalid,
    showStep,
    closePanel,
    moveStep,
    removeStep,
    addStep,
    typed: () => { typing = null; },
  });

  // Not disabled, so that the focus stays on them.
  function paintUndo() {
    undo.setAttribute('aria-disabled', String(!past.length));
    redo.setAttribute('aria-disabled', String(!future.length));
  }

  const focusOn = (name) => box.querySelector(`[data-focus="${CSS.escape(name)}"]`)?.focus();
  // "Delete", or what holds it in a narrow window.
  const focusDelete = () => focusOn(moreButton.checkVisibility() ? 'more' : 'delete-macro');

  // --- The configuration ---

  const current = () => config.macros.find((m) => m.id === selected) ?? config.macros[0];
  const keys = () => config.profiles.flatMap((p) => p.pages).flatMap((p) => p.keys);
  const scripted = () => new Set(config.macros
    .filter((m) => m.steps.some((s) => s.type === 'shell' && !heldStep(s)))
    .map((m) => m.id));

  // Every key that runs the macro, with or without a label, and where it is.
  const usersOf = (macro) => config.profiles.flatMap((profile) => profile.pages.flatMap((page) => page.keys
    .filter((key) => key.action.macro === macro.id).map((key) => ({ key, page, profile }))));

  // A key by its label and its place; one without a label by its place.
  const place = ({ key, page, profile }, { tag = 'span', the = 'the key' } = {}) => [
    key.label ? named(key.label, tag) : the, ' on the page ', named(page.name),
    config.profiles.length > 1 && [', ', named(profile.name)],
  ];

  const openKey = ({ key }) => openAt('deck', { key: key.id });

  // Hold turns on by itself for the keys of a macro that now runs a script.
  function holdKeys(before) {
    const now = scripted();
    for (const key of keys()) {
      const { type, macro } = key.action;
      if (type === 'macro' && now.has(macro) && !before.has(macro)) key.hold = true;
    }
  }

  // --- Items that are not filled in ---

  // A new step stays on screen, but is not saved yet.
  const heldStep = (step) => fresh.has(uid(step)) && lacks(step, needs(step));

  // Saves everything but the new steps that are not filled in yet.
  function publish() {
    const macros = config.macros.map((m) => ({ item: m, steps: m.steps.filter((s) => !heldStep(s)) }));
    sent = macros;
    save({
      ...config,
      macros: macros.map(({ item, steps }) => (steps.length === item.steps.length ? item : { ...item, steps })),
    });
  }

  // --- Undo ---

  const snapshot = () => ({
    // A starter may add a project or a prompt, which undo takes away with the rest.
    data: structuredClone({ macros: config.macros, projects: config.projects, prompts: config.prompts }),
    steps: config.macros.map((m) => m.steps.map(uid)),
    items: [...config.macros, ...config.projects, ...config.prompts].map(uid),
  });

  // Every change goes through here. Typing in one field is one step until blur.
  function change(apply, field = null) {
    if (!field || field !== typing) {
      past.push(snapshot());
      if (past.length > MAX_UNDO) past.shift();
      future = [];
    }
    typing = field;
    const before = scripted();
    apply();
    holdKeys(before);
    // The server judges the whole configuration again, so old marks go.
    invalid = null;
    refused = null;
    done.hush();
    publish();
    paintUndo();
  }

  function travel(from, to) {
    if (!from.length) return;
    to.push(snapshot());
    const before = scripted();
    const had = new Set(config.macros.map((m) => m.id));
    const { data, steps, items } = from.pop();
    [...data.macros, ...data.projects, ...data.prompts]
      .forEach((item, i) => uids.set(item, items[i]));
    data.macros.forEach((m, i) => m.steps.forEach((step, j) => uids.set(step, steps[i][j])));
    Object.assign(config, data);
    holdKeys(before);
    // A macro that comes back is shown.
    selected = config.macros.find((m) => !had.has(m.id))?.id ?? selected;
    typing = null;
    invalid = null;
    refused = null;
    done.hush();
    publish();
    render();
    paintUndo();
  }

  // --- Refused saves ---

  function markInvalid() {
    const nodes = [...box.querySelectorAll('[data-mark]')];
    for (const node of nodes) node.textContent = '';
    if (!invalid) return;
    const find = (field) => nodes.find((n) => n.dataset.mark === `${invalid.id}:${field}`);
    const node = find(invalid.field) ?? find('*');
    if (node) node.textContent = invalid.message;
  }

  // Marks the field that the server refused. The step or the macro that has it
  // is chosen once, or whenever a test asks for it.
  function mark(path, message, asked) {
    const match = /^macros\[(\d+)\](?:\.steps\[(\d+)\])?(?:\.(\w+))?/.exec(path);
    if (!match) return;
    const [, i, j, field = ''] = match;
    // The indexes count what was sent, which leaves out the steps that are held.
    // A macro that was sent comes with the steps that went with it.
    const entry = sent ? sent[i] : { item: config.macros[i], steps: config.macros[i]?.steps };
    const item = j === undefined ? entry?.item : entry?.steps?.[j];
    if (!item) return;
    const id = uid(item);
    invalid = { id, field, message };
    if (asked || revealed !== `${path} ${message}`) {
      revealed = `${path} ${message}`;
      const macro = current();
      const here = j === undefined ? item === macro && field !== 'steps' : macro.steps.includes(item);
      const to = j === undefined ? null : id;
      if (here && (chosen !== to || adding || (to === null && shut))) {
        chosen = to;
        adding = false;
        shut = false;
        render();
        return;
      }
    }
    markInvalid();
  }

  const onInvalid = ({ detail: { path, message } }) => mark(path, message, false);

  // --- The list ---

  function pick(id) {
    selected = id;
    chosen = null;
    adding = false;
    shut = false;
    typing = null;
    refused = null;
    done.hush();
    shelf.close();
    render();
    flowScroll.scrollTop = 0;
  }

  function clearSearch() {
    finderField.value = '';
    finderField.dispatchEvent(new Event('input'));
  }

  const selectName = () => panelScroll.querySelector('input')?.select();

  function addMacro() {
    if (config.macros.length >= MAX_MACROS) return;
    const added = { id: newId('m'), name: 'New macro', icon: { type: 'auto' }, steps: [] };
    clearSearch();
    change(() => config.macros.push(added));
    pick(added.id);
    selectName();
  }

  function duplicate(macro) {
    if (config.macros.length >= MAX_MACROS) return;
    const copy = structuredClone(macro);
    copy.id = newId('m');
    copy.name = copyName(macro.name);
    // A step that isn't filled in is not saved, in the copy either.
    macro.steps.forEach((step, i) => { if (heldStep(step)) fresh.add(uid(copy.steps[i])); });
    change(() => config.macros.splice(config.macros.indexOf(macro) + 1, 0, copy));
    pick(copy.id);
    selectName();
  }

  function remove(macro) {
    if (usersOf(macro).length) {
      refused = macro.id;
      render();
      return;
    }
    const at = config.macros.indexOf(macro);
    change(() => config.macros.splice(at, 1));
    tests.delete(macro.id);
    selected = config.macros[Math.min(at, config.macros.length - 1)]?.id ?? null;
    chosen = null;
    adding = false;
    render();
    if (!config.macros.length) (newButton.checkVisibility() ? newButton : picker).focus();
    done.say(['Deleted the macro ', named(macro.name), '.'], () => travel(past, future));
  }

  function moreItems() {
    const macro = current();
    return [
      {
        text: 'Duplicate',
        disabled: config.macros.length >= MAX_MACROS,
        why: `${MAX_MACROS} macros is the most`,
        run: () => duplicate(macro),
      },
      { text: 'Delete', run: () => remove(macro) },
    ];
  }

  // --- Starters ---

  function starterItems() {
    const full = config.macros.length >= MAX_MACROS;
    return STARTERS.flatMap((starter) => {
      // A starter is listed if it leaves something here; the others only make a key.
      const made = starter.build({ apps: [], newId });
      if (!made.macro && !made.prompt) return [];
      return [{
        text: starter.name,
        small: starter.note,
        disabled: full && !!made.macro,
        why: `${MAX_MACROS} macros is the most`,
        run: () => useStarter(starter),
      }];
    });
  }

  function useStarter(starter) {
    const projects = config.projects;
    if (starter.needsProject && projects.length !== 1) {
      asking = { starter, name: '', path: '', project: projects[0]?.id };
      shelf.open();
      render();
      asks.querySelector('.m-form :is(input, select)').focus();
      return;
    }
    addStarter(starter, starter.needsProject ? projects[0].id : undefined);
  }

  function addStarter(starter, projectId, project) {
    const made = starter.build({ projectId, apps: apps ?? [], newId });
    asking = null;
    chooser.end();
    if (made.macro && config.macros.length >= MAX_MACROS) {
      render();
      return;
    }
    clearSearch();
    change(() => {
      if (project) config.projects.push(project);
      if (made.macro) config.macros.push(made.macro);
      if (made.prompt) config.prompts.push(made.prompt);
    });
    if (!made.macro) {
      openAt('shared', { item: made.prompt.id });
      return;
    }
    pick(made.macro.id);
    // The button that was used may be gone.
    if (document.activeElement === document.body) selectName();
  }

  // The list of the form that asks which project a starter works in.
  function fillProjects(list) {
    const { projects } = config;
    list.replaceChildren(...projects.map((p) => el('option', { value: p.id }, p.name)));
    if (!projects.some((p) => p.id === asking.project)) asking.project = projects[0]?.id;
    list.value = asking.project ?? '';
  }

  // Asks which project a starter works in, or for the folder of the first one.
  function projectForm() {
    const draft = asking;
    const input = (name, label) => {
      const id = `m-new-${name}`;
      const control = st.line({ id, 'data-focus': id, 'data-local': true, maxlength: name === 'name' ? 40 : null });
      control.value = draft[name];
      control.addEventListener('input', () => { draft[name] = control.value; });
      const error = el('p', { class: 'error', role: 'alert' });
      let boxed = control;
      if (name === 'path') {
        error.textContent = chooser.why(draft);
        boxed = chooser.beside(control, {
          of: draft,
          label: `${id}-label`,
          focus: `${id}.choose`,
          done: (path) => {
            if (path) draft.path = path;
            render();
            return asks.querySelector(`[data-focus="${id}"]`);
          },
        });
      }
      return { error, node: el('div', { class: 'field' }, el('label', { for: id, id: `${id}-label` }, label), boxed, error) };
    };
    const add = el('button', { type: 'submit', class: 'btn', 'data-main': true }, 'Add');
    const cancel = el('button', {
      type: 'button',
      class: 'btn',
      'data-focus': 'm-cancel',
      onClick: () => {
        asking = null;
        chooser.end();
        render();
        starterButton.focus();
      },
    }, 'Cancel');
    const buttons = el('div', { class: 'row' }, add, cancel);
    const formOf = (...kids) => el('form', { class: 'm-form', novalidate: true }, ...kids, buttons);
    if (config.projects.length) {
      const id = 'm-new-project';
      const list = el('select', { id, 'data-focus': id, 'data-local': true });
      fillProjects(list);
      list.addEventListener('change', () => { draft.project = list.value; });
      const form = formOf(el('div', { class: 'field' }, el('label', { for: id }, 'Project'), list));
      form.addEventListener('submit', (e) => {
        e.preventDefault();
        // With nothing left to choose, the form asks for a folder instead.
        if (list.value) addStarter(draft.starter, list.value);
        else render();
      });
      return form;
    }
    const name = input('name', 'Name');
    const folder = input('path', 'Folder');
    const form = formOf(name.node, folder.node);
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const project = { id: newId('pj'), name: draft.name.trim(), path: draft.path.trim() };
      name.error.textContent = project.name ? '' : 'Enter a name';
      folder.error.textContent = '';
      if (!project.name) return;
      if (!/^~?\//.test(project.path)) {
        folder.error.textContent = 'Enter a full path';
        return;
      }
      add.disabled = true;
      let info;
      try {
        info = await api.get(`/admin/path?p=${encodeURIComponent(project.path)}`);
      } catch (err) {
        folder.error.textContent = err.message;
        add.disabled = false;
        return;
      }
      if (!alive || asking !== draft) return;
      add.disabled = false;
      if (!info.exists || !info.dir) {
        folder.error.textContent = 'Folder not found';
        return;
      }
      addStarter(draft.starter, project.id, project);
    });
    return form;
  }

  function entry(macro, shown) {
    const users = usersOf(macro);
    let on = 'not on a key';
    if (users.length > 1) on = `on ${users.length} keys`;
    else if (users.length) on = users[0].key.label ? `on the key ${users[0].key.label}` : 'on a key';
    const about = `${many(macro.steps.length, 'step')}, ${on}`;
    return el('li', {}, el('button', {
      type: 'button',
      class: 'item tall',
      'data-focus': `macro-${macro.id}`,
      'data-id': macro.id,
      'aria-current': macro === shown ? 'true' : null,
      onClick: () => pick(macro.id),
    }, el('span', { class: 'glyph' }, picture(macro, 13)),
    el('span', { class: 'two' }, el('b', { title: macro.name }, marked(macro.name, query)),
      el('small', { title: about }, about)),
    macro.off ? el('span', { class: 'tag' }, 'off') : el('span', { class: 'm-state', 'data-of': macro.id })));
  }

  function renderList() {
    const shown = current();
    const want = fold(query.trim());
    const hits = config.macros.filter((m) => fold(m.name).includes(want));
    macroList.replaceChildren(...hits.map((m) => entry(m, shown)));
    let nothing = null;
    if (!config.macros.length) {
      nothing = empty('macros', 'No macros yet', 'A macro runs several steps from one key.');
    } else if (!hits.length) {
      nothing = empty('search', ['No macro is called “', el('span', {}, query.trim()), '”'],
        `Clear the search to see all ${config.macros.length}.`, el('button', {
          type: 'button',
          class: 'btn',
          onClick: () => {
            clearSearch();
            finderField.focus();
          },
        }, 'Clear the search'));
    }
    noneFound.replaceChildren(...(nothing ? [nothing] : []));
  }

  function paintStates() {
    for (const node of macroList.querySelectorAll('.m-state')) {
      const [kind, word = ''] = STATES[verdict(tests.get(node.dataset.of))] ?? [];
      if (node.textContent === word) continue;
      node.className = `m-state ${kind ?? ''}`;
      node.replaceChildren(...(word ? [el('i', { class: 'dot' }), word] : []));
    }
  }

  // The head and the foot of the list, and the form of a starter.
  function renderSide() {
    renderList();
    const n = config.macros.length;
    const full = n >= MAX_MACROS;
    total.replaceChildren(count(n, MAX_MACROS));
    if (!full) macroLimit.remove();
    else if (!macroLimit.parentNode) macroFoot.prepend(macroLimit);
    newButton.toggleAttribute('data-main', !n);
    if (full) {
      newButton.setAttribute('aria-disabled', 'true');
      newButton.setAttribute('aria-describedby', macroLimit.id);
    } else {
      newButton.removeAttribute('aria-disabled');
      newButton.removeAttribute('aria-describedby');
    }
    starterButton.disabled = apps === null;
    asks.hidden = !asking;
    asks.replaceChildren(...(asking ? [projectForm()] : []));
  }

  // The button that stands for the list in a narrow window.
  function paintPicker(macro) {
    const name = macro ? macro.name : 'Macros';
    picker.replaceChildren(el('span', { class: 'tile' }, macro ? picture(macro, 16) : icon('macros')),
      el('span', { title: name }, name), icon('chev'));
    picker.setAttribute('aria-label', macro ? `Macro: ${name}` : name);
  }

  // --- Steps ---

  const summary = (step, macro) => (heldStep(step) ? 'Not filled in' : st.summary(step, macro));

  // Shows on its row what is typed at the right, and leaves the fields alone.
  function showStep(step) {
    const node = editor.querySelector(`.m-step[data-uid="${uid(step)}"] small`);
    if (!node) return;
    node.textContent = summary(step, current());
    node.title = node.textContent; // the row cuts a long one
  }

  function newStep(macro, type) {
    switch (type) {
      case 'app.open':
      case 'wait.app':
        return { type, ...(apps?.length && { app: apps[0].id }) };
      case 'system':
        return { type, op: 'mic.mute' };
      case 'claude.new': {
        const project = macro.project || config.projects[0]?.id;
        return { type, ...(project && { project }), mode: 'terminal' };
      }
      default:
        return { type };
    }
  }

  // After the chosen step, or at the end.
  function addStep(macro, type) {
    if (macro.steps.length >= MAX_STEPS) return;
    const step = newStep(macro, type);
    const at = macro.steps.findIndex((s) => uid(s) === chosen);
    fresh.add(uid(step));
    change(() => macro.steps.splice(at < 0 ? macro.steps.length : at + 1, 0, step));
    chosen = uid(step);
    adding = false;
    render();
    editor.querySelector(`.m-step[data-uid="${chosen}"]`).scrollIntoView({ block: 'nearest' });
    panelScroll.querySelector('input, select, textarea').focus();
  }

  function moveStep(macro, from, to) {
    if (from < 0 || to < 0 || to >= macro.steps.length || from === to) return;
    change(() => macro.steps.splice(to, 0, ...macro.steps.splice(from, 1)));
    render();
  }

  function removeStep(macro, step) {
    const at = macro.steps.indexOf(step);
    change(() => macro.steps.splice(at, 1));
    chosen = null;
    render();
    const next = macro.steps[Math.min(at, macro.steps.length - 1)];
    focusOn(next ? `step-${uid(next)}` : 'add-step');
    done.say(`Deleted the step ${TYPES[step.type]?.[0] ?? step.type}.`, () => travel(past, future));
  }

  // keys: the row was pressed with the keyboard. A second press goes to its fields.
  function chooseStep(step, keys) {
    if (chosen === uid(step) && !adding) {
      if (keys) panelScroll.querySelector('input, select, textarea')?.focus();
      return;
    }
    chosen = uid(step);
    adding = false;
    shut = false;
    typing = null;
    render();
  }

  function toggleAdd(macro) {
    if (adding) {
      closePanel();
      return;
    }
    if (macro.steps.length >= MAX_STEPS) return;
    adding = true;
    shut = false;
    st.reset();
    render();
    st.finder.focus();
  }

  // Back from the list to what was there, or from a step to the macro.
  function closePanel() {
    if (adding) {
      adding = false;
      render();
      focusOn('add-step');
    } else if (chosen !== null) {
      const id = chosen;
      chosen = null;
      render();
      focusOn(`step-${id}`);
    }
  }

  function stepRow(macro, step, index) {
    const id = uid(step);
    const num = el('span', { class: 'm-num', draggable: 'true', onClick: () => chooseStep(step) },
      icon('grip'), el('span', {}, String(index + 1)));
    const head = el('button', {
      type: 'button',
      class: 'm-head',
      'aria-current': chosen === id ? 'true' : null,
      'data-focus': `step-${id}`,
      onClick: (e) => chooseStep(step, e.detail === 0),
    }, el('span', { class: 'glyph' }, PICTURES[step.type] && icon(PICTURES[step.type])),
    twoLines(TYPES[step.type]?.[0] ?? step.type, summary(step, macro)));
    const row = el('div', { class: 'm-row' }, num, head, el('span', { class: 'm-lamp' }));
    const item = el('li', { class: 'm-step', 'data-uid': id }, row);

    num.addEventListener('dragstart', (e) => {
      dragged = id;
      // Some browsers start no drag without data.
      e.dataTransfer.setData('text/plain', '');
      e.dataTransfer.effectAllowed = 'move';
      e.dataTransfer.setDragImage(row, e.offsetX, e.offsetY);
    });
    num.addEventListener('dragend', () => {
      dragged = null;
      markDrop(null);
    });
    item.addEventListener('dragover', (e) => {
      if (dragged === null) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
      markDrop(item);
    });
    item.addEventListener('dragleave', (e) => {
      if (!item.contains(e.relatedTarget)) item.removeAttribute('data-drop');
    });
    item.addEventListener('drop', (e) => {
      if (dragged === null) return;
      e.preventDefault();
      const from = macro.steps.findIndex((s) => uid(s) === dragged);
      dragged = null;
      markDrop(null);
      moveStep(macro, from, index);
    });
    return item;
  }

  function markDrop(target) {
    for (const item of editor.querySelectorAll('.m-step')) item.toggleAttribute('data-drop', item === target);
  }

  // --- The test run ---

  // The line about the last test: what it came to, or why nothing started.
  function paintLast(macro, test) {
    const state = verdict(test);
    const run = test?.run;
    const of = test?.steps.length;
    const views = test?.views ?? [];
    // Only of a run that has ended: the line is announced each time it changes.
    const all = state === 'passed' || state === 'failed' ? lasted(views) : 0;
    const built = `${macro.id} ${state} ${run?.step} ${run?.status} ${of} ${test?.failed} ${all}`;
    if (built !== lastShown) {
      lastShown = built;
      let head = [];
      if (state === 'running' && run?.step) {
        head = [el('b', {}, `Running step ${run.step} of ${of}.`), ' The key on the phone shows the same.'];
      } else if (state === 'failed') {
        const stopped = run.status === 'failed';
        const at = stopped ? run.step : test.failed[0];
        // A run that could not start has no time to tell.
        head = [
          el('b', {}, `Failed at step ${at} of ${of},`),
          at ? ` after ${spent(lasted(views.slice(0, at)))}.` : ' before the first step.',
          stopped ? skipped(at, of) : '',
        ];
      } else if (state === 'passed') {
        head = [el('b', {}, 'Passed.'), ` ${NUMBERS[of] ?? of} ${of === 1 ? 'step' : 'steps'} in ${spent(all)}.`];
      } else if (state === 'stopped') {
        head = [el('b', {}, run.step ? `Stopped at step ${run.step} of ${of}.` : 'Stopped before the first step.')];
      }
      lastHead.replaceChildren(...head);
      last.dataset.state = state;
      if (state === 'running') lastMark.replaceChildren(el('i', { class: 'dot' }));
      else if (state === 'failed') lastMark.replaceChildren(icon('x'));
      else lastMark.replaceChildren(state === 'passed' ? icon('check') : icon('warn'));
    }
    // At the right: how long the run has taken so far, or when it ended.
    let when = '';
    if (state === 'running') when = run?.step ? took(lasted(views)) : '';
    else if (state && run.endedAt) when = clock.format(run.endedAt);
    if (lastWhen.textContent !== when) lastWhen.textContent = when;
    // The error of a step that failed stands under it, and is not shown twice.
    const under = state === 'failed' && views.some((view, i) => view.status === 'failed' && view.error
      && macro.steps.some((step) => uid(step) === test.steps[i]));
    result.classList.toggle('m-heard', under);
    const message = test?.message ?? '';
    if (result.textContent !== message) result.textContent = message;
    last.hidden = !lastHead.textContent && !message;
  }

  // The word on a step's row is written only when it changes; a time that still
  // goes on is written beside it.
  function paintRow(item, { lamp = '', word = '', time = '', reason = '', later = false }) {
    const node = item.querySelector('.m-lamp');
    const shows = `${lamp} ${word}`;
    if (shows !== (item.dataset.shows ?? ' ')) {
      item.dataset.shows = shows;
      if (lamp) item.dataset.lamp = lamp;
      else delete item.dataset.lamp;
      item.toggleAttribute('data-later', later);
      let sign = null;
      if (lamp === 'busy') sign = el('i', { class: 'dot' });
      else if (lamp) sign = icon(lamp === 'ok' ? 'check' : 'x');
      const words = reason ? el('span', { class: 'm-skip' }, word, el('small', {}, reason)) : word;
      node.replaceChildren(...(word ? [sign, words, el('span', { class: 'm-took' })].filter(Boolean) : []));
    }
    const at = node.querySelector('.m-took');
    if (at && at.textContent !== time) at.textContent = time;
  }

  // Under a failed step. It is built again only when what it says changes.
  function paintCause(item, why) {
    const node = item.querySelector('.m-why');
    const built = why && (why.error || why.lines.length) ? JSON.stringify(why) : '';
    if (built === (node?.dataset.built ?? '')) return;
    node?.remove();
    if (!built) return;
    const lines = why.lines.length > 0 && el('pre', {
      class: 'code wrap', tabindex: '0', role: 'group', 'aria-label': `Last lines from step ${why.from}`,
    // The last line a command printed before the wait failed is its error.
    }, why.lines.slice(0, -1).map((line) => `${line}\n`), el('span', { class: 'm-err' }, why.lines.at(-1)));
    const says = [why.error, lines && `The last lines from step ${why.from}, which was left running:`];
    item.append(el('div', { class: 'm-why', 'data-built': built },
      el('p', {}, says.filter(Boolean).join(' ')), lines || null));
    if (lines) lines.scrollTop = lines.scrollHeight;
  }

  // Shows the run of the macro on screen, without rebuilding anything.
  function paint() {
    paintStates();
    const macro = current();
    const nodes = editor.querySelector('.m-test');
    const start = nodes?.querySelector('.m-start');
    if (!macro || !start) return;
    const test = tests.get(macro.id);
    const stop = nodes.querySelector('.m-stop');
    const hadFocus = document.activeElement === start || document.activeElement === stop;
    if (hadFocus && test?.pending) nodes.dataset.held = '';
    start.hidden = !!test?.running || !!macro.off; // what is switched off is not tried
    start.disabled = !!test?.pending;
    start.lastChild.textContent = test?.run ? 'Test again' : 'Test';
    stop.hidden = !test?.running;
    // A disabled button loses the focus, so it is given back once Test is over.
    const back = 'held' in nodes.dataset && !test?.pending && document.activeElement === document.body;
    if (hadFocus || back) (stop.hidden ? start : stop).focus({ preventScroll: true });
    if (!test?.pending) delete nodes.dataset.held;
    paintLast(macro, test);
    const tail = (test?.tail ?? []).join('\n');
    output.hidden = !tail;
    if (output.textContent !== tail) {
      output.textContent = tail;
      output.scrollTop = output.scrollHeight;
    }
    for (const item of editor.querySelectorAll('.m-step')) {
      const i = test?.steps.indexOf(Number(item.dataset.uid)) ?? -1;
      const state = stepState(test, i);
      paintRow(item, state);
      paintCause(item, state.lamp === 'bad' ? causeOf(test, i) : null);
    }
  }

  // A run would leave out a step that is not saved, so nothing starts while the
  // macro has one. The first is chosen.
  function heldBack(macro, test) {
    const at = macro.steps.findIndex(heldStep);
    if (at < 0) return false;
    chosen = uid(macro.steps[at]);
    adding = false;
    test.pending = false;
    test.message = `Fill in step ${at + 1} first`;
    render();
    return true;
  }

  async function runTest(id) {
    // steps, waits: the steps as they were sent; views: what the program says of each.
    const test = {
      pending: true, running: false, runId: '', run: null, tail: [], message: '', steps: [], waits: [], views: [],
    };
    tests.set(id, test);
    if (heldBack(config.macros.find((m) => m.id === id), test)) return;
    paint();
    try {
      await whenSaved();
    } catch (err) {
      test.pending = false;
      test.message = err.message;
      if (alive && err.path) mark(err.path, err.message, true);
      repaint?.();
      return;
    }
    const macro = config.macros.find((m) => m.id === id);
    // Nothing starts once the page has been left or the macro is gone.
    if (!alive || !macro || tests.get(id) !== test) {
      if (tests.get(id) === test) tests.delete(id);
      repaint?.();
      return;
    }
    // A step may have been added while the save was awaited.
    if (heldBack(macro, test)) return;
    test.steps = macro.steps.map(uid);
    test.waits = macro.steps.map((step) => step.type === 'wait.port' || step.type === 'wait.http');
    try {
      const answer = await api.post('/admin/macro/run', { macroId: id });
      if (answer.runId) {
        test.runId = answer.runId;
        test.running = true;
      } else {
        test.message = answer.message || (answer.status === 'busy' ? 'Already running' : '');
      }
    } catch (err) {
      test.message = err.message;
    }
    test.pending = false;
    repaint?.();
    follow(api, id, test);
  }

  async function stopTest(id) {
    const test = tests.get(id);
    try {
      await api.post('/admin/macro/cancel', { runId: test.runId });
    } catch (err) {
      test.message = err.message;
      repaint?.();
    }
  }

  // --- The middle ---

  // Why the macro was not deleted: under the bar, in sight however far the page
  // is scrolled.
  function paintHeld(macro) {
    const users = macro && refused === macro.id ? usersOf(macro) : [];
    const built = users.length ? JSON.stringify([macro.name, users.map((u) => [u.key.id, u.key.label, u.page.name])]) : '';
    if (built === heldShown) return;
    heldShown = built;
    if (!users.length) {
      held.replaceChildren();
      return;
    }
    const one = users.length === 1;
    held.replaceChildren(cannot({
      kind: 'warn',
      title: [named(macro.name), ' can\'t be deleted yet'],
      text: [
        one ? 'One key runs it: ' : `${users.length} keys run it: `,
        place(users[0]),
        !one && ` and ${users.length - 1} more`,
        one ? '. Remove that key first, or give it another macro.'
          : '. Remove those keys first, or give them another macro.',
      ],
      acts: [
        el('button', { type: 'button', class: 'btn', 'data-focus': 'held-open', onClick: () => openKey(users[0]) },
          'Open the key'),
        el('button', {
          type: 'button',
          class: 'btn quiet',
          'data-focus': 'held-close',
          onClick: () => {
            refused = null;
            render();
            focusDelete();
          },
        }, 'Close'),
      ],
    }));
  }

  // When the macro starts, in words.
  function starts(macro) {
    const users = usersOf(macro);
    const [first] = users;
    const more = users.length - 1;
    return el('div', { class: 'm-starts' }, icon('key'), el('div', {},
      first ? el('p', {}, `Starts when you ${first.key.hold ? 'hold' : 'tap'} `, place(first, { tag: 'b' }),
        more > 0 && ` and ${many(more, 'more key')}`)
        : el('p', {}, 'It is not on a key yet.'),
      first && scripted().has(macro.id) && el('small', {}, 'A macro that runs a command asks for a hold on its keys.')),
    first && el('button', { type: 'button', class: 'act link', 'data-focus': 'open-key', onClick: () => openKey(first) },
      'Open the key'));
  }

  // While there is no macro: what one is, and where to start.
  function firstMacro() {
    return el('div', { class: 'm-first' },
      el('h2', {}, 'Several steps from one key'),
      el('p', {}, 'Open your editor, start the site, wait until it answers, open it in the browser. One hold on the phone.'),
      el('h3', {}, 'Start from one of these'),
      el('ul', {}, FIRST.map((id) => STARTERS.find((s) => s.id === id)).map((starter) => el('li', {}, el('button', {
        type: 'button',
        class: 'm-starter',
        'data-focus': `starter-${starter.id}`,
        disabled: apps === null,
        onClick: () => useStarter(starter),
      }, el('span', { class: 'tile' }, symbol(starter.icon, 16)), twoLines(starter.name, starter.note),
      icon('chev'))))),
      note(null, el('b', {}, 'A macro runs on this computer with all your rights.'),
        ' A key that runs a command asks for a hold unless you change that.'),
      el('p', { class: 'error', role: 'alert' }, appsError));
  }

  // "Add a step", with how many there are.
  function addButton(macro) {
    const n = macro.steps.length;
    const full = n >= MAX_STEPS;
    const tag = count(n, MAX_STEPS);
    tag.id = 'm-steps-count';
    tag.setAttribute('aria-hidden', 'true');
    return el('div', { class: 'm-addstep' }, el('button', {
      type: 'button',
      class: 'btn m-plus',
      'data-focus': 'add-step',
      'aria-expanded': String(adding),
      'aria-disabled': full && 'true',
      'aria-describedby': full ? stepLimit.id : tag.id,
      onClick: () => toggleAdd(macro),
    }, icon('plus'), el('span', {}, 'Add a step'), tag), full && stepLimit);
  }

  function renderEditor() {
    const macro = current();
    paintPicker(macro);
    paintHeld(macro);
    if (!macro) {
      bar.replaceChildren(picker, el('div', { class: 'end m-test' }, undo, redo));
      flow.replaceChildren(firstMacro());
      return;
    }
    const project = config.projects.find((p) => p.id === macro.project);
    const full = config.macros.length >= MAX_MACROS;
    const sep = () => el('div', { class: 'sep' });
    const button = (focus, text, onClick, attrs) => el('button', {
      type: 'button', 'data-focus': focus, onClick, ...attrs,
    }, text);
    bar.replaceChildren(...[
      picker,
      el('span', { class: 'tile m-own' }, picture(macro, 16)),
      el('h2', { title: macro.name }, macro.name),
      project && el('span', { class: 'tag m-project' }, 'project: ', named(project.name)),
      el('div', { class: 'end m-test' },
        undo, redo, sep(),
        button('duplicate', 'Duplicate', () => duplicate(macro), {
          class: 'btn quiet m-wide',
          'aria-disabled': full && 'true',
          'aria-describedby': full && macroLimit.id,
          title: full && `${MAX_MACROS} macros is the most`,
        }),
        button('delete-macro', 'Delete', () => remove(macro),
          { class: refused === macro.id ? 'btn quiet m-wide pressed' : 'btn quiet m-wide', 'data-danger': true }),
        more.node,
        sep(),
        el('button', {
          type: 'button', class: 'btn m-start', 'data-main': true, 'data-focus': 'test', onClick: () => runTest(macro.id),
        }, icon('play'), el('span', {}, 'Test')),
        button('stop', 'Stop', () => stopTest(macro.id), { class: 'btn m-stop', 'data-danger': true, hidden: true })),
    ].filter(Boolean));
    flow.replaceChildren(...[
      macro.off && offBlock('Switched off', `${uid(macro)}.off`, () => openAt('deck', { off: macro.id })),
      st.errorFor(macro, '*'),
      last,
      output,
      starts(macro),
      el('ol', { class: 'm-steps' }, macro.steps.map((step, i) => stepRow(macro, step, i))),
      st.errorFor(macro, 'steps'),
      addButton(macro),
      el('p', { class: 'error', role: 'alert' }, appsError),
    ].filter(Boolean));
    paint();
  }

  // --- The right panel ---

  function newIcon(type, macro) {
    switch (type) {
      case 'app': return { type, value: apps?.[0]?.id ?? '' };
      case 'symbol': return { type, value: 'run' };
      case 'text': return { type, value: short(macro.name, 2) };
      default: return { type };
    }
  }

  function iconValue(macro) {
    const { icon: own } = macro;
    if (own.type === 'app') {
      return st.choice(macro, 'icon.value', 'App', own.value, (apps ?? []).map((a) => [a.id, a.name]),
        (value) => { macro.icon = { type: 'app', value }; });
    }
    if (own.type === 'symbol') {
      const grid = el('div', { class: 'm-symbols', role: 'group', 'aria-label': 'Symbol' }, Object.keys(SYMBOLS).map((name) => el('button', {
        type: 'button',
        'aria-label': name,
        'aria-pressed': String(own.value === name),
        'data-on': own.value === name,
        'data-focus': `symbol-${name}`,
        onClick: () => {
          if (own.value === name) return;
          change(() => { macro.icon = { type: 'symbol', value: name }; });
          render();
        },
      }, symbol(name, 24))));
      return el('div', { class: 'field' }, el('span', { class: 'm-label', 'aria-hidden': 'true' }, 'Symbol'), grid);
    }
    if (own.type === 'text') {
      const input = st.line();
      input.addEventListener('input', () => {
        if (Array.from(input.value).length > 3) input.value = short(input.value, 3);
      });
      return st.typed(macro, 'icon.value', 'Text', input, own.value,
        (value) => { macro.icon = { type: 'text', value }; }, { then: () => showName(macro) });
    }
    return null;
  }

  // Shows the name and the picture wherever else they stand, and leaves the
  // fields alone.
  function showName(macro) {
    renderList();
    paintStates();
    paintPicker(macro);
    bar.querySelector('.m-own').replaceChildren(picture(macro, 16));
    for (const node of [bar.querySelector('h2'), panelHead.querySelector('h2')]) {
      node.textContent = macro.name;
      node.title = macro.name;
    }
  }

  // Its panel is shown again by the macro in the list, or by a step.
  function closeMacro(macro) {
    shut = true;
    render();
    if (picker.checkVisibility()) picker.focus();
    else focusOn(`macro-${macro.id}`);
  }

  function macroPanel(macro) {
    const users = usersOf(macro);
    return {
      label: 'The macro',
      head: [
        el('h2', { title: macro.name }, macro.name),
        el('span', { class: 'tag' }, 'macro'),
        el('div', { class: 'right' }, iconButton('close', 'Close', () => closeMacro(macro), { 'data-focus': 'close-panel' })),
      ],
      body: [
        sect(null,
          st.typed(macro, 'name', 'Name', st.line({ maxlength: 40 }), macro.name,
            (value) => { macro.name = value; }, { max: 40, then: () => showName(macro) }),
          st.choice(macro, 'project', 'Project', macro.project ?? '',
            [['', 'None'], ...config.projects.map((p) => [p.id, p.name])],
            (value) => set(macro, 'project', value),
            { about: 'Commands run in its folder, and its words can be used in steps.' }),
          st.choice(macro, 'icon', 'Icon', macro.icon.type,
            [['auto', 'Automatic'], ['app', 'App'], ['symbol', 'Symbol'], ['text', 'Text']],
            (type) => { macro.icon = newIcon(type, macro); }),
          iconValue(macro)),
        sect('Keys that run it', users.length ? el('ul', { class: 'm-keys' }, users.map((user) => el('li', {},
          icon('key'), el('span', {}, place(user, { the: 'The key' })), el('button', {
            type: 'button',
            class: 'act link',
            'data-focus': `key-${user.key.id}`,
            'aria-label': `Open ${user.key.label || 'the key'} on the page ${user.page.name}`,
            onClick: () => openKey(user),
          }, 'Open')))) : el('p', {}, 'Not on a key yet.')),
        sect('On its keys', el('p', {},
          'A macro that runs a command asks for a hold on every key that runs it. You can change that on the key.')),
      ],
    };
  }

  function renderPanel() {
    const macro = current();
    if (!macro) {
      chosen = null;
      adding = false;
    }
    const at = macro?.steps.findIndex((s) => uid(s) === chosen) ?? -1;
    if (at < 0) chosen = null;
    panel.hidden = !macro || (shut && at < 0 && !adding);
    box.classList.toggle('m-blank', panel.hidden);
    if (panel.hidden) return;
    let shows;
    if (adding) shows = st.adding(macro, at < 0 ? macro.steps.length : at + 1);
    else if (at >= 0) shows = st.panel(macro, macro.steps[at], at);
    else shows = macroPanel(macro);
    panel.setAttribute('aria-label', shows.label);
    panelHead.replaceChildren(...shows.head);
    panelFind.replaceChildren(...(shows.find ? [shows.find] : []));
    panelFind.hidden = !shows.find;
    panelScroll.replaceChildren(...shows.body.filter(Boolean));
    panelFoot.replaceChildren(...(shows.foot ?? []));
    panelFoot.hidden = !shows.foot;
  }

  // Rebuilds the page and puts the focus, the caret and the scroll back.
  function render() {
    selected = current()?.id ?? null;
    const active = box.contains(document.activeElement) ? document.activeElement : null;
    const focused = active?.dataset.focus;
    const caret = active?.matches('textarea, input[type="text"], input[type="search"]')
      ? [active.selectionStart, active.selectionEnd] : null;
    const scrolls = [macroScroll, flowScroll, panelScroll];
    const places = scrolls.map((node) => node.scrollTop);
    renderSide();
    renderEditor();
    renderPanel();
    paintStates();
    // What the panel newly shows starts at its top.
    const shows = adding ? 'add' : chosen ?? selected;
    if (shows !== subject) places[2] = 0;
    subject = shows;
    scrolls.forEach((node, i) => { node.scrollTop = places[i]; });
    const node = focused && box.querySelector(`[data-focus="${CSS.escape(focused)}"]`);
    if (node) {
      node.focus({ preventScroll: true });
      if (caret) node.setSelectionRange(...caret);
    }
    markInvalid();
  }

  // --- Page-wide input ---

  function onKeydown(e) {
    if (e.isComposing) return;
    if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === 'z') {
      // Fields that are not part of the configuration keep their own undo.
      if (e.target.dataset?.local !== undefined) return;
      e.preventDefault();
      if (e.shiftKey) travel(future, past);
      else travel(past, future);
      return;
    }
    if (e.key === 'Escape') {
      // A menu and a search with text take Escape for themselves.
      if (!e.defaultPrevented && !e.target.closest?.('[data-esc]')) closePanel();
      return;
    }
    const by = { ArrowUp: -1, ArrowDown: 1 }[e.key];
    if (!by) return;
    const found = e.target.closest?.('.m-list .item');
    if (found) {
      e.preventDefault();
      const items = [...macroList.querySelectorAll('.item')];
      const at = items.indexOf(found) + by;
      if (at < 0) finderField.focus();
      else items[at]?.focus();
      return;
    }
    const head = e.altKey && e.target.closest?.('.m-head');
    if (head) {
      e.preventDefault();
      const macro = current();
      const at = [...editor.querySelectorAll('.m-head')].indexOf(head);
      moveStep(macro, at, at + by);
    }
  }

  // A box that is reached with Tab and is not fully in view is brought into
  // view with what stands around it: the browser leaves one that shows in part.
  function onFocusin({ target }) {
    if (!byTab || !target.matches('textarea, input:not([type="checkbox"])')) return;
    const field = target.closest('.field');
    const view = target.closest('.scroll, .m-scroll');
    if (!field || !view) return;
    requestAnimationFrame(() => {
      const [at, room] = [target, view].map((node) => node.getBoundingClientRect());
      // Four pixels: the keyboard's line and its distance.
      if (at.top - 4 < room.top || at.bottom + 4 > room.bottom) field.scrollIntoView({ block: 'nearest' });
    });
  }

  const onTab = (e) => { byTab = e.key === 'Tab'; };
  const onPointer = () => { byTab = false; };

  box.addEventListener('focusin', onFocusin);
  const listeners = { keydown: onKeydown, 'deck:invalid': onInvalid };
  for (const [type, fn] of Object.entries(listeners)) document.addEventListener(type, fn);
  document.addEventListener('keydown', onTab, true);
  document.addEventListener('pointerdown', onPointer, true);

  root.append(box);
  repaint = paint;
  paintUndo();
  render();

  api.get('/admin/apps').then((list) => {
    if (!alive) return;
    apps = list;
    render();
  }, (err) => {
    if (!alive) return;
    apps = [];
    appsError = err.message;
    render();
  });

  return {
    update(next) {
      config = next;
      past = [];
      future = [];
      typing = null;
      invalid = null;
      refused = null;
      done.hush();
      paintUndo();
      render();
    },
    destroy() {
      alive = false;
      chooser.end();
      repaint = null;
      for (const [type, fn] of Object.entries(listeners)) document.removeEventListener(type, fn);
      document.removeEventListener('keydown', onTab, true);
      document.removeEventListener('pointerdown', onPointer, true);
      shelf.destroy();
      box.remove();
    },
  };
}
