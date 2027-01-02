// Which session gets a stored prompt: at the left those that wait for one, by a hold; at the right the others, by a tap,
// which copies it. A row stays on its side while the page is open, and only its words change.

import {
  button, note, outcome, page, reading, ready,
} from '/s/extra/frame.js';
import {
  deliver, faint, sendRow, tick,
} from '/s/extra/prompts.js';
import { el } from '/s/shared/dom.js';
import { mark } from '/s/shared/symbols.js';

export { ready };

// The states that have a dot: its tone, and the word.
const DOTS = {
  busy: ['busy', 'Working'], approval: ['need', 'Needs you'], question: ['need', 'Needs you'], waiting: ['need', 'At the computer'],
};

function ago(ms) {
  const min = Math.floor(ms / 60000);
  if (min < 1) return 'just now';
  return min < 60 ? `${min} min ago` : `${Math.floor(min / 60)} h ago`;
}

// What a session is doing, in a row's small line. timed: a finished one says since when.
function status(session, now, timed) {
  if (Object.hasOwn(DOTS, session.status)) {
    const [tone, word] = DOTS[session.status];
    return [el('i', { class: 'fr-dot', 'data-tone': tone }), word];
  }
  if (session.status === 'failed') return [el('span', { class: 'fr-bad' }, mark('cross'), 'Failed')];
  if (session.status === 'done') return [timed && session.since ? `Done ${ago(now - session.since)}` : 'Done'];
  return ['Idle'];
}

