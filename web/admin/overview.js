// The Overview view: whether everything works, what deserves a look and what was
// changed lately. It only reads. While no phone is paired, the first start stands
// in its place.

import { el } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { cannot, empty, iconButton, lastSeen, pill } from './parts.js';
import { openAt } from './open.js';
import { QUESTIONS } from './help.js';
import { createFirst, endFirstStart, firstStartOver, firstStartShown } from './first.js';
import { LEVELS, levelOf, rightOf } from './rights.js';
import { offCount, offText } from './templates.js';

const NAME = document.documentElement.dataset.name;
const EVERY = 10000; // between two readings, while the page is visible
const ROWS = 8; // at most, in "Worth a look"
const RECENT = 4; // at most, in "Recent changes"
const AGENTS = [['claude', 'Claude Code'], ['codex', 'Codex']];
// Each way to connect: its name, the line below it and the kind of its pill.
const CONNECTIONS = {
  wifi: ['Wi-Fi', 'Not encrypted', 'warn'],
  own: ['Own certificate', 'Encrypted on this network', ''],
  tailscale: ['Tailscale', 'Encrypted anywhere', ''],
  switching: ['Switching', 'Phones can\'t connect', 'idle'],
};

const clock = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' });
const date = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short' });

// When a change was: the time if today, else "Yesterday" or the date.
function timeOf(at) {
  const then = new Date(at);
  const day = new Date();
  if (then.toDateString() === day.toDateString()) return clock.format(then);
  day.setDate(day.getDate() - 1);
  return then.toDateString() === day.toDateString() ? 'Yesterday' : date.format(then);
}

// How long since the last change, counted as for a phone that was last seen.
const changedAt = (at) => (Date.now() - at < 60000
  ? 'Changed just now' : lastSeen(at).replace('Last seen', 'Changed'));

// The page that "Restore" brings back: there must be just one, and it must have
// been there before the change.
const restorable = ({ pages }) => (pages.length === 1 && !pages[0].made ? pages[0] : null);

const many = (n, one) => `${n} ${one}${n === 1 ? '' : 's'}`;
// A name that a person typed.
const named = (name) => el('span', { title: name }, name);
const connected = (facts) => AGENTS.filter(([id]) => facts[id]?.installed).map(([, name]) => name);

function connectionOf(facts) {
  if (facts.connection !== 'broken') return CONNECTIONS[facts.connection] ?? ['Not known', '', 'idle'];
  const name = facts.private?.state === 'broken' ? 'Tailscale' : 'Own certificate';
  return [name, 'Phones can\'t connect', 'bad'];
}

// The state of the lamp and the headline.
function headline(facts) {
  if (facts.connection === 'broken') return ['bad', 'Phones can\'t connect'];
  if (facts.devices?.length === 0) return ['', 'No phone is paired yet'];
  const known = ['connection', 'system', 'devices', 'claude', 'codex', 'input'].every((part) => facts[part]);
  return known ? ['ok', `${NAME} is ready`] : ['', `${NAME} answers, but not every state is known`];
}

// What isn't known is left out.
function sentenceOf(facts) {
  const parts = [];
  const { devices } = facts;
  if (devices) {
    const all = devices.length;
    const online = devices.filter((device) => device.online).length;
    const phones = all === 1 ? 'phone' : 'phones';
    if (!all) parts.push('Add one to see your deck on it.');
    else if (all === 1) parts.push(online ? 'Your phone is online.' : 'Your phone isn\'t connected.');
    else if (online === 1) parts.push(`One of ${all} ${phones} is online.`);
    else if (!online) parts.push(`None of ${all} ${phones} is online.`);
    else parts.push(`${online} of ${all} phones are online.`);
  }
  const agents = connected(facts);
  if (agents.length) parts.push(`${agents.join(' and ')} ${agents.length > 1 ? 'report' : 'reports'} to the deck.`);
  else if (facts.claude && facts.codex) parts.push('No agent is connected.');
  return parts.join(' ');
}

// What the card about phones says: the strong line and what stands below it.
function phonesOf({ devices }) {
  if (!devices) return ['Not known', []];
  if (!devices.length) return ['No phone', []];
  const online = devices.filter((device) => device.online);
  const below = online.slice(0, 2).flatMap((device, i) => [i ? ', ' : '', named(device.name)]);
  if (online.length > 2) below.push(` and ${online.length - 2} more`);
  if (!online.length) below.push(lastSeen(Math.max(...devices.map((device) => device.lastSeen))));
  return [`${online.length} of ${devices.length} online`, below];
}

function agentsOf(facts) {
  const names = connected(facts);
  if (names.length) return [`${names.length} connected`, names.join(', ')];
  return [facts.claude && facts.codex ? 'None connected' : 'Not known', ''];
}

