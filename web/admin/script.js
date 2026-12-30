// The test of a script key (spec 68.5): one run on the Mac, then the key as the
// phone will show it and what was printed.

import { el } from '/s/shared/dom.js';
import { loadLooks } from './look.js';

const LIMIT = 40000; // ms for the request: a run takes 30 s at most, and 3 s more to be ended
const SLOW = 3000; // ms from which a run is long for an interval of 30 s

// The preview is a picture: nothing on it can be pressed.
const TOOLS = {
  now: () => Date.now(), deaf: () => true, buzz: () => {}, press: () => Promise.resolve(),
};

// The phone's drawing of its keys, loaded for the first test. null: not there.
let drawing;
function loadDrawing() {
  drawing ??= import('/s/extra/widgets.js').then(async (module) => {
    await module.ready;
    return module;
  }).catch(() => {
    drawing = undefined;
    return null;
  });
  return drawing;
}

// key() is the key in the panel, as it is now; look() is the chosen look.
export function scriptTest({ api, key, look }) {
  const { id } = key();
  let alive = true;
  let request = null; // of the test that runs
  let done = null; // the last answer, with how long it took and the drawing
  let live = null; // draws the preview
  let drawn = ''; // what the preview was made of

  const button = el('button', {
    type: 'button', class: 'btn', 'data-focus': 'test', onClick: run,
  }, 'Test');
  const refused = el('p', { class: 'error', role: 'alert' });
  const slow = el('p', { class: 'dim', role: 'status', hidden: true });
  const preview = el('div', { class: 'l-preview deck wall', inert: true, hidden: true });
  const out = el('pre', { class: 'code wrap', tabindex: '0' });
  const err = el('pre', { class: 'code wrap error', tabindex: '0' });
  const why = el('p', { class: 'error' }); // "Exit code 1", "Timed out"
  const output = el('div', { class: 'field', 'aria-live': 'polite', hidden: true },
    el('label', {}, 'Output'), out, err, why);
  const node = el('div', { class: 'l-test' }, button, refused, slow, preview, output);

  // What follows the key: the preview's label and size, and the word on time.
  function paint() {
    const shown = key();
    const long = done && done.took > SLOW && shown.action.every === 30
      ? `This took ${Math.round(done.took / 1000)} s. A longer interval is easier on your Mac.` : '';
    if (slow.textContent !== long) slow.textContent = long;
    slow.hidden = !long;
    preview.hidden = !done?.widgets;
    if (preview.hidden) return;
    Object.assign(preview.dataset, look());
    const made = {
      id,
      kind: 'widget.script',
      label: shown.label,
      w: shown.w,
      h: shown.h,
      hold: shown.hold,
      ref: String(shown.action.every ?? ''), // as the layout sends the interval
    };
    const mark = JSON.stringify(made);
    if (mark === drawn) return;
    drawn = mark;
    live?.destroy();
    const face = el('button', {
      type: 'button', class: 'key', tabindex: '-1', 'data-w': made.w, 'data-h': made.h,
    });
    preview.replaceChildren(face);
    live = done.widgets.mountLive(face, made, TOOLS);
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
    loadLooks();
    const loading = loadDrawing();
    const started = performance.now();
    try {
      const answer = await api.post('/admin/script/test', { script, project }, mine.signal);
      const took = performance.now() - started;
      const widgets = await loading;
      if (!alive) return;
      done = { ...answer, took, widgets };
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
