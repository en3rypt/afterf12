// The conversation of a session, as plain text. It is read here and not kept: nothing of it is stored on the phone, and
// it goes when the page does or is no longer seen.

import {
  agent, button, named, note, page, reading, say, ready as framed,
} from '/s/extra/frame.js';
import { el } from '/s/shared/dom.js';
import { mark } from '/s/shared/symbols.js';

const EVERY = 3000; // ms between two questions while the page is seen
const MOST = 50; // entries that are kept of a session
const LAST = 10; // entries that show at once
const NEAR = 40; // px from the end within which new entries are followed
const HEADS = { prompt: 'Prompt', error: 'Error', stop: 'Interrupted' };

const styles = el('link', { rel: 'stylesheet', href: '/s/extra/talk.css' });
const styled = new Promise((settle) => {
  styles.addEventListener('load', settle);
  styles.addEventListener('error', settle);
  document.head.append(styles);
});
export const ready = Promise.all([framed, styled]);

// Text between lines of three backticks is set in the code face. Nothing else is interpreted.
const words = (text) => text.split(/^ {0,3}```.*$/m).map((part, i) => {
  const shown = part.replace(/^\n+|\s+$/g, '');
  if (!shown) return null;
  return i % 2 ? el('p', { class: 'se-block' }, shown) : el('p', { class: 'se-text' }, shown);
});

const cutHere = () => el('span', { class: 'se-cut' }, 'Cut here. The rest is on the computer.');

export function mount(box, tools, args) {
  const session = () => tools.data().state?.sessions.find((one) => one.id === args.id);
  let source = session()?.source;
  // The way back has the session's name.
  const view = page(box, { ...tools, backWord: session()?.name || tools.backWord }, { title: 'Conversation' });
  view.node.querySelector('.ctx').classList.add('se-wrap');
  view.main.classList.add('fr-one');

  let list = []; // the entries, the oldest first
  let after = 0; // the number of the newest one
  let from = 0; // the number of the first one shown
  let kept = null; // null until the computer has answered
  let since = 0;
  let refused = false; // the computer would not give them
  let shape = ''; // which panel stands there: log, empty, off or no
  let titled = '';
  let hosted; // the computer's name as the note of a lost connection has it
  let round = 0; // an answer to an earlier question is dropped
  let timer = 0;
  const drawn = new Map(); // an entry's number → its node: a tool's line, else its block

  const log = el('div', { class: 'se-log' });
  const earlier = button('se-earlier', '', { onTap: showEarlier }, { net: true });
  const older = el('p', { class: 'fr-none' }, 'Older entries are gone. 50 are kept.');
  const part = reading('entry', {}, older, log);
  const lost = note('lost', '');
  const talk = el('div', { class: 'sheet se-talk' }, part.node, lost);

  const stamp = (at) => el('time', {}, tools.clock(at));

  function block({
    kind, text, cut, at,
  }) {
    const node = el('div', { class: 'se-entry' },
      el('div', { class: 'se-who' }, el('b', {}, HEADS[kind] ?? agent(source)), stamp(at)),
      el('div', { class: 'se-body' }, words(text), cut && cutHere()));
    if (kind === 'error') node.classList.add('fr-bad');
    return node;
  }

  function toolLine({
    word, text, ok, cut,
  }) {
    const node = el('div', {}, word, ' ', el('code', {}, text));
    if (!ok) {
      node.classList.add('fr-bad');
      node.prepend(mark('cross'));
      node.append(', failed');
    }
    if (cut) node.append(cutHere());
    return node;
  }

  // Draws one entry above all that stands there, or below it. Tools in a row stand under one head.
  function put(entry, above) {
    const way = above ? 'prepend' : 'append';
    if (entry.kind !== 'tool') {
      const node = block(entry);
      log[way](node);
      drawn.set(entry.n, node);
      return;
    }
    let group = (above ? log.firstElementChild : log.lastElementChild)?.querySelector(':scope > .se-tools');
    if (!group) {
      group = el('div', { class: 'se-tools' });
      log[way](el('div', { class: 'se-entry' }, el('div', { class: 'se-who' }), group));
    }
    const node = toolLine(entry);
    group[way](node);
    drawn.set(entry.n, node);
  }

  // Makes the log hold the entries from the first shown one on. Returns whether anything changed.
  function sync() {
    const shown = list.filter((entry) => entry.n >= from);
    const wanted = new Set(shown.map((entry) => entry.n));
    let changed = false;
    for (const [n, node] of drawn) {
      if (wanted.has(n)) continue;
      const holder = node.parentNode;
      node.remove();
      if (holder?.classList.contains('se-tools') && !holder.childElementCount) holder.parentNode.remove();
      drawn.delete(n);
      changed = true;
    }
    const first = shown.findIndex((entry) => drawn.has(entry.n));
    const above = first < 0 ? [] : shown.slice(0, first);
    const below = shown.slice(Math.max(first, 0)).filter((entry) => !drawn.has(entry.n));
    for (const entry of above.reverse()) put(entry, true);
    for (const entry of below) put(entry, false);
    return changed || above.length + below.length > 0;
  }

  // Brings the log up to date. New entries are followed if the end was in sight; otherwise, and always with stay, the
  // line that was at the top stays there, and the bar says how much is below.
  function draw(stay) {
    const scroller = part.box;
    const follow = !stay && (!drawn.size || scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < NEAR);
    const top = scroller.getBoundingClientRect().top;
    const line = follow ? null : [...log.querySelectorAll('.se-who, .se-text, .se-block, .se-tools > div')]
      .find((node) => node.getBoundingClientRect().bottom > top + 1);
    const was = line?.getBoundingClientRect().top;

    const away = tools.data().link !== 'on';
    let changed = lost.hidden === away;
    lost.hidden = !away;
    const host = named(tools.data().host, '');
    // Written only when it says something else.
    if (host !== hosted) {
      hosted = host;
      lost.lastChild.replaceChildren('Not connected. New entries appear when ',
        host ? el('bdi', {}, host) : 'the computer', ' is back.');
    }
    if (sync()) changed = true;

    const before = list.filter((entry) => entry.n < from).length;
    older.hidden = list.length < MOST || before > 0;
    const held = document.activeElement === earlier;
    if (before) {
      const label = earlier.querySelector('span');
      const says = `Show ${before} earlier`;
      if (label.textContent !== says) label.textContent = says;
      if (!earlier.isConnected) part.box.prepend(earlier);
    } else if (earlier.isConnected) {
      // Taken out, not hidden: a part with no button in it can be scrolled from a keyboard.
      earlier.remove();
      changed = true;
    }

    if (follow && changed) {
      part.fit();
      part.end();
    } else if (line?.isConnected) {
      // Set only if the line moved: setting it stops a fling.
      const moved = line.getBoundingClientRect().top - was;
      if (moved) scroller.scrollTop += moved;
    }
    if (held && !earlier.isConnected) {
      part.fit();
      scroller.focus({ preventScroll: true });
    }
  }

  function showEarlier() {
    from = list[0]?.n ?? 0;
    draw(true);
  }

  function paint() {
    const may = tools.can('read') && !refused;
    let next = 'log';
    if (!may) next = 'no';
    else if (kept === false) next = 'off';
    else if (kept && !list.length) next = 'empty';

    const began = may && kept ? tools.clock(since) : '';
    if (began !== titled) {
      titled = began;
      view.title('Conversation', ...(began ? ['since ', el('time', {}, began), ', not saved'] : []));
    }

    if (next !== shape) {
      shape = next;
      if (next === 'log') {
        view.main.replaceChildren(talk);
      } else if (next === 'empty') {
        view.main.replaceChildren(el('div', { class: 'sheet' },
          say({ title: 'Nothing yet', text: 'New prompts and answers appear here. Nothing earlier is kept.' })));
      } else if (next === 'off') {
        view.main.replaceChildren(el('div', { class: 'sheet' }, say({
          title: 'Conversations aren\'t kept',
          text: 'To keep them, turn on "Keep conversations for your phones" on the computer, under Agents. '
            + 'They stay in memory and are never saved.',
        })));
      } else {
        // The right is there and the computer still refuses: the connection is not private.
        const why = tools.can('read') && location.protocol !== 'https:'
          ? 'Needs a private connection' : 'Not allowed on this phone';
        view.main.replaceChildren(el('div', { class: 'sheet' }, el('p', { class: 'fr-none' }, why)));
      }
    }
    if (next === 'log') draw(false);
  }

  function forget() {
    list = [];
    after = 0;
    from = 0;
    since = 0;
    kept = null;
    drawn.clear();
    log.replaceChildren();
  }

  function take(got) {
    // Switched off, or kept anew since: what was here is gone.
    if (!got.kept || got.since !== since) forget();
    kept = !!got.kept;
    if (!kept) return;
    since = got.since;
    const entries = got.entries ?? [];
    if (!entries.length) return;
    const first = !list.length;
    list.push(...entries);
    list.splice(0, list.length - MOST);
    after = list.at(-1).n;
    if (first) from = list[Math.max(0, list.length - LAST)].n;
  }

  async function ask() {
    clearTimeout(timer);
    const mine = ++round;
    if (document.hidden || refused || !tools.can('read')) return;
    // Nothing is asked while the computer is away, or while another page covers this one.
    if (tools.data().link === 'on' && !view.node.closest('.layer')?.inert) {
      try {
        const got = await tools.get(`/api/talk?id=${encodeURIComponent(args.id)}&after=${after}`);
        if (mine !== round) return;
        take(got);
        paint();
      } catch (error) {
        if (mine !== round) return;
        if (error.code === 'forbidden') {
          refused = true;
          forget();
          paint();
          return;
        }
      }
    }
    timer = setTimeout(ask, EVERY);
  }

  // Not left on screen while another app is in front, and asked for again after.
  function visibility() {
    round += 1;
    clearTimeout(timer);
    forget();
    paint();
    ask();
  }

  document.addEventListener('visibilitychange', visibility);
  paint();
  ask();

  return {
    update(what) {
      source = session()?.source ?? source;
      if (what === 'hello') refused = false;
      if (!tools.can('read')) forget();
      view.update();
      paint();
      if (what === 'hello' || (what === 'link' && tools.data().link === 'on')) ask();
    },
    destroy() {
      round += 1;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', visibility);
      forget();
      part.destroy();
      view.destroy();
    },
  };
}
