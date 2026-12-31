// The Phones page: the connection, pairing a phone, the list of paired phones,
// the panel of the chosen phone and the notifications on a locked phone.

import { el, clear } from '/s/shared/dom.js';
import { button, createOwn, goBack, switchOver } from './own.js';
import { icon } from './icons.js';
import {
  ask, card, drawer, empty, iconButton, lastSeen, note, option, pill, tile, toggle, twoLines,
} from './parts.js';
import { takeAsked } from './open.js';
import { FULL, LEVELS, RIGHTS, levelOf, rightOf, summary, withLevel } from './rights.js';
import { ago } from './settings.js';

const POLL = 1000;
const TICK = 250;
const DAY = 24 * 60 * 60 * 1000;
const LIST_EVERY = 30000; // between two readings of the phones that have signed up
const LIST_FIRST = 5000; // while nobody has signed up yet
const RESULT_EVERY = 1000; // and after "Send a test", until its result is there
const RESULT_READS = 12; // at most
const REFUSED_FOR = 5000; // how long a refused test stands in its row
const LIST_AGAIN = 10000; // between two readings of the paired phones
const WIDE = '(min-width: 1370px)'; // from here on the panel stands in the page

const NOTIFY = 'Let phones be notified while they are locked';
const SERVERS = 'Your Mac then sends a short, encrypted message through the servers of Google, Apple or '
  + 'Mozilla, whichever your phone\'s browser uses. They learn that and when it was sent, not what it says. '
  + 'It never names a session, project or command.';
const COMPANY = 'Before you turn this on for a work computer, check that your company allows it to contact '
  + 'these servers.';
const ASLEEP = 'While your Mac sleeps, nothing is sent.';
const NEEDS_PRIVATE = 'This needs a private connection first. Turn one on above.';
const NOT_NOW = 'Nothing can be sent now: this needs a private connection. Turn one on above.';
const PHONE_FIRST = 'With \'Phone first\', requests go to the computer while the phone is locked. '
  + 'To answer them on the phone, choose \'Both at once\' under Agents.';
const NOBODY = 'On each phone: tap the profile name, then \'Notify when locked\'.';
const FORGOTTEN = 'Off. The phones forget it the next time they open the deck.';

const WIFI = 'Wi-Fi: what the phone shows is sent unencrypted. Use this only on a network you trust.';
const ON = 'Private: phones connect encrypted, through your tailnet. The Wi-Fi port is closed.';
const BROKEN = 'Private, but not reachable: Tailscale is off, or its rule is missing. '
  + 'Phones can\'t connect. The Wi-Fi port stays closed.';
const EXPOSED = 'A Tailscale rule points at the editor\'s port. '
  + 'Remove it: the editor is meant for this Mac only.';
const WORKING = 'Switching the connection. This can take a minute.';
// Above and below a pairing code while the own-certificate mode is on.
const ENCRYPTED = 'Scan this with the phone. The deck opens encrypted.';
const NO_WARNING = 'If the phone shows a warning, stop there: it doesn\'t have this certificate yet.';

// Why the connection can't be made private yet, by state.
const BLOCKERS = {
  missing: (product) => 'This needs Tailscale on this Mac and on the phone, signed in to the same account. '
    + `${product} doesn't install it. Get it from tailscale.com.`,
  stopped: () => 'Tailscale is installed but not connected. Open it and sign in.',
  nohttps: () => 'Your tailnet doesn\'t issue HTTPS certificates yet. '
    + 'Turn on MagicDNS and HTTPS Certificates on the DNS page of Tailscale\'s admin console.',
  busy: () => 'Tailscale already uses port 47802 for something else.',
};

const REMOVING = 'It is signed out at once and shows the deck no more. To use it again, pair it again. '
  + 'Its name, what it may do and its notifications are forgotten.';
const EVERY_PHONE = 'Every phone sees the deck, which apps run, and the names and states of sessions.';
const NO_PHONE = 'Scan the code with a phone\'s camera. It appears here as soon as it connects.';

