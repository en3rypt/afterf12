// The volume slider, the live tiles and the board of a tablet. All draw only what the phone already has.

import { headed } from '/s/shared/card.js';
import { clamp, el } from '/s/shared/dom.js';
import { colourOf, fitKey } from '/s/shared/key.js';
import { attachPress } from '/s/shared/press.js';
import { mark, symbol } from '/s/shared/symbols.js';

export const ready = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/tiles.css', onLoad: settle, onError: settle,
  }));
});

const DEAD = 8; // px before a finger moves the value
const TRAVEL = 160; // px, the shortest way from 0 to 100
const GAP = 80; // ms between two requests
const QUIET = 500; // ms after an answer in which the Mac's value waits
const STEPS = {
  ArrowUp: 5, ArrowRight: 5, ArrowDown: -5, ArrowLeft: -5, PageUp: 20, PageDown: -20, Home: -100, End: 100,
};
const pause = (ms) => new Promise((go) => { setTimeout(go, Math.max(ms, 0)); });

const SLOP = 10; // px a finger may move and still have tapped
const HIGH = 53; // percent from which the slider's fill stands behind its words
const EARLY = 700; // ms from a finger coming down within which an early end is the finger's
const DEAF = 400; // ms after the rows of the board have changed places

// What needs you comes first; within one status the later start.
const ORDER = ['approval', 'question', 'waiting', 'failed', 'busy', 'done', 'idle'];
const WAITING = ORDER.slice(0, 3);
const first = (sessions) => [...sessions].sort(
  (a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status) || b.startedAt - a.startedAt,
);

// How long, in the largest of minutes and hours.
const lasted = (ms) => {
  const min = Math.floor(ms / 60000);
  if (min < 1) return 'just now';
  return min < 60 ? `${min} min` : `${Math.floor(min / 60)} h`;
};
function age(ms) {
  const min = Math.floor(ms / 60000);
  if (min < 1) return 'just now';
  return min < 60 ? `${min} min ago` : `${Math.floor(min / 60)} h ago`;
}
// How long the computer has been away. The phone noted that by its own clock.
const away = (data) => age(Date.now() - (data.lostAt ?? Date.now()));
const countdown = (ms) => {
  const seconds = Math.ceil(Math.max(ms, 0) / 1000);
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
};

const upTo99 = (n) => (n > 99 ? '99+' : n);
const some = (n, word) => n > 0 && `${upTo99(n)} ${word}`;

// ---- Nodes ----

const div = (cls, ...kids) => el('div', { class: cls }, kids);
const span = (cls, ...kids) => el('span', { class: cls }, kids);
const name = (text) => el('bdi', { class: 'nm' }, text);
const dot = (tone, ring) => el('i', { class: ring && 'ring', 'data-tone': tone });
const sig = () => el('span', { class: 'sig', 'aria-hidden': 'true' });
const sized = (node, value) => {
  node.style.setProperty('--v', `${clamp(value, 0, 100)}%`);
  return node;
};
const strip = (value, busy) => div('strip', sized(el('i', { class: busy && 'busy' }), value));
const barLine = (cls, value) => div(cls, sized(el('i'), value));

// A node whose parts are the same stays untouched.
function put(node, kids) {
  const parts = kids.filter(Boolean);
  if (node.childNodes.length === parts.length && parts.every((part, i) => part.isEqualNode(node.childNodes[i]))) return;
  node.replaceChildren(...parts);
}

// One timer for all that shows a time: at each full minute of the phone's clock, and when the page shows again.
const redraws = new Set();
let timer;
function schedule() {
  clearTimeout(timer);
  timer = setTimeout(tick, 60000 - (Date.now() % 60000));
}
function tick() {
  for (const redraw of redraws) redraw();
  schedule();
}
const shown = () => { if (!document.hidden) tick(); };

function every(redraw) {
  if (!redraws.size) {
    document.addEventListener('visibilitychange', shown);
    schedule();
  }
  redraws.add(redraw);
  return () => {
    redraws.delete(redraw);
    if (redraws.size) return;
    clearTimeout(timer);
    document.removeEventListener('visibilitychange', shown);
  };
}

// ---- The slider ----

