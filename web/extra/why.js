// A macro's page, and why a key did not do what it should: how a run goes and what it printed, why a press was refused,
// or that nobody knows whether it ran. A phone is told what each step of a macro does, never its command.

import {
  button, holdButton, outcome, page, reading, ready,
} from '/s/extra/frame.js';
import { named } from '/s/shared/card.js';
import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { mark } from '/s/shared/symbols.js';

export { ready };

// What can be done next, by the program's sentence.
const NEXT = {
  'The Mac is locked': 'Unlock it, then try again.',
  'A key is held on the Mac': 'Let it go, then try again.',
  'Not allowed on this Mac': 'On the computer, open Settings and allow keys to type.',
  'Stopped: another app came forward': 'Part of it may have been typed. Look there first.',
  'Still typing': 'Wait until it has ended.',
  'This key isn\'t finished': 'Finish it on the computer, under Deck.',
  'App not found': 'It was moved or removed. Choose it again on the computer.',
  'Not allowed on this phone': 'Change it on the computer, under Phones.',
  'Turn this on in the editor first': 'On the computer, open the key and turn it on.',
  'Too many macros running': 'Wait until one has ended.',
  'Shortcut failed': 'Run it once on the computer.',
  'This key no longer exists': 'It was removed on the computer.',
  'This macro no longer exists': 'It was removed on the computer.',
};

function nextAction(message, code, computer) {
  if (message === 'A password field is active') return ['Nothing was typed. Leave the field on ', computer, ', then try again.'];
  if (message.startsWith('Only in ')) return 'Bring that app to the front, then try again.';
  if (Object.hasOwn(NEXT, message)) return NEXT[message];
  return code === 'limited' ? 'Wait a moment.' : 'Try again, or look at the computer.';
}

const WHEN = { run: 'failed at', key: 'not done at', unsure: 'sent at' };
// How a run ended: the words of the bar, and the mark beside the heading.
const ENDED = {
  ok: ['passed at', 'tick', 'fr-ok'],
  failed: ['failed at', 'cross', 'fr-bad'],
  cancelled: ['stopped at', 'stop', 'fr-weak'],
};
const MOST = 6; // steps that all show: of a longer macro, those that are done are one row

// A failure as a heading. Where all that is known is an exit code, the heading is "Failed" and the code stands in the text.
const told = (sentence) => {
  const number = /^Exit code \d+$/.test(sentence);
  return { title: !sentence || number ? 'Failed' : sentence, lead: number ? `${sentence}. ` : '' };
};

