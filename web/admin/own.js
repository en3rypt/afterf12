// The own-certificate connection on the Phones page: the choice between the two
// private kinds, the plan, the guided setup, the "on" view, the states in which
// the certificate can't be used, and the reminder to remove it from the phone.

import { el, clear } from '/s/shared/dom.js';

const POLL = 1000;
const TICK = 250;
const LAST_DAYS = 30 * 24 * 60 * 60 * 1000;

const OWN_CHOICE = 'Encrypts on your own Wi-Fi. You install a certificate once on each phone. '
  + 'No other app or service.';
const TAILSCALE_CHOICE = 'Encrypts anywhere, also away from home. '
  + 'Needs the Tailscale app on this Mac and on the phone.';
const NO_NETWORK = 'Connect this computer to Wi-Fi first';
const SCAN = 'Open the setup page on the phone: scan this code, or tap "Open the steps" '
  + 'on a phone that is already connected.';
const NO_LOAD = 'Doesn\'t it load? Check that the phone is on this Wi-Fi. On Android 17, Chrome may also need '
  + 'the "Nearby devices" permission: in the phone\'s Settings, open Apps, Chrome, Permissions.';
const OPENED = 'The phone has opened the setup page.';
const INSTALL = 'Install the certificate. The phone\'s page shows the same steps.';
const NOT_OPENED = 'The steps appear here once the phone has opened the page.';
const COMPARE_IPHONE = 'Open the certificate\'s details in the phone\'s Settings. '
  + 'Compare all 32 pairs of its SHA-256 fingerprint with these:';
// The time is over: the fingerprint is still there to compare.
const COMPARE = 'Compare this SHA-256 fingerprint with the one in the phone\'s settings.';
const WAITING = 'Waiting for the phone to trust the certificate';
const SEEN = 'A phone trusts the certificate. Now compare the numbers.';
const CLOSED = 'The setup page has closed.';
const ON = 'Own certificate: phones connect encrypted on this network. The Wi-Fi port is closed.';
const UNUSABLE = {
  moved: 'Own certificate, but made for another network. Phones can\'t connect here. The Wi-Fi port stays closed.',
  ended: 'The certificate has ended. Phones can\'t connect. The Wi-Fi port stays closed.',
  broken: 'The certificate file can\'t be read. Phones can\'t connect. The Wi-Fi port stays closed.',
};

// The views in which pairing and the phones are hidden.
const GUIDED = ['choice', 'plan', 'setup', 'over'];

const day = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', year: 'numeric' });

export const button = (label, onClick, attrs) => el('button', {
  type: 'button', class: 'btn', onClick, ...attrs,
}, label);

// "Go back to Wi-Fi" removes every paired phone, so it acts on the second click.
export function goBack(act) {
  let armed = false;
  const node = button('Go back to Wi-Fi', () => {
    if (armed) {
      act();
      return;
    }
    armed = true;
    node.textContent = 'Go back? Phones must be paired again.';
  }, { 'data-danger': true });
  return node;
}

// Four lines of eight pairs.
function inLines(fingerprint) {
  const pairs = fingerprint.split(':');
  const lines = [];
  for (let i = 0; i < pairs.length; i += 8) lines.push(pairs.slice(i, i + 8).join(':'));
  return lines.join('\n');
}

// "Numbers differ" was clicked for this certificate and the warning is not yet
// done with. Kept outside the page, so that leaving it and coming back ends as
// staying would have.
let differed = null; // {tag}

