// Boot, state, and the pages that open over the deck.

import { el } from '/s/shared/dom.js';
import { watchForm } from '/s/shared/form.js';
import { attachPress, letGo } from '/s/shared/press.js';
import { createAwake } from './awake.js';
import { createDeck } from './deck.js';
import {
  buzz, canFull, choices, goFull, isFull,
} from './feel.js';
import { createNet } from './net.js';
import {
  loadDevice, openStart, SECURE, store,
} from './pair.js';

const app = document.getElementById('app');
const root = document.getElementById('layers');

for (const type of ['contextmenu', 'gesturestart']) {
  document.addEventListener(type, (e) => e.preventDefault());
}

// "Larger text", before the first drawing.
document.body.toggleAttribute('data-far', choices.far.on());

// The dress of the deck, as attributes. A request wears none: it looks the same in every look.
const LOOKS = ['data-look', 'data-mark', 'data-hold', 'data-light'];
const wearOn = (node) => {
  for (const name of LOOKS) {
    if (document.body.hasAttribute(name)) node.setAttribute(name, document.body.getAttribute(name));
    else node.removeAttribute(name);
  }
};
const PLAIN = location.search === '?plain'; // the first look, whatever is set

// The fixed words of a look that the computer has worked out. Anything else is the first look.
const SHEET = /^[0-9a-f]{16}$/;
const MARKS = ['plain', 'plate'];
const HOLDS = ['ring', 'line', 'key'];

// What a look puts on the page: its attributes, the mark of a made look's file, and whether it needs the file of plain
// marks and drawn holds.
function dressOf(look) {
  const made = look?.theme === 'made' && SHEET.test(look.sheet) && MARKS.includes(look.mark) && HOLDS.includes(look.hold);
  const theme = made ? 'made' : ['graphite', 'mono'].find((word) => word === look?.theme);
  const mark = made ? look.mark : theme === 'mono' && 'plain';
  const hold = made ? look.hold : theme === 'mono' && 'line';
  const drawn = hold === 'line' || hold === 'key';
  return {
    sheet: made ? look.sheet : '',
    extra: mark === 'plain' || drawn,
    light: made && look.light === true,
    attributes: {
      'data-look': theme,
      'data-mark': mark === 'plain' && mark,
      'data-hold': drawn && hold,
      'data-light': made && look.light === true && '',
    },
  };
}

// A stylesheet added to the page, and whether it is there once that is known. One that can't be had is taken out again.
function sheet(href) {
  const link = el('link', { rel: 'stylesheet', href });
  const there = new Promise((settle) => {
    link.addEventListener('load', () => settle(true));
    link.addEventListener('error', () => {
      link.remove();
      settle(false);
    });
  });
  document.head.append(link);
  return { link, there };
}

// Files that are asked for once, and again after one that did not come.
const MONO = { href: '/s/extra/mono.css' }; // plain marks, and a hold drawn as a line or as the whole key
const LIGHT = { href: '/s/extra/light.css' }; // the light version of a request
const files = new Map(); // by address
function once({ href }) {
  let file = files.get(href);
  if (!file) {
    file = sheet(href);
    files.set(href, file);
    file.there.then((there) => there || files.delete(href));
  }
  return file.there;
}

const tint = () => {
  document.querySelector('meta[name="theme-color"]').content = getComputedStyle(document.body)
    .getPropertyValue('--ground').trim();
};
function dress(attributes) {
  const { body } = document;
  for (const [name, value] of Object.entries(attributes)) {
    if (typeof value === 'string') body.setAttribute(name, value);
    else body.removeAttribute(name);
  }
  for (const node of document.querySelectorAll('.layer')) if (!node.hasAttribute('data-plain')) wearOn(node);
  tint();
}

let made = null; // {mark, link, there}: the file of the made look that is on the page
let asked = null; // and the one of the look asked for last
let latest; // that look

