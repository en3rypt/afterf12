// What a key needs so that a phone can use it. Each row has ok: true, false, or
// null where it is not known. Not known is never said to be missing. No DOM.

import { isWidget } from './kinds.js';
import { RIGHTS, levelOf, rightOf } from './rights.js';
import { sendsKeys } from './typing.js';

const NOT_KNOWN = 'Not known.';
const AGENTS = [['claude', 'Claude Code'], ['codex', 'Codex']];

// A row. name is what a person typed and stands before the text, smallName
// before the small one. go is where it can be put right.
const row = (ok, text, small = '', more = {}) => ({ ok, text, small: ok === null && !small ? NOT_KNOWN : small, ...more });

const toPage = (page, name) => ({ go: { text: name, page } });

// The right on the phone: one row for each phone that lacks it, else one row.
function rightRows(action, devices) {
  const right = rightOf(action);
  if (right === null) return [];
  if (!right) {
    return [row(true, 'No right on the phone',
      isWidget(action.type) ? 'Every paired phone sees it.' : 'Every paired phone can use it.')];
  }
  const does = RIGHTS.find(([id]) => id === right)[2];
  const all = `The right to ${does}`;
  if (!devices) return [row(null, all)];
  if (!devices.length) return [row(false, all, 'No phone is paired yet.', toPage('phones', 'Phones'))];
  const lacking = devices.filter((device) => !device.may.includes(right));
  if (!lacking.length) {
    return devices.length === 1
      ? [row(true, all, ' has it.', { smallName: devices[0].name })]
      : [row(true, all, `All ${devices.length} phones have it.`)];
  }
  return lacking.map((device) => row(false,
    levelOf(device.may) === 'view' ? ' is set to View only' : ` may not ${does}`,
    'The key shows there as not usable.', {
      name: device.name,
      go: { text: 'Change', page: 'phones', what: { phone: device.id }, label: `Change what ${device.name} may do` },
    }));
}

function permission(facts) {
  const ok = facts.input ? facts.input.allowed : null;
  return row(ok, 'The system\'s permission', ok === false ? 'The system doesn\'t allow it yet.' : '',
    toPage('settings', 'Settings'));
}

// A connected agent, by name. One that is not known may be connected.
function agent(facts) {
  const names = AGENTS.filter(([id]) => facts[id]?.installed).map(([, name]) => name);
  const known = AGENTS.every(([id]) => facts[id]);
  const none = known ? false : null;
  const ok = names.length ? true : none;
  return row(ok, 'An agent is connected', ok === false ? 'No agent is connected.' : names.join(', '),
    toPage('agents', 'Agents'));
}

// What the key needs besides the right on the phone.
function others(action, facts, config) {
  const { settings } = config;
  switch (action.type) {
    case 'input.keys':
    case 'input.text':
      return [
        row(settings.input.on, 'Keys that type are switched on',
          settings.input.on ? '' : 'They are switched off.', toPage('settings', 'Settings')),
        permission(facts),
        row(facts.encrypted, 'An encrypted connection',
          facts.encrypted === false ? 'The phones are on plain Wi-Fi.' : '', toPage('phones', 'Phones')),
      ];
    case 'claude.approvals':
    case 'claude.new':
    case 'widget.sessions':
      return [agent(facts)];
    case 'claude.prompt': {
      const follows = facts.claude ? facts.claude.follow : null;
      return [agent(facts), row(follows, 'Follow-up prompts are switched on',
        follows === false ? 'Without them, it can only copy.' : '', toPage('agents', 'Agents'))];
    }
    case 'widget.git':
      return [row(settings.git.show, 'Git status is switched on',
        settings.git.show ? '' : 'It is switched off.', toPage('settings', 'Settings'))];
    case 'widget.usage':
      // Whether Claude's limits are read is not among the facts.
      return [action.agent === 'codex'
        ? row(settings.usage.codex, 'Reading the limits is switched on',
          settings.usage.codex ? '' : 'It is switched off.', toPage('agents', 'Agents'))
        : row(null, 'Reading the limits is switched on', `${NOT_KNOWN} Look under Agents.`, toPage('agents', 'Agents'))];
    default:
      return sendsKeys(action) ? [permission(facts)] : [];
  }
}

export function needs(action, { facts, config }) {
  const more = others(action, facts, config);
  return [
    ...rightRows(action, facts.devices),
    ...(more.length ? more : [row(true, 'Nothing else', 'It works on plain Wi-Fi.')]),
  ];
}
