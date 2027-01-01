// Boot, state and layers.

import { el } from '/s/shared/dom.js';
import { attachPress, letGo } from '/s/shared/press.js';
import { startAwake } from './awake.js';
import { createDeck } from './deck.js';
import {
  buzz, canBuzz, canFull, choices, goFull,
} from './feel.js';
import { watchForm } from './form.js';
import { createNet } from './net.js';
import {
  isIOS, loadDevice, paint, SECURE, store, unpaired,
} from './pair.js';

const app = document.getElementById('app');
const root = document.getElementById('layers');

for (const type of ['contextmenu', 'gesturestart']) {
  document.addEventListener(type, (e) => e.preventDefault());
}

// The dress of the deck, as attributes. A request wears none: it looks the same in every look.
const LOOKS = ['data-look', 'data-mark', 'data-hold', 'data-solid'];
const wearOn = (node) => {
  for (const name of LOOKS) {
    if (document.body.hasAttribute(name)) node.setAttribute(name, document.body.getAttribute(name));
    else node.removeAttribute(name);
  }
};
const PLAIN = location.search === '?plain'; // the first look, whatever is set

let looks; // settled once the file of the quieter look is there, or can't be had
const tint = () => {
  document.querySelector('meta[name="theme-color"]').content = getComputedStyle(document.body)
    .getPropertyValue('--ground').trim();
};
// Only the fixed words make a look; anything else is the first one. Themes that aren't drawn yet show as it does.
function wear(look) {
  const { body } = document;
  const theme = PLAIN ? null : look?.theme;
  const dark = theme === 'graphite' || theme === 'mono' ? theme : null;
  const solid = !PLAIN && look?.style === 'contrast';
  const attributes = {
    'data-look': dark, 'data-mark': dark === 'mono' && 'plain', 'data-hold': dark === 'mono' && 'line', 'data-solid': solid && '',
  };
  for (const [name, value] of Object.entries(attributes)) {
    if (typeof value === 'string') body.setAttribute(name, value);
    else body.removeAttribute(name);
  }
  for (const node of document.querySelectorAll('.layer')) if (!node.querySelector('.screen')) wearOn(node);
  if (dark === 'mono') {
    looks ??= new Promise((settle) => {
      document.head.append(el('link', {
        rel: 'stylesheet',
        href: '/s/extra/mono.css',
        onLoad: () => {
          tint();
          settle();
        },
        onError: settle,
      }));
    });
  }
  tint();
  if (!PLAIN) store.set('deck.look', dark || solid ? JSON.stringify({ style: look.style, theme: look.theme }) : null);
}

// The sheets and screens that still have the old look wait for its file.
let old;
const oldStyles = () => {
  old ??= new Promise((settle) => {
    document.head.append(el('link', {
      rel: 'stylesheet', href: '/s/extra/sheets.css', onLoad: settle, onError: settle,
    }));
  });
  return old;
};
const OLD = ['sheets', 'session', 'talk', 'push', 'approval'];

