// The connection through Tailscale: what stands in its way, the plan, the switch
// and the state once it is on. It is a part of the Phones page.

import { el, clear } from '/s/shared/dom.js';
import { button, createSteps, goBack, switchOver } from './own.js';

const POLL = 1000;

const WIFI = 'Wi-Fi: what the phone shows is sent unencrypted. Use this only on a network you trust.';
const ON = 'Private: phones connect encrypted, through your tailnet. The Wi-Fi port is closed.';
const BROKEN = 'Private, but not reachable: Tailscale is off, or its rule is missing. '
  + 'Phones can\'t connect. The Wi-Fi port stays closed.';
const WORKING = 'Switching the connection. This can take a minute.';

// Why the connection can't be made private yet, by state.
const BLOCKERS = {
  missing: (product) => 'This needs Tailscale on this Mac and on the phone, signed in to the same account. '
    + `${product} doesn't install it. Get it from tailscale.com.`,
  stopped: () => 'Tailscale is installed but not connected. Open it and sign in.',
  nohttps: () => 'Your tailnet doesn\'t issue HTTPS certificates yet. '
    + 'Turn on MagicDNS and HTTPS Certificates on the DNS page of Tailscale\'s admin console.',
  busy: () => 'Tailscale already uses port 47802 for something else.',
};

