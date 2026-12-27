// What every sheet is made of, and the help sheet, which has to work when
// nothing else can be loaded. The other sheets are in the extra folder.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { TAILNET } from './pair.js';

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

export function mountHelp(root, { retry, close }) {
  const { name } = document.documentElement.dataset;
  const onIP = /^[\d.]+$|:/.test(location.hostname);
  return panel(root,
    el('p', { class: 'note' }, TAILNET ? 'Check that Tailscale is on, on both.'
      : `Check that the computer is awake, ${name} is running, and both are on the same Wi-Fi.`),
    onIP && el('p', { class: 'note' }, 'If your network changed, scan a new code.'),
    el('div', { class: 'actions' }, button('btn', 'Try again', {
      onTap: () => {
        retry();
        close();
      },
    })));
}
