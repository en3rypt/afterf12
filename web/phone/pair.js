// The stored device and the full-page messages.

import { el } from '/s/shared/dom.js';
import { b64uDecode } from '/s/shared/sign.js';

export const store = {
  get(key) {
    try { return localStorage.getItem(key); } catch { return null; }
  },
  set(key, value) {
    try {
      if (value === null) localStorage.removeItem(key);
      else localStorage.setItem(key, value);
    } catch { /* storage is blocked: nothing is remembered */ }
  },
};

export const isIOS = /iPhone|iPad|iPod/.test(navigator.userAgent)
  || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

// Both kinds of private connection are over HTTPS; one is Tailscale.
export const SECURE = location.protocol === 'https:';
export const TAILNET = /\.ts\.net$/.test(location.hostname);

// Opened from its icon, without the browser's bars. Read once: later the page may
// be in full screen, which would hide it.
export const INSTALLED = matchMedia('(display-mode: standalone)').matches || navigator.standalone === true;

// Also said where the file with the pairing can't be had.
export const NETWORK = `Can't reach the computer. Check that ${
  TAILNET ? 'Tailscale is on, on both.' : 'both are on the same Wi-Fi.'}`;

let gate;

// One sentence on a black page; no text takes it away.
export function paint(text) {
  if (!text) {
    gate?.remove();
    gate = null;
    return;
  }
  gate ??= document.body.appendChild(el('div', { class: 'gate', role: 'status' }));
  gate.textContent = text;
}

// The unpaired page offers to type the code. taken gets the device that a typed
// code brings; after "Disconnect" nothing waits for one, and the page starts again.
export const unpaired = (taken = () => history.go(0)) => {
  paint(`Open ${document.documentElement.dataset.name} on your computer and choose Connect a phone.`);
  import('/s/extra/start.js').then((m) => m.offerCode(taken)).catch(() => {});
};

export const strip = () => history.replaceState(history.state, '', location.pathname + location.search);

export function save(device) {
  store.set('deck.device', JSON.stringify(device));
}

// Returns the paired device, {id, key, inst, name}, or null when a message stays
// up. On the unpaired page it waits for a code to be typed.
export async function loadDevice() {
  const [, mode, id, secret] = /^#([dp])=([^.]+)\.(.+)$/.exec(location.hash) ?? [];
  if (mode === 'd') {
    save({ id, key: secret });
    strip();
  } else if (mode === 'p') {
    paint('Connecting to your computer');
    return import('/s/extra/start.js').then((m) => m.pair(id, secret), () => {
      paint(NETWORK);
      return null;
    });
  }
  const device = read();
  try {
    if (device) return { ...device, key: b64uDecode(device.key) };
  } catch { /* a damaged key counts as unpaired */ }
  return new Promise((resolve) => unpaired(resolve));
}

function read() {
  try {
    const device = JSON.parse(store.get('deck.device'));
    return device?.id && device.key ? device : null;
  } catch {
    return null;
  }
}
