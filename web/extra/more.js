// The second page of an answer: a denial with a reason, or a rule that is allowed until the session ends. It has no way
// of its own to the computer: every answer leaves through the parts of the request's page, and only by a touch.

import {
  agent, button, holdButton, reading, row,
} from '/s/extra/frame.js';
import { el } from '/s/shared/dom.js';
import { mark } from '/s/shared/symbols.js';

const SAID = 2000; // ms for which a row says why its reason was not taken
const EDITS = 'file edits, and commands such as mv and cp'; // the program's label for "accept edits"

// What is denied or sent back, as it is said beside the reasons: a plan by its first line, a change by the names of its
// files, everything else as it was read.
function denying(item) {
  if (item.kind === 'plan') return (item.body.split('\n').find((line) => line.trim()) ?? '').replace(/^#{1,6} /, '');
  if (item.bodyKind !== 'diff') return item.body;
  return item.body.split('\n').filter((line) => line.startsWith('@ ')).map((line) => line.slice(2)).join('\n');
}

// A rule's words and, where the words alone make it sure, what they cover. A command is only called exact when it is the
// very command the person has just read.
function described(label, item) {
  if (label === EDITS) {
    return { words: 'File edits, and commands such as mv and cp', under: ['In this session\'s folder'] };
  }
  // A folder of the session, never one from / or ~: "Every file in" would not say where that is.
  const folder = /^(?:(?:Read|Edit|Write) )?([^/~*?[\s][^*?[]*)\/\*\*$/.exec(label)?.[1];
  const exact = item.bodyKind === 'command' && label === item.body;
  let under = null;
  if (exact) under = ['Exactly this command'];
  else if (folder) under = ['Every file in ', el('bdi', {}, folder), ' and below'];
  return { words: label, code: true, exact, under };
}

export function mountMore(main, tools, { item, kind, parts }) {
  const name = agent(item.source);
  const sheet = el('div', { class: 'sheet' });
  const side = el('div', { class: 'fr-col' });
  const sending = new Set(); // what sends: flat while no answer may be given
  const observers = [];
  let part; // what is read
  let note = null;
  let holding = null; // the button a finger holds: the others wait
  let asked = false; // a reason is on its way: the rows stay, so that it can be answered in its own
  let again; // the list, drawn anew after a row has said why

  function paint() {
    const free = parts.free();
    for (const control of sending) {
      const flat = !free || (holding !== null && control !== holding);
      control.disabled = flat;
      // A button is outlined when flat; in a row only the words step back.
      control.classList.toggle(control.classList.contains('row') ? 'an-dim' : 'fr-dim', flat);
    }
    const next = parts.note();
    if (next?.textContent === note?.textContent) return;
    note?.remove();
    note = next;
    if (note) sheet.prepend(note);
  }

  // Every answer of this page leaves here. It gives back what the computer said against it, if that is told.
  async function send(decision, more) {
    const sent = parts.send(decision, more);
    paint();
    const refused = await sent;
    paint();
    return refused;
  }

  const held = (decision, more) => {
    tools.buzz('hold');
    send(decision, { held: true, ...more });
  };

  // ---- A denial ----

  function deny() {
    const plan = item.kind === 'plan';
    let shown; // the reasons as drawn
    part = reading('reason');
    const cap = el('div', { class: 'cap' }, 'Tap one. The agent reads it and goes on.');
    const none = el('div', { class: 'fr-say an-say' },
      el('h1', {}, 'No reasons yet'),
      el('p', {}, 'Write them on the computer, under Shared. They then appear here.'));

    const without = plan
      ? button('fr-b', 'Keep planning', { onTap: () => send('deny') })
      : button('no', 'Deny without a reason', { onTap: () => send('deny') });
    sending.add(without);

    let stop = null;
    if (item.stop) {
      const label = plan ? `Stop ${name}` : `Deny and stop ${name}`;
      stop = holdButton('fr-b fr-red', label, () => held('deny', { interrupt: true }));
      sending.add(stop);
      const words = stop.querySelector('span');
      const hint = stop.querySelector('em');
      const pressed = new MutationObserver(() => {
        const down = stop.getAttribute('data-press') === 'hold';
        words.textContent = down ? 'Keep holding' : label;
        hint.hidden = down;
        holding = down ? stop : null;
        paint();
      });
      pressed.observe(stop, { attributeFilter: ['data-press'] });
      observers.push(pressed);
    }

    function reason({ id, text }) {
      const node = row(el('bdi', {}, text), {
        onTap: async () => {
          asked = true;
          const refused = await send('deny', { reasonId: id });
          // A reason the computer has dropped since says so in its own row, then the list is as it is now.
          if (refused?.code !== 'notfound') {
            asked = false;
            draw();
            return;
          }
          node.querySelector('.what').textContent = refused.message;
          node.classList.add('fr-bad');
          again = setTimeout(() => {
            asked = false;
            shown = undefined;
            draw();
            paint();
          }, SAID);
        },
      });
      node.classList.add('an-reason');
      node.append(mark('send'));
      return node;
    }

    // The reasons as they are now.
    function draw() {
      const reasons = tools.data().approvals?.reasons ?? [];
      const now = JSON.stringify(reasons);
      if (asked || now === shown) return;
      shown = now;
      for (const old of part.box.querySelectorAll('.an-reason')) sending.delete(old);
      const rows = reasons.map(reason);
      for (const node of rows) sending.add(node);
      part.box.replaceChildren(...rows);
      sheet.replaceChildren(...(reasons.length ? [cap, part.node] : [none]));
      note = null; // the sheet's content is new
    }

    const denied = el('div', { class: 'pane an-what', tabindex: '0' },
      el('div', { class: 'cap' }, plan ? 'You send back' : 'You deny'),
      el('div', { class: 'an-cmd' }, el('bdi', {}, denying(item))));
    side.append(...[parts.waits, denied, without, stop].filter(Boolean));

    const title = plan
      ? ['Keep planning', el('span', {}, 'with a reason · ', el('bdi', {}, item.session))]
      : ['Deny, with a reason', el('bdi', {}, item.session)];
    return { title, draw };
  }

  // ---- A rule ----

  // One rule: read it whole, then hold the large button.
  function one(rule) {
    const { words, exact } = described(rule.label, item);
    let read = false;
    part = reading('line', {
      gate: true,
      onRead: () => {
        read = true;
        parts.repaint();
      },
      onGap: () => parts.repaint(),
    },
    el('div', { class: 'cap' }, 'In this session only'),
    el('h1', {}, exact ? 'Always allow this command' : 'Always allow this'),
    el('div', { class: 'codebox' },
      el('div', { class: 'ln' }, el('span', {}, '1'), el('span', {}, el('bdi', {}, words))),
      exact ? el('div', { class: 'end' }, el('span', { 'data-end': '' }, 'End of the command')) : null),
    exact
      ? el('p', { class: 'an-under' }, 'Claude Code stops asking for exactly this command until the session ends. Any other command still asks.')
      : [el('p', { class: 'an-under' }, 'Claude Code stops asking for this until the session ends.'),
        // An end mark of its own, narrow: the words above are as wide as the part.
        el('i', { class: 'an-end', 'data-end': '' })]);
    sheet.append(part.node);

    // The large button stays shut until the rule has been on the screen.
    const large = parts.big(() => (read ? {
      label: 'Hold to allow',
      small: 'Approves this request too',
      hold: true,
      act: () => send('always', { held: true, suggestion: rule.index }),
    } : {
      label: 'Always allow',
      small: part.gap ? 'Some lines went by unseen' : 'Read to the end first',
      shut: true,
    }));
    side.append(parts.waits, large, button('fr-b', 'Back to the request', { onTap: () => tools.back() }));
  }

  // Several rules: each is held by itself, and only while all of it is on the screen.
  function several(rules) {
    const whole = (node) => {
      const own = node.getBoundingClientRect();
      const box = part.box.getBoundingClientRect();
      const view = visualViewport;
      return own.height > 0 && own.top >= Math.max(box.top, view.offsetTop) - 1
        && own.bottom <= Math.min(box.bottom, view.offsetTop + view.height) + 1;
    };
    const rows = rules.map((rule) => {
      const { words, code, under } = described(rule.label, item);
      const node = holdButton('an-rule', words, () => {
        if (whole(node)) held('always', { suggestion: rule.index });
      });
      node.classList.remove('btn');
      node.classList.add('row');
      const what = node.querySelector('span');
      what.classList.add('what');
      what.replaceChildren(...[
        code ? el('code', {}, el('bdi', {}, words)) : el('bdi', {}, words),
        under && el('small', {}, ...under),
      ].filter(Boolean));
      sending.add(node);
      return node;
    });
    part = reading('row', {}, ...rows);
    // A finger or a key on a rule that is partly out of sight starts nothing; a tap brings the rule into view.
    for (const type of ['pointerdown', 'click']) {
      part.box.addEventListener(type, (e) => {
        const node = e.target.closest('.an-rule');
        if (!node || whole(node)) return;
        e.stopPropagation();
        if (type === 'click') node.scrollIntoView({ block: 'nearest' });
      }, true);
    }
    sheet.append(el('div', { class: 'cap' }, 'Hold one. It holds until the session ends.'), part.node);
    side.append(parts.waits, button('fr-b fr-foot', 'Back to the request', { onTap: () => tools.back() }));
  }

  function always() {
    // A rule that can't be read whole is not offered.
    const rules = item.truncated || item.cut?.includes('rule') ? [] : item.always;
    if (rules.length === 1) {
      one(rules[0]);
    } else if (rules.length) {
      several(rules);
    } else {
      sheet.append(el('p', {}, 'The rule is too long to show whole.'));
      side.append(parts.waits, button('fr-b fr-foot', 'Back to the request', { onTap: () => tools.back() }));
    }
    return { title: ['Always allow', el('bdi', {}, item.session)] };
  }

  const { title, draw } = kind === 'always' ? always() : deny();
  // The columns are the frame's: the panel, and beside it the answers. .own gives the rows of a list.
  main.classList.add('own', 'fr-side');
  main.append(sheet, side);
  draw?.();
  paint();

  return {
    title,
    update() {
      draw?.();
      paint();
    },
    destroy() {
      clearTimeout(again);
      part?.destroy();
      for (const observer of observers) observer.disconnect();
      sheet.remove();
      side.remove();
      main.classList.remove('own', 'fr-side');
    },
  };
}
