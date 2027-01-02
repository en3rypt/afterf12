// The way in: a phone that is not paired, pairing with the code of the picture or a typed one, and why it failed.
// Loaded when it is needed. Its pages lie on a layer of their own, over whatever is there.

import {
  button, named, note, outcome, page, panel, reading, ready, steps,
} from '/s/extra/frame.js';
import {
  again, isIOS, NETWORK, paint, save, SECURE, store, stored, strip, TAILNET,
} from '/s/phone/pair.js';
import { el, newId } from '/s/shared/dom.js';
import { watchForm } from '/s/shared/form.js';
import { utf8 } from '/s/shared/sha256.js';
import { authHeader, b64uDecode, b64uEncode, deriveKey } from '/s/shared/sign.js';
import { mark, symbol } from '/s/shared/symbols.js';

const SLOW = 5000; // ms of pairing after which the page says that it takes long
const product = document.documentElement.dataset.name;

const styled = Promise.all([ready, new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/start.css', onLoad: settle, onError: settle,
  }));
})]);

const typing = () => import('/s/extra/code.js');

let taken = again; // gets the device that a typed code brings
let from = 'new'; // how the way in was come to
let form; // the field of the code: it keeps what was typed
let stage; // what is on the screen: {node, box, under, view, parts, timer}
let dress; // writes the form of the window on a layer

// ---- The layer, and the pages on it ----

function layer() {
  const box = el('div', { class: 'full' });
  const node = el('div', { class: 'layer dk whole', 'data-plain': true }, box);
  node.toggleAttribute('data-far', store.get('deck.far') === '1');
  // A deck under it takes no touch and is not read out.
  const under = ['app', 'layers'].map((id) => document.getElementById(id)).filter((one) => one && !one.inert);
  for (const one of under) one.inert = true;
  document.body.append(node);
  dress ??= watchForm();
  dress(node);
  return {
    node, box, under, parts: [],
  };
}

function clear() {
  clearTimeout(stage.timer);
  for (const part of stage.parts.splice(0)) part.destroy();
  stage.view?.destroy();
}

// The pairing is made: the way in is gone.
function close() {
  if (!stage) return;
  clear();
  for (const one of stage.under) one.inert = false;
  stage.node.remove();
  stage = undefined;
}

// A text that is read, which says how much of it is left. It goes with its page.
function part(...kids) {
  const made = reading('step', {}, ...kids);
  stage.parts.push(made);
  return made;
}

function logo() {
  const ns = 'http://www.w3.org/2000/svg';
  const drawn = (tag, attrs) => {
    const node = document.createElementNS(ns, tag);
    for (const [name, value] of Object.entries(attrs)) node.setAttribute(name, value);
    return node;
  };
  const svg = drawn('svg', {
    class: 'fr-logo', viewBox: '0 0 256 256', role: 'img', 'aria-label': `${product} logo`,
  });
  svg.append(drawn('path', {
    d: 'M58 44H136Q146 44 146 54V82Q146 92 136 92H92V112H152Q162 112 162 122V150Q162 160 152 160H92V218Q92 228 82 228H50Q40 228 40 218V62Q40 44 58 44Z',
  }), drawn('rect', {
    x: '166', y: '28', width: '50', height: '50', rx: '10', transform: 'rotate(12 191 53)',
  }));
  return svg;
}

// Puts a new page in the place of the one before. back: where the button at the top left leads; without it the logo
// stands there.
function show(kind, { back, status }) {
  paint();
  if (stage) clear();
  else stage = layer();
  const view = page(stage.box, back ? { back } : {}, { title: product, waits: false });
  if (!back) view.bar.prepend(logo());
  view.bar.append(el('div', { class: 'status' }, status));
  view.main.className = `fr-main ${kind}`;
  stage.view = view;
  return view;
}

// Puts the reader on what the page says.
function focus(node) {
  node.tabIndex = -1;
  node.focus({ preventScroll: true });
}

// ---- What the pages share ----

// A pairing that still counts: one the computer has removed does not.
const paired = () => from !== 'removed' && from !== 'left' && !!stored();

// The computer's name, as far as this page knows it, else ''.
function computer(local = '') {
  const name = local || (location.hostname.endsWith('.local') ? location.hostname : '');
  return name.replace(/\.local$/, '');
}

function status(local) {
  if (!paired()) return 'Not paired';
  const name = computer(local);
  return name ? el('span', { class: 'nm' }, 'Paired with ', el('bdi', {}, name)) : 'Paired';
}

// Leaves the way in for the deck of the stored pairing. The hash goes first: a picture would be paired with anew.
function toDeck() {
  strip();
  again();
}

// ---- Not paired ----

