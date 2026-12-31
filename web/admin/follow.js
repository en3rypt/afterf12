// The row "Take follow-up prompts" of Claude Code: the hook that waits for a
// stored prompt. It goes into the same settings file as the other hooks, so it
// is shown, added and removed with their requests.

import { el } from '/s/shared/dom.js';
import { FORBIDS, policies, UNWRITTEN } from './claude.js';
import { sect } from './parts.js';

const WHAT = 'Send a stored prompt from the phone to a Claude session that has finished. '
  + 'Claude then works on it with the permissions that session has, perhaps without asking.';
const HOOKS_OFF = 'Needs the first one.';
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

// reload asks how Claude stands, after a change.
export function followPart({ api, ui, reload }) {
  const product = document.documentElement.dataset.name;
  let alive = true;
  let status = null; // the answer of GET /admin/claude, null while there is none
  let scope = null; // what the requests name, as that answer was asked
  let key = ''; // the scope as a string
  let plan = null; // what "Turn on" would write, once shown
  let planAsked = 0;
  let reviewing = false; // the panel is this part's
  let refused = null; // what the panel says of a refusal, while that is the case
  let backup = ''; // where "Turn on" kept the file as it was
  let backupOf = ''; // the scope of that file

  const hooksOff = el('p', {}, HOOKS_OFF);
  const tooOld = el('p', {}, TOO_OLD);
  const policy = el('p', { class: 'ag-why', id: 'ag-cl-follow-why' });
  // The backup's path can be longer than the column.
  const message = el('p', { class: 'path', role: 'status' });
  const on = el('p', { role: 'status' }, ON);
  const error = el('p', { class: 'error', role: 'alert' });
  const row = ui.fileRow('ag-cl-follow', 'Take follow-up prompts', [WHAT], () => part,
    hooksOff, tooOld, policy, message, on, error);

  const planPath = el('p', { class: 'path' });
  const events = el('p', {});
  const code = el('pre', { class: 'code', tabindex: '0' });
  const head = el('div', { class: 'sect' },
    ui.lead('take follow-up prompts', 'Claude Code'), ui.path(planPath, copy));
  const added = sect('What is added', events, code);
  const stays = ui.stays();
  const then = ui.after('Restart open Claude sessions.');
  const managed = ui.managed();
  const backupLine = el('p', { class: 'path' });
  const changed = sect(null,
    el('p', { class: 'ag-lead' }, `${product} added its lines to one settings file of Claude Code.`), backupLine);
  const cancel = ui.cancel(() => { fail(''); ui.close(part); });
  const turnOn = el('button', { type: 'button', class: 'btn end', 'data-main': true, onClick: install }, 'Turn on');
  const turnOff = el('button', { type: 'button', class: 'btn end', 'data-danger': true, onClick: uninstall }, 'Turn off');
  const noHook = ui.failed('bad', policies.blocked, FORBIDS, check);
  const close = ui.closer(() => ui.close(part));

  function fail(text) {
    error.textContent = text;
  }

  // Without the other hooks there is nothing to turn off: the plan that does it
  // would add them.
  const waits = () => !!status?.installed && status.follow;
  const off = () => !!status?.installed && knows(status.version) && !status.follow;
  const forbidden = () => off() && status.policy === 'blocked';

  function render() {
    const known = !!status && knows(status.version);
    const blocked = status?.policy === 'blocked';
    row.set(waits(), waits() || (off() && !blocked), forbidden() ? policy.id : '');
    hooksOff.hidden = !(status?.found && !status.installed);
    tooOld.textContent = waits() ? TOO_OLD_ON : TOO_OLD;
    tooOld.hidden = !status || known || !hooksOff.hidden;
    policy.textContent = policies[status?.policy] ?? '';
    policy.hidden = !(off() && policy.textContent);
    if (plan) {
      planPath.textContent = plan.path;
      events.textContent = plan.added.join(', ');
      code.textContent = plan.after;
    }
    on.hidden = !waits() || !known;
    backupLine.textContent = backup && backupOf === key ? `A backup is at ${backup}.` : '';
    backupLine.hidden = !backupLine.textContent;

    // The line of errors stands in the panel while that is shown.
    let errorAt = row.text;
    if (reviewing && waits()) errorAt = changed;
    else if (reviewing && plan && off()) errorAt = head;
    if (error.parentNode !== errorAt) errorAt.append(error);
    ui.changed();
  }

  function dropPlan() {
    planAsked++;
    plan = null;
    refused = null;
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
      refused = null;
    } catch (err) {
      if (!alive || mine !== planAsked) return;
      refused = ui.failed('bad', err.message, UNWRITTEN, check);
      render();
      reload(); // the state may be another one by now
      return;
    }
    render();
  }

  // "Check again": the state is read, and after it the plan, if one can be made.
  async function check() {
    await reload();
    if (alive && reviewing && off() && !forbidden()) await showPlan();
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
      const { backup: kept } = await api.post('/admin/claude/install', { planId: plan.id });
      if (!alive) return;
      ui.close(part);
      await reload();
      // A file that did not exist has no backup.
      const where = kept ? ` A backup is at ${kept}.` : '';
      if (asked === key) {
        backup = kept ?? '';
        backupOf = asked;
        message.textContent = `Added.${where} Restart open Claude sessions.`;
      }
      render();
    } catch (err) {
      if (alive && reviewing && err.code !== 'failed') {
        planAsked++;
        plan = null;
        refused = ui.failed('warn', err.message, UNWRITTEN, check);
        render();
      } else if (alive) {
        fail(err.message);
        ui.close(part); // so that it can be shown anew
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
      backup = '';
      ui.close(part);
      await reload();
    } catch (err) {
      if (alive) {
        fail(err.message);
        await reload();
      }
    }
    turnOff.disabled = false;
  }

  const part = {
    rows: [row],
    panel() {
      if (waits()) return { title: 'What was changed', body: [changed], foot: [turnOff] };
      if (forbidden()) return { title: "Follow-up prompts can't be turned on", body: [noHook], foot: [close] };
      if (refused) return { title: 'Review the change', body: [refused], foot: [close] };
      if (!plan || !off()) return null;
      const notes = status.policy === 'managed' ? [managed] : [];
      return { title: 'Review the change', body: [head, added, stays, then, ...notes], foot: [cancel, turnOn] };
    },
    opened() {
      reviewing = true;
      render();
      if (!waits() && !forbidden()) showPlan();
    },
    closed() {
      reviewing = false;
      dropPlan();
    },
    // Shows how the scope stands.
    show(next, body) {
      const nextKey = JSON.stringify(body);
      if (nextKey !== key) {
        fail('');
        refused = null;
      }
      status = next;
      scope = body;
      key = nextKey;
      // A plan and "Added." are only for as long as the state that they belong to.
      if (!status?.installed || status.follow) {
        planAsked++;
        plan = null;
        // A state that could not be read says nothing against a refusal.
        if (status) refused = null;
      }
      if (!waits()) message.textContent = '';
      render();
    },
    refresh() {},
    destroy() {
      alive = false;
    },
  };
  render();
  return part;
}
