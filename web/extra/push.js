// Signing this phone up for notifications on a locked phone, and off again. It has no page and says nothing: notify.js
// shows what is so, and settings.js names it in a word.

import {
  INSTALLED, isIOS, SECURE, store,
} from '/s/phone/pair.js';

const MINE = 'deck.push'; // {key, endpoint, done}, or with again: a tap is needed
const TESTED = 60000; // ms for which a test message counts as just sent

const mine = () => {
  try { return JSON.parse(store.get(MINE)); } catch { return null; }
};
const keep = (value) => store.set(MINE, value && JSON.stringify(value));

let working = false; // one step at a time, also after the page was closed and opened again
let testedAt = -Infinity;
let reports = 0; // registrations that the computer has taken from this page

// Whether this browser has what notifications need. None has it without an encrypted connection.
export const able = () => 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;

// ms for which a test message still counts as just sent.
export const left = () => Math.max(testedAt + TESTED - Date.now(), 0);

// What is so on this phone, in the word of a state of the page: no-private, iphone, blocked, again, tested, on, on-less
// or off. On an iPhone on plain Wi-Fi the private connection is named first.
export function state(tools) {
  if (!SECURE) return 'no-private';
  if (isIOS && !INSTALLED) return 'iphone';
  if (!able()) return 'off';
  if (Notification.permission === 'denied') return 'blocked';
  const had = mine();
  if (!had) return 'off';
  if (had.again || Notification.permission !== 'granted') return 'again';
  if (left()) return 'tested';
  return tools.choices.done.on() ? 'on' : 'on-less';
}

// A new registration for this key. One for another key has to go first.
async function signUp(key) {
  const worker = await navigator.serviceWorker.register('/sw.js');
  await navigator.serviceWorker.ready;
  await (await worker.pushManager.getSubscription())?.unsubscribe();
  return worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key });
}

// Tells the computer, and remembers what it was told.
async function report(sub, { hello, act, done }) {
  const { endpoint, keys } = sub.toJSON();
  await act('/api/push', { endpoint, p256dh: keys.p256dh, auth: keys.auth, done });
  reports += 1;
  hello.pushed = true;
  keep({ key: hello.push, endpoint, done });
}

// Forgets everything about notifications on this phone.
export async function forget() {
  testedAt = -Infinity;
  keep(null);
  const worker = await navigator.serviceWorker.getRegistration('/');
  await (await worker?.pushManager.getSubscription())?.unsubscribe();
  await worker?.unregister();
}

// Brings phone and computer together again, after each hello and each change of "Alert when done". It asks the person
// nothing. What fails for want of a connection is tried next time.
async function settle(all, told) {
  const { hello, done } = all;
  const had = mine();
  if (!had) return;
  if (!hello.push) {
    await forget();
    return;
  }
  const worker = await navigator.serviceWorker.getRegistration('/');
  (await worker?.getNotifications() ?? []).forEach((shown) => shown.close());
  if (had.again) return;
  let sub = await worker?.pushManager.getSubscription();
  if (!sub || had.key !== hello.push || !(hello.pushed || told)) {
    try {
      sub = await signUp(hello.push);
    } catch {
      keep({ again: true }); // no permission any more, or the browser wants a tap
      return;
    }
  } else if (sub.endpoint === had.endpoint && had.done === done) return;
  try {
    await report(sub, all);
  } catch (error) {
    if (error.code === 'invalid') keep({ again: true });
  }
}

let busy = Promise.resolve();
export function agree(all) {
  const before = reports;
  // A hello that came while a registration was on its way doesn't know of it.
  busy = busy.then(() => settle(all, reports > before)).catch(() => {});
  return busy;
}

// Asks the browser and signs this phone up: call it in the tap itself. stays() says whether the page that asked is still
// there; an answer after it was closed signs up nobody. Resolves to the state, or to 'failed' where the push service
// didn't answer. It throws what the computer said where that refused or didn't answer.
export async function on(tools, stays = () => true) {
  if (working || !able() || !tools.data().hello?.push) return state(tools);
  // Nothing may be waited for before this: a browser takes the question from a tap only.
  const answer = await Notification.requestPermission().catch(() => 'default');
  const { hello } = tools.data(); // a newer one may have come while the browser asked
  if (!stays() || working || !hello?.push) return state(tools);
  if (answer !== 'granted') return answer === 'denied' ? 'blocked' : 'off';
  working = true;
  try {
    let sub;
    try {
      sub = await signUp(hello.push);
    } catch {
      return 'failed';
    }
    await report(sub, { hello, act: tools.act, done: tools.choices.done.on() });
    return state(tools);
  } finally {
    working = false;
  }
}

// The phone is off at once, also if the page is closed now. The computer is told if it can be; else it learns it from
// the push service.
export async function off(tools) {
  if (working) return state(tools);
  working = true;
  try {
    await forget().catch(() => {});
    tools.act('/api/push/off', {}).catch(() => {});
    return state(tools);
  } finally {
    working = false;
  }
}

// Has the computer send one message. It throws what the computer said.
export async function test(tools) {
  if (working) return state(tools);
  working = true;
  try {
    await tools.act('/api/push/test', {});
    testedAt = Date.now();
    return state(tools);
  } finally {
    working = false;
  }
}
