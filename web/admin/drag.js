// A thing of the library or a key that is dragged on the Deck view: where it may go, what a drop does, and the note
// under the phone that says so beforehand. The state is in layout.js; everything here reads and changes it through ed.

import { el } from '/s/shared/dom.js';
import { STARTERS } from './starters.js';
import { TOO_MANY, sizeOf } from './kinds.js';
import { moveKey } from './pages.js';

const HOVER = 600; // ms a dragged key stays over a tab before its page shows

// --- Under the phone ---

// What letting go would do. It is written only when it changes, so that it does
// not flicker under a pointer that moves.
function createDragNote(ed) {
  const node = el('p', { class: 'l-note' });
  let shown = '';
  const name = (text) => el('span', { class: 'l-name', title: text }, text);

  function itemName(item) {
    if (item.kind === 'app') return ed.apps?.find((a) => a.id === item.id)?.name ?? item.id;
    if (item.kind === 'macro') return ed.config.macros.find((m) => m.id === item.id)?.name ?? '';
    if (item.kind === 'starter') return STARTERS.find((s) => s.id === item.id).name;
    return item.name;
  }

  function write(what) {
    const mark = JSON.stringify(what);
    if (mark === shown) return;
    shown = mark;
    if (!what) {
      node.replaceChildren();
      return;
    }
    const { no, put, swap, replaces } = what;
    let says = [];
    if (no) says = [el('b', {}, no)];
    else if (swap) says = [el('b', {}, 'Let go to swap ', name(swap[0]), ' and ', name(swap[1]), '.')];
    else if (put !== undefined) {
      says = [el('b', {}, 'Let go to put ', name(put), ' here.'),
        replaces !== undefined && el('span', {}, ' ', name(replaces), ' is replaced. Undo brings it back.')];
    }
    node.replaceChildren(el('span', {}, ...says), el('span', { class: 'l-esc' }, 'Esc puts it back'));
  }

  return {
    node,
    // Over the grid. item is the library's, key the dragged key; spot is where a
    // drop would put it, or null, and kept why the place of the request takes nothing.
    over(item, key, spot, kept) {
      if (kept) write({ no: `${kept}.` });
      else if (!spot) write({ no: "It doesn't fit there." });
      else if (item?.type === 'widget.script' && ed.noScript(spot.there)) write({ no: TOO_MANY });
      else if (key && spot.there) write({ swap: [ed.keyName(key), ed.keyName(spot.there)] });
      else {
        write({ put: key ? ed.keyName(key) : itemName(item), ...(spot.there && { replaces: ed.keyName(spot.there) }) });
      }
    },
    away: () => write({}), // dragging, but not over the grid
    end: () => write(null),
  };
}

// --- Drag and drop ---

