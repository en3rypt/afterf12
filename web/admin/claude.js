// Claude Code on the Agents view: the hooks that report sessions and ask the
// phone, who is asked first, and the keeping of conversations. Turning the hooks
// off is asked first.

import { el, clear } from '/s/shared/dom.js';
import { ask, card, note, sect } from './parts.js';

const OFF = "Claude isn't connected. Sessions are listed, but you can't approve from the phone.";
const ON = 'Claude is connected. Approvals appear on your phone while the deck is open.';
const NOT_FOUND = "Claude Code wasn't found on this computer.";
const MANAGED = 'Your company manages Claude settings on this computer. Check with IT before turning this on.';
const BLOCKED = "Claude settings on this computer don't allow added hooks.";
const LOGI = 'Logi Options+ also has Claude hooks here. You can leave them. '
  + 'If phone answers arrive late, remove them in Logi Options+.';
const WHAT = 'Sessions appear on the deck, and requests to run something come to your phone.';
const SENT_FOR = 1500; // ms the button says that it has worked

// Who is asked first: the value that is saved, its name and what it means.
const HOLDS = [
  ['handoff', 'The phone, then the computer',
    'The phone has 45 seconds. Then the computer asks. Whichever answers first counts, once.'],
  ['race', 'Both at once', 'Both are asked. The first answer counts.'],
];

const keeps = (name) => 'Prompts, answers and which tools ran, never their output. The last 50 entries of '
  + `each session, in memory only, gone when ${name} quits. Only over an encrypted connection.`;
const AT_WORK = 'Before you turn this on for a work computer, check that your company allows it on your phone.';
const NO_READER = 'No phone can read them yet. Allow it under Phones.';

// The sentences of the policies, which the other parts of Claude say as well.
export const policies = { blocked: BLOCKED, managed: MANAGED };
// Under what can't be turned on, and under what the program refused to write.
export const FORBIDS = "Your company's settings forbid it, or disableAllHooks in your own. Nothing was changed.";
export const UNWRITTEN = 'Nothing was written.';

// The scope chosen in the panel, kept while the editor stays open.
const chosen = { scope: 'user', dir: '' };

// Written only when it changes, so that it isn't read out again.
const say = (node, text) => {
  if (node.textContent !== text) node.textContent = text;
};

