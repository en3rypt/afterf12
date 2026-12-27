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

function mountSlider(node, key, { slide, buzz }) {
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
    node.style.setProperty('--level', word ? 0 : value);
    num.toggleAttribute('data-word', !!word);
    num.textContent = word || (muted ? 'Muted' : `${value}%`);
    const name = muted ? 'vol-mute' : 'vol-up';
    if (art.dataset.art !== name) {
      art.dataset.art = name;
      art.replaceChildren(symbol(name));
    }
    label.textContent = problem || key.label;
    node.setAttribute('aria-valuenow', value);
    node.setAttribute('aria-valuetext', word || `${muted ? 'Muted, ' : ''}${value} percent`);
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
      if (drag || e.button !== 0 || !on) return;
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
      allowed = may;
      on = may && audio.hasVolume && data.link === 'on';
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
const some = (n, word) => n > 0 && `${n} ${word}`;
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
  const lines = counts.slice(0, key.w * key.h === 1 ? 3 : 4)
    .map(([tone, word, n]) => line('p', ` ${word}`, tone, n));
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
  const min = Math.floor(Math.max(ms, 0) / 60000);
  return min < 60 ? `${min} min ago` : `${Math.floor(min / 60)} h ago`;
}

function git(key, data, { openSession, now }) {
  const session = first(data.state.sessions).find((s) => s.repo && (!key.ref || s.in === key.ref));
  const repo = session?.repo;
  // A first try that failed has left no values.
  if (!repo || (repo.failed && !repo.at)) {
    return { lines: [line('p', 'No Git status'), key.ref && line('small', key.ref)] };
  }
  const {
    op, conflicts, changed, untracked, ahead, behind, pr,
  } = repo;
  const { note } = session;
  let files = some(changed, 'changed') || some(untracked, 'untracked') || 'No changes';
  if (conflicts) {
    // The note already says so on the smallest key.
    files = !(key.w * key.h === 1 && note === 'Conflicts') && `${conflicts} conflict${conflicts > 1 ? 's' : ''}`;
  }
  // How many lines fit between the branch and the project.
  let room = key.w;
  if (key.h === 2) room = key.w === 2 ? 6 : 4;
  const lines = [
    note && line('p', note, 'bad'),
    op && line('p', `${op[0].toUpperCase()}${op.slice(1)} in progress`),
    files && line('p', files),
    line('p', repo.upstream ? list(some(ahead, 'ahead'), some(behind, 'behind')) : 'No upstream'),
    pr && line('p', `PR ${pr.number}, ${pr.state}`),
    pr && line('p', list(some(pr.passed, 'passed'), some(pr.failed, 'failed'), some(pr.running, 'running'))),
  ].filter((l) => l && l.text).slice(0, room);
  const since = now() - repo.at;
  const old = repo.failed || since > 600000;
  return {
    lines: [
      line('b', repo.branch || `At ${repo.commit}`),
      ...lines,
      line('small', old ? age(since) : key.ref || session.project),
    ],
    lamp: note && 'bad',
    old,
    tap: () => openSession(session.id),
  };
}

function clock() {
  const date = new Date();
  const time = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' }).formatToParts(date)
    .filter((part) => part.type !== 'dayPeriod').map((part) => part.value).join('').trim();
  const day = date.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric' });
  return { lines: [line('b', time), line('p', day)] };
}

const WIDGETS = { sessions, git, clock };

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

function mountWidget(node, key, name, tools) {
  const facts = el('span', { class: 'facts' });
  node.replaceChildren(el('span', { class: 'lamp' }), facts);
  node.dataset.fill = 'normal';
  node.disabled = name === 'clock'; // it has nothing to tap, but keeps its surface
  let data = null;
  let drawn = ''; // what the content was made from
  let tap;

  function draw() {
    if (!data) return;
    const view = WIDGETS[name](key, data, tools);
    tap = view.tap;
    const lines = view.lines.filter(Boolean);
    const lamp = view.lamp || 'none';
    const mark = JSON.stringify([lines, lamp, !!view.old]);
    if (mark === drawn) return;
    drawn = mark;
    node.dataset.lamp = lamp;
    node.toggleAttribute('data-old', !!view.old);
    facts.replaceChildren(...lines.map(({
      tag, text, tone, n,
    }) => el(tag, { 'data-tone': tone }, n && el('b', {}, n), text)));
    node.setAttribute('aria-label', `${key.label}: ${[...facts.children].map((c) => c.textContent).join(', ')}`);
  }

  const enabled = () => data?.link === 'on';
  node.addEventListener('pointerdown', (e) => {
    if (e.button === 0 && enabled()) tools.buzz('down');
  });
  const detach = attachPress(node, { onTap: () => tap?.(), enabled });
  const stop = every(draw);

  return {
    update(next) {
      data = next;
      draw();
    },
    destroy() {
      stop();
      detach();
    },
  };
}

export function mountLive(node, key, tools) {
  const [group, name] = key.kind.split('.'); // slider.volume or widget.<name>
  node.dataset.live = group === 'slider' ? group : name;
  return group === 'slider' ? mountSlider(node, key, tools) : mountWidget(node, key, name, tools);
}
