// The idle clock: back to the deck and quiet after two minutes, and rest where the person switched it on. One clock,
// begun anew by every touch, key and turn of the wheel, and by coming back to the page. The rest view shows the time
// and counts: nothing a person or a project is called.

import { named } from '/s/shared/card.js';
import { el } from '/s/shared/dom.js';
import { mark, symbol } from '/s/shared/symbols.js';

const QUIET = 2 * 60000; // ms without a touch
const REST = 20 * 60000;
const SLEEP = 2 * 3600000; // after which the screen may sleep
const AWAY = 30 * 60000; // and ms without the computer after which it may, too
const MOST = 99;

const few = (n) => (n > MOST ? `${MOST}+` : String(n));

export function createRest(tools) {
  const { body } = document;
  const ended = new AbortController();
  let touched = performance.now();
  let stage = ''; // '', 'quiet', 'rest' or 'away', as body[data-rest] says it
  let left = false; // the pages have gone back since the last touch
  let asleep = false; // the screen has been let go since the last touch
  let down = false; // a finger is on the rest view
  let styled = false; // its stylesheet is there: before that the deck stays as it is
  let had = null; // what had the keyboard when rest began
  let timer;
  let minute;
  // Where the rest view stands, and which way it goes next: 24 px across and 16 px up and down.
  let x = 0;
  let y = 0;
  let dx = 1;
  let dy = 1;

  const link = el('link', {
    rel: 'stylesheet',
    href: '/s/extra/rest.css',
    onLoad: () => {
      styled = true;
      settle();
    },
  });

  const clock = el('div', { class: 'clock' });
  const day = el('div', { class: 'day' });
  const mic = el('div', { class: 'r-on' }, symbol('mic'), 'Mic live');
  const count = (status, sign, word) => {
    const number = el('b');
    return { status, number, node: el('div', { class: 'r-c' }, number, el('span', {}, sign, word)) };
  };
  const counts = [
    count('busy', el('i', { class: 'r-ring' }), 'working'),
    count('failed', mark('cross'), 'failed'),
    count('done', mark('tick'), 'done'),
  ];
  const jobs = el('div', { class: 'r-counts' }, counts.map((one) => one.node));
  const waits = el('span');
  const need = el('div', { class: 'r-need' }, el('i', { class: 'r-ring' }), waits);
  const reach = el('b');
  const since = el('span');
  const lost = el('div', { class: 'r-lost' }, reach, since);
  const none = el('div', { class: 'r-none' }, 'No sessions');
  const group = el('div', { class: 'r-body' }, el('div', { class: 'r-when' }, clock, day, mic), jobs, need, lost, none);
  // It wears no look: it is the same in all of them.
  const view = el('section', {
    class: 'restview dk', 'aria-label': 'The deck at rest', tabindex: '-1', hidden: true,
  }, group);

  // A request that this phone can answer.
  const asked = () => {
    const { link: state, approvals } = tools.data();
    return state === 'on' && approvals.items.length > 0 && tools.can('approve');
  };
  const resting = () => stage === 'rest' || stage === 'away';

  function paint(idle) {
    const data = tools.data();
    const away = stage === 'away';
    const now = new Date();
    const written = tools.clock(now.getTime());
    // AM or PM stands small beside the digits.
    const [, time = written, half] = /^(.*\d)\s*(\D+)$/.exec(written) ?? [];
    clock.replaceChildren(time, half ? el('small', {}, half) : '');
    const weekday = now.toLocaleDateString(undefined, { weekday: 'short' });
    day.textContent = `${weekday} ${now.toLocaleDateString(undefined, { day: 'numeric', month: 'long' })}`;

    const sessions = data.state?.sessions ?? [];
    const many = (status) => sessions.filter((one) => one.status === status).length;
    for (const { status, number, node } of counts) {
      const n = many(status);
      number.textContent = few(n);
      node.classList.toggle('zero', !n);
      node.classList.toggle('bad', status === 'failed' && n > 0);
    }
    const waiting = many('waiting');
    waits.textContent = `${few(waiting)} ${waiting === 1 ? 'waits' : 'wait'} at the computer`;
    const audio = data.state?.audio;
    // Without the computer nothing of what it said last is shown as true.
    mic.hidden = away || !(audio?.hasMic && !audio.micMuted);
    jobs.hidden = away || !sessions.length;
    need.hidden = away || !waiting;
    none.hidden = away || sessions.length > 0;
    lost.hidden = !away;
    if (away) {
      const computer = named(data.host, '') ? el('bdi', {}, data.host) : 'the computer';
      reach.replaceChildren(mark('lost'), "Can't reach ", computer);
      const sleeps = Math.min(data.lostAt + AWAY, now.getTime() + SLEEP - idle);
      since.textContent = `Since ${tools.clock(data.lostAt)}. The screen may sleep from ${tools.clock(sleeps)}.`;
    }

    // Each minute a jump of one or two pixels, so that no line stays on the same ones for hours.
    const at = Math.floor(now.getTime() / 60000);
    if (at === minute) return;
    minute = at;
    if (Math.abs(x + 2 * dx) > 12) dx = -dx;
    if (Math.abs(y + dy) > 8) dy = -dy;
    x += 2 * dx;
    y += dy;
    group.style.setProperty('--sx', `${x}px`);
    group.style.setProperty('--sy', `${y}px`);
  }

  function show(next) {
    if (next === stage) return;
    const was = resting();
    stage = next;
    if (next) body.dataset.rest = next;
    else delete body.dataset.rest;
    if (resting() && !was) {
      had = document.activeElement;
      view.hidden = false;
      view.focus();
    } else if (!resting() && was) {
      view.hidden = true;
      // The keys come back where a finger may still be.
      tools.hushDeck();
      had?.focus?.({ preventScroll: true });
    }
  }

  // What the time since the last touch asks for, and no more than that.
  function settle() {
    if (document.hidden || (down && !asked())) return;
    const data = tools.data();
    const idle = performance.now() - touched;
    // A retry does not bring the counts back for its moment.
    const gone = data.link === 'lost' || (data.link === 'trying' && stage === 'away');
    const switched = tools.choices.rest.on();
    let next = '';
    if (styled && idle >= QUIET && !asked()) {
      // A page that had to stay is not covered.
      const rests = idle >= REST && switched && !!data.hello?.keepAwake && tools.awake.ok
        && !document.getElementById('layers').childElementCount;
      if (!rests) next = 'quiet';
      else next = gone ? 'away' : 'rest';
    }
    // Back to the deck: once the two minutes are over, and again when quiet comes after them, as when the request that
    // had kept its page is answered.
    if (idle >= QUIET && (!left || (next && !stage))) {
      left = true;
      tools.closePages();
    }
    show(next);
    if (resting()) paint(idle);
    const lostFor = gone ? Date.now() - data.lostAt : -1;
    // Only an unattended deck lets go of the screen. The next touch keeps it on again.
    if (!asleep && switched && (idle >= SLEEP || (idle >= QUIET && lostFor >= AWAY))) {
      asleep = true;
      tools.awake.stop();
    }
    // The next thing to happen: a stage, the screen, or a minute. The time passed is read when the timer fires, so a
    // phone that slept neither misses a stage nor gets one twice.
    clearTimeout(timer);
    const ahead = [QUIET - idle, REST - idle, SLEEP - idle, AWAY - lostFor, 60000 - (Date.now() % 60000)];
    timer = setTimeout(settle, Math.min(...ahead.filter((ms) => ms > 0)) + 20);
  }

  function touch() {
    touched = performance.now();
    left = false;
    asleep = false;
    down = false;
    settle();
  }

  const heard = { capture: true, passive: true, signal: ended.signal };
  // A quiet deck takes the touch as any deck does. A resting one takes the whole of it, and no key gets any.
  addEventListener('pointerdown', () => {
    if (resting()) down = true;
    else touch();
  }, heard);
  for (const type of ['pointerup', 'pointercancel']) addEventListener(type, () => down && touch(), heard);
  addEventListener('wheel', touch, heard);
  addEventListener('keydown', (e) => {
    if (resting()) {
      e.preventDefault();
      e.stopImmediatePropagation();
    }
    touch();
  }, { capture: true, signal: ended.signal });
  // A screen reader's activation comes with no pointer.
  view.addEventListener('click', touch);
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) clearTimeout(timer);
    else touch();
  }, { signal: ended.signal });

  document.head.append(link);
  body.append(view);
  settle();

  return {
    update: settle,
    destroy() {
      clearTimeout(timer);
      ended.abort();
      delete body.dataset.rest;
      view.remove();
      link.remove();
    },
  };
}