const minutes = (ms) => {
  const s = Math.floor(ms / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
};
function took(ms) {
  if (ms < 10000) return `${(ms / 1000).toFixed(1)} s`;
  return ms < 60000 ? `${Math.round(ms / 1000)} s` : minutes(ms);
}

// A mark that is read out, since it says what no word beside it does.
function signed(name, label, tone) {
  const sign = mark(name);
  sign.removeAttribute('aria-hidden');
  sign.setAttribute('role', 'img');
  sign.setAttribute('aria-label', label);
  if (tone) sign.classList.add(tone);
  return sign;
}

function runningMark() {
  const dot = el('b', { class: 'fr-dot' });
  dot.style.setProperty('--d', 'var(--busy)');
  return el('i', { class: 'ru-mark', role: 'img', 'aria-label': 'Running' }, dot);
}

// One step as it is shown: its mark, its label and what is known of it.
function stepRow(step, running) {
  let sign = el('i');
  let small = running ? '' : 'Not run';
  let weak = true;
  if (step.status === 'ok') {
    [sign, small, weak] = [signed('tick', 'Done', 'fr-ok'), '', false];
  } else if (step.status === 'running') {
    [sign, small, weak] = [runningMark(), '', false];
  } else if (step.status === 'skipped') {
    [sign, small] = [signed('skip', 'Skipped'), 'Skipped, its port was open'];
  } else if (step.status === 'failed' && step.error === 'Cancelled') {
    [sign, small, weak] = [signed('stop', 'Stopped'), 'Stopped', false];
  } else if (step.status === 'failed') {
    const late = step.error === 'Timed out' ? `Timed out after ${Math.round(step.ms / 1000)} s` : step.error;
    [sign, small, weak] = [signed('cross', 'Failed', 'fr-bad'), late, false];
  }
  return el('li', { class: weak && 'fr-weak' }, sign,
    el('span', {}, el('bdi', {}, step.label), small && el('small', {}, small)));
}

// args: kind is 'run' (with run, the run that failed), 'key' (a refused press) or 'unsure'. key and name are the key's,
// hold says that it needs one, message, code and at are what the key said and when. again repeats the press of a 'key'
// or 'unsure' page. follow, of an 'unsure' press, tells what became of it once that is known, and returns how to stop;
// forget puts its key back at rest.
export function mount(box, tools, args) {
  const {
    key, name, hold, kind, message = '', code, at, again, follow,
  } = args;
  let { forget } = args;
  const { close } = tools;
  const clock = (ms) => tools.clock(ms);
  const macro = kind === 'run'; // a macro's page stays, and shows the run that a press starts
  const frame = page(box, tools, { title: name, second: at ? `${WHEN[kind]} ${clock(at)}` : '' });
  const computer = () => tools.data().host ?? '';
  // A name too long for a sentence gives way to what it is; the bar has it.
  const there = () => (named(computer(), '') ? el('bdi', {}, computer()) : 'the computer');

  let gone = false;
  let went = false; // a press of this page is on its way
  let sending = false; // the same, of a macro's page
  let doubtful = kind === 'unsure'; // nobody knows yet whether it ran

  // Only a touch repeats a press, and only once.
  const go = () => {
    if (went) return;
    went = true;
    if (macro) rerun();
    else {
      close();
      again();
    }
  };
  const control = (label) => (hold
    ? holdButton('fr-b fr-act', label, () => {
      tools.buzz('hold');
      go();
    }, { net: true })
    : button(kind === 'unsure' ? 'fr-b fr-act' : 'fr-b fr-prime', label, { onTap: go }, { net: true }));

  let unit = 'line';
  let part = reading(unit);
  const sheet = el('div', { class: 'sheet' }, part.node);
  const side = el('div', { class: 'fr-col fr-end ru-foot' });
  const heard = el('div', { class: 'fr-sr', role: 'status' }); // what the page says after it changed by itself
  frame.main.append(sheet);
  frame.node.append(heard);

  // What may be pressed stands at the lower edge. Without any, what is read has the whole page. A node that is there
  // already stays where it is, so that a finger on it is not cut off.
  function offer(...kids) {
    const held = side.contains(document.activeElement);
    frame.main.classList.toggle('fr-side', kids.length > 0);
    frame.main.classList.toggle('fr-one', !kids.length);
    for (const old of [...side.children]) if (!kids.includes(old)) old.remove();
    kids.forEach((kid, i) => {
      if (side.children[i] !== kid) side.insertBefore(kid, side.children[i] ?? null);
    });
    if (kids.length) frame.main.append(side);
    else side.remove();
    // A keyboard whose button is gone stands on the title.
    if (held && !side.contains(document.activeElement)) frame.node.querySelector('.ctx > h1')?.focus();
  }
  offer();
  // Pressing again after an outcome that isn't known could run it twice.
  if (kind !== 'unsure') offer(control({ run: 'Run again', key: 'Try again' }[kind]));

  // What the part holds, with the bar's words for it: lines, or the steps of a macro.
  function show(...kids) {
    const wanted = kids.flat().some((kid) => kid?.nodeName === 'OL') ? 'step' : 'line';
    if (wanted !== unit) {
      unit = wanted;
      const next = reading(unit);
      part.node.replaceWith(next.node);
      part.destroy();
      part = next;
    }
    part.box.replaceChildren(...kids.flat().filter(Boolean));
  }
  const head = (title, ...text) => [el('h2', { class: 'ru-state' }, title),
    text.filter(Boolean).length > 0 && el('p', {}, text)];
  const say = () => { heard.textContent = part.box.querySelector('h2')?.textContent ?? ''; };

  // ---- The run ----

  let runId = args.run?.id ?? null;
  let detail = null; // what GET /api/run last gave
  let seen = ''; // how the state showed the run when it was asked for
  let asked = 0; // only the answer to the last question counts
  let missed = false; // the run could not be had: asked again when the computer is there
  let waiting = false; // it is said to run already, and the state has not named the run yet
  let opened = false; // the steps that are done are shown one by one
  let fetched = 0; // when detail arrived
  let spent = 0; // how long a running run has taken
  let ticking;

  const runs = () => tools.data().state?.runs ?? [];
  const stateRun = () => runs().find((r) => r.id === runId);
  const runningRun = () => runs().find((r) => r.macroId === key?.ref && r.status === 'running');
  const signature = () => {
    const run = stateRun();
    return run ? `${run.status} ${run.step}` : '';
  };

  const time = el('div', { class: 'val' });
  const timeCap = el('div', { class: 'cap' });
  const pane = el('div', { class: 'pane' }, timeCap, time);
  // The button of the side: 'run' or 'stop'. The one made above is the first.
  let act = { want: 'run', node: side.lastElementChild };

  function stopButton() {
    let sent = false;
    const stop = holdButton('fr-b fr-act fr-red', 'Stop', () => {
      if (sent) return;
      sent = true;
      tools.buzz('hold');
      tools.act('/api/run/cancel', { runId }).catch((error) => {
        sent = false;
        outcome(stop, error.message, { bad: true });
        tools.buzz('fail');
      });
    }, { net: true });
    return stop;
  }

  // Which button stands there. A run that is still going can only be stopped.
  function buttonFor(want) {
    if (want !== act.want) {
      if (act.want) frame.hush(); // it changed by itself, maybe under a finger
      act = { want, node: want === 'stop' ? stopButton() : control('Run again') };
    }
    return act.node;
  }

  function tick() {
    clearTimeout(ticking);
    if (!detail) return;
    const running = detail.status === 'running';
    const live = running && tools.data().link === 'on';
    if (live) spent = detail.ms + (performance.now() - fetched);
    time.textContent = running ? minutes(spent) : took(detail.ms);
    if (live) ticking = setTimeout(tick, 1000 - (spent % 1000) + 20);
  }

  // The steps that are done fold into one row, until a tap opens the whole list.
  const allText = el('span');
  const all = el('button', { class: 'ru-all', type: 'button' }, allText, mark('next'));
  attachPress(all, {
    onTap: () => {
      opened = true;
      render();
      part.box.querySelector('ol')?.focus({ preventScroll: true });
    },
  });

  function stepList(list, running) {
    let done = 0;
    while (list[done]?.status === 'ok') done += 1;
    const fold = !opened && list.length > MOST && done > 1;
    const rows = [];
    let rest = list;
    if (fold) {
      allText.textContent = `${done} done`;
      rows.push(el('li', { class: 'ru-more' }, signed('tick', 'Done', 'fr-ok'), all));
      rest = list.slice(done);
    }
    // While it runs, what is still to come is one row too.
    const ahead = fold && running ? rest.filter((step) => !step.status).length : 0;
    rows.push(...rest.filter((step) => !ahead || step.status).map((step) => stepRow(step, running)));
    if (ahead) rows.push(el('li', { class: 'fr-weak' }, el('i'), el('span', {}, ahead, ' to go')));
    return el('ol', { class: 'fr-steps ru-steps', tabindex: '-1' }, rows);
  }

  // The page of the run as it is now: a heading, the steps of a macro of more than one, and what was printed last.
  function render() {
    const running = detail.status === 'running';
    const list = detail.steps ?? [];
    const lines = detail.tail ?? [];
    const run = stateRun();
    const first = runId !== null && runId === args.run?.id; // the run that the key told of
    const said = told(detail.error || (first ? message : ''));
    const current = list.find((step) => step.status === 'running');
    const failed = [...list].reverse().find((step) => step.status === 'failed');
    const [ended, sign, tone] = ENDED[detail.status] ?? ENDED.failed;

    let title = 'Running';
    let text = [];
    if (running) {
      const label = current?.label ?? run?.label;
      if (label) text = [el('bdi', {}, label)];
    } else {
      const word = { ok: 'Passed', cancelled: 'Stopped' }[detail.status] ?? said.title;
      const beside = mark(sign);
      beside.classList.add(tone);
      title = [beside, word];
      if (list.length) {
        if (detail.status !== 'ok' && failed) text = [el('bdi', {}, failed.label)];
      } else if (detail.status === 'failed') {
        text = [`${said.lead}${lines.length ? 'These are the last lines it printed.' : 'It printed nothing.'}`];
      } else if (detail.status === 'ok' && !lines.length) {
        text = ['It printed nothing.'];
      }
    }
    const printed = lines.length > 0 && el('div', { class: 'codebox ru-out' },
      lines.map((line) => el('div', { class: 'ru-line' }, line)),
      !running && el('div', { class: 'end' }, el('span', { 'data-end': true }, 'End of the output')));
    show(head(title, ...text), list.length > 0 && stepList(list, running), printed);

    const endedAt = run?.endedAt ?? (first ? at : 0);
    const steps = list.length || run?.steps || 0;
    const step = current ? list.indexOf(current) + 1 : run?.step;
    if (running) frame.title(name, steps > 1 && step ? `step ${step} of ${steps}` : '');
    else frame.title(name, endedAt ? `${ended} ${clock(endedAt)}` : '');
    timeCap.textContent = running ? 'Running for' : 'Took';
    offer(pane, buttonFor(running ? 'stop' : 'run'));
    tick();
  }

  // Reads the run. It is asked for again at each change of its step in the state.
  async function fetchRun() {
    asked += 1;
    const mine = asked;
    const first = runId === args.run?.id;
    const { title, lead } = told(first ? message : '');
    const loading = first ? title : 'Running';
    missed = false;
    seen = signature();
    const slow = detail ? 0 : setTimeout(() => show(head(loading, 'Loading')), 400);
    try {
      const got = await tools.get(`/api/run?id=${encodeURIComponent(runId)}`);
      if (gone || mine !== asked) return;
      const before = detail?.status;
      detail = got;
      fetched = performance.now();
      spent = got.ms;
      render();
      // A run that ended while the page was open is read out. The one the key told of had ended before.
      if (!first && got.status !== 'running' && got.status !== before) say();
    } catch (error) {
      if (gone || mine !== asked) return;
      if (error.code === 'notfound') {
        detail = null;
        clearTimeout(ticking);
        frame.title(name);
        show(el('div', { class: 'fr-say' }, head('The output is gone', 'It is kept for ten minutes.')));
        offer(buttonFor('run'));
      } else {
        missed = true;
        // What was read stays on the page.
        if (!detail) show(head(loading, lead.trim()), el('p', {}, error.message));
      }
    } finally {
      clearTimeout(slow);
    }
  }

  // ---- A press from this page ----

  // A press that started a run, or found one going: the page shows it.
  function ran({ status, runId: id }) {
    runId = id ?? runningRun()?.id ?? null;
    waiting = runId === null;
    detail = null;
    opened = false;
    act.want = '';
    clearTimeout(ticking);
    frame.title(name);
    show(head({ started: 'Started', busy: 'Already running' }[status] ?? 'Done'));
    offer();
    frame.hush();
    say();
    if (runId) fetchRun();
  }

  // Nobody knows whether it ran.
  function notSure() {
    show(head('Not sure whether it ran', 'The connection dropped before ', there(), ' answered. Look there first.'));
  }

  let unfollow;
  let sentAt = at;

  // A press of this page that was not done, or of which nothing is known.
  function refused(error) {
    const {
      code: word, message: why, at: when,
    } = error;
    runId = null;
    detail = null;
    waiting = false;
    clearTimeout(ticking);
    if (word === 'unsure') {
      doubtful = true;
      sentAt = when ?? tools.now();
      ({ forget } = error);
      frame.title(name, `${WHEN.unsure} ${clock(sentAt)}`);
      notSure();
      offer();
      unfollow?.();
      unfollow = error.follow?.(settled);
    } else {
      if (word === 'offline') {
        frame.title(name);
        show(head('Not sent', 'Nothing happened.'));
      } else {
        frame.title(name, `${WHEN.key} ${clock(tools.now())}`);
        show(head(why, ...[nextAction(why, word, there())].flat()));
      }
      act.want = '';
      offer(buttonFor('run'));
    }
    frame.hush();
    say();
  }

  async function rerun() {
    sending = true;
    const pressed = act.node;
    const slow = setTimeout(() => {
      if (pressed?.isConnected) outcome(pressed, 'Sent', { ms: 60000 });
    }, 150);
    try {
      const answer = await tools.press(key, Boolean(hold));
      if (!gone) ran(answer);
    } catch (error) {
      tools.buzz('fail');
      if (!gone) refused(error);
    } finally {
      clearTimeout(slow);
      sending = false;
      went = false;
    }
  }

  // What became of the press that got no answer: it never arrived, or the answer of then, or nobody can tell any more.
  function settled(end) {
    if (end === 'never') {
      // The person looks, and says so. Nothing is sent, and the key can then be pressed on purpose.
      show(head('Not sure', el('bdi', {}, name), ' may or may not have run. Look at ', there(), ' to see.'));
      offer(button('fr-b fr-prime', 'Got it', { onTap: () => { close(); forget(); } }));
    } else if (end === 'unsent') {
      doubtful = false;
      frame.title(name);
      show(head('Not sent', 'Nothing happened.'));
      offer(control('Press again'));
      // Beside the button, what a press does now.
      side.prepend(el('div', { class: 'pane' }, el('div', { class: 'cap' }, 'This key'),
        el('div', { class: 'ru-say' }, 'Pressed again, it runs again.')));
    } else if (end.ok) {
      doubtful = false;
      if (macro) ran(end.answer);
      else show(head({ started: 'Started', busy: 'Already running' }[end.answer.status] ?? 'Done'));
    } else {
      doubtful = false;
      const { error, message: refusal } = end.answer;
      frame.title(name, `${WHEN.key} ${clock(sentAt)}`);
      show(head(refusal, ...[nextAction(refusal, error, there())].flat()));
    }
    // The page changed by itself, maybe under a finger.
    frame.hush();
    say();
  }

  if (kind === 'run') fetchRun();
  else if (kind === 'key') show(head(message, ...[nextAction(message, code, there())].flat()));
  else {
    notSure();
    unfollow = follow?.(settled);
  }

  return {
    update() {
      frame.update();
      const on = tools.data().link === 'on';
      if (on && waiting && runningRun()) {
        waiting = false;
        runId = runningRun().id;
        fetchRun();
      } else if (on && runId && (missed || (signature() !== seen && (stateRun() || detail?.status === 'running')))) {
        fetchRun();
      } else {
        tick();
      }
    },
    // An outcome that is not known keeps the page open when nobody touches the phone.
    keep: () => sending || doubtful,
    destroy() {
      gone = true;
      unfollow?.();
      clearTimeout(ticking);
      part.destroy();
      frame.destroy();
    },
  };
}
