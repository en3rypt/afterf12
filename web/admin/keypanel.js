// The panel of a key on the Deck view, and the art of a key.

import { el } from '/s/shared/dom.js';
import { symbol, SYMBOLS } from '/s/shared/symbols.js';
import { sect, toggle } from './parts.js';
import { scriptTest } from './script.js';
import { offBlock } from './templates.js';
import { MODIFIERS, NAMED, namedKey, parseKeys, joinKeys, shortcutPicture, sendsKeys } from './typing.js';
import { SYSTEM, TYPES, WIDGETS, RUNS, TOO_MANY, isWidget, short, appList, named, newAction, autoHold } from './kinds.js';

const PASSWORDS = "Don't store passwords here: the text is in your configuration. In a terminal, Return runs "
  + 'what was typed.';
const NOT_USABLE = "Not usable yet. See Settings, 'Keyboard'.";

// The agents whose usage limits a widget can show.
const AGENTS = [['claude', 'Claude'], ['codex', 'Codex']];

const PRINTS = "What it prints is shown on the key. A line '@value 42' draws a bar, "
  + "'@state ok' or '@state bad' gives it a colour. It may take up to 30 seconds.";
const WHEN = 'Runs only while a phone is connected that may run macros. Such phones see what it prints.';

// The sizes of a key, as width x height.
const SIZES = [['1x1', 'Normal'], ['2x1', '2 wide'], ['1x2', '2 high'], ['2x2', '2 wide, 2 high']];

// Whether macOS let keys be sent when it was last asked about; undefined at first.
let allowed;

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
  return el('b', {}, art.text);
}
export function createKeyPanel(ed) {
  const {
    api, change, field, errorLine, textField, selectField, button, clearInvalid, render, renderBar, renderGrid,
    unfit, noScript, keyName, showOff, selectedKey,
  } = ed;
  let tester = null; // the test of the script key in the panel
  let usableLine = null; // "Not usable yet", in the panel of a key that sends keys
  let looked = false; // whether the permission was read for the panel on screen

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

  // Says under a key that sends keys that it can't yet: the switch is off, or
  // macOS doesn't allow it. The second is read once for each panel.
  // fresh: another panel than before, so the permission is read again.
  function paintUsable(fresh) {
    if (fresh) looked = false;
    if (!usableLine) return;
    const key = selectedKey();
    const sends = !!key && sendsKeys(key.action);
    const { on } = ed.config.settings.input;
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
    if (ed.alive) paintUsable();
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
    return [el('div', { class: 'l-symbols', role: 'group', 'aria-label': 'Modifiers' }, buttons), keyField];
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
      render(); // "Hold to run" may have turned on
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
          Object.entries(SYSTEM).map(([op, [name]]) => [op, name]), (value) => {
            action.op = value;
            paintUsable(); // only a media key needs the permission
          }), usable()];
      case 'input.keys':
        return [
          ...shortcutFields(key),
          selectField('action.app', 'Only in', action.app === '*' ? '' : action.app ?? '',
            [['', 'Any app'], ...appList(ed.apps)], setOptional('app')),
          usable(),
        ];
      case 'input.text': {
        const text = textField('action.text', 'Text', action.text ?? '', set('text'), { multiline: true });
        text.append(el('p', { class: 'dim' }, PASSWORDS));
        return [
          text,
          enterField(key),
          selectField('action.app', 'Only in', action.app ?? '',
            [['', 'Choose where it may type'], ['*', 'Any app'], ...appList(ed.apps)], setOptional('app')),
          usable(),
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
      tester = scriptTest({ api, key: selectedKey, look: () => ed.config.settings.look });
    }
    return [command, folder, runs, tester.node];
  }

  // What stands above the fields of a key that is switched off, by its own
  // switch, by its macro's or prompt's, or both.
  function offBlocks(key) {
    const { type, macro, prompt } = key.action;
    let its = null;
    if (type === 'macro' && ed.config.macros.find((m) => m.id === macro)?.off) its = ['macro', macro];
    else if (type === 'claude.prompt' && ed.config.prompts.find((p) => p.id === prompt)?.off) its = ['prompt', prompt];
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
    const error = errorLine('hold');
    return el('div', {}, el('div', { class: 'line' }, input, el('label', { for: input.id }, 'Hold to run')), error);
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

  function build(key) {
    usableLine = null;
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
      actionFields(key));
    // A tap on a script key runs a command, so it can ask for a hold.
    const held = part('How it is pressed', (!widget || key.action.type === 'widget.script') && holdField(key));
    const size = part('Size', sizeField(key));
    size.firstChild.id = 'l-size-title';
    return {
      title: keyName(key),
      body: [off, looks, does, held, size],
      foot: [button('remove', 'Remove key', () => ed.removeKey(key.id), { class: 'btn end', 'data-danger': true })],
    };
  }

  // The test of a key that is left goes, and a run under way with it.
  function dropTest() {
    const key = selectedKey();
    if (key?.id === tester?.id && key?.action.type === 'widget.script' && !key.off) return;
    tester?.destroy();
    tester = null;
  }

  return {
    build,
    paintUsable,
    paintTest: () => tester?.paint(),
    dropTest,
    destroy: () => tester?.destroy(),
  };
}