// A dragged thing of the library or key: where it may go and what a drop does.
// A dragged key moves to a tab's page, or is removed on the panel and in the free
// space around the phone. pages is what createPages gives.
export function createDrag(ed, pages) {
  const note = createDragNote(ed);
  let drag = null; // {type: 'item', item} or {type: 'key', id, from: page ID, grab}
  let removing = false; // a dragged key is where a drop removes it
  let hover = null; // {id, timer} of the tab under a dragged key

  // True if a drag has begun.
  function start(e, payload) {
    // Nothing is dragged out of the drawer: the deck behind it takes no drop.
    if (ed.drawerOpen) {
      e.preventDefault();
      return false;
    }
    // Upright the program places the keys.
    if (payload.type === 'key' && ed.upright) {
      e.preventDefault();
      ed.sayPlaces();
      return false;
    }
    drag = payload;
    // Some browsers start no drag without data. The payload stays in `drag`.
    e.dataTransfer.setData('text/plain', '');
    e.dataTransfer.effectAllowed = payload.type === 'key' ? 'move' : 'copy';
    ed.mark(true);
    return true;
  }

  function enterTab(id) {
    if (drag?.type !== 'key' || hover?.id === id) return;
    leaveTab();
    hover = {
      id,
      timer: setTimeout(() => {
        ed.turnTo(ed.profile.id, id);
        ed.renderBar();
        ed.renderGrid();
      }, HOVER),
    };
  }

  function leaveTab() {
    clearTimeout(hover?.timer);
    hover = null;
  }

  function end() {
    drag = null;
    note.end();
    removing = false;
    ed.showTab(); // the next render brings the current tab into view
    ed.say('');
    leaveTab();
    ed.showFrame(null);
    ed.mark(false);
  }

  // Where a drag points now: the area on the page, what a drop there would do,
  // why the kept place takes nothing, and the dragged key, if it is one.
  function aim(e) {
    const cell = ed.under(e);
    if (ed.upright) {
      // Only a thing of the library is dragged here, and it goes to the first free place.
      const size = sizeOf(drag.item);
      const kept = ed.keptSays({ ...cell, ...size }, true);
      const slot = kept ? null : ed.freeSlot(ed.page, size);
      return {
        area: slot === null ? { ...cell, w: 1, h: 1 } : ed.uprightArea(slot, size),
        kept, spot: slot === null ? null : { slot },
      };
    }
    const key = drag.type === 'key'
      ? ed.profile.pages.find((p) => p.id === drag.from)?.keys.find((k) => k.id === drag.id) : undefined;
    const grab = drag.grab ?? { x: 0, y: 0 };
    const { w, h } = key ?? (drag.type === 'item' ? sizeOf(drag.item) : { w: 1, h: 1 });
    const area = { x: cell.x - grab.x, y: cell.y - grab.y, w, h };
    return { area, key, kept: ed.keptSays(area), spot: ed.landing(ed.page, area, key) };
  }

  function overGrid(e) {
    if (!drag) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = drag.type === 'key' ? 'move' : 'copy';
    const { area, key, spot, kept } = aim(e);
    ed.showFrame(area, !!spot);
    note.over(drag.item, key, spot, kept);
  }

  function leftGrid(e) {
    if (ed.grid.contains(e.relatedTarget)) return;
    ed.showFrame(null);
    if (drag) note.away();
  }

  function dropOnGrid(e) {
    if (!drag) return;
    e.preventDefault();
    const dropped = drag;
    const { area, key, spot, kept } = aim(e);
    const { upright } = ed;
    end();
    if (dropped.type === 'item') {
      if (kept) {
        ed.say(kept);
        ed.render();
      } else {
        // An item is grabbed at its first cell, so the area starts in the grid.
        ed.place(dropped.item, upright ? null : area.y * ed.limits.columns + area.x);
      }
      return;
    }
    const from = ed.profile.pages.find((p) => p.id === dropped.from);
    const to = ed.page;
    const moves = key && spot && (from !== to || key.slot !== spot.slot);
    if (moves) ed.change(() => moveKey(from, key, to, spot.slot));
    else if (key && !spot) ed.say(kept || "It doesn't fit there");
    ed.render();
    // A move within the page says nothing.
    if (moves && from !== to) ed.done(`Moved ${ed.keyName(key)} to the page ${to.name}.`, ed.undoLast);
  }

  // Outside the grid, which handles its own drops.
  const elementOf = (node) => (node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement);
  const tabAt = (node) => elementOf(node)?.closest('.l-tab');
  const removes = (node) => ed.box.contains(node) && !ed.board.contains(node)
    && !elementOf(node).closest('.l-bar');

  const onDocument = {
    dragover(e) {
      if (!drag) return;
      if (!ed.grid.contains(e.target)) note.away();
      if (drag.type !== 'key') {
        ed.say('');
        return;
      }
      const tab = tabAt(e.target);
      if (!tab) leaveTab();
      removing = removes(e.target);
      ed.say('');
      if (!tab && !removing) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
    },
    // The drag has left the window.
    dragleave(e) {
      if (e.relatedTarget) return;
      removing = false;
      ed.say('');
    },
    drop(e) {
      if (drag?.type !== 'key') return;
      e.preventDefault();
      const tab = tabAt(e.target);
      if (!tab && !removes(e.target)) return;
      const { id, from } = drag;
      end();
      const source = ed.profile.pages.find((p) => p.id === from);
      if (!source?.keys.some((k) => k.id === id)) ed.render();
      else if (!tab) pages.removeKeys(source, [id]);
      else pages.moveKeys([id], tab.dataset.id, source);
    },
    // A drag that was given up.
    dragend() {
      if (!drag) return;
      end();
      ed.render();
    },
  };

  ed.grid.addEventListener('dragover', overGrid);
  ed.grid.addEventListener('dragleave', leftGrid);
  ed.grid.addEventListener('drop', dropOnGrid);

  return {
    note: note.node,
    start,
    enterTab,
    leaveTab,
    onDocument,
    get going() { return !!drag; },
    get removing() { return removing; },
  };
}
