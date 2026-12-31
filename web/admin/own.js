// The own-certificate connection: the setup as steps, the states once it is on
// and those in which the certificate can't be used, and the reminder to remove it
// from the phone. Also the three columns of a setup, and the questions before
// phones are removed, which both private kinds use.

import { el } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { ask, cannot, drawer, iconButton, note } from './parts.js';

const POLL = 1000;
const TICK = 250;
const LAST_DAYS = 30 * 24 * 60 * 60 * 1000;

// What the program says when a switch of the connection could not be saved.
const NOT_SAVED = 'The change couldn\'t be saved. Nothing was switched.';
const PHONES_LOST = 'The change couldn\'t be saved, and the phones were removed. Pair them again.';

const NO_NETWORK = 'Connect this computer to Wi-Fi first';
const NO_LOAD = 'Doesn\'t it load? Check that the phone is on this Wi-Fi. On Android 17, Chrome may also need '
  + 'the "Nearby devices" permission: in the phone\'s Settings, open Apps, Chrome, Permissions.';
const WAITING = 'Waiting for the phone to trust the certificate';
const SEEN = 'A phone trusts the certificate. Now compare the numbers.';
// Why the certificate can't be used, by state.
export const UNUSABLE = {
  moved: 'Own certificate, but made for another network. Phones can\'t connect here. The Wi-Fi port stays closed.',
  ended: 'The certificate has ended. Phones can\'t connect. The Wi-Fi port stays closed.',
  broken: 'The certificate file can\'t be read. Phones can\'t connect. The Wi-Fi port stays closed.',
};
const COUNTS = ['No', 'One', 'Two', 'Three', 'Four'];
const IS = { done: 'done', now: 'this step', next: 'to come', failed: 'failed' };

const day = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', year: 'numeric' });

export const button = (label, onClick, attrs) => el('button', {
  type: 'button', class: 'btn', onClick, ...attrs,
}, label);

// A button whose act is asked first. The question comes into a place of its own,
// for under the buttons; its way out, or the button once more, takes it back.
export function questioned(node, question) {
  const place = el('div', { class: 'ask-place' });
  const hush = () => {
    place.replaceChildren();
    node.setAttribute('aria-expanded', 'false');
  };
  hush();
  node.addEventListener('click', () => {
    if (node.getAttribute('aria-disabled') === 'true') return;
    if (place.firstChild) {
      hush();
      return;
    }
    const { onGo, ...rest } = question();
    const card = node.closest('.card, .st');
    node.setAttribute('aria-expanded', 'true');
    place.append(ask({
      ...rest,
      onGo: async () => {
        await onGo();
        // What had the focus is drawn anew.
        if (document.activeElement !== document.body) return;
        [...card.querySelectorAll('button')]
          .find((each) => !each.disabled && each.getClientRects().length > 0)?.focus();
      },
      onStay: () => {
        hush();
        node.focus();
      },
    }));
  });
  return [node, place];
}

// The names of phones in words: the first four by name, the others counted.
export function joined(names) {
  const all = names.slice(0, 4).map((name) => el('span', { class: 'ph-who' }, name));
  if (names.length > all.length) all.push(`${names.length - all.length} more`);
  return all.flatMap((each, i) => {
    if (i === 0) return [each];
    return [i === all.length - 1 ? ' and ' : ', ', each];
  });
}

// What a change of the connection does to the paired phones, as lines of a
// question. names is null if the list couldn't be read.
function removed(names) {
  if (!names) return ['Every paired phone is removed.'];
  if (names.length === 0) return [];
  return [['Every paired phone is removed: ', ...joined(names), '.']];
}

// "Go back to Wi-Fi" removes every paired phone, so it asks first. phones gives
// their names. tag is given with the own certificate, which stays on the phones.
export function goBack(act, { phones, tag }) {
  return questioned(button('Go back to Wi-Fi', null, { 'data-danger': true }), () => ({
    title: 'Go back to plain Wi-Fi?',
    lost: [
      ...removed(phones()),
      'What the phones and this computer send can be read again by anyone on this network.',
      'Keys that type, reading conversations and notifications stop working.',
    ],
    kept: ['Your deck, macros and settings stay as they are.'],
    after: tag === undefined ? null : [
      'Afterwards, remove the certificate ', tag ? [el('code', {}, tag), ' '] : null,
      'from each phone. It is of no use any more, and Android keeps warning about it.',
    ],
    stay: 'Stay private',
    go: 'Go back to Wi-Fi',
    onGo: act,
  }));
}

// Switching over closes the Wi-Fi port, which removes every paired phone too.
export const switchOver = (node, act, phones) => questioned(node, () => ({
  title: 'Switch over now?',
  lost: removed(phones()),
  stay: 'Not yet',
  go: 'Switch now',
  onGo: act,
}));

// What is said of a switch that failed, with the program's message; null without
// one. Where the phones were removed, the way on is to pair one.
export function switchFailed(message, onCode) {
  if (!message) return null;
  return cannot({
    kind: 'bad',
    title: message,
    text: message === NOT_SAVED ? 'Nothing was switched. Your phones are connected as before.' : null,
    acts: message === PHONES_LOST ? button('Pair a phone', () => {
      location.hash = 'phones';
      onCode();
    }) : null,
  });
}

// --- The three columns of a setup ---

// A step's mark: what it is called for a screen reader, and its picture or
// number. A step that failed has a cross, or the picture it names.
function stepMark({ is, mark }, number) {
  if (is === 'done' || is === 'failed') {
    return el('span', { class: 'st-at', role: 'img', 'aria-label': is === 'done' ? 'Done' : 'Failed' },
      icon(is === 'done' ? 'check' : mark ?? 'x'));
  }
  return el('span', { class: 'st-at' }, String(number));
}

