// The Settings view.

import { el, clear } from '/s/shared/dom.js';
import { cannot, card, note, option, toggle } from './parts.js';
import { questioned } from './own.js';

const GIT_POLL = 5000; // ms between two questions about Git and GitHub
const INPUT_POLL = 5000; // ms between two looks at whether macOS allows keys by now

const gitHubAsks = (name) => 'The command gh then asks GitHub about the pull request of each session\'s branch, '
  + 'with your own sign-in. GitHub learns the repository, the branch and when you work there. '
  + `Nothing else is sent, and ${name} never sees your sign-in.`;

// The part "Keyboard".
const TYPE_AND_PRESS = 'Let keys type and press shortcuts';
const canPress = (name) => `${name} can then press keys in any app of this Mac, and only the shortcuts and texts `
  + 'that you write here. macOS asks for its permission as well. On a work computer, ask your company first.';
const asApp = (name) => `Open ${name} as an app for this, not from a terminal.`;
const NOT_ALLOWED = 'macOS doesn\'t allow it yet.';
const orAdd = (name, pane) => `Or add ${name} in System Settings, Privacy & Security, ${pane}.`;
const justAllowed = (name) => `If you have just allowed it, quit ${name} and open it again. If it is listed and `
  + 'switched on, remove it there and add it again: a new version counts as another program.';
const QUITTING = 'Phones lose the deck until you open it again. Agents ask at the computer.';
const ALLOWED = 'On.';
const untilNext = (name) => `On. This lasts until the next version of ${name}. Then remove it in System Settings `
  + 'and add it again.';

// What to say when GitHub can't be asked, or isn't yet.
const GIT_STATES = {
  missing: 'The command gh isn\'t installed.',
  signedout: 'gh isn\'t signed in. In a terminal, run: gh auth login',
  failed: 'GitHub couldn\'t be asked. It is tried again by itself.',
  waiting: 'Nothing asked yet. It starts when a phone is connected.',
};

export function ago(ms) {
  const s = (Date.now() - ms) / 1000;
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  return `${Math.floor(s / 86400)} d ago`;
}

// The state line. Nothing is said while GitHub is off.
function gitLine({ git, github, at }) {
  if (!git) return 'Git wasn\'t found on this computer.';
  if (github === 'ok') return `Last answer from GitHub: ${ago(at)}`;
  return GIT_STATES[github] ?? '';
}

// Why the program has not quit, where no question was open to say it. Kept
// outside mount, so that it is said even if the page was left meanwhile.
let quitFailure = '';
let sayQuit = null; // shows it, while the page is on screen

