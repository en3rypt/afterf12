// The stored prompts for one session: by a hold to a session that waits for one, else by a tap, which copies the prompt
// to the computer's clipboard. The rows that send, and the sending, are also what the other pages that start work use.

import { ASKABLE } from '/s/phone/net.js';
import {
  button, holdButton, outcome, page, reading, ready as framed, row,
} from '/s/extra/frame.js';
import { el } from '/s/shared/dom.js';
import { mark } from '/s/shared/symbols.js';

export const ready = Promise.all([framed, new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/run.css', onLoad: settle, onError: settle,
  }));
})]);

// The program's sentence for a prompt that is on the clipboard of a session which did not come to the front.
const NOT_OPENED = 'Copied, but the session didn\'t open';

// ---- A row that sends ----

// The end of a row that says what became of it, and the word for a row that takes nothing now.
export const tick = (word) => el('em', { class: 'ru-word fr-ok' }, mark('tick'), word);
export const faint = (word) => el('em', { class: 'fr-weak' }, word);

// A row of a list that sends something. With hold it acts only after a finished hold, else on a tap. paint() writes what
// it says now: words; end (nothing: the row's own word "Hold" or "Copy"; false: none); open: it takes a finger; flat:
// it can't be used now; weak: its words step back.
export function sendRow(tools, hold, press) {
  const node = hold
    ? holdButton('row', 'Row', () => {
      tools.buzz('hold');
      press();
    })
    : row('', { onTap: press });
  node.classList.remove('btn'); // it is a row, and does not look like a button of its own
  const what = node.querySelector('span');
  what.className = 'what';
  const word = node.querySelector('em') ?? node.appendChild(el('em', {}, 'Copy'));
  let end;
  let said;

  function place() {
    // While a finger is on a row that still takes it, the row says what the hold says.
    const holding = hold && !node.disabled && word.textContent !== 'Hold';
    const tail = holding ? word : end ?? word;
    const old = what.nextSibling;
    if (old === (tail || null)) return;
    old?.remove();
    if (tail) node.append(tail);
  }
  new MutationObserver(place).observe(word, { childList: true });

  return {
    node,
    hold,
    paint({
      words, end: next, open, flat = false, weak = false,
    }) {
      // Written only when it says something else, so that nothing is disturbed under a finger or read out again.
      const now = JSON.stringify([words.map((one) => one.textContent), next && [next.className, next.textContent],
        next === false, open, flat, weak]);
      if (now === said) return;
      said = now;
      const focused = document.activeElement === node;
      end = next;
      node.disabled = !open;
      node.classList.toggle('fr-dim', flat);
      node.classList.toggle('fr-hold', hold && (open || flat));
      what.classList.toggle('fr-weak', weak);
      what.replaceChildren(...words);
      if (hold && open) {
        const label = words.map((one) => one.textContent).join(', ');
        node.setAttribute('aria-label', `${label}. Needs a hold. Activate twice.`);
      } else node.removeAttribute('aria-label');
      place();
      if (focused && !open) node.closest('.fr')?.querySelector('.ctx > h1')?.focus();
    },
  };
}

// ---- Sending ----

// What became of a send that got no answer. tell gets it once; until then the computer is asked at once, whenever ask()
// is called, and when the time to ask has run out. Nothing is sent again.
export function settling(tools, { rid, at }, tell) {
  let asking = false;
  let over = false;
  let late;
  const stop = () => {
    over = true;
    clearTimeout(late);
  };
  const ask = async () => {
    if (over || asking) return;
    asking = true;
    const end = await tools.settle({ rid, at });
    asking = false;
    if (over || end === 'unknown') return;
    stop();
    tell(end);
  };
  late = setTimeout(ask, Math.max(0, at + ASKABLE - tools.now()) + 50);
  ask();
  return { ask, stop };
}

