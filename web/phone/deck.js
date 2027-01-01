// The grid: strip, pager, page marks and keys.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { symbol } from '/s/shared/symbols.js';
import { canFull, goFull, isFull } from './feel.js';
import { isIOS, store } from './pair.js';

// iPhones have no full screen API; there the home screen icon does it.
const needsHome = () => isIOS && !navigator.standalone && !canFull();

// status: fill, lamp, word on the key, words read aloud
const SESSION = {
  approval: ['call', 'none', 'Approve?', 'needs approval'],
  question: ['call', 'none', 'Question', 'has a question'],
  waiting: ['normal', 'call', 'At computer', 'at computer'],
  busy: ['normal', 'busy', 'Working', 'working'],
  done: ['normal', 'ok', 'Done', 'done'],
  failed: ['normal', 'bad', 'Error', 'error'],
  idle: ['normal', 'none', 'Idle', 'idle'],
};

function attr(node, name, value) {
  if (value === null) node.removeAttribute(name);
  else if (node.getAttribute(name) !== value) node.setAttribute(name, value);
}

function text(node, value) {
  if (node.textContent !== value) node.textContent = value;
}

const area = (slot, columns, { w = 1, h = 1 } = {}) => `${Math.floor(slot / columns) + 1} / ${(slot % columns) + 1} / span ${h} / span ${w}`;

// The cells that no key covers and that are not the card's, two by two at the top left.
function free(keys, at, columns, rows) {
  const square = [0, 1, columns, columns + 1];
  const taken = new Set([...square, ...keys.flatMap((k) => square
    .filter((_, i) => i % 2 < k.w && i >> 1 < k.h).map((d) => k[at] + d))]);
  return Array.from({ length: columns * rows }, (_, i) => i).filter((i) => !taken.has(i));
}

const isLive = (key) => /^(slider|widget)\./.test(key?.kind);
const needsWidgets = (key) => key.w > 1 || key.h > 1 || isLive(key);

function draw(art) {
  if (art.app) return el('img', { src: art.app, alt: '', draggable: 'false' });
  if (art.symbol) return symbol(art.symbol);
  return el('b', { class: art.count ? 'count' : null }, art.count ?? art.text);
}

