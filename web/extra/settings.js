// The settings of this phone: at the left what can be changed or opened here, at the right what the deck is connected to
// and the way to leave it.

import {
  holdButton, note, outcome, page, panel, reading, ready as framed, row, switchRow,
} from '/s/extra/frame.js';
import { able, state } from '/s/extra/push.js';
import { INSTALLED, isIOS, SECURE } from '/s/phone/pair.js';
import { el } from '/s/shared/dom.js';
import { mark, symbol } from '/s/shared/symbols.js';

const styled = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/phone.css', onLoad: settle, onError: settle,
  }));
});
export const ready = Promise.all([framed, styled]);

// The rights a phone can have, as a sentence names them, in their order. The first four are full control.
const RIGHTS = [
  ['keys', 'keys'], ['macros', 'macros'], ['sessions', 'sessions'], ['approve', 'requests'],
  ['read', 'conversations'], ['type', 'typing'],
];
const FULL = 4;

const listed = (words, join) => (words.length > 1
  ? `${words.slice(0, -1).join(', ')} ${join} ${words.at(-1)}` : words[0]);

// What this phone may do, in words. What it lacks is named only from what full control holds.
export function rightsInWords(may) {
  // As the card says it: reading alone changes nothing on the computer.
  if (may.every((right) => right === 'read')) return 'May only look';
  const has = RIGHTS.filter(([right]) => may.includes(right)).map(([, word]) => word);
  const lacks = RIGHTS.slice(0, FULL).filter(([right]) => !may.includes(right)).map(([, word]) => word);
  if (!lacks.length) return 'Full control';
  const all = listed(has, 'and');
  return `${all[0].toUpperCase()}${all.slice(1)}, no ${listed(lacks, 'or')}`;
}

// The product's mark, as the editor draws it.
function brand() {
  const node = (name, attributes) => {
    const drawn = document.createElementNS('http://www.w3.org/2000/svg', name);
    for (const [key, value] of Object.entries(attributes)) drawn.setAttribute(key, value);
    return drawn;
  };
  const svg = node('svg', {
    viewBox: '0 0 256 256', class: 'ph-brand', fill: 'currentColor', 'aria-hidden': 'true',
  });
  svg.append(
    node('path', {
      d: 'M58 44H136Q146 44 146 54V82Q146 92 136 92H92V112H152Q162 112 162 122V150Q162 160 152 160H92V218Q92 228 82 228'
        + 'H50Q40 228 40 218V62Q40 44 58 44Z',
    }),
    node('rect', {
      x: '166', y: '28', width: '50', height: '50', rx: '10', transform: 'rotate(12 191 53)',
    }),
  );
  return svg;
}

const chevron = () => {
  const drawn = mark('next');
  drawn.classList.add('fr-chev');
  return drawn;
};

// A row that opens another page.
function opens(tools, label, name, { icon } = {}) {
  const node = row(label, { onTap: () => tools.open(name) }, { icon });
  node.append(chevron());
  return node;
}

// A row that only tells.
const tells = (icon, what, end) => el('div', { class: 'row' }, icon, el('span', { class: 'what' }, what), end);

