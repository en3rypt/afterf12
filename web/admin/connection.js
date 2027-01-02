// The card "Connection" of the Phones page, with the three kinds side by side, and
// the two parts behind it: the setup of the own certificate and of Tailscale.

import { el } from '/s/shared/dom.js';
import { UNUSABLE, button, createOwn, joined } from './own.js';
import { causeTitle, mountTailscale } from './tailscale.js';
import { card, note } from './parts.js';

const EXPOSED = 'A Tailscale rule points at the editor\'s port. '
  + 'Remove it: the editor is meant for this Mac only.';
const WORKING = 'Switching the connection. This can take a minute.';
// Behind the title of the cause, as the part "Tailscale" words it.
const BROKEN = 'Phones can\'t connect. The Wi-Fi port stays closed.';
const OUTSIDE = 'Tailscale is an outside service that you sign in to.';

const FACTS = ['Who can read it', 'Works', 'To set up', 'On each phone'];
// The three kinds: what each is and what it costs. part is where it is set up.
const KINDS = [
  {
    id: 'wifi',
    name: 'Plain Wi-Fi',
    what: 'Phones connect over your Wi-Fi as it is.',
    facts: ['Anyone on this network', 'On this network', 'Nothing', 'Nothing'],
  },
  {
    id: 'own',
    part: 'certificate',
    name: 'Own certificate',
    what: 'This computer makes a certificate, and each phone learns to trust it.',
    facts: ['Nobody', 'On this network only', 'About ten minutes for the first phone',
      'Install a certificate, compare 32 pairs'],
  },
  {
    id: 'tailscale',
    part: 'tailscale',
    name: 'Tailscale',
    what: 'A separate app joins your devices in a private network.',
    facts: ['Nobody', 'Anywhere, also away from home', 'Nine to fourteen steps', 'The Tailscale app, signed in'],
  },
];

const day = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', year: 'numeric' });

// A text is written only when it changes.
function write(target, text) {
  if (target.textContent !== text) target.textContent = text;
}

