// The Help page: the person says what they see, the program says what it checked,
// the cause and one step. The checks are rules, in checks(), which touches no
// page. What is called "The cause" is only what the program knows; the rest is
// "Most likely".

import { el } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { cannot, menu } from './parts.js';
import { openAt } from './open.js';
import { TYPES } from './kinds.js';
import { UNUSABLE } from './own.js';
import { CAUSES, causeTitle } from './tailscale.js';

export const QUESTIONS = [
  ['connect', 'The phone can\'t connect', 'It shows nothing, or “Can\'t reach”'],
  ['key', 'A key does nothing', 'It is pressed and nothing happens'],
  ['request', 'A request doesn\'t arrive', 'The agent asks only at the computer'],
  ['notify', 'No notification arrives', 'While the phone is locked'],
  ['old', 'The phone shows an old deck', 'Changes here don\'t appear there'],
];
export const PARTS = QUESTIONS.map(([id]) => id);

const EVERY = 5000; // between two readings, while the page is visible
const LATELY = 10 * 60 * 1000; // what a phone did this long ago still counts
const BLOCKED_FOR = 60 * 1000; // how long a phone stays blocked
const PRESSES = 3; // lines of presses, at most
const AGENTS = { claude: 'Claude Code', codex: 'Codex' };
const COUNTS = ['no', 'one', 'two', 'three', 'four', 'five', 'six'];

// The phone's own words, as it shows them.
const EXPIRED = 'This code has expired. Click New code on the computer and scan again.';
const ANSWERS = [
  ['Not allowed on this phone', 'Phones'],
  ['App not found', 'the key'],
  ['Not allowed on this Mac', 'Settings'],
  ['Needs an encrypted connection', 'Phones'],
  ['Claude Code not found', 'Agents'],
];

// --- Words ---

const clock = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' });
const day = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long' });
const relative = new Intl.RelativeTimeFormat('en', { numeric: 'always' });

// A time today, else the day with it, so that "at" can stand before either.
function timeOf(at, now) {
  const then = new Date(at);
  return then.toDateString() === new Date(now).toDateString()
    ? clock.format(then) : `${clock.format(then)} on ${day.format(then)}`;
}

function ago(at, now) {
  const s = Math.max(0, Math.floor((now - at) / 1000));
  const [size, unit] = s >= 3600 ? [3600, 'hour'] : s >= 60 ? [60, 'minute'] : [1, 'second'];
  return relative.format(-Math.floor(s / size), unit);
}

