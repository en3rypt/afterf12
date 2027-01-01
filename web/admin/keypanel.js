// The panel of a key on the Deck view, and the art of a key.

import { el } from '/s/shared/dom.js';
import { colourOf } from '/s/shared/key.js';
import { symbol, SYMBOLS } from '/s/shared/symbols.js';
import { faceOf } from './face.js';
import { icon } from './icons.js';
import { sect, note, pill, menu } from './parts.js';
import { askFor, openAt } from './open.js';
import { scriptTest } from './script.js';
import { offOne } from './templates.js';
import { STEP_TYPES, CONTROLS } from './macros.js';
import { needs } from './needs.js';
import {
  MODIFIERS, NAMED, namedKey, parseKeys, joinKeys, shortcutPicture, shortcutSpoken, pressedMods, pressedKey,
} from './typing.js';
import {
  SYSTEM, TYPES, WIDGETS, RUNS, TOO_MANY, NEEDS, isWidget, short, appList, named, newAction, autoHold,
  runsCommand, missing,
} from './kinds.js';

const PASSWORDS = "Don't store passwords here: the text is in your configuration. In a terminal, Return runs "
  + 'what was typed.';

// The agents whose usage limits a widget can show.
const AGENTS = [['claude', 'Claude'], ['codex', 'Codex']];

const PRINTS = "What it prints is shown on the key. A line '@value 42' draws a bar, "
  + "'@state ok' or '@state bad' gives it a colour. It may take up to 30 seconds.";
const WHEN = 'Runs only while a phone is connected that may run macros. Such phones see what it prints.';

// The colours a key can have, and "" for the colour of what it does.
const COLOURS = [
  ['', 'Automatic'], ['blue', 'Blue'], ['sky', 'Sky'], ['violet', 'Violet'], ['teal', 'Teal'], ['pink', 'Pink'],
  ['slate', 'Grey'],
];

const STEP = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 };

const autoColour = ({ action }) => colourOf({ kind: action.type, ref: action.op });

// A colour is only seen, so each says its name, and "Automatic" which colour it is.
function nameSwatch(node, [word, name], key) {
  const said = word ? name : `${name} (${new Map(COLOURS).get(autoColour(key)).toLowerCase()})`;
  node.setAttribute('aria-label', said);
  node.title = said;
  node.dataset.c = word || autoColour(key);
}

// The sizes of a key, as width x height.
const SIZES = [['1x1', 'Normal'], ['2x1', '2 wide'], ['1x2', '2 high'], ['2x2', '2 wide, 2 high']];

// Under a key's fields: what it does. A function gives it where it depends on a
// choice; '' is nothing.
const DOES = {
  app: 'Opens the app on this computer, or brings it to the front.',
  url: 'Opens on this computer. Start it with http://, https:// or similar.',
  macro: 'Runs its steps one after the other.',
  system: ({ op }) => (op === 'mic.mute'
    ? 'Each tap mutes or unmutes the microphone. While it is muted, the key on the phone shows it.' : ''),
  'input.text': ({ app }) => (app && app !== '*' ? 'It types only while this app is in front.' : ''),
  clipboard: 'Puts the text on this computer\'s clipboard, ready to paste.',
  shortcut: 'Runs a shortcut made in the Shortcuts app. It does not press keys on the keyboard. '
    + 'Type the name as it is there.',
  page: 'Turns the phone to this page of the same profile.',
  profile: 'The phone changes to this profile and stays on it, until you choose “Follow the front app” there.',
  'claude.approvals': 'Shows how many requests from agents are waiting. A tap opens the oldest one.',
  'claude.new': 'In the background, it needs a prompt.',
  'claude.prompt': 'You pick a session on the phone. Hold one that is waiting to send it. '
    + 'Tap another to copy it there. Prompts are written in Shared.',
  'slider.volume': 'Sets the volume of this computer. Drag up or down on the phone. A tap does nothing.',
  'widget.sessions': 'Counts agent sessions that are waiting, working, failed or done. '
    + 'A tap opens a waiting request or session.',
  'widget.git': 'It shows the session in this project that needs you most. The tile takes the project\'s name, '
    + 'so it has no name of its own.',
  'widget.clock': 'Shows the time and the date, taken from the phone\'s own clock. '
    + 'It has nothing to set, not even a name.',
  'widget.usage': 'Shows how much of the plan\'s limits is used. The agent gives the tile its name. '
    + 'Until there is a reading, it says “Unknown”.',
};
// The fields of a shortcut speak for themselves, and a script has PRINTS and WHEN.
const NO_SENTENCE = ['input.keys', 'widget.script'];

