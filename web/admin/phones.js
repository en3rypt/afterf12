// The Phones page: the connection, pairing a phone, and the list of paired
// phones.

import { el, clear } from '/s/shared/dom.js';
import { button, createOwn, goBack } from './own.js';

const POLL = 1000;
const TICK = 250;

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
    'Open apps and links, sound, lock, copy text, bring a session to the front'],
  ['macros', 'Run macros and shortcuts', 'run macros',
    'They can run commands on this Mac. Includes stopping them and seeing their output'],
  ['approve', 'Answer requests', 'answer requests',
    'See and answer Claude\'s and Codex\'s requests, with the commands and changes in them'],
  ['sessions', 'Manage sessions', 'manage sessions', 'Start and stop sessions, send prompts'],
  ['read', 'Read titles, names and conversations', 'read conversations',
    'Titles of pull requests, names of checks, and conversations if you keep them. '
    + 'Only over an encrypted connection.'],
];
// "Full control" is every right but the last, which is only given by itself.
const FULL = RIGHTS.slice(0, -1).map(([id]) => id);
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

// "Make private" or "Repair" is under way. Kept outside mount, so that leaving
// the page and coming back ends as staying would have.
let turningOn = false;

export function mount(root, { api }) {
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
  const address = el('p', { class: 'address fill' });
  const countdown = el('p', { class: 'dim' });
  const encrypted = el('p', { hidden: true }, ENCRYPTED);
  const noWarning = el('p', { class: 'dim', hidden: true }, NO_WARNING);
  const code = el('div', { class: 'stack fill', hidden: true }, encrypted, qr, address, countdown, noWarning);
  const connectionText = el('div', { role: 'status' });
  const exposed = el('p', { class: 'error', role: 'alert' });
  const message = el('p', { class: 'error', role: 'alert' });
  const actions = el('div', { class: 'row' });
  const connectionError = el('p', { class: 'error', role: 'alert' });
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
    },
    onSwitched: () => {
      again.disabled = false;
      loadDevices(); // switching removes the paired phones
    },
    onConnect: newCode,
  });
  const connection = el('div', { class: 'connection field fill' },
    el('label', {}, 'Connection'),
    connectionText,
    exposed,
    message,
    actions,
    own.node,
    connectionError);
  const notes = [
    'The first time, macOS asks whether to accept incoming connections. Choose Allow.',
    'Use this only on a Wi-Fi network you trust. Commands are sent unencrypted.',
  ].map((text) => el('p', { class: 'dim', hidden: true }, text));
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
  const pairing = el('div', { class: 'stack fill' },
    gets,
    again,
    code,
    paired,
    codeError,
    list,
    listError,
  );
  const box = el('div', { class: 'phones stack' },
    connection,
    notes,
    pairing,
  );
  root.append(box);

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
    pairing.hidden = own.guided;
    encrypted.hidden = !own.on;
    noWarning.hidden = !own.on;
    connectionText.hidden = theirs;
    actions.hidden = theirs;
    message.hidden = theirs;
    own.render(wifi);
    if (view === undefined) return;
    exposed.textContent = view?.exposed ? EXPOSED : '';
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
    try {
      const next = on === undefined
        ? await api.get('/admin/private')
        : await api.post('/admin/private', { on });
      if (!alive) return;
      if (on !== undefined) turningOn = on;
      own.leave(); // the choice leads here
      take(next);
    } catch (err) {
      if (!alive) return;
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
        button('Tick all', tickAll(true, ticks.slice(0, FULL.length)), { class: 'plain' }),
        button('Untick all', tickAll(false), { class: 'plain' })),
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
    const item = el('li', {},
      el('div', { class: 'row' },
        name,
        el('span', { class: 'dim' }, device.online ? 'Online' : lastSeen(device.lastSeen)),
        remove),
      el('div', { class: 'row' }, el('span', { class: 'dim' }, summary(device.may)), change),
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
    update() {},
    destroy() {
      alive = false;
      stop();
      clearTimeout(askTimer);
      own.destroy();
      box.remove();
    },
  };
}
