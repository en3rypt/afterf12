// The Settings page.

import { el, clear } from '/s/shared/dom.js';

const SENT_FOR = 1500; // ms the button says that it has worked
const GIT_POLL = 5000; // ms between two questions about Git and GitHub

const gitHubAsks = (name) => 'The command gh then asks GitHub about the pull request of each session\'s branch, '
  + 'with your own sign-in. GitHub learns the repository, the branch and when you work there. '
  + `Nothing else is sent, and ${name} never sees your sign-in.`;

const keeps = (name) => 'Prompts, answers and which tools ran, never their output. The last 50 entries of '
  + `each session, in memory only, gone when ${name} quits. Only over an encrypted connection.`;
const AT_WORK = 'Before you turn this on for a work computer, check that your company allows it on your phone.';
const NO_READER = 'No phone can read them yet. Allow it on the Phones page.';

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

export function mount(root, { api, config, save }) {
  const name = document.documentElement.dataset.name;
  let alive = true;
  let current = config;
  let armed = false; // "Quit" has been clicked once
  let sentTimer = 0;
  let gitTimer = 0;
  let phones = null; // the paired phones, once they are known

  const check = (label, onChange) => {
    const input = el('input', { type: 'checkbox' });
    input.addEventListener('change', () => onChange(input.checked));
    return { input, row: el('label', { class: 'row' }, input, el('span', {}, label)) };
  };
  const setting = (name) => (on) => {
    current.settings[name] = on;
    save(current);
  };

  const login = check('Start at login', setLogin);
  const follow = check('Follow the front app', setting('followApp'));
  const awake = check('Keep the phone awake', setting('keepAwake'));
  const gitSetting = (name) => (on) => {
    current.settings.git[name] = on;
    save(current);
  };
  const gitShow = check('Show the Git status of sessions\' folders', gitSetting('show'));
  const gitHub = check('Ask GitHub about pull requests', gitSetting('github'));
  const gitState = el('p', { role: 'status' });
  const talk = check('Keep conversations for your phones', setTalk);
  const readers = el('p', { role: 'status' });
  const addresses = el('ul', {});
  const version = el('p', {});
  const error = el('p', { class: 'error', role: 'alert' });
  login.input.disabled = true; // until its state is known
  const answer = el('button', { type: 'button', class: 'btn', onClick: release }, 'Answer at the computer');
  const quit = el('button', { type: 'button', class: 'btn', 'data-danger': true, onClick: quitApp }, `Quit ${name}`);

  const box = el('div', { class: 'settings stack' },
    el('div', {}, login.row, follow.row, awake.row),
    el('div', { class: 'field' },
      el('label', {}, 'Git'),
      el('div', {}, gitShow.row, gitHub.row),
      el('p', { class: 'dim' }, gitHubAsks(name)),
      gitState),
    el('div', { class: 'field' },
      el('label', {}, 'Conversations'),
      el('div', {}, talk.row), // a label right under the field would be dim
      el('p', { class: 'dim' }, keeps(name)),
      el('p', { class: 'dim' }, AT_WORK),
      readers),
    el('div', { class: 'field' }, el('label', {}, 'Addresses'), addresses),
    el('div', { class: 'field' }, el('label', {}, 'Version'), version),
    el('div', { class: 'field' },
      el('label', {}, 'Menu bar'),
      el('p', {}, `If you can't see the icon in the menu bar, there is no room for it. Open ${name} again `
        + 'to get back here, or hold Command and drag the icon to the right to keep it visible.'),
      el('div', { class: 'row' }, answer, quit)),
    error);
  root.append(box);

  function fill() {
    follow.input.checked = current.settings.followApp;
    awake.input.checked = current.settings.keepAwake;
    gitShow.input.checked = current.settings.git.show;
    gitHub.input.checked = current.settings.git.github;
    talk.input.checked = current.settings.talk.keep;
    showReaders();
  }

  // Which phones can read the conversations. Nothing is said while none are kept.
  function showReaders() {
    readers.hidden = !current.settings.talk.keep || !phones;
    if (readers.hidden) return;
    const able = phones.filter((phone) => phone.may.includes('read')).map((phone) => phone.name);
    const line = able.length ? `Phones that can read them: ${able.join(', ')}` : NO_READER;
    if (readers.textContent !== line) readers.textContent = line;
  }

  function setTalk(on) {
    current.settings.talk.keep = on;
    save(current);
    showReaders();
    if (on) loadPhones();
  }

  async function loadPhones() {
    try {
      const list = await api.get('/admin/devices');
      if (!alive) return;
      phones = list;
      showReaders();
    } catch (err) {
      if (alive) error.textContent = err.message;
    }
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

  async function release() {
    error.textContent = '';
    try {
      await api.post('/admin/release');
      if (!alive) return;
      clearTimeout(sentTimer);
      answer.textContent = 'Sent to the computer';
      sentTimer = setTimeout(() => { answer.textContent = 'Answer at the computer'; }, SENT_FOR);
    } catch (err) {
      if (alive) error.textContent = err.message;
    }
  }

  async function quitApp() {
    if (!armed) {
      armed = true;
      quit.textContent = 'Quit now?';
      return;
    }
    quit.disabled = true;
    error.textContent = '';
    try {
      await api.post('/admin/quit');
      // Nothing works any more, so this replaces the page even if it has changed.
      clear(document.getElementById('app'))
        .append(el('p', { class: 'notice' }, `${name} has quit. Open the app to start it again.`));
    } catch (err) {
      if (!alive) return;
      quit.disabled = false;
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

  fill();
  load();
  loadPhones();
  askGit();

  return {
    update(next) {
      current = next;
      fill();
    },
    destroy() {
      alive = false;
      clearTimeout(sentTimer);
      clearTimeout(gitTimer);
      box.remove();
    },
  };
}
