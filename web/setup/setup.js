// The page of the own certificate, one step at a time. It is served unencrypted: it shows no number of the certificate
// and takes no code. The person compares the numbers in the phone's settings with the ones on the computer.

import { el } from '/s/shared/dom.js';
import { watchForm } from '/s/shared/form.js';
import { mark } from '/s/shared/symbols.js';
import {
  button, note, page, reading, ready, say, steps,
} from '/s/extra/frame.js';

// An iPhone's menus, as the design has them. None was checked on a device: a hand check changes words here only.
const IPHONE = {
  allow: 'Allow',
  settings: 'Settings',
  downloaded: 'Profile Downloaded',
  install: 'Install',
  general: 'General',
  about: 'About',
  trusted: 'Certificate Trust Settings',
  manage: 'VPN & Device Management',
};

const iphone = /iPhone|iPad|iPod/.test(navigator.userAgent)
  || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);
const product = document.documentElement.dataset.name;

const PATH = iphone ? ['download', 'install', 'trust', 'compare', 'connect']
  : ['download', 'install', 'compare', 'connect'];
const NAMES = {
  download: 'Download', install: 'Install', trust: 'Trust', compare: 'Compare', connect: 'Connect',
};
const KEPT = 'deck.setup'; // the step, and the certificate it belongs to

// The person leaves for the phone's settings at every step, and the browser may load the page again.
let kept = {};
try { kept = JSON.parse(sessionStorage.getItem(KEPT)) ?? {}; } catch { /* nothing kept, or storage is blocked */ }

let step = [...PATH, 'differ'].includes(kept.step) ? kept.step : 'download';
let tag = kept.tag ?? '';
let file = kept.file ?? '';
let trusted = false; // the check has answered
let shut = false; // the computer has closed the page
let until = 0; // when it will

const keep = () => {
  try { sessionStorage.setItem(KEPT, JSON.stringify({ step, tag, file })); } catch { /* storage is blocked */ }
};

await ready;
watchForm();

const left = el('span', { class: 'ph-left' });
const closing = el('div', { class: 'status', hidden: true }, 'Closes in ', left);
// A tab that was opened for the page has nowhere to go back to.
const ui = page(document.body, { back: () => (history.length > 1 ? history.back() : close()) }, {
  title: 'Encrypted connection', turn: closing,
});
let part; // what is read

function countDown() {
  const seconds = Math.max(0, Math.ceil((until - Date.now()) / 1000));
  closing.hidden = shut || !until;
  left.textContent = `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
}

// A tap selects the words and copies them. execCommand, unlike the clipboard API, needs no HTTPS.
function words(text) {
  const code = el('code', {}, text);
  const copy = el('button', {
    class: 'fr-in',
    type: 'button',
    onClick: () => {
      getSelection().selectAllChildren(code);
      copy.textContent = document.execCommand('copy') ? 'Copied' : 'Press and hold the words';
    },
  }, 'Copy');
  return el('div', { class: 'ph-words' }, code, copy);
}

const numbered = (...lines) => steps(lines.map(([text, small], i) => ({ sign: String(i + 1), text, small })));
const para = (value) => el('p', {}, value);
const foot = (...buttons) => el('div', { class: 'ph-go' }, buttons);
const onward = (label, next, kind = 'fr-b') => button(kind, label, { onTap: () => go(next) });
const waiting = () => el('div', { class: 'fr-note fr-foot' }, el('i', { class: 'fr-dot ph-dot', 'data-tone': 'busy' }),
  el('span', {}, 'Come back here afterwards. This page notices by itself.'));

// The certificate's file, once its name is known.
const download = (kind, label) => el('a', {
  class: `btn ${kind}${file ? '' : ' fr-dim'}`, href: file ? `/${file}` : null,
}, el('span', {}, label));

// Each step: its heading, what is read, and what stands under it.
const VIEWS = {
  download: () => ['Download the certificate', [
    para(iphone ? `If Safari asks, choose ${IPHONE.allow}.`
      : "Chrome says the file can't be downloaded securely. Choose Keep: you check the file in step 3."),
    para('Meanwhile requests go to the computer.'),
    download('fr-b fr-prime ph-get', file ? ['Download ', el('span', { class: 'ph-file' }, file)] : 'Download certificate'),
  ], foot(onward('I have it', 'install'))],

  install: () => ["Install it in the phone's settings", [iphone
    ? numbered(
      [`Open ${IPHONE.settings} within 8 minutes.`],
      [`Tap ${IPHONE.downloaded}, then ${IPHONE.install}.`, 'Gone already? Download it again.'],
    )
    : numbered(
      [['Open Settings and search for these words.', words('CA certificate')]],
      ['Tap the result, then Install anyway.', 'Android warns about every certificate you add yourself.'],
      [`Enter your screen lock and choose ${file}.`],
    )],
  iphone ? foot(download('fr-b', 'Download again'), onward('I have installed it', 'trust')) : waiting()],

  trust: () => ['Trust it', [numbered(
    [`In ${IPHONE.settings}, open ${IPHONE.general}, ${IPHONE.about}.`],
    [`Open ${IPHONE.trusted}.`],
    [`Turn on the certificate marked ${tag}.`, 'An iPhone asks twice. Both are needed.'],
  )], waiting()],

  compare: () => ['Compare the numbers', [
    trusted && note('tick', 'This phone trusts the certificate.', { tone: 'ok' }),
    iphone
      ? numbered(
        [`In ${IPHONE.settings}, open ${IPHONE.general}, ${IPHONE.manage}.`],
        [`Open the certificate marked ${tag} and its details.`],
        ['Compare all 32 pairs with the ones on the computer.'],
      )
      : numbered(
        [['In Settings, search for these words.', words('Trusted credentials')]],
        [`Open User and tap the certificate marked ${tag}.`],
        ['Compare all 32 pairs with the ones on the computer.'],
      ),
    note('ask', `Only you can see whether they match. ${product} can't.`),
  ], foot(onward('They differ', 'differ', 'fr-b fr-red'), onward('All the same', 'connect'))],

  differ: () => ['Remove the certificate now', [
    para('Someone on this network may have changed it on its way to this phone. Nothing was switched.'),
    iphone
      ? numbered(
        [`In ${IPHONE.settings}, open ${IPHONE.general}, ${IPHONE.manage}.`],
        [`Open the certificate marked ${tag} and its details.`, 'Then try again on a network you trust.'],
      )
      : numbered(
        [['Open Settings and search for these words.', words('Trusted credentials')]],
        [`Open User and tap the certificate marked ${tag}.`],
        ['Tap Uninstall.', 'Then try again on a network you trust.'],
      ),
  ], foot(onward('I have removed it', 'download'))],

  // No code is typed here: it would travel over a page that is not encrypted.
  connect: () => ['Connect again', [
    para('Click All four rows are the same on the computer. It then shows a new code.'),
    para("Scan it with this phone's camera."),
  ]],
};