function mountSlider(node, key, { slide, buzz, deaf }) {
  const fill = div('fill');
  const value_ = div('val');
  const words = div('ti-words', 'No control');
  const sub = div('sub');
  const head = div('head', div('cap', key.label), value_, words, sub);
  const art = { node: symbol('volume'), name: 'volume' };
  const foot = div('foot state');
  const refused = div('ti-refused');
  node.classList.add('slide');
  node.dataset.c = colourOf(key);
  node.replaceChildren(fill, head, art.node, foot, refused, ...(key.hold ? [sig()] : []));
  let audio = null;
  let data = null;
  let may = false;
  let on = false; // it can be moved
  let value = 0; // the one on screen
  let drag = null; // {id, x, y, base, moving, tap}
  let dropped = false; // the connection was lost while it was dragged
  let wanted = null; // still to be sent
  let sending = false;
  let quiet = 0;
  let later = 0;
  let problem = null; // {text, said} while a change did not work
  let problemTimer = 0;
  let hint = 0; // runs while "Drag to set" stands

  const busy = () => !!drag?.moving || sending;

  // Why it can't be set at all, or ''.
  const why = () => (!may && 'Not allowed') || (key.draft && 'Not finished') || (key.off && 'Off in the editor') || '';

  function draw() {
    if (!audio) return;
    const lost = data.link !== 'on';
    // Without the computer it goes back to what the computer last said.
    if (lost || (!busy() && performance.now() >= quiet)) value = audio.volume;
    const refusal = why();
    const none = !refusal && !audio.hasVolume;
    const muted = audio.muted && !busy() && !refusal && !none;
    // Lost during a drag the level stays, weak; lost otherwise the key is flat, as every key.
    const flat = !!refusal || none || (lost && !dropped);
    const since = lost ? away(data) : '';
    const percent = `${value}%`;
    node.classList.toggle('off', flat);
    node.classList.toggle('old', lost);
    node.classList.toggle('ti-muted', muted && !flat);
    node.classList.toggle('ti-drag', !!drag?.moving);
    node.toggleAttribute('data-high', !flat && value >= HIGH);
    fill.hidden = flat;
    sized(fill, value);
    value_.hidden = none;
    value_.textContent = muted ? 'Muted' : percent;
    value_.classList.toggle('cn-held', !!refusal);
    words.hidden = !none;
    const line = lost && !none ? since : (hint && 'Drag to set') || '';
    sub.hidden = !line;
    sub.textContent = line;
    // A refusal at the foot takes the speaker's place; so does what did not work.
    foot.textContent = lost ? '' : refusal;
    foot.hidden = !foot.textContent;
    refused.hidden = !problem;
    if (problem) put(refused, [mark('cross'), el('span', {}, problem.text)]);
    const drawing = muted ? 'vol-mute' : 'volume';
    if (art.name !== drawing) {
      const next = symbol(drawing);
      art.node.replaceWith(next);
      art.node = next;
      art.name = drawing;
    }
    art.node.style.setProperty('display', foot.hidden && !problem ? 'block' : 'none');
    const movable = !refusal && !none;
    if (movable) node.setAttribute('tabindex', '0');
    else node.removeAttribute('tabindex');
    if (on) node.removeAttribute('aria-disabled');
    else node.setAttribute('aria-disabled', 'true');
    node.setAttribute('aria-valuenow', value);
    const said = (problem?.said ?? (refusal || (none && 'No control'))) || `${muted ? 'Muted, ' : ''}${value} percent`;
    node.setAttribute('aria-valuetext', lost ? `${said}, ${since}` : said);
  }

  function say(error) {
    clearTimeout(problemTimer);
    // One that got no answer may have been done.
    problem = { text: error.code === 'unsure' ? 'Not sure' : "Didn't work", said: error.message };
    problemTimer = setTimeout(() => {
      problem = null;
      draw();
    }, 3000);
  }

  async function send() {
    if (sending) return;
    sending = true;
    while (wanted !== null) {
      const next = wanted;
      const started = performance.now();
      wanted = null;
      try {
        await slide(key.id, next);
        quiet = performance.now() + QUIET;
      } catch (error) {
        wanted = null;
        drag = null;
        quiet = 0;
        // Without the computer the whole deck says so.
        if (data.link === 'on') say(error);
        buzz('fail');
      }
      await pause(GAP - (performance.now() - started));
    }
    sending = false;
    draw();
    clearTimeout(later);
    later = setTimeout(draw, QUIET + 20);
  }

  function set(next) {
    if (next === value) return;
    value = next;
    wanted = next;
    if (next === 0 || next === 100) buzz('down');
    send(); // first, so that draw knows that a value is under way
    draw();
  }

  function end() {
    if (!drag) return;
    drag = null;
    draw();
  }

  // A tap sets nothing: a value would jump to where the finger happened to be.
  function tapped() {
    clearTimeout(hint);
    hint = setTimeout(() => {
      hint = 0;
      draw();
    }, 1000);
    draw();
  }

  const listeners = {
    pointerdown(e) {
      if (drag || e.button !== 0 || !on || deaf()) return;
      drag = { id: e.pointerId, x: e.clientX, y: e.clientY, tap: true };
      node.setPointerCapture(e.pointerId);
    },
    pointermove(e) {
      if (e.pointerId !== drag?.id) return;
      if (Math.hypot(e.clientX - drag.x, e.clientY - drag.y) >= SLOP) drag.tap = false;
      if (!drag.moving) {
        const dy = Math.abs(e.clientY - drag.y);
        if (dy < DEAD || dy <= Math.abs(e.clientX - drag.x)) return;
        Object.assign(drag, { moving: true, y: e.clientY, base: value });
        clearTimeout(hint);
        hint = 0;
        buzz('down');
        draw();
      }
      const raw = drag.base + ((drag.y - e.clientY) / Math.max(node.offsetHeight, TRAVEL)) * 100;
      const next = clamp(Math.round(raw), 0, 100);
      // At an end the start goes along, so that turning back works at once.
      if (raw < 0 || raw > 100) Object.assign(drag, { y: e.clientY, base: next });
      set(next);
    },
    pointerup(e) {
      if (e.pointerId !== drag?.id) return;
      listeners.pointermove(e);
      const tap = drag.tap && !drag.moving;
      end();
      if (tap) tapped();
    },
    pointercancel(e) { if (e.pointerId === drag?.id) end(); },
    lostpointercapture(e) { if (e.pointerId === drag?.id) end(); },
    // A drag that turns sideways stays a drag.
    touchmove(e) { if (drag?.moving && e.cancelable) e.preventDefault(); },
    contextmenu(e) { e.preventDefault(); },
    keydown(e) {
      if (!on) return;
      const step = STEPS[e.key];
      if (step) {
        e.preventDefault();
        set(clamp(value + step, 0, 100));
      } else if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        tapped();
      }
    },
  };
  for (const [type, fn] of Object.entries(listeners)) node.addEventListener(type, fn, { passive: false });
  for (const [attr, fixed] of Object.entries({
    role: 'slider', 'aria-orientation': 'vertical', 'aria-valuemin': 0, 'aria-valuemax': 100, 'aria-label': key.label,
  })) node.setAttribute(attr, fixed);
  const stop = every(draw);

  return {
    update(next, allowed) {
      data = next;
      may = allowed;
      audio = data.state.audio;
      on = may && !key.off && !key.draft && audio.hasVolume && data.link === 'on';
      if (data.link === 'on') dropped = false;
      else if (drag?.moving) dropped = true;
      if (!on) {
        wanted = null;
        end();
      }
      draw();
    },
    destroy() {
      clearTimeout(later);
      clearTimeout(problemTimer);
      clearTimeout(hint);
      stop();
    },
  };
}