// The path at the left, what to do in the middle and a column at the right,
// "On the phone now" unless beside says another. In a narrow window the path is a
// bar above the middle, and the two columns at the sides rise over the page.
// path() draws the left column: state is the few words at its head, steps is
// [{title, text, is, mark?}], foot is a list of nodes under the steps, and name
// and beside head the two columns in place of the usual words. resting is what
// the bar says while no step is on or has failed, in place of the last one's
// title.
export function createSteps(name, beside = 'On the phone now') {
  const title = el('h2', {}, name);
  const tag = el('span', { class: 'tag' });
  const list = el('ol', { class: 'st-path' });
  const under = el('div', { class: 'st-under' });
  // Each column has its way out, which only a narrow window shows.
  const closer = (close) => {
    const node = iconButton('close', 'Close', close);
    node.classList.add('for-narrow');
    return node;
  };
  const closeLeft = closer(() => all.close());
  const left = el('aside', { class: 'panel st-left', 'aria-label': 'Steps' },
    el('header', {}, title, el('div', { class: 'right' }, tag, closeLeft)),
    el('div', { class: 'scroll', 'data-long': true }, list, under));
  const middle = el('div', { class: 'st-column' });
  const side = el('div', { class: 'scroll', 'data-long': true });
  const closeRight = closer(() => now.close());
  const heading = el('h2', {}, beside);
  const right = el('aside', { class: 'panel st-right', 'aria-label': beside },
    el('header', {}, heading, el('div', { class: 'right' }, closeRight)),
    side);

  const barTag = el('span', { class: 'tag' });
  const barStep = el('span', { class: 'st-step' });
  const marks = el('ol', { class: 'st-marks', 'aria-label': 'Steps of the setup' });
  const allSteps = button('All steps', () => all.open(), { class: 'btn quiet' });
  const onPhone = button(beside, () => now.open(), { class: 'btn quiet st-phone-now' });
  const bar = el('div', { class: 'st-bar' }, barTag, barStep, marks, el('div', { class: 'right' }, allSteps, onPhone));
  const node = el('div', { class: 'st' }, bar, left, el('section', { class: 'st-main' }, middle), right);

  const all = drawer(left, { name: 'Steps of the setup', opener: allSteps, kind: 'list' });
  const now = drawer(right, { name: () => heading.textContent, opener: onPhone, kind: 'sheet' });
  // An open column lies over the whole window. A button in it changes what the
  // middle shows, and the browser's Back leaves it: either way it goes first.
  side.addEventListener('click', (e) => { if (e.target.closest('button')) now.close(); }, true);
  const shut = () => {
    all.close();
    now.close();
  };
  // popstate comes before the shell's hashchange, while the page is still there.
  addEventListener('popstate', shut);

  let drawn = ''; // so that the steps are written only when they change

  function path({
    state, steps, foot = [], name: called = name, beside: other = beside, resting,
  }) {
    under.replaceChildren(...foot);
    if (heading.textContent !== other) {
      heading.textContent = other;
      onPhone.textContent = other;
      right.setAttribute('aria-label', other);
    }
    const key = JSON.stringify([state, steps, called]);
    if (key === drawn) return;
    drawn = key;
    title.textContent = called;
    tag.textContent = state;
    tag.hidden = !state;
    list.replaceChildren(...steps.map((step, i) => el('li', {
      class: `st-${step.is}`, 'aria-current': step.is === 'now' ? 'step' : false,
    }, stepMark(step, i + 1), el('span', {}, el('b', {}, step.title), el('small', {}, step.text)))));
    marks.replaceChildren(...steps.map(({ title: step, is, mark }) => el('li', {
      class: `st-${is}`, 'aria-label': `${step}, ${IS[is]}`,
    }, is === 'done' || is === 'failed' ? icon(is === 'done' ? 'check' : mark ?? 'x') : el('i', {}))));
    const at = steps.find((each) => each.is === 'now' || each.is === 'failed');
    barTag.textContent = state;
    barTag.hidden = !state;
    barStep.textContent = at?.title ?? resting ?? steps.at(-1)?.title ?? called;
    allSteps.hidden = steps.length === 0;
  }

  path({ state: '', steps: [] });

  return {
    node,
    middle,
    side,
    path,
    destroy() {
      removeEventListener('popstate', shut);
      all.destroy();
      now.destroy();
    },
  };
}

// --- The own certificate ---

// Eight pairs in two groups of four, with a space after each for reading out.
const groups = (pairs) => el('span', { class: 'st-pairs' }, [pairs.slice(0, 4), pairs.slice(4)]
  .map((four) => [el('span', {}, four.map((pair) => [el('span', {}, pair), ' '])), ' ']));

// A fingerprint as four rows of eight pairs; row makes the node of one.
function inRows(fingerprint, row) {
  const pairs = fingerprint.split(':');
  return [0, 1, 2, 3].map((i) => row(i, [
    el('span', { class: 'st-name' }, `Row ${i + 1}`), ' ', groups(pairs.slice(i * 8, i * 8 + 8)),
  ]));
}

const intro = (heading, ...words) => el('div', { class: 'st-intro' },
  el('h2', { tabindex: '-1' }, heading), words.map((text) => el('p', {}, text)));

const numbered = (lines) => el('ol', { class: 'st-numbered' }, lines.map((words, i) => el('li', {},
  el('span', { class: 'st-num', 'aria-hidden': 'true' }, String(i + 1)), el('span', {}, words))));

