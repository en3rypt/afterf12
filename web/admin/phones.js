// The Phones page: the connection, pairing a phone, the list of paired phones
// and the notifications on a locked phone.

import { el, clear } from '/s/shared/dom.js';
import { button, createOwn, goBack } from './own.js';
import { icon } from './icons.js';
import { card, note, option, toggle } from './parts.js';
import { ago } from './settings.js';

const POLL = 1000;
const TICK = 250;
const DAY = 24 * 60 * 60 * 1000;
const LIST_EVERY = 30000; // between two readings of the phones that have signed up
const LIST_FIRST = 5000; // while nobody has signed up yet
const RESULT_EVERY = 1000; // and after "Send a test", until its result is there
const RESULT_READS = 12; // at most
const REFUSED_FOR = 5000; // how long a refused test stands in its row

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
  + 'To answer them on the phone, choose \'Both at once\' on the Claude page.';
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

// The rights a phone can have: the name in the data, the tick box, the short
// name and what it covers.
const RIGHTS = [
  ['keys', 'Press keys', 'press keys',
    'Open apps and links, sound and media keys, lock, copy text, bring a session to the front'],
  ['macros', 'Run macros and shortcuts', 'run macros',
    'They can run commands on this Mac. Includes stopping them and seeing their output'],
  ['approve', 'Answer requests', 'answer requests',
    'See and answer Claude\'s and Codex\'s requests, with the commands and changes in them'],
  ['sessions', 'Manage sessions', 'manage sessions', 'Start and stop sessions, send prompts'],
  ['read', 'Read titles, names and conversations', 'read conversations',
    'Titles of pull requests, names of checks, and conversations if you keep them. '
    + 'Only over an encrypted connection.'],
  ['type', 'Press shortcuts and type stored text', 'type',
    'Only what you have written in the editor. Only over an encrypted connection.'],
];
// "Full control" is every right but the last two, which are only given by themselves.
const FULL = RIGHTS.slice(0, -2).map(([id]) => id);
const EVERY_PHONE = 'Every phone sees the deck, which apps run, and the names and states of sessions.';

// The line under a phone's name.
function summary(may) {
  const names = RIGHTS.filter(([id]) => may.includes(id)).map(([, , short]) => short);
  if (FULL.every((id) => may.includes(id))) {
    return ['Full control', ...names.slice(FULL.length)].join(', ');
  }
  if (!names.length) return 'View only';
  const text = names.join(', ');
  return text[0].toUpperCase() + text.slice(1);
}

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

const relative = new Intl.RelativeTimeFormat('en', { numeric: 'always' });

function lastSeen(ms) {
  const s = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  const [size, unit] = s >= 86400 ? [86400, 'day']
    : s >= 3600 ? [3600, 'hour']
      : s >= 60 ? [60, 'minute']
        : [1, 'second'];
  return `Last seen ${relative.format(-Math.floor(s / size), unit)}`;
}

