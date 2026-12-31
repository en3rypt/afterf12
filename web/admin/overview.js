// The Overview view: whether everything works, and what deserves a look. It only
// reads.

import { el } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { empty, pill } from './parts.js';
import { openAt } from './open.js';
import { LEVELS, levelOf, rightOf } from './rights.js';
import { offCount, offText } from './templates.js';

const NAME = document.documentElement.dataset.name;
const EVERY = 10000; // between two readings, while the page is visible
const ROWS = 8; // at most, in "Worth a look"
const AGENTS = [['claude', 'Claude Code'], ['codex', 'Codex']];
// Each way to connect: its name, the line below it and the kind of its pill.
const CONNECTIONS = {
  wifi: ['Wi-Fi', 'Not encrypted', 'warn'],
  own: ['Own certificate', 'Encrypted on this network', ''],
  tailscale: ['Tailscale', 'Encrypted anywhere', ''],
  switching: ['Switching', 'Phones can\'t connect', 'idle'],
};

const relative = new Intl.RelativeTimeFormat('en', { numeric: 'always' });

// As the Phones page says it.
function lastSeen(ms) {
  const s = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  const [size, unit] = s >= 86400 ? [86400, 'day']
    : s >= 3600 ? [3600, 'hour']
      : s >= 60 ? [60, 'minute']
        : [1, 'second'];
  return `Last seen ${relative.format(-Math.floor(s / size), unit)}`;
}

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

function deckOf({ profiles }) {
  const pages = profiles.flatMap((profile) => profile.pages);
  const keys = pages.reduce((sum, page) => sum + page.keys.length, 0);
  return [
    `${many(pages.length, 'page')}, ${many(keys, 'key')}`,
    profiles.length === 1 ? 'in one profile' : `in ${profiles.length} profiles`,
  ];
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

export function mount(root, { config: first, tools, facts }) {
  let config = first;
  let known = null; // the last reading; nothing is said before there is one
  let alive = true;
  let timer = 0;
  const rows = new Map(); // by finding: {node, title, line, button, finding}

  const lamp = el('span', { 'aria-hidden': 'true' });
  const heading = el('h2');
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

  const column = el('div', { class: 'column', hidden: true },
    el('section', { class: 'ov-head' },
      lamp, el('div', { class: 'grow' }, heading, sentence), el('div', { class: 'right' }, add)),
    el('div', { class: 'ov-facts' }, connection.node, phones.node, agents.node, deck.node),
    el('section', { class: 'card' },
      el('header', {}, el('h2', {}, 'Worth a look'), count), list, more, nothing));
  const node = el('div', { class: 'page' }, column);
  root.append(node);

  const state = el('span'); // holds the pill of the connection
  const version = el('span', { class: 'faint' });
  tools.append(state, version);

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

  function draw() {
    if (!known) return;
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
    put(version, known.system ? `Version ${known.system.version}` : '');

    for (const [card, [strong, below]] of [[phones, phonesOf(known)], [agents, agentsOf(known)], [deck, deckOf(config)]]) {
      put(card.strong, strong);
      put(card.below, ...[below].flat());
    }
    drawRows(findings(config, known));
    column.hidden = false;
  }

  async function read() {
    const next = await facts.get();
    if (!alive) return;
    known = next;
    draw();
    clearTimeout(timer);
    if (!document.hidden) timer = setTimeout(read, EVERY);
  }

  function seen() {
    if (document.hidden) clearTimeout(timer);
    else read();
  }
  document.addEventListener('visibilitychange', seen);

  if (facts.now.at) {
    known = facts.now;
    draw();
  }
  read();

  return {
    update(next) {
      config = next;
      draw();
    },
    destroy() {
      alive = false;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', seen);
      node.remove();
    },
  };
}
