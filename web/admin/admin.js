// The editor shell: sign-in, the rail, the pages and the autosave.

import { el, clear } from '/s/shared/dom.js';
import { createApi } from './api.js';
import { icon, mark } from './icons.js';
import { askFor } from './open.js';
import { createFacts } from './facts.js';
import * as overview from './overview.js';
import * as layout from './layout.js';
import * as look from './look.js';
import * as macros from './macros.js';
import * as shared from './shared.js';
import * as phones from './phones.js';
import * as agents from './agents.js';
import * as settings from './settings.js';

const NAME = document.documentElement.dataset.name;
// ID, name, picture, module, and what the top line says about the page.
const PAGES = [
  ['overview', 'Overview', 'overview', overview],
  ['deck', 'Deck', 'deck', layout],
  ['style', 'Style', 'style', look],
  ['macros', 'Macros', 'macros', macros, 'run on this computer, with all your rights'],
  ['shared', 'Shared', 'shared', shared, 'what your keys and macros use together'],
  ['phones', 'Phones', 'phones', phones, 'who may control this computer'],
  ['agents', 'Agents', 'agents', agents, 'coding agents that report to the deck'],
  ['settings', 'Settings', 'settings', settings, `how ${NAME} behaves on this computer`],
];
// The addresses of before, and where they lead now.
const OLD = { layout: 'deck', look: 'style', claude: 'agents', codex: 'agents' };
const SAVE_DELAY = 400; // ms after the last change
const SIGNED_OUT = { code: 'auth', message: 'Open the editor from the menu bar icon', path: '' };

const root = document.getElementById('app');
const api = createApi({ onSignedOut });

let config;
let rev;
let facts; // what the program says about itself, read when a page asks
let signedOut = false;

// The shell's nodes, set by build().
let links;
let title;
let about;
let tools; // the place in the top line for the controls of a page
let saved;
let reload;
let view;
let page = null; // {id, handle} of the page on screen

// Autosave.
let timer = 0;
let sending = false;
let unsent = false;
let conflict = false;
let failure = null; // why the last save failed
let waiters = [];   // callers of whenSaved

function whenSaved() {
  if (signedOut) return Promise.reject(SIGNED_OUT);
  if (conflict) return Promise.reject(failure);
  if (!sending && !unsent) return failure ? Promise.reject(failure) : Promise.resolve();
  const done = new Promise((resolve, reject) => { waiters.push({ resolve, reject }); });
  clearTimeout(timer);
  flush();
  return done;
}

function settle() {
  const list = waiters;
  waiters = [];
  const why = failure ?? (signedOut ? SIGNED_OUT : null);
  for (const w of list) {
    if (why) w.reject(why);
    else w.resolve();
  }
}

function onSignedOut() {
  if (signedOut) return;
  signedOut = true;
  clearTimeout(timer);
  unmount();
  clear(root).append(el('p', { class: 'notice' }, 'Open the editor from the menu bar icon.'));
}

// kind: 'busy', 'ok' or 'bad'.
function status(text, kind) {
  // A long message is cut with three dots; the pointer shows it whole.
  saved.replaceChildren(
    kind === 'busy' ? el('i', { class: 'dot' }) : icon(kind === 'ok' ? 'check' : 'warn'),
    el('span', { title: text }, text));
  saved.toggleAttribute('data-bad', kind === 'bad');
}

function save(next) {
  config = next;
  if (conflict || signedOut) return;
  unsent = true;
  failure = null;
  status('Saving', 'busy');
  clearTimeout(timer);
  timer = setTimeout(flush, SAVE_DELAY);
}

// Sends the configuration. One PUT at a time; what changes meanwhile goes after it.
async function flush() {
  timer = 0;
  if (sending || !unsent || conflict || signedOut) return;
  sending = true;
  failure = null;
  unsent = false;
  status('Saving', 'busy');
  try {
    ({ rev } = await api.put('/admin/config', { rev, config }));
    if (!unsent) status('Saved', 'ok');
  } catch (err) {
    failure = err;
    if (err.code === 'conflict') {
      conflict = true;
      clearTimeout(timer);
      status('Changed in another window', 'bad');
      reload.hidden = false;
    } else {
      status(err.message, 'bad');
      if (err.path) {
        const detail = { path: err.path, message: err.message };
        document.dispatchEvent(new CustomEvent('deck:invalid', { detail }));
      }
    }
  }
  sending = false;
  if (unsent && !conflict && !signedOut) {
    if (!timer || waiters.length) {
      clearTimeout(timer);
      flush();
    }
  } else {
    settle();
  }
}

