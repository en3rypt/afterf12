// Everything that waits: at the left the requests that this phone can answer, at the right the sessions that wait at the
// computer or went wrong. A row never moves while the page is open, and only a touch opens what it names.

import {
  button, note, page, reading, row, say, ready as framed, when,
} from '/s/extra/frame.js';
import { asks, headed } from '/s/shared/card.js';
import { el } from '/s/shared/dom.js';
import { mark } from '/s/shared/symbols.js';

const DEAF = 400; // ms for which a row that has just moved ignores touches
const TICK = 250; // ms between two looks at the times and at where the rows stand
const WHERE = { here: 'on this phone', phone: 'on another phone', computer: 'at the computer' };

const styles = el('link', { rel: 'stylesheet', href: '/s/extra/waiting.css' });
const styled = new Promise((settle) => {
  styles.addEventListener('load', settle);
  styles.addEventListener('error', settle);
  document.head.append(styles);
});
export const ready = Promise.all([framed, styled]);

const countdown = (ms) => {
  const seconds = Math.ceil(Math.max(0, ms) / 1000);
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
};

function age(ms) {
  const min = Math.floor(ms / 60000);
  if (min < 1) return 'just now';
  return min < 60 ? `${min} min ago` : `${Math.floor(min / 60)} h ago`;
}

// What went wrong in a session, and since when where that is known. The number of the checks says more than the note.
function trouble(session, now) {
  const {
    note: said, since, repo, test,
  } = session;
  const failed = repo?.pr?.failed;
  if (said === 'Checks failed' && failed) return `${failed} ${failed === 1 ? 'check' : 'checks'} failed`;
  if (said) return said === 'Tests failed' && test?.at ? `${said} ${age(now - test.at)}` : said;
  return since ? `Failed ${age(now - since)}` : 'Failed';
}

const write = (node, text) => { if (node.textContent !== text) node.textContent = text; };

const lead = (cls, sign) => el('span', { class: cls }, sign);

