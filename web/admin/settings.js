// The Settings page.

import { el, clear } from '/s/shared/dom.js';

const SENT_FOR = 1500; // ms the button says that it has worked

export function mount(root, { api, config, save }) {
  const name = document.documentElement.dataset.name;
  let alive = true;
  let current = config;
  let armed = false; // "Quit" has been clicked once
  let sentTimer = 0;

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
  const addresses = el('ul', {});
  const version = el('p', {});
  const error = el('p', { class: 'error', role: 'alert' });
  login.input.disabled = true; // until its state is known
  const answer = el('button', { type: 'button', class: 'btn', onClick: release }, 'Answer Claude at the computer');
  const quit = el('button', { type: 'button', class: 'btn', 'data-danger': true, onClick: quitApp }, `Quit ${name}`);

  const box = el('div', { class: 'settings stack' },
    el('div', {}, login.row, follow.row, awake.row),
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
      sentTimer = setTimeout(() => { answer.textContent = 'Answer Claude at the computer'; }, SENT_FOR);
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

  fill();
  load();

  return {
    update(next) {
      current = next;
      fill();
    },
    destroy() {
      alive = false;
      clearTimeout(sentTimer);
      box.remove();
    },
  };
}
