// The sets of pages: choosing one shows it until another is chosen, and the switch lets the app in front choose again.

import {
  page, panel, reading, ready as framed, row, switchRow,
} from '/s/extra/frame.js';
import { store } from '/s/phone/pair.js';
import { el } from '/s/shared/dom.js';
import { mark } from '/s/shared/symbols.js';

const styled = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/phone.css', onLoad: settle, onError: settle,
  }));
});
export const ready = Promise.all([framed, styled]);

const PAGES = 3; // how many pages of a profile are named

// The profile that was chosen by hand, and the one on the screen, as the deck decides it.
function chosen({ layout, state }) {
  const pin = store.get('deck.pin');
  const pinned = layout.profiles.find((p) => p.id === pin);
  const now = pinned
    || (layout.followApp && layout.profiles.find((p) => p.apps.includes(state?.front)))
    || layout.profiles[0];
  return { pinned, now };
}

// The names of a profile's pages: the first ones, and how many more there are.
function named(pages) {
  if (!pages.length) return null;
  const words = pages.slice(0, PAGES).flatMap((p, i) => [i ? ', ' : null, el('bdi', {}, p.name)]);
  if (pages.length > PAGES) words.push(` and ${pages.length - PAGES} more`);
  return words;
}

export function mount(box, tools) {
  const view = page(box, tools, { title: 'Profiles', second: 'sets of pages' });
  view.main.classList.add('own', 'fr-two');
  const list = reading('row');
  const front = reading('row');
  const only = el('p', { class: 'fine' }, 'Make another one on the computer.');
  const under = el('p', { class: 'fine' });
  const left = panel('Tap one to show it', list);
  const right = panel('Which one comes forward', front, under);
  right.classList.add('ph-front');
  view.main.append(left, right);

  let drawn; // the profiles the rows stand for
  let rows = [];
  let follow = null; // the switch, where the computer lets the app in front choose

  function draw({ layout }) {
    const key = JSON.stringify([layout.followApp, layout.profiles.map((p) => [p.id, p.name, p.pages.map((q) => q.name)])]);
    if (key === drawn) return;
    drawn = key;
    const held = box.contains(document.activeElement) ? document.activeElement.dataset.profile : undefined;

    rows = layout.profiles.map((profile) => {
      const node = row(el('bdi', {}, profile.name), {
        onTap: () => {
          tools.pin(profile.id);
          paint();
        },
      }, { small: named(profile.pages) });
      node.classList.add('ph-profile');
      node.dataset.profile = profile.id;
      return node;
    });
    list.box.replaceChildren(...rows);

    if (layout.followApp) {
      follow = switchRow('Follow the app in front', {
        change: (on) => {
          tools.pin(on ? null : chosen(tools.data()).now.id);
          paint();
          return !chosen(tools.data()).pinned;
        },
      });
      follow.dataset.profile = '';
    } else {
      follow = null;
    }
    front.box.replaceChildren(follow ?? el('div', { class: 'row' },
      el('span', { class: 'what' }, 'Follow the app in front'), el('em', {}, 'Off on the computer')));

    if (layout.profiles.length === 1) left.append(only);
    else only.remove();
    // The row that had the keyboard keeps it.
    if (held !== undefined) [...rows, follow].find((node) => node?.dataset.profile === held)?.focus();
  }

  function paint() {
    const data = tools.data();
    if (!data.layout) return;
    draw(data);
    const { pinned, now } = chosen(data);
    for (const node of rows) {
      const here = node.dataset.profile === now?.id;
      if (here === node.hasAttribute('aria-current')) continue;
      node.toggleAttribute('aria-current', false);
      node.querySelector('em')?.remove();
      if (!here) continue;
      node.setAttribute('aria-current', 'true');
      node.append(el('em', { class: 'fr-lit ph-now' }, mark('tick'), 'Now'));
    }
    let words = ['Turn it on in the editor, under Settings.'];
    if (follow) {
      follow.setAttribute('aria-checked', String(!pinned));
      words = pinned ? [el('bdi', {}, pinned.name), ' stays until you choose another one.']
        : ['Choosing a profile by hand turns this off.'];
    }
    // Written only when it says something else, so that it is not read out again.
    if (under.textContent !== words.map((w) => w.textContent ?? w).join('')) under.replaceChildren(...words);
  }

  paint();

  return {
    update() {
      view.update();
      paint();
    },
    destroy() {
      list.destroy();
      front.destroy();
      view.destroy();
    },
  };
}
