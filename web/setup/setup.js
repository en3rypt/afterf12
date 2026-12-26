// Setup page of the own-certificate mode: shows the list that fits, fills in
// the certificate's file and tag, and waits until this phone trusts it.

const isIOS = /iPhone|iPad|iPod/.test(navigator.userAgent)
  || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

document.getElementById('android').hidden = isIOS;
document.getElementById('iphone').hidden = !isIOS;

const statusLine = document.querySelector('[role="status"]');

const get = (url) => fetch(url, { cache: 'no-store', signal: AbortSignal.timeout(4000) });

let check; // the newest address, which answers only once this phone trusts it
let shown; // the file name on the page
let misses = 0; // failures of /about in a row
let timer;
let busy = false;
let done = false;

function fill(selector, text) {
  for (const node of document.querySelectorAll(selector)) node.textContent = text;
}

// Takes over the answer of /about.
function show({ tag, file, check: newest }) {
  check = newest;
  if (file === shown) return;
  shown = file;
  fill('.file', file);
  fill('.tag', tag);
  for (const link of document.querySelectorAll('.download')) link.href = `/${file}`;
}

function finish(text) {
  done = true;
  statusLine.textContent = text;
}

const ended = () => finish('This setup has ended. Start it again on your Mac.');

// One round: /about first, then the newest check address.
async function poll() {
  clearTimeout(timer);
  if (busy || done || document.hidden) return;
  busy = true;
  try {
    const about = await get('/about');
    if (about.status === 404) {
      ended();
    } else {
      if (!about.ok) throw new Error('about');
      show(await about.json());
      misses = 0;
    }
  } catch {
    misses += 1;
  }
  if (!done && check) {
    try {
      if ((await get(check)).ok) finish('This phone trusts the certificate. Continue on your Mac.');
    } catch { /* not trusted yet, or no answer */ }
  }
  if (!done && misses >= 2) ended();
  busy = false;
  if (!done) timer = setTimeout(poll, 2000);
}

document.addEventListener('visibilitychange', poll);
poll();
