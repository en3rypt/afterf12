// The Phones page: the connection, pairing a phone, the list of paired phones,
// the panel of the chosen phone and the notifications on a locked phone. The two
// private kinds of the connection are parts of the page, each at its own address.

import { el, clear } from '/s/shared/dom.js';
import { button } from './own.js';
import { mountConnection } from './connection.js';
import { icon } from './icons.js';
import {
  ask, cannot, card, drawer, empty, iconButton, lastSeen, note, option, pill, tile, toggle, twoLines,
} from './parts.js';
import { takeAsked } from './open.js';
import { LEVELS, RIGHTS, levelOf, rightOf, summary, withLevel } from './rights.js';

// The parts, as in #phones/certificate.
export const PARTS = ['certificate', 'tailscale'];
const POLL = 1000;
const TICK = 250;
const OLD_WITHIN = 2 * 60 * 1000; // for how long a try with an old code is told
const LIST_EVERY = 30000; // between two readings of the phones that have signed up
const LIST_FIRST = 5000; // while nobody has signed up yet
const RESULT_EVERY = 1000; // and after "Send a test", until its result is there
const RESULT_READS = 12; // at most
const REFUSED_FOR = 5000; // how long a refused test stands in its row
const LIST_AGAIN = 10000; // between two readings of the paired phones
const WIDE = '(min-width: 1370px)'; // from here on the panel stands in the page

const NOTIFY = 'Let phones be notified while they are locked';
const LEAD = 'A phone is told when something needs you, also while it is locked.';
const SENT = [
  'Only a kind and a number, such as “2 agents need you”.',
  'Never a name, a command or what to do.',
  'Through the notification service of the phone\'s browser maker: Google for Chrome, Apple for Safari, '
    + 'Mozilla for Firefox. It sees that something was sent, and when, but not what.',
];
const COMPANY = 'On a work computer, check that your company allows it to contact these servers.';
const ASLEEP = 'While your Mac sleeps, nothing is sent.';
const PHONE_FIRST = 'With \'Phone first\', requests go to the computer while the phone is locked. '
  + 'To answer them on the phone, choose \'Both at once\' under Agents.';
const NOBODY = 'On each phone: tap the profile name, then \'Notify when locked\'.';
const FORGOTTEN = 'Off. The phones forget it the next time they open the deck.';

// What a new phone may do, by the level that is chosen for it.
const WHAT = {
  view: 'View only: it sees your keys. It can\'t press anything.',
  keys: 'Press keys: it can open apps and use the keys for sound and lock. It can\'t run commands or answer an agent.',
  full: 'Full control: it can also run macros and answer agents. Give this to a phone that only you use.',
};
const OPEN_WIFI = 'Your Wi-Fi is not encrypted. Make the connection private before a phone may run commands.';
// Beside a pairing code, and in its place while the own-certificate mode is on.
const SCAN = 'Scan this with the phone\'s camera.';
const ENCRYPTED = 'Scan this with the phone. The deck opens encrypted.';
const NO_WARNING = 'If the phone shows a warning, stop there: it doesn\'t have this certificate yet.';

const REMOVING = 'It is signed out at once and shows the deck no more. To use it again, pair it again. '
  + 'Its name, what it may do and its notifications are forgotten.';
const EVERY_PHONE = 'Every phone sees the deck, which apps run, and the names and states of sessions.';
const NO_PHONE = 'Scan the code with a phone\'s camera. It appears here as soon as it connects.';

const day = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', year: 'numeric' });
const dayAndMonth = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long' });
const clock = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' });

// When a message was sent: the time, and the day if it was not today.
function when(ms) {
  const at = new Date(ms);
  const today = at.toDateString() === new Date().toDateString();
  return today ? `at ${clock.format(at)}` : `on ${dayAndMonth.format(at)} at ${clock.format(at)}`;
}

// A text is written only when it changes, so that it isn't read out again.
function write(target, text) {
  if (target.textContent !== text) target.textContent = text;
}

// Switched off, and still where the keyboard is.
function setOff(node, off) {
  if (off) node.setAttribute('aria-disabled', 'true');
  else node.removeAttribute('aria-disabled');
}

