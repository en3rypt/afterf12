// Boot, state and layers.

import { el } from '/s/shared/dom.js';
import { mountApproval } from './approval.js';
import { startAwake } from './awake.js';
import { createDeck } from './deck.js';
import {
  buzz, buzzOn, canBuzz, canFull, goFull, toggleBuzz,
} from './feel.js';
import { createNet } from './net.js';
import {
  isIOS, loadDevice, paint, store, unpaired,
} from './pair.js';
import {
  mountChooser, mountHelp, mountHome, mountOutput, mountProfiles, mountSetup,
} from './panels.js';
import { mountSession } from './session.js';

const app = document.getElementById('app');
const root = document.getElementById('layers');

for (const type of ['contextmenu', 'gesturestart']) {
  document.addEventListener(type, (e) => e.preventDefault());
}

function start(device) {
  const { hostname } = location;
  const data = {
    link: 'off',
    approvals: { items: [] },
    host: hostname.endsWith('.local') ? hostname.slice(0, -6) : 'your computer',
  };
  const layers = [];
  let approval = null; // {layer, first}
  let session = null; // {layer, id}
  let offered = null; // the setup notice's layer, kept once closed
  let known = new Set(); // approval IDs
  let fresh = true; // at start and after being hidden, a waiting approval opens
  let awake = true; // false once the screen could not be kept on
  let deck;
  let net;

  const refresh = () => deck.update(data);
  // The Mac checks every request; this only says how things look.
  const can = (need) => !need || data.hello.device.may.includes(need);

  // Layers: a screen covers everything, a sheet rises from the bottom.
  function openLayer(kind, mountFn) {
    const box = el('div', { class: kind });
    const node = el('div', { class: 'layer' }, box);
    const layer = { node };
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
      app.inert = layers.length > 0;
      layer.node.classList.add('out');
      setTimeout(() => {
        layer.handle.destroy();
        layer.node.remove();
        refresh();
        offer();
      }, 120);
    }
  });

  // The chosen item comes first.
  const ordered = (first) => [...data.approvals.items].sort((a, b) => (b.id === first) - (a.id === first));

  function openApproval(id) {
    if (approval) return;
    approval = { first: id };
    approval.layer = openLayer('screen', (box, close) => mountApproval(box, {
      items: ordered(id), act: net.act, close, now: net.now, buzz,
    }));
  }

  const sessionById = (id) => data.state.sessions.find((s) => s.id === id);

  function openSession(id) {
    session = { id };
    session.layer = openLayer('sheet', (box, close) => mountSession(box, {
      session: sessionById(id), prompts: data.layout.prompts, act: net.act, close, buzz, can,
    }));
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
    store.set('deck.device', null);
    leave(unpaired);
  }

  const panels = {
    profiles: (box, close) => mountProfiles(box, {
      profiles: data.layout.profiles,
      pin: store.get('deck.pin'),
      choose: (id) => {
        setProfile(id);
        close();
      },
      vibration: canBuzz() ? { on: buzzOn, toggle: toggleBuzz } : null,
      fullScreen: canFull() ? () => {
        goFull();
        close();
      } : null,
      home: () => openPanel('home'),
      disconnect,
      note: awake ? '' : 'Set the screen timeout to its longest while using the deck.',
    }),
    chooser: (box, close, { promptId }) => mountChooser(box, {
      sessions: data.state.sessions,
      send: (s) => net.act('/api/session', {
        sessionId: s.id, op: 'prompt', promptId, held: false,
      }),
      close,
    }),
    output: (box, close, {
      name, runId, hold, again,
    }) => mountOutput(box, {
      name, hold, again, close, buzz, load: () => net.get(`/api/run?id=${encodeURIComponent(runId)}`),
    }),
    help: (box, close) => mountHelp(box, { retry: net.retry, close }),
    home: (box) => mountHome(box, { ios: isIOS, device }),
    setup: (box, close, { port }) => mountSetup(box, { port, close }),
  };

  function openPanel(name, args) {
    return openLayer('sheet', (box, close) => panels[name](box, close, args));
  }

  // Shows the notice once for each certificate setup, and ends it with the
  // setup. An approval goes first: the notice waits, or closes and comes back.
  function offer() {
    const port = data.state?.setup;
    const waiting = data.approvals.items.length > 0;
    if (offered && (!port || waiting)) {
      const top = layers.at(-1) === offered;
      offered.close(); // does nothing under another layer; asked again when that closes
      if (top || (!port && !layers.includes(offered))) offered = null;
    } else if (port && !offered && !waiting && !fresh && !layers.length && !document.hidden) {
      offered = openPanel('setup', { port });
    }
  }

  function arrived() {
    const { items } = data.approvals;
    const added = items.some((a) => !known.has(a.id));
    known = new Set(items.map((a) => a.id));
    if (approval) {
      // Without the right the list is empty, which says nothing about the request.
      if (can('approve')) approval.layer.handle.update(ordered(approval.first));
    } else if (fresh && items.length && (!layers.length || layers.at(-1) === offered)
      && !document.hidden) {
      openApproval(items[0].id);
    } else if (added && !document.hidden) buzz('call');
    fresh = false;
    offer();
  }

  function onEvent(name, value) {
    data[name] = value;
    if (name === 'hello') {
      data.host = value.host;
      if (approval && !can('approve')) approval.layer.close();
    }
    refresh();
    if (name === 'approvals') arrived();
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
      data.link = link;
      if (link === 'off') fresh = true;
      refresh();
    },
    onAuthLost: () => leave(() => paint('This phone was removed. Choose Connect a phone on the computer.')),
  });
  deck = createDeck(app, {
    press: (keyId, held) => net.act('/api/press', { keyId, held }),
    cancel: (runId) => net.act('/api/run/cancel', { runId }),
    openApproval,
    openSession,
    openPanel,
    setProfile,
    buzz,
    can,
  });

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

const device = await loadDevice();
if (device) start(device);
