// The conversation of a session, as plain text. Nothing of it is stored on the phone.

import { button, panel } from '/s/phone/panels.js';
import { el } from '/s/shared/dom.js';

const EVERY = 3000; // ms between two questions while the sheet is open
const MOST = 50;
const NEAR = 60; // px from the end within which new entries are followed
const HEADS = { prompt: 'Prompt', error: 'Error', stop: 'Interrupted' };

document.head.append(el('link', { rel: 'stylesheet', href: '/s/extra/talk.css' }));

const time = (ms) => new Date(ms).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });

export function mountTalk(root, { session, load, answer }) {
  const agent = session.source === 'codex' ? 'Codex' : 'Claude';
  const note = el('p', { class: 'dim', role: 'status' });
  const list = el('div', { class: 'talk' });
  const wait = button('talk-wait', '', { onTap: answer });
  const own = panel(root, el('div', { class: 'head' }, el('h2', {}, session.name), note), list, wait);
  let last = 0;
  let timer = 0;
  let round = 0; // an answer to an earlier question is dropped
  wait.hidden = true;

  // Text between ``` lines is shown as code. Nothing else is interpreted.
  const body = (text) => text.split(/^ {0,3}```.*$/m)
    .map((part, i) => part.trim() && el(i % 2 ? 'pre' : 'p', {}, part.replace(/^\n+|\s+$/g, '')));

  function entry({ kind, word, text, ok, cut, at }) {
    if (kind === 'tool') {
      return el('p', { class: 'talk-tool', 'data-bad': !ok }, `${word}${ok ? '' : ', failed'} `, el('code', {}, text));
    }
    return el('section', { 'data-kind': kind },
      el('h3', {}, HEADS[kind] ?? agent, el('time', {}, time(at))),
      body(text),
      cut && el('p', { class: 'dim' }, 'Cut here. The rest is on the computer.'));
  }

  function show(view) {
    if (!view.kept) {
      empty();
      note.textContent = 'Conversations aren\'t kept. Turn this on in the editor, under Settings.';
      return;
    }
    const follow = !last || root.scrollHeight - root.scrollTop - root.clientHeight < NEAR;
    for (const item of view.entries) {
      list.append(entry(item));
      last = item.n;
    }
    while (list.childElementCount > MOST) list.firstChild.remove();
    note.textContent = last ? `Since ${time(view.since)}. Nothing earlier is kept.`
      : 'Nothing yet. New prompts and answers appear here.';
    if (follow && view.entries.length) root.scrollTop = root.scrollHeight;
  }

  function empty() {
    list.replaceChildren();
    last = 0;
  }

  async function ask() {
    clearTimeout(timer);
    if (document.hidden) return;
    const mine = ++round;
    try {
      const view = await load(last);
      if (mine === round) show(view);
    } catch (error) {
      if (mine === round) note.textContent = error.message;
    }
    if (mine === round) timer = setTimeout(ask, EVERY);
  }

  // Not left on screen while another app is in front.
  function visibility() {
    round++;
    clearTimeout(timer);
    empty();
    ask();
  }

  document.addEventListener('visibilitychange', visibility);
  ask();

  return {
    update({ waiting }) {
      wait.hidden = !waiting;
      wait.firstChild.textContent = `${waiting} waiting for you`;
    },
    destroy() {
      round++;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', visibility);
      own.destroy();
    },
  };
}
