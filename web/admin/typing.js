// Shortcuts as the configuration has them, "cmd+shift+p", and as the editor
// shows them (spec 75.3 and 91.3). No DOM.

// The modifiers in the order in which they are stored: name, sign, spoken name.
export const MODIFIERS = [
  ['cmd', '⌘', 'Command'], ['shift', '⇧', 'Shift'], ['alt', '⌥', 'Option'], ['ctrl', '⌃', 'Control'],
];

// The keys with a name: stored name, name in the list, sign on a key.
export const NAMED = [
  ['return', 'Return', '↩'], ['tab', 'Tab', '⇥'], ['space', 'Space', '␣'], ['delete', 'Delete', '⌫'],
  ['forwarddelete', 'Forward delete', '⌦'], ['escape', 'Escape', '⎋'],
  ['left', 'Left', '←'], ['right', 'Right', '→'], ['up', 'Up', '↑'], ['down', 'Down', '↓'],
  ['home', 'Home', '↖'], ['end', 'End', '↘'], ['pageup', 'Page up', '⇞'], ['pagedown', 'Page down', '⇟'],
  ...Array.from({ length: 20 }, (_, i) => [`f${i + 1}`, `F${i + 1}`, `F${i + 1}`]),
];

export const namedKey = (key) => NAMED.find(([name]) => name === key);

// The modifiers a shortcut holds, and its one key, '' while there is none.
export function parseKeys(keys = '') {
  let key = keys;
  const mods = [];
  for (const [name] of MODIFIERS) {
    if (!key.startsWith(`${name}+`)) continue;
    mods.push(name);
    key = key.slice(name.length + 1);
  }
  return { mods, key };
}

export const joinKeys = (mods, key) => MODIFIERS.filter(([name]) => mods.includes(name))
  .map(([name]) => `${name}+`).join('') + key;

// A character as a key writes it: in upper case, where that is one character.
const upper = (char) => (Array.from(char.toUpperCase()).length === 1 ? char.toUpperCase() : char);

const signsOf = (mods) => MODIFIERS.filter(([name]) => mods.includes(name)).map(([, sign]) => sign).join('');

// The signs of a shortcut, "⌘⇧P": the picture of its key. '' without a key.
export function shortcutSigns(keys) {
  const { mods, key } = parseKeys(keys);
  return key && signsOf(mods) + (namedKey(key)?.[2] ?? upper(key));
}

// The picture of a shortcut's key: its signs, or '' if they are too wide for one.
// The Mac decides the same way for the phone (internal/actions/layout.go).
export function shortcutPicture(keys) {
  const signs = shortcutSigns(keys);
  return parseKeys(keys).mods.length <= 2 && Array.from(signs).length <= 4 ? signs : '';
}

// A shortcut in the list "Switched off": a key with a name is called by it, as
// in the list of the editor, because not every sign is known.
export function shortcutText(keys) {
  const { mods, key } = parseKeys(keys);
  return signsOf(mods) + (namedKey(key)?.[1] ?? upper(key));
}

// True for a key that types, presses a shortcut or a media key: these need the
// permission of macOS.
export const sendsKeys = (action) => action.type === 'input.keys' || action.type === 'input.text'
  || (action.type === 'system' && !!action.op?.startsWith('media.'));
