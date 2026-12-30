// The part "Usage limits" of the Claude page: our command around the user's
// status line.

import { el } from '/s/shared/dom.js';
import { note } from './parts.js';
import { ago } from './settings.js';

const POLL = 5000; // ms between two questions while the page is open

const tells = (name) => `Claude Code tells its limits only to its status line. ${name} can listen there `
  + 'with a short command around your own. What you see in Claude stays the same.';
const PLANS = 'Claude reports limits only on the Pro, Max and Ultra plans, '
  + 'or behind a company gateway with a spend limit.';
const NO_LINE = 'You have no status line now. With one, Claude hides some hints, such as \'? for shortcuts\'.';
const WAITING = 'On. No reading yet. It comes with Claude\'s next answer in a terminal.';

// What stands for a status line that is left alone.
const LEFT_ALONE = {
  edited: 'Your status line was changed by hand, so it can\'t be restored here. In settings.json, '
    + 'remove everything in front of your own command, up to and including deck_end.',
  unusable: 'This status line has an unexpected form and is left alone.',
};

// The kinds of a window, as a sentence names them.
const WINDOWS = { '5h': '5 h', day: 'day', week: 'week', month: 'month', spend: 'spend', other: 'limit' };

// The line of a status line that is wrapped. The age is that of the newest number.
function reading(windows) {
  if (!windows.length) return WAITING;
  const used = windows.map((w) => `${WINDOWS[w.kind] ?? WINDOWS.other} ${w.used}% used`);
  return `On. ${used.join(', ')}. Read ${ago(Math.max(...windows.map((w) => w.at)))}.`;
}

// policies holds the sentences of the policies "blocked" and "managed".
export function usagePart({ api, policies }) {
  let alive = true;
  let status = null; // the server's last answer
  let plan = null; // what "Turn on" would write, once shown
  let statusAsked = 0;
  let planAsked = 0;
  let timer = 0;
  let unread = false; // the error shown is why the last asking failed

  const code = () => el('pre', { class: 'code wrap', tabindex: '0' });

  const policyText = el('span');
  const policy = note('warn', policyText);
  const noLine = el('p', {}, NO_LINE);
  const show = el('button', { type: 'button', class: 'btn', onClick: showPlan }, 'Show the change');

  const path = el('p', { class: 'path' });
  const before = code();
  const none = el('p', {}, 'None');
  const after = code();
  const turnOn = el('button', { type: 'button', class: 'btn', 'data-main': true, onClick: install }, 'Turn on');
  const planBox = el('div', { class: 'plan stack fill' },
    path,
    el('div', { class: 'field fill' }, el('label', {}, 'Now'), before, none),
    el('div', { class: 'field fill' }, el('label', {}, 'After'), after),
    el('div', { class: 'row' },
      el('button', { type: 'button', class: 'btn', onClick: copy }, 'Copy'),
      el('button', { type: 'button', class: 'btn', onClick: () => { fail(''); dropPlan(); } }, 'Cancel'),
      turnOn));

  // The backup's path can be longer than the column.
  const message = el('p', { class: 'path', role: 'status' });
  const state = el('p', { role: 'status' });
  const error = el('p', { class: 'error', role: 'alert' });
  const turnOff = el('button', { type: 'button', class: 'btn', onClick: uninstall }, 'Turn off');

  const node = el('div', { class: 'claude usage stack' },
    el('div', { class: 'field' },
      el('p', {}, tells(document.documentElement.dataset.name)),
      el('p', { class: 'dim' }, PLANS)),
    policy, noLine, show, planBox, message, state, error, turnOff);

  function fail(text) {
    unread = false;
    error.textContent = text;
  }

  function render() {
    const wrap = status?.wrap;
    const blocked = status?.policy === 'blocked';
    policyText.textContent = policies[status?.policy] ?? '';
    policy.hidden = !(blocked || (status?.policy === 'managed' && wrap !== 'on'));

    // It says what turning on does, so it goes where that can't be done.
    noLine.hidden = !(wrap === 'off' && !status.line && !blocked);
    show.hidden = wrap !== 'off' || plan !== null || blocked;
    planBox.hidden = wrap !== 'off' || plan === null || blocked;
    if (plan) {
      path.textContent = plan.path;
      before.textContent = plan.before;
      before.hidden = !plan.before;
      none.hidden = !!plan.before;
      after.textContent = plan.after;
    }
    message.hidden = message.textContent === '';

    const line = wrap === 'on' ? reading(status.windows) : LEFT_ALONE[wrap] ?? '';
    // Written only when it changes, so that it isn't read out at every asking.
    if (state.textContent !== line) state.textContent = line;
    state.hidden = line === '';
    turnOff.hidden = wrap !== 'on';
  }

  function dropPlan() {
    planAsked++;
    plan = null;
    render();
  }

  // Asks how the status line stands, and again in a moment.
  async function load() {
    const mine = ++statusAsked;
    clearTimeout(timer);
    try {
      const next = await api.get('/admin/usage');
      if (!alive || mine !== statusAsked) return;
      status = next;
      // A plan and "Added." are only for as long as the state that they belong to.
      if (status.wrap !== 'off') {
        planAsked++;
        plan = null;
      }
      if (status.wrap !== 'on') message.textContent = '';
      // The text of a status line that is left alone is there already.
      if (unread || LEFT_ALONE[status.wrap]) fail('');
    } catch (err) {
      if (!alive || mine !== statusAsked) return;
      error.textContent = err.message;
      unread = true;
    }
    render();
    timer = setTimeout(load, POLL);
  }

  async function showPlan() {
    const mine = ++planAsked;
    fail('');
    message.textContent = '';
    try {
      const next = await api.post('/admin/usage/plan');
      if (!alive || mine !== planAsked) return;
      plan = next;
    } catch (err) {
      if (!alive || mine !== planAsked) return;
      fail(err.message);
      load(); // the state may be another one by now
    }
    render();
  }

  async function copy() {
    fail('');
    try {
      await navigator.clipboard.writeText(plan.after);
    } catch (err) {
      fail(err.message);
    }
  }

  async function install() {
    fail('');
    turnOn.disabled = true;
    try {
      const { backup } = await api.post('/admin/usage/install', { planId: plan.id });
      if (!alive) return;
      // A file that did not exist has no backup.
      message.textContent = backup ? `Added. A backup is at ${backup}.` : 'Added.';
      plan = null;
      await load();
    } catch (err) {
      if (alive) {
        fail(err.message);
        dropPlan(); // so that it can be shown anew
      }
    }
    turnOn.disabled = false;
  }

  async function uninstall() {
    fail('');
    turnOff.disabled = true;
    try {
      await api.post('/admin/usage/uninstall');
      if (!alive) return;
      message.textContent = '';
      await load();
    } catch (err) {
      if (alive) {
        fail(err.message);
        await load();
      }
    }
    turnOff.disabled = false;
  }

  render();
  load();

  return {
    node,
    destroy() {
      alive = false;
      clearTimeout(timer);
      node.remove();
    },
  };
}