export function mountConnection(place, {
  api, names, reload, describe, onState, onBusy, onSwitching, onSwitched, onCode,
}) {
  const product = document.documentElement.dataset.name;
  let alive = true;
  let part = ''; // the part on screen, or "" for the card
  let link = null; // the state, as last drawn
  let drawn = ''; // what the buttons of the card were made for
  let warned = ''; // the names in the warning of the card

  const exposedText = el('span', {});
  const exposed = note('warn', exposedText);
  exposed.setAttribute('role', 'alert');
  exposed.hidden = true;
  const connectionError = el('p', { class: 'error', role: 'alert' });
  const onError = (why) => { connectionError.textContent = why; };
  const notes = [
    'The first time, macOS asks whether to accept incoming connections. Choose Allow.',
    'Use this only on a Wi-Fi network you trust. Commands are sent unencrypted.',
  ].map((text) => el('p', { class: 'dim', hidden: true }, text));
  const leave = () => { location.hash = 'phones'; };

  const certPlace = el('div', { class: 'cn-part', hidden: true });
  const tailscalePlace = el('div', { class: 'cn-part', hidden: true });
  const page = el('div', { class: 'phones cn-parts', hidden: true }, certPlace, tailscalePlace);
  const tools = el('div', { class: 'st-tools' });

  const tailscale = mountTailscale(tailscalePlace, {
    api,
    product,
    names,
    leave,
    onChange: draw,
    onError,
    onBusy,
    onSwitching,
    onSwitched: () => {
      reload(); // switching removes the paired phones
      onSwitched();
    },
    onCode,
  });
  const own = createOwn({
    api,
    product,
    names,
    leave,
    onRender: draw,
    onError,
    // Switching changes the address, so a code on screen is of no further use.
    onSwitching: () => {
      onSwitching();
      onBusy(true);
    },
    onSwitched: () => {
      reload();
      onBusy(false);
      onSwitched();
    },
    onCode,
  });
  certPlace.append(own.node);

  const kinds = Object.fromEntries(KINDS.map(({ id, name, what, facts }) => {
    const tag = el('span', { class: 'tag', hidden: true }, 'in use');
    const line = el('p', { class: 'cn-more' });
    const problem = el('p', { class: 'cn-more cn-open' });
    const actions = el('div', { class: 'cn-actions', 'data-kind': id });
    const node = el('section', { class: `cn-kind cn-${id}`, 'aria-labelledby': `cn-${id}` },
      el('header', {}, el('h3', { id: `cn-${id}` }, name), tag),
      el('p', { class: 'cn-what' }, what),
      el('dl', { class: 'cn-facts' }, facts.map((fact, i) => el('div', {},
        el('dt', {}, FACTS[i]), el('dd', { class: id === 'wifi' && i === 0 ? 'cn-open' : null }, fact)))),
      line, problem, actions);
    return [id, {
      node, tag, line, problem, actions,
    }];
  }));
  kinds.wifi.problem.textContent = 'Keys that type, reading conversations and notifications stay off.';
  const grid = el('div', { class: 'cn-kinds' }, Object.values(kinds).map((kind) => kind.node));
  const asked = el('div', { class: 'cn-asked' }); // the places of the questions
  const working = el('p', { role: 'status' });
  const warnText = el('span', {});
  const warning = note('warn', warnText);
  warning.hidden = true;

  const node = card('Connection', { class: 'connection' },
    el('p', { class: 'dim' }, 'Choose how phones reach this computer. Each way has a real cost. You can change it '
      + 'later, but every phone pairs again.'),
    exposed, grid, asked, working, connectionError, tailscale.notice, own.reminder, notes, warning);
  const heading = node.querySelector('h2');
  heading.setAttribute('tabindex', '-1');
  place.append(node);

  // The three kinds are told apart by what each connection says of itself.
  function linkNow() {
    const view = tailscale.view;
    const { state } = own;
    const theirs = ['on', 'moved', 'ended', 'broken'].includes(state);
    let kind = view === undefined ? null : 'wifi';
    if (view?.on) kind = 'tailscale';
    if (theirs) kind = 'own';
    return {
      kind,
      encrypted: state === 'on' || view?.state === 'on',
      broken: (theirs && state !== 'on') || view?.state === 'broken',
      working: view?.state === 'working',
      setup: own.setup,
    };
  }

  // The buttons of one kind. A question of one of them goes under the kinds.
  function buttons(id) {
    const { kind } = link;
    const to = (label) => button(label, () => { location.hash = `phones/${KINDS.find((k) => k.id === id).part}`; },
      { 'aria-describedby': `cn-${id}` });
    if (kind === null) return [];
    if (link.working) return id === 'tailscale' ? [to('Manage')] : [];
    if (id === kind) {
      if (id === 'wifi') return [button('In use', null, { disabled: true })];
      const another = id === 'own' && own.state === 'on' && button('Install on another phone', () => {
        location.hash = 'phones/certificate';
        own.another();
      });
      return [to('Manage'), another].filter(Boolean);
    }
    if (id === 'wifi') {
      const [off, question] = (kind === 'own' ? own : tailscale).back();
      question.dataset.kind = id;
      asked.append(question);
      return [off];
    }
    if (kind !== 'wifi') return [button('Go back to Wi-Fi first', null, { disabled: true })];
    return [to('Set it up')];
  }

  // The buttons are made anew only when they would be others, so that the
  // keyboard and an open question stay. Where what had the keyboard is made anew,
  // the button with the same words has it, else the first of its kind that can be
  // used, else the card's heading.
  function drawButtons() {
    const key = JSON.stringify([link.kind, link.working, own.state, own.view?.tag]);
    if (key === drawn) return;
    drawn = key;
    const at = document.activeElement;
    const from = at.closest('[data-kind]');
    const held = from && node.contains(from) ? [from.dataset.kind, at.textContent] : null;
    asked.replaceChildren();
    for (const [id, kind] of Object.entries(kinds)) {
      kind.actions.replaceChildren(...buttons(id));
      kind.tag.hidden = id !== link.kind;
    }
    if (!held) return;
    const usable = [...kinds[held[0]].actions.querySelectorAll('button:enabled')];
    (usable.find((each) => each.textContent === held[1]) ?? usable[0] ?? heading).focus();
  }

  // Changing the kind removes the phones: who they are.
  function named() {
    const list = names() ?? [];
    const key = JSON.stringify(list);
    if (key === warned) return;
    warned = key;
    warning.hidden = list.length === 0;
    warnText.replaceChildren(el('b', {}, 'Changing the kind of connection removes every paired phone:'), ' ',
      ...joined(list), '. Each pairs again afterwards.');
  }

  function words() {
    if (part === 'tailscale') return tailscale.view?.on ? 'private anywhere' : 'make it private anywhere';
    if (!part) return '';
    if (own.adding) return 'install on another phone';
    return own.state === 'off' || own.state === 'setup' ? 'make it private on your own network'
      : 'private on your own network';
  }

  function draw() {
    link = linkNow();
    const wifi = link.kind === 'wifi';
    for (const each of notes) each.hidden = !wifi;
    own.render(wifi);
    drawButtons();
    const view = own.view;
    const used = link.kind === 'own';
    write(kinds.own.line, used && view?.tag ? `Certificate ${view.tag}, valid until ${day.format(view.ends)}.` : '');
    write(kinds.own.problem, used ? UNUSABLE[own.state] ?? '' : '');
    write(kinds.tailscale.line, OUTSIDE);
    const { view: theirs } = tailscale;
    write(kinds.tailscale.problem, theirs?.state === 'broken'
      ? `${causeTitle(theirs.cause, product)}. ${BROKEN}` : '');
    write(working, link.working ? WORKING : '');
    exposedText.textContent = tailscale.view?.exposed ? EXPOSED : '';
    exposed.hidden = !tailscale.view?.exposed;
    named();
    // The setup page's time and its way out, in the top line.
    if (part === 'certificate' && own.setup) {
      if (own.tools.parentNode !== tools) tools.replaceChildren(own.tools);
    } else if (tools.firstChild) tools.replaceChildren();
    describe(words());
    onState(link);
  }

  // Nothing is asked about either private connection unless the system says that
  // there is something to know.
  async function open() {
    try {
      const system = await api.get('/admin/system');
      if (system.own) await own.load();
      await tailscale.load(system.private);
      if (!alive) return;
    } catch (err) {
      if (!alive) return;
      onError(err.message);
    }
    draw();
  }
  const ready = open();

  // Shows the card ("") or one of the parts. quiet: the view has just been made,
  // and the keyboard stays where it is.
  function go(next, quiet = false) {
    const was = part;
    part = next;
    page.hidden = !part;
    certPlace.hidden = part !== 'certificate';
    tailscalePlace.hidden = part !== 'tailscale';
    // One line for what failed: at the top of what is on screen.
    if (part) (part === 'certificate' ? certPlace : tailscalePlace).prepend(connectionError);
    else working.after(connectionError);
    if (part === 'certificate' && !quiet) own.enter();
    draw();
    if (!quiet) {
      if (part) (part === 'certificate' ? certPlace : tailscalePlace).querySelector('.st-column h2')?.focus();
      else (kinds[was === 'certificate' ? 'own' : 'tailscale'].actions.querySelector('button:enabled') ?? heading).focus();
    }
    if (!part) return;
    // What the part shows is read on entering it, once the start is done.
    ready.then(() => {
      if (!alive || part !== next) return;
      if (part === 'certificate') own.look();
      else if (!tailscale.view?.on && tailscale.view?.state !== 'working') tailscale.look();
    });
  }

  return {
    page,
    tools,
    get state() { return link; },
    get codePlace() {
      if (part === 'certificate') return own.codePlace;
      return part === 'tailscale' ? tailscale.codePlace : null;
    },
    go,
    // The names of the paired phones have been read.
    named,
    focus() {
      node.scrollIntoView({ block: 'nearest' });
      heading.focus();
    },
    destroy() {
      alive = false;
      own.destroy();
      tailscale.destroy();
    },
  };
}
