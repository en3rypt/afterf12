// What became of a request, and what waits next. It sends nothing, and it stays until a touch: the next request opens
// only when it is asked for.

import { agent, button } from '/s/extra/frame.js';
import { headed, named } from '/s/shared/card.js';
import { el } from '/s/shared/dom.js';
import { mark } from '/s/shared/symbols.js';

const NOTHING = 'Nothing was sent from this phone.';
const LINE = 60; // characters of a command that the sentence may carry

// m:ss until at.
const left = (at, now) => {
  const s = Math.max(0, Math.ceil((at - now) / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
};

// What the program knows of what happens now.
function runs(item, name, host) {
  if (item.kind === 'plan') return [`${name} starts to work.`];
  if (item.kind !== 'tool' || item.bodyKind !== 'command') return [`${name} goes on.`];
  const command = item.body.replace(/\n$/, '');
  const short = !command.includes('\n') && [...command].length <= LINE;
  return [short ? el('bdi', {}, command) : 'It', ' runs on ', host, ' now.'];
}

// The sign, its tone, the heading and the paragraphs under it.
function told(item, { state, choice, reason, labels }, name, host) {
  let said = state === 'phone' ? choice : state;
  if (state === 'handed' || state === 'left') said = 'release';
  const why = reason ? [el('bdi', {}, reason)] : null;
  const back = ['back', 'an-quiet', 'Sent back', [`${name} keeps planning.`], why];
  switch (said) {
    case 'allow':
    case 'always':
      return ['tick', 'fr-ok', 'Approved', [...runs(item, name, host),
        said === 'always' ? ' It won\'t ask for this again in this session.' : '']];
    case 'deny':
    case 'reason':
      if (item.kind === 'question') return ['skip', 'an-quiet', 'Skipped', [`${name} goes on without an answer.`]];
      if (item.kind === 'plan') return back;
      if (why || said === 'reason') return ['cross', 'an-quiet', 'Denied, with your reason', why];
      return ['cross', 'an-quiet', 'Denied', [`${name} goes on without it. It may ask again.`]];
    case 'stop':
      return ['stop', 'an-quiet', 'Denied and stopped', [`${name} has stopped. You go on at the computer.`]];
    case 'answer': {
      // One entry for each question, its chosen labels together.
      const chosen = (labels ?? []).map((one) => `${[one].flat().join(', ')}.`).join(' ');
      return ['tick', 'fr-ok', 'Answer sent', chosen ? [el('bdi', {}, chosen)] : null];
    }
    case 'release':
      return ['computer', 'an-quiet', 'Sent to the computer', ['It asks there now. Nothing was decided.']];
    case 'computer':
      return ['computer', 'an-quiet', 'Answered at the computer', [NOTHING]];
    case 'other':
      return ['phone', 'an-quiet', 'Answered on another phone', [NOTHING]];
    case 'time':
      return ['clock', 'an-quiet', 'The time is up', ['The computer asks now. Nothing was decided.']];
    case 'ended':
      return ['cross', 'an-quiet', 'The session ended', ['Its request is gone.']];
    case 'forbidden':
      return ['warn', 'an-quiet', 'This phone may not answer any more',
        ['That was changed on ', host, '. Nothing was sent.']];
    default:
      return ['cross', 'an-quiet', 'No longer waiting', [NOTHING]];
  }
}

export function mountAfter(main, tools, {
  item, how, next, turn,
}) {
  const computer = tools.data().host ?? '';
  const host = named(computer, '') ? el('bdi', {}, computer) : 'the computer';
  const [sign, tone, title, ...lines] = told(item, how, agent(item.source), host);

  const icon = mark(sign);
  icon.classList.add(tone);
  const heading = el('h1', { tabindex: '-1' }, title);
  const say = el('div', { class: 'fr-say an-say', role: 'status' }, icon, heading,
    lines.filter(Boolean).map((words) => el('p', {}, words)));
  const sheet = el('div', { class: 'sheet' }, say);
  const side = el('div', { class: 'fr-col' });

  const deck = (kind) => button(kind, 'Back to the deck', { onTap: () => tools.closePages() });
  let shown; // the ID of the next one as drawn, or ''
  let time; // its time left

  // The column follows the list. Only the words change by themselves.
  function update() {
    const may = how.state !== 'forbidden';
    const other = may ? next() : null;
    const id = other?.id ?? '';
    if (id !== shown) {
      shown = id;
      time = null;
      if (!other) {
        side.replaceChildren(
          el('div', { class: 'pane fr-grow' },
            el('div', { class: 'an-kind' }, may ? 'Nothing else waits' : 'Answer at the computer')),
          deck('fr-b fr-prime'),
        );
      } else {
        time = other.both ? null : el('time', {});
        const clock = time && el('div', { class: 'an-left' }, mark('clock'), time);
        side.replaceChildren(
          el('div', { class: 'cap' }, 'Next'),
          el('div', { class: 'pane an-next' },
            el('div', { class: 'an-kind' }, el('bdi', {}, headed(other.title))),
            el('div', { class: 'an-who' }, el('bdi', {}, other.session), ' · ', el('bdi', {}, other.project)),
            clock || ''),
          button('fr-need fr-grow an-read fr-big', 'Read the next one', { onTap: () => turn(other.id) }),
          deck('fr-b'),
        );
      }
    }
    if (time) {
      // Without a connection nobody knows when it goes to the computer.
      time.parentElement.style.setProperty('visibility', tools.data().link === 'on' ? '' : 'hidden');
      const words = left(other.expiresAt, tools.now());
      if (time.textContent !== words) time.textContent = words;
    }
  }

  main.classList.add('fr-side');
  main.append(sheet, side);
  update();
  const tick = setInterval(update, 500);
  // The button that was pressed is gone: the heading says what happened.
  heading.focus({ preventScroll: true });

  return {
    title: [item.session, el('bdi', {}, item.project)],
    update,
    destroy() {
      clearInterval(tick);
      sheet.remove();
      side.remove();
      main.classList.remove('fr-side');
    },
  };
}
