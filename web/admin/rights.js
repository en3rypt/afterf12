// The rights of phones, the levels that go by one name, and which right a key
// needs.

// The rights a phone can have: the name in the data, the tick box, the short
// name and what it covers.
export const RIGHTS = [
  ['keys', 'Press keys', 'press keys',
    'Open apps and links, sound and media keys, lock, copy text, bring a session to the front'],
  ['macros', 'Run macros and shortcuts', 'run macros',
    'They can run commands on this Mac. Includes stopping them and seeing their output'],
  ['approve', 'Answer requests', 'answer requests',
    'See and answer Claude\'s and Codex\'s requests, with the commands and changes in them'],
  ['sessions', 'Manage sessions', 'manage sessions', 'Start and stop sessions, send prompts'],
  ['read', 'Read titles, names and conversations', 'read conversations',
    'Titles of pull requests, names of checks, and conversations if you keep them. '
    + 'Only over an encrypted connection.'],
  ['type', 'Press shortcuts and type stored text', 'type',
    'Only what you have written in the editor. Only over an encrypted connection.'],
];
// "Full control" is every right but the last two, which are only given by themselves.
export const FULL = RIGHTS.slice(0, -2).map(([id]) => id);

// The line under a phone's name.
export function summary(may) {
  const names = RIGHTS.filter(([id]) => may.includes(id)).map(([, , short]) => short);
  if (FULL.every((id) => may.includes(id))) {
    return ['Full control', ...names.slice(FULL.length)].join(', ');
  }
  if (!names.length) return 'View only';
  const text = names.join(', ');
  return text[0].toUpperCase() + text.slice(1);
}

// The three levels: the ID, the name and the rights. 'read' and 'type' are given
// beside a level.
export const LEVELS = [
  ['view', 'View only', []],
  ['keys', 'Press keys', ['keys']],
  ['full', 'Full control', FULL],
];
const BESIDE = ['read', 'type'];

// The level whose rights are exactly these, or ''.
export function levelOf(may) {
  const rights = may.filter((id) => !BESIDE.includes(id));
  const level = LEVELS.find(([, , its]) => its.length === rights.length && its.every((id) => rights.includes(id)));
  return level?.[0] ?? '';
}

// The rights of a phone that had may and is now at this level.
export function withLevel(may, level) {
  const [, , rights] = LEVELS.find(([id]) => id === level);
  return level === 'view' ? [...rights] : [...rights, ...BESIDE.filter((id) => may.includes(id))];
}

// The right that a key with this action needs, '' for none, or null for an
// action that isn't known here.
export function rightOf(action) {
  switch (action?.type) {
    case 'app':
    case 'url':
    case 'system':
    case 'clipboard':
    case 'slider.volume':
      return 'keys';
    case 'macro':
    case 'shortcut':
    case 'widget.script':
      return 'macros';
    case 'claude.approvals':
      return 'approve';
    case 'claude.new':
    case 'claude.prompt':
      return 'sessions';
    case 'input.keys':
    case 'input.text':
      return 'type';
    case 'page':
    case 'profile':
    case 'widget.sessions':
    case 'widget.git':
    case 'widget.clock':
    case 'widget.usage':
      return '';
    default:
      return null;
  }
}