const listed = (names) => (names.length < 2 ? names.join('')
  : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`);

// --- What the checks are built from ---

const passed = (title, small) => ({ ok: true, title, small });
const failed = (title, small) => ({ ok: false, title, small });
const skipped = (title, small = 'Not checked.', label = 'Not checked') => ({
  ok: null, title, small, label,
});

// A cause. sure: the program knows it. go is the button, after what stands beside it.
const cause = (sure, title, text, step, go, after = '') => ({
  sure, title, text, step, go, after,
});
const checkAgain = { label: 'Check again', kind: 'check' };
const open = (label, page, what = {}) => ({
  label, kind: 'open', page, what,
});
const toHash = (label, hash) => ({ label, kind: 'hash', hash });
const ask = (label, question) => ({ label, kind: 'question', question });
const newCode = () => open('Show a new code', 'phones', { code: true });
const openPhones = (what) => open('Open Phones', 'phones', what);
const openAgents = (source) => open('Open Agents', 'agents', source ? { agent: source } : {});

// What the pages of this program read, under short names.
function facts(data) {
  const devices = data.devices ?? null;
  const all = data.help.phones ?? [];
  const named = (id) => devices?.find((device) => device.id === id)?.name;
  const nameOf = (id) => named(id) ?? 'a phone';
  const startOf = (id) => named(id) ?? 'A phone'; // where a sentence begins with it
  const online = all.filter((phone) => phone.online);
  return {
    now: data.help.now, devices, all, online, nameOf, startOf, product: data.product,
  };
}

const keyNames = (config) => new Map(config.profiles.flatMap((p) => p.pages).flatMap((p) => p.keys)
  .map((key) => [key.id, key.label || TYPES[key.action.type]?.[0] || 'A key']));
const profileName = (config, id) => config.profiles.find((p) => p.id === id)?.name ?? '';

const deckPhone = (online) => (online
  ? { type: 'deck', caption: 'The phone shows the deck.' }
  : { type: 'dark', caption: 'A locked phone, or one that shows another app, shows nothing of the deck.' });

// --- The phone can't connect ---

function connect(data) {
  const {
    now, devices, online, nameOf, startOf, product,
  } = facts(data);
  const { network, page, arrivals } = data.help;
  const secured = data.private;
  const own = data.own;
  const lines = [];

  lines.push(network.ok
    ? passed('This computer is on a network', `At ${network.address}.`)
    : failed('This computer is on no network', 'A phone reaches it over Wi-Fi or a cable network.'));

  const tailscaleBroken = secured?.state === 'broken';
  const switching = secured?.state === 'working';
  const certificate = !secured?.on && ['moved', 'ended', 'broken'].includes(own?.state) ? own.state : '';
  if (!network.ok) lines.push(skipped('The page for phones answers'));
  else if (page.ok) lines.push(passed('The page for phones answers', 'Tried from this computer just now.'));
  else if (page.cause === 'closed') lines.push(skipped('The page for phones answers', `${page.message}.`));
  else if (page.message) lines.push(failed('The page for phones doesn\'t answer', `${page.message}.`));
  else lines.push(skipped('The page for phones answers'));

  // What phones did lately. A phone that has paired since makes it of no account.
  const paired = arrivals.find((a) => a.what === 'paired');
  const lately = (what, ms = LATELY) => arrivals.find((a) => a.what === what && now - a.at <= ms
    && (!paired || a.at > paired.at));
  const blocked = lately('blocked', BLOCKED_FOR);
  const used = lately('used');
  const expired = lately('expired');
  const unknown = lately('unknown');
  const removed = lately('removed');
  let skewed = lately('clock');
  // A phone that is connected has its clock right by now.
  if (skewed && online.some((phone) => phone.device === skewed.device)) skewed = undefined;
  const refused = blocked ?? used ?? expired ?? unknown ?? removed ?? skewed;

  const seen = arrivals.find((a) => now - a.at <= LATELY);
  const left = (data.help.phones ?? []).filter((phone) => phone.left && now - phone.left <= LATELY)
    .sort((a, b) => b.left - a.left)[0];
  const reached = Boolean(seen || online.length || left);
  if (!network.ok || page.cause === 'port') lines.push(skipped('A phone reached this computer'));
  else if (seen) {
    lines.push(passed('A phone reached this computer',
      seen.device ? `${startOf(seen.device)}, ${ago(seen.at, now)}.` : `${ago(seen.at, now)}.`));
  } else if (online.length) {
    lines.push(passed('A phone reached this computer',
      `${listed(online.map((phone, i) => (i ? nameOf : startOf)(phone.device)))} ${online.length > 1 ? 'are' : 'is'} connected.`));
  } else if (left) {
    lines.push(passed('A phone reached this computer', `${startOf(left.device)}, ${ago(left.left, now)}.`));
  } else lines.push(failed('No phone has reached this computer', 'Not in the last 10 minutes.'));

  const at = (a) => timeOf(a.at, now);
  if (refused === blocked && blocked) {
    lines.push(failed('A phone is blocked', 'It tried too often. It can try again in a minute.'));
  } else if (refused === used && used) {
    const first = arrivals.find((a) => a.what === 'paired' && a.made === used.made);
    lines.push(failed('The code was already used', first
      ? `By ${nameOf(first.device)} at ${at(first)}. A code works for one phone.`
      : 'A code works for one phone.'));
  } else if (refused === expired && expired) {
    // Sooner than its two minutes, another code took its place or it was closed.
    const early = expired.made && expired.at - expired.made < 120000;
    const tried = expired.made ? `Made at ${timeOf(expired.made, now)}, tried at ${at(expired)}.` : `Tried at ${at(expired)}.`;
    lines.push(early
      ? failed('The code no longer worked', `${tried} A newer code took its place, or it was closed.`)
      : failed('The code had run out', `${tried} A code works for two minutes, a typed one for five.`));
  } else if (refused === unknown && unknown) {
    lines.push(failed('The code wasn\'t known', `Tried at ${at(unknown)}. Codes are gone when ${product} is started again.`));
  } else if (refused === removed && removed) {
    lines.push(failed('The phone isn\'t paired any more', `Tried at ${at(removed)}. It was removed under Phones.`));
  } else if (refused === skewed && skewed) {
    lines.push(failed('The phone\'s clock is off', `${startOf(skewed.device)}, tried at ${at(skewed)}.`));
  } else if (!network.ok || page.cause === 'port' || !reached) {
    lines.push(skipped('The code', 'Not checked, because no phone got that far.'));
  } else if (paired && now - paired.at <= LATELY) {
    lines.push(passed('The code', `Used once, by ${nameOf(paired.device)}.`));
  } else lines.push(skipped('The code', 'Not checked, because no phone has tried one lately.'));

  const host = (secured?.on && secured.address ? secured.address.replace(/^https:\/\//, '') : network.address)
    .replace(/:\d+$/, '');
  const browser = {
    type: 'says',
    big: 'This site can\'t be reached',
    small: host && `${host} took too long to respond`,
    caption: `A phone that never reached this computer shows its browser's own message, not a page of ${product}.`,
  };
  const says = (big, more = '') => ({ type: 'says', big, caption: `What the phone shows.${more}` });
  const noCamera = {
    text: 'No camera on the phone?',
    link: { ...openPhones({ code: true, typed: true }), label: 'Type a code instead' },
  };
  const base = {
    intro: `${product} checked ${COUNTS[lines.length]} things, in the order they usually go wrong.`,
    lines,
    phone: browser,
  };
  const found = (one, phone = browser, more = []) => ({
    ...base, cause: one, phone, more,
  });

  if (!network.ok) {
    return found(cause(true, 'This computer is on no network',
      'A phone reaches it over Wi-Fi or a cable network.', 'Join one, then check again.', checkAgain));
  }
  if (page.cause === 'port') {
    return found(cause(true, page.message, 'Another program on this computer uses the port that phones connect to.',
      'Quit that program, then check again.', checkAgain));
  }
  if (tailscaleBroken) {
    const known = CAUSES[secured.cause]?.text;
    const text = typeof known === 'string' && known.endsWith('.') ? known : 'Phones can\'t connect. The Wi-Fi port stays closed.';
    return found(cause(true, causeTitle(secured.cause, product), text,
      'Open Phones and follow what it says there.', toHash('Open Phones', 'phones/tailscale')));
  }
  if (switching) {
    return found(cause(true, 'The connection is being switched', 'Switching the connection. This can take a minute.',
      'Wait, then check again.', checkAgain));
  }
  if (certificate) {
    const titles = {
      moved: 'Phones can\'t connect on this network',
      ended: 'The certificate has ended',
      broken: 'The certificate file can\'t be read',
    };
    return found(cause(true, titles[certificate], UNUSABLE[certificate],
      'Open Phones to see the ways on.', toHash('Open Phones', 'phones/certificate')));
  }
  if (!page.ok && page.message && page.cause !== 'closed') {
    return found(cause(true, page.message, 'The page for phones was tried from this computer just now.',
      `Quit ${product}, open it again, then check again.`, checkAgain));
  }
  if (blocked) {
    return found(cause(true, 'A phone is blocked', 'It tried too often. It can try again in a minute.',
      'Wait a minute, then show a new code and scan it.', checkAgain), { type: 'dark', caption: 'The phone was refused.' });
  }
  if (used) {
    const first = arrivals.find((a) => a.what === 'paired' && a.made === used.made);
    const who = first ? `${startOf(first.device)} paired with this code at ${at(first)}. ` : '';
    return found(cause(true, 'The code was already used', `${who}A second phone needs a code of its own.`,
      'Show a new code for the second phone.', newCode(), 'It opens in Phones.'),
    says(EXPIRED, ' It says the same when a code is too old.'), [noCamera]);
  }
  if (expired) {
    const early = expired.made && expired.at - expired.made < 120000;
    return found(cause(true, early ? 'The code was no longer valid' : 'The code ran out',
      early ? 'The phone found this computer. A newer code had taken its place, or it was closed.'
        : 'The phone found this computer. The code it brought was too old, so pairing was refused.',
      'Show a new code and scan it at once.', newCode(), 'It opens in Phones.'), says(EXPIRED), [noCamera]);
  }
  if (unknown) {
    return found(cause(true, 'The code wasn\'t accepted',
      `The phone brought a code that this computer doesn't know. Codes are gone when ${product} is started again.`,
      'Show a new code and scan it at once.', newCode(), 'It opens in Phones.'), says(EXPIRED), [noCamera]);
  }
  if (removed) {
    return found(cause(true, 'The phone was removed', 'A phone that isn\'t paired any more tried to connect.',
      'Show a new code and scan it.', newCode(), 'It opens in Phones.'),
    says(`Open ${product} on your computer and choose Connect a phone.`));
  }
  if (skewed) {
    return found(cause(true, 'The phone\'s clock is off',
      `${startOf(skewed.device)} was refused, because its time doesn't match the computer's.`,
      'On the phone, set the date and time automatically.', checkAgain), { type: 'dark', caption: 'The phone was refused.' });
  }
  const again = data.had || Boolean(paired && arrivals.some((a) => a.at < paired.at
    && ['expired', 'used', 'unknown', 'removed', 'clock'].includes(a.what)));
  if (online.length) {
    const names = listed(online.map((phone, i) => (i ? nameOf : startOf)(phone.device)));
    return {
      ...base,
      works: {
        title: again ? 'It works again' : 'Nothing wrong was found',
        text: `${names} ${online.length > 1 ? 'are connected and show' : 'is connected and shows'} your deck.`,
        go: openPhones(),
        done: true,
      },
      phone: deckPhone(true),
      more: [],
    };
  }
  if (page.cause === 'closed') {
    return found(cause(true, 'The page for phones isn\'t open yet', 'It opens when a code is shown.',
      'Show a new code and scan it.', newCode(), 'It opens in Phones.'), browser, []);
  }
  if (left) {
    const name = startOf(left.device);
    return found(cause(false, 'The deck isn\'t open on the phone', `${name} was connected until ${timeOf(left.left, now)}.`,
      'Open the deck on the phone again.', checkAgain), deckPhone(false));
  }
  if (seen) {
    return found(cause(false, devices?.length ? 'The phone reached this computer but isn\'t connected' : 'The phone isn\'t paired yet',
      'A phone reached this computer in the last 10 minutes, and none is connected.',
      devices?.length ? 'On the phone, open the deck again. If it asks for a code, show a new one.'
        : 'Show a new code and scan it.', newCode(), 'It opens in Phones.'),
    deckPhone(false), []);
  }
  if (secured?.on) {
    return found(cause(false, 'Tailscale is off on the phone',
      'With Tailscale on this computer, the phone needs Tailscale turned on and signed in to the same account.',
      'On the phone, turn on Tailscale.', checkAgain, 'Then open the deck again.'));
  }
  return found(cause(false, 'The phone is on another network',
    'A phone on mobile data, on a guest Wi-Fi or on another Wi-Fi can\'t see this computer.',
    'On the phone, open the Wi-Fi settings and join the Wi-Fi this computer is on.', checkAgain,
    'Then show a new code and scan it.'), browser, [{
    text: 'If the phone is on the same Wi-Fi already: this computer\'s firewall may refuse it.',
    reveal: {
      label: 'How to allow it',
      text: `In the computer's firewall settings, allow ${product} to accept incoming connections. `
        + 'The first time, macOS asks whether to accept them. Choose Allow.',
    },
  }]);
}

