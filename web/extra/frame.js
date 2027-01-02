// The frame of a page the deck opens: the bar, the part that scrolls and says how much is left, and the buttons. It
// imports from web/shared only: the setup page loads it from a port that serves nothing of the phone's own folder.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { MARKS, mark } from '/s/shared/symbols.js';

export { named } from '/s/shared/card.js';

export const ready = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/frame.css', onLoad: settle, onError: settle,
  }));
});

const DEAF = 400; // ms after a page opened, or changed under a finger
const REST = 400; // ms for which the end must stand still on the screen before it counts as read
const EARLY = 700; // ms from a finger coming down within which an early end is the finger's

const deaf = new WeakMap(); // a page's node → until when its controls take no touch
const hush = (node) => deaf.set(node, performance.now() + DEAF);
const hushed = (control) => performance.now() < (deaf.get(control.closest('.fr')) ?? 0);

const usable = (control) => () => !control.disabled && !hushed(control);

// ---- The page ----

// A page in box: the bar with the way back, what the page is about and the connection, then what the caller puts into
// main. title and second are text or a node. tools is the app's: what it has heard is read from data(), and the caller
// calls update() with each change that it is told of. waits: the request that waits is shown, to a phone that may
// answer. turn: a node that stands in its place. While the computer is not there, every control made with net goes flat.
// A page without data() has no connection in its bar, and one without back() no way back.
export function page(box, tools, {
  title, second, waits = true, turn,
} = {}) {
  const word = tools.backWord;
  const leave = tools.back && el('button', { class: 'back', type: 'button', 'aria-label': word ? `Back to ${word}` : 'Back' },
    mark('back'), el('bdi', { class: 'nm' }, word || 'Back'));
  const heading = el('h1', { class: 'nm', tabindex: '-1' });
  const beside = el('span', { class: 'nm' });
  const status = tools.data && el('div', { class: 'status', role: 'status' });
  const bar = el('header', { class: 'bar' }, leave, el('div', { class: 'ctx' }, heading, beside), turn, status);
  const main = el('div', { class: 'fr-main' });
  const heard = el('div', { class: 'fr-sr', role: 'status' }); // where an outcome is read out
  const node = el('div', { class: 'fr ask' }, bar, main, heard);
  let on = true;
  let pill = null; // the request that waits
  let said;
  let painted = false;
  const flat = new WeakSet(); // the controls made flat here, so that one its owner disabled stays so

  const flatten = () => {
    for (const control of node.querySelectorAll('[data-net]')) {
      if (on ? !flat.has(control) : control.disabled) continue;
      control.disabled = !on;
      control.classList.toggle('fr-dim', !on);
      flat[on ? 'delete' : 'add'](control);
    }
  };
  // A page has one heading of the first level: what it says large itself, else the bar's title.
  const rank = () => {
    if (main.querySelector('h1')) heading.setAttribute('aria-level', '2');
    else heading.removeAttribute('aria-level');
  };
  const added = new MutationObserver(() => {
    flatten();
    rank();
  });

  function setTitle(name, ...more) {
    heading.replaceChildren(el('bdi', {}, name));
    beside.replaceChildren(...more.filter(Boolean));
  }

  // Returns whether it came or went.
  function paintWaits(items) {
    const n = waits && !turn && items.length && tools.can('approve') ? items.length : 0;
    if (!n) {
      const had = pill !== null;
      pill?.remove();
      pill = null;
      return had;
    }
    const came = !pill;
    if (came) {
      pill = el('button', { class: 'btn fr-b fr-need fr-waits', type: 'button', 'data-net': true }, el('span'), mark('go'));
      attachPress(pill, { onTap: () => tools.openApproval(tools.data().approvals.items[0].id), enabled: usable(pill) });
      bar.insertBefore(pill, status);
    }
    pill.firstChild.textContent = `${n} ${n === 1 ? 'waits' : 'wait'}`;
    return came;
  }

  function paintLink({ link, host = '' }) {
    const cls = on ? 'status' : `status ${link === 'lost' ? 'fr-lost' : 'fr-try'}`;
    // Written only when it says something else, so that it is not read out again.
    if (`${cls} ${host}` === said) return;
    said = `${cls} ${host}`;
    status.className = cls;
    status.replaceChildren(el('b', {}, el('i'), el('span', { class: 'nm' }, on ? el('bdi', {}, host) : 'Not connected')));
  }

  function update() {
    const data = tools.data?.();
    if (!data) return;
    const now = data.link === 'on';
    // The buttons change under a finger.
    let changed = now !== on;
    on = now;
    if (paintWaits(data.approvals?.items ?? [])) changed = true;
    flatten();
    rank();
    paintLink(data);
    if (changed && painted) hush(node);
  }

  if (leave) attachPress(leave, { onTap: () => tools.back(), enabled: usable(leave) });
  setTitle(title, second);
  update();
  painted = true;
  box.append(node);
  hush(node);
  added.observe(node, { childList: true, subtree: true });

  return {
    node,
    bar,
    main,
    title: setTitle,
    update,
    hush: () => hush(node),
    destroy() {
      added.disconnect();
      node.remove();
    },
  };
}