// ---- Rows of sessions, on the board and on a large tile ----

// A session's line: its dot, what is said at the right, and whether it is orange.
function rowOf(session, data, now) {
  const since = session.since ? now - session.since : null;
  const after = (word, time) => (time ? `${word} · ${time}` : word);
  switch (session.status) {
    case 'approval':
    case 'question': {
      const item = data.approvals.items.find((a) => a.sessionId === session.id);
      const left = item && data.link === 'on' && item.expiresAt;
      return { tone: 'need', wait: true, text: after('Needs you', left && countdown(item.expiresAt - now)) };
    }
    case 'waiting': return { tone: 'need', ring: true, text: after('At the computer', since !== null && lasted(since)) };
    case 'busy': return { tone: 'busy', text: after('Working', since !== null && lasted(since)) };
    case 'failed': return { tone: 'bad', text: after(session.note || 'Failed', since !== null && age(since)) };
    case 'done': return { tone: 'ok', text: after(session.note || 'Done', since !== null && age(since)) };
    default: return { tone: 'weak', ring: true, text: 'Idle' };
  }
}

// A large tile's row is narrow: it has the word alone, and the name keeps the room.
const BARE = {
  approval: 'Needs you', question: 'Needs you', waiting: 'Waits', busy: 'Working', failed: 'Failed', done: 'Done', idle: 'Idle',
};

function rowParts(session, data, now, narrow) {
  const row = rowOf(session, data, now);
  const old = data.link !== 'on';
  const text = narrow ? BARE[session.status] ?? 'Idle' : row.text;
  return {
    wait: !!row.wait && !old,
    kids: [dot(old ? 'weak' : row.tone, row.ring), el('b', {}, el('bdi', {}, session.name)), el('span', {}, text)],
  };
}

// ---- Tiles ----

const refusalOf = (key, may) => (!may && 'Not allowed') || (key.draft && 'Not finished') || (key.off && 'Off in the editor')
  || '';

// A tile that can't be used is a key that is off: its name, and why.
const label = (key, ...state) => span('label', el('bdi', { class: 'name' }, key.label), span('state', ...state));
const offView = (key, word) => ({ cls: ['off', 'ti-off'], kids: [label(key, word)], said: word });

function sessions(key, data, { openApproval, openSession, showPage, sessionsPage, now }, { wide, tall, lost }) {
  const all = first(data.state.sessions);
  const count = (...statuses) => all.filter((s) => statuses.includes(s.status)).length;
  // A request stands on the card. Without the right to answer it, it waits at the computer.
  const approve = !!data.hello?.device.may.includes('approve');
  const waits = count(...(approve ? ['waiting'] : WAITING));
  const waiting = {
    tone: 'need', ring: true, n: waits, word: waits === 1 ? 'waits' : 'wait',
  };
  let counts = [
    { tone: 'busy', n: count('busy'), word: 'working' },
    { tone: 'bad', n: count('failed'), word: 'failed' },
    { tone: 'ok', n: count('done'), word: 'done' },
  ].filter((c) => c.n);
  if (!counts.length && count('idle')) {
    counts = [{
      tone: 'weak', ring: true, n: count('idle'), word: 'idle',
    }];
  }
  // Only requests, for a phone that answers them.
  if (!counts.length && !waits && approve && count('approval', 'question')) {
    const n = count('approval', 'question');
    counts = [{ tone: 'need', n, word: n === 1 ? 'needs you' : 'need you' }];
  }
  const page = sessionsPage();
  const open = !lost && (data.approvals.items.length > 0 || all.length > 0 || !!page);
  // In the caption, unless it is all there is to count.
  const apart = waits > 0 && counts.length > 0 && (wide || tall);
  const listed = apart || !waits ? counts : [waiting, ...counts];
  const waitsLine = apart && span(wide ? 'ti-waits' : 'sub ti-waits', dot(lost ? 'weak' : 'need', true), `${upTo99(waits)} ${waiting.word}`);
  const figure = (c, single) => {
    const cross = single && c.word === 'failed' && !lost;
    const word = c === waiting || c.tone === 'need' ? 'fr-needs' : '';
    return div(null, div('val', upTo99(c.n)), div(`sub${cross ? ' fr-bad' : ''}${!lost && word ? ` ${word}` : ''}`,
      cross ? mark('cross') : dot(lost ? 'weak' : c.tone, c.ring), c.word));
  };
  const since = lost ? away(data) : '';
  // On a wide tile the age stands in the caption, as on the board, in the place of what waits: under it there is no
  // room on a low key, and beside it none for both.
  const head = div('cap ti-head', name(key.label), open && mark('opens'), wide && (lost ? span('cn-age', since) : waitsLine));
  const old = lost && !wide && div('sub ti-age', since);
  let body;
  if (!all.length) {
    body = [div('foot', div(wide ? 'val' : 'ti-words', 'No sessions'))];
  } else if (wide && tall) {
    const rows = all.slice(0, 3).map((s) => {
      const row = rowParts(s, data, now(), true);
      return div(row.wait ? 'r wait' : 'r', row.kids);
    });
    body = [div('rows ti-few', rows), div('stats', listed.map((c) => figure(c)))];
  } else if (tall) {
    body = [div('foot stats ti-column', listed.slice(0, 3).map((c) => figure(c)))];
  } else if (wide) {
    body = [div('foot stats', listed.map((c) => figure(c)))];
  } else {
    body = [div('foot', figure(listed[0], true))];
  }
  const said = [...(waits ? [`${waits} ${waiting.word}`] : []), ...counts.map((c) => `${c.n} ${c.word}`)];
  return {
    cls: ['show', lost && 'old'],
    kids: [head, old, tall && !wide && waitsLine, ...body],
    said: `${said.join(', ') || 'No sessions'}${since ? `, ${since}` : ''}`,
    tap: open ? () => {
      const approval = data.approvals.items[0];
      const next = all.find((s) => WAITING.includes(s.status));
      if (approval) openApproval(approval.id);
      else if (next) openSession(next.id);
      else if (page) showPage(page);
      else if (all.length) openSession(all[0].id);
    } : null,
  };
}

