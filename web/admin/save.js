// The autosave. A refused field is set back to what was last saved in a copy, so
// that it does not hold up the rest; a write that fails is tried again; and
// another window's version is replaced only when the person says so.

const DELAY = 400; // ms after the last change
const AGAIN = [5000, 15000, 60000]; // ms before each new try of a failed save
const MOST = 5; // copies sent after a refusal, for one save

// The lists of the configuration whose items are set back as a whole, and the
// field by which a key names one of their items.
const LISTS = { projects: 'project', prompts: 'prompt', reasons: null, macros: 'macro' };

const INDEX = /^\d+$/;

// Sets a field of a thing back to what another has, or takes it away.
function setBack(thing, was, name) {
  if (was[name] === undefined) delete thing[name];
  else thing[name] = structuredClone(was[name]);
}

// The key with this ID, on whatever page it is.
const keyOf = (deck, id) => deck.profiles.flatMap((profile) => profile.pages)
  .flatMap((page) => page.keys ?? []).find((key) => key.id === id);

// Sets back the keys whose action names an item that is left out: a key that
// accepted has is as it was there, and one that it does not have is left out too.
function dropKeys(deck, accepted, field, id) {
  for (const profile of deck.profiles) {
    for (const page of profile.pages) {
      page.keys = (page.keys ?? []).flatMap((key) => {
        if (key.action[field] !== id) return [key];
        const was = keyOf(accepted, key.id);
        return was ? [structuredClone(was)] : [];
      });
    }
  }
}

// An item of one of the lists, or a setting.
function restore(next, accepted, way) {
  const [list, at] = way;
  if (list === 'settings') {
    // A list in the settings is set back whole.
    const end = way.findIndex((part) => INDEX.test(part));
    const names = way.slice(0, end < 0 ? way.length : end);
    const last = names.pop();
    let to = next;
    let was = accepted;
    for (const name of names) {
      to = to?.[name];
      was = was?.[name];
    }
    if (names.length && to && was) setBack(to, was, last);
    return;
  }
  const item = Object.hasOwn(LISTS, list) && next[list]?.[at];
  if (!item) return;
  const was = accepted[list]?.find((other) => other.id === item.id);
  if (was) {
    next[list][at] = structuredClone(was);
    return;
  }
  next[list].splice(at, 1);
  if (LISTS[list]) dropKeys(next, accepted, LISTS[list], item.id);
}

// The keys that accepted has and that stand on pages that are left out go back
// to where accepted has them. False if the page of one is gone.
function bringBack(next, accepted, lost) {
  const before = accepted.profiles.flatMap((profile) => profile.pages)
    .flatMap((page) => (page.keys ?? []).map((key, at) => ({ key, at, page: page.id })));
  const after = next.profiles.flatMap((profile) => profile.pages);
  for (const { id } of lost.flatMap((page) => page.keys ?? [])) {
    const was = before.find((place) => place.key.id === id);
    if (!was) continue;
    const home = after.find((page) => page.id === was.page);
    if (!home) return false;
    home.keys ??= [];
    home.keys.splice(was.at, 0, structuredClone(was.key));
  }
  return true;
}

// A key, or a field of a page or a profile. What is found by its ID in accepted
// is set back where it is now; what accepted does not have is left out, its
// keys are seen to by bringBack, and the keys that name it by dropKeys. False if
// a key that accepted has could not be kept.
function restoreInDeck(next, accepted, way) {
  const [, p, under, g, inner, k] = way;
  const profile = next.profiles[p];
  if (!profile) return true;
  const pages = accepted.profiles.flatMap((other) => other.pages);
  const page = under === 'pages' && g !== undefined ? profile.pages[g] : null;
  if (page && inner === 'keys' && k !== undefined) {
    const key = page.keys?.[k];
    if (!key) return true;
    const was = keyOf(accepted, key.id);
    if (was) page.keys[k] = structuredClone(was);
    else page.keys.splice(k, 1);
    return true;
  }
  const thing = page ?? profile;
  const name = page ? inner : under;
  if (!name || (under === 'pages' && g !== undefined && !page)) return true;
  const was = (page ? pages : accepted.profiles).find((other) => other.id === thing.id);
  if (was) {
    setBack(thing, was, name);
    return true;
  }
  const lost = page ? [page] : profile.pages;
  if (page) profile.pages.splice(g, 1);
  else next.profiles.splice(p, 1);
  if (!bringBack(next, accepted, lost)) return false;
  dropKeys(next, accepted, page ? 'page' : 'profile', thing.id);
  return true;
}

// A copy of config in which what path names is as accepted has it, or null if
// the path fits nothing, the copy would be the same, or it would be without a
// key that accepted has and the person did not remove.
export function salvage(config, accepted, path) {
  const next = structuredClone(config);
  const way = path.match(/[^.[\]]+/g) ?? [];
  if (way[0] === 'profiles') {
    if (!restoreInDeck(next, accepted, way)) return null;
  } else restore(next, accepted, way);
  return JSON.stringify(next) === JSON.stringify(config) ? null : next;
}

const SIGNED_OUT = { code: 'auth', message: 'Open the editor from the menu bar icon', path: '' };
const REPLACED = { code: 'conflict', message: 'Changed in another window', path: '' };

