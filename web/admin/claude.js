// The Claude page: connect Claude Code to the deck, or disconnect it.

import { el, clear } from '/s/shared/dom.js';
import { followPart } from './follow.js';
import { card, note } from './parts.js';
import { usagePart } from './usage.js';

const OFF = "Claude isn't connected. Sessions are listed, but you can't approve from the phone.";
const ON = 'Claude is connected. Approvals appear on your phone while the deck is open.';
const NOT_FOUND = "Claude Code wasn't found on this computer.";
const MANAGED = 'Your company manages Claude settings on this computer. Check with IT before turning this on.';
const BLOCKED = "Claude settings on this computer don't allow added hooks.";
const LOGI = 'Logi Options+ also has Claude hooks here. You can leave them. '
  + 'If phone answers arrive late, remove them in Logi Options+.';

// The scope chosen on this page, kept while the editor stays open.
const chosen = { scope: 'user', dir: '' };

export function mount(root, { api, config, save }) {
  let alive = true;
  let current = config;
  let status = null; // the server's answer for the chosen scope
  let answered = ''; // the scope that status is the answer for
  let plan = null; // what "Turn on" would write, once shown
  let statusAsked = 0;
  let planAsked = 0;

  const radio = (name, value, label, onChange) => {
    const input = el('input', { type: 'radio', name, value });
    input.addEventListener('change', () => onChange(value));
    return { input, row: el('label', { class: 'row' }, input, el('span', {}, label)) };
  };

  const sentence = el('p', { role: 'status' });
  const foreign = el('div', { class: 'stack fill' });

  const allProjects = radio('scope', 'user', 'All projects', setScope);
  const oneProject = radio('scope', 'project', 'One project', setScope);
  const dir = el('input', { type: 'text', class: 'fill', value: chosen.dir, 'aria-label': 'Folder path', spellcheck: 'false' });
  dir.addEventListener('input', () => {
    chosen.dir = dir.value.trim();
    dropPlan();
  });
  dir.addEventListener('change', load);
  const scopes = el('div', { class: 'fill' },
    el('div', { role: 'radiogroup', 'aria-label': 'Where' }, allProjects.row, oneProject.row),
    dir);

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
    el('div', { class: 'row' },
      el('button', { type: 'button', class: 'btn', onClick: copy }, 'Copy'),
      el('button', { type: 'button', class: 'btn', onClick: () => { error.textContent = ''; dropPlan(); } }, 'Cancel'),
      turnOn));

  // The backup's path can be longer than the column.
  const message = el('p', { class: 'path', role: 'status' });
  const error = el('p', { class: 'error', role: 'alert' });
  const turnOff = el('button', { type: 'button', class: 'btn', onClick: uninstall }, 'Turn off');

  const handoff = radio('hold', 'handoff', 'Phone first: the phone has 45 seconds, then the computer asks', setHold);
  const race = radio('hold', 'race', 'Both at once: the first answer counts', setHold);
  const holds = el('div', { role: 'radiogroup', 'aria-label': 'Who is asked first' }, handoff.row, race.row);

  const box = el('div', { class: 'claude stack' });
  // The status line is another matter than the hooks, so it has its own part,
  // and so has the hook that waits for follow-ups.
  const policies = { blocked: BLOCKED, managed: MANAGED };
  const usage = usagePart({ api, policies });
  const follow = followPart({ api, policies, reload: () => load() });
  root.append(el('div', { class: 'page' }, el('div', { class: 'column' },
    card('Claude Code', {}, box),
    card('Usage limits', {}, usage.node),
    card('Follow-ups', {}, follow.node))));

  function render() {
    // While another scope is being asked about, the part's buttons would act on it.
    follow.show(answered === scopeKey() ? status : null, scopeBody());
    if (!status) {
      clear(box).append(error);
      return;
    }
    if (!status.found) {
      sentence.textContent = NOT_FOUND;
      clear(box).append(sentence, error);
      return;
    }
    if (!scopes.isConnected) {
      clear(box).append(sentence, foreign, scopes, policy, show, planBox, message, error, turnOff, holds);
    }
    sentence.textContent = status.installed ? ON : OFF;
    clear(foreign).append(...status.foreign.map((name) => note('',
      name === 'Logi Options+' ? LOGI : `${name} also answers permission prompts.`)));
    foreign.hidden = status.foreign.length === 0;

    allProjects.input.checked = chosen.scope === 'user';
    oneProject.input.checked = chosen.scope === 'project';
    dir.hidden = chosen.scope !== 'project';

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
    holds.hidden = !status.installed;
    handoff.input.checked = current.settings.claude.hold === 'handoff';
    race.input.checked = current.settings.claude.hold === 'race';
  }

  const scopeBody = () => (chosen.scope === 'project' ? { scope: 'project', dir: chosen.dir } : { scope: 'user' });
  const scopeKey = () => JSON.stringify(scopeBody());

  function dropPlan() {
    planAsked++;
    plan = null;
    render();
  }

  async function load() {
    const mine = ++statusAsked;
    const key = scopeKey();
    error.textContent = '';
    // A project without a folder has nothing to ask about yet.
    if (chosen.scope === 'project' && !chosen.dir) {
      if (status) status = { ...status, installed: false, follow: false };
      answered = key;
      render();
      return;
    }
    try {
      const next = await api.get(`/admin/claude?${new URLSearchParams(scopeBody())}`);
      if (!alive || mine !== statusAsked) return;
      status = next;
      answered = key;
    } catch (err) {
      if (!alive || mine !== statusAsked) return;
      if (status) status = { ...status, installed: false };
      answered = '';
      error.textContent = err.message;
    }
    render();
  }

  function setScope(scope) {
    chosen.scope = scope;
    message.textContent = '';
    dropPlan();
    load();
  }

  function setHold(hold) {
    current.settings.claude.hold = hold;
    save(current);
  }

  async function showPlan() {
    const mine = ++planAsked;
    error.textContent = '';
    message.textContent = '';
    // A plan without "follow" takes a waiting hook out, so it has to be known
    // whether this scope has one.
    if (answered !== scopeKey()) await load();
    if (!alive || mine !== planAsked || answered !== scopeKey()) return;
    try {
      const next = await api.post('/admin/claude/plan', { ...scopeBody(), follow: status.follow });
      if (!alive || mine !== planAsked) return;
      plan = next;
    } catch (err) {
      if (!alive || mine !== planAsked) return;
      error.textContent = err.message;
    }
    render();
  }

  async function copy() {
    error.textContent = '';
    try {
      await navigator.clipboard.writeText(plan.after);
    } catch (err) {
      error.textContent = err.message;
    }
  }

  async function install() {
    error.textContent = '';
    turnOn.disabled = true;
    try {
      const { backup } = await api.post('/admin/claude/install', { planId: plan.id });
      if (!alive) return;
      // A file that did not exist has no backup.
      const kept = backup ? ` A backup is at ${backup}.` : '';
      message.textContent = `Added.${kept} Restart open Claude sessions if they don't appear.`;
      plan = null;
      await load();
    } catch (err) {
      if (alive) {
        error.textContent = err.message;
        dropPlan(); // so that it can be shown anew
      }
    }
    turnOn.disabled = false;
  }

  async function uninstall() {
    error.textContent = '';
    turnOff.disabled = true;
    try {
      await api.post('/admin/claude/uninstall', scopeBody());
      if (!alive) return;
      message.textContent = '';
      await load();
    } catch (err) {
      if (alive) error.textContent = err.message;
    }
    turnOff.disabled = false;
  }

  // The first status is always asked for, so that the page has something to show.
  (async () => {
    if (chosen.scope === 'project' && !chosen.dir) chosen.scope = 'user';
    await load();
  })();

  return {
    update(next) {
      current = next;
      render();
    },
    destroy() {
      alive = false;
      usage.destroy();
      follow.destroy();
      box.remove();
    },
  };
}