// Sends a stored prompt to a session, once. hold is that of the row which was pressed: a held row sends the prompt to a
// session that waits for it, a tapped row copies it. tell gets 'sent', 'copied', 'unopened', 'gone', 'unsure', 'never',
// 'unsent', or 'failed' with the program's sentence.
export function deliver(tools, { sessionId, promptId, hold }, tell) {
  let doubt = null;
  let left = false;
  const done = () => tell(hold ? 'sent' : 'copied');
  const refused = ({ code, message }) => {
    if (code === 'conflict') tell('gone');
    else if (message === NOT_OPENED) tell('unopened', message);
    else tell('failed', message);
  };
  tools.act('/api/session', hold
    ? { sessionId, op: 'follow', promptId, held: true }
    : { sessionId, op: 'prompt', promptId, held: false }).then(() => {
    if (!left) done();
  }, (error) => {
    if (left) return;
    if (error.code !== 'unsure') {
      refused(error);
      return;
    }
    tell('unsure');
    doubt = settling(tools, error, (end) => {
      if (end === 'never' || end === 'unsent') tell(end);
      else if (end.ok) done();
      else refused({ code: end.answer.error, message: end.answer.message });
    });
  });
  return {
    ask: () => doubt?.ask(),
    stop() {
      left = true;
      doubt?.stop();
    },
  };
}

// ---- The page ----

