// The card: the first key of every page. It says what needs the person, what is wrong with the connection, what the
// computer has to tell, or that nothing waits.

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
// What a title says after its first comma is read on the request itself.
export const headed = (title) => {
  const [what] = title.split(', ');
  return SHORT[what] ?? what.replace(/^(Use [^:]+):.*$/, '$1');
};

const many = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;

// A line of news about a session: its mark, what is said after the name, and the colour of a mark that has its own.
export const news = (status) => ({ failed: ['cross', 'failed'], done: ['tick', 'is done', 'ok'] }[status]
  ?? ['computer', 'waits', 'need']);

// Rule 165: a command stands on the card only if a tap may answer it (a harmless one) and it is one line. Else the card
// says how much there is to read, never what.
export function asks(item) {
  if (item.truncated) return { about: 'Too long for this phone' };
  if (item.kind === 'question') {
    const all = item.questions ?? [];
    return { about: all.length > 1 ? many(all.length, 'question') : many(all[0]?.options.length ?? 0, 'option') };
  }
  const lines = item.body.replace(/\n+$/, '').split('\n');
  if (item.kind === 'tool' && item.bodyKind === 'command' && item.tier === 'tap' && lines.length === 1) return { code: lines[0] };
  return { about: `${many(lines.length, 'line')}${item.tier === 'hold' ? ', needs a hold' : ''}` };
}

// What a phone may do, and which phone it is: a pairing anew changes nothing that the person has to be told.
export const rightsOf = ({ id, may }) => `${id} ${[...may].sort().join(' ')}`;

const WEEK = 7 * 86400000;
const day = (ms) => new Date(ms).setHours(0, 0, 0, 0);
// "28 December", as every date on the phone is written.
const dateOf = (ms) => new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long' }).format(ms);

// The cards about this phone and its connection that wait for the person, once the computer has answered. seen gives
// what was put away before.
function told(data, now, seen) {
  const { hello, state, host } = data;
  if (data.old) return { kind: 'old', computer: host };
  if (data.welcome) return { ...data.welcome, kind: 'step' };
  const { device } = hello;
  if (device.may.every((right) => right === 'read') && seen('view') !== device.id) {
    return { kind: 'view', phone: device.name, id: device.id, rights: rightsOf(device) };
  }
  const known = seen('changed');
  if (known?.startsWith(`${device.id} `) && known !== rightsOf(device)) {
    return { kind: 'changed', computer: host, rights: rightsOf(device) };
  }
  if (state.setup && seen('encrypt') !== String(state.setup)) return { kind: 'encrypt', computer: host, port: state.setup };
  if (hello.ends) {
    // Put away for this day, and said once more a week before it.
    const key = `${hello.ends} ${now() > hello.ends - WEEK ? 'last' : 'first'}`;
    if (seen('ends') !== key) return { kind: 'ends', computer: host, ends: hello.ends, key };
  }
  return null;
}

// What the card says now: the first of these that fits. data is what the phone has heard, and lostAt and news beside it.
// seen(name) gives what the person has put away with "Got it" or "Not now".
export function cardOf(data, {
  can, now, lasted, seen,
}) {
  const { link, layout, state } = data;
  const { items } = data.approvals;
  if (link === 'on' && items.length && can('approve')) {
    const [item] = items;
    return {
      kind: 'request', id: item.id, count: items.length, title: headed(item.title), session: item.session,
      project: item.project, expiresAt: item.expiresAt, createdAt: item.createdAt, both: item.both, ...asks(item),
    };
  }
  if (link === 'trying' || link === 'lost') {
    // Two refusals have a cure of their own; of the others "Help" tells.
    if (data.refused === 'full' || data.refused === 'network') return { kind: data.refused, computer: data.host };
    return { kind: link, at: data.lostAt, computer: data.host };
  }
  if (!layout || !state) return { kind: 'connecting', computer: data.host };
  if (link === 'on' && data.fresh) return { kind: 'back' };
  const about = told(data, now, seen);
  if (about) return about;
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
  if (!can('approve')) return { kind: 'calm', blind: true };
  const { last } = data.approvals;
  return last ? { kind: 'calm', last, days: Math.round((day(now()) - day(last.at)) / 86400000) } : { kind: 'calm' };
}

