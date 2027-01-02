// The deck: the rail, the line of status, the pages and their keys.

import { el } from '/s/shared/dom.js';
import {
  colourOf, fitKey, makeKey, numbers, paintKey,
} from '/s/shared/key.js';
import {
  cardOf, makeCard, news, rightsOf,
} from '/s/shared/card.js';
import { attachPress } from '/s/shared/press.js';
import { mark } from '/s/shared/symbols.js';
import { ASKABLE } from './net.js';
import { SECURE, store } from './pair.js';

const DEAF = 400; // ms after a change that no finger made
const RECENT = 600000; // ms for which a run shows how it ended
const EARLY = 700; // ms from a finger coming down within which an early end is the finger's
const TIGHT = 200; // px of height under which the card can't hold its large type
// Failures whose cure is at the computer.
const CURE = /^(A password field is active|The Mac is locked|A key is held on the Mac|Not allowed on this Mac|Only in )/;
const OPENS = ['url', 'page', 'profile', 'claude.prompt']; // what a tap opens something for
const TILES = [2, 4, 8, 10, 12, 14, 16]; // the cells of the sessions' tiles, in 6 columns
const NOT_SENT = { mark: 'lost', word: 'Not sent', unsure: true };
// The cards that are read out.
const TOLD = ['request', 'trying', 'lost', 'full', 'network', 'back', 'old', 'step', 'view', 'changed', 'encrypt', 'ends'];
// What an outcome or a finger takes away from what a key says by itself.
const PLAIN = {
  mark: undefined, tone: undefined, word: '', opens: false, two: false, failed: false, unsure: false,
};
// status: word, its class, its mark, the mark's colour
const STATUS = {
  approval: ['Needs you', 'fr-needs', 'dot', 'need'],
  question: ['Needs you', 'fr-needs', 'dot', 'need'],
  waiting: ['At the computer', 'fr-needs', 'ring', 'need'],
  busy: ['Working', 'fr-busy', 'dot', 'busy'],
  failed: ['Failed', 'fr-bad', 'cross'],
  done: ['Done', 'fr-ok', 'tick'],
  idle: ['Idle', 'fr-weak', 'ring', 'weak'],
};

// The clock that the computer has chosen for the deck: 12 or 24 hours. "" leaves it to the phone.
const CYCLES = new Map([['12', 'h12'], ['24', 'h23']]);

// How long, in the largest whole unit.
function lasted(ms) {
  const min = Math.floor(ms / 60000);
  if (min < 1) return 'just now';
  if (min < 60) return `${min} min`;
  if (min < 1440) return `${Math.floor(min / 60)} h`;
  const days = Math.floor(min / 1440);
  return `${days} ${days === 1 ? 'day' : 'days'}`;
}
const ago = (ms) => (ms < 60000 ? 'just now' : `${lasted(ms)} ago`);

const area = (row, column, w = 1, h = 1) => `${row} / ${column} / span ${h} / span ${w}`;
const cell = (slot, columns, { w, h } = {}) => area(Math.floor(slot / columns) + 1, (slot % columns) + 1, w, h);

// The cells that no key covers and that are not the card's, two by two at the top left.
function free(keys, at, columns, rows) {
  const square = [0, 1, columns, columns + 1];
  const taken = new Set([...square, ...keys.flatMap((k) => square
    .filter((_, i) => i % 2 < k.w && i >> 1 < k.h).map((d) => k[at] + d))]);
  return Array.from({ length: columns * rows }, (_, i) => i).filter((i) => !taken.has(i));
}

// Puts a node on its cells, sideways and upright. One without an area is not in that form.
function place(node, side, up) {
  if (side) node.style.setProperty('--side', side);
  else node.dataset.only = 'up';
  if (up) node.style.setProperty('--up', up);
  else node.dataset.only = 'side';
  return node;
}

const isLive = (key) => /^(slider|widget)\./.test(key.kind);
const large = () => /^(wide|tall)$/.test(document.body.dataset.form);
const artOf = ({ icon: { app, symbol, text } }) => (app && { app }) || (symbol && { symbol }) || { text };
const empty = () => el('div', { class: 'key empty', 'aria-hidden': 'true' });

