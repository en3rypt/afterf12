// Alerts in the open page: the line in the strip, sound, and going to the
// sessions page. It reads the status of sessions and sends nothing.

import { buzz, choices } from '/s/phone/feel.js';

const LONG = 30000; // ms a session must have worked for its end to alert
const SETTLE = 1500; // ms an end must last; those within it are told together
const CALM = 2000; // ms without a touch before the page may change
const PATIENCE = 10000; // ms in which it may still change for a request
const LINGER = 10000; // ms without a request before it changes back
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
  const news = new Map(); // session ID → the status it is in the line for
  const ending = new Set(); // sessions that have just ended
  let endTimer = 0;
  let trip = null; // {ids, until}; once on the sessions page {ids, from, at, free}
  let tripTimer = 0;

  const statusOf = (id) => seen.get(id)?.status;
  const needy = (id) => NEEDS.includes(statusOf(id));

  function signal(kind) {
    buzz(kind);
    play(kind);
  }

  function settle() {
    endTimer = 0;
    const ended = [...ending].filter((id) => ['done', 'failed'].includes(statusOf(id)) && !isOpen(id));
    ending.clear();
    if (!ended.length) return;
    for (const id of ended) news.set(id, statusOf(id));
    if (!document.hidden) signal(ended.some((id) => statusOf(id) === 'failed') ? 'fail' : 'done');
    changed();
  }

  // One step of going to the sessions page and back.
  function step() {
    tripTimer = 0;
    const now = Date.now();
    trip.ids = trip.ids.filter(needy);
    if (trip.from) {
      if (deck.spot() !== trip.at) trip = null; // the user has moved on
      else if (trip.ids.length) trip.free = 0;
      else if (!trip.free) trip.free = now;
      else if (now - trip.free >= LINGER && deck.calm(CALM)) {
        deck.goTo(trip.from);
        trip = null;
      }
    } else if (!trip.ids.length || now > trip.until) {
      trip = null;
    } else if (deck.calm(CALM)) {
      const from = deck.spot();
      const at = deck.sessionsSpot(list.find((s) => s.id === trip.ids[0]).slot);
      trip = at && at !== from && deck.goTo(at) ? { ids: trip.ids, from, at, free: 0 } : null;
    }
    if (trip) tripTimer = setTimeout(step, 500);
  }

  function visit(id) {
    if (!choices.visit.on()) return;
    trip ??= { ids: [] };
    trip.ids.push(id);
    trip.until = Date.now() + PATIENCE;
    tripTimer ||= setTimeout(step); // after the deck has drawn this state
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
          news.set(id, status);
          loud ||= fresh;
        }
        if (fresh && !quiet) visit(id);
      } else if (status === 'failed' || (status === 'done' && choices.done.on()
        && (quiet || (was && was.since !== null && now - was.since >= LONG)))) {
        if (quiet) news.set(id, status);
        else ending.add(id);
      }
    }
    for (const [id, status] of news) if (statusOf(id) !== status) news.delete(id);
    if (loud && !quiet) signal('call');
    if (ending.size) endTimer ||= setTimeout(settle, SETTLE);
  }

  // The line for the strip, or null.
  function line() {
    if (!news.size) return null;
    const ids = [...news.keys()];
    const failed = (id) => news.get(id) === 'failed';
    const top = ids.find(needy) ?? ids.find(failed) ?? ids[0];
    const { name, slot } = list.find((s) => s.id === top);
    const counts = [
      [ids.filter(needy).length, 'waiting'],
      [ids.filter(failed).length, 'failed'],
      [ids.filter((id) => news.get(id) === 'done').length, 'done'],
    ];
    return {
      text: ids.length === 1 ? `${WORDS[news.get(top)]}: ${name}`
        : counts.filter(([n]) => n).map(([n, word]) => `${n} ${word}`).join(', '),
      tone: (needy(top) && 'call') || (failed(top) && 'bad') || 'news',
      open() {
        news.clear();
        changed();
        if (ids.length === 1 || !deck.goTo(deck.sessionsSpot(slot))) openSession(top);
      },
    };
  }

  return { update, line, signal, play };
}
