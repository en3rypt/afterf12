// "Alerts and rest screen": this phone's own switches. A switch shows what is so now.

import {
  page, panel, reading, ready, switchRow,
} from '/s/extra/frame.js';
import { canBuzz } from '/s/phone/feel.js';
import { isIOS, SECURE, store } from '/s/phone/pair.js';
import { el } from '/s/shared/dom.js';

export { ready };

const LEARNED = 600; // ms after which the phone has said whether it keeps the screen on

const what = (label, small) => el('span', { class: 'what' }, label, small && el('small', {}, small));

export function mount(box, tools) {
  const frame = page(box, tools, { title: 'Alerts and rest screen', second: 'on this phone only' });
  const { choices } = tools;
  let later;

  // The switches of what this phone keeps, each with what keeps it.
  const kept = [];
  const choice = (chosen, label, then, small) => {
    const node = switchRow(label, {
      on: chosen.on,
      small,
      change: (want) => {
        if (want !== chosen.on()) {
          chosen.toggle();
          then?.(want);
        }
        return chosen.on();
      },
    });
    kept.push([chosen, node]);
    return node;
  };

  // "Alert when done" also says what the computer sends to a locked phone, where this phone has that on.
  const tellComputer = () => SECURE && store.get('deck.push') && import('/s/extra/push.js')
    .then((push) => push.agree({ hello: tools.data().hello, act: tools.act, done: choices.done.on() }), () => {});

  const alerts = reading('row', {},
    canBuzz() && choice(choices.buzz, 'Vibration'),
    // Turning it on lets the person hear it once.
    choice(choices.sound, 'Sound', (on) => on && tools.play('call'), isIOS && "An iPhone's browser can't vibrate"),
    choice(choices.done, 'Alert when done', tellComputer));

  const rest = switchRow('Rest screen after 20 minutes', {
    on: false,
    small: 'The keys give way to a large clock and the counts of your sessions. A touch brings the keys back and presses nothing.',
    change: () => {
      choices.rest.toggle();
      if (choices.rest.on()) {
        // Asked for in the tap itself. A refusal is learned a moment later.
        tools.awake.start();
        clearTimeout(later);
        later = setTimeout(paint, LEARNED);
      }
      paint();
      return rest.getAttribute('aria-checked') === 'true';
    },
  });
  const always = el('div', { class: 'row' },
    what('Goes quiet after 2 minutes', 'The keys dim and stay where they are. They work at the first touch.'),
    el('em', {}, 'Always'));
  const idle = reading('row', {}, always, rest);
  const fine = el('p', { class: 'fine' });

  function paint() {
    for (const [chosen, node] of kept) node.setAttribute('aria-checked', String(chosen.on()));
    const { hello } = tools.data();
    // The computer may not ask for the screen to be kept on at all, and a phone may refuse it.
    const asked = !hello || !!hello.keepAwake;
    const allowed = tools.awake.ok;
    rest.disabled = !(asked && allowed);
    rest.classList.toggle('fr-dim', rest.disabled);
    rest.setAttribute('aria-checked', String(!rest.disabled && choices.rest.on()));
    let words = 'Rest needs the screen kept on.';
    if (asked) words += allowed ? ' This phone allows it.' : ' This phone does not allow it.';
    if (fine.textContent !== words) fine.textContent = words;
  }

  frame.main.classList.add('fr-two', 'own');
  frame.main.append(
    panel('Alerts', alerts, el('p', { class: 'fine' }, 'Alerts work while the deck is open.')),
    panel('When nobody touches the deck', idle, fine));
  paint();

  return {
    update() {
      frame.update();
      paint();
    },
    destroy() {
      clearTimeout(later);
      alerts.destroy();
      idle.destroy();
      frame.destroy();
    },
  };
}
