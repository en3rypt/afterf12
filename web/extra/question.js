// A question: one at a time, read to its end, chosen by the person, and sent once, at the end, by the large button.

import { el, newId } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { mark } from '/s/shared/symbols.js';
import { agent, button, holdButton, note, reading } from '/s/extra/frame.js';

const DEAF = 400; // ms for which nothing is taken after the page turned to another question
const LONG = 40; // characters from which a question is set smaller
const SHORT = 48; // characters of the chosen labels that fit the two lines under the button
const RAW = "AfterF12 doesn't know a part of this request. You see it as it arrived.";
const CUT = {
  title: 'The name of the tool',
  body: 'The request',
  reason: 'The reason',
  folder: 'The folder',
  session: 'The name of the session',
  agent: 'The name of the agent',
  question: 'The question',
};
const HIDDEN = {
  '000A': 'is a line break',
  '0009': 'is a tab',
  '00A0': 'is a space that does not break',
  '200B': 'is a space without width',
  '200D': 'is a joint without width',
  '202E': 'turns the text around',
  FEFF: 'is a mark without width',
};

// The request's page waits for this before it mounts: without its rules the options would take less room than they
// will, and could count as read.
export const ready = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/question.css', onLoad: settle, onError: settle,
  }));
});

// The sign of one hidden character, as the program wrote it out.
const sign = (text, at) => text.slice(at, at + (text[at + 1] === 'U' ? 10 : 6));

// A text of the request with its hidden characters marked.
function marked(text, offsets = []) {
  let from = 0;
  const out = offsets.flatMap((at) => {
    const before = text.slice(from, at);
    from = at + sign(text, at).length;
    return [before, el('span', { class: 'rd-mark' }, sign(text, at))];
  });
  return [...out, text.slice(from)];
}

// The one note that says what the marked characters on the page are. places: a text, where in it, and whether it names
// something.
function warning(places) {
  const found = places.flatMap(([text, at, name]) => (at || []).map((place) => [sign(text, place), name]));
  if (!found.length) return null;
  const what = found.every(([, name]) => name) ? 'name' : 'text';
  const signs = [...new Set(found.map(([one]) => one))];
  if (signs.length > 1) {
    const worst = signs.includes('\\u202E') ? '\\u202E' : signs[0];
    return note('warn', `This ${what} holds hidden characters, such as ${worst}. They may be meant to mislead.`);
  }
  const is = HIDDEN[signs[0].slice(2)];
  return note('warn', `This ${what} holds a hidden character: ${signs[0]}${is ? ` ${is}` : ''}. It may be meant to mislead.`);
}

