// The Overview view. Nothing on it yet.

import { el } from '/s/shared/dom.js';
import { empty } from './parts.js';

export function mount(root) {
  const node = el('div', { class: 'page' }, el('div', { class: 'column' }, empty('overview', 'Overview')));
  root.append(node);
  return {
    destroy() {
      node.remove();
    },
  };
}