// Under "Tap" and "Hold": what a tap does. A tile that is only looked at has no
// such choice.
const TAPS = {
  app: 'A tap opens it at once.',
  url: 'A tap opens it at once.',
  macro: 'A tap starts it.',
  system: ({ op }) => (op === 'mic.mute' ? 'A tap switches it at once.' : 'A tap does it at once.'),
  'input.keys': 'A tap presses the shortcut once.',
  clipboard: 'A tap copies it at once.',
  shortcut: 'A tap runs it at once.',
  page: 'A tap goes there at once.',
  profile: 'A tap switches at once.',
  'claude.approvals': 'You answer on the screen it opens.',
  'claude.new': 'A tap starts the session at once.',
  'claude.prompt': 'A tap opens the list of sessions.',
  'widget.script': 'A tap runs it.',
};
const HELD = 'A hold of 0.6 seconds.';
const WITH_RETURN = 'With Return on, it asks for a hold.';
const ASKS_HOLD = 'A key that runs a command asks for a hold unless you change it.';

// What a field that is still empty asks for.
const WANTED = {
  url: 'Enter an address. It starts with http:// or https://.',
  text: 'Enter the text.',
  app: 'Choose an app.',
  script: 'Enter a command.',
  name: 'Enter the shortcut\'s name.',
  keys: 'Choose a key.',
  macro: 'Choose a macro.',
  project: 'Choose a project.',
  prompt: 'Choose a prompt.',
};

// A shortcut of modifiers alone is the one unfinished key that the program
// refuses, so it is not kept as a draft.
const UNSAVED = " It isn't saved until then.";

// The same, as a row of "What this key needs".
const LACKING = {
  url: 'An address',
  text: 'A text',
  app: 'An app',
  script: 'A command',
  name: 'A shortcut\'s name',
  keys: 'A key for the shortcut',
  macro: 'A macro',
  project: 'A project',
  prompt: 'A prompt',
};

const LISTENING = 'Press the keys together. Esc alone stops.';
const KEPT = 'The browser kept that one for itself. Choose it with the buttons.';

// The picture of a row of "What this key needs", and the word that is read out
// for it. A row that is not known says so in its small line.
const STATES = {
  true: ['check', 'yes', 'Met: '],
  false: ['warn', 'no', 'Not met: '],
  null: ['help', 'unknown', ''],
};

const sentence = (table, action) => {
  const text = table[action.type];
  return (typeof text === 'function' ? text(action) : text) ?? '';
};

// A section of a panel, if anything is in it.
export const part = (title, ...kids) => {
  const made = kids.flat().filter(Boolean);
  return made.length ? sect(title, made) : null;
};

