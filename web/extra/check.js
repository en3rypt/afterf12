// What to check while the computer can't be reached: what helps with this kind of connection, when it was last there,
// and the two ways on. Nothing here closes by itself: once the connection is back the page says so and waits for a touch.

import {
  button, page, reading, ready as framed, steps,
} from '/s/extra/frame.js';
import { openStart, SECURE, TAILNET } from '/s/phone/pair.js';
import { el } from '/s/shared/dom.js';

const styled = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/link.css', onLoad: settle, onError: settle,
  }));
});
export const ready = Promise.all([framed, styled]);

const TRYING = 10000; // ms for which a try that was asked for is shown as under way

// Said where the page of the code can't be had, which is the way it goes while the computer is away.
const AWAY = "Scan a new code from the computer with this phone's camera. This phone stays paired until then.";

const numbered = (...lines) => steps(lines.map(([text, small], i) => ({ sign: String(i + 1), text, small })));
const AWAKE = ['Is the computer awake?', "A sleeping computer doesn't answer. Press a key on it."];
const SAME = ['Are both on the same Wi-Fi?', 'Not mobile data, not a guest network.'];

// For each kind of connection: the heading, and what is read under it. name is the program's.
const KINDS = {
  wifi: (name) => ['Check these three', numbered(AWAKE,
    [`Is ${name} running?`, `Its icon is near the clock. If not, open ${name}.`], SAME)],
  private: (name) => ['Check these four', numbered(AWAKE,
    [`Is ${name} running?`, `Its icon is near the clock. If not, open ${name}.`], SAME,
    ['Has the certificate ended?', 'Look under Phones on the computer.'])],
  tailscale: (name) => ['Check these two', numbered(['Is Tailscale on, on this phone and on the computer?'],
    [`Is the computer awake, with ${name} running?`])],
  address: () => ['The address may have changed',
    el('p', {}, 'The computer got another address on this network.'),
    numbered(['Click Connect a phone on the computer.'], ['Scan the new code. Your keys stay as they are.'])],
};

export function mount(box, tools) {
  const { name } = document.documentElement.dataset;
  const ui = page(box, tools, { title: '' });
  const said = ui.node.querySelector(':scope > .fr-sr');
  const text = el('div', { class: 'sheet' });
  const column = el('div', { class: 'fr-col' });
  ui.main.className = 'fr-main fr-side';
  ui.main.append(text, column);
  let part; // what is read
  let kind; // which of KINDS is on the page
  let since; // when the computer was last there
  let trying = false;
  let unhad = false; // "Pair again" found no page to open
  let timer;
  let drawn = ''; // what the column was made from

  function read() {
    const [heading, ...body] = KINDS[kind](name);
    part?.destroy();
    part = reading('step', {}, ...body);
    text.replaceChildren(el('h1', {}, heading), part.node);
  }

  const stop = () => {
    clearTimeout(timer);
    trying = false;
  };

  function tryNow() {
    trying = true;
    timer = setTimeout(() => {
      stop();
      ui.hush();
      update();
    }, TRYING);
    tools.retry();
    update();
  }

  function buttons(back) {
    const address = kind === 'address';
    const again = button(address && !back ? 'fr-b cn-end fr-prime' : 'fr-b cn-end', 'Pair again', {
      onTap: () => openStart('again').catch(() => {
        unhad = true;
        update();
      }),
    });
    if (back) return [again, button('fr-b fr-prime fr-grow cn-try', 'Back to the deck', { onTap: () => tools.close() })];
    if (trying) {
      return [again, el('button', { class: 'btn fr-wait', type: 'button', disabled: true }, 'Trying',
        el('small', {}, 'Up to ten seconds'))];
    }
    return [again, button(`fr-b fr-grow cn-try${address ? '' : ' fr-prime'}`, 'Try now', { onTap: tryNow },
      { icon: 'retry' })];
  }

  // Two refusals say that the address is no longer the computer's.
  const kindOf = ({ link, refused }) => {
    if (link !== 'on' && (refused === 'address' || refused === 'attempts')) return 'address';
    if (TAILNET) return 'tailscale';
    return SECURE ? 'private' : 'wifi';
  };

  function update() {
    const data = tools.data();
    const back = data.link === 'on';
    ui.update();
    if (back) {
      stop();
      unhad = false;
    } else since = data.lostAt ?? since;
    // Once the connection is back, what was read stays.
    if (!kind || (!back && kind !== kindOf(data))) {
      kind = kindOf(data);
      read();
    }
    const at = since ? tools.clock(since) : '';
    // A last time is named only for a computer that this page has heard from.
    const last = data.hello ? at : '';
    const now = JSON.stringify([kind, back, trying, unhad, at, last, data.host]);
    if (now === drawn) return;
    drawn = now;
    if (back) ui.title('Connected again');
    else ui.title(["Can't reach ", el('bdi', {}, data.host)], at && `since ${at}`);
    const held = [...column.querySelectorAll('button')].indexOf(document.activeElement);
    // After a "Pair again" that found nothing, what to do stands where the last time stood: the column has no room
    // for both.
    const pane = unhad ? [el('div', { class: 'cap' }, "Can't pair from here"), el('p', {}, AWAY)] : [
      last && el('div', { class: 'cap' }, 'Last connected'),
      last && el('div', { class: 'val' }, el('time', {}, last)),
      !back && el('p', {}, 'Until it is back, answer requests at the computer.')];
    column.replaceChildren(el('div', { class: 'pane cn-last', hidden: back && !last }, ...pane), ...buttons(back));
    // A keyboard stays on the button it was on, or goes to the last that can be used.
    if (held >= 0) {
      const drawnNow = [...column.querySelectorAll('button')];
      (drawnNow[held]?.disabled === false ? drawnNow[held] : drawnNow.findLast((one) => !one.disabled))?.focus();
    }
    let heard = trying ? 'Trying' : '';
    if (unhad) heard = AWAY;
    if (back) heard = 'Connected again';
    if (said.textContent !== heard) said.textContent = heard;
  }

  update();

  return {
    update,
    destroy() {
      stop();
      part?.destroy();
      ui.destroy();
    },
  };
}