export function mount(box, tools, { promptId }) {
  const frame = page(box, tools, { title: 'Send a prompt', second: 'Which session gets it?' });
  const heard = frame.node.querySelector(':scope > .fr-sr');
  const starts = () => button('fr-b ru-new', 'New session', { onTap: () => tools.open('starts') });

  // The side of those that wait.
  const waits = reading('row');
  waits.node.classList.add('ru-fit'); // as high as its rows, so that the note stays under them
  const working = note(null, 'The agent is working.');
  const waitCaption = el('div', { class: 'cap' }, 'Waiting: hold to send');
  const busyNew = starts();
  const busy = el('div', { class: 'fr-say' }, el('h1', {}, 'No session waits for a prompt'),
    el('p', {}, 'Copy it for one that is busy, or start a new session.'));
  const waiting = el('div', { class: 'sheet' });

  // The side of the others.
  const rest = reading('row');
  const alone = el('p', { class: 'fr-none' }, 'No other sessions.');
  const others = el('div', { class: 'sheet' }, el('div', { class: 'cap' }, 'Others: tap to copy'), rest.node,
    el('p', { class: 'fine' }, 'Copied text is pasted at the computer.'));

  // Neither.
  const emptyNew = starts();
  emptyNew.classList.add('fr-prime');
  const empty = el('div', { class: 'fr-say' }, el('h1', {}, 'No sessions'), el('p', {}, 'Start one here or at the computer.'));
  const only = el('div', { class: 'sheet' }, empty);

  const rows = new Map(); // session ID → {row, session, there, state, conflicted}
  let pending = null; // the one send under way: {entry, wire}
  let titled = '';
  let painted = false;
  let gone = false;

  function paintRow(entry) {
    const data = tools.data();
    const { row, session, state } = entry;
    const off = data.link !== 'on';
    const held = !!pending && pending.entry !== entry;
    const about = state === 'never' ? ['Look at the computer.'] : [
      session.project && el('bdi', {}, session.project),
      session.source === 'codex' && 'Codex',
      status(session, tools.now(), row.hold),
    ].filter(Boolean);
    const words = [el('bdi', {}, session.name),
      el('small', { class: 'ru-state' }, about.flatMap((part, i) => (i ? [' · ', part] : [part])))];
    const free = entry.there && (!row.hold || (session.canFollow && !entry.conflicted));
    let shown = { words, open: free && !off && !held, flat: off || held || (!row.hold && !entry.there) };
    if (state === 'sent') shown = { words, end: tick('Sent'), open: false };
    else if (state === 'unsure' || state === 'never') {
      shown = {
        words, end: faint('Not sure'), open: false, flat: true,
      };
    } else if (row.hold && !free) shown = { words, end: faint('Not waiting'), open: false };
    else if (state === 'copied') shown.end = tick('Copied');
    row.paint(shown);
  }

  function paint() {
    const data = tools.data();
    const sessions = data.state?.sessions ?? [];
    let added = false;
    for (const entry of rows.values()) entry.there = false;
    for (const session of sessions) {
      let entry = rows.get(session.id);
      if (!entry) {
        // The side is chosen once. A Codex session never waits for a prompt.
        const hold = !!session.canFollow && session.source !== 'codex';
        entry = { row: sendRow(tools, hold, () => send(session.id)), state: '', conflicted: false };
        rows.set(session.id, entry);
        if (hold) waits.box.insertBefore(entry.row.node, working.parentNode === waits.box ? working : null);
        else rest.box.append(entry.row.node);
        added = true;
      }
      entry.session = session;
      entry.there = true;
      if (!session.canFollow) entry.conflicted = false;
    }

    const name = data.layout?.prompts.find((one) => one.id === promptId)?.name;
    if (name && name !== titled) {
      titled = name;
      frame.title(name, 'Which session gets it?');
    }

    const two = rows.size > 0;
    if (two !== (frame.main.lastChild === others) || !painted) {
      frame.main.classList.toggle('own', two);
      frame.main.classList.toggle('fr-two', two);
      frame.main.classList.toggle('fr-one', !two);
      frame.main.replaceChildren(...(two ? [waiting, others] : [only]));
    }
    const left = [...rows.values()].some((entry) => entry.row.hold);
    if (left && waitCaption.parentNode !== waiting) waiting.replaceChildren(waitCaption, waits.node);
    else if (!left && busy.parentNode !== waiting) waiting.replaceChildren(busy);
    const right = [...rows.values()].some((entry) => !entry.row.hold);
    if (right) alone.remove();
    else rest.box.append(alone);

    const may = !!data.layout?.starts?.length && tools.can('sessions');
    for (const [say, way] of [[busy, busyNew], [empty, emptyNew]]) {
      if (may) say.append(way);
      else way.remove();
    }

    for (const entry of rows.values()) paintRow(entry);
    // Rows were added under a finger that may be on its way.
    if (added && painted) frame.hush();
    painted = true;
  }

  // One at a time, and only from a row that still takes it: a finger may be down while the session goes on.
  function send(sessionId) {
    const entry = rows.get(sessionId);
    if (pending || entry.row.node.disabled || !entry.there || (entry.row.hold && !entry.session.canFollow)) return;
    const was = entry.state;
    pending = { entry };
    pending.wire = deliver(tools, { sessionId, promptId, hold: entry.row.hold }, (end, message) => {
      if (gone) return;
      if (end === 'unsure') {
        entry.state = 'unsure';
        heard.textContent = 'Not sure';
        paint();
        return;
      }
      pending = null;
      entry.state = {
        sent: 'sent', copied: 'copied', unopened: 'copied', never: 'never',
      }[end] ?? (was === 'copied' ? was : '');
      if (end === 'gone') entry.conflicted = true;
      // Said under the rows, and read out from the region that is always there.
      if (end === 'sent') waits.box.append(working);
      heard.textContent = { sent: 'Sent', copied: 'Copied', unopened: 'Copied' }[end] ?? '';
      paint();
      if (end === 'unopened' || end === 'failed') outcome(entry.row.node, message, { bad: true });
      if (end === 'unsent') outcome(entry.row.node, 'Not sent', { bad: true });
    });
    paint();
  }

  paint();
  const clock = setInterval(paint, 30000); // "20 min ago" goes on

  return {
    update(what) {
      frame.update();
      paint();
      if (what === 'link') pending?.wire.ask();
    },
    destroy() {
      gone = true;
      clearInterval(clock);
      pending?.wire.stop();
      waits.destroy();
      rest.destroy();
      frame.destroy();
    },
  };
}