// Puts the look on, once its files are there. A made look whose file does not come leaves the old one. The promise
// settles when it is done.
function wear(look) {
  const next = dressOf(PLAIN ? null : look);
  latest = next;
  // A file that is still on its way and is wanted no more is dropped. The one on the page stays until the next is there.
  if (asked && asked !== made && asked.mark !== next.sheet) asked.link.remove();
  asked = [made, asked].find((file) => file && file.mark === next.sheet)
    ?? (next.sheet ? { mark: next.sheet, ...sheet(`/style.css?${next.sheet}`) } : null);
  const wanted = asked;
  if (next.light) once(LIGHT); // ahead of the first request
  if (!PLAIN) {
    const plain = Object.values(next.attributes).every((value) => typeof value !== 'string');
    store.set('deck.look', plain ? null : JSON.stringify(look));
  }
  return Promise.all([wanted?.there ?? true, next.extra && once(MONO)]).then(([there]) => {
    if (latest !== next) return;
    if (!there) {
      asked = made;
      return;
    }
    if (made !== wanted) made?.link.remove();
    made = wanted;
    dress(next.attributes);
  });
}

// The pages that open over the deck: each is the file of its name in web/extra, with mount(box, tools, args). The word is
// what the way back of a page above it says. plain: it wears no look (a request).
const PAGES = {
  request: { word: 'Request', plain: true },
  waiting: { word: 'Needs you' },
  session: { word: 'Session' },
  talk: { word: 'Conversation' },
  prompts: { word: 'Send a prompt' },
  choose: { word: 'Send a prompt' },
  starts: { word: 'New session' },
  why: { word: 'Output' },
  settings: { word: 'Settings' },
  profiles: { word: 'Profiles' },
  phone: { word: 'Alerts' },
  notify: { word: 'Notifications' },
  home: { word: 'Home screen' },
  check: { word: 'Help' },
};

const REST_AFTER = 20000; // ms after the start at which the idle clock is loaded

