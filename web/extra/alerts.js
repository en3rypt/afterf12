// Alerts in the open page: the line in the strip and sound. It reads the status
// of sessions and sends nothing.

import { buzz, choices } from '/s/phone/feel.js';

const LONG = 30000; // ms a session must have worked for its end to alert
const SETTLE = 1500; // ms an end must last; those within it are told together
const NEEDS = ['approval', 'question', 'waiting'];
const RESTING = ['idle', 'done', 'failed'];
const WORDS = {
  approval: 'Needs approval', question: 'Question', waiting: 'At computer', failed: 'Error', done: 'Done',
};
// kind: tones, as frequency and start in seconds
const NOTES = {
  call: [[660, 0], [880, 0.14]],
  done: [[784, 0]],
  fail: [[440, 0], [330, 0.16]],
};

let audio = null;
let unlocked = false;
let pauseTimer = 0;

// Wakes the sound output and lets it sleep again soon.
async function wake() {
  audio ??= new AudioContext();
  clearTimeout(pauseTimer);
  await audio.resume();
  pauseTimer = setTimeout(() => audio.suspend(), 1500);
}

async function play(kind) {
  if (!choices.sound.on()) return;
  const asked = Date.now();
  try { await wake(); } catch { return; }
  if (Date.now() - asked > 1000) return; // allowed too late, by a later tap
  for (const [frequency, start] of NOTES[kind]) {
    const at = audio.currentTime + start;
    const tone = audio.createOscillator();
    const gain = audio.createGain();
    tone.frequency.value = frequency;
    gain.gain.setValueAtTime(0.0001, at);
    gain.gain.exponentialRampToValueAtTime(0.25, at + 0.01);
    gain.gain.exponentialRampToValueAtTime(0.0001, at + 0.22);
    tone.connect(gain).connect(audio.destination);
    tone.start(at);
    tone.stop(at + 0.24);
  }
}

// Some browsers let a page make sound only once a tap has started it.
addEventListener('pointerup', () => {
  if (unlocked || !choices.sound.on()) return;
  unlocked = true;
  wake().catch(() => { unlocked = false; });
}, true);

export function createAlerts({ can, deck, openSession, isOpen, changed }) {
  let seen = null; // session ID → {status, since}; since: when its work began, or null
  let list = [];
  const news = new Map(); // session ID → {status, at}: what it is in the line for, since when
  const ending = new Set(); // sessions that have just ended
  let endTimer = 0;

  const statusOf = (id) => seen.get(id)?.status;
  // What needs the person comes first, then what failed, then what is done.
  const rank = (status) => {
    if (NEEDS.includes(status)) return 0;
    return status === 'failed' ? 1 : 2;
  };

  function signal(kind) {
    buzz(kind);
    play(kind);
  }

  function settle() {
    endTimer = 0;
    const ended = [...ending].filter((id) => ['done', 'failed'].includes(statusOf(id)) && !isOpen(id));
    ending.clear();
    if (!ended.length) return;
    for (const id of ended) news.set(id, { status: statusOf(id), at: Date.now() });
    if (!document.hidden) signal(ended.some((id) => statusOf(id) === 'failed') ? 'fail' : 'done');
    changed();
  }

  // Takes in the sessions of a state. quiet: the page was hidden meanwhile.
  function update(sessions, quiet) {
    const first = !seen;
    const before = seen ?? new Map();
    const now = Date.now();
    let loud = false;
    seen = new Map();
    list = sessions;
    for (const { id, status } of sessions) {
      const was = before.get(id);
      const prior = was?.status ?? 'idle';
      const since = RESTING.includes(status) ? null : was?.since ?? (first ? -Infinity : now);
      seen.set(id, { status, since });
      if (first || prior === status) continue;
      if (NEEDS.includes(status)) {
        const fresh = !NEEDS.includes(prior);
        // What this phone can answer has the orange strip and its own signal. An
        // open sheet of the session shows the rest.
        if ((status === 'waiting' || !can('approve')) && !isOpen(id)) {
          news.set(id, { status, at: now });
          loud ||= fresh;
        }
      } else if (status === 'failed' || (status === 'done' && choices.done.on()
        && (quiet || (was && was.since !== null && now - was.since >= LONG)))) {
        if (quiet) news.set(id, { status, at: now });
        else ending.add(id);
      }
    }
    for (const [id, { status }] of news) if (statusOf(id) !== status) news.delete(id);
    if (loud && !quiet) signal('call');
    if (ending.size) endTimer ||= setTimeout(settle, SETTLE);
  }

  // The line for the strip, or null. items are what it tells of, the newest first
  // within each kind, and since is when the oldest of them came.
  function line() {
    if (!news.size) return null;
    const items = [...news]
      .sort(([, a], [, b]) => rank(a.status) - rank(b.status) || b.at - a.at)
      .map(([id, { status }]) => ({ id, name: list.find((s) => s.id === id).name, status }));
    const [top] = items;
    const counts = ['waiting', 'failed', 'done']
      .map((word, i) => [items.filter((item) => rank(item.status) === i).length, word]);
    return {
      text: items.length === 1 ? `${WORDS[top.status]}: ${top.name}`
        : counts.filter(([n]) => n).map(([n, word]) => `${n} ${word}`).join(', '),
      tone: ['call', 'bad', 'news'][rank(top.status)],
      items,
      since: Math.min(...[...news.values()].map((item) => item.at)),
      open() {
        news.clear();
        changed();
        // One session, or a profile without a page of them: its sheet.
        if (items.length === 1 || !deck.showSessions()) openSession(top.id);
      },
    };
  }

  return { update, line, signal, play };
}