// onStatus is told how a save goes: {kind: 'saving'}, {kind: 'saved'},
// {kind: 'refused', count, invalid} (all but what was refused is saved),
// {kind: 'failed', error, invalid} (nothing is), {kind: 'conflict'} or, once the
// configuration was replaced, {kind: 'idle'}. onReplaced is given the
// configuration that took the place of the one before.
export function createSaver({ api, onStatus, onReplaced }) {
  let config;
  let rev;
  let accepted; // the configuration as it was last saved
  let timer = 0;
  let again = 0; // the timer of the next try
  let tries = 0;
  let due = false; // a try came while the window was not to be seen
  let unsent = false;
  let sending = null; // the save under way
  let conflict = false;
  let failure = null; // why what is on the screen is not wholly saved
  let failed = false; // the last save wrote nothing
  let stopped = false;
  let version = 0; // counts the replacements, so that an older answer is dropped
  let waiters = []; // callers of whenSaved

  function settle(why) {
    const list = waiters;
    waiters = [];
    for (const waiter of list) {
      if (why) waiter.reject(why);
      else waiter.resolve();
    }
  }

  function clearTimers() {
    clearTimeout(timer);
    clearTimeout(again);
    timer = 0;
    again = 0;
    due = false;
  }

  function later() {
    again = setTimeout(() => {
      again = 0;
      if (document.hidden) due = true;
      else retry();
    }, AGAIN[Math.min(tries++, AGAIN.length - 1)]);
  }

  // Sends the configuration. One PUT at a time; what changes meanwhile goes
  // after it.
  function flush() {
    clearTimeout(timer);
    timer = 0;
    if (sending) return sending;
    if (!unsent || conflict || stopped) return Promise.resolve();
    sending = send();
    return sending;
  }

  async function send() {
    const mine = version;
    unsent = false;
    failed = false;
    failure = null;
    clearTimeout(again);
    onStatus({ kind: 'saving' });
    let body = structuredClone(config);
    const refusals = [];
    let status;
    for (;;) {
      try {
        const answer = await api.put('/admin/config', { rev, config: body });
        if (mine !== version) return;
        rev = answer.rev;
        accepted = body;
        tries = 0;
        failure = refusals[0] ?? null;
        status = refusals.length
          ? { kind: 'refused', count: refusals.length, invalid: refusals[0] } : { kind: 'saved' };
      } catch (err) {
        if (mine !== version) return;
        if (err.code === 'conflict') {
          conflict = true;
          failure = err;
          clearTimers();
          status = { kind: 'conflict' };
          break;
        }
        if (err.path) {
          refusals.push(err);
          const next = refusals.length <= MOST ? salvage(body, accepted, err.path) : null;
          if (next) {
            body = next;
            continue;
          }
        }
        failed = true;
        failure = refusals[0] ?? err;
        status = { kind: 'failed', error: err, invalid: refusals[0] };
        // What was refused is refused again until it is changed.
        if (!err.path && !stopped) later();
      }
      break;
    }
    sending = null;
    // A save that a newer change has already overtaken is not said to be saved.
    if (!(unsent && status.kind === 'saved')) onStatus(status);
    if (unsent && !conflict && !stopped) {
      if (!timer || waiters.length) flush();
    } else {
      settle(failure ?? (stopped ? SIGNED_OUT : null));
    }
  }

  function save(next) {
    config = next;
    if (stopped) return;
    unsent = true;
    if (conflict) return;
    failure = null;
    failed = false;
    tries = 0;
    clearTimers();
    onStatus({ kind: 'saving' });
    timer = setTimeout(flush, DELAY);
  }

  function whenSaved() {
    if (stopped) return Promise.reject(SIGNED_OUT);
    if (conflict) return Promise.reject(failure);
    if (!sending && !unsent) return failure ? Promise.reject(failure) : Promise.resolve();
    const done = new Promise((resolve, reject) => { waiters.push({ resolve, reject }); });
    flush();
    return done;
  }

  // Sends at once what is not saved.
  function retry() {
    if (stopped || conflict || !(failed || unsent || sending)) return Promise.resolve();
    clearTimeout(again);
    again = 0;
    if (!sending) unsent = true;
    return flush();
  }

  // The answer to "Keep mine": the newer version is read for its revision, and
  // for what a refused field is set back to, and this window's is sent over it.
  // It rejects only if that version can't be read.
  async function overwrite() {
    const mine = version;
    const theirs = await api.get('/admin/config');
    if (mine !== version || stopped) return;
    rev = theirs.rev;
    accepted = theirs.config;
    conflict = false;
    unsent = true;
    await flush();
  }

  // Takes a configuration as read. What was not saved of the one before is gone.
  function start(next, nextRev) {
    const replaced = accepted !== undefined;
    version++;
    clearTimers();
    unsent = false;
    sending = null;
    conflict = false;
    failure = null;
    failed = false;
    stopped = false;
    tries = 0;
    config = next;
    rev = nextRev;
    accepted = structuredClone(next);
    settle(REPLACED);
    if (!replaced) return;
    onStatus({ kind: 'idle' });
    onReplaced(next);
  }

  // Nothing more is sent: the sign-in has ended, or nothing can be saved.
  function stop() {
    stopped = true;
    clearTimers();
    settle(SIGNED_OUT);
  }

  document.addEventListener('visibilitychange', () => {
    if (document.hidden || !due) return;
    due = false;
    retry();
  });

  return {
    start,
    save,
    whenSaved,
    retry,
    overwrite,
    stop,
    get config() { return config; },
    get rev() { return rev; },
    // Whether something on the screen is in no file.
    get unsaved() { return !stopped && (unsent || sending !== null || failure !== null); },
  };
}