// ---- Zoom ----

// While something is read, two fingers can zoom: the page's limit is lifted, and the listener that stops the gesture
// elsewhere never hears of it. Putting the limit back ends a zoom. Where a browser keeps the zoom all the same, the
// gesture stays free until the fingers have undone it: nobody is left on an enlarged deck.
let readers = 0;
let limit;
addEventListener('gesturestart', (e) => {
  if (readers || visualViewport.scale > 1.01) e.stopImmediatePropagation();
}, true);

function zoomable(on) {
  const view = document.querySelector('meta[name="viewport"]');
  if (on && !readers++) {
    limit = view.content;
    view.content = limit.replace(/,\s*maximum-scale=[^,]*/, '');
  } else if (!on && !--readers) {
    view.content = limit;
    roam(false);
  }
}

// The phone's page lets nothing scroll past its edge. Zoomed in, that would also hold the screen where it is for a finger
// that is not on the text: over the buttons, and once the text has been moved out of sight.
function roam(zoomed) {
  for (const node of [document.documentElement, document.body]) {
    node.style.setProperty('overscroll-behavior', zoomed ? 'auto' : '');
  }
}

// ---- What is read ----

// What the bar counts, for each unit.
const ITEMS = {
  line: '.ln, .rd-step, .ru-line', diff: '.ln', row: '.row', reason: '.row', option: '.an-opt', step: 'li', entry: '.se-entry',
};
// What the mark of the furthest seen can stand on.
const MARKED = '.ln, .rd-path, .rd-step, .rd-raw, .ru-line, .an-opt, .fr-where, h1, p, .fr-note, .end';
const OVERLAP = 28; // px that stay in sight from one panel to the next
const JUMP = 4; // px beyond the mark from which lines have gone by unseen
const SLIVER = 3; // px of a line that must show for it to be the one at the top

// The part of an area that is not cut off by whatever stands around node.
function within(node, [top, left, bottom, right]) {
  for (let around = node.parentElement; around && around !== document.body; around = around.parentElement) {
    const { overflowX, overflowY } = getComputedStyle(around);
    if (overflowX === 'visible' && overflowY === 'visible') continue;
    const edge = around.getBoundingClientRect();
    [top, left] = [Math.max(top, edge.top), Math.max(left, edge.left)];
    [bottom, right] = [Math.min(bottom, edge.bottom), Math.min(right, edge.right)];
  }
  return [top, left, bottom, right];
}