const OPS = {
  merge: 'Merging', rebase: 'Rebasing', 'cherry-pick': 'Cherry-pick', revert: 'Reverting', bisect: 'Bisecting',
};
const SHORT = { 'Checks failed': 'Checks fail', 'Tests failed': 'Tests fail' };

// The state of the checks. A narrow key has shorter words.
function checksOf({ passed, failed, running }, wide) {
  const many = (n) => `${upTo99(n)} check${n === 1 ? '' : 's'}`;
  if (failed) return { text: wide ? `${many(failed)} failed` : 'Checks fail', tone: 'bad' };
  if (running) return { text: wide ? `${many(running)} running` : 'Checking', tone: 'busy' };
  return passed > 0 ? { text: wide ? 'Checks passed' : 'Checks OK', tone: 'ok' } : null;
}

// One fact of the foot. A failure has its cross where there is room for it.
function fact(tag, { text, tone }, wide) {
  const cls = { bad: 'sub bad', ok: 'sub fr-ok', busy: 'sub fr-busy' }[tone] ?? 'sub';
  const sign = wide && { bad: 'cross', ok: 'tick' }[tone];
  return el(tag, { class: tag === 'div' || tone ? cls : '' }, sign && mark(sign), text);
}

function git(key, data, { openSession, now }, { wide, tall, lost }) {
  const mine = first(data.state.sessions).filter((s) => !key.ref || s.in === key.ref);
  // A first try that failed has left no values.
  const session = mine.find((s) => s.repo && (s.repo.at || !s.repo.failed));
  if (!session) {
    const none = !!key.ref && mine.length > 0 && mine.every((s) => !s.repo);
    const why = none ? `${key.ref} has no repository` : key.ref;
    let title = none ? 'No Git here' : 'No Git status';
    if (!wide) title = 'No Git';
    return {
      cls: ['show', 'git', lost && 'old'],
      kids: [div('cap', name(key.label)), wide ? el('strong', {}, title) : div('ti-words', title),
        why && div('foot sub ti-lines', why)],
      said: [title, why].filter(Boolean).join(', '),
    };
  }
  const { repo, note } = session;
  const {
    branch, op, conflicts, changed, untracked, ahead, behind, upstream, pr,
  } = repo;
  const since = now() - repo.at;
  const old = lost || repo.failed || since > 600000;
  const checks = ['open', 'draft'].includes(pr?.state) ? checksOf(pr, wide) : null;
  const failedChecks = checks?.tone === 'bad';
  // The number of the checks says more than the note that they failed.
  let wrong = null;
  if (conflicts) wrong = { text: some(conflicts, conflicts > 1 ? 'conflicts' : 'conflict'), tone: 'bad' };
  else if (note && !(note === 'Checks failed' && failedChecks)) wrong = { text: wide ? note : SHORT[note] ?? note, tone: 'bad' };
  else if (failedChecks) wrong = checks;
  const doing = op ? { text: OPS[op] } : null;
  const files = some(changed, 'changed') || some(untracked, wide ? 'untracked' : 'new') || (!conflicts && 'No changes');
  const changes = files ? { text: files } : null;
  let remote = [some(ahead, 'ahead'), some(behind, 'behind')].filter(Boolean);
  if (wide && remote.length > 1) remote = [remote.join(', ')];
  if (!upstream) remote = wide && branch ? ['No upstream'] : [];
  const apart = remote.map((text) => ({ text }));
  const pull = pr && { text: wide ? `PR ${pr.number}, ${pr.state}` : `PR ${pr.state === 'open' ? pr.number : pr.state}` };
  const aged = { text: age(since) };
  let lines;
  if (lost) lines = [aged];
  else if (tall) lines = [wrong, doing, changes, ...apart, pull, checks !== wrong && checks, old && aged];
  else if (wide) lines = [wrong ?? changes, old ? aged : (wrong ? doing ?? changes : doing ?? checks ?? apart[0])];
  else lines = [old ? aged : wrong ?? changes];
  lines = lines.filter(Boolean);
  const title = branch || `At ${repo.commit}`;
  const project = key.ref || session.project;
  const foot = tall ? div('foot ti-list', lines.map((line) => fact('div', line, wide)))
    : div('foot sub', lines.map((line) => fact('span', line, wide)));
  return {
    cls: ['show', 'git', old && 'old'],
    kids: [el('div', { class: 'cap code' }, name(project), !lost && mark('opens')),
      el('strong', {}, el('bdi', {}, title)), foot],
    said: [project, title, ...lines.map((line) => line.text)].filter(Boolean).join(', '),
    tap: lost ? null : () => openSession(session.id),
  };
}

// The time of the phone in the deck's clock: its digits, and AM or PM by itself.
function timeOf(date, { clockParts }) {
  const parts = clockParts(date);
  return {
    time: parts.filter(({ type }) => type === 'hour' || type === 'minute').map(({ value }) => value).join(':'),
    half: parts.find(({ type }) => type === 'dayPeriod')?.value,
  };
}
const dated = (date, month) => date.toLocaleDateString(undefined, { weekday: 'short', month, day: 'numeric' });
// Large digits, and beside them AM or PM, small and quiet.
const digits = (time, half) => el('time', {}, time, half && el('small', {}, half));