// The card "Notifications": the switch, what is sent, and a line for each paired
// phone. The rows are updated in place, so that reading the lists again keeps the
// focus. connect leads to the card "Connection".
function createNotify({
  api, product, config: first, save, whenSaved, onSwitch, connect,
}) {
  let config = first;
  let alive = true;
  let known = false; // whether the program has said how the connection is
  let secured = false; // a private connection of either kind is on
  let working = false; // the program says that it is being switched
  let switching = false; // a request that switches it is under way
  let unticked = false; // the box was unticked on this page
  let paired = null; // the paired phones; null until read
  let phones = null; // those that have signed up; null until read
  let timer = 0;
  let round = 0; // counts what makes the list and its tests out of date
  let asked = 0; // counts readings, so that an older answer changes nothing
  let taken = 0; // the newest reading that was shown, or is out of date
  const rows = new Map(); // by device: {node, name, state, send}
  const sending = new Set(); // devices whose test has no result yet
  const silent = new Set(); // no result in time, until the next reading
  const refused = new Map(); // by device: {why, timer}

  const tick = toggle();
  const needs = note('warn', 'Needs an encrypted connection. ',
    el('button', { type: 'button', class: 'link ph-link', onClick: connect }, 'Make the connection private'));
  needs.id = 'ph-needs';
  const state = el('p', { role: 'status' });
  const phoneFirst = el('p', {}, PHONE_FIRST);
  const nobody = el('p', {}, NOBODY);
  const list = el('ul', { class: 'list ph-told' });
  const error = el('p', { class: 'error', role: 'alert' });
  // What came of a test is read out: its row changes by itself.
  const heard = el('p', { class: 'ph-heard', role: 'status' });
  const node = card('Notifications', { class: 'notify' },
    option('ph-notify', tick, NOTIFY, el('p', {}, LEAD)),
    needs,
    el('section', { class: 'ph-sent', 'aria-labelledby': 'ph-sent' },
      el('h3', { id: 'ph-sent' }, 'What is sent, and to whom'),
      el('ul', {}, SENT.map((text) => el('li', {}, icon('check'), el('span', {}, text)))),
      el('p', { class: 'hint' }, COMPANY),
      el('p', { class: 'hint' }, ASLEEP)),
    state,
    phoneFirst,
    nobody,
    list,
    heard,
    error);

  const ticked = () => config.settings.push.on;
  // Whether there is anything to send, and so anything to read.
  const sends = () => ticked() && secured;

  // Reads again in a while, as long as the page is visible.
  function arrange() {
    if (!alive || document.hidden || !sends()) {
      clearTimeout(timer);
      timer = 0;
    } else if (!timer) {
      timer = setTimeout(read, phones?.length ? LIST_EVERY : LIST_FIRST);
    }
  }

  // How it stands with one paired phone: [kind, words].
  function told(device) {
    if (!sends()) return ['off', known ? 'Off' : ''];
    if (refused.has(device)) return ['bad', refused.get(device).why];
    if (!phones) return ['off', ''];
    const phone = phones.find((each) => each.device === device);
    if (!phone) return ['todo', 'Not signed up yet'];
    if (silent.has(device)) return ['bad', 'No answer yet'];
    if (phone.error) return ['bad', phone.error];
    const last = phone.at ? `The last one was sent ${when(phone.at)}.` : `Nothing was sent since ${product} was started.`;
    return ['ok', `Signed up. ${last}`];
  }

  function newRow(device) {
    const name = el('b', { id: `ph-told-${device}` });
    const said = el('span', { class: 'ph-push' });
    const send = button('Send a test', () => {
      if (!sending.has(device)) test(device);
    }, { 'aria-describedby': name.id });
    // Where a phone has not signed up, the help guide says how it does.
    const how = button('How', () => { location.hash = 'help/notify'; },
      { class: 'btn quiet ph-how', 'aria-describedby': name.id });
    return {
      node: el('li', {}, tile('phones'), name, said, send, how), name, said, send, how,
    };
  }

  function drawRows() {
    const gone = new Set(rows.keys());
    (paired ?? []).forEach((device, i) => {
      const { id } = device;
      gone.delete(id);
      if (!rows.has(id)) rows.set(id, newRow(id));
      const row = rows.get(id);
      write(row.name, device.name);
      row.name.title = device.name;
      const [kind, words] = told(id);
      row.said.dataset.kind = kind;
      if (row.said.textContent !== words) {
        row.said.replaceChildren(...kind === 'ok' ? [el('span', { class: 'dot', 'aria-hidden': 'true' })] : [], words);
      }
      write(row.send, sending.has(id) ? 'Sending' : 'Send a test');
      setOff(row.send, sending.has(id));
      row.send.hidden = !(sends() && phones?.some((phone) => phone.device === id));
      row.how.hidden = kind !== 'todo';
      if (list.children[i] !== row.node) list.insertBefore(row.node, list.children[i] ?? null);
    });
    for (const id of gone) {
      rows.get(id).node.remove();
      rows.delete(id);
    }
  }

  function draw() {
    const on = sends();
    const open = known && !secured; // no private connection
    tick.checked = ticked();
    // Without a private connection it can only be unticked.
    tick.disabled = !known || working || switching || (!secured && !ticked());
    needs.hidden = !open;
    if (open) tick.setAttribute('aria-describedby', needs.id);
    else tick.removeAttribute('aria-describedby');
    const text = !open && unticked && !ticked() ? FORGOTTEN : '';
    write(state, text);
    state.hidden = !text;
    phoneFirst.hidden = !(on && config.settings.claude.hold === 'handoff');
    nobody.hidden = !(on && phones?.length === 0);
    list.hidden = !(known && paired?.length);
    drawRows();
    arrange();
  }

  // Reads the phones that have signed up. It returns them, or null.
  async function read() {
    clearTimeout(timer);
    timer = 0;
    const mine = ++asked;
    let next = null;
    let why = '';
    try {
      next = await api.get('/admin/push');
    } catch (err) {
      why = err.message;
    }
    if (!alive || mine <= taken) return null;
    taken = mine;
    clearTimeout(timer);
    timer = 0;
    write(error, why);
    if (next) {
      phones = next;
      silent.clear();
    }
    draw();
    return next;
  }

  function unrefuse(device) {
    clearTimeout(refused.get(device)?.timer);
    refused.delete(device);
  }

  // Drops what was read and what is being waited for.
  function forget() {
    round++;
    taken = asked;
    phones = null;
    sending.clear();
    silent.clear();
    for (const device of [...refused.keys()]) unrefuse(device);
    write(error, '');
    write(heard, '');
    draw();
  }

  // "Send a test": the list is read after each second until the phone's time or
  // error differs from before. It is answered before the message is sent.
  async function test(device) {
    const before = phones.find((phone) => phone.device === device);
    const mine = round;
    const stale = () => !alive || mine !== round;
    unrefuse(device);
    silent.delete(device);
    sending.add(device);
    write(heard, '');
    draw();
    try {
      await api.post('/admin/push/test', { device });
    } catch (err) {
      if (stale()) return;
      sending.delete(device);
      refused.set(device, {
        why: err.message,
        timer: setTimeout(() => {
          refused.delete(device);
          draw();
        }, REFUSED_FOR),
      });
      draw();
      say(device);
      return;
    }
    let changed = false;
    for (let reads = 0; reads < RESULT_READS && !changed; reads++) {
      await new Promise((done) => { setTimeout(done, RESULT_EVERY); });
      if (stale()) return;
      const answer = await read();
      if (stale()) return;
      const now = answer?.find((phone) => phone.device === device);
      // A phone that is no longer in the list has no result to wait for.
      changed = Boolean(answer) && (!now || now.at !== before.at || now.error !== before.error);
    }
    sending.delete(device);
    if (!changed && !before.error) silent.add(device);
    draw();
    say(device);
  }

  // The row of one phone, in words.
  function say(device) {
    const row = rows.get(device);
    if (row) write(heard, `${row.name.textContent}: ${row.said.textContent}`);
  }

  tick.addEventListener('change', async () => {
    const on = tick.checked;
    config.settings.push.on = on;
    unticked = !on;
    save(config);
    forget();
    onSwitch();
    if (!on) return;
    // Which phones have signed up is known once the computer has the switch.
    try {
      await whenSaved();
    } catch {
      return; // the top line says why
    }
    if (alive && ticked()) read();
  });

  function seen() {
    if (!document.hidden && sends()) read();
    else arrange();
  }
  document.addEventListener('visibilitychange', seen);

  draw();
  if (ticked()) read();

  return {
    node,
    connection(next) {
      ({ known, secured, working } = next);
      draw();
    },
    // The paired phones as they were last read.
    devices(next) {
      paired = next;
      draw();
    },
    // While true, the box can't be changed.
    switching(on) {
      switching = on;
      draw();
    },
    // Switching the connection removes the phones, with their registrations.
    switched() {
      forget();
      if (ticked()) read();
    },
    // A paired phone was renamed or removed.
    changed() {
      if (phones?.length) read();
    },
    update(next) {
      config = next;
      draw();
    },
    destroy() {
      alive = false;
      clearTimeout(timer);
      for (const device of [...refused.keys()]) unrefuse(device);
      document.removeEventListener('visibilitychange', seen);
    },
  };
}

