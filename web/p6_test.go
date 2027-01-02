package web

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// p6Run runs a script of the page in node: its imports and its word "export"
// are taken out, stubs stand in their place, and checks follow it. It returns
// what was printed.
func p6Run(t *testing.T, stubs, name, checks string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not here to run the script")
	}
	src := regexp.MustCompile(`(?ms)^import\s.*?;\n`).ReplaceAllString(readFile(t, name), "")
	src = regexp.MustCompile(`(?m)^export `).ReplaceAllString(src, "")
	cmd := exec.Command(node, "--input-type=module")
	cmd.Stdin = strings.NewReader(stubs + "\n" + src + "\n" + checks)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s in node: %v\n%s", name, err, out)
	}
	return string(out)
}

// What a phone may do is said for every set of rights.
func TestRightsInWords(t *testing.T) {
	// Only the words are run: what stands between the two lines.
	src := readFile(t, "extra/settings.js")
	words := "const RIGHTS = [" + part(t, "the words", src, "\nconst RIGHTS = [", "\n// The product's mark")
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not here to run the script")
	}
	cmd := exec.Command(node, "--input-type=module")
	cmd.Stdin = strings.NewReader(strings.ReplaceAll(words, "export function", "function") + `
const six = ['keys', 'macros', 'sessions', 'approve', 'read', 'type'];
for (let set = 0; set < 64; set += 1) console.log(set + '\t' + rightsInWords(six.filter((_, i) => set & (1 << i))));
`)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 64 {
		t.Fatalf("%d sets, want 64", len(lines))
	}
	said := map[int]string{}
	for _, line := range lines {
		set, words, _ := strings.Cut(line, "\t")
		n, err := strconv.Atoi(set)
		if err != nil {
			t.Fatal(err)
		}
		said[n] = words
	}
	// The bits: keys, macros, sessions, requests, conversations, typing.
	for set, want := range map[int]string{
		0:  "May only look",
		15: "Full control",
		63: "Full control",
		5:  "Keys and sessions, no macros or requests",
		13: "Keys, sessions and requests, no macros",
		1:  "Keys, no macros, sessions or requests",
		16: "May only look",
		32: "Typing, no keys, macros, sessions or requests",
		39: "Keys, macros, sessions and typing, no requests",
	} {
		if said[set] != want {
			t.Errorf("set %d: %q, want %q", set, said[set], want)
		}
	}
	for set, words := range said {
		if full := set&15 == 15; full != (words == "Full control") {
			t.Errorf("set %d says %q", set, words)
		}
		_, lacks, _ := strings.Cut(words, ", no ")
		if strings.Contains(lacks, "conversations") || strings.Contains(lacks, "typing") {
			t.Errorf("set %d names as lacking what full control does not hold: %q", set, words)
		}
	}
}

// "Disconnect this phone" acts after a hold and no other way, and says before it
// what it costs.
func TestDisconnectNeedsAHold(t *testing.T) {
	src := readFile(t, "extra/settings.js")
	if n := strings.Count(src, "tools.disconnect"); n != 1 {
		t.Fatalf("settings.js disconnects in %d places, want one", n)
	}
	leave := part(t, "the button", src, "const leave = holdButton(", "\n  // A row of the panel")
	inOrder(t, "the button", leave, "'row fr-red ph-bottom', 'Disconnect this phone', async () => {",
		"await tools.disconnect();", "outcome(leave,", "'Not connected. Try again, or remove this phone on the computer'",
		"{ bad: true }", "small: 'To come back you scan a new code'", "net: true")
	// The words before the hold are read out with the button.
	inOrder(t, "the words", src, "before.id = 'ph-before';", "leave.setAttribute('aria-describedby', before.id);")
}