function clock(key, data, tools, { wide }) {
  const date = new Date();
  const { time, half } = timeOf(date, tools);
  // A tile of one place has no room beside its digits: there AM or PM stands with the date.
  const day = [!wide && half, dated(date, 'short')].filter(Boolean).join(' · ');
  return {
    cls: ['show', half && !wide && 'ti-clock'],
    kids: [div('foot', div('val', digits(time, wide && half)), div(wide ? 'sub' : 'sub ti-lines', day))],
    said: `${time}${half ? ` ${half}` : ''}, ${dated(date, 'short')}`,
  };
}

// A limit of a week and one of five hours are told apart by these.
const kind = (window) => (window.kind === '5h' ? '5 h' : `${window.kind[0].toUpperCase()}${window.kind.slice(1)}`);
const OLD = 30 * 60000; // ms after which a reading shows its age

// A reset today is a time, one within six days a weekday, a later one a date. A
// narrow key has no room for weekday and time.
function until(ms, time, wide, { clock: write }) {
  const date = new Date(ms);
  const clock_ = write(ms);
  if (date.toDateString() === new Date(time).toDateString()) return `until ${clock_}`;
  if (ms - time > 6 * 86400000) return `until ${date.toLocaleDateString([], { day: 'numeric', month: 'short' })}`;
  const day = date.toLocaleDateString([], { weekday: 'short' });
  return `until ${wide ? `${day} ${clock_}` : day}`;
}

// The known limits that have not been reset yet, by agent, the shorter window first.
const limits = (data, time, agent) => (data.state.usage ?? []).filter((w) => w.resetsAt > time
  && (!agent || w.agent === agent));
const agentName = (agent) => (agent === 'codex' ? 'Codex' : 'Claude');

function usage(key, data, tools, { wide, tall, lost }) {
  const agent = agentName(key.ref);
  const time = tools.now();
  // Never a limit after its reset.
  const windows = limits(data, time, key.ref);
  if (!windows.length) {
    return {
      cls: ['show', lost && 'old'],
      kids: [div('cap', name(key.label)), div('foot', div('ti-words', 'Not known'), div('sub ti-lines', 'Read it on the computer'))],
      said: `${agent} limits: unknown`,
    };
  }
  const since = time - Math.max(...windows.map((w) => w.at));
  const old = lost || since > OLD;
  // Where not all have room, those most used show, in their usual order.
  let room = 1;
  if (wide) room = tall ? 3 : 2;
  const top = [...windows].sort((a, b) => b.used - a.used).slice(0, room);
  const shown_ = windows.filter((w) => top.includes(w));
  const high = (w) => w.used >= 90;
  const said = windows.map((w) => `${kind(w).toLowerCase()} ${w.used} percent used ${until(w.resetsAt, time, true, tools)}`);
  if (old) said.push(age(since));
  const view = { said: `${agent} limits: ${said.join(', ')}` };
  if (!wide) {
    const [w] = shown_;
    const who = key.ref === 'codex' ? 'Codex, ' : '';
    let words = who ? `${who}${kind(w)}` : `${kind(w)} limit`;
    if (high(w)) words = `${who}${kind(w)}, high`;
    return {
      ...view,
      cls: ['show', high(w) && !old && 'ti-high', old && 'old'],
      kids: [div('cap', name(key.label)), div('foot', div('val', `${w.used}%`), div('sub ti-lines', old ? age(since) : words),
        tall && div('sub ti-lines', until(w.resetsAt, time, false, tools))), strip(w.used)],
    };
  }
  const window_ = (w) => {
    let cls = 'use';
    if (high(w) && !old) cls += w.used >= 100 ? ' ti-over' : ' ti-near';
    const title = `${key.ref === 'codex' ? 'Codex, ' : ''}${kind(w)} `;
    // Over the limit the design leaves the reset out. The time of day of a later one stands apart, to give way.
    const day = until(w.resetsAt, time, false, tools);
    const at = until(w.resetsAt, time, true, tools).slice(day.length);
    return div(cls, div('line', el('span', {}, title, high(w) && mark('warn'), el('b', {}, `${w.used}%`)),
      w.used < 100 && el('span', {}, day, at && span('ti-at', at))), barLine('bar-line ti-bar', w.used));
  };
  return {
    ...view,
    cls: ['show', old && 'old'],
    kids: [div(old ? 'cap ti-head' : 'cap', name(key.label), old && span('cn-age', age(since))),
      div('foot ti-windows', shown_.map(window_))],
  };
}

const OLD_SCRIPT = (key) => (key.ref ? Math.max(2 * key.ref * 1000, 300000) : OLD);

// Shorter words for a narrow key.
const BRIEF = {
  'Printed too much': 'Too much',
  'Too many presses': 'Too fast',
  'Not allowed on this phone': 'Not allowed',
  'This key no longer exists': 'Key is gone',
  'Not connected': 'Offline',
  'Switched off': 'Turned off',
  'Turn this on in the editor first': 'Turned off',
  'Not sure whether it arrived': 'Not sure',
};
const brief = (text, wide) => (wide ? text : BRIEF[text] ?? text);

