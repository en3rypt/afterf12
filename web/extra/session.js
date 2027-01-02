// One session: what is known about its work, and what this phone can do with it. The program checks every press; the
// page only says what will be allowed. A press is sent once, and what came of it stands in its button.

import {
  agent, button, holdButton, note, outcome, page, reading, ready as framed, say,
} from '/s/extra/frame.js';
import { SECURE } from '/s/phone/pair.js';
import { headed, named } from '/s/shared/card.js';
import { el } from '/s/shared/dom.js';
import { mark } from '/s/shared/symbols.js';

const styled = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/sessions.css', onLoad: settle, onError: settle,
  }));
});
export const ready = Promise.all([framed, styled]);

const NAMES = 10; // names of checks, at most
const DID = 2000; // ms for which a button says what it did
const NOT_ALLOWED = 'Not allowed on this phone';
const REVIEW = { approved: 'approved', changes: 'changes requested', required: 'review required' };
// status: the word, its sign, the word's class, the sign's colour
const HEADS = {
  approval: ['Needs you', 'dot', 'fr-needs', 'need'],
  question: ['Needs you', 'dot', 'fr-needs', 'need'],
  waiting: ['At the computer', 'ring', 'fr-needs', 'need'],
  busy: ['Working', 'dot', 'fr-busy', 'busy'],
  failed: ['Failed', 'cross', 'fr-bad'],
  done: ['Done', 'tick', 'fr-ok'],
  idle: ['Idle', 'ring', 'fr-weak', 'ink-3'],
};
// Why a fact is missing, as the program says it.
const GIT = {
  off: 'Not read. Git status is off on the computer.',
  none: 'No Git in this folder',
  many: 'Not read. Too many folders are open.',
  wait: 'Not read yet',
};
const PULL = {
  off: 'Not read. GitHub is off on the computer.',
  tool: 'Not read. The GitHub tool is missing on the computer.',
  signedout: 'Not read. GitHub is signed out on the computer.',
  failed: 'Not read. GitHub didn\'t answer.',
  elsewhere: 'Not on GitHub',
  wait: 'Not read yet',
  none: 'None yet',
};
const SPANS = {
  '5h': 'the 5 h limit', day: 'the day', week: 'the week', month: 'the month', spend: 'the spend limit',
};

function ago(ms) {
  const min = Math.floor(ms / 60000);
  if (min < 1) return 'just now';
  if (min < 60) return `${min} min ago`;
  if (min < 1440) return `${Math.floor(min / 60)} h ago`;
  const days = Math.floor(min / 1440);
  return `${days} ${days === 1 ? 'day' : 'days'} ago`;
}
const lasted = (ms) => ago(ms).replace(' ago', '');
const list = (...parts) => parts.filter(Boolean).join(', ');
const count = (n, word) => n > 0 && `${n} ${word}`;

const row = (name, ...kids) => el('div', {}, el('dt', {}, name), el('dd', {}, ...kids));
const more = (text) => text && el('span', { class: 'se-more' }, text);
const weak = (text) => el('span', { class: text.startsWith('Not read') ? 'fr-weak' : null }, text);
const bad = (...kids) => el('span', { class: 'fr-bad' }, mark('cross'), ...kids);

// A control that can't be used is flat, and a small line says why.
function flat(kind, label, why, icon) {
  const node = button(`${kind} fr-dim`, label, { onTap: () => {} }, { small: why, icon });
  node.querySelector('small').classList.add('se-why');
  node.disabled = true;
  return node;
}

// Puts these nodes, and no others, into parent. What stays is not taken out. Says whether anything moved.
function arrange(parent, nodes) {
  let moved = false;
  nodes.forEach((node, i) => {
    if (parent.children[i] === node) return;
    parent.insertBefore(node, parent.children[i] ?? null);
    moved = true;
  });
  while (parent.children.length > nodes.length) {
    parent.lastChild.remove();
    moved = true;
  }
  return moved;
}