// How the last request ended, and where.
const WHERE = { here: 'on this phone', phone: 'on another phone', computer: 'at the computer' };
const ended = ({ title, by, choice }) => `${title}, ${choice === 'handed' ? 'went to the computer' : `${choice} ${WHERE[by]}`}`;

const cap = (...kids) => el('div', { class: 'cap' }, kids);
const line = (text) => el('div', { class: 'line' }, text);
const sub = (...kids) => el('div', { class: 'sub' }, kids);
const who = (view) => el('p', {}, el('bdi', {}, view.session), view.project && [' · ', el('bdi', {}, view.project)]);
const button = (cls, ...kids) => el('button', { class: `key ${cls} w2 h2`, type: 'button' }, kids);
const tile = (cls, ...kids) => el('div', { class: `key ${cls} w2 h2` }, kids);
const computer = (name) => (named(name, '') ? el('bdi', {}, name) : 'the computer');
// The same where a sentence starts with it.
const subject = (name) => (named(name, '') ? el('bdi', {}, name) : 'The computer');

// A card of the connection or of the computer: a title, one sentence, and what can be done. long: the sentence may take
// a fourth line.
const place = (caption, title, text, acts = [], long = false) => tile(`show place${long ? ' long4' : ''}`,
  cap(caption), el('h2', {}, title), el('p', {}, text), acts.length > 0 && el('div', { class: 'fr-acts' }, acts));
const act = (label, prime) => el('button', { class: prime ? 'fr-in fr-prime' : 'fr-in', type: 'button' }, label);
// The words of a step of the first minute may hold names in nodes of their own, and each page has a card.
const own = (words) => [words].flat().map((part) => (part instanceof Node ? part.cloneNode(true) : part));

// view: what cardOf gave for a calm deck, or nothing for the editor's picture.
function calm(view = {}, { clock } = {}) {
  const { last, days, blind } = view;
  let said = [sub('When an agent asks you something, it shows here.')];
  if (blind) {
    said = [sub('This phone may not read or answer requests.')];
  } else if (last) {
    let when = `at ${clock(last.at)}`;
    if (days === 1) when = `yesterday, ${clock(last.at)}`;
    else if (days > 1) when = `on ${dateOf(last.at)}`;
    said = [sub(`Last request ${when}`), sub(ended(last))];
  }
  return tile('show calm', cap('Requests'), el('div', { class: 'foot' }, el('div', { class: 'val' }, 'Nothing waits'), said));
}

// The card as the editor shows it, with nothing that looks like a reading.
export const restingCard = () => calm();

