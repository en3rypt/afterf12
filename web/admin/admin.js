// The editor shell: sign-in, the rail, the pages, and what is said when the work
// is not safe.

import { el, clear } from '/s/shared/dom.js';
import { createApi } from './api.js';
import { icon, mark } from './icons.js';
import { ask, cannot, note, pill, search } from './parts.js';
import { createSaver } from './save.js';
import { createFacts } from './facts.js';
import * as overview from './overview.js';
import * as layout from './layout.js';
import * as look from './look.js';
import * as macros from './macros.js';
import * as shared from './shared.js';
import * as phones from './phones.js';
import * as agents from './agents.js';
import * as settings from './settings.js';
import * as help from './help.js';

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
  ['help', 'Help', 'help', help, 'start from what you see'],
];
// How long after the program stopped answering it is asked again, and then.
const FIRST_LOOK = 3000; // ms
const NEXT_LOOK = 10000; // ms
// A screen reader says what changes in a live region that it already knows, not what comes into the page with one.
const HEARD_AFTER = 300; // ms
// The program's message for a settings file that it can't write. It says no more
// than the sentence it would follow.
const UNWRITABLE = 'The settings file can\'t be written';

const root = document.getElementById('app');
const api = createApi({ onSignedOut, onNewer: loadFailed, onAnswer });
const saver = createSaver({ api, onStatus, onReplaced });

let facts; // what the program says about itself, read when a page asks
let status = { kind: 'idle' }; // how the last save went, as save.js tells it
let gone = false; // the sign-in has ended
let blocked = ''; // why the configuration could not be loaded; no page is mounted then
let retry; // the button that then asks again
let misses = 0; // requests in a row that got no answer
let away = null; // {node, line, timer, looking} while the program does not answer
let under = null; // {node, of, text}: what stands under the top line
let kept = ''; // under which name the program kept settings that it could not read, until the person has seen it

// The shell's nodes, set by build().
let links;
let title;
let about;
let tools; // the place in the top line for the controls of a page
let saved;
let main;
let view;
let heard; // the live region that says what the bar of a kept file says
let page = null; // {id, handle, screen, whileAway} of the page on screen

// --- The top line, and what stands under it ---

function topLine() {
  const words = (text) => el('span', { title: text }, text);
  if (blocked) return [icon('warn'), words('Not loaded')];
  if (away) return [pill('warn', 'Not connected')];
  const faint = (text) => el('span', { class: 'faint', title: text }, text);
  const { kind, count } = status;
  if (kind === 'saving') return [el('i', { class: 'dot' }), words('Saving')];
  if (kind === 'saved') return [icon('check'), words('Saved')];
  if (kind === 'refused') {
    return [pill('warn', count === 1 ? '1 thing to fix' : `${count} things to fix`), faint('Everything else is saved')];
  }
  if (kind === 'failed') return [pill('warn', 'Not saved')];
  if (kind === 'conflict') return [faint('Not saving until you choose')];
  return [];
}

function notSaved(error) {
  if (error.away) return `${NAME} did not answer. The change is still in this window.`;
  const why = error.message.charAt(0).toLowerCase() + error.message.slice(1).replace(/\.$/, '');
  let cause = `${NAME} didn't take the change: ${why}.`;
  if (error.code === 'failed') {
    cause = `${NAME} couldn't write its settings file${error.message === UNWRITABLE ? '' : `: ${why}`}.`;
  }
  return `${cause} The change is still in this window, and your phones show the deck as it was.`;
}

// Puts one thing in the place under the top line, or takes the place away. If
// what had the keyboard goes with what stood there, the button of the new thing
// has it, else the title of the page.
function place(child, text = '') {
  const had = under?.node.contains(document.activeElement);
  if (!child) {
    under?.node.remove();
    under = null;
  } else {
    if (!under) {
      under = { node: el('div', { class: 'er-under' }) };
      view.before(under.node);
    }
    under.node.replaceChildren(child);
    under.text = text;
  }
  if (had) (under?.node.querySelector('button') ?? title).focus();
}

function conflictBar() {
  const error = el('span', { class: 'error', role: 'alert' });
  const newer = el('button', { type: 'button', class: 'btn', 'data-main': true, onClick: () => {
    reload().catch((err) => { error.textContent = err.message; });
  } }, 'Show the newer version');
  return el('div', { class: 'er-bar', role: 'alert' }, icon('warn'),
    el('p', {}, el('b', {}, 'This deck was changed in another window.'), ' What you see here is older.'),
    error,
    el('div', { class: 'er-choices' }, newer,
      el('button', { type: 'button', class: 'btn quiet', onClick: askOverwrite }, 'Keep mine and overwrite')));
}

