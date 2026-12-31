// Parts that several views of the editor use.
import { el } from '/s/shared/dom.js';
import { icon } from './icons.js';

const WIDE = '(min-width: 1370px)'; // from here on a panel stands in the page
const FIELDS = 'input, select, textarea, button, a[href]';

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
    if (e.key !== 'Escape') return;
    e.preventDefault();
    e.stopPropagation(); // the view's own Escape must not act too
    close();
  }

  function open() {
    if (veil || wide.matches) return;
    shown?.close();
    shown = handle;
    const attrs = { 'data-open': '', role: 'dialog', 'aria-modal': 'true', 'aria-label': name };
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
    const usable = (field) => !field.disabled && field.getClientRects().length > 0;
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
