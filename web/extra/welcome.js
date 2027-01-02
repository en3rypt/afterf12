// The first minute on the deck, after a pairing: what the card says, one step at a time, and the key that a step is
// about. "Skip" and "Got it" end it for good. Until then the step is kept, so that a page loaded again goes on there.

import { SECURE, store } from '/s/phone/pair.js';
import { named, rightsOf } from '/s/shared/card.js';
import { el } from '/s/shared/dom.js';

const KEPT = 'deck.new'; // set by a pairing; the step once one was passed
const ORDER = ['tap', 'hold', 'place', 'more'];
const FULL = ['keys', 'macros', 'approve', 'sessions']; // what "full control" is
// The kinds of key that do something at a tap and open nothing. A macro and a link are none of them.
const ACTS = ['app', 'system', 'clipboard', 'shortcut', 'claude.new', 'input.keys', 'input.text'];

export function createWelcome({ tools }) {
  let at = 'tap';
  let over = false;
  try {
    const kept = sessionStorage.getItem(KEPT);
    if (ORDER.includes(kept)) at = kept;
  } catch { /* storage is blocked: from the start */ }

  // The keys of the page that the deck shows, in their places: the ones that a person can press now.
  function keys() {
    const { layout, state } = tools.data();
    const pin = store.get('deck.pin');
    const profile = layout.profiles.find((p) => p.id === pin)
      || (layout.followApp && layout.profiles.find((p) => p.apps.includes(state.front)))
      || layout.profiles[0];
    const pages = profile?.pages.filter((p) => p.kind !== 'sessions') ?? [];
    const last = profile && store.get(`deck.page.${profile.id}`);
    const shown = pages.find((p) => p.id === last) ?? pages[0];
    return [...shown?.keys ?? []].sort((a, b) => a.slot - b.slot).filter((key) => key.label && !key.off && !key.draft
      && tools.can(key.need) && (SECURE || !key.kind.startsWith('input.'))
      && (key.ref !== 'mic.mute' || state.audio.hasMic));
  }

  const system = (list, ref) => list.find((key) => key.kind === 'system' && key.ref === ref);

  // The key to tap: a quieter one, a louder one, else the first that acts. A key that locks is not asked for: nothing
  // here would say what it does.
  function tapKey() {
    const list = keys().filter((key) => !key.hold);
    return system(list, 'volume.down') ?? system(list, 'volume.up')
      ?? list.find((key) => ACTS.includes(key.kind) && key.ref !== 'lock');
  }

  // The steps of this phone, as its rights and its keys are now.
  function list() {
    const { may } = tools.data().hello.device;
    if (may.every((right) => right === 'read')) return ['look'];
    return [tapKey() && 'tap', 'hold', tools.can('approve') && 'place', 'more'].filter(Boolean);
  }

  // The step of the moment: the one reached, or the next that this phone has.
  const current = (steps) => steps.find((name) => name === 'look' || ORDER.indexOf(name) >= ORDER.indexOf(at));

  function end() {
    over = true;
    try { sessionStorage.removeItem(KEPT); } catch { /* storage is blocked: it was never kept */ }
  }

  function after(step) {
    at = ORDER[ORDER.indexOf(step) + 1];
    try { sessionStorage.setItem(KEPT, at); } catch { /* storage is blocked: a reload starts anew */ }
  }

  // A name as it stands in a sentence: a long one gives way to what it is.
  const name = (text, generic) => (named(text, '') ? el('bdi', {}, text) : generic);
  const skip = { label: 'Skip', act: end };
  const done = { label: 'Got it', act: end };
  const next = (step) => ({ label: 'Next', act: () => after(step) });

  const STEPS = {
    tap: () => {
      const key = tapKey();
      const sound = { 'volume.down': 'down', 'volume.up': 'up' }[key.ref];
      return {
        title: ['Tap ', name(key.label, 'the marked key')],
        text: sound ? [name(tools.data().host, 'The computer'), ` turns its sound ${sound} a little.`] : '',
        acts: [skip],
        mark: key.id,
      };
    },
    // What the key does is said on the same card that marks it, before a finger can stay on it.
    hold: () => {
      const lock = system(keys().filter((key) => key.hold), 'lock');
      const does = lock ? [' ', name(lock.label, 'The marked key'), ' locks ', name(tools.data().host, 'the computer'), '.']
        : [];
      return {
        title: 'Some keys need a hold',
        text: ['Keep the finger down until the line is full.', ...does],
        acts: [skip, next('hold')],
        mark: lock?.id ?? null,
      };
    },
    place: () => ({
      title: 'Requests show here',
      text: 'When an agent asks you something, this place turns orange.',
      acts: [skip, next('place')],
      mark: null,
    }),
    // An iPhone can't vibrate in a browser, so its last step is about sound.
    more: () => (/iPhone/.test(navigator.userAgent)
      ? { title: 'Turn on Sound', text: "An iPhone can't vibrate here. Sound is under Settings.", acts: [done], mark: null }
      : {
        title: 'Make it yours',
        text: 'Alerts are under Settings. You make the keys on the computer.',
        acts: [done],
        mark: null,
      }),
    look: () => {
      const { device } = tools.data().hello;
      return {
        cap: 'Paired, to look only',
        title: 'This phone may only look',
        text: ['To press keys, change it on the computer: Phones, then ', name(device.name, 'this phone'), '.'],
        acts: [{
          label: 'Got it',
          // The card that says the same is not shown after this one, and these rights are no change.
          act: () => {
            end();
            tools.seen('changed', rightsOf(device));
            tools.seen('view', device.id);
          },
        }],
        mark: null,
      };
    },
  };

  function view() {
    if (over) return null;
    const { hello, layout, state } = tools.data();
    if (!hello || !layout || !state) return null;
    const steps = list();
    const step = current(steps);
    let cap = `${steps.indexOf(step) + 1} of ${steps.length}`;
    if (step === 'tap') {
      cap = FULL.every((right) => hello.device.may.includes(right)) ? 'Paired, with full control' : 'Paired';
    }
    // id: the card is deaf for a moment when another step comes under a finger.
    return { id: step, cap, ...STEPS[step]() };
  }

  return {
    view,
    // A tap on a key that did something: the one that the first step asks for leads on.
    pressed(keyId) {
      const now = view();
      if (now?.id === 'tap' && now.mark === keyId) after('tap');
    },
    destroy() {
      over = true;
    },
  };
}
