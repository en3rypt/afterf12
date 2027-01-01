// The Settings view.

import { el, clear } from '/s/shared/dom.js';
import { ask, cannot, card, note, option, said, toggle } from './parts.js';
import { questioned } from './own.js';

const GIT_POLL = 5000; // ms between two questions about Git and GitHub
const INPUT_POLL = 5000; // ms between two looks at whether macOS allows keys by now

const gitHubAsks = (name) => 'The command gh then asks GitHub about the pull request of each session\'s branch, '
  + 'with your own sign-in. GitHub learns the repository, the branch and when you work there. '
  + `Nothing else is sent, and ${name} never sees your sign-in.`;

// The three ways of the row "Clock".
const CLOCKS = [['', 'As the phone'], ['12', '12-hour'], ['24', '24-hour']];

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

// The card "Backup".
const HOLDS = 'Your deck, macros, styles and settings in one file. Paired phones are not part of it.';
const PRIVATE = 'It holds your commands and stored texts as you wrote them. Keep it where only you can read it.';
const KEPT_DAYS = 'What was changed is kept for 30 days, on this computer only. That includes what you have '
  + 'deleted since.';
const ASIDE = 'Everything that can start something arrives switched off, as with a template. '
  + 'Your own settings stay.';
const MAX_BACKUP = 4 * 1024 * 1024; // bytes; the program takes no larger file
const TOO_LARGE = 'This file is too large for a backup.';
const NOT_ONE = 'This isn\'t a backup.';
// What the program could not do when starting again, and what shows it while the
// page is on screen. Kept outside mount, so that it is said even if the page was
// left meanwhile.
let resetLeft = '';
let sayReset = null;

const time = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' });
const thisYear = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long' });
const anyYear = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', year: 'numeric' });
const dayOf = (ms) => (new Date(ms).getFullYear() === new Date().getFullYear() ? thisYear : anyYear).format(ms);
const isToday = (ms) => new Date(ms).toDateString() === new Date().toDateString();
// The time of a change; its day as well, if that was not today.
const timeOf = (ms) => (isToday(ms) ? time.format(ms) : `${time.format(ms)} on ${dayOf(ms)}`);

const many = (n, what) => `${n} ${what}${n === 1 ? '' : 's'}`;
// "a, b and c"
const joined = (list) => (list.length < 2 ? list.join('')
  : `${list.slice(0, -1).join(', ')} and ${list.at(-1)}`);

// What starting again removes, with numbers and names. phones is null if the
// list couldn't be read.
function removedByReset({ profiles, macros, prompts, reasons }, phones) {
  const pages = profiles.flatMap((profile) => profile.pages);
  const keys = pages.reduce((n, page) => n + (page.keys?.length ?? 0), 0);
  const lines = [`Your deck: ${many(pages.length, 'page')} and ${many(keys, 'key')}`];
  const stored = [[macros, 'macro'], [prompts, 'stored prompt'], [reasons, 'reason']]
    .filter(([list]) => list?.length).map(([list, what]) => many(list.length, what));
  if (stored.length) lines.push(joined(stored));
  if (!phones) lines.push('Every paired phone');
  else if (phones.length) {
    const names = phones.slice(0, 4).map((phone) => phone.name);
    if (phones.length > names.length) names.push(`${phones.length - names.length} more`);
    lines.push(`${many(phones.length, 'paired phone')}: ${joined(names)}`);
  }
  return lines;
}