export function mountQuestion(main, tools, { item, kept, parts }) {
  const { questions } = item;
  const many = questions.length > 1;
  const who = agent(item.source);
  // Kept while the request waits, also when its page is closed: where the person is, what they chose for each
  // question, which were read, and the place in each.
  kept.chosen ||= [];
  kept.reads ||= [];
  kept.places ||= [];
  let step = Math.min(kept.step || 0, questions.length - 1);

  const sheet = el('div', { class: 'sheet' });
  const answers = el('div', { class: 'answers' });
  main.classList.add('req');
  main.append(sheet, answers);

  let part; // what is read of the shown question
  let options = [];
  let others = []; // the buttons that need the computer
  let state; // holds the note of an answer or of the connection, before the content
  let said = ''; // its words
  let deafUntil = performance.now() + DEAF; // also a page that has just opened takes no tap

  const chosen = (i = step) => kept.chosen[i] ?? [];
  const labels = (i) => questions[i].options.filter((_, at) => chosen(i).includes(at)).map((o) => o.label);
  const guarded = (fn) => () => { if (performance.now() >= deafUntil) fn(); };
  // Nothing is chosen in a cut request, or while an answer is on its way or not known. Without a connection a choice
  // can still be made: it is kept, and goes nowhere until the button sends it.
  const locked = () => item.truncated || (tools.data().link === 'on' && !parts.free());

  // What stands under the word of the large button once the last question has its choice.
  function summary() {
    const each = questions.map((_, i) => labels(i));
    const count = each.flat().length;
    if (each.map((of) => `${of.join(', ')}.`).join(' ').length > SHORT) return count === 1 ? '1 answer' : `${count} answers`;
    return each.flatMap((of, i) => [i ? ' ' : '', ...of.flatMap((label, at) => [at ? ', ' : '', el('bdi', {}, label)]), '.']);
  }

  // The one place where the answer leaves this page.
  function send() {
    const all = Object.fromEntries(questions.map((q, i) => [q.question, labels(i).join(', ')]));
    parts.send('answer', { answers: all, held: item.raw === true });
  }

  function large() {
    const last = step + 1 >= questions.length;
    let label = 'Next';
    if (last) label = many ? 'Send answers' : 'Send answer';
    if (!kept.reads[step]) {
      return { label, small: part?.gap ? 'Some lines went by unseen' : 'Read to the end first', shut: true };
    }
    if (!chosen().length) return { label, small: 'Choose one first', shut: true };
    if (!last) return { label, small: `Question ${step + 2} of ${questions.length}`, plain: true, act: guarded(() => turn(step + 1)) };
    // A request that is shown as it arrived is never answered by a tap.
    return { label, small: summary(), plain: item.raw !== true, hold: item.raw === true, act: guarded(send) };
  }
  const big = parts.big(large);

  function paint() {
    const set = chosen();
    options.forEach((node, i) => {
      const on = set.includes(i);
      if (node.getAttribute('aria-checked') !== String(on)) {
        node.setAttribute('aria-checked', on);
        node.classList.toggle('an-on', on);
        node.firstChild.replaceChildren(...(on ? [mark('tick')] : []));
      }
      // Not "disabled": the keyboard still goes through the options, and so through what is read.
      node.classList.toggle('fr-dim', locked());
      node.setAttribute('aria-disabled', String(locked()));
      if (!questions[step].multi) node.tabIndex = i === (set[0] ?? 0) ? 0 : -1;
    });
    const free = parts.free();
    for (const node of others) {
      node.disabled = !free;
      node.classList.toggle('fr-dim', !free);
    }
  }

  function choose(i) {
    if (performance.now() < deafUntil || locked()) return;
    const set = chosen();
    if (!questions[step].multi) kept.chosen[step] = [i];
    else kept.chosen[step] = set.includes(i) ? set.filter((at) => at !== i) : [...set, i];
    paint();
    parts.repaint();
  }

  function option({ label, description }, i) {
    const { multi } = questions[step];
    const node = el('button', {
      class: multi ? 'btn an-opt an-many' : 'btn an-opt', type: 'button', role: multi ? 'checkbox' : 'radio', 'aria-checked': 'false',
    }, el('i', { class: 'an-mark', 'aria-hidden': 'true' }), el('span', {},
      el('b', {}, el('bdi', {}, label)), description && el('small', {}, el('bdi', {}, description))));
    attachPress(node, { onTap: () => choose(i) });
    return node;
  }

  // The arrow keys move among the options of one choice. They choose nothing.
  function arrows(e) {
    const by = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key];
    const at = options.indexOf(e.target.closest('.an-opt'));
    if (!by || at < 0) return;
    e.preventDefault();
    options[(at + by + options.length) % options.length].focus();
  }

  function content(asked) {
    const home = /^\/(?:Users|home)\/[^/]+/.exec(item.cwd)?.[0] ?? '';
    const hidden = item.hidden?.folder ?? [];
    // The home folder is written short, unless the marked character is in it.
    const short = home && !hidden.some((at) => at < home.length);
    const folder = short ? `~${item.cwd.slice(home.length)}` : item.cwd;
    const inFolder = short ? hidden.map((at) => at - home.length + 1) : hidden;
    const by = item.agent ? [`${who}'s `, el('bdi', {}, item.agent), ' agent asks'] : `${who} asks`;
    // The question's short heading goes back to the agent with the answer, so it is read too.
    const heading = asked.header && [' · ', el('bdi', {}, asked.header)];

    options = asked.options.map(option);
    const name = newId('an'); // ties the choice to its question, without the text in an attribute
    const group = el('div', {
      class: `an-opts${options.length > 3 ? ' an-two' : ''}${asked.options.some((o) => o.description) ? '' : ' an-short'}`,
      role: asked.multi ? 'group' : 'radiogroup',
      'aria-labelledby': name,
    }, options);
    if (!asked.multi) group.addEventListener('keydown', arrows);

    // A request as it arrived stands before the options of the first question.
    const raw = item.raw && step === 0 ? el('div', { class: 'codebox' },
      el('div', { class: 'rd-raw' }, marked(item.body, item.hidden?.body))) : null;
    state = el('div', { role: 'status' });
    said = '';

    return [
      el('div', { class: 'cap an-head' },
        el('span', {}, by, heading, many && ` · question ${step + 1} of ${questions.length}`),
        el('span', {}, asked.multi ? 'Choose any number' : 'Choose one')),
      el('div', { class: 'fr-ask' },
        el('h1', { id: name, class: asked.question.length > LONG ? 'fr-ask-long' : false, tabindex: '-1' }, asked.question),
        el('span', { class: 'fr-where' }, el('bdi', {}, item.project), ' · ', marked(folder, inFolder))),
      item.reason && el('p', {}, el('b', {}, `${who} says:`), ' ', marked(item.reason, item.hidden?.reason)),
      (item.truncated ? item.cut ?? [] : []).map((word) => note('warn',
        `${CUT[word] ?? CUT.body} is too long to show in full, so it can't be answered here.`)),
      raw && note('ask', RAW),
      warning([[folder, inFolder, true], [item.reason, item.hidden?.reason], [item.body, raw && item.hidden?.body]]),
      state,
      raw,
      group,
      el('i', { 'data-end': true }),
    ];
  }

  function buttons() {
    const stop = item.stop && holdButton('sm an-stop fr-under', `Stop ${who}`, guarded(() => {
      tools.buzz('hold');
      parts.send('deny', { interrupt: true, held: true });
    }));
    const desk = !item.truncated && button('sm', 'Answer at the computer',
      { onTap: guarded(() => parts.send('release', {})) });
    const skip = button(step ? 'sm' : 'fr-b', 'Skip', { onTap: guarded(() => parts.send('deny', {})) },
      { small: step ? undefined : `${who} goes on without it` });
    others = [skip, stop, desk].filter(Boolean);
    // From the second question on: four equal buttons, two by two.
    const back = step > 0 && button('sm', `Back to question ${step}`, { onTap: guarded(() => turn(step - 1)) });
    let rest = [el('div', { class: 'pair' }, back, skip, stop, desk)];
    if (!step) rest = [skip, stop ? el('div', { class: 'pair' }, stop, desk) : desk];
    answers.replaceChildren(...[parts.waits, big, ...rest].filter(Boolean));
  }

  function update() {
    const now = parts.note();
    // Put in only when it says something else: every change of what is read starts the rest at its end anew.
    if ((now?.textContent ?? '') !== said) {
      said = now?.textContent ?? '';
      state.replaceChildren(...(now ? [now] : []));
    }
    paint();
  }

  function render() {
    const at = step;
    part?.destroy();
    part = reading('option', {
      gate: !kept.reads[at],
      // Nowhere else is a question marked as read, and the request only once all of them are.
      onRead: () => {
        kept.reads[at] = true;
        kept.read = questions.every((_, i) => kept.reads[i]);
        parts.repaint();
      },
      onGap: () => parts.repaint(),
    }, ...content(questions[at]));
    // Where the person stood, and how far the text was seen.
    if (kept.places[at]) part.at = kept.places[at];
    sheet.replaceChildren(part.node);
    buttons();
    update();
  }

  function turn(to) {
    kept.places[step] = part.at;
    step = to;
    kept.step = to;
    // Other buttons lie under the finger now.
    deafUntil = performance.now() + DEAF;
    // Where a low window scrolls the page as a whole, the next question begins at its top.
    main.closest('.fr').scrollTop = 0;
    render();
    sheet.querySelector('h1').focus({ preventScroll: true });
    parts.repaint();
  }

  render();
  parts.repaint();

  return {
    title: [item.session],
    update,
    destroy() {
      kept.places[step] = part.at;
      part.destroy();
      main.replaceChildren();
    },
  };
}