// last: the newest change, if one is kept.
function deckOf({ profiles }, last) {
  const pages = profiles.flatMap((profile) => profile.pages);
  const keys = pages.reduce((sum, page) => sum + page.keys.length, 0);
  const where = profiles.length === 1 ? 'in one profile' : `in ${profiles.length} profiles`;
  return [`${many(pages.length, 'page')}, ${many(keys, 'key')}`, last ? changedAt(last.at) : where];
}

// What deserves a look, the most pressing first. What isn't known is no fault.
function findings(config, facts) {
  const list = [];
  const add = (id, title, line, button, page, what = {}) => {
    list.push({ id, title: [title].flat(), line, button, page, what });
  };
  const { devices, input, codex } = facts;

  if (facts.connection === 'broken') {
    add('connection', 'The private connection doesn\'t work here', 'Phones can\'t connect until it is repaired.',
      'Look', 'phones');
  }
  if (devices?.length === 0) add('nophone', 'No phone is paired', 'The deck needs one.', 'Add a phone', 'phones');
  const off = offCount(config);
  if (off) add('off', offText(off), 'Look at each before you turn it on.', 'Look', 'deck', { off: true });
  if (input?.on && !input.allowed) {
    add('typing', 'Keys that type don\'t work yet', 'The system doesn\'t allow it yet.', 'Look', 'settings');
  }
  for (const [agent, name] of AGENTS) {
    const status = facts[agent];
    if (status?.found && !status.installed && status.policy !== 'blocked') {
      add(agent, `${name} is not connected`, 'Its requests appear only on the computer.', 'Connect',
        'agents', { agent });
    }
  }
  if (codex?.installed && !codex.seen) {
    add('unheard', 'Codex hasn\'t called yet', 'It has to trust the entries first.', 'Look',
      'agents', { agent: 'codex' });
  }
  const keys = config.profiles.flatMap((profile) => profile.pages).flatMap((page) => page.keys);
  for (const device of devices ?? []) {
    const n = keys.filter((key) => {
      const right = rightOf(key.action);
      return right && !device.may.includes(right);
    }).length;
    if (!n) continue;
    const level = LEVELS.find(([id]) => id === levelOf(device.may));
    const why = level ? `It is set to ${level[1]}.` : `It lacks a right for ${n === 1 ? 'it' : 'them'}.`;
    const there = n === 1 ? 'That key shows' : 'Those keys show';
    add(`phone ${device.id}`, [named(device.name), ` can't use ${many(n, 'key')}`],
      `${why} ${there} there as not usable.`, 'Review', 'phones', { phone: device.id });
  }
  if (!config.settings.push.on && devices?.length && facts.encrypted !== null) {
    add('push', 'Notifications are off', facts.encrypted
      ? 'Phones aren\'t told anything while they are locked.' : 'They need an encrypted connection.',
    'Look', 'phones');
  }
  return list;
}

// A node changes only where its text differs, so that nothing is said twice.
function put(node, ...parts) {
  const text = parts.map((part) => part.textContent ?? part).join('');
  if (node.textContent !== text) node.replaceChildren(...parts);
}

function factCard(picture, name, page) {
  const strong = el('strong');
  const below = el('p');
  const link = el('a', { class: 'link act', href: `#${page}` });
  const node = el('section', { class: 'card ov-fact' }, el('h3', {}, picture, name), strong, below, link);
  return { node, strong, below, link };
}

