// The sheets opened by a tap: profiles, session chooser, output, home screen,
// certificate setup, help.

import { button, holdButton, panel, say } from '/s/extra/panels.js';
import {
  INSTALLED, isIOS, SECURE, store, TAILNET,
} from '/s/phone/pair.js';
import { el } from '/s/shared/dom.js';
import { b64uEncode } from '/s/shared/sign.js';
import { symbol } from '/s/shared/symbols.js';

// The row of the notifications on a locked phone, for a browser that can have
// them. An iPhone's can only from the home screen, and the row's sheet says so.
function notifyRow(open) {
  if (!(isIOS && !navigator.standalone)
    && !('serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window)) return null;
  const word = () => {
    let had = null;
    try { had = JSON.parse(store.get('deck.push')); } catch { /* unreadable: off */ }
    if (had?.again) return 'Turn on again';
    return had ? 'On' : 'Off';
  };
  const value = el('span', { class: 'dim' }, word());
  return button('row', 'Notify when locked', {
    onTap: () => open(() => { value.textContent = word(); }),
  }, value);
}

export function mountProfiles(root, {
  profiles, pin, choose, switches, notify, fullScreen, home, disconnect, note,
}) {
  const pinned = profiles.some((p) => p.id === pin) ? pin : null;
  const choice = (id, name) => {
    const node = button('row', name, { onTap: () => choose(id) }, id === pinned && symbol('check', 16));
    if (id === pinned) node.setAttribute('aria-current', 'true');
    return node;
  };
  const switched = switches.map(([label, on, toggle]) => {
    const word = () => (on() ? 'On' : 'Off');
    const value = el('span', { class: 'dim' }, word());
    const row = button('row', label, {
      onTap: () => {
        toggle();
        value.textContent = word();
      },
    }, value);
    return label === 'Alert when done' && notify ? [row, notifyRow(notify)] : row;
  });
  const leave = holdButton('row', 'Disconnect this phone',
    () => disconnect().catch((error) => say(own, leave, error.message)));
  const own = panel(root,
    choice(null, 'Follow the front app'),
    profiles.map((p) => choice(p.id, p.name)),
    switched,
    el('p', { class: 'note' }, 'Alerts work while the deck is open.'),
    fullScreen && button('row', 'Full screen', { onTap: fullScreen }),
    !INSTALLED && button('row', !isIOS && SECURE ? 'Install as an app' : 'Add to home screen', { onTap: home }),
    leave,
    note && el('p', { class: 'note' }, note),
    el('p', { class: 'note' }, SECURE ? 'Private connection: encrypted' : 'Wi-Fi connection: not encrypted'));
  return own;
}

export function mountChooser(root, {
  sessions, send, follow, close, buzz,
}) {
  let busy = false;
  const row = (session) => {
    const run = async () => {
      busy = true;
      try {
        const reply = await (session.canFollow ? follow : send)(session);
        say(own, node, reply.message || (session.canFollow ? 'Sent' : 'Copied'));
        own.later(close, 1200);
      } catch (error) {
        busy = false;
        say(own, node, error.message);
      }
    };
    const node = session.canFollow
      ? holdButton('row', session.name, () => {
        if (busy) return;
        buzz('hold');
        run();
      }, () => {
        if (!busy) say(own, node, 'Hold to send', 1200);
      })
      : button('row', session.name, { enabled: () => !busy, onTap: run });
    node.append(el('span', { class: 'dim' }, session.project));
    return node;
  };
  const note = (text) => el('p', { class: 'note' }, text);
  const waits = sessions.filter((s) => s.canFollow);
  const others = sessions.filter((s) => !s.canFollow);
  const own = panel(root,
    waits.length > 0 && [note('Hold to send. Claude starts at once.'), waits.map(row)],
    waits.length > 0 && others.length > 0 && note('Tap to copy. Paste it in the session.'),
    others.map(row),
    !sessions.length && note('No sessions'));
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

export function mountHome(root, { ios, device }) {
  const clean = location.pathname + location.search;
  // The saved icon has its own storage, so it takes the credential along.
  if (ios) history.replaceState(history.state, '', `${clean}#d=${device.id}.${b64uEncode(device.key)}`);
  let steps = ['1. Tap Share.', '2. Tap Add to Home Screen.'];
  if (!ios && SECURE) {
    steps = [
      '1. Open the Chrome menu.',
      '2. Tap Install. An older Chrome calls it Add to home screen.',
      'To build the app, Chrome sends Google the deck\'s name, its icon and this address. It sends nothing of your work.',
      'If the app can\'t be installed, tap Create shortcut. It opens the deck in Chrome.',
      /^[\d.]+$|:/.test(location.hostname)
        && 'The app belongs to this address. If the computer gets another one, pair and install again.',
    ].filter(Boolean);
  } else if (!ios) {
    steps = [
      '1. Open the Chrome menu.',
      '2. Tap Create shortcut. An older Chrome calls it Add to home screen.',
      'It opens the deck in Chrome. An app needs a private connection: see the Phones page on the computer.',
    ];
  }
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
