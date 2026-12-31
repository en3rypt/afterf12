// The kinds of keys, for the Deck view and its parts: names, automatic symbols
// and the rules that need no page.

import { parseKeys } from './typing.js';

export const TOO_MANY = 'Too many script keys';

// operation: name, automatic symbol
export const SYSTEM = {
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
export const TYPES = {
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
export const WIDGETS = {
  'slider.volume': 'Volume',
  'widget.sessions': 'Sessions',
  'widget.git': 'Git status',
  'widget.clock': 'Clock',
  'widget.usage': 'Claude limits', // a new one shows Claude's
  'widget.script': 'Script',
};
export const isWidget = (type) => Object.hasOwn(WIDGETS, type);

// How often a script key runs by itself, in seconds; '' only on a tap.
export const RUNS = [
  ['', 'Only when tapped'], ['30', 'Every 30 seconds'], ['60', 'Every minute'],
  ['300', 'Every 5 minutes'], ['900', 'Every 15 minutes'], ['3600', 'Every hour'],
];

// The fields an action cannot be saved without, where the editor may have none to
// give. A shortcut needs a key in its "keys", which lacks() looks at.
export const NEEDS = {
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

// The fields of an action that still lack their value.
export const missing = (action) => (action.type === 'input.keys'
  ? (parseKeys(action.keys).key ? [] : ['keys'])
  : [NEEDS[action.type]].flat().filter((name) => name && !action[name]));

// True if the page has a free place for a key of this size, on the grid of
// 4 x 6 that layout.js has.
export function hasRoom(on, { w, h }) {
  for (let y = 0; y + h <= 6; y++) {
    for (let x = 0; x + w <= 4; x++) {
      const taken = on.keys.some((k) => {
        const [kx, ky] = [k.slot % 4, Math.floor(k.slot / 4)];
        return x < kx + k.w && kx < x + w && y < ky + k.h && ky < y + h;
      });
      if (!taken) return true;
    }
  }
  return false;
}

export const short = (text, n) => Array.from(text).slice(0, n).join('');

// Lists for a select, as [value, text] pairs. apps is null until it is known.
export const appList = (apps) => (apps ?? []).map((a) => [a.id, a.name]);
export const named = (list) => list.map((item) => [item.id, item.name]);

// The action of a new key of this type. state has apps, config, profile and page.
export function newAction({ apps, config, profile, page }, type, op = 'mic.mute') {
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
    case 'page': return { type, page: another(profile.pages, page) };
    case 'profile': return { type, profile: another(config.profiles, profile) };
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

// True for a key that runs a command: a script, or a macro with one in a step.
export const runsCommand = ({ type, macro }, config) => type === 'widget.script'
  || (type === 'macro' && !!config.macros.find((m) => m.id === macro)?.steps.some((s) => s.type === 'shell'));

// Hold turns on by itself for a key that runs a command and for a text that
// presses Return.
export function autoHold(key, config) {
  const { type, enter } = key.action;
  if ((type === 'input.text' && enter) || runsCommand(key.action, config)) key.hold = true;
}