// --- A key does nothing ---

// The failures that the phone calls "At the computer", as phone/deck.js knows them.
const CURE = /^(A password field is active|The Mac is locked|A key is held on the Mac|Not allowed on this Mac|Only in )/;

const worked = (press) => press.result === 'ok' || press.result === 'running';

// What one press came to.
function outcome(press) {
  switch (press.result) {
    case 'ok': return 'Done.';
    case 'running': return 'Started.';
    case 'hold': return 'Not run: this key needs a hold.';
    case 'off': return 'Not run: this key is switched off.';
    case 'draft': return 'Not run: this key isn\'t finished.';
    case 'denied': return 'Not run: this phone may not use it.';
    case 'plain': return 'Not run: it needs an encrypted connection.';
    default: return press.message ? `${press.message}.` : 'It didn\'t work.';
  }
}

function keyCause(press, name, phone, first) {
  const openKey = open('Open the key', 'deck', { key: press.key });
  switch (press.result) {
    case 'hold':
      return cause(true, `${name} needs a hold`,
        'A key that runs a command usually asks for a hold, so that a touch by mistake starts nothing. '
        + 'The phone says “Let go too early” on the key.',
        'Hold the key for 0.6 seconds, until its strip is full.', openKey, 'to let a tap run it.');
    case 'off':
      return cause(true, `${name} is switched off`, 'A switched-off key does nothing until you turn it on.',
        'Open the key and turn it on.', openKey);
    case 'draft':
      return cause(true, `${name} isn't finished`, 'It lacks something it needs, so it can\'t be used.',
        'Open the key and fill in what is missing.', openKey);
    case 'denied':
      return cause(true, `${first} may not use ${name}`, 'Each phone has its own rights.',
        `Under Phones, change what ${phone} may do.`, openPhones({ phone: press.device }));
    case 'plain':
      return cause(true, `${name} needs an encrypted connection`, 'Some keys work only over a private connection.',
        'Make the connection private under Phones.', openPhones());
    default:
      if (press.message === 'App not found') {
        return cause(true, `${name} opens an app that isn't found`, 'The app isn\'t on this computer any more.',
          'Open the key and choose the app again.', openKey);
      }
      return cause(true, press.message || `${name} didn't work`, `${name}, pressed on ${phone}.`,
        'Open the key and look at what it does.', openKey);
  }
}

function key(data) {
  const {
    now, nameOf, startOf, product,
  } = facts(data);
  const { presses } = data.help;
  const names = keyNames(data.config);
  const known = (press) => names.has(press.key);
  const nameFor = (press) => names.get(press.key) ?? 'A key that is no longer there';
  // The newest press that failed and whose key has not worked since.
  const bad = presses.findIndex((press, i) => !worked(press)
    && !presses.slice(0, i).some((later) => later.key === press.key && worked(later)));
  const shown = presses.slice(0, PRESSES);
  if (bad >= PRESSES) shown[PRESSES - 1] = presses[bad];
  const lines = shown.map((press) => {
    const title = `${nameFor(press)}, ${press.held ? 'held' : 'tapped'} on ${nameOf(press.device)}`;
    return (worked(press) ? passed : failed)(title, `${timeOf(press.at, now)}. ${outcome(press)}`);
  });
  if (!lines.length) {
    lines.push(skipped('No press has reached this computer', `Not in the last hour, or since ${product} was started.`));
  }
  const more = [{ text: 'A key that needs a hold says “Let go too early” when it is tapped. That press isn\'t in this list.' }];
  if (presses.length) {
    more.push({ text: 'The press is not in the list? Then it never arrived.', link: ask('The phone can\'t connect', 'connect') });
  }
  const base = {
    intro: `${product} looked at the last presses that reached this computer.`,
    lines,
    more,
    answers: true,
  };

  if (!presses.length) {
    const one = data.devices?.length === 0
      ? cause(true, 'No phone is paired', 'There is no phone to press a key on.',
        'Show a new code and scan it.', newCode(), 'It opens in Phones.')
      : cause(false, 'The phone can\'t connect', 'No press has reached this computer in the last hour.',
        'Check that the phone can connect, then press the key again.', ask('The phone can\'t connect', 'connect'));
    return { ...base, cause: one, phone: deckPhone(facts(data).online.length > 0) };
  }
  const press = presses[bad];
  if (!press) {
    return {
      ...base,
      works: {
        title: data.had ? 'It works again' : 'Nothing wrong was found',
        text: 'The last presses were carried out.',
      },
      phone: deckPhone(true),
    };
  }
  let found = keyCause(press, nameFor(press), nameOf(press.device), startOf(press.device));
  if (!known(press) && found.go.page === 'deck') {
    found = { ...found, step: 'Open the deck and look at what is there now.', go: open('Open the deck', 'deck') };
  }
  return { ...base, cause: found, phone: pressedKey(press, names.get(press.key)) };
}

