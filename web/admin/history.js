// The history on the Deck view: the changes of the page on screen, the page as it
// was, "Restore this page", and the deleted pages of a profile. The state of the
// view is in layout.js; everything here reads and changes it through ed.

import { el, newId } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { sect, twoLines, cannot, limit } from './parts.js';
import { TOO_MANY } from './kinds.js';
import { pagesSaid } from './pages.js';

const clock = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
const date = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short' });

// "Today", "Yesterday" or "27 Dec".
function dayOf(ms) {
  const day = new Date(ms).toDateString();
  const now = new Date();
  if (day === now.toDateString()) return 'Today';
  now.setDate(now.getDate() - 1);
  return day === now.toDateString() ? 'Yesterday' : date.format(ms);
}

function when(ms) {
  const day = dayOf(ms);
  if (day === 'Today' || day === 'Yesterday') return `at ${clock.format(ms)} ${day.toLowerCase()}`;
  return `at ${clock.format(ms)} on ${day}`;
}

// A key as it is compared: the program leaves out what is empty or off.
const canon = (key) => JSON.stringify(key, (_, value) => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return value;
  return Object.fromEntries(Object.entries(value)
    .filter(([, v]) => v !== '' && v !== false && v !== undefined)
    .sort(([a], [b]) => (a < b ? -1 : 1)));
});

const has = (list, id) => list.some((item) => item.id === id);
const scripts = (keys) => keys.filter((k) => k.action.type === 'widget.script').length;

