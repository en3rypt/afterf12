// Notify when locked. The page says what is so on this phone. Only a tap on it switches notifications on, off, or asks
// for a test message.

import {
  button, note, outcome, page, reading, ready as framed,
} from '/s/extra/frame.js';
import {
  left, off, on, state, test,
} from '/s/extra/push.js';
import { isIOS, SECURE } from '/s/phone/pair.js';
import { el } from '/s/shared/dom.js';

const styled = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/notify.css', onLoad: settle, onError: settle,
  }));
});
export const ready = Promise.all([framed, styled]);

const maker = () => (isIOS && 'Apple') || (/Firefox/.test(navigator.userAgent) && 'Mozilla') || 'Google';

const ELSEWHERE = 'If no phone was connected, the request is at the computer by then. Answer it there.';
const offered = () => [
  `When an agent needs you, fails or has finished. The message goes through ${maker()}'s servers. They see that `
  + 'something was sent, and when, but not what.',
];

// Of each state: the word beside the title, the heading, and the text under it.
const SAID = {
  off: ['off', 'Get notified while the phone is locked', offered],
  asking: ['off', 'Get notified while the phone is locked', offered],
  on: ['on', 'Notifications are on', () => ['You hear when an agent needs you, fails or has finished.', ELSEWHERE]],
  'on-less': ['on', 'Notifications are on', () => [
    'You hear when an agent needs you or fails. For finished ones turn on Alert when done.', ELSEWHERE]],
  tested: ['on', 'Test sent', () => ['Lock the phone now. It takes a few seconds.']],
  again: ['off', 'Notifications have stopped', () => ['The browser reset them. Turn them on again.']],
  blocked: ['blocked', 'Your browser blocks notifications', () => [
    "Open the browser's settings for this page and allow notifications. Then come back."]],
  iphone: ['off', 'First add the deck to the home screen', () => [
    'An iPhone notifies only for a page that was opened from there.']],
  failed: ['off', "Notifications couldn't be turned on", () => [
    `${maker()}'s server didn't answer. Nothing was changed.`]],
  'no-private': ['off', 'This needs a private connection', () => [
    "Plain Wi-Fi can't carry it. On the computer: Phones, then Make it private."]],
};

export function mount(box, tools) {
  const view = page(box, tools, { title: 'Notify when locked' });
  view.main.classList.add('fr-side');
  const said = el('div', { role: 'status' });
  const part = reading('text', {}, said);
  const column = el('div', { class: 'fr-col ph-col' });
  view.main.append(el('div', { class: 'sheet' }, part.node, el('div', { class: 'pane ph-shows' },
    el('div', { class: 'cap' }, 'What the locked phone shows'), el('div', {}, 'An agent needs you'))), column);

  let alive = true;
  let asking = false; // the browser has the question, or the phone is signing up
  let sending = false;
  let failed = false;
  let shown; // what the page shows
  let timer;

  // The computer has notifications switched off: nothing here can switch them on.
  const shut = () => {
    const { hello } = tools.data();
    return SECURE && !!hello && !hello.push;
  };
  function now() {
    if (asking) return 'asking';
    const so = state(tools);
    if (so === 'no-private' || so === 'iphone' || so === 'blocked') return so;
    if (shut()) return 'off';
    return failed && (so === 'off' || so === 'again') ? 'failed' : so;
  }

  // What the computer said, on the button that asked.
  const tell = (error) => {
    const first = column.querySelector('button');
    if (alive && first && error.message) outcome(first, error.message, { bad: true });
  };

  function turnOn() {
    if (asking) return;
    failed = false;
    const answer = on(tools, () => alive); // in the tap itself
    asking = true;
    paint();
    answer.then((word) => {
      asking = false;
      failed = word === 'failed';
      paint();
    }, (error) => {
      asking = false;
      paint();
      tell(error);
    });
  }

  async function step(work) {
    if (sending) return;
    sending = true;
    try {
      await work(tools);
      paint();
    } catch (error) {
      tell(error);
    } finally {
      sending = false;
    }
  }

  function buttons(which) {
    // The one that switches on. Where the computer has them off it is flat, and says so.
    const prime = (label) => {
      const no = shut();
      const node = button('fr-b fr-prime', label, { onTap: turnOn }, { small: no && 'Off on the computer', net: !no });
      node.disabled = no;
      node.classList.toggle('fr-dim', no);
      return node;
    };
    const turnOff = () => button('fr-b', 'Turn off', { onTap: () => step(off) }, { net: true });
    switch (which) {
      case 'off': return [prime('Turn on')];
      case 'again': return [prime('Turn on again')];
      case 'failed': return [prime('Try again')];
      case 'asking':
        return [el('button', { class: 'btn fr-wait ph-wait', type: 'button', disabled: true }, 'Waiting for the browser')];
      case 'on':
      case 'on-less':
        return [button('fr-b', 'Send a test', { onTap: () => step(test) }, { net: true }), turnOff()];
      case 'tested': {
        const sent = button('fr-b fr-dim', 'Send a test', { onTap: () => {} }, { small: 'Once a minute' });
        sent.disabled = true;
        return [sent, turnOff()];
      }
      case 'blocked': {
        const again = button('fr-b fr-prime', 'Check again', {
          onTap: () => {
            paint();
            // Nothing has changed: that is said in the button's place, each time.
            if (now() === 'blocked') outcome(again, 'Still blocked');
          },
        }, { net: true });
        return [again];
      }
      case 'iphone': return [button('fr-b fr-prime', 'Show me how', { onTap: () => tools.open('home') })];
      default: return [el('div', { class: 'pane ph-nothing' }, 'Nothing to do here yet')];
    }
  }

  function paint() {
    if (!alive) return;
    const which = now();
    clearTimeout(timer);
    if (which === 'tested') timer = setTimeout(paint, left() + 50);
    const key = `${which} ${shut()}`;
    if (key === shown) return;
    const [word, title, texts] = SAID[which];
    const held = box.contains(document.activeElement)
      && (column.contains(document.activeElement) || said.contains(document.activeElement));
    const heading = el('h1', { tabindex: '-1' }, title);
    view.title('Notify when locked', word);
    said.replaceChildren(heading, ...texts().map((text) => el('p', {}, text)));
    if (which === 'asking') said.append(note('ask', 'Your browser asks now. Choose Allow.'));
    column.replaceChildren(...buttons(which));
    // The buttons change under a finger.
    if (shown !== undefined) view.hush();
    shown = key;
    if (held) heading.focus();
  }

  // The person comes back from the browser's settings.
  const back = () => { if (!document.hidden) paint(); };
  document.addEventListener('visibilitychange', back);
  paint();

  return {
    update() {
      view.update();
      paint();
    },
    // The idle clock leaves the page while the browser's question is out.
    keep: () => asking,
    destroy() {
      alive = false;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', back);
      part.destroy();
      view.destroy();
    },
  };
}
