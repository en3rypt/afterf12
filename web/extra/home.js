// Add to the home screen: the steps in this browser, and what is good to know before them.
//
// On an iPhone the saved icon has its own storage, so the address carries the pairing while this page is open, and not
// a moment longer.

import {
  note, page, panel, reading, ready as framed, say, steps,
} from '/s/extra/frame.js';
import { INSTALLED, isIOS, SECURE } from '/s/phone/pair.js';
import { el } from '/s/shared/dom.js';
import { b64uEncode } from '/s/shared/sign.js';

const styled = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/notify.css', onLoad: settle, onError: settle,
  }));
});
export const ready = Promise.all([framed, styled]);

let installed = false; // the browser has said that the deck is on the home screen
let tellPage = () => {};
addEventListener('appinstalled', () => {
  installed = true;
  tellPage();
});

// The browser is named only where it is Chrome or Safari.
function browser() {
  const ua = navigator.userAgent;
  if (isIOS) {
    if (/CriOS\//.test(ua)) return 'Chrome';
    return /Version\/[\d.]+ .*Safari\//.test(ua) && !/FxiOS|EdgiOS|OPiOS/.test(ua) ? 'Safari' : 'your browser';
  }
  // Others that are built on Chrome add a word of their own.
  return /\(KHTML, like Gecko\) Chrome\/[\d.]+( Mobile)? Safari\/[\d.]+$/.test(ua) ? 'Chrome' : 'your browser';
}

const OLDER = 'An older Chrome says Add to home screen.';
const OPENED = 'Opened from there, the deck fills the screen and can notify you while the phone is locked.';

// The steps, and what is good to know, for the state of this phone.
function texts(state, name) {
  const p = (...words) => el('p', {}, words);
  const small = name === 'Chrome' && OLDER;
  const menu = { sign: 'dots', text: name === 'Chrome' ? 'Open the Chrome menu.' : 'Open your browser menu.' };
  if (state === 'installed') return { list: null, know: [p(OPENED)] };
  if (state === 'iphone') {
    return {
      list: [{ sign: 'share', text: `Tap Share in ${name}.` },
        { sign: 'home', text: 'Tap Add to Home Screen.', small: 'Keep this page open until then.' }],
      know: [note('warn', "This page's address opens your deck. Send it to nobody."),
        p("The icon keeps this phone's pairing."), p(OPENED)],
    };
  }
  if (state === 'android-wifi') {
    return {
      list: [menu, { sign: 'home', text: 'Tap Create shortcut.', small }],
      know: [p(`It opens the deck in ${name}.`),
        p('A real app needs a private connection: on the computer, Phones.')],
    };
  }
  // The app is tied to the address it was made from: a number may change.
  const number = /^[\d.]+$|:/.test(location.hostname);
  return {
    list: [menu, { sign: 'home', text: 'Tap Install.', small }],
    know: [
      // Said of Chrome alone: what another browser sends, and to whom, isn't known.
      name === 'Chrome' && p('Chrome sends Google the deck\'s name, its icon and this address to build the app. Nothing of '
        + 'your work.'),
      p('No Install? Tap Create shortcut.'),
      number && p('The app belongs to ', el('bdi', {}, location.hostname),
        '. With another address, pair and add it again.'),
    ].filter(Boolean),
  };
}

export function mount(box, tools) {
  const name = browser();
  const view = page(box, tools, {
    title: 'Add to the home screen', second: `${name[0].toUpperCase()}${name.slice(1)}`,
  });
  view.main.classList.add('fr-two');
  const address = () => location.pathname + location.search;
  let parts = [];

  function paint() {
    let state = 'iphone';
    if (installed || INSTALLED) state = 'installed';
    else if (!isIOS) state = SECURE ? 'android' : 'android-wifi';
    const { list, know } = texts(state, name);
    const first = reading('step', {}, list ? steps(list) : say({
      icon: 'tick', tone: 'ok', title: 'The deck is on your home screen', text: 'Open it from there from now on.',
    }));
    first.box.querySelector('ol')?.classList.add('ph-icons');
    const second = reading('note', {}, know);
    for (const part of parts) part.destroy();
    parts = [first, second];
    const right = panel('Good to know', second);
    right.classList.add('ph-know');
    view.main.replaceChildren(
      el('div', { class: 'sheet' }, list && el('h1', {}, 'Two taps in your browser'), first.node),
      right,
    );
    // The icon that an iPhone saves has its own storage, so it takes the pairing along, once the warning stands.
    if (state === 'iphone') {
      const { id, key } = tools.device;
      history.replaceState(history.state, '', `${address()}#d=${id}.${b64uEncode(key)}`);
    }
  }

  paint();
  tellPage = paint;

  return {
    update: () => view.update(),
    // However the page closes, the pairing leaves the address.
    destroy() {
      tellPage = () => {};
      if (location.hash) history.replaceState(history.state, '', address());
      for (const part of parts) part.destroy();
      view.destroy();
    },
  };
}
