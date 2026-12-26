// The sheets of the deck: profiles, session chooser, output, help, home screen,
// certificate setup.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { b64uEncode } from '/s/shared/sign.js';
import { symbol } from '/s/shared/symbols.js';
import { SECURE, TAILNET } from './pair.js';

function button(kind, label, handlers, ...more) {
  const node = el('button', { class: kind, type: 'button' }, el('span', {}, label), more);
  attachPress(node, handlers);
  return node;
}

// A button that acts only after a hold.
function holdButton(kind, label, onHold) {
  return button(`${kind} hold`, label, { onHold }, el('span', { class: 'fill' }));
}

// Puts the panel into root; destroy also drops its timers.
function panel(root, ...kids) {
  const node = el('div', { class: 'panel' }, kids);
  const timers = [];
  root.append(node);
  return {
    node,
    later: (fn, ms) => timers.push(setTimeout(fn, ms)),
    destroy() {
      timers.forEach(clearTimeout);
      node.remove();
    },
  };
}

// Shows a failure in place of the label for 3 s.
function complain(own, node, message) {
  const label = node.firstChild;
  const before = label.textContent;
  label.textContent = message;
  own.later(() => { label.textContent = before; }, 3000);
}

export function mountProfiles(root, {
  profiles, pin, choose, vibration, fullScreen, home, disconnect, note,
}) {
  const pinned = profiles.some((p) => p.id === pin) ? pin : null;
  const choice = (id, name) => {
    const node = button('row', name, { onTap: () => choose(id) }, id === pinned && symbol('check', 16));
    if (id === pinned) node.setAttribute('aria-current', 'true');
    return node;
  };
  let buzzing;
  if (vibration) {
    const word = () => (vibration.on() ? 'On' : 'Off');
    const value = el('span', { class: 'dim' }, word());
    buzzing = button('row', 'Vibration', {
      onTap: () => {
        vibration.toggle();
        value.textContent = word();
      },
    }, value);
  }
  const leave = holdButton('row', 'Disconnect this phone',
    () => disconnect().catch((error) => complain(own, leave, error.message)));
  const own = panel(root,
    choice(null, 'Follow the front app'),
    profiles.map((p) => choice(p.id, p.name)),
    buzzing,
    fullScreen && button('row', 'Full screen', { onTap: fullScreen }),
    button('row', 'Add to home screen', { onTap: home }),
    leave,
    note && el('p', { class: 'note' }, note),
    el('p', { class: 'note' }, SECURE ? 'Private connection: encrypted' : 'Wi-Fi connection: not encrypted'));
  return own;
}

export function mountChooser(root, { sessions, send, close }) {
  let busy = false;
  const rows = sessions.map((session) => {
    const node = button('row', session.name, {
      enabled: () => !busy,
      onTap: async () => {
        busy = true;
        try {
          const reply = await send(session);
          node.firstChild.textContent = reply.message || 'Copied';
          own.later(close, 1200);
        } catch (error) {
          busy = false;
          complain(own, node, error.message);
        }
      },
    }, el('span', { class: 'dim' }, session.project));
    return node;
  });
  const own = panel(root, rows.length ? rows : el('p', { class: 'note' }, 'No Claude sessions'));
  return own;
}

export function mountOutput(root, {
  name, load, hold, again, close, buzz,
}) {
  const code = el('p', { class: 'dim' });
  const lines = el('pre', { class: 'output', hidden: true });
  const run = () => {
    close();
    again();
  };
  const own = panel(root,
    el('div', { class: 'head' }, el('h2', {}, name), code),
    lines,
    el('div', { class: 'actions' },
      hold ? holdButton('btn', 'Run again', () => {
        buzz('hold');
        run();
      }) : button('btn', 'Run again', { onTap: run }),
      button('btn', 'Close', { onTap: close })));
  load().then(({ exitCode, error, tail }) => {
    code.textContent = exitCode === null ? error : `Exit code ${exitCode}`;
    lines.textContent = tail.join('\n');
    lines.hidden = !tail.length;
  }, (error) => { code.textContent = error.message; });
  return own;
}

export function mountHelp(root, { retry, close }) {
  const { name } = document.documentElement.dataset;
  const onIP = /^[\d.]+$|:/.test(location.hostname);
  return panel(root,
    el('p', { class: 'note' }, TAILNET ? 'Check that Tailscale is on, on both.'
      : `Check that the computer is awake, ${name} is running, and both are on the same Wi-Fi.`),
    onIP && el('p', { class: 'note' }, 'If your network changed, scan a new code.'),
    el('div', { class: 'actions' }, button('btn', 'Try again', {
      onTap: () => {
        retry();
        close();
      },
    })));
}

export function mountHome(root, { ios, device }) {
  const clean = location.pathname + location.search;
  // The saved icon has its own storage, so it takes the credential along.
  if (ios) history.replaceState(history.state, '', `${clean}#d=${device.id}.${b64uEncode(device.key)}`);
  const steps = ios
    ? ['1. Tap Share.', '2. Tap Add to Home Screen.']
    : ['1. Open the Chrome menu.', '2. Tap Add to home screen.'];
  const own = panel(root, steps.map((step) => el('p', { class: 'note' }, step)));
  return {
    destroy() {
      if (location.hash) history.replaceState(history.state, '', clean);
      own.destroy();
    },
  };
}

export function mountSetup(root, { port, close }) {
  return panel(root,
    el('div', { class: 'head' }, el('h2', {}, 'Your Mac wants to encrypt this connection')),
    el('p', { class: 'note' }, 'You install a certificate on this phone once. The steps open in a new tab.'),
    el('div', { class: 'actions' },
      el('a', {
        class: 'btn', href: `http://${location.hostname}:${port}/`, target: '_blank', rel: 'noopener',
      }, 'Open the steps'),
      button('btn', 'Not now', { onTap: close })));
}
