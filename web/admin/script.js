// The test of a script key (spec 68.5): one run on the Mac, then the key as the
// phone will show it, in the deck's look, and what was printed.

import { el } from '/s/shared/dom.js';
import { bringTiles } from './face.js';
import { createPhone } from './preview.js';

const LIMIT = 40000; // ms for the request: a run takes 30 s at most, and 3 s more to be ended
const SLOW = 3000; // ms from which a run is long for an interval of 30 s

// The preview is a picture: nothing on it can be pressed, and nothing is in doubt.
const TOOLS = {
  now: () => Date.now(), deaf: () => true, buzz: () => {}, press: () => Promise.resolve(),
  reason: () => null, guard: () => (act) => act, doubt: () => {},
};

// The .dk of a phone that is not shown, dressed in the look as the Deck view's is.
function wornDeck(look) {
  const phone = createPhone();
  phone.wear(look, look.values);
  phone.destroy();
  return phone.deck;
}

// key() is the key in the panel, as it is now; look() is the worn look and number() the key's number.
export function scriptTest({
  api, key, look, number,
}) {
  const { id } = key();
  let alive = true;
  let request = null; // of the test that runs
  let done = null; // the last answer, with how long it took and the tiles
  let live = null; // draws the preview
  let drawn = ''; // what the preview was made of

  const button = el('button', {
    type: 'button', class: 'btn', 'data-focus': 'test', onClick: run,
  }, 'Test');
  const refused = el('p', { class: 'error', role: 'alert' });
  const slow = el('p', { class: 'dim', role: 'status', hidden: true });
  const preview = el('div', { class: 'k-preview', inert: true, hidden: true });
  const out = el('pre', { class: 'code wrap', tabindex: '0' });
  const err = el('pre', { class: 'code wrap error', tabindex: '0' });
  const why = el('p', { class: 'error' }); // "Exit code 1", "Timed out"
  const output = el('div', { class: 'field', 'aria-live': 'polite', hidden: true },
    el('label', {}, 'Output'), out, err, why);
  const node = el('div', { class: 'l-test' }, button, refused, slow, preview, output);

  // What follows the key: the preview's label, size and number, the look, and the word on time.
  function paint() {
    const shown = key();
    const long = done && done.took > SLOW && shown.action.every === 30
      ? `This took ${Math.round(done.took / 1000)} s. A longer interval is easier on your Mac.` : '';
    if (slow.textContent !== long) slow.textContent = long;
    slow.hidden = !long;
    preview.hidden = !done?.tiles;
    if (preview.hidden) return;
    const made = {
      id,
      kind: 'widget.script',
      label: shown.label,
      w: shown.w,
      h: shown.h,
      hold: shown.hold,
      ref: String(shown.action.every ?? ''), // as the layout sends the interval
    };
    const worn = look();
    const mark = JSON.stringify([made, worn, number()]);
    if (mark === drawn) return;
    drawn = mark;
    live?.destroy();
    const face = el('button', {
      type: 'button', class: 'key', tabindex: '-1', 'data-n': number(),
    });
    const grid = el('div', { class: 'grid' }, face);
    grid.style.setProperty('--cols', made.w);
    const deck = wornDeck(worn);
    deck.replaceChildren(grid);
    preview.replaceChildren(deck);
    live = done.tiles.mountLive(face, made, TOOLS);
    live.update({ link: 'on', widgets: { items: { [id]: done.view } } }, true);
  }

  function print() {
    output.hidden = !done;
    if (!done) return;
    out.textContent = done.out.join('\n');
    err.textContent = done.err.join('\n');
    why.textContent = done.view.error ?? '';
    // A run that printed nothing at all leaves one empty box.
    out.hidden = !done.out.length && (done.err.length > 0 || !!done.view.error);
  }

  async function run() {
    if (request) return;
    const { script, project } = key().action;
    const mine = new AbortController();
    const late = setTimeout(() => mine.abort(), LIMIT);
    request = mine;
    done = null;
    drawn = '';
    refused.textContent = '';
    // Not disabled, so that the focus of the keyboard stays.
    button.setAttribute('aria-disabled', 'true');
    paint();
    print();
    // The phone's file of tiles. Without it the output is shown alone.
    const loading = bringTiles().catch(() => null);
    const started = performance.now();
    try {
      const answer = await api.post('/admin/script/test', { script, project }, mine.signal);
      const took = performance.now() - started;
      const tiles = await loading;
      if (!alive) return;
      done = { ...answer, took, tiles };
    } catch (error) {
      if (!alive) return;
      refused.textContent = error.message;
    } finally {
      clearTimeout(late);
    }
    request = null;
    button.removeAttribute('aria-disabled');
    print();
    paint();
  }

  return {
    id,
    node,
    paint,
    // A run goes on without its panel, as after a tap. The Mac ends it after 30 s.
    destroy() {
      alive = false;
      live?.destroy();
    },
  };
}