const panel = (heading, ...kids) => el('div', { class: 'card' },
  heading && el('header', {}, el('h2', {}, heading)), el('div', { class: 'body' }, ...kids));

const actions = (...buttons) => el('div', { class: 'row st-actions' }, ...buttons);

// "On the phone now": a phone drawn in greys, and a line about it. It is not read
// out: the middle says the same.
const picture = (kids, about) => el('div', { class: 'sect', 'aria-hidden': 'true' },
  el('div', { class: 'st-phone' }, ...kids), about && el('p', {}, about));

const aside = (heading, ...kids) => el('div', { class: 'sect' }, el('h3', {}, heading), ...kids);

const drawn = (kind, text) => el('span', { class: kind }, text);

const hint = (strong, text) => note('help', el('b', {}, strong), ' ', text);

// A line of waiting, with a dot while there is something to wait for. say() puts
// words in it only when they change, so that they are read out once.
function waits() {
  const dot = el('i', { class: 'dot' });
  const words = el('span', {});
  const node = el('p', { class: 'st-wait', role: 'status' }, dot, words);
  const say = (text, waiting) => {
    dot.hidden = !waiting;
    if (words.textContent !== text) words.textContent = text;
  };
  return { node, say };
}

// What the person has done of the steps of one certificate. It is kept in memory
// only: the program takes none of it as proof of anything, and its own check
// stays.
const fresh = (tag) => ({
  tag,
  system: '', // of the phone that has opened the setup page
  installed: false,
  ticks: [false, false, false, false],
  compared: false,
  again: false, // the code is shown once more
  other: false, // the steps for the other system are shown
});
let progress = fresh('');

// "They differ" was chosen for this certificate and the warning is not yet done
// with. Kept outside the page, so that leaving it and coming back ends as staying
// would have.
let differed = null; // {tag}

