// Parts that several views of the editor use.
import { el } from '/s/shared/dom.js';
import { icon } from './icons.js';

const WIDE = '(min-width: 1370px)'; // from here on a panel stands in the page
const FIELDS = 'input, select, textarea, button, a[href]';
const usable = (field) => !field.disabled && field.getClientRects().length > 0;
let ids = 0;
const nextId = (what) => `${what}-${++ids}`;

// A button with only a picture. The name is read out and shown by the pointer.
export function iconButton(name, label, onClick, attrs = {}) {
  if (!label) throw new Error('a button with only a picture needs a name');
  return el('button', {
    type: 'button', class: 'btn icon quiet', 'aria-label': label, title: label, onClick, ...attrs,
  }, icon(name));
}

export const card = (title, attrs, ...kids) => el('section', { ...attrs, class: `card ${attrs?.class ?? ''}`.trim() },
  el('header', {}, el('h2', {}, title)), el('div', { class: 'body' }, ...kids));

export const sect = (title, ...kids) => el('section', { class: 'sect' }, title && el('h3', {}, title), ...kids);

export const note = (kind, ...kids) => el('div', { class: kind === 'warn' ? 'note warn' : 'note' },
  icon(kind === 'warn' ? 'warn' : 'help'), el('div', {}, ...kids));

// On or off, with the look of a switch. It is a checkbox in all else.
export const toggle = (attrs = {}) => el('input', { type: 'checkbox', role: 'switch', class: 'sw', ...attrs });

// One setting: its name and what it means, and the switch at the right.
export const option = (id, control, label, ...about) => {
  control.id = id;
  return el('div', { class: 'opt' },
    el('div', { class: 'grow' }, el('label', { for: id }, label), ...about), control);
};

// A state in words. 'warn' has the warning sign, every other kind a dot.
export const pill = (kind, text) => el('span', { class: kind ? `pill ${kind}` : 'pill' },
  kind === 'warn' ? icon('warn') : el('i', { class: 'dot' }), text);

export const tile = (name) => el('span', { class: 'tile' }, icon(name));

// Nothing here: a picture, what is the case, what to do, and a button if given.
export const empty = (name, title, text, action) => el('div', { class: 'e-empty' },
  icon(name), el('b', {}, title), text && el('p', {}, text), action);

export const twoLines = (title, text) => el('span', { class: 'two' },
  el('b', { title }, title), el('small', { title: text }, text));

const relative = new Intl.RelativeTimeFormat('en', { numeric: 'always' });

// When a phone that isn't online was there last, in words.
export function lastSeen(ms) {
  const s = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  const [size, unit] = s >= 86400 ? [86400, 'day']
    : s >= 3600 ? [3600, 'hour']
      : s >= 60 ? [60, 'minute']
        : [1, 'second'];
  return `Last seen ${relative.format(-Math.floor(s / size), unit)}`;
}

let shown = null; // the drawer that is open

// A panel that, in a narrow window, lies over the page: a 'list' from the left,
// a 'sheet' from the lower edge. The node stays where it is in the page. While
// it is open, everything else is out of reach.
export function drawer(node, { name, opener, kind }) {
  const wide = matchMedia(WIDE);
  let veil = null; // there while the drawer is open
  let inerted = []; // what this drawer has made inert
  let before = []; // the attributes of the node as they were

  node.classList.add(kind === 'sheet' ? 'p-over' : 'p-list');
  opener.setAttribute('aria-haspopup', 'dialog');
  opener.setAttribute('aria-expanded', 'false');

  function onKeydown(e) {
    // A question, a menu or a search with text takes Escape for itself.
    if (e.key !== 'Escape' || e.target.closest?.('[data-esc]')) return;
    e.preventDefault();
    e.stopPropagation(); // the view's own Escape must not act too
    close();
  }

  function open() {
    if (veil || wide.matches) return;
    shown?.close();
    shown = handle;
    // A name that changes while the page stands is asked for at each opening.
    const called = typeof name === 'function' ? name() : name;
    const attrs = { 'data-open': '', role: 'dialog', 'aria-modal': 'true', 'aria-label': called };
    before = Object.keys(attrs).map((key) => [key, node.getAttribute(key)]);
    for (const [key, value] of Object.entries(attrs)) node.setAttribute(key, value);
    veil = el('div', { class: 'veil', onClick: () => close() });
    // A press on the veil leaves the focus in the drawer, so that it can be given back.
    veil.addEventListener('mousedown', (e) => e.preventDefault());
    node.before(veil);
    for (let at = node; at.parentElement && at.id !== 'app'; at = at.parentElement) {
      for (const other of at.parentElement.children) {
        if (other === at || other === veil || other.hasAttribute('inert')) continue;
        other.setAttribute('inert', '');
        inerted.push(other);
      }
    }
    document.addEventListener('keydown', onKeydown, true);
    opener.setAttribute('aria-expanded', 'true');
    const first = [...node.querySelectorAll('[autofocus]'), ...node.querySelectorAll(FIELDS)].find(usable);
    first?.focus();
  }

  // back: whether the focus goes to the opener, if the drawer had it.
  function close(back = true) {
    if (!veil) return;
    // On the body it is nowhere: a click on plain text, or a part drawn anew.
    const had = node.contains(document.activeElement) || document.activeElement === document.body;
    shown = null;
    document.removeEventListener('keydown', onKeydown, true);
    veil.remove();
    veil = null;
    for (const other of inerted) other.removeAttribute('inert');
    inerted = [];
    for (const [key, value] of before) {
      if (value === null) node.removeAttribute(key);
      else node.setAttribute(key, value);
    }
    opener.setAttribute('aria-expanded', 'false');
    if (back && had) opener.focus();
  }

  const onWidth = () => { if (wide.matches) close(false); };
  wide.addEventListener('change', onWidth);

  const handle = {
    open,
    close: () => close(),
    get isOpen() { return veil !== null; },
    destroy() {
      close();
      wide.removeEventListener('change', onWidth);
      opener.removeAttribute('aria-haspopup');
      opener.removeAttribute('aria-expanded');
    },
  };
  return handle;
}

