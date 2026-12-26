// Placeholder for the macro editor.

import { el } from '/s/shared/dom.js';

export function mount(root, { api, config, save }) {
  const box = el('p', {}, 'Macros');
  root.append(box);
  return {
    update() {},
    destroy() {
      box.remove();
    },
  };
}