// What the key on the phone said of a press that was not run.
function pressedKey({ result, message }, name) {
  const early = result === 'hold';
  return {
    type: 'key',
    name: name ?? '',
    word: early ? 'Let go too early' : CURE.test(message) ? 'At the computer' : 'Failed',
    caption: early ? 'The key says this for 1 second, under its name.'
      : 'The key says this for a minute, under its name. A tap on it shows why.',
  };
}

// --- A request doesn't arrive ---

function request(data) {
  const {
    now, devices, online, nameOf, startOf, product,
  } = facts(data);
  const last = data.help.asked[0];
  const { claude, codex, config } = data;
  const connected = Object.keys(AGENTS).filter((id) => (id === 'claude' ? claude : codex)?.installed);
  const known = claude && codex;
  const approvers = devices?.filter((device) => device.may.includes('approve')) ?? [];
  const lines = [];
  const source = last?.source ?? connected[0] ?? 'claude';
  const agentName = AGENTS[source] ?? 'The agent';
  // Only Codex can be told not to ask the phone.
  const off = source === 'codex' && !config.settings.codex.ask;
  const unheard = connected.length === 1 && connected[0] === 'codex' && codex.seen === false;
  const usable = connected.length > 0;

  if (usable) lines.push(passed('An agent is connected', `${listed(connected.map((id) => AGENTS[id]))}.`));
  else if (known) lines.push(failed('No agent is connected', 'Connect Claude Code or Codex under Agents.'));
  else lines.push(skipped('An agent is connected', 'Not known.'));

  if (!usable) lines.push(skipped(`It asks through ${product}`));
  else if (off) lines.push(failed(`It doesn't ask through ${product}`, 'Asking the phone is switched off.'));
  else if (unheard) lines.push(failed('Codex hasn\'t called yet', 'It has to trust the entries first.'));
  else lines.push(passed(`It asks through ${product}`, '“Report sessions and ask the phone” is on.'));

  if (devices === null) lines.push(skipped('A phone may answer', 'Not known.'));
  else if (approvers.length) {
    lines.push(passed('A phone may answer',
      `${listed(approvers.map((d) => d.name))} ${approvers.length > 1 ? 'have' : 'has'} the right to answer requests.`));
  } else lines.push(failed('No phone may answer', 'No paired phone has the right to answer requests.'));

  const isOpen = online.filter((phone) => approvers.some((d) => d.id === phone.device));
  const closedAll = last ? last.phones === 0 && last.ended !== 'phone' : devices !== null && approvers.length > 0 && !isOpen.length;
  const gone = data.help.phones.filter((phone) => approvers.some((d) => d.id === phone.device) && phone.left
    && (!last || phone.left <= last.at)).sort((a, b) => b.left - a.left)[0];
  if (closedAll) {
    let text = last ? `The request came at ${timeOf(last.at, now)}, with no phone open.` : 'None has the deck open now.';
    if (last && gone) {
      text = `${startOf(gone.device)} closed the deck at ${timeOf(gone.left, now)}. The request came at ${timeOf(last.at, now)}.`;
    }
    lines.push(failed(last ? 'No phone was open' : 'No phone is open now', text));
  } else if (last) {
    lines.push(passed('A phone was open', last.phones
      ? `${last.phones} ${last.phones === 1 ? 'phone' : 'phones'} could answer when the request came at ${timeOf(last.at, now)}.`
      : 'It was opened while the request waited.'));
  } else if (isOpen.length) {
    lines.push(passed('A phone is open now', `${listed(isOpen.map((p, i) => (i ? nameOf : startOf)(p.device)))} ${isOpen.length > 1 ? 'are' : 'is'} connected.`));
  } else lines.push(skipped('A phone was open', 'Not checked.'));

  // What became of the last request.
  const who = last?.device ? nameOf(last.device) : 'a phone';
  let happened = `None has come since ${product} was started, or in the last hour.`;
  if (last) {
    if (last.way === 'off') happened = 'It didn\'t wait. Asking the phone is switched off.';
    else if (last.way === 'computer') {
      happened = last.phones
        ? 'It didn\'t wait. It couldn\'t be shown on a phone, so it went to the computer at once.'
        : 'It didn\'t wait. With no phone open, it went to the computer at once.';
    } else if (last.ended === 'phone') happened = `It was answered on ${who}.`;
    else if (last.ended === 'computer') happened = 'It was answered at the computer, or given back to it.';
    else if (last.ended === 'time') happened = 'Its time ran out, so it went to the computer.';
    else if (last.ended === 'left') happened = 'The phone closed the deck, so it went to the computer.';
    else happened = 'It is waiting for an answer now.';
  }
  lines.push({
    ok: null, title: 'The request', small: happened, label: 'What happened',
  });

  const pushOn = config.settings.push.on;
  const more = [{
    text: pushOn ? 'A locked phone hears of it only through a notification.'
      : 'A locked phone hears of it only through a notification, and they are off.',
    link: pushOn ? null : { ...openPhones(), label: 'Open Notifications' },
  }];
  const base = {
    intro: `${product} followed the last request from the agent to the phone.`, lines, more,
  };
  const found = (one, phone = deckPhone(online.length > 0)) => ({ ...base, cause: one, phone });
  const works = (title, text) => ({
    ...base, works: { title: data.had ? 'It works again' : title, text }, phone: deckPhone(online.length > 0),
  });

  if (!usable) {
    if (!known) return { ...base, info: { title: 'Not every state is known', text: 'Check again in a moment.' }, phone: deckPhone(online.length > 0) };
    return found(cause(true, 'No agent is connected', 'Its requests appear only on the computer.',
      'Under Agents, connect Claude Code or Codex.', openAgents()));
  }
  if (off) {
    const codexOff = source === 'codex';
    return found(cause(true, 'Asking the phone is switched off', `${agentName} doesn't ask the phone.`,
      codexOff ? 'Under Agents, for Codex, choose “Ask the phone first, for 45 seconds”.'
        : 'Under Agents, turn on “Report sessions and ask the phone”.', openAgents(source)));
  }
  if (devices !== null && !approvers.length) {
    return found(cause(true, devices.length ? 'No phone may answer' : 'No phone is paired',
      devices.length ? 'No paired phone has the right to answer requests.' : 'There is no phone for a request to reach.',
      devices.length ? 'Under Phones, give a phone the right to answer requests.' : 'Show a new code and scan it.',
      devices.length ? openPhones() : newCode()));
  }
  if (unheard) {
    return found(cause(true, 'Codex hasn\'t called yet', 'It has to trust the entries first.',
      'Under Agents, follow what it says for Codex.', openAgents('codex')));
  }
  if (closedAll) {
    const handoff = source === 'claude' && config.settings.claude.hold === 'handoff';
    const dark = deckPhone(false);
    if (!last) {
      return found(cause(false, 'The deck isn\'t open on a phone', 'A request reaches a phone only while its deck is open.',
        'Open the deck on the phone before the agent asks.', checkAgain), dark);
    }
    if (handoff) {
      return found(cause(true, 'The deck wasn\'t open on the phone',
        'With “The phone, then the computer”, a request goes straight to the computer when no phone has the deck open.',
        'Under Agents, at “Who is asked first”, choose “Both at once”.', openAgents('claude'),
        'The computer asks too. The phone has nearly 10 minutes.'), dark);
    }
    return found(cause(true, 'The deck wasn\'t open on the phone', `No phone had the deck open when ${agentName} asked.`,
      'Open the deck on the phone before the agent asks.', checkAgain), dark);
  }
  if (last?.way === 'off') {
    return {
      ...base,
      info: {
        title: 'Asking is on again', text: 'The last request came while it was off. Let the agent ask again.', go: checkAgain,
      },
      phone: deckPhone(online.length > 0),
    };
  }
  if (!last) {
    return {
      ...base,
      info: { title: 'No request has come yet', text: 'Let the agent ask for something, then check again.', go: checkAgain },
      phone: deckPhone(online.length > 0),
    };
  }
  if (last.ended === 'time') {
    const handoff = last.source === 'claude' && config.settings.claude.hold === 'handoff';
    return found(cause(true, 'Nobody answered in time', 'Its time ran out, so it went to the computer.',
      handoff ? 'Under Agents, at “Who is asked first”, choose “Both at once”.' : 'Answer on the phone while the request is shown.',
      handoff ? openAgents('claude') : checkAgain, handoff ? 'The computer asks too. The phone has nearly 10 minutes.' : ''));
  }
  if (last.ended === 'left') {
    return found(cause(true, 'The phone closed the deck', 'It was closed while the request waited, so the request went to the computer.',
      'Keep the deck open on the phone until you answer.', checkAgain), deckPhone(false));
  }
  if (last.way === 'computer') {
    return found(cause(true, 'The request couldn\'t be shown on a phone', 'It went to the computer at once.',
      'Answer it at the computer.', checkAgain));
  }
  if (last.ended === 'phone') return works('The request reached the phone', `It was answered on ${who}.`);
  if (last.ended === 'computer') {
    return works('The request reached the phone', 'It was answered at the computer, or given back to it.');
  }
  return works('The request is on the phone now', 'It is waiting for an answer.');
}