// note: what the last press has to say, in the place of the last line for a while. doubt: nobody knows yet whether it
// ran, and the tile says that in that place until it is known.
function script(key, data, { now }, {
  wide, tall, lost, note, doubt,
}) {
  const view = data.widgets?.items[key.id];
  const head = view?.lines[0];
  const runs = !lost ? () => {} : null; // the press itself is the caller's
  const failed = view?.error && brief(view.error, wide);
  const message = (text) => div('sub fr-bad ti-lines', text);
  const raised = !key.ref && !lost;
  const cls = [raised ? 'ti-tile' : 'show', lost && 'old'];
  // As on a key: the mark, the word, and the arrow that says a tap opens why.
  const unsure = () => {
    const warn = mark('warn');
    warn.classList.add('pre');
    return [warn, 'Not sure', mark('opens')];
  };
  if (head === undefined) {
    if (doubt) {
      return {
        cls: [lost ? 'off' : !raised && 'show', 'unsure'], kids: [label(key, ...unsure())], said: 'Not sure', tap: runs,
      };
    }
    if (failed) {
      return {
        cls,
        kids: [div('cap', name(key.label)), div('foot', el('div', { class: 'ti-x fr-bad' }, mark('cross')),
          message(note ? brief(note, wide) : failed))],
        said: `Failed, ${view.error}`,
        tap: runs,
      };
    }
    let state = [(!view && 'Waiting') || (view.running && 'Running') || (key.ref && 'Waiting') || (key.hold && 'Hold')
      || 'Tap to run'];
    if (view?.running) state = [dot('busy'), 'Running'];
    if (note) state = [brief(note, wide)];
    return {
      cls: lost ? ['off'] : [!raised && 'show'],
      kids: [label(key, ...(lost ? [] : state)), view?.running && !lost && strip(100, true)],
      said: lost ? '' : note || state.at(-1),
      tap: runs,
    };
  }
  const since = now() - view.at;
  const old = lost || !!view.error || (view.at > 0 && since > OLD_SCRIPT(key));
  // 1 × 1 two lines, 2 × 1 three, a tall tile all of them. A failure takes the room of all but the value.
  let room = wide ? 3 : 2;
  if (view.error || doubt) room = 1;
  if (tall) room = view.lines.length;
  const rest = view.lines.slice(1, room);
  // A label with nothing else to tell stands under the value; else it is the caption.
  const alone = !rest.length && !old && !doubt;
  // A script that says it is bad is red. No state is told by colour alone: a cross stands before its first line.
  const bad = view.state === 'bad' && !old;
  const cross = bad && mark('cross');
  let last = null;
  if (doubt) last = el('div', { class: 'state' }, ...unsure());
  else if (note) last = message(brief(note, wide));
  else if (view.error) last = div('sub fr-bad ti-fail', mark('cross'), span(null, failed));
  else if (old) last = div('sub', age(since));
  else if (alone) last = div('sub ti-lines', el('bdi', {}, key.label));
  const short = head.length <= (wide ? 12 : 5);
  const mid = div('ti-mid', div(short ? 'val' : 'ti-words', cross, el('bdi', {}, head)),
    rest.map((line) => div('sub', el('bdi', {}, line))));
  const said = [doubt && 'Not sure', head, ...view.lines.slice(1), view.value !== undefined && `${view.value} percent`,
    view.error || (old && age(since))].filter(Boolean);
  return {
    cls: [...cls, 'script', old && !lost && 'old', raised && 'ti-ran', bad && 'ti-high', doubt && 'unsure'],
    kids: [!alone && div('cap', name(key.label)), div('foot', mid, last && div('ti-last', last)),
      (view.value !== undefined || view.running) && strip(view.value ?? 100, view.running)],
    said: said.join(', '),
    tap: runs,
  };
}

// A kind this page doesn't know: the page is older than the program.
const newer = (key, data, tools, { wide, lost }) => {
  const words = wide ? 'Reload this page' : 'Reload';
  return {
    cls: [lost && 'old'],
    kids: [div('foot cn-new', words)],
    said: words,
    tap: lost ? null : () => location.reload(),
  };
};

const TILES = {
  sessions, git, clock, usage, script,
};