// A part that scrolls, with the bar under it. unit names what the bar counts. stick names the lines that stay at the top
// while what stands under them passes. kids are what is read; a new text needs a new part.
//
// With gate, onRead comes once: when the mark [data-end] has been whole on the visible screen and has stood still there
// for REST, and nothing above it was jumped over; at once if the part opens with all of it in sight. The part keeps how
// far it has been seen. A jump past lines that were never on the screen leaves a gap: onGap(true), and onGap(false) once
// the person is back. The bar leads there.
//
// Returns node (to put on the page), box (what scrolls), gap and seen (it counts as read), fit(), end() (scrolls to the
// last line), destroy(), and at: where the part stands and how far it was seen. at can be kept, and set on a new part
// that shows the same text.
export function reading(unit, {
  gate = false, onRead, onGap, stick,
} = {}, ...kids) {
  const box = el('div', { class: 'fr-read', 'data-unit': unit }, kids);
  const words = el('span');
  const strip = (unit === 'line' || unit === 'diff') && el('span', { class: 'strip', 'aria-hidden': 'true' }, el('i'));
  const bar = el('button', { class: 'fr-more', type: 'button', hidden: true });
  const node = el('div', { class: 'fr-part' }, box, bar);
  const ended = new AbortController();
  let drawn; // which way the bar's arrow points
  let done = !gate;
  let rest = 0;
  let frame = 0;
  let rested = false; // the page has come to rest, so that what is on the screen is what the person sees
  let gap = false;
  let far = null; // how far it has been seen: {node, share}
  let head = null; // what stands at the top: {node, share}
  let width; // of the box: a new one is a phone that was turned
  let pending; // a place that was kept, until the part is laid out

  const atEnd = () => box.scrollTop + box.clientHeight >= box.scrollHeight - 2;
  // The height that the lines which stay take from the top.
  const stays = () => Math.max(0, ...[...box.querySelectorAll('.fr-stuck')].map((line) => line.offsetHeight));
  const front = () => {
    const layer = box.closest('.layer');
    return !layer || (!layer.classList.contains('out') && !layer.nextElementSibling);
  };

  // The content's own measure: px from the top of all that the part holds.
  const origin = () => box.getBoundingClientRect().top + box.clientTop - box.scrollTop;
  // The lines the mark can stand on, and what the part holds, so that nothing added at the end counts as part of the
  // line before it. A line that stays is not among them: it does not stand where its place in the text is.
  // A note of the moment comes and goes, and a kept place is found by the number of its line: it is not one either.
  const lines = () => [...box.children, ...box.querySelectorAll(MARKED)]
    .filter((line) => !(stick && line.matches(stick)) && !line.parentElement.closest('[role="status"]'));

  // Where each line that is shown begins.
  function tops() {
    const from = origin();
    return lines().map((line) => [line, line.getBoundingClientRect()])
      .filter(([, own]) => own.height)
      .map(([line, own]) => [line, own.top - from]);
  }
  // Where the first line below y begins, else the end of all.
  const below = (all, y) => all.reduce((next, [, top]) => (top > y ? Math.min(next, top) : next), box.scrollHeight);

  // Where the character k of a line stands, else the next one that has a box.
  function charBox(node, k) {
    const walker = document.createTreeWalker(node, NodeFilter.SHOW_TEXT);
    const range = document.createRange();
    for (let text = walker.nextNode(); text; text = walker.nextNode()) {
      for (; k < text.length; k += 1) {
        range.setStart(text, k);
        range.setEnd(text, k + 1);
        const own = range.getClientRects()[0];
        if (own) return own;
      }
      k -= text.length;
    }
    return null;
  }

  // The line that y stands in, and the place in its text: the first character that is not wholly above y, and how far y
  // is into it. Nothing above the first line. A turn breaks the lines anew and moves every height, but no character has
  // another place in its text: a body that is one high element would else count rows as seen that never were. share is
  // how much of the way to the next line y is, for what has no text there.
  function point(y, all = tops()) {
    let found = null;
    for (const one of all) {
      if (one[1] <= y && (!found || one[1] >= found[1])) found = one;
    }
    if (!found) return null;
    const [node, start] = found;
    const next = below(all, y);
    const from = origin();
    let [first, end] = [0, node.textContent.length];
    while (first < end) {
      const mid = (first + end) >> 1;
      const own = charBox(node, mid);
      if (own && own.bottom - from > y + 0.5) end = mid;
      else first = mid + 1;
    }
    const own = charBox(node, first);
    return {
      node,
      share: next > start ? Math.min((y - start) / (next - start), 1) : 1,
      char: first,
      into: own ? y - (own.top - from) : 0,
      width: box.clientWidth,
    };
  }

  // Where such a point lies now. A line that is gone counts for nothing. After a turn only what stands above the row of
  // the character counts: how far y was into it says nothing of the rows as they are now.
  function place(at, all = tops()) {
    const found = at && all.find(([line]) => line === at.node);
    if (!found) return 0;
    const [, start] = found;
    const same = at.width === box.clientWidth;
    const own = charBox(at.node, at.char);
    if (own) return own.top - origin() + (same ? at.into : 0);
    // Every character was above it.
    const end = below(all, start + 0.5);
    return same || at.node.textContent ? start + (same ? at.share : 1) * (end - start) : start;
  }

  // What of the part is on the screen, below what stays at the top, in the content's measure. Nothing if none of it is.
  function view() {
    const part = box.getBoundingClientRect();
    if (!part.height) return null;
    const screen = visualViewport;
    let [top, , bottom] = within(box, [Math.max(part.top, screen.offsetTop), part.left,
      Math.min(part.bottom, screen.offsetTop + screen.height), part.right]);
    // Lines have passed under a line that stays once what follows it begins above its lower edge.
    for (const line of box.querySelectorAll('.fr-stuck')) {
      const over = line.getBoundingClientRect();
      const next = line.nextElementSibling;
      if (next && over.top <= top + 1 && over.bottom > top && next.getBoundingClientRect().top < over.bottom - 1) {
        top = over.bottom;
      }
    }
    if (bottom - top < 1) return null;
    const from = origin();
    return { top: top - from, bottom: bottom - from };
  }

  const longer = () => box.scrollHeight > box.clientHeight + 1;
  // What scrolls the text: the part, or in a window too low for that the whole page.
  const scroller = () => {
    if (longer()) return box;
    for (let around = box.parentElement; around && around !== document.body; around = around.parentElement) {
      if (around.scrollHeight > around.clientHeight + 1 && getComputedStyle(around).overflowY !== 'visible') return around;
    }
    return box;
  };

  // Scrolls so that y is the first thing that can be seen, below what stays at the top.
  function bring(y) {
    const by = scroller();
    if (by === box) box.scrollTop = y;
    else by.scrollTop += origin() + y - Math.max(by.getBoundingClientRect().top, visualViewport.offsetTop);
    const covered = () => (view()?.top ?? y) - y;
    // A line that stays lies over y: back by what it covers.
    const first = covered();
    if (first > 1) by.scrollTop -= first;
    // It still does where its section ends just below y: there the line is pushed up, and comes down again as the text
    // does. Back by the rest of such a line's height y is clear. Else the way back to what was missed leads nowhere.
    const left = covered();
    if (left > 1) by.scrollTop -= left > JUMP ? Math.max(stays() - first, left) : left;
  }

  // A turn of the phone breaks the lines anew: the line at the top stays there.
  function turned() {
    const now = box.clientWidth;
    if (!now || now === width) return;
    const was = width;
    width = now;
    if (was) sticks(); // what stayed in the old form may pass in this one, and would be stepped back for
    if (was && rested && head) bring(place(head));
  }

  // Which lines stay at the top. A line higher than a third of the part would hide too much of what passes under it.
  function sticks() {
    const room = Math.min(box.clientHeight, visualViewport.height);
    for (const line of stick ? box.querySelectorAll(stick) : []) {
      line.classList.toggle('fr-stuck', line.offsetHeight <= room / 3);
    }
  }

  // Notes what is on the screen: what stands at the top, and how far it has been seen.
  function track() {
    turned();
    if (ended.signal.aborted || !rested || document.hidden || !front()) return;
    const now = view();
    if (!now) return;
    const all = tops();
    // A line of which only a sliver shows is not the one at the top: a turn would bring it back, and what stands under
    // it further down.
    head = point(now.top + SLIVER, all);
    if (head) head.into -= SLIVER;
    if (done) return;
    const to = place(far, all);
    const jumped = now.top > to + JUMP;
    // Across a gap nothing moves the mark.
    if (!jumped && now.bottom > to) far = point(now.bottom, all) ?? far;
    if (jumped === gap) return;
    gap = jumped;
    // Where the part itself has nothing to scroll, the bar is there for the way back alone.
    if (!longer()) bar.hidden = !gap;
    tell();
    onGap?.(gap);
  }

  // A line of a kept place, by its number and its words. Of two with the same words the first, which claims less.
  const keep = (at) => {
    if (!at) return at;
    const { node, ...where } = at;
    return { ...where, line: lines().indexOf(node), text: node.textContent };
  };
  function found(kept) {
    if (!kept) return null;
    const all = lines();
    const same = (one) => one?.textContent === kept.text;
    const { line: at, text, ...where } = kept;
    const line = same(all[at]) ? all[at] : all.find(same);
    return line ? { node: line, ...where } : null;
  }

  function restore() {
    if (!pending || !box.clientHeight) return;
    const { top, far: seenTo } = pending;
    pending = undefined;
    far = found(seenTo) ?? far;
    head = found(top);
    if (head) bring(place(head));
  }

  // The words and the arrow of the bar.
  function tell() {
    if (bar.hidden) return;
    const edge = (view()?.bottom ?? 0) + origin() + 2;
    const list = [...box.querySelectorAll(ITEMS[unit] ?? ':not(*)')];
    const left = list.filter((item) => item.getBoundingClientRect().bottom > edge);
    const ending = atEnd();
    let said = 'More';
    if (gap) {
      said = 'Back to what you missed';
    } else if (ending) {
      said = 'Back to the top';
    } else if (left.length && unit === 'line' && left[0].matches('.ln')) {
      const [from, to] = [left[0], list.at(-1)].map((item) => item.firstElementChild.textContent.trim());
      said = from === to ? `More of line ${from}` : `Lines ${from} to ${to}`;
    } else if (left.length && (unit === 'line' || unit === 'diff')) {
      said = left.length > 1 ? `${left.length} more lines` : 'One more line';
      // A change of several files says which file is on the screen.
      const parts = [...box.querySelectorAll('.rd-part')];
      const at = parts.findIndex((part) => part.getBoundingClientRect().bottom > edge);
      if (parts.length > 1) said = `File ${at + 1} of ${parts.length} · ${said}`;
    } else if (left.length && (unit === 'reason' || unit === 'option')) {
      said = `${left.length} more ${unit}${left.length > 1 ? 's' : ''}`;
    } else if (left.length) {
      said = `${left.length} more`;
    }
    if (words.textContent !== said) words.textContent = said;
    const up = gap || ending;
    if (drawn !== up) {
      drawn = up;
      bar.replaceChildren(...[mark(up ? 'up' : 'down'), words, strip].filter(Boolean));
    }
    // Only what counts lines has a strip: of the others it is false.
    if (strip) strip.firstChild.style.setProperty('--v', `${Math.round((100 * (box.scrollTop + box.clientHeight)) / box.scrollHeight)}%`);
  }

  // Whether the bar is there, and which lines stay. Asked when a size or the content changes, never while a finger scrolls.
  function fit() {
    if (!box.clientHeight) return;
    const at = box.scrollTop;
    bar.hidden = true;
    const more = longer();
    bar.hidden = !(more || gap);
    if (strip) strip.hidden = !more;
    sticks();
    box.style.setProperty('scroll-padding-top', `${stays()}px`);
    box.scrollTop = at;
    // The arrow keys scroll it, unless a row in it takes the focus.
    if (more && !box.querySelector('button, a, [tabindex]')) box.tabIndex = 0;
    else if (!more) box.removeAttribute('tabindex');
    if (rested) restore();
    tell();
  }

  // Where the end mark stands on the screen, if the whole of it can be seen there and all above it has been; else nothing.
  function seen() {
    const last = [...box.querySelectorAll('[data-end]')].at(-1);
    if (done || ended.signal.aborted || !rested || !front() || !last || document.hidden) return null;
    const end = last.getBoundingClientRect();
    const part = box.getBoundingClientRect();
    if (!part.height || !end.height) return null;
    const view = visualViewport;
    let top = Math.max(part.top, view.offsetTop);
    let left = Math.max(part.left, view.offsetLeft);
    let bottom = Math.min(part.bottom, view.offsetTop + view.height);
    let right = Math.min(part.right, view.offsetLeft + view.width);
    // Whatever around the part cuts off what reaches out of it.
    [top, left, bottom, right] = within(box, [top, left, bottom, right]);
    if (end.top < top - 2 || end.left < left - 2 || end.bottom > bottom + 2 || end.right > right + 2) return null;
    // Nothing above it was jumped over.
    if (place(far) < end.bottom - origin() - 2) return null;
    // A line that stays may lie over it.
    const under = [...box.querySelectorAll('.fr-stuck')].some((line) => {
      const over = line.getBoundingClientRect();
      return !line.contains(last) && over.bottom > end.top + 2 && over.top < end.bottom - 2;
    });
    return under ? null : { x: end.left - view.offsetLeft, y: end.top - view.offsetTop, scale: view.scale };
  }

  function read() {
    done = true;
    clearTimeout(rest);
    onRead?.();
  }

  // Something moved or changed: the time of rest starts anew.
  function stir() {
    clearTimeout(rest);
    const was = seen();
    if (!was) return;
    rest = setTimeout(() => {
      const is = seen();
      if (is && Math.abs(is.x - was.x) <= 1 && Math.abs(is.y - was.y) <= 1 && is.scale === was.scale) read();
      else stir();
    }, REST);
  }

  // While two fingers have zoomed in, the style lets one finger move sideways too.
  const zoomed = () => {
    const is = visualViewport.scale > 1.01;
    box.classList.toggle('fr-zoomed', is);
    roam(is);
  };
  const moved = () => {
    zoomed();
    track();
    tell();
    stir();
  };
  const changed = () => {
    stir();
    frame ||= requestAnimationFrame(() => {
      frame = 0;
      fit();
      track();
      stir();
    });
  };

  const sizes = new ResizeObserver(changed);
  const measure = () => {
    sizes.disconnect();
    for (const one of [box, ...box.children]) sizes.observe(one);
  };
  const content = new MutationObserver(() => {
    measure();
    changed();
  });
  // A layer that comes or goes above changes what is seen.
  const above = new MutationObserver(() => {
    track();
    stir();
  });

  measure();
  content.observe(box, { childList: true, characterData: true, subtree: true });
  const layers = document.getElementById('layers');
  if (layers) above.observe(layers, { childList: true });
  const watched = [[document, 'scroll'], [window, 'resize'], [visualViewport, 'resize'], [visualViewport, 'scroll'],
    [document, 'visibilitychange']];
  for (const [target, type] of watched) {
    target.addEventListener(type, moved, { capture: true, passive: true, signal: ended.signal });
  }
  attachPress(bar, {
    enabled: usable(bar),
    onTap: () => {
      const now = view();
      if (gap) bring(place(far));
      else if (atEnd()) box.scrollTo(0, 0);
      // The next file may bring a line that stays: its height is kept in sight too.
      else if (now) box.scrollBy(0, Math.max(now.bottom - now.top - OVERLAP - stays(), 16));
    },
  });
  zoomable(true);

  // Nothing is noted while the layer still moves. A part that opens with all of it in sight has nothing to wait for.
  async function opened() {
    await new Promise(requestAnimationFrame);
    const rising = [...box.closest('.layer')?.children ?? []].flatMap((one) => one.getAnimations());
    await Promise.allSettled(rising.map((one) => one.finished));
    if (ended.signal.aborted) return;
    rested = true;
    fit();
    track();
    const whole = box.scrollHeight <= box.clientHeight + 1
      && box.getBoundingClientRect().top >= visualViewport.offsetTop - 2;
    if (whole && seen()) read();
    else stir();
  }
  opened();

  return {
    node,
    box,
    fit,
    get gap() { return gap; },
    get seen() { return done; },
    // A place that was never laid out is still the one that was given.
    get at() { return pending ?? { top: keep(head), far: keep(far) }; },
    set at(kept) {
      pending = kept;
      if (rested) restore();
    },
    end() {
      box.scrollTop = box.scrollHeight;
    },
    destroy() {
      if (ended.signal.aborted) return;
      clearTimeout(rest);
      cancelAnimationFrame(frame);
      ended.abort();
      sizes.disconnect();
      content.disconnect();
      above.disconnect();
      zoomable(false);
    },
  };
}