// ask: the computer's name is asked before the button for the code is there.
function showStart(ask) {
  const view = show('fr-two st-start', { back: paired() ? toDeck : null, status: status() });
  const heading = el('h1', {}, 'Scan the code on the computer');
  const read = part(heading, steps([
    { sign: '1', text: `Click the ${product} icon near the clock.`, small: `No icon? Open ${product} again on the computer.` },
    { sign: '2', text: 'Choose Connect a phone.' },
    { sign: '3', text: 'Open this phone\'s camera and point it at the code.', small: 'It works for two minutes and for one phone.' },
  ]));
  const words = el('div', { class: 'fr-read' }, el('h2', {}, 'Type the code'),
    el('p', {}, '26 letters and digits. On the computer: No camera?, beside the picture.'));
  const plain = !SECURE && note('warn', 'Wi-Fi is not encrypted. Use it only on a network you trust.');
  if (plain) plain.classList.add('fr-foot');
  view.main.append(
    panel({
      new: 'This phone is not paired yet',
      removed: 'This phone was removed on the computer',
      left: 'This phone is disconnected',
    }[from] ?? 'This phone is not paired yet', read),
    panel('No camera?', words, plain),
  );
  focus(heading);
  if (ask) offerCode(taken, words);
  else typing().then((m) => m.offer(words, () => showCode())).catch(() => {});
}

// Offers to type the code, for a phone without a camera, once the page stays: one
// that moved to the computer's name afterwards would lose what was typed.
export async function offerCode(take, words) {
  taken = take;
  try {
    const first = await ping('', 3000);
    if (await toName(first, '')) return;
  } catch { /* no answer: the page stays */ }
  typing().then((m) => m.offer(words, () => showCode())).catch(() => {});
}

// ---- The code ----

// why: what became of the code that was typed last, if it did not pair.
async function showCode(why) {
  const m = await typing();
  form ??= m.codeForm(typed);
  strip(); // a typed code goes with no hash of a picture
  const view = show('st-code', { back: from === 'again' ? toDeck : () => showStart(), status: status() });
  view.main.append(
    panel(null, part(el('div', { class: 'cap' }, 'From the computer'), el('h1', {}, 'Type the code'),
      el('p', {}, 'Capital and small letters are the same. Dashes and spaces don\'t matter.'))),
    el('div', { class: 'fr-col' }, form.node),
  );
  form.refused(why);
}

// A code that was typed and refused, or that never arrived, is said at the field, where it can be mended.
async function typed(id, secret) {
  const made = await pair(id, secret);
  if (made) taken(made);
  return made;
}

// The same, for the code of the picture that is tried again.
async function finish(id, secret, hash) {
  const made = await pair(id, secret, hash);
  if (made) taken(made);
}

// ---- Pairing ----

// One line of what happens: 'now', 'done' or still to come.
function line(node, text, state, side) {
  const now = state === 'now';
  const sign = state === 'done' ? mark('tick')
    : el('span', { class: 'st-mark', 'aria-hidden': 'true' }, now && el('i', { class: 'fr-dot', 'data-tone': 'busy' }));
  if (state === 'done') {
    // The tick says by itself that the line is done.
    sign.removeAttribute('aria-hidden');
    sign.setAttribute('role', 'img');
    sign.setAttribute('aria-label', 'Done');
    sign.classList.add('fr-ok');
  }
  node.className = state ? '' : 'fr-weak';
  if (now) node.setAttribute('aria-current', 'step');
  else node.removeAttribute('aria-current');
  node.replaceChildren(sign, el('span', {}, text), ...[now ? el('span', { class: 'st-side' }, 'Now') : side].filter(Boolean));
}

// The page while a pairing is under way. stop ends it: nothing more is sent.
function showPairing(stop) {
  const view = show('fr-side', { status: 'Pairing' });
  const heading = el('h1', {}, 'Connecting to the computer');
  const find = el('li', {});
  const check = el('li', {});
  const open = el('li', {});
  line(find, 'Find the computer', 'now');
  line(check, 'Check the code');
  line(open, 'Open your deck');
  const slow = note('clock', 'This takes longer than usual. Stay on the same Wi-Fi as the computer.');
  slow.classList.add('st-hint');
  slow.hidden = true;
  const stopIt = button('fr-b', 'Stop', {
    onTap: () => {
      stop.abort();
      strip(); // a reload must not pair after all
      if (from === 'again') showCode().catch(() => toDeck());
      else showStart();
    },
  });
  view.main.append(
    panel('One moment', part(el('div', { role: 'status' }, heading), el('ul', { class: 'fr-steps st-lines' }, find, check, open),
      el('div', { role: 'status' }, slow))),
    el('div', { class: 'fr-col' }, el('div', { class: 'pane fr-grow' },
      el('div', { class: 'cap' }, 'This phone'),
      el('div', { class: 'st-fact' }, el('bdi', {}, deviceName())),
      el('div', { class: 'cap' }, 'Connection'),
      el('div', { class: 'st-fact' }, SECURE ? 'Private, encrypted' : 'Wi-Fi, not encrypted')), stopIt),
  );
  stage.timer = setTimeout(() => { slow.hidden = false; }, SLOW);
  focus(heading);
  return {
    // The computer answered: local is its name, if it has one.
    found(local) {
      const name = local.replace(/\.local$/, '');
      if (name) heading.replaceChildren('Connecting to ', named(name, '') ? el('bdi', {}, name) : 'the computer');
      line(find, 'Find the computer', 'done', name && el('span', { class: 'st-side st-host' }, el('bdi', {}, local)));
      line(check, 'Check the code', 'now');
    },
  };
}

