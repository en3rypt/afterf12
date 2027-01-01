// The frame of a page the deck opens: the bar, the part that scrolls and says how much is left, and the buttons.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { mark } from '/s/shared/symbols.js';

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

// A page in box: the bar with the way back, what the page is about and the connection, then the panels, which the caller
// puts into main. While the computer is not there, every control made with net goes flat.
export function page(box, {
  back, title, second, close, link = 'on', computer = '',
}) {
  const leave = el('button', { class: 'back', type: 'button', 'aria-label': back ? `Back to ${back}` : 'Back' },
    mark('back'), el('bdi', { class: 'nm' }, back || 'Back'));
  const heading = el('h1', { class: 'nm', tabindex: '-1' });
  const beside = el('span', { class: 'nm' });
  const status = el('div', { class: 'status', role: 'status' });
  const bar = el('header', { class: 'bar' }, leave, el('div', { class: 'ctx' }, heading, beside), status);
  const main = el('div', { class: 'fr-main' });
  const node = el('div', { class: 'fr ask' }, bar, main);
  let on;
  const flat = new WeakSet(); // the controls made flat here, so that one its owner disabled stays so

  const flatten = () => {
    for (const control of node.querySelectorAll('[data-net]')) {
      if (on ? !flat.has(control) : control.disabled) continue;
      control.disabled = !on;
      control.classList.toggle('fr-dim', !on);
      flat[on ? 'delete' : 'add'](control);
    }
  };
  const added = new MutationObserver(flatten);

  function setTitle(name, ...more) {
    heading.replaceChildren(el('bdi', {}, name));
    beside.replaceChildren(...more.filter(Boolean));
  }

  function setLink(next) {
    const now = next === 'on';
    if (now !== on) {
      // The buttons change under a finger.
      if (on !== undefined) hush(node);
      on = now;
      flatten();
    }
    status.className = now ? 'status' : `status ${next === 'lost' ? 'fr-lost' : 'fr-try'}`;
    status.replaceChildren(el('b', {}, el('i'),
      el('span', { class: 'nm' }, now ? el('bdi', {}, computer) : 'Not connected')));
  }

  attachPress(leave, { onTap: close, enabled: usable(leave) });
  setTitle(title, second);
  setLink(link);
  box.append(node);
  hush(node);
  added.observe(node, { childList: true, subtree: true });

  return {
    node,
    bar,
    main,
    title: setTitle,
    link: setLink,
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
  }
}

// ---- What is read ----

// What the bar counts, for each unit.
const ITEMS = {
  line: '.ln, .rd-step, .ru-line', diff: '.ln', row: '.row', reason: '.row', option: '.an-opt', step: 'li', entry: '.se-entry',
};
const OVERLAP = 28; // px that stay in sight from one panel to the next