// ---- Panels and what stands in them ----

// A panel: its caption, then what it holds. A part that is read may be given as it is.
export function panel(caption, ...kids) {
  return el('div', { class: 'sheet' }, caption && el('div', { class: 'cap' }, caption),
    kids.flat().map((kid) => (kid?.node instanceof Node ? kid.node : kid)));
}

// A small line with its mark. tone: ok, bad, busy, need, lit or weak. end: its words are the end mark of what is read.
export function note(icon, text, { tone, end } = {}) {
  const kind = tone === 'need' ? 'needs' : tone;
  return el('div', { class: kind ? `fr-note fr-${kind}` : 'fr-note' }, icon && mark(icon), el('span', { 'data-end': end }, text));
}

// One thing said large: a result, an empty page, a failure. tone colours the mark.
export function say({
  icon, tone, title, text,
}) {
  const sign = icon && mark(icon);
  if (sign && tone) sign.classList.add(`fr-${tone === 'need' ? 'needs' : tone}`);
  return el('div', { class: 'fr-say' }, sign, el('h1', {}, title), text && el('p', {}, text));
}

// Steps in their order. sign: a number or a letter, the name of a mark, or a node.
export function steps(list) {
  const drawn = (sign) => {
    if (sign instanceof Node) return sign;
    return Object.hasOwn(MARKS, sign) ? mark(sign) : el('i', {}, sign);
  };
  return el('ol', { class: 'fr-steps' }, list.map(({ sign, text, small }) => el('li', {},
    drawn(sign), el('span', {}, text, small && el('small', {}, small)))));
}