// Notifications are switched on by a tap of the person on this page, and the
// browser is asked in that tap and nowhere else.
func TestNotifyByThePerson(t *testing.T) {
	push, notify := readFile(t, "extra/push.js"), readFile(t, "extra/notify.js")
	var asks []string
	for _, name := range files(t, "phone", "shared", "extra", "setup") {
		if strings.HasSuffix(name, ".js") && strings.Contains(readFile(t, name), "requestPermission") {
			asks = append(asks, name)
		}
	}
	if len(asks) != 1 || asks[0] != "extra/push.js" || strings.Count(push, "requestPermission") != 1 {
		t.Errorf("the browser is asked in %v, want once in extra/push.js", asks)
	}
	if found := regexp.MustCompile(`\bel\(|document\.|\btools\.open\b`).FindString(push); found != "" {
		t.Errorf("push.js has %q: it has no page", found)
	}
	turnOn := jsBody(t, notify, "export function mount(box, tools) {")
	inOrder(t, "turnOn", turnOn, "function turnOn() {", "const answer = on(tools, () => alive);", "asking = true;")
	if n := len(regexp.MustCompile(`\bon\(tools\b`).FindAllString(notify, -1)); n != 1 {
		t.Errorf("notify.js switches on in %d places, want one", n)
	}
	// turnOn is what a button does, and nothing else calls it.
	if n := len(regexp.MustCompile(`\bturnOn\(\)`).FindAllString(notify, -1)); n != 1 {
		t.Errorf("turnOn() stands %d times, want only where it is declared", n)
	}
	inOrder(t, "the button", notify, "const prime = (label) => {", "{ onTap: turnOn }")
	if !strings.Contains(notify, "keep: () => asking,") {
		t.Error("the idle clock may close the page while the browser asks")
	}
	for _, name := range []string{"extra/settings.js", "extra/home.js"} {
		if regexp.MustCompile(`(^|[^.\w])on\(|requestPermission`).MatchString(readFile(t, name)) {
			t.Errorf("%s switches notifications on", name)
		}
	}
}

// p6Push stubs what push.js takes from the browser and from the page of the phone.
const p6Push = `
let SECURE = true, INSTALLED = false, isIOS = false;
const kept = new Map();
const store = { get: (k) => kept.get(k) ?? null, set: (k, v) => (v === null ? kept.delete(k) : kept.set(k, v)) };
const done = [];
let asked = 0, answer = 'granted', reach = true;
globalThis.Notification = { permission: 'default', requestPermission: () => {
  asked += 1;
  return Promise.resolve(answer).then((a) => { Notification.permission = a; return a; });
} };
globalThis.window = { PushManager: 1, Notification };
const subscription = { endpoint: 'e', toJSON: () => ({ endpoint: 'e', keys: {} }), unsubscribe: async () => {} };
const pushManager = { getSubscription: async () => null, subscribe: async () => {
  if (!reach) throw new Error('no');
  return subscription;
} };
const worker = { pushManager, unregister: async () => {} };
Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { serviceWorker: {
  register: async () => { done.push('register'); return worker; }, ready: Promise.resolve(),
  getRegistration: async () => undefined,
} } });
let may = true;
const hello = { push: 'key' };
const tools = {
  data: () => ({ hello }), choices: { done: { on: () => may } },
  act: async (path) => { done.push(path); return {}; },
};
`

