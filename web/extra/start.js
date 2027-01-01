// Pairing, with the code of the picture or a typed one. Loaded when it is needed.

import {
  isIOS, NETWORK, paint, save, strip,
} from '/s/phone/pair.js';
import { utf8 } from '/s/shared/sha256.js';
import { authHeader, b64uDecode, b64uEncode, deriveKey } from '/s/shared/sign.js';

const EXPIRED = 'This code has expired. Click New code on the computer and scan again.';

let taken; // gets the device that a typed code brings

// Offers to type the code, for a phone without a camera, once the page stays: one
// that moved to the computer's name afterwards would lose what was typed.
export async function offerCode(take) {
  taken = take;
  try {
    const first = await ping('', 3000);
    if (await toName(first, '')) return;
  } catch { /* no answer: the page stays */ }
  import('/s/extra/code.js').then((m) => m.offer(document.querySelector('.gate'), typed)).catch(() => {});
}

async function typed(id, secret) {
  const made = await pair(id, secret);
  if (made) taken(made);
  return made;
}

const ping = async (origin, ms) => {
  const res = await fetch(`${origin}/ping`, { cache: 'no-store', signal: AbortSignal.timeout(ms) });
  if (!res.ok) throw new Error('ping');
  return res.json();
};

function deviceName() {
  const ua = navigator.userAgent;
  if (/Android/.test(ua)) return 'Android phone';
  if (/iPhone/.test(ua)) return 'iPhone';
  return isIOS ? 'iPad' : 'Phone';
}

// Goes to the computer's name, which outlives a change of its address, if the
// page is not on it yet. true: the page is on its way.
async function toName({ local, inst }, hash) {
  if (!local || location.hostname.toLowerCase() === local.toLowerCase()) return false;
  const origin = `${location.protocol}//${local}:${location.port}`;
  try {
    // The name must answer twice in a row, else stay on the IP.
    if ((await ping(origin, 1500)).inst === inst && (await ping(origin, 1500)).inst === inst) {
      location.replace(`${origin}/${hash}`);
      return true;
    }
  } catch { /* no answer on the name */ }
  return false;
}

export async function pair(pairId, secret) {
  paint('Connecting to your computer');
  let failure = NETWORK;
  try {
    const first = await ping('', 10000);
    const { local } = first;
    const offset = first.now - Date.now();
    if (local) paint(`Connecting to ${local.replace(/\.local$/, '')}`);
    // A typed code is in no hash and would be lost by a move; the name was asked before.
    if (location.hash && await toName(first, location.hash)) return null;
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
