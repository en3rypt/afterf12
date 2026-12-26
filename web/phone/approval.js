// Placeholder for the approval screen.

import { el } from '/s/shared/dom.js';

export function mountApproval(root, { items, act, close }) {
  const count = el('p', {}, items.length);
  const box = el('div', {}, count, el('button', { type: 'button', onClick: () => close() }, 'Close'));
  root.append(box);
  return {
    update(next) {
      count.textContent = String(next.length);
    },
    destroy() {
      box.remove();
    },
  };
}
