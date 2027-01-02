// A request: what Claude or Codex asks, read to its end, then approved, denied or left to the computer. This page owns the
// bar, the list, the sending of an answer and the time. The reasons, what happened and a question are parts of their own.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { mark } from '/s/shared/symbols.js';
import { mountAfter } from '/s/extra/after.js';
import {
  agent, button, named, note, page, reading, ready as framed,
} from '/s/extra/frame.js';
import { mountMore } from '/s/extra/more.js';
import { mountQuestion, ready as asked } from '/s/extra/question.js';

const DEAF = 400; // ms for which nothing is taken after the page changed with no finger
const EARLY = 700; // ms from a finger coming down within which an early end is the finger's
const AGAIN = 2000; // ms after which the outcome of an answer is asked once more

// Without these rules a long line could run out of sight, so nothing is approved until they are there.
let styled = false;
const load = (href) => new Promise((settle) => {
  const link = el('link', {
    rel: 'stylesheet',
    href,
    onLoad: () => settle(true),
    onError: () => {
      link.remove();
      settle(false);
    },
  });
  document.head.append(link);
});
const rules = () => load('/s/extra/request.css').then((there) => { styled = there; });
export const ready = Promise.all([framed, asked, rules(), load('/s/extra/answer.css')]);

// By request ID, what is kept while a request waits, also when its page is closed: whether it was read, where the
// person stood and how far the text was seen (at), an answer that is under way (sending) or whose outcome is not known (sent), and what came back of the
// last one (said). A question keeps its own names beside these.
const kept = new Map();
const keptOf = (id) => {
  if (!kept.has(id)) kept.set(id, {});
  return kept.get(id);
};

const WHY = {
  harmless: 'A harmless command',
  listed: 'Not on the list of harmless commands',
  inside: "Inside this session's folder",
  outside: "Outside this session's folder",
  simple: 'Outside the list of simple changes',
  codex: 'Codex always needs a hold',
  network: 'Codex always needs a hold',
  service: 'A connected service can do more than it says',
  plan: 'Claude then starts to work',
  sandbox: "Runs without the sandbox's limits",
  search: 'Sends these words to a search service',
  hidden: 'Look at the name first',
  unknown: 'Not a request AfterF12 knows',
  dotfile: 'A hidden file or folder',
  link: "A link that leads out of this session's folder",
  secret: 'A search that can read hidden files',
  unchecked: 'A path that could not be checked',
  grants: 'This plan also allows commands',
};

// A fetch says where it goes, as the browser writes the address. One that holds a written-out character is not read as
// an address: its backslash would end the name early.
function why(item) {
  if (item.why !== 'web') return WHY[item.why] ?? '';
  let host = '';
  if (!item.hidden?.body?.length) {
    try {
      host = new URL(item.body.split('\n')[0]).host;
    } catch { /* not an address */ }
  }
  return `Sends a request to ${host || 'another computer'}`;
}

// ---- The text of a request ----