// ---- Why it failed ----

// Which of the failures it was is said only as far as this phone can know it: why a code was refused is shown on the
// computer only.
function showFailed(why, cause, local, retry) {
  const known = paired();
  const view = show('fr-side', { back: known ? toDeck : null, status: status(local) });
  const heading = el('h1', {});
  const words = (title, text, todo) => {
    heading.textContent = title;
    return [heading, text && el('p', {}, text), todo && el('p', { class: 'st-do' }, todo)];
  };
  const typeIt = (kind) => {
    const node = button(`fr-b${kind}`, 'Type the code', {
      onTap: () => showCode().catch(() => outcome(node, NETWORK, { bad: true })),
    });
    return node;
  };
  const tryAgain = () => button('fr-b fr-prime', 'Try again', { onTap: retry });
  let said;
  let acts;
  if (why === 'refused') {
    said = cause === 'address'
      ? words('The computer refused this phone', 'It doesn\'t answer at this address.', 'Scan the code on the computer again.')
      : words('The computer refused this phone', 'It accepts only phones on its own network.',
        'Join the Wi-Fi the computer is on. Then try again.');
    acts = [tryAgain()];
  } else if (why === 'many') {
    said = words('Too many tries', 'The computer takes no more codes for a minute.', 'Wait, then click Show a new code on the computer.');
    acts = [typeIt(' fr-prime')];
  } else if (why === 'server') {
    said = words('The computer couldn\'t pair this phone', '', 'Try again with a new code.');
    acts = [typeIt(' fr-prime')];
  } else if (why === 'code' && known) {
    said = words('This code doesn\'t work any more', 'This phone is paired already. Nothing is lost.');
    acts = [button('fr-b fr-prime', 'Open the deck', { onTap: toDeck })];
  } else if (why === 'code') {
    said = words('This code doesn\'t work any more', 'A code works for a few minutes and for one phone.',
      'Click Show a new code on the computer, then scan it.');
    acts = [typeIt(' fr-prime')];
  } else if (TAILNET) {
    said = words('Can\'t reach the computer', 'This address works only with Tailscale.',
      'Turn Tailscale on, on this phone and on the computer.');
    acts = [tryAgain()];
  } else {
    said = [...words('Can\'t reach the computer', `Nothing answered at ${location.hostname}.`), steps([
      { sign: '1', text: 'Join the same Wi-Fi.', small: 'Not mobile data, not a guest network.' },
      { sign: '2', text: 'Wake the computer.', small: 'A sleeping computer doesn\'t answer.' },
      { sign: '3', text: `Allow ${product} in its firewall.`, small: 'The computer may have asked once.' },
    ])];
    acts = [typeIt(''), tryAgain()];
  }
  view.main.append(panel('Pairing stopped', part(...said)), el('div', { class: 'fr-col st-end' }, acts));
  focus(heading);
}

// ---- What is asked of the computer ----

// A limit of time that "Stop" also ends.
function limit(ms, stop) {
  const timeout = AbortSignal.timeout(ms);
  if (!stop) return timeout;
  const both = new AbortController();
  for (const signal of [timeout, stop]) {
    if (signal.aborted) both.abort();
    signal.addEventListener('abort', () => both.abort(), { once: true });
  }
  return both.signal;
}

// Why the computer turned the phone away: by the status of its answer, else other.
async function turnedAway(res, other) {
  const { cause = '' } = await res.json().catch(() => ({}));
  const why = { 403: 'refused', 429: 'many' }[res.status] ?? other;
  return Object.assign(new Error('turned away'), { why, cause });
}

