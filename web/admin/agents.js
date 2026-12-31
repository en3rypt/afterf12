// The Agents view: both agents in a list, what the chosen one does with the
// deck, and at the right the change to an agent's file before it is made, the
// question before an agent is turned off (ask() of parts.js), or why a thing
// can't be turned on.
// The parts of claude.js, usage.js, follow.js and codex.js ask the program. Here
// their rows are placed and counted, and it is held which agent and which
// panel is open.

import { el } from '/s/shared/dom.js';
import { claudePart, talkPart } from './claude.js';
import { codexPart, trustHooks } from './codex.js';
import { followPart } from './follow.js';
import { icon } from './icons.js';
import { takeAsked } from './open.js';
import { cannot, card, drawer, iconButton, note, sect, tile, toggle, twoLines } from './parts.js';
import { usagePart } from './usage.js';

const WIDE = '(min-width: 1370px)'; // from here on the panel stands in the page
const STAYS = ['Every other setting.', 'A copy of the file as it is now, kept beside it.'];

let chosen = 'claude'; // the agent on screen, kept while the editor stays open

export function mount(root, { api, config, save }) {
  const product = document.documentElement.dataset.name;
  const wide = matchMedia(WIDE);
  let ready = false; // the whole view stands
  let open = null; // the part whose panel is asked for: {part, opener, sw, shown, sheet}

  const title = el('h2', { id: 'ag-title', tabindex: '-1' });
  const body = el('div', { class: 'scroll' });
  const foot = el('div', { class: 'foot' });
  const side = el('aside', { class: 'panel p-over ag-side', 'aria-label': 'The change', hidden: true },
    el('header', {}, title, el('div', { class: 'right' }, iconButton('close', 'Close', () => shut()))),
    body,
    foot);
  // Escape answers a question with what keeps things as they are. In a narrow
  // window the sheet takes the key itself, which is the same.
  side.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !open?.asked) return;
    e.preventDefault();
    shut();
  });

  // What the parts build their rows and panels with.
  const ui = {
    // A switch, its name, what it does and the lines of its state.
    row(id, name, what, ...lines) {
      const sw = toggle({ id });
      const text = el('div', { class: 'grow' },
        el('label', { for: id }, el('b', {}, name)), what.map((line) => el('p', {}, line)), lines);
      return { node: el('div', { class: 'ag-use' }, sw, text), sw, text };
    },
    // A switch that stands for a change to a file never moves by the click: the
    // click shows the change, and the switch follows the program's answer.
    fileRow(id, name, what, part, ...lines) {
      const row = ui.row(id, name, what, ...lines);
      const was = el('button', { type: 'button', class: 'btn', hidden: true }, 'What was changed');
      row.node.append(was);
      row.sw.addEventListener('click', (e) => {
        e.preventDefault();
        // Off and refused by a policy, it still opens the panel that says why.
        if (row.sw.getAttribute('aria-disabled') !== 'true' || row.sw.hasAttribute('data-why')) {
          show(part(), row.sw, row.sw);
        }
      });
      was.addEventListener('click', () => show(part(), was, row.sw));
      // why: the id of the line that says why a policy refuses it, else ''.
      row.set = (on, usable, why = '') => {
        row.sw.checked = on;
        if (usable) row.sw.removeAttribute('aria-disabled');
        else row.sw.setAttribute('aria-disabled', 'true');
        row.sw.toggleAttribute('data-why', why !== '');
        row.sw.setAttribute('aria-describedby', why || 'ag-first');
        // The button that has the focus goes with what it showed.
        if (!on && document.activeElement === was) row.sw.focus();
        was.hidden = !on;
      };
      row.set(false, false); // until the state is known
      return row;
    },
    path: (node, copy) => el('div', { class: 'ag-path' },
      icon('file'), node, el('button', { type: 'button', class: 'link act', onClick: copy }, 'Copy')),
    // What a change is for, over the path of the file that is changed.
    lead: (purpose, agentName) => el('p', { class: 'ag-lead' },
      `To ${purpose}, ${product} changes one file of ${agentName}. Nothing is written until you turn it on.`),
    stays: () => sect('What stays as it is',
      STAYS.map((line) => el('div', { class: 'ag-kept' }, icon('check'), el('span', {}, line)))),
    after: (text) => sect('After you turn it on', el('p', {}, text)),
    // Said under a change where the company manages the computer.
    managed: () => sect(null, el('p', { class: 'ag-again' },
      'On a computer that your company manages, ask before you turn this on.')),
    cancel: (onClick) => el('button', { type: 'button', class: 'btn quiet', onClick }, 'Cancel'),
    closer: (onClick) => el('button', { type: 'button', class: 'btn quiet', onClick }, 'Close'),
    // What can't be done, as a part of the panel, with the way to ask again.
    failed(kind, heading, text, check) {
      const again = el('button', { type: 'button', class: 'btn', onClick: async () => {
        if (again.hasAttribute('aria-disabled')) return;
        again.setAttribute('aria-disabled', 'true'); // not disabled: the focus stays
        const held = open;
        held.checking = true; // the panel stays until there is something else to show
        await check();
        held.checking = false;
        again.removeAttribute('aria-disabled');
        paint();
      } }, 'Check again');
      const box = cannot({ kind, title: heading, text, acts: again });
      box.classList.add('stack');
      return sect(null, box);
    },
    close(part) {
      if (open?.part === part) shut();
    },
    changed: () => paint(),
  };

  // policies holds the sentences of the policies "blocked" and "managed", which
  // claude.js knows.
  const follow = followPart({ api, ui, reload: () => claude.refresh() });
  const usage = usagePart({ api, ui });
  const claude = claudePart({ api, ui, config, save, follow, limits: () => usage.on() });
  const talk = talkPart({ api, ui, config, save });
  const codex = codexPart({ api, ui, config, save });
  const parts = [claude, usage, follow, talk, codex];

  const agent = (id, name) => {
    const two = twoLines(name, '');
    const dot = el('i', { class: 'dot' });
    const state = el('span');
    const tag = el('span', { class: 'tag' });
    const node = el('button', { type: 'button', class: 'item tall ag-agent', onClick: () => choose(id) },
      tile('agents'), two, el('span', { class: 'ag-state' }, dot, state), tag, icon('chev'));
    return {
      node,
      show(is) {
        const line = two.querySelector('small');
        if (line.textContent !== is.line) line.title = line.textContent = is.line;
        if (state.textContent !== is.state) state.textContent = is.state;
        dot.hidden = !is.dot;
        dot.classList.toggle('busy', is.dot === 'busy');
        if (tag.textContent !== is.tag) tag.textContent = is.tag;
        tag.hidden = !is.tag;
      },
    };
  };
  const items = { claude: agent('claude', 'Claude Code'), codex: agent('codex', 'Codex') };

  const unheard = note('', el('b', {}, 'Codex hasn\'t called yet.'), ` ${trustHooks(product)}`);
  const nobody = note('', el('b', {}, 'Without a connected agent the deck still works.'),
    ' Sessions are listed, but a request can\'t be answered from the phone.');

  // One card for what an agent does, with the number of switches that are on.
  const uses = (kind, name, rows) => {
    const count = el('span', { class: 'faint' });
    const node = card(`What ${name} does with the deck`, { class: kind }, rows.map((row) => row.node ?? row));
    node.querySelector('header').append(el('div', { class: 'right' }, count));
    return {
      node,
      count() {
        const switches = [...node.querySelectorAll('.ag-use > .sw')];
        const on = switches.filter((sw) => sw.checked && !sw.parentElement.hidden).length;
        const text = `${on} of ${switches.length} on`;
        if (count.textContent !== text) count.textContent = text;
      },
    };
  };
  const cards = {
    claude: uses('claude', 'Claude Code', [claude, usage, follow, talk].flatMap((part) => part.rows)),
    codex: uses('codex', 'Codex', codex.rows),
  };

  const work = el('div', { class: 'work agents-view' },
    el('div', { class: 'page' }, el('div', { class: 'column' },
      card('On this computer', {}, items.claude.node, items.codex.node, unheard, nobody),
      cards.claude.node,
      claude.hold,
      cards.codex.node,
      el('span', { id: 'ag-first', hidden: true }, 'Shows the change first'))),
    side);
  root.append(work);

  // The list, its note and the numbers, from what the parts know now.
  function list() {
    const is = { claude: claude.summary(), codex: codex.summary() };
    for (const id of Object.keys(items)) {
      items[id].show(is[id]);
      cards[id].count();
    }
    unheard.hidden = !is.codex.unheard;
    nobody.hidden = is.codex.unheard || is.claude.connected !== false || is.codex.connected !== false;
  }

  // Puts the panel's parts in their places. What stays is not moved, so it keeps
  // the focus.
  function arrange(box, nodes) {
    let changed = false;
    nodes.forEach((node, i) => {
      if (box.children[i] === node) return;
      box.insertBefore(node, box.children[i] ?? null);
      changed = true;
    });
    while (box.children.length > nodes.length) {
      box.lastElementChild.remove();
      changed = true;
    }
    return changed;
  }

  // As a sheet in a narrow window; else it stands in the page and takes the focus.
  function reveal() {
    if (wide.matches) return;
    open.sheet ??= drawer(side, { name: title.textContent, opener: open.opener, kind: 'sheet' });
    open.sheet.open();
  }

  function paint() {
    if (!ready) return;
    list();
    if (!open) return;
    const view = open.part.panel();
    if (!view) {
      // Nothing yet, or what was shown is gone.
      if (open.shown && !open.checking) shut();
      return;
    }
    // On the body the focus is nowhere: the button that had it is gone or off.
    const had = side.contains(document.activeElement) || document.activeElement === document.body;
    if (title.textContent !== view.title) {
      title.textContent = view.title;
      if (side.hasAttribute('data-open')) side.setAttribute('aria-label', view.title);
    }
    const inBody = arrange(body, view.body);
    const inFoot = arrange(foot, view.foot);
    foot.hidden = !view.foot.length; // a question has its own buttons
    // A question has the focus on what keeps things as they are, from the start.
    const asks = !!view.focus && !open.asked;
    open.asked = !!view.focus;
    if (!open.shown) {
      open.shown = true;
      side.hidden = false;
      if (wide.matches) (view.focus ?? title).focus();
      else reveal();
    }
    if (asks) view.focus.focus();
    // What had the focus is gone with what was there before.
    else if ((inBody || inFoot) && had && !side.contains(document.activeElement)) title.focus();
  }

  function show(part, opener, sw) {
    shut();
    open = { part, opener, sw, shown: false, sheet: null, asked: false, checking: false };
    part.opened();
    paint();
  }

  function shut() {
    if (!open) return;
    const { part, opener, sw, shown, sheet } = open;
    open = null;
    const had = side.contains(document.activeElement) || document.activeElement === document.body;
    sheet?.destroy();
    side.hidden = true;
    body.replaceChildren();
    foot.replaceChildren();
    part.closed();
    if (shown && had) (opener.hidden ? sw : opener).focus();
  }

  function choose(id) {
    const next = id === 'codex' ? 'codex' : 'claude';
    if (next !== chosen) shut();
    chosen = next;
    for (const [key, item] of Object.entries(items)) {
      if (key === chosen) item.node.setAttribute('aria-current', 'true');
      else item.node.removeAttribute('aria-current');
      cards[key].node.hidden = key !== chosen;
    }
    claude.hold.hidden = chosen !== 'claude';
  }

  // Escape and the veil close the sheet, which is the same as "Cancel". A window
  // that grows wide closes it too, and then the panel stands in the page.
  const closed = new MutationObserver(() => {
    if (open?.shown && !wide.matches && !side.hasAttribute('data-open')) shut();
  });
  closed.observe(side, { attributeFilter: ['data-open'] });
  const onWidth = () => {
    if (open?.shown) reveal();
  };
  wide.addEventListener('change', onWidth);

  // An address of one agent's page, typed while this view is on screen.
  const onHash = () => {
    const asked = takeAsked('agents');
    if (asked?.agent) choose(asked.agent);
  };
  addEventListener('hashchange', onHash);

  choose(takeAsked('agents')?.agent ?? chosen);
  ready = true;
  paint();
  for (const part of parts) part.refresh();

  return {
    // A newer version of the deck is shown where the person is: the open panel
    // and the place in the page stay.
    update(next) {
      claude.update(next);
      talk.update(next);
      codex.update(next);
      paint();
    },
    destroy() {
      ready = false;
      closed.disconnect();
      wide.removeEventListener('change', onWidth);
      removeEventListener('hashchange', onHash);
      open?.sheet?.destroy();
      open = null;
      for (const part of parts) part.destroy();
      work.remove();
    },
  };
}
