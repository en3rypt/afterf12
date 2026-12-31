// Templates (spec 72.5 and 82.6): the panel that makes one from pages of a
// profile and adds one, what is switched off, and the list of it. What a
// template holds is only ever shown, as text.

import { el, clear, newId } from '/s/shared/dom.js';
import { note, sect } from './parts.js';
import { shortcutText } from './typing.js';

const MAX_BYTES = 256 * 1024; // of a template file
const TOO_LARGE = 'This file is too large for a template.';
const NOT_ONE = "This isn't a template.";
const NEW = '+'; // the choice "New project"; no ID has this sign
const PAUSE = 300; // ms after the last letter before the pasted text is read
const DIM = 'Projects are exported without name and folder. '
  + 'Read the file before you pass it on, above all commands and labels.';
const RIGHTS = 'These run with all your rights on this Mac. Turn on only what you understand.';

// --- What is switched off ---

const keysOf = (pages) => pages.flatMap((p) => p.keys);
const allKeys = (config) => config.profiles.flatMap((p) => keysOf(p.pages));

// True for a key that the Mac would not press: by its own switch, or by that of
// its macro or prompt.
export function isOff(config, key) {
  const { type, macro, prompt } = key.action;
  return !!(key.off
    || (type === 'macro' && config.macros.find((m) => m.id === macro)?.off)
    || (type === 'claude.prompt' && config.prompts.find((p) => p.id === prompt)?.off));
}

// A key that is off only because of its macro or prompt is not counted.
const offIn = (keys, macros, prompts) => [...keys, ...macros, ...prompts].filter((x) => x.off).length;
export const offCount = (config) => offIn(allKeys(config), config.macros, config.prompts);
export const offText = (n) => (n === 1 ? '1 thing is switched off' : `${n} things are switched off`);

// The second press of a double click is not taken: the first may have brought
// another button under the pointer.
const once = (fn) => (e) => {
  if (e.detail < 2) fn(e);
};

const button = (focus, text, onClick, attrs = {}) => el('button', {
  type: 'button', class: 'btn', 'data-focus': focus, onClick, ...attrs,
}, text);

// What stands above the fields of something that is switched off. It is turned on
// in the list only, below its whole text.
export function offBlock(text, focus, onClick) {
  return el('div', { class: 'off-block' }, el('strong', {}, text), button(focus, 'Look at it', once(onClick)));
}

// How far what stands above each "Turn on" has been in view. It is kept, because
// the list is built anew after each change.
const seen = new Map(); // data-focus of the button to {mark, width, read, done}

// The box that scrolls what is above a button. In a very low window the panel is
// as high as what it holds (editor.css), and the whole view scrolls instead.
function scrollerOf(box) {
  const panel = box.closest('[data-scroll]');
  return getComputedStyle(panel).overflowY === 'visible' ? panel.closest('.work') : panel;
}

// A button below the content of box, for items. It acts only once all that is
// above it has been in view without a gap; before, it leads to what has not.
// gates gets the function that looks at this.
function gate(box, focus, label, items, act, gates) {
  const mark = JSON.stringify(items);
  let state = seen.get(focus);
  if (state?.mark !== mark) {
    state = { mark, width: 0, read: 0, done: false };
    seen.set(focus, state);
  }
  const word = () => (state.done ? label : 'Show the rest');
  const node = button(focus, word(), once(() => {
    if (state.done) {
      act();
      return;
    }
    const panel = scrollerOf(box);
    // One line of what was seen is shown again.
    const from = box.getBoundingClientRect().top + Math.max(0, state.read - 24);
    panel.scrollTop += from - panel.getBoundingClientRect().top;
    // Not on the button, so that a key held down turns on nothing.
    (box.matches('[tabindex]') ? box : box.querySelector('[tabindex]')).focus({ preventScroll: true });
  }));
  gates.push(() => {
    // In a window too narrow for the editor it is not shown, and all sizes are 0.
    if (state.done || !box.isConnected || !box.clientWidth) return;
    if (box.clientWidth !== state.width) {
      state.width = box.clientWidth; // the lines break elsewhere now
      state.read = 0;
    }
    const view = scrollerOf(box).getBoundingClientRect();
    const { top } = box.getBoundingClientRect();
    const first = Math.max(view.top, 0) - top;
    const last = Math.min(view.bottom, innerHeight) - top;
    if (first <= state.read + 1) state.read = Math.max(state.read, last);
    state.done = state.read >= node.getBoundingClientRect().top - top;
    node.textContent = word();
  });
  return node;
}