export function createOwn({
  api, product, onRender, onError, onTailscale, onSwitching, onSwitched, onConnect,
}) {
  let alive = true;
  let view = null; // the last OwnView; null until the program was asked
  let step = null; // 'choice' or 'plan', while nothing is set up
  let adding = false; // "Install on another phone", while the mode is on
  let message = ''; // what the program says has failed
  let asked = 0; // so that a late answer to an earlier question is dropped
  let pollTimer = 0;
  let tickTimer = 0;
  let zero = 0; // the end of a setup already asked about when it was reached
  let lost = false; // the last question every second failed
  let setup = null; // the setup view on screen: {state, update, countdown}

  const text = el('div', { role: 'status' });
  const steps = el('div', {});
  const actions = el('div', { class: 'row' });
  const reminder = el('div', {});
  const failure = el('p', { class: 'error', role: 'alert' });
  const node = el('div', { class: 'own fill', hidden: true }, text, steps, actions, reminder, failure);

  // What is shown in place of the Wi-Fi view, or null.
  function screen() {
    const state = view?.state ?? 'off';
    if (state === 'off') return step;
    if (view.setup) return 'setup';
    // The setup page is closed: in a setup, or while adding a phone, its time is over.
    return state === 'setup' || adding ? 'over' : state;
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

  function tick() {
    setup?.countdown();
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
    if (next.state !== 'off') step = null;
    adding = next.state === 'on' && (adding || Boolean(next.setup));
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

  function disable() {
    for (const each of node.querySelectorAll('button')) each.disabled = true;
  }

  // Asks for the state, on a click.
  async function look(then) {
    disable();
    message = '';
    onError('');
    try {
      const next = await api.get('/admin/own');
      if (!alive) return;
      take(next);
      message = next.message ?? '';
      then?.();
    } catch (err) {
      if (!alive) return;
      onError(err.message);
    }
    onRender();
  }

  // Sends one action. then runs if it was answered, also after the page is left.
  // connect says that a pairing code is wanted if the mode is then on.
  async function act(what, then, connect = false) {
    const switches = what === 'switch' || what === 'off';
    disable();
    stop();
    asked++;
    message = '';
    onError('');
    if (switches) onSwitching();
    let next = null;
    try {
      next = await api.post('/admin/own', { do: what });
    } catch (err) {
      if (alive) onError(err.message);
    }
    if (next) then?.();
    if (!alive) return;
    if (next) {
      take(next);
      message = next.message ?? '';
    } else {
      schedule();
    }
    if (switches) onSwitched();
    onRender();
    if (connect && next?.state === 'on' && !next.message) onConnect();
  }

  const off = () => act('off', () => { differed = null; });

  function differ() {
    const { state, tag } = view;
    // While the mode is on it stays on: only the setup page is closed.
    act(state === 'on' ? 'done' : 'cancel', () => {
      differed = { tag };
      adding = false;
    });
  }

  function dismiss() {
    differed = null;
    if (view?.remove) act('dismiss');
    else onRender();
  }

  function cancelChoice() {
    step = null;
    message = '';
    onError('');
    onRender();
  }

  // Existing certificates can bear the previous product name.
  const listed = (tag) => (tag ? ['the certificate marked ', el('code', {}, tag)] : [product]);

  // The texts and buttons of the plan: nothing has been made yet.
  function plan() {
    const { host, network } = view;
    const cancel = button('Cancel', cancelChoice);
    if (!network) return [[el('p', {}, NO_NETWORK)], [cancel]];
    const code = (value) => el('code', {}, value);
    return [[el('ul', {},
      el('li', {}, `${product} makes a certificate that is valid only for `,
        host ? [code(host), ' and '] : null,
        code(`${network}.1`), ' to ', code(`${network}.254`),
        '. The key that signs it is destroyed right away.'),
      el('li', {}, 'You install it once on each phone. Android then says the network may be monitored, '
        + 'as for any certificate you add yourself.'),
      el('li', {}, 'Phones that are connected now show a notice that leads to the steps.'),
      el('li', {}, 'While you do that, a page with the certificate is open on port 47804, '
        + 'for 15 minutes at most.'),
      el('li', {}, 'Nothing changes for your phones until you click Switch. '
        + 'Then the Wi-Fi port closes, and paired phones are removed and must be paired again.'),
      el('li', {}, 'It works on this network only and lasts about two years.'))], [
      button('Make the certificate', () => act('prepare', () => { differed = null; })),
      cancel,
    ]];
  }

  function onView() {
    const ends = day.format(view.ends);
    return [[
      el('p', {}, ON),
      view.address ? el('p', { class: 'address' }, view.address) : null,
      el('p', { class: 'dim' }, `Certificate ${view.tag}, valid until ${ends}.`),
      el('p', {}, `A phone that already has certificate ${view.tag} only needs Show code, `
        + 'also if it was removed here. Don\'t install it again.'),
      view.ends - Date.now() <= LAST_DAYS
        ? el('p', {}, `The certificate ends on ${ends}. To make a new one, go back to Wi-Fi and set it up again.`)
        : null,
    ], [
      button('Install on another phone', () => act('open', () => { adding = true; })),
      goBack(off),
    ]];
  }

  // The texts and buttons of every view but the open setup.
  function parts(name) {
    switch (name) {
      case 'choice':
        return [[el('ul', {},
          el('li', {}, el('strong', {}, 'Own certificate.'), ` ${OWN_CHOICE}`),
          el('li', {}, el('strong', {}, 'Tailscale.'), ` ${TAILSCALE_CHOICE}`))], [
          button('Own certificate…', () => look(() => { if (view.state === 'off') step = 'plan'; })),
          button('Tailscale…', () => {
            disable();
            onTailscale();
          }),
          button('Cancel', cancelChoice),
        ]];
      case 'plan':
        return plan();
      case 'over':
        // The numbers stay, so that they can still be compared.
        return [[
          el('p', {}, CLOSED),
          el('p', {}, COMPARE),
          el('p', { class: 'fingerprint code' }, inLines(view.fingerprint)),
        ], [
          button('Open it again', () => act('open')),
          button('Numbers differ', differ),
          view.state === 'on'
            ? button('Done', () => act('done', () => { adding = false; }))
            : button('Cancel', () => act('cancel', () => { differed = null; })),
        ]];
      case 'on':
        return onView();
      case 'moved':
        return [[el('p', {}, UNUSABLE.moved)], [button('Check again', () => look()), goBack(off)]];
      case 'ended':
      case 'broken':
        return [[el('p', {}, UNUSABLE[name])], [goBack(off)]];
      default:
        return [[], []];
    }
  }

  // What to do on the phone, which depends on its system.
  function installSteps(phone) {
    if (!phone) return el('p', { class: 'dim' }, NOT_OPENED);
    const steps = phone === 'iphone' ? [
      'On the setup page, tap Download certificate. If Safari asks, choose Allow.',
      'Within 8 minutes, open Settings, tap Profile Downloaded, then Install.',
      ['Open General, About, Certificate Trust Settings, and turn on ', listed(view.tag), '.'],
    ] : [
      'On the setup page, tap Download certificate, then Keep.',
      'Open the phone\'s Settings, search for "CA certificate", tap it, then Install anyway.',
      ['Enter the phone\'s screen lock and choose ', el('code', {}, view.setup.file), '.'],
    ];
    return el('ul', {}, steps.map((step) => el('li', {}, step)));
  }

  // Where to find the fingerprint. An unknown phone is told as an Android.
  function compareText(phone) {
    if (phone === 'iphone') return [COMPARE_IPHONE];
    return [
      'In the phone\'s Settings, search for "Trusted credentials", open User and tap ',
      ...listed(view.tag),
      '. Compare all 32 pairs of its SHA-256 fingerprint with these:',
    ];
  }

  // The open setup. It is built once and then updated in place, so that asking
  // every second keeps the focus and announces only what changes.
  function buildSetup() {
    const { state } = view;
    const code = el('img', { alt: '', width: 240, height: 240 });
    const address = el('p', { class: 'address' });
    const left = el('p', { class: 'dim' });
    const opened = el('p', { role: 'status' });
    const intro = el('p', {}, INSTALL);
    const install = el('li', {}, intro);
    const compare = el('p', {});
    const fingerprint = el('p', { class: 'fingerprint code' });
    const status = el('p', { role: 'status' });
    const list = el('ol', {},
      el('li', {}, el('p', {}, SCAN), code, address, left, opened),
      install,
      el('li', {}, compare, fingerprint),
      el('li', {}, status));
    const added = () => { adding = false; };
    const confirm = state === 'on'
      ? button('Numbers match, show code', () => act('done', added, true))
      : button('Numbers match, switch now', () => act('switch', () => { differed = null; }, true));
    const buttons = [confirm, button('Numbers differ', differ),
      state === 'on'
        ? button('Cancel', () => act('done', added))
        : button('Cancel', () => act('cancel', () => { differed = null; }))];
    let system; // the phone's system that the texts are for

    const say = (target, value) => {
      if (target.textContent !== value) target.textContent = value;
    };

    function countdown() {
      const s = Math.max(0, Math.ceil((view.setup.endsAt - Date.now()) / 1000));
      say(left, `This page closes in ${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`);
    }

    function update() {
      const { url, qr, seen, phone } = view.setup;
      if (phone !== system) {
        system = phone;
        opened.textContent = phone ? OPENED : NO_LOAD;
        opened.className = phone ? '' : 'dim';
        install.replaceChildren(intro, installSteps(phone));
        compare.replaceChildren(...compareText(phone));
      }
      const source = `data:image/svg+xml,${encodeURIComponent(qr)}`;
      if (code.getAttribute('src') !== source) code.src = source;
      say(address, url);
      say(fingerprint, inLines(view.fingerprint));
      say(status, seen ? SEEN : WAITING);
      for (const each of buttons) each.disabled = false;
      confirm.disabled = !seen;
      countdown();
    }

    return { state, list, buttons, update, countdown };
  }

  // The reminder to remove the certificate. After "Numbers differ" it says why.
  function warning(wifi) {
    const done = () => el('div', { class: 'row' }, button('Done', dismiss));
    if (differed) {
      return [el('p', { class: 'error', role: 'alert' },
        'Remove the certificate from the phone now: in Settings, search for "Trusted credentials", '
        + 'open User, tap ', listed(differed.tag), ', then Uninstall. '
        + 'Someone on this network may have changed the download. Try again on a network you trust.'),
      done()];
    }
    if (!wifi || !view?.remove) return [];
    return [el('p', {},
      'Remove the certificate from each phone: in Settings, search for "Trusted credentials", '
      + 'open User, tap ', listed(view.tag), ', then Uninstall. '
      + 'It\'s of no use any more, but Android keeps warning about it.'),
    done()];
  }

  // Draws this part of the connection. wifi says that the Wi-Fi view is shown.
  function render(wifi) {
    const name = screen();
    if (name === 'setup') {
      if (setup?.state !== view.state) {
        setup = buildSetup();
        clear(text);
        clear(steps).append(setup.list);
        clear(actions).append(...setup.buttons);
      }
      setup.update();
    } else {
      setup = null;
      const [texts, buttons] = parts(name);
      clear(text).append(...texts.filter(Boolean));
      clear(steps);
      clear(actions).append(...buttons);
    }
    // The reminder is for the Wi-Fi view. A warning also stays while the mode is on.
    const reminds = name === null ? wifi : !GUIDED.includes(name);
    clear(reminder).append(...(reminds ? warning(wifi) : []));
    failure.textContent = name === 'choice' || (name === null && !wifi) ? '' : message;
    node.hidden = !(name || reminder.firstChild || failure.textContent);
  }

  return {
    node,
    render,
    // Whether this takes the place of the Wi-Fi and Tailscale views.
    get shown() { return screen() !== null; },
    // Whether pairing and the phones are hidden.
    get guided() { return GUIDED.includes(screen()); },
    // Whether the mode is on.
    get on() { return view?.state === 'on'; },
    choose() {
      step = 'choice';
      message = '';
      onError('');
      onRender();
    },
    leave() { step = null; },
    async load() {
      const next = await api.get('/admin/own');
      if (!alive) return;
      take(next);
      message = next.message ?? '';
    },
    destroy() {
      alive = false;
      stop();
    },
  };
}