function askOverwrite() {
  place(ask({
    title: 'Overwrite the newer version?',
    lost: ['What was changed in the other window'],
    kept: ['It stays in the history, so you can go back to it'],
    stay: 'Cancel',
    go: 'Overwrite',
    onStay: () => {
      place(conflictBar());
      under.node.querySelector('.er-choices .quiet').focus();
    },
    onGo: () => saver.overwrite(),
  }));
}

// The program started without the settings it had, and says so until it is seen.
function keptBar() {
  const seen = () => {
    kept = '';
    heard.textContent = '';
    place(null);
  };
  const words = el('p', {}, `The settings could not be read, so ${NAME} started with new ones and kept the file in its data folder as `,
    el('code', {}, kept), '.');
  setTimeout(() => {
    if (kept && heard.textContent !== words.textContent) heard.textContent = words.textContent;
  }, HEARD_AFTER);
  return el('div', { class: 'er-bar' }, icon('warn'), words,
    el('div', { class: 'er-choices' }, el('button', { type: 'button', class: 'btn', onClick: seen }, 'Got it')));
}

function paintUnder() {
  // While a save is under way, what stands there stays until the outcome.
  if (status.kind === 'saving' || under?.of === status) return;
  if (status.kind === 'failed') {
    const text = notSaved(status.error);
    // The same box stays, so that it is not read out at every try.
    if (under?.text !== text) {
      place(cannot({ kind: 'warn', title: 'Your last change is not saved', text, acts:
        el('button', { type: 'button', class: 'btn', 'data-main': true, onClick: () => saver.retry() }, 'Try again') }),
      text);
    }
  } else if (status.kind === 'conflict') place(conflictBar());
  else if (kept) {
    // The same bar stays, so that it is not drawn or read out anew with every save.
    if (under?.text !== kept) place(keptBar(), kept);
  } else place(null);
  if (under) under.of = status;
}

function paint() {
  if (gone || !saved) return;
  saved.toggleAttribute('data-bad', Boolean(blocked));
  saved.replaceChildren(...topLine());
  if (!blocked) paintUnder();
}

function onStatus(next) {
  status = next;
  paint();
  if (next.invalid) {
    const detail = { path: next.invalid.path, message: next.invalid.message };
    document.dispatchEvent(new CustomEvent('deck:invalid', { detail }));
  }
}

// --- The configuration ---

// Reads it anew and gives it to the page on screen.
async function reload() {
  const { config, rev } = await api.get('/admin/config');
  saver.start(config, rev);
}

function onReplaced(config) {
  if (!page) return;
  if (page.handle.update) {
    page.handle.update(config);
    return;
  }
  unmount();
  show();
}

// --- Pages that stand in place of the editor or of a view ---

const steps = (...lines) => el('ol', { class: 'card er-steps' }, lines.map((text, i) => el('li', {},
  el('span', { class: 'er-num', 'aria-hidden': 'true' }, String(i + 1)), el('span', {}, text))));

// The page of a window that is signed in no more, without the rail.
function onSignedOut(start) {
  if (gone) return;
  const token = sessionStorage.getItem('deck.token');
  const was = sessionStorage.getItem('deck.start');
  gone = true;
  clearTimeout(away?.timer);
  away = null;
  unmount();
  saver.stop();
  let heading = `Open the editor from the ${NAME} menu`;
  let text = 'The editor opens only from the program\'s menu on this computer. That way nothing on the network can reach it.';
  if (token && was && start && was !== start) {
    heading = `${NAME} was started again`;
    text = 'This window was signed in before the restart, so it can\'t go on by itself. '
      + 'A change that was not saved yet is not on this computer. Make it again after you open the editor.';
  } else if (token) {
    heading = 'This window was signed in for 12 hours';
    text = 'Open the editor again to go on. A change that was not saved yet is not on this computer.';
  }
  const h2 = el('h2', { tabindex: '-1' }, heading);
  const sign = mark(NAME);
  sign.classList.add('er-mark');
  clear(root).append(el('main', { class: 'er-middle er-nokey' }, el('div', { class: 'er-block' }, sign, h2,
    el('p', {}, text),
    steps(`Find the ${NAME} icon in the menu bar, at the top right of the screen.`, 'Choose “Open editor”.'),
    note('help', el('b', {}, 'No icon?'),
      ` The menu bar is full. Open ${NAME} again from your apps, and the editor opens by itself.`))));
  h2.focus();
}

