// Placeholder for the layout editor.

import { el } from '/s/shared/dom.js';

export function mount(root, { api, config, save }) {
  const box = el('p', {}, 'Layout');
  root.append(box);
  return {
    update() {},
    destroy() {
      box.remove();
    },
  };
}
