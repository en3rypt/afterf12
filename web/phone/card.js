// The card: the first key of every page. It says what needs the person, what is wrong with the connection, or that
// nothing waits.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { mark } from '/s/shared/symbols.js';

// In a sentence a name of more than 16 letters gives way to what it is. Chinese, Japanese and Korean letters count twice.
export const named = (name, generic) => ([...name].reduce((n, c) => n + (c > '\u2e80' ? 2 : 1), 0) > 16 ? generic : name);

// The request's title, where the whole one is too long for two lines of the card.
const SHORT = {
  'Run a command in the background': 'Run in the background',
  'Run a command outside the sandbox': 'Run outside the sandbox',
  'Run a command with network access': 'Run with network access',
  'Type into a running command': 'Type into a command',
  'Edit every match in a file': 'Edit every match',
  Question: 'A question',
};
const headed = (title) => SHORT[title] ?? title.replace(/^(Use [^:]+):.*$/, '$1');

const many = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;

// A line of news about a session: its mark, what is said after the name, and the colour of a mark that has its own.
export const news = (status) => ({ failed: ['cross', 'failed'], done: ['tick', 'is done', 'ok'] }[status]
  ?? ['computer', 'waits', 'need']);

// Rule 165: a command stands on the card only if a tap may answer it (a harmless one) and it is one line. Else the card
// says how much there is to read, never what.
function asks(item) {
  if (item.truncated) return { about: 'Too long for this phone' };
  if (item.kind === 'question') {
    const all = item.questions ?? [];
    return { about: all.length > 1 ? many(all.length, 'question') : many(all[0]?.options.length ?? 0, 'option') };
  }
  const lines = item.body.replace(/\n+$/, '').split('\n');
  if (item.kind === 'tool' && item.bodyKind === 'command' && item.tier === 'tap' && lines.length === 1) return { code: lines[0] };
  return { about: `${many(lines.length, 'line')}${item.tier === 'hold' ? ', needs a hold' : ''}` };
}

// What the card says now: the first of these that fits. data is what the phone has heard, and lostAt and news beside it.
export function cardOf(data, { can, now, lasted }) {
  const { link, layout, state } = data;
  const { items } = data.approvals;
  if (link === 'on' && items.length && can('approve')) {
    const [item] = items;
    return {
      kind: 'request', id: item.id, count: items.length, title: headed(item.title), session: item.session,
      project: item.project, expiresAt: item.expiresAt, createdAt: item.createdAt, ...asks(item),
    };
  }
  if (link === 'trying' || link === 'lost') return { kind: link, at: data.lostAt, computer: data.host };
  if (!layout || !state) return { kind: 'connecting', computer: data.host };
  if (link === 'on' && !can('approve')) {
    const asking = state.sessions.find((s) => s.status === 'approval' || s.status === 'question');
    if (asking) return { kind: 'elsewhere', session: asking.name, project: asking.project };
  }
  const waiting = state.sessions.filter((s) => s.status === 'waiting').sort((a, b) => (a.since ?? 0) - (b.since ?? 0));
  // "Nothing waits" is never said beside a session that waits.
  if (data.news && !waiting.length) return { kind: 'news', since: data.news.since, items: data.news.items };
  if (waiting.length) {
    const [first] = waiting;
    return {
      kind: 'waits', id: first.id, name: first.name, count: waiting.length,
      for: first.since ? lasted(now() - first.since) : '',
    };
  }
  return { kind: 'calm' };
}

const cap = (...kids) => el('div', { class: 'cap' }, kids);
const line = (text) => el('div', { class: 'line' }, text);
const who = (view) => el('p', {}, el('bdi', {}, view.session), view.project && [' · ', el('bdi', {}, view.project)]);
const button = (cls, ...kids) => el('button', { class: `key ${cls} w2 h2`, type: 'button' }, kids);
const tile = (cls, ...kids) => el('div', { class: `key ${cls} w2 h2` }, kids);
const computer = (name) => (named(name, '') ? el('bdi', {}, name) : 'the computer');
const calm = () => tile('show calm', cap('Requests'), el('div', { class: 'foot' },
  el('div', { class: 'val' }, 'Nothing waits'), el('div', { class: 'sub' }, 'When an agent asks you something, it shows here.')));

// The card as the editor shows it, with nothing that looks like a reading.
export const restingCard = calm;