// ---- Buttons ----

// kind: classes of .btn. net: it needs the computer.
export function button(kind, label, { onTap }, { small, icon, net } = {}) {
  const under = small && !kind.includes('fr-act');
  const second = small && el('small', {}, small);
  const node = el('button', { class: `btn ${kind}${under ? ' fr-under' : ''}`, type: 'button', 'data-net': net },
    icon && mark(icon), el('span', {}, label, !under && second), under && second);
  attachPress(node, { onTap, enabled: usable(node) });
  return node;
}

// A button that acts only after a hold, and says what the finger did.
export function holdButton(kind, label, onHold, { small, icon, net } = {}) {
  const word = el('em', { class: 'ru-hold', 'aria-live': 'polite' }, 'Hold');
  const node = el('button', {
    class: `btn fr-hold ${kind}`, type: 'button', 'data-net': net, 'aria-label': `${label}. Needs a hold. Activate twice.`,
  }, icon && mark(icon), el('span', {}, label, small && el('small', {}, small)), word);
  let downAt = -Infinity;
  let timer;
  const show = (text, ms) => {
    clearTimeout(timer);
    word.textContent = text;
    if (ms) timer = setTimeout(() => show('Hold'), ms);
  };
  node.addEventListener('pointerdown', () => { downAt = performance.now(); });
  attachPress(node, {
    enabled: usable(node),
    onHold: () => {
      show('Hold');
      onHold();
    },
    // A finger that lets go early, or the first of two activations from a keyboard.
    onEarly: () => {
      if (performance.now() - downAt < EARLY) show('Let go too early', 1000);
      else show('Press again', 3000);
    },
    onCut: () => show('Hold'),
  });
  new MutationObserver(() => {
    if (node.dataset.press === 'hold') show('Keep holding');
    else if (word.textContent === 'Keep holding') show('Hold');
  }).observe(node, { attributeFilter: ['data-press'] });
  return node;
}

