// Codex on the Agents view: the hooks that report sessions and ask the phone,
// what Codex asks, and its usage limits.

import { el } from '/s/shared/dom.js';
import { sect } from './parts.js';

const OFF = "Codex isn't connected.";
const ON = 'Codex is connected. Its requests appear on your phone while the deck is open.';
const NOT_FOUND = "Codex wasn't found on this computer.";
const MANAGED = 'Your company manages Codex settings on this computer. Check with IT before turning this on.';
const BLOCKED = "Codex settings on this computer don't allow added hooks.";
const WHAT = 'Sessions appear on the deck, and requests come to your phone.';
const TRUST = 'After this, Codex asks you to trust these hooks. Until you do, it ignores them.';
const BOTH = "Codex's config.toml has hooks too. Codex uses both and shows a warning at the start.";
const REMOVED = 'Removed. Codex may keep a note that you trusted the hooks. It has no effect.';
const REVIEW = 'Codex can review some requests by itself. '
  + 'With the first choice, your phone is asked before that review.';
const LIMITS = 'Read from the end of Codex\'s session file after each answer. Only the percentages are kept. '
  + 'Codex doesn\'t publish this format. If it changes, the limits show as unknown.';
const ASKS = [[true, 'Ask the phone first, for 45 seconds'], [false, 'Only show sessions']];
const ASK_AGAIN = 2000; // ms until the next asking, while Codex hasn't called

// What to do while Codex hasn't called.
export const trustHooks = (name) => `In Codex, type /hooks, look at the entries for ${name} and trust them. `
  + 'Then send a prompt.';