// --- No notification arrives ---

function notify(data) {
  const {
    now, devices, nameOf, product,
  } = facts(data);
  const { config, push, connection } = data;
  const secured = data.private?.state === 'on';
  const encrypted = data.encrypted;
  const on = config.settings.push.on;
  const lines = [];

  if (encrypted === null) lines.push(skipped('The connection is encrypted', 'Not known.'));
  else if (encrypted) {
    lines.push(passed('The connection is encrypted',
      connection === 'tailscale' || secured ? 'Tailscale, anywhere.' : 'Own certificate, on this network.'));
  } else lines.push(failed('The connection isn\'t encrypted', 'Phones are on plain Wi-Fi.'));

  lines.push(on ? passed('Notifications are on', 'On this computer, under Phones.')
    : failed('Notifications are off', 'Switch them on under Phones.'));

  const sending = encrypted === true && on;
  const told = sending && push && devices ? devices.map((device) => ({
    device, signed: push.find((p) => p.device === device.id),
  })) : [];
  for (const { device, signed } of told) {
    if (!signed) lines.push(failed(`${device.name} is not signed up`, 'It hasn\'t signed up for notifications.'));
    else if (signed.error) lines.push(failed(`${device.name}: the last one was refused`, signed.error));
    else lines.push(passed(`${device.name} is signed up`, signed.at ? `The last one was sent at ${timeOf(signed.at, now)}.` : `Nothing was sent since ${product} was started.`));
  }
  if (!told.length) {
    lines.push(skipped('The phones', sending && devices?.length === 0 ? 'No phone is paired.' : 'Not checked.'));
  }
  const sent = (push ?? []).filter((p) => p.at && !p.error).sort((a, b) => b.at - a.at)[0];
  let lastNote = `Nothing was sent since ${product} was started.`;
  if (sent) lastNote = `Sent to ${nameOf(sent.device)} at ${timeOf(sent.at, now)}. Whether the phone showed it can't be checked.`;
  if (!sending) lastNote = 'Not checked.';
  lines.push(skipped('The last notification', lastNote));

  const sheet = (state) => ({
    type: 'sheet',
    rows: [{ text: 'Notify when locked', state }],
    caption: 'Where it is switched on, on the phone.',
  });
  const more = [{ text: 'A phone gets no notification while its deck is open and in front: the request is on its screen then.' }];
  const base = {
    intro: `${product} checked what a notification needs, for each phone.`, lines, more, phone: sheet('Off'),
  };
  const found = (one, phone = base.phone) => ({ ...base, cause: one, phone });

  if (encrypted === null) {
    return { ...base, info: { title: 'Not every state is known', text: 'Check again in a moment.' } };
  }
  if (!encrypted) {
    return found(cause(true, 'The connection isn\'t encrypted', 'Notifications need an encrypted connection.',
      'Make the connection private under Phones.', openPhones()));
  }
  if (!on) {
    return found(cause(true, 'Notifications are off', 'Phones aren\'t told anything while they are locked.',
      'Turn them on under Phones.', openPhones()));
  }
  if (devices?.length === 0) {
    return found(cause(true, 'No phone is paired', 'There is no phone to notify.', 'Show a new code and scan it.',
      newCode()));
  }
  if (push === null || devices === null) {
    return { ...base, info: { title: 'Not every state is known', text: 'Check again in a moment.' } };
  }
  const unsigned = told.filter((p) => !p.signed).map((p) => p.device);
  const signUp = 'On each phone: tap the profile name, then “Notify when locked”.';
  if (unsigned.length === told.length) {
    return found(cause(true, 'No phone is signed up',
      'A phone signs up from its own page. An iPhone or iPad can do that only from a page that was added to the home screen.',
      signUp, openPhones()));
  }
  const refused = told.find((p) => p.signed?.error);
  if (refused) {
    return found(cause(true, `The last notification to ${refused.device.name} was refused`, `${refused.signed.error}.`,
      'Under Phones, send it a test.', openPhones({ phone: refused.device.id })), sheet('On'));
  }
  if (unsigned.length) {
    const name = unsigned.length === 1 ? unsigned[0].name : `${unsigned.length} phones`;
    const who = listed(unsigned.map((d) => d.name));
    const turnOn = 'tap the profile name, “Notify when locked” and “Turn on”.';
    // What kind of phone it is, only its name can say.
    const apple = unsigned.every((d) => /iphone|ipad/i.test(d.name));
    return found(cause(true, `${name} ${unsigned.length === 1 ? 'is' : 'are'} not signed up`,
      apple ? 'An iPhone or iPad takes notifications only from a page that was added to the home screen.'
        : 'A phone signs up from its own page. An iPhone or iPad can do that only from a page that was added to the home screen.',
      apple ? `On ${who}: add the deck to the home screen and open it from there. Then ${turnOn}`
        : `On ${who}: open the deck, then ${turnOn}`, openPhones()));
  }
  return {
    ...base,
    works: {
      title: data.had ? 'It works again' : 'Everything it needs is there',
      text: sent ? `Sent at ${timeOf(sent.at, now)}. Whether the phone showed it can't be checked.`
        : `Nothing was sent since ${product} was started.`,
      go: openPhones(),
    },
    phone: sheet('On'),
  };
}