// --- The list "Switched off" ---

const HEADINGS = [
  'Apps', 'Addresses', 'Texts', 'Commands', 'Macros', 'Prompts', 'New sessions', 'Shortcuts',
  'Keyboard shortcuts', 'Typed texts', 'Other keys',
];
// The heading of a key by its action. A key of any other kind is one of "Other keys".
const HEADING_OF = {
  app: 'Apps',
  url: 'Addresses',
  clipboard: 'Texts',
  'widget.script': 'Commands',
  'claude.new': 'New sessions',
  shortcut: 'Shortcuts',
  'input.keys': 'Keyboard shortcuts',
  'input.text': 'Typed texts',
};
const ALL_AT_ONCE = ['Apps', 'Addresses']; // never anything else
const MODES = { terminal: 'Terminal', background: 'Background' };
const WAITS = { running: 'Running', front: 'In front' };

// The fields of a step, in the order the Macros page has them.
const STEP_FIELDS = {
  app: 'App',
  path: 'Path',
  url: 'Address',
  script: 'Script',
  cwd: 'Folder',
  wait: 'Wait',
  port: 'Port',
  ms: 'Seconds',
  text: 'Text',
  name: 'Shortcut name',
  op: 'Control',
  value: 'Mic',
  project: 'Project',
  prompt: 'Prompt',
  mode: 'Open in',
  label: 'Label',
  timeoutMs: 'Time limit (seconds)',
  onError: 'Keep going if this fails',
  detach: 'Leave running',
  unlessPort: 'Skip if port is open',
};

const part = (label, ...kids) => el('div', { class: 'off-field' }, el('span', { class: 'dim' }, label), ...kids);
const wholeText = (value) => el('div', { class: 'off-text' }, String(value));
const command = (value) => el('pre', { class: 'code wrap off-text' }, value);