// Why the deck is not there, with the way to ask again: on Deck between its two
// panels with nothing in them, and alone on any other view.
function notLoaded(message, again, onDeck) {
  const failed = cannot({ kind: '', title: 'Your deck couldn\'t be loaded', text: message, acts: again });
  if (!onDeck) return el('div', { class: 'er-middle er-load' }, failed);
  const wait = () => el('div', { class: 'er-wait faint' }, 'Nothing to show yet');
  const finder = search({ label: 'Search keys and widgets' });
  finder.querySelector('input').disabled = true;
  finder.append(el('span', { class: 'kbd l-slash', 'aria-hidden': 'true' }, '/'));
  return el('div', { class: 'work er-load' },
    el('aside', { class: 'panel p-list', 'aria-label': 'Add a key' },
      el('header', {}, el('h2', {}, 'Add a key')),
      el('div', { class: 'sect' }, finder),
      el('div', { class: 'scroll' }, wait()),
      el('div', { class: 'foot' }, el('p', { class: 'hint' }, 'Drag onto the deck, or press ',
        el('span', { class: 'kbd' }, 'Enter'), ' to add it to the first free place.'))),
    el('section', { class: 'stage', 'aria-label': 'Page' },
      el('div', { class: 'canvas' }, failed)),
    el('aside', { class: 'panel p-side', 'aria-label': 'Key' },
      el('header', {}, el('h2', {}, 'Key')),
      el('div', { class: 'scroll' }, wait())));
}

// The deck could not be loaded, most of all because the settings are of a newer
// version. The rail stays, and no page is mounted.
function loadFailed(message) {
  if (gone || blocked === message) return;
  blocked = message;
  clearTimeout(away?.timer);
  away = null;
  unmount();
  saver.stop();
  const again = el('button', { type: 'button', class: 'btn', 'data-main': true, onClick: async () => {
    if (again.hasAttribute('aria-disabled')) return;
    again.setAttribute('aria-disabled', 'true'); // not disabled: the focus stays
    try {
      const { config, rev } = await api.get('/admin/config');
      blocked = '';
      clear(view);
      status = { kind: 'idle' };
      facts ??= createFacts(api);
      saver.start(config, rev);
      show();
      paint();
      title.focus(); // the button that had the keyboard is gone
    } catch (err) {
      again.removeAttribute('aria-disabled');
      loadFailed(err.message);
    }
  } }, 'Try again');
  retry = again;
  if (view) {
    delete main.dataset.away;
    show();
  } else build();
  place(null);
  paint();
}

// --- The program does not answer ---

function onAnswer(answered) {
  if (answered) misses = 0;
  // A view that was taken off the page, as after "Quit", has nothing to cover.
  else if (++misses >= 2 && view?.isConnected && !away && !gone && !blocked) goAway();
}

// Its page stands in place of the view, which stays as it was behind it.
function goAway() {
  const held = document.activeElement;
  const line = el('span', { role: 'status' });
  const heading = el('h2', { tabindex: '-1' }, `${NAME} is not running`);
  const node = el('div', { class: 'er-middle er-away' }, el('div', { class: 'er-block' },
    el('span', { class: 'er-warn' }, icon('warn')),
    heading,
    el('p', {}, 'This page talks to the program on this computer, and the program does not answer. '
      + 'What was saved is safe. A change from the last moment may not be.'),
    steps(`Open ${NAME} from your apps, then open the editor from its icon.`,
      'If the program was only busy, this page goes on by itself. After a new start it can\'t: '
      + 'each start gives the editor a new key.'),
    el('div', { class: 'er-retry' }, el('i', { class: 'dot' }), line,
      el('button', { type: 'button', class: 'btn', onClick: () => askAgain() }, 'Try now'))));
  away = { node, line, held, timer: 0, looking: false };
  main.dataset.away = '';
  view.append(node);
  // What is out of sight now can't keep the keyboard. In the rail it stays.
  if (!held?.checkVisibility() || held === document.body) heading.focus();
  lookIn(FIRST_LOOK);
  paint();
}

function lookIn(ms) {
  clearTimeout(away.timer);
  away.line.textContent = `Trying again in ${ms / 1000} seconds`;
  away.timer = setTimeout(askAgain, ms);
}

