// The connection through Tailscale, a part of the Phones page: the checks at the
// left, and in the middle what stands in its way, the plan, the switch, the state
// once it is on and why it doesn't work.

import { el } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { button, createSteps, goBack, joined, questioned, switchFailed, switchOver } from './own.js';
import { note, sect } from './parts.js';

const POLL = 1000;
const COUNTS = ['No', 'One', 'Two', 'Three', 'Four'];

const WIFI = 'Wi-Fi: what the phone shows is sent unencrypted. Use this only on a network you trust.';
const ON = 'Phones now connect encrypted, through your Tailscale network. The Wi-Fi port is closed.';
const WORKING = 'Switching the connection. This can take a minute.';
// What shows which program has the port.
const SHOW = 'tailscale serve status';

// Why the connection can't be made private yet, by state. at is the check that
// stands in the way and short what is said beside it.
const BLOCKERS = {
  missing: {
    title: 'Install Tailscale',
    at: 0,
    short: 'Not found on this computer',
    text: (product) => 'This needs Tailscale on this Mac and on the phone, signed in to the same account. '
      + `${product} doesn't install it. Get it from tailscale.com.`,
  },
  stopped: {
    title: 'Connect Tailscale',
    at: 1,
    short: 'Installed, but not connected',
    text: () => 'Tailscale is installed but not connected. Open it and sign in.',
  },
  nohttps: {
    title: 'HTTPS certificates',
    at: 2,
    short: 'Your tailnet doesn\'t issue HTTPS certificates yet.',
    text: () => 'Your tailnet doesn\'t issue HTTPS certificates yet. '
      + 'Turn on MagicDNS and HTTPS Certificates on the DNS page of Tailscale\'s admin console.',
  },
  busy: {
    title: 'Port 47802',
    at: 3,
    short: 'Used by something else',
    text: () => 'Tailscale already uses port 47802 for something else.',
  },
};

// Why a connection that is on doesn't work, by the cause of the answer. text is
// what to do about it, at the check that fails and short what is said beside that
// check where it is not the title. "Repair" is offered where
// repair says so: "asks" asks first, because the phones are removed.
export const CAUSES = {
  missing: {
    title: 'Tailscale isn\'t on this computer any more',
    text: 'Install it again, or go back to Wi-Fi.',
    at: 0,
  },
  stopped: {
    title: 'Tailscale isn\'t running',
    text: 'Open Tailscale and sign in, then check again.',
    short: 'Tailscale is off.',
    at: 1,
  },
  nohttps: {
    title: 'HTTPS is off in your Tailscale network',
    text: 'Turn on MagicDNS and HTTPS certificates in Tailscale\'s admin console.',
    at: 2,
  },
  renamed: {
    title: 'This computer has a new name in Tailscale',
    at: 3,
    repair: 'asks',
  },
  rule: {
    title: (product) => `The rule for ${product} is gone`,
    text: '"Repair" adds it again. Your phones stay paired.',
    at: 3,
    repair: 'now',
  },
  other: {
    title: 'Another program uses port 47802 in Tailscale',
    text: 'To see it, run:',
    at: 3,
  },
};
// An answer without a cause: nothing is known about the checks.
const UNKNOWN = { title: 'Tailscale doesn\'t work as it should', at: -1 };

// The title of the row of a cause.
export function causeTitle(cause, product) {
  const { title } = CAUSES[cause] ?? UNKNOWN;
  return typeof title === 'function' ? title(product) : title;
}

// The four things the connection needs. at is the check that fails, with why: -1
// if none is known, 4 if all hold. What comes after it was not looked at. What
// stands in the way is a warning, not a cross.
function checks(at, why, used) {
  return [
    ['Tailscale installed', 'Found on this computer'],
    ['Tailscale connected', 'Signed in and connected'],
    ['HTTPS certificates', 'On, together with MagicDNS'],
    ['Port 47802', used ? 'Used by the private connection' : 'Free for the private connection'],
  ].map(([title, held], i) => {
    if (i < at) return { title, text: held, is: 'done' };
    if (i === at) {
      return {
        title, text: why, is: 'failed', mark: 'warn',
      };
    }
    return { title, text: 'Not checked yet', is: 'next' };
  });
}