function start(device) {
  const { hostname } = location;
  const data = {
    link: 'off',
    approvals: { items: [] }, // until the computer has sent its list of requests
    host: hostname.endsWith('.local') ? hostname.slice(0, -6) : 'your computer',
    refused: '', // why the computer refuses the phone, by its word
    old: false, // the page is of an earlier version of the program
    welcome: null, // the step of the first minute
  };
  const layers = []; // the pages over the deck, the lowest first
  const entries = []; // the history entries made here: {layer}, or {layer, onBack} for a step inside that page
  const later = []; // what waits until the history has gone back
  let going = false; // it is on its way back
  let scrub = false; // a page that put the pairing into the address is gone: its entry of the history must go too
  let known = new Set(); // approval IDs
  let warmed = false; // the pages' files have been asked for
  let deck = null;
  let net;
  let tools; // what every page is given
  let alerts = null;
  let asking = false;
  let away = false;
  let rest = null; // the idle clock
  let restDue = false;
  let welcome = null;
  let gone = false; // the phone has left

  // The Mac checks every request; this only says how things look.
  const can = (need) => !need || !!data.hello?.device.may.includes(need);

  function refresh() {
    data.news = alerts?.line() ?? null;
    data.welcome = (data.layout && data.state && welcome?.view()) || null;
    deck.update(data);
  }

  // Every open page is told what changed; it reads data() itself.
  function tell(what) {
    for (const { handle } of layers) handle?.update?.(what);
    rest?.update();
  }

  // The form of the window is written on the page and on every layer.
  const dressForm = watchForm(() => {
    letGo();
    deck?.fit();
  });

  // ---- The pages over the deck ----

  // Only the page on top takes the keyboard, the screen reader and the finger.
  function cover() {
    app.inert = layers.length > 0;
    layers.forEach(({ node }, i) => { node.inert = i < layers.length - 1; });
  }

  // Goes n entries of the history back. The layers follow when the browser has done it.
  function goBack(n) {
    going = true;
    history.go(-n);
  }

  // Closes a page, its steps and what lies above it.
  function closeLayer(layer) {
    if (going) {
      later.push(() => closeLayer(layer));
      return;
    }
    const at = entries.findIndex((entry) => entry.layer === layer);
    if (at < 0) return;
    for (const one of layers.slice(layers.indexOf(layer))) one.closing = true;
    goBack(entries.length - at);
  }

  // Without the right to read, the conversation closes: at once, or when it is on top again.
  function shut() {
    const top = layers.at(-1);
    if (top?.name === 'talk' && data.hello && !can('read')) closeLayer(top);
  }

  // The idle clock closes what need not stay: every page above the highest one that says it keeps.
  function closePages() {
    const first = layers[layers.findLastIndex(({ handle }) => handle?.keep?.()) + 1];
    if (first) closeLayer(first);
  }

  addEventListener('popstate', () => {
    // A new code of a picture came to this tab: the page is about to be loaded anew (pair.js).
    if (location.hash.startsWith('#p=')) return;
    going = false;
    const depth = history.state?.depth ?? 0;
    // The browser's "Forward", to a page that is closed: there is nothing there to show.
    if (depth > entries.length) {
      goBack(depth - entries.length);
      return;
    }
    while (entries.length > depth) {
      const { layer, onBack } = entries.pop();
      if (onBack) {
        if (!layer.closing) onBack();
        continue;
      }
      layers.splice(layers.indexOf(layer), 1);
      layer.closing = true;
      layer.gone = true;
      scrub ||= layer.secret;
      cover();
      if (layer.had?.isConnected) layer.had.focus();
      // What lay under the layer has not been under a finger.
      deck.hush();
      layer.node.classList.add('out');
      setTimeout(() => {
        layer.handle?.destroy();
        layer.node.remove();
        refresh();
        // What is on top again may show something that the page above it changed.
        layers.at(-1)?.handle?.update?.('state');
      }, 120);
    }
    // "Add to the home screen" on an iPhone wrote the pairing into the address of its entry, which now lies ahead. A new
    // entry drops all that lies ahead; going back from it leaves nothing that "Forward" could bring.
    if (scrub) {
      scrub = false;
      // One deeper than the page counts, so that a "Forward" to it goes back by itself.
      history.pushState({ depth: entries.length + 1 }, '', location.pathname + location.search);
      goBack(1);
    }
    shut();
    if (!going) later.splice(0).forEach((run) => run());
  });

  // What stands in a page whose file is on its way, or didn't come. Its rules are in app.css: no other file may be there.
  function fallback(layer, box, title, text, again) {
    const button = (label, onTap) => {
      const node = el('button', { type: 'button' }, label);
      attachPress(node, { onTap });
      return node;
    };
    box.replaceChildren(el('div', { class: 'fallback', role: 'status' },
      el('h1', { tabindex: '-1' }, title),
      text && el('p', {}, text),
      el('div', {}, button('Back', () => closeLayer(layer)), again && button('Try again', again))));
  }

  // Puts the reader on the title of the page on top.
  const focusTitle = (layer, box) => {
    if (layers.at(-1) === layer) box.querySelector('h1, [tabindex="-1"]')?.focus();
  };

  // Loads the page's file and mounts it in box.
  function fill(layer, box, ready) {
    const slow = setTimeout(() => fallback(layer, box, 'Loading'), 400);
    Promise.all([import(`/s/extra/${layer.name}.js`), ready]).then(async ([module]) => {
      await module.ready; // its own styles, if it has some
      clearTimeout(slow);
      if (layer.gone) return;
      box.replaceChildren();
      const clean = !location.hash;
      layer.handle = module.mount(box, layer.tools, layer.args);
      // Only "Add to the home screen" writes into the address, and only a pairing.
      layer.secret = clean && !!location.hash;
      focusTitle(layer, box);
    }, () => {
      clearTimeout(slow);
      if (layer.gone) return;
      fallback(layer, box, "This page didn't load", 'The connection may have dropped.', () => {
        box.replaceChildren();
        fill(layer, box, ready);
      });
      focusTitle(layer, box);
    });
  }

  function openPage(name, args = {}) {
    if (going) {
      later.push(() => openPage(name, args));
      return;
    }
    const under = layers.at(-1);
    if (under?.name === name && under.args.id === args.id) return;
    const { plain } = PAGES[name];
    const box = el('div', { class: 'full' });
    const node = el('div', { class: 'layer dk whole', 'data-name': name, 'data-plain': !!plain }, box);
    let ready;
    if (!plain) wearOn(node);
    // A request wears no look. Under a light one it is light too, if the file for that can be had; else it is dark.
    else if (document.body.hasAttribute('data-light')) {
      ready = once(LIGHT).then((there) => there && node.setAttribute('data-fixed', 'light'));
    }
    dressForm(node);
    node.toggleAttribute('data-far', choices.far.on());
    const layer = {
      name, args, node, had: document.activeElement,
    };
    // Each page has its own ways to close and to go back.
    layer.tools = {
      ...tools,
      backWord: under ? PAGES[under.name].word : deck.page(),
      close: () => closeLayer(layer),
      step: function step(onBack) {
        if (layer.closing) return;
        if (going) later.push(() => step(onBack));
        else history.pushState({ depth: entries.push({ layer, onBack }) }, '');
      },
      back: () => {
        if (layers.at(-1) === layer && !layer.closing && !going) goBack(1);
      },
    };
    history.pushState({ depth: entries.push({ layer }) }, '');
    layers.push(layer);
    root.append(node);
    cover();
    fill(layer, box, ready);
  }

  const openSession = (id) => openPage('session', { id });

  // A request's page that is open turns to this one, and what lies above it closes.
  function openApproval(id) {
    const open = layers.find(({ name, closing }) => name === 'request' && !closing);
    if (!open) {
      openPage('request', { id });
      return;
    }
    open.args.id = id;
    open.handle?.show(id);
    const above = layers[layers.indexOf(open) + 1];
    if (above) closeLayer(above);
  }

  // ---- What the pages and the card ask for ----

  function setProfile(id) {
    store.set('deck.pin', id);
    refresh();
  }

  // "Larger text", on the deck and on every page. The deck fits its names again by itself.
  function larger(on) {
    if (choices.far.on() !== on) choices.far.toggle();
    for (const node of document.querySelectorAll('.dk')) node.toggleAttribute('data-far', on);
  }

  function leave(how) {
    if (gone) return;
    gone = true;
    rest?.destroy();
    welcome?.destroy();
    rest = null;
    welcome = null;
    const back = entries.length;
    for (const layer of layers.splice(0)) {
      scrub ||= layer.secret;
      layer.gone = true;
      layer.handle?.destroy();
      layer.node.remove();
    }
    entries.length = 0;
    later.length = 0;
    // The entry with the pairing in its address may lie behind: the history goes back past it.
    if (scrub && !going) goBack(back);
    app.hidden = true;
    openStart(how);
  }

  async function disconnect() {
    await net.act('/api/unpair', {});
    net.stop();
    if (store.get('deck.push')) import('/s/extra/push.js').then((push) => push.forget()).catch(() => {});
    store.set('deck.device', null);
    leave('left');
  }

  // Notifications on a locked phone: brings phone and computer together where
  // this phone has them on.
  const agree = () => SECURE && store.get('deck.push') && import('/s/extra/push.js')
    .then((push) => push.agree({ hello: data.hello, act: net.act, done: choices.done.on() }), () => {});

  // ---- What comes by itself ----

  // Fetches ahead only what must be there when the connection is gone or slow. Every other page is loaded when it is
  // opened.
  function warm() {
    if (warmed) return;
    warmed = true;
    const ahead = (file) => import(`/s/extra/${file}.js`).catch(() => {});
    // A request waits for a short while only. "Not sure" is opened when the connection has just failed, and "What to
    // check" when the computer can't be reached: then neither could be had any more.
    ['frame', 'why', 'request', 'check'].forEach(ahead);
  }

  function arrived() {
    const { items } = data.approvals;
    const added = items.some((a) => !known.has(a.id));
    known = new Set(items.map((a) => a.id));
    // A request opens by a touch only. The page of a request shows its own news.
    if (added && !document.hidden && !layers.some(({ name }) => name === 'request')) (alerts?.signal ?? buzz)('call');
  }

  // The alerts come once the deck is up; without them only new approvals buzz.
  function bringAlerts() {
    if (alerts || asking) return;
    asking = true;
    import('/s/extra/alerts.js').then(({ createAlerts }) => {
      alerts = createAlerts({
        can,
        deck,
        openSession,
        isOpen: (id) => layers.some(({ name, args }) => name === 'session' && args.id === id),
        changed: refresh,
      });
      alerts.update(data.state.sessions, true);
    }, () => {});
  }

  function bringRest() {
    if (rest || gone) return;
    import('/s/extra/rest.js').then(({ createRest }) => {
      if (rest || gone) return;
      rest = createRest(tools);
      rest.update();
    }, () => {}); // asked for again with the next hello
  }

  // The first minute, after a pairing.
  function bringWelcome() {
    let paired = null;
    try { paired = sessionStorage.getItem('deck.new'); } catch { /* storage is blocked: no first minute */ }
    if (!paired) return;
    import('/s/extra/welcome.js').then(({ createWelcome }) => {
      if (gone) return;
      welcome = createWelcome({ tools });
      refresh();
    }, () => {});
  }

  function onEvent(name, value) {
    data[name] = value;
    if (name === 'layout') {
      data.stream = net.stream(); // which connection this layout came over
      data.fresh = false;
      // Another look can change how wide a name is: they are fitted once it is on.
      wear(value.look).then(() => deck.fit());
      warm();
    }
    if (name === 'hello') {
      // After a loss the deck on screen is of before, until its layout comes.
      data.fresh = !!data.layout;
      data.host = value.host;
      data.old = !!value.page && value.page !== document.documentElement.dataset.page;
      shut();
      agree();
      if (restDue) bringRest();
    }
    if (name === 'state') {
      alerts?.update(value.sessions, away);
      away = false;
      bringAlerts();
    }
    refresh();
    if (name === 'approvals') arrived();
    tell(name);
  }

  net = createNet({
    device,
    onEvent,
    onLink: (link) => {
      const was = data.link;
      data.link = link;
      if (link === 'on') delete data.lostAt;
      // The loss began a second before it counts as one. A refusal counts at once.
      if (link === 'trying') data.lostAt ??= Date.now() - 1000;
      if (link === 'lost') data.lostAt ??= Date.now();
      // A hold must not end in a press that can't be sent.
      if (was === 'on') letGo();
      if (link === 'off') away = true;
      if (link !== 'on') asking = false;
      refresh();
      tell('link');
    },
    onRefused: (cause) => {
      data.refused = cause;
      refresh();
      tell('link');
    },
    onAuthLost: () => leave('removed'),
  });
  deck = createDeck(app, {
    press: (keyId, held) => net.act('/api/press', { keyId, held }),
    slide: (keyId, value) => net.act('/api/slide', { keyId, value }),
    cancel: (runId) => net.act('/api/run/cancel', { runId }),
    shown: (what) => net.act('/api/shown', what),
    openApproval,
    openSession,
    openPage,
    setProfile,
    buzz,
    can,
    refresh,
    // A tap on a key that did something, which the first minute waits for.
    onPressed: (keyId) => {
      if (!welcome) return;
      welcome.pressed(keyId);
      refresh();
    },
    now: net.now,
    settle: net.settle,
    retry: net.retry,
  });

  // The keys move under the finger.
  addEventListener('orientationchange', letGo);

  // The screen stays on from the first tap, if the computer asks for that.
  const keeper = createAwake(document.querySelector('.awake'));
  const wake = () => {
    if (!data.hello?.keepAwake) return;
    removeEventListener('pointerup', wake, true);
    keeper.start();
  };
  const wakeAtTouch = () => addEventListener('pointerup', wake, true);
  wakeAtTouch();

  tools = {
    data: () => data,
    act: net.act,
    get: net.get,
    settle: net.settle,
    retry: net.retry,
    now: net.now,
    clock: (ms) => deck.clock(ms),
    buzz,
    can,
    choices,
    play: (kind) => alerts?.play(kind),
    open: openPage,
    openApproval,
    pin: setProfile,
    disconnect,
    goFull,
    isFull,
    canFull,
    device,
    run: (key) => deck.run(key),
    press: (key, held) => deck.press(key, held),
    larger,
    awake: {
      // false: this phone does not let its screen be kept on.
      get ok() { return keeper.ok; },
      start: wake,
      stop: () => {
        keeper.stop();
        wakeAtTouch();
      },
    },
    closePages,
    hushDeck: () => deck.hush(),
    seen: (name, value) => deck.seen(name, value),
  };

  history.replaceState({ depth: 0 }, '');
  app.hidden = false;
  refresh();
  bringWelcome();
  setTimeout(() => {
    restDue = true;
    bringRest();
  }, REST_AFTER);
  net.start();
}

// The look of last time, so that a reload has it from the start.
let stored;
try { stored = JSON.parse(store.get('deck.look')); } catch { /* unreadable: the first look */ }
const dressed = wear(stored);
const device = await loadDevice();
// The deck appears in its look, but doesn't wait for it for long.
await Promise.race([dressed, new Promise((go) => { setTimeout(go, 1500); })]);
if (device) start(device);