// A row of a list: its words, and what stands at its end.
export function row(label, { onTap }, {
  small, value, icon, net,
} = {}) {
  const node = el('button', { class: 'row', type: 'button', 'data-net': net }, icon && mark(icon),
    el('span', { class: 'what' }, label, small && el('small', {}, small)),
    value !== undefined && el('em', { class: 'fr-val' }, value));
  attachPress(node, { onTap, enabled: usable(node) });
  return node;
}

// A row with a switch. on says whether it is on. change gets what is wanted; it may return what is so now, and the row
// shows that. The row shows aria-checked, which its owner may also set.
export function switchRow(label, {
  on, change, small, icon, net,
} = {}) {
  const node = el('button', { class: 'row', type: 'button', role: 'switch', 'data-net': net }, icon && mark(icon),
    el('span', { class: 'what' }, label, small && el('small', {}, small)), el('i', { class: 'sw', 'aria-hidden': 'true' }));
  const show = (is) => node.setAttribute('aria-checked', String(Boolean(is)));
  show(typeof on === 'function' ? on() : on);
  attachPress(node, {
    enabled: usable(node),
    onTap: async () => {
      const was = node.getAttribute('aria-checked');
      const is = await change?.(was !== 'true');
      if (typeof is === 'boolean') show(is);
      else if (node.getAttribute('aria-checked') === was) show(was !== 'true');
    },
  });
  return node;
}

