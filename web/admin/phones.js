// The Phones page: pair a phone, and the list of paired phones.

import { el, clear } from '/s/shared/dom.js';

const POLL = 1000;
const TICK = 250;

const relative = new Intl.RelativeTimeFormat('en', { numeric: 'always' });

function lastSeen(ms) {
  const s = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  const [size, unit] = s >= 86400 ? [86400, 'day']
    : s >= 3600 ? [3600, 'hour']
      : s >= 60 ? [60, 'minute']
        : [1, 'second'];
  return `Last seen ${relative.format(-Math.floor(s / size), unit)}`;
}

export function mount(root, { api }) {
  let alive = true;
  let asked = 0; // counts codes, so that late answers for an old one are dropped
  let offer = null;
  let pollTimer = 0;
  let tickTimer = 0;

  const qr = el('img', { alt: 'Pairing code', width: 240, height: 240 });
  const address = el('p', { class: 'address fill' });
  const countdown = el('p', { class: 'dim' });
  const code = el('div', { class: 'stack fill', hidden: true }, qr, address, countdown);
  const connected = el('p', {});
  const paired = el('div', { role: 'status', hidden: true },
    connected,
    el('p', {}, `To come back here later, use the menu bar icon or open ${document.documentElement.dataset.name} again.`));
  const again = el('button', { type: 'button', class: 'btn', 'data-main': true, onClick: newCode }, 'Show code');
  const codeError = el('p', { class: 'error', role: 'alert' });
  const list = el('ul', { class: 'list' });
  const listError = el('p', { class: 'error', role: 'alert' });

  const box = el('div', { class: 'phones stack' },
    el('p', { class: 'dim' }, 'The first time, macOS asks whether to accept incoming connections. Choose Allow.'),
    el('p', { class: 'dim' }, 'Use this only on a Wi-Fi network you trust. Commands are sent unencrypted.'),
    again,
    code,
    paired,
    codeError,
    list,
    listError,
  );
  root.append(box);

  function stop() {
    clearTimeout(pollTimer);
    clearInterval(tickTimer);
  }

  async function newCode() {
    const mine = ++asked;
    stop();
    codeError.textContent = '';
    again.disabled = true;
    try {
      const next = await api.post('/admin/pair');
      if (!alive || mine !== asked) return;
      offer = next;
      qr.src = `data:image/svg+xml,${encodeURIComponent(offer.qr)}`;
      delete qr.dataset.expired;
      address.textContent = offer.url;
      countdown.hidden = false;
      code.hidden = false;
      again.textContent = 'New code';
      again.removeAttribute('data-main');
      paired.hidden = true;
      tickTimer = setInterval(tick, TICK);
      tick();
      pollTimer = setTimeout(poll, POLL);
    } catch (err) {
      if (!alive || mine !== asked) return;
      code.hidden = true;
      codeError.textContent = err.message;
    }
    again.disabled = false;
  }

  function expire() {
    clearInterval(tickTimer);
    qr.dataset.expired = '';
    countdown.hidden = true;
  }

  function tick() {
    const left = Math.ceil((offer.expiresAt - Date.now()) / 1000);
    if (left <= 0) {
      expire();
      return;
    }
    countdown.textContent = `Expires in ${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`;
  }

  async function poll() {
    const mine = asked;
    if (!document.hidden) {
      try {
        const { status, device } = await api.get(`/admin/pair?id=${encodeURIComponent(offer.pairId)}`);
        if (!alive || mine !== asked) return;
        codeError.textContent = '';
        if (status === 'paired') {
          stop();
          code.hidden = true;
          connected.textContent = `${device.name} is connected.`;
          paired.hidden = false;
          loadDevices();
          return;
        }
        if (status === 'expired') {
          expire();
          return;
        }
      } catch (err) {
        if (!alive || mine !== asked) return;
        codeError.textContent = err.message;
      }
    }
    pollTimer = setTimeout(poll, POLL);
  }

  function row(device) {
    const path = `/admin/devices/${encodeURIComponent(device.id)}`;
    const error = el('p', { class: 'error', role: 'alert' });
    const name = el('input', { type: 'text', value: device.name, 'aria-label': 'Phone name' });
    name.addEventListener('change', async () => {
      error.textContent = '';
      try {
        await api.patch(path, { name: name.value });
      } catch (err) {
        error.textContent = err.message;
      }
    });
    let armed = false;
    const remove = el('button', { type: 'button', class: 'btn', 'data-danger': true }, 'Remove');
    remove.addEventListener('click', async () => {
      if (!armed) {
        armed = true;
        remove.textContent = 'Remove this phone?';
        return;
      }
      remove.disabled = true;
      error.textContent = '';
      try {
        await api.del(path);
        await loadDevices();
      } catch (err) {
        remove.disabled = false;
        error.textContent = err.message;
      }
    });
    return el('li', {},
      el('div', { class: 'row' },
        name,
        el('span', { class: 'dim' }, device.online ? 'Online' : lastSeen(device.lastSeen)),
        remove),
      error);
  }

  async function loadDevices() {
    try {
      const devices = await api.get('/admin/devices');
      if (!alive) return;
      listError.textContent = '';
      clear(list).append(...devices.map(row));
    } catch (err) {
      if (alive) listError.textContent = err.message;
    }
  }

  loadDevices();

  return {
    update() {},
    destroy() {
      alive = false;
      stop();
      box.remove();
    },
  };
}