// --- The phone shows an old deck ---

function old(data) {
  const {
    now, devices, online, all, startOf, product,
  } = facts(data);
  const { config } = data;
  // The newest change that was to a page, and the profile it was in.
  const entries = data.history ?? [];
  const changedId = entries.flatMap((entry) => entry.pages)[0]?.profile ?? '';
  const changed = profileName(config, changedId);
  const differs = (phone) => phone.profile && changed && phone.profile !== changedId;
  const phone = online.find((p) => p.pinned && differs(p)) ?? online.find((p) => p.pinned && !changed)
    ?? online.find(differs) ?? online.find((p) => !p.profile) ?? online[0];
  const lines = [];

  if (data.saved) {
    lines.push(passed('Your changes are saved', entries[0] ? `The last one at ${timeOf(entries[0].at, now)}.` : 'Nothing is waiting to be saved.'));
  } else lines.push(failed('A change is not saved', 'The phones show the deck as it was.'));

  const last = [...all].filter((p) => !p.online).sort((a, b) => b.left - a.left)[0];
  if (phone) lines.push(passed(`${startOf(phone.device)} is connected`, 'It takes each change at once.'));
  else if (devices?.length === 0) lines.push(failed('No phone is paired', 'The deck needs one.'));
  else {
    lines.push(failed(last ? `${startOf(last.device)} isn't connected` : 'No phone is connected',
      'It takes the deck when it connects again.'));
  }

  const shownId = phone?.profile ?? '';
  const shown = profileName(config, shownId);
  let wrong = '';
  if (phone && shown && (phone.pinned ? !changed || shownId !== changedId : changed && shownId !== changedId)) {
    wrong = phone.pinned ? 'pinned' : config.settings.followApp ? 'follows' : 'chosen';
  }
  if (!phone) lines.push(skipped('Which profile the phone shows'));
  else if (!shown) lines.push(skipped('Which profile the phone shows', 'Not known.'));
  else if (wrong) {
    lines.push(failed(changed && shownId !== changedId ? `${startOf(phone.device)} shows another profile` : `${startOf(phone.device)} is pinned to a profile`,
      changed && shownId !== changedId ? `It shows “${shown}”. You changed “${changed}”.` : `It shows “${shown}”, whatever app is in front.`));
  } else lines.push(passed(`${startOf(phone.device)} shows “${shown}”`, changed ? `You changed “${changed}”.` : 'No change to a page is kept.'));

  lines.push(skipped('The page on the phone',
    `Not checked. ${product} can't tell its age. Only an unknown widget says “Reload this page”.`));

  const listedProfiles = config.profiles.slice(0, 4);
  const pinnedOne = phone?.pinned && config.profiles.find((p) => p.id === shownId);
  if (pinnedOne && !listedProfiles.includes(pinnedOne)) listedProfiles[3] = pinnedOne;
  const rows = [{ text: 'Follow the front app', tick: phone && !phone.pinned },
    ...listedProfiles.map((p) => ({ text: p.name, tick: Boolean(phone?.pinned) && p.id === shownId }))];
  const sheet = {
    type: 'sheet', rows, caption: 'The tick shows what the phone has pinned.',
  };
  const picture = phone && shown ? sheet : deckPhone(Boolean(phone));
  const more = [{
    text: config.settings.followApp ? 'Nothing pinned? Then it follows the front app. If no change arrives at all:'
      : 'If no change arrives at all:',
    link: ask('The phone can\'t connect', 'connect'),
  }];
  const base = {
    intro: `${product} compared what you made here with what each phone shows.`, lines, more, phone: picture,
  };
  const found = (one) => ({ ...base, cause: one });
  const openProfile = (id, name) => open(`Open the profile ${name}`, 'deck', { profile: id });

  if (!data.saved) {
    return found(cause(true, 'A change isn\'t saved yet', 'The phones show the deck as it was.',
      'Look at the top of this window and try again.', checkAgain));
  }
  if (!phone) {
    if (devices?.length === 0) {
      return found(cause(true, 'No phone is paired', 'There is no phone for the deck to appear on.',
        'Show a new code and scan it.', newCode(), 'It opens in Phones.'));
    }
    return found(cause(true, last ? `${startOf(last.device)} isn't connected` : 'No phone is connected',
      'A phone takes changes only while its deck is open.', 'Open the deck on the phone.',
      ask('The phone can\'t connect', 'connect')));
  }
  if (wrong === 'pinned') {
    const other = changed && shownId !== changedId;
    return found(cause(true, `The phone has pinned “${shown}”`,
      'A phone can pin one profile. It then stays there, whatever app is in front on this computer.',
      `On the phone, tap the profile name and choose “Follow the front app”${other ? `, or choose “${changed}”` : ''}.`,
      openProfile(other ? changedId : shownId, other ? changed : shown), 'to see what it holds'));
  }
  if (wrong === 'follows') {
    return found(cause(false, 'It follows the front app', `The phone shows “${shown}” because of the app in front on this computer.`,
      `Bring an app of “${changed}” to the front, or choose “${changed}” on the phone.`,
      openProfile(changedId, changed), 'to see what it holds'));
  }
  if (wrong === 'chosen') {
    return found(cause(true, `The phone shows “${shown}”`, 'The phone stays on a profile until another is chosen.',
      `On the phone, tap the profile name and choose “${changed}”.`, openProfile(changedId, changed),
      'to see what it holds'));
  }
  if (!shown) {
    return found(cause(false, 'The phone\'s page is old', `${product} can't tell what the phone shows.`,
      'Close the deck on the phone and open it again.', checkAgain));
  }
  return {
    ...base,
    works: {
      title: data.had ? 'It works again' : 'Nothing wrong was found',
      text: `${startOf(phone.device)} shows “${shown}” and takes each change at once.`,
    },
  };
}