const day = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', year: 'numeric' });

// What turning the private connection on would do.
function plan({ address, command }, product) {
  const host = address.replace(/^https:\/\//, '').replace(/:\d+$/, '');
  const code = (text) => el('code', {}, text);
  return el('ul', {},
    el('li', {}, 'Tailscale will offer ', code(address),
      ` inside your tailnet and pass it to ${product} on this Mac.`),
    el('li', {}, 'It runs: ', code(command)),
    el('li', {}, 'The Wi-Fi port closes. Paired phones are removed and must be paired again, with Tailscale turned on.'),
    el('li', {}, 'The name ', code(host),
      ' will appear in public certificate logs. Rename the Mac in Tailscale first if it says too much.'),
    el('li', {}, 'Others in your tailnet can open the page, but can\'t use it without pairing.'));
}

// The card "Notifications": the switch, and the phones that have signed up.
// The rows are updated in place, so that reading the list again keeps the focus.
function createNotify({
  api, product, config: first, save, whenSaved, onSwitch,
}) {
  let config = first;
  let alive = true;
  let known = false; // whether the program has said how the connection is
  let secured = false; // a private connection of either kind is on
  let working = false; // the program says that it is being switched
  let switching = false; // a request that switches it is under way
  let unticked = false; // the box was unticked on this page
  let phones = null; // those that have signed up; null until read
  let timer = 0;
  let round = 0; // counts what makes the list and its tests out of date
  let asked = 0; // counts readings, so that an older answer changes nothing
  let taken = 0; // the newest reading that was shown, or is out of date
  const rows = new Map(); // by device: {node, text, send}
  const sending = new Set(); // devices whose test has no result yet
  const silent = new Set(); // no result in time, until the next reading
  const refused = new Map(); // by device: {why, timer}

  const tick = toggle();
  const state = el('p', { role: 'status' });
  const phoneFirst = el('p', {}, PHONE_FIRST);
  const nobody = el('p', {}, NOBODY);
  const list = el('ul', { class: 'list' });
  const error = el('p', { class: 'error', role: 'alert' });
  const node = card('Notifications', { class: 'notify' },
    option('ph-notify', tick, NOTIFY, [SERVERS, COMPANY, ASLEEP].map((text) => el('p', {}, text))),
    state,
    phoneFirst,
    nobody,
    list,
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

  function sent(at) {
    const days = Math.floor((Date.now() - at) / DAY);
    return days < 1 ? ago(at) : `${days} ${days === 1 ? 'day' : 'days'} ago`;
  }

  function line({ device, name, at, error: problem }) {
    if (refused.has(device)) return refused.get(device).why;
    if (silent.has(device)) return `${name}: no answer yet`;
    if (problem) return `${name}: ${problem}`;
    return `${name}: ${at ? `last sent ${sent(at)}` : `nothing sent since ${product} was started`}`;
  }

  function newRow(device) {
    const text = el('span', {});
    const send = button('Send a test', () => test(device));
    return { node: el('li', {}, el('div', { class: 'row' }, text, send)), text, send };
  }

  // A text is written only when it changes, so that it isn't read out again.
  function say(target, text) {
    if (target.textContent !== text) target.textContent = text;
  }

  function drawRows() {
    const gone = new Set(rows.keys());
    (phones ?? []).forEach((phone, i) => {
      const id = phone.device;
      gone.delete(id);
      if (!rows.has(id)) rows.set(id, newRow(id));
      const row = rows.get(id);
      say(row.text, line(phone));
      say(row.send, sending.has(id) ? 'Sending' : 'Send a test');
      row.send.disabled = sending.has(id);
      if (list.children[i] !== row.node) list.insertBefore(row.node, list.children[i] ?? null);
    });
    for (const id of gone) {
      rows.get(id).node.remove();
      rows.delete(id);
    }
  }

  function draw() {
    const on = sends();
    tick.checked = ticked();
    // Without a private connection it can only be unticked.
    tick.disabled = !known || working || switching || (!secured && !ticked());
    let text = '';
    if (known && !secured) text = ticked() ? NOT_NOW : NEEDS_PRIVATE;
    else if (unticked && !ticked()) text = FORGOTTEN;
    say(state, text);
    state.hidden = !text;
    phoneFirst.hidden = !(on && config.settings.claude.hold === 'handoff');
    nobody.hidden = !(on && phones?.length === 0);
    list.hidden = !(on && phones?.length);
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
    say(error, why);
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
    say(error, '');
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

// "Make private" or "Repair" is under way. Kept outside mount, so that leaving
// the page and coming back ends as staying would have.
let turningOn = false;

export function mount(root, { api, config: first, save, whenSaved, tools }) {
  let config = first;
  const product = document.documentElement.dataset.name;
  let alive = true;
  // The private connection as last answered. The state "wifi" is off: null when
  // not asked yet, else an answer shown that way, with what is left to say. Until
  // the program has said which, it is undefined.
  let view;
  let asked = 0; // counts codes, so that late answers for an old one are dropped
  let offer = null;
  let pending = false; // a code has been asked for and is not here yet
  let devices = null; // the paired phones as the program last said; null until read
  let chosen = null; // the ID of the phone that the panel is about
  let asking = takeAsked('phones')?.phone ?? null; // another view wants this phone shown
  let panel = null; // {id, update}: the panel of that phone
  let sheet = null; // the drawer, in a narrow window
  let secured = false; // phones connect through a connection that is private
  let isEncrypted = false; // and it works
  let known = false; // whether the program has said how the connection is
  let shownState = ''; // the state in the top line
  let signedFor = null; // the phone whose sign-up for notifications was asked for
  let signed = null; // whether it has signed up; null until answered
  let refused = null; // {id, why}: a change of rights that the program refused
  const busy = new Set(); // phones whose change of rights is under way
  const rows = new Map(); // by phone: {item, node, name, sum, state}
  let listAsked = 0; // counts readings of the list
  let listTaken = 0; // the newest one that was shown, or is out of date
  let listTimer = 0;
  let pollTimer = 0;
  let tickTimer = 0;
  let askTimer = 0; // asks again while the connection is being switched

  const qr = el('img', { alt: 'Pairing code', width: 240, height: 240 });
  const address = el('p', { class: 'address' });
  const countdown = el('p', { class: 'dim' });
  const encrypted = el('p', { hidden: true }, ENCRYPTED);
  const noWarning = el('p', { class: 'dim', hidden: true }, NO_WARNING);
  const code = el('div', { class: 'ph-scan', hidden: true },
    qr,
    el('div', {}, encrypted, address, countdown, noWarning));
  const connectionText = el('div', { role: 'status' });
  const exposedText = el('span', {});
  const exposed = note('warn', exposedText);
  exposed.setAttribute('role', 'alert');
  exposed.hidden = true;
  const message = el('p', { class: 'error', role: 'alert' });
  const actions = el('div', { class: 'row' });
  const connectionError = el('p', { class: 'error', role: 'alert' });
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
  });
  // The names of the paired phones, for a question; null if they aren't known.
  const names = () => (devices && !listError.textContent ? devices.map((device) => device.name) : null);
  const own = createOwn({
    api,
    product,
    phones: names,
    onRender: render,
    onError: (why) => { connectionError.textContent = why; },
    onTailscale: () => turn(),
    // Switching changes the address, so a code on screen is of no further use.
    onSwitching: () => {
      resetCode();
      again.disabled = true;
      notify.switching(true);
    },
    onSwitched: () => {
      again.disabled = false;
      loadDevices(); // switching removes the paired phones
      notify.switching(false);
      notify.switched();
    },
    onConnect: newCode,
  });
  const notes = [
    'The first time, macOS asks whether to accept incoming connections. Choose Allow.',
    'Use this only on a Wi-Fi network you trust. Commands are sent unencrypted.',
  ].map((text) => el('p', { class: 'dim', hidden: true }, text));
  const questions = el('div', { class: 'ask-place' }); // of Tailscale's buttons
  const connection = card('Connection', { class: 'connection' },
    connectionText,
    exposed,
    message,
    actions,
    questions,
    own.node,
    connectionError,
    notes);
  const connected = el('p', {});
  const paired = el('div', { role: 'status', hidden: true },
    connected,
    el('p', {}, `To come back here later, use the menu bar icon or open ${product} again.`));
  const choice = el('select', {},
    el('option', { value: 'full' }, 'Full control'),
    el('option', { value: 'view' }, 'View only'));
  // A code on screen, or one on its way, was made for the other choice.
  choice.addEventListener('change', () => {
    if (code.hidden && !pending) return;
    resetCode();
    again.disabled = false;
  });
  const gets = el('label', { class: 'field' }, el('span', { class: 'dim' }, 'A new phone gets'), choice);
  const again = el('button', { type: 'button', class: 'btn', 'data-main': true, onClick: newCode }, 'Show code');
  const codeError = el('p', { class: 'error', role: 'alert' });
  const list = el('ul', { class: 'ph-rows' });
  const none = empty('phones', 'No phone yet', NO_PHONE);
  none.hidden = true;
  const listError = el('p', { class: 'error', role: 'alert' });

  // Pairing and the phones, hidden while the connection is being chosen or set up.
  const add = card('Add a phone', { class: 'ph-add' }, gets, again, code, paired, codeError);
  const phones = card('Paired phones', { class: 'ph-list' }, none, list, listError);
  const page = el('div', { class: 'page' },
    el('div', { class: 'phones column' },
      el('div', { class: 'ph-pair' }, connection, add),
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
    if (own.on) return ['', 'Private on this network'];
    // Own certificate, and the certificate can't be used.
    if ((own.shown && !own.guided) || view?.state === 'broken') return ['warn', 'Phones can\'t connect'];
    if (view === undefined || view?.state === 'working') return null;
    if (view?.on) return ['', 'Private anywhere'];
    return ['warn', 'Wi-Fi, not encrypted'];
  }

  function drawState() {
    const next = stateNow();
    const words = next?.[1] ?? '';
    if (words === shownState) return;
    shownState = words;
    clear(tools);
    if (next) tools.append(pill(...next));
  }

  // The text and the buttons of the connection's state, and the place of a
  // question where a button has one.
  function connectionParts() {
    const state = view === null ? 'wifi' : view.state;
    switch (state) {
      case 'working':
        return [el('p', {}, WORKING), []];
      case 'wifi':
        return [el('p', {}, WIFI), [button('Make it private…', own.choose)]];
      case 'ready': {
        const [make, place] = switchOver(button('Make private'), () => turn(true, true), names);
        return [plan(view, product), [
          make,
          button('Cancel', () => {
            view = view.left ? { ...view, state: 'wifi' } : null;
            connectionError.textContent = '';
            render();
          }),
        ], place];
      }
      case 'on':
      case 'broken': {
        const [leave, place] = goBack(() => turn(false, true), { phones: names });
        if (state === 'broken') return [el('p', {}, BROKEN), [button('Repair', () => turn(true)), leave], place];
        return [[el('p', {}, ON), el('p', { class: 'address' }, view.address)], [leave], place];
      }
      default:
        return [el('p', {}, BLOCKERS[state](product)), [button('Check again', () => turn())]];
    }
  }

  function render() {
    const theirs = own.shown; // the own-certificate views take this place
    known = view !== undefined;
    secured = Boolean(view?.on) || own.on || (theirs && !own.guided);
    isEncrypted = own.on || view?.state === 'on';
    const wifi = !theirs && (view === null || view?.state === 'wifi');
    for (const note of notes) note.hidden = !wifi;
    add.hidden = own.guided;
    phones.hidden = own.guided;
    notify.node.hidden = own.guided;
    encrypted.hidden = !own.on;
    noWarning.hidden = !own.on;
    connectionText.hidden = theirs;
    actions.hidden = theirs;
    message.hidden = theirs;
    own.render(wifi);
    // The own certificate's mode stays on while the certificate can't be used:
    // the phones and their registrations remain.
    notify.connection({ known, secured, working: view?.state === 'working' });
    drawState();
    drawSide();
    if (view === undefined) return;
    exposedText.textContent = view?.exposed ? EXPOSED : '';
    exposed.hidden = !view?.exposed;
    if (theirs) {
      clear(questions);
      return;
    }
    const [text, buttons, place] = connectionParts();
    // A rule that is left shows on the Wi-Fi view and not on the plan.
    const onPlan = view?.left && view.state === 'ready';
    // It only takes the rule away: the phones are gone already.
    if (view?.left && !onPlan) buttons.push(button('Try again', () => turn(false)));
    clear(connectionText).append(...[text].flat());
    clear(actions).append(...buttons);
    clear(questions).append(...(place ? [place] : []));
    message.textContent = onPlan ? '' : view?.message ?? '';
  }

  // Takes an answer about the private connection; null is the state "wifi". While
  // the connection is being switched, it is asked for again until that is done.
  function take(next) {
    const was = view?.state === 'working';
    const now = next?.state === 'working';
    clearTimeout(askTimer);
    if (now && !was) {
      resetCode();
      again.disabled = true;
    } else if (was && !now) {
      again.disabled = false;
      loadDevices(); // switching removes the paired phones
      notify.switched();
    }
    view = next;
    if (now) {
      askTimer = setTimeout(follow, POLL);
      return;
    }
    if (was && next && !next.on) {
      // A change that ends off says what is left to say on the Wi-Fi view.
      if (next.left || next.message) view = { ...next, state: 'wifi' };
      // Back on Wi-Fi with nothing left to say. After turning on, the state
      // stays: it says what is missing.
      else if (!turningOn) view = null;
    }
    turningOn = false;
  }

  async function follow() {
    let next;
    try {
      next = await api.get('/admin/private');
    } catch (err) {
      if (!alive) return;
      connectionError.textContent = err.message;
      askTimer = setTimeout(follow, POLL);
      return;
    }
    if (!alive) return;
    connectionError.textContent = '';
    take(next);
    // Left as it is while nothing changes, so that it is not announced again.
    if (next.state !== 'working') render();
  }

  // Asks for the state of the private connection, or turns it on or off.
  // question says that a question sent it: a failure is thrown, for it to say.
  async function turn(on, question = false) {
    for (const node of actions.children) node.disabled = true;
    if (!question) clear(questions);
    connectionError.textContent = '';
    if (on !== undefined) notify.switching(true);
    try {
      const next = on === undefined
        ? await api.get('/admin/private')
        : await api.post('/admin/private', { on });
      if (!alive) return;
      notify.switching(false);
      if (on !== undefined) turningOn = on;
      own.leave(); // the choice leads here
      take(next);
    } catch (err) {
      if (!alive) return;
      notify.switching(false);
      // Nothing is drawn anew, so that the question stays.
      if (question && questions.querySelector('.e-ask')) {
        for (const node of actions.children) node.disabled = false;
        throw err;
      }
      connectionError.textContent = err.message;
    }
    render();
  }

  // Nothing is asked about either private connection unless the system says that
  // there is something to know.
  async function open() {
    try {
      const system = await api.get('/admin/system');
      if (system.own) await own.load();
      const next = system.private ? await api.get('/admin/private') : null;
      if (!alive) return;
      // Off shows as Wi-Fi: the plan comes only after "Make it private…".
      take(next && !next.on && next.state !== 'working' ? { ...next, state: 'wifi' } : next);
    } catch (err) {
      if (!alive) return;
      connectionError.textContent = err.message;
    }
    render();
  }

  function stop() {
    clearTimeout(pollTimer);
    clearInterval(tickTimer);
  }

  // Ends a code on the Mac, so that it stops working at once.
  const endCode = (id) => api.del(`/admin/pair?id=${encodeURIComponent(id)}`);

  function showConnected(device) {
    const only = device.may.length ? '' : ' It can only view.';
    connected.textContent = `${device.name} is connected.${only}`;
    paired.hidden = false;
    // It is chosen by itself. The focus stays where it is, so not while it is in
    // the panel of another phone.
    if (!sheet?.isOpen && !side.contains(document.activeElement)) {
      chosen = device.id;
      listTaken = listAsked; // an answer on its way may not have this phone
    }
  }

  // Ends a code taken off the screen. A phone may have been quicker.
  async function endShown(id) {
    try {
      const { status, device } = await endCode(id);
      if (!alive) return;
      if (status === 'paired') showConnected(device);
    } catch {
      if (!alive) return;
      codeError.textContent = 'The old code may still work for up to 2 minutes';
    }
    loadDevices();
  }

  // Takes back a code on screen.
  function resetCode() {
    const live = !code.hidden && qr.dataset.expired === undefined;
    const old = offer;
    asked++;
    stop();
    offer = null;
    pending = false;
    code.hidden = true;
    paired.hidden = true;
    codeError.textContent = '';
    again.textContent = 'Show code';
    again.setAttribute('data-main', '');
    if (live) endShown(old.pairId);
  }

  async function newCode() {
    const mine = ++asked;
    stop();
    codeError.textContent = '';
    again.disabled = true;
    pending = true;
    try {
      const may = choice.value === 'full' ? FULL : [];
      const next = await api.post('/admin/pair', { may });
      if (!alive || mine !== asked) {
        endCode(next.pairId).catch(() => {}); // never shown, so nothing to say
        return;
      }
      offer = next;
      qr.src = `data:image/svg+xml,${encodeURIComponent(offer.qr)}`;
      delete qr.dataset.expired;
      address.textContent = offer.url;
      countdown.hidden = false;
      code.hidden = false;
      again.textContent = 'New code';
      again.removeAttribute('data-main');
      paired.hidden = true;
      tickTimer = setInterval(tick, TICK);
      tick();
      pollTimer = setTimeout(poll, POLL);
    } catch (err) {
      if (!alive || mine !== asked) return;
      code.hidden = true;
      codeError.textContent = err.message;
    }
    pending = false;
    again.disabled = false;
  }

  function expire() {
    clearInterval(tickTimer);
    qr.dataset.expired = '';
    countdown.hidden = true;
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
        if (!alive || mine !== asked) return;
        codeError.textContent = '';
        if (status === 'paired') {
          stop();
          code.hidden = true;
          showConnected(device);
          loadDevices();
          return;
        }
        if (status === 'expired') {
          expire();
          return;
        }
      } catch (err) {
        if (!alive || mine !== asked) return;
        codeError.textContent = err.message;
      }
    }
    pollTimer = setTimeout(poll, POLL);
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

  // A text is written only when it changes.
  function write(target, text) {
    if (target.textContent !== text) target.textContent = text;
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
    if (!known) return '';
    if (!secured) return 'Need an encrypted connection';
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
      return may.includes(right) && (isEncrypted || (right !== 'read' && right !== 'type'));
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
          if (alive && document.activeElement === document.body) (list.querySelector('button') ?? again).focus();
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

  drawRows();
  drawSide();
  open();
  loadDevices();

  return {
    update(next) {
      config = next;
      notify.update(next);
      drawSide();
    },
    destroy() {
      alive = false;
      stop();
      clearTimeout(askTimer);
      clearTimeout(listTimer);
      document.removeEventListener('visibilitychange', seen);
      sheet?.destroy();
      own.destroy();
      notify.destroy();
      work.remove();
    },
  };
}
