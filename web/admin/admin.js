// The editor shell: sign-in, the rail, the pages and the autosave.

import { el, clear } from '/s/shared/dom.js';
import { createApi } from './api.js';
import * as layout from './layout.js';
import * as look from './look.js';
import * as macros from './macros.js';
import * as phones from './phones.js';
import * as claude from './claude.js';
import * as codex from './codex.js';
import * as settings from './settings.js';

const PAGES = [
  ['layout', 'Layout', layout],
  ['look', 'Look', look],
  ['macros', 'Macros', macros],
  ['phones', 'Phones', phones],
  ['claude', 'Claude', claude],
  ['codex', 'Codex', codex],
  ['settings', 'Settings', settings],
];
const SAVE_DELAY = 400; // ms after the last change
const SIGNED_OUT = { code: 'auth', message: 'Open the editor from the menu bar icon', path: '' };

const root = document.getElementById('app');
const api = createApi({ onSignedOut });

let config;
let rev;
let signedOut = false;

// The shell's nodes, set by build().
let buttons;
let title;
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

function status(text, bad = false) {
  saved.textContent = text;
  saved.toggleAttribute('data-bad', bad);
}

function save(next) {
  config = next;
  if (conflict || signedOut) return;
  unsent = true;
  failure = null;
  status('Saving');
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
  status('Saving');
  try {
    ({ rev } = await api.put('/admin/config', { rev, config }));
    if (!unsent) status('Saved');
  } catch (err) {
    failure = err;
    if (err.code === 'conflict') {
      conflict = true;
      clearTimeout(timer);
      status('Changed in another window', true);
      reload.hidden = false;
    } else {
      status(err.message, true);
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
}

// Shows the page named in location.hash.
function show() {
  const wanted = location.hash.slice(1);
  const [id, name, module] = PAGES.find(([key]) => key === wanted) ?? PAGES[0];
  if (wanted && wanted !== id) history.replaceState(null, '', '#' + id);
  if (page?.id === id) return;
  unmount();
  for (const button of buttons) button.toggleAttribute('data-on', button.dataset.page === id);
  title.textContent = name;
  const screen = el('div', { class: 'screen' });
  view.append(screen);
  view.scrollTop = 0;
  page = { id, handle: module.mount(screen, { api, config, save, whenSaved }) };
}

function build() {
  buttons = PAGES.map(([id, name]) => el('button', {
    type: 'button',
    'data-page': id,
    onClick: () => { location.hash = id; },
  }, name));
  title = el('h1');
  saved = el('span', { class: 'saved', role: 'status' });
  reload = el('button', { type: 'button', class: 'btn', hidden: true, onClick: () => location.reload() }, 'Reload');
  view = el('section', { class: 'view' });
  clear(root).append(
    el('div', { class: 'shell' },
      el('nav', { class: 'rail' },
        el('div', { class: 'brand' },
          el('img', { src: '/s/shared/icon.png', width: 32, height: 32, alt: '' }),
          document.documentElement.dataset.name),
        buttons),
      el('header', { class: 'bar' }, title, saved, reload),
      view),
    el('p', { class: 'narrow' }, 'Make this window wider to edit.'),
  );
  show();
}

async function start() {
  const link = /^#c=([^&]*)(?:&p=(.*))?/.exec(location.hash);
  if (link) {
    // The code works once, so it leaves the address bar at once.
    const known = PAGES.some(([id]) => id === link[2]);
    const target = known ? `#${link[2]}` : '';
    history.replaceState(null, '', location.pathname + location.search + target);
    const { token } = await api.post('/admin/login', { code: link[1] });
    sessionStorage.setItem('deck.token', token);
  }
  ({ rev, config } = await api.get('/admin/config'));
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