export function mount(box, tools) {
  const view = page(box, tools, { title: 'Settings' });
  view.main.classList.add('own', 'fr-two', 'ph-settings');
  const barName = el('bdi');
  view.title('Settings', barName);

  // ---- This phone ----

  const alerts = opens(tools, 'Alerts and rest screen', 'phone', { icon: 'bell' });
  const alertsSmall = isIOS && el('small');
  if (alertsSmall) alerts.querySelector('.what').append(alertsSmall);

  const notify = row('Notify when locked', { onTap: () => tools.open('notify') }, { value: '' });
  notify.prepend(symbol('lock', 20));
  notify.append(chevron());
  const notifyValue = notify.querySelector('em');

  // Opened from its icon there is nothing left to do.
  const home = INSTALLED
    ? tells(mark('home'), 'Add to the home screen', el('em', { class: 'fr-val' }, 'Done'))
    : opens(tools, 'Add to the home screen', 'home', { icon: 'home' });

  // The switch shows what is so: the browser says when that has changed.
  const full = tools.canFull() ? switchRow('Full screen', {
    icon: 'full',
    on: tools.isFull(),
    change: (on) => {
      if (on) tools.goFull();
      else document.exitFullscreen().catch(() => {});
      return tools.isFull();
    },
  }) : null;
  const far = switchRow('Larger text', {
    icon: 'letters',
    small: 'On keys, and wherever you read',
    on: tools.choices.far.on(),
    change: (on) => {
      tools.larger(on);
      return tools.choices.far.on();
    },
  });

  const mine = reading('row', {}, [alerts, notify, home, full, far].filter(Boolean));
  const left = panel('This phone', mine);
  const asleep = note('warn', 'This phone turns its screen off by itself. Set its screen time-out to the longest.');
  asleep.classList.add('fr-foot');

  // ---- This deck ----

  const host = el('bdi');
  const phoneName = el('bdi');
  const rights = el('small');
  const version = el('em', { class: 'fr-val' });
  const thisOne = tells(mark('phone'), [phoneName, rights], el('em', {}, 'Set on the computer'));
  thisOne.classList.add('ph-mine');

  const deck = reading(
    'row',
    {},
    tells(mark('computer'), [host, el('small', {}, SECURE ? 'Private, encrypted' : 'Wi-Fi, not encrypted')]),
    thisOne,
    tells(brand(), document.documentElement.dataset.name, version),
  );

  let leaving = false;
  const leave = holdButton('row fr-red ph-bottom', 'Disconnect this phone', async () => {
    if (leaving) return;
    leaving = true;
    tools.buzz('hold');
    try {
      await tools.disconnect();
    } catch (error) {
      leaving = false;
      const unheard = ['offline', 'unsure'].includes(error.code) || !error.message;
      outcome(leave, unheard ? 'Not connected. Try again, or remove this phone on the computer' : error.message,
        { bad: true });
    }
  }, { small: 'To come back you scan a new code', icon: 'lost', net: true });
  // A row of the panel, not a button of a column.
  leave.classList.remove('btn');
  leave.querySelector(':scope > span').classList.add('what');
  const before = leave.querySelector('small');
  before.id = 'ph-before';
  leave.setAttribute('aria-describedby', before.id);

  view.main.append(left, panel('This deck', deck, leave));

  // ---- What is so ----

  function paintNotify(hello, link) {
    const now = state(tools);
    // Left out only where this browser can't do it at all. Without an encrypted connection that isn't known.
    if (now !== 'no-private' && now !== 'iphone' && !able()) {
      notify.remove();
      return;
    }
    if (!notify.isConnected) alerts.after(notify);
    const off = now !== 'no-private' && !!hello && !hello.push;
    const words = {
      'no-private': 'Needs a private connection',
      iphone: 'From the home screen',
      again: 'Turn on again',
      on: 'On',
      'on-less': 'On',
      tested: 'On',
    };
    notifyValue.textContent = off ? 'Off on the computer' : words[now] ?? 'Off';
    notify.classList.toggle('ph-under', !off && now === 'no-private');
    notify.classList.toggle('ph-shut', off);
    notify.disabled = off || link !== 'on';
    notify.classList.toggle('fr-dim', notify.disabled);
  }

  function paint() {
    const data = tools.data();
    const { hello } = data;
    const name = hello?.device.name ?? tools.device.name ?? '';
    barName.textContent = name;
    phoneName.textContent = name;
    host.textContent = data.host;
    rights.textContent = hello ? rightsInWords(hello.device.may) : '';
    version.textContent = hello?.version ?? '';
    if (alertsSmall) {
      alertsSmall.textContent = `Sound is ${tools.choices.sound.on() ? 'on' : 'off'}. An iPhone can't vibrate`;
    }
    paintNotify(hello, data.link);
    full?.setAttribute('aria-checked', String(tools.isFull()));
    far.setAttribute('aria-checked', String(tools.choices.far.on()));
    if (tools.awake.ok) asleep.remove();
    else if (!asleep.isConnected) left.append(asleep);
  }

  document.addEventListener('fullscreenchange', paint);
  paint();

  return {
    update() {
      view.update();
      paint();
    },
    destroy() {
      document.removeEventListener('fullscreenchange', paint);
      mine.destroy();
      deck.destroy();
      view.destroy();
    },
  };
}
