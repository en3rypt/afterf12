// The part "Follow-ups" of the Claude page: the hook that waits for a stored
// prompt. It goes into the same settings file as the other hooks, so it is
// shown, added and removed with their requests.

import { el } from '/s/shared/dom.js';
import { note } from './parts.js';

const WHAT = 'Send a stored prompt from the phone to a Claude session that has finished. '
  + 'Claude then works on it with the permissions that session has, perhaps without asking.';
const HOOKS_OFF = 'Turn Claude on above first.';
const TOO_OLD = 'Needs Claude Code 2.1.333 or newer.';
const TOO_OLD_ON = `${TOO_OLD} Turn it off, or Claude may wait after every answer.`;
const ON = 'On. A session that has finished waits up to 8 hours for a prompt.';

// The first Claude Code that knows the waiting hook.
const FIRST = [2, 1, 333];

// Reports whether the version is known to be new enough.
function knows(version) {
  const parts = /^(\d+)\.(\d+)\.(\d+)$/.exec(version);
  if (!parts) return false;
  const at = FIRST.findIndex((n, i) => Number(parts[i + 1]) !== n);
  return at < 0 || Number(parts[at + 1]) > FIRST[at];
}

// policies holds the sentences of the policies "blocked" and "managed". reload
// asks how Claude stands, after a change.
export function followPart({ api, policies, reload }) {
  let alive = true;
  let status = null; // the answer of GET /admin/claude, null while there is none
  let scope = null; // what the requests name, as that answer was asked
  let key = ''; // the scope as a string
  let plan = null; // what "Turn on" would write, once shown
  let planAsked = 0;

  const hooksOff = el('p', {}, HOOKS_OFF);
  const tooOld = el('p', {}, TOO_OLD);
  const policyText = el('span');
  const policy = note('warn', policyText);
  const show = el('button', { type: 'button', class: 'btn', onClick: showPlan }, 'Show what will be added');

  const path = el('p', { class: 'path' });
  const events = el('p', { class: 'dim' });
  const code = el('pre', { class: 'code fill', tabindex: '0' });
  const turnOn = el('button', { type: 'button', class: 'btn', 'data-main': true, onClick: install }, 'Turn on');
  const planBox = el('div', { class: 'plan stack fill' },
    path,
    events,
    code,
    el('div', { class: 'row' },
      el('button', { type: 'button', class: 'btn', onClick: copy }, 'Copy'),
      el('button', { type: 'button', class: 'btn', onClick: () => { fail(''); dropPlan(); } }, 'Cancel'),
      turnOn));

  // The backup's path can be longer than the column.
  const message = el('p', { class: 'path', role: 'status' });
  const on = el('p', { role: 'status' }, ON);
  const error = el('p', { class: 'error', role: 'alert' });
  const turnOff = el('button', { type: 'button', class: 'btn', onClick: uninstall }, 'Turn off');

  const node = el('div', { class: 'claude follow stack' },
    el('p', {}, WHAT),
    hooksOff, tooOld, policy, show, planBox, message, on, error, turnOff);

  function fail(text) {
    error.textContent = text;
  }

  function render() {
    const installed = !!status?.installed;
    // Without the other hooks there is nothing to turn off: the plan that does
    // it would add them.
    const waits = installed && status.follow;
    const known = !!status && knows(status.version);
    const off = installed && known && !waits;
    const blocked = status?.policy === 'blocked';

    hooksOff.hidden = !(status?.found && !installed);
    tooOld.textContent = waits ? TOO_OLD_ON : TOO_OLD;
    tooOld.hidden = !status || known || !hooksOff.hidden;
    policyText.textContent = policies[status?.policy] ?? '';
    policy.hidden = !(off && policyText.textContent);
    show.hidden = !off || plan !== null || blocked;
    planBox.hidden = !off || plan === null || blocked;
    if (plan) {
      path.textContent = plan.path;
      events.textContent = plan.added.join(', ');
      code.textContent = plan.after;
    }
    message.hidden = message.textContent === '';
    on.hidden = !waits || !known;
    turnOff.hidden = !waits;
  }

  function dropPlan() {
    planAsked++;
    plan = null;
    render();
  }

  async function showPlan() {
    const mine = ++planAsked;
    fail('');
    message.textContent = '';
    try {
      const next = await api.post('/admin/claude/plan', { ...scope, follow: true });
      if (!alive || mine !== planAsked) return;
      plan = next;
    } catch (err) {
      if (!alive || mine !== planAsked) return;
      fail(err.message);
      reload(); // the state may be another one by now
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
    const asked = key;
    fail('');
    turnOn.disabled = true;
    try {
      const { backup } = await api.post('/admin/claude/install', { planId: plan.id });
      if (!alive) return;
      plan = null;
      await reload();
      // A file that did not exist has no backup.
      const kept = backup ? ` A backup is at ${backup}.` : '';
      if (asked === key) message.textContent = `Added.${kept} Restart open Claude sessions.`;
      render();
    } catch (err) {
      if (alive) {
        fail(err.message);
        dropPlan(); // so that it can be shown anew
      }
    }
    turnOn.disabled = false;
  }

  // The plan without the waiting hook, written without being shown: it takes
  // out only what was added.
  async function uninstall() {
    fail('');
    turnOff.disabled = true;
    try {
      const { id } = await api.post('/admin/claude/plan', { ...scope, follow: false });
      if (!alive) return;
      await api.post('/admin/claude/install', { planId: id });
      if (!alive) return;
      message.textContent = '';
      await reload();
    } catch (err) {
      if (alive) {
        fail(err.message);
        await reload();
      }
    }
    turnOff.disabled = false;
  }

  render();

  return {
    node,
    // Shows how the scope stands.
    show(next, body) {
      const nextKey = JSON.stringify(body);
      if (nextKey !== key) fail('');
      status = next;
      scope = body;
      key = nextKey;
      // A plan and "Added." are only for as long as the state that they belong to.
      const waits = !!status?.installed && status.follow;
      if (!status?.installed || waits) {
        planAsked++;
        plan = null;
      }
      if (!waits) message.textContent = '';
      render();
    },
    destroy() {
      alive = false;
      node.remove();
    },
  };
}
