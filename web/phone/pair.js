// The stored device, and the ways into a pairing.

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

// One sentence on the ground, for when nothing could be loaded; no text takes it away.
export function paint(text) {
  if (!text) {
    gate?.remove();
    gate = null;
    return;
  }
  gate ??= document.body.appendChild(el('div', { class: 'gate', role: 'status' }));
  gate.textContent = text;
}

// Loads the page anew, and with it the deck of the pairing that is stored.
export const again = () => history.go(0);

// The way in, for a phone that is not paired. how: 'new', 'removed' (the computer removed it), 'left' (after
// "Disconnect") or 'again' ("Pair again": the pairing that is there stays until a new one succeeds). taken gets the
// device that a typed code brings; where nobody waits for one, the page starts again. With 'again' the caller is told
// if the page of the code can't be had: its own page is still there, and says so.
export function openStart(how, taken = again) {
  const opened = import('/s/extra/start.js').then((m) => m.start(how, taken));
  if (how === 'again') return opened;
  return opened.catch(() => {
    paint(`Open ${document.documentElement.dataset.name} on your computer and choose Connect a phone.`);
  });
}

export const strip = () => history.replaceState(history.state, '', location.pathname + location.search);

// A code of the picture may come to a page that is open already, as in a tab that a camera uses again: only what follows
// the # changes then. The page is loaded anew, which reads it and takes it out.
addEventListener('hashchange', () => { if (location.hash.startsWith('#p=')) location.reload(); });

const keep = (device) => store.set('deck.device', JSON.stringify(device));

// Stores what a pairing brought, and notes for this visit that it is new: the deck shows the first minute.
export function save(device) {
  keep(device);
  try { sessionStorage.setItem('deck.new', '1'); } catch { /* storage is blocked: no first minute */ }
}

// Returns the paired device, {id, key, inst, name}, or null when a page of the way in stays up. On the unpaired page
// it waits for a code to be typed.
export async function loadDevice() {
  const { hash } = location;
  const [, mode, id, secret] = /^#([dp])=([^.]+)\.(.+)$/.exec(hash) ?? [];
  // What the address brought is a secret. It is taken out as soon as it is read, whatever becomes of it: the entry of
  // the history is replaced, so that no Back or Forward brings it back.
  if (mode) strip();
  if (mode === 'd') {
    // The icon of an iPhone opens with it every time. A pairing that was made since, in the app of the icon, is not
    // undone by it.
    if (!stored()) keep({ id, key: secret });
  } else if (mode === 'p') {
    paint('Connecting to your computer');
    return import('/s/extra/start.js').then((m) => m.pair(id, secret, hash), () => {
      paint(NETWORK);
      return null;
    });
  }
  const device = stored();
  try {
    if (device) return { ...device, key: b64uDecode(device.key) };
  } catch { /* a damaged key counts as unpaired */ }
  return new Promise((resolve) => openStart('new', resolve));
}

// The pairing as it is stored, or null.
export function stored() {
  try {
    const device = JSON.parse(store.get('deck.device'));
    return device?.id && device.key ? device : null;
  } catch {
    return null;
  }
}