// The card "Add a phone": what a new phone may do, the code to pair it, and what
// came of it. The page has one card and so one live code. onPaired is told the
// phone that has connected; onEnded runs when the list of phones may have changed.
// heading is the card's own. With onNoCamera, "No camera?" runs that and asks for
// no code to type.
export function codeCard({
  api, onPaired, onEnded, heading = 'Add a phone', onNoCamera,
}) {
  let alive = true;
  let asked = 0; // counts codes, so that late answers for an old one are dropped
  let offer = null; // the code on screen
  // What stands above the level: none, wait, code, typed, joined, ran or blocked.
  let shown = 'none';
  let typed = false; // whether that code, or the one that ran out, is to be typed
  let pending = false; // a code has been asked for and is not here yet
  let held = false; // the connection is being switched
  let picked = null; // the level that the person chose
  let made = null; // the level of the code on screen or on its way
  let phones = null; // the paired phones as they were last read
  let link = { kind: null, encrypted: false, setup: false };
  let joined = null; // the phone that has connected
  let listed = false; // whether a reading of the phones has had it
  let pollTimer = 0;
  let tickTimer = 0;

  // A button that does nothing while a code is on its way or none can be made.
  const act = (label, run, attrs) => button(label, () => {
    if (!held && !pending) run();
  }, attrs);

  const showButton = act('Show code', () => newCode(false), { 'data-main': true });

  const qr = el('img', { alt: 'Pairing code', width: 240, height: 240 });
  const camera = act('No camera?', onNoCamera ?? (() => newCode(true)), { class: 'link ph-link' });
  const scan = el('p', {});
  const address = el('p', { class: 'address' });
  const countdown = el('p', { class: 'dim' });
  const noWarning = el('p', { class: 'dim' }, NO_WARNING);
  const newButton = act('New code', () => newCode(false));
  const picture = el('div', { class: 'ph-scan' },
    el('div', { class: 'ph-pic' }, qr, camera),
    el('div', { class: 'ph-words' }, scan, address, countdown, noWarning, newButton));

  const typedAddress = el('p', { class: 'code wrap' });
  const letters = el('p', { class: 'code wrap ph-letters' });
  const pictureButton = act('Show the picture again', () => newCode(false), { 'aria-describedby': 'ph-typed' });
  const typedPlace = el('div', { class: 'ph-typed' },
    el('div', { id: 'ph-typed', class: 'ph-words' },
      el('p', {}, 'On the phone, open'),
      typedAddress,
      el('p', {}, 'Then choose “Type a code” and enter'),
      letters,
      el('p', { class: 'dim' }, 'Works for five minutes, for one phone.')),
    pictureButton);

  const waiting = el('div', { class: 'ph-box ph-wait' });
  const checkButton = act('Check again', () => newCode(typed));
  const blockedPlace = el('div', {});

  const joinedName = el('span', { class: 'ph-who' });
  const joinedMay = el('p', {});
  const another = act('Connect another phone', () => newCode(false));
  const joinedBox = el('div', { class: 'ph-box ph-joined' },
    icon('check'), el('b', {}, joinedName, ' is connected'), joinedMay, another);

  const ranWhy = el('p', {});
  const tried = el('p', { class: 'ph-tried' }, 'A phone tried an old code just now.');
  const again = act('Show a new code', () => newCode(typed), { 'data-main': true });
  const ranBox = el('div', { class: 'ph-box' },
    icon('history'), el('b', {}, 'This code ran out'), ranWhy, tried, again);

  const controls = [showButton, camera, newButton, pictureButton, checkButton, another, again];
  // There from the start, so that what comes into it is read out.
  const news = el('div', { class: 'ph-news', role: 'status' });
  const codeError = el('p', { class: 'error', role: 'alert' });

  const levels = LEVELS.map(([id, label]) => [id, el('button', { type: 'button', onClick: () => choose(id) }, label)]);
  const about = el('p', { class: 'dim', id: 'ph-level-what' });
  const caution = el('div', { class: 'ph-news', role: 'status' });
  const openWifi = note('warn', OPEN_WIFI);
  const levelField = el('div', { class: 'ph-level' },
    el('span', { class: 'ph-label', id: 'ph-level' }, 'A new phone starts as'),
    el('div', {
      class: 'seg wide', role: 'group', 'aria-labelledby': 'ph-level', 'aria-describedby': about.id,
    }, levels.map(([, node]) => node)),
    about);

  const node = card(heading, { class: 'ph-add' },
    showButton, picture, typedPlace, waiting, blockedPlace, news, codeError, levelField, caution);

  // What is chosen for the person: without a paired phone the first one is
  // meant to press keys. null while the phones aren't known.
  const preset = () => {
    if (!phones) return null;
    return phones.length ? 'view' : 'keys';
  };
  const chosenLevel = () => made ?? picked ?? preset();

  // Where the keyboard goes when what had it is gone.
  const primary = () => ({
    none: showButton,
    wait: levels.find(([id]) => id === chosenLevel())?.[1] ?? levels[0][1],
    code: newButton,
    typed: pictureButton,
    joined: another,
    ran: again,
    blocked: checkButton,
  }[shown]);

  function draw() {
    const had = node.contains(document.activeElement) ? document.activeElement : null;
    const level = chosenLevel();
    for (const [id, each] of levels) {
      each.setAttribute('aria-pressed', String(id === level));
      setOff(each, held);
    }
    write(about, level ? WHAT[level] : '');
    const risky = level === 'full' && link.kind !== null && !link.encrypted;
    if (risky !== caution.contains(openWifi)) caution.replaceChildren(...risky ? [openWifi] : []);
    for (const [name, part] of [['none', showButton], ['code', picture], ['typed', typedPlace],
      ['wait', waiting], ['blocked', blockedPlace]]) {
      part.hidden = shown !== name;
    }
    if (shown === 'joined') {
      write(joinedName, joined.name);
      const rights = RIGHTS.filter(([id]) => joined.may.includes(id)).map(([, , short]) => short);
      let may = rights.length ? `It may ${rights.join(', ')}.` : 'It can only view.';
      if (levelOf(joined.may) === 'full') may = 'It has full control.';
      write(joinedMay, `${may} You can change that beside it.`);
    }
    if (shown === 'ran') write(ranWhy, `A code works for ${typed ? 'five' : 'two'} minutes and for one phone.`);
    const box = { joined: joinedBox, ran: ranBox }[shown] ?? null;
    if (news.firstChild !== box) news.replaceChildren(...box ? [box] : []);
    const certificate = link.kind === 'own' && link.encrypted;
    write(scan, certificate ? ENCRYPTED : SCAN);
    noWarning.hidden = !certificate;
    // While a certificate is set up, a code can't be typed.
    camera.hidden = link.setup;
    for (const each of controls) setOff(each, held || pending);
    if (had && (!had.isConnected || had.closest('[hidden]'))) primary().focus();
  }

  function stop() {
    clearTimeout(pollTimer);
    clearInterval(tickTimer);
  }

  // The secret of a code leaves the page with the code.
  function wipe() {
    qr.removeAttribute('src');
    for (const each of [address, typedAddress, letters]) each.textContent = '';
    offer = null;
  }

  // Takes everything off. Returns the code that still works, or null.
  function take() {
    const live = offer;
    asked++;
    stop();
    wipe();
    pending = false;
    made = null;
    joined = null;
    shown = 'none';
    codeError.textContent = '';
    return live;
  }

  // Ends a code on the Mac, so that it stops working at once.
  const endCode = (id) => api.del(`/admin/pair?id=${encodeURIComponent(id)}`);

  function showJoined(device) {
    stop();
    wipe();
    pending = false;
    made = null;
    joined = device;
    listed = false;
    shown = 'joined';
    draw();
    onPaired(device);
  }

  // Ends a code taken off the screen. A phone may have been quicker: then this
  // says so, and returns true.
  async function endShown(id) {
    const mine = asked;
    let paired = false;
    try {
      const { status, device } = await endCode(id);
      if (!alive) return false;
      paired = status === 'paired';
      // Something newer on the card is not replaced; the phone is chosen.
      if (paired && mine === asked) showJoined(device);
      else if (paired) onPaired(device);
    } catch {
      if (!alive) return false;
      codeError.textContent = 'The old code may still work for up to 2 minutes';
    }
    onEnded();
    return paired;
  }

  // Takes back a code on screen.
  function reset() {
    const old = take();
    draw();
    if (old) endShown(old.pairId);
  }

  // A level that is chosen makes a new code at once: the rights belong to the
  // code. The one on screen was made for the other level and ends.
  async function choose(id) {
    if (held) return;
    const same = id === chosenLevel();
    picked = id;
    if (same) return;
    const wantTyped = shown === 'typed';
    const old = take();
    if (old) shown = 'wait';
    made = id;
    pending = true;
    draw();
    const mine = asked;
    if (old && await endShown(old.pairId)) return;
    if (alive && mine === asked) newCode(wantTyped);
  }

  async function newCode(wantTyped) {
    const mine = ++asked;
    stop();
    codeError.textContent = '';
    pending = true;
    draw();
    try {
      // The phones decide the level, if the person has not. If they can't be
      // read, the code is for the least.
      if (!picked && !phones) {
        const read = await api.get('/admin/devices').catch(() => null);
        if (!alive || mine !== asked) return;
        phones = read ?? phones;
      }
      made = picked ?? preset() ?? 'view';
      draw();
      const may = LEVELS.find(([id]) => id === made)[2];
      const next = await api.post('/admin/pair', wantTyped ? { may, typed: true } : { may });
      if (!alive || mine !== asked) {
        endCode(next.pairId).catch(() => {}); // never shown, so nothing to say
        return;
      }
      offer = next;
      typed = wantTyped;
      shown = typed ? 'typed' : 'code';
      if (typed) {
        typedAddress.textContent = offer.address;
        letters.textContent = offer.code;
        qr.removeAttribute('src');
      } else {
        qr.src = `data:image/svg+xml,${encodeURIComponent(offer.qr)}`;
        address.textContent = offer.url;
      }
      joined = null;
      pending = false;
      draw();
      tickTimer = setInterval(tick, TICK);
      pollTimer = setTimeout(poll, POLL);
      tick();
    } catch (err) {
      if (!alive || mine !== asked) return;
      wipe();
      typed = wantTyped;
      pending = false;
      made = null;
      joined = null;
      // "Check again" goes into the new box, and a button that is moved loses the
      // keyboard.
      const checking = blockedPlace.contains(document.activeElement);
      const why = block(err);
      shown = why ? 'blocked' : 'none';
      blockedPlace.replaceChildren(...why ? [why] : []);
      if (!why) codeError.textContent = err.message;
      draw();
      if (checking) primary().focus();
    }
  }

  // What stands in the card for a reason that the person can do something
  // about, or null.
  function block({ cause, message }) {
    let words = null;
    if (cause === 'network') {
      words = ['This computer is on no network',
        'A phone reaches it over Wi-Fi or a cable network. Join one, then check again.'];
    } else if (cause === 'port') {
      words = [message, 'Another program on this computer uses the port that phones connect to. '
        + 'Quit that program, then check again.'];
    }
    return words && cannot({
      kind: 'warn stack', title: words[0], text: words[1], acts: checkButton,
    });
  }

  async function expire() {
    stop();
    wipe();
    made = null;
    shown = 'ran';
    tried.hidden = true;
    draw();
    const mine = asked;
    try {
      const [newest] = await api.get('/admin/arrivals');
      if (!alive || mine !== asked || !newest) return;
      tried.hidden = !(['expired', 'used'].includes(newest.what) && Date.now() - newest.at < OLD_WITHIN);
    } catch {
      // The card says that the code ran out, which is what matters.
    }
  }

  function tick() {
    const left = Math.ceil((offer.expiresAt - Date.now()) / 1000);
    if (left <= 0) {
      expire();
      return;
    }
    countdown.textContent = `Expires in ${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`;
  }

  async function poll() {
    const mine = asked;
    if (!document.hidden) {
      try {
        const { status, device } = await api.get(`/admin/pair?id=${encodeURIComponent(offer.pairId)}`);
        if (!alive || mine !== asked || !offer) return;
        codeError.textContent = '';
        if (status === 'paired') {
          showJoined(device);
          onEnded();
          return;
        }
        if (status === 'expired') {
          expire();
          return;
        }
      } catch (err) {
        if (!alive || mine !== asked || !offer) return;
        codeError.textContent = err.message;
      }
    }
    pollTimer = setTimeout(poll, POLL);
  }

  draw();

  return {
    node,
    show: (wantTyped = false) => newCode(wantTyped),
    reset,
    // While the connection is being switched there is no code, and none is made.
    // The switch removes phones, so a list that was read before it or during it
    // counts no more: the next code reads them again.
    hold(on) {
      if (on) reset();
      phones = null;
      held = on;
      draw();
    },
    // With the certificate the code opens the deck encrypted, and says so.
    connection(state) {
      link = state;
      draw();
    },
    devices(list) {
      phones = list;
      const now = joined && list.find((device) => device.id === joined.id);
      if (now) {
        joined = now;
        listed = true;
      } else if (joined && listed) {
        joined = null;
        shown = 'none';
      }
      draw();
    },
    focus() { primary().focus(); },
    destroy() {
      alive = false;
      stop();
    },
  };
}