// The art of a key, as the phone gets it.
export function artOf(ed, key) {
  const appById = (id) => ed.apps?.find((a) => a.id === id);
  const letters = () => ({ text: short(key.label, 2) });
  const app = (id) => {
    if (appById(id)) return { img: appById(id).icon };
    return ed.apps ? letters() : {};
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
      const macro = ed.config.macros.find((m) => m.id === action.macro);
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

export function drawArt(art) {
  if (art.img) return el('img', { src: art.img, alt: '', draggable: 'false' });
  if (art.symbol) return symbol(art.symbol);
  // Two letters as wide as they are high don't fit in a mark: one shows, as on the phone.
  const letters = [...art.text ?? ''];
  return el('b', {}, letters.some((letter) => letter > '\u2e80') ? letters[0] : art.text);
}

export function createKeyPanel(ed) {
  const {
    api, change, field, errorLine, textField, selectField, button, clearInvalid, render, renderBar, renderGrid,
    unfit, noScript, keyName, selectedKey,
  } = ed;
  let tester = null; // the test of the script key in the panel
  let view = null; // the parts of the panel on screen that follow the key
  let recording = null; // ends the listening for a shortcut
  let markOpen = null; // the ID of the key whose mark fields are open
  const number = el('span', { class: 'tag lit' }); // stands in the header, before the name
  const unfinishedPill = pill('warn', 'Not finished'); // stands in the header
  let gates = []; // each looks whether what is above its "Turn on" has been in view
  const look = () => gates.forEach((gate) => gate());
  const resized = new ResizeObserver(look);
  document.addEventListener('scroll', look, { capture: true, passive: true });
  window.addEventListener('resize', look);

  // --- The panel of a key ---

  function newIcon(type, key) {
    const art = artOf(ed, key);
    switch (type) {
      case 'app': return { type, value: key.action.app || ed.apps?.[0]?.id || '' };
      case 'symbol': return { type, value: art.symbol ?? Object.keys(SYMBOLS)[0] };
      case 'text': return { type, value: short(key.label, 2) };
      default: return { type };
    }
  }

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
      return [kind, selectField('icon.value', 'App', icon.value, appList(ed.apps),
        (value) => { key.icon = { type: 'app', value }; })];
    }
    if (icon.type === 'symbol') return [kind, symbolGrid(key)];
    if (icon.type === 'text') {
      return [kind, textField('icon.value', 'Text', icon.value,
        (value) => { key.icon = { type: 'text', value }; }, { chars: 3 })];
    }
    return [kind];
  }

  // --- Mark and colour ---

  // Whether the mark is an app's own picture, which no colour changes. Until the apps are known, an app's mark is empty.
  function ownPicture(key) {
    const art = artOf(ed, key);
    return 'img' in art ? !!art.img : !Object.keys(art).length;
  }

  // One change, and one step of undo, for each choice; "Automatic" is saved as no field.
  function chooseColour(key, word) {
    if ((key.colour ?? '') === word) return;
    change(() => {
      if (word) key.colour = word;
      else delete key.colour;
    });
    clearInvalid('colour');
    render();
    view.mark.colours.querySelector('[aria-checked="true"]').focus({ preventScroll: true });
  }

  // The seven colours as one choice. The arrow keys move and choose.
  function swatches(key) {
    const buttons = COLOURS.map((colour) => {
      const [word] = colour;
      const own = word === (key.colour ?? '');
      const node = el('button', {
        type: 'button',
        class: word ? 'k-swatch' : 'k-swatch auto',
        role: 'radio',
        'aria-checked': String(own),
        tabindex: own ? '0' : '-1',
        // The focus goes with the chosen one, also after an undo.
        'data-focus': own && 'colour',
        onClick: () => chooseColour(key, word),
      });
      nameSwatch(node, colour, key);
      return node;
    });
    return el('div', {
      class: 'k-swatches',
      role: 'radiogroup',
      'aria-label': 'Colour',
      onKeydown: (e) => {
        const by = STEP[e.key];
        if (!by || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
        e.preventDefault();
        const next = buttons[(buttons.indexOf(e.target) + by + buttons.length) % buttons.length];
        next.focus();
        next.click();
      },
    }, buttons);
  }

  // The key's mark, which opens the fields of the icon under it, and beside it the colours the key can have.
  function markField(key) {
    const open = markOpen === key.id;
    const button_ = el('button', {
      type: 'button',
      class: 'k-mark',
      'data-focus': 'mark',
      'aria-label': 'Change the mark',
      title: 'Change the mark',
      'aria-expanded': String(open),
      'aria-controls': open && 'l-mark-fields',
      onClick: () => {
        markOpen = open ? null : key.id;
        render();
      },
    });
    view.mark = { button: button_, colours: swatches(key), keeps: el('p', {}, "An app's own picture keeps its colours.") };
    return el('div', { class: 'field', role: 'group', 'aria-labelledby': 'l-mark-title' },
      el('label', { id: 'l-mark-title' }, 'Mark and colour'),
      el('div', { class: 'k-mark-row' }, button_, view.mark.colours, view.mark.keeps),
      // With the fields open, the message of a refused icon stands at them.
      !open && errorLine('icon'),
      errorLine('colour'),
      open && el('div', { class: 'k-mark-fields', id: 'l-mark-fields' }, iconFields(key)));
  }

  // The mark as it is now, in its colour, as the phone draws it.
  function paintMark(key) {
    const { button: node, colours, keeps } = view.mark;
    const picture = ownPicture(key);
    colours.hidden = picture;
    keeps.hidden = !picture;
    const { art, colour } = faceOf(ed, key);
    node.dataset.c = colour;
    node.replaceChildren(drawArt(art.app ? { img: art.app } : art));
    nameSwatch(colours.querySelector('.auto'), COLOURS[0], key);
  }

  // A shortcut is chosen with four buttons and a field or a list, or recorded
  // from the keyboard.
  function shortcutFields(key) {
    const { action } = key;
    const now = () => parseKeys(action.keys);
    const shown = () => {
      clearInvalid('action.keys');
      renderBar();
      renderGrid();
      paint();
    };
    const light = (mods) => buttons.forEach((node, i) => {
      const held = mods.includes(MODIFIERS[i][0]);
      node.toggleAttribute('data-on', held);
      node.setAttribute('aria-pressed', String(held));
    });
    const buttons = MODIFIERS.map(([name, sign, spoken]) => {
      const node = el('button', {
        type: 'button', 'aria-label': spoken, 'data-focus': `mod:${name}`,
      }, sign);
      node.addEventListener('click', () => {
        const { mods, key: one } = now();
        const on = !mods.includes(name);
        change(() => { action.keys = joinKeys(on ? [...mods, name] : mods.filter((m) => m !== name), one); });
        light(now().mods);
        shown();
      });
      return node;
    });
    light(now().mods);
    const input = el('input', { type: 'text', autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false' });
    const list = el('select', { 'data-focus': 'action.keys.named' },
      el('option', { value: '' }), NAMED.map(([v, text]) => el('option', { value: v }, text)));
    const fill = () => {
      const start = now().key;
      input.value = namedKey(start) ? '' : start;
      list.value = namedKey(start) ? start : '';
    };
    fill();
    const step = `${ed.selection.id} action.keys`;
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
    input.addEventListener('blur', () => { ed.endTyping(); });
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

    const heard = el('p', { class: 'k-heard', id: 'l-heard', role: 'status' });
    const record = el('button', {
      type: 'button', class: 'btn', 'data-focus': 'record', 'aria-describedby': heard.id,
      onClick: () => (recording ? recording() : listen()),
    }, 'Record');
    const mods = el('div', { class: 'l-symbols', role: 'group', 'aria-label': 'Modifiers' }, buttons);
    const row = el('div', { class: 'k-mods' }, mods, record);

    // While it listens, every key belongs to the shortcut and to nothing else.
    function listen() {
      const take = (e) => {
        e.preventDefault();
        e.stopPropagation();
        const held = pressedMods(e);
        const one = pressedKey(e);
        light(held);
        if (e.type !== 'keydown' || e.repeat || !one) return;
        if (one === 'escape' && !held.length) {
          end();
          return;
        }
        change(() => { action.keys = joinKeys(held, one); });
        fill();
        shown();
        // Space would press the button with the focus as it is let go.
        window.addEventListener('keyup', (up) => up.preventDefault(), { capture: true, once: true });
        end(el('span', { class: 'k-sr' }, `Recorded ${shortcutSpoken(action.keys)}.`));
      };
      const away = () => end(KEPT);
      // The focus went elsewhere on the page. A window that loses it keeps it here.
      const left = () => { if (document.activeElement !== record) end(); };
      function end(say = '') {
        recording = null;
        window.removeEventListener('keydown', take, true);
        window.removeEventListener('keyup', take, true);
        window.removeEventListener('blur', away);
        record.removeEventListener('blur', left);
        row.removeAttribute('data-esc');
        record.textContent = 'Record';
        heard.replaceChildren(say);
        light(now().mods);
      }
      recording = end;
      record.textContent = 'Stop';
      heard.textContent = LISTENING;
      row.setAttribute('data-esc', '');
      record.focus();
      window.addEventListener('keydown', take, true);
      window.addEventListener('keyup', take, true);
      window.addEventListener('blur', away);
      record.addEventListener('blur', left);
    }

    return [row, heard, keyField];
  }

  function enterField(key) {
    const input = el('input', { type: 'checkbox', checked: !!key.action.enter, 'data-focus': 'action.enter' });
    input.addEventListener('change', () => {
      change(() => {
        if (input.checked) key.action.enter = true;
        else delete key.action.enter;
        autoHold(key, ed.config);
      });
      clearInvalid('action.enter');
      clearInvalid('action.text'); // a line break may be allowed now
      render(); // "Hold" may have turned on
    });
    const error = errorLine('action.enter');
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
        return [selectField('action.app', 'App', action.app, appList(ed.apps), set('app'))];
      case 'url':
        return [textField('action.url', 'Address', action.url ?? '', set('url'))];
      case 'macro':
        return [selectField('action.macro', 'Macro', action.macro, named(ed.config.macros), (value) => {
          action.macro = value;
          autoHold(key, ed.config);
        }, { rebuild: true })];
      case 'system':
        return [selectField('action.op', 'Control', action.op,
          Object.entries(SYSTEM).map(([op, [name]]) => [op, name]), (value) => { action.op = value; })];
      case 'input.keys':
        return [
          ...shortcutFields(key),
          selectField('action.app', 'Only in', action.app === '*' ? '' : action.app ?? '',
            [['', 'Any app'], ...appList(ed.apps)], setOptional('app')),
        ];
      case 'input.text': {
        const text = textField('action.text', 'Text', action.text ?? '', set('text'), { multiline: true });
        text.append(note('warn', PASSWORDS));
        return [
          text,
          enterField(key),
          selectField('action.app', 'Only in', action.app ?? '',
            [['', 'Choose where it may type'], ['*', 'Any app'], ...appList(ed.apps)], setOptional('app')),
        ];
      }
      case 'clipboard':
        return [textField('action.text', 'Text', action.text ?? '', set('text'), { multiline: true })];
      case 'shortcut':
        return [textField('action.name', 'Shortcut name', action.name ?? '', set('name'))];
      case 'page':
        return [selectField('action.page', 'Page', action.page, named(ed.profile.pages), set('page'))];
      case 'profile':
        return [selectField('action.profile', 'Profile', action.profile, named(ed.config.profiles), set('profile'))];
      case 'claude.new':
        return [
          selectField('action.project', 'Project', action.project, named(ed.config.projects), setOptional('project')),
          textField('action.prompt', 'Prompt', action.prompt ?? '', setOptional('prompt'),
            { multiline: true, max: 5000 }),
          selectField('action.mode', 'Open in', action.mode ?? 'terminal',
            [['terminal', 'Terminal'], ['background', 'Background']], set('mode')),
        ];
      case 'claude.prompt':
        return [selectField('action.prompt', 'Prompt', action.prompt, named(ed.config.prompts), set('prompt'))];
      case 'widget.git':
        return [selectField('action.project', 'Project', action.project ?? '',
          [['', 'Whichever needs you first'], ...named(ed.config.projects)], setOptional('project'))];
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
    const step = `${ed.selection.id} action.script`;
    input.addEventListener('input', () => {
      change(() => { action.script = input.value; }, step);
      clearInvalid('action.script');
      renderGrid();
    });
    input.addEventListener('blur', () => { ed.endTyping(); });
    const command = field('action.script', 'Command', input);
    command.append(el('p', { class: 'dim' }, PRINTS));
    const folder = selectField('action.project', 'Folder', action.project ?? '',
      [['', 'Home folder'], ...named(ed.config.projects)], (value) => {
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
      tester = scriptTest({ api, key: selectedKey, look: () => ed.look, number: () => ed.numberOf(selectedKey()) });
    }
    return [command, folder, runs, tester.node];
  }

  // What a key that is switched off would do, whole, above its fields: by its
  // own switch, by its macro's or prompt's, or both. Each is the row of the list
  // "Switched off" for that one thing, with its "Turn on".
  function offSection(key) {
    const { config } = ed;
    const { type, macro, prompt } = key.action;
    const its = (type === 'macro' && config.macros.find((m) => m.id === macro && m.off))
      || (type === 'claude.prompt' && config.prompts.find((p) => p.id === prompt && p.off));
    if (!key.off && !its) return null;
    const turnOn = (apply, row) => {
      const panel = row.closest('.l-side');
      change(apply);
      render();
      // Not on a button, so that a key held down turns on nothing more.
      const next = ['.off-item', '[data-focus="label"]', '[data-focus="action.type"]']
        .map((at) => panel?.querySelector(at)).find(Boolean);
      next?.focus();
    };
    const made = [key.off && ['key', key], its && [type === 'macro' ? 'macro' : 'prompt', its]].filter(Boolean)
      .map(([kind, item]) => offOne({
        kind,
        item,
        where: `${ed.profile.name}, ${ed.page.name}`,
        config,
        apps: ed.appsError ? null : ed.apps,
        keyName,
        stepTypes: STEP_TYPES,
        controls: CONTROLS,
        runs: RUNS,
        turnOn,
        gates,
      }));
    const node = sect('Switched off',
      el('p', {}, 'Phones show it as not usable.'),
      its && el('p', {}, `Its ${type === 'macro' ? 'macro' : 'prompt'} is switched off.`),
      made.find((one) => one.warning)?.warning,
      el('ul', { class: 'list' }, made.map((one) => one.row)));
    node.classList.add('k-off');
    resized.observe(node);
    return node;
  }

  // "Tap" or "Hold", and under them what that means for this key.
  function pressField(key) {
    const choice = (hold, focus, text) => el('button', {
      type: 'button',
      'data-focus': focus,
      onClick: () => {
        if (key.hold === hold) return;
        change(() => { key.hold = hold; });
        clearInvalid('hold');
        paint();
      },
    }, text);
    view.press = [choice(false, 'tap', 'Tap'), choice(true, 'hold', 'Hold')];
    view.pressed = el('p', {});
    return [
      el('div', { class: 'seg wide', role: 'group', 'aria-label': 'How it is pressed' }, view.press),
      errorLine('hold'),
      view.pressed,
    ];
  }

  // Four buttons, each with a picture of the size. The section's title names them.
  function sizeField(key) {
    const list = key.action.type === 'slider.volume' ? SIZES.filter(([v]) => v.endsWith('2')) : SIZES;
    const error = errorLine('size');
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
    if (type === 'macro') return ed.config.macros.length > 0;
    if (type === 'claude.new') return ed.config.projects.length > 0;
    if (type === 'claude.prompt') return ed.config.prompts.length > 0;
    return true;
  }

  // The label, and how much of the 40 it takes.
  function nameField(key) {
    const node = textField('label', 'Name', key.label, (value) => { key.label = value; }, { max: 40 });
    // Hidden in the label, so that the field is called "Name"; read as its description.
    view.count = el('span', { id: 'l-label-count', 'aria-hidden': 'true' });
    node.querySelector('label').append(view.count);
    node.querySelector('input').setAttribute('aria-describedby', view.count.id);
    return node;
  }

  // Under each field that the key is not finished without, a line while it is empty.
  function wantedLines(key, section) {
    const names = key.action.type === 'input.keys' ? ['keys'] : [NEEDS[key.action.type] ?? []].flat();
    for (const name of names) {
      const control = section.querySelector(`[data-focus="action.${name}"]`);
      const holder = control?.closest('.field');
      if (!holder) continue;
      const line = el('p', { class: 'k-why', id: `l-why-${name}`, role: 'status' });
      holder.lastChild.before(line);
      view.wanted.push({ name, line, control });
    }
  }

  function needRow(row, at) {
    const [picture, kind, spoken] = STATES[row.ok];
    const who = (name) => name && el('span', { class: 'k-name', title: name }, name);
    const { go } = row;
    return el('li', { class: kind },
      icon(picture),
      el('div', {},
        spoken && el('span', { class: 'k-sr' }, spoken),
        who(row.name),
        row.text,
        (row.small || row.smallName) && el('small', {}, who(row.smallName), row.small)),
      go && row.ok !== true && el('a', {
        class: 'link',
        href: `#${go.page}`,
        'aria-label': go.label ?? `${go.text}: ${row.text}`,
        'data-focus': `need:${at}`,
        onClick: () => { if (go.what) askFor(go.page, go.what); },
      }, go.text));
  }

  // What follows the key: it is called after every change in the panel.
  function paint() {
    const key = selectedKey();
    if (!view || key?.id !== view.id) {
      unfinishedPill.remove();
      number.remove();
      return;
    }
    const { action } = key;
    const lacks = missing(action);
    const header = view.first.closest('.l-side')?.querySelector('header h2');
    number.textContent = `F${ed.numberOf(key)}`;
    header?.before(number);
    if (lacks.length && header) header.after(unfinishedPill);
    else unfinishedPill.remove();
    if (view.mark) paintMark(key);
    if (view.count) view.count.textContent = `${Array.from(key.label).length} of 40`;
    for (const { name, line, control } of view.wanted) {
      let text = lacks.includes(name) ? WANTED[name] : '';
      if (text && name === 'keys' && action.keys) text += UNSAVED;
      if (line.textContent !== text) line.replaceChildren(...(text ? [icon('warn'), el('span', {}, text)] : []));
      if (text) control.setAttribute('aria-describedby', line.id);
      else control.removeAttribute('aria-describedby');
    }
    const does = NO_SENTENCE.includes(action.type) ? '' : sentence(DOES, action);
    view.does.textContent = does;
    view.does.hidden = !does;
    view.open?.setAttribute('aria-label',
      `Open the macro ${ed.config.macros.find((m) => m.id === action.macro)?.name ?? ''}`);
    if (view.press) {
      const [tap, hold] = view.press;
      tap.setAttribute('aria-pressed', String(!key.hold));
      hold.setAttribute('aria-pressed', String(key.hold));
      const first = action.type === 'input.text' ? WITH_RETURN : sentence(TAPS, action);
      view.pressed.textContent = [
        key.hold && HELD,
        (!key.hold || action.type === 'input.text') && first,
        runsCommand(action, ed.config) && ASKS_HOLD,
      ].filter(Boolean).join(' ');
    }
    const rows = [
      ...lacks.map((name) => ({ ok: false, text: LACKING[name], small: 'Missing.' })),
      ...needs(action, { facts: ed.facts.now, config: ed.config }),
    ];
    const said = JSON.stringify(rows);
    if (said !== view.said) {
      view.said = said;
      view.needs.replaceChildren(...rows.map(needRow));
    }
  }

  // "Move to…", "Duplicate" and "Remove". What the view cannot do yet has no button.
  function footButtons(key) {
    const moveTo = () => {
      const others = ed.profile.pages.filter((p) => p.kind === 'keys' && p.id !== ed.page.id);
      if (!others.length) return [{ text: 'No other page', disabled: true, why: 'Add a page first' }];
      return others.map((p) => ({
        text: p.name,
        disabled: ed.freeSlot(p, selectedKey()) === null,
        why: 'That page is full',
        run: () => ed.moveTo(selectedKey(), p.id),
      }));
    };
    const move = ed.moveTo && button('move', 'Move to…', undefined);
    const copy = ed.duplicate && button('duplicate', 'Duplicate', () => ed.duplicate(selectedKey()));
    return [
      move && menu(move, moveTo, 'Move to').node,
      copy,
      button('remove', 'Remove', () => {
        if (ed.remove) ed.remove(key);
        else ed.removeKey(key.id);
      }, { class: 'btn end', 'data-danger': true }),
    ].filter(Boolean);
  }

  function build(key) {
    recording?.();
    gates = [];
    resized.disconnect();
    const widget = isWidget(key.action.type); // it has no icon to choose and nothing to hold
    const labelled = !['widget.git', 'widget.clock', 'widget.usage'].includes(key.action.type);
    view = { id: key.id, wanted: [] };
    if (markOpen !== key.id) markOpen = null;
    const off = offSection(key);
    const looks = part(null,
      labelled && nameField(key),
      !widget && markField(key));
    view.does = el('p', {});
    view.open = key.action.type === 'macro'
      ? button('open-macro', 'Open', () => openAt('macros', { macro: key.action.macro })) : null;
    const does = part('What it does',
      selectField('action.type', 'Action', key.action.type,
        Object.entries(TYPES).filter(([type]) => type === key.action.type || hasChoice(type, key))
          .map(([type, [name]]) => [type, name]),
        (type) => {
          key.action = newAction(ed, type);
          if (isWidget(type)) {
            Object.assign(key, { label: WIDGETS[type], icon: { type: 'auto' }, hold: false });
            if (type === 'slider.volume') key.h = 2;
          }
          autoHold(key, ed.config);
        }, {
          rebuild: true,
          cleared: 'action',
          refuse: (type) => type === 'widget.script' && noScript(key) && TOO_MANY,
        }),
      actionFields(key),
      view.does,
      view.open);
    wantedLines(key, does);
    // A tap on a script key runs a command, so it can ask for a hold.
    const held = (!widget || key.action.type === 'widget.script') && part('How it is pressed', pressField(key));
    const size = part('Size', sizeField(key));
    size.firstChild.id = 'l-size-title';
    view.needs = el('ul', { class: 'k-needs' });
    const wants = part('What this key needs', view.needs);
    view.first = does;
    return {
      title: keyName(key),
      body: [off, looks, does, held, size, wants],
      foot: footButtons(key),
    };
  }

  // Called after build, once the panel is in the page. fresh: another panel than
  // before. What the program says about itself is then read, at most once in 5 s.
  function paintUsable(fresh) {
    if (!fresh || !selectedKey()) return;
    ed.facts.get().then(() => { if (ed.alive) paint(); });
  }

  // The test of a key that is left goes, and a run under way with it.
  function dropTest() {
    recording?.();
    const key = selectedKey();
    if (key?.id === tester?.id && key?.action.type === 'widget.script' && !key.off) return;
    tester?.destroy();
    tester = null;
  }

  return {
    build,
    paintUsable,
    paintTest: () => {
      tester?.paint();
      paint();
    },
    dropTest,
    destroy: () => {
      recording?.();
      resized.disconnect();
      document.removeEventListener('scroll', look, { capture: true });
      window.removeEventListener('resize', look);
      tester?.destroy();
    },
  };
}
