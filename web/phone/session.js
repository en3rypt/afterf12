// The session sheet. Its rows use the classes of the other sheets (.panel).

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';

const WORDS = { approval: 'Approve?', question: 'Question', waiting: 'At computer', busy: 'Working', done: 'Done', failed: 'Error' };

export function mountSession(root, { session, prompts, act, buzz }) {
  let current = session;
  const offs = []; // detaches and timers to drop
  const send = (body) => act('/api/session', { sessionId: current.id, held: false, ...body });

  // A row sends one operation at a time and shows the outcome as its label.
  function row(label, handlers, ...more) {
    const text = el('span', {}, label);
    const node = el('button', { class: more.length ? 'row hold' : 'row', type: 'button' }, text, more);
    let busy = false;
    let timer;
    const item = { node, text };
    const say = (message, ms) => {
      clearTimeout(timer);
      item.saying = true;
      text.textContent = message;
      timer = setTimeout(() => {
        item.saying = false;
        text.textContent = label;
        render();
      }, ms);
    };
    item.run = async (body, success) => {
      if (busy) return;
      busy = true;
      try {
        await send(body);
        if (success) say(success, 1200);
      } catch (error) {
        say(error.message, 3000);
      }
      busy = false;
    };
    const off = attachPress(node, { ...handlers, enabled: () => !node.disabled });
    offs.push(() => {
      off();
      clearTimeout(timer);
    });
    return item;
  }

  const jump = row('Bring to front', { onTap: () => jump.run({ op: 'jump' }, 'Brought to front') });
  const list = el('div', { hidden: true },
    el('p', { class: 'note' }, prompts.length
      ? 'Copies the prompt. Paste it in the session.' : 'Add prompts in the editor.'),
    prompts.map(({ id, name }) => {
      const item = row(name, { onTap: () => item.run({ op: 'prompt', promptId: id }, 'Copied') });
      return item.node;
    }));
  const ask = row('Send a prompt', {
    onTap: () => {
      list.hidden = !list.hidden;
      ask.setAttribute('aria-expanded', !list.hidden);
    },
  }).node;
  ask.setAttribute('aria-expanded', 'false');
  const stop = row('Stop', {
    onHold: () => {
      if (!current.canStop || current.stopping) return;
      buzz('hold');
      stop.run({ op: 'stop', held: true });
    },
  }, el('span', { class: 'fill' }));

  const name = el('h2');
  const status = el('p', { class: 'dim' });
  const node = el('div', { class: 'panel' },
    el('div', { class: 'head' }, name, status), jump.node, ask, list, stop.node);

  function render() {
    name.textContent = current.name;
    status.textContent = `${current.project} · ${WORDS[current.status] ?? 'Idle'}`;
    stop.node.hidden = !current.canStop;
    stop.node.disabled = current.stopping;
    if (!stop.saying) stop.text.textContent = current.stopping ? 'Stops at the next step' : 'Stop';
  }

  render();
  root.append(node);
  if (session.status === 'done') send({ op: 'ack' }).catch(() => {});

  return {
    update(value) {
      current = value;
      render();
    },
    destroy() {
      offs.forEach((off) => off());
      node.remove();
    },
  };
}