export function mount(root, { api, config, save, whenSaved }) {
  const name = document.documentElement.dataset.name;
  let alive = true;
  let current = config;
  let gitTimer = 0;
  let input = null; // what the Mac last said about sending keys
  let inputTimer = 0;
  let inputAsked = 0; // counts readings, so that an older answer changes nothing
  let inputTaken = 0; // the newest reading that has been answered
  let asking = false; // "Ask macOS" is under way

  // A switch with its name, and under it what it means.
  const check = (label, onChange, id, ...about) => {
    const input = toggle();
    input.addEventListener('change', () => onChange(input.checked));
    return { input, row: option(id, input, label, ...about.map((text) => el('p', {}, text))) };
  };
  const setting = (name) => (on) => {
    current.settings[name] = on;
    save(current);
  };

  const login = check('Start at login', setLogin, 'set-login');
  const follow = check('Follow the front app', setting('followApp'), 'set-follow');
  const awake = check('Keep the phone awake', setting('keepAwake'), 'set-awake');
  const gitSetting = (name) => (on) => {
    current.settings.git[name] = on;
    save(current);
  };
  const gitShow = check('Show the Git status of sessions\' folders', gitSetting('show'), 'set-git');
  const gitHub = check('Ask GitHub about pull requests', gitSetting('github'), 'set-github', gitHubAsks(name));
  const gitState = el('p', { role: 'status' });
  const typing = check(TYPE_AND_PRESS, setTyping, 'set-typing', canPress(name));
  const inputState = el('p', { role: 'status' });
  const askRow = el('div', { class: 'row' },
    el('button', { type: 'button', class: 'btn', onClick: askMac }, 'Ask macOS'));
  const addIt = el('p', {});
  const again = el('p', {}, justAllowed(name));
  const inputError = el('p', { class: 'error', role: 'alert' });
  const addresses = el('ul', {});
  const version = el('p', {});
  const error = el('p', { class: 'error', role: 'alert' });
  login.input.disabled = true; // until its state is known
  const [quit, quitAsked] = questioned(
    el('button', { type: 'button', class: 'btn', 'data-danger': true }, `Quit ${name}`),
    () => ({
      title: `Quit ${name}?`,
      text: QUITTING,
      stay: 'Keep it running',
      go: 'Quit',
      onGo: async () => {
        const question = quitAsked.firstChild; // the one that was answered
        quitFailure = '';
        sayQuit?.();
        try {
          await api.post('/admin/quit');
        } catch (err) {
          if (question?.isConnected) throw err; // it says it
          quitFailure = err.message;
          sayQuit?.();
          return;
        }
        const notice = el('p', { class: 'notice', tabindex: '-1' },
          `${name} has quit. Open the app to start it again.`);
        // Nothing works any more, so this replaces the page even if it has changed.
        clear(document.getElementById('app')).append(notice);
        notice.focus();
      },
    }),
  );

  const quitFailed = el('div');
  const showQuit = () => quitFailed.replaceChildren(...(quitFailure
    ? [cannot({ kind: 'bad', title: `${name} has not quit`, text: quitFailure })] : []));

  // This line is for the first card. Every other card has its own.
  const box = el('div', { class: 'page settings' },
    error,
    el('div', { class: 'set-columns' },
      el('div', { class: 'column' },
        card('This computer', {},
          login.row,
          follow.row,
          awake.row,
          el('h3', {}, 'Addresses'),
          addresses),
        card('Git', {}, gitShow.row, gitHub.row, gitState),
        note('', 'Conversations and waiting requests are under ', el('a', { href: '#agents' }, 'Agents'), ' now.')),
      el('div', { class: 'column' },
        card('Keyboard', {}, typing.row, inputState, askRow, addIt, again, inputError),
        card('Menu bar', {},
          el('p', {}, `If you can't see the icon in the menu bar, there is no room for it. Open ${name} again `
            + 'to get back here, or hold Command and drag the icon to the right to keep it visible.'),
          el('div', { class: 'row' }, quit),
          quitAsked,
          quitFailed),
        card('Version', {}, version))));
  root.append(box);

  function fill() {
    follow.input.checked = current.settings.followApp;
    awake.input.checked = current.settings.keepAwake;
    gitShow.input.checked = current.settings.git.show;
    gitHub.input.checked = current.settings.git.github;
    showInput();
  }

  // macOS may allow it at any time, so it is looked at again while it doesn't.
  const waitsForMac = () => current.settings.input.on && !input?.allowed && !document.hidden;

  // Nothing is said while the box is unticked, or before the first answer.
  function showInput() {
    const known = current.settings.input.on && input;
    let line = '';
    if (known && !input.app) line = asApp(name);
    else if (known && !input.allowed) line = NOT_ALLOWED;
    else if (known) line = input.stable ? ALLOWED : untilNext(name);
    typing.input.checked = current.settings.input.on;
    // Written only when it changes, so that it isn't read out again.
    if (inputState.textContent !== line) inputState.textContent = line;
    inputState.hidden = !line;
    const waiting = line === NOT_ALLOWED;
    askRow.hidden = !waiting;
    addIt.hidden = !waiting;
    addIt.textContent = waiting ? orAdd(name, input.pane) : '';
    again.hidden = !(waiting && input.asked);
    arrange();
  }

  // Reads again in a while. Not while a reading is under way: the next one
  // follows its answer.
  function arrange() {
    if (!alive || !waitsForMac() || inputAsked !== inputTaken) {
      clearTimeout(inputTimer);
      inputTimer = 0;
    } else if (!inputTimer) {
      inputTimer = setTimeout(readInput, INPUT_POLL);
    }
  }

  // Only reads: nothing here asks macOS for anything.
  async function readInput() {
    clearTimeout(inputTimer);
    inputTimer = 0;
    const mine = ++inputAsked;
    let next = null;
    try {
      next = await api.get('/admin/input');
    } catch { /* what is shown stays until the next answer */ }
    if (!alive || mine <= inputTaken) return;
    inputTaken = mine;
    if (next) input = next;
    showInput();
  }

  function setTyping(on) {
    current.settings.input.on = on;
    inputError.textContent = '';
    save(current);
    showInput();
    if (on) readInput();
  }

  // The only thing in the editor that asks macOS, and only on this click.
  async function askMac(e) {
    if (asking || e.detail > 1) return;
    asking = true;
    inputError.textContent = '';
    try {
      await whenSaved(); // the Mac asks only once it has the switch
    } catch {
      asking = false;
      return; // the top line says why
    }
    try {
      const next = await api.post('/admin/input/ask');
      if (!alive) return;
      inputTaken = ++inputAsked; // a reading that is older than this answer is dropped
      input = next;
      showInput();
    } catch (err) {
      if (alive) inputError.textContent = err.message;
    }
    asking = false;
  }

  function seen() {
    if (waitsForMac()) readInput();
    else arrange();
  }

  function showSystem(system) {
    login.input.checked = system.login;
    login.input.disabled = false;
    clear(addresses).append(...system.addresses.map((address) => el('li', {}, address)));
    version.textContent = system.version;
  }

  async function setLogin(on) {
    error.textContent = '';
    login.input.disabled = true;
    try {
      const system = await api.put('/admin/system', { login: on });
      if (alive) showSystem(system);
    } catch (err) {
      if (!alive) return;
      login.input.checked = !on;
      login.input.disabled = false;
      error.textContent = err.message;
    }
  }

  async function load() {
    try {
      const system = await api.get('/admin/system');
      if (alive) showSystem(system);
    } catch (err) {
      if (alive) error.textContent = err.message;
    }
  }

  // Asked again and again, because the answer comes when the Mac gets to it.
  async function askGit() {
    try {
      const line = gitLine(await api.get('/admin/git'));
      // Left alone while it is the same, so that it is not announced again.
      if (alive && gitState.textContent !== line) gitState.textContent = line;
    } catch { /* the line stays until the next answer */ }
    if (alive) gitTimer = setTimeout(askGit, GIT_POLL);
  }

  document.addEventListener('visibilitychange', seen);
  sayQuit = showQuit;
  showQuit();
  fill();
  load();
  askGit();
  if (waitsForMac()) readInput();

  return {
    update(next) {
      current = next;
      fill();
    },
    destroy() {
      alive = false;
      sayQuit = null;
      if (quitFailed.childElementCount) quitFailure = ''; // it has been said
      clearTimeout(gitTimer);
      clearTimeout(inputTimer);
      document.removeEventListener('visibilitychange', seen);
      box.remove();
    },
  };
}