export function mount(box, tools, { id }) {
  const frame = page(box, tools, { title: 'Send a prompt' });
  frame.main.classList.add('own', 'ru-list', 'ru-prompts');
  const heard = frame.node.querySelector(':scope > .fr-sr');

  const list = reading('row');
  const stored = el('div', { class: 'cap' }, 'Stored prompts');
  const none = el('div', { class: 'fr-say' }, el('h1', {}, 'No prompts yet'),
    el('p', {}, 'Write them on the computer, under Shared. They then appear here.'));
  const left = el('div', { class: 'sheet' });

  const told = reading('line');
  told.box.setAttribute('role', 'status');
  const caption = el('div', { class: 'cap' });
  const sign = mark('cross');
  sign.classList.add('ru-sign', 'fr-bad');
  const fine = el('p', { class: 'fine' }, 'The texts are written on the computer, under Shared.');
  const back = button('fr-b fr-prime ru-back', 'Back to the session', { onTap: () => tools.back() });
  const right = el('div', { class: 'sheet' }, told.node);
  frame.main.append(left, right);

  const rows = new Map(); // prompt ID → {row, state}; state: '', 'sent', 'copied', 'unsure' or 'never'
  let hold = null; // set when the page opens: it sends by a hold, to a session that waits
  let session = null; // as last heard of: its name stays when it has ended
  let there = false; // it is still in the list
  let pending = null; // the one send under way: {id, wire}
  let conflicted = false; // the computer said that the session no longer waits
  let last = null; // how the last send that arrived ended: {view, prompt, session}
  let order = '';
  let titled = '';
  let drawn = '';
  let gone = false;

  const prompts = () => tools.data().layout?.prompts ?? [];

  function view() {
    const states = [...rows.values()].map((one) => one.state);
    if (!prompts().length) return 'none';
    if (last) return last.view;
    if (states.includes('never')) return 'never';
    // While one is under way nobody can say that nothing was sent.
    if (!pending && (conflicted || !there || (hold && !session.canFollow))) return 'gone';
    return hold ? 'send' : 'copy';
  }

  function paintRow(prompt, now) {
    const one = rows.get(prompt.id);
    const off = tools.data().link !== 'on';
    const busy = !!pending && pending.id !== prompt.id;
    const words = [el('bdi', {}, prompt.name)];
    let shown = {
      words, open: !off && !busy, flat: off || busy,
    };
    if (one.state === 'sent') shown = { words, end: tick('Sent'), open: false };
    else if (now === 'sent') {
      shown = {
        words, end: false, open: false, flat: off, weak: true,
      };
    } else if (now === 'gone') {
      shown = {
        words, end: faint('Not waiting'), open: false, weak: true,
      };
    } else if (one.state === 'unsure' || one.state === 'never') {
      shown = {
        words, end: faint('Not sure'), open: false, flat: true,
      };
    } else if (one.state === 'copied') shown.end = tick('Copied');
    one.row.paint(shown);
  }

  // The panel at the right says what a row does, and then what came of it.
  function paintSide(now) {
    const key = JSON.stringify([now, last, session?.name]);
    if (key === drawn) return;
    drawn = key;
    frame.main.classList.toggle('ru-none', now === 'none');
    if (now === 'none') left.replaceChildren(none);
    else if (stored.parentNode !== left) left.replaceChildren(stored, list.node);

    const name = (text) => el('bdi', {}, text);
    const [title, ...text] = {
      none: [''],
      send: ['Hold to send', 'Claude Code starts at once, with the permissions of this session.'],
      copy: ['Tap to copy', 'The prompt goes to the computer\'s clipboard and the session comes to the front. Paste it there.'],
      sent: ['Sent', '"', name(last?.prompt), '" went to ', name(last?.session), '. The agent is working.'],
      copied: ['Copied', 'Paste it into the session at the computer.'],
      unopened: ['Copied', 'The session didn\'t open. Open it at the computer and paste.'],
      gone: ['This session isn\'t waiting any more', 'Nothing was sent. It went on without this prompt.'],
      never: ['Not sure', 'Look at the computer.'],
    }[now];
    told.box.replaceChildren(el('h1', {}, title), el('p', {}, ...text));

    caption.textContent = { send: 'This session waits for a prompt', copy: 'This session is busy' }[now] ?? '';
    if (caption.textContent) right.prepend(caption);
    else caption.remove();
    if (now === 'gone') told.node.before(sign);
    else sign.remove();
    if (now === 'send') told.node.after(fine);
    else fine.remove();
    if (['sent', 'copied', 'unopened', 'gone', 'never'].includes(now)) right.append(back);
    else back.remove();
  }

  function paint() {
    const data = tools.data();
    const found = data.state?.sessions.find((one) => one.id === id);
    there = !!found;
    if (found) session = found;
    if (hold === null && data.state) hold = !!found?.canFollow;
    if (hold === null) return;
    if (!found?.canFollow) conflicted = false;

    const title = JSON.stringify([session?.name, session?.project]);
    if (session && title !== titled) {
      titled = title;
      const { name, project } = session;
      frame.title('Send a prompt', 'to ', el('bdi', {}, name), project && ' · ', project && el('bdi', {}, project));
    }

    const ids = prompts().map((one) => one.id);
    for (const prompt of prompts()) {
      if (!rows.has(prompt.id)) rows.set(prompt.id, { row: sendRow(tools, hold, () => send(prompt.id)), state: '' });
    }
    // Only when the editor changed the stored prompts.
    if (ids.join() !== order) {
      if (order) frame.hush();
      order = ids.join();
      list.box.replaceChildren(...ids.map((one) => rows.get(one).row.node));
    }

    const now = view();
    paintSide(now);
    for (const prompt of prompts()) paintRow(prompt, now);
  }

  // One at a time, and only from a row that still takes it: a finger may be down while the session goes on.
  function send(promptId) {
    const one = rows.get(promptId);
    const prompt = prompts().find((entry) => entry.id === promptId);
    if (pending || !prompt || one.row.node.disabled || (hold && !session.canFollow)) return;
    const was = one.state;
    const of = { prompt: prompt.name, session: session.name };
    const focused = document.activeElement === one.row.node;
    pending = { id: promptId };
    pending.wire = deliver(tools, { sessionId: id, promptId, hold }, (end, message) => {
      if (gone) return;
      if (end === 'unsure') {
        one.state = 'unsure';
        heard.textContent = 'Not sure';
        paint();
        return;
      }
      pending = null;
      one.state = {
        sent: 'sent', copied: 'copied', unopened: 'copied', never: 'never',
      }[end] ?? (was === 'copied' ? was : '');
      if (end === 'sent' || end === 'copied' || end === 'unopened') last = { view: end, ...of };
      if (end === 'gone') conflicted = true;
      paint();
      if (end === 'unsent') outcome(one.row.node, 'Not sent', { bad: true });
      if (end === 'failed') outcome(one.row.node, message, { bad: true });
      if (focused && back.isConnected) back.focus();
    });
    paint();
  }

  paint();

  return {
    update(what) {
      frame.update();
      paint();
      if (what === 'link') pending?.wire.ask();
    },
    destroy() {
      gone = true;
      pending?.wire.stop();
      list.destroy();
      told.destroy();
      frame.destroy();
    },
  };
}
