// The Settings page.

import { el, clear } from '/s/shared/dom.js';

export function mount(root, { api, config, save }) {
  let alive = true;
  let current = config;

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

  const box = el('div', { class: 'settings stack' },
    el('div', {}, login.row, follow.row, awake.row),
    el('div', { class: 'field' }, el('label', {}, 'Addresses'), addresses),
    el('div', { class: 'field' }, el('label', {}, 'Version'), version),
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
      box.remove();
    },
  };
}
