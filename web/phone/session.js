// Placeholder for the session sheet.

import { el } from '/s/shared/dom.js';

export function mountSession(root, { session, prompts, act, close }) {
  const name = el('p', {}, session.name);
  const box = el('div', {}, name, el('button', { type: 'button', onClick: () => close() }, 'Close'));
  root.append(box);
  return {
    update(next) {
      name.textContent = next.name;
    },
    destroy() {
      box.remove();
    },
  };
}