// What turning the private connection on would do.
function plan({ address, command }, product) {
  const host = address.replace(/^https:\/\//, '').replace(/:\d+$/, '');
  const code = (text) => el('code', {}, text);
  return el('ul', {},
    el('li', {}, 'Tailscale will offer ', code(address),
      ` inside your tailnet and pass it to ${product} on this Mac.`),
    el('li', {}, 'It runs: ', code(command)),
    el('li', {}, 'The Wi-Fi port closes. Paired phones are removed and must be paired again, with Tailscale turned on.'),
    el('li', {}, 'The name ', code(host),
      ' will appear in public certificate logs. Rename the Mac in Tailscale first if it says too much.'),
    el('li', {}, 'Others in your tailnet can open the page, but can\'t use it without pairing.'));
}

// "Make private" or "Repair" is under way. Kept outside the view, so that leaving
// the page and coming back ends as staying would have.
let turningOn = false;

export function mountTailscale(place, {
  api, product, names, leave, onChange, onError, onBusy, onSwitching, onSwitched,
}) {
  let alive = true;
  // The private connection as last answered. The state "wifi" is off: null when
  // not asked yet, else an answer shown that way, with what is left to say. Until
  // the program has said which, it is undefined.
  let view;
  let askTimer = 0; // asks again while the connection is being switched

  const text = el('div', { role: 'status' });
  const message = el('p', { class: 'error', role: 'alert' });
  const actions = el('div', { class: 'row' });
  const questions = el('div', { class: 'ask-place' });
  const code = el('div', {}); // where the card with the pairing code stands once it is on
  // What is left to say, for the card on the Phones page.
  const noticed = el('p', { class: 'error', role: 'alert' });
  const noticedActions = el('div', { class: 'row' });
  const notice = el('div', { class: 'ts-notice' }, noticed, noticedActions);
  const steps = createSteps('Tailscale');
  steps.middle.append(el('div', { class: 'st-intro' }, el('h2', { tabindex: '-1' }, 'Tailscale')),
    el('div', { class: 'card ts-panel' }, el('div', { class: 'body' }, text, message, actions, questions)), code);
  place.append(steps.node);
  // It only takes the rule away: the phones are gone already.
  const retry = () => button('Try again', () => turn(false));

  // The text and the buttons of the connection's state, and the place of a
  // question where a button has one.
  function connectionParts() {
    switch (view.state) {
      case 'working':
        return [el('p', {}, WORKING), []];
      // Off with something left to say.
      case 'wifi':
        return [el('p', {}, WIFI), [button('Check again', () => turn())]];
      case 'ready': {
        const [make, asking] = switchOver(button('Make private'), () => turn(true, asking), names);
        return [plan(view, product), [
          make,
          button('Cancel', () => {
            view = view.left ? { ...view, state: 'wifi' } : null;
            onError('');
            changed();
            leave();
          }),
        ], asking];
      }
      case 'on':
      case 'broken': {
        const [off, asking] = back();
        if (view.state === 'broken') return [el('p', {}, BROKEN), [button('Repair', () => turn(true)), off], asking];
        return [[el('p', {}, ON), el('p', { class: 'address' }, view.address)], [off], asking];
      }
      default:
        return [el('p', {}, BLOCKERS[view.state](product)), [button('Check again', () => turn())]];
    }
  }

  function render() {
    noticed.textContent = view?.message ?? '';
    noticedActions.replaceChildren(...(view?.left ? [retry()] : []));
    // Nothing has been asked yet.
    const [words, buttons, asking] = view ? connectionParts() : [[], []];
    // A rule that is left shows on the Wi-Fi view and not on the plan.
    const onPlan = view?.left && view.state === 'ready';
    if (view?.left && !onPlan) buttons.push(retry());
    clear(text).append(...[words].flat());
    clear(actions).append(...buttons);
    clear(questions).append(...(asking ? [asking] : []));
    message.textContent = onPlan ? '' : view?.message ?? '';
  }

  function changed() {
    render();
    onChange();
  }

  // Takes an answer about the private connection; null is the state "wifi". While
  // the connection is being switched, it is asked for again until that is done.
  function take(next) {
    const was = view?.state === 'working';
    const now = next?.state === 'working';
    clearTimeout(askTimer);
    if (now && !was) onSwitching();
    else if (was && !now) onSwitched();
    view = next;
    if (now) {
      askTimer = setTimeout(follow, POLL);
      return;
    }
    if (was && next && !next.on) {
      // A change that ends off says what is left to say on the Wi-Fi view.
      if (next.left || next.message) view = { ...next, state: 'wifi' };
      // Back on Wi-Fi with nothing left to say. After turning on, the state
      // stays: it says what is missing.
      else if (!turningOn) view = null;
    }
    turningOn = false;
  }

  async function follow() {
    let next;
    try {
      next = await api.get('/admin/private');
    } catch (err) {
      if (!alive) return;
      onError(err.message);
      askTimer = setTimeout(follow, POLL);
      return;
    }
    if (!alive) return;
    onError('');
    take(next);
    // Left as it is while nothing changes, so that it is not announced again.
    if (next.state !== 'working') changed();
  }

  // Asks for the state of the private connection, or turns it on or off. asking
  // is the place of the question that sent it: while the question is there, a
  // failure is thrown, for it to say. It reports whether the program answered.
  async function turn(on, asking) {
    const held = [...actions.children, ...noticedActions.children];
    for (const node of held) node.disabled = true;
    if (!asking) clear(questions);
    onError('');
    if (on !== undefined) onBusy(true);
    let answered = false;
    try {
      const next = on === undefined
        ? await api.get('/admin/private')
        : await api.post('/admin/private', { on });
      if (!alive) return false;
      onBusy(false);
      if (on !== undefined) turningOn = on;
      take(next);
      answered = true;
    } catch (err) {
      if (!alive) return false;
      onBusy(false);
      // Nothing is drawn anew, so that the question stays.
      if (asking?.querySelector('.e-ask')) {
        for (const node of held) node.disabled = false;
        throw err;
      }
      onError(err.message);
    }
    changed();
    return answered;
  }

  // "Go back to Wi-Fi": the button and the place of its question.
  function back() {
    const [off, asking] = goBack(async () => {
      const answered = await turn(false, asking);
      // Answered: the question is done with, also where nothing was switched.
      asking.replaceChildren();
      off.setAttribute('aria-expanded', 'false');
      if (answered && alive) leave();
    }, { phones: names });
    return [off, asking];
  }

  return {
    get view() { return view; },
    notice,
    get codePlace() { return view?.state === 'on' ? code : null; },
    back,
    // At the start. Where there is nothing to ask, the view is null.
    async load(ask) {
      const next = ask ? await api.get('/admin/private') : null;
      if (!alive) return;
      // Off shows as Wi-Fi: the plan comes only on entering the part.
      take(next && !next.on && next.state !== 'working' ? { ...next, state: 'wifi' } : next);
      render();
    },
    look: () => turn(),
    destroy() {
      alive = false;
      clearTimeout(askTimer);
      steps.destroy();
    },
  };
}