// What turning the private connection on would do.
function plan({ address, command }, product) {
  const host = address.replace(/^https:\/\//, '').replace(/:\d+$/, '');
  const code = (text) => el('code', {}, text);
  return [
    ['Tailscale will offer ', code(address), ` inside your tailnet and pass it to ${product} on this Mac.`],
    ['It runs: ', code(command)],
    'The Wi-Fi port closes. Paired phones are removed and must be paired again, with Tailscale turned on.',
    ['The name ', code(host),
      ' will appear in public certificate logs. Rename the Mac in Tailscale first if it says too much.'],
    'Others in your tailnet can open the page, but can\'t use it without pairing.',
  ];
}

const intro = (heading, ...words) => el('div', { class: 'st-intro' },
  el('h2', { tabindex: '-1' }, heading), words.map((text) => el('p', {}, text)));

const numbered = (lines) => el('ol', { class: 'st-numbered' }, lines.map((words, i) => el('li', {},
  el('span', { class: 'st-num', 'aria-hidden': 'true' }, String(i + 1)), el('span', {}, words))));

const panel = (heading, ...kids) => el('div', { class: 'card' },
  el('header', {}, el('h2', {}, heading)), el('div', { class: 'body' }, ...kids));

const actions = (...buttons) => el('div', { class: 'row st-actions ts-actions' }, ...buttons);

// "On the phone now": a phone drawn in greys, and a line about it. It is not read
// out: the middle says the same.
const picture = (about, ...kids) => el('div', { class: 'sect', 'aria-hidden': 'true' },
  el('div', { class: 'st-phone' }, ...kids), el('p', {}, about));
const drawn = (kind, text) => el('span', { class: kind }, text);

// What the person does on the phones, which nothing here can check.
const onEachPhone = () => sect('On each phone', el('ul', { class: 'ts-yours' }, [
  'The Tailscale app is installed.',
  'It is signed in to the same account as this computer.',
  'It is switched on.',
].map((text) => el('li', {}, icon('check'), el('span', {}, text)))));

// Under the checks: what can't be checked, a note for the state, and whose
// service this is.
function under(strong, words) {
  return [
    el('div', { class: 'ts-phone' },
      el('span', { class: 'st-at', 'aria-hidden': 'true' }, icon('phones')),
      el('span', {}, el('b', {}, 'Tailscale on each phone'), el('small', {},
        'This computer can\'t check it. Each phone needs the app, signed in to the same account.'))),
    strong ? note('help', el('b', {}, strong), words ? ` ${words}` : null) : null,
    el('p', { class: 'dim' }, 'Tailscale is an outside service. You sign in to it yourself.'),
  ].filter(Boolean);
}

// The switch under way: what was asked, and the phones it removes. Kept outside
// the view, so that leaving the page and coming back ends as staying would have.
let change = null;

export function mountTailscale(place, {
  api, product, names, leave, onChange, onError, onBusy, onSwitching, onSwitched, onCode,
}) {
  let alive = true;
  // The private connection as last answered. The state "wifi" is off: null when
  // not asked yet, else an answer shown that way, with what is left to say. Until
  // the program has said which, it is undefined.
  let view;
  let askTimer = 0; // asks again while the connection is being switched
  let unasked = false; // the last request got no answer
  let failed = ''; // what the program says of a switch that did not happen
  let gone = null; // the names of the phones that the switch removed
  let keep = false; // the part was used: the keyboard stays with what it shows
  let shown = ''; // what the middle was built for
  let page = null; // {kids, side, update} of the middle and the right column
  let asks = []; // the questions of the middle: {node, place}
  let drawnChecks = []; // the checks as last drawn, which stay while a switch runs
  let failedShown = ''; // what the boxes about a failed switch were built for

  const failedPlace = el('div', {});
  const content = el('div', { class: 'st-content' });
  const message = el('p', { class: 'error', role: 'alert' });
  const code = el('div', {}); // where the card with the pairing code stands once it is on
  // What is left to say, for the card on the Phones page.
  const cardFailed = el('div', {});
  const noticed = el('p', { class: 'error', role: 'alert' });
  const noticedActions = el('div', { class: 'row' });
  const notice = el('div', { class: 'ts-notice' }, cardFailed, noticed, noticedActions);

  // Before the switch the right column says what it takes; once it is on, what
  // the phones show.
  const steps = createSteps('Tailscale', 'Before you switch');
  steps.node.classList.add('ts-steps');
  steps.middle.append(failedPlace, content);
  steps.node.addEventListener('click', () => { keep = true; }, true);
  place.append(steps.node);

  // It only takes the rule away: the phones are gone already.
  const retry = () => button('Try again', () => turn(false));
  const check = (attrs) => button('Check again', () => turn(), attrs);
  const mainCheck = () => check({ class: 'btn end', 'data-main': true });

  // A button of the middle whose question is taken back by the next request.
  function asking([node, question]) {
    asks.push({ node, place: question });
    return [node, question];
  }

  // The phones that switching over removes, by name.
  function losses() {
    const node = note('warn', el('span', {}));
    const words = node.querySelector('span');
    const update = () => {
      const list = names();
      node.hidden = list?.length === 0;
      words.replaceChildren(el('b', {}, `Switching to Tailscale removes every paired phone${list ? ':' : '.'}`), ' ',
        ...(list ? [...joined(list), '. '] : []), 'Each pairs again afterwards, with Tailscale switched on.');
    };
    return { node, update };
  }

  // --- The faces of the middle ---

  const FACES = {
    unknown: () => ({
      kids: [intro('Tailscale'), unasked ? actions(mainCheck()) : null],
    }),

    // Off with something left to say.
    wifi: () => ({
      kids: [intro('Tailscale', WIFI), actions(view.left ? retry() : null, mainCheck())],
    }),

    working: () => ({
      kids: [
        intro('Tailscale'),
        el('p', { class: 'st-wait', role: 'status' }, el('i', { class: 'dot' }), el('span', {}, WORKING)),
      ],
    }),

    blocked() {
      const { title, text } = BLOCKERS[view.state];
      const warned = losses();
      const setting = (name) => ['Turn on ', el('span', { class: 'tag' }, name)];
      return {
        kids: [
          intro(title, text(product)),
          view.state === 'nohttps' ? panel('Do this in Tailscale\'s admin console',
            numbered(['Open the DNS page.', setting('MagicDNS'), setting('HTTPS Certificates')])) : null,
          warned.node,
          actions(view.left ? retry() : null, mainCheck()),
        ],
        side: [onEachPhone()],
        update: warned.update,
      };
    },

    ready() {
      const warned = losses();
      const [make, question] = asking(switchOver(button('Make private', null, { class: 'btn end', 'data-main': true }),
        async () => {
          await turn(true, question);
          settle(make, question);
        }, names));
      const cancel = button('Cancel', () => {
        view = view.left ? { ...view, state: 'wifi' } : null;
        failed = '';
        onError('');
        changed();
        leave();
      }, { class: 'btn quiet' });
      return {
        kids: [
          intro('Ready to switch', 'This computer has what a private connection through Tailscale needs. '
            + 'Switching closes the way in over plain Wi-Fi.'),
          panel('What switching does', numbered(plan(view, product))),
          warned.node,
          actions(cancel, make),
          question,
        ],
        side: [onEachPhone()],
        update: warned.update,
      };
    },

    on() {
      const [off, question] = asking(back());
      const count = gone?.length;
      return {
        kids: [
          intro('The connection is private', ON),
          el('p', { class: 'ts-address' }, 'Address ', el('code', {}, view.address)),
          count ? note('warn', el('b', {}, count === 1 ? 'One phone was removed:'
            : `${COUNTS[count] ?? count} phones were removed:`), ' ', ...joined(gone), '. ',
          count === 1 ? 'Pair it again with the code below.' : 'Pair each again with the code below.') : null,
          code,
          actions(button('Check the connection', () => turn()), off),
          question,
          el('p', { class: 'dim' }, 'Going back to Wi-Fi removes every paired phone.'),
        ],
        side: [
          picture('After pairing, the phone\'s menu says that the connection is encrypted.',
            drawn('st-title', 'This phone'), drawn('st-what', 'Private connection: encrypted')),
          sect('If it stops working', el('p', {}, 'If Tailscale is off, or its rule is missing, phones can\'t '
            + 'connect and the Wi-Fi port stays closed. This page then offers Repair and Go back to Wi-Fi. Repair '
            + 'removes every paired phone if this computer\'s Tailscale name has changed.')),
        ],
      };
    },

    broken() {
      const cause = CAUSES[view.cause] ?? UNKNOWN;
      const [off, question] = asking(back());
      let repair = null;
      let renaming = null;
      if (cause.repair === 'now') {
        repair = button('Repair', () => turn(true));
        repair.setAttribute('data-main', '');
      }
      if (cause.repair === 'asks') {
        [repair, renaming] = asking(questioned(button('Repair', null, { 'data-main': true }), () => {
          const list = names();
          let lost = [['Every paired phone is removed: ', ...joined(list ?? []), '.']];
          if (!list) lost = ['Every paired phone is removed.'];
          else if (list.length === 0) lost = [];
          return {
            title: 'Repair with the new name?',
            lost,
            stay: 'Not yet',
            go: 'Repair',
            onGo: async () => {
              await turn(true, renaming);
              settle(repair, renaming);
            },
          };
        }));
      }

      let words = cause.text ? el('p', {}, cause.text) : null;
      if (view.cause === 'renamed') {
        // The new name is shown here and goes nowhere else.
        words = el('p', {}, 'It is now called ', el('code', {}, view.name ?? ''),
          '. "Repair" uses the new name. Every paired phone is removed.');
      }
      let command = null;
      if (view.cause === 'other') {
        const copied = el('span', { class: 'dim', role: 'status' });
        command = el('div', { class: 'ts-command' }, el('code', {}, SHOW), button('Copy', async () => {
          try {
            await navigator.clipboard.writeText(SHOW);
            copied.textContent = 'Copied';
          } catch {
            copied.textContent = 'Couldn\'t copy';
          }
        }), copied);
      }

      return {
        kids: [
          intro(causeTitle(view.cause, product)),
          panel('What to do',
            el('div', { class: 'ts-way' },
              el('div', {}, words, command),
              el('div', { class: 'ts-buttons' }, repair ?? check({ 'data-main': true }), repair ? check() : null)),
            el('div', { class: 'ts-way' },
              el('div', {}, el('h3', {}, 'Go back to plain Wi-Fi'),
                el('p', {}, 'Every paired phone is removed and pairs again. Nothing is encrypted.')),
              el('div', { class: 'ts-buttons' }, off))),
          renaming,
          question,
        ],
        side: [
          picture('What the phones show now.',
            drawn('st-where', 'This phone'), drawn('st-title', 'Can\'t reach your computer'),
            drawn('st-what', 'Check that Tailscale is on, on both.')),
          view.cause === 'stopped' ? sect('Check in the Tailscale app', el('p', {},
            'Check that Tailscale on this computer is switched on and signed in to the account it used before.'))
            : null,
        ].filter(Boolean),
      };
    },
  };

  // The left column: the checks as far as the answer goes.
  function path() {
    const state = view?.state;
    let tag = '';
    let foot = under();
    if (state === 'on') {
      tag = 'ready';
      drawnChecks = checks(4, '', true);
      foot = under('It works away from home too.', 'The phone needs the Tailscale app switched on.');
    } else if (state === 'broken') {
      const { at, short } = CAUSES[view.cause] ?? UNKNOWN;
      tag = 'broken';
      drawnChecks = checks(at, at < 0 ? '' : short ?? causeTitle(view.cause, product), true);
      foot = under('The way in over plain Wi-Fi stays closed.', view.cause === 'stopped'
        ? 'Phones can\'t connect until Tailscale is on again, or until you go back.' : '');
    } else if (state === 'ready' || BLOCKERS[state]) {
      const { at, short } = BLOCKERS[state] ?? { at: 4, short: '' };
      tag = `${at} of 4 ready`;
      drawnChecks = checks(at, short, false);
      foot = under('Nothing has changed yet.', 'Your phones are paired as before until you switch.');
    } else if (state !== 'working') {
      drawnChecks = [];
    }
    const beside = view?.on ? 'On the phone now' : undefined;
    // Checks are no way to go: with none in the way, the bar names the part.
    steps.path({
      state: tag, steps: drawnChecks, foot, beside, resting: 'Tailscale',
    });
  }

  function render() {
    let face = view?.state ?? 'unknown';
    if (BLOCKERS[face]) face = 'blocked';
    const key = JSON.stringify([view?.state, unasked, view?.cause, view?.name, view?.address, view?.command,
      view?.left, gone]);
    if (key !== shown) {
      const had = steps.node.contains(document.activeElement)
        || (keep && document.activeElement === document.body);
      shown = key;
      asks = [];
      page = FACES[face]();
      content.replaceChildren(...page.kids.filter(Boolean), message);
      steps.side.replaceChildren(...(page.side ?? []));
      path();
      if (had && document.activeElement === document.body && steps.node.checkVisibility()) {
        content.querySelector('h2').focus();
      }
    }
    page.update?.();

    // A rule that is left shows on the Wi-Fi view and not on the plan. What the
    // box about a failed switch says is not said twice.
    const onPlan = view?.left && view.state === 'ready';
    message.textContent = onPlan || failed ? '' : view?.message ?? '';
    noticed.textContent = failed ? '' : view?.message ?? '';
    if (noticedActions.childElementCount !== Number(Boolean(view?.left))) {
      noticedActions.replaceChildren(...(view?.left ? [retry()] : []));
    }
    if (failed !== failedShown) {
      failedShown = failed;
      for (const spot of [failedPlace, cardFailed]) {
        spot.replaceChildren(...[switchFailed(failed, onCode)].filter(Boolean));
        // It can be far below what had the keyboard.
        if (spot.checkVisibility()) spot.firstChild?.scrollIntoView({ block: 'nearest' });
      }
    }
  }

  function changed() {
    render();
    onChange();
  }

  // What became of the switch that was asked for.
  function ended(next) {
    const { on, removes, phones } = change;
    change = null;
    const reached = on ? next.state === 'on' : !next.on;
    gone = reached && removes && phones?.length ? phones : null;
    // A rule that is left has its own line and "Try again".
    if (!reached && !next.left) failed = next.message ?? '';
  }

  // Takes an answer about the private connection; null is the state "wifi". While
  // the connection is being switched, it is asked for again until that is done.
  function take(next) {
    const was = view?.state === 'working';
    const now = next?.state === 'working';
    clearTimeout(askTimer);
    if (now && !was) onSwitching();
    else if (was && !now) onSwitched();
    view = next;
    if (now) {
      askTimer = setTimeout(follow, POLL);
      return;
    }
    const turningOn = change?.on === true;
    if (change && next) ended(next);
    if (was && next && !next.on) {
      // A change that ends off says what is left to say on the Wi-Fi view.
      if (next.left || next.message) view = { ...next, state: 'wifi' };
      // Back on Wi-Fi with nothing left to say. After turning on, the state
      // stays: it says what is missing.
      else if (!turningOn) view = null;
    }
  }

  async function follow() {
    let next;
    try {
      next = await api.get('/admin/private');
    } catch (err) {
      if (!alive) return;
      onError(err.message);
      askTimer = setTimeout(follow, POLL);
      return;
    }
    if (!alive) return;
    onError('');
    take(next);
    // Left as it is while nothing changes, so that it is not announced again.
    if (next.state !== 'working') changed();
  }

  // Asks for the state of the private connection, or turns it on or off. question
  // is the place of the question that sent it: while the question is there, a
  // failure is thrown, for it to say. It reports whether the program answered.
  async function turn(on, question) {
    // The card with the code keeps its own buttons.
    const held = [content, noticedActions].flatMap((each) => [...each.querySelectorAll('button:enabled')])
      .filter((each) => !code.contains(each) && !each.closest('.e-ask'));
    const focused = document.activeElement;
    for (const node of held) node.disabled = true;
    if (!question) {
      for (const each of asks) {
        each.place.replaceChildren();
        each.node.setAttribute('aria-expanded', 'false');
      }
    }
    failed = '';
    onError('');
    if (on !== undefined) {
      onBusy(true);
      // A repair removes the phones only under a new name.
      const removes = on && (view?.state !== 'broken' || view.cause === 'renamed');
      change = { on, removes, phones: names() };
    }
    let next = null;
    try {
      next = on === undefined
        ? await api.get('/admin/private')
        : await api.post('/admin/private', { on });
    } catch (err) {
      if (on !== undefined) change = null;
      if (!alive) return false;
      onBusy(false);
      // Nothing is drawn anew, so that the question stays.
      if (question?.querySelector('.e-ask')) {
        for (const node of held) node.disabled = false;
        throw err;
      }
      unasked = true;
      onError(err.message);
    }
    if (!alive) return false;
    for (const node of held) node.disabled = false;
    if (next) {
      unasked = false;
      onBusy(false);
      take(next);
    }
    changed();
    // Switching a button off takes the keyboard from it.
    if (document.activeElement === document.body && steps.node.contains(focused)) focused.focus();
    return Boolean(next);
  }

  // A switch that failed leaves its question behind, over what says so, with a
  // button that does nothing.
  function settle(node, question) {
    if (!alive || !failed || !node.isConnected) return;
    question.replaceChildren();
    node.setAttribute('aria-expanded', 'false');
    if (steps.node.checkVisibility()) content.querySelector('h2').focus();
  }

  // "Go back to Wi-Fi": the button and the place of its question.
  function back() {
    const [off, question] = goBack(async () => {
      const answered = await turn(false, question);
      // Answered: the question is done with, also where nothing was switched.
      question.replaceChildren();
      off.setAttribute('aria-expanded', 'false');
      if (answered && alive) leave();
    }, { phones: names });
    return [off, question];
  }

  return {
    get view() { return view; },
    notice,
    get codePlace() { return view?.state === 'on' ? code : null; },
    back,
    // At the start. Where there is nothing to ask, the view is null.
    async load(ask) {
      const next = ask ? await api.get('/admin/private') : null;
      if (!alive) return;
      // Off shows as Wi-Fi: the plan comes only on entering the part.
      take(next && !next.on && next.state !== 'working' ? { ...next, state: 'wifi' } : next);
      render();
    },
    look: () => turn(),
    destroy() {
      alive = false;
      clearTimeout(askTimer);
      steps.destroy();
    },
  };
}
