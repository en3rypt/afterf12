// The session sheet. Its rows use the classes of the other sheets (.panel).

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { mountGit } from '/s/extra/git.js';

const WORDS = { approval: 'Approve?', question: 'Question', waiting: 'At computer', busy: 'Working', done: 'Done', failed: 'Error' };

export function mountSession(root, {
  session, prompts, act, get, now, buzz, can,
}) {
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
  const pull = row('Open pull request on the Mac', { onTap: () => pull.run({ op: 'pr' }) });
  const git = mountGit({ get, now, can });
  offs.push(git.destroy);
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
  const none = el('p', { class: 'note' }, 'This phone can\'t change anything here.');
  const node = el('div', { class: 'panel' },
    el('div', { class: 'head' }, name, status), git.node, none, jump.node, pull.node, ask, list, stop.node);

  function render() {
    name.textContent = current.name;
    status.textContent = `${current.project} · ${WORDS[current.status] ?? 'Idle'}`;
    const manage = can('sessions');
    none.hidden = manage || can('keys');
    jump.node.hidden = !can('keys');
    pull.node.hidden = !can('keys') || !current.repo?.pr;
    git.update(current);
    ask.hidden = !manage;
    if (!manage) {
      list.hidden = true;
      ask.setAttribute('aria-expanded', 'false');
    }
    stop.node.hidden = !manage || !current.canStop;
    stop.node.disabled = current.stopping;
    if (!stop.saying) stop.text.textContent = current.stopping ? 'Stops at the next step' : 'Stop';
  }

  render();
  root.append(node);
  if (session.status === 'done' && can('sessions')) send({ op: 'ack' }).catch(() => {});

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