// The page says what is so: the states of this phone in their order, and no
// sign-up that the person did not ask for and see.
func TestNotifyStates(t *testing.T) {
	out := p6Run(t, p6Push, "extra/push.js", `
const say = (...words) => console.log(words.join(' '));
SECURE = false; isIOS = true; say('wifi', state(tools));
SECURE = true; say('icon', state(tools));
isIOS = false; say('new', state(tools));
answer = 'denied'; say('no', await on(tools), state(tools));
Notification.permission = 'default'; answer = 'default'; say('closed', await on(tools), state(tools));
answer = 'granted'; reach = false; say('unreached', await on(tools), state(tools));
reach = true; done.length = 0;
const gone = await on(tools, () => false); say('gone', gone, done.length);
Notification.permission = 'default';
const before = asked; const yes = on(tools); say('in the tap', asked - before);
say('yes', await yes, done.join(','));
may = false; say('less', state(tools));
say('test', await test(tools), left() > 0);
Notification.permission = 'default'; say('reset', state(tools));
Notification.permission = 'granted'; say('off', await off(tools), left());
delete window.PushManager; say('unable', able(), state(tools));
`)
	const want = `wifi no-private
icon iphone
new off
no blocked blocked
closed off off
unreached failed off
gone off 0
in the tap 1
yes on register,/api/push
less on-less
test tested true
reset again
off off 0
unable false off
`
	if out != want {
		t.Errorf("push.js says:\n%s\nwant:\n%s", out, want)
	}
}

// p6Home stubs what home.js takes from the browser and from the frame.
const p6Home = `
let SECURE = false, INSTALLED = false, isIOS = true;
const node = () => ({ classList: { add() {} }, replaceChildren() {}, querySelector: () => null });
const el = node, note = node, say = node, steps = node, panel = node;
const part = () => ({ node: node(), box: node(), destroy() {} });
const reading = part;
const page = () => ({ main: node(), update() {}, destroy() {} });
const framed = Promise.resolve();
const b64uEncode = () => 'KEY';
globalThis.document = { head: { append() {} } };
globalThis.addEventListener = () => {};
Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { userAgent: 'x' } });
globalThis.location = { pathname: '/', search: '', hash: '', hostname: '192.168.1.20' };
globalThis.history = { state: null, replaceState: (_, __, url) => {
  location.hash = url.includes('#') ? url.slice(url.indexOf('#')) : '';
} };
const tools = { device: { id: 'd_1', key: 'k' } };
`

// The address of an iPhone carries the pairing while the page is open, and is
// clean when it closes, however that comes about: every way ends in destroy.
func TestAddressGivesBack(t *testing.T) {
	out := p6Run(t, p6Home, "extra/home.js", `
const look = () => console.log(location.hash || 'clean');
let open = mount({}, tools); look(); open.destroy(); look();
isIOS = false; open = mount({}, tools); look(); open.destroy();
isIOS = true; INSTALLED = true; open = mount({}, tools); look(); open.destroy();
console.log(String(open.keep));
`)
	const want = "#d=d_1.KEY\nclean\nclean\nclean\nundefined\n"
	if out != want {
		t.Errorf("the address was:\n%s\nwant:\n%s", out, want)
	}
	src := readFile(t, "extra/home.js")
	if n := strings.Count(src, "#d="); n != 1 {
		t.Errorf("home.js writes the pairing in %d places, want one", n)
	}
	// app.js ends every page it takes away in destroy: by Back, by the idle clock
	// (which goes back too) and when the phone is removed.
	app := readFile(t, "phone/app.js")
	if n := strings.Count(app, ".handle?.destroy()"); n != 2 {
		t.Errorf("app.js ends a page in %d places, want 2", n)
	}
}

// With larger text on the smallest phone the words beside this phone's name would leave it no room: they stand under it.
func TestPhoneNameWhole(t *testing.T) {
	inOrder(t, "the row", readFile(t, "extra/settings.js"), "'Set on the computer'", "classList.add('ph-mine')")
	for _, want := range []string{
		`.fr:where([data-far][data-low][data-form="side"] *) .own .row.ph-mine { display: grid; grid-template-columns: 20px minmax(0, 1fr);`,
		`.fr:where([data-far][data-low][data-form="side"] *) .own .row.ph-mine > :is(.what, em) { grid-column: 2; }`,
	} {
		if !strings.Contains(readFile(t, "extra/phone.css"), want) {
			t.Errorf("phone.css does not have %s", want)
		}
	}
}

