// The first start: what stands in place of the overview while no phone is paired.
// It says what to do and holds the code that pairs the first phone. That it is
// over is kept in this browser and nowhere else.

import { el } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { openAt } from './open.js';
import { codeCard } from './phones.js';

const NAME = document.documentElement.dataset.name;
// Each step: when it is its turn, what to do and what it brings.
const STEPS = [
  ['Now', 'Add your phone', 'Scan the code below with the phone\'s camera.'],
  ['Next', 'Press a key', 'Your deck is ready: the apps from your Dock, and four keys for sound and lock.'],
  ['Later', 'Make it yours', 'Add keys, change the look, connect a coding agent.'],
];
const MODES = ['wifi', 'own', 'tailscale']; // the ways to connect that are settled
const TAKES = 'It takes about three minutes. The phone needs only its browser.';

let shown = false; // the first start was on screen in this window
let over = false; // it is over, also where nothing can be kept

export const firstStartShown = () => shown;

export function firstStartOver() {
  try {
    over ||= localStorage.getItem('deck.first') === 'done';
  } catch {
    // Nothing can be read here, so only this window knows.
  }
  return over;
}

export function endFirstStart() {
  if (over) return;
  over = true;
  try {
    localStorage.setItem('deck.first', 'done');
  } catch {
    // Nothing can be kept here, so the first start comes again after a new start.
  }
}

// The connection in the words of the code card, from what the program said.
function linkOf({ connection, encrypted, own, private: secured }) {
  let kind = MODES.includes(connection) ? connection : null;
  if (connection === 'broken') kind = secured?.state === 'broken' ? 'tailscale' : 'own';
  return {
    kind,
    encrypted: encrypted === true,
    broken: connection === 'broken',
    working: connection === 'switching',
    setup: Boolean(own?.setup),
  };
}

function step([when, title, text], i) {
  const now = when === 'Now';
  return el('li', { class: now ? 'fs-step now' : 'fs-step', 'aria-current': now ? 'step' : null },
    el('div', { class: 'fs-top' },
      el('span', { class: 'fs-num', 'aria-hidden': 'true' }, String(i + 1)),
      el('span', { class: 'fs-when' }, now && el('i', { class: 'dot' }), when)),
    el('h3', {}, title),
    el('p', {}, text));
}

// One thing to know: a picture, the strong line, what it means, and a way on.
const tip = (picture, title, text, way) => el('li', {},
  picture, el('div', { class: 'grow' }, el('b', {}, title), el('small', {}, text)), way);

// onEnded: the list of phones has to be read again. onSkip: the person wants the
// overview.
export function createFirst({ api, onEnded, onSkip }) {
  shown = true;
  const codes = codeCard({
    api,
    onPaired: () => endFirstStart(),
    onEnded,
    heading: 'Add your phone',
    // A code is typed on the Phones page.
    onNoCamera: () => openAt('phones', { code: true, typed: true }),
  });

  // Which of these two stands there follows the connection.
  const plain = tip(icon('warn'), 'Your Wi-Fi is not encrypted',
    'Fine for a first try at home. Before a phone may run commands, make the connection private.',
    el('a', { class: 'link act', href: '#phones', 'aria-label': 'How to make it private' }, 'How'));
  const broken = tip(icon('warn'), 'The private connection doesn\'t work here',
    'Phones can\'t connect until it is repaired.',
    el('a', { class: 'link act', href: '#phones' }, 'Look'));
  plain.className = broken.className = 'warn';
  plain.hidden = broken.hidden = true;

  const heading = el('h2', { tabindex: '-1' }, 'Turn your phone into a deck for this computer');
  // What they say follows the way that phones connect: see draw().
  const needs = el('p', {}, TAKES);
  const where = el('span', {});
  const nothing = el('span', { id: 'fs-nothing' }, 'If the phone shows nothing');
  const more = el('a', { class: 'link act', href: '#help/connect', 'aria-describedby': nothing.id }, 'More help');
  const skip = el('a', {
    class: 'link act',
    href: '#overview',
    onClick: (e) => {
      e.preventDefault();
      endFirstStart();
      onSkip();
    },
  }, 'Skip to the overview');
  const node = el('div', { class: 'page fs' },
    el('div', { class: 'column' },
      el('section', { class: 'fs-head' },
        heading,
        needs),
      el('ol', { class: 'fs-steps' }, STEPS.map((one, i) => step(one, i))),
      el('div', { class: 'fs-pair' },
        el('div', { class: 'phones' }, codes.node),
        el('section', { class: 'card fs-know' },
          el('header', {}, el('h2', {}, 'Good to know first')),
          el('div', { class: 'body' }, el('ul', {},
            plain,
            broken,
            tip(icon('lock'), 'A phone can\'t do more than you allow',
              'Each phone has its own rights, and you can remove it at any time.'),
            tip(icon('help'), nothing, where, more))))),
      el('div', { class: 'fs-past' }, el('span', { class: 'faint' }, `Used ${NAME} before?`), skip)));

  let asked = false; // the code is asked for once, however often the facts are read

  return {
    node,
    // The facts as they were last read, with no phone in them.
    draw(facts) {
      plain.hidden = facts.connection !== 'wifi';
      broken.hidden = facts.connection !== 'broken';
      const link = linkOf(facts);
      const { kind } = link;
      // With Tailscale a phone need not be on this network; while the way isn't
      // settled, nothing is said of it.
      let said = [TAKES, ''];
      if (kind === 'tailscale') {
        said = ['It takes about three minutes. The phone needs its browser, with Tailscale on the phone.',
          'Open the deck with Tailscale on the phone.'];
      } else if (kind) {
        said = ['It takes about three minutes. The phone needs only its browser, on the same Wi-Fi.',
          'It must be on the same Wi-Fi as this computer.'];
      }
      for (const [node_, text] of [[needs, said[0]], [where, said[1]]]) {
        if (node_.textContent !== text) node_.textContent = text;
      }
      codes.connection(link);
      if (!facts.devices) return;
      codes.devices(facts.devices);
      if (asked) return;
      asked = true;
      codes.show();
    },
    focus() { heading.focus(); },
    destroy() { codes.destroy(); },
  };
}
