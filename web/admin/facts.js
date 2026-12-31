// What the program says about itself, for Overview and for what a key needs. It
// is only read, and only when a page asks: there is no timer.

const FRESH = 5000; // ms for which get() gives the last reading again
const BROKEN_OWN = ['moved', 'ended', 'broken'];
// Before the first reading. null means "not known", never "no".
const NOTHING = {
  system: null, devices: null, claude: null, codex: null, input: null, own: null, private: null,
  encrypted: null, connection: null, at: 0,
};

// How phones connect, or null while that isn't known.
function connectionOf(system, own, secured) {
  if (BROKEN_OWN.includes(own?.state) || secured?.state === 'broken') return 'broken';
  if (secured?.state === 'working') return 'switching';
  if (secured?.state === 'on') return 'tailscale';
  if (own?.state === 'on') return 'own';
  if (!system || (system.own && !own) || (system.private && !secured)) return null;
  return 'wifi';
}

export function createFacts(api) {
  let now = NOTHING;
  let reading = null; // the reading under way, which every caller shares

  // Each may fail alone.
  const ask = (path) => api.get(path).catch(() => null);

  async function read() {
    const [system, devices, claude, codex, input] = await Promise.all([
      ask('/admin/system'),
      ask('/admin/devices'),
      ask('/admin/claude?scope=user'),
      ask('/admin/codex'),
      ask('/admin/input'),
    ]);
    // Nothing is asked about either private connection unless the system says
    // that there is something to know.
    const [own, secured] = await Promise.all([
      system?.own ? ask('/admin/own') : null,
      system?.private ? ask('/admin/private') : null,
    ]);
    const connection = connectionOf(system, own, secured);
    const encrypted = connection === null ? null : own?.state === 'on' || secured?.state === 'on';
    now = { system, devices, claude, codex, input, own, private: secured, encrypted, connection, at: Date.now() };
    return now;
  }

  function load() {
    reading ??= read().finally(() => { reading = null; });
    return reading;
  }

  return {
    load,
    get: () => (now.at && Date.now() - now.at < FRESH ? Promise.resolve(now) : load()),
    get now() { return now; },
  };
}
