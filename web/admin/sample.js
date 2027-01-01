// The sample deck of the Style view, the same for everybody: a request, a lit key, a failed one, one that is off, a
// hold, a slider and live tiles. It is a picture, drawn with the phone's own parts from readings that are made up.

import { el } from '/s/shared/dom.js';
import { makeCard } from '/s/shared/card.js';
import { makeKey, paintKey } from '/s/shared/key.js';
import { bringTiles } from './face.js';

const PROFILE = { name: 'Work' };
const PAGES = [
  { id: 'desk', name: 'Desk', keys: Array(11) },
  { id: 'apps', name: 'Apps', keys: Array(11) },
  { id: 'sessions', name: 'Sessions', kind: 'sessions' },
];
const nothing = () => {};
const done = () => Promise.resolve();

// A key at its number, as the phone would paint it.
function key(n, view) {
  const node = makeKey();
  paintKey(node, { n, ...view });
  return node;
}

// What the tiles read. at is when all of it was read.
function readings(at) {
  const session = (id, status, more) => ({
    id, status, name: id, startedAt: at, ...more,
  });
  return {
    link: 'on',
    hello: { device: { may: ['approve'] } },
    approvals: { items: [] },
    widgets: null,
    state: {
      audio: { hasVolume: true, volume: 38, muted: false },
      claude: { installed: true },
      usage: [{
        agent: 'claude', kind: '5h', used: 42, at, resetsAt: at + 3600000,
      }],
      sessions: [
        session('backend', 'busy', {
          in: 'backend',
          repo: {
            at, branch: 'feature/db-migration', changed: 5, untracked: 0, ahead: 0, behind: 0, upstream: true,
            pr: {
              number: 41, state: 'open', passed: 0, failed: 1, running: 0,
            },
          },
        }),
        session('api', 'busy'), session('database', 'busy'), session('docs', 'busy'),
        session('flaky', 'failed'), session('release', 'done'),
      ],
    },
  };
}

// Puts the deck into a phone of preview.js. clock('', '12' or '24') draws its line of status; destroy() ends the
// timers of the tiles.
export function fillSample(phone) {
  const at = Date.now();
  const card = makeCard({
    deaf: () => true, on: () => false, buzz: nothing, now: () => at, clock: () => '',
  });
  // Made in the order of the deck, which is the order of the numbers. The tiles are empty until their file is here.
  const tile = (n, cls) => el('div', { class: `key ${cls}`.trim(), 'data-n': n });
  const git = tile(14, 'w2');
  const volume = tile(16, 'h2');
  const sessions = tile(20, 'w2');
  const usage = tile(24, '');
  card.node.dataset.n = 13;
  phone.grid.replaceChildren(
    card.node,
    git,
    key(15, { name: 'Mic', art: { symbol: 'mic' }, colour: 'pink', lit: true, word: 'Live' }),
    volume,
    key(17, { name: 'Run tests', art: { symbol: 'test' }, colour: 'blue', failed: true, word: 'Failed 4m', opens: true }),
    key(18, { name: 'Start web', art: { symbol: 'run' }, colour: 'sky', hold: true, word: 'Hold' }),
    key(19, { name: 'Meeting', art: { symbol: 'meet' }, colour: 'pink', lit: false, word: 'Off' }),
    sessions,
    key(21, { name: 'Push', art: { symbol: 'branch' }, colour: 'violet', hold: true, word: 'Hold' }),
    key(22, { name: 'Local site', art: { symbol: 'link' }, colour: 'teal', off: true, word: 'Off in the editor' }),
    key(23, { name: 'Lock', art: { symbol: 'lock' }, colour: 'slate', hold: true, word: 'Hold' }),
    usage,
  );
  card.paint({
    kind: 'request', id: 'sample', count: 2, title: 'Run a command', session: 'API refactor', project: 'web',
    code: 'npm test', createdAt: at - 22000, expiresAt: at + 38000,
  });

  const mounted = [];
  let gone = false;
  const tools = {
    openApproval: nothing, openSession: nothing, showPage: nothing, sessionsPage: () => null, now: () => at,
    reason: () => false, guard: () => (run) => run, press: done, doubt: nothing, deaf: () => true, buzz: nothing,
    clock: () => '', clockParts: () => [], slide: done,
  };
  bringTiles().then(({ mountLive }) => {
    if (gone) return;
    const data = readings(at);
    for (const [node, of] of [
      [git, { id: 'git', kind: 'widget.git', label: 'Git', w: 2, ref: 'backend' }],
      [volume, { id: 'volume', kind: 'slider.volume', label: 'Volume' }],
      [sessions, { id: 'sessions', kind: 'widget.sessions', label: 'Sessions', w: 2 }],
      [usage, { id: 'usage', kind: 'widget.usage', label: 'Usage' }],
    ]) {
      const live = mountLive(node, of, tools);
      live.update(data, true);
      mounted.push(live);
    }
    phone.fit();
  }, nothing); // without their file the tiles stay empty

  return {
    clock(chosen) {
      phone.frame({
        profile: PROFILE, pages: PAGES, current: 'desk', host: 'MacBook', clock: chosen,
      });
    },
    destroy() {
      gone = true;
      for (const live of mounted) live.destroy();
    },
  };
}
