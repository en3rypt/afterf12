// Parts that several views of the editor use.
import { el } from '/s/shared/dom.js';
import { icon } from './icons.js';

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
