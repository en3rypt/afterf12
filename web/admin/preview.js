// A phone or tablet as the editor shows it: one .dk at its true size, made smaller with a transform, with the rail and
// the line of status of the deck. The caller fills its grid; nothing else in it can be pressed.

import { el } from '/s/shared/dom.js';
import { fitKey } from '/s/shared/key.js';
import { mark } from '/s/shared/symbols.js';
import { bringTiles, ranges, span } from './face.js';

const SIZES = { side: [844, 390], up: [390, 844], wide: [1180, 820] };
const LEAST = 0.4; // the smallest scale
const WORN = ['data-look', 'data-mark', 'data-hold', 'data-light', 'data-solid'];
const CYCLES = { 12: 'h12', 24: 'h23' }; // of the clock settings; else as this computer has it

// A look without plates, or with another hold signal, has its rules in a file of its own.
let mono = null;
function bringMono() {
  mono ??= new Promise((done) => {
    const link = el('link', { rel: 'stylesheet', href: '/s/extra/mono.css', onLoad: () => done() });
    link.addEventListener('error', () => {
      link.remove();
      mono = null;
      done();
    });
    document.head.append(link);
  });
  return mono;
}

// name is said for the whole picture. onScale(scale) hears each new scale.
export function createPhone({ name, onScale } = {}) {
  const grid = el('div', { class: 'grid' });
  const above = el('div', { class: 'pv-above' });
  const page = el('div', { class: 'pv-page' }, el('div', { class: 'pv-hold' }, grid, above));

  const profileName = el('bdi', { class: 'nm' });
  const profileButton = el('button', { class: 'profile', type: 'button', tabindex: '-1' }, profileName, mark('chevron'));
  const pageList = el('div', { class: 'pages' });
  const rail = el('div', { class: 'rail', inert: true, 'aria-hidden': 'true' }, profileButton, el('hr'), pageList,
    el('button', { class: 'set', type: 'button', tabindex: '-1' }, mark('sliders'), 'Settings'));
  const computer = el('bdi');
  const time = el('time');
  const status = el('div', { class: 'status', inert: true, 'aria-hidden': 'true' },
    el('span', { class: 'said' }, el('b', {}, el('span', { class: 'nm' }, computer))), time);

  const main = el('div', { class: 'pv-main' }, status, page);
  const deck = el('div', { class: 'dk' }, el('div', { class: 'pv-deck' }, rail, main));
  const screen = el('div', { class: 'screen' }, deck);
  const node = el('div', { class: 'device', role: 'group', 'aria-label': name }, screen);

  let size = SIZES.side;
  let scale = null;
  let values = []; // the names of the look that are set on the deck
  let holder = null; // stands for the board of a tablet while it shows
  let clock = '';
  let timer;
  let observed = null;
  let pending = 0;

  // --- The line of status ---

  // The time of this computer, drawn anew at each full minute for as long as the picture is on the page.
  function tell() {
    clearTimeout(timer);
    time.textContent = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit', hourCycle: CYCLES[clock] })
      .format(Date.now());
    timer = setTimeout(() => { if (node.isConnected) tell(); }, 60000 - (Date.now() % 60000) + 20);
  }

  // --- What can only be measured once it is on the page ---

  const names = () => {
    if (node.isConnected) for (const key of deck.querySelectorAll('.key')) fitKey(key);
  };

  // As on the phone: the open page is in sight in its rail, and an edge with more beyond it fades.
  function showCurrent() {
    if (!node.isConnected || !pageList.offsetWidth) return;
    const row = getComputedStyle(pageList).flexDirection === 'row';
    const open = pageList.querySelector('[aria-current]')?.getBoundingClientRect();
    if (open) {
      const box = pageList.getBoundingClientRect();
      const small = box.width / pageList.offsetWidth; // rectangles are those of the scaled picture
      pageList.scrollBy((Math.min(0, open.left - box.left) + Math.max(0, open.right - box.right)) / small,
        (Math.min(0, open.top - box.top) + Math.max(0, open.bottom - box.bottom)) / small);
    }
    const at = row ? pageList.scrollLeft : pageList.scrollTop;
    const rest = row ? pageList.scrollWidth - pageList.clientWidth - at
      : pageList.scrollHeight - pageList.clientHeight - at;
    pageList.dataset.more = [at > 1 && 'before', rest > 1 && 'after'].filter(Boolean).join(' ');
  }

  // The largest scale, in steps of .01, at which the phone fits its parent. The parent needs a size of its own: one
  // that takes its size from the phone would answer with what is there already.
  function fit() {
    const parent = node.parentElement;
    if (parent?.clientWidth) {
      if (parent !== observed) {
        watch.disconnect();
        watch.observe(parent);
        observed = parent;
      }
      const around = getComputedStyle(parent);
      const edge = 2 * parseFloat(getComputedStyle(node).paddingLeft);
      const width = parent.clientWidth - parseFloat(around.paddingLeft) - parseFloat(around.paddingRight) - edge;
      const height = parent.clientHeight - parseFloat(around.paddingTop) - parseFloat(around.paddingBottom) - edge;
      const most = Math.min(1, width / size[0], height / size[1]);
      const next = Math.max(LEAST, Math.floor(most * 100 + 1e-6) / 100);
      if (next !== scale) {
        scale = next;
        node.style.setProperty('--z', next);
        onScale?.(next);
      }
    }
    names();
    showCurrent();
  }
  const watch = new ResizeObserver(() => {
    cancelAnimationFrame(pending);
    pending = requestAnimationFrame(fit);
  });

  // 'side' a phone held sideways, 'up' one held upright, 'wide' a tablet.
  function form(kind) {
    size = SIZES[kind];
    node.dataset.kind = kind;
    deck.dataset.form = kind;
    deck.style.setProperty('--W', `${size[0]}px`);
    deck.style.setProperty('--H', `${size[1]}px`);
    fit();
  }

  // look is the LookView of the layout, or {light, mark, hold} of a style that was resolved; made are that style's
  // colours and measures, by name. Without made, the look is one that the phone has in its own files.
  function wear(look = {}, made = {}) {
    const theme = look.theme ?? (Object.keys(made).length ? 'made' : 'tide');
    const own = theme === 'made';
    const plain = theme === 'mono' || (own && look.mark === 'plain');
    let hold = theme === 'mono' && 'line';
    if (own && (look.hold === 'line' || look.hold === 'key')) hold = look.hold;
    const attrs = [
      (own || theme === 'mono' || theme === 'graphite') && theme,
      plain && 'plain',
      hold,
      own && !!look.light && '',
      !own && look.style === 'contrast' && '',
    ];
    WORN.forEach((attr, i) => {
      if (typeof attrs[i] === 'string') deck.setAttribute(attr, attrs[i]);
      else deck.removeAttribute(attr);
    });
    for (const was of values) if (!(was in made)) deck.style.removeProperty(was);
    values = Object.keys(made);
    for (const value of values) deck.style.setProperty(value, made[value]);
    if (plain || hold) bringMono().then(names);
    names();
  }

  // The rail and the line of status: profile {name}, its pages as the configuration has them, the ID of the one on
  // screen, the computer's name and the clock setting ('', '12' or '24').
  function frame({
    profile, pages = [], current, host = '', clock: chosen = '',
  }) {
    profileButton.hidden = !profile;
    profileName.textContent = profile?.name ?? '';
    const numbered = ranges(pages);
    pageList.replaceChildren(...pages.map((one, i) => el('button', {
      type: 'button', tabindex: '-1', 'aria-current': one.id === current && 'page',
    }, el('bdi', { class: 'nm' }, one.name), el('small', {}, span(numbered[i])))));
    computer.textContent = host;
    clock = chosen;
    tell();
    showCurrent();
  }

  // The board of a tablet at rest. Returns what stands for it, which can be clicked, or null.
  function showBoard(shown) {
    if (!shown) {
      holder?.remove();
      holder = null;
    } else if (!holder) {
      const place = el('div', { class: 'pv-board' });
      holder = place;
      main.insertBefore(place, page);
      bringTiles().then(({ restingBoard }) => {
        const made = restingBoard();
        made.setAttribute('inert', '');
        place.replaceChildren(made);
      }, () => {});
    }
    return holder;
  }

  form('side');
  return {
    node,
    deck,
    grid,
    above,
    form,
    wear,
    frame,
    board: showBoard,
    fit,
    get scale() { return scale ?? 1; },
    destroy() {
      clearTimeout(timer);
      cancelAnimationFrame(pending);
      watch.disconnect();
      node.remove();
    },
  };
}
