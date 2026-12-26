// Tap and hold on one element. Styling is by the data-press attribute only.

const SLOP = 10; // px of movement that ends a press
const POINTER_QUIET = 700; // ms after pointer input in which a click is not from the keyboard
const CONFIRM = 3000; // ms in which a second keyboard click counts as a hold

// Any pointer input on the page: a click right after it is never from the keyboard,
// even on an element that has only just appeared under the finger.
let lastPointer = -Infinity;
for (const type of ['pointerdown', 'pointerup', 'pointercancel']) {
  addEventListener(type, () => { lastPointer = performance.now(); }, true);
}

export function attachPress(node, { onTap, onHold, onEarly, enabled = () => true, holdMs = 600 }) {
  const doc = node.ownerDocument;
  let press = null; // the pointer that is down: {id, x, y, live, timer}
  let armedAt = -Infinity;

  // Ends the press without calling anything; the pointer may still be down.
  const cancel = () => {
    if (!press) return;
    press.live = false;
    clearTimeout(press.timer);
    delete node.dataset.press;
  };

  // Forgets the pointer.
  const end = () => {
    cancel();
    press = null;
    doc.removeEventListener('pointermove', move);
    doc.removeEventListener('pointerup', up);
    doc.removeEventListener('pointercancel', abort);
  };

  const moved = (e) => Math.hypot(e.clientX - press.x, e.clientY - press.y) >= SLOP;

  const move = (e) => {
    if (e.pointerId === press.id && moved(e)) cancel();
  };

  const up = (e) => {
    if (e.pointerId !== press.id) return;
    const tapped = press.live && !moved(e);
    end();
    if (tapped) (onTap ?? onEarly)?.();
  };

  const abort = (e) => {
    if (e.pointerId !== press.id) return;
    end();
  };

  const down = (e) => {
    // A second finger is ignored while the first is still pressing.
    if ((press?.live && press.id !== e.pointerId) || e.button !== 0 || !enabled()) return;
    end();
    press = { id: e.pointerId, x: e.clientX, y: e.clientY, live: true };
    node.dataset.press = onHold ? 'hold' : 'down';
    if (onHold) {
      press.timer = setTimeout(() => {
        cancel();
        onHold();
      }, holdMs);
    }
    doc.addEventListener('pointermove', move);
    doc.addEventListener('pointerup', up);
    doc.addEventListener('pointercancel', abort);
  };

  const lost = (e) => {
    if (e.pointerId !== press?.id) return;
    cancel();
  };

  const click = () => {
    const now = performance.now();
    if (now - lastPointer < POINTER_QUIET || !enabled()) return;
    if (onTap) {
      onTap();
    } else if (onHold && now - armedAt <= CONFIRM) {
      armedAt = -Infinity;
      onHold();
    } else {
      armedAt = now;
      onEarly?.();
    }
  };

  const menu = (e) => e.preventDefault();

  const listeners = {
    pointerdown: down,
    lostpointercapture: lost,
    click,
    contextmenu: menu,
  };
  for (const [type, fn] of Object.entries(listeners)) node.addEventListener(type, fn);

  return function detach() {
    end();
    for (const [type, fn] of Object.entries(listeners)) node.removeEventListener(type, fn);
  };
}
