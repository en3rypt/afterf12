// The session sheet. Its rows use the classes of the other sheets (.panel).

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { mountGit } from '/s/extra/git.js';
import { SECURE } from '/s/phone/pair.js';

const WORDS = { approval: 'Approve?', question: 'Question', waiting: 'At computer', busy: 'Working', done: 'Done', failed: 'Error' };

export function mountSession(root, {
  session, prompts, act, get, now, buzz, can, openTalk, usage,
}) {
  let current = session;
  const offs = []; // detaches and timers to drop
  const send = (body) => act('/api/session', { sessionId: current.id, held: false, ...body });

  // A row sends one operation at a time and shows the outcome as its label.
  function row(label, handlers, ...more) {
    const text = el('span', {}, label);
    const node = el('button', { class: more.length ? 'row hold' : 'row', type: 'button' }, text, more);
    let timer;
    const item = { node, text };
    const say = item.say = (message, ms) => {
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
      if (item.busy) return;
      item.busy = true;
      try {
        await send(body);
        if (success) say(success, 1200);
      } catch (error) {
        say(error.message, 3000);
      }
      item.busy = false;
    };
    const off = attachPress(node, { ...handlers, enabled: () => !node.disabled });
    offs.push(() => {
      off();
      clearTimeout(timer);
    });
    return item;
  }

  const jump = row('Bring to front', { onTap: () => jump.run({ op: 'jump' }, 'Brought to front') });
  const talk = row('Conversation', { onTap: () => openTalk(current.id) });
  const pull = row('Open pull request on the Mac', { onTap: () => pull.run({ op: 'pr' }) });
  const git = mountGit({ get, now, can });
  offs.push(git.destroy);
  // Prompts are copied, or sent to a session that waits for one.
  const list = (note, make) => el('div', { hidden: true },
    el('p', { class: 'note' }, prompts.length ? note : 'Add prompts in the editor.'),
    prompts.map(make));
  const copies = list('Copies the prompt. Paste it in the session.', ({ id, name }) => {
    const item = row(name, { onTap: () => item.run({ op: 'prompt', promptId: id }, 'Copied') });
    return item.node;
  });
  const sent = []; // the rows of sends
  const sends = list('Hold a prompt to send it. Claude starts at once.', ({ id, name }) => {
    const item = row(name, {
      onHold: () => {
        buzz('hold');
        item.run({ op: 'follow', promptId: id, held: true }, 'Sent');
      },
      onEarly: () => item.say('Hold to send', 1200),
    }, el('span', { class: 'fill' }));
    sent.push(item);
    return item.node;
  });
  let open = false; // the list of prompts
  const ask = row('Send a prompt', {
    onTap: () => {
      open = !open;
      render();
    },
  }).node;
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
  const limits = el('p', { class: 'dim' });
  const node = el('div', { class: 'panel' },
    el('div', { class: 'head' }, name, status, limits), git.node, none, jump.node, talk.node, pull.node, ask, copies,
    sends, stop.node);

  // The agent's limits: never after a reset, with their age after 30 minutes.
  function showLimits() {
    const time = now();
    const windows = usage().filter((w) => w.agent === current.source && w.resetsAt > time);
    const since = time - Math.max(...windows.map((w) => w.at));
    const all = windows.map((w) => `${w.kind === '5h' ? '5 h' : w.kind} ${w.used}%`);
    if (since > 30 * 60000) {
      const min = Math.floor(since / 60000);
      all.push(min < 60 ? `${min} min ago` : `${Math.floor(min / 60)} h ago`);
    }
    limits.hidden = !windows.length;
    limits.textContent = windows.length ? `Limits used: ${all.join(', ')}` : '';
  }

  function render() {
    showLimits();
    name.textContent = current.name;
    status.textContent = `${current.project} · ${WORDS[current.status] ?? 'Idle'}`;
    const manage = can('sessions');
    none.hidden = manage || can('keys');
    jump.node.hidden = !can('keys');
    talk.node.hidden = !SECURE || !can('read');
    pull.node.hidden = !can('keys') || !current.repo?.pr;
    git.update(current);
    ask.hidden = !manage;
    open &&= manage;
    ask.setAttribute('aria-expanded', open);
    // A row keeps its list until its outcome has been shown.
    const waits = current.canFollow || sent.some((item) => item.busy || item.saying);
    copies.hidden = !open || waits;
    sends.hidden = !open || !waits;
    stop.node.hidden = !manage || !current.canStop;
    stop.node.disabled = current.stopping;
    if (!stop.saying) stop.text.textContent = current.stopping ? 'Stops at the next step' : 'Stop';
  }

  render();
  const timer = setInterval(showLimits, 30000); // for the age and the resets
  offs.push(() => clearInterval(timer));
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