const NO_BREAK = 'No line break at the end'; // the program's line after a text that ends without one
const STEP = /^(#{1,3}|\d{1,3}\.|-) (.*)$/; // the marks of a plan that stand in the gutter, short enough to fit there
const CUT = {
  reason: 'The reason',
  folder: 'The folder',
  title: 'The name of the tool',
  session: 'The name of the session',
  agent: 'The name of the agent',
};
const HIDDEN = {
  '000A': 'is a line break',
  '0009': 'is a tab',
  '00A0': 'is a space that does not break',
  '200B': 'is a space without width',
  '200D': 'is a joint without width',
  '202E': 'turns the text around',
  FEFF: 'is a mark without width',
};

// The sign of the hidden character that was written out at a place: \uXXXX or \UXXXXXXXX.
const signAt = (text, at) => text.slice(at, at + (text[at + 1] === 'U' ? 10 : 6));

// A piece of a text with its hidden characters marked. at are their places in the whole text, from is where the piece
// begins in it.
function marked(piece, at = [], from = 0) {
  const out = [];
  let done = 0;
  for (const place of at) {
    const start = place - from;
    if (start >= done && start < piece.length) {
      const sign = signAt(piece, start);
      out.push(piece.slice(done, start), el('span', { class: 'rd-mark' }, sign));
      done = start + sign.length;
    }
  }
  out.push(piece.slice(done));
  return out;
}

// The lines of a text, each with the place where it begins.
function split(text) {
  let from = 0;
  return text.split('\n').map((line) => {
    const one = { text: line, from };
    from += line.length + 1;
    return one;
  });
}

// The folder with the home folder written short, unless a marked character is in what that would take away.
function folderOf(item) {
  const home = /^\/(?:Users|home)\/[^/]+/.exec(item.cwd)?.[0] ?? '';
  const at = item.hidden?.folder ?? [];
  if (!home || at.some((place) => place < home.length)) return [item.cwd, at];
  return [`~${item.cwd.slice(home.length)}`, at.map((place) => place - home.length + 1)];
}

// The note that says what the marked characters are.
function warning(item) {
  const found = []; // [sign, whether it stands in a name]
  const add = (text, at, name) => at?.forEach((place) => found.push([signAt(text, place), name(place)]));
  add(item.body, item.hidden?.body, (place) => {
    const start = item.body.lastIndexOf('\n', place) + 1;
    if (item.bodyKind === 'diff') return item.body.startsWith('@ ', start);
    return item.tool === 'Read' && item.bodyKind === 'text' && start === 0;
  });
  add(item.reason, item.hidden?.reason, () => false);
  add(item.cwd, item.hidden?.folder, () => true);
  if (!found.length) return null;
  const what = found.every(([, name]) => name) ? 'name' : 'text';
  const signs = [...new Set(found.map(([sign]) => sign))];
  if (signs.length > 1) {
    const worst = signs.includes('\\u202E') ? '\\u202E' : signs[0];
    return note('warn', `This ${what} holds hidden characters, such as ${worst}. They may be meant to mislead.`);
  }
  const is = HIDDEN[signs[0].slice(2)];
  return note('warn', `This ${what} holds a hidden character: ${signs[0]}${is ? ` ${is}` : ''}. It may be meant to mislead.`);
}

// What explains what follows, before the content.
function notes(item) {
  const cut = (item.cut ?? []).map((part) => {
    if (part === 'rule') return note('warn', 'The rule is too long to show whole.');
    let name = CUT[part];
    if (!name) {
      name = { command: 'The command', diff: 'The change' }[item.bodyKind] ?? 'The request';
      if (item.kind === 'plan') name = 'The plan';
    }
    return note('warn', `${name} is too long to show in full, so it can't be approved here.`);
  });
  const lines = item.body.split('\n').filter((line) => item.bodyKind !== 'diff' || (line !== NO_BREAK && !line.startsWith('@ ')));
  return [
    cut,
    item.raw && note('ask', "AfterF12 doesn't know a part of this request. You see it as it arrived."),
    item.files?.includes('replaced') && note('warn', 'The old content is not shown. All of it is replaced.'),
    item.tool === 'NotebookEdit' && item.bodyKind === 'diff' && note('warn', 'Only the new text of the cell is shown.'),
    warning(item),
    !item.truncated && lines.length > 200
      && note('ask', `${new Intl.NumberFormat('en-US').format(lines.length)} lines. You can read them here, or answer at the computer.`),
  ];
}

// The files of a change, each with its path and its lines.
function changes(item) {
  const parts = [];
  let file = 0; // the lines that name a file, in the order of item.files
  for (const line of split(item.body)) {
    if (!line.text.startsWith('@ ')) {
      if (!parts.length) parts.push({ word: '', lines: [] });
      parts.at(-1).lines.push(line);
      continue;
    }
    const word = item.files?.[file++] ?? '';
    if (word === 'moved' && parts.length) {
      const skip = '@ moved to '.length;
      parts.at(-1).to = { text: line.text.slice(skip), from: line.from + skip };
      continue;
    }
    // A name can end in the same words, so they are taken off only where the program says they are its own.
    const end = { new: ' (new)', deleted: ' (deleted)' }[word];
    const path = end && line.text.endsWith(end) ? line.text.slice(2, -end.length) : line.text.slice(2);
    parts.push({ word, path: { text: path, from: line.from + 2 }, lines: [] });
  }
  return parts;
}

const many = (n) => `${n} line${n === 1 ? '' : 's'}`;

function change(item, part) {
  const at = item.hidden?.body;
  const { lines } = part;
  const empty = !lines.length;
  const count = (sign) => lines.filter((line) => line.text.startsWith(sign)).length;
  let said;
  if (item.tool === 'NotebookEdit' && lines[0]?.text.startsWith(' cell ')) {
    const cell = lines.shift();
    said = ['cell ', marked(cell.text.slice(6), at, cell.from + 6)];
  } else if (part.word === 'new') said = `new, ${many(count('+'))}`;
  else if (part.word === 'deleted') said = el('span', { class: 'fr-bad' }, 'deleted');
  else if (part.word === 'replaced') said = many(count('+'));
  else {
    said = [count('+') && `${count('+')} added`, count('-') && `${count('-')} removed`].filter(Boolean).join(', ');
  }
  const name = (path) => el('code', {}, el('bdi', {}, marked(path.text, at, path.from)));
  return el('section', { class: 'rd-part' },
    part.path && el('div', { class: 'rd-path' }, name(part.path),
      part.to ? [el('span', {}, 'moved to'), name(part.to)] : el('span', {}, said)),
    empty && el('div', { class: 'ln' }, el('span'), el('span', {}, 'No line was changed.')),
    lines.map(({ text, from }) => {
      // The program's own line: it belongs to the change and is no line of the file.
      if (text === NO_BREAK) return el('div', { class: 'ln rd-unended' }, el('span'), el('span', {}, text));
      const sign = text && '+- '.includes(text[0]) ? text[0] : '';
      return el('div', { class: { '+': 'ln rd-add', '-': 'ln rd-del' }[sign] ?? 'ln' },
        el('span', {}, sign.trim()), el('span', {}, marked(text.slice(sign.length), at, from + sign.length)));
    }));
}

function step(item, { text, from }) {
  const found = STEP.exec(text);
  const sign = found?.[1] ?? '';
  const rest = found ? found[2] : text;
  const heading = sign.startsWith('#');
  return el('div', { class: heading ? 'rd-step rd-title' : 'rd-step' }, el('i', {}, sign),
    el(heading ? 'b' : 'span', {}, marked(rest, item.hidden?.body, from + text.length - rest.length)));
}

// The body and its end: the mark without which nothing counts as read, or where it was cut.
function content(item) {
  const at = item.hidden?.body;
  let word = { command: 'command', diff: 'change' }[item.bodyKind];
  if (!word) word = (!item.raw && item.bodyKind === 'text' && { WebFetch: 'address', WebSearch: 'search', Read: 'path' }[item.tool]) || 'request';
  if (item.kind === 'plan') word = 'plan';
  const end = item.cut?.includes('body')
    ? el('div', { class: 'rd-cut' }, 'Cut here. The rest is only on the computer.')
    // The mark is as wide as its words: under two fingers a wider one would never be whole on the screen.
    : el('div', { class: 'end' }, el('span', { 'data-end': true }, `End of the ${word}`));
  let cls = 'codebox';
  let lines;
  let digits = 1; // of the largest line number
  if (item.bodyKind === 'diff') {
    cls = 'codebox rd-diff';
    lines = changes(item).map((part) => change(item, part));
  } else if (item.bodyKind === 'command') {
    digits = String(item.body.split('\n').length).length;
    lines = split(item.body).map(({ text, from }, i) => el('div', { class: 'ln' },
      el('span', {}, String(i + 1)), el('span', {}, marked(text, at, from))));
  } else if (item.kind === 'plan' && item.bodyKind === 'text') {
    cls = 'codebox rd-plan';
    lines = split(item.body).map((line) => step(item, line));
  } else lines = el('div', { class: 'rd-raw' }, marked(item.body, at));
  const box = el('div', { class: cls }, lines, end);
  box.style.setProperty('--digits', digits);
  return box;
}

// All that is read of a request, in its order. state holds the note of an answer or of the connection.
function read(item, state) {
  const who = agent(item.source);
  const [folder, inFolder] = folderOf(item);
  const tool = /^Use (.+)$/.exec(item.title)?.[1];
  const short = item.cut?.includes('reason') && el('span', { class: 'rd-cut-in' }, 'cut here');
  return [
    el('div', { class: 'cap' }, item.agent ? [`${who}'s `, el('bdi', {}, item.agent), ' agent asks'] : `${who} asks`),
    el('div', { class: 'fr-ask' }, el('h1', {}, tool ? ['Use ', el('bdi', {}, tool)] : item.title),
      el('span', { class: 'fr-where' }, el('bdi', {}, item.project), ' · ', el('bdi', {}, marked(folder, inFolder)))),
    (item.reason || short) && el('p', { class: 'rd-why' }, el('b', {}, `${who} says:`), ' ',
      marked(item.reason, item.hidden?.reason), short),
    notes(item),
    state,
    content(item),
  ];
}

// ---- The large button ----

// The ring of a hold: its arc moves while the finger stays down (request.css).
function ringMark() {
  const draw = (tag, attrs) => {
    const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
    for (const [name, value] of Object.entries(attrs)) node.setAttribute(name, value);
    return node;
  };
  const svg = draw('svg', {
    viewBox: '0 0 32 32', fill: 'none', 'stroke-width': '3', 'stroke-linecap': 'round', 'aria-hidden': 'true',
  });
  const at = { cx: '16', cy: '16', r: '13' };
  svg.append(draw('circle', { class: 'rd-track', ...at }),
    draw('circle', { class: 'an-arc', transform: 'rotate(-90 16 16)', ...at }),
    draw('circle', { class: 'rd-dot', ...at, r: '4.5' }));
  return svg;
}

const tick = () => {
  const svg = mark('tick');
  svg.classList.add('an-check');
  return svg;
};

// wait: nothing can be pressed. release: a request that can't be approved here.
const LARGE = {
  wait: { cls: 'btn fr-wait' },
  release: { cls: 'btn fr-prime fr-grow rd-big fr-big', icon: () => mark('computer') },
  tap: { cls: 'btn go', icon: tick },
  hold: { cls: 'btn go', icon: ringMark },
};

// One element that is whichever of them now() names: { label, small, shut?, release?, hold?, plain?, act? }. What a finger
// does asks now() again, so that nothing acts on what it no longer says. plain: a question's button, which has no tick.
function large(now, { live, buzz, pressed }) {
  const node = el('button', { class: 'btn', type: 'button' });
  const label = new Text();
  const small = el('small', { 'aria-live': 'polite' });
  let kind;
  let state;
  let off = () => {};
  let early = ''; // what a finger that let go too early is told
  let timer;
  let downAt = -Infinity;

  function words() {
    const held = kind === 'hold' && node.dataset.press === 'hold';
    const said = held ? 'Keep holding' : state.label;
    const under = [held ? 'Let go to stop' : early || state.small].flat();
    if (label.data !== said) label.data = said;
    const next = el('small', {}, under.filter(Boolean).map((one) => (typeof one === 'string' ? one : one.cloneNode(true))));
    if (small.textContent !== next.textContent) small.replaceChildren(...next.childNodes);
    if (kind === 'hold') node.setAttribute('aria-label', `${said}. ${small.textContent}. Needs a hold. Activate twice.`);
    else node.removeAttribute('aria-label');
  }
  const say = (text, ms) => {
    clearTimeout(timer);
    early = text;
    if (ms) timer = setTimeout(() => say(''), ms);
    words();
  };

  const onTap = () => {
    const is = now();
    if (!is.shut && !is.hold) is.act?.();
  };
  const handlers = {
    tap: { onTap },
    release: { onTap },
    hold: {
      onHold: () => {
        const is = now();
        say('');
        if (is.shut || !is.hold) return;
        buzz('hold');
        is.act?.();
      },
      // A finger that lets go early, or the first of two activations from a keyboard.
      onEarly: () => {
        if (performance.now() - downAt < EARLY) say('You let go too early. Nothing was sent.', 1200);
        else say('Press again', 3000);
      },
      onCut: () => say(''),
    },
  };

  function paint() {
    state = now();
    let next = state.hold ? 'hold' : 'tap';
    if (state.release) next = 'release';
    if (state.shut) next = 'wait';
    if (next !== kind) {
      // Detaching ends a hold that is under way: it must not end on a button that says something else.
      off();
      off = () => {};
      kind = next;
      clearTimeout(timer);
      early = '';
      const { cls, icon } = LARGE[kind];
      node.className = cls;
      node.disabled = kind === 'wait';
      node.replaceChildren(...[!state.plain && icon?.(), label, kind !== 'release' && small].filter(Boolean));
      if (handlers[kind]) off = attachPress(node, { ...handlers[kind], enabled: live(node) });
    }
    words();
  }

  node.addEventListener('pointerdown', () => { downAt = performance.now(); });
  const watch = new MutationObserver(() => {
    words();
    pressed();
  });
  watch.observe(node, { attributeFilter: ['data-press'] });
  return {
    node,
    paint,
    destroy() {
      off();
      clearTimeout(timer);
      watch.disconnect();
    },
  };
}

// ---- The page ----

export function mount(box, tools, { id }) {
  const data = () => tools.data();
  const items = () => data().approvals.items;
  const find = (wanted) => items().find((one) => one.id === wanted);
  let item = find(id) ?? items()[0]; // the request on the screen
  if (!item) {
    tools.close();
    return { update() {}, show() {}, destroy() {} };
  }

  const turns = el('div', { class: 'fr-turn' });
  const pg = page(box, tools, { title: item.session, waits: false, turn: turns });
  let order = items().map((one) => one.id);
  let view = ''; // read, question, more or after
  let part = null; // what fills main
  let bigs = []; // the large buttons of the view
  let waits = null; // the line over the answers
  let stepped = false; // the history has an entry for the step into the reasons
  let alive = true;
  let deafUntil = 0;
  let fresh = 0; // requests that came in the last seconds
  let freshTimer;
  const again = new Set(); // the next questions about answers whose outcome is not known
  let lostSeen;

  const hush = () => {
    deafUntil = performance.now() + DEAF;
    pg.hush();
  };
  const live = (node) => () => !node.disabled && performance.now() >= deafUntil;

  // Where an answer to a request stands: '' while one can be given.
  function stateOf(of) {
    const k = keptOf(of.id);
    if (k.sent) return 'unsure';
    if (k.sending) return 'sending';
    return data().link === 'on' ? '' : 'away';
  }
  const free = (of) => !stateOf(of) && !!find(of.id) && tools.can('approve');
  const lostAt = () => data().lostAt ?? (lostSeen ??= tools.now());
  const time = (at) => el('time', {}, tools.clock(at));
  // The computer's name at the start of a sentence.
  const computer = () => (named(data().host, '') ? el('bdi', {}, data().host) : 'The computer');

  // ---- Sending, and what becomes of it ----

  // The one place an answer leaves from. It is sent once: nothing here sends it a second time. It never throws, and
  // returns the error of an answer that was not taken.
  async function send(of, decision, more = {}) {
    const k = keptOf(of.id);
    const now = find(of.id);
    const allows = decision === 'allow' || decision === 'always' || decision === 'answer';
    if (k.sending || k.sent) return;
    if (data().link !== 'on') return;
    if (!now || !tools.can('approve')) return;
    if (allows && (!k.read || !styled)) return;
    if (allows && now.truncated) return;
    const how = howOf(decision, more);
    k.sending = true;
    k.said = '';
    hush();
    refresh();
    let failed;
    try {
      await tools.act('/api/approval', {
        id: of.id, decision, held: false, ...more,
      });
    } catch (error) {
      failed = error;
    }
    k.sending = false;
    if (!failed) {
      happened(of, how);
    } else if (failed.code === 'gone') {
      wentAway(of);
    } else if (failed.code === 'unsure') {
      k.sent = { rid: failed.rid, at: failed.at, how };
      hush();
      settle(of);
    } else if (failed.code !== 'offline') {
      k.said = 'refused';
      hush();
    }
    refresh();
    return failed;
  }

  // What the page of what happened is told about this phone's own answer.
  function howOf(decision, { interrupt, reasonId, answers }) {
    if (decision === 'release') return { state: 'handed' };
    let choice = decision;
    if (decision === 'deny' && interrupt) choice = 'stop';
    else if (decision === 'deny' && reasonId) choice = 'reason';
    return {
      state: 'phone',
      choice,
      reason: data().approvals.reasons?.find((one) => one.id === reasonId)?.text,
      labels: answers && Object.values(answers),
      allows: decision === 'allow' || decision === 'always',
    };
  }

  async function lookUp(of) {
    try {
      const { state, choice } = await tools.get(`/api/request?id=${encodeURIComponent(of.id)}`);
      return { state, choice };
    } catch (error) {
      return { state: { notfound: 'none', forbidden: 'forbidden' }[error.code] ?? 'failed' };
    }
  }

  // The request left the list, or the computer no longer takes an answer for it.
  async function wentAway(of) {
    const k = keptOf(of.id);
    if (k.asking) return;
    k.asking = true;
    const how = await lookUp(of);
    k.asking = false;
    if (k.sending || k.sent || how.state === 'waits') return;
    happened(of, how.state === 'failed' ? { state: 'none' } : how);
  }

  // Asks what became of an answer whose outcome is not known. No control answers until this knows.
  async function settle(of) {
    const k = keptOf(of.id);
    clearTimeout(k.again);
    if (!k.sent || k.asking || k.lost || data().link !== 'on') return;
    k.asking = true;
    const { sent } = k;
    const end = await tools.settle(sent);
    let how = null; // what happened, once that is known
    let back = ''; // why the buttons are there again
    let lost = false;
    let retry = false;
    if (end === 'unsent') back = 'unarrived';
    else if (end === 'unknown') retry = true;
    else if (end === 'never' || end.answer?.error === 'gone') {
      const found = await lookUp(of);
      if (found.state === 'waits') back = 'unarrived';
      else if (found.state === 'failed') retry = true;
      else if (found.state === 'none' && end === 'never') lost = true;
      else how = found;
    } else if (end.ok) how = sent.how;
    else back = 'refused';
    k.asking = false;
    if (retry) {
      if (alive) {
        k.again = setTimeout(() => settle(of), AGAIN);
        again.add(k.again);
      }
      return;
    }
    if (lost) k.lost = true;
    else k.sent = null;
    if (back) k.said = back;
    if (!alive) return;
    hush();
    if (how) happened(of, how);
    else refresh();
  }

  // ---- The views ----

  // The button that was pressed can be gone with its view: then the reader is put on the title.
  function heed() {
    if (!pg.node.contains(document.activeElement)) pg.bar.querySelector('h1')?.focus({ preventScroll: true });
  }

  // The way back of a step leads to the request.
  function way(word) {
    const leaveButton = pg.bar.querySelector('.back');
    leaveButton?.setAttribute('aria-label', `Back to ${word}`);
    leaveButton?.querySelector('bdi').replaceChildren(word);
  }

  function leave() {
    part?.destroy();
    part = null;
    for (const one of bigs.splice(0)) one.destroy();
    waits = null;
    pg.main.classList.remove('req');
    pg.main.replaceChildren();
    // Where a low window scrolls the page as a whole, the next view begins at its top: else its lines would have gone by.
    pg.node.scrollTop = 0;
    if (view === 'more') way(tools.backWord || 'Back');
  }

  // The page of what happened, for the request that is on the screen. It stays until a touch.
  function happened(of, how) {
    if (!alive || item.id !== of.id || view === 'after') return;
    leave();
    view = 'after';
    part = mountAfter(pg.main, tools, {
      item: of, how, next, turn: show,
    });
    pg.title(...part.title);
    hush();
    refresh();
  }

  // The next request that waits after this one, round the list.
  function next() {
    const at = order.indexOf(item.id);
    const others = [...order.slice(at + 1), ...order.slice(0, Math.max(at, 0))];
    return others.map(find).find((one) => one && one.id !== item.id) ?? null;
  }

  // The note of the present state. It stands before the content.
  function noteOf(of) {
    const k = keptOf(of.id);
    const state = stateOf(of);
    if (state === 'unsure') {
      return note('warn', `Your ${k.sent.how.allows ? 'approval' : 'answer'} may have arrived. Look at the computer.`);
    }
    // A question's page says under its button that the choice is kept, and offers nothing else.
    if (state === 'away') {
      if (of.kind === 'question' && !of.truncated) return null;
      return note('lost', ['The connection dropped at ', time(lostAt()), '. Nothing was sent. Answer this one at the computer.']);
    }
    if (state) return null;
    if (k.said === 'refused') {
      return note('cross', [computer(), " didn't take this answer. Try again, or answer at the computer."], { tone: 'bad' });
    }
    return k.said === 'unarrived' ? note('warn', 'Your answer did not arrive. Nothing was decided.') : null;
  }

  // The states in which the large button says the same, whatever the view would put there.
  function instead(of) {
    const state = stateOf(of);
    if (state === 'unsure') return { label: 'Not sure', small: 'Look at the computer', shut: true };
    if (state === 'sending') return { label: 'Sending', small: [computer(), ' has not answered yet'], shut: true };
    if (state === 'away') {
      const chosen = of.kind === 'question' && !of.truncated;
      return { label: 'Not connected', small: chosen ? 'Your choice is kept' : 'Nothing can be sent now', shut: true };
    }
    if (of.truncated || !styled) {
      return { label: 'Answer at the computer', release: true, act: () => send(of, 'release') };
    }
    return null;
  }

  function partsOf(of) {
    const line = el('div', { class: 'waits' });
    waits = line;
    return {
      waits: line,
      note: () => noteOf(of),
      big(get) {
        const one = large(() => instead(find(of.id) ?? of) ?? get(), { live, buzz: tools.buzz, pressed: () => paint() });
        bigs.push(one);
        one.paint();
        return one.node;
      },
      free: () => free(of),
      send: (decision, more) => send(of, decision, more),
      repaint: () => paint(),
    };
  }

  // What is read, and the answers beside it.
  function mountRead(of, parts) {
    const k = keptOf(of.id);
    const state = el('div', { role: 'status' });
    let said = '';
    const text = reading(of.bodyKind === 'diff' ? 'diff' : 'line', {
      gate: !of.truncated && !k.read,
      stick: '.rd-path',
      // Nowhere else is a request marked as read.
      onRead: () => {
        if (styled) k.read = true;
        paint();
      },
      onGap: () => paint(),
    }, ...read(of, state));

    const approve = () => {
      const now = find(of.id) ?? of;
      const word = now.kind === 'plan' ? 'Approve plan' : 'Approve';
      if (!k.read) return { label: word, small: text.gap ? 'Some lines went by unseen' : 'Read to the end first', shut: true };
      const hold = now.tier !== 'tap';
      const late = !now.both && now.expiresAt - tools.now() < 10000;
      return {
        label: hold ? 'Hold to approve' : word,
        small: late ? 'No hurry: the computer asks next' : why(now),
        hold,
        act: () => send(of, 'allow', { held: hold }),
      };
    };

    const word = of.kind === 'plan' ? 'Keep planning' : 'Deny';
    const no = button(of.kind === 'plan' ? 'fr-b' : 'no', word, { onTap: () => send(of, 'deny') });
    const because = button('sm', `${word}, with a reason`, { onTap: () => reasons('deny') });
    const desk = !of.truncated && button('sm', 'Answer at the computer', { onTap: () => send(of, 'release') });
    // A request that was cut offers no rule: a rule would allow it.
    const always = !of.truncated && of.always?.length > 0
      && button('sm an-always', 'Always allow in this session', { onTap: () => reasons('always') });
    const yes = parts.big(approve);
    const answers = el('div', { class: 'answers' }, parts.waits, yes, always, no,
      desk ? el('div', { class: 'pair' }, because, desk) : because);

    // Where the person stood, and how far the text was seen. The frame keeps the line at the top through a turn.
    if (k.at) text.at = k.at;

    pg.main.classList.add('req');
    pg.main.append(el('div', { class: 'sheet' }, text.node), answers);

    return {
      paint() {
        const may = free(of);
        const held = yes.dataset.press === 'hold'; // while a finger holds, the others step back
        for (const node of [no, because, desk, always].filter(Boolean)) {
          const off = !may || (node === always && !k.read);
          node.disabled = off;
          node.classList.toggle('fr-dim', off || held);
        }
        const now = noteOf(of);
        if ((now?.textContent ?? '') !== said) {
          said = now?.textContent ?? '';
          state.replaceChildren(...(now ? [now] : []));
        }
      },
      update() {},
      destroy() {
        k.at = text.at;
        text.destroy();
      },
    };
  }

  function draw() {
    leave();
    const parts = partsOf(item);
    if (item.kind === 'question') {
      view = 'question';
      part = mountQuestion(pg.main, tools, { item, kept: keptOf(item.id), parts });
      pg.title(...part.title);
    } else {
      view = 'read';
      part = mountRead(item, parts);
      pg.title(item.session);
    }
    refresh();
  }

  // The reasons for a denial, or the rules that can be allowed: a step inside this page.
  function reasons(kind) {
    if (!free(item)) return;
    if (!stepped) {
      stepped = true;
      tools.step(back);
    }
    const of = item;
    leave();
    view = 'more';
    part = mountMore(pg.main, tools, { item: of, kind, parts: partsOf(of) });
    pg.title(...part.title);
    way('Request');
    hush();
    refresh();
    heed();
  }

  function back() {
    stepped = false;
    if (view !== 'more') {
      tools.close();
      return;
    }
    draw();
    hush();
    heed();
  }

  // Turns to another request. Only a touch calls this.
  function show(wanted) {
    const of = find(wanted);
    if (!of || (of.id === item.id && view !== 'after')) return;
    item = of;
    draw();
    hush();
    heed();
    settle(of);
  }

  // ---- The bar, the list and the time ----

  const arrow = (icon, name, by) => {
    const node = el('button', { class: 'btn', type: 'button', 'aria-label': name }, mark(icon));
    attachPress(node, { onTap: () => show(order[order.indexOf(item.id) + by]), enabled: live(node) });
    return node;
  };
  const before = arrow('back', 'Previous request', -1);
  const count = new Text();
  const list = el('button', { class: 'btn', type: 'button' }, count, mark('menu'));
  attachPress(list, { onTap: () => tools.open('waiting'), enabled: live(list) });
  const after = arrow('next', 'Next request', 1);
  turns.append(before, list, after);

  function paintTurn() {
    const at = order.indexOf(item.id);
    turns.hidden = !((view === 'read' || view === 'question') && at >= 0 && order.length > 1);
    const said = `${at + 1} of ${order.length}${fresh ? `, ${fresh} new` : ''}`;
    if (count.data !== said) {
      count.data = said;
      list.setAttribute('aria-label', `Request ${said}. Opens the list`);
    }
    list.classList.toggle('fr-need', fresh > 0);
    for (const [node, end] of [[before, at <= 0], [after, at >= order.length - 1]]) {
      node.disabled = end;
      node.classList.toggle('fr-dim', end);
    }
  }

  function paintWaits() {
    if (!waits) return;
    const of = find(item.id) ?? item;
    const k = keptOf(of.id);
    const state = stateOf(of);
    let words;
    if (state === 'unsure') words = k.lost ? [] : [el('span', {}, 'Sent at'), time(k.sent.at)];
    else if (state === 'sending') words = [el('span', {}, 'Your answer is on its way')];
    else if (state === 'away') words = [el('span', {}, 'Not connected since'), time(lostAt())];
    else if (of.both) words = [mark('computer'), el('span', {}, 'The computer asks too')];
    else {
      const left = Math.max(0, Math.ceil((of.expiresAt - tools.now()) / 1000));
      words = [el('span', {}, 'Goes to the computer in'),
        el('time', {}, `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`)];
    }
    waits.replaceChildren(...words);
  }

  function paint() {
    if (!alive) return;
    paintTurn();
    paintWaits();
    for (const one of bigs) one.paint();
    part?.paint?.();
  }

  // Something changed that no part of the view was told of.
  function refresh() {
    if (!alive) return;
    pg.update();
    paint();
    if (view !== 'read') part?.update();
  }

  function listed() {
    const ids = items().map((one) => one.id);
    const added = ids.filter((one) => !order.includes(one));
    if (added.length || order.some((one) => !ids.includes(one))) hush();
    order = [...order.filter((one) => ids.includes(one)), ...added];
    for (const [one, k] of kept) {
      if (!ids.includes(one) && one !== item.id && !k.sending && !k.sent) kept.delete(one);
    }
    if (added.length) {
      fresh += added.length;
      clearTimeout(freshTimer);
      freshTimer = setTimeout(() => {
        fresh = 0;
        paint();
      }, 4000);
    }
    const now = find(item.id);
    if (now) item = now;
    // While an answer is on its way, or not known, its own reply says what happened.
    else if (view !== 'after' && !keptOf(item.id).sending && !keptOf(item.id).sent) wentAway(item);
  }

  const clockwork = setInterval(paint, 1000);
  draw();
  hush(); // it opened under a finger
  settle(item);
  if (!styled) {
    rules().then(() => {
      if (alive && styled && view === 'read') draw();
    });
  }

  return {
    update(what) {
      if (what === 'link') hush();
      if (data().link === 'on') lostSeen = undefined;
      // Without the right the list is empty, which says nothing about the request.
      if (!tools.can('approve')) happened(item, { state: 'forbidden' });
      else if (what === 'approvals') listed();
      // An answer whose outcome is not known is asked about again with the next connection.
      if (what === 'link' && data().link === 'on') settle(item);
      refresh();
    },
    show,
    // The idle clock leaves the page open while its request waits, and while an answer is not known.
    keep: () => view !== 'after' && (!!find(item.id) || !!keptOf(item.id).sent || !!keptOf(item.id).sending),
    destroy() {
      leave();
      alive = false;
      clearInterval(clockwork);
      clearTimeout(freshTimer);
      again.forEach(clearTimeout);
      pg.destroy();
    },
  };
}
