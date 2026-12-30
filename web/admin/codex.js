// The Codex page: connect Codex to the deck, or disconnect it.

import { el, clear } from '/s/shared/dom.js';
import { card, note, option, toggle } from './parts.js';

const OFF = "Codex isn't connected.";
const ON = 'Codex is connected. Its requests appear on your phone while the deck is open.';
const NOT_FOUND = "Codex wasn't found on this computer.";
const MANAGED = 'Your company manages Codex settings on this computer. Check with IT before turning this on.';
const BLOCKED = "Codex settings on this computer don't allow added hooks.";
const TRUST = 'After this, Codex asks you to trust these hooks. Until you do, it ignores them.';
const BOTH = "Codex's config.toml has hooks too. Codex uses both and shows a warning at the start.";
const REMOVED = 'Removed. Codex may keep a note that you trusted the hooks. It has no effect.';
const REVIEW = 'Codex can review some requests by itself. '
  + 'With the first choice, your phone is asked before that review.';
const LIMITS = 'Read from the end of Codex\'s session file after each answer. Only the percentages are kept. '
  + 'Codex doesn\'t publish this format. If it changes, the limits show as unknown.';
const ASK_AGAIN = 2000; // ms until the next asking, while Codex hasn't called

export function mount(root, { api, config, save }) {
  const product = document.documentElement.dataset.name;
  const unheard = "The hooks are in place, but Codex hasn't called yet. In Codex, type /hooks, "
    + `look at the entries for ${product} and trust them. Then send a prompt.`;
  let alive = true;
  let current = config;
  let status = null; // the server's last answer
  let plan = null; // what "Turn on" would write, once shown
  let statusAsked = 0;
  let planAsked = 0;
  let askTimer = 0;
  let unread = false; // the error shown is why the last asking failed

  const radio = (label, ask) => {
    const input = el('input', { type: 'radio', name: 'codex-ask' });
    input.addEventListener('change', () => setAsk(ask));
    return { input, row: el('label', { class: 'row' }, input, el('span', {}, label)) };
  };

  const sentence = el('p', { role: 'status' });
  const both = el('p', {}, BOTH);
  const policyText = el('span');
  const policy = note('warn', policyText);
  const show = el('button', { type: 'button', class: 'btn', onClick: showPlan }, 'Show what will be added');

  const planPath = el('p', { class: 'path' });
  const planEvents = el('p', { class: 'dim' });
  const planCode = el('pre', { class: 'code fill', tabindex: '0' });
  const turnOn = el('button', { type: 'button', class: 'btn', 'data-main': true, onClick: install }, 'Turn on');
  const planBox = el('div', { class: 'plan stack fill' },
    planPath,
    planEvents,
    planCode,
    note('', TRUST),
    el('div', { class: 'row' },
      el('button', { type: 'button', class: 'btn', onClick: copy }, 'Copy'),
      el('button', { type: 'button', class: 'btn', onClick: () => { fail(''); dropPlan(); } }, 'Cancel'),
      turnOn));

  // The backup's path can be longer than the column.
  const message = el('p', { class: 'path', role: 'status' });
  const error = el('p', { class: 'error', role: 'alert' });
  const turnOff = el('button', { type: 'button', class: 'btn', onClick: uninstall }, 'Turn off');

  const askFirst = radio('Ask the phone first, for 45 seconds', true);
  const showOnly = radio('Only show sessions', false);
  const choices = el('div', { class: 'choices fill' },
    el('div', { role: 'radiogroup', 'aria-label': 'What Codex does' }, askFirst.row, showOnly.row),
    el('p', { class: 'dim' }, REVIEW));

  const limits = toggle();
  limits.addEventListener('change', () => {
    current.settings.usage.codex = limits.checked;
    save(current);
  });
  const usage = option('cx-limits', limits, 'Show Codex\'s usage limits', el('p', {}, LIMITS));
  usage.classList.add('fill');

  const box = el('div', { class: 'codex stack' });
  root.append(el('div', { class: 'page' }, el('div', { class: 'column' }, card('Codex', {}, box))));

  function fail(text) {
    unread = false;
    error.textContent = text;
  }

  function render() {
    if (!status) {
      clear(box).append(error);
      return;
    }
    if (!status.found) {
      sentence.textContent = NOT_FOUND;
      clear(box).append(sentence, error);
      return;
    }
    if (!show.isConnected) {
      clear(box).append(sentence, both, policy, show, planBox, message, error, turnOff, choices, usage);
    }
    let text = OFF;
    if (status.installed) text = status.seen ? ON : unheard;
    // Written only when it changes, so that it isn't read out at every asking.
    if (sentence.textContent !== text) sentence.textContent = text;
    both.hidden = !status.both;

    const blocked = status.policy === 'blocked';
    policyText.textContent = blocked ? BLOCKED : MANAGED;
    policy.hidden = !(blocked || (status.policy === 'managed' && !status.installed));

    show.hidden = status.installed || plan !== null || blocked;
    planBox.hidden = status.installed || plan === null || blocked;
    if (plan) {
      planPath.textContent = plan.path;
      planEvents.textContent = plan.added.join(', ');
      planCode.textContent = plan.after;
    }
    message.hidden = message.textContent === '';

    turnOff.hidden = !status.installed;
    choices.hidden = !status.installed;
    askFirst.input.checked = current.settings.codex.ask;
    showOnly.input.checked = !current.settings.codex.ask;
    usage.hidden = !status.installed;
    limits.checked = current.settings.usage.codex;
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
    current.settings.codex.ask = ask;
    save(current);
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
      const { backup } = await api.post('/admin/codex/install', { planId: plan.id });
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
      await api.post('/admin/codex/uninstall');
      if (!alive) return;
      message.textContent = REMOVED;
      await load();
    } catch (err) {
      if (alive) fail(err.message);
    }
    turnOff.disabled = false;
  }

  load();

  return {
    update(next) {
      current = next;
      render();
    },
    destroy() {
      alive = false;
      clearTimeout(askTimer);
      box.remove();
    },
  };
}