// --- The checks ---

const CHECKS = {
  connect, key, request, notify, old,
};

// data: the answer of /admin/help as help, with config, devices, push, private,
// own, claude, codex, encrypted, connection, saved, history (old only), product
// and had, whether this question had a cause before.
export function checks(question, data) {
  return CHECKS[question](data);
}

// --- The page ---

let chosen = PARTS[0]; // the question, kept while the editor stays open

const MARKS = { true: ['check', 'Passed'], false: ['warn', 'Failed'], null: ['dash', 'Not checked'] };

function markOf(line) {
  const [name, label] = MARKS[line.ok];
  return el('span', { class: 'hp-mark', role: 'img', 'aria-label': line.label ?? label }, icon(name));
}

// What stands in the place for the phone, in greys.
function sketch(phone) {
  const label = (text) => ({ role: 'img', 'aria-label': text });
  const caption = el('p', {}, phone.caption);
  if (phone.type === 'says') {
    return [el('div', { class: 'hp-phone', ...label('The phone, sideways, showing a message') },
      el('b', { class: 'hp-says' }, phone.big), phone.small && el('small', {}, phone.small)), caption];
  }
  if (phone.type === 'deck') {
    return [el('div', { class: 'hp-phone', ...label('The phone, sideways, showing the deck') },
      el('div', { class: 'hp-keys' }, Array.from({ length: 10 }, () => el('i')))), caption];
  }
  if (phone.type === 'dark') {
    return [el('div', { class: 'hp-phone', ...label('The phone, sideways, dark: the deck is not open') },
      el('small', {}, 'Deck not open')), caption];
  }
  if (phone.type === 'key') {
    const said = phone.name ? `${phone.name}: ${phone.word}` : phone.word;
    return [el('div', { class: 'hp-phone', ...label(`One key of the phone, ${said}`) },
      el('span', { class: 'hp-key' }, icon('play', 'lg'),
        el('span', { class: 'hp-name' }, el('bdi', {}, phone.name)), el('b', {}, phone.word))), caption];
  }
  return [el('div', { class: 'hp-phone' },
    el('ul', { class: 'hp-sheet', 'aria-label': 'The phone\'s own sheet, in outline' },
      phone.rows.map((row) => el('li', {}, el('span', {}, row.text),
        row.state && el('span', { class: 'hp-state' }, row.state),
        row.tick && el('span', { role: 'img', 'aria-label': 'Chosen' }, icon('check')))))),
  caption];
}