export function mount(box, tools) {
  const view = page(box, tools, { title: 'Needs you', waits: false });
  const asked = new Map(); // a request's ID → its row
  const there = new Map(); // the group and a session's ID → its row
  let looked = []; // the rows of a phone that may not answer
  let lookedAs = '';
  let shape = ''; // what stands on the page
  let titled = '';
  let painted = false;

  const askRead = reading('row');
  const atRead = reading('row');
  const askCap = el('div', { class: 'cap' });
  const askNone = el('p', { class: 'fr-none' }, 'Nothing to answer here.');
  const fine = el('p', { class: 'fine' });
  const atNone = el('p', { class: 'fr-none' }, 'Nothing waits at the computer.');
  const wentWrong = el('div', { class: 'cap se-cap' }, 'Went wrong');
  const panels = [
    el('div', { class: 'sheet' }, askCap, askRead.node, askNone, fine),
    el('div', { class: 'sheet' }, el('div', { class: 'cap' }, 'At the computer'), atNone, atRead.node),
  ];
  atRead.box.append(wentWrong);

  // A row that opens something by a touch, but not by one that began or ended just after the row came or moved.
  function touch(name, open) {
    const it = { since: painted ? performance.now() : -Infinity, early: false };
    const deaf = () => performance.now() - it.since < DEAF;
    it.node = row(name, {
      onTap: () => {
        const { early } = it;
        it.early = false;
        if (!early && !deaf()) open();
      },
    }, { net: true });
    it.node.addEventListener('pointerdown', () => { it.early = deaf(); });
    it.what = it.node.querySelector('.what');
    it.what.classList.add('se-marked');
    it.chev = mark('next');
    it.chev.classList.add('fr-chev');
    it.node.append(it.chev);
    return it;
  }

  const who = (name, project) => el('small', {}, el('bdi', {}, name), project && [' · ', el('bdi', {}, project)]);

  // A request: what kind, whose, and what the card may show of it (rule 165), or a question's own text.
  function request(item) {
    const it = touch(headed(item.title), () => tools.openApproval(item.id));
    it.node.classList.add('se-ask');
    const about = asks(item);
    const alone = item.kind === 'question' && !item.truncated && item.questions?.length === 1;
    it.line = about.code === undefined
      ? el('small', { class: 'se-line' }, alone ? item.questions[0].question : about.about)
      : el('small', { class: 'se-cmd' }, about.code);
    it.what.prepend(lead('se-lead', el('i', { class: 'fr-dot' })));
    it.what.append(who(item.session, item.project), it.line);
    // One that also waits at the computer has no time of its own.
    if (!item.both) {
      it.time = el('span', { class: 'se-time fr-needs' });
      it.ends = item.expiresAt;
      it.node.insertBefore(it.time, it.chev);
    }
    return it;
  }

  function session(group, id) {
    const name = el('bdi', {});
    const it = touch(name, () => tools.open('session', { id }));
    it.name = name;
    it.group = group;
    it.line = el('small', {});
    it.what.prepend(group === 'waits'
      ? lead('se-lead', el('i', { class: 'fr-dot se-ring' }))
      : lead('se-lead fr-bad', mark('cross')));
    it.what.append(it.line);
    return it;
  }

  // A row whose matter is over stays where it is, as high as it was, and flat.
  function gone(it) {
    if (it.gone) return;
    it.gone = true;
    it.node.style.setProperty('min-height', `${it.node.offsetHeight}px`);
    it.node.disabled = true;
    it.node.classList.add('fr-dim');
    it.node.removeAttribute('data-net');
    it.time?.style.setProperty('visibility', 'hidden');
    it.line.className = 'se-line';
    write(it.line, 'No longer waiting');
  }

  function back(it) {
    if (!it.gone) return;
    it.gone = false;
    it.node.style.removeProperty('min-height');
    it.node.disabled = false;
    it.node.classList.remove('fr-dim');
    it.node.setAttribute('data-net', '');
    it.line.className = '';
  }

  // Without the right to answer, only that something waits: from what every phone is told of its sessions.
  const lookRow = ({
    status, name, project,
  }) => el('div', { class: 'row se-ask' }, el('span', { class: 'what se-marked' },
    lead('se-lead', el('i', { class: 'fr-dot' })),
    status === 'question' ? 'A question' : 'A request waits', who(name, project)));

  // Where each row stands: one that stands somewhere else has just moved.
  function settle() {
    for (const it of [...asked.values(), ...there.values()]) {
      const at = `${it.node.offsetLeft} ${it.node.offsetTop}`;
      if (it.at !== undefined && it.at !== at) it.since = performance.now();
      it.at = at;
    }
  }

  function tick() {
    const now = tools.now();
    // Without a connection nobody knows when a request goes to the computer.
    const known = tools.data().link === 'on';
    for (const it of asked.values()) {
      if (it.gone || !it.time) continue;
      it.time.style.setProperty('visibility', known ? '' : 'hidden');
      write(it.time, countdown(it.ends - now));
    }
    for (const it of there.values()) {
      if (it.gone) continue;
      write(it.line, it.group === 'waits' ? 'Waits for your answer in its own window' : trouble(it.session, now));
    }
    settle();
  }

  // How the request before ended, as the sentence under "Nothing waits".
  function lastLine({
    at, title, by, choice,
  }) {
    const time = when(at, tools);
    let on = 'on ';
    if (new Date(at).toDateString() === new Date(tools.now()).toDateString()) on = 'at ';
    else if (time.startsWith('yesterday')) on = '';
    const what = title === 'Question' ? 'a question' : `${title.charAt(0).toLowerCase()}${title.slice(1)}`;
    const how = choice === 'handed' ? 'went to the computer' : `${choice} ${WHERE[by]}`;
    return ['Last request ', on, el('time', {}, time), `: ${what}, ${how}.`];
  }

  function paintRequests(items) {
    for (const item of items) {
      if (asked.has(item.id)) continue;
      const it = request(item);
      asked.set(item.id, it);
      askRead.box.append(it.node);
    }
    const listed = new Set(items.map((item) => item.id));
    for (const [id, it] of asked) if (!listed.has(id)) gone(it);
  }

  function paintSessions(groups) {
    const listed = new Set();
    for (const [group, list] of Object.entries(groups)) {
      for (const one of list) {
        const key = `${group} ${one.id}`;
        listed.add(key);
        let it = there.get(key);
        if (!it) {
          it = session(group, one.id);
          there.set(key, it);
          // A new one joins at the end of its group.
          atRead.box.insertBefore(it.node, group === 'waits' ? wentWrong : null);
        }
        back(it);
        it.session = one;
        write(it.name, one.name);
      }
    }
    for (const [key, it] of there) if (!listed.has(key)) gone(it);
  }

  function paint() {
    const data = tools.data();
    const may = tools.can('approve');
    const sessions = data.state?.sessions ?? [];
    // A phone that may not answer is shown nothing of a request.
    const items = may ? data.approvals.items : [];
    if (!may) {
      for (const it of asked.values()) it.node.remove();
      asked.clear();
    }
    paintRequests(items);

    const seen = may ? [] : sessions.filter((one) => one.status === 'approval' || one.status === 'question');
    const as = JSON.stringify(seen.map((one) => [one.id, one.status, one.name, one.project]));
    if (as !== lookedAs) {
      lookedAs = as;
      for (const node of looked) node.remove();
      looked = seen.map(lookRow);
      askRead.box.append(...looked);
    }

    const waits = sessions.filter((one) => one.status === 'waiting').sort((a, b) => (a.since ?? 0) - (b.since ?? 0));
    const wrong = sessions.filter((one) => one.status !== 'waiting' && (one.status === 'failed' || one.note));
    paintSessions({ waits, wrong });

    write(askCap, may ? 'Answer on this phone' : 'Waits for you');
    askRead.node.hidden = !asked.size && !looked.length;
    askNone.hidden = !askRead.node.hidden;
    write(fine, may ? 'The time says when a request goes to the computer.' : 'This phone may not read or answer requests.');
    fine.hidden = may && !asked.size;
    const keys = [...there.keys()];
    atRead.node.hidden = !keys.length;
    atNone.hidden = keys.some((key) => key.startsWith('waits '));
    wentWrong.hidden = !keys.some((key) => key.startsWith('wrong '));

    const two = asked.size || there.size || looked.length;
    const last = may ? data.approvals.last : undefined;
    const next = two ? 'two' : JSON.stringify([may, last, new Date(tools.now()).toDateString()]);
    if (next !== shape) {
      shape = next;
      view.main.className = two ? 'fr-main own fr-two' : 'fr-main fr-side';
      if (two) {
        view.main.replaceChildren(...panels);
      } else {
        const said = say({ title: 'Nothing waits', text: last && lastLine(last) });
        if (!may) said.append(note(null, 'This phone may not read or answer requests.'));
        view.main.replaceChildren(el('div', { class: 'sheet' }, said), el('div', { class: 'fr-col fr-end' },
          button('fr-b fr-prime', 'Back to the deck', { onTap: () => tools.close() })));
      }
      if (painted) view.hush();
    }

    const open = [...asked.values()].filter((it) => !it.gone).length;
    let second = '';
    if (two && !may) second = 'answer at the computer';
    else if (two && open) second = `${open} to answer here`;
    else if (two && waits.length) second = `${waits.length} at the computer`;
    if (second !== titled) {
      titled = second;
      view.title('Needs you', second);
    }
    // Flat at once while the computer is away, also a row that has just come back.
    view.update();
    tick();
    painted = true;
  }

  paint();
  const timer = setInterval(tick, TICK);
  addEventListener('resize', tick);

  return {
    update: paint,
    destroy() {
      clearInterval(timer);
      removeEventListener('resize', tick);
      askRead.destroy();
      atRead.destroy();
      view.destroy();
    },
  };
}