// A mark that says something by itself.
function sign(name, label, tone) {
  const drawing = mark(name);
  drawing.removeAttribute('aria-hidden');
  drawing.setAttribute('role', 'img');
  drawing.setAttribute('aria-label', label);
  drawing.classList.add(tone);
  return drawing;
}

// The way through, and where the person is on it.
function path() {
  const now = PATH.indexOf(step === 'differ' ? 'compare' : step);
  return el('ol', { class: 'fr-steps ph-path', 'aria-label': 'Steps' }, PATH.map((name, i) => {
    const label = el('span', {}, NAMES[name]);
    if (i < now) return el('li', {}, sign('tick', 'Done', 'fr-ok'), label);
    if (i > now) return el('li', { class: 'ph-later' }, el('i', {}, String(i + 1)), label);
    return el('li', { class: 'ph-current', 'aria-current': 'step' },
      step === 'differ' ? sign('cross', 'Differs', 'fr-bad') : el('i', {}, String(i + 1)), label,
      el('span', { class: 'ph-here' }, 'Now'));
  }));
}

function render() {
  part?.destroy();
  part = null;
  countDown();
  // The last step needs nothing more of this page, so it stays when the page closes.
  if (shut && step !== 'connect') {
    ui.main.className = 'fr-main fr-one';
    ui.main.replaceChildren(el('div', { class: 'sheet' }, say({
      title: 'This page has closed',
      text: 'It stays open for 15 minutes. Click Open the page again on the computer. '
        + 'The certificate on this phone stays.',
    }), button('fr-b fr-prime ph-again', 'Try again', { onTap: again })));
    return;
  }
  const [title, body, under] = VIEWS[step]();
  part = reading('step', {}, ...body.filter(Boolean));
  ui.main.className = 'fr-main ph-trust';
  ui.main.replaceChildren(el('div', { class: 'sheet' }, path()),
    el('div', { class: 'sheet ph-do' }, el('h1', { tabindex: '-1' }, title), part.node, under));
}

// To another step: what is under a finger is another button, so the page is deaf for a moment.
function go(next) {
  step = next;
  if (step === 'download') trusted = false;
  keep();
  render();
  ui.hush();
  ui.main.querySelector('.ph-do > h1')?.focus();
}

const get = (url) => fetch(url, { cache: 'no-store', signal: AbortSignal.timeout(4000) });

// Until it has answered, /about also says which system is reading the page.
const system = iphone ? 'iphone' : /Android/.test(navigator.userAgent) && 'android';
let aboutURL = system ? `/about?system=${system}` : '/about';
let check; // the newest address, which answers only once this phone trusts the certificate
let misses = 0; // failures of /about in a row
let timer;
let busy = false;

// Takes over the answer of /about.
function show(about) {
  check = about.check;
  if (typeof about.left === 'number') until = Date.now() + about.left * 1000;
  const changed = about.tag !== tag || about.file !== file;
  const was = shut;
  shut = false;
  if (changed) {
    // Another certificate: nothing that was done with the last one counts.
    if (tag) {
      step = 'download';
      trusted = false;
    }
    ({ tag, file } = about);
    keep();
  }
  if (changed || was) render();
  else countDown();
}

function closed() {
  if (shut) return;
  shut = true;
  if (step === 'connect') countDown();
  else render();
}

// One round: /about first, then the newest check address.
async function poll() {
  clearTimeout(timer);
  if (busy || document.hidden) return;
  busy = true;
  try {
    const about = await get(aboutURL);
    if (about.status === 404) {
      closed();
    } else {
      if (!about.ok) throw new Error('about');
      show(await about.json());
      aboutURL = '/about';
      misses = 0;
    }
  } catch {
    misses += 1;
  }
  // Also where it has answered before: a person who comes to "Install" or "Trust" is taken on from there.
  if (!shut && check && (!trusted || step === 'install' || step === 'trust')) {
    try {
      if ((await get(check)).ok) {
        trusted = true;
        // From the phone's settings the page goes on by itself. It never goes past the comparing.
        if (step === 'install' || step === 'trust') go('compare');
        else if (step === 'compare') render();
      }
    } catch { /* not trusted yet, or no answer */ }
  }
  if (misses >= 2) closed();
  busy = false;
  if (!shut) timer = setTimeout(poll, 2000);
}

function again() {
  misses = 0;
  poll();
}

render();
setInterval(countDown, 1000);
document.addEventListener('visibilitychange', poll);
poll();
