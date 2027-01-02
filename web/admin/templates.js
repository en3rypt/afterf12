// Templates (spec 72.5, 82.6 and 100): the two views that make one from pages of
// a profile and add one, and what is switched off with the one way to turn it
// on. What a template holds is only ever shown, as text.

import { el, clear, newId } from '/s/shared/dom.js';
import { colourOf } from '/s/shared/key.js';
import { icon } from './icons.js';
import { openAt } from './open.js';
import { cannot, drawer, empty, iconButton, note, pill, sect, toggle } from './parts.js';
import { shortcutText } from './typing.js';
import { RUNS, TYPES } from './kinds.js';

const MAX_BYTES = 256 * 1024; // of a template file
const TOO_LARGE = 'This file is too large for a template.';
const NOT_ONE = "This isn't a template.";
const NEW = '+'; // the choice "New project"; no ID has this sign
const PAUSE = 300; // ms after the last letter before the pasted text is read
const SHOWN = 8; // keys of a page of a file, until all are asked for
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

// The one place that takes "off" away (rule 129). Only a gate calls it.
function unswitch(items) {
  for (const item of items) delete item.off;
}

// A button below the content of box, for items. It turns them on only once all
// that is above it has been in view without a gap; before, it leads to what has
// not. write takes the change and makes it: as a step of the editor, or to a
// file that is not added yet. gates gets the function that looks at this.
function gate(box, focus, label, items, write, gates) {
  const mark = JSON.stringify(items);
  let state = seen.get(focus);
  if (state?.mark !== mark) {
    state = { mark, width: 0, read: 0, done: false };
    seen.set(focus, state);
  }
  const word = () => (state.done ? label : 'Show the rest');
  const node = button(focus, word(), once(() => {
    if (state.done) {
      write(() => unswitch(items));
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

// What the rows of the list are made of. apps is null until it is known which
// there are. keyName, stepTypes, controls and runs are the editor's own names.
// turnOn takes the change and the row where it was asked for. gates gets the
// looks of the buttons. prefix keeps what was seen of a file that is not added
// yet apart from what was seen of the deck.
function offRows({ config, apps, keyName, stepTypes, controls, runs, turnOn, gates, prefix = '' }) {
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

  const entry = (heading, item, name, where, details) => ({ heading, item, name, where, details });

  // "Turn on" stands below the whole of what it turns on.
  function row({ item, name, where, details }) {
    const node = el('li', { class: 'off-item', tabindex: '-1', 'data-focus': `${prefix}off:${item.id}` },
      el('strong', {}, name),
      where.map((text) => el('div', { class: 'dim' }, text)),
      details.filter(Boolean));
    node.append(gate(node, `${prefix}on:${item.id}`, 'Turn on', [item], (change) => turnOn(change, node), gates));
    return node;
  }

  return {
    row,
    // where is the profile and page, in words.
    key: (key, where) => entry(HEADING_OF[key.action.type] ?? 'Other keys', key, keyName(key), [where], keyDetails(key)),
    macro: (macro) => entry('Macros', macro, macro.name, whereUsed((a) => a.type === 'macro' && a.macro === macro.id), [
      macro.project && part('Project', wholeText(projectName(macro.project))),
      el('ol', { class: 'off-steps' }, macro.steps.map(stepRow)),
    ]),
    prompt: (prompt) => entry('Prompts', prompt, prompt.name,
      whereUsed((a) => a.type === 'claude.prompt' && a.prompt === prompt.id), [part('Text', wholeText(prompt.text))]),
    places,
  };
}

// What needs a word on the rights before it is turned on.
const RUNS_WITH_RIGHTS = ['Commands', 'Macros', 'Keyboard shortcuts', 'Typed texts'];

// The list "Switched off". With warns false the caller says the word on the
// rights itself.
export function offList({ warns = true, ...options }) {
  const { config, turnOn, gates, prefix = '' } = options;
  const make = offRows(options);
  const entries = new Map(HEADINGS.map((heading) => [heading, []]));
  const all = [
    ...make.places.filter(({ key }) => key.off).map(({ key, where }) => make.key(key, where)),
    ...config.macros.filter((m) => m.off).map(make.macro),
    ...config.prompts.filter((p) => p.off).map(make.prompt),
  ];
  for (const one of all) entries.get(one.heading).push(one);

  function section(heading) {
    const listed = entries.get(heading);
    const rows = listed.map(make.row);
    const node = sect(heading, el('ul', { class: 'list' }, rows));
    if (ALL_AT_ONCE.includes(heading) && listed.length > 1) {
      node.append(gate(node, `${prefix}all:${heading}`, `Turn on all ${listed.length}`, listed.map((e) => e.item),
        (change) => turnOn(change, rows[0]), gates));
    }
    return node;
  }

  return [
    warns && RUNS_WITH_RIGHTS.some((heading) => entries.get(heading).length > 0) && sect(null, note('warn', RIGHTS)),
    ...HEADINGS.filter((heading) => entries.get(heading).length).map(section),
  ].filter(Boolean);
}

// The row of the list for one thing alone, as the panel of a key shows it: a key
// that is off by its own switch, with where it is in words, or its macro or
// prompt. warning is the word on the rights, where it needs one.
export function offOne({ kind, item, where, ...options }) {
  const make = offRows(options);
  const made = make[kind](item, where);
  return { row: make.row(made), warning: RUNS_WITH_RIGHTS.includes(made.heading) ? note('warn', RIGHTS) : null };
}

// --- What a key of a file does, in one line ---

const SYSTEM_DOES = {
  'mic.mute': 'Mutes and unmutes the microphone',
  'volume.down': 'Turns the sound down',
  'volume.up': 'Turns the sound up',
  'volume.mute': 'Mutes and unmutes the sound',
  lock: 'Locks this computer',
  'media.play': 'Plays or pauses',
  'media.next': 'Skips to the next track',
  'media.back': 'Goes back a track',
};

const plural = (n, what) => `${n} ${what}${n === 1 ? '' : 's'}`;

function stepsText(steps) {
  const commands = steps.filter((s) => s.type === 'shell').length;
  const all = plural(steps.length, 'step');
  if (!commands) return all;
  if (steps.length === 1) return `${all}, a command`;
  return `${all}, ${commands} of them ${commands === 1 ? 'a command' : 'commands'}`;
}

// The sentences of a key's panel (keypanel.js), cut short and filled with what
// the file holds. parts is what was read; appName names an app of it.
function whatItDoes({ action }, parts, appName) {
  const { type, app, mode, agent, every } = action;
  const into = app && app !== '*' ? ` in ${appName(app)}` : '';
  switch (type) {
    case 'app': return `Opens the app ${appName(app)}`;
    case 'url': return `Opens ${action.url}`;
    case 'macro': {
      const macro = parts.macros.find((m) => m.id === action.macro);
      return `Runs the macro ${macro.name}: ${stepsText(macro.steps)}`;
    }
    case 'system': return SYSTEM_DOES[action.op] ?? TYPES[type][0];
    case 'input.keys': return `Presses ${shortcutText(action.keys)}${into}`;
    case 'input.text': return `Types a text${action.enter ? ' and presses Return' : ''}${into}`;
    case 'clipboard': return 'Copies a text to the clipboard';
    case 'shortcut': return `Runs the shortcut ${action.name}`;
    case 'page': return `Turns to the page ${parts.pages.find((p) => p.id === action.page)?.name ?? ''}`;
    case 'claude.approvals': return 'Shows the requests that wait for you';
    case 'claude.new': return `Starts Claude Code${mode === 'background' ? ' in the background' : ''}${
      action.prompt ? ' with a prompt from the file' : ''}`;
    case 'claude.prompt':
      return `Offers the prompt ${parts.prompts.find((p) => p.id === action.prompt).name} to a session`;
    case 'slider.volume': return 'Sets the volume';
    case 'widget.sessions': return "Shows your agents' sessions";
    case 'widget.git': return 'Shows the Git status of a project';
    case 'widget.clock': return 'Shows the time and the date';
    case 'widget.usage': return `Shows the usage limits of ${agent === 'codex' ? 'Codex' : 'Claude Code'}`;
    case 'widget.script': {
      if (!every) return 'Runs a command when tapped';
      const often = new Map(RUNS).get(String(every))?.toLowerCase() ?? `every ${every} seconds`;
      return `Runs a command ${often}`;
    }
    default: return TYPES[type]?.[0] ?? type;
  }
}

// --- What was looked at, of a file that is refused ---

// The five looks at a file, in the program's order. checks has true for each
// that passed and false for the first that failed, after which none is made.
function checkList(checks) {
  const looks = [
    'It can be read',
    `It is a template of ${document.documentElement.dataset.name}`,
    'It is not from a newer version',
    'It is not damaged',
    'It holds no hidden characters',
  ];
  return el('ul', { class: 'tp-checks', 'aria-label': 'What was looked at' }, looks.map((text, i) => {
    let [kind, sign, word] = ['tp-not', icon('dash'), 'Not checked'];
    if (checks[i] === true) [kind, sign, word] = ['tp-yes', icon('check'), 'Passed'];
    else if (checks[i] === false) [kind, sign, word] = ['tp-no', icon('x'), 'Failed'];
    // Here the picture says what the words beside it do not, so it is read out.
    sign.removeAttribute('aria-hidden');
    sign.setAttribute('role', 'img');
    sign.setAttribute('aria-label', word);
    return el('li', { class: kind }, sign, text);
  }));
}

// --- The keys of a file that are left out ---

// Why, as the program gives it: said of one key, and of several.
const LEFT_OUT = {
  kind: ['is of a kind this version does not know', 'are of a kind this version does not know'],
  field: ['has settings this version does not know', 'have settings this version does not know'],
  macro: ['runs a macro that is left out', 'run a macro that is left out'],
  target: ['leads to something that is not in the file', 'lead to something that is not in the file'],
};

// Their names, as in "“Timer”, “Timer” and “Now playing”". One without a name,
// or with hidden characters, is told by its page.
function namesOf(missing) {
  return missing.flatMap(({ label, page }, i) => {
    let between = '';
    if (i > 0) between = i === missing.length - 1 ? ' and ' : ', ';
    const name = label ? `“${label}”` : `a key without a name${page ? ` on ${page}` : ''}`;
    return [between, el('span', { class: 'tp-name' }, name)];
  });
}

// What stands above the keys of a file of which some are left out.
function leftOutNote({ missing, pages }) {
  const n = missing.length;
  if (!n) return null;
  const groups = Object.entries(LEFT_OUT)
    .map(([why, words]) => [words, missing.filter((key) => key.why === why)])
    .filter(([, keys]) => keys.length);
  const said = groups.flatMap(([[one, many], keys]) => {
    // With one reason for all, the heading has counted them.
    let who = keys.length === 1 ? 'It' : 'They';
    if (groups.length > 1) who = String(keys.length);
    return [` ${who} ${keys.length === 1 ? one : many}: `, ...namesOf(keys), '.'];
  });
  const rest = keysOf(pages).length;
  return note('warn', el('b', {}, n === 1 ? '1 key is left out.' : `${n} keys are left out.`), ...said,
    rest > 1 && ` The other ${rest} are added as you see them.`);
}

// --- The two views ---

const input = (id, attrs, tag = 'input') => el(tag, {
  id, 'data-focus': id, 'data-local': true, autocomplete: 'off', ...attrs,
});
const field = (label, control, ...rest) => el('div', { class: 'field' },
  el('label', { for: control.id }, label), control, ...rest);
const usable = (node) => node.getClientRects().length > 0;

// Puts the focus back on a control of root that was built anew, and keeps a
// scrolled box where it was.
function keeping(root, box, build) {
  const focused = root.contains(document.activeElement) ? document.activeElement.dataset.focus : null;
  const top = box.scrollTop;
  build();
  box.scrollTop = top;
  if (focused && document.activeElement?.dataset.focus !== focused) {
    root.querySelector(`[data-focus="${CSS.escape(focused)}"]`)?.focus({ preventScroll: true });
  }
}

// What both views stand in: a panel at the left, which in a narrow window is a
// drawer, the middle with its bar, and a panel at the right. top is for the top
// line: what is being done, and the way out.
function frame({ about, listName, sideName, close }) {
  const opener = el('button', { type: 'button', class: 'btn for-narrow', 'data-focus': 'tpl-shelf' }, listName);
  const title = el('h2');
  const tag = el('span', { class: 'tag' });
  const end = el('div', { class: 'end' });
  const col = el('div', { class: 'tp-col' });
  const list = el('div', { class: 'scroll' });
  const listEnd = el('div');
  // Only the drawer of a narrow window can be closed.
  const shut = el('span', { class: 'for-narrow' }, iconButton('close', 'Close', () => shelf.close()));
  const left = el('aside', { class: 'panel tp-list', 'aria-label': listName },
    el('header', {}, el('h2', {}, listName), el('div', { class: 'right' }, shut)), list, listEnd);
  const count = el('span', { class: 'tag' });
  const side = el('div', { class: 'scroll', 'data-scroll': true, 'data-long': true });
  const sideEnd = el('div');
  const right = el('aside', { class: 'panel p-side tp-side', 'aria-label': sideName },
    el('header', {}, el('h2', {}, sideName), count), side, sideEnd);
  const node = el('div', { class: 'work tp-work tpl' },
    left,
    el('section', { class: 'tp-mid', 'aria-label': 'Template' },
      el('div', { class: 'bar' }, opener, title, tag, end),
      el('div', { class: 'tp-body' }, col)),
    right);
  const shelf = drawer(left, { name: listName, opener, kind: 'list' });
  opener.addEventListener('click', () => shelf.open());
  const top = [
    el('span', { class: 'about faint' }, about),
    button('tpl-cancel', 'Cancel', () => close(), { class: 'btn quiet' }),
  ];
  return { node, top, shelf, opener, title, tag, end, col, left, list, listEnd, right, count, side, sideEnd };
}

// --- Making one ---

// What comes into the file with the pages, as the program takes it: the macros
// and prompts that their keys use, and the projects of those.
function comesWith(config, pages) {
  const chosen = new Set(pages.map((p) => p.id));
  const keys = keysOf(pages)
    .filter(({ action }) => action.type !== 'profile' && (action.type !== 'page' || chosen.has(action.page)));
  const used = (type, name, list) => {
    const ids = new Set(keys.filter((k) => k.action.type === type).map((k) => k.action[name]));
    return list.filter((item) => ids.has(item.id));
  };
  const macros = used('macro', 'macro', config.macros);
  const prompts = used('claude.prompt', 'prompt', config.prompts);
  const projects = new Set([
    ...keys.map((k) => k.action.project),
    ...macros.flatMap((m) => [m.project, ...m.steps.map((s) => s.project)]),
  ].filter(Boolean));
  return { macros, prompts, projects: projects.size };
}

// Why the file cannot be saved or copied yet. left of total marked lines are
// not decided.
function decideFirst(left, total) {
  if (!left) return '';
  if (left < total) return `Decide about ${plural(left, 'more line')} first.`;
  if (total === 1) return 'Decide about the marked line first.';
  return total === 2 ? 'Decide about both lines first.' : `Decide about all ${total} lines first.`;
}

function makeView({ api, config, profile, keyName, whenSaved, current, close }) {
  const ui = frame({ about: 'make a template', listName: 'What goes in', sideName: 'Marked lines', close });
  const unticked = new Set(); // pages that are left out
  // {text, notes, leftOut, name, mark, lines, decided} as it is shown. lines is a
  // marked line's number to {kind, id, name, words}: what it is part of, and
  // what is said of it. decided holds those left in.
  let file = null;
  let asked = 0; // counts the requests for the file
  let drawn; // the file that is on screen
  let drawnPages = '';
  let spans = []; // the lines of the file on screen

  const name = input('tpl-name', { type: 'text', maxlength: 40 });
  const about = input('tpl-note', { rows: 3, maxlength: 300 }, 'textarea');
  const picks = el('div', { class: 'group' });
  const comes = el('div', { class: 'group tp-gap' });
  ui.list.append(el('div', { class: 'sect' }, field('Name', name), field('What it is for', about)), picks, comes);
  ui.listEnd.append(el('p', { class: 'tp-end' },
    'Your phones, the connection and the look are never part of a template.'));

  const error = el('p', { class: 'error', role: 'alert' });
  const show = button('tpl-show', 'Show the file', showFile, { 'data-main': true });
  const unshown = empty('file', 'Read it before you share it',
    'The file is made from what is saved. Show it to save or copy it.', show);
  const shown = el('div', { class: 'tp-shown' });
  ui.col.append(error, unshown, shown);
  ui.tag.textContent = 'template';

  const why = el('p', { id: 'tpl-why', role: 'status' });
  const save = button('tpl-save', 'Save the file', saveFile, { 'data-main': true });
  const clip = button('tpl-copy', 'Copy', copy);
  const clipError = el('p', { class: 'error', role: 'alert' });
  ui.sideEnd.append(el('div', { class: 'foot tp-foot' }, save, clip, why, clipError));

  const stored = () => JSON.stringify([config().profiles, config().macros, config().prompts]);
  const chosen = () => profile().pages.filter((p) => !unticked.has(p.id));
  const undecided = () => (file ? [...file.lines.keys()].filter((line) => !file.decided.has(line)).length : 0);

  // What is shown is of other choices, so it goes.
  function unshow() {
    asked++;
    file = null;
    error.textContent = '';
    drawFile();
  }
  name.addEventListener('input', unshow);
  about.addEventListener('input', unshow);

  async function showFile() {
    unshow();
    const mine = asked;
    try {
      await whenSaved(); // the Mac makes the file from what is saved
      const mark = stored();
      const request = {
        profile: profile().id, pages: chosen().map((p) => p.id), name: name.value, note: about.value,
      };
      const answer = await api.post('/admin/template/export', request);
      // A file of what was changed meanwhile is not shown.
      if (mine !== asked || !current() || mark !== stored()) return;
      const lines = new Map();
      for (const { line, what, kind, id, name: part } of answer.notes) {
        lines.set(line, { kind, id, name: part, words: [...lines.get(line)?.words ?? [], what] });
      }
      // A new file forgets what was decided.
      file = { ...answer, name: request.name.trim(), mark, lines, decided: new Set() };
    } catch (err) {
      if (mine === asked && current()) error.textContent = err.message;
      return;
    }
    // The button goes, so the focus goes to what came in its place.
    const had = [show, document.body].includes(document.activeElement);
    drawFile();
    if (had) shown.querySelector('.tpl-file').focus({ preventScroll: true });
  }

  function saveFile() {
    if (!file || undecided()) return;
    const url = URL.createObjectURL(new Blob([file.text], { type: 'application/json' }));
    el('a', { href: url, download: `${file.name}.deck.json` }).click();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
  }

  async function copy() {
    if (!file || undecided()) return;
    clipError.textContent = '';
    try {
      await navigator.clipboard.writeText(file.text);
    } catch (err) {
      clipError.textContent = err.message;
    }
  }

  function reveal(line) {
    for (const span of spans) span.removeAttribute('data-shown');
    const span = spans[line - 1];
    span.setAttribute('data-shown', '');
    span.scrollIntoView({ block: 'center' });
    span.focus({ preventScroll: true });
  }

  function decide(line) {
    if (!file.decided.delete(line)) file.decided.add(line);
    keeping(ui.node, ui.side, drawMarked);
    drawState();
  }

  // What a marked line is part of, in words. A key without a label is called
  // what the deck calls it.
  function placeOf({ kind, id, name: given }) {
    if (kind === 'head') return [];
    const key = !given && kind === 'key' && allKeys(config()).find((k) => k.id === id);
    const called = key ? keyName(key) : given;
    return called ? [`, in the ${kind} `, el('span', { class: 'tp-name' }, called)] : [];
  }

  // To the thing a marked line is part of, so that it can be changed there.
  function leadTo({ kind, id }) {
    if (kind === 'macro') openAt('macros', { macro: id });
    else if (kind === 'prompt') openAt('shared', { item: id });
    else close({ key: id }); // the deck is this page
  }

  function drawMarked() {
    ui.count.hidden = !file;
    ui.count.textContent = file ? file.lines.size : '';
    const hint = (text) => el('p', { class: 'hint tp-nothing' }, text);
    if (!file) {
      ui.side.replaceChildren(hint('Show the file first. Lines to look at are then listed here.'));
      return;
    }
    if (!file.lines.size) {
      ui.side.replaceChildren(hint('No line is marked. Read the whole file all the same: the marks can miss something.'));
      return;
    }
    // The lines first: in a low window they are what is seen without scrolling.
    ui.side.replaceChildren(
      ...[...file.lines].map(([line, at]) => {
        const head = el('h3', { id: `tpl-line-${line}` }, `Line ${line}`, placeOf(at), `: ${at.words.join(', ')}`);
        const left = file.decided.has(line);
        const leads = at.id && ['macro', 'prompt', 'key'].includes(at.kind);
        return el('div', { class: 'tp-found' }, head, el('div', { class: 'tp-acts' },
          button(`tpl-at:${line}`, 'Show', () => reveal(line), { 'aria-describedby': head.id }),
          leads && button(`tpl-open:${line}`, 'Open it', once(() => leadTo(at)), { 'aria-describedby': head.id }),
          button(`tpl-leave:${line}`, [left && icon('check'), 'Leave it in'].filter(Boolean), () => decide(line), {
            class: 'btn quiet', 'aria-pressed': String(left), 'aria-describedby': head.id,
          })));
      }),
      el('div', { class: 'tp-found' }, el('b', {}, 'To take something out'),
        el('p', {}, 'Change the key or the macro, then show the file again.')));
  }

  // What follows the file and what was decided: the bar, and the foot.
  function drawState() {
    const left = undecided();
    ui.title.textContent = name.value.trim() || 'Template';
    ui.title.title = ui.title.textContent;
    ui.end.replaceChildren(...(left ? [pill('warn', `${plural(left, 'line')} to look at`)] : []));
    why.textContent = file ? decideFirst(left, file.lines.size) : 'Show the file first.';
    for (const node of [save, clip]) {
      if (!file || left) {
        node.setAttribute('aria-disabled', 'true');
        node.setAttribute('aria-describedby', why.id);
      } else {
        node.removeAttribute('aria-disabled');
        node.removeAttribute('aria-describedby');
      }
    }
  }

  function drawPages() {
    const { id, pages } = profile();
    const mark = JSON.stringify([id, pages.map((p) => [p.id, p.name, p.kind, p.keys.length])]);
    if (mark === drawnPages) return;
    drawnPages = mark;
    keeping(ui.node, ui.list, () => picks.replaceChildren(el('h3', {}, 'Pages'), ...pages.map((p) => {
      const control = toggle({ id: `tpl-page:${p.id}`, 'data-focus': `tpl-page:${p.id}`, 'data-local': true });
      control.checked = !unticked.has(p.id);
      const row = el('div', { class: control.checked ? 'tp-pick' : 'tp-pick tp-out' }, control,
        el('label', { for: control.id, title: p.name }, p.name),
        el('small', {}, p.kind === 'keys' ? plural(p.keys.length, 'key') : 'sessions'));
      control.addEventListener('change', () => {
        if (control.checked) unticked.delete(p.id);
        else unticked.add(p.id);
        row.classList.toggle('tp-out', !control.checked);
        unshow();
      });
      return row;
    })));
  }

  function drawComes() {
    const { macros, prompts, projects } = comesWith(config(), chosen());
    const lines = [
      macros.length > 0 && [`${plural(macros.length, 'macro')}: `, ...macros.flatMap((m, i) => [
        i > 0 && ', ', el('span', { class: 'tp-name', title: m.name }, m.name),
      ])],
      projects === 1 && ['1 project, without its name or folder'],
      projects > 1 && [`${projects} projects, without their names or folders`],
      prompts.length > 0 && [plural(prompts.length, 'stored prompt')],
      ...(file?.leftOut ?? []).map((sentence) => [sentence]),
    ].filter(Boolean);
    if (!lines.length) lines.push(['No macro, project or stored prompt.']);
    comes.replaceChildren(el('h3', {}, 'Comes with them'),
      ...lines.map((kids) => el('div', { class: 'tp-with' }, kids.filter(Boolean))));
  }

  function drawFile() {
    drawComes(); // also of another choice of pages while no file is shown
    if (drawn === file) {
      drawState();
      return;
    }
    drawn = file;
    unshown.hidden = !!file;
    shown.hidden = !file;
    spans = file ? file.text.replace(/\n$/, '').split('\n')
      .map((line, i) => el('span', { 'data-note': file.lines.has(i + 1), tabindex: '-1' }, `${line}\n`)) : [];
    shown.replaceChildren(...(file ? [
      el('p', {}, 'This is the whole file. Read it before you share it. Anyone who gets it can read every line.'),
      el('pre', {
        class: 'code wrap tpl-file', tabindex: '0', 'data-focus': 'tpl-file', 'aria-label': 'The file',
      }, spans),
    ] : []));
    clipError.textContent = '';
    drawMarked();
    drawState();
  }

  return {
    ...ui,
    // What follows the configuration: the pages, and a file that is shown.
    refresh() {
      if (file && file.mark !== stored()) unshow();
      drawPages();
      drawFile();
    },
    focus: () => [name, show].find(usable)?.focus(),
    destroy() {
      asked++;
      ui.shelf.destroy();
    },
  };
}

// --- Using one ---

// apps is null until it is known which there are. art draws a key of the file.
// add runs what adds a template as one step of undo and says the text.
function useView({
  api, config, profile, apps, keyName, stepTypes, controls, art, limits, current, add, close,
}) {
  const ui = frame({ about: 'use a template', listName: 'The file', sideName: 'Switched off', close });
  let parts = null; // what was read
  let refused = null; // {name, size} of a chosen file that is refused
  let reads = 0;
  let waiting = 0; // the pause after typing
  const places = new Map(); // hole ID to '', a project's ID or NEW
  const projects = new Map(); // hole ID to the new project as typed
  const opened = new Set(); // pages of which all keys are shown
  let way = 'profile';
  let checking = false; // the folders of new projects are being looked at
  let gates = []; // each looks whether what is above its "Turn on" has been in view

  const chooser = el('input', { type: 'file', accept: '.json,application/json', hidden: true });
  const choose = () => {
    chooser.value = '';
    chooser.click();
  };
  const paste = input('tpl-paste', { rows: 6, spellcheck: 'false' }, 'textarea');
  const pick = button('tpl-choose', 'Choose a file', choose, { 'data-main': true });
  const zone = el('div', { class: 'tp-drop' }, icon('file'), el('b', {}, 'Drop a template file here'), pick);
  const refusal = el('div', { class: 'tp-refusal' });
  const pasted = field('or paste it here', paste);
  const start = el('div', { class: 'tp-start' }, refusal, zone, pasted, chooser);
  const does = el('h3', { tabindex: '-1' }, 'What its keys do');
  const preview = el('div', { class: 'tp-does' });
  ui.col.append(start, preview);
  ui.end.append(button('tpl-again', 'Choose another file', choose, { class: 'btn quiet' }));
  ui.sideEnd.append(el('p', { class: 'tp-end' }, 'You can turn each one on later too, under Deck.'));

  const look = () => gates.forEach((one) => one());
  const resized = new ResizeObserver(look);
  resized.observe(ui.side);
  // The panel scrolls, or in a very low window the whole view.
  ui.node.addEventListener('scroll', look, { capture: true, passive: true });
  window.addEventListener('resize', look);

  // --- Reading a file ---

  function forget() {
    clearTimeout(waiting);
    reads++;
    parts = null;
    refused = null;
    checking = false;
    places.clear();
    projects.clear();
    opened.clear();
    way = 'profile';
    refusal.replaceChildren();
    zone.hidden = false;
    draw();
  }

  // checks is what was looked at, if that was said. file is the name and size of
  // a chosen file, which then stands at the left; pasted text has neither, and
  // its field stays.
  function refuse(message, checks, file) {
    // For a chosen file the field for pasted text goes, and so would the focus in it.
    const had = [pick, ui.opener, document.body, file && paste].includes(document.activeElement);
    refused = file ?? null;
    // With the panel at the left, the button under the reason is for a narrow window only.
    const other = button('tpl-other', 'Choose another file', choose);
    refusal.replaceChildren(...[
      cannot({
        kind: 'bad', title: "This file can't be used as a template", text: `${message} Nothing was added.`,
        acts: el('span', { class: file && 'for-narrow' }, other),
      }),
      checks && checkList(checks),
    ].filter(Boolean));
    zone.hidden = true;
    draw();
    if (had) [other, ui.listEnd.querySelector('button')].find((node) => node && usable(node))?.focus();
  }

  // Asks the Mac what the text holds. Nothing of it runs or opens.
  async function read(text, file) {
    forget();
    const mine = reads;
    let answer;
    try {
      let content;
      try {
        content = await text;
      } catch {
        throw { message: NOT_ONE, checks: [false] }; // as the program says of it
      }
      answer = await api.post('/admin/template/read', { text: content });
    } catch (err) {
      if (mine === reads && current()) refuse(err.message, err.checks, file);
      return;
    }
    if (mine !== reads || !current()) return;
    parts = answer;
    draw();
    ui.side.scrollTop = 0;
    does.focus({ preventScroll: true });
    requestAnimationFrame(look);
  }

  function takeFile(chosen) {
    if (!chosen) return;
    paste.value = '';
    const file = { name: chosen.name, size: chosen.size };
    if (chosen.size > MAX_BYTES) {
      forget();
      refuse(TOO_LARGE, [false], file);
      return;
    }
    // The text goes to the Mac as it is, so bytes that are no text do not pass.
    const text = chosen.arrayBuffer()
      .then((bytes) => new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes));
    read(text, file);
  }

  chooser.addEventListener('change', () => takeFile(chooser.files[0]));
  paste.addEventListener('input', () => {
    forget();
    if (paste.value.trim()) waiting = setTimeout(() => read(paste.value), PAUSE);
  });
  const holdsFile = (e) => e.dataTransfer.types.includes('Files');
  ui.node.addEventListener('dragover', (e) => {
    if (!holdsFile(e)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'copy';
    zone.setAttribute('data-over', '');
  });
  ui.node.addEventListener('dragleave', (e) => {
    if (!ui.node.contains(e.relatedTarget)) zone.removeAttribute('data-over');
  });
  ui.node.addEventListener('drop', (e) => {
    if (!holdsFile(e)) return;
    e.preventDefault();
    zone.removeAttribute('data-over');
    takeFile(e.dataTransfer.files[0]);
  });

  // --- Adding it ---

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
    drawLeft();
    const ok = await checkProjects(mine.projects.filter((hole) => places.get(hole.id) === NEW));
    if (parts !== mine || !current()) return;
    checking = false;
    // There may be less room than there was before the folders were looked at.
    const { chosen, ok: still } = judge();
    if (!ok || !still) {
      drawLeft();
      return;
    }
    const count = offIn(keysOf(mine.pages), mine.macros, mine.prompts);
    let text = 'Added.';
    if (count === 1) text = 'Added. 1 thing is switched off until you have looked at it.';
    else if (count) text = `Added. ${count} things are switched off until you have looked at them.`;
    add(() => merge(mine, chosen), text);
  }

  // --- The file, what its keys do, and what arrives switched off ---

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
      drawLeft();
      drawOff(); // it names the project where its commands run
    });
    if (value !== NEW) return [field(hole.name, control)];
    const draft = projects.get(hole.id);
    const typed = (what, label, attrs) => {
      const control = input(`tpl-${hole.id}-${what}`, { type: 'text', ...attrs });
      control.value = draft[what];
      control.addEventListener('input', () => { draft[what] = control.value; });
      if (what === 'name') control.addEventListener('change', drawOff);
      return field(label, control, el('p', { class: 'error', role: 'alert' }, draft[`${what}Error`]));
    };
    return [field(hole.name, control), typed('name', 'Name', { maxlength: 40 }), typed('path', 'Folder', {})];
  }

  const fact = (label, value) => el('div', { class: 'tp-fact' }, el('span', {}, label), el('span', { title: value }, value));

  // The panel at the left of a chosen file that is refused: what the file is.
  function drawRefused() {
    const size = `${Math.max(1, Math.round(refused.size / 1024))} KB`;
    ui.list.replaceChildren(sect(null, fact('Name', refused.name), fact('Size', size)));
    ui.listEnd.replaceChildren(el('div', { class: 'foot tp-foot' },
      button('tpl-other-left', 'Choose another file', () => {
        ui.shelf.close(); // the panel goes while the file is read
        choose();
      })));
  }

  function fileLines() {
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
      drawLeft();
    });
    const pageCount = parts.pages.length;
    const needs = unchosen.map((hole, i) => el('p', { id: `tpl-need-${i}` }, `Choose a project for ${hole.name}`));
    let label = 'Add';
    if (chosen === 'profile') label = 'Add as a new profile';
    else if (chosen === 'pages') label = `Add ${plural(pageCount, 'page')}`;
    // Not disabled, so that the focus stays.
    const go = el('button', {
      type: 'button', class: 'btn', 'data-main': true, 'data-focus': 'tpl-add',
      'aria-disabled': (checking || !ok) && 'true',
      'aria-describedby': needs.map((line) => line.id).join(' ') || false,
      onClick: once(submit),
    }, label);
    ui.listEnd.replaceChildren(el('div', { class: 'foot tp-foot' }, go, ...needs, chosen && el('p', {}, chosen === 'pages'
      ? 'The file\'s pages are added after your own.' : 'Your own profiles stay as they are.')));
    return [
      sect(null,
        fact('Name', parts.name),
        fact('Pages', String(pageCount)),
        fact('Keys', parts.missing.length
          ? `${keysOf(parts.pages).length} of ${keysOf(parts.pages).length + parts.missing.length}`
          : String(keysOf(parts.pages).length)),
        fact('Macros', String(parts.macros.length)),
        parts.prompts.length > 0 && fact('Prompts', String(parts.prompts.length)),
        parts.note && el('p', { class: 'tp-text' }, parts.note),
        // The first sentence counts the keys left out, which are named in the middle.
        parts.leftOut.slice(parts.missing.length ? 1 : 0).map((sentence) => el('p', { class: 'tp-text' }, sentence)),
        missing.length > 0 && el('p', { class: 'tp-text' }, `Not on this Mac: ${missing.join(', ')}`)),
      choices.length > 0 && sect(null, choices,
        el('p', {}, "Commands of the file run in the project's folder.")),
      sect(null, field('Add as', as,
        !room.profile && el('p', { class: 'error' }, 'There is no room for a new profile'),
        !room.pages && el('p', { class: 'error' }, more(pageCount, 'page')),
        full.map((sentence) => el('p', { class: 'error' }, sentence)))),
      sect(null, note(null, el('b', {}, 'Nothing is added yet.'), ' Look at what the keys do first.')),
    ];
  }

  function drawLeft() {
    keeping(ui.node, ui.list, () => ui.list.replaceChildren(...fileLines().filter(Boolean)));
  }

  const appName = (id) => apps()?.find((a) => a.id === id)?.name ?? parts.apps[id] ?? id;

  function keyRow(key) {
    const { type, macro, prompt } = key.action;
    let state = 'on';
    if (key.off) state = 'off';
    else if (type === 'macro' && parts.macros.find((m) => m.id === macro)?.off) state = 'macro off';
    else if (type === 'claude.prompt' && parts.prompts.find((p) => p.id === prompt)?.off) state = 'prompt off';
    // The small picture of the key, in its colour. An app's own picture keeps its colours.
    const picture = art(key, parts.macros);
    const small = el('span', { class: 'tile', 'aria-hidden': 'true' }, picture);
    if (picture.localName !== 'img') {
      const colour = colourOf({ colour: key.colour, kind: type, ref: key.action.op });
      small.style.setProperty('color', `var(--e-c-${colour})`);
      small.style.setProperty('background', `var(--e-c-${colour}-soft)`);
    }
    return el('li', { tabindex: '-1' }, small,
      el('div', {}, el('b', {}, keyName(key)), el('small', {}, whatItDoes(key, parts, appName))),
      el('span', { class: state === 'on' ? 'tag' : 'tag tp-off' }, state));
  }

  function pageBlock(page) {
    const all = [...page.keys].sort((a, b) => a.slot - b.slot);
    const shown = opened.has(page.id) ? all : all.slice(0, SHOWN);
    const list = el('ul', {}, shown.map(keyRow));
    const rest = shown.length < all.length && button(`tpl-all:${page.id}`, `Show all ${all.length}`, () => {
      opened.add(page.id);
      drawKeys();
      preview.querySelector(`[data-page="${page.id}"] li:nth-child(${SHOWN + 1})`).focus();
    }, { class: 'link tp-all' });
    return el('section', { class: 'tp-keys', 'data-page': page.id },
      el('h4', {}, el('span', { class: 'tp-name', title: page.name }, page.name),
        el('span', { class: 'mono faint' },
          rest ? `${shown.length} of ${plural(all.length, 'key')}` : plural(all.length, 'key'))),
      page.kind === 'keys' ? list : el('p', {}, 'This page fills itself with your sessions.'),
      rest);
  }

  function drawKeys() {
    const left = parts && leftOutNote(parts);
    // The focus goes to the heading under it, which then reads it out too.
    if (left) {
      left.id = 'tpl-left-out';
      does.setAttribute('aria-describedby', left.id);
    } else does.removeAttribute('aria-describedby');
    preview.replaceChildren(...(parts ? [left, does, ...parts.pages.map(pageBlock)].filter(Boolean) : []));
  }

  const projectName = (hole) => {
    const at = places.get(hole.id);
    if (at === NEW) return projects.get(hole.id).name.trim() || hole.name;
    if (at) return config().projects.find((p) => p.id === at)?.name ?? hole.name;
    return hole.needed ? `${hole.name}, not chosen yet` : 'No project';
  };

  // Turning on takes "off" away from what will be added. Nothing is saved and
  // nothing runs. No button gets the focus, so that a key held down turns on
  // nothing more.
  function turnOn(change, row) {
    const rows = () => [...ui.side.querySelectorAll('.off-item')];
    const at = rows().indexOf(row);
    const passed = row.getBoundingClientRect().top < ui.side.getBoundingClientRect().top;
    change();
    drawKeys();
    drawOff();
    const next = rows()[Math.min(at, rows().length - 1)];
    if (!next) {
      ui.side.querySelector('.tp-nothing').focus();
      return;
    }
    // The first row of its kind comes with the heading.
    if (passed) (next.previousElementSibling ? next : next.closest('section')).scrollIntoView({ block: 'start' });
    next.focus({ preventScroll: true });
  }

  function drawOff() {
    if (!parts) return;
    const n = offIn(keysOf(parts.pages), parts.macros, parts.prompts);
    ui.count.textContent = n;
    gates = [];
    const top = ui.side.scrollTop;
    ui.side.replaceChildren(...(n ? [
      el('div', { class: 'sect' }, note('warn',
        el('b', {}, 'Everything that can start something arrives off.'), ` ${RIGHTS}`)),
      ...offList({
        config: {
          profiles: [{ name: parts.name, pages: parts.pages }],
          macros: parts.macros,
          prompts: parts.prompts,
          projects: parts.projects.map((hole) => ({ id: hole.id, name: projectName(hole) })),
        },
        apps: apps(),
        keyName,
        stepTypes,
        controls,
        runs: RUNS,
        turnOn,
        gates,
        prefix: 'tpl-',
        warns: false,
      }),
    ] : [el('p', { class: 'hint tp-nothing', tabindex: '-1' },
      'Nothing here is switched off. Nothing of the file runs or opens before it is added.')]));
    ui.side.scrollTop = top;
    requestAnimationFrame(look);
  }

  function draw() {
    const has = !!parts;
    ui.left.hidden = !has && !refused;
    ui.right.hidden = !has;
    ui.opener.hidden = !has && !refused;
    pasted.hidden = !!refused;
    ui.col.classList.toggle('tp-refused', !!refused);
    ui.tag.hidden = !has;
    ui.end.hidden = !has;
    start.hidden = has;
    preview.hidden = !has;
    ui.title.textContent = has ? parts.name : 'Choose a template';
    ui.title.title = ui.title.textContent;
    ui.tag.textContent = 'from a file';
    drawKeys();
    if (!has) {
      gates = [];
      ui.side.replaceChildren();
      if (refused) keeping(ui.node, ui.list, drawRefused);
      else {
        ui.list.replaceChildren();
        ui.listEnd.replaceChildren();
      }
      return;
    }
    drawLeft();
    drawOff();
  }

  return {
    ...ui,
    // What follows the configuration and the apps: the room, the names.
    refresh: draw,
    focus: () => pick.focus(),
    destroy() {
      clearTimeout(waiting);
      reads++;
      resized.disconnect();
      window.removeEventListener('resize', look);
      ui.shelf.destroy();
    },
  };
}

// what is 'make' or 'use'. config, profile and apps give what the editor has
// now; current is false once the view is left, and close leaves it. The view
// has node for the page, top for the top line, refresh, focus and destroy.
export function templatesView({ what, ...options }) {
  return (what === 'use' ? useView : makeView)(options);
}