const DRAW = {
  request: (view) => button('need', cap('Needs you', view.count > 1 && el('span', {}, `1 of ${view.count}`)),
    el('h2', {}, view.title), who(view),
    view.code === undefined ? el('p', { class: 'about' }, view.about) : el('code', {}, view.code),
    el('div', { class: 'act' }, el('span', { class: 'go' }, 'Read it', mark('go')), el('time')),
    el('div', { class: 'strip' }, el('i'))),
  trying: (view, { clock }) => tile('show place long4', cap('Connection'), el('h2', {}, 'The connection dropped'),
    el('p', {}, `At ${clock(view.at)}. The keys are off until it is back.`)),
  lost: (view, { clock }) => tile('show place', cap('Connection'), el('h2', {}, "Can't reach ", computer(view.computer)),
    el('p', {}, `Since ${clock(view.at)}. The deck keeps trying by itself.`),
    el('div', { class: 'fr-acts' }, el('button', { class: 'fr-in', type: 'button' }, 'Help'),
      el('button', { class: 'fr-in fr-prime', type: 'button' }, 'Try now'))),
  connecting: (view) => tile('show place long4', cap('Connection'),
    el('h2', {}, 'Connecting to ', computer(view.computer))),
  elsewhere: (view) => tile('need', cap('Needs you', el('span', {}, 'at the computer')), el('h2', {}, 'A request waits'),
    who(view), el('p', { class: 'cn-foot wrap' }, 'This phone may not read or answer requests.')),
  news: (view, { clock }) => button('since', cap(`Since ${clock(view.since)}`), el('h2', {}, 'Nothing waits'),
    view.items.slice(0, 2).map(({ name, status }) => {
      const [sign, word] = news(status);
      return el('div', { class: status === 'failed' ? 'line fr-bad' : 'line' },
        mark(sign), el('bdi', { class: 'nm' }, name), `\u00a0${word}`);
    }),
    view.items.length > 2 && line(`and ${view.items.length - 2} more`),
    el('div', { class: 'state' }, 'Opens Sessions', mark('opens'))),
  waits: (view) => button('show calm waits', cap('Needs you'), el('div', { class: 'foot' },
    el('div', { class: 'val' }, `${view.count} ${view.count === 1 ? 'waits' : 'wait'}`),
    el('div', { class: 'sub' }, el('i', { class: 'ring', 'data-tone': 'need' }),
      el('span', {}, el('bdi', {}, view.name), ', at the computer')),
    el('div', { class: 'sub' }, [view.for && `${view.for === 'just now' ? 'Just now' : `For ${view.for}`} · `, 'Opens'],
      mark('opens')))),
  calm,
};

// One card, which draws itself anew when it has something else to say. tools: {deaf, on, buzz, clock, now,
// openApproval, openSession, openNews, openHelp, retry}.
export function makeCard(tools) {
  let node = calm();
  let drawn;
  // A touch that does something here, and is felt as one on a key.
  const press = (target, onTap, needsLink = true) => {
    const enabled = () => !tools.deaf() && (!needsLink || tools.on());
    target.addEventListener('pointerdown', (e) => {
      if (e.button === 0 && enabled()) tools.buzz('down');
    });
    attachPress(target, { onTap, enabled });
  };
  const wire = (next, view) => {
    if (view.kind === 'request') press(next, () => tools.openApproval(view.id));
    else if (view.kind === 'news') press(next, () => tools.openNews());
    else if (view.kind === 'waits') press(next, () => tools.openSession(view.id));
    else if (view.kind === 'lost') {
      const [help, retry] = next.querySelectorAll('.fr-in');
      press(help, tools.openHelp, false);
      press(retry, tools.retry, false);
    }
  };
  return {
    get node() { return node; },
    paint(view) {
      const all = JSON.stringify(view);
      if (all !== drawn) {
        drawn = all;
        const next = DRAW[view.kind](view, tools);
        wire(next, view);
        for (const name of ['--side', '--up']) next.style.setProperty(name, node.style.getPropertyValue(name));
        if (node.dataset.n) next.dataset.n = node.dataset.n;
        node.replaceWith(next);
        node = next;
      }
      if (view.kind !== 'request') return;
      const left = Math.max(0, view.expiresAt - tools.now());
      const seconds = Math.ceil(left / 1000);
      node.querySelector('time').textContent = `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
      node.querySelector('.strip i').style.setProperty('--v', `${(100 * left) / (view.expiresAt - view.createdAt)}%`);
    },
  };
}