// apps is null until it is known which there are. keyName, stepTypes, controls
// and runs are the editor's own names. turnOn takes what is to be turned on and
// the row where it was asked for. gates gets the looks of the buttons.
export function offList({ config, apps, keyName, stepTypes, controls, runs, turnOn, gates }) {
  const projectName = (id) => config.projects.find((p) => p.id === id)?.name ?? id;
  // Name and ID, and whether this Mac has the app.
  const appLines = (id) => {
    const app = apps?.find((a) => a.id === id);
    return [
      el('div', { class: 'off-text' }, app && el('div', {}, app.name), el('div', {}, id)),
      apps && !app && el('div', { class: 'error' }, 'Not on this Mac'),
    ].filter(Boolean);
  };
  const places = config.profiles.flatMap((p) => p.pages.flatMap((g) => g.keys.map(
    (key) => ({ key, where: `${p.name}, ${g.name}` }),
  )));
  const whereUsed = (test) => [...new Set(places.filter(({ key }) => test(key.action)).map((p) => p.where))];

  // Where a key may type or press its shortcut; none and "*" are any app.
  const onlyIn = (id) => part('Only in', ...(id && id !== '*' ? appLines(id) : [wholeText('Any app')]));

  function keyDetails({ action }) {
    switch (action.type) {
      case 'input.keys':
        return [part('Key', wholeText(shortcutText(action.keys))), onlyIn(action.app)];
      case 'input.text':
        return [
          part('Text', wholeText(action.text)),
          // A tick says it all by its name.
          action.enter && el('div', { class: 'dim' }, 'Press Return at the end'),
          onlyIn(action.app),
        ];
      case 'app':
        return [part('App', ...appLines(action.app))];
      case 'url':
        return [part('Address', wholeText(action.url))];
      case 'clipboard':
        return [part('Text', wholeText(action.text))];
      case 'shortcut':
        return [
          part('Shortcut name', wholeText(action.name)),
          el('p', {}, 'Runs whatever Shortcut of this name you have'),
        ];
      case 'claude.new':
        return [
          action.project && part('Project', wholeText(projectName(action.project))),
          action.prompt && part('Prompt', wholeText(action.prompt)),
          part('Open in', wholeText(MODES[action.mode] ?? action.mode ?? MODES.terminal)),
        ];
      case 'widget.script':
        return [
          part('Command', command(action.script)),
          part('Folder', wholeText(action.project ? projectName(action.project) : 'Home folder')),
          part('Runs', wholeText(new Map(runs).get(String(action.every ?? '')) ?? `Every ${action.every} seconds`)),
        ];
      default:
        return [];
    }
  }

  // One field of a step, with its value as the Macros page names it.
  function stepField(step, name) {
    const value = step[name];
    const label = name === 'app' && step.type === 'path.open' ? 'Open with' : STEP_FIELDS[name] ?? name;
    switch (name) {
      case 'app': return part(label, ...appLines(value));
      case 'script': return part(label, command(value));
      // A tick says it all by its name.
      case 'onError': return value === 'continue' ? el('div', { class: 'dim' }, label) : part(label, wholeText(value));
      case 'detach': return el('div', { class: 'dim' }, label);
      case 'wait': return part(label, wholeText(WAITS[value] ?? value));
      case 'ms':
      case 'timeoutMs': return part(label, wholeText(value / 1000));
      case 'op': return part(label, wholeText(controls[value] ?? value));
      case 'value': return part(label, wholeText(value ? 'Mute' : 'Unmute'));
      case 'project': return part(label, wholeText(projectName(value)));
      case 'mode': return part(label, wholeText(MODES[value] ?? value));
      default: return part(label, wholeText(value));
    }
  }

  function stepRow(step) {
    const known = Object.keys(STEP_FIELDS);
    // A field that this list does not know is shown too, under its own name.
    const names = [...known, ...Object.keys(step).filter((name) => name !== 'type' && !known.includes(name))];
    return el('li', {},
      el('strong', {}, stepTypes[step.type]?.[0] ?? step.type),
      names.filter((name) => step[name] !== undefined && step[name] !== '').map((name) => stepField(step, name)),
      step.type === 'system' && step.op === 'mic.mute' && step.value === undefined
        && part('Mic', wholeText('Toggle')));
  }

  const entries = new Map(HEADINGS.map((heading) => [heading, []]));
  const add = (heading, item, name, where, details) => entries.get(heading).push({ item, name, where, details });
  for (const { key, where } of places) {
    if (!key.off) continue;
    add(HEADING_OF[key.action.type] ?? 'Other keys', key, keyName(key), [where], keyDetails(key));
  }
  for (const macro of config.macros.filter((m) => m.off)) {
    add('Macros', macro, macro.name, whereUsed((a) => a.type === 'macro' && a.macro === macro.id), [
      macro.project && part('Project', wholeText(projectName(macro.project))),
      el('ol', { class: 'off-steps' }, macro.steps.map(stepRow)),
    ]);
  }
  for (const prompt of config.prompts.filter((p) => p.off)) {
    add('Prompts', prompt, prompt.name, whereUsed((a) => a.type === 'claude.prompt' && a.prompt === prompt.id),
      [part('Text', wholeText(prompt.text))]);
  }

  // "Turn on" stands below the whole of what it turns on.
  function row({ item, name, where, details }) {
    const node = el('li', { class: 'off-item', tabindex: '-1', 'data-focus': `off:${item.id}` },
      el('strong', {}, name),
      where.map((text) => el('div', { class: 'dim' }, text)),
      details.filter(Boolean));
    node.append(gate(node, `on:${item.id}`, 'Turn on', [item], () => turnOn([item], node), gates));
    return node;
  }

  function section(heading) {
    const listed = entries.get(heading);
    const rows = listed.map(row);
    const node = sect(heading, el('ul', { class: 'list' }, rows));
    if (ALL_AT_ONCE.includes(heading) && listed.length > 1) {
      node.append(gate(node, `all:${heading}`, `Turn on all ${listed.length}`, listed.map((e) => e.item),
        () => turnOn(listed.map((e) => e.item), rows[0]), gates));
    }
    return node;
  }

  return [
    ['Commands', 'Macros', 'Keyboard shortcuts', 'Typed texts'].some((heading) => entries.get(heading).length > 0)
      && sect(null, note('warn', RIGHTS)),
    ...HEADINGS.filter((heading) => entries.get(heading).length).map(section),
  ].filter(Boolean);
}