export function mount(root, { api, config: first, tools, facts, whenSaved, retitle }) {
  let config = first;
  let known = null; // the last reading; nothing is said before there is one
  let recent = null; // {entries} or {error} of the history, once it was asked for
  let alive = true;
  let timer = 0;
  let welcome = null; // the first start, while it stands in the page's place
  const rows = new Map(); // by finding: {node, title, line, button, finding}
  const changed = new Map(); // by entry of the history: {node, time, what, restore, entry}

  const lamp = el('span', { 'aria-hidden': 'true' });
  const heading = el('h2', { tabindex: '-1' });
  const sentence = el('p');
  const add = el('button', { type: 'button', class: 'btn', 'data-main': true, onClick: () => openAt('phones', {}) },
    'Add a phone');
  const connection = factCard(icon('globe'), 'Connection', 'phones');
  const phones = factCard(icon('phones'), 'Phones', 'phones');
  const agents = factCard(icon('agents'), 'Agents', 'agents');
  const deck = factCard(icon('deck'), 'Deck', 'deck');
  put(phones.link, 'Manage phones');
  put(agents.link, 'Manage agents');
  put(deck.link, 'Open the deck');

  const count = el('span', { class: 'tag' });
  const list = el('ul', { class: 'rows ov-look' });
  const more = el('p', { class: 'ov-more faint' });
  const nothing = empty('check', 'Nothing needs a look',
    'When something stops working, it is listed here with a way to fix it.');

  const all = el('a', {
    class: 'link act',
    href: '#deck',
    onClick: (e) => {
      e.preventDefault();
      openAt('deck', { history: {} });
    },
  }, 'All history');
  const changes = el('ul', { class: 'rows ov-changes', 'aria-labelledby': 'ov-recent', hidden: true });
  const after = el('p', { class: 'ov-after faint', hidden: true },
    'Restoring one page leaves the other pages and your phones as they are.');
  const unchanged = empty('undo', 'No changes yet',
    'What you change is kept here for 30 days, on this computer only.');
  unchanged.hidden = true;
  const unread = el('div', { class: 'ov-unread' });

  // The questions a person asks most, as the help guide words them.
  const ways = el('section', { class: 'card ov-help', 'aria-labelledby': 'ov-help' },
    el('header', {}, el('div', {},
      el('h2', { id: 'ov-help' }, 'If something does not work'),
      el('p', {}, 'Start from what you see.'))),
    el('div', { class: 'body' }, QUESTIONS.slice(0, 3).map(([id, name]) => el('button', {
      type: 'button', class: 'btn', onClick: () => { location.hash = `help/${id}`; },
    }, name, icon('chev')))));

  const column = el('div', { class: 'column', hidden: true },
    el('section', { class: 'ov-head' },
      lamp, el('div', { class: 'grow' }, heading, sentence), el('div', { class: 'right' }, add)),
    el('div', { class: 'ov-facts' }, connection.node, phones.node, agents.node, deck.node),
    el('div', { class: 'ov-lists' },
      el('section', { class: 'card' },
        el('header', {}, el('h2', {}, 'Worth a look'), count), list, more, nothing),
      el('section', { class: 'card' },
        el('header', {}, el('h2', { id: 'ov-recent' }, 'Recent changes'), el('div', { class: 'right' }, all)),
        changes, after, unchanged, unread)),
    ways);
  const node = el('div', { class: 'page' }, column);
  root.append(node);

  const state = el('span'); // holds the pill of the connection
  const version = el('span', { class: 'faint' });
  tools.append(state, version, iconButton('help', 'Help', () => { location.hash = 'help'; }));

  function newRow() {
    const row = { title: el('b'), line: el('small') };
    row.button = el('button', {
      type: 'button', class: 'btn', onClick: () => openAt(row.finding.page, row.finding.what),
    });
    row.node = el('li', {}, icon('warn'), el('div', { class: 'grow' }, row.title, row.line), row.button);
    return row;
  }

  function drawRows(found) {
    const gone = new Set(rows.keys());
    found.slice(0, ROWS).forEach((finding, i) => {
      gone.delete(finding.id);
      if (!rows.has(finding.id)) rows.set(finding.id, newRow());
      const row = rows.get(finding.id);
      row.finding = finding;
      put(row.title, ...finding.title);
      put(row.line, finding.line);
      put(row.button, finding.button);
      // Moved only when it is out of place, so that it keeps the focus.
      if (list.children[i] !== row.node) list.insertBefore(row.node, list.children[i] ?? null);
    });
    for (const id of gone) {
      rows.get(id).node.remove();
      rows.delete(id);
    }
    put(count, `${found.length}`);
    put(more, found.length > ROWS ? `and ${found.length - ROWS} more` : '');
    count.hidden = !found.length;
    list.hidden = !found.length;
    more.hidden = found.length <= ROWS;
    nothing.hidden = found.length > 0;
  }

  function newChange() {
    const row = { time: el('time'), what: el('span', { class: 'grow' }) };
    row.restore = el('a', {
      class: 'link act',
      href: '#deck',
      onClick: (e) => {
        e.preventDefault();
        openAt('deck', { history: { entry: row.entry.id, page: restorable(row.entry).page } });
      },
    }, 'Restore');
    row.node = el('li', {}, row.time, row.what);
    return row;
  }

  function drawChange(row, entry) {
    row.entry = entry;
    const time = timeOf(entry.at);
    const what = entry.what[0] ?? 'Changed';
    put(row.time, time);
    row.time.dateTime = new Date(entry.at).toISOString();
    put(row.what, what);
    const only = restorable(entry);
    if (!only) {
      row.restore.remove();
      return;
    }
    // Every row's link says "Restore": the name says which page and which change.
    row.restore.setAttribute('aria-label', `Restore ${only.name}: ${what}, ${time}`);
    row.restore.title = `Restore the page ${only.name}`;
    if (!row.restore.parentNode) row.node.append(row.restore);
  }

  function drawChanges() {
    const entries = recent?.entries?.slice(0, RECENT) ?? [];
    const gone = new Set(changed.keys());
    entries.forEach((entry, i) => {
      gone.delete(entry.id);
      if (!changed.has(entry.id)) changed.set(entry.id, newChange());
      const row = changed.get(entry.id);
      drawChange(row, entry);
      // Moved only when it is out of place, so that it keeps the focus.
      if (changes.children[i] !== row.node) changes.insertBefore(row.node, changes.children[i] ?? null);
    });
    for (const id of gone) {
      changed.get(id).node.remove();
      changed.delete(id);
    }
    changes.hidden = !entries.length;
    after.hidden = !entries.length;
    unchanged.hidden = !recent?.entries || entries.length > 0;
    drawUnread(recent?.error);
  }

  // Why the history can't be shown. Built anew only for another cause, so that
  // it is said once and its button keeps the focus.
  function drawUnread(why) {
    if (unread.dataset.why === why) return;
    const held = unread.contains(document.activeElement);
    if (why === undefined) {
      delete unread.dataset.why;
      unread.replaceChildren();
      if (held) all.focus();
      return;
    }
    unread.dataset.why = why;
    const retry = el('button', { type: 'button', class: 'btn', onClick: () => readHistory() }, 'Try again');
    unread.replaceChildren(cannot({ kind: 'warn', title: 'Recent changes can\'t be read', text: why, acts: retry }));
    if (held) retry.focus();
  }

  // Puts the first start or the page on screen, and the top line with it. It
  // says whether the keyboard was on what goes.
  function turn(toFirst) {
    const from = welcome?.node ?? node;
    const held = from.contains(document.activeElement);
    welcome?.destroy();
    welcome = toFirst ? createFirst({ api, onEnded: () => read(true), onSkip: skip }) : null;
    from.replaceWith(welcome?.node ?? node);
    retitle(toFirst ? 'Welcome' : '');
    state.hidden = toFirst;
    return held;
  }

  function skip() {
    const held = turn(false);
    draw();
    if (held) heading.focus();
  }

  function draw() {
    if (!known) return;
    put(version, known.system ? `Version ${known.system.version}` : '');
    // The first start comes while no phone is paired and goes once one is.
    // While the list isn't known, what is there stays.
    const paired = known.devices?.length;
    if (paired && firstStartShown()) endFirstStart();
    const held = (welcome ? paired > 0 : paired === 0 && !firstStartOver()) && turn(!welcome);
    if (welcome) {
      welcome.draw(known);
      if (held) welcome.focus();
      return;
    }
    const [light, title] = headline(known);
    lamp.className = `ov-lamp ${light}`.trim();
    put(heading, title);
    put(sentence, sentenceOf(known));

    const [way, under, kind] = connectionOf(known);
    put(connection.strong, way);
    put(connection.below, under);
    connection.below.className = kind === 'warn' ? 'warn' : '';
    put(connection.link, known.connection === 'wifi' ? 'Make it private' : 'Manage');
    const said = kind === 'bad' ? under : way;
    if (state.textContent !== said) state.replaceChildren(pill(kind, said));

    for (const [card, [strong, below]] of [[phones, phonesOf(known)], [agents, agentsOf(known)], [deck, deckOf(config, recent?.entries?.[0])]]) {
      put(card.strong, strong);
      put(card.below, ...[below].flat());
    }
    drawRows(findings(config, known));
    drawChanges();
    column.hidden = false;
    if (held) heading.focus();
  }

  // fresh: the facts are asked for anew, however new the last reading is.
  async function read(fresh) {
    const next = await (fresh ? facts.load() : facts.get());
    if (!alive) return;
    known = next;
    draw();
    clearTimeout(timer);
    if (!document.hidden) timer = setTimeout(read, EVERY);
  }

  // Not one of the facts, and not read by the timer: the history changes only
  // with a save.
  async function readHistory() {
    // A change that is still on its way belongs to the history, so it goes first.
    await whenSaved().catch(() => {});
    if (!alive) return;
    const next = await api.get('/admin/history').then(
      ({ entries }) => ({ entries }), (err) => ({ error: err.message }));
    if (!alive) return;
    recent = next;
    draw();
  }

  function seen() {
    if (document.hidden) {
      clearTimeout(timer);
      return;
    }
    read();
    readHistory();
  }
  document.addEventListener('visibilitychange', seen);

  // A phone may have been paired since an earlier reading, and the first start
  // asks for a code, so it is not begun on one.
  const again = facts.now.devices?.length === 0 && !firstStartOver();
  if (facts.now.at && !again) {
    known = facts.now;
    draw();
  }
  read(again);
  readHistory();

  return {
    // Whether the keyboard is in the first start, whose ways to Phones take it
    // off the page: the shell then gives it to the title.
    holds: () => Boolean(welcome?.node.contains(document.activeElement)),
    update(next) {
      config = next;
      draw();
      readHistory();
    },
    destroy() {
      alive = false;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', seen);
      welcome?.destroy();
      (welcome?.node ?? node).remove();
    },
  };
}