// What was just done, with the way back. node stays in the page, empty, so that
// a screen reader hears what comes. The message stays until the next one or
// hush(): a person may read slowly.
export function said() {
  const node = el('div', { class: 'e-said-place', role: 'status' });
  const hush = () => node.replaceChildren();
  const say = (text, undo) => {
    const back = undo && el('button', { type: 'button', class: 'btn quiet', onClick: () => {
      undo();
      hush();
      [...document.querySelectorAll('[data-after-undo]')].find(usable)?.focus();
    } }, 'Undo');
    node.replaceChildren(el('div', { class: 'e-said' }, icon('check'), el('span', {}, text), back));
  };
  return { node, say, hush };
}

// A question before something is lost. The way out comes first, has the focus,
// and is what Escape does. If onGo fails, its message stands in the question.
// heads: what is lost and what is kept stand under "What stops" and "What stays".
// other: { label, run }, a third way between the two, which leaves the question
// open; what run throws stands in the question too.
export function ask({ title, text, lost = [], kept = [], heads = false, after, stay, other, go, onGo, onStay }) {
  const id = nextId('e-ask');
  const error = el('p', { class: 'error', role: 'alert' });
  const stayButton = el('button', { type: 'button', class: 'btn', onClick: () => onStay?.() }, stay);
  const goButton = el('button', { type: 'button', class: 'btn fill-bad', onClick: async () => {
    if (goButton.hasAttribute('aria-disabled')) return;
    goButton.setAttribute('aria-disabled', 'true'); // not disabled: the focus stays
    error.textContent = '';
    try {
      await onGo();
    } catch (err) {
      error.textContent = err.message;
      goButton.removeAttribute('aria-disabled');
    }
  } }, go);
  const lines = (list, kind, picture) => list.map((line) => el('li', { class: kind }, icon(picture), el('span', {}, line)));
  const [losing, keeping] = [lines(lost, 'lost', 'x'), lines(kept, 'kept', 'check')];
  const list = (items, head) => items.length > 0 && [head && el('h3', {}, head), el('ul', {}, items)];
  const lists = heads ? [list(losing, 'What stops'), list(keeping, 'What stays')] : list([...losing, ...keeping]);
  const node = el('div', { class: 'e-ask', role: 'group', 'aria-labelledby': id, 'data-esc': true },
    el('b', { id }, title), text && el('p', {}, text), lists,
    after && el('p', {}, after), error, el('div', { class: 'acts' }, stayButton, goButton));
  if (other) {
    goButton.before(el('button', { type: 'button', class: 'btn', onClick: async () => {
      error.textContent = '';
      try {
        await other.run();
      } catch (err) {
        error.textContent = err.message;
      }
    } }, other.label));
  }
  node.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    e.preventDefault();
    e.stopPropagation();
    stayButton.click();
  });
  queueMicrotask(() => stayButton.focus()); // once the caller has put it in the page
  return node;
}

// What can't be done, with its cause and the ways on. kind: 'warn' or 'bad'.
export const cannot = ({ kind, title, text, acts }) => el('div', { class: `e-failed ${kind}`, role: 'alert' },
  icon(kind === 'bad' ? 'x' : 'warn'),
  el('div', {}, el('b', {}, title), text && el('p', {}, text)),
  acts && el('div', { class: 'acts' }, acts));

// How many of the most there may be.
export const count = (n, max) => el('span', { class: n >= max ? 'tag full' : 'tag' }, `${n} of ${max}`);

// Why nothing more can be added. The caller switches its control off with
// aria-disabled and points its aria-describedby at this node's id.
export const limit = (text) => el('div', { class: 'e-limit', id: nextId('e-limit') }, icon('warn'), el('span', {}, text));

