// Notifications on a locked phone, and their sheet.

import { button, panel } from '/s/extra/panels.js';
import { isIOS, store } from '/s/phone/pair.js';
import { el } from '/s/shared/dom.js';

let working = false; // one step at a time, also after the sheet was closed and opened again
let latest = () => {}; // draws the sheet that was opened last

const MINE = 'deck.push'; // {key, endpoint, done}, or with again: a tap is needed
const mine = () => {
  try { return JSON.parse(store.get(MINE)); } catch { return null; }
};
const keep = (value) => store.set(MINE, value && JSON.stringify(value));

// A new registration for this key. One for another key has to go first.
async function signUp(key) {
  const worker = await navigator.serviceWorker.register('/sw.js');
  await navigator.serviceWorker.ready;
  await (await worker.pushManager.getSubscription())?.unsubscribe();
  return worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key });
}

let reports = 0; // registrations that the Mac has taken from this page

// Tells the Mac, and remembers what it was told.
async function report(sub, { hello, act, done }) {
  const { endpoint, keys } = sub.toJSON();
  await act('/api/push', { endpoint, p256dh: keys.p256dh, auth: keys.auth, done });
  reports += 1;
  hello.pushed = true;
  keep({ key: hello.push, endpoint, done });
}

// Forgets everything about notifications on this phone.
export async function forget() {
  keep(null);
  const worker = await navigator.serviceWorker.getRegistration('/');
  await (await worker?.pushManager.getSubscription())?.unsubscribe();
  await worker?.unregister();
}

// Brings phone and Mac together again, after each hello and each change of
// "Alert when done". What fails for want of a connection is tried next time.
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

export function mountPush(root, {
  hello, act, done, home, close, changed,
}) {
  const own = panel(root);
  const tap = (label, onTap) => button('btn', label, { enabled: () => !working, onTap });

  // As things stand, or with a message in place of the text.
  function draw(message) {
    const had = mine();
    const again = had?.again && 'This phone has to sign up again.';
    const show = (texts, ...buttons) => {
      own.node.replaceChildren(
        el('div', { class: 'head' }, el('h2', {}, 'Notify when locked')),
        ...(message ? [message] : texts.filter(Boolean)).map((text) => el('p', { class: 'note' }, text)),
      );
      if (buttons[0]) own.node.append(el('div', { class: 'actions' }, buttons));
    };
    if (isIOS && !navigator.standalone) {
      show(['Add the deck to your home screen first and open it from there.'], tap('Show me how', home));
    } else if (Notification.permission === 'denied') {
      show([again, "Notifications are blocked for this page. Allow them in your browser's settings for it."],
        ...(had ? [tap('Turn off', off)] : []));
    } else if (had && !again) {
      show([`On. You ${done() ? 'also get a message when an agent has finished' : 'get a message only when an agent needs you or fails'}.`],
        tap('Send a test', test), tap('Turn off', off));
    } else {
      const maker = (isIOS && 'Apple') || (/Firefox/.test(navigator.userAgent) && 'Mozilla') || 'Google';
      show([again,
        'This phone then tells you when an agent needs you or has finished, also when it is locked.',
        `The message goes through ${maker}'s servers. They see that your computer sent something, and when, but not what.`],
      tap('Turn on', on), tap('Not now', close));
    }
  }

  // Ends with what the step says, or why it failed, in the sheet.
  const step = (work) => {
    working = true;
    work().then((message) => latest(message), (error) => latest(error.message)).finally(() => { working = false; });
  };
  const test = () => step(async () => {
    await act('/api/push/test', {});
    return 'Sent. It can take a few seconds. Lock the phone to see it there.';
  });
  const off = () => step(async () => {
    // The phone is off even if the page is closed now. The Mac is told if it can
    // be; else it learns it from the push service.
    await forget().catch(() => {});
    changed();
    latest();
    await act('/api/push/off', {}).catch(() => {});
  });
  const on = async () => {
    const now = hello();
    if (!now.push) { // switched off meanwhile
      close();
      return;
    }
    // Asked in the tap itself. The question may stay unanswered, so nothing waits
    // for it, and an answer after the sheet was closed signs up nobody.
    const answer = await Notification.requestPermission().catch(() => 'default');
    if (!own.node.isConnected || working) return;
    if (answer !== 'granted') {
      draw();
      return;
    }
    step(async () => {
      const sub = await signUp(now.push).catch(() => {
        throw new Error("This phone couldn't sign up for notifications.");
      });
      await report(sub, { hello: now, act, done: done() });
      changed();
    });
  };

  latest = draw;
  draw();
  return own;
}