function unmount() {
  if (!page) return;
  page.handle.destroy();
  page = null;
  clear(view);
  clear(tools);
}

// The name of a page today. An address of one agent's page also says which
// agent was meant.
function renamed(id) {
  if (!Object.hasOwn(OLD, id)) return id;
  if (OLD[id] === 'agents') askFor('agents', { agent: id });
  return OLD[id];
}

// Shows the page named in location.hash.
function show() {
  let wanted = location.hash.slice(1);
  if (Object.hasOwn(OLD, wanted)) {
    wanted = renamed(wanted);
    history.replaceState(null, '', '#' + wanted);
  }
  const [id, name, , module, text = ''] = PAGES.find(([key]) => key === wanted) ?? PAGES[0];
  if (wanted && wanted !== id) history.replaceState(null, '', '#' + id);
  if (page?.id === id) return;
  unmount();
  for (const link of links) {
    if (link.dataset.page === id) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  title.textContent = name;
  about.textContent = text;
  about.hidden = !text;
  const screen = el('div', { class: 'screen' });
  view.append(screen);
  view.scrollTop = 0;
  page = { id, handle: module.mount(screen, { api, config, save, whenSaved, tools, facts }) };
}

function build() {
  links = PAGES.map(([id, name, picture]) => el('a', {
    href: `#${id}`,
    'data-page': id,
    title: name,
    draggable: 'false',
  }, icon(picture, 'lg'), el('span', {}, name)));
  title = el('h1');
  about = el('span', { class: 'about faint' });
  tools = el('div', { class: 'tools' });
  saved = el('div', { class: 'saved', role: 'status' });
  reload = el('button', { type: 'button', class: 'btn', hidden: true, onClick: () => location.reload() }, 'Reload');
  view = el('section', { class: 'view' });
  clear(root).append(
    el('div', { class: 'shell' },
      el('nav', { class: 'nav', 'aria-label': 'Views' },
        mark(NAME),
        links.slice(0, 1),
        el('hr'),
        links.slice(1, 5),
        el('hr'),
        links.slice(5, 7),
        el('div', { class: 'grow' }),
        links.slice(7)),
      el('div', { class: 'main' },
        el('header', { class: 'top' }, title, about, tools, el('div', { class: 'right' }, saved, reload)),
        view)),
    el('p', { class: 'narrow' }, 'Make this window wider to edit.'),
  );
  show();
}

async function start() {
  const link = /^#c=([^&]*)(?:&p=(.*))?/.exec(location.hash);
  if (link) {
    // The code works once, so it leaves the address bar at once.
    const asked = renamed(link[2]);
    const known = PAGES.some(([id]) => id === asked);
    const target = known ? `#${asked}` : '';
    history.replaceState(null, '', location.pathname + location.search + target);
    const { token } = await api.post('/admin/login', { code: link[1] });
    sessionStorage.setItem('deck.token', token);
  }
  ({ rev, config } = await api.get('/admin/config'));
  facts = createFacts(api);
  build();
}

// A file dropped where none is taken would replace the editor in this tab.
for (const type of ['dragover', 'drop']) {
  addEventListener(type, (e) => {
    if (e.defaultPrevented || !e.dataTransfer?.types.includes('Files')) return;
    e.preventDefault();
    if (type === 'dragover') e.dataTransfer.dropEffect = 'none';
  });
}

addEventListener('hashchange', () => {
  if (location.hash.startsWith('#c=')) location.reload();
  else if (view && !signedOut) show();
});

start().catch((err) => {
  if (!signedOut) clear(root).append(el('p', { class: 'notice error' }, err.message));
});