export function claudePart({ api, ui, config, save, follow, limits }) {
  const product = document.documentElement.dataset.name;
  let alive = true;
  let status = null; // the server's answer for the chosen scope
  let answered = ''; // the scope that status is the answer for
  let plan = null; // what "Turn on" would write, once shown
  let statusAsked = 0;
  let planAsked = 0;
  let reviewing = false; // the panel is this part's
  let asked = null; // the question before the hooks are taken out, while it is asked
  let refused = null; // what the panel says of a refusal, while that is the case
  let backup = ''; // where "Turn on" kept the file as it was
  let backupOf = ''; // the scope of that file
  let sentTimer = 0;

  const radio = (value, label) => {
    const input = el('input', { type: 'radio', name: 'scope', value });
    input.addEventListener('change', () => setScope(value));
    return { input, row: el('label', { class: 'row' }, input, el('span', {}, label)) };
  };

  const sentence = el('p', { role: 'status' });
  const policy = el('p', { class: 'ag-why', id: 'ag-cl-hooks-why' });
  const foreign = el('div', { class: 'stack' });
  // The backup's path can be longer than the column.
  const message = el('p', { class: 'path', role: 'status' });
  const error = el('p', { class: 'error', role: 'alert' });
  const row = ui.fileRow('ag-cl-hooks', 'Report sessions and ask the phone', [WHAT], () => part,
    sentence, policy, foreign, message, error);

  const allProjects = radio('user', 'All projects');
  const oneProject = radio('project', 'One project');
  const dir = el('input', { type: 'text', value: chosen.dir, 'aria-label': 'Folder path', spellcheck: 'false' });
  dir.addEventListener('input', () => {
    chosen.dir = dir.value.trim();
    dropPlan();
  });
  dir.addEventListener('change', again);
  const scopes = el('div', { class: 'field' },
    el('label', {}, 'For'),
    el('div', { class: 'ag-for', role: 'radiogroup', 'aria-label': 'For' }, allProjects.row, oneProject.row),
    dir);

  const planPath = el('p', { class: 'path' });
  const planEvents = el('p', {});
  const planCode = el('pre', { class: 'code', tabindex: '0' });
  const pathRow = ui.path(planPath, copy);
  const lead = ui.lead('report sessions and ask the phone', 'Claude Code');
  const head = el('div', { class: 'sect' }, lead, pathRow);
  const added = sect('What is added', planEvents, planCode);
  const stays = ui.stays();
  const then = ui.after('Restart open Claude sessions if they don\'t appear.');
  const managed = ui.managed();
  const backupLine = el('p', { class: 'path' });
  const changed = sect(null,
    el('p', { class: 'ag-lead' }, `${product} added its lines to one settings file of Claude Code.`), backupLine);
  const cancel = ui.cancel(() => { fail(''); ui.close(part); });
  const turnOn = el('button', { type: 'button', class: 'btn end', 'data-main': true, onClick: install }, 'Turn on');
  const turnOff = el('button', { type: 'button', class: 'btn end', 'data-danger': true, onClick: question }, 'Turn off');

  const noHooks = ui.failed('bad', BLOCKED, FORBIDS, check);
  const close = ui.closer(() => ui.close(part));

  const holds = HOLDS.map(([id, label]) => el('button', { type: 'button', onClick: () => setHold(id) }, label));
  const rule = el('p', {});
  const waits = el('p', {}, 'It applies once an agent is connected.');
  const send = el('button', { type: 'button', class: 'btn', onClick: release }, 'Send waiting requests to the computer');
  const releaseError = el('p', { class: 'error', role: 'alert' });
  const hold = card('Who is asked first', { class: 'claude ag-hold' },
    el('div', { class: 'seg wide', role: 'group', 'aria-label': 'Who is asked first' }, holds),
    rule, waits, el('div', { class: 'row' }, send), releaseError);

  const scopeBody = () => (chosen.scope === 'project' ? { scope: 'project', dir: chosen.dir } : { scope: 'user' });
  const scopeKey = () => JSON.stringify(scopeBody());
  const blocked = () => status?.policy === 'blocked';

  function fail(text) {
    error.textContent = text;
  }

  function render() {
    const installed = !!status?.installed;
    let text = '';
    if (status) text = OFF;
    if (installed) text = ON;
    if (status && !status.found) text = NOT_FOUND;
    say(sentence, text);
    const forbidden = !!status?.found && !installed && blocked();
    row.set(installed, !!status?.found && (installed || !blocked()), forbidden ? policy.id : '');
    if (!installed) asked = null;
    say(policy, blocked() ? BLOCKED : MANAGED);
    policy.hidden = !(status?.found && (blocked() || (status.policy === 'managed' && !installed)));
    clear(foreign).append(...(status?.found ? status.foreign : []).map((name) => note('',
      name === 'Logi Options+' ? LOGI : `${name} also answers permission prompts.`)));
    foreign.hidden = !foreign.childElementCount;

    allProjects.input.checked = chosen.scope === 'user';
    oneProject.input.checked = chosen.scope === 'project';
    dir.hidden = chosen.scope !== 'project';
    if (plan) {
      planPath.textContent = plan.path;
      planEvents.textContent = plan.added.join(', ');
      planCode.textContent = plan.after;
    }
    lead.hidden = !!refused;
    pathRow.hidden = !plan;
    turnOn.hidden = !plan;
    backupLine.textContent = backup && backupOf === scopeKey() ? `A backup is at ${backup}.` : '';
    backupLine.hidden = !backupLine.textContent;

    holds.forEach((button, i) => {
      button.setAttribute('aria-pressed', String(config.settings.claude.hold === HOLDS[i][0]));
      button.setAttribute('aria-disabled', String(!installed));
    });
    say(rule, HOLDS.find(([id]) => id === config.settings.claude.hold)?.[2] ?? '');
    waits.hidden = installed;

    // While another scope is being asked about, the part's buttons would act on it.
    follow.show(answered === scopeKey() ? status : null, scopeBody());

    // The choice of the scope and the line of errors stand in the panel while it
    // is shown. Blocked, there is no panel, and the choice stands in the row.
    const focused = scopes.contains(document.activeElement) ? document.activeElement : null;
    const inRow = !status?.found || (blocked() && !installed);
    const inPanel = installed ? changed : head;
    if (!status?.found) scopes.remove();
    else if (inRow && scopes.parentNode !== row.text) row.text.append(scopes);
    else if (!inRow && scopes.parentNode !== inPanel) {
      if (inPanel === head) lead.after(scopes);
      else inPanel.prepend(scopes);
    }
    let errorAt = row.text;
    if (reviewing && !inRow) errorAt = asked ?? inPanel;
    if (error.parentNode !== errorAt) errorAt.append(error);
    ui.changed();
    if (focused?.isConnected && document.activeElement !== focused) focused.focus();
  }

  function dropPlan() {
    planAsked++;
    plan = null;
    refused = null;
    render();
  }

  async function load() {
    const mine = ++statusAsked;
    const key = scopeKey();
    fail('');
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
      fail(err.message);
    }
    render();
  }

  // The plan is for one scope, so it is asked for anew after a change of it.
  async function again() {
    const key = scopeKey();
    await load();
    if (alive && reviewing && answered === key && key === scopeKey()) showPlan();
  }

  function setScope(scope) {
    chosen.scope = scope;
    message.textContent = '';
    dropPlan();
    again();
  }

  function setHold(value) {
    if (!status?.installed || config.settings.claude.hold === value) return;
    config.settings.claude.hold = value;
    save(config);
    render();
  }

  async function showPlan() {
    const mine = ++planAsked;
    fail('');
    if (status?.installed || blocked() || (chosen.scope === 'project' && !chosen.dir)) return;
    message.textContent = '';
    // A plan without "follow" takes a waiting hook out, so it has to be known
    // whether this scope has one.
    if (answered !== scopeKey()) await load();
    if (!alive || mine !== planAsked || answered !== scopeKey()) return;
    try {
      const next = await api.post('/admin/claude/plan', { ...scopeBody(), follow: status.follow });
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
    if (alive && reviewing && answered === scopeKey()) await showPlan();
  }

  // Turning the hooks off is asked first: what stops and what stays.
  function question() {
    fail('');
    asked = sect(null, ask({
      title: 'Turn off Claude Code?',
      text: `${product} takes its lines out of one settings file of Claude Code. Your other settings stay.`,
      lost: [
        'Requests no longer come to your phone. Claude asks at the computer.',
        ...(status.follow ? ['Follow-up prompts stop too.'] : []),
      ],
      kept: [
        'Sessions are still listed on the deck.',
        ...(limits() ? ['Usage limits are still read. They have their own switch.'] : []),
        'A copy of the file as it is now, kept beside it.',
      ],
      heads: true,
      after: 'You can connect it again at any time. Restart open Claude sessions afterwards.',
      stay: 'Keep it on',
      go: 'Turn off',
      onStay: () => {
        fail('');
        ui.close(part);
      },
      onGo: async () => {
        const mine = asked;
        fail('');
        try {
          await api.post('/admin/claude/uninstall', scopeBody());
        } catch (err) {
          if (!alive) return;
          if (mine.isConnected) throw err; // the question says it
          fail(err.message);
          return;
        }
        if (!alive) return;
        message.textContent = '';
        backup = '';
        ui.close(part);
        await load();
      },
    }));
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
    const key = scopeKey();
    try {
      const { backup: kept } = await api.post('/admin/claude/install', { planId: plan.id });
      if (!alive) return;
      // A file that did not exist has no backup.
      backup = kept ?? '';
      backupOf = key;
      const where = kept ? ` A backup is at ${kept}.` : '';
      message.textContent = `Added.${where} Restart open Claude sessions if they don't appear.`;
      ui.close(part);
      await load();
    } catch (err) {
      if (alive) {
        // A refusal takes the panel; after another failure it can be shown anew.
        if (reviewing && err.code !== 'failed') {
          planAsked++;
          plan = null;
          refused = ui.failed('warn', err.message, UNWRITTEN, check);
          render();
        } else {
          fail(err.message);
          dropPlan();
        }
      }
    }
    turnOn.disabled = false;
  }

  async function release() {
    releaseError.textContent = '';
    try {
      await api.post('/admin/release');
      if (!alive) return;
      clearTimeout(sentTimer);
      send.textContent = 'Sent to the computer';
      sentTimer = setTimeout(() => { send.textContent = 'Send waiting requests to the computer'; }, SENT_FOR);
    } catch (err) {
      if (alive) releaseError.textContent = err.message;
    }
  }

  const part = {
    rows: [row],
    hold, // the card "Who is asked first"
    update(next) {
      config = next;
      render();
    },
    summary() {
      if (!status) return { line: '', state: error.textContent ? 'Not known' : '', dot: '', tag: '', connected: null };
      if (!status.found) {
        return { line: 'Not found on this computer', state: 'Not installed', dot: '', tag: '', connected: false };
      }
      const on = status.installed;
      return {
        line: `Version ${status.version}`,
        state: on ? 'Connected' : 'Not connected',
        dot: on ? 'ok' : '',
        tag: on && answered === JSON.stringify({ scope: 'user' }) ? 'all projects' : '',
        connected: on,
      };
    },
    panel() {
      if (!status?.found) return null;
      if (status.installed && asked) {
        return { title: 'Claude Code', body: [asked], foot: [], focus: asked.querySelector('button') };
      }
      if (status.installed) return { title: 'What was changed', body: [changed], foot: [turnOff] };
      if (blocked()) return { title: "Claude Code can't be turned on", body: [noHooks], foot: [close] };
      // The choice of the scope stays at hand, to try another.
      if (refused) return { title: 'Review the change', body: [head, refused], foot: [close] };
      const notes = status.policy === 'managed' ? [managed] : [];
      return { title: 'Review the change', body: plan ? [head, added, stays, then, ...notes] : [head], foot: [cancel, turnOn] };
    },
    opened() {
      reviewing = true;
      asked = null;
      render();
      showPlan();
    },
    closed() {
      reviewing = false;
      asked = null;
      dropPlan();
    },
    // The first status is always asked for, so that there is something to show.
    refresh() {
      if (!status && chosen.scope === 'project' && !chosen.dir) chosen.scope = 'user';
      return load();
    },
    destroy() {
      alive = false;
      clearTimeout(sentTimer);
    },
  };
  render();
  return part;
}