// A part that scrolls, with the bar under it. unit names what the bar counts. With gate, onRead comes once, when the
// mark [data-end] has been whole on the visible screen and has stood still there for REST; at once if the page opens
// with all of it in sight. stick names the lines that stay at the top while what stands under them passes.
export function reading(unit, { gate = false, onRead, stick } = {}, ...kids) {
  const box = el('div', { class: 'fr-read', 'data-unit': unit }, kids);
  const words = el('span');
  const strip = (unit === 'line' || unit === 'diff') && el('span', { class: 'strip', 'aria-hidden': 'true' }, el('i'));
  const bar = el('button', { class: 'fr-more', type: 'button', hidden: true });
  const node = el('div', { class: 'fr-part' }, box, bar);
  let drawn; // which way the bar's arrow points
  let done = !gate;
  let rest = 0;
  let frame = 0;

  const atEnd = () => box.scrollTop + box.clientHeight >= box.scrollHeight - 2;
  // The height that the lines which stay take from the top.
  const stays = () => Math.max(0, ...[...box.querySelectorAll('.fr-stuck')].map((line) => line.offsetHeight));

  // What of the part is on the screen: less than its height while two fingers have zoomed in.
  const onScreen = () => {
    const part = box.getBoundingClientRect();
    const view = visualViewport;
    return {
      top: Math.max(part.top, view.offsetTop), bottom: Math.min(part.bottom, view.offsetTop + view.height),
    };
  };

  function say() {
    if (bar.hidden) return;
    const edge = onScreen().bottom + 2;
    const list = [...box.querySelectorAll(ITEMS[unit] ?? ':not(*)')];
    const left = list.filter((item) => item.getBoundingClientRect().bottom > edge);
    const ending = atEnd();
    let said = 'More';
    if (ending) {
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
    if (drawn !== ending) {
      drawn = ending;
      bar.replaceChildren(...[mark(ending ? 'up' : 'down'), words, strip].filter(Boolean));
    }
    strip?.firstChild.style.setProperty('--v', `${Math.round((100 * (box.scrollTop + box.clientHeight)) / box.scrollHeight)}%`);
  }

  // Whether the bar is there, and which lines stay. Asked when a size or the content changes, never while a finger scrolls.
  function fit() {
    if (!box.clientHeight) return;
    const at = box.scrollTop;
    bar.hidden = true;
    const longer = box.scrollHeight > box.clientHeight + 1;
    bar.hidden = !longer;
    // A line higher than a third of the part would hide too much of what passes under it.
    for (const line of stick ? box.querySelectorAll(stick) : []) {
      line.classList.toggle('fr-stuck', line.offsetHeight <= box.clientHeight / 3);
    }
    box.style.setProperty('scroll-padding-top', `${stays()}px`);
    box.scrollTop = at;
    // The arrow keys scroll it, unless a row in it takes the focus.
    if (longer && !box.querySelector('button, a, [tabindex]')) box.tabIndex = 0;
    else if (!longer) box.removeAttribute('tabindex');
    say();
  }

  // Where the end mark stands on the screen, if the whole of it can be seen there; else nothing.
  function seen() {
    const layer = box.closest('.layer');
    const mine = !layer || (!layer.classList.contains('out') && !layer.nextElementSibling);
    const last = [...box.querySelectorAll('[data-end]')].at(-1);
    if (done || !mine || !last || document.hidden) return null;
    const end = last.getBoundingClientRect();
    const part = box.getBoundingClientRect();
    if (!part.height || !end.height) return null;
    const view = visualViewport;
    let top = Math.max(part.top, view.offsetTop);
    let left = Math.max(part.left, view.offsetLeft);
    let bottom = Math.min(part.bottom, view.offsetTop + view.height);
    let right = Math.min(part.right, view.offsetLeft + view.width);
    // Whatever around the part cuts off what reaches out of it.
    for (let around = box.parentElement; around && around !== document.body; around = around.parentElement) {
      const { overflowX, overflowY } = getComputedStyle(around);
      if (overflowX === 'visible' && overflowY === 'visible') continue;
      const edge = around.getBoundingClientRect();
      [top, left] = [Math.max(top, edge.top), Math.max(left, edge.left)];
      [bottom, right] = [Math.min(bottom, edge.bottom), Math.min(right, edge.right)];
    }
    if (end.top < top - 2 || end.left < left - 2 || end.bottom > bottom + 2 || end.right > right + 2) return null;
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
  const zoomed = () => box.classList.toggle('fr-zoomed', visualViewport.scale > 1.01);
  const moved = () => {
    zoomed();
    say();
    stir();
  };
  const changed = () => {
    stir();
    frame ||= requestAnimationFrame(() => {
      frame = 0;
      fit();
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
  const above = new MutationObserver(stir);
  const ended = new AbortController();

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
      const { top, bottom } = onScreen();
      if (atEnd()) box.scrollTo(0, 0);
      else box.scrollBy(0, Math.max(bottom - top - OVERLAP - stays(), 16));
    },
  });
  zoomable(true);

  // A page that opens with all of it in sight has nothing to wait for. Asked once the layer has come to rest.
  async function opened() {
    await new Promise(requestAnimationFrame);
    const rising = [...box.closest('.layer')?.children ?? []].flatMap((one) => one.getAnimations());
    await Promise.allSettled(rising.map((one) => one.finished));
    if (done) return;
    fit();
    const whole = box.scrollHeight <= box.clientHeight + 1
      && box.getBoundingClientRect().top >= visualViewport.offsetTop - 2;
    if (whole && seen()) read();
    else stir();
  }
  if (gate) opened();

  return {
    node,
    box,
    fit,
    end() {
      box.scrollTop = box.scrollHeight;
    },
    destroy() {
      if (ended.signal.aborted) return;
      done = true;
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
  const say = (text, ms) => {
    clearTimeout(timer);
    word.textContent = text;
    if (ms) timer = setTimeout(() => say('Hold'), ms);
  };
  node.addEventListener('pointerdown', () => { downAt = performance.now(); });
  attachPress(node, {
    enabled: usable(node),
    onHold: () => {
      say('Hold');
      onHold();
    },
    // A finger that lets go early, or the first of two activations from a keyboard.
    onEarly: () => {
      if (performance.now() - downAt < EARLY) say('Let go too early', 1000);
      else say('Press again', 3000);
    },
    onCut: () => say('Hold'),
  });
  new MutationObserver(() => {
    if (node.dataset.press === 'hold') say('Keep holding');
    else if (word.textContent === 'Keep holding') say('Hold');
  }).observe(node, { attributeFilter: ['data-press'] });
  return node;
}

// A row of a list: its words, and what stands at its end.
export function row(label, { onTap }, { small, value, icon } = {}) {
  const node = el('button', { class: 'row', type: 'button' }, icon && mark(icon),
    el('span', { class: 'what' }, label, small && el('small', {}, small)),
    value !== undefined && el('em', { class: 'fr-val' }, value));
  attachPress(node, { onTap, enabled: usable(node) });
  return node;
}