// onPressed(keyId) hears of every tap that did something; refresh draws the deck anew with what the phone knows now.
export function createDeck(root, {
  press, slide, cancel, openApproval, openSession, openPage, setProfile, buzz, can, now, shown,
  settle, retry, onPressed, refresh,
}) {
  const $ = (selector) => root.querySelector(selector);
  const rail = $('.rail');
  const profileButton = $('.rail .profile');
  const pageList = $('.rail .pages');
  const settings = $('.rail .set');
  const main = $('main');
  const status = $('.status');
  const said = $('.said');
  const hour = $('.status > time');
  const pager = $('.pager');
  const overrides = new Map(); // key ID → {view, key, timer, open, busy, cut, sent}
  const byNode = new WeakMap(); // a key's node → its record, to draw it when a finger holds it
  let data = { link: 'off' };
  let profile = null; // the one on screen
  let built = ''; // what the DOM was made from
  let rev; // the layout it was made from
  let pages = []; // {id, name, n, keys, rows, sessions}
  let keys = []; // {node, key, n}
  let tiles = []; // the sessions' places: {node, slot, n}
  let counts = []; // the upright page's tiles of counts
  let cards = []; // one for each page
  let index = 0;
  let width = 0;
  let held = false; // a finger or the mouse button is down
  let deaf = 0; // until when the keys take no touch
  let downAt = -Infinity; // when a finger last came down on the pages
  let linked; // the link at the last drawing, once it was on
  let shownCard; // what the card was about at the last drawing
  let heard; // and what of it was read out
  let counting = false; // the card counts seconds down
  let changed = false; // the computer has just changed what is on the screen
  let changedTimer;
  let timer;
  let widgets = null; // the module of the live tiles, once it is there
  let board = null; // of the large forms
  let asked = false;
  let told; // what the computer was last told
  let over; // and over which connection
  let wait; // runs while nothing may be told
  let format; // writes a time of day
  let cycle; // in this clock

  // Every time of day that the deck shows is written by this.
  const times = () => {
    const wanted = data.layout?.clock ?? '';
    if (wanted !== cycle) {
      cycle = wanted;
      format = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit', hourCycle: CYCLES.get(wanted) });
    }
    return format;
  };
  const clock = (ms) => times().format(ms);
  const clockParts = (date) => times().formatToParts(date);

  const deafNow = () => performance.now() < deaf;
  const hush = () => { deaf = performance.now() + DEAF; };
  const items = () => data.approvals?.items ?? [];
  const sessionAt = (slot) => data.state.sessions.find((s) => s.slot === slot);
  const runOf = (key) => (key.kind === 'macro'
    ? data.state.runs.find((r) => r.macroId === key.ref) : undefined);
  const widgetTools = {
    press: (keyId, held) => {
      onPressed?.(keyId);
      return press(keyId, held);
    },
    slide, openApproval, openSession, showPage, buzz, now, clock, clockParts,
    sessionsPage: () => pages.find((p) => p.sessions)?.id,
    deaf: deafNow, reason, guard, doubt: doubtedTile,
  };
  const cardTools = {
    deaf: deafNow, on: () => data.link === 'on', buzz, clock, now, openApproval, openSession, retry,
    openNews: () => data.news?.open(),
    openHelp: () => openPage('check'),
    seen,
    acted: () => (refresh ? refresh() : update(data)),
  };

  // What the person put away on a card with "Got it" or "Not now".
  const recall = (name) => store.get(`deck.seen.${name}`);
  function seen(name, value) {
    store.set(`deck.seen.${name}`, value === null ? null : String(value));
    paintCards();
  }

  // ---- What became of a press ----

  function setOver(id, next, ms) {
    clearTimeout(overrides.get(id)?.timer);
    if (next) {
      overrides.set(id, next);
      if (ms) next.timer = setTimeout(() => setOver(id), ms);
    } else {
      overrides.delete(id);
    }
    for (const record of keys) if (record.key.id === id) patch(record);
  }

  const note = (key, view, ms, more) => setOver(key.id, { view, ...more }, ms);

  // A key's own page: why it failed, a macro's steps and output, or that nobody knows whether it ran.
  const why = (key, args) => openPage('why', {
    id: key.id, key, name: key.label, hold: key.hold, back: pages[index]?.name ?? '', clock, ...args,
  });

  function answered(key, { status: done }) {
    if (done === 'ok') note(key, { mark: 'tick', word: 'Done' }, 2000);
    else if (done === 'busy') note(key, { word: 'Hold to stop' }, 1200);
    else setOver(key.id);
  }

  function failed(key, { code, message, rid, at }, call) {
    if (code === 'offline') {
      note(key, NOT_SENT, 60000);
    } else if (code === 'unsure') {
      doubted(key, { rid, at }, call);
    } else {
      const view = CURE.test(message)
        ? { mark: 'computer', word: 'At the computer', two: true } : { failed: true, word: 'Failed' };
      const when = now();
      note(key, { ...view, opens: true }, 60000, {
        open: () => why(key, { kind: 'key', message, code, at: when, again: call.again }),
      });
    }
  }

  // A press that left and was never answered: the key says so until it is known what became of it. call: again repeats
  // it; done takes an answer that went well; failed and unsent, where given, the others.
  function doubted(key, { rid, at }, call) {
    const doubt = {
      view: { mark: 'warn', word: 'Not sure', unsure: true, opens: true },
      key, sent: { rid, at }, ...call,
      open: () => why(key, {
        kind: 'unsure', at, again: call.again, follow: (tell) => follow(doubt, tell),
        // "Got it": the person has looked, and the key is at rest again.
        forget: () => { if (overrides.get(key.id) === doubt) setOver(key.id); },
      }),
    };
    setOver(key.id, doubt);
    if (data.link === 'on') ask(doubt);
  }

  // A tile's press that got no answer is in doubt as a key's is. Once it is known the tile is at rest again, and tell
  // is given what it then has to say, if anything.
  function doubtedTile(key, sent, again, tell) {
    const rest = (message) => {
      setOver(key.id);
      if (message) tell(message);
    };
    doubted(key, sent, {
      again, done: () => rest(), unsent: () => rest('Not sent'), failed: ({ message }) => rest(message),
    });
  }

  // Asks what became of a press. Nothing is sent again.
  async function ask(doubt) {
    if (doubt.asking || doubt.end) return;
    doubt.asking = true;
    const end = await settle(doubt.sent);
    doubt.asking = false;
    const { key } = doubt;
    if (end === 'unknown') return;
    doubt.end = end;
    doubt.told?.(end);
    // What can never be learned stays on the key until the person has looked.
    if (end === 'never' || overrides.get(key.id) !== doubt) return;
    if (end === 'unsent') {
      if (doubt.unsent) doubt.unsent();
      else note(key, NOT_SENT, 60000);
    } else if (end.ok) {
      doubt.done(end.answer);
    } else {
      const error = { code: end.answer.error, message: end.answer.message };
      if (doubt.failed) doubt.failed(error);
      else failed(key, error, doubt);
    }
  }

  // An open page about a press that got no answer is told what became of it, now or later. The computer is asked again
  // when the page opens: the first time the connection may not have carried the question. Returns how to stop.
  function follow(doubt, tell) {
    doubt.told = tell;
    let late;
    if (doubt.end) {
      tell(doubt.end);
    } else {
      if (data.link === 'on') ask(doubt);
      // The page may still be open when the time to ask runs out.
      late = setTimeout(() => ask(doubt), Math.max(0, doubt.sent.at + ASKABLE - now()) + 50);
    }
    return () => {
      clearTimeout(late);
      doubt.told = null;
    };
  }

  // Sends once, and the key says what became of it. The answer, or the error, goes on to whoever waits for it.
  async function attempt(key, call, done) {
    const slow = setTimeout(() => note(key, { mark: 'ring', word: 'Sent' }, 0, { busy: true }), 150);
    try {
      const answer = await call();
      done(answer);
      return answer;
    } catch (error) {
      failed(key, error, { again: () => request(key, call, done), done });
      buzz('fail');
      throw error;
    } finally {
      clearTimeout(slow);
    }
  }

  // A press of the deck's own: its key says all there is to say.
  const request = (key, call, done) => attempt(key, call, done).catch(() => {});

  const send = (key, hold) => request(key, () => press(key.id, hold), (answer) => answered(key, answer));

  // A page names a key by the key itself or by its ID.
  const keyOf = (of) => (typeof of === 'string' ? keys.find((r) => r.key.id === of)?.key ?? { id: of } : of);

  // A press that a page sends, as a macro's "Run again": the key shows the same outcome, and the page gets the answer
  // or the error. An error with no answer can be followed, and put to rest, as the key's own page does.
  async function pressFor(of, held) {
    const key = keyOf(of);
    try {
      return await attempt(key, () => press(key.id, held), (answer) => answered(key, answer));
    } catch (error) {
      const doubt = error.code === 'unsure' && overrides.get(key.id);
      if (doubt) {
        error.follow = (tell) => follow(doubt, tell);
        error.forget = () => { if (overrides.get(key.id) === doubt) setOver(key.id); };
      }
      throw error;
    }
  }

  // A hold stops a running macro and otherwise runs the key.
  function toggle(key, hold) {
    const run = runOf(key);
    if (run?.status === 'running') request(key, () => cancel(run.id), () => setOver(key.id));
    else send(key, hold);
  }

  // What a tap opens in place of a press: why the last one failed, or that nobody knows whether it ran. A key for which
  // there is something carries the arrow after its word, and no gesture presses it.
  function reason(key) {
    const override = overrides.get(key.id);
    if (override) return override.open;
    const run = runOf(key);
    if (run?.status !== 'failed' || !(now() - run.endedAt < RECENT)) return undefined;
    return () => why(key, {
      kind: 'run', run, message: run.error, at: run.endedAt,
    });
  }

  // While there is a reason, a gesture on node opens it and presses nothing. One that began on the arrow presses
  // nothing either, should the arrow go while the finger is down.
  function guard(key, node) {
    let shut = false;
    node.addEventListener('pointerdown', () => { shut = !!reason(key); });
    node.addEventListener('keydown', () => { shut = false; });
    return (act) => () => {
      const open = reason(key);
      if (open) open();
      else if (!shut) act();
      shut = false;
    };
  }

  function handlers(key, node) {
    switch (key.kind) {
      case 'page': return { onTap: () => showPage(key.ref) };
      case 'profile': return { onTap: () => setProfile(key.ref) };
      case 'claude.approvals': return { onTap: () => items().length && openPage('waiting') };
      case 'claude.prompt': return { onTap: () => openPage('choose', { promptId: key.ref }) };
    }
    const unless = guard(key, node);
    const running = () => runOf(key)?.status === 'running';
    const hint = () => note(key, { word: 'Hold to stop' }, 1200);
    const cut = () => {
      if (data.link !== 'on' && !reason(key)) note(key, { word: 'Not connected' }, 1000, { cut: true });
    };
    if (key.hold) {
      return {
        onHold: unless(() => {
          if (data.link !== 'on') return;
          buzz('hold');
          toggle(key, true);
        }),
        // A finger that lets go early, or the first of two activations from a keyboard.
        onEarly: unless(() => {
          if (running()) hint();
          else if (performance.now() - downAt < EARLY) note(key, { word: 'Let go too early', two: true }, 1000);
          else note(key, { word: 'Press again' }, 3000);
        }),
        onCut: cut,
      };
    }
    if (key.kind === 'macro') {
      return {
        onTap: unless(() => (running() ? hint() : send(key, false))),
        onHold: unless(() => { if (data.link === 'on') toggle(key, false); }),
        onCut: cut,
      };
    }
    return { onTap: unless(() => send(key, false)) };
  }

  // ---- What a key says ----

  // What a key says by itself: a run, an app, a switch, or what a press does.
  function standing(key, view, run) {
    const { state } = data;
    if (run?.status === 'running') {
      const steps = run.steps || 1;
      return {
        ...view, art: { symbol: 'stop' }, mark: 'dot', tone: 'busy', word: `Step ${Math.max(run.step, 1)} of ${steps}`,
        progress: Math.max(run.step - 1, 0) / steps,
      };
    }
    if (run?.endedAt && now() - run.endedAt < RECENT) {
      const min = Math.floor((now() - run.endedAt) / 60000);
      const aged = (word) => (min < 1 ? word : `${word} ${min}m`);
      if (run.status === 'ok') return { ...view, mark: 'dot', tone: 'ok', word: aged('Passed') };
      if (run.status === 'failed') return { ...view, failed: true, word: aged('Failed'), opens: true };
      if (run.status === 'cancelled') return { ...view, mark: 'cross', word: 'Stopped' };
    }
    if (key.kind === 'app') {
      if (key.ref === state.front) return { ...view, mark: 'dot', tone: 'ink', word: 'In front' };
      if (state.running.includes(key.ref)) return { ...view, mark: 'ring2', word: 'Running' };
      return { ...view, opens: true, word: 'Opens' };
    }
    if (key.ref === 'mic.mute') {
      const live = !state.audio.micMuted;
      return { ...view, lit: live, word: live ? 'Live' : 'Muted', art: live ? view.art : { symbol: 'mic-off' } };
    }
    if (key.ref === 'volume.mute') return { ...view, lit: state.audio.muted, word: state.audio.muted ? 'Muted' : 'Off' };
    if (key.kind === 'claude.approvals') {
      const n = items().length;
      return n ? {
        ...view, art: { count: n }, word: `${n} ${n === 1 ? 'waits' : 'wait'}`, opens: true,
      } : { ...view, word: 'Nothing waits' };
    }
    if (OPENS.includes(key.kind)) return { ...view, opens: true, word: 'Opens' };
    return { ...view, word: key.hold ? 'Hold' : '' };
  }

  // The view of a key: the first of these that fits.
  function face(key, node) {
    const { state, link } = data;
    const outcome = overrides.get(key.id);
    const run = runOf(key);
    const running = run?.status === 'running';
    const view = {
      name: key.label, art: artOf(key), colour: colourOf(key), hold: key.hold || running,
    };
    const off = (word) => ({
      ...view, hold: false, off: true, word,
    });
    if (outcome?.sent) {
      return {
        ...view, ...outcome.view, off: link !== 'on', hold: false,
      };
    }
    if (link !== 'on') return off(outcome?.cut ? 'Not connected' : '');
    if (key.kind.startsWith('input.') && !SECURE) return off('Private link only');
    if (!can(key.need)) return off('Not allowed');
    if (key.draft) return off('Not finished');
    // A macro that still runs stays as it is, so that it can be stopped.
    if (key.off && !running) return off('Off in the editor');
    if (key.ref === 'mic.mute' && !state.audio.hasMic) return off('No microphone');
    const usual = standing(key, view, run);
    if (node.dataset.press === 'hold' && view.hold && !reason(key)) return { ...usual, ...PLAIN, word: 'Keep holding' };
    const shown = outcome ? { ...usual, ...PLAIN, ...outcome.view } : usual;
    // With the arrow there is nothing to hold: no ring and no strip.
    return reason(key) ? { ...shown, hold: false } : shown;
  }

  function patch(record) {
    const { node, key, n } = record;
    if (record.live) {
      record.live.update(data, can(key.need));
      return;
    }
    if (isLive(key)) {
      paintKey(node, {
        name: key.label, colour: colourOf(key), n, off: data.link !== 'on',
      });
      return;
    }
    const view = { ...face(key, node), n };
    paintKey(node, view);
    node.disabled = !!view.off && !overrides.get(key.id)?.open;
  }

  function addKey(key, n) {
    const live = isLive(key);
    // A tile that opens its page or runs at a tap is a button.
    const tag = live && !/^widget\.(sessions|git|script)$/.test(key.kind) ? 'div' : 'button';
    const node = makeKey({
      w: key.w, h: key.h, tag, hold: key.hold,
    });
    node.dataset.id = key.id;
    const record = { node, key, n };
    keys.push(record);
    byNode.set(node, record);
    if (live && widgets?.mountLive) {
      node.dataset.n = n;
      record.live = widgets.mountLive(node, key, widgetTools);
    } else if (live) {
      node.classList.add('show', 'live');
    } else {
      const enabled = () => {
        const outcome = overrides.get(key.id);
        return !deafNow() && !outcome?.busy && (!!outcome?.open || (data.link === 'on' && !node.classList.contains('off')));
      };
      node.addEventListener('pointerdown', (e) => {
        if (e.button === 0 && enabled()) buzz('down');
      });
      const does = handlers(key, node);
      const { onTap } = does;
      // A tap that did something is told, after it has done it.
      if (onTap) {
        does.onTap = () => {
          onTap();
          onPressed?.(key.id);
        };
      }
      attachPress(node, { ...does, enabled });
    }
    return node;
  }

  // ---- Sessions ----

  // What stands beside the word of a session's status.
  function beside(session) {
    const lapse = session.since ? now() - session.since : null;
    const theirs = can('approve') ? items().filter((a) => a.sessionId === session.id) : [];
    const several = theirs.length > 1 && `${theirs.length} requests`;
    switch (session.status) {
      case 'approval': return several || theirs[0]?.title || 'A request';
      case 'question': return several || 'A question';
      case 'waiting':
      case 'busy': return lapse === null ? '' : lasted(lapse);
      case 'failed':
      case 'done': return session.note || (lapse === null ? '' : ago(lapse));
      default: return session.note ?? '';
    }
  }

  // A touch on the page of the sessions, while the computer is there.
  function touch(node, onTap) {
    const enabled = () => data.link === 'on' && !deafNow();
    node.addEventListener('pointerdown', (e) => {
      if (e.button === 0 && enabled()) buzz('down');
    });
    attachPress(node, { enabled, onTap });
  }

  // Whether this phone can start a session that was prepared on the computer.
  const startable = () => can('sessions') && !!data.layout.starts?.length;

  // The key "New session", in the last place of the sessions while no session has it.
  function newNode() {
    const node = el('button', { class: 'key w2 se-tile', type: 'button', 'aria-label': 'New session, Opens' },
      el('span', { class: 'cap code' }, 'Opens', mark('opens')),
      el('span', { class: 'se-name' }, 'New session'));
    touch(node, () => openPage('starts'));
    return node;
  }

  function tileNode(record) {
    const node = el('button', { class: 'key w2 se-tile', type: 'button' },
      el('span', { class: 'cap code' }, el('bdi', { class: 'nm' }), mark('opens')),
      el('bdi', { class: 'se-name' }),
      el('span', { class: 'se-state' }, el('span', { class: 'se-word' }), el('span', { class: 'se-beside' })));
    touch(node, () => {
      const session = sessionAt(record.slot);
      if (!session) return;
      const waiting = items().find((a) => a.sessionId === session.id);
      if (waiting) openApproval(waiting.id);
      else openSession(session.id);
    });
    return node;
  }

  // A place holds a session's tile, the key "New session", or nothing but its number.
  function patchTile(record) {
    const session = sessionAt(record.slot);
    let holds = session ? 'session' : 'nothing';
    if (!session && record.last && startable()) holds = 'new';
    if (holds !== record.holds) {
      // What takes the place of "New session", or gives it the place, does so under a finger.
      if (record.holds && (record.holds === 'new' || holds === 'new')) hush();
      const draws = { session: tileNode, new: newNode, nothing: empty };
      const node = draws[holds](record);
      for (const name of ['--side', '--up']) node.style.setProperty(name, record.node.style.getPropertyValue(name));
      node.dataset.n = record.n;
      record.node.replaceWith(node);
      Object.assign(record, { node, holds, drawn: '' });
    }
    const { node } = record;
    const off = data.link !== 'on';
    if (holds === 'new') {
      node.classList.toggle('off', off);
      node.disabled = off;
    }
    if (!session) return;
    const [word, cls, sign, tone] = STATUS[session.status] ?? STATUS.idle;
    const by = beside(session);
    const project = session.project || (session.source === 'codex' ? 'Codex' : '');
    const all = JSON.stringify([session.name, project, session.status, by, off]);
    if (record.drawn === all) return;
    record.drawn = all;
    const [head, name, state] = node.children;
    const [wordNode, aside] = state.children;
    head.firstChild.textContent = project;
    name.textContent = session.name;
    wordNode.className = `se-word ${cls}`;
    wordNode.replaceChildren(sign === 'dot' || sign === 'ring'
      ? el('i', { class: sign === 'ring' && 'ring', 'data-tone': tone }) : mark(sign), word);
    aside.textContent = by;
    aside.className = session.status === 'failed' && session.note ? 'se-beside fr-bad' : 'se-beside';
    node.classList.toggle('se-need', session.status === 'approval' || session.status === 'question');
    node.classList.toggle('off', off);
    node.disabled = off;
    node.dataset.id = session.id;
    node.setAttribute('aria-label', [session.name, word, by, project].filter(Boolean).join(', '));
  }

  function patchSessions() {
    tiles.forEach(patchTile);
    const { sessions, claude } = data.state;
    for (const node of counts) {
      const rows = [['busy', 'busy', 'working'], ['failed', 'bad', 'failed'], ['done', 'ok', 'done']]
        .map(([wanted, tone, word]) => [sessions.filter((s) => s.status === wanted).length, tone, word]);
      const all = JSON.stringify(rows);
      if (node.dataset.drawn === all) continue;
      node.dataset.drawn = all;
      node.replaceChildren(el('div', { class: 'cap' }, 'Sessions'), ...rows.map(([n, tone, word]) => el('div', {},
        el('div', { class: 'val' }, n), el('div', { class: 'sub' }, el('i', { 'data-tone': tone }), word))));
    }
    const none = !claude.installed && claude.roster !== 'ok'
      ? ['No agent is connected', 'On the computer, open Agents and turn on Claude Code or Codex.']
      : ['No sessions', 'A session of Claude Code or Codex appears here by itself.'];
    // Under "No sessions" there is the way to start one, where there is an agent to start.
    const start = none[0] === 'No sessions' && startable();
    for (const node of pager.querySelectorAll('.se-empty')) {
      none.forEach((text, i) => {
        if (node.children[i].textContent !== text) node.children[i].textContent = text;
      });
      const way = node.querySelector('button');
      way.hidden = !start;
      way.disabled = data.link !== 'on';
    }
  }

  // ---- The pages ----

  function choose() {
    const { layout, state } = data;
    const pin = store.get('deck.pin');
    return layout.profiles.find((p) => p.id === pin)
      || (layout.followApp && layout.profiles.find((p) => p.apps.includes(state.front)))
      || layout.profiles[0];
  }

  function keysPage(grid, page, first) {
    page.keys.forEach((key, i) => grid.append(place(addKey(key, first + 1 + i), cell(key.slot, 6, key), cell(key.up, 3, key))));
    let taken = page.keys;
    if (!taken.length && !page.waiting) {
      // A page without keys says so, beside the card or, upright, under it.
      taken = [{
        slot: 2, up: 6, w: 2, h: 2,
      }];
      grid.append(place(el('div', { class: 'key show place none w2 h2' }, el('h2', {}, 'No keys here yet'),
        el('p', {}, 'Add them on the computer, under Deck.')), area(1, 3, 2, 2), area(3, 1, 2, 2)));
    }
    const sides = free(taken, 'slot', 6, 3);
    // With more than 6 rows, upright has more free places than sideways.
    const ups = free(taken, 'up', 3, page.rows);
    for (let i = 0; i < Math.max(sides.length, ups.length); i++) {
      grid.append(place(empty(), i < sides.length && cell(sides[i], 6), i < ups.length && cell(ups[i], 3)));
    }
  }

  function sessionsPage(grid, page, first, count) {
    if (!count) {
      const way = el('button', { class: 'fr-in', type: 'button', hidden: true }, 'New session');
      touch(way, () => openPage('starts'));
      const none = el('div', { class: 'key show h2 se-empty' }, el('h2'), el('p'), way);
      grid.append(place(none, area(1, 3, 4, 2), area(3, 1, 3, 4)),
        ...[1, 3, 5].map((column) => place(el('div', { class: 'key show w2 se-place', 'aria-hidden': 'true' }),
          area(3, column, 2))));
      return;
    }
    const sum = el('div', { class: 'key show se-counts' });
    counts.push(sum);
    grid.append(place(sum, null, area(1, 3, 1, 2)));
    TILES.forEach((at, i) => {
      const record = {
        node: place(empty(), cell(at, 6, { w: 2 }), area(3 + i, 1, 3)),
        slot: page.n * TILES.length + i,
        n: first + 1 + i,
        last: page.n === count - 1 && i === TILES.length - 1,
      };
      tiles.push(record);
      grid.append(record.node);
    });
  }

  // The pages of a profile in the order of the rail: further pages of sessions stand at the end.
  function pagesOf(want, count) {
    const own = want.pages.map((p) => (p.kind === 'sessions'
      ? {
        id: p.id, name: p.name, n: 0, sessions: true,
      }
      : {
        id: p.id, name: p.name, n: 0, keys: [...p.keys].sort((a, b) => a.slot - b.slot), rows: p.rows || 6,
      }));
    const more = own.filter((p) => p.sessions).flatMap((p) => Array.from({ length: Math.max(count - 1, 0) },
      (_, i) => ({ ...p, name: `${p.name} ${i + 2}`, n: i + 1 })));
    return [...own, ...more];
  }

  function draw(count) {
    for (const { live } of keys) live?.destroy();
    keys = [];
    tiles = [];
    counts = [];
    cards = [];
    const numbered = numbers(pages.map((p) => (p.sessions ? { sessions: true } : { keys: p.keys.length })));
    pager.replaceChildren(...pages.map((page, i) => {
      const grid = el('div', { class: 'grid' });
      const section = el('section', { class: page.sessions ? 'page sessions' : 'page', 'data-page': page.id }, grid);
      const { first } = numbered[i];
      // The card is the first key of every page, and stands first in its grid.
      const card = makeCard(cardTools);
      cards.push(card);
      place(card.node, area(1, 1, 2, 2), area(1, 1, 2, 2)).dataset.n = first;
      grid.append(card.node);
      if (page.sessions) {
        sessionsPage(grid, page, first, count);
      } else {
        section.style.setProperty('--rows', page.rows);
        keysPage(grid, page, first);
      }
      return section;
    }));
    profileButton.hidden = !profile;
    profileButton.replaceChildren(...(profile ? [el('bdi', { class: 'nm' }, profile.name), mark('chevron')] : []));
    if (profile) profileButton.setAttribute('aria-label', `Profile: ${profile.name}`);
    pageList.replaceChildren(...pages.filter((p) => !p.waiting).map((page, i) => {
      const { first, last } = numbered[i];
      const node = el('button', { type: 'button' }, el('bdi', { class: 'nm' }, page.name),
        el('small', {}, first === last ? `F${first}` : `F${first}–${last}`));
      attachPress(node, {
        enabled: () => !deafNow(),
        onTap: () => {
          go(i);
          remember();
        },
      });
      return node;
    }));
  }

  // Draws the pages anew when the profile, the layout or the number of session pages has changed, and then says so.
  function rebuild() {
    const { layout, state } = data;
    if (!layout || !state) {
      // Before the first layout there is the card, and nothing it could not say truthfully.
      if (built) return;
      built = 'waiting';
      pages = [{
        id: '', name: '', keys: [], rows: 6, waiting: true,
      }];
      draw(0);
      go(0);
      return;
    }
    let want = choose();
    // A change of profile waits for the finger to lift and the layers to close.
    const current = layout.profiles.find((p) => p.id === profile?.id);
    if (current && (held || document.getElementById('layers').childElementCount)) want = current;
    const count = state.sessions.length
      ? Math.max(1, Math.ceil((Math.max(...state.sessions.map((s) => s.slot)) + 1) / TILES.length)) : 0;
    const signature = `${want.id} ${layout.rev} ${count} ${!!widgets}`;
    if (signature === built || (held && built)) return;
    const again = profile?.id === want.id;
    const before = again ? pages[index] : null;
    const was = JSON.stringify(before?.keys);
    const first = !built || built === 'waiting';
    built = signature;
    profile = want;
    pages = pagesOf(want, count);
    draw(count);
    // What was drawn anew may have moved under a finger.
    if (!first) hush();
    const id = before?.id ?? store.get(`deck.page.${want.id}`);
    const exact = pages.findIndex((p) => p.id === id && p.n === (before?.n ?? 0));
    go(Math.max(exact < 0 ? pages.findIndex((p) => p.id === id) : exact, 0));
    if (again && layout.rev !== rev && was !== JSON.stringify(pages[index].keys)) {
      changed = true;
      clearTimeout(changedTimer);
      changedTimer = setTimeout(() => {
        changed = false;
        paintStatus();
      }, 4000);
    }
    rev = layout.rev;
    return true;
  }

  // ---- The rail, and what does not fit ----

  function showCurrent() {
    [...pageList.children].forEach((node, i) => {
      if (i === index) node.setAttribute('aria-current', 'page');
      else node.removeAttribute('aria-current');
    });
    // The open page is in sight in its rail. Only the rail is moved, never the deck.
    const open = pageList.querySelector('[aria-current]')?.getBoundingClientRect();
    const box = pageList.getBoundingClientRect();
    if (open) {
      pageList.scrollBy(Math.min(0, open.left - box.left) + Math.max(0, open.right - box.right),
        Math.min(0, open.top - box.top) + Math.max(0, open.bottom - box.bottom));
    }
    fade();
  }

  function fade() {
    const row = getComputedStyle(pageList).flexDirection === 'row';
    const at = row ? pageList.scrollLeft : pageList.scrollTop;
    const rest = row ? pageList.scrollWidth - pageList.clientWidth - at : pageList.scrollHeight - pageList.clientHeight - at;
    pageList.dataset.more = [at > 1 && 'before', rest > 1 && 'after'].filter(Boolean).join(' ');
  }

  // data-over: the keys on screen don't fit, or the rail doesn't. Then the pages scroll, and the rail stays.
  function measure() {
    const section = pager.children[index];
    const tall = (node) => node.firstElementChild.offsetHeight > node.clientHeight + 1;
    document.body.toggleAttribute('data-over', rail.scrollHeight > rail.clientHeight + 1
      || rail.getBoundingClientRect().bottom > innerHeight + 1
      || (!!section && !section.classList.contains('sessions') && tall(section)));
    for (const node of pager.querySelectorAll('.page.sessions')) node.classList.toggle('tall', tall(node));
  }

  const fitNames = () => {
    for (const node of pager.querySelectorAll('.key')) fitKey(node);
  };

  // A card of small keys, as on a page of more rows than the window holds, takes the closer form. A title of two lines
  // then gets its room.
  function fitCard({ node }) {
    node.classList.toggle('tight', node.offsetHeight < TIGHT);
    const title = node.matches('.need') && node.querySelector('h2');
    if (title) node.classList.toggle('two', title.clientHeight > 1.5 * parseFloat(getComputedStyle(title).lineHeight));
  }

  // The window has another size or form.
  function fit() {
    update(data);
    fitNames();
    cards.forEach(fitCard);
    showCurrent();
    measure();
  }

  function go(i) {
    index = i;
    width = pager.clientWidth;
    pager.scrollLeft = i * width;
    turned();
  }

  // Another page is on the screen. The board of a large window goes with it.
  function turned() {
    showCurrent();
    measure();
    board?.update(data, pages[index]);
  }

  const remember = () => store.set(`deck.page.${profile.id}`, pages[index].id);

  function showPage(id) {
    const i = pages.findIndex((p) => p.id === id);
    if (i < 0) return;
    go(i);
    remember();
  }

  // false: the profile on screen has no page of sessions.
  function showSessions() {
    const id = widgetTools.sessionsPage();
    if (id) showPage(id);
    return !!id;
  }

  // ---- The line of status, and the card ----

  const dot = el('i');
  const computer = el('span', { class: 'nm' });
  const words = el('span');
  // What the card tells is read out by a region of its own, beside the line: inside the line, which is read out too,
  // it would be heard twice.
  const spoken = el('span', { class: 'sr', role: 'status' });
  said.append(el('b', {}, dot, computer), words);
  status.append(spoken);
  let newsNode = null;
  let newsShown = '';
  let line = '';

  function paintStatus() {
    const { link, hello } = data;
    const lost = link === 'lost';
    const refused = lost && (data.refused === 'full' || data.refused === 'network');
    let word = refused ? '' : `since ${clock(data.lostAt)}`;
    if (!lost) {
      // The link is on a moment before the hello that brought it is here.
      if (link !== 'on' || !hello) word = hello ? 'Connecting again' : 'Connecting';
      else if (data.fresh) word = 'Getting the current state';
      // The card says so itself, except while a request has it.
      else if (data.old && shownCard?.startsWith('request ')) word = 'This page is out of date';
      else if (changed) word = 'Changed on the computer';
      else if (hello.device.may.every((right) => right === 'read')) word = 'May only look';
      else word = SECURE ? 'Private, encrypted' : 'Wi-Fi, not encrypted';
    }
    const all = JSON.stringify([lost, refused, data.host, word]);
    if (all !== line) {
      line = all;
      status.classList.toggle('fr-lost', lost);
      status.classList.toggle('fr-try', !lost && link !== 'on');
      const host = el('bdi', {}, data.host);
      if (refused) computer.replaceChildren(host, ' refused this phone');
      else computer.replaceChildren(...(lost ? ["Can't reach "] : []), host);
      words.textContent = word;
    }
    const [item] = data.news?.items ?? [];
    const more = item ? data.news.items.length - 1 : 0;
    const about = item ? `${item.status} ${more} ${item.name}` : '';
    if (about !== newsShown) {
      newsShown = about;
      newsNode?.remove();
      newsNode = null;
      if (item) {
        const [sign, ended, tone] = news(item.status);
        const drawing = mark(sign);
        if (tone) drawing.dataset.tone = tone;
        newsNode = el('span', { class: 'news', 'data-tone': item.status }, drawing, el('bdi', { class: 'nm' }, item.name),
          `\u00a0${ended}${more ? `, ${more} more` : ''}`);
        said.append(newsNode);
      }
    }
    const shownTime = clock(Date.now());
    if (hour.textContent !== shownTime) hour.textContent = shownTime;
  }

  function paintCards() {
    const view = cardOf(data, {
      can, now, lasted, seen: recall,
    });
    const about = `${view.kind} ${view.id ?? ''}`;
    const another = shownCard !== undefined && about !== shownCard;
    shownCard = about;
    if (another) hush();
    for (const card of cards) {
      card.paint(view);
      fitCard(card);
    }
    counting = view.kind === 'request' && !view.both;
    // The key that the first minute asks for has a line around it.
    for (const { node, key } of keys) node.classList.toggle('marked', view.kind === 'step' && key.id === view.mark);
    // What the card has to tell is read out, and once: each step of the first minute too.
    const says = view.kind === 'step' ? `${about} ${cards[0]?.node.querySelector('h2')?.textContent}` : about;
    if (says === heard) return;
    const first = heard === undefined;
    heard = says;
    const tells = !first && TOLD.includes(view.kind);
    spoken.textContent = tells ? [...cards[0].node.querySelectorAll('h2, p')].map((n) => n.textContent).join('. ') : '';
  }

  // One timer: each second while the card counts down, else at each full minute.
  function schedule() {
    clearTimeout(timer);
    if (document.hidden) return;
    const at = Date.now();
    const minute = Math.floor(at / 60000);
    timer = setTimeout(() => {
      if (!counting || Math.floor(Date.now() / 60000) !== minute) {
        update(data);
        return;
      }
      paintCards();
      schedule();
    }, (counting ? 1000 - (at % 1000) : 60000 - (at % 60000)) + 20);
  }

  function bringWidgets() {
    if (widgets || asked) return;
    asked = true;
    import('/s/extra/tiles.js').then(async (module) => {
      await module.ready;
      widgets = module;
      update(data);
    }, () => {}); // asked for again after the next loss of the connection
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

  // The rights that the next change is told against, and "Not now" for a setup that is over.
  function noted() {
    const { device } = data.hello ?? {};
    if (device && !recall('changed')?.startsWith(`${device.id} `)) store.set('deck.seen.changed', rightsOf(device));
    if (data.state && !data.state.setup) store.set('deck.seen.encrypt', null);
  }

  function update(next) {
    data = next;
    noted();
    if (data.link !== 'on') asked = false;
    // The first connection is none that came back.
    const back = data.link === 'on' && linked !== undefined && linked !== 'on';
    if (data.link === 'on' || linked !== undefined) linked = data.link;
    const drawn = rebuild();
    if (data.layout && data.state) {
      if (data.link === 'on' && (large() || profile.pages.some((p) => p.keys.some(isLive)))) bringWidgets();
      if (widgets?.mountBoard && large()) board ??= widgets.mountBoard(main, widgetTools);
      if (!large()) {
        board?.destroy();
        board = null;
      }
      board?.update(data, pages[index]);
      keys.forEach(patch);
      patchSessions();
    }
    // A name can be measured only once it is on its key.
    if (drawn) fitNames();
    paintCards();
    if (back) {
      hush();
      for (const doubt of overrides.values()) if (doubt.sent) ask(doubt);
    }
    paintStatus();
    schedule();
    tell();
  }

  settings.append(mark('sliders'), 'Settings');
  const opening = () => !!data.layout && !deafNow();
  attachPress(profileButton, { onTap: () => openPage('profiles'), enabled: opening });
  attachPress(settings, { onTap: () => openPage('settings'), enabled: opening });
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) update(data);
    else clearTimeout(timer);
  });

  pager.addEventListener('pointerdown', () => { downAt = performance.now(); }, true);
  pager.addEventListener('scroll', () => {
    const i = Math.round(pager.scrollLeft / width);
    if (width !== pager.clientWidth || i === index || !pages[i]) return;
    index = i;
    remember();
    turned();
  }, { passive: true });
  pageList.addEventListener('scroll', fade, { passive: true });
  new ResizeObserver(() => go(index)).observe(pager);
  // With larger text the names take another room, so they are fitted again.
  new MutationObserver(fit).observe(document.body, { attributeFilter: ['data-far'] });
  // A finger that holds a key that needs it changes what the key says, and so does its end.
  new MutationObserver((changes) => {
    for (const { target } of changes) {
      const record = byNode.get(target);
      if (record) patch(record);
    }
  }).observe(pager, { subtree: true, attributeFilter: ['data-press'] });

  const release = () => {
    held = false;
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
    update, showSessions, hush, fit, seen, clock,
    page: () => pages[index]?.name ?? '',
    // The run of a macro's key, and a press for a page that is open over the deck.
    run: (of) => runOf(keyOf(of)),
    press: pressFor,
  };
}
