// The Macros page: the macros, the steps of one and its test run, the projects
// and prompts that macros and keys use, and the reasons for a denial.

import { el, clamp, newId } from '/s/shared/dom.js';
import { symbol, SYMBOLS } from '/s/shared/symbols.js';
import { STARTERS } from './starters.js';
import { icon } from './icons.js';
import { iconButton } from './parts.js';
import { offBlock, wantOff } from './templates.js';

const MAX_MACROS = 64;
const MAX_STEPS = 30;
const MAX_REASONS = 12;
const MAX_UNDO = 50;
const POLL = 500; // ms between two looks at a test run

// step type: name, main field
const TYPES = {
  'app.open': ['Open app', 'app'],
  'path.open': ['Open file or folder', 'path'],
  'url.open': ['Open address', 'url'],
  shell: ['Run command', 'script'],
  'wait.port': ['Wait for port', 'port'],
  'wait.http': ['Wait for page', 'url'],
  'wait.app': ['Wait for app', 'app'],
  delay: ['Pause', 'ms'],
  'clipboard.set': ['Copy text', 'text'],
  'shortcut.run': ['Run shortcut', 'name'],
  system: ['System', 'op'],
  'claude.new': ['New Claude session', 'prompt'],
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

export { TYPES as STEP_TYPES, SYSTEM as CONTROLS };

const OFFERED = 'Offered when you deny a request on the phone. The agent gets your reason and goes on.';
const EXAMPLES = [
  'Explain first what this does and why.',
  'Find a way that changes fewer files.',
  "Don't install anything new.",
];

// The fields of a step that are under "More".
const MORE = ['label', 'timeoutMs', 'onError', 'detach', 'unlessPort'];

// The fields without which a new project, prompt or reason is not saved.
const NEEDED = { projects: ['name', 'path'], prompts: ['name', 'text'], reasons: ['text'] };
const lacks = (item, names) => names.some((name) => !item[name]);
const needs = (step) => [step.type === 'claude.new' ? 'project' : TYPES[step.type]?.[1]];

// What a key without a label is called.
const KEY_NAMES = {
  macro: 'Macro', 'claude.new': 'New Claude session', 'claude.prompt': 'Send prompt', 'widget.git': 'Git status',
};

// Numbers for the things on screen. A step keeps its number through undo, so
// that its row stays open and keeps its lamp.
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
        const { run, detail } = await api.get(`/admin/macro/run?id=${encodeURIComponent(test.runId)}`);
        test.run = run;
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

// The lamp of the step that has this number: busy, ok, bad or none.
function lampOf(test, id) {
  const run = test?.run;
  const n = run ? test.steps.indexOf(id) + 1 : 0;
  if (!n) return '';
  if (test.failed?.includes(n)) return 'bad';
  if (run.status === 'ok') return 'ok';
  if (n < run.step) return 'ok';
  if (n > run.step) return '';
  if (run.status === 'running') return 'busy';
  return run.status === 'failed' ? 'bad' : '';
}

const firstLine = (text) => String(text ?? '').split('\n')[0];
const short = (text, n) => Array.from(text).slice(0, n).join('');

// What a number field holds, as the whole number that is saved. 0 is "not set".
function whole(text, scale = 1) {
  const n = Math.round(Number(text) * scale);
  return Number.isNaN(n) ? 0 : clamp(n, -Number.MAX_SAFE_INTEGER, Number.MAX_SAFE_INTEGER);
}

// An optional field that is empty is left out.
function set(item, name, value) {
  if (value) item[name] = value;
  else delete item[name];
}

export function mount(root, { api, config: given, save, whenSaved }) {
  let config = given;
  let alive = true;
  let apps = null; // null until /admin/apps has answered
  let appsError = '';
  let selected = null; // ID of the macro on the right
  let tab = 'projects';
  let asking = null; // {starter, name, path, project} while a starter asks for a project
  let past = [];
  let future = [];
  let typing = null; // the field whose typing is the newest undo step
  let invalid = null; // {id, field, message} of the last refused save
  let revealed = ''; // the refusal whose field was last brought into view
  let refused = null; // {id, message} of the last refused delete
  let full = ''; // why a starter added nothing
  let dragged = null; // number of the step being dragged
  const open = new Set(); // numbers of the expanded steps
  const more = new Set(); // and of those with "More" open
  const fresh = new Set(); // numbers of items added since the page was opened
  let sent; // the items of the last save, in its order

  // The three parts are built once; render() fills them.
  const macroList = el('ul', { class: 'm-list' });
  const macroScroll = el('div', { class: 'scroll' }, macroList);
  const fullLine = el('p', { class: 'error', role: 'alert' });
  const asks = el('div', { class: 'sect', hidden: true });
  const macroFoot = el('div', { class: 'foot' });
  const tabs = el('div', { class: 'seg wide', role: 'group' });
  const sharedScroll = el('div', { class: 'scroll' });
  const sharedFoot = el('div', { class: 'foot' });
  // The two panels at the sides are one element to search in, and none to lay out.
  const side = el('div', { class: 'm-side' },
    el('aside', { class: 'panel m-macros', 'aria-label': 'Macros' },
      el('header', {}, el('h2', {}, 'Macros')), macroScroll, fullLine, asks, macroFoot),
    el('aside', { class: 'panel m-shared', 'aria-label': 'Projects, prompts and reasons' },
      el('header', {}, tabs), sharedScroll, sharedFoot));
  const bar = el('div', { class: 'bar' });
  const flow = el('div', { class: 'm-flow' });
  const flowScroll = el('div', { class: 'm-scroll' }, flow);
  const refusedLine = el('p', { class: 'error m-refusal', role: 'alert' });
  const editor = el('section', { class: 'm-editor' }, bar, refusedLine, flowScroll);
  const box = el('div', { class: 'work macros' }, side, editor);
  const undo = iconButton('undo', 'Undo', () => travel(past, future), { 'data-focus': 'undo' });
  const redo = iconButton('redo', 'Redo', () => travel(future, past), { 'data-focus': 'redo' });

  // Not disabled, so that the focus stays on them.
  function paintUndo() {
    undo.setAttribute('aria-disabled', String(!past.length));
    redo.setAttribute('aria-disabled', String(!future.length));
  }

  // --- The configuration ---

  const current = () => config.macros.find((m) => m.id === selected) ?? config.macros[0];
  const keys = () => config.profiles.flatMap((p) => p.pages).flatMap((p) => p.keys);
  const appName = (id) => apps?.find((a) => a.id === id)?.name ?? id;
  const scripted = () => new Set(config.macros
    .filter((m) => m.steps.some((s) => s.type === 'shell' && !heldStep(s)))
    .map((m) => m.id));

  // Hold turns on by itself for the keys of a macro that now runs a script.
  function holdKeys(before) {
    const now = scripted();
    for (const key of keys()) {
      const { type, macro } = key.action;
      if (type === 'macro' && now.has(macro) && !before.has(macro)) key.hold = true;
    }
  }

  // --- Items that are not filled in ---

  // A new step, project or prompt stays on screen, but is not saved yet.
  const heldStep = (step) => fresh.has(uid(step)) && lacks(step, needs(step));
  const heldItem = (list, item) => fresh.has(uid(item)) && lacks(item, NEEDED[list])
    && userOf(list, item) === undefined;
  // The projects that can be chosen.
  const listed = () => config.projects.filter((p) => !heldItem('projects', p));

  // Saves everything but the new items that are not filled in yet.
  function publish() {
    const macros = config.macros.map((m) => ({ item: m, steps: m.steps.filter((s) => !heldStep(s)) }));
    const keep = (list) => config[list].filter((item) => !heldItem(list, item));
    sent = { macros, projects: keep('projects'), prompts: keep('prompts'), reasons: keep('reasons') };
    save({
      ...config,
      projects: sent.projects,
      prompts: sent.prompts,
      reasons: sent.reasons,
      macros: macros.map(({ item, steps }) => (steps.length === item.steps.length ? item : { ...item, steps })),
    });
  }

  // --- Undo ---

  const snapshot = () => ({
    data: structuredClone({
      macros: config.macros, projects: config.projects, prompts: config.prompts, reasons: config.reasons,
    }),
    steps: config.macros.map((m) => m.steps.map(uid)),
    items: [...config.macros, ...config.projects, ...config.prompts, ...config.reasons].map(uid),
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
    full = '';
    publish();
    paintUndo();
  }

  function travel(from, to) {
    if (!from.length) return;
    to.push(snapshot());
    const before = scripted();
    const { data, steps, items } = from.pop();
    [...data.macros, ...data.projects, ...data.prompts, ...data.reasons]
      .forEach((item, i) => uids.set(item, items[i]));
    data.macros.forEach((m, i) => m.steps.forEach((step, j) => uids.set(step, steps[i][j])));
    Object.assign(config, data);
    holdKeys(before);
    typing = null;
    invalid = null;
    refused = null;
    full = '';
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

  // Marks the field that the server refused. A field that is out of sight is
  // brought into view once, or whenever a test asks for it.
  function mark(path, message, asked) {
    const match = /^(macros|projects|prompts|reasons)\[(\d+)\](?:\.steps\[(\d+)\])?(?:\.(\w+))?/.exec(path);
    // The reasons can be refused as a whole list too.
    if (!match && path !== 'reasons') return;
    const [, list = path, i, j, field = ''] = match ?? [];
    let id = 'list';
    if (match) {
      // The indexes count what was sent, which leaves out the items that are held.
      let item = (sent ?? config)[list][i];
      // A macro that was sent comes with the steps that went with it.
      const steps = item?.steps;
      if (sent && list === 'macros') item = item?.item;
      if (j !== undefined) item = steps?.[j];
      if (!item) return;
      id = uid(item);
    }
    invalid = { id, field, message };
    let hidden = false;
    if (asked || revealed !== `${path} ${message}`) {
      revealed = `${path} ${message}`;
      if (j !== undefined) {
        const under = MORE.includes(field);
        hidden = !open.has(id) || (under && !more.has(id));
        open.add(id);
        if (under) more.add(id);
      } else if (list !== 'macros' && tab !== list) {
        hidden = true;
        tab = list;
      }
    }
    if (hidden) render();
    else markInvalid();
  }

  const onInvalid = ({ detail: { path, message } }) => mark(path, message, false);

  const errorFor = (item, field) => el('p', { class: 'error', role: 'alert', 'data-mark': `${uid(item)}:${field}` });

  // --- Controls ---

  // A labelled control with room for the message of a refused save.
  function field(item, name, label, control) {
    const id = `${uid(item)}.${name}`;
    control.id = `m-${id}`;
    control.dataset.focus = id;
    return el('div', { class: 'field' }, el('label', { for: control.id }, label), control, errorFor(item, name));
  }

  const line = (attrs = {}) => el('input', { type: 'text', autocomplete: 'off', spellcheck: 'false', ...attrs });
  const area = (attrs = {}) => el('textarea', { rows: 3, ...attrs });
  const number = (attrs = {}) => el('input', { type: 'number', min: 0, class: 'm-number', ...attrs });

  // A control that is typed in. then() shows the change elsewhere.
  function typed(item, name, label, control, value, apply, then) {
    control.value = value;
    control.addEventListener('input', () => {
      change(() => apply(control.value), control.dataset.focus);
      markInvalid();
      then?.();
    });
    control.addEventListener('blur', () => { typing = null; });
    return field(item, name, label, control);
  }

  // list holds [value, text] pairs.
  function choice(item, name, label, value, list, apply) {
    const control = el('select', {}, list.map(([v, text]) => el('option', { value: v }, text)));
    if (value && !list.some(([v]) => v === value)) control.append(el('option', { value }, value));
    control.value = value;
    control.addEventListener('change', () => {
      change(() => apply(control.value));
      render();
    });
    return field(item, name, label, control);
  }

  function check(item, name, label, checked, apply) {
    const input = el('input', { type: 'checkbox', checked, 'data-focus': `${uid(item)}.${name}` });
    input.addEventListener('change', () => {
      change(() => apply(input.checked));
      markInvalid();
    });
    return el('div', {}, el('label', { class: 'row' }, input, el('span', {}, label)), errorFor(item, name));
  }

  const button = (focus, text, onClick, attrs = {}) => el('button', {
    type: 'button', class: 'btn', 'data-focus': focus, onClick, ...attrs,
  }, text);

  // A button that opens a list. entries holds [text, pick, title] lists; the
  // title may be left out.
  function menu(focus, text, entries, attrs = {}) {
    const list = el('ul', { class: 'm-menu', hidden: true }, entries.map(([name, pick, title]) => el('li', {},
      el('button', { type: 'button', title, onClick: pick }, name))));
    const toggle = button(focus, text, () => {
      const opening = list.hidden;
      closeMenus();
      if (!opening) return;
      list.hidden = false;
      toggle.setAttribute('aria-expanded', 'true');
      list.querySelector('button').focus({ preventScroll: true });
      list.scrollIntoView({ block: 'nearest' });
    }, { 'aria-expanded': 'false', ...attrs });
    return el('div', { class: 'm-add' }, toggle, list);
  }

  // Closes any open list and returns the button that opened it.
  function closeMenus() {
    let opener = null;
    for (const list of box.querySelectorAll('.m-menu:not([hidden])')) {
      list.hidden = true;
      opener = list.previousElementSibling;
      opener.setAttribute('aria-expanded', 'false');
    }
    return opener;
  }

  // --- The left column ---

  function pick(id) {
    selected = id;
    typing = null;
    refused = null;
    render();
    flowScroll.scrollTop = 0;
  }

  function addMacro() {
    const added = { id: newId('m'), name: 'New macro', icon: { type: 'auto' }, steps: [] };
    change(() => config.macros.push(added));
    pick(added.id);
    editor.querySelector('input')?.select();
  }

  function useStarter(starter) {
    const projects = listed();
    if (starter.needsProject && projects.length !== 1) {
      asking = { starter, name: '', path: '', project: projects[0]?.id };
      render();
      side.querySelector('.m-form :is(input, select)').focus();
      return;
    }
    addStarter(starter, starter.needsProject ? projects[0].id : undefined);
  }

  function addStarter(starter, projectId, project) {
    const made = starter.build({ projectId, apps: apps ?? [], newId });
    asking = null;
    if (made.macro && config.macros.length >= MAX_MACROS) {
      full = 'Too many macros';
      render();
      return;
    }
    change(() => {
      if (project) config.projects.push(project);
      if (made.macro) config.macros.push(made.macro);
      if (made.prompt) config.prompts.push(made.prompt);
    });
    if (made.macro) {
      pick(made.macro.id);
    } else {
      tab = 'prompts';
      render();
      side.querySelector('.m-items li:last-child input')?.focus();
    }
  }

  // The list of the form that asks which project a starter works in.
  function fillProjects(list) {
    const projects = listed();
    list.replaceChildren(...projects.map((p) => el('option', { value: p.id }, p.name)));
    if (!projects.some((p) => p.id === asking.project)) asking.project = projects[0]?.id;
    list.value = asking.project ?? '';
  }

  // Asks which project a starter works in, or for the folder of the first one.
  function projectForm() {
    const draft = asking;
    const input = (name, label) => {
      const id = `m-new-${name}`;
      const control = line({ id, 'data-focus': id, 'data-local': true, maxlength: name === 'name' ? 40 : null });
      control.value = draft[name];
      control.addEventListener('input', () => { draft[name] = control.value; });
      const error = el('p', { class: 'error', role: 'alert' });
      return { error, node: el('div', { class: 'field' }, el('label', { for: id }, label), control, error) };
    };
    const add = el('button', { type: 'submit', class: 'btn', 'data-main': true }, 'Add');
    const buttons = el('div', { class: 'row' }, add, button('m-cancel', 'Cancel', () => {
      asking = null;
      render();
    }));
    const formOf = (...kids) => el('form', { class: 'm-form', novalidate: true }, ...kids, buttons);
    if (listed().length) {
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

  // What still needs the item, in the words of the message, or nothing.
  function userOf(list, item) {
    if (list === 'reasons') return undefined; // only the phone's requests offer them
    const keyName = (key) => key && (key.label || KEY_NAMES[key.action.type]);
    if (list === 'macros') {
      return keyName(keys().find((k) => k.action.type === 'macro' && k.action.macro === item.id));
    }
    if (list === 'prompts') {
      return keyName(keys().find((k) => k.action.type === 'claude.prompt' && k.action.prompt === item.id));
    }
    const macro = config.macros.find((m) => m.project === item.id || m.steps.some((s) => s.project === item.id));
    return macro?.name ?? keyName(keys().find((k) => k.action.project === item.id));
  }

  function remove(list, item) {
    const user = userOf(list, item);
    if (user !== undefined) {
      refused = { id: uid(item), message: `Used by ${user}. Remove it there first.` };
      render();
      return;
    }
    const at = config[list].indexOf(item);
    change(() => config[list].splice(at, 1));
    if (list === 'macros') {
      tests.delete(item.id);
      selected = config.macros[Math.min(at, config.macros.length - 1)]?.id ?? null;
    }
    render();
  }

  const refusal = (item) => (refused?.id === uid(item)
    ? el('p', { class: 'error', role: 'alert' }, refused.message) : null);

  // The hint of a held item goes as soon as the item is complete.
  const heldHint = (list, item) => el('p', { class: 'hint', 'data-held': uid(item), hidden: !heldItem(list, item) },
    'Saved once it is filled in');
  function showHeld(list, item) {
    const node = side.querySelector(`[data-held="${uid(item)}"]`);
    if (node) node.hidden = !heldItem(list, item);
  }

  // A project that is typed in shows its name elsewhere, and may join or leave
  // the lists of projects.
  function showProject(project) {
    showHeld('projects', project);
    rebuildEditor();
    const list = side.querySelector('#m-new-project');
    if (list) fillProjects(list);
  }

  function addItem(list, item, first = 'name') {
    fresh.add(uid(item));
    change(() => config[list].push(item));
    render();
    const node = side.querySelector(`[data-focus="${uid(item)}.${first}"]`);
    node.select();
    node.scrollIntoView({ block: 'nearest' });
  }

  function projectItem(project) {
    return el('li', {},
      typed(project, 'name', 'Name', line({ maxlength: 40 }), project.name,
        (value) => { project.name = value; }, () => showProject(project)),
      typed(project, 'path', 'Folder', line(), project.path, (value) => { project.path = value; },
        () => showProject(project)),
      heldHint('projects', project),
      el('div', {}, button(`${uid(project)}.delete`, 'Delete project', () => remove('projects', project),
        { 'data-danger': true })),
      refusal(project),
      errorFor(project, '*'));
  }

  const switchedOff = (item) => item.off && offBlock('Switched off', `${uid(item)}.off`, () => {
    wantOff(item.id);
    location.hash = 'layout';
  });

  function promptItem(prompt) {
    return el('li', {},
      switchedOff(prompt),
      typed(prompt, 'name', 'Name', line({ maxlength: 40 }), prompt.name, (value) => { prompt.name = value; },
        () => showHeld('prompts', prompt)),
      typed(prompt, 'text', 'Text', area(), prompt.text, (value) => { prompt.text = value; },
        () => showHeld('prompts', prompt)),
      heldHint('prompts', prompt),
      el('div', {}, button(`${uid(prompt)}.delete`, 'Delete prompt', () => remove('prompts', prompt),
        { 'data-danger': true })),
      refusal(prompt),
      errorFor(prompt, '*'));
  }

  function reasonItem(reason) {
    const box = area({ rows: 2, maxlength: 200 });
    // A reason is one line: a break that is typed or pasted becomes a blank.
    box.addEventListener('input', () => {
      if (!/[\n\u2028\u2029]/.test(box.value)) return;
      const at = box.selectionEnd;
      box.value = box.value.replace(/[\n\u2028\u2029]/g, ' ');
      box.setSelectionRange(at, at);
    });
    return el('li', {},
      typed(reason, 'text', 'Reason', box, reason.text, (value) => { reason.text = value; },
        () => showHeld('reasons', reason)),
      heldHint('reasons', reason),
      el('div', {}, button(`${uid(reason)}.delete`, 'Delete reason', () => remove('reasons', reason),
        { 'data-danger': true })),
      errorFor(reason, '*'));
  }

  function addExamples() {
    change(() => config.reasons.push(...EXAMPLES.map((text) => ({ id: newId('rs'), text }))));
    render();
  }

  // What stands below the list of the current tab.
  function tabButtons() {
    if (tab === 'projects') {
      return [button('new-project', 'New project',
        () => addItem('projects', { id: newId('pj'), name: 'New project', path: '' }))];
    }
    if (tab === 'prompts') {
      return [button('new-prompt', 'New prompt',
        () => addItem('prompts', { id: newId('pr'), name: 'New prompt', text: '' }))];
    }
    return [
      ...(config.reasons.length === 0 ? [button('examples', 'Add examples', addExamples)] : []),
      button('new-reason', 'New reason', () => addItem('reasons', { id: newId('rs'), text: '' }, 'text'),
        { disabled: config.reasons.length >= MAX_REASONS }),
    ];
  }

  function renderSide() {
    const shown = current();
    const tabButton = (id, text) => button(`tab-${id}`, text, () => {
      tab = id;
      refused = null;
      render();
    }, { class: null, 'aria-pressed': String(tab === id) });
    // A starter is listed if it leaves something here; the others only make a key.
    const starters = STARTERS.filter((s) => {
      const made = s.build({ apps: [], newId });
      return made.macro || made.prompt;
    });
    macroList.replaceChildren(...config.macros.map((m) => el('li', {}, el('button', {
      type: 'button',
      class: 'item',
      'data-focus': `macro-${m.id}`,
      'data-id': m.id,
      'aria-current': m === shown ? 'true' : null,
      onClick: () => pick(m.id),
    }, el('span', {}, m.name), m.off && el('span', { class: 'tag' }, 'off')))));
    macroFoot.replaceChildren(
      button('new-macro', 'New macro', addMacro, { disabled: config.macros.length >= MAX_MACROS }),
      menu('starters', 'New from starter', starters.map((s) => [s.name, () => useStarter(s), s.note]),
        { disabled: apps === null }));
    if (fullLine.textContent !== full) fullLine.textContent = full;
    asks.hidden = !asking;
    asks.replaceChildren(...(asking ? [projectForm()] : []));
    tabs.replaceChildren(tabButton('projects', 'Projects'), tabButton('prompts', 'Prompts'),
      tabButton('reasons', 'Reasons'));
    sharedScroll.replaceChildren(
      ...(tab === 'reasons' ? [el('p', { class: 'dim' }, OFFERED)] : []),
      el('ul', { class: 'list m-items' },
        config[tab].map({ projects: projectItem, prompts: promptItem, reasons: reasonItem }[tab])),
      ...(tab === 'reasons' ? [el('p', { class: 'error', role: 'alert', 'data-mark': 'list:*' })] : []));
    sharedFoot.replaceChildren(...tabButtons());
  }

  // --- Steps ---

  function summary(step) {
    if (heldStep(step)) return 'Not filled in';
    const value = step[TYPES[step.type]?.[1]];
    if (!value) return '';
    if (step.type === 'app.open' || step.type === 'wait.app') return appName(value);
    if (step.type === 'system') return SYSTEM[value] ?? value;
    if (step.type === 'delay') return `${value / 1000} s`;
    return firstLine(value);
  }

  function showSummary(step) {
    const node = editor.querySelector(`.m-step[data-uid="${uid(step)}"] .m-summary`);
    if (!node) return;
    node.textContent = summary(step);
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
        const project = macro.project || listed()[0]?.id;
        return { type, ...(project && { project }), mode: 'terminal' };
      }
      default:
        return { type };
    }
  }

  function addStep(macro, type) {
    if (macro.steps.length >= MAX_STEPS) return;
    const step = newStep(macro, type);
    fresh.add(uid(step));
    change(() => macro.steps.push(step));
    open.add(uid(step));
    render();
    const body = editor.querySelector(`.m-step[data-uid="${uid(step)}"] .m-body`);
    body.querySelector('input, select, textarea').focus({ preventScroll: true });
    body.scrollIntoView({ block: 'nearest' });
  }

  function moveStep(macro, from, to) {
    if (from < 0 || to < 0 || to >= macro.steps.length || from === to) return;
    change(() => macro.steps.splice(to, 0, ...macro.steps.splice(from, 1)));
    render();
  }

  function stepFields(step) {
    const text = (name, label, control) => typed(step, name, label, control, step[name] ?? '',
      (value) => set(step, name, value), () => showSummary(step));
    const count = (name, label) => typed(step, name, label, number(), step[name] ?? '',
      (value) => set(step, name, whole(value)), () => showSummary(step));
    const appList = () => (apps ?? []).map((a) => [a.id, a.name]);
    const appChoice = () => choice(step, 'app', 'App', step.app ?? '', appList(),
      (value) => set(step, 'app', value));

    switch (step.type) {
      case 'app.open':
        return [
          appChoice(),
          choice(step, 'wait', 'Wait', step.wait ?? 'none',
            [['none', 'None'], ['running', 'Running'], ['front', 'In front']],
            (value) => set(step, 'wait', value === 'none' ? '' : value)),
        ];
      case 'path.open':
        return [
          text('path', 'Path', line()),
          choice(step, 'app', 'Open with', step.app ?? '', [['', 'None'], ...appList()],
            (value) => set(step, 'app', value)),
        ];
      case 'url.open':
      case 'wait.http':
        return [text('url', 'Address', line())];
      case 'shell': {
        const script = text('script', 'Script',
          area({ rows: 5, class: 'm-script', spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off' }));
        // Label, control, hint, message: the hint goes before the message.
        script.lastChild.before(el('p', { class: 'hint' }, el('code', {}, '$DECK_PROJECT_PATH'), ' is the project folder.'));
        return [script, text('cwd', 'Folder', line())];
      }
      case 'wait.port':
        return [count('port', 'Port')];
      case 'wait.app':
        return [appChoice()];
      case 'delay':
        return [typed(step, 'ms', 'Seconds', number({ step: '0.1' }), step.ms ? step.ms / 1000 : '',
          (value) => set(step, 'ms', whole(value, 1000)), () => showSummary(step))];
      case 'clipboard.set':
        return [text('text', 'Text', area())];
      case 'shortcut.run':
        return [text('name', 'Shortcut name', line({ maxlength: 200 }))];
      case 'system':
        return [
          choice(step, 'op', 'Control', step.op ?? '', Object.entries(SYSTEM), (value) => {
            step.op = value;
            if (value !== 'mic.mute') delete step.value;
          }),
          step.op === 'mic.mute' && choice(step, 'value', 'Mic', String(step.value ?? ''),
            [['', 'Toggle'], ['true', 'Mute'], ['false', 'Unmute']], (value) => {
              if (value) step.value = value === 'true';
              else delete step.value;
            }),
        ];
      case 'claude.new':
        return [
          choice(step, 'project', 'Project', step.project ?? '', listed().map((p) => [p.id, p.name]),
            (value) => set(step, 'project', value)),
          text('prompt', 'Prompt', area()),
          choice(step, 'mode', 'Open in', step.mode ?? '',
            [['terminal', 'Terminal'], ['background', 'Background']], (value) => set(step, 'mode', value)),
        ];
      default:
        return [];
    }
  }

  function moreFields(step) {
    const id = uid(step);
    const details = el('details', { class: 'm-more', open: more.has(id) },
      el('summary', { 'data-focus': `${id}.more` }, 'More'),
      el('div', { class: 'm-fields' },
        typed(step, 'label', 'Label', line({ maxlength: 40 }), step.label ?? '',
          (value) => set(step, 'label', value)),
        typed(step, 'timeoutMs', 'Time limit (seconds)', number(), step.timeoutMs ? step.timeoutMs / 1000 : '',
          (value) => set(step, 'timeoutMs', whole(value, 1000))),
        check(step, 'onError', 'Keep going if this fails', step.onError === 'continue',
          (on) => set(step, 'onError', on ? 'continue' : '')),
        step.type === 'shell' && [
          check(step, 'detach', 'Leave running', !!step.detach, (on) => set(step, 'detach', on)),
          typed(step, 'unlessPort', 'Skip if port is open', number(), step.unlessPort ?? '',
            (value) => set(step, 'unlessPort', whole(value))),
        ]));
    details.addEventListener('toggle', () => {
      if (details.open) more.add(id);
      else more.delete(id);
    });
    return details;
  }

  function stepRow(macro, step, index) {
    const id = uid(step);
    const toggle = () => {
      if (!open.delete(id)) open.add(id);
      render();
    };
    const num = el('span', { class: 'm-num', draggable: 'true', onClick: toggle }, icon('grip'), String(index + 1));
    const picture = el('span', { class: 'glyph' }, PICTURES[step.type] && icon(PICTURES[step.type]));
    const text = summary(step);
    const head = el('button', {
      type: 'button',
      class: 'm-head',
      'aria-expanded': String(open.has(id)),
      'data-focus': `step-${id}`,
      onClick: toggle,
    }, el('span', { class: 'm-type' }, TYPES[step.type]?.[0] ?? step.type),
    el('span', { class: 'm-summary', title: text || null }, text));
    const row = el('div', { class: 'm-row' }, num, picture, head, el('span', { class: 'm-lamp' }));
    const item = el('li', { class: 'm-step', 'data-uid': id },
      row,
      open.has(id) && el('div', { class: 'm-body' }, stepFields(step), moreFields(step), errorFor(step, '*')));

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

  // Shows the run of the macro on screen, without rebuilding anything.
  function paint() {
    const macro = current();
    const nodes = editor.querySelector('.m-test');
    if (!macro || !nodes) return;
    const test = tests.get(macro.id);
    const start = nodes.querySelector('.m-start');
    const stop = nodes.querySelector('.m-stop');
    const hadFocus = document.activeElement === start || document.activeElement === stop;
    if (hadFocus && test?.pending) nodes.dataset.held = '';
    start.hidden = !!test?.running || !!macro.off; // what is switched off is not tried
    start.disabled = !!test?.pending;
    stop.hidden = !test?.running;
    // A disabled button loses the focus, so it is given back once Test is over.
    const held = 'held' in nodes.dataset && !test?.pending && document.activeElement === document.body;
    if (hadFocus || held) (stop.hidden ? start : stop).focus({ preventScroll: true });
    if (!test?.pending) delete nodes.dataset.held;
    editor.querySelector('.m-result').textContent = test?.message ?? '';
    const output = editor.querySelector('.m-output');
    const tail = (test?.tail ?? []).join('\n');
    output.hidden = !tail;
    if (output.textContent !== tail) {
      output.textContent = tail;
      output.scrollTop = output.scrollHeight;
    }
    for (const item of editor.querySelectorAll('.m-step')) {
      const lamp = lampOf(test, Number(item.dataset.uid));
      if (lamp === (item.dataset.lamp ?? '')) continue; // a word is written only when it changes
      const node = item.querySelector('.m-lamp');
      if (lamp) {
        item.dataset.lamp = lamp;
        node.replaceChildren(lamp === 'busy' ? el('i', { class: 'dot' }) : icon(lamp === 'ok' ? 'check' : 'warn'),
          { ok: 'Passed', bad: 'Failed', busy: 'Running' }[lamp]);
      } else {
        delete item.dataset.lamp;
        node.replaceChildren();
      }
    }
  }

  // A run would leave out a step that is not saved, so nothing starts while the
  // macro has one. The first is opened.
  function heldBack(macro, test) {
    const at = macro.steps.findIndex(heldStep);
    if (at < 0) return false;
    open.add(uid(macro.steps[at]));
    test.pending = false;
    test.message = `Fill in step ${at + 1} first`;
    render();
    return true;
  }

  async function runTest(id) {
    const test = { pending: true, running: false, runId: '', run: null, tail: [], message: '', steps: [] };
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

  // --- The editor ---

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
      return choice(macro, 'icon.value', 'App', own.value, (apps ?? []).map((a) => [a.id, a.name]),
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
      return el('div', { class: 'field' }, el('label', {}, 'Symbol'), grid);
    }
    if (own.type === 'text') {
      const input = line();
      input.addEventListener('input', () => {
        if (Array.from(input.value).length > 3) input.value = short(input.value, 3);
      });
      return typed(macro, 'icon.value', 'Text', input, own.value,
        (value) => { macro.icon = { type: 'text', value }; });
    }
    return null;
  }

  function renderEditor() {
    const macro = current();
    const why = macro && refused?.id === uid(macro) ? refused.message : '';
    if (refusedLine.textContent !== why) refusedLine.textContent = why;
    if (!macro) {
      bar.replaceChildren(el('div', { class: 'end m-test' }, undo, redo));
      flow.replaceChildren(el('div', { class: 'e-empty' }, el('b', {}, 'No macros yet'),
        el('p', {}, 'A macro runs several steps from one key.')));
      return;
    }
    const name = typed(macro, 'name', 'Name', line({ maxlength: 40 }), macro.name,
      (value) => { macro.name = value; },
      () => {
        side.querySelector(`[data-id="${CSS.escape(macro.id)}"] > span`).textContent = macro.name;
        bar.querySelector('h2').textContent = macro.name;
      });
    const project = choice(macro, 'project', 'Project', macro.project ?? '',
      [['', 'None'], ...listed().map((p) => [p.id, p.name])],
      (value) => set(macro, 'project', value));
    const picture = choice(macro, 'icon', 'Icon', macro.icon.type,
      [['auto', 'Automatic'], ['app', 'App'], ['symbol', 'Symbol'], ['text', 'Text']],
      (type) => { macro.icon = newIcon(type, macro); });
    const add = menu('add-step', [icon('plus'), 'Add step'],
      Object.entries(TYPES).map(([type, [text]]) => [text, () => addStep(macro, type)]),
      { class: 'btn m-plus', disabled: macro.steps.length >= MAX_STEPS });

    const sep = () => el('div', { class: 'sep' });
    bar.replaceChildren(
      el('h2', {}, macro.name),
      el('div', { class: 'end m-test' },
        undo, redo, sep(),
        button('delete-macro', 'Delete macro', () => remove('macros', macro),
          { class: 'btn quiet', 'data-danger': true }),
        sep(),
        button('test', 'Test', () => runTest(macro.id), { class: 'btn m-start' }),
        button('stop', 'Stop', () => stopTest(macro.id), { class: 'btn m-stop', hidden: true })));
    flow.replaceChildren(...[
      switchedOff(macro),
      errorFor(macro, '*'),
      el('div', { class: 'card' }, el('div', { class: 'body' },
        el('div', { class: 'm-head-fields' }, name, project, picture), iconValue(macro))),
      el('ol', { class: 'm-steps' }, macro.steps.map((step, i) => stepRow(macro, step, i))),
      errorFor(macro, 'steps'),
      add,
      el('p', { class: 'error m-result', role: 'alert' }),
      el('pre', { class: 'code wrap m-output', tabindex: '0', hidden: true }),
      el('p', { class: 'error', role: 'alert' }, appsError),
    ].filter(Boolean));
    paint();
  }

  // Rebuilds the middle, for a name that it shows too.
  function rebuildEditor() {
    const { scrollTop } = flowScroll;
    renderEditor();
    flowScroll.scrollTop = scrollTop;
  }

  // Rebuilds the page and puts the focus, the caret and the scroll back.
  function render() {
    selected = current()?.id ?? null;
    const active = box.contains(document.activeElement) ? document.activeElement : null;
    const focused = active?.dataset.focus;
    const caret = active?.matches('textarea, input[type="text"]')
      ? [active.selectionStart, active.selectionEnd] : null;
    const scrolls = [macroScroll, sharedScroll, flowScroll];
    const places = scrolls.map((node) => node.scrollTop);
    renderSide();
    renderEditor();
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
      closeMenus()?.focus();
      return;
    }
    const by = { ArrowUp: -1, ArrowDown: 1 }[e.key];
    if (!by) return;
    const entry = e.target.closest?.('.m-menu li');
    if (entry) {
      e.preventDefault();
      const next = by < 0 ? entry.previousElementSibling : entry.nextElementSibling;
      next?.firstElementChild.focus();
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

  function onClick(e) {
    if (!e.target.closest?.('.m-add')) closeMenus();
  }

  const listeners = { keydown: onKeydown, click: onClick, 'deck:invalid': onInvalid };
  for (const [type, fn] of Object.entries(listeners)) document.addEventListener(type, fn);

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
      paintUndo();
      render();
    },
    destroy() {
      alive = false;
      repaint = null;
      for (const [type, fn] of Object.entries(listeners)) document.removeEventListener(type, fn);
      box.remove();
    },
  };
}