export function createDeck(root, {
  press, slide, cancel, openApproval, openSession, openPanel, setProfile, buzz, can, now, shown,
}) {
  const $ = (selector) => root.querySelector(selector);
  const strip = $('.strip');
  const main = $('.strip-main');
  const side = $('.strip-side');
  const pager = $('.pager');
  const dots = [$('.strip-marks'), $('.marks')];
  const overrides = new Map(); // key ID → {lamp, label, timer}
  const seen = new Map(); // macro ID → run ID and status
  let data = { link: 'off' };
  let profile = null; // the one on screen
  let built = ''; // what the DOM was made from
  let pages = []; // {id, n, keys, sessions}
  let keys = []; // {node, key} or, for a session slot, {node, slot}
  let index = 0;
  let width = 0;
  let held = false; // a finger or the mouse button is down
  let touched = -Infinity;
  let deaf = 0;
  let primed = false;
  let widgets = null; // the module, once it is there
  let asked = false;
  let told; // what the computer was last told
  let over; // and over which connection
  let wait; // runs while nothing may be told
  const tools = {
    press, slide, openApproval, openSession, showPage, buzz, now,
    sessionsPage: () => pages.find((p) => p.sessions)?.id,
    deaf: () => performance.now() < deaf,
  };

  const items = () => data.approvals?.items ?? [];
  const sessionAt = (slot) => data.state.sessions.find((s) => s.slot === slot);
  const runOf = (key) => (key.kind === 'macro'
    ? data.state.runs.find((r) => r.macroId === key.ref) : undefined);

  function setOver(id, over, ms) {
    clearTimeout(overrides.get(id)?.timer);
    if (over) {
      overrides.set(id, over);
      if (ms) over.timer = setTimeout(() => setOver(id), ms);
    } else {
      overrides.delete(id);
    }
    for (const record of keys) if (record.key?.id === id) patch(record);
  }

  async function request(key, call, done) {
    const slow = setTimeout(() => setOver(key.id, { lamp: 'dim' }), 150);
    try {
      done(await call());
    } catch (error) {
      setOver(key.id, { lamp: 'bad', label: error.message }, 3000);
      buzz('fail');
    } finally {
      clearTimeout(slow);
    }
  }

  const send = (key, hold) => request(key, () => press(key.id, hold), ({ status }) => {
    if (status === 'ok') setOver(key.id, { lamp: 'ok' }, 600);
    else if (status === 'busy') setOver(key.id, { label: 'Hold to stop' }, 1200);
    else setOver(key.id);
  });

  // A hold stops a running macro and otherwise runs the key.
  function toggle(key, hold) {
    const run = runOf(key);
    if (run?.status === 'running') request(key, () => cancel(run.id), () => setOver(key.id));
    else send(key, hold);
  }

  // A tap on a failed macro opens its output; on a running one it gives a hint.
  function tapRun(key) {
    const run = runOf(key);
    if (run?.status === 'failed') {
      openPanel('output', {
        name: key.label, runId: run.id, hold: key.hold, again: () => send(key, key.hold),
      });
    } else if (run?.status === 'running') {
      setOver(key.id, { label: 'Hold to stop' }, 1200);
    } else {
      return false;
    }
    return true;
  }

  function bringWidgets() {
    if (widgets || asked) return;
    asked = true;
    import('/s/extra/widgets.js').then(async (module) => {
      await module.ready;
      widgets = module;
      update(data);
    }, () => {}); // asked for again after the next loss of the connection
  }

  function handlers({ key, slot }) {
    if (!key) {
      return {
        onTap: () => {
          const session = sessionAt(slot);
          if (!session) return;
          const waiting = items().find((a) => a.sessionId === session.id);
          if (waiting) openApproval(waiting.id);
          else openSession(session.id);
        },
      };
    }
    if (isLive(key)) return {};
    switch (key.kind) {
      case 'page': return { onTap: () => showPage(key.ref) };
      case 'profile': return { onTap: () => setProfile(key.ref) };
      case 'claude.approvals': return { onTap: () => items()[0] && openApproval(items()[0].id) };
      case 'claude.prompt': return { onTap: () => openPanel('chooser', { promptId: key.ref }) };
    }
    if (key.hold) {
      return {
        onHold: () => {
          buzz('hold');
          toggle(key, true);
        },
        onEarly: () => tapRun(key) || setOver(key.id, { label: 'Hold to run' }, 1200),
      };
    }
    if (key.kind === 'macro') {
      return { onTap: () => tapRun(key) || send(key, false), onHold: () => toggle(key, false) };
    }
    return { onTap: () => send(key, false) };
  }

  const sizes = new ResizeObserver((entries) => {
    for (const { target } of entries) {
      target.toggleAttribute('data-compact', target.offsetHeight < 76);
    }
  });

  function makeKey(record) {
    const session = record.slot !== undefined;
    const parts = session ? ['lamp', 'fill', 'name', 'word', 'project'] : ['lamp', 'fill', 'art', 'label'];
    const node = el('button', {
      class: 'key', type: 'button', 'data-id': record.key?.id, 'data-w': record.key?.w, 'data-h': record.key?.h,
    }, parts.map((part) => el('span', { class: part })));
    sizes.observe(node);
    if (!session && !record.key) {
      // An empty slot
      node.dataset.fill = 'well';
      node.dataset.lamp = 'none';
      node.disabled = true;
      node.setAttribute('aria-hidden', 'true');
      return node;
    }
    record.node = node;
    keys.push(record);
    if (widgets && isLive(record.key)) {
      record.live = widgets.mountLive(node, record.key, tools);
      return node;
    }
    const enabled = () => data.link === 'on' && node.dataset.fill !== 'well' && performance.now() >= deaf;
    node.addEventListener('pointerdown', (e) => {
      if (e.button === 0 && enabled()) buzz('down');
    });
    attachPress(node, { ...handlers(record), enabled });
    return node;
  }

  // What the state says about a key, before local overrides.
  function look(key) {
    const { state } = data;
    const view = {
      fill: 'normal', lamp: 'none', label: key.label, art: key.icon,
      words: '', holdable: key.hold, steps: 0, done: 0,
    };
    const set = (change) => Object.assign(view, change);
    if (key.kind === 'app') {
      if (key.ref === state.front) set({ lamp: 'full', words: 'in front' });
      else if (state.running.includes(key.ref)) set({ lamp: 'short', words: 'running' });
    } else if (key.ref === 'mic.mute' && !state.audio.hasMic) {
      set({ fill: 'well', words: 'unavailable' });
    } else if (key.ref === 'mic.mute' && state.audio.micMuted) {
      set({ fill: 'on', art: { symbol: 'mic-off' }, words: 'muted' });
    } else if (key.ref === 'volume.mute' && state.audio.muted) {
      set({ fill: 'on', words: 'muted' });
    } else if (key.kind === 'macro') {
      const run = runOf(key);
      if (run?.status === 'running') {
        set({
          lamp: 'busy', steps: run.steps, done: run.step - 1, label: run.label || key.label,
          words: `step ${run.step} of ${run.steps}`, holdable: true,
        });
      } else if (run?.status === 'ok') {
        set({ lamp: 'ok', words: 'done' });
      } else if (run?.status === 'failed') {
        set({ lamp: 'bad', words: 'failed' });
      }
    } else if (key.kind === 'claude.approvals') {
      const n = items().length;
      if (n) set({ fill: 'call', art: { count: n }, label: 'Approvals', words: `${n} waiting` });
      else set({ label: 'Approvals', words: 'nothing waiting' });
    }
    // Without the right the list of approvals is empty, so its count says nothing.
    // Switched off is the same surface; the right comes first, as on the Mac. A
    // macro that still runs stays as it is, so that it can be stopped.
    const off = key.off && view.lamp !== 'busy' && 'unavailable';
    const why = can(key.need) ? off : 'not allowed';
    if (why) set({ fill: 'well', holdable: false, words: view.words && key.kind !== 'claude.approvals' ? `${view.words}, ${why}` : why });
    return view;
  }

  function patch(record) {
    const { node, key, slot } = record;
    if (record.live) {
      record.live.update(data, can(key.need));
      return;
    }
    const [lampNode, , art, label] = node.children;
    if (!key) {
      const session = sessionAt(slot);
      const [fill, lamp, word, words] = session
        ? SESSION[session.status] ?? SESSION.idle : ['well', 'none', '', ''];
      const [, , name, status, project] = node.children;
      node.disabled = !session;
      attr(node, 'data-id', session?.id ?? null);
      attr(node, 'data-fill', fill);
      attr(node, 'data-lamp', lamp);
      const note = session?.note ? `, ${session.note}` : '';
      attr(node, 'aria-label', session ? `${session.name}, ${words}${note}` : null);
      attr(node, 'aria-hidden', session ? null : 'true');
      text(name, session?.name ?? '');
      text(status, word);
      attr(project, 'data-bad', session?.note ? '' : null);
      text(project, session?.note ?? session?.project ?? '');
      return;
    }
    const view = look(key);
    // "Needs you" always wins over a local override.
    const over = view.fill === 'call' ? undefined : overrides.get(key.id);
    const lamp = over?.lamp ?? view.lamp;
    // The label of a key that runs or waits for an answer is not its name.
    const base = key.kind === 'claude.approvals' ? view.label : key.label;
    const words = over?.label ?? view.words;
    node.disabled = view.fill === 'well';
    attr(node, 'data-fill', view.fill);
    attr(node, 'data-lamp', lamp);
    attr(node, 'data-holdable', view.holdable ? '' : null);
    // Why nothing happened: such a text has the key for itself.
    attr(node, 'data-note', over?.label && lamp === 'bad' ? '' : null);
    attr(node, 'aria-label', words ? `${base}, ${words}` : base);
    const steps = lamp === 'busy' ? view.steps : 0;
    if (lampNode.children.length !== steps) {
      lampNode.replaceChildren(...Array.from({ length: steps }, () => el('i')));
    }
    [...lampNode.children].forEach((bar, i) => attr(bar, 'data-on', i < view.done ? '' : null));
    const mark = JSON.stringify(view.art);
    if (art.dataset.art !== mark) {
      art.dataset.art = mark;
      art.replaceChildren(draw(view.art));
    }
    text(label, over?.label ?? view.label);
  }

  function choose() {
    const { layout, state } = data;
    const pin = store.get('deck.pin');
    return layout.profiles.find((p) => p.id === pin)
      || (layout.followApp && layout.profiles.find((p) => p.apps.includes(state.front)))
      || layout.profiles[0];
  }

  function rebuild() {
    const { layout, state } = data;
    let want = choose();
    // A change of profile waits for the finger to lift and the layers to close.
    const current = layout.profiles.find((p) => p.id === profile?.id);
    if (current && (held || document.getElementById('layers').childElementCount)) want = current;
    const count = state.sessions.length
      ? Math.max(1, Math.ceil((Math.max(...state.sessions.map((s) => s.slot)) + 1) / 24)) : 0;
    const mark = `${want.id} ${layout.rev} ${count} ${!!widgets}`;
    if (mark === built || (held && built)) return;
    const before = profile?.id === want.id ? pages[index] : null;
    built = mark;
    profile = want;
    sizes.disconnect();
    for (const { live } of keys) live?.destroy();
    keys = [];
    pages = want.pages.flatMap((page) => (page.kind === 'sessions'
      ? Array.from({ length: count || 1 }, (_, n) => ({ id: page.id, n, sessions: true }))
      : [{ id: page.id, n: 0, keys: page.keys, rows: page.rows }]));
    pager.replaceChildren(...pages.map((page) => {
      const section = el('section', { class: 'page', 'data-page': page.id, 'data-sessions': page.sessions });
      if (page.sessions && !count) {
        section.append(el('p', { class: 'empty' }));
        return section;
      }
      if (page.sessions) {
        for (let i = 0; i < 24; i++) section.append(makeKey({ slot: page.n * 24 + i }));
        return section;
      }
      // Upright and sideways are both set here, so that turning needs no script.
      // The card's place, at the top left, stays empty.
      const place = (node, up, side, key) => {
        node.style.setProperty('--up', area(up, 3, key));
        if (side === undefined) node.dataset.up = '';
        else node.style.setProperty('--side', area(side, 6, key));
        return node;
      };
      section.style.setProperty('--rows', page.rows);
      const sides = free(page.keys, 'slot', 6, 3);
      section.append(
        ...page.keys.map((key) => place(makeKey({ key }), key.up, key.slot, key)),
        // With more than 6 rows, upright has more free places than sideways.
        ...free(page.keys, 'up', 3, page.rows).map((up, i) => place(makeKey({}), up, sides[i])),
      );
      return section;
    }));
    for (const row of dots) row.replaceChildren(...pages.map(() => el('i')));
    const id = before?.id ?? store.get(`deck.page.${want.id}`);
    const exact = pages.findIndex((p) => p.id === id && p.n === (before?.n ?? 0));
    go(Math.max(exact < 0 ? pages.findIndex((p) => p.id === id) : exact, 0));
  }

  function mark() {
    for (const row of dots) {
      [...row.children].forEach((bar, i) => attr(bar, 'data-on', i === index ? '' : null));
    }
  }

  function go(i) {
    index = i;
    width = pager.clientWidth;
    pager.scrollLeft = i * width;
    mark();
  }

  const remember = () => store.set(`deck.page.${profile.id}`, pages[index].id);

  function showPage(id) {
    const i = pages.findIndex((p) => p.id === id);
    if (i < 0) return;
    go(i);
    remember();
  }

  // For changes of the page that no finger asked for.
  const nameOf = (page) => `${profile.id} ${page.id} ${page.n}`;
  const spot = () => (profile ? nameOf(pages[index]) : '');
  const calm = (ms) => !held && !document.getElementById('layers').childElementCount
    && performance.now() - touched >= ms;
  function sessionsSpot(slot) {
    const page = pages.find((p) => p.sessions && p.n === Math.floor(slot / 24));
    return page ? nameOf(page) : '';
  }
  function goTo(want) {
    const i = pages.findIndex((p) => nameOf(p) === want);
    if (i < 0) return false;
    go(i); // not remembered: a reload opens the page the user chose
    deaf = performance.now() + 400;
    return true;
  }

  // A macro that has just failed shows the reason on its key for a while.
  function watchRuns() {
    for (const run of data.state.runs) {
      const now = `${run.id} ${run.status}`;
      if (primed && run.status === 'failed' && seen.get(run.macroId) !== now) {
        for (const page of data.layout.profiles.flatMap((p) => p.pages)) {
          for (const key of page.keys) {
            if (key.kind === 'macro' && key.ref === run.macroId) {
              setOver(key.id, { label: run.error || undefined }, 3000);
            }
          }
        }
      }
      seen.set(run.macroId, now);
    }
    primed = true;
  }

  function paintStrip() {
    const n = items().length;
    const alert = n > 0 && data.link === 'on';
    attr(strip, 'data-mode', alert ? 'alert' : 'normal');
    main.hidden = !alert && !profile;
    text(main.firstChild, alert ? `${n} waiting for you` : profile?.name ?? '');
    let label = '';
    if (alert) label = profile?.name ?? '';
    else if (data.link === 'trying') label = 'Reconnecting';
    else if (data.link === 'lost') label = `Can't reach ${data.host}`;
    else if (data.news) label = data.news.text;
    else if ((canFull() && !isFull()) || needsHome()) label = 'Full screen';
    side.hidden = !label;
    text(side.firstChild, label);
    let tone = null;
    if (!alert && data.link === 'lost') tone = 'bad';
    else if (!alert && data.news && label === data.news.text) tone = data.news.tone;
    attr(side, 'data-tone', tone);
  }

  // Tells the editor's help what is on the screen, once in 2 s at most.
  function tell() {
    if (wait || document.hidden || root.hidden || data.link !== 'on' || !profile) return;
    const pin = store.get('deck.pin');
    const pinned = pin === profile.id;
    // A profile just chosen is told once it is on the screen.
    if (!pinned && data.layout.profiles.some((p) => p.id === pin)) return;
    const say = `${profile.id} ${pinned}`;
    // With each new connection the computer has forgotten.
    if (say === told && data.stream === over) return;
    told = say;
    over = data.stream;
    wait = setTimeout(() => {
      wait = 0;
      tell();
    }, 2000);
    shown({ profile: profile.id, pinned }).catch(() => {});
  }

  function update(next) {
    data = next;
    root.dataset.link = data.link;
    if (data.link !== 'on') asked = false;
    if (data.layout && data.state) {
      watchRuns();
      rebuild();
      if (data.link === 'on' && profile.pages.some((p) => p.keys.some(needsWidgets))) bringWidgets();
      keys.forEach(patch);
      const { claude } = data.state;
      const empty = !claude.installed && claude.roster !== 'ok'
        ? 'Connect Claude or Codex in the editor on your computer.' : 'No sessions';
      for (const node of pager.querySelectorAll('.empty')) text(node, empty);
    }
    paintStrip();
    tell();
  }

  main.append(el('span'), symbol('next', 16));
  side.append(el('span', { 'aria-live': 'polite' }));
  attachPress(main, {
    onTap: () => (strip.dataset.mode === 'alert'
      ? openApproval(items()[0].id) : openPanel('profiles')),
  });
  attachPress(side, {
    onTap: () => {
      if (strip.dataset.mode === 'alert') openPanel('profiles');
      else if (data.link === 'lost') openPanel('help');
      else if (data.link === 'trying') return;
      else if (data.news) data.news.open();
      else if (canFull()) goFull();
      else openPanel('home');
    },
  });
  document.addEventListener('fullscreenchange', paintStrip);

  pager.addEventListener('scroll', () => {
    const i = Math.round(pager.scrollLeft / width);
    if (width !== pager.clientWidth || i === index || !pages[i]) return;
    index = i;
    remember();
    mark();
  }, { passive: true });
  new ResizeObserver(() => go(index)).observe(pager);

  const release = () => {
    held = false;
    touched = performance.now();
    setTimeout(() => update(data));
  };
  const watch = (type, fn) => addEventListener(type, fn, { capture: true, passive: true });
  // Touches are followed to the end, because a swipe cancels the pointer early.
  watch('touchstart', () => { held = true; });
  for (const type of ['touchend', 'touchcancel']) {
    watch(type, (e) => e.touches.length || release());
  }
  watch('pointerdown', (e) => { if (e.pointerType !== 'touch') held = true; });
  for (const type of ['pointerup', 'pointercancel']) {
    watch(type, (e) => { if (e.pointerType !== 'touch') release(); });
  }

  return {
    update, showPage, spot, calm, sessionsSpot, goTo,
  };
}
