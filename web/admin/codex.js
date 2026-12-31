// Codex on the Agents view: the hooks that report sessions and ask the phone,
// what Codex asks, and its usage limits. Turning the hooks off is asked first.

import { el } from '/s/shared/dom.js';
import { UNWRITTEN } from './claude.js';
import { sect } from './parts.js';

const OFF = "Codex isn't connected.";
const ON = 'Codex is connected. Its requests appear on your phone while the deck is open.';
const NOT_FOUND = "Codex wasn't found on this computer.";
const MANAGED = 'Your company manages Codex settings on this computer. Check with IT before turning this on.';
const BLOCKED = "Codex settings on this computer don't allow added hooks.";
const WHAT = 'Sessions appear on the deck, and requests come to your phone.';
const TRUST = 'After this, Codex asks you to trust these hooks. Until you do, it ignores them.';
const BOTH = "Codex's config.toml has hooks too. Codex uses both and shows a warning at the start.";
const NOTE = 'Codex may keep a note that you trusted the hooks. It has no effect.';
const REMOVED = `Removed. ${NOTE}`;
const FORBIDS = "Your company's settings forbid it. Nothing was changed.";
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
  let asking = false; // the panel asks before the hooks are taken out
  let refused = null; // what the panel says of a refusal, while that is the case
  let backup = ''; // where "Turn on" kept the file as it was

  const sentence = el('p', { role: 'status' });
  const both = el('p', {}, BOTH);
  const policy = el('p', { class: 'ag-why', id: 'ag-cx-hooks-why' });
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
    el('p', { class: 'ag-lead' }, `${product} added its lines to one settings file of Codex.`), backupLine);
  const cancel = ui.cancel(() => { fail(''); ui.close(part); });
  const turnOn = el('button', { type: 'button', class: 'btn end', 'data-main': true, onClick: install }, 'Turn on');
  const turnOff = el('button', { type: 'button', class: 'btn end', 'data-danger': true, onClick: question }, 'Turn off');

  // The question before the hooks are taken out: what stops and what stays.
  const stops = sect('What stops', ui.line('x', 'Requests no longer come to your phone. Codex asks at the computer.'));
  stops.id = 'ag-cx-stops';
  const kept = sect('What stays', ui.line('check', 'A copy of the file as it is now, kept beside it.'));
  const anew = sect(null, el('p', { class: 'ag-again' }, `You can connect it again at any time. ${NOTE}`));
  const keep = el('button', {
    type: 'button', class: 'btn', 'aria-describedby': 'ag-title ag-cx-stops', onClick: () => { fail(''); ui.close(part); },
  }, 'Keep it on');
  const away = el('button', { type: 'button', class: 'btn end ag-remove', onClick: uninstall }, 'Turn off');

  const noHooks = ui.failed('bad', BLOCKED, FORBIDS, check);
  const close = ui.closer(() => ui.close(part));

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
    const forbidden = !!status?.found && !installed && blocked();
    hooks.set(installed, !!status?.found && (installed || !blocked()), forbidden ? policy.id : '');
    if (!installed) asking = false;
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
    if (reviewing && installed) errorAt = asking ? anew : changed;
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
      refused = null;
    } catch (err) {
      if (!alive || mine !== planAsked) return;
      refused = ui.failed('bad', err.message, UNWRITTEN, check);
    }
    render();
  }

  // "Check again": the state is read, and after it the plan, if one can be made.
  async function check() {
    await load();
    if (alive && reviewing && !unread && status && !status.installed && !blocked()) await showPlan();
  }

  function question() {
    asking = true;
    fail('');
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
    if (away.hasAttribute('aria-disabled')) return;
    fail('');
    away.setAttribute('aria-disabled', 'true'); // not disabled: the focus stays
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
    away.removeAttribute('aria-disabled');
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
      if (status.installed && asking) {
        return { title: 'Turn off Codex?', body: [stops, kept, anew], foot: [keep, away], focus: keep };
      }
      if (status.installed) return { title: 'What was changed', body: [changed], foot: [turnOff] };
      if (blocked()) return { title: "Codex can't be turned on", body: [noHooks], foot: [close] };
      if (refused) return { title: 'Review the change', body: [refused], foot: [close] };
      if (!plan) return null;
      return { title: 'Review the change', body: [head, added, stays, then], foot: [cancel, turnOn] };
    },
    opened() {
      reviewing = true;
      asking = false;
      render();
      if (!status?.installed && !blocked()) showPlan();
    },
    closed() {
      reviewing = false;
      asking = false;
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
