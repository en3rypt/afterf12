// A new session: only what was prepared on the computer as a "New session" key, started by a hold. A phone types no
// command, no folder and no prompt.

import {
  note, page, reading, ready,
} from '/s/extra/frame.js';
import {
  faint, sendRow, settling, tick,
} from '/s/extra/prompts.js';
import { named } from '/s/shared/card.js';
import { el } from '/s/shared/dom.js';
import { mark } from '/s/shared/symbols.js';

export { ready };

// The program's sentence for a folder that Claude Code does not trust yet.
const UNTRUSTED = 'Open Claude once in this folder first';
const STARTED = 2000; // ms for which a row says "Started"

// By key ID, where the start of it stands: {phase, message, doubt}. It is kept while the page is closed, so that a start
// whose outcome is not known is not offered again.
const kept = new Map();
let last = null; // the key that was held last: the panel at the right is about it
let repaint = () => {};

// A start that takes no second hold.
const underWay = (phase) => ['starting', 'started', 'unsure', 'never'].includes(phase);

function set(key, next) {
  if (next) kept.set(key, next);
  else kept.delete(key);
  repaint();
}

function started(key) {
  const mine = { phase: 'started' };
  set(key, mine);
  setTimeout(() => {
    if (kept.get(key) === mine) set(key);
  }, STARTED);
}

// Presses the key, once. What got no answer is settled as a key's press is.
async function start(tools, key) {
  if (underWay(kept.get(key)?.phase)) return;
  last = key;
  set(key, { phase: 'starting' });
  try {
    await tools.press(key, true);
    started(key);
  } catch (error) {
    if (error.code !== 'unsure') {
      set(key, { phase: 'failed', message: error.message });
      return;
    }
    const mine = { phase: 'unsure' };
    set(key, mine);
    mine.doubt = settling(tools, error, (end) => {
      if (end === 'never') set(key, { phase: 'never' });
      else if (end === 'unsent') set(key, { phase: 'unsent' });
      else if (end.ok) started(key);
      else set(key, { phase: 'failed', message: end.answer.message });
    });
  }
}

const inWords = ({ mode, prompt }) => {
  const where = mode === 'background' ? 'in the background' : 'in a window';
  return prompt ? `${where}, with a prompt` : where;
};

// What stands at the end of a row in place of "Hold".
const ENDS = {
  starting: () => el('em', { class: 'ru-word fr-val' }, el('i', { class: 'fr-dot', 'data-tone': 'busy' }), 'Starting'),
  started: () => tick('Started'),
  failed: () => el('em', { class: 'ru-word fr-bad' }, mark('cross'), 'Failed'),
  unsure: () => faint('Not sure'),
  never: () => faint('Not sure'),
};

export function mount(box, tools) {
  const frame = page(box, tools, { title: 'New session', second: 'prepared on the computer' });
  const list = reading('row');
  const left = el('div', { class: 'sheet' }, el('div', { class: 'cap' }, 'Hold to start'), list.node);
  const told = reading('line');
  told.box.setAttribute('role', 'status');
  const fine = el('p', { class: 'fine' });
  const right = el('div', { class: 'sheet' }, told.node);
  const only = el('div', { class: 'sheet' }, el('div', { class: 'fr-say' }, el('h1', {}, 'Nothing prepared yet'),
    el('p', {}, 'Make a New session key on the computer. It then appears here too.')));

  const rows = new Map(); // key ID → row
  let order = '';
  let drawn = '';
  let painted = false;

  function paintRow(entry) {
    const data = tools.data();
    const phase = kept.get(entry.key)?.phase;
    const off = data.link !== 'on';
    const may = tools.can('sessions');
    const words = [el('bdi', {}, entry.name), el('small', {},
      el('bdi', {}, entry.project), ' · Claude Code · ', inWords(entry))];
    rows.get(entry.key).paint({
      words,
      end: ENDS[phase]?.(),
      open: may && !off && !underWay(phase),
      flat: !may || off || phase === 'unsure' || phase === 'never',
    });
  }

  function paintSide() {
    const data = tools.data();
    const may = tools.can('sessions');
    const now = kept.get(last);
    const key = JSON.stringify([now?.phase, now?.message, data.host, may]);
    if (key === drawn) return;
    drawn = key;

    const host = named(data.host, '') ? el('bdi', {}, data.host) : 'the computer';
    const before = [
      el('h1', {}, 'Starts on ', host),
      el('p', {}, 'In the project\'s own folder, with your permissions there.'),
      note('ask', 'In a window: you type at the computer. In the background: it works on its own and asks you here.'),
    ];
    const said = (title, text) => [el('h1', {}, title), text && el('p', {}, text)];
    const appears = 'It appears on the page Sessions.';
    const shown = {
      starting: () => said('Starting', appears),
      started: () => said('Started', appears),
      failed: () => (now.message === UNTRUSTED
        ? said('Open Claude Code once in this folder', 'It asks there whether you trust the folder. Then start again from here.')
        : said(now.message, 'Try again, or look at the computer.')),
      unsure: () => said('Not sure'),
      never: () => said('Not sure', 'Look at the computer.'),
      unsent: () => said('Not sent', 'Nothing happened.'),
    }[now?.phase];
    told.box.replaceChildren(...(shown?.() ?? before).filter(Boolean));

    fine.textContent = may ? 'Each one is a New session key you made in the editor.' : 'Not allowed on this phone';
    if (!shown || !may) right.append(fine);
    else fine.remove();
  }

  function paint() {
    const starts = tools.data().layout?.starts ?? [];
    for (const { key } of starts) {
      if (!rows.has(key)) rows.set(key, sendRow(tools, true, () => start(tools, key)));
    }
    const ids = starts.map((one) => one.key);
    const now = ids.join();
    if (now !== order || !painted) {
      // The editor changed what is prepared.
      if (painted) frame.hush();
      order = now;
      painted = true;
      list.box.replaceChildren(...ids.map((key) => rows.get(key).node));
      frame.main.classList.toggle('own', ids.length > 0);
      frame.main.classList.toggle('ru-list', ids.length > 0);
      frame.main.classList.toggle('fr-one', !ids.length);
      frame.main.replaceChildren(...(ids.length ? [left, right] : [only]));
    }
    for (const entry of starts) paintRow(entry);
    paintSide();
  }

  repaint = paint;
  paint();

  return {
    update(what) {
      frame.update();
      paint();
      if (what === 'link') for (const one of kept.values()) one.doubt?.ask();
    },
    destroy() {
      repaint = () => {};
      // What is known has been seen. What is not known stays.
      for (const [key, one] of kept) if (one.phase === 'failed' || one.phase === 'never' || one.phase === 'unsent') kept.delete(key);
      list.destroy();
      told.destroy();
      frame.destroy();
    },
  };
}