export function createHistory(ed) {
  let log = null; // the changes, newest first, once they are read
  let failed = ''; // why they could not be read
  let wrong = ''; // why an earlier state could not be shown or brought back
  let stale = true; // something was changed since they were read
  let reading = false;
  let looking = null; // {page, entry, at, keys}: the earlier state on screen
  let asked = 0; // the newest request for an earlier state
  let wanted = null; // what Overview asked to be shown, until the log is read
  let gone = null; // {profile, node}: "Deleted pages" of the profile's panel

  const open = () => ed.selection?.type === 'history';

  // The earlier keys of the page on screen, or null while it is shown as it is.
  const keys = () => (looking && open() && looking.page === ed.page.id ? looking.keys : null);

  // --- Reading ---

  async function read() {
    if (reading || !stale) return;
    reading = true;
    stale = false;
    const get = () => ed.api.get('/admin/history');
    try {
      // A change that is still on its way belongs to the history, so it goes first.
      const view = await ed.whenSaved().then(get, get);
      log = view.entries ?? [];
      failed = '';
    } catch (err) {
      failed = err.message;
    }
    reading = false;
    if (!ed.alive) return;
    // Changed meanwhile: the list on screen is read once more. A profile's panel,
    // where a name may be typed, waits until it is shown again.
    if (stale && open()) {
      read();
      return;
    }
    if (wanted && !failed) answer();
    ed.historyRead();
    paintDeleted();
  }

  function again() {
    stale = true;
    read();
  }

  // --- The list of a page ---

  const touching = (pageId) => (log ?? []).filter((e) => e.pages.some((p) => p.page === pageId));

  // The states of a page, newest first. The first is the page as it is; each
  // other one is the page after that change, which the next newer change holds.
  // before: that newer one. A state without the page is none.
  function states(pageId) {
    const mine = touching(pageId);
    return mine.map((entry, i) => ({ entry, before: i ? mine[i - 1] : null }))
      .filter(({ before }) => !before?.pages.find((p) => p.page === pageId).made);
  }

  function row({ entry, before }) {
    const current = before ? keys() && looking.entry === entry.id : !keys();
    return el('li', {}, el('button', {
      type: 'button',
      class: 'item tall',
      'data-focus': `history:${entry.id}`,
      'aria-current': current ? 'true' : null,
      onClick: () => (before ? look(before.id, entry.at, entry.id) : back()),
    }, twoLines(entry.what[0] ?? 'Changed', clock.format(entry.at)),
    !before && el('span', { class: 'tag' }, 'now')));
  }

  function groups(list) {
    const days = new Map();
    for (const state of list) {
      const day = dayOf(state.entry.at);
      if (!days.has(day)) days.set(day, []);
      days.get(day).push(state);
    }
    return [...days].map(([day, made]) => el('div', { class: 'group' },
      el('h3', {}, day), el('ul', { class: 'h-list', 'aria-label': day }, made.map(row))));
  }

  // The panel at the right.
  function panel() {
    const list = states(ed.page.id);
    let body;
    if (failed) {
      body = [sect(null, cannot({
        kind: 'warn',
        title: "The history can't be read",
        text: failed,
        acts: ed.button('history-again', 'Try again', again),
      }))];
    } else if (!log) body = [sect(null, el('p', { role: 'status' }, 'Reading the history…'))];
    else if (!list.length) body = [sect(null, el('p', {}, 'Nothing was changed on this page in the last 30 days.'))];
    else body = groups(list);
    if (wrong) body.unshift(sect(null, el('p', { class: 'error', role: 'alert' }, wrong)));
    return {
      title: `History of ${ed.page.name}`,
      body,
      foot: [el('p', { class: 'hint' }, 'Kept for 30 days, on this computer only.')],
    };
  }

  // --- Looking back ---

  // The page as the change before `from` left it: `from` holds it. at is its
  // time, entry its row in the list.
  async function look(from, at, entry) {
    const on = ed.page.id;
    const mine = ++asked;
    wrong = '';
    let earlier;
    try {
      earlier = await ed.api.get(
        `/admin/history/page?id=${encodeURIComponent(from)}&page=${encodeURIComponent(on)}`);
    } catch (err) {
      if (mine !== asked || !ed.alive) return;
      wrong = err.message;
      again(); // what is no longer kept leaves the list
      ed.historyRead();
      return;
    }
    if (mine !== asked || !ed.alive || !open() || ed.page.id !== on) return;
    looking = { page: on, entry, at, keys: earlier.keys ?? [] };
    ed.showEarlier();
  }

  // Ends looking back, without drawing.
  function leave() {
    looking = null;
    wanted = null;
    wrong = '';
    asked++;
  }

  function back() {
    if (!keys()) return;
    leave();
    ed.showEarlier();
  }

  // The IDs of the keys that are not now as they were.
  function differing() {
    const now = new Map(ed.page.keys.map((k) => [k.id, k]));
    const then = new Map((keys() ?? []).map((k) => [k.id, k]));
    return [...new Set([...now.keys(), ...then.keys()])]
      .filter((id) => !now.has(id) || !then.has(id) || canon(now.get(id)) !== canon(then.get(id)))
      .map((id) => ({ was: then.get(id), is: now.get(id) }));
  }

  // The cells of the earlier page that are outlined, by their slot.
  function marks() {
    const slots = new Set();
    if (!keys()) return slots;
    for (const { was, is } of differing()) {
      if (was) slots.add(was.slot);
      if (is) slots.add(ed.keyOver(is.slot)?.slot ?? is.slot);
    }
    return slots;
  }

  // --- Over and under the phone ---

  const heading = el('b');
  const counted = el('span');
  const backButton = el('button', {
    type: 'button', class: 'btn', onClick: () => { back(); ed.focusHistory(); },
  }, 'Back to now');
  const restoreButton = el('button', {
    type: 'button', class: 'btn', 'data-main': true, onClick: () => restore(),
  }, 'Restore this page');
  const banner = el('div', { class: 'h-banner', hidden: true },
    icon('history'), el('p', { role: 'status' }, heading, ' ', counted), backButton, restoreButton);
  const keeps = el('p', { class: 'h-keeps', hidden: true },
    'Restoring changes only this page. Other pages, your phones and whatever you changed elsewhere '
    + 'since then stay as they are.');

  function paint() {
    const shown = !!keys();
    banner.hidden = !shown;
    keeps.hidden = !shown;
    if (!shown) return;
    const n = differing().length;
    let text = `${n} keys were different.`;
    if (n === 0) text = 'No key was different.';
    if (n === 1) text = 'One key was different.';
    const title = `${ed.page.name} as it was ${when(looking.at)}.`;
    if (heading.textContent !== title) heading.textContent = title;
    if (counted.textContent !== text) counted.textContent = text;
    if (n) restoreButton.removeAttribute('aria-disabled');
    else restoreButton.setAttribute('aria-disabled', 'true');
  }

  // --- Bringing back ---

  // What a key needs that is gone, or ''. pageId is where the key goes.
  function lost({ action }, profile, pageId) {
    const { config } = ed;
    if (action.type === 'macro' && action.macro && !has(config.macros, action.macro)) return 'macro';
    if (action.type === 'claude.prompt' && action.prompt && !has(config.prompts, action.prompt)) return 'prompt';
    if (action.project && !has(config.projects, action.project)) return 'project';
    if (action.type === 'page' && action.page && action.page !== pageId && !has(profile.pages, action.page)) {
      return 'page';
    }
    if (action.type === 'profile' && action.profile && !has(config.profiles, action.profile)) return 'profile';
    return '';
  }

  // The keys on every page but this one.
  const elsewhere = (pageId) => ed.config.profiles.flatMap((p) => p.pages)
    .filter((g) => g.id !== pageId).flatMap((g) => g.keys);

  // The earlier keys as they can come back to the page, and what is said of
  // those that stay out. A key whose ID is now on another page gets a new one.
  function returning(earlier, profile, pageId) {
    const taken = new Set(elsewhere(pageId).map((k) => k.id));
    const back = [];
    let left = '';
    for (const key of earlier) {
      const why = lost(key, profile, pageId);
      if (why) left += ` ${ed.keyName(key)} was left out: its ${why} is gone.`;
      else back.push({ ...structuredClone(key), ...(taken.has(key.id) && { id: newId('k') }) });
    }
    return { back, left };
  }

  const tooMany = (back, pageId) => !!scripts(back)
    && scripts(elsewhere(pageId)) + scripts(back) > ed.limits.scripts;

  function restore() {
    if (!keys() || !differing().length) return;
    const on = ed.page;
    const { back, left } = returning(looking.keys, ed.profile, on.id);
    if (tooMany(back, on.id)) {
      ed.say(TOO_MANY);
      return;
    }
    leave();
    ed.change(() => { on.keys = back; });
    ed.render();
    ed.done(`Restored.${left}`, ed.undoLast);
    ed.focusHistory();
  }

  // --- Deleted pages ---

  // Those of the profile that are kept, each as it was before it went.
  function deleted(profileId) {
    const there = new Set(ed.config.profiles.flatMap((p) => p.pages).map((g) => g.id));
    const found = new Map();
    for (const entry of log ?? []) {
      for (const p of entry.pages) {
        if (p.profile !== profileId || p.made || there.has(p.page) || found.has(p.page)) continue;
        found.set(p.page, { entry: entry.id, at: entry.at, page: p.page, name: p.name });
      }
    }
    return [...found.values()];
  }

  async function bringBack({ entry, page: id }) {
    const profileId = ed.profile.id;
    wrong = '';
    let was;
    try {
      was = await ed.api.get(`/admin/history/page?id=${encodeURIComponent(entry)}&page=${encodeURIComponent(id)}`);
    } catch (err) {
      if (!ed.alive) return;
      wrong = err.message;
      again();
      paintDeleted();
      return;
    }
    const profile = ed.config.profiles.find((p) => p.id === profileId);
    // Also a second click, whose page is there by now.
    if (!ed.alive || !profile || profile.pages.length >= ed.limits.pages
      || ed.config.profiles.some((p) => has(p.pages, id))) return;
    const { back, left } = returning(was.keys ?? [], profile, id);
    if (tooMany(back, id)) {
      wrong = TOO_MANY;
      paintDeleted();
      return;
    }
    ed.change(() => profile.pages.push({ ...structuredClone(was), keys: back }));
    ed.turnTo(profileId, id);
    ed.showPage(id);
    ed.done(`Brought back the page ${was.name}.${left}`, ed.undoLast);
    ed.focusTab();
  }

  function paintDeleted() {
    if (!gone) return;
    const { profile: profileId, node } = gone;
    const profile = ed.config.profiles.find((p) => p.id === profileId);
    const list = profile ? deleted(profileId) : [];
    const full = !!profile && profile.pages.length >= ed.limits.pages;
    const most = full && limit(pagesSaid(profile.pages.length, ed.limits.pages, 'bring one back'));
    node.hidden = !list.length && !wrong;
    const items = list.map((page) => el('li', { class: 'line' },
      el('div', { class: 'grow' }, twoLines(page.name, `Deleted ${dayOf(page.at)}`)),
      ed.button(`bring:${page.page}`, 'Bring it back', () => { if (!full) bringBack(page); }, {
        'aria-label': `Bring back the page ${page.name}`,
        ...(full && { 'aria-disabled': 'true', 'aria-describedby': most.id }),
      })));
    // A button that had the focus keeps it through the drawing.
    const held = node.contains(document.activeElement) ? document.activeElement.dataset.focus : null;
    node.replaceChildren(...[
      el('h3', {}, 'Deleted pages'),
      el('ul', { class: 'h-list' }, items),
      list.length > 0 && most,
      wrong && el('p', { class: 'error', role: 'alert' }, wrong),
    ].filter(Boolean));
    if (held) node.querySelector(`[data-focus="${held}"]`)?.focus();
  }

  // The section of a profile's panel. fresh: the panel was not on screen before.
  function deletedSection(profileId, fresh) {
    if (fresh) {
      wrong = '';
      read();
    }
    gone = { profile: profileId, node: el('section', { class: 'sect', hidden: true }) };
    paintDeleted();
    return gone.node;
  }

  // --- From elsewhere ---

  // "History" in the bar.
  function toggle() {
    if (open()) {
      ed.select(null);
      return;
    }
    wrong = '';
    stale = true;
    read();
    ed.select({ type: 'history' });
  }

  // Overview's "Restore": the page as it was before that change. "All history"
  // names no change: the list of the page on screen is all it asks for.
  function show({ entry, page }) {
    const owner = ed.config.profiles.find((p) => has(p.pages, page));
    if (owner) ed.turnTo(owner.id, page);
    ed.select({ type: 'history' });
    wanted = entry ? { entry, page } : null;
    stale = true;
    read();
  }

  function answer() {
    const { entry, page } = wanted;
    wanted = null;
    const mine = touching(page);
    const at = mine.findIndex((e) => e.id === entry);
    const info = mine[at]?.pages.find((p) => p.page === page);
    if (!open()) return;
    if (!info) {
      wrong = 'This is no longer kept';
      return;
    }
    if (ed.page.id !== page) {
      // It was deleted: the profile's panel brings it back, at its end.
      if (has(ed.config.profiles, info.profile)) {
        ed.chooseProfile(info.profile);
        ed.box.querySelector(`[data-focus="bring:${page}"]`)?.focus();
      } else wrong = 'This is no longer kept';
      return;
    }
    const older = mine[at + 1];
    look(entry, older?.at ?? mine[at].from, older?.id);
  }

  return {
    banner,
    keeps,
    keys,
    marks,
    paint,
    panel,
    deletedSection,
    toggle,
    show,
    leave,
    back,
    // A change of the deck: what is looked at is left. The list is read anew once
    // it is saved.
    changed() {
      leave();
      stale = true;
    },
    saved() {
      if (open()) read();
    },
  };
}