// What a node holds is written anew only when it says something else.
function fill(node, next) {
  const wanted = node.cloneNode(false);
  wanted.append(...next);
  if (!node.isEqualNode(wanted)) node.replaceChildren(...wanted.childNodes);
}

export function mount(box, tools, { id }) {
  let session; // as last heard
  let finished = null; // when it finished, if this page has seen it done: "seen" makes it idle at once
  let seenAt = 0; // when it was last in the list
  let titled = ''; // what the bar says
  let detail = null; // the title and the names of the checks of the pull request
  let asked = ''; // the pull request they were asked for
  let drawn = false; // the buttons have been on the screen
  let shown; // the live page or the ended one
  let gone = false;
  const busy = new Set(); // what is under way: nothing is sent twice
  const slots = new Map(); // a control's name → its form and its node
  const did = new Map(); // a button → the timer that gives it its mark back

  const frame = page(box, tools, { title: 'Session' });
  const head = el('div', { class: 'se-head' });
  const facts = el('dl', { class: 'se-facts' });
  const part = reading(undefined, {}, facts);
  const back = note('ask', 'To take it back, end the session at the computer.');
  const sheet = el('div', { class: 'sheet' }, head, part.node);
  const side = el('div', { class: 'fr-col se-col' });

  // Gives a button its own mark back.
  function unsaid(node) {
    const old = did.get(node);
    if (!old) return;
    clearTimeout(old.timer);
    old.tick.replaceWith(old.icon);
    node.classList.remove('se-did');
    did.delete(node);
  }

  // The tick and the words of what was done, for a moment.
  function said(node, text) {
    unsaid(node);
    const icon = node.querySelector(':scope > svg');
    const tick = mark('tick');
    tick.classList.add('fr-ok');
    icon.replaceWith(tick);
    node.classList.add('se-did');
    outcome(node, text, { ms: DID });
    did.set(node, { icon, tick, timer: setTimeout(() => unsaid(node), DID) });
  }

  // One touch, one request. The button says what came of it: a failure with the program's own sentence.
  async function send(op, node, done, held = false) {
    if (busy.has(op)) return;
    busy.add(op);
    try {
      await tools.act('/api/session', { sessionId: id, op, held });
      if (done) said(node, done);
      // A stop has no words of its own: the button that takes its place says them, and they are read out.
      else frame.node.querySelector(':scope > .fr-sr').textContent = 'Stops at the next step';
    } catch (error) {
      unsaid(node);
      outcome(node, error.message, { bad: true });
    }
    busy.delete(op);
  }

  // A control is made anew only when its form changes, so that what it says stays on it.
  function control(name, form, make) {
    let slot = slots.get(name);
    if (slot?.form !== form) slots.set(name, slot = { form, node: make() });
    return slot.node;
  }

  // The title and the checks are only for a phone that may read, over an encrypted connection. They are asked again when
  // the pull request changes.
  async function ask() {
    const pr = session.repo?.pr;
    const want = pr && SECURE && tools.can('read') ? JSON.stringify(pr) : '';
    if (want === asked || (want && tools.data().link !== 'on')) return;
    // Nothing of another pull request, or without the right, stays.
    if (!want || JSON.parse(asked || '{}').number !== pr.number) detail = null;
    asked = want;
    if (!want) return;
    let answer = null;
    try {
      answer = await tools.get(`/api/repo?id=${encodeURIComponent(id)}`);
    } catch { /* refused or not reached: no title and no names */ }
    if (asked !== want || gone) return;
    detail = answer;
    paint();
  }

  function headOf(theirs) {
    // Opening it was what made it idle: the page goes on saying that it is done, and since when.
    const seen = session.status === 'idle' && finished !== null;
    const status = seen ? 'done' : session.status;
    const since = seen ? finished : session.since;
    const [word, sign, cls, tone] = HEADS[status] ?? HEADS.idle;
    let icon;
    if (tone) {
      icon = el('i', { class: sign === 'ring' ? 'fr-dot se-ring' : 'fr-dot' });
      icon.style.setProperty('--d', `var(--${tone})`);
    } else {
      icon = mark(sign);
    }
    const lapse = since ? tools.now() - since : null;
    const several = theirs.length > 1 && `${theirs.length} requests`;
    const detailOf = {
      approval: () => several || (theirs.length ? headed(theirs[0].title) : 'A request'),
      question: () => several || 'A question',
      waiting: () => lapse !== null && lasted(lapse),
      busy: () => lapse !== null && lasted(lapse),
      failed: () => lapse !== null && ago(lapse),
      done: () => lapse !== null && ago(lapse),
    }[status]?.();
    return [el('h1', { class: cls }, icon, word), detailOf && el('span', { class: 'se-detail' }, detailOf)].filter(Boolean);
  }

  // The rows of what is known. rules: what was allowed for this session.
  function factsOf(rules) {
    const time = tools.now();
    const { repo, test, missing } = session;
    const rows = [];
    if (rules.length) {
      rows.push(row('Allowed', rules.map(({ label }) => el('div', {},
        el('code', {}, el('bdi', {}, label)), more('until this session ends')))));
    }
    if (GIT[missing?.git]) rows.push(row('Git', weak(GIT[missing.git])));
    if (repo) {
      const known = repo.at > 0; // 0: there are no older values
      const op = repo.op && `${repo.op[0].toUpperCase()}${repo.op.slice(1)} in progress`;
      if (known) {
        rows.push(row(
          'Branch',
          repo.branch ? el('code', {}, el('bdi', {}, repo.branch)) : el('span', {}, `At commit ${repo.commit}`),
          more(list(count(repo.ahead, 'ahead'), count(repo.behind, 'behind'),
            repo.branch && !repo.upstream && 'no upstream', repo.worktree && 'worktree', op)),
        ));
      } else if (op) {
        rows.push(row('Branch', op));
      }
      if (known) {
        const { conflicts, changed, untracked } = repo;
        const rest = list(!conflicts && !changed && !untracked && 'No changes', count(changed, 'changed'),
          count(untracked, 'untracked'), count(repo.stash, 'stashed'),
          (repo.failed || time - repo.at > 10 * 60000) && `as of ${ago(time - repo.at)}`);
        rows.push(row('Files', conflicts > 0
          ? [bad(count(conflicts, conflicts > 1 ? 'conflicts' : 'conflict')), more(rest)] : rest));
      } else if (repo.failed) {
        rows.push(row('Git', el('span', { class: 'fr-weak' }, 'Git status isn\'t available')));
      }
      const { pr } = repo;
      if (pr) {
        // It is asked every 10 minutes, so an age shows only when that fails.
        const state = list(String(pr.number), pr.state, REVIEW[pr.review], pr.conflicts && 'has conflicts',
          pr.at > 0 && time - pr.at > 20 * 60000 && ago(time - pr.at));
        rows.push(row('Pull request', detail?.title && el('div', {}, el('bdi', {}, detail.title)), el('div', {}, state)));
        const failed = count(pr.failed, 'failed');
        const others = list(count(pr.passed, 'passed'), count(pr.running, 'running'));
        // They come failed first, then running.
        const checks = (detail?.checks ?? []).filter((c) => c.state !== 'passed').slice(0, NAMES);
        rows.push(row(
          'Checks',
          failed ? [bad(failed), more(others)] : others || 'No checks',
          checks.map((c) => el('div', {}, el('bdi', {}, c.name), `: ${c.state}`)),
        ));
      } else if (PULL[missing?.pull]) {
        rows.push(row('Pull request', weak(PULL[missing.pull])));
      }
    }
    let ran = 'None yet';
    if (test) {
      const edited = test.edited ? ', before the latest edits' : '';
      ran = test.ok
        ? el('span', {}, el('bdi', {}, test.name), ` passed ${ago(time - test.at)}${edited}`)
        : bad(`Last run failed ${ago(time - test.at)}: `, el('bdi', {}, test.name), edited);
    }
    rows.push(row('Last test', ran));
    // The agent's limits: never after a reset, with their age after 30 minutes.
    const windows = (tools.data().state.usage ?? []).filter((w) => w.agent === session.source && w.resetsAt > time);
    if (windows.length) {
      const used = windows.map((w) => `${w.used}% of ${SPANS[w.kind] ?? 'the limit'}`);
      const since = time - Math.max(...windows.map((w) => w.at));
      if (since > 30 * 60000) used.push(ago(since));
      rows.push(row('Usage', used.join(', ')));
    }
    return rows;
  }

  // The request that waits, with the time that is left. One that also waits at the computer counts no time down.
  function requestButton(first) {
    const node = control('request', `${first.id} ${!!first.both}`, () => {
      const made = button('fr-b fr-act fr-need se-wide', 'Read the request', {
        onTap: () => tools.openApproval(first.id),
      }, { icon: 'go', net: true });
      if (!first.both) made.append(el('span', { class: 'se-code' }));
      return made;
    });
    const time = node.querySelector('.se-code');
    if (time) {
      const left = Math.max(0, Math.ceil((first.expiresAt - tools.now()) / 1000));
      const text = `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`;
      if (time.textContent !== text) time.textContent = text;
    }
    return node;
  }

  function stopButton() {
    if (session.stopping) {
      return control('stop', 'stopping', () => {
        const node = button('fr-b fr-act fr-dim se-wide', 'Stops at the next step', { onTap: () => {} }, { icon: 'stop' });
        node.disabled = true;
        return node;
      });
    }
    if (!session.canStop) return null;
    if (!tools.can('sessions')) {
      return control('stop', 'not', () => flat('fr-b fr-act se-wide', 'Stop the session', NOT_ALLOWED, 'stop'));
    }
    return control('stop', 'hold', () => {
      const node = holdButton('fr-b fr-act fr-red', 'Stop the session', () => {
        if (!session.canStop || session.stopping) return;
        tools.buzz('hold');
        send('stop', node, '', true);
      }, { icon: 'stop', net: true });
      return node;
    });
  }

  function controls(theirs) {
    const keys = tools.can('keys');
    const sessions = tools.can('sessions');
    const read = tools.can('read');
    if (!keys && !sessions && !read && !theirs.length) {
      const { name = '' } = tools.data().hello?.device ?? {};
      return [control('look', name, () => el('div', { class: 'pane se-look' }, el('div', { class: 'cap' }, 'This phone'),
        el('div', {}, 'This phone may only look. To stop or answer a session, change it on the computer: Phones, then ',
          named(name, '') ? el('bdi', {}, name) : 'this phone', '.')))];
    }
    const nodes = [];
    if (theirs.length) nodes.push(requestButton(theirs[0]));

    let why = '';
    if (!read) why = NOT_ALLOWED;
    else if (!SECURE) why = 'Needs a private connection';
    nodes.push(control('talk', why, () => (why
      ? flat('fr-b fr-act', 'Conversation', why, 'talk')
      : button('fr-b fr-act', 'Conversation', { onTap: () => tools.open('talk', { id }) }, { icon: 'talk', net: true }))));

    const copies = !session.canFollow;
    nodes.push(control('prompt', `${sessions} ${copies}`, () => (sessions
      ? button('fr-b fr-act', 'Send a prompt', { onTap: () => tools.open('prompts', { id }) },
        { small: copies && 'Copies it, to paste there', icon: 'send', net: true })
      : flat('fr-b fr-act', 'Send a prompt', NOT_ALLOWED, 'send'))));

    const front = control('front', String(keys), () => {
      if (!keys) return flat('fr-b fr-act', 'Bring to the front', NOT_ALLOWED, 'front');
      const node = button('fr-b fr-act', 'Bring to the front', { onTap: () => send('jump', node, 'In front now') },
        { small: 'On the computer', icon: 'front', net: true });
      return node;
    });
    const pr = !!session.repo?.pr;
    front.classList.toggle('se-wide', !pr); // nothing stands beside it
    nodes.push(front);
    // Without a pull request there is nothing to open, and no button.
    if (pr) {
      nodes.push(control('pull', String(keys), () => {
        if (!keys) return flat('fr-b fr-act', 'Pull request', NOT_ALLOWED, 'opens');
        const node = button('fr-b fr-act', 'Pull request', { onTap: () => send('pr', node, 'Opened on the computer') },
          { small: 'Opens on the computer', icon: 'opens', net: true });
        return node;
      }));
    }

    const stop = stopButton();
    if (stop) nodes.push(stop);
    if (session.source === 'codex' && !session.canStop) {
      nodes.push(control('codex', '', () => el('div', { class: 'pane' }, 'Codex can be stopped only at the computer.')));
    }
    return nodes;
  }

  // What stands in main. Focus that was on what is gone goes to the title.
  function show(kind, ...kids) {
    const held = frame.main.contains(document.activeElement);
    shown = kind;
    frame.main.className = kind === 'live' ? 'fr-main se-one' : 'fr-main fr-side';
    frame.main.replaceChildren(...kids);
    if (held) frame.node.querySelector('h1')?.focus();
    if (drawn) frame.hush();
  }

  function ended() {
    if (shown === 'ended') return;
    const heard = 'It ended, or was silent for too long.';
    const words = say({
      title: 'This session is no longer listed',
      text: seenAt ? ['Last heard of at ', el('time', {}, tools.clock(seenAt)), `. ${heard}`] : heard,
    });
    show('ended', el('div', { class: 'sheet', role: 'status' }, words), el('div', { class: 'fr-col fr-end' },
      button('fr-b fr-prime', `Back to ${tools.backWord || 'Sessions'}`, { onTap: () => tools.back() })));
  }

  function paint() {
    const data = tools.data();
    if (gone || !data.state) return;
    const found = data.state.sessions.find((s) => s.id === id);
    if (!found) {
      ended();
      return;
    }
    const first = !session;
    session = found;
    if (found.status === 'done') finished = found.since ?? 0;
    else if (found.status !== 'idle') finished = null;
    seenAt = data.link === 'on' ? tools.now() : (data.lostAt ?? seenAt);
    // Opening a finished session says that it was seen.
    if (first && found.status === 'done' && tools.can('sessions')) {
      tools.act('/api/session', { sessionId: id, op: 'ack', held: false }).catch(() => {});
    }

    const project = session.project || '';
    const who = session.source === 'codex' ? agent(session.source) : `${agent(session.source)} Code`;
    const bar = JSON.stringify([session.name, project, who]);
    if (bar !== titled) {
      titled = bar;
      frame.title(session.name, project && el('bdi', {}, project), project ? ` · ${who}` : who);
    }
    const may = tools.can('approve');
    const theirs = may ? data.approvals.items.filter((a) => a.sessionId === id) : [];
    const rules = may ? (data.approvals.allowed ?? []).filter((rule) => rule.session === id) : [];
    fill(head, headOf(theirs));
    fill(facts, factsOf(rules));
    if (!rules.length) back.remove();
    else if (!back.isConnected) sheet.append(back);
    // The buttons change under a finger. A keyboard whose button is gone stands on the title.
    const held = side.contains(document.activeElement);
    if (arrange(side, controls(theirs)) && drawn) frame.hush();
    if (held && !side.contains(document.activeElement)) frame.node.querySelector('.ctx > h1')?.focus();
    if (shown !== 'live') show('live', sheet, side);
    drawn = true;
    ask();
  }

  paint();
  const timer = setInterval(paint, 1000); // for the time left and the ages

  return {
    update() {
      frame.update();
      paint();
    },
    destroy() {
      gone = true;
      clearInterval(timer);
      for (const node of [...did.keys()]) unsaid(node);
      part.destroy();
      frame.destroy();
    },
  };
}