// A search field. Escape clears it before it does anything else; Down leaves it.
// To set it from outside, set the input's value and send it an 'input' event.
export function search({ label, onInput, onDown }) {
  const field = el('input', { type: 'search', placeholder: label, 'aria-label': label, 'data-local': true });
  const node = el('div', { class: 'search' }, icon('search'), field);
  const held = () => {
    node.toggleAttribute('data-esc', field.value !== '');
    if (!field.value) wipeButton.remove();
    else if (!wipeButton.parentNode) node.append(wipeButton);
  };
  const wipe = () => {
    field.value = '';
    field.focus();
    held();
    onInput?.('');
  };
  const wipeButton = iconButton('close', 'Clear the search', wipe);
  field.addEventListener('input', () => {
    held();
    onInput?.(field.value);
  });
  node.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && field.value) wipe();
    else if (e.key === 'ArrowDown' && e.target === field && onDown) onDown();
    else return;
    e.preventDefault();
    e.stopPropagation();
  });
  return node;
}

// Text as it is searched: without capitals and accents.
export const fold = (text) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();

// The text, with every place where wanted is found in a <mark>.
export function marked(text, wanted) {
  const want = fold(wanted.trim());
  if (!want) return [text];
  let plain = '';
  const from = []; // from[i]: where in text the unit i of plain comes from
  let i = 0;
  for (const sign of text) {
    for (const unit of fold(sign).split('')) {
      plain += unit;
      from.push(i);
    }
    i += sign.length;
  }
  from.push(text.length);
  const out = [];
  let done = 0;
  for (let hit = plain.indexOf(want); hit >= 0; hit = plain.indexOf(want, hit + want.length)) {
    let end = hit + want.length;
    while (end < plain.length && from[end] === from[end - 1]) end++; // the rest of a sign
    if (from[hit] < done) continue;
    out.push(text.slice(done, from[hit]), el('mark', {}, text.slice(from[hit], from[end])));
    done = from[end];
  }
  out.push(text.slice(done));
  return out.filter((part) => part !== '');
}

// A list of acts under a button. Put node, not the opener, into the page. items
// is a list, or a function that gives it each time the menu opens: an entry
// { text, small, checked, disabled, why, icon, run }, '-' for a line, or another
// string for a line of text.
export function menu(opener, items, name) {
  const node = el('span', { class: 'e-menu-at' });
  opener.replaceWith(node); // nothing happens while the opener is in no page
  node.append(opener);
  opener.setAttribute('aria-haspopup', 'menu');
  opener.setAttribute('aria-expanded', 'false');
  let list = null; // there while the menu is open

  const onOutside = (e) => { if (!node.contains(e.target)) close(); };

  function close() {
    if (!list) return;
    // The focus goes back if the menu had it, or nothing has it.
    const had = node.contains(document.activeElement) || document.activeElement === document.body;
    document.removeEventListener('click', onOutside, true);
    list.remove();
    list = null;
    node.removeAttribute('data-esc');
    opener.setAttribute('aria-expanded', 'false');
    if (had) opener.focus();
  }

  function row(item) {
    if (item === '-') return el('hr');
    if (typeof item === 'string') return el('p', {}, item);
    const choice = item.checked !== undefined;
    const second = (item.disabled && item.why) || item.small;
    return el('button', {
      type: 'button', tabindex: '-1', role: choice ? 'menuitemradio' : 'menuitem',
      'aria-checked': choice && String(Boolean(item.checked)), 'aria-disabled': item.disabled && 'true',
      onClick: () => {
        if (item.disabled) return;
        close(); // first, so that run may move the focus
        item.run();
      },
    }, item.icon && icon(item.icon), el('span', {}, el('b', {}, item.text), second && el('small', {}, second)),
    item.checked && icon('check'));
  }

  function open() {
    if (list || opener.matches(':disabled, [aria-disabled="true"]')) return;
    list = el('div', { class: 'e-menu', role: 'menu', 'aria-label': name },
      (typeof items === 'function' ? items() : items).map(row));
    node.append(list);
    node.setAttribute('data-esc', '');
    opener.setAttribute('aria-expanded', 'true');
    document.addEventListener('click', onOutside, true);
    list.querySelector('button')?.focus();
    list.scrollIntoView({ block: 'nearest' });
  }

  opener.addEventListener('click', () => (list ? close() : open()));
  node.addEventListener('keydown', (e) => {
    if (!list || e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === 'Tab') {
      close(); // the focus moves on from the opener
      return;
    }
    e.stopPropagation(); // the view's own keys must not act meanwhile
    const rows = [...list.querySelectorAll('button')];
    const at = rows.indexOf(document.activeElement);
    let next;
    if (e.key === 'ArrowDown') next = rows[(at + 1) % rows.length];
    else if (e.key === 'ArrowUp') next = rows.at(at <= 0 ? -1 : at - 1);
    else if (e.key === 'Home') next = rows[0];
    else if (e.key === 'End') next = rows.at(-1);
    else if (e.key.length === 1 && e.key !== ' ') {
      next = [...rows.slice(at + 1), ...rows.slice(0, at + 1)]
        .find((other) => fold(other.querySelector('b').textContent).startsWith(fold(e.key)));
    } else if (e.key !== 'Escape') return;
    e.preventDefault();
    if (e.key === 'Escape') close();
    else next?.focus();
  });

  return { node, open, close, get isOpen() { return list !== null; } };
}
