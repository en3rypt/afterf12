// The volume slider and the widgets. Both draw only what the phone already has.

import { clamp, el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { symbol } from '/s/shared/symbols.js';

export const ready = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/widgets.css', onLoad: settle, onError: settle,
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

function mountSlider(node, key, { slide, buzz, deaf }) {
  const level = el('span', { class: 'level' });
  const num = el('span', { class: 'num' });
  const art = el('span', { class: 'art' });
  const label = el('span', { class: 'label' });
  node.replaceChildren(level, num, art, label);
  let audio = null;
  let on = false; // it can be moved
  let allowed = false;
  let value = 0; // the one on screen
  let drag = null; // {id, x, y, base, moving}
  let wanted = null; // still to be sent
  let sending = false;
  let quiet = 0;
  let later = 0;
  let problem = '';
  let problemTimer = 0;

  const busy = () => !!drag?.moving || sending;

  function draw() {
    if (!audio) return;
    if (!busy() && performance.now() >= quiet) value = audio.volume;
    const muted = audio.muted && !busy();
    const word = audio.hasVolume ? '' : 'Unavailable';
    const well = !allowed || !audio.hasVolume;
    node.dataset.fill = well ? 'well' : 'normal';
    node.disabled = well;
    node.toggleAttribute('data-muted', muted);
    node.toggleAttribute('data-drag', !!drag?.moving);
    node.toggleAttribute('data-problem', !!problem);
    node.style.setProperty('--level', word ? 0 : value);
    num.toggleAttribute('data-word', !!word);
    num.textContent = word || (muted ? 'Muted' : `${value}%`);
    const name = muted ? 'vol-mute' : 'volume';
    if (art.dataset.art !== name) {
      art.dataset.art = name;
      art.replaceChildren(symbol(name));
    }
    label.textContent = problem || key.label;
    node.setAttribute('aria-valuenow', value);
    node.setAttribute('aria-valuetext', problem || word || `${muted ? 'Muted, ' : ''}${value} percent`);
  }

  function say(message) {
    clearTimeout(problemTimer);
    problem = message;
    problemTimer = setTimeout(() => {
      problem = '';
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
        say(error.message);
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

  const listeners = {
    pointerdown(e) {
      if (drag || e.button !== 0 || !on || deaf()) return;
      drag = { id: e.pointerId, x: e.clientX, y: e.clientY };
      node.setPointerCapture(e.pointerId);
    },
    pointermove(e) {
      if (e.pointerId !== drag?.id) return;
      if (!drag.moving) {
        const dy = Math.abs(e.clientY - drag.y);
        if (dy < DEAD || dy <= Math.abs(e.clientX - drag.x)) return;
        Object.assign(drag, { moving: true, y: e.clientY, base: value });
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
      end();
    },
    pointercancel(e) { if (e.pointerId === drag?.id) end(); },
    lostpointercapture(e) { if (e.pointerId === drag?.id) end(); },
    // A drag that turns sideways stays a drag.
    touchmove(e) { if (drag?.moving && e.cancelable) e.preventDefault(); },
    contextmenu(e) { e.preventDefault(); },
    keydown(e) {
      const step = STEPS[e.key];
      if (!step || !on) return;
      e.preventDefault();
      set(clamp(value + step, 0, 100));
    },
  };
  for (const [type, fn] of Object.entries(listeners)) node.addEventListener(type, fn, { passive: false });
  // role, aria-orientation, aria-valuemin, aria-valuemax and aria-label are set here once.
  for (const [name, fixed] of Object.entries({
    role: 'slider', 'aria-orientation': 'vertical', 'aria-valuemin': 0, 'aria-valuemax': 100, 'aria-label': key.label,
  })) node.setAttribute(name, fixed);

  return {
    update(data, may) {
      audio = data.state.audio;
      allowed = may && !key.off;
      on = allowed && audio.hasVolume && data.link === 'on';
      if (!on) end();
      draw();
    },
    destroy() {
      clearTimeout(later);
      clearTimeout(problemTimer);
    },
  };
}

// Widgets: a few lines of text each, from the state or the phone's clock.

// What needs you comes first; within one status the later start.
const ORDER = ['approval', 'question', 'waiting', 'failed', 'busy', 'done', 'idle'];
const WAITING = ORDER.slice(0, 3);
const first = (sessions) => [...sessions].sort(
  (a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status) || b.startedAt - a.startedAt,
);

const line = (tag, text, tone, n) => ({
  tag, text, tone, n,
});
const list = (...parts) => parts.filter(Boolean).join(', ');

function sessions(key, data, { openApproval, openSession, showPage, sessionsPage }) {
  const all = first(data.state.sessions);
  const count = (...statuses) => all.filter((s) => statuses.includes(s.status)).length;
  const counts = [
    ['call', 'waiting', count(...WAITING)],
    ['busy', 'working', count('busy')],
    ['bad', 'failed', count('failed')],
    ['ok', 'done', count('done')],
  ].filter(([, , n]) => n);
  if (!counts.length && count('idle')) counts.push([undefined, 'idle', count('idle')]);
  const lines = counts.map(([tone, word, n]) => line('p', ` ${word}`, tone, n));
  return {
    lines: [...(lines.length ? lines : [line('p', 'No sessions')]), key.h === 2 && line('small', key.label)],
    lamp: counts[0]?.[0],
    tap() {
      const approval = data.approvals.items[0];
      const waiting = all.find((s) => WAITING.includes(s.status));
      const page = sessionsPage();
      if (approval) openApproval(approval.id);
      else if (waiting) openSession(waiting.id);
      else if (page) showPage(page);
      else if (all.length) openSession(all[0].id);
    },
  };
}

function age(ms) {
  const min = Math.floor(ms / 60000);
  if (min < 1) return 'just now';
  return min < 60 ? `${min} min ago` : `${Math.floor(min / 60)} h ago`;
}

const OPS = {
  merge: 'Merging', rebase: 'Rebasing', 'cherry-pick': 'Cherry-pick', revert: 'Reverting', bisect: 'Bisecting',
};

const upTo99 = (n) => (n > 99 ? '99+' : n);
const some = (n, word) => n > 0 && `${upTo99(n)} ${word}`;

const SHORT = { 'Checks failed': 'Checks fail', 'Tests failed': 'Tests fail' };

// The state of the checks. On a narrow key the note tells of failed ones.
function checks({ passed, failed, running }, wide) {
  if (failed) return wide && line('p', `Checks: ${some(failed, 'failed')}`, 'bad');
  if (running) return line('p', wide ? `Checks: ${some(running, 'running')}` : 'Checking', 'busy');
  return passed > 0 && line('p', wide ? `Checks: ${some(passed, 'passed')}` : 'Checks OK', 'ok');
}

function git(key, data, { openSession, now }) {
  // A first try that failed has left no values.
  const session = first(data.state.sessions).find((s) => s.repo && (s.repo.at || !s.repo.failed)
    && (!key.ref || s.in === key.ref));
  if (!session) {
    return { lines: [line('p', key.w === 2 ? 'No Git status' : 'No Git'), key.ref && line('small', key.ref)] };
  }
  const { repo, note } = session;
  const {
    branch, op, conflicts, changed, untracked, ahead, behind, upstream, pr,
  } = repo;
  const wide = key.w === 2;
  const ran = ['open', 'draft'].includes(pr?.state) && checks(pr, wide);
  // The number says more than the note, where there is room for it.
  const instead = note === 'Checks failed' && wide && ran;
  const files = some(changed, 'changed') || some(untracked, wide ? 'untracked' : 'new') || (!conflicts && 'No changes');
  const apart = [some(ahead, 'ahead'), some(behind, 'behind')];
  let remote = wide ? [list(...apart)] : apart;
  if (!upstream) remote = [wide && branch && 'No upstream'];
  const lines = [
    conflicts ? line('p', some(conflicts, conflicts > 1 ? 'conflicts' : 'conflict'), 'bad')
      : instead || (note && line('p', wide ? note : SHORT[note] ?? note, 'bad')),
    op && line('p', OPS[op]),
    files && line('p', files),
    ...remote.map((text) => text && line('p', text)),
    pr && line('p', wide ? `PR ${pr.number}, ${pr.state}` : `PR ${pr.state === 'open' ? pr.number : pr.state}`),
    (conflicts || !instead) && ran,
  ];
  const since = now() - repo.at;
  const old = repo.failed || since > 600000;
  return {
    lines: [
      line('b', branch || `At ${repo.commit}`),
      ...lines,
      line('small', old ? age(since) : key.ref || session.project),
    ],
    lamp: (note || conflicts > 0) && 'bad',
    old,
    tap: () => openSession(session.id),
  };
}

function clock() {
  const date = new Date();
  const time = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' }).formatToParts(date)
    .filter(({ type }) => type === 'hour' || type === 'minute').map(({ value }) => value).join(':');
  const day = date.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric' });
  return { lines: [line('b', time), line('p', day)] };
}

// A limit of a week and one of five hours are told apart by these.
const kind = (window) => (window.kind === '5h' ? '5 h' : `${window.kind[0].toUpperCase()}${window.kind.slice(1)}`);
const OLD = 30 * 60000; // ms after which a reading shows its age

// A reset today is a time, one within six days a weekday, a later one a date. A
// narrow key has no room for weekday and time.
function until(ms, time, wide) {
  const date = new Date(ms);
  const clock = date.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  if (date.toDateString() === new Date(time).toDateString()) return `until ${clock}`;
  if (ms - time > 6 * 86400000) return `until ${date.toLocaleDateString([], { day: 'numeric', month: 'short' })}`;
  const day = date.toLocaleDateString([], { weekday: 'short' });
  return `until ${wide ? `${day} ${clock}` : day}`;
}

function usage(key, data, { now }) {
  const agent = key.ref === 'codex' ? 'Codex' : 'Claude';
  const time = now();
  // Never a limit after its reset. They come the shorter window first.
  const windows = (data.state.usage ?? []).filter((w) => w.agent === key.ref && w.resetsAt > time);
  if (!windows.length) {
    return { lines: [line('p', 'Unknown'), line('small', agent)], said: `${agent} limits: unknown` };
  }
  const since = time - Math.max(...windows.map((w) => w.at));
  const old = since > OLD;
  const wide = key.w === 2;
  const large = wide && key.h === 2;
  const flat = wide && key.h === 1;
  const row = flat || windows.length > 2 && large; // name and number side by side
  // Where not all have room, those most used show, in their usual order.
  const room = large ? 3 : key.w * key.h;
  const top = [...windows].sort((a, b) => b.used - a.used).slice(0, room);
  const shown = windows.filter((w) => top.includes(w));
  const tone = (w) => (w.used >= 90 ? 'bad' : undefined);
  const bar = (w) => ({
    tag: 'span', cls: 'bar', tone: tone(w), value: w.used, kids: [line('i')],
  });
  const lines = shown.flatMap((w) => {
    const end = until(w.resetsAt, time, wide && !row);
    const name = large ? `${kind(w)}, ${end}` : kind(w);
    return row
      ? [{ tag: 'p', cls: 'pair', kids: [line('span', name), line('span', `${w.used}%`, tone(w))] }, bar(w)]
      : [line('b', `${w.used}%`, tone(w)), line('p', name), bar(w),
        !wide && key.h === 2 && { ...line('p', end), cls: 'until' }];
  });
  const said = windows.map((w) => `${kind(w).toLowerCase()} ${w.used} percent used ${until(w.resetsAt, time, true)}`);
  if (old) said.push(age(since));
  return {
    lines: [...lines, old ? line('small', age(since)) : !flat && line('small', agent)],
    lamp: shown.some(tone) && 'bad',
    old,
    said: `${agent} limits: ${said.join(', ')}`,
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
};
const brief = (text, key) => (key.w === 2 ? text : BRIEF[text] ?? text);
// A message as last line. Read aloud, it is whole.
const message = (text, key) => ({ ...line('small', brief(text, key)), full: text });

function script(key, data, { now }, may) {
  const why = may ? key.off && 'Switched off' : 'Not allowed';
  if (why) return { lines: [{ ...message(why, key), tag: 'p' }, line('small', key.label)], well: true };
  const view = data.widgets?.items[key.id];
  if (!view) return { lines: [line('p', 'Waiting'), line('small', key.label)] };
  const [head, ...rest] = view.lines;
  const since = now() - view.at;
  const old = !!view.error || (view.at > 0 && since > OLD_SCRIPT(key));
  const lines = head === undefined
    ? [!view.error && line('p', key.ref ? 'Waiting' : 'Tap to run')]
    : [{ tag: 'b', text: head, cls: head.length <= 5 ? 'big' : undefined, tone: view.state },
      view.value !== undefined && { tag: 'span', cls: 'bar', tone: view.state, value: view.value, kids: [line('i')] },
      ...rest.map((text) => line('p', text))];
  return {
    lines: [...lines, view.error ? message(view.error, key) : line('small', old ? age(since) : key.label)],
    lamp: (view.error || view.state === 'bad') ? 'bad' : (view.running && 'busy') || (view.state === 'ok' && !old && 'ok'),
    old,
  };
}

const WIDGETS = {
  sessions, git, clock, usage, script,
};

// A kind this page doesn't know: the page is older than the program.
const newer = (key) => ({
  lines: [line('p', key.w === 2 ? 'Reload this page' : 'Reload')], tap: () => location.reload(),
});

// One timer for all widgets: at each full minute of the phone's clock, and when
// the page shows again. It redraws clocks and ages.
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

// The node of a line. A bar has its value, a pair its two parts.
function build({
  tag, text, tone, n, cls, value, kids,
}) {
  const node = el(tag, { class: cls, 'data-tone': tone }, n && el('b', {}, n), text, kids?.map(build));
  if (value !== undefined) node.style.setProperty('--value', value);
  return node;
}

function mountWidget(node, key, name, tools) {
  const runs = name === 'script'; // a tap runs a command
  const facts = el('span', { class: 'facts' });
  node.replaceChildren(el('span', { class: 'lamp' }), runs ? el('span', { class: 'fill' }) : '', facts);
  node.dataset.fill = 'normal';
  node.disabled = name === 'clock' || name === 'usage'; // nothing to tap, but they keep their surface
  node.toggleAttribute('data-holdable', runs && !!key.hold);
  let data = null;
  let may = false;
  let drawn = ''; // what the content was made from
  let tap;
  let note = ''; // takes the last line's place
  let noteTimer;

  function draw() {
    if (!data) return;
    const view = (WIDGETS[name] ?? newer)(key, data, tools, may);
    tap = view.tap;
    const lines = view.lines.filter(Boolean);
    if (note) lines[lines.length - 1] = message(note, key);
    const lamp = view.lamp || 'none';
    const mark = JSON.stringify([lines, lamp, !!view.old, view.said, !!view.well]);
    if (mark === drawn) return;
    drawn = mark;
    node.dataset.lamp = lamp;
    const well = !!(view.well || key.off);
    node.dataset.fill = well ? 'well' : 'normal';
    if (runs || key.off) node.disabled = well;
    node.toggleAttribute('data-old', !!view.old);
    facts.replaceChildren(...lines.map(build));
    // Read aloud: all lines, a bar's value, the last line; the label only once.
    const rank = (l) => (l.tag === 'small' ? 2 : Number(l.value !== undefined));
    const said = [...lines].sort((a, b) => rank(a) - rank(b))
      .filter((l) => l.tag !== 'small' || l.text !== key.label)
      .map((l) => (l.value === undefined ? `${l.n ?? ''}${l.full ?? l.text}` : `${l.value} percent`));
    node.setAttribute('aria-label', view.said ?? `${key.label}: ${said.join(', ')}`);
  }

  function say(message, ms) {
    clearTimeout(noteTimer);
    note = message;
    draw();
    if (ms) noteTimer = setTimeout(say, ms, '');
  }

  const run = (held) => tools.press(key.id, held).catch((error) => {
    say(error.message, 3000);
    tools.buzz('fail');
  });

  // Like the deck's keys, deaf after the page has moved by itself.
  const enabled = () => data?.link === 'on' && node.dataset.fill !== 'well' && !(runs && tools.deaf());
  node.addEventListener('pointerdown', (e) => {
    if (e.button === 0 && enabled()) tools.buzz('down');
  });
  const press = runs && key.hold ? {
    onHold: () => {
      tools.buzz('hold');
      run(true);
    },
    onEarly: () => say('Hold to run', 1200),
  } : { onTap: () => (runs ? run(false) : tap?.()) };
  const detach = attachPress(node, { ...press, enabled });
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
  const slider = key.kind === 'slider.volume';
  const [, name] = key.kind.split('.'); // widget.<name>
  node.dataset.live = slider ? 'slider' : name;
  return slider ? mountSlider(node, key, tools) : mountWidget(node, key, name, tools);
}