export function codexPart({ api, ui, config, save }) {
  const product = document.documentElement.dataset.name;
  const unheard = `The hooks are in place, but Codex hasn't called yet. ${trustHooks(product)}`;
  let alive = true;
  let status = null; // the server's last answer
  let plan = null; // what "Turn on" would write, once shown
  let statusAsked = 0;
  let planAsked = 0;
  let askTimer = 0;
  let unread = false; // the error shown is why the last asking failed
  let reviewing = false; // the panel is this part's
  let backup = ''; // where "Turn on" kept the file as it was

  const sentence = el('p', { role: 'status' });
  const both = el('p', {}, BOTH);
  const policy = el('p', { class: 'ag-why' });
  // The backup's path can be longer than the column.
  const message = el('p', { class: 'path', role: 'status' });
  const error = el('p', { class: 'error', role: 'alert' });
  const hooks = ui.fileRow('ag-cx-hooks', 'Report sessions and ask the phone', [WHAT], () => part,
    sentence, both, policy, message, error);

  const asks = ASKS.map(([ask, label]) => el('button', { type: 'button', onClick: () => setAsk(ask) }, label));
  const choice = el('div', { class: 'ag-use ag-choice' }, el('div', { class: 'grow' },
    el('b', {}, 'When Codex asks'),
    el('div', { class: 'seg', role: 'group', 'aria-label': 'When Codex asks' }, asks),
    el('p', {}, REVIEW)));

  const limits = ui.row('ag-cx-limits', 'Show Codex\'s usage limits', [LIMITS]);
  limits.sw.addEventListener('change', () => {
    config.settings.usage.codex = limits.sw.checked;
    save(config);
    render();
  });

  const planPath = el('p', { class: 'path' });
  const planEvents = el('p', {});
  const planCode = el('pre', { class: 'code', tabindex: '0' });
  const head = el('div', { class: 'sect' }, ui.path(planPath, copy));
  const added = sect('What is added', planEvents, planCode);
  const stays = ui.stays();
  const then = ui.after(TRUST);
  const backupLine = el('p', { class: 'path' });
  const changed = sect(null,
    el('p', { class: 'ag-lead' }, `${product} added its handlers to one settings file of Codex.`), backupLine);
  const cancel = ui.cancel(() => { fail(''); ui.close(part); });
  const turnOn = el('button', { type: 'button', class: 'btn end', 'data-main': true, onClick: install }, 'Turn on');
  const turnOff = el('button', { type: 'button', class: 'btn end', 'data-danger': true, onClick: uninstall }, 'Turn off');

  function fail(text) {
    unread = false;
    error.textContent = text;
  }

  const blocked = () => status?.policy === 'blocked';

  function render() {
    const installed = !!status?.installed;
    let text = '';
    if (status) text = OFF;
    if (installed) text = status.seen ? ON : unheard;
    if (status && !status.found) text = NOT_FOUND;
    // Written only when it changes, so that it isn't read out at every asking.
    if (sentence.textContent !== text) sentence.textContent = text;
    hooks.set(installed, !!status?.found && (installed || !blocked()));
    both.hidden = !(status?.found && status.both);
    policy.textContent = blocked() ? BLOCKED : MANAGED;
    policy.hidden = !(status?.found && (blocked() || (status.policy === 'managed' && !installed)));

    choice.hidden = !installed;
    asks.forEach((button, i) => button.setAttribute('aria-pressed', String(config.settings.codex.ask === ASKS[i][0])));
    limits.node.hidden = !installed;
    limits.sw.checked = config.settings.usage.codex;

    if (plan) {
      planPath.textContent = plan.path;
      planEvents.textContent = plan.added.join(', ');
      planCode.textContent = plan.after;
    }
    backupLine.textContent = backup ? `A backup is at ${backup}.` : '';
    backupLine.hidden = !backup;

    // The line of errors stands in the panel while that is shown.
    let errorAt = hooks.text;
    if (reviewing && installed) errorAt = changed;
    else if (reviewing && plan) errorAt = head;
    if (error.parentNode !== errorAt) errorAt.append(error);
    ui.changed();
  }

  function dropPlan() {
    planAsked++;
    plan = null;
    render();
  }

  // Asks how Codex stands, and again in a moment while it hasn't called.
  async function load() {
    const mine = ++statusAsked;
    clearTimeout(askTimer);
    try {
      const next = await api.get('/admin/codex');
      if (!alive || mine !== statusAsked) return;
      status = next;
      if (unread) fail('');
    } catch (err) {
      if (!alive || mine !== statusAsked) return;
      error.textContent = err.message;
      unread = true;
    }
    render();
    if (status?.installed && !status.seen) askTimer = setTimeout(load, ASK_AGAIN);
  }

  function setAsk(ask) {
    if (config.settings.codex.ask === ask) return;
    config.settings.codex.ask = ask;
    save(config);
    render();
  }

  async function showPlan() {
    const mine = ++planAsked;
    fail('');
    message.textContent = '';
    try {
      const next = await api.post('/admin/codex/plan');
      if (!alive || mine !== planAsked) return;
      plan = next;
    } catch (err) {
      if (!alive || mine !== planAsked) return;
      fail(err.message);
      ui.close(part);
      return;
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
      const { backup: kept } = await api.post('/admin/codex/install', { planId: plan.id });
      if (!alive) return;
      // A file that did not exist has no backup.
      backup = kept ?? '';
      message.textContent = kept ? `Added. A backup is at ${kept}.` : 'Added.';
      ui.close(part);
      await load();
    } catch (err) {
      if (alive) {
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
      await api.post('/admin/codex/uninstall');
      if (!alive) return;
      message.textContent = REMOVED;
      backup = '';
      ui.close(part);
      await load();
    } catch (err) {
      if (alive) fail(err.message);
    }
    turnOff.disabled = false;
  }

  const part = {
    rows: [hooks, choice, limits],
    summary() {
      if (!status) {
        return { line: '', state: unread ? 'Not known' : '', dot: '', tag: '', connected: null, unheard: false };
      }
      if (!status.found) {
        return {
          line: 'Not found on this computer', state: 'Not installed', dot: '', tag: '', connected: false, unheard: false,
        };
      }
      const on = status.installed;
      const waiting = on && !status.seen;
      let state = on ? 'Connected' : 'Not connected';
      if (waiting) state = 'Waiting for its first call';
      let dot = on ? 'ok' : '';
      if (waiting) dot = 'busy';
      return {
        line: 'Found on this computer', state, dot, tag: on ? 'one file' : '', connected: on, unheard: waiting,
      };
    },
    panel() {
      if (!status?.found) return null;
      if (status.installed) return { title: 'What was changed', body: [changed], foot: [turnOff] };
      if (blocked() || !plan) return null;
      return { title: 'Review the change', body: [head, added, stays, then], foot: [cancel, turnOn] };
    },
    opened() {
      reviewing = true;
      render();
      if (!status?.installed) showPlan();
    },
    closed() {
      reviewing = false;
      dropPlan();
    },
    refresh: load,
    destroy() {
      alive = false;
      clearTimeout(askTimer);
    },
  };
  render();
  return part;
}