function start(device) {
  const { hostname } = location;
  const unlisted = { items: [] }; // until the computer has sent its list of requests
  const data = {
    link: 'off',
    approvals: unlisted,
    host: hostname.endsWith('.local') ? hostname.slice(0, -6) : 'your computer',
  };
  const layers = [];
  let approval = null; // {layer, first}
  let session = null; // {layer, id}
  let talk = null; // the conversation's layer
  let offered = null; // the setup notice's layer, kept once closed
  let known = new Set(); // approval IDs
  let awake = true; // false once the screen could not be kept on
  let warmed = false; // the sheets' files have been asked for
  let deck = null;
  let net;
  let alerts = null;
  let asking = false;
  let away = false;

  const refresh = () => {
    data.news = alerts?.line() ?? null;
    deck.update(data);
  };
  // The Mac checks every request; this only says how things look.
  const can = (need) => !need || data.hello.device.may.includes(need);

  // The form of the window is written on the page and on every layer.
  const dressForm = watchForm(() => {
    letGo();
    deck?.fit();
  });

  // Layers: a page covers everything, a sheet rises from the bottom, and a request is a screen of its own.
  function openLayer(kind, mountFn) {
    const box = el('div', { class: { page: 'full', old: 'old sheet', screen: 'old screen' }[kind] });
    const node = el('div', { class: kind === 'page' ? 'layer dk whole' : 'layer dk' }, box);
    if (kind !== 'screen') wearOn(node);
    dressForm(node);
    const layer = { node, had: kind === 'page' ? document.activeElement : null };
    let outside = false;
    layer.close = () => {
      if (layers.at(-1) !== layer || layer.closing) return;
      layer.closing = true;
      history.back();
    };
    node.addEventListener('pointerdown', (e) => { outside = e.target === node; });
    node.addEventListener('click', (e) => {
      if (outside && e.target === node) layer.close();
    });
    history.pushState({ depth: layers.push(layer) }, '');
    root.append(node);
    app.inert = true;
    layer.handle = mountFn(box, layer.close);
    return layer;
  }

  addEventListener('popstate', () => {
    while (layers.length > (history.state?.depth ?? 0)) {
      const layer = layers.pop();
      if (layer === approval?.layer) approval = null;
      if (layer === session?.layer) session = null;
      if (layer === talk) talk = null;
      app.inert = layers.length > 0;
      if (layer.had?.isConnected) layer.had.focus();
      // What lay under the layer has not been under a finger.
      deck.hush();
      layer.node.classList.add('out');
      setTimeout(() => {
        layer.handle.destroy();
        layer.node.remove();
        refresh();
        offer();
      }, 120);
    }
    shut();
  });

  // Without the right to read, the conversation closes: at once, or when it is on
  // top again.
  function shut() {
    if (talk && !can('read')) talk.close();
  }

  // The button of the two panels below, whose own may not have loaded.
  function closeButton(close) {
    const node = el('button', { class: 'btn', type: 'button' }, el('span', {}, 'Close'));
    attachPress(node, { onTap: close });
    return node;
  }

  // The two panels that stand in a layer whose file is on its way or can't be had.
  const fallback = (text, close) => el('div', { class: 'panel fallback' }, el('p', { class: 'note' }, text),
    el('div', { class: 'actions' }, closeButton(close)));

  // Fills a layer from a file that is loaded when it is first needed.
  const lazy = (file, mount) => (box, close) => {
    let handle;
    let last;
    let gone = false;
    const slow = fallback('Loading', close);
    const wait = setTimeout(() => box.append(slow), 400);
    Promise.all([import(`/s/extra/${file}.js`), OLD.includes(file) && oldStyles()]).then(async ([module]) => {
      await module.ready; // its own styles, if it has some
      clearTimeout(wait);
      slow.remove();
      if (gone) return;
      handle = mount(module, box, close);
      if (last) handle.update?.(last);
      // A page puts the reader on its title.
      if (box.classList.contains('full')) box.querySelector('h1, [tabindex="-1"]')?.focus();
    }, () => {
      clearTimeout(wait);
      slow.remove();
      if (gone) return;
      box.append(fallback("Didn't load. Try again.", close));
    });
    return {
      update(value) {
        last = value;
        handle?.update?.(value);
      },
      destroy() {
        clearTimeout(wait);
        slow.remove();
        gone = true;
        handle?.destroy();
      },
    };
  };

  // The chosen item comes first.
  const ordered = (first) => [...data.approvals.items].sort((a, b) => (b.id === first) - (a.id === first));
  const asked = (first) => ({ items: ordered(first), reasons: data.approvals.reasons ?? [] });

  function openApproval(id) {
    if (approval) return;
    approval = { first: id };
    approval.layer = openLayer('screen', lazy('approval', (module, box, close) => module.mountApproval(box, {
      ...asked(id), act: net.act, close, now: net.now, buzz,
    })));
  }

  const sessionById = (id) => data.state.sessions.find((s) => s.id === id);

  function openSession(id) {
    const opened = sessionById(id); // later states reach the sheet through update
    session = { id };
    session.layer = openLayer('old', lazy('session', (module, box, close) => module.mountSession(box, {
      session: opened, prompts: data.layout.prompts, act: net.act, get: net.get, now: net.now, close, buzz, can,
      openTalk, usage: () => data.state.usage ?? [],
    })));
  }

  const tellTalk = () => talk?.handle.update({ waiting: data.approvals.items.length });

  // The conversation lies above the session's sheet.
  function openTalk(id) {
    if (talk) return;
    const opened = sessionById(id);
    talk = openLayer('old', lazy('talk', (module, box) => module.mountTalk(box, {
      session: opened,
      load: (after) => net.get(`/api/talk?id=${encodeURIComponent(id)}&after=${after}`),
      answer: () => openApproval(data.approvals.items[0].id),
    })));
    tellTalk();
  }

  function setProfile(id) {
    store.set('deck.pin', id);
    refresh();
  }

  function leave(message) {
    for (const layer of layers.splice(0)) {
      layer.handle.destroy();
      layer.node.remove();
    }
    app.hidden = true;
    message();
  }

  async function disconnect() {
    await net.act('/api/unpair', {});
    net.stop();
    if (store.get('deck.push')) import('/s/extra/push.js').then((push) => push.forget()).catch(() => {});
    store.set('deck.device', null);
    leave(unpaired);
  }

  // Notifications on a locked phone: brings phone and computer together where
  // this phone has them on.
  const agree = () => SECURE && store.get('deck.push') && import('/s/extra/push.js')
    .then((push) => push.agree({ hello: data.hello, act: net.act, done: choices.done.on() }), () => {});

  const openNotify = (changed) => openLayer('old', lazy('push', (push, box, close) => push.mountPush(box, {
    hello: () => data.hello, act: net.act, done: choices.done.on, home: () => openPanel('home'), close, changed,
  })));

  // Fetches those files ahead, so that no tap waits for them.
  function warm() {
    if (warmed) return;
    warmed = true;
    const ahead = (file) => import(`/s/extra/${file}.js`).catch(() => {});
    oldStyles();
    ['frame', 'why', 'approval'].forEach(ahead);
    setTimeout(() => ['sheets', 'session'].forEach(ahead), 3000);
  }

  // What each sheet of the sheets file is given.
  const panels = {
    profiles: (sheets, box, close) => sheets.mountProfiles(box, {
      profiles: data.layout.profiles,
      pin: store.get('deck.pin'),
      choose: (id) => {
        setProfile(id);
        close();
      },
      switches: [
        canBuzz() && ['Vibration', choices.buzz.on, choices.buzz.toggle],
        ['Sound', choices.sound.on, () => {
          choices.sound.toggle();
          if (choices.sound.on()) alerts?.play('call');
        }],
        ['Alert when done', choices.done.on, () => {
          choices.done.toggle();
          agree();
        }],
      ].filter(Boolean),
      fullScreen: canFull() ? () => {
        goFull();
        close();
      } : null,
      notify: data.hello.push && openNotify,
      home: () => openPanel('home'),
      disconnect,
      note: awake ? '' : 'Set the screen timeout to its longest while using the deck.',
    }),
    chooser: (sheets, box, close, { promptId }) => sheets.mountChooser(box, {
      sessions: data.state.sessions,
      send: (s) => net.act('/api/session', {
        sessionId: s.id, op: 'prompt', promptId, held: false,
      }),
      follow: (s) => net.act('/api/session', {
        sessionId: s.id, op: 'follow', promptId, held: true,
      }),
      close,
      buzz,
    }),
    home: (sheets, box) => sheets.mountHome(box, { ios: isIOS, device }),
    setup: (sheets, box, close, { port }) => sheets.mountSetup(box, { port, close }),
    help: (sheets, box, close) => sheets.mountHelp(box, { retry: net.retry, close }),
  };

  const openPanel = (name, args) => openLayer('old',
    lazy('sheets', (sheets, box, close) => panels[name](sheets, box, close, args)));

  // A page of its own, from a file of the same name: why, and later ones. It is told the link as it changes.
  const openPage = (file, args) => {
    const mount = `mount${file[0].toUpperCase()}${file.slice(1)}`;
    const layer = openLayer('page', lazy(file,
      (module, box, close) => module[mount](box, { computer: data.host, buzz, ...args, close })));
    layer.page = true;
    layer.handle.update(data.link);
  };

  // Shows the notice once for each certificate setup, and ends it with the
  // setup. An approval goes first: the notice waits, or closes and comes back.
  function offer() {
    const port = data.state?.setup;
    const waiting = data.approvals.items.length > 0;
    if (offered && (!port || waiting)) {
      const top = layers.at(-1) === offered;
      offered.close(); // does nothing under another layer; asked again when that closes
      if (top || (!port && !layers.includes(offered))) offered = null;
    } else if (port && !offered && data.approvals !== unlisted && !waiting && !layers.length
      && !document.hidden) {
      offered = openPanel('setup', { port });
    }
  }

  function arrived() {
    const { items } = data.approvals;
    const added = items.some((a) => !known.has(a.id));
    known = new Set(items.map((a) => a.id));
    // A request opens by a touch only.
    if (approval) {
      // Without the right the list is empty, which says nothing about the request.
      if (can('approve')) approval.layer.handle.update(asked(approval.first));
    } else if (added && !document.hidden) (alerts?.signal ?? buzz)('call');
    offer();
  }

  // The alerts come once the deck is up; without them only new approvals buzz.
  function bringAlerts() {
    if (alerts || asking) return;
    asking = true;
    import('/s/extra/alerts.js').then(({ createAlerts }) => {
      alerts = createAlerts({
        can, deck, openSession, isOpen: (id) => session?.id === id, changed: refresh,
      });
      alerts.update(data.state.sessions, true);
    }, () => {});
  }

  function onEvent(name, value) {
    data[name] = value;
    if (name === 'layout') {
      data.stream = net.stream(); // which connection this layout came over
      data.fresh = false;
      wear(value.look);
      warm();
    }
    if (name === 'hello') {
      // After a loss the deck on screen is of before, until its layout comes.
      data.fresh = !!data.layout;
      data.host = value.host;
      if (approval && !can('approve')) approval.layer.close();
      shut();
      agree();
    }
    if (name === 'state') {
      alerts?.update(value.sessions, away);
      away = false;
      bringAlerts();
    }
    refresh();
    if (name === 'approvals') arrived();
    if (name === 'state' || name === 'approvals') tellTalk();
    if (name === 'state' && session) {
      const next = sessionById(session.id);
      if (next) session.layer.handle.update(next);
      else session.layer.close();
    }
    if (name === 'state') offer();
  }

  net = createNet({
    device,
    onEvent,
    onLink: (link) => {
      const was = data.link;
      data.link = link;
      if (link === 'on') delete data.lostAt;
      // The loss began a second before it counts as one.
      if (link === 'trying') data.lostAt ??= Date.now() - 1000;
      // A hold must not end in a press that can't be sent.
      if (was === 'on') letGo();
      if (link === 'off') away = true;
      if (link !== 'on') asking = false;
      refresh();
      for (const { page, handle } of layers) if (page) handle.update(link);
    },
    onAuthLost: () => leave(() => paint('This phone was removed. Choose Connect a phone on the computer.')),
  });
  deck = createDeck(app, {
    press: (keyId, held) => net.act('/api/press', { keyId, held }),
    slide: (keyId, value) => net.act('/api/slide', { keyId, value }),
    cancel: (runId) => net.act('/api/run/cancel', { runId }),
    shown: (what) => net.act('/api/shown', what),
    openApproval,
    openSession,
    openPanel,
    openPage,
    setProfile,
    buzz,
    can,
    now: net.now,
    settle: net.settle,
    retry: net.retry,
    load: (id) => net.get(`/api/run?id=${encodeURIComponent(id)}`),
  });

  // The keys move under the finger.
  addEventListener('orientationchange', letGo);

  const video = document.querySelector('.awake');
  const wake = () => {
    if (!data.hello?.keepAwake) return;
    removeEventListener('pointerup', wake, true);
    startAwake(video).then((ok) => { awake = ok; });
  };
  addEventListener('pointerup', wake, true);

  history.replaceState({ depth: 0 }, '');
  app.hidden = false;
  refresh();
  net.start();
}

store.set('deck.visit', null); // "Go to sessions when needed" is gone

// The look of last time, so that a reload has it from the start.
let stored;
try { stored = JSON.parse(store.get('deck.look')); } catch { /* unreadable: the first look */ }
wear(stored);
const device = await loadDevice();
// The deck appears in its look, but doesn't wait for it for long.
await Promise.race([looks, new Promise((go) => { setTimeout(go, 1500); })]);
if (device) start(device);