// Whether the conversations are kept for the phones, and who can read them.
export function talkPart({ api, ui, config, save }) {
  const product = document.documentElement.dataset.name;
  let alive = true;
  let phones = null; // the paired phones, once they are known

  const readers = el('p', { role: 'status' });
  const error = el('p', { class: 'error', role: 'alert' });
  const row = ui.row('ag-talk', 'Keep conversations for your phones', [keeps(product), AT_WORK], readers, error);
  row.sw.addEventListener('change', () => {
    config.settings.talk.keep = row.sw.checked;
    save(config);
    render();
    if (row.sw.checked) refresh();
  });

  // Which phones can read them. Nothing is said while none are kept.
  function render() {
    row.sw.checked = config.settings.talk.keep;
    readers.hidden = !config.settings.talk.keep || !phones;
    if (!readers.hidden) {
      const able = phones.filter((phone) => phone.may.includes('read')).map((phone) => phone.name);
      say(readers, able.length ? `Phones that can read them: ${able.join(', ')}` : NO_READER);
    }
    ui.changed();
  }

  async function refresh() {
    error.textContent = '';
    try {
      const list = await api.get('/admin/devices');
      if (!alive) return;
      phones = list;
      render();
    } catch (err) {
      if (alive) error.textContent = err.message;
    }
  }

  render();
  return {
    rows: [row],
    panel: () => null,
    update(next) {
      config = next;
      render();
    },
    refresh,
    destroy() {
      alive = false;
    },
  };
}