export function createOwn({
  api, product, names, leave, onRender, onError, onSwitching, onSwitched, onCode,
}) {
  let alive = true;
  let view = null; // the last OwnView; null until the program was asked
  let adding = false; // a further phone is being set up, while the mode is on
  let message = ''; // what the program says has failed
  let failed = ''; // the same, of a switch that did not happen
  let gone = null; // the names of the phones that the switch removed
  let asked = 0; // so that a late answer to an earlier question is dropped
  let pollTimer = 0;
  let tickTimer = 0;
  let zero = 0; // the end of a setup already asked about when it was reached
  let lost = false; // the last question every second failed
  let keep = false; // the part was entered or used: the keyboard stays with what it shows
  let shown = ''; // what the part was built for
  let page = null; // {kids, side, path, update, codePlace} of the part
  let reminded = ''; // what the reminder was built for
  let failedShown = ''; // what the box about a failed switch was built for

  const steps = createSteps('Own certificate');
  const failedPlace = el('div', {});
  const messageLine = el('p', { class: 'error', role: 'alert' });
  const content = el('div', { class: 'st-content' });
  steps.middle.append(failedPlace, messageLine, content);
  steps.node.addEventListener('click', () => { keep = true; }, true);

  const cardFailed = el('div', {});
  const cardMessage = el('p', { class: 'error', role: 'alert' });
  const warned = el('div', { class: 'st-warned' });
  const reminder = el('div', { class: 'st-reminder' }, cardFailed, cardMessage, warned);

  const left = el('span', { class: 'st-mono' });
  const tools = el('div', { class: 'st-tools' },
    el('span', { class: 'pill' }, 'This page closes in ', left),
    button('Cancel the setup', cancelSetup, { class: 'btn quiet' }));

  // Existing certificates can bear the previous product name.
  const listed = (tag) => (tag ? ['the certificate marked ', el('b', {}, tag)] : [el('b', {}, product)]);
  const isAnother = () => view?.state === 'on';

  // Which face of the program's state the part shows.
  function screen() {
    if (differed) return 'differ';
    const state = view?.state ?? 'off';
    if (state === 'off') return 'prepare';
    if (state !== 'setup' && !adding) return state; // on, moved, ended or broken
    if (!view.setup) return 'late';
    if (progress.again) return 'open';
    if (progress.compared && state === 'setup') return 'switch';
    if (progress.installed) return 'compare';
    return view.setup.seen || view.setup.phone ? 'install' : 'open';
  }

  function stop() {
    clearTimeout(pollTimer);
    clearInterval(tickTimer);
  }

  // Asks every second while a setup is open.
  function schedule() {
    stop();
    if (!alive || !view?.setup) return;
    pollTimer = setTimeout(poll, POLL);
    tickTimer = setInterval(tick, TICK);
  }

  function countdown() {
    if (!view?.setup) return;
    const s = Math.max(0, Math.ceil((view.setup.endsAt - Date.now()) / 1000));
    const text = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
    if (left.textContent !== text) left.textContent = text;
  }

  function tick() {
    countdown();
    const { endsAt } = view.setup;
    // Once more when the time is up, so that the end shows at once.
    if (endsAt <= Date.now() && zero !== endsAt) {
      zero = endsAt;
      clearTimeout(pollTimer);
      poll();
    }
  }

  function take(next) {
    view = next;
    adding = next.state === 'on' && (adding || Boolean(next.setup));
    const system = next.setup?.phone;
    // Another certificate, or another phone, starts with nothing done.
    if (next.tag !== progress.tag || (system && progress.system && system !== progress.system)) {
      progress = fresh(next.tag);
    }
    if (system) progress.system = system;
    schedule();
  }

  async function poll() {
    const mine = asked;
    let next;
    try {
      next = await api.get('/admin/own');
    } catch (err) {
      if (!alive || mine !== asked) return;
      lost = true;
      onError(err.message);
      clearTimeout(pollTimer);
      pollTimer = setTimeout(poll, POLL);
      return;
    }
    if (!alive || mine !== asked) return;
    if (lost) onError('');
    lost = false;
    take(next);
    if (next.message) message = next.message;
    onRender();
  }

  // Switches the buttons of the part off and gives those it did. A question keeps
  // its way out while what it sent is under way.
  function disable() {
    const held = [steps.node, tools].flatMap((each) => [...each.querySelectorAll('button:enabled')])
      .filter((each) => !each.closest('.e-ask'));
    for (const each of held) each.disabled = true;
    return held;
  }

  // Asks for the state, on a click.
  async function read() {
    const held = disable();
    message = '';
    failed = '';
    onError('');
    let next = null;
    try {
      next = await api.get('/admin/own');
    } catch (err) {
      if (alive) onError(err.message);
    }
    if (!alive) return;
    for (const each of held) each.disabled = false;
    if (next) {
      take(next);
      message = next.message ?? '';
    }
    onRender();
  }

  // Sends one action. then runs if it was answered, also after the page is left.
  // connect says that a pairing code is wanted if the mode is then on. place is
  // that of the question which sent it: while the question is there, a failure is
  // thrown, for it to say. It reports whether the program answered.
  async function act(what, then, connect = false, place = null) {
    const switches = what === 'switch' || what === 'off';
    const held = disable();
    stop();
    asked++;
    message = '';
    failed = '';
    onError('');
    if (switches) onSwitching();
    let next = null;
    let why = null;
    try {
      next = await api.post('/admin/own', { do: what });
    } catch (err) {
      why = err;
    }
    if (next) then?.(next);
    if (!alive) return false;
    for (const each of held) each.disabled = false;
    // Nothing is drawn anew, so that the question stays.
    if (why && place?.querySelector('.e-ask')) {
      schedule();
      if (switches) onSwitched();
      throw why;
    }
    if (why) onError(why.message);
    if (next) {
      take(next);
      const missed = switches && next.message && next.state !== (what === 'switch' ? 'on' : 'off');
      if (missed) failed = next.message;
      else message = next.message ?? '';
    } else {
      schedule();
    }
    if (switches) onSwitched();
    onRender();
    if (connect && next?.state === 'on' && !next.message) onCode();
    return Boolean(next);
  }

  // A switch that failed leaves its question behind, over what says so.
  function settle(node, place) {
    if (!alive || !failed) return;
    place.replaceChildren();
    node.setAttribute('aria-expanded', 'false');
    if (steps.node.contains(node) && steps.node.checkVisibility()) content.querySelector('h2').focus();
  }

  // "Go back to Wi-Fi": the button and the place of its question.
  function back() {
    const [off, place] = goBack(async () => {
      await act('off', () => {
        differed = null;
        gone = null;
      }, false, place);
      settle(off, place);
      if (alive && view.state === 'off') leave();
    }, { phones: names, tag: view?.tag ?? '' });
    return [off, place];
  }

  // A further phone, while the mode is on.
  function another() {
    keep = true;
    progress = fresh(view?.tag ?? '');
    gone = null;
    act('open', () => { adding = true; });
  }

  // Gives the further phone up: the setup page closes, and the mode stays on.
  function finish(connect = false) {
    act('done', () => {
      adding = false;
      progress = fresh(view.tag);
    }, connect);
  }

  function differ() {
    const { state, tag } = view;
    // While the mode is on it stays on: only the setup page is closed.
    act(state === 'on' ? 'done' : 'cancel', () => {
      differed = { tag };
      adding = false;
      progress = fresh(tag);
    });
  }

  // "Done" of the warning after "They differ", or of the reminder.
  async function dismiss() {
    differed = null;
    if (view?.remove) await act('dismiss');
    else onRender();
    if (alive) leave();
  }

  async function cancelSetup() {
    if (isAnother()) {
      finish();
      return;
    }
    const answered = await act('cancel', () => {
      differed = null;
      progress = fresh('');
    });
    if (answered && alive) leave();
  }

  // Changes what the person has done and draws the part anew.
  function did(change) {
    Object.assign(progress, change);
    onRender();
  }

  // --- The path ---

  // The steps with the one numbered at as the one that is on. A further phone has
  // no certificate to make and is paired where a setup switches over.
  function pathSteps(at, stopped = false) {
    const another = isAnother() && at < 5;
    const trusted = at > 4 || view?.setup?.seen;
    const all = [
      {
        title: 'Make the certificate',
        done: view?.host ? `For ${view.host} and this network` : 'For this network',
        now: 'Nothing is changed yet',
      },
      {
        title: 'Open the steps on the phone',
        done: 'The phone opened the page',
        now: 'Waiting for a phone',
        next: 'Scan a code, or tap a notice',
      },
      {
        title: 'Install it on the phone',
        done: trusted ? 'The phone trusts the certificate' : 'Installed',
        now: trusted ? 'The phone trusts the certificate' : 'Waiting for the phone to trust it',
        next: 'Once on each phone',
      },
      {
        title: 'Compare the numbers',
        done: 'All 32 pairs were the same',
        now: '32 pairs, on both devices',
        next: '32 pairs, on both devices',
      },
      another
        ? { title: 'Pair the phone', next: 'With a code, as any phone' }
        : { title: 'Switch over', done: 'Phones pair again, encrypted', now: 'Phones pair again, encrypted',
          next: 'Phones pair again, encrypted' },
    ];
    return all.map(({ title, done, now, next }, i) => {
      if (i < at) return { title, text: done, is: 'done' };
      if (i > at) return { title, text: next, is: 'next' };
      return stopped ? { title, text: 'The numbers differ', is: 'failed' } : { title, text: now, is: 'now' };
    }).slice(another ? 1 : 0);
  }

  const lasts = () => el('p', { class: 'dim' },
    view?.tag ? `Certificate ${view.tag}. ` : '', 'It works on this network only and lasts about two years.');
  const heading = () => (isAnother() ? 'Another phone' : 'Own certificate');
  const counted = (at) => (isAnother() ? `${at} of 4` : `${at + 1} of 5`);

  const setupPath = (at, words) => () => ({
    name: heading(),
    state: counted(at),
    steps: pathSteps(at),
    foot: [
      isAnother() ? hint('Your other phones stay paired.', 'Nothing is switched this time.')
        : hint('You can leave and come back.', words),
      lasts(),
    ],
  });

  // All steps done: the states of a certificate that is on.
  const donePath = (state, foot) => () => ({ state, steps: pathSteps(5), foot });

  // The phones that a switch removes, by name.
  function removes() {
    const list = names();
    if (view?.state !== 'setup' || list?.length === 0) return null;
    return note('warn', el('b', {}, `Switching removes every paired phone${list ? ':' : '.'}`), ' ',
      list ? [joined(list), '. '] : null, 'Each pairs again with one scan, over the private connection.');
  }

  // A certificate that is on and can't be used, with the ways on.
  function unusable({ state, title, words, ways = [], buttons = [], foot = [], about }) {
    const [off, place] = back();
    off.classList.add('end');
    return {
      kids: [
        intro(title, words),
        ways.length ? panel('', numbered(ways)) : null,
        actions(...buttons, off),
        place,
      ],
      side: [picture([
        drawn('st-title', 'Can\'t reach your computer'),
        drawn('st-what', `Check that the computer is awake, ${product} is running, and both are on the same Wi-Fi.`),
      ], about)],
      path: donePath(state, foot),
    };
  }

  // --- The faces of the part ---

  const PAGES = {
    prepare() {
      const cancel = button('Cancel', () => {
        message = '';
        onError('');
        onRender();
        leave();
      }, { class: 'btn quiet' });
      const make = button('Make the certificate', () => act('prepare', () => {
        differed = null;
        progress = fresh('');
      }), { class: 'btn end', 'data-main': true });
      const ready = Boolean(view?.network);
      const will = () => panel('What will happen', numbered([
        ['The certificate is valid only for ', view.host ? [el('code', {}, view.host), ' and '] : null,
          'the addresses of this network. The key that signs it is destroyed right away.'],
        'You install it once on each phone. Android then says the network may be monitored, '
          + 'as it does for every certificate you add yourself.',
        'While you do that, a page with the certificate is open on this computer, for 15 minutes at most.',
        'You compare 32 pairs of characters on both devices. That check is what makes it safe.',
        'Nothing changes for your phones until you switch over. Every paired phone is removed when you switch.',
        'It works on this network only and lasts about two years.',
      ]));
      return {
        kids: [
          intro('Make the connection private on this network', 'This computer makes a certificate, and each phone '
            + 'learns to trust it. After that, nobody on the Wi-Fi can read what they send.'),
          view && !ready ? el('p', {}, NO_NETWORK) : null,
          ready ? will() : null,
          actions(cancel, ready ? make : null),
        ],
        side: [
          picture([drawn('st-nothing', 'Nothing to do on the phone yet')],
            'Phones that are connected now will show a notice that leads to the steps.'),
          aside('What you need', el('ul', { class: 'st-need' },
            ['The phone, on this Wi-Fi', 'Its screen lock', 'About ten minutes']
              .map((text) => el('li', {}, icon('check'), text)))),
        ],
        path: () => ({
          state: '1 of 5',
          steps: pathSteps(0),
          foot: [
            hint('About ten minutes for the first phone.', 'Keep it at hand, with its screen lock.'),
            el('p', { class: 'dim' }, 'It works on this network only and lasts about two years.'),
          ],
        }),
      };
    },

    open() {
      const code = el('img', { alt: '', width: 240, height: 240 });
      const address = el('p', { class: 'address st-url' });
      const copied = el('span', { class: 'dim', role: 'status' });
      const copy = button('Copy', async () => {
        try {
          await navigator.clipboard.writeText(view.setup.url);
          copied.textContent = 'Copied';
        } catch {
          copied.textContent = 'Couldn\'t copy';
        }
      });
      const waiting = waits();
      waiting.say('Waiting for a phone to open the page', true);
      return {
        kids: [
          intro('Open the steps on the phone', 'Scan this code with the phone\'s camera. A phone that is already '
            + 'connected can tap “Open the steps” in its notice.'),
          panel('', el('div', { class: 'st-open' },
            code,
            el('div', {},
              el('p', { class: 'dim' }, 'Or type this address on the phone'),
              address,
              el('div', { class: 'row' }, copy, copied),
              waiting.node))),
          note('help', NO_LOAD),
          // The program doesn't know every phone that has opened the page.
          actions(button('Installed', () => did({ installed: true, again: false }), { class: 'btn end' })),
        ],
        side: [
          picture([
            drawn('st-title', 'Let this phone trust your computer'),
            numbered(['Download the certificate', 'Install it', 'Check it', 'Connect']),
          ], 'The phone\'s page shows the same steps as this one.'),
          aside('If the phone is far away', el('p', {},
            'Send the address to yourself. It works only on this Wi-Fi and only while the page is open.')),
        ],
        path: setupPath(1, 'The setup waits until its page closes.'),
        update() {
          const { url, qr } = view.setup;
          const source = `data:image/svg+xml,${encodeURIComponent(qr)}`;
          if (code.getAttribute('src') !== source) code.src = source;
          if (address.textContent !== url) address.textContent = url;
        },
      };
    },

    install() {
      const system = view.setup.phone === 'iphone' ? 'iphone' : 'android';
      const iphone = (system === 'iphone') !== progress.other;
      const b = (text) => el('b', {}, text);
      const waiting = waits();
      return {
        kids: [
          intro('Install it on the phone', 'The phone\'s page shows these steps too. Do them on the phone.'),
          panel('', numbered(iphone ? [
            ['On the phone\'s page, tap ', b('Download certificate'), '. If Safari asks, choose ', b('Allow'), '.'],
            ['Within 8 minutes, open ', b('Settings'), ', tap ', b('Profile Downloaded'), ', then ', b('Install'), '.'],
            ['Open ', b('General'), ', ', b('About'), ', ', b('Certificate Trust Settings'), ', and turn on ',
              listed(view.tag), '.'],
          ] : [
            ['On the phone\'s page, tap ', b('Download certificate'), ', then ', b('Keep'), '.'],
            ['Open the phone\'s Settings and search for ', b('CA certificate'), '. Tap the result, then ',
              b('Install anyway'), '.'],
            ['Enter the phone\'s screen lock and choose ', b(view.setup.file), '.'],
          ])),
          el('div', {}, button(iphone ? 'The steps for an Android phone' : 'The steps for an iPhone',
            () => did({ other: !progress.other }), { class: 'link' })),
          waiting.node,
          note('help', ...iphone
            ? [b('An iPhone asks twice:'), ' once to install the profile, and once to trust the certificate. '
              + 'Both are needed.']
            : [b('Android warns about every certificate you add yourself.'), ' That warning is expected here.']),
          actions(button('Installed', () => did({ installed: true }), { class: 'btn end', 'data-main': true })),
        ],
        side: [
          picture(iphone ? [
            drawn('st-where', 'Settings'), drawn('st-result', 'Profile Downloaded'), drawn('st-press', 'Install'),
          ] : [
            drawn('st-where', 'Settings'), drawn('st-search', 'CA certificate'),
            el('span', { class: 'st-result' }, b('CA certificate'), el('small', {}, 'Encryption and credentials')),
            drawn('st-press', 'Install anyway'),
          ], iphone ? 'The download waits a few minutes. If “Profile Downloaded” is gone, download it again.'
            : 'On some phones the words differ a little. Search for “certificate”.'),
          aside('If the phone\'s page is closed', el('p', {}, 'Open it again from the code.'),
            button('Show the code again', () => did({ again: true }))),
        ],
        path: setupPath(2, 'The setup waits at this step until its page closes.'),
        update() {
          const { seen } = view.setup;
          waiting.say(seen ? SEEN : `${WAITING}. Then go back to the phone's page: this page notices by itself.`,
            !seen);
        },
      };
    },

    compare() {
      const iphone = progress.system === 'iphone';
      const another = isAnother();
      const rows = inRows(view.fingerprint, (i, words) => {
        const node = el('button', { type: 'button', class: 'st-row', role: 'checkbox', 'aria-checked': 'false' },
          words, el('span', { class: 'tick', 'aria-hidden': 'true' }, icon('check')));
        node.addEventListener('click', () => {
          progress.ticks[i] = !progress.ticks[i];
          onRender();
        });
        return node;
      });
      const tally = el('p', { class: 'dim' });
      const why = el('p', { class: 'dim st-why', id: 'st-why' });
      // What keeps the two numbers from being called the same, or "".
      const missing = () => {
        const open = progress.ticks.flatMap((ticked, i) => (ticked ? [] : [i + 1]));
        if (open.length) {
          const which = open.length === 1 ? `row ${open[0]}`
            : `rows ${open.slice(0, -1).join(', ')} and ${open.at(-1)}`;
          return `Tick ${which} first.`;
        }
        // A further phone is paired at once, so it must have been seen.
        return another && !view.setup?.seen ? WAITING : '';
      };
      const same = button(another ? 'All four rows are the same, show a code' : 'All four rows are the same', () => {
        if (!progress.ticks.every(Boolean) || missing()) return;
        if (another) finish(true);
        else did({ compared: true });
      }, { class: 'btn end', 'aria-describedby': 'st-why' });
      return {
        kids: [
          intro('Compare the numbers', 'The phone shows the same 32 pairs in its settings, in one run. Compare them '
            + 'with these, row by row. This check is what proves that nobody changed the certificate on its way to '
            + 'the phone.'),
          panel('On this computer', el('div', { class: 'st-rows', role: 'group', 'aria-label': 'SHA-256 fingerprint' },
            rows), tally),
          note('help', el('b', {}, 'On the phone:'), ' ', iphone
            ? ['open the certificate\'s details in Settings. It is ', listed(view.tag), '.']
            : ['open Settings, search for “Trusted credentials”, open User and tap ', listed(view.tag), '.']),
          el('div', {}, actions(button('They differ', differ, { 'data-danger': true }), same), why),
          removes(),
        ],
        side: [
          picture([
            drawn('st-where', iphone ? 'Settings, certificate details' : 'Trusted credentials, User'),
            drawn('st-title', view.tag), drawn('st-what', 'SHA-256 fingerprint'),
            drawn('st-print', view.fingerprint), iphone ? null : drawn('st-press', 'Uninstall'),
          ], 'If the phone shows something else, follow the steps on its own page. They are the same as here.'),
          aside('If the numbers differ', el('p', {}, iphone ? 'Remove the certificate from the phone and stop. '
            : 'Tap Uninstall on the phone and stop. ', 'Someone on this network may have changed the download. '
            + 'Try again on a network you trust.'), button('Show the code again', () => did({ again: true }))),
        ],
        path: setupPath(3, 'The setup waits at this step until its page closes.'),
        update() {
          rows.forEach((row, i) => row.setAttribute('aria-checked', String(progress.ticks[i])));
          const ticked = progress.ticks.filter(Boolean).length;
          let so = `${COUNTS[ticked]} of four rows ${ticked > 1 ? 'are' : 'is'} ticked.`;
          if (ticked === 0) so = 'No row is ticked yet.';
          if (ticked === 4) so = 'All four rows are ticked.';
          tally.textContent = `Tick a row when all eight pairs are the same. ${so}`;
          why.textContent = missing();
          same.setAttribute('aria-disabled', String(why.textContent !== ''));
        },
      };
    },

    switch() {
      const waiting = waits();
      const [make, place] = switchOver(button('Switch', null, { class: 'btn end', 'data-main': true }), async () => {
        await act('switch', (next) => {
          differed = null;
          if (next.state === 'on') {
            gone = names();
            progress = fresh(next.tag);
          }
        }, true, place);
        settle(make, place);
      }, names);
      return {
        kids: [
          intro('Switch over', 'Nothing has changed for your phones yet. When you switch, the Wi-Fi port closes, '
            + 'and paired phones are removed and must be paired again.'),
          removes(),
          waiting.node,
          actions(make),
          place,
        ],
        side: [picture([drawn('st-nothing', 'Nothing to do on the phone yet')])],
        path: setupPath(4, 'The setup waits at this step until its page closes.'),
        update() {
          const { seen } = view.setup;
          waiting.node.hidden = seen;
          waiting.say(seen ? '' : WAITING, !seen);
          make.setAttribute('aria-disabled', String(!seen));
        },
      };
    },

    late() {
      let at = 1;
      if (progress.compared && !isAnother()) at = 4;
      else if (progress.installed) at = 3;
      else if (progress.system) at = 2;
      return {
        kids: [
          intro('The setup page has closed', 'It stays open for 15 minutes. Open it again to finish the '
            + 'comparison. The phone must load its page again too.'),
          panel('On this computer',
            el('div', { class: 'st-rows' }, inRows(view.fingerprint,
              (i, words) => el('div', { class: 'st-row' }, words))),
            el('p', { class: 'dim' }, 'The numbers are still the same ones.')),
          actions(
            isAnother() ? button('Done', () => finish(), { class: 'btn quiet' })
              : button('Cancel the setup', cancelSetup, { class: 'btn quiet' }),
            button('They differ', differ, { 'data-danger': true }),
            button('Start again', () => act('open'), { class: 'btn end', 'data-main': true }),
          ),
        ],
        side: [picture([
          drawn('st-title', 'This setup has ended'), drawn('st-what', 'Start it again on your computer.'),
        ], 'After you open the page again here, load the page again on the phone.')],
        path: () => ({
          name: heading(),
          state: counted(at),
          steps: pathSteps(at),
          foot: [hint('Nothing is lost.', 'The certificate is still on the phone. Open the page again to go on.'),
            lasts()],
        }),
      };
    },

    differ() {
      const { tag } = differed;
      const b = (text) => el('b', {}, text);
      return {
        kids: [
          intro('Remove the certificate from the phone now', 'Don\'t go on. The numbers must be the same. They are '
            + 'not, so someone on this network may have changed the certificate on its way to the phone.'),
          el('div', { class: 'card st-alarm' }, el('header', {}, el('h2', {}, 'On the phone')),
            el('div', { class: 'body' }, numbered([
              ['Open Settings and search for ', b('Trusted credentials'), '.'],
              ['Open ', b('User'), ' and tap ', listed(tag), '.'],
              ['Tap ', b('Uninstall'), '.'],
            ]))),
          note('help', b('Then try again on a network you trust,'), ' for example at home, not in a café.'),
          actions(button('Done', dismiss, { class: 'btn end' })),
        ],
        side: [
          picture([
            drawn('st-where', 'Trusted credentials, User'), drawn('st-title', tag || product),
            drawn('st-press st-bad', 'Uninstall'),
          ], 'Uninstall removes it for good. The certificate has done nothing yet, because nothing was switched.'),
          aside('If you are sure they were the same', el('p', {},
            'Start the setup again and compare once more. A mistake in one pair is easy to make.')),
        ],
        path: () => ({
          state: 'stopped',
          steps: pathSteps(3, true),
          foot: [
            hint('The setup has stopped.', 'Nothing was switched. Your phones are paired as before.'),
            isAnother() || !tag ? null
              : el('p', { class: 'dim' }, `Certificate ${tag} was made and never switched on.`),
          ].filter(Boolean),
        }),
      };
    },

    on() {
      const codePlace = el('div', {});
      const ends = day.format(view.ends);
      const count = gone?.length;
      return {
        codePlace,
        kids: [
          intro('The connection is private', 'Phones now connect encrypted on this network. The old way in is closed.'),
          count ? note('warn', el('b', {}, count === 1 ? 'One phone was removed:'
            : `${COUNTS[count] ?? count} phones were removed:`), ' ', joined(gone), '. ',
          count === 1 ? 'Pair it again with the code below.' : 'Pair each again with the code below.') : null,
          codePlace,
          el('p', { class: 'dim' }, `Certificate ${view.tag}, valid until ${ends}.`),
          view.ends - Date.now() <= LAST_DAYS
            ? el('p', {}, `The certificate ends on ${ends}. To make a new one, go back to Wi-Fi and set it up again.`)
            : null,
        ],
        side: [
          picture([drawn('st-title', 'This phone'), drawn('st-what', 'Private connection: encrypted')],
            'After pairing, the phone\'s menu says that the connection is encrypted.'),
          aside('Another phone', el('p', {}, 'Install the certificate on it once, then pair it.'),
            button('Install on another phone', another)),
        ],
        path: donePath('done', [
          hint('A phone that has the certificate only needs a new code.', 'Don\'t install it again.'),
          lasts(),
        ]),
      };
    },

    moved: () => unusable({
      state: 'not here',
      title: 'Phones can\'t connect on this network',
      words: `The certificate was made for the network with addresses ${view.network}.1 to ${view.network}.254. `
        + 'This computer is on another one now, and the way in for phones stays closed.',
      ways: [
        'Go back to that network, and it works again by itself.',
        'Or use this network for now: go back to plain Wi-Fi. Every phone pairs again, and nothing is encrypted.',
        'Or make it private here too: go back to Wi-Fi, then set up a certificate for this network.',
      ],
      buttons: [button('Check again', read)],
      foot: [
        hint('Nothing is lost.', 'On that network the phones connect again as before.'),
        el('p', { class: 'dim' }, `Certificate ${view.tag}. It works on one network only and lasts about two years.`),
      ],
      about: 'What the phones show here.',
    }),

    ended: () => unusable({
      state: 'ended',
      title: 'The certificate has ended',
      words: `It was valid until ${day.format(view.ends)}. Phones can't connect, and the way in for phones stays `
        + 'closed.',
      ways: [
        'Go back to plain Wi-Fi. Every phone pairs again.',
        'Then make the connection private again. Each phone installs the new certificate once.',
      ],
      foot: [
        hint('A certificate lasts about two years.', 'A new one takes about ten minutes for each phone.'),
        el('p', { class: 'dim' }, `Certificate ${view.tag}. It ended on ${day.format(view.ends)}.`),
      ],
      about: 'What a phone shows that has the page open. Opened afresh, its browser shows a certificate warning '
        + 'of its own.',
    }),

    broken: () => unusable({
      state: 'broken', title: 'Phones can\'t connect', words: UNUSABLE.broken, about: 'What the phones show here.',
    }),
  };

  function renderPart() {
    const name = screen();
    const key = JSON.stringify([name, Boolean(view), view?.state, view?.tag, view?.host, view?.network,
      view?.setup?.phone, view?.setup?.file, adding, progress.again, progress.other, gone?.length]);
    if (key !== shown) {
      const had = keep && shown !== ''
        && (document.activeElement === document.body || steps.node.contains(document.activeElement));
      shown = key;
      page = PAGES[name]();
      content.replaceChildren(...page.kids.filter(Boolean));
      steps.side.replaceChildren(...page.side);
      if (had && steps.node.checkVisibility()) content.querySelector('h2').focus();
    }
    page.update?.();
    steps.path(page.path());
  }

  // The reminder to remove the certificate, for the card on the Phones page.
  // After "They differ" it says why.
  function warning(wifi) {
    const over = () => el('div', { class: 'row' }, button('Done', dismiss));
    if (differed) {
      return [el('p', { class: 'error', role: 'alert' },
        'Remove the certificate from the phone now: in Settings, search for "Trusted credentials", '
        + 'open User, tap ', listed(differed.tag), ', then Uninstall. '
        + 'Someone on this network may have changed the download. Try again on a network you trust.'),
      over()];
    }
    if (!wifi || !view?.remove) return [];
    return [el('p', {},
      'Remove the certificate from each phone: in Settings, search for "Trusted credentials", '
      + 'open User, tap ', listed(view.tag), ', then Uninstall. '
      + 'It\'s of no use any more, but Android keeps warning about it.'),
    over()];
  }

  // Draws the part and the reminder. wifi says that phones connect over plain
  // Wi-Fi.
  function render(wifi) {
    countdown();
    renderPart();
    if (failed !== failedShown) {
      failedShown = failed;
      for (const place of [failedPlace, cardFailed]) {
        place.replaceChildren(...[switchFailed(failed, onCode)].filter(Boolean));
        // It can be far below what had the keyboard.
        if (place.checkVisibility()) place.firstChild?.scrollIntoView({ block: 'nearest' });
      }
    }
    messageLine.textContent = message;
    // While a phone is being set up, the card has nothing to add.
    const guided = view?.state === 'setup' || adding;
    cardFailed.hidden = guided;
    cardMessage.textContent = guided ? '' : message;
    const key = JSON.stringify([guided, differed, wifi && view?.remove, view?.tag]);
    if (key === reminded) return;
    reminded = key;
    warned.replaceChildren(...(guided ? [] : warning(wifi)));
  }

  return {
    node: steps.node,
    reminder,
    tools,
    get codePlace() { return screen() === 'on' ? page?.codePlace ?? null : null; },
    get state() { return view?.state ?? 'off'; },
    get setup() { return Boolean(view?.setup); },
    get view() { return view; },
    get adding() { return adding; },
    // At the start.
    async load() {
      const next = await api.get('/admin/own');
      if (!alive) return;
      take(next);
      message = next.message ?? '';
    },
    // On entering the part while nothing is set up.
    look() {
      if ((view?.state ?? 'off') === 'off' && !differed) read();
    },
    // The part was entered: the keyboard stays with what it shows.
    enter() { keep = true; },
    another,
    back,
    render,
    destroy() {
      alive = false;
      stop();
      steps.destroy();
    },
  };
}