// --- The panel "Templates" ---

// config, profile and apps give what the editor has now; apps is null until it
// is known which there are. current is false once the panel is left. add runs
// what adds a template as one step of undo.
export function templatesView({
  api, config, profile, apps, whenSaved, limits, current, add, showOff,
}) {
  // Making one
  const unticked = new Set(); // pages that are left out
  let file = null; // {text, notes, leftOut, name, mark} as it is shown
  let asked = 0; // counts the requests for the file
  let drawnFile = null;
  let drawnPages = '';
  // Using one
  let parts = null; // what was read
  let reads = 0;
  let waiting = 0; // the pause after typing
  const places = new Map(); // hole ID to '', a project's ID or NEW
  const projects = new Map(); // hole ID to the new project as typed
  let way = 'profile';
  let checking = false; // the folders of new projects are being looked at
  let added = null; // {count, page} after "Add"

  const input = (id, attrs, tag = 'input') => el(tag, {
    id, 'data-focus': id, 'data-local': true, autocomplete: 'off', ...attrs,
  });
  const field = (label, control, ...rest) => el('div', { class: 'field' },
    el('label', { for: control.id }, label), control, ...rest);

  const pages = el('ul', { class: 'list' });
  const name = input('tpl-name', { type: 'text', maxlength: 40 });
  const about = input('tpl-note', { rows: 3, maxlength: 300 }, 'textarea');
  const makeError = el('p', { class: 'error', role: 'alert' });
  const shown = el('div', { class: 'tpl-part' });
  const chooser = el('input', { type: 'file', accept: '.json,application/json', hidden: true });
  const paste = input('tpl-paste', { rows: 3, spellcheck: 'false' }, 'textarea');
  const readError = el('p', { class: 'error', role: 'alert' });
  const found = el('div', { class: 'tpl-part', 'aria-live': 'polite' });

  const node = el('div', { class: 'tpl' },
    el('section', { class: 'sect tpl-part' },
      el('h3', {}, 'Make a template'),
      el('div', { class: 'field' }, el('label', {}, 'Pages'), pages),
      field('Name', name),
      field('What it is for', about),
      button('tpl-show', 'Show the file', showFile),
      makeError,
      shown),
    el('section', { class: 'sect tpl-part' },
      el('h3', {}, 'Use a template'),
      button('tpl-choose', 'Choose a file', () => {
        chooser.value = '';
        chooser.click();
      }),
      chooser,
      field('or paste it here', paste),
      readError,
      found));

  // Puts the focus back on a control that was built anew.
  function keep(build) {
    const focused = node.contains(document.activeElement) ? document.activeElement.dataset.focus : null;
    build();
    if (focused && document.activeElement?.dataset.focus !== focused) {
      node.querySelector(`[data-focus="${CSS.escape(focused)}"]`)?.focus({ preventScroll: true });
    }
  }

  // --- Making one ---

  const stored = () => JSON.stringify([config().profiles, config().macros, config().prompts]);

  // What is shown is of other choices, so it goes.
  function unshow() {
    asked++;
    file = null;
    makeError.textContent = '';
    drawFile();
  }
  name.addEventListener('input', unshow);
  about.addEventListener('input', unshow);

  function drawPages() {
    const { id, pages: list } = profile();
    const mark = JSON.stringify([id, list.map((p) => [p.id, p.name])]);
    if (mark === drawnPages) return;
    drawnPages = mark;
    clear(pages).append(...list.map((p) => {
      const tick = el('input', { type: 'checkbox', checked: !unticked.has(p.id), 'data-focus': `tpl-page:${p.id}` });
      tick.addEventListener('change', () => {
        if (tick.checked) unticked.delete(p.id);
        else unticked.add(p.id);
        unshow();
      });
      return el('li', {}, el('label', { class: 'row' }, tick, el('span', {}, p.name)));
    }));
  }

  async function showFile() {
    unshow();
    const mine = asked;
    try {
      await whenSaved(); // the Mac makes the file from what is saved
      const mark = stored();
      const request = {
        profile: profile().id,
        pages: profile().pages.filter((p) => !unticked.has(p.id)).map((p) => p.id),
        name: name.value,
        note: about.value,
      };
      const answer = await api.post('/admin/template/export', request);
      // A file of what was changed meanwhile is not shown.
      if (mine !== asked || !current() || mark !== stored()) return;
      file = { ...answer, name: request.name.trim(), mark };
    } catch (err) {
      if (mine !== asked || !current()) return;
      makeError.textContent = err.message;
    }
    drawFile();
  }

  function saveFile() {
    const url = URL.createObjectURL(new Blob([file.text], { type: 'application/json' }));
    el('a', { href: url, download: `${file.name}.deck.json` }).click();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
  }

  async function copy() {
    makeError.textContent = '';
    try {
      await navigator.clipboard.writeText(file.text);
    } catch (err) {
      makeError.textContent = err.message;
    }
  }

  function drawFile() {
    if (drawnFile === file) return;
    drawnFile = file;
    clear(shown);
    if (!file) return;
    const noted = new Set(file.notes.map((n) => n.line));
    const lines = file.text.replace(/\n$/, '').split('\n')
      .map((line, i) => el('span', { 'data-note': noted.has(i + 1) }, `${line}\n`));
    shown.append(...[
      ...file.leftOut.map((sentence) => el('p', {}, sentence)),
      file.notes.length > 0 && el('ul', {}, file.notes.map((n) => el('li', {}, `Line ${n.line}: ${n.what}`))),
      el('pre', { class: 'code wrap tpl-file', tabindex: '0', 'data-focus': 'tpl-file' }, lines),
      el('p', { class: 'dim' }, DIM),
      el('div', { class: 'row' }, button('tpl-save', 'Save file', saveFile), button('tpl-copy', 'Copy', copy)),
    ].filter(Boolean));
  }

  // --- Using one ---

  function forget() {
    clearTimeout(waiting);
    reads++;
    parts = null;
    added = null;
    checking = false;
    places.clear();
    projects.clear();
    way = 'profile';
    readError.textContent = '';
    drawFound();
  }

  // Asks the Mac what the text holds. Nothing of it runs or opens.
  async function read(text) {
    forget();
    const mine = reads;
    let answer;
    try {
      let content;
      try {
        content = await text;
      } catch {
        throw { message: NOT_ONE };
      }
      answer = await api.post('/admin/template/read', { text: content });
    } catch (err) {
      if (mine === reads && current()) readError.textContent = err.message;
      return;
    }
    if (mine !== reads || !current()) return;
    parts = answer;
    drawFound();
  }

  function takeFile(chosen) {
    if (!chosen) return;
    paste.value = '';
    if (chosen.size > MAX_BYTES) {
      forget();
      readError.textContent = TOO_LARGE;
      return;
    }
    // The text goes to the Mac as it is, so bytes that are no text do not pass.
    read(chosen.arrayBuffer().then((bytes) => new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes)));
  }

  chooser.addEventListener('change', () => takeFile(chooser.files[0]));
  paste.addEventListener('input', () => {
    forget();
    if (paste.value.trim()) waiting = setTimeout(() => read(paste.value), PAUSE);
  });

  const scripts = (keys) => keys.filter((k) => k.action.type === 'widget.script').length;
  const more = (n, what) => `There is no room for ${n} more ${what}${n === 1 ? '' : 's'}`;

  // What there is room for, and what is still to choose.
  function judge() {
    const { profiles, macros } = config();
    const incoming = keysOf(parts.pages);
    const room = {
      profile: profiles.length < limits.profiles,
      pages: profile().pages.length + parts.pages.length <= limits.pages,
    };
    const full = [
      parts.macros.length > 0 && macros.length + parts.macros.length > limits.macros
        && more(parts.macros.length, 'macro'),
      scripts(incoming) > 0 && scripts(allKeys(config())) + scripts(incoming) > limits.scripts
        && more(scripts(incoming), 'script key'),
    ].filter(Boolean);
    let chosen = null;
    if (room[way]) chosen = way;
    else if (room.profile) chosen = 'profile';
    else if (room.pages) chosen = 'pages';
    const unchosen = parts.projects.filter((hole) => hole.needed && !places.get(hole.id));
    return { room, full, chosen, unchosen, ok: !!chosen && !full.length && !unchosen.length };
  }

  // Looks at the new projects as the form of a starter does.
  async function checkProjects(holes) {
    let ok = true;
    for (const hole of holes) {
      const draft = projects.get(hole.id);
      draft.nameError = draft.name.trim() ? '' : 'Enter a name';
      draft.pathError = '';
      const path = draft.path.trim();
      if (draft.nameError) ok = false;
      else if (!/^~?\//.test(path)) {
        draft.pathError = 'Enter a full path';
        ok = false;
      } else {
        try {
          const info = await api.get(`/admin/path?p=${encodeURIComponent(path)}`);
          if (!info.exists || !info.dir) draft.pathError = 'Folder not found';
        } catch (err) {
          draft.pathError = err.message;
        }
        ok &&= !draft.pathError;
      }
    }
    return ok;
  }

  // Adds what was read, with the chosen projects in their places. It returns
  // the profile and the first page to show.
  function merge(mine, chosen) {
    const copy = structuredClone(mine);
    const ids = new Map(copy.projects.map((hole) => {
      if (places.get(hole.id) !== NEW) return [hole.id, places.get(hole.id) ?? ''];
      const draft = projects.get(hole.id);
      const project = { id: newId('pj'), name: draft.name.trim(), path: draft.path.trim() };
      config().projects.push(project);
      return [hole.id, project.id];
    }));
    const place = (item) => {
      if (!ids.has(item.project)) return;
      if (ids.get(item.project)) item.project = ids.get(item.project);
      else delete item.project;
    };
    for (const key of keysOf(copy.pages)) place(key.action);
    for (const macro of copy.macros) {
      place(macro);
      macro.steps.forEach(place);
    }
    config().macros.push(...copy.macros);
    config().prompts.push(...copy.prompts);
    let owner = profile();
    if (chosen === 'profile') {
      owner = { id: newId('pf'), name: copy.name.trim(), apps: [], pages: copy.pages };
      config().profiles.push(owner);
    } else {
      owner.pages.push(...copy.pages);
    }
    return { profile: owner.id, page: copy.pages[0].id };
  }

  async function submit() {
    if (checking || !judge().ok) return;
    const mine = parts;
    checking = true;
    keep(drawFound);
    const ok = await checkProjects(mine.projects.filter((hole) => places.get(hole.id) === NEW));
    if (parts !== mine || !current()) return;
    checking = false;
    // There may be less room than there was before the folders were looked at.
    const { chosen, ok: still } = judge();
    if (!ok || !still) {
      keep(drawFound);
      return;
    }
    const count = offIn(keysOf(mine.pages), mine.macros, mine.prompts);
    parts = null;
    paste.value = '';
    added = { count, page: mine.pages[0].id };
    add(() => merge(mine, chosen));
    node.querySelector('[data-focus="tpl-look"]')?.focus();
  }

  function addedLines() {
    // Undo takes the pages away again, and the line with them.
    if (!config().profiles.some((p) => p.pages.some((g) => g.id === added.page))) return [];
    const { count } = added;
    let text = 'Added.';
    if (count === 1) text = 'Added. 1 thing is switched off until you have looked at it.';
    else if (count) text = `Added. ${count} things are switched off until you have looked at them.`;
    return [el('p', { role: 'status' }, text),
      count > 0 && offCount(config()) > 0 && button('tpl-look', 'Look at them', showOff)];
  }

  function projectChoice(hole) {
    const list = [
      ['', hole.needed ? 'Choose a project' : 'No project'],
      ...config().projects.map((p) => [p.id, p.name]),
      [NEW, 'New project'],
    ];
    const value = places.get(hole.id) ?? '';
    const control = input(`tpl-${hole.id}`, {}, 'select');
    control.append(...list.map(([v, text]) => el('option', { value: v }, text)));
    control.value = value;
    control.addEventListener('change', () => {
      places.set(hole.id, control.value);
      if (control.value === NEW && !projects.has(hole.id)) {
        projects.set(hole.id, { name: '', path: '', nameError: '', pathError: '' });
      }
      keep(drawFound);
    });
    if (value !== NEW) return [field(hole.name, control)];
    const draft = projects.get(hole.id);
    const typed = (what, label, attrs) => {
      const control = input(`tpl-${hole.id}-${what}`, { type: 'text', ...attrs });
      control.value = draft[what];
      control.addEventListener('input', () => { draft[what] = control.value; });
      return field(label, control, el('p', { class: 'error', role: 'alert' }, draft[`${what}Error`]));
    };
    return [field(hole.name, control), typed('name', 'Name', { maxlength: 40 }), typed('path', 'Folder', {})];
  }

  function previewLines() {
    const installed = apps();
    const missing = installed
      ? Object.entries(parts.apps).filter(([id]) => !installed.some((a) => a.id === id)).map(([, n]) => n) : [];
    // A project that is gone is to choose again.
    for (const [hole, id] of places) {
      if (id && id !== NEW && !config().projects.some((p) => p.id === id)) places.delete(hole);
    }
    const choices = parts.projects.flatMap(projectChoice);
    const { room, full, chosen, unchosen, ok } = judge();
    const as = input('tpl-way', {}, 'select');
    as.append(
      el('option', { value: 'profile', disabled: !room.profile }, 'A new profile'),
      el('option', { value: 'pages', disabled: !room.pages }, `Pages of ${profile().name}`),
    );
    as.value = chosen ?? '';
    as.addEventListener('change', () => {
      way = as.value;
      keep(drawFound);
    });
    const count = (n, one) => `${n} ${one}${n === 1 ? '' : 's'}`;
    const pageCount = parts.pages.length;
    return [
      el('p', { class: 'tpl-text' }, el('strong', {}, parts.name)),
      parts.note && el('p', { class: 'tpl-text' }, parts.note),
      el('p', {}, [
        count(pageCount, 'page'), count(keysOf(parts.pages).length, 'key'),
        count(parts.macros.length, 'macro'), count(parts.prompts.length, 'prompt'),
      ].join(', ')),
      ...parts.leftOut.map((sentence) => el('p', {}, sentence)),
      missing.length > 0 && el('p', { class: 'tpl-text' }, `Not on this Mac: ${missing.join(', ')}`),
      ...choices,
      field('Add as', as,
        !room.profile && el('p', { class: 'error' }, 'There is no room for a new profile'),
        !room.pages && el('p', { class: 'error' }, more(pageCount, 'page')),
        full.map((sentence) => el('p', { class: 'error' }, sentence))),
      // Not disabled while the folders are looked at, so that the focus stays.
      el('button', {
        type: 'button', class: 'btn', 'data-main': true, 'data-focus': 'tpl-add',
        disabled: !ok, 'aria-disabled': checking && 'true', onClick: once(submit),
      }, 'Add'),
      ...unchosen.map((hole) => el('p', { class: 'dim' }, `Choose a project for ${hole.name}`)),
    ];
  }

  function drawFound() {
    let lines = [];
    if (added) lines = addedLines();
    else if (parts) lines = previewLines();
    found.replaceChildren(...lines.filter(Boolean));
  }

  return {
    node,
    takeFile,
    // What follows the configuration: the pages, a file that is shown, the room.
    refresh() {
      if (file && file.mark !== stored()) unshow();
      drawPages();
      drawFile();
      drawFound();
    },
  };
}