const outcomes = new WeakMap(); // a control → what gives it its own words back

// What an action did, said in the control's own words for ms, then its label again. A failure stands in the small line,
// with a cross, for a minute, and the control stays usable.
export function outcome(control, text, { bad = false, ms = bad ? 60000 : 2000 } = {}) {
  outcomes.get(control)?.();
  const holder = control.querySelector(':scope > span') ?? control;
  let back;
  if (bad) {
    const line = el('small', { class: 'fr-bad fr-failed' }, mark('cross'), el('span', {}, text));
    const small = control.querySelector(':scope > small') ?? holder.querySelector(':scope > small');
    if (small) small.replaceWith(line);
    else holder.append(line);
    back = () => (small ? line.replaceWith(small) : line.remove());
  } else {
    const label = [...holder.childNodes].filter((kid) => kid.nodeName !== 'SMALL');
    const word = document.createTextNode(text);
    holder.prepend(word);
    for (const kid of label) kid.remove();
    back = () => { if (word.parentNode === holder) word.replaceWith(...label); };
  }
  const heard = control.closest('.fr')?.querySelector(':scope > .fr-sr');
  if (heard) heard.textContent = text;
  const restore = () => {
    clearTimeout(timer);
    outcomes.delete(control);
    back();
    if (heard) heard.textContent = '';
  };
  const timer = setTimeout(restore, ms);
  outcomes.set(control, restore);
}

// ---- Words ----

// A time that is past: the deck's clock today, then "yesterday, 16:20", then "28 December".
export function when(ms, tools) {
  const day = (at) => new Date(at).toDateString();
  const now = new Date(tools?.now?.() ?? Date.now());
  const time = () => tools.clock(ms);
  if (day(ms) === day(now)) return time();
  now.setDate(now.getDate() - 1);
  if (day(ms) === day(now)) return `yesterday, ${time()}`;
  return new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long' }).format(ms);
}

// The name of the agent that a session or a request comes from.
export const agent = (source) => (source === 'codex' ? 'Codex' : 'Claude');