// Saving the deck in a file, restoring it, the way back and starting again.
// reload has the shell load the configuration anew.
function backupCard({ api, name, whenSaved, reload }) {
  let alive = true;
  let open = null; // the place of the question or the refusal on screen
  let asked = 0; // counts what was asked for, so that a late answer shows nothing
  let historyAsked = 0;
  let loading = false; // the configuration is loaded anew

  const button = (text, onClick, attrs) => el('button', { type: 'button', class: 'btn', onClick, ...attrs }, text);

  // A row and, in its place, the question about what its button does.
  const item = (about, control) => {
    const row = el('div', { class: 'opt' }, el('div', { class: 'grow' }, about), control);
    const place = el('div', { class: 'ask-place' });
    return { node: el('div', { class: 'sv-item' }, row, place), row, place, control };
  };

  const error = el('p', { class: 'error', role: 'alert' });
  const done = said(); // what a change of this card came to
  const chooser = el('input', { type: 'file', accept: '.json,application/json', hidden: true });
  const saveButton = button('Save a backup', async () => {
    done.hush();
    error.textContent = '';
    try {
      await saveFile();
    } catch (err) {
      if (alive) error.textContent = err.message;
    }
  });
  const restoreButton = button('Restore from a file', () => {
    chooser.value = ''; // the same file may be chosen again
    chooser.click();
  });
  // What is said about a chosen file.
  const file = { place: el('div', { class: 'sv-under' }), control: restoreButton, refused: refuse };

  const since = el('p', {});
  const back = item([el('b', {}, 'The state before your last change'), since],
    button('Go back to it', () => question(back, askBack)));
  const forget = item(el('p', {}, KEPT_DAYS),
    button('Delete the history', () => question(forget, askForget), { 'data-danger': true }));
  const reset = item([el('b', {}, 'Start again'),
    el('p', {}, 'Removes your deck, macros and settings, and every paired phone.')],
  button('Reset', () => question(reset, askReset), { 'data-danger': true }));
  const resetSaid = el('div', { class: 'sv-said', role: 'status' });
  back.node.hidden = true; // until it is known that there is a way back
  forget.control.hidden = true;

  const node = card('Backup', {},
    el('p', {}, HOLDS),
    el('p', {}, PRIVATE),
    el('div', { class: 'row sv-buttons' }, saveButton, restoreButton, chooser),
    error,
    done.node,
    file.place,
    el('div', { class: 'sv-ruled' }, back.node, forget.node, reset.node),
    resetSaid);

  const showReset = () => resetSaid.replaceChildren(...(resetLeft ? [note('warn', el('p', {}, resetLeft))] : []));

  // at: when the last change was made, or 0 if there is no way back.
  function showHistory(at, kept) {
    back.node.hidden = !at;
    if (at) since.textContent = `Kept by itself. From ${timeOf(at)}${isToday(at) ? ' today' : ''}.`;
    forget.control.hidden = !kept;
  }

  async function readHistory() {
    const mine = ++historyAsked;
    try {
      const { previous, entries } = await api.get('/admin/history');
      if (alive && mine === historyAsked) showHistory(previous?.at, entries.length > 0);
    } catch (err) {
      if (alive && mine === historyAsked) error.textContent = err.message;
    }
  }

  // Takes away the question or the refusal.
  function close() {
    asked++;
    if (!open) return;
    open.place.replaceChildren();
    if (open.row) open.row.hidden = false;
    open = null;
  }

  // Asks in the place of at, once what the question says has been read. read
  // gives the question, or nothing if there is nothing left to ask.
  async function question(at, read) {
    close();
    done.hush();
    error.textContent = '';
    const mine = asked;
    let props;
    try {
      await whenSaved(); // what is said must hold for what is saved
    } catch (err) {
      if (alive && mine === asked) error.textContent = err.message;
      return;
    }
    try {
      props = await read();
    } catch (err) {
      if (!alive || mine !== asked) return;
      if (at.refused && err.code === 'invalid') at.refused(err.message);
      else error.textContent = err.message;
      return;
    }
    if (!alive || mine !== asked) return;
    if (!props) {
      if (!at.control.getClientRects().length) saveButton.focus();
      return;
    }
    const { also = [], ...rest } = props;
    const asks = ask({
      ...rest,
      onStay: () => {
        close();
        at.control.focus();
      },
    });
    if (at.row) at.row.hidden = true;
    at.place.replaceChildren(asks, ...also);
    open = at;
  }

  // Makes the change, then has the shell load the configuration anew and says
  // words. A change that fails stands in the question.
  async function anew(change, words) {
    await change();
    loading = true;
    // The change is made. If it can't be read, the next save says that the
    // configuration is another one by now.
    const unread = await reload().then(() => '', (err) => err.message);
    loading = false;
    if (!alive) return;
    close();
    error.textContent = unread;
    readHistory();
    [...node.querySelectorAll('button')].find((each) => each.getClientRects().length > 0)?.focus();
    if (words) done.say(words);
  }

  async function saveFile() {
    await whenSaved(); // the file holds what is saved
    const backup = await api.get('/admin/backup');
    const url = URL.createObjectURL(new Blob([backup.text], { type: 'application/json' }));
    el('a', { href: url, download: backup.name }).click();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
  }

  function refuse(message) {
    const other = button('Choose another file', () => restoreButton.click());
    file.place.replaceChildren(
      cannot({ kind: 'bad', title: 'This file can\'t be used', text: `${message} Nothing was changed.`, acts: other }),
      el('p', { class: 'hint' }, `A file is also refused when it is not a backup of ${name}, when it is damaged, `
        + 'or when it is larger than a backup can be.'));
    open = file;
    other.focus();
  }

  async function readFile(chosen) {
    if (chosen.size > MAX_BACKUP) throw { code: 'invalid', message: TOO_LARGE };
    // The text goes to the program as it is, so bytes that are no text do not pass.
    let text;
    try {
      text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(await chosen.arrayBuffer());
    } catch {
      throw { code: 'invalid', message: NOT_ONE };
    }
    // The revision first: what another window saves after this is not overwritten.
    const { rev } = await api.get('/admin/config');
    const { at, own, changes, off } = await api.post('/admin/backup/read', { text });
    return {
      title: 'Restore from this file?',
      text: `${chosen.name}, saved on ${dayOf(at)}${own ? ' on this computer' : ''}.`,
      lost: changes?.length ? [`What you changed since then: ${joined(changes)}`] : [],
      kept: ['Your paired phones stay paired', 'The state as it is now is kept, so you can go back to it.'],
      stay: 'Cancel',
      go: 'Restore',
      onGo: () => anew(() => api.post('/admin/backup/restore', { text, rev }), 'Restored from the file.'),
      also: own ? [] : [note('warn',
        el('b', {}, `This file was not made by this copy of ${name}.`),
        el('p', {}, ASIDE),
        off > 0 && el('p', {}, `${many(off, 'thing')} will be switched off`))],
    };
  }

  async function askBack() {
    const { rev } = await api.get('/admin/config');
    const { previous, entries } = await api.get('/admin/history');
    historyAsked++; // an older answer changes nothing
    showHistory(previous?.at, entries.length > 0);
    if (!previous) return null;
    return {
      title: 'Go back one change?',
      lost: [`The change of ${timeOf(previous.at)}: ${joined(previous.what ?? [])}`],
      kept: ['Everything else stays as it is'],
      stay: 'Keep it',
      go: 'Go back',
      onGo: () => anew(() => api.post('/admin/history/back', { rev }), 'Went back one change.'),
    };
  }

  const askForget = () => ({
    title: 'Delete the history?',
    lost: ['The states of the last 30 days', 'Going back one change'],
    stay: 'Keep it',
    go: 'Delete',
    onGo: () => anew(() => api.del('/admin/history'), 'The history is deleted.'),
  });

  async function askReset() {
    const { rev, config } = await api.get('/admin/config');
    const phones = await api.get('/admin/devices').catch(() => null);
    return {
      title: 'Start again?',
      text: 'This can\'t be taken back.',
      lost: removedByReset(config, phones),
      kept: ['A backup file, if you save one first'],
      stay: 'Keep everything',
      other: { label: 'Save a backup first', run: saveFile },
      go: 'Reset',
      onGo: async () => {
        await anew(async () => {
          const { message } = await api.post('/admin/reset', { rev });
          resetLeft = message;
          sayReset?.();
        });
        // Where something was left, that is what is said.
        if (alive && !resetLeft) done.say('Started again.');
      },
    };
  }

  chooser.addEventListener('change', () => {
    const [chosen] = chooser.files;
    if (chosen) question(file, () => readFile(chosen));
  });
  sayReset = showReset;
  showReset();

  return {
    node,
    read: readHistory,
    // A setting of this page was changed: what a question says may hold no more,
    // and the last change is this one.
    changed() {
      close();
      done.hush();
      historyAsked++;
      showHistory(Date.now(), true);
    },
    // The configuration was loaded anew.
    refresh() {
      if (loading) return; // anew does it
      close();
      readHistory();
    },
    destroy() {
      alive = false;
      sayReset = null;
      if (resetSaid.childElementCount) resetLeft = ''; // it has been said
    },
  };
}

