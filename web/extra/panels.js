// What every sheet is made of.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';

export function button(kind, label, handlers, ...more) {
  const node = el('button', { class: kind, type: 'button' }, el('span', {}, label), more);
  attachPress(node, handlers);
  return node;
}

// A button that acts only after a hold.
export function holdButton(kind, label, onHold, onEarly) {
  return button(`${kind} hold`, label, { onHold, onEarly }, el('span', { class: 'fill' }));
}

// Puts the panel into root; destroy also drops its timers.
export function panel(root, ...kids) {
  const node = el('div', { class: 'panel' }, kids);
  const timers = [];
  root.append(node);
  return {
    node,
    later(fn, ms) {
      const timer = setTimeout(fn, ms);
      timers.push(timer);
      return timer;
    },
    destroy() {
      timers.forEach(clearTimeout);
      node.remove();
    },
  };
}

const said = new WeakMap(); // for a node with a message: its label and the timer

// Shows a message in place of the label, for 3 s unless told otherwise.
export function say(own, node, message, ms = 3000) {
  const label = node.firstChild;
  const { word, timer } = said.get(node) ?? { word: label.textContent };
  clearTimeout(timer);
  label.textContent = message;
  said.set(node, {
    word,
    timer: own.later(() => {
      label.textContent = word;
      said.delete(node);
    }, ms),
  });
}