// A control that can't be used is flat, and a small line says why.
func TestFlatSaysWhy(t *testing.T) {
	settings, notify, profiles := readFile(t, "extra/settings.js"), readFile(t, "extra/notify.js"), readFile(t, "extra/profiles.js")
	row := part(t, "the row", settings, "\n  function paintNotify(hello, link) {\n", "\n  }\n")
	inOrder(t, "the row", row, "const off = now !== 'no-private' && !!hello && !hello.push;",
		"off ? 'Off on the computer'", "notify.disabled = off || link !== 'on';",
		"notify.classList.toggle('fr-dim', notify.disabled);")
	for _, want := range []string{"'Needs a private connection'", "'From the home screen'", "'Turn on again'"} {
		if !strings.Contains(row, want) {
			t.Errorf("the row does not say %s", want)
		}
	}
	inOrder(t, "the button", notify, "const no = shut();", "small: no && 'Off on the computer'",
		"node.disabled = no;", "node.classList.toggle('fr-dim', no);")
	inOrder(t, "a test sent", notify, "'Send a test'", "small: 'Once a minute'", "sent.disabled = true;")
	// Where the computer does not follow the app in front there is no switch, only the word.
	inOrder(t, "the switch", profiles, "if (layout.followApp) {", "switchRow('Follow the app in front'",
		"'Off on the computer'")
}

// The two stylesheets of these pages keep the rules of the frame.
func TestP6Sheets(t *testing.T) {
	pageSheet(t, "extra/phone.css")
	pageSheet(t, "extra/notify.css")
}

// p6Notify stubs what notify.js takes from the frame and from push.js. A button
// is kept with what its tap does; outcome is written down.
const p6Notify = `
let SECURE = true, isIOS = false, so = 'blocked';
const said = [], buttons = [];
const node = () => ({ classList: { add() {}, toggle() {} }, replaceChildren() {}, append() {}, contains: () => false,
  querySelector: () => null, focus() {} });
const el = node, note = node;
const button = (kind, label, { onTap }) => { const b = { ...node(), label, onTap }; buttons.push(b); return b; };
const outcome = (b, text) => said.push(b.label + ': ' + text);
const reading = () => ({ node: node(), destroy() {} });
const page = () => ({ main: node(), title() {}, hush() {}, update() {}, destroy() {} });
const framed = Promise.resolve();
const state = () => so, left = () => 0;
const on = () => Promise.resolve(so), off = on, test = on;
globalThis.document = { head: { append() {} }, addEventListener() {}, removeEventListener() {}, activeElement: null };
Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { userAgent: 'x' } });
const tools = { data: () => ({ hello: { push: 'key' } }) };
`

// Where the browser still blocks notifications, "Check again" says so each time
// it is tapped. Where it no longer does, the page moves on and says nothing.
func TestNotifyCheckAgain(t *testing.T) {
	out := p6Run(t, p6Notify, "extra/notify.js", `
mount({ contains: () => false }, tools);
const again = buttons.at(-1);
again.onTap(); again.onTap();
console.log(said.join('; '));
so = 'off'; said.length = 0; again.onTap();
console.log(said.length, buttons.at(-1).label);
`)
	const want = "Check again: Still blocked; Check again: Still blocked\n0 Turn on\n"
	if out != want {
		t.Errorf("\"Check again\" said:\n%s\nwant:\n%s", out, want)
	}
}

// Who is sent what to build the app is said of Chrome alone: of another browser
// it isn't known.
func TestHomeSaysOnlyWhatIsKnown(t *testing.T) {
	out := p6Run(t, p6Home, "extra/home.js", `
globalThis.location.hostname = 'mac.example';
for (const name of ['Chrome', 'your browser']) console.log(name, texts('android', name).know.filter(Boolean).length);
`)
	const want = "Chrome 2\nyour browser 1\n"
	if out != want {
		t.Errorf("the page says %q of the browsers, want %q", out, want)
	}
}