const DRAW = {
  request: (view) => button('need', cap('Needs you', view.count > 1 && el('span', {}, `1 of ${view.count}`)),
    el('h2', {}, view.title), who(view),
    view.code === undefined ? el('p', { class: 'about' }, view.about) : el('code', {}, view.code),
    // One that also waits at the computer has no time of its own.
    el('div', { class: 'act' }, el('span', { class: 'go' }, 'Read it', mark('go')), !view.both && el('time')),
    !view.both && el('div', { class: 'strip' }, el('i'))),
  trying: (view, { clock }) => place('Connection', 'The connection dropped',
    `At ${clock(view.at)}. The keys are off until it is back.`, [], true),
  lost: (view, { clock }) => place('Connection', ["Can't reach ", computer(view.computer)],
    `Since ${clock(view.at)}. The deck keeps trying by itself.`, [act('Help'), act('Try now', true)]),
  full: (view) => place('Connection', 'Too many decks are open',
    [subject(view.computer), ' takes eight at once. Close the deck on another phone.'], [act('Try now', true)], true),
  network: (view) => place('Connection', 'On another network',
    [subject(view.computer), ' accepts only phones on its own network. Join its Wi-Fi.'],
    [act('Help'), act('Try now', true)]),
  back: () => place('Connection', 'Connected again',
    'Keys that need a hold work in a moment. Nothing you tapped before is sent again.', [], true),
  connecting: (view) => tile('show place long4', cap('Connection'),
    el('h2', {}, 'Connecting to ', computer(view.computer))),
  old: (view) => place('AfterF12', 'This page is out of date',
    ['AfterF12 was updated on ', computer(view.computer), '. Load the page again.'], [act('Load it again', true)]),
  step: (view) => place(own(view.cap), own(view.title), own(view.text), view.acts.map(({ label }) => act(label)), true),
  view: (view) => place('This phone', 'This phone may only look',
    ['To press keys, change it on the computer: Phones, then ',
      named(view.phone, '') ? el('bdi', {}, view.phone) : 'this phone', '.'], [act('Got it')], true),
  changed: (view) => place('From the computer', 'Permissions changed',
    [subject(view.computer), ' changed what this phone may do. Keys it may not use say so.'], [act('Got it')]),
  // "Show how" is a link: the steps are on a page of their own.
  encrypt: (view) => place('From the computer', 'Encrypt this connection',
    [subject(view.computer), ' asks. You install a certificate on this phone, once.'], [act('Not now'), el('a', {
      class: 'fr-in fr-prime', href: `http://${location.hostname}:${view.port}/`, target: '_blank', rel: 'noopener',
    }, 'Show how')]),
  ends: (view) => place('Connection', `Encryption ends on ${dateOf(view.ends)}`,
    ['To go on, set it up again on ', computer(view.computer), ', under Phones.'], [act('Got it')]),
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
// openApproval, openSession, openNews, openHelp, retry, seen, acted}. seen(name, value) keeps what was put away;
// acted() draws again after a step of the first minute.
export function makeCard(tools) {
  let node = calm();
  let drawn;
  let shown; // the view on the card
  // A touch that does something here, and is felt as one on a key.
  const press = (target, onTap, needsLink = true) => {
    const enabled = () => !tools.deaf() && (!needsLink || tools.on());
    target.addEventListener('pointerdown', (e) => {
      if (e.button === 0 && enabled()) tools.buzz('down');
    });
    attachPress(target, { onTap, enabled });
  };
  // What each button of a card does, in the order in which they stand. None of them needs the computer.
  const ACTS = {
    lost: () => [tools.openHelp, tools.retry],
    full: () => [tools.retry],
    network: () => [tools.openHelp, tools.retry],
    old: () => [() => location.reload()],
    // What it may do now is then known, and is not said a second time as a change.
    view: () => [() => {
      tools.seen('changed', shown.rights);
      tools.seen('view', shown.id);
    }],
    changed: () => [() => tools.seen('changed', shown.rights)],
    encrypt: () => [() => tools.seen('encrypt', shown.port)],
    ends: () => [() => tools.seen('ends', shown.key)],
    // The step of the moment is asked for when it is touched.
    step: (view) => view.acts.map((_, i) => () => {
      shown.acts[i].act();
      tools.acted();
    }),
  };
  const wire = (next, view) => {
    if (view.kind === 'request') press(next, () => tools.openApproval(view.id));
    else if (view.kind === 'news') press(next, () => tools.openNews());
    else if (view.kind === 'waits') press(next, () => tools.openSession(view.id));
    else if (ACTS[view.kind]) {
      const buttons = next.querySelectorAll('button.fr-in');
      ACTS[view.kind](view).forEach((onTap, i) => press(buttons[i], onTap, false));
      // The link of "Show how" is followed by the browser itself; a card that is deaf holds it back.
      const link = next.querySelector('a.fr-in');
      link?.addEventListener('pointerdown', (e) => { if (e.button === 0 && !tools.deaf()) tools.buzz('down'); });
      link?.addEventListener('click', (e) => { if (tools.deaf()) e.preventDefault(); });
    }
  };
  return {
    get node() { return node; },
    paint(view) {
      shown = view;
      const all = JSON.stringify(view, (_, value) => (value instanceof Node ? value.textContent : value));
      if (all !== drawn) {
        drawn = all;
        const next = DRAW[view.kind](view, tools);
        wire(next, view);
        for (const name of ['--side', '--up']) next.style.setProperty(name, node.style.getPropertyValue(name));
        if (node.dataset.n) next.dataset.n = node.dataset.n;
        // A keyboard that goes through the first steps stays on the button that leads on.
        const held = view.kind === 'step' && node.contains(document.activeElement);
        node.replaceWith(next);
        node = next;
        if (held) [...node.querySelectorAll('button')].at(-1)?.focus();
      }
      if (view.kind !== 'request' || view.both) return;
      const left = Math.max(0, view.expiresAt - tools.now());
      const seconds = Math.ceil(left / 1000);
      node.querySelector('time').textContent = `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
      node.querySelector('.strip i').style.setProperty('--v', `${(100 * left) / (view.expiresAt - view.createdAt)}%`);
    },
  };
}
