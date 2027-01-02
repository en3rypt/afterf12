// The row "Show usage limits" of Claude Code: our command around the user's
// status line.

import { el } from '/s/shared/dom.js';
import { FORBIDS, policies, UNWRITTEN } from './claude.js';
import { sect } from './parts.js';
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

export function usagePart({ api, ui }) {
  const product = document.documentElement.dataset.name;
  let alive = true;
  let status = null; // the server's last answer
  let plan = null; // what "Turn on" would write, once shown
  let statusAsked = 0;
  let planAsked = 0;
  let timer = 0;
  let unread = false; // the error shown is why the last asking failed
  let reviewing = false; // the panel is this part's
  let refused = null; // what the panel says of a refusal, while that is the case
  let backup = ''; // where "Turn on" kept the file as it was

  const policy = el('p', { class: 'ag-why', id: 'ag-cl-usage-why' });
  const noLine = el('p', {}, NO_LINE);
  // The backup's path can be longer than the column.
  const message = el('p', { class: 'path', role: 'status' });
  const state = el('p', { role: 'status' });
  const error = el('p', { class: 'error', role: 'alert' });
  const row = ui.fileRow('ag-cl-usage', 'Show usage limits', [tells(product), PLANS], () => part,
    policy, noLine, message, state, error);

  const code = () => el('pre', { class: 'code wrap', tabindex: '0' });
  const planPath = el('p', { class: 'path' });
  const before = code();
  const none = el('p', {}, 'None');
  const after = code();
  const head = el('div', { class: 'sect' }, ui.lead('show usage limits', 'Claude Code'), ui.path(planPath, copy));
  const lines = sect(null,
    el('div', { class: 'field' }, el('label', {}, 'Now'), before, none),
    el('div', { class: 'field' }, el('label', {}, 'After'), after));
  const stays = ui.stays();
  const managed = ui.managed();
  const backupLine = el('p', { class: 'path' });
  const changed = sect(null,
    el('p', { class: 'ag-lead' }, `${product} added its lines to one settings file of Claude Code.`), backupLine);
  const cancel = ui.cancel(() => { fail(''); ui.close(part); });
  const turnOn = el('button', { type: 'button', class: 'btn end', 'data-main': true, onClick: install }, 'Turn on');
  const turnOff = el('button', { type: 'button', class: 'btn end', 'data-danger': true, onClick: uninstall }, 'Turn off');
  const noCommand = ui.failed('bad', policies.blocked, FORBIDS, check);
  const close = ui.closer(() => ui.close(part));
  const forbidden = () => status?.wrap === 'off' && status.policy === 'blocked';

  function fail(text) {
    unread = false;
    error.textContent = text;
  }

  function render() {
    const wrap = status?.wrap;
    const blocked = status?.policy === 'blocked';
    policy.textContent = policies[status?.policy] ?? '';
    policy.hidden = !(blocked || (status?.policy === 'managed' && wrap !== 'on'));
    row.set(wrap === 'on', wrap === 'on' || (wrap === 'off' && !blocked), forbidden() ? policy.id : '');

    // It says what turning on does, so it goes where that can't be done.
    noLine.hidden = !(wrap === 'off' && !status.line && !blocked);
    if (plan) {
      planPath.textContent = plan.path;
      before.textContent = plan.before;
      before.hidden = !plan.before;
      none.hidden = !!plan.before;
      after.textContent = plan.after;
    }
    const line = wrap === 'on' ? reading(status.windows) : LEFT_ALONE[wrap] ?? '';
    // Written only when it changes, so that it isn't read out at every asking.
    if (state.textContent !== line) state.textContent = line;
    state.hidden = line === '';
    backupLine.textContent = backup ? `A backup is at ${backup}.` : '';
    backupLine.hidden = !backup;

    // The line of errors stands in the panel while that is shown.
    let errorAt = row.text;
    if (reviewing && wrap === 'on') errorAt = changed;
    else if (reviewing && plan) errorAt = head;
    if (error.parentNode !== errorAt) errorAt.append(error);
    ui.changed();
  }

  function dropPlan() {
    planAsked++;
    plan = null;
    refused = null;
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
        refused = null;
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
      refused = null;
    } catch (err) {
      if (!alive || mine !== planAsked) return;
      refused = ui.failed('bad', err.message, UNWRITTEN, check);
      render();
      load(); // the state may be another one by now
      return;
    }
    render();
  }

  // "Check again": the state is read, and after it the plan, if one can be made.
  async function check() {
    await load();
    if (alive && reviewing && status?.wrap === 'off' && !forbidden()) await showPlan();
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
      const { backup: kept } = await api.post('/admin/usage/install', { planId: plan.id });
      if (!alive) return;
      // A file that did not exist has no backup.
      backup = kept ?? '';
      message.textContent = kept ? `Added. A backup is at ${kept}.` : 'Added.';
      ui.close(part);
      await load();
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

  async function uninstall() {
    fail('');
    turnOff.disabled = true;
    try {
      await api.post('/admin/usage/uninstall');
      if (!alive) return;
      message.textContent = '';
      backup = '';
      ui.close(part);
      await load();
    } catch (err) {
      if (alive) {
        fail(err.message);
        await load();
      }
    }
    turnOff.disabled = false;
  }

  const part = {
    rows: [row],
    // Whether the limits are read, which the question of claude.js says.
    on: () => status?.wrap === 'on',
    panel() {
      if (status?.wrap === 'on') return { title: 'What was changed', body: [changed], foot: [turnOff] };
      if (forbidden()) return { title: "Usage limits can't be turned on", body: [noCommand], foot: [close] };
      if (refused) return { title: 'Review the change', body: [refused], foot: [close] };
      if (!plan || status.wrap !== 'off' || status.policy === 'blocked') return null;
      const notes = status.policy === 'managed' ? [managed] : [];
      return { title: 'Review the change', body: [head, lines, stays, ...notes], foot: [cancel, turnOn] };
    },
    opened() {
      reviewing = true;
      render();
      if (status?.wrap !== 'on' && !forbidden()) showPlan();
    },
    closed() {
      reviewing = false;
      dropPlan();
    },
    refresh: load,
    destroy() {
      alive = false;
      clearTimeout(timer);
    },
  };
  render();
  return part;
}