function mountTile(node, key, tools) {
  const which = key.kind.split('.')[1]; // widget.<which>
  const draws = Object.hasOwn(TILES, which) ? TILES[which] : newer;
  const runs = which === 'script'; // a tap runs a command
  const wide = key.w === 2;
  const tall = key.h === 2;
  let data = null;
  let may = false;
  let tap = null;
  let note = '';
  let noteTimer;
  let downAt = -Infinity;

  function draw() {
    if (!data) return;
    const refusal = refusalOf(key, may);
    const lost = data.link !== 'on';
    const doubt = runs && !!tools.reason(key);
    const view = refusal && !doubt ? offView(key, lost ? '' : refusal) : draws(key, data, tools, {
      wide, tall, lost, note, doubt,
    });
    // With the arrow there is nothing to hold.
    const hold = key.hold && !doubt;
    const holding = node.dataset.press === 'hold' && view.tap && !doubt;
    if (holding) {
      view.kids = view.cls.includes('script') ? view.kids.map((kid) => kid?.className === 'foot'
        ? div('foot', div('ti-words', 'Keep holding')) : kid) : [label(key, 'Keep holding')];
    }
    node.className = ['key', wide && 'w2', tall && 'h2', hold && 'hold', ...view.cls].filter(Boolean).join(' ');
    node.dataset.c = colourOf(key);
    put(node, [...view.kids, hold && sig()]);
    // Where no word says that a hold is needed, a look may have to say it another way.
    node.classList.toggle('worded', node.querySelector('.state')?.textContent === 'Hold');
    tap = view.tap ?? null;
    // Why a press got no answer can be opened also while the computer is not there.
    if (node.localName === 'button') node.disabled = !tap && !doubt;
    else if (tap) {
      node.setAttribute('role', 'button');
      node.setAttribute('tabindex', '0');
    }
    const said = view.said ? `${key.label}: ${view.said}` : key.label;
    node.setAttribute('aria-label', runs && hold && tap ? `${said}. Needs a hold. Activate twice.` : said);
    fitKey(node);
  }

  function say(message, ms) {
    clearTimeout(noteTimer);
    note = message;
    draw();
    if (ms) noteTimer = setTimeout(say, ms, '');
  }

  const run = (held) => tools.press(key.id, held).catch((error) => {
    // A press that got no answer may have run: the tile is in doubt until it is known, as a key is.
    if (error.code === 'unsure') tools.doubt(key, error, () => run(held), (message) => say(message, 3000));
    else say(error.message, 3000);
    tools.buzz('fail');
  });

  // Like the deck's keys, deaf after the page has moved by itself.
  const enabled = () => !tools.deaf() && (!!tools.reason(key) || (!!tap && data?.link === 'on'));
  node.addEventListener('pointerdown', (e) => {
    downAt = performance.now();
    if (e.button === 0 && enabled()) tools.buzz('down');
  });
  const press = runs && key.hold ? {
    onHold: () => {
      if (!enabled()) return;
      tools.buzz('hold');
      run(true);
    },
    // A finger that lets go early, or the first of two activations from a keyboard.
    onEarly: () => {
      if (performance.now() - downAt < EARLY) say('Let go too early', 1000);
      else say('Press again', 3000);
    },
    onCut: () => {
      if (data.link !== 'on') say('Not connected', 1000);
    },
  } : { onTap: () => (runs ? run(false) : tap?.()) };
  // The deck's rule for a key in doubt: a gesture opens why and runs nothing.
  const unless = tools.guard(key, node);
  for (const kind of ['onTap', 'onHold', 'onEarly']) if (press[kind]) press[kind] = unless(press[kind]);
  const detach = attachPress(node, { ...press, enabled });
  if (node.localName !== 'button') {
    node.addEventListener('keydown', (e) => {
      if ((e.key === 'Enter' || e.key === ' ') && enabled()) {
        e.preventDefault();
        tap();
      }
    });
  }
  const stop = every(draw);

  return {
    update(next, allowed) {
      data = next;
      may = allowed;
      draw();
    },
    destroy() {
      clearTimeout(noteTimer);
      stop();
      detach();
    },
  };
}

export function mountLive(node, key, tools) {
  return key.kind === 'slider.volume' ? mountSlider(node, key, tools) : mountTile(node, key, tools);
}

// ---- The board of a tablet ----

const pane = (cls, ...kids) => div(`key show pane ${cls}`, ...kids);
const boardNode = (...panes) => el('section', { class: 'board', 'aria-label': 'Readouts' }, panes);
const words = (w) => ({ '5h': '5 hours' }[w.kind] ?? w.kind);