// Why the program has not quit, where no question was open to say it. Kept
// outside mount, so that it is said even if the page was left meanwhile.
let quitFailure = '';
let sayQuit = null; // shows it, while the page is on screen

export function mount(root, { api, config, save, whenSaved, reload }) {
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
  const backup = backupCard({ api, name, whenSaved, reload });
  const store = () => {
    save(current);
    backup.changed();
  };
  const setting = (name) => (on) => {
    current.settings[name] = on;
    store();
  };

  const login = check('Start at login', setLogin, 'set-login');
  const follow = check('Follow the front app', setting('followApp'), 'set-follow');
  const awake = check('Keep the phone awake', setting('keepAwake'), 'set-awake');
  // How every time on the deck is written. '' is as the phone has it.
  const clocks = CLOCKS.map(([value, text]) => el('button', {
    type: 'button',
    'data-clock': value,
    onClick: () => {
      if ((current.settings.clock ?? '') === value) return;
      current.settings.clock = value;
      fill();
      store();
    },
  }, text));
  const clockRow = el('div', { class: 'opt' },
    el('div', { class: 'grow' }, el('label', { id: 'set-clock', class: 'set-clock' }, 'Clock'),
      el('p', {}, 'For every time the deck shows.')),
    el('div', { class: 'seg', role: 'group', 'aria-labelledby': 'set-clock' }, clocks));
  const gitSetting = (name) => (on) => {
    current.settings.git[name] = on;
    store();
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
          clockRow,
          el('h3', {}, 'Addresses'),
          addresses),
        card('Git', {}, gitShow.row, gitHub.row, gitState),
        note('', 'Conversations and waiting requests are under ', el('a', { href: '#agents' }, 'Agents'), ' now.')),
      el('div', { class: 'column' },
        card('Keyboard', {}, typing.row, inputState, askRow, addIt, again, inputError),
        backup.node,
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
    for (const button of clocks) {
      button.setAttribute('aria-pressed', String(button.dataset.clock === (current.settings.clock ?? '')));
    }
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
    store();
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
  backup.read();

  return {
    update(next) {
      current = next;
      fill();
      backup.refresh();
    },
    destroy() {
      alive = false;
      sayQuit = null;
      if (quitFailed.childElementCount) quitFailure = ''; // it has been said
      clearTimeout(gitTimer);
      clearTimeout(inputTimer);
      document.removeEventListener('visibilitychange', seen);
      backup.destroy();
      box.remove();
    },
  };
}
