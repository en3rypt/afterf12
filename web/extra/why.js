// Why a key did not do what it should: what a macro that failed printed, why a press was refused, or that nobody knows
// whether it ran.

import {
  button, holdButton, page, reading, ready,
} from '/s/extra/frame.js';
import { named } from '/s/phone/card.js';
import { el } from '/s/shared/dom.js';

export { ready };

const time = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' });

// What can be done next, by the program's sentence.
const NEXT = {
  'The Mac is locked': 'Unlock it, then try again.',
  'A key is held on the Mac': 'Let it go, then try again.',
  'Not allowed on this Mac': 'On the computer, open Settings and allow keys to type.',
  'Stopped: another app came forward': 'Part of it may have been typed. Look there first.',
  'Still typing': 'Wait until it has ended.',
  'This key isn\'t finished': 'Finish it on the computer, under Deck.',
  'App not found': 'It was moved or removed. Choose it again on the computer.',
  'Not allowed on this phone': 'Change it on the computer, under Phones.',
  'Turn this on in the editor first': 'On the computer, open the key and turn it on.',
  'Too many macros running': 'Wait until one has ended.',
  'Shortcut failed': 'Run it once on the computer.',
  'This key no longer exists': 'It was removed on the computer.',
  'This macro no longer exists': 'It was removed on the computer.',
};

function nextAction(message, code, computer) {
  if (message === 'A password field is active') return ['Nothing was typed. Leave the field on ', computer, ', then try again.'];
  if (message.startsWith('Only in ')) return 'Bring that app to the front, then try again.';
  if (Object.hasOwn(NEXT, message)) return NEXT[message];
  return code === 'limited' ? 'Wait a moment.' : 'Try again, or look at the computer.';
}

const WHEN = { run: 'failed at', key: 'not done at', unsure: 'sent at' };

// kind: 'run' (with load, which gives the run's output), 'key' (a refused press) or 'unsure'. again repeats the press;
// hold says that the key needs one.
export function mountWhy(box, {
  name, hold, kind, message = '', code, at, load, again, close, back, computer, buzz,
}) {
  const when = at ? `${WHEN[kind]} ${time.format(at)}` : '';
  const frame = page(box, {
    back, title: name, second: when, close, computer,
  });
  // A name too long for a sentence gives way to what it is; the bar has it.
  const there = () => (named(computer ?? '', '') ? el('bdi', {}, computer) : 'the computer');

  // Only a touch repeats a press, and only once.
  let went = false;
  const go = () => {
    if (went) return;
    went = true;
    close();
    again();
  };
  const control = (label) => (hold
    ? holdButton('fr-b fr-act', label, () => {
      buzz?.('hold');
      go();
    }, { net: true })
    : button(kind === 'unsure' ? 'fr-b fr-act' : 'fr-b fr-prime', label, { onTap: go }, { net: true }));

  const part = reading('line');
  frame.main.classList.add('fr-side');
  frame.main.append(
    el('div', { class: 'sheet' }, part.node),
    el('div', { class: 'fr-col fr-end ru-foot' },
      kind === 'unsure' && el('div', { class: 'pane' }, el('div', { class: 'cap' }, 'This key'),
        el('div', { class: 'ru-say' }, 'Pressed again, it runs again.')),
      control({ run: 'Run again', key: 'Try again', unsure: 'Press again' }[kind])),
  );
  const show = (...kids) => part.box.replaceChildren(...kids.filter(Boolean));
  const head = (title, ...text) => [el('h2', {}, title), text.length > 0 && el('p', {}, text)];

  let gone = false;
  let missed = false; // the output could not be had: asked again when the computer is there
  let slow;

  // A macro that failed: the program's sentence, and the last lines that the run printed.
  async function output() {
    // Said as "Failed" where all that is known is a code.
    const told = (sentence) => {
      const number = /^Exit code \d+$/.test(sentence);
      return { title: !sentence || number ? 'Failed' : sentence, lead: number ? `${sentence}. ` : '' };
    };
    const { title, lead } = told(message);
    missed = false;
    show(...head(title));
    slow = setTimeout(() => show(...head(title, 'Loading')), 400);
    try {
      const detail = await load();
      if (gone) return;
      const run = told(detail.error || message);
      const lines = detail.tail ?? [];
      show(...head(run.title, run.lead + (lines.length ? 'These are the last lines it printed.' : 'It printed nothing.')),
        lines.length > 0 && el('div', { class: 'codebox ru-out' },
          lines.map((line) => el('div', { class: 'ru-line' }, line)),
          el('div', { class: 'end' }, el('span', { 'data-end': true }, 'End of the output'))));
    } catch (error) {
      if (gone) return;
      if (error.code === 'notfound') {
        frame.title(name);
        show(el('div', { class: 'fr-say' }, head('The output is gone', 'It is kept for ten minutes.')));
      } else {
        missed = true;
        show(...head(title, lead.trim()), el('p', {}, error.message));
      }
    } finally {
      clearTimeout(slow);
    }
  }

  if (kind === 'run') output();
  else if (kind === 'key') show(...head(message, ...[nextAction(message, code, there())].flat()));
  else show(...head('Not sure whether it ran', 'The connection dropped before ', there(), ' answered. Look there first.'));

  return {
    update(link) {
      frame.link(link);
      if (link === 'on' && missed) output();
    },
    destroy() {
      gone = true;
      clearTimeout(slow);
      part.destroy();
      frame.destroy();
    },
  };
}