export function mount(root, {
  api, config: first, save, whenSaved, tools, part = '', describe,
}) {
  let config = first;
  const product = document.documentElement.dataset.name;
  let alive = true;
  // The connection as connection.js last told it.
  let link = { kind: null, encrypted: false, broken: false, working: false, setup: false };
  let devices = null; // the paired phones as the program last said; null until read
  let chosen = null; // the ID of the phone that the panel is about
  const wish = takeAsked('phones') ?? {};
  let asking = wish.phone ?? null; // another view wants this phone shown
  // Another view asks for a code: shown once it is known how phones connect.
  let wanted = wish.code ? { typed: Boolean(wish.typed) } : null;
  let panel = null; // {id, update}: the panel of that phone
  let sheet = null; // the drawer, in a narrow window
  let shownState = ''; // the state in the top line
  let shownPart = ''; // the part on screen, or "" for the page itself
  let signedFor = null; // the phone whose sign-up for notifications was asked for
  let signed = null; // whether it has signed up; null until answered
  let refused = null; // {id, why}: a change of rights that the program refused
  const busy = new Set(); // phones whose change of rights is under way
  const rows = new Map(); // by phone: {item, node, name, sum, state}
  let listAsked = 0; // counts readings of the list
  let listTaken = 0; // the newest one that was shown, or is out of date
  let listTimer = 0;

  const notify = createNotify({
    api,
    product,
    config,
    save,
    whenSaved,
    onSwitch: () => {
      signedFor = null;
      drawSide();
    },
    connect: () => connection.focus(),
  });
  // The names of the paired phones, for a question; null if they aren't known.
  const names = () => (devices && !listError.textContent ? devices.map((device) => device.name) : null);
  const codes = codeCard({
    api,
    // It is chosen by itself. The focus stays where it is, so not while it is in
    // the panel of another phone.
    onPaired: (device) => {
      listTaken = listAsked; // an answer on its way may not have this phone
      if (sheet?.isOpen || side.contains(document.activeElement)) return;
      chosen = device.id;
    },
    onEnded: loadDevices,
  });
  const cards = el('div', { class: 'ph-pair' });
  const list = el('ul', { class: 'ph-rows' });
  const none = empty('phones', 'No phone yet', NO_PHONE);
  none.hidden = true;
  const listError = el('p', { class: 'error', role: 'alert' });

  const phones = card('Paired phones', { class: 'ph-list' }, none, list, listError);
  const page = el('div', { class: 'page' },
    el('div', { class: 'phones column' },
      cards,
      phones,
      notify.node));
  const side = el('aside', { class: 'panel p-over ph-side' });
  const work = el('div', { class: 'work phones-view' }, page, side);
  root.append(work);

  // What the panel says while no phone is chosen.
  const nobody = [
    el('header', {}, el('h2', {}, 'What a phone can be allowed')),
    el('div', { class: 'scroll' }, el('div', { class: 'sect' },
      el('ul', { class: 'ph-rights' }, RIGHTS.map(([, name, , covers]) => el('li', {},
        name, el('small', { class: 'dim' }, covers)))),
      el('p', {}, 'Full control is the first four.'),
      el('p', {}, 'The last two also need an encrypted connection.'))),
    el('div', { class: 'foot' },
      el('p', { class: 'hint' }, 'Each phone has its own rights. You can change them at any time.')),
  ];

  const find = (id) => devices?.find((device) => device.id === id);
  const pathOf = (id) => `/admin/devices/${encodeURIComponent(id)}`;

  // The state in the top line: [kind, words], or null while it isn't known.
  function stateNow() {
    const { kind, encrypted, broken, working } = link;
    if (kind === 'own' && encrypted) return ['', 'Private on this network'];
    if (broken) return ['warn', 'Phones can\'t connect'];
    if (kind === null || working) return null;
    if (kind === 'tailscale') return ['', 'Private anywhere'];
    return ['warn', 'Wi-Fi, not encrypted'];
  }

  function drawState() {
    const next = stateNow();
    const words = next?.[1] ?? '';
    if (words === shownState) return;
    shownState = words;
    clear(stateLine);
    if (next) stateLine.append(pill(...next));
  }

  function newRow(id) {
    const two = twoLines('', '');
    const state = el('span', { class: 'ph-state' });
    const node = el('button', { type: 'button', class: 'item tall ph-row', onClick: () => pick(id) },
      tile('phones'), two, state, icon('chev'));
    return {
      item: el('li', {}, node), node, name: two.firstChild, sum: two.lastChild, state,
    };
  }

  // The rows are kept by phone and written in place, so that the focus stays.
  function drawRows() {
    const gone = new Set(rows.keys());
    (devices ?? []).forEach((device, i) => {
      gone.delete(device.id);
      if (!rows.has(device.id)) rows.set(device.id, newRow(device.id));
      const row = rows.get(device.id);
      for (const [target, text] of [[row.name, device.name], [row.sum, summary(device.may)]]) {
        write(target, text);
        target.title = text;
      }
      const seen = device.online ? 'Online' : lastSeen(device.lastSeen);
      if (row.state.textContent !== seen) {
        row.state.replaceChildren(
          ...device.online ? [el('span', { class: 'dot', 'aria-hidden': 'true' })] : [], seen);
      }
      if (device.id === chosen) row.node.setAttribute('aria-current', 'true');
      else row.node.removeAttribute('aria-current');
      if (list.children[i] !== row.item) list.insertBefore(row.item, list.children[i] ?? null);
    });
    for (const id of gone) {
      rows.get(id).item.remove();
      rows.delete(id);
    }
    none.hidden = devices?.length !== 0;
    list.hidden = !devices?.length;
  }

  function unchoose() {
    sheet?.destroy();
    sheet = null;
    chosen = null;
    refused = null;
    drawRows();
    drawSide();
  }

  // A click on a row. In a narrow window the panel rises over the page.
  function pick(id) {
    const narrow = !matchMedia(WIDE).matches;
    if (chosen !== id || narrow) signedFor = null;
    if (chosen !== id) refused = null;
    chosen = id;
    sheet?.destroy();
    sheet = null;
    panel?.keep();
    drawRows();
    drawSide();
    if (!narrow) return;
    sheet = drawer(side, { name: find(id).name, opener: rows.get(id).node, kind: 'sheet' });
    sheet.open();
  }

  // "Close": a sheet goes; a panel in the page is about no phone again.
  function dismissPanel() {
    if (sheet?.isOpen) {
      sheet.close();
      return;
    }
    const row = rows.get(chosen)?.node;
    unchoose();
    row?.focus();
  }

  // Whether the phone has signed up to be notified, asked once for its panel.
  async function askSigned(id) {
    signedFor = id;
    signed = null;
    try {
      const all = await api.get('/admin/push');
      if (!alive || signedFor !== id) return;
      signed = all.some((phone) => phone.device === id);
      drawSide();
    } catch {
      // The card "Notifications" says why.
    }
  }

  function notified(id) {
    if (link.kind === null) return '';
    if (link.kind === 'wifi') return 'Need an encrypted connection';
    if (!config.settings.push.on) return 'Off';
    if (signedFor !== id) askSigned(id);
    if (signed === null) return '';
    return signed ? 'On' : 'Off';
  }

  // How many keys of all profiles a phone with these rights can use.
  function usable(may) {
    const keys = config.profiles.flatMap((p) => p.pages).flatMap((p) => p.keys);
    const can = keys.filter((key) => {
      const right = rightOf(key.action);
      if (right === '') return true;
      return may.includes(right) && (link.encrypted || (right !== 'read' && right !== 'type'));
    });
    return `${can.length} of ${keys.length}`;
  }

  // One change of rights: sent at once, with the whole list. A right is not shown
  // as given before the program has said so.
  async function allow(id, may, from) {
    busy.add(id);
    refused = null;
    drawSide(); // the controls show what the program last said, and are off
    try {
      await api.patch(pathOf(id), { may });
      const device = find(id);
      if (device) device.may = may;
      listTaken = listAsked;
    } catch (err) {
      refused = { id, why: err.message };
    }
    if (!alive) return;
    drawRows();
    drawSide();
    await loadDevices();
    busy.delete(id);
    if (!alive) return;
    drawSide();
    // A control that is off loses the focus.
    if (document.activeElement === document.body && from.isConnected) from.focus();
  }

  // The panel of one phone. It is built once and then written in place.
  function buildPanel(id) {
    const title = el('h2', {});
    const online = pill('', 'Online');
    const close = iconButton('close', 'Close', dismissPanel);
    const name = el('input', {
      id: 'ph-name', type: 'text', value: find(id).name, 'aria-label': 'Phone name',
    });
    let written = find(id).name; // the name that was last put into the field
    const nameError = el('p', { class: 'error', role: 'alert' });
    name.addEventListener('change', async () => {
      const value = name.value;
      nameError.textContent = '';
      try {
        await api.patch(pathOf(id), { name: value });
      } catch (err) {
        nameError.textContent = err.message;
        return;
      }
      notify.changed();
      const device = find(id);
      if (!alive || !device) return;
      device.name = value;
      listTaken = listAsked;
      drawRows();
      drawSide();
    });
    const since = el('p', {});
    const sum = el('span', {});
    const rightsError = el('p', { class: 'error', role: 'alert' });
    const levels = LEVELS.map(([level, label]) => {
      const node = el('button', { type: 'button' }, label);
      node.addEventListener('click', () => {
        const { may } = find(id);
        const next = withLevel(may, level);
        if (next.length === may.length && next.every((right) => may.includes(right))) return;
        allow(id, next, node);
      });
      return [level, node];
    });
    const switches = RIGHTS.map(([right]) => {
      const node = toggle();
      node.addEventListener('change', () => {
        const { may } = find(id);
        allow(id, RIGHTS.map(([each]) => each)
          .filter((each) => (each === right ? node.checked : may.includes(each))), node);
      });
      return [right, node];
    });
    const keys = el('span', { class: 'ph-value' });
    const push = el('span', { class: 'ph-value' });
    const remove = el('button', { type: 'button', class: 'btn', 'data-danger': true }, 'Remove');
    const foot = el('div', { class: 'foot' }, remove);
    let question = null; // stands in the foot's place
    const keep = () => {
      question?.replaceWith(foot);
      question = null;
    };
    remove.addEventListener('click', () => {
      question = ask({
        title: ['Remove ', el('span', { class: 'ph-who' }, find(id).name), '?'],
        text: REMOVING,
        stay: 'Keep it',
        go: 'Remove phone',
        onStay: () => {
          keep();
          remove.focus();
        },
        onGo: async () => {
          await api.del(pathOf(id));
          notify.changed();
          listTaken = listAsked;
          await loadDevices();
          if (!alive || document.activeElement !== document.body) return;
          const first = list.querySelector('button');
          if (first) first.focus();
          else codes.focus();
        },
      });
      foot.replaceWith(question);
    });
    const line = (label, value) => el('div', { class: 'line' }, el('span', { class: 'grow' }, label), value);

    clear(side).append(
      el('header', {}, title, online, el('div', { class: 'right' }, close)),
      el('div', { class: 'scroll' },
        el('div', { class: 'sect' },
          el('div', { class: 'field' }, el('label', { for: 'ph-name' }, 'Name'), name, nameError),
          since),
        el('div', { class: 'sect' },
          el('h3', {}, 'What this phone may do', sum),
          rightsError,
          el('div', { class: 'seg wide', role: 'group', 'aria-label': 'Level' }, levels.map(([, node]) => node)),
          el('div', {}, RIGHTS.map(([right, label, , covers], i) => option(
            `ph-may-${right}`, switches[i][1], label, el('p', {}, covers)))),
          el('p', {}, EVERY_PHONE)),
        el('div', { class: 'sect' },
          el('h3', {}, 'On this phone'),
          line('Keys it can use', keys),
          line('Notifications', push))),
      foot);

    return {
      id,
      keep, // takes back a question that was left open
      update(device) {
        write(title, device.name);
        title.title = device.name;
        online.hidden = !device.online;
        if (device.name !== written && document.activeElement !== name) {
          written = device.name;
          name.value = written;
        }
        write(since, `Paired on ${day.format(device.createdAt)}.`);
        write(sum, summary(device.may));
        write(rightsError, refused?.id === id ? refused.why : '');
        const at = levelOf(device.may);
        for (const [level, node] of levels) {
          node.setAttribute('aria-pressed', String(level === at));
          node.disabled = busy.has(id);
        }
        for (const [right, node] of switches) {
          node.checked = device.may.includes(right);
          node.disabled = busy.has(id);
        }
        write(keys, usable(device.may));
        write(push, notified(id));
      },
    };
  }

  function drawSide() {
    const device = find(chosen);
    if (!device) {
      if (panel || !side.firstChild) clear(side).append(...nobody);
      panel = null;
      return;
    }
    if (panel?.id !== device.id) panel = buildPanel(device.id);
    panel.update(device);
  }

  // Reads the list, and again in a while as long as the page is visible.
  async function loadDevices() {
    clearTimeout(listTimer);
    const mine = ++listAsked;
    let next = null;
    let why = '';
    try {
      next = await api.get('/admin/devices');
    } catch (err) {
      why = err.message;
    }
    if (!alive) return;
    if (mine > listTaken) {
      listTaken = mine;
      write(listError, why);
      if (next) {
        devices = next;
        codes.devices(next);
        notify.devices(next);
        connection.named();
        drawRows();
        if (chosen && !find(chosen)) unchoose();
        else drawSide();
        // As a click on its row, once the list is there.
        if (asking && find(asking)) {
          pick(asking);
          if (!sheet) rows.get(asking).node.focus();
        }
        asking = null;
      }
    }
    if (mine !== listAsked) return; // the newer reading arranges the next
    clearTimeout(listTimer);
    if (!document.hidden) listTimer = setTimeout(loadDevices, LIST_AGAIN);
  }

  function seen() {
    if (document.hidden) clearTimeout(listTimer);
    else loadDevices();
  }
  document.addEventListener('visibilitychange', seen);

  // The top line: the state, and behind it what a part has to say.
  const stateLine = el('span', { class: 'ph-state-line' });
  const connection = mountConnection(cards, {
    api,
    names,
    reload: loadDevices,
    describe,
    onState,
    onBusy: (on) => notify.switching(on),
    onSwitching: () => codes.hold(true),
    onSwitched: () => {
      codes.hold(false);
      notify.switched();
    },
    onCode: () => codes.show(),
  });
  cards.append(codes.node);
  root.append(connection.page);
  tools.append(stateLine, connection.tools);

  // One card and one live code: it stands on the page, or in the part on screen
  // where that has a place for it.
  function placeCode() {
    const place = connection.codePlace ?? cards;
    if (codes.node.parentNode !== place) place.append(codes.node);
  }

  // The code that was asked for, with the keyboard on it unless the person has
  // taken it elsewhere meanwhile.
  async function showWanted(typed) {
    await codes.show(typed);
    if (!alive) return;
    const at = document.activeElement;
    if (at !== document.body && !at.matches('h1')) return;
    codes.node.scrollIntoView({ block: 'nearest' });
    codes.focus();
  }

  function onState(state) {
    link = state;
    codes.connection(state);
    const { kind, working } = state;
    notify.connection({ known: kind !== null, secured: kind === 'own' || kind === 'tailscale', working });
    drawState();
    drawSide();
    placeCode();
    if (wanted && kind !== null && !working) {
      const { typed } = wanted;
      wanted = null;
      showWanted(typed && !state.setup);
    }
  }

  // Shows the page ("") or one of its parts.
  function go(next, quiet = false) {
    if (next === shownPart) return;
    shownPart = next;
    sheet?.destroy(); // the choice stays
    sheet = null;
    work.hidden = next !== '';
    connection.go(next, quiet);
    placeCode();
  }

  drawRows();
  drawSide();
  go(part, true);
  loadDevices();

  return {
    go,
    update(next) {
      config = next;
      notify.update(next);
      drawSide();
    },
    destroy() {
      alive = false;
      codes.destroy();
      clearTimeout(listTimer);
      document.removeEventListener('visibilitychange', seen);
      sheet?.destroy();
      connection.destroy();
      notify.destroy();
      work.remove();
    },
  };
}
