// Setup page of the own-certificate mode: shows the list that fits, fills in
// the certificate's file and tag, copies the words to search for, and waits
// until this phone trusts the certificate.

const isIOS = /iPhone|iPad|iPod/.test(navigator.userAgent)
  || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

document.getElementById('android').hidden = isIOS;
document.getElementById('iphone').hidden = !isIOS;

// A tap selects the words and copies them. execCommand, unlike the clipboard
// API, needs no HTTPS.
for (const button of document.querySelectorAll('.words button')) {
  button.hidden = false;
  button.addEventListener('click', () => {
    getSelection().selectAllChildren(button.previousElementSibling);
    button.textContent = document.execCommand('copy') ? 'Copied' : 'Press and hold the words';
  });
}

const statusLine = document.querySelector('[role="status"]');

const get = (url) => fetch(url, { cache: 'no-store', signal: AbortSignal.timeout(4000) });

// Until it has answered, /about also says which system is reading the page.
const system = isIOS ? 'iphone' : /Android/.test(navigator.userAgent) && 'android';
let aboutURL = system ? `/about?system=${system}` : '/about';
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
    const about = await get(aboutURL);
    if (about.status === 404) {
      ended();
    } else {
      if (!about.ok) throw new Error('about');
      show(await about.json());
      aboutURL = '/about';
      misses = 0;
    }
  } catch {
    misses += 1;
  }
  if (!done && check) {
    try {
      if ((await get(check)).ok) finish('This phone trusts the certificate. Now compare the numbers.');
    } catch { /* not trusted yet, or no answer */ }
  }
  if (!done && misses >= 2) ended();
  busy = false;
  if (!done) timer = setTimeout(poll, 2000);
}

document.addEventListener('visibilitychange', poll);
poll();