const ping = async (origin, ms, stop) => {
  const res = await fetch(`${origin}/ping`, { cache: 'no-store', signal: limit(ms, stop) });
  if (!res.ok) throw await turnedAway(res, 'away');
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
async function toName({ local, inst }, hash, stop) {
  if (!local || location.hostname.toLowerCase() === local.toLowerCase()) return false;
  const origin = `${location.protocol}//${local}:${location.port}`;
  try {
    // The name must answer twice in a row, else stay on the IP.
    if ((await ping(origin, 1500, stop)).inst === inst && (await ping(origin, 1500, stop)).inst === inst && !stop?.aborted) {
      location.replace(`${origin}/${hash}`);
      return true;
    }
  } catch { /* no answer on the name */ }
  return false;
}

// A request of the phone's own, signed with device: offset makes this phone's clock the computer's.
function signed(device, path, fields, offset) {
  const body = JSON.stringify({ rid: newId('r'), ...fields });
  return fetch(path, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Deck-Auth': authHeader(device, 'POST', path, body, Date.now() + offset),
    },
    body: utf8(body),
    signal: limit(5000),
  });
}

// Whether the computer still knows the pairing that is stored. It is asked what became of a request that was never
// sent, which needs no right and does nothing. Without an answer nothing is claimed.
async function holds(offset) {
  try {
    const device = stored();
    return (await signed({ id: device.id, key: b64uDecode(device.key) }, '/api/outcome', { of: newId('r') }, offset)).ok;
  } catch {
    return false;
  }
}

// A pairing that replaces a stored one leaves one phone on the computer, not two: the former one is ended with its own
// key, as "Disconnect this phone" does. Once, and nothing is said if that fails: the new pairing stands.
async function endFormer(former, inst, offset) {
  // A pairing of another installation is not this computer's to end.
  if (!former || (former.inst && former.inst !== inst)) return;
  try {
    const res = await signed({ id: former.id, key: b64uDecode(former.key) }, '/api/unpair', {}, offset);
    await res.text(); // read to its end: the page may be loaded anew next
  } catch { /* the computer is away, or a damaged key */ }
}

// "Stop" came after the code had left, so the computer may have paired this phone: it is told to forget it. Where that
// can't be done, the page says that the phone may still be listed.
async function forget(device, offset) {
  try {
    if (device && (await signed(device, '/api/unpair', {}, offset)).ok) return;
  } catch { /* no answer: said below */ }
  const said = note('warn', 'The computer may still list this phone. Remove it there, under Phones.');
  said.setAttribute('role', 'alert');
  stage?.node.querySelector('.fr-main > .sheet')?.append(said);
}

// Gives the device, or null: the page then says why, is on its way to the computer's name, or was stopped. hash is the
// picture's code as it stood in the address, and '' for a typed one.
export async function pair(pairId, secret, hash = '') {
  await styled;
  const stop = new AbortController();
  const view = showPairing(stop);
  let local = '';
  let offset = 0;
  let sent = false; // the code has left: the computer may have paired this phone, whatever becomes of the answer
  try {
    const first = await ping('', 10000, stop.signal);
    local = first.local ?? '';
    offset = first.now - Date.now();
    view.found(local);
    // A typed code has no hash and would be lost by a move; the name was asked before.
    if (hash && await toName(first, hash, stop.signal)) return null;
    if (stop.signal.aborted) return null;
    const S = b64uDecode(secret);
    const body = JSON.stringify({ pairId, name: deviceName() });
    sent = true;
    const res = await fetch('/api/pair', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Deck-Auth': authHeader({ id: pairId, key: S }, 'POST', '/api/pair', body, Date.now() + offset),
      },
      body: utf8(body),
      // "Stop" does not end this one: what the computer did must be heard, so that it can be undone.
      signal: limit(10000),
    });
    if (!res.ok) {
      sent = false; // it was turned away, and no phone was stored
      throw await turnedAway(res, res.status < 500 ? 'code' : 'server');
    }
    // An answer that can't be read is the computer's fault, not the network's.
    const made = await res.json().catch(() => { throw Object.assign(new Error('pair'), { why: 'server' }); });
    const key = deriveKey(S, made.deviceId);
    if (stop.signal.aborted) {
      await forget({ id: made.deviceId, key }, offset);
      return null;
    }
    const device = { id: made.deviceId, key: b64uEncode(key), inst: made.inst, name: made.name };
    const former = stored();
    save(device);
    strip();
    await endFormer(former, made.inst, offset);
    close();
    return { ...device, key };
  } catch (error) {
    if (stop.signal.aborted) {
      if (sent) await forget(null, offset);
      return null;
    }
    const why = error.why ?? 'away';
    // What is said of a stored pairing is what the computer says of it now: it may have removed this phone.
    if (why === 'code' && paired() && !await holds(offset)) from = 'removed';
    if (!hash && (why === 'code' || why === 'away')) await showCode(why);
    else showFailed(why, error.cause, local, () => (hash ? finish : typed)(pairId, secret, hash));
    return null;
  }
}

// The way in, from its first page. how and take: see openStart.
export async function start(how, take) {
  from = how;
  taken = take;
  await styled;
  if (how === 'again') await showCode();
  else showStart(true);
}