export function mountBoard(main, tools) {
  const {
    openApproval, openSession, now, buzz, deaf,
  } = tools;
  const clock_ = el('div', { class: 'clock' });
  const day = div('day');
  const use = div('use');
  const nowPane = pane('now', div(null, clock_, day), use);
  const sessionsHead = div('cap', 'Sessions');
  const list = div('rows');
  const sessionsPane = pane('', sessionsHead, list);
  const limitsHead = div('cap', 'Limits used');
  const gauges = div('gauges');
  const limitsPane = pane('', limitsHead, gauges);
  const node = boardNode(nowPane, sessionsPane, limitsPane);
  main.insertBefore(node, main.querySelector('.pager'));
  const rows = new Map(); // what a row is of → {node, detach}
  let data = null;
  let needs = false; // the page of the sessions is on the screen
  let order = null; // the rows as they stood last, once there were data
  let still = 0; // until when the rows take no touch
  let second = 0;

  // A row of a session, or, with request, of one request.
  function row(id, request) {
    const button = el('button', { class: 'r', type: 'button' });
    const enabled = () => data.link === 'on' && !deaf() && performance.now() >= still;
    button.addEventListener('pointerdown', (e) => {
      if (e.button === 0 && enabled()) buzz('down');
    });
    const detach = attachPress(button, {
      enabled,
      onTap: () => {
        const waiting = data.approvals.items.find((a) => (request ? a.id : a.sessionId) === id);
        if (waiting) openApproval(waiting.id);
        else if (!request) openSession(id);
      },
    });
    return { node: button, detach };
  }

  // A request's line: whose it is, what it asks, and the time it has left. One that also waits at the computer counts none
  // down.
  function asking(item, time, lost) {
    const left = !lost && !item.both && item.expiresAt;
    const what = headed(item.title);
    return {
      wait: !lost,
      kids: [dot(lost ? 'weak' : 'need'), el('b', {}, el('bdi', {}, item.session)),
        el('span', {}, left ? `${what} · ${countdown(item.expiresAt - time)}` : what)],
    };
  }

  // What the middle part lists: the sessions, what needs you first. Beside their own page it lists what needs you and
  // nothing else: the requests, what waits at the computer and what failed.
  function listed(time, lost) {
    const all = first(data.state.sessions);
    const ofSession = (s, shown = s) => ({ key: `s ${s.id}`, id: s.id, parts: rowParts(shown, data, time) });
    if (!needs) return all.map((s) => ofSession(s));
    // To a phone that may not answer, a request waits at the computer.
    const approve = !!data.hello?.device.may.includes('approve');
    const requests = approve ? data.approvals.items : [];
    const asks = requests.map((item) => ({ key: `r ${item.id}`, id: item.id, request: true, parts: asking(item, time, lost) }));
    const there = approve ? ['waiting', 'failed'] : [...WAITING, 'failed'];
    const rest = all.filter((s) => there.includes(s.status))
      .map((s) => ofSession(s, WAITING.includes(s.status) ? { ...s, status: 'waiting' } : s));
    return [...asks, ...rest];
  }

  // Rows that the pane can't hold whole are left out, from the least urgent on.
  function fit() {
    const most = document.body.dataset.form === 'tall' ? 7 : 6;
    const all = [...list.children];
    all.forEach((child, i) => { child.hidden = i >= most; });
    for (let i = Math.min(all.length, most) - 1; i > 0 && list.scrollHeight > list.clientHeight + 1; i--) {
      all[i].hidden = true;
    }
  }

  function draw() {
    clearTimeout(second);
    if (!data) return;
    const lost = data.link !== 'on';
    const time = now();

    // The time, and the shortest window of the first agent.
    const date = new Date();
    const { time: clockText, half } = timeOf(date, tools);
    put(clock_, [digits(clockText, half)]);
    const weekday = date.toLocaleDateString(undefined, { weekday: 'short' });
    const dayMonth = date.toLocaleDateString(undefined, { day: 'numeric', month: 'long' });
    day.textContent = `${weekday} ${dayMonth}`;
    const windows = limits(data, time);
    const [short, ...others] = windows;
    use.hidden = !short;
    if (short) {
      const since = time - short.at;
      put(use, [div('line', el('span', {}, `Usage, ${words(short)}`), el('b', {}, `${short.used}%`)),
        barLine('bar-line', short.used), (lost || since > OLD) && div('day', age(since))]);
    }
    nowPane.classList.toggle('old', lost || (!!short && time - short.at > OLD));

    // The middle part.
    const lines = listed(time, lost);
    const seen = new Set(lines.map((line) => line.key));
    for (const [key, record] of rows) {
      if (seen.has(key)) continue;
      record.detach();
      rows.delete(key);
    }
    let counting = false;
    const nodes = lines.map(({
      key, id, request, parts,
    }) => {
      let record = rows.get(key);
      if (!record) {
        record = row(id, request);
        rows.set(key, record);
      }
      counting ||= parts.wait && !lost;
      record.node.classList.toggle('wait', parts.wait);
      put(record.node, parts.kids);
      return record.node;
    });
    const next = lines.map((line) => line.key).join();
    // A row that has moved is not what the finger went for.
    if (order !== null && next !== order) still = performance.now() + DEAF;
    order = next;
    if (!nodes.length) {
      const claude = data.state.claude;
      const none = !claude.installed && claude.roster !== 'ok' ? 'No agent is connected' : 'No sessions';
      nodes.push(div('r', el('b', {}, needs ? 'Nothing waits' : none)));
    }
    if (nodes.length !== list.childNodes.length || nodes.some((n, i) => n !== list.childNodes[i])) {
      list.replaceChildren(...nodes);
    }
    put(sessionsHead, [el('span', {}, needs ? 'Needs you' : 'Sessions'), lost && span('cn-age', away(data))]);
    sessionsPane.classList.toggle('old', lost);

    // Every other window of a limit. Without one the sessions take the room.
    const shownOthers = others.slice(0, 4);
    limitsPane.hidden = !shownOthers.length;
    node.classList.toggle('ti-two', !shownOthers.length);
    const oldest = Math.min(...shownOthers.map((w) => w.at));
    const stale = lost || time - oldest > OLD;
    let since = '';
    if (lost) since = away(data);
    else if (stale) since = age(time - oldest);
    put(limitsHead, [el('span', {}, 'Limits used'), since && span('cn-age', since)]);
    put(gauges, shownOthers.map((w) => div(w.used >= 90 && !stale ? 'g ti-near' : 'g',
      div('cap', `${agentName(w.agent)}, ${w.kind === '5h' ? '5 h' : w.kind}`),
      div('val', w.used >= 90 && mark('warn'), `${w.used}%`), barLine('bar-line', w.used),
      div('sub', until(w.resetsAt, time, false, tools)))));
    limitsPane.classList.toggle('old', stale);
    fit();
    // A request's time counts down by the second.
    if (counting && !document.hidden) second = setTimeout(draw, 1000 - (time % 1000) + 20);
  }

  const watch = new ResizeObserver(() => fit());
  watch.observe(list);
  const stop = every(draw);

  return {
    // page: the deck's page on the screen. The deck calls this when it turns, never under a finger on the board.
    update(next, page) {
      data = next;
      needs = !!page?.sessions;
      draw();
    },
    destroy() {
      clearTimeout(second);
      watch.disconnect();
      stop();
      for (const { detach } of rows.values()) detach();
      node.remove();
    },
  };
}

// ---- As the editor shows them ----

const picture = (size, cls, ...kids) => div(['key', size.w === 2 && 'w2', size.h === 2 && 'h2', cls].filter(Boolean).join(' '),
  ...kids);
const told = (size, title, text, cls = 'show') => picture(size, cls, title && div('cap', name(title)),
  div('foot', div('sub ti-lines', text)));

// A live tile at rest: names and words, and nothing that looks like a reading. label and ref are the key's own.
export function resting(kind_, {
  w = 1, h = 1, label: text, ref,
} = {}) {
  const size = { w, h };
  switch (kind_) {
    case 'slider.volume': return picture({ w, h: 2 }, 'slide', div('head', div('cap', 'Volume')), symbol('volume'));
    case 'widget.sessions': return told(size, 'Sessions', 'Counts your sessions');
    case 'widget.git': return told(size, 'Git', 'Branch and changes');
    case 'widget.clock': return picture(size, 'show', div('foot', div('ti-words', 'The time'), div('sub ti-lines', 'The date')));
    case 'widget.usage': return told(size, agentName(ref), 'How much is used');
    case 'widget.script': return told(size, text || 'Script', 'What it prints', 'ti-tile');
    default: return told(size, '', w === 2 ? 'Reload this page' : 'Reload', '');
  }
}

export const restingBoard = () => boardNode(pane('now', div('cap', 'The time')), pane('', div('cap', 'Sessions')),
  pane('', div('cap', 'Limits used')));