// The card "Notifications": the switch, and the phones that have signed up.
// The rows are updated in place, so that reading the list again keeps the focus.
function createNotify({ api, product, config: first, save, whenSaved }) {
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

export function mount(root, { api, config, save, whenSaved }) {
  const product = document.documentElement.dataset.name;
  let alive = true;
  // The private connection as last answered. The state "wifi" is off: null when
  // not asked yet, else an answer shown that way, with what is left to say. Until
  // the program has said which, it is undefined.
  let view;
  let asked = 0; // counts codes, so that late answers for an old one are dropped
  let offer = null;
  let pending = false; // a code has been asked for and is not here yet
  // The one open box of rights: {id, node}. The node moves into the phone's new
  // row when the list is loaded again, and so keeps its ticks.
  let editing = null;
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
    api, product, config, save, whenSaved,
  });
  const own = createOwn({
    api,
    product,
    onRender: render,
    onError: (why) => { connectionError.textContent = why; },
    onTailscale: () => ask(),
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
  const connection = card('Connection', { class: 'connection' },
    connectionText,
    exposed,
    message,
    actions,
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
  const list = el('ul', { class: 'list' });
  const listError = el('p', { class: 'error', role: 'alert' });

  // Pairing and the phones, hidden while the connection is being chosen or set up.
  const add = card('Add a phone', { class: 'ph-add' }, gets, again, code, paired, codeError);
  const phones = card('Paired phones', { class: 'ph-list' }, list, listError);
  const page = el('div', { class: 'page' },
    el('div', { class: 'phones column' },
      el('div', { class: 'ph-pair' }, connection, add),
      phones,
      notify.node));
  root.append(page);

  // The text and the buttons of the connection's state.
  function connectionParts() {
    const state = view === null ? 'wifi' : view.state;
    switch (state) {
      case 'working':
        return [el('p', {}, WORKING), []];
      case 'wifi':
        return [el('p', {}, WIFI), [button('Make it private…', own.choose)]];
      case 'ready':
        return [plan(view, product), [
          button('Make private', () => ask(true)),
          button('Cancel', () => {
            view = view.left ? { ...view, state: 'wifi' } : null;
            connectionError.textContent = '';
            render();
          }),
        ]];
      case 'on':
        return [[el('p', {}, ON), el('p', { class: 'address' }, view.address)], [goBack(() => ask(false))]];
      case 'broken':
        return [el('p', {}, BROKEN), [button('Repair', () => ask(true)), goBack(() => ask(false))]];
      default:
        return [el('p', {}, BLOCKERS[state](product)), [button('Check again', () => ask())]];
    }
  }

  function render() {
    const theirs = own.shown; // the own-certificate views take this place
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
    notify.connection({
      known: view !== undefined,
      secured: Boolean(view?.on) || own.on || (theirs && !own.guided),
      working: view?.state === 'working',
    });
    if (view === undefined) return;
    exposedText.textContent = view?.exposed ? EXPOSED : '';
    exposed.hidden = !view?.exposed;
    if (theirs) return;
    const [text, buttons] = connectionParts();
    // A rule that is left shows on the Wi-Fi view and not on the plan.
    const onPlan = view?.left && view.state === 'ready';
    if (view?.left && !onPlan) buttons.push(button('Try again', () => ask(false)));
    clear(connectionText).append(...[text].flat());
    clear(actions).append(...buttons);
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
  async function ask(on) {
    for (const node of actions.children) node.disabled = true;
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
      connectionError.textContent = err.message;
    }
    render(); // makes new buttons, so that a second click is asked for again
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

  function closeBox() {
    editing?.node.remove();
    editing = null;
  }

  // The tick boxes of one phone, with its present rights ticked.
  function rightsBox(device, path) {
    const ticks = RIGHTS.map(([id]) => el('input', { type: 'checkbox', value: id, checked: device.may.includes(id) }));
    const tickAll = (on, some = ticks) => () => {
      for (const tick of some) tick.checked = on;
    };
    const error = el('p', { class: 'error', role: 'alert' });
    const save = button('Save', async () => {
      save.disabled = true;
      error.textContent = '';
      try {
        await api.patch(path, { may: ticks.filter((tick) => tick.checked).map((tick) => tick.value) });
      } catch (err) {
        save.disabled = false;
        error.textContent = err.message;
        return;
      }
      if (editing?.node === node) closeBox();
      loadDevices();
    });
    const node = el('div', { class: 'may' },
      RIGHTS.map(([, name, , covers], i) => el('label', {},
        ticks[i],
        el('span', {}, name, el('br'), el('span', { class: 'dim' }, covers)))),
      el('p', { class: 'dim' }, EVERY_PHONE),
      el('div', { class: 'row' },
        save,
        button('Cancel', closeBox),
        button('Tick all', tickAll(true, ticks.slice(0, FULL.length)), { class: 'btn quiet' }),
        button('Untick all', tickAll(false), { class: 'btn quiet' })),
      error);
    return node;
  }

  function row(device) {
    const path = `/admin/devices/${encodeURIComponent(device.id)}`;
    const error = el('p', { class: 'error', role: 'alert' });
    const name = el('input', { type: 'text', value: device.name, 'aria-label': 'Phone name' });
    name.addEventListener('change', async () => {
      error.textContent = '';
      try {
        await api.patch(path, { name: name.value });
        notify.changed();
      } catch (err) {
        error.textContent = err.message;
      }
    });
    let armed = false;
    const remove = el('button', { type: 'button', class: 'btn', 'data-danger': true }, 'Remove');
    remove.addEventListener('click', async () => {
      if (!armed) {
        armed = true;
        remove.textContent = 'Remove this phone?';
        return;
      }
      remove.disabled = true;
      error.textContent = '';
      try {
        await api.del(path);
        notify.changed();
        await loadDevices();
      } catch (err) {
        remove.disabled = false;
        error.textContent = err.message;
      }
    });
    const change = button('Change…', () => {
      if (editing?.id === device.id) return;
      closeBox();
      editing = { id: device.id, node: rightsBox(device, path) };
      item.insertBefore(editing.node, error);
    });
    const state = device.online
      ? [el('span', { class: 'dot', 'aria-hidden': 'true' }), 'Online']
      : lastSeen(device.lastSeen);
    const item = el('li', { class: 'ph-row' },
      el('span', { class: 'glyph' }, icon('phones')),
      name,
      el('span', { class: 'dim ph-state' }, state),
      el('span', { class: 'dim ph-sum' }, summary(device.may)),
      change,
      remove,
      editing?.id === device.id ? editing.node : null,
      error);
    return item;
  }

  async function loadDevices() {
    try {
      const devices = await api.get('/admin/devices');
      if (!alive) return;
      listError.textContent = '';
      if (editing && !devices.some((device) => device.id === editing.id)) editing = null;
      clear(list).append(...devices.map(row));
    } catch (err) {
      if (alive) listError.textContent = err.message;
    }
  }

  open();
  loadDevices();

  return {
    update(next) {
      notify.update(next);
    },
    destroy() {
      alive = false;
      stop();
      clearTimeout(askTimer);
      own.destroy();
      notify.destroy();
      page.remove();
    },
  };
}
