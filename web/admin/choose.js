// "Choose" beside the folder of a project: the program shows the computer's own
// window and answers when it is closed. Shared and both forms that ask for a
// project use it.

import { el } from '/s/shared/dom.js';

const CHOOSE_LIMIT = 5 * 60_000; // ms for choosing a folder; the program gives up after as long

let unable = false; // the program has no window for choosing a folder here

// One for each view that has such a field. A button is built anew with its
// field, so its state is kept here; redraw builds the fields anew.
export function folderChooser(api, redraw) {
  let open = null; // ends the request, while the window is open
  let failed = null; // {of, message}: why no folder was chosen

  // done takes the path, "" if the person gave up, draws anew and returns the
  // field.
  async function choose(of, done) {
    if (open) return;
    const left = new AbortController();
    open = left;
    failed = null;
    redraw();
    const late = setTimeout(() => left.abort(), CHOOSE_LIMIT);
    let path = '';
    try {
      ({ path } = await api.post('/admin/choose', undefined, left.signal));
    } catch (err) {
      // A request that was ended here is given up too.
      if (!left.signal.aborted) {
        failed = { of, message: err.message };
        unable = err.code === 'unsupported';
      }
    }
    clearTimeout(late);
    if (open !== left) return; // it was ended with its field
    open = null;
    const field = done(path);
    // The button that had the focus is gone: its field has it instead.
    if (unable && document.activeElement === document.body) field?.focus();
  }

  return {
    // The field with "Choose" beside it. of names what the folder is for, label
    // is the ID of the field's label, focus the button's data-focus.
    beside(control, { of, label, focus, done }) {
      if (unable) return control;
      return el('div', { class: 'e-choose' }, control, el('button', {
        type: 'button',
        class: 'btn',
        'data-focus': focus,
        'aria-describedby': label,
        // Not disabled, so that the focus stays on it.
        'aria-disabled': open ? 'true' : null,
        onClick: () => choose(of, done),
      }, open ? 'Choosing' : 'Choose'));
    },
    why: (of) => (failed?.of === of ? failed.message : ''),
    forget() { failed = null; },
    // With the field goes what was asked for it.
    end() {
      open?.abort();
      open = null;
    },
  };
}