export function mount(root, {
  api, config: first, facts: shared, whenSaved, part,
}) {
  const product = document.documentElement.dataset.name;
  let config = first;
  let alive = true;
  let timer = 0;
  let asked = 0; // counts readings, so that an older answer changes nothing
  let data = null; // the last reading that could be shown
  const had = new Set(); // questions that had a cause on this visit
  const drawn = {}; // what each place was built from, by place
  if (part) chosen = part;

  const links = QUESTIONS.map(([id, name, small]) => el('li', {},
    el('a', { class: 'hp-q', href: `#help/${id}` }, el('b', {}, name), el('small', {}, small))));
  const left = el('aside', { class: 'panel p-list hp-left', 'aria-label': 'What do you see?' },
    el('header', {}, el('h2', {}, 'What do you see?')),
    el('div', { class: 'scroll' }, el('ul', { class: 'hp-seen' }, links)),
    el('div', { class: 'foot' }, el('p', { class: 'hint' }, 'The checks run on this computer. Nothing is sent anywhere.')));

  const opener = el('button', { type: 'button', class: 'btn hp-pick' });
  const picker = menu(opener, () => QUESTIONS.map(([id, name, small]) => ({
    text: name, small, checked: id === chosen, run: () => { location.hash = `help/${id}`; },
  })), 'What do you see?');
  const bar = el('div', { class: 'for-narrow hp-bar' }, picker.node,
    el('span', { class: 'hint' }, 'The checks run on this computer. Nothing is sent anywhere.'));

  const heading = el('h2', { tabindex: '-1' });
  const intro = el('p', {});
  const failure = el('div', {});
  const waiting = el('p', { class: 'hp-wait faint' }, 'Checking');
  const list = el('ol', { class: 'card hp-checks', hidden: true });
  const answer = el('div', { class: 'hp-place', role: 'status' });
  const others = el('div', { class: 'hp-others' });
  const heard = el('p', { class: 'hp-heard', role: 'status' });
  const column = el('div', { class: 'column hp-column' },
    el('div', { class: 'hp-intro' }, heading, intro), failure, waiting, list, answer, others, heard);
  const middle = el('section', { class: 'hp-mid', 'aria-label': 'What was checked' }, bar,
    el('div', { class: 'hp-main' }, column));

  const picture = el('div', { class: 'sect hp-picture' });
  const answers = el('div', { class: 'sect', hidden: true },
    el('h3', {}, 'Other answers a key can give'),
    el('ul', { class: 'hp-answers' }, ANSWERS.map(([text, where]) => el('li', {},
      el('span', {}, text), el('small', {}, where)))));
  const logError = el('p', { class: 'error', role: 'alert' });
  const logButton = el('button', { type: 'button', class: 'btn', onClick: openLog }, 'Open the log');
  const stuck = el('div', { class: 'sect hp-last', hidden: true },
    el('h3', {}, 'Still stuck'),
    el('p', {}, 'Open the log. It holds what the program noted, without any of your data.'), logButton, logError);
  const right = el('aside', { class: 'panel p-side hp-right', 'aria-label': 'On the phone now' },
    el('header', {}, el('h2', {}, 'On the phone now')),
    el('div', { class: 'scroll' }, picture, answers, stuck));

  const node = el('div', { class: 'work help' }, left, middle, right);
  root.append(node);

  async function openLog() {
    if (logButton.hasAttribute('aria-disabled')) return;
    logButton.setAttribute('aria-disabled', 'true'); // not disabled: the focus stays
    logError.textContent = '';
    try {
      await api.post('/admin/log/open');
    } catch (err) {
      logError.textContent = err.message;
    }
    logButton.removeAttribute('aria-disabled');
  }

  async function follow(go, button) {
    if (go.kind === 'open') openAt(go.page, go.what);
    else if (go.kind === 'hash') location.hash = go.hash;
    else if (go.kind === 'question') location.hash = `help/${go.question}`;
    else {
      if (button.hasAttribute('aria-disabled')) return;
      button.setAttribute('aria-disabled', 'true');
      await read(true);
      button.removeAttribute('aria-disabled');
    }
  }

  const press = (go, attrs = {}) => {
    const button = el('button', { type: 'button', class: 'btn', ...attrs }, go.label);
    button.addEventListener('click', () => follow(go, button));
    return button;
  };

  const linkTo = (go) => press(go, { class: 'link hp-link' });

  function answerBox(result) {
    if (result.cause) {
      const c = result.cause;
      return el('div', { class: 'hp-answer hp-cause' },
        el('p', { class: 'hp-likely' }, c.sure ? 'The cause' : 'Most likely'),
        el('h3', {}, c.title),
        el('p', {}, c.text),
        el('div', { class: 'hp-step' }, el('span', { class: 'hp-num', 'aria-hidden': 'true' }, '1'), el('span', {}, c.step)),
        el('div', { class: 'hp-do' }, press(c.go, { 'data-main': true }), c.after && el('span', {}, c.after)));
    }
    if (result.works) {
      const w = result.works;
      return el('div', { class: 'hp-answer hp-works' },
        el('h3', {}, icon('check', 'lg'), w.title),
        el('p', {}, w.text),
        (w.go || w.done) && el('div', { class: 'hp-do' }, w.go && press(w.go),
          w.done && press(toHash('Done', 'overview'), { class: 'btn quiet' })));
    }
    const i = result.info;
    return el('div', { class: 'hp-answer' }, el('h3', {}, i.title), el('p', {}, i.text),
      i.go && el('div', { class: 'hp-do' }, press(i.go)));
  }

  function paragraph({ text, link, reveal }) {
    const node_ = el('p', { class: 'hp-else' }, text, ' ');
    if (link) node_.append(linkTo(link));
    if (!reveal) return node_;
    const more = el('p', { class: 'hp-else', hidden: true }, reveal.text);
    const toggle = el('button', { type: 'button', class: 'link hp-link', 'aria-expanded': 'false' }, reveal.label);
    toggle.addEventListener('click', () => {
      more.hidden = !more.hidden;
      toggle.setAttribute('aria-expanded', String(!more.hidden));
    });
    node_.append(toggle);
    return [node_, more];
  }

  // Builds a place anew only when what it shows differs, so that nothing is read
  // out twice and the keyboard stays. A button that goes hands the keyboard to
  // one with the same words, else to the heading.
  function put(place, name, value, build) {
    const next = JSON.stringify(value);
    if (drawn[name] === next) return;
    drawn[name] = next;
    const at = document.activeElement;
    const held = place.contains(at) ? at.textContent : null;
    place.replaceChildren(...[build()].flat(Infinity).filter(Boolean));
    if (held === null) return;
    const same = [...place.querySelectorAll('button')].find((b) => b.textContent === held);
    (same ?? heading).focus();
  }

  function question() {
    const [, name] = QUESTIONS.find(([id]) => id === chosen);
    if (heading.textContent !== name) heading.textContent = name;
    for (const [i, [id]] of QUESTIONS.entries()) {
      const link = links[i].firstChild;
      if (id === chosen) link.setAttribute('aria-current', 'true');
      else link.removeAttribute('aria-current');
    }
    if (opener.textContent !== name) {
      opener.replaceChildren(name, icon('chev'));
      opener.setAttribute('aria-label', `What do you see? ${name}`);
    }
  }

  function draw() {
    question();
    // The history belongs to one question, so it may still be on its way.
    const ready = data !== null && !(chosen === 'old' && data.history === undefined);
    waiting.hidden = ready || drawn.failure !== undefined && drawn.failure !== '';
    // What had the keyboard may go out of sight with its place.
    const places = [list, answer, others, picture];
    if (!ready && places.some((place) => place.contains(document.activeElement))) heading.focus();
    for (const place of places) place.hidden = !ready;
    if (!ready) {
      intro.textContent = '';
      stuck.hidden = true;
      answers.hidden = true;
      return;
    }
    const result = checks(chosen, { ...data, config, product, had: had.has(chosen) });
    if (result.cause) had.add(chosen);
    stuck.hidden = Boolean(result.works);
    if (intro.textContent !== result.intro) intro.textContent = result.intro;
    put(list, 'list', result.lines, () => result.lines.map((line) => el('li', {
      class: line.ok === false ? 'hp-stop' : line.ok === null ? 'hp-skip' : null,
    }, markOf(line), el('span', {}, el('b', {}, line.title), el('small', {}, line.small)))));
    put(answer, 'answer', [result.cause, result.works, result.info], () => answerBox(result));
    put(others, 'others', result.more, () => result.more.map(paragraph));
    put(picture, 'picture', result.phone, () => sketch(result.phone));
    answers.hidden = !result.answers;
  }

  // What the checks are read from. again: the person asked for it.
  async function read(again = false) {
    clearTimeout(timer);
    const mine = ++asked;
    const [help, known, push, history, saved] = await Promise.all([
      api.get('/admin/help').then((value) => ({ value }), (err) => ({ why: err.message })),
      shared.load(),
      api.get('/admin/push').catch(() => null),
      chosen === 'old' ? api.get('/admin/history').then((h) => h.entries, () => []) : undefined,
      whenSaved().then(() => true, () => false),
    ]);
    if (!alive || mine !== asked) return;
    if (help.why) {
      if (drawn.failure !== help.why) {
        drawn.failure = help.why;
        failure.replaceChildren(cannot({
          kind: 'warn', title: 'The checks couldn\'t run', text: help.why,
          acts: press({ ...checkAgain, label: 'Try again' }, { 'data-main': true }),
        }));
      }
      waiting.hidden = true;
    } else {
      drawn.failure = '';
      const held = failure.contains(document.activeElement);
      failure.replaceChildren();
      if (held) heading.focus();
      data = {
        help: help.value,
        devices: known.devices,
        push,
        private: known.private,
        own: known.own,
        claude: known.claude,
        codex: known.codex,
        encrypted: known.encrypted,
        connection: known.connection,
        saved,
        history,
      };
      draw();
      heard.textContent = again ? `Checked at ${clock.format(help.value.now)}.` : '';
    }
    if (!document.hidden) timer = setTimeout(read, EVERY);
  }

  function seen() {
    if (document.hidden) clearTimeout(timer);
    else read();
  }
  document.addEventListener('visibilitychange', seen);

  question();
  read();

  return {
    go(next) {
      if (next) chosen = next;
      for (const name of ['list', 'answer', 'others', 'picture']) delete drawn[name];
      heard.textContent = '';
      draw();
      // The history is read only for the question that needs it.
      if (chosen === 'old' && data?.history === undefined) read();
    },
    update(next) {
      config = next;
      draw();
    },
    destroy() {
      alive = false;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', seen);
      picker.close();
      node.remove();
    },
  };
}
