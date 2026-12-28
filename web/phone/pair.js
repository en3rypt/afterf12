// Pairing, the stored device and the full-page messages.

import { el } from '/s/shared/dom.js';
import { utf8 } from '/s/shared/sha256.js';
import { authHeader, b64uDecode, b64uEncode, deriveKey } from '/s/shared/sign.js';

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

const NETWORK = `Can't reach the computer. Check that ${
  TAILNET ? 'Tailscale is on, on both.' : 'both are on the same Wi-Fi.'}`;
const EXPIRED = 'This code has expired. Click New code on the computer and scan again.';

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

export const unpaired = () => paint(
  `Open ${document.documentElement.dataset.name} on your computer and choose Connect a phone.`);

const ping = async (origin, ms) => {
  const res = await fetch(`${origin}/ping`, { cache: 'no-store', signal: AbortSignal.timeout(ms) });
  if (!res.ok) throw new Error('ping');
  return res.json();
};

const strip = () => history.replaceState(history.state, '', location.pathname + location.search);

function save(device) {
  store.set('deck.device', JSON.stringify(device));
}

function deviceName() {
  const ua = navigator.userAgent;
  if (/Android/.test(ua)) return 'Android phone';
  if (/iPhone/.test(ua)) return 'iPhone';
  return isIOS ? 'iPad' : 'Phone';
}

// Returns the paired device, {id, key, inst, name}, or null when a message stays up.
export async function loadDevice() {
  const [, mode, id, secret] = /^#([dp])=([^.]+)\.(.+)$/.exec(location.hash) ?? [];
  if (mode === 'd') {
    save({ id, key: secret });
    strip();
  } else if (mode === 'p') {
    return pair(id, secret);
  }
  const device = read();
  try {
    if (device) return { ...device, key: b64uDecode(device.key) };
  } catch { /* a damaged key counts as unpaired */ }
  unpaired();
  return null;
}

function read() {
  try {
    const device = JSON.parse(store.get('deck.device'));
    return device?.id && device.key ? device : null;
  } catch {
    return null;
  }
}

async function pair(pairId, secret) {
  paint('Connecting to your computer');
  let failure = NETWORK;
  try {
    const first = await ping('', 10000);
    const { local, inst } = first;
    const offset = first.now - Date.now();
    if (local) paint(`Connecting to ${local.replace(/\.local$/, '')}`);
    if (local && location.hostname.toLowerCase() !== local.toLowerCase()) {
      const origin = `${location.protocol}//${local}:${location.port}`;
      try {
        // The name must answer twice in a row, else stay on the IP.
        if ((await ping(origin, 1500)).inst === inst && (await ping(origin, 1500)).inst === inst) {
          location.replace(`${origin}/${location.hash}`);
          return null;
        }
      } catch { /* no answer on the name */ }
    }
    const S = b64uDecode(secret);
    const body = JSON.stringify({ pairId, name: deviceName() });
    const res = await fetch('/api/pair', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Deck-Auth': authHeader({ id: pairId, key: S }, 'POST', '/api/pair', body, Date.now() + offset),
      },
      body: utf8(body),
      signal: AbortSignal.timeout(10000),
    });
    if (res.status < 500) failure = EXPIRED;
    if (!res.ok) throw new Error('pair');
    const made = await res.json();
    const key = deriveKey(S, made.deviceId);
    const device = { id: made.deviceId, key: b64uEncode(key), inst: made.inst, name: made.name };
    save(device);
    strip();
    paint();
    return { ...device, key };
  } catch {
    paint(failure);
    return null;
  }
}
