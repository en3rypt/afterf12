// The Agents view. For the time being it holds the cards of the Claude page and,
// under them, those of the Codex page.

import { el } from '/s/shared/dom.js';
import * as claude from './claude.js';
import * as codex from './codex.js';

export function mount(root, parts) {
  const column = el('div', { class: 'column' });
  const handles = [claude, codex].map((agent) => {
    const box = el('div');
    const handle = agent.mount(box, parts);
    // Each draws a page of its own; only its cards are taken.
    column.append(...box.querySelector('.column').children);
    return handle;
  });
  const node = el('div', { class: 'page' }, column);
  root.append(node);
  return {
    destroy() {
      for (const handle of handles) handle.destroy();
      node.remove();
    },
  };
}