// Asks for the configuration. Once the program answers, what is not saved goes
// first, and then the page comes back.
async function askAgain() {
  const mine = away;
  if (!mine || mine.looking) return;
  mine.looking = true;
  clearTimeout(mine.timer);
  const read = await api.get('/admin/config').catch(() => null);
  // Signed out or blocked meanwhile.
  if (away !== mine) return;
  if (!misses && saver.unsaved) await saver.retry();
  if (away !== mine) return;
  mine.looking = false;
  if (misses) {
    lookIn(NEXT_LOOK);
    return;
  }
  const had = away.node.contains(document.activeElement) || document.activeElement === document.body;
  const { held } = away;
  away.node.remove();
  away = null;
  delete main.dataset.away;
  if (page?.whileAway) {
    unmount();
    show();
  }
  paint();
  // Back to where the keyboard was, if that is still there.
  if (had) (held?.isConnected && held !== document.body && held.checkVisibility() ? held : title).focus();
  // Another window may have saved meanwhile. What was read before a save of
  // this window is the older one.
  if (read && !saver.unsaved && read.rev > saver.rev) saver.start(read.config, read.rev);
}

// --- The pages ---

function unmount() {
  if (!page) return;
  page.handle.destroy();
  page.screen.remove();
  page = null;
  clear(tools);
}

// Shows the page named in location.hash, and after a "/" one of its parts. A page
// stays as it is between its parts.
function show() {
  let [wanted, part = ''] = location.hash.slice(1).split('/');
  const [id, name, , module, text = ''] = PAGES.find(([key]) => key === wanted) ?? PAGES[0];
  if (!module.PARTS?.includes(part)) part = '';
  const right = part ? `${id}/${part}` : id;
  if (location.hash.slice(1) && location.hash.slice(1) !== right) history.replaceState(null, '', '#' + right);
  if (page?.id === id) {
    page.handle.go?.(part);
    return;
  }
  const held = page?.handle.holds?.();
  unmount();
  for (const link of links) {
    if (link.dataset.page === id) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  title.textContent = name;
  // What the top line says beside the title: a part of a page has its own words,
  // and "" puts back those of the page.
  const describe = (words) => {
    about.textContent = words || text;
    about.hidden = !about.textContent || Boolean(blocked);
  };
  describe('');
  // What stands for a while in the page's place may name the title itself, and ""
  // puts back the name of the page.
  const retitle = (words) => { title.textContent = words || name; };
  if (blocked) {
    view.replaceChildren(notLoaded(blocked, retry, id === 'deck'));
    return;
  }
  const screen = el('div', { class: 'screen' });
  view.append(screen);
  view.scrollTop = 0;
  const { config, save, whenSaved } = saver;
  const handle = module.mount(screen, {
    api, config, save, whenSaved, tools, facts, reload, part, describe, retitle,
  });
  page = { id, handle, screen, whileAway: away !== null };
  if (held && document.activeElement === document.body) title.focus();
}

function build() {
  links = PAGES.map(([id, name, picture]) => el('a', {
    href: `#${id}`,
    'data-page': id,
    title: name,
    draggable: 'false',
  }, icon(picture, 'lg'), el('span', {}, name)));
  title = el('h1', { tabindex: '-1' });
  about = el('span', { class: 'about faint' });
  tools = el('div', { class: 'tools' });
  saved = el('div', { class: 'saved', role: 'status' });
  view = el('section', { class: 'view' });
  heard = el('p', { class: 'er-heard', role: 'status' });
  main = el('div', { class: 'main' },
    el('header', { class: 'top' }, title, about, tools, el('div', { class: 'right' }, saved)),
    view);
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
      main),
    el('p', { class: 'narrow' }, 'Make this window wider to edit.'),
    heard,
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
    const answer = await api.post('/admin/login', { code: link[1] });
    sessionStorage.setItem('deck.token', answer.token);
    // The name of the program's start, which tells a restart from an old sign-in.
    sessionStorage.setItem('deck.start', answer.start ?? '');
    kept = answer.kept ?? '';
  }
  const { config, rev } = await api.get('/admin/config');
  saver.start(config, rev);
  facts = createFacts(api);
  build();
  if (kept) paint();
}

// A file dropped where none is taken would replace the editor in this tab.
for (const type of ['dragover', 'drop']) {
  addEventListener(type, (e) => {
    if (e.defaultPrevented || !e.dataTransfer?.types.includes('Files')) return;
    e.preventDefault();
    if (type === 'dragover') e.dataTransfer.dropEffect = 'none';
  });
}

// The view behind the page that says the program is gone takes no keys.
addEventListener('keydown', (e) => {
  if (away && !away.node.contains(e.target)) e.stopPropagation();
}, true);

// Closing asks only while something is in no file.
addEventListener('beforeunload', (e) => {
  if (saver.unsaved) e.preventDefault();
});

addEventListener('hashchange', () => {
  if (location.hash.startsWith('#c=')) location.reload();
  else if (view && !gone) show();
});

start().catch((err) => loadFailed(err.message));
