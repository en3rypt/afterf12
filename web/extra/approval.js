// The approval screen: one waiting request at a time.

import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { symbol } from '/s/shared/symbols.js';

export const ready = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/approval.css', onLoad: settle, onError: settle,
  }));
});

const LINES = { '+': 'add', '-': 'del', '@': 'path' };

export function mountApproval(root, {
  items, reasons, act, close, now, buzz,
}) {
  let list = items;
  let texts = reasons; // the stored reasons, as last heard
  let view = null; // what is shown: {item, count, sending}
  let drop = () => {}; // frees the listeners and timers of the view
  let after; // from a result to the next item
  const over = new Set(); // IDs this screen is done with
  const waiting = () => list.filter((a) => !over.has(a.id));
  const place = () => waiting().findIndex((a) => a.id === view.item.id);
  const next = () => (waiting().length ? show(waiting()[0]) : close());

  // Replaces the item by one line, then moves on.
  function finish(message, ms) {
    over.add(view.item.id);
    drop();
    root.replaceChildren(el('p', { class: 'ap-result', role: 'status' }, message));
    after = setTimeout(next, ms);
  }
  const elsewhere = () => finish(now() + 1000 >= view.item.expiresAt
    ? 'Time is up. Answer at the computer.' : 'Answered at the computer', 1500);

  // Shows one request, or one of its questions.
  function show(item, step = 0, answers = []) {
    drop();
    const me = { item, sending: false };
    const question = item.kind === 'question';
    const asked = item.questions?.[step];
    const last = step + 1 >= item.questions?.length;
    const oneTap = last && !step && !asked.multi;
    const long = item.truncated ? 'Too long to show in full. Answer at the computer.' : '';
    const [sent, refused, stopWord, stopped] = {
      question: ['Answer sent', 'Skipped', 'Stop Claude', 'Stopped'],
      plan: ['Plan approved', 'Sent back', 'Stop Claude', 'Stopped'],
    }[item.kind] ?? ['Approved', 'Denied', 'Deny and stop', 'Denied and stopped'];
    const detach = [];
    const picked = new Set();
    let seen = false; // the body has been shown to its end
    let keep;
    let swap;
    let guard;
    let why = false; // the reasons have the screen

    const press = (node, handlers) => {
      detach.push(attachPress(node, handlers));
      return node;
    };
    // A button that answers: deaf while disabled and for 400 ms after a new item.
    const button = (attrs, { test = () => true, ...handlers }, ...kids) => {
      const node = el('button', { type: 'button', ...attrs }, kids);
      const enabled = () => !node.disabled && !ap.hasAttribute('data-guard') && test(node);
      return press(node, { ...handlers, enabled });
    };
    // What lies under the finger has changed: every answer is deaf for 400 ms.
    const hush = () => {
      clearTimeout(guard);
      ap.dataset.guard = 'moved';
      guard = setTimeout(() => ap.removeAttribute('data-guard'), 400);
    };
    // Approving waits for the end of the body; "Next" waits for a choice.
    const sync = () => ap.querySelectorAll('button:not(.ap-back)').forEach((node) => {
      node.disabled = me.sending || (item.truncated && node.matches('.opt'))
        || (node.matches('.ap-yes, .ap-always') && (question ? !picked.size : !seen));
    });

    async function send(done, decision, more) {
      if (me.sending) return;
      me.sending = true;
      note.textContent = long;
      sync();
      try {
        await act('/api/approval', { id: item.id, decision, held: false, ...more });
        if (view === me) finish(done, 500);
      } catch (error) {
        if (view !== me) return;
        me.sending = false;
        if (error.code === 'gone' || place() < 0) {
          elsewhere();
          return;
        }
        note.textContent = error.code === 'offline' ? 'Not connected. Answer at the computer.' : error.message;
        sync();
      }
    }
    const held = (done, decision, more) => {
      if (me.sending) return;
      buzz('hold');
      send(done, decision, { held: true, ...more });
    };

    // Takes the answer to the shown question, then goes on.
    function answer() {
      const labels = asked.options.filter((_, i) => picked.has(i)).map((o) => o.label);
      const all = [...answers, [asked.question, labels.join(', ')]];
      if (last) send(sent, 'answer', { answers: Object.fromEntries(all) });
      else show(item, step + 1, all);
    }
    function choices() {
      const role = asked.multi ? 'checkbox' : 'radio';
      const nodes = asked.options.map(({ label, description }, i) => button({
        class: 'opt', role, 'aria-checked': 'false',
      }, {
        onTap: () => {
          if (!asked.multi) picked.clear();
          if (!picked.delete(i)) picked.add(i);
          nodes.forEach((node, at) => node.setAttribute('aria-checked', picked.has(at)));
          if (oneTap) answer();
          else sync();
        },
      }, el('span', {}, label, el('span', {}, description)), symbol('check', 16)));
      return [el('p', {}, asked.header), el('h2', {}, asked.question), nodes];
    }

    // A rule must be readable in full while it is held.
    const whole = (node) => {
      const a = node.getBoundingClientRect();
      const b = extra.getBoundingClientRect();
      return a.top >= b.top - 1 && a.bottom <= b.bottom + 1;
    };
    // A tap on a partly hidden one brings it into view.
    function always(rule) {
      const node = button({ class: 'ap-always' }, {
        onHold: () => {
          if (whole(node)) held('Approved', 'always', { suggestion: rule.index });
        },
        test: whole,
      }, `Always allow in this session: ${rule.label}`);
      node.addEventListener('pointerup', () => {
        if (!whole(node)) node.scrollIntoView({ block: 'nearest' });
      });
      return node;
    }

    const back = press(el('button', { class: 'ap-back', type: 'button', 'aria-label': 'Back' }, symbol('back', 24)), {
      enabled: () => ap.dataset.guard !== 'moved',
      onTap: () => (why ? turn(false) : close()),
    });
    const count = el('span', { class: 'ap-count' });
    const body = el('div', { class: 'ap-body', tabindex: '0', 'data-body': item.bodyKind }, asked ? choices() : item.body.split('\n')
      .map((line) => {
        const type = (item.bodyKind === 'diff' && LINES[line[0]]) || 'ctx';
        return el('div', { class: 'ln', 'data-t': type }, type === 'path' ? line.slice(2) : line);
      }));
    const more = press(el('div', { class: 'ap-more', hidden: true }), {
      onTap: () => {
        hush();
        body.scrollBy(0, body.clientHeight);
      },
    });
    const note = el('p', { class: 'ap-note', role: 'status' }, long);
    const rules = item.truncated ? [] : item.always.map(always);
    const because = item.kind === 'plan' ? 'Keep planning, with a reason' : 'Deny with a reason';
    const ask = button({ class: 'ap-why' }, { onTap: () => turn(true) }, because);
    const desk = button({ class: 'ap-desk' }, { onTap: () => send('Sent to the computer', 'release') }, 'Answer at computer');
    // With reasons stored the list has pages, each with whole choices only. The bar
    // below leads to the next one, and from the last back to the first.
    let from = 0; // the first choice of the page
    let to = 0; // the first one after it
    const rest = press(el('button', { class: 'ap-more', type: 'button', hidden: true }), {
      onTap: () => {
        hush();
        from = to;
        page();
      },
    });
    const extra = el('div', { class: 'ap-extra' });
    const title = el('h1', {}, item.title);

    const deny = { question: 'Skip', plan: 'Keep planning' }[item.kind] ?? 'Deny';
    const no = button({ class: 'ap-no' }, {
      onTap: () => send(refused, 'deny'),
      onHold: item.stop && (() => held(stopped, 'deny', { interrupt: true })),
    }, deny);
    // 300 ms into a hold the button says what the hold will do.
    const watch = new MutationObserver(() => {
      clearTimeout(swap);
      no.textContent = deny;
      if (no.dataset.press === 'hold') swap = setTimeout(() => { no.textContent = stopWord; }, 300);
    });
    watch.observe(no, { attributeFilter: ['data-press'] });

    let yes;
    if (!item.truncated && !oneTap && (asked || !question)) {
      const hold = !question && item.tier === 'hold';
      let word = item.kind === 'plan' ? 'Approve plan' : 'Approve';
      if (question) word = last ? 'Send answers' : 'Next';
      else if (hold) word = 'Hold to approve';
      const label = new Text(word);
      yes = button({ class: 'ap-yes' }, hold ? {
        onHold: () => held(sent, 'allow'),
        onEarly: () => {
          label.data = 'Keep holding';
          clearTimeout(keep);
          keep = setTimeout(() => { label.data = word; }, 1200);
        },
      } : { onTap: question ? answer : () => send(sent, 'allow') }, el('span', { class: 'fill' }), label);
    }

    const where = `${item.project} · ${item.cwd.replace(/^\/Users\/[^/]+/, '~')}`;
    const ap = el('article', { class: 'ap', 'data-kind': item.kind, 'data-tier': item.tier, 'data-guard': !step },
      el('header', { class: 'ap-top' }, back, el('span', { class: 'ap-name' }, item.session), count),
      title,
      el('p', { class: 'ap-where' }, where, item.agent ? [el('br'), `Asked by the ${item.agent} agent`] : null),
      el('p', { class: 'ap-reason', hidden: !item.reason }, `${item.source === 'codex' ? 'Codex' : 'Claude'} says: ${item.reason}`),
      body, more, note, extra,
      el('footer', {}, no, yes));

    // Fills the list: the usual choices, or the reasons, which get the screen.
    const fixed = detach.length; // what comes after belongs to the shown reasons
    function fill() {
      const has = texts.length > 0 && !question;
      why &&= has;
      detach.splice(fixed).forEach((off) => off());
      ap.toggleAttribute('data-reasons', has);
      ap.toggleAttribute('data-why', why);
      title.textContent = why ? because : item.title;
      const usual = has ? [ask, desk, ...rules] : [...rules, desk];
      extra.replaceChildren(...(why ? texts.map(({ id, text }) => button({}, {
        onTap: () => send('Denied with your reason', 'deny', { reasonId: id }),
      }, text)) : usual), rest);
      extra.scrollTop = 0;
      sync();
      from = 0;
      page();
    }
    function turn(on) {
      why = on;
      hush();
      fill();
    }
    function page() {
      const focused = document.activeElement === rest;
      const nodes = [...extra.querySelectorAll('button:not(.ap-more)')];
      nodes.forEach((node) => { node.hidden = false; });
      rest.hidden = true;
      if (!ap.hasAttribute('data-reasons')) return;
      extra.scrollTop = 0;
      const room = extra.getBoundingClientRect().height;
      const boxes = nodes.map((node) => node.getBoundingClientRect());
      if (!room || boxes.at(-1).bottom - boxes[0].top <= room + 0.5) {
        from = 0;
        return;
      }
      if (from >= nodes.length) from = 0;
      const { top } = boxes[from];
      // 44 px for the bar and 8 above it. At least one choice always shows.
      to = nodes.findIndex((_, i) => i > from && boxes[i].bottom - top > room - 52);
      if (to < 0) to = nodes.length;
      nodes.forEach((node, i) => { node.hidden = i < from || i >= to; });
      const left = nodes.length - to;
      rest.textContent = left ? `${left} more ${why ? 'reason' : 'choice'}${left === 1 ? '' : 's'}` : 'Back to the first';
      // The bar stays at the lower edge, whatever the page holds.
      rest.style.marginTop = `${Math.max(0, Math.floor(room - 52 - (boxes[to - 1].bottom - top)))}px`;
      rest.hidden = false;
      if (focused) rest.focus({ preventScroll: true }); // hiding it took the focus away
    }

    // Seen once the body does not overflow or is within 4 px of its end.
    function measure() {
      if (seen || !body.clientHeight) return;
      const below = () => body.scrollHeight - body.clientHeight - body.scrollTop;
      seen = below() <= 4;
      more.hidden = seen;
      if (seen) {
        sync();
        return;
      }
      const lines = Math.ceil(below() / 20); // counted with the bar in place
      more.textContent = `${lines} more ${lines === 1 ? 'line' : 'lines'}`;
    }
    body.addEventListener('scroll', measure, { passive: true });
    const sizes = new ResizeObserver(() => {
      measure();
      page();
    });

    me.count = () => {
      const { length } = waiting();
      count.textContent = length > 1 ? `${place() + 1} of ${length}` : '';
    };
    me.refill = () => turn(why);
    view = me;
    root.replaceChildren(ap);
    guard = setTimeout(() => ap.removeAttribute('data-guard'), 400);
    fill();
    measure();
    sizes.observe(body);
    sizes.observe(extra);
    me.count();

    drop = () => {
      view = null;
      detach.forEach((off) => off());
      [keep, swap, guard].forEach(clearTimeout);
      sizes.disconnect();
      watch.disconnect();
    };
  }

  next();
  return {
    update(value) {
      const same = JSON.stringify(texts) === JSON.stringify(value.reasons);
      list = value.items;
      texts = value.reasons;
      if (!view) return;
      if (!same) view.refill();
      // While an answer is on its way, its reply says what happened.
      if (place() >= 0) view.count();
      else if (!view.sending) elsewhere();
    },
    destroy() {
      drop();
      clearTimeout(after);
      root.replaceChildren();
    },
  };
}
