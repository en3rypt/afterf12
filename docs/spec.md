# Build specification

This is the frozen contract for the project: decisions, issue resolutions, architecture, design system, task specifications, milestones and verification. Coding tasks implement it exactly and do not redesign it. If something here looks wrong or is missing, stop and report it; do not improvise.

Section numbers are stable and are referenced from task prompts.

## 1. Decisions

| # | Choice | Decision | Reason |
|---|---|---|---|
| D1 | Dependencies | Zero third-party modules. Go stdlib plus cgo to AppKit, CoreAudio, AudioToolbox, CoreImage | Everything needed exists there |
| D2 | Name | Working name **Sidekey**, only in `internal/brand/brand.go`. Go module is `deck`, binary folder `cmd/deck` | "Stream Deck" is Elgato's mark; neutral internals make renaming a one-line change |
| D3 | Menu bar | Own NSStatusItem glue in Objective-C (about 120 lines) | A tray library adds a dependency for one menu |
| D4 | QR | CoreImage `CIQRCodeGenerator` to a boolean matrix, drawn as SVG on the localhost page | About 20 lines instead of a 300-line encoder |
| D5 | Phone credential | HMAC-signed requests. The secret travels only inside the QR image and never over the network | A Wi-Fi sniffer cannot steal it or forge approvals; costs about 2 KB of JS |
| D6 | Credential storage | `localStorage` plus a signature header, no cookies | Cookies are shared across ports on a host, so any dev server on the Mac would receive them; also removes CSRF |
| D7 | Live stream | SSE format read through `fetch()` streaming, not `EventSource` | `EventSource` cannot send headers; we need our own reconnect logic anyway |
| D8 | State sync | Every event is a full replacement of its section; no diffs, no event IDs | Payload is under 10 KB and removes a class of resync bugs |
| D9 | Listeners | Phone `:47800` (LAN), admin and hooks `127.0.0.1:47801` | Physical separation; the LAN side has no editing code at all |
| D10 | Stable address | QR carries the LAN IP; the pairing page then tries `<LocalHostName>.local` and moves there if it answers | Survives IP changes; falls back where mDNS fails |
| D11 | Hook wiring | Settings entry is a `command` hook running `/usr/bin/curl` against our loopback HTTP endpoint, then `exit 0` | **Refines the agreed "http hook".** Still HTTP held open, but it is silent when the agent is off, keeps the token out of settings, and also works for `SessionStart`, which cannot use `http` |
| D12 | Hold policy | Two modes, `race` and `handoff`, both built. Default `handoff` until the spike | Works under either outcome |
| D13 | Grid | 24 keys per page: 4×6 portrait, 6×4 landscape, row-major | Fits every phone checked, 62 pt minimum key height |
| D14 | Paging | Native CSS scroll-snap | Platform physics, no gesture code |
| D15 | Key state | One **lamp** (a bar on the key's top edge) shows all states | Replaces dots, badges, spinners and toasts; the signature element |
| D16 | Approve key | No blind Approve/Deny keys on the grid. An Approvals key opens the approval screen | A grid key would approve something unread |
| D17 | Approval risk | Allow-list: known-safe is one tap, **everything else needs a hold** | Unknown must fail safe |
| D18 | Media play/pause | Deferred as a built-in; available through a user-made Apple Shortcut | Media keys need the high-friction input permission |
| D19 | Login item | LaunchAgent plist, off by default | Simple and reversible |
| D20 | Icons to phone | 180 px PNG, content-hashed URL, cached forever | One fetch per icon, ever |
| D21 | Frameworks | None. JS as native ES modules | Agreed goal |

---

## 2. Issues and resolutions

**1. Tray.** macOS: `main` calls `runtime.LockOSThread()` in `init`, then runs `NSApplication` (accessory policy) on the main thread; all Go services run in goroutines. Objective-C calls back through `//export` functions that only push to a channel. Menu: status line, "Connect a phone…", "Open editor", "Answer Claude at the computer" (releases all held approvals), "Start at login", "Quit". Windows tray: deferred; the seam is `platform.UI`.

**2. QR and pairing.**
1. First run opens the localhost pairing page.
2. The server creates `pairId` plus a 16-byte secret `S`, valid 2 minutes, single use. The page refreshes it on expiry.
3. The QR holds `http://<ip>:47800/#p=<pairId>.<S>`. The fragment is never sent to the server.
4. The phone page calls `http://<name>.local:47800/ping` with a 1.5 s limit. If `inst` matches, it navigates there with the same fragment.
5. The phone calls `POST /api/pair`, signed with `S`. Both sides derive the device key.
6. The page strips the fragment, stores the key and opens the deck. The desktop page shows the device name.

*Home-screen icon on iOS:* storage is not shared with Safari. The "Add to Home Screen" help sheet temporarily puts `#d=<deviceId>.<key>` in the URL, so the saved icon carries its own credential. If iOS drops the fragment, the user scans again.

**3. Screen awake.** Use `navigator.wakeLock` when present. Otherwise play a tiny silent looping inline video, started on the first touch. If video playback is rejected, show "Set Auto-Lock to Never while using the deck". Must be checked on the real phone.

**4. No push on HTTP.** If the phone is locked or the page hidden, **nothing alerts the user**. The Cursor or terminal prompt still works at the desk. On return, the page reconnects at once and opens the pending approval directly.
*HTTPS later, kept addable:* all URLs relative, `/sw.js` path reserved, `extraHosts` config, feature detection for wake lock, and an `approvals.Notifier` interface with a no-op implementation.

**5. SSE reliability.**
- Server sends a comment heartbeat every 15 s.
- Client aborts after 35 s of silence. Backoff is 0.5, 1, 2, 4, 8 s, reset on success.
- `visibilitychange`, `pageshow` and `online` force an immediate fresh connection. The client closes the stream when hidden.
- Each connection starts with a full `hello`, `layout`, `state` and `approvals`.
- While disconnected, keys dim to 35%, presses do nothing, and nothing is ever queued.
- Every action carries a client `rid`. The server stores `rid → response` per device for 2 minutes and returns the same response on retry.

**6. Security.** Rules are in section 3.10. **Not protected in the HTTP version, stated plainly:**
- Anyone who can read the Wi-Fi traffic sees command text, session names and app names.
- An active attacker who can alter traffic can replace the page's JavaScript and take over the deck.
- Malware already running as the user is out of scope.

So: trusted home Wi-Fi only.

**7. Claude risks.**
- **(a) Terminal answerable while held?** Undocumented. Spike S1 settles it.
  - `race`: hold up to 580 s; first answer wins.
  - `handoff`: hold only while a phone has the deck open, for at most 45 s, then return empty. Also released by "Answer at computer" or the menu item.
  - If S1 finds a reliable marker for Cursor sessions, those use `race` regardless, because that is documented.
- **(b) IDE and Desktop:** documented to fire. Verify Cursor in the spike.
- **(c) Agent off or timed out:** curl fails within 0.5 s, `exit 0`, normal prompt. Never `onFailure: "block"`.
- **(d) Roster missing or changed:** parse leniently and ignore unknown fields. On a failed command or non-array output, set `claude.roster="unavailable"` and build sessions from hook events alone.
- **(e) Mapping:** `session_id` equals roster `sessionId` in the docs; verify in S1. `/clear` creates a new ID, so tiles also match on `pid`. Hook-only sessions show the folder name and drop on `SessionEnd` or after 10 minutes of silence.
- **(f) Actions:**

| Feature | Mechanism | v1 |
|---|---|---|
| New session | `claude-cli://open?cwd=…&q=…` (prompt pre-filled, user presses Enter), or `claude --bg --name N "<prompt>"` | Yes |
| Stop, background | `claude stop <id>` | Yes |
| Stop, interactive | Flag the session; the next PreToolUse/PostToolUse hook replies `continue:false`. Label "Stops at next step" | Yes, if S1 confirms |
| Stop, prompt pending | Deny with `interrupt:true` | Yes |
| Send prompt to a live session | Copy the prompt to the clipboard and bring the session's app forward | Yes |
| Prompt via inbox socket | Message format is undocumented | Deferred |
| Change mode | Only a `setMode: acceptEdits` suggestion, with a pending prompt, session scope | Yes |
| Jump to terminal | Walk parent processes to the outermost `.app`, then open it. For Cursor or VS Code, also open `cwd` when the extension host's title names that folder | Yes |
| Jump to a background session | Write a `.command` file running `claude attach <id>` and open it in Terminal | Yes |
| Exact iTerm tab | Needs an Automation permission prompt | Deferred |

- **(g) Install and removal:** only by a button in the localhost editor, which shows the exact JSON first. User level by default, project level by choosing a folder. The edit preserves key order and all other hooks, writes a backup, and is atomic. Removal deletes only our handlers.
- **(h) Safety tiers:** section 3.9.

**8. macOS features.**

| Feature | How | Permission prompt |
|---|---|---|
| Installed apps | Scan `/Applications`, `/System/Applications`, their `Utilities`, `~/Applications`; NSBundle for ID and name | None |
| Dock apps | `NSUserDefaults` suite `com.apple.dock`, key `persistent-apps`. **Ignore `file-label`**: Cursor's reads "Grok Build" here | None |
| Icons | `iconForFile:` to 180 px PNG, disk cache keyed by path and mtime | None |
| Running and frontmost | `NSWorkspace` lists and notifications | None |
| Launch and switch | `openApplicationAtURL` with `activates=YES`, also for running apps | None |
| Volume, mute | CoreAudio default output, `VirtualMainVolume` and `Mute`, with listeners | None |
| Mic mute | `kAudioDevicePropertyMute`, input scope; fallback sets input volume to 0 and remembers the old value | None expected |
| Lock | `SACLockScreenImmediate` via `dlsym` (private); fallback `pmset displaysleepnow` | None |
| Clipboard | NSPasteboard | None |
| Shortcuts | `/usr/bin/shortcuts run <name>` | Depends on the shortcut |
| Play/pause, hotkeys, typing | Deferred | High friction |
| LAN listening | Firewall dialog when the phone listener first starts | **Yes**: click Allow |

The phone listener starts only once a device exists or pairing begins, so the dialog appears when it makes sense.

**9. Windows.** `platform.Platform` is the only seam. `windows.go` implements `OpenURL`, `OpenPath` and `Hostname`; all else returns `ErrUnsupported`. `make check` runs the Windows build.

**10. Config.** Section 3.7. Location is `os.UserConfigDir()/<Name>`, cache in `os.UserCacheDir()/<Name>`.

**11. Macros.** Section 3.8. **12. Design.** Section 4. **13. Testing.** Section 7. **14. Execution.** Section 5. **15. Name.** D2.

**Issues I added.**

- **16. PATH.** An app started by launchd has a minimal PATH, so `npm`, `go` and `claude` would not be found. Resolve it once at start with `/bin/zsh -lic 'printf "\n__P__%s" "$PATH"'` (5 s limit), then run steps with that PATH.
- **17. App Nap.** macOS can throttle a background app. Hold an `NSActivityUserInitiatedAllowingIdleSystemSleep` activity only while a phone is connected or an approval is pending.
- **18. Tiles that move cause wrong taps.** Session tiles keep their slot for life. Order is by start time and never by status.
- **19. Hidden text in commands.** Show control, zero-width and bidi characters as visible `\u202E`-style escapes.
- **20. Oversized approvals.** Input beyond 64 KB is cut. If cut, Approve is unavailable on the phone.
- **21. Agents intercepting themselves.** `-dev` mode refuses any path under `~/.claude`. All coding agents must run with `-dev` and `-data <temp dir>`.
- **22. Two agents running.** A second launch asks the first to open the editor, then exits.
- **23. Corporate proxy.** The hook's curl uses `--noproxy '*'`.
- **24. Sleep, wake or network change.** On wake, re-read addresses and refresh allowed hosts.

---

## 3. Architecture contract

### 3.1 Repository

```
go.mod  Makefile  .gitignore
cmd/deck/            composition root, flags, single instance
cmd/mockdeck/        dev-only server: serves web/ from disk, replays fixtures
cmd/fakehook/        dev-only scripted hook client
internal/brand/      Name, ID, bundle ID (only place)
internal/model/      all shared types + testdata/ fixtures (FROZEN after F1)
internal/platform/   interface, darwin.go (composes osx/*), windows.go, fake/
internal/osx/apps/   cgo: apps, icons, running, front, open
internal/osx/audio/  cgo: volume, mute, mic
internal/osx/shell/  cgo: main loop, menu, clipboard, lock, QR, activity
internal/store/      config, devices, migration, atomic writes, defaults
internal/auth/       pairing, signatures, nonces, limits, admin sessions
internal/hub/        state holder and SSE fan-out
internal/macro/      macro engine
internal/claude/     approvals, hook handler, tiers
internal/claudecli/  roster, stop, new, jump, hook install
internal/actions/    key press → effect
internal/httpd/      phone and admin servers, middleware
web/embed.go  web/shared/  web/phone/  web/admin/
packaging/           Info.plist template, LaunchAgent template
test/e2e/            black-box tests of the built binary
spike/               throwaway, deleted after S1
```

**Import rule:** every package may import `model`, `platform` and `brand`. Only `actions`, `httpd` and `cmd/deck` may import other internal packages.

### 3.2 Platform interface (`internal/platform/platform.go`)

```go
var ErrUnsupported = errors.New("unsupported on this system")

type App struct{ ID, Name, Path string }
type Audio struct{ Volume int; Muted, MicMuted, HasMic bool }
type EventKind int
const ( AppsChanged EventKind = iota; FrontChanged; AudioChanged; Woke )

type MenuItem struct{ ID, Title string; Checked, Disabled, Separator bool }
type UI interface { SetMenu(items []MenuItem); SetAttention(on bool) }

type Platform interface {
  OS() string                                  // "macos" | "windows"
  Run(ctx context.Context, ready func(UI), onMenu func(id string)) error // blocks the main thread
  Subscribe(func(EventKind))                   // called from any goroutine; must not block
  InstalledApps() ([]App, error)
  PinnedApps() ([]App, error)
  RunningApps() []App
  FrontApp() (App, bool)
  IconPNG(appPath string, px int) ([]byte, error)
  OpenApp(ctx context.Context, id string) error
  OpenPath(ctx context.Context, path, appID string) error // appID "" = default app
  OpenURL(ctx context.Context, url string) error
  Audio() (Audio, error)
  SetVolume(pct int) error
  SetMuted(on bool) error
  SetMicMuted(on bool) error
  Lock() error
  SetClipboard(text string) error
  RunShortcut(ctx context.Context, name string) error
  OwnerApp(pid int, cwd string) (app App, openCwd bool, err error)
  QRMatrix(text string) ([][]bool, error)
  Hostname() string                            // "name.local" or ""
  KeepResponsive(on bool)
  LoginItem() bool
  SetLoginItem(on bool) error
}
```

`OwnerApp` runs `ps -axo pid=,ppid=,command=`, walks parents, and takes the last ancestor whose path contains `.app/Contents/MacOS/`, cut at the first `.app`. `openCwd` is true when an ancestor's title contains `extension-host` and names `basename(cwd)`. Observed chains: `claude → zsh → login → iTermServer → iTerm.app` and `claude → Cursor Helper: extension-host (user) typescript → Cursor.app`.

### 3.3 Package APIs

```go
// store
func Open(dir string) (*Store, error)
func (s *Store) Config() (model.Config, int)              // value, revision
func (s *Store) SaveConfig(c model.Config, rev int) (int, error) // ErrConflict, *ValidationError
func (s *Store) Devices() []model.Device
func (s *Store) PutDevice(model.Device) error
func (s *Store) DeleteDevice(id string) error
func DefaultConfig(pinned []platform.App, hasClaude bool) model.Config
func Validate(model.Config) *ValidationError              // Path, Message

// auth
func NewPairing(clock func() time.Time) *Pairing
func (p *Pairing) New() (id, secretB64 string, exp time.Time)
func (p *Pairing) Status(id string) string                // waiting|paired|expired
func DeviceKey(secret []byte, deviceID string) []byte
func NewVerifier(lookup func(id string) ([]byte, bool), clock func() time.Time) *Verifier
func (v *Verifier) Verify(r *http.Request, body []byte) (deviceID string, err error)
func NewAdmin(clock func() time.Time) *Admin   // NewCode() string; Login(code) (token, bool); Check(token) bool
func NewLimiter(clock func() time.Time) *Limiter // Fail(ip); Blocked(ip) bool

// hub
func New() *Hub
func (h *Hub) SetLayout(model.Layout)
func (h *Hub) Update(func(*model.State))        // coalesced to one send per 50 ms
func (h *Hub) SetApprovals([]model.Approval)    // sent immediately
func (h *Hub) Subscribe(deviceID string) *Sub   // Sub.Next(ctx) (event string, json []byte, err error); Close()
func (h *Hub) Phones() int
func (h *Hub) OnPhones(func(n int))
func (h *Hub) Kick(deviceID string)

// macro
type Env struct{ Platform platform.Platform; Path string; Claude ClaudeRunner; LogDir string }
func New(Env, func(model.Run)) *Engine          // callback on every change
func (e *Engine) Start(m model.Macro, p *model.Project) (runID string, err error) // ErrBusy
func (e *Engine) Cancel(runID string) bool
func (e *Engine) Tail(runID string) (model.RunDetail, bool)

// claude
func NewBroker(opts Options) *Broker // Options{Phones func()int; Notify Notifier; Clock; Hold string; OnChange func([]model.Approval); OnSession func(SessionEvent)}
func (b *Broker) HandleHook(w http.ResponseWriter, r *http.Request, event string)
func (b *Broker) Decide(id string, d model.Decision) error  // ErrGone, ErrHold, ErrInvalid
func (b *Broker) RequestStop(sessionID string)
func (b *Broker) ReleaseAll()

// claudecli
func New(bin, path string, clock func() time.Time) *CLI
func (c *CLI) Roster(ctx) ([]Entry, error)
func (c *CLI) Stop(ctx, shortID string) error
func (c *CLI) StartBackground(ctx, cwd, name, prompt string) (id string, err error)
func DeepLink(cwd, prompt string) string
func AttachCommandFile(dir, bin, id string) (path string, err error)
func PlanInstall(settingsPath, hdrPath string, port int) (Plan, error)  // Plan{Before, After []byte; Added []string; Foreign []string}
func Install(p Plan) (backup string, err error)   // ErrChanged if the file moved on
func Uninstall(settingsPath string, port int) (removed int, err error)
func Status(settingsPath string, port int) (installed bool, foreign []string, err error)
```

### 3.4 Signing

Headers: `X-Deck-Auth: v1 <deviceId> <tsMillis> <nonceB64url> <hexsig>`

```
sig = HMAC-SHA256(key, "v1\n"+METHOD+"\n"+pathWithQuery+"\n"+ts+"\n"+nonce+"\n"+hex(SHA256(body)))
deviceKey = HMAC-SHA256(S, "deck-device-v1\n"+deviceId)
```

Base64url without padding everywhere. Nonce is 12 random bytes from `crypto.getRandomValues` (available on HTTP; `crypto.subtle` is not, so SHA-256 is plain JS). Window ±60 s. The client takes its clock offset from `/ping`. For pairing, `<deviceId>` in the header is the `pairId` and the key is `S`.

**Test vectors** (Go and JS must both pass):
- `S` = bytes 00..0f = `AAECAwQFBgcICQoLDA0ODw`
- `deviceId` = `d_0123456789abcdef` → key `-SXLJCEqeJMY_BXeRC3ztbmFhlFuBl4v0dD_A8TfAFQ`
- `POST /api/press`, ts `1798200000000`, nonce `AAECAwQFBgcICQoL`, body `{"rid":"r1","keyId":"k1","held":false}` → `d024657e7a90d07dcc4713d4b77c814233ea01f31a45723f2533ec971cfbfc42`
- `POST /api/pair`, same ts and nonce, key `S`, body `{"pairId":"p_1","name":"iPhone"}` → `99df613747c36b904e2de144895cb55f2199e72f3d18e8ac84ef8eb4508167dd`

### 3.5 Phone API (`:47800`)

Errors are `{"error":"<code>","message":"<sentence>"}`. Codes: `auth`, `clock` (adds `now`), `gone`, `hold`, `busy`, `invalid`, `limited`, `failed`. Body limit 64 KB.

| Method and path | Auth | Request → Response |
|---|---|---|
| GET `/`, `/s/*` | none | Page and static files |
| GET `/icon/{hash}.png` | none | PNG, `Cache-Control: public, max-age=31536000, immutable` |
| GET `/ping` | none, `Access-Control-Allow-Origin: *` | → `{"ok":true,"inst":"i_…","now":1798200000000}` |
| POST `/api/pair` | signed with `S` | `{"pairId","name"}` → `{"deviceId","name","inst"}`. The server generates `deviceId` as `d_` + 16 hex |
| GET `/api/events` | signed | SSE stream |
| POST `/api/press` | signed | `{"rid","keyId","held"}` → `{"status":"ok"\|"started"\|"busy","runId"?,"message"?}` |
| POST `/api/approval` | signed | `{"rid","id","decision":"allow"\|"always"\|"deny"\|"answer"\|"release","held","interrupt"?,"message"?,"suggestion"?:0,"answers"?:{}}` → `{"status":"ok"}` |
| POST `/api/session` | signed | `{"rid","sessionId","op":"jump"\|"stop"\|"ack"\|"prompt","held","promptId"?}` → `{"status":"ok","message"?}` |
| POST `/api/run/cancel` | signed | `{"rid","runId"}` → `{"status":"ok"}` |
| GET `/api/run?id=` | signed | → `{"id","status","error","exitCode","tail":["…"]}` (last 20 lines) |
| POST `/api/unpair` | signed | `{"rid"}` → `{"status":"ok"}` |

**SSE events** (`event: <name>`, one `data:` line of JSON):

```json
hello     {"inst":"i_1","name":"Sidekey","os":"macos","version":"0.1.0","now":1798200000000,"device":{"id":"d_1","name":"iPhone"},"keepAwake":true}
layout    {"rev":12,"profiles":[{"id":"main","name":"Main","apps":[],"pages":[{"id":"apps","name":"Apps","kind":"keys","keys":[KeyView]}]}],"prompts":[{"id":"pr1","name":"Run tests"}]}
state     {"rev":90,"front":"com.apple.Notes","running":["com.apple.Notes"],"audio":{"volume":38,"muted":false,"micMuted":false,"hasMic":true},"claude":{"installed":true,"roster":"ok"},"sessions":[Session],"runs":[Run]}
approvals {"rev":7,"items":[Approval]}
```

```
KeyView  {"id","slot":0-23,"label","icon":{"app":"/icon/ab12.png"}|{"symbol":"mic"}|{"text":"GO"},"kind":"app|url|macro|system|clipboard|shortcut|page|profile|claude.approvals|claude.new|claude.prompt","ref":"com.apple.Notes","hold":false}
Session  {"id","slot","name","project","kind":"interactive|background","status":"approval|question|waiting|busy|done|failed|idle","startedAt","stopping":false,"canStop":true}
Run      {"id","macroId","status":"running|ok|failed|cancelled","step":2,"steps":5,"label","endedAt"?}
Approval {"id","sessionId","session","project","kind":"tool|question|plan","tool":"Bash","title":"Run a command","body":"npm test","bodyKind":"command|diff|text|json","cwd","reason":"Run test suite","tier":"tap|hold","truncated":false,"always":[{"index":0,"label":"npm test"}],"questions"?:[{"question","header","multi":false,"options":[{"label","description"}]}],"agent"?:"Explore","createdAt","expiresAt"}
```

`KeyView` never includes scripts, paths, clipboard text or URLs. The phone picks the profile: pinned one, else the first whose `apps` contains `front`, else the first.

### 3.6 Admin API (`127.0.0.1:47801`)

Page at `/`. Auth is `Authorization: Bearer <token>`. The menu opens `http://127.0.0.1:47801/#c=<code>` (single use, 60 s). `POST /admin/login {"code"}` → `{"token"}`, kept in `sessionStorage`, 12 h life. Without a token the page says "Open the editor from the menu bar icon."

| Method and path | Purpose |
|---|---|
| GET `/admin/config` | `{"rev","config"}` |
| PUT `/admin/config` | `{"rev","config"}` → `{"rev"}`; 409 on conflict; 422 `{"path","message"}` |
| GET `/admin/apps` | `[{"id","name","icon","pinned"}]` |
| GET `/admin/path?p=` | `{"exists","dir"}` |
| POST `/admin/pair` | → `{"pairId","url","qr":"<svg…>","expiresAt"}` |
| GET `/admin/pair?id=` | `{"status","device"?}` |
| GET / PATCH / DELETE `/admin/devices[/{id}]` | List `{id,name,createdAt,lastSeen,online}`, rename, revoke |
| POST `/admin/macro/run`, `/admin/macro/cancel` | Test a macro; GET `/admin/macro/run?id=` for progress |
| GET `/admin/claude?scope=user\|project&dir=` | `{"found","version","installed","foreign":["…"],"policy":"ok\|blocked","hold"}` |
| POST `/admin/claude/plan`, `/install`, `/uninstall` | Plan returns `{"path","added","after"}`; install returns `{"backup"}` |
| GET / PUT `/admin/system` | `{"login":false,"addresses":["…"],"version"}` |
| POST `/admin/open` | From a second launch; `X-Deck-Control` token from the 0600 file `control.token`. Agent opens the editor |

### 3.7 Config (`config.json`, 0600)

```json
{"version":1,
 "settings":{"port":47800,"adminPort":47801,"followApp":true,"keepAwake":true,"extraHosts":[],
             "claude":{"hold":"handoff","claudePath":""}},
 "projects":[{"id":"web","name":"Web","path":"/Users/me/Work/web"}],
 "prompts":[{"id":"pr1","name":"Run tests","text":"Run the test suite and fix failures."}],
 "profiles":[{"id":"main","name":"Main","apps":[],"pages":[
   {"id":"apps","name":"Apps","kind":"keys","keys":[
     {"id":"k1","slot":0,"label":"Notes","icon":{"type":"auto"},"hold":false,
      "action":{"type":"app","app":"com.apple.Notes"}}]},
   {"id":"claude","name":"Claude","kind":"sessions","keys":[]}]}],
 "macros":[{"id":"m1","name":"Start web","project":"web","icon":{"type":"symbol","value":"run"},"steps":[]}]}
```

IDs match `^[a-z0-9_-]{1,32}$` and are unique per list. At most 8 profiles, 10 pages per profile, 64 macros, 30 steps.

**Files:** `config.json`, `devices.json` (keys, 0600), `hook.hdr` (0600, one line `X-Deck-Hook: <token>`), `control.token` (0600), `logs/`. Write to a temp file in the same folder, `fsync`, rename; keep the previous copy as `.bak`. `version` drives `migrate(n→n+1)`; a newer version than known refuses to start with a clear message.

**First run:** page "Apps" with up to 20 Dock apps in slots 0–19, then mic mute, volume down, volume up, lock in 20–23. Page "Claude" if `claude` is found.

**Actions:** `app{app}`, `url{url}` (http, https or a custom scheme; never `file:` or `javascript:`), `macro{macro}`, `system{op}` with `volume.up|volume.down|volume.mute|mic.mute|lock` (volume steps 6), `clipboard{text}`, `shortcut{name}`, `page{page}`, `profile{profile}` (phone-side only), `claude.approvals`, `claude.new{project,prompt,mode:"terminal"|"background"}`, `claude.prompt{prompt}` (phone asks which session). `input.keys` and `input.text` are reserved names; validation rejects them with "Not available in this version".

### 3.8 Macro engine

| Step | Fields |
|---|---|
| `app.open` | `app`, `wait`: `none\|running\|front` |
| `path.open` | `path`, `app?` |
| `url.open` | `url` |
| `shell` | `script`, `cwd?`, `detach?`, `unlessPort?` (skip the step if that port already answers) |
| `wait.port` / `wait.http` / `wait.app` | `port` / `url` (any status below 500) / `app` |
| `delay` | `ms`, at most 60000 |
| `clipboard.set`, `shortcut.run`, `system`, `claude.new` | As the matching action; `system` also accepts `op:"mic.mute","value":true` |

Common fields: `label`, `timeoutMs` (default 30000; `shell` 600000), `onError`: `stop` (default) or `continue`. Waits poll every 250 ms.

- **Variables:** `${project.path}` and `${project.name}` are substituted in `path`, `cwd`, `url`, `text`, `prompt` only. **Never in `script`**, which receives `DECK_PROJECT_PATH` and `DECK_PROJECT_NAME` as environment variables. The phone supplies no values at all.
- **Shell:** `/bin/zsh -c <script>` with the resolved PATH, `CLAUDE*` variables removed, own process group. Output keeps the last 200 lines in memory.
- **Cancel:** SIGTERM to the group, SIGKILL after 3 s. `detach` steps use `setsid`, log to `logs/<macro>-<step>.log`, and survive cancel.
- **Concurrency:** one run per macro, four in total. Pressing a running macro returns `busy`; holding it cancels.
- **Hold default:** the editor turns on hold for any macro with a `shell` step. The server rejects a hold key sent without `held:true`.
- Results stay on the key until the next press or 10 minutes.

**Starter templates:** project start-up, run tests, build, git status, git pull, git commit all and push (hold), start of day, meeting mode, snippet, new Claude session, canned prompt.

### 3.9 Claude module

**Hook command**, one per event (`<E>` event, `<M>` curl limit):

```
/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m <M> -H 'Content-Type: application/json' -H @'<data>/hook.hdr' -H "X-Deck-Ppid: $PPID" -H "X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT" --data-binary @- 'http://127.0.0.1:47801/hook/v1/<E>'; exit 0
```

| Event | Matcher | `-m` / `timeout` | Use |
|---|---|---|---|
| PermissionRequest | `*` | 590 / 600 | Decision |
| PreToolUse, PostToolUse, PostToolUseFailure | `*` | 3 / 5 | Busy, clear pending, stop flag |
| UserPromptSubmit, Stop, StopFailure, Interrupt, SessionStart | omitted | 3 / 5 | Status |
| Notification | `permission_prompt\|elicitation_dialog` | 3 / 5 | "Waiting at computer" |
| SessionEnd | omitted | 1 / 2 | Remove |

Entry shape: `{"matcher":"*","hooks":[{"type":"command","command":"…","timeout":600}]}`. Our handlers are recognised by the substring `127.0.0.1:<adminPort>/hook/v1/`.

**Input fields used** (verified in the docs): `session_id`, `cwd`, `hook_event_name`, `permission_mode`, `tool_name`, `tool_input`, `permission_suggestions`, `agent_id`, `agent_type`, `prompt`, `notification_type`, `message`, `reason` (SessionEnd), `error` (StopFailure), `source` and `reason` (Interrupt), `background_tasks` (Stop). PermissionRequest has **no `tool_use_id`**. Body limit 8 MB. Never store `transcript_path` or `last_assistant_message`.

**Exact replies.** Anything else is `200` with an **empty body**; stray text would be added to Claude's context on some events.

```json
allow      {"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}
always     {"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedPermissions":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"npm test"}],"behavior":"allow","destination":"session"}]}}}
deny       {"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Denied from phone","interrupt":false}}}
answer     {"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedInput":{"questions":[…original…],"answers":{"Which framework?":"React"}}}}}
plan ok    {"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedInput":{…original tool_input…}}}}
stop (Pre) {"continue":false,"stopReason":"Stopped from phone","hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Stopped from phone"}}
stop (Post){"continue":false,"stopReason":"Stopped from phone"}
```

Multi-select answers join labels with commas.

**"Always" rules:** offer only suggestions with `type:"addRules"` and `behavior:"allow"`, or `type:"setMode"` and `mode:"acceptEdits"`. The server rewrites `destination` to `session`. Any other mode is dropped. Always needs a hold and shows the exact rule text.

**Approval states:** `pending` → exactly one of `allowed`, `denied`, `released` (timeout, handoff, menu), `gone`. One mutex; the second answer gets 410 `gone`. ID is 16 random bytes, single use. `gone` triggers on any of:
- the curl connection closes
- PostToolUse or PostToolUseFailure with the same session, tool and input hash
- UserPromptSubmit, Stop, StopFailure, Interrupt or SessionEnd for that session (without `agent_id`)

After release, the session shows `waiting` ("Waiting at computer").

**Tier `tap`** (everything else is `hold`):
- `Read`, `Glob`, `Grep`, `WebSearch`
- `Edit` or `Write` with a path inside `cwd` and no path segment starting with `.`
- `Bash` with a single simple command: none of `; & | < > $ \` ( )` or newline, and matching `ls`, `pwd`, `cat`, `head`, `tail`, `wc`, `git status|diff|log|show|branch`, `npm|pnpm|yarn|bun test`, `npm|pnpm|yarn|bun run test|lint|build|typecheck`, `go test|vet|build`, `cargo test|check|build`, `pytest`, `make test`
- Questions and plan approvals

**Session status**, first match wins: pending tool approval → `approval`; pending question or plan → `question`; roster `waiting` or a Notification → `waiting`; roster `busy` or background `working` → `busy`; StopFailure or `failed` → `failed`; Stop since the last prompt and not acknowledged (30 min limit) → `done`; else `idle`.

**Roster:** `claude agents --json --all`, 5 s limit, only while a phone is connected. Runs on connect, 1 s after a burst of hook events, and every 10 s (4 s if hooks are not installed).

### 3.10 Security rules (each gets a test)

1. The LAN port serves no admin or hook route (404).
2. Any `/api/*` request without a valid signature gets 401 and has no effect.
3. A reused nonce, a timestamp beyond ±60 s, or a changed body gets 401.
4. A `Host` outside {own private IPs, `<name>.local`, `localhost`, `127.0.0.1`, `extraHosts`} with the right port gets 403.
5. Any request with an `Origin` not equal to its own host gets 403, except `/ping`. Admin also requires `Sec-Fetch-Site` to be absent, `same-origin` or `none`.
6. The LAN port refuses connections whose remote or local address is not private or loopback.
7. A pairing secret works once and dies after 2 minutes.
8. 10 auth failures in a minute from one IP gives 429 for 60 s.
9. Revoking a device closes its stream within 1 s, and its next request gets 401.
10. The phone API has no field that carries a command, path, URL or script. Unknown JSON fields get 400.
11. An approval ID works once. A `hold` item without `held:true` gets 409 `hold`. A truncated item cannot be allowed.
12. Loopback alone is not trusted: admin without a token gets 401; hooks without `X-Deck-Hook`, or with an `Origin` header, get 403.
13. CSP on both pages: `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; media-src 'self'; connect-src 'self' http://<name>.local:<port>; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`. Plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`.
14. No `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `eval` or inline handlers in `web/` (grep test).
15. At most 3 streams per device, 8 in total.
16. Secrets, prompts and commands are never written to the log.

---

## 4. Design specification

**What makes it distinctive:** it is a control panel, not a dashboard. Keys are matte solid tiles separated by thin black seams, filling the whole screen, and every state speaks through one physical metaphor: a lamp on the key's top edge. There are no cards, badges, spinners, toasts or gradients.

### 4.1 Tokens (`web/shared/tokens.css`)

| Token | Hex | On black / on key | Use |
|---|---|---|---|
| `--bg` | `#000000` | | Page |
| `--key` | `#1C1C1C` | | Key, input |
| `--down` | `#3A3A3A` | | Pressed |
| `--well` | `#0A0A0A` | | Empty slot, code area |
| `--line` | `#2E2E2E` | | 1 px separators |
| `--text` | `#F4F4F2` | 19.1 / 15.5 | Main text, neutral lamp |
| `--dim` | `#A6A6A2` | 8.6 / 7.0 | Secondary text |
| `--faint` | `#8A8A86` | 6.1 / 4.9 | Disabled, hints |
| `--accent` | `#FF8A1F` | 8.9 / 7.2 | **Only** "needs you" and the primary button |
| `--ok` | `#3CCB7F` | 10.0 / 8.2 | Success |
| `--bad` | `#FF6257` | 7.1 / 5.8 | Failure |
| `--busy` | `#6FB1FF` | 9.4 / 7.6 | Working |

Text on accent, ok or bad fills is `#000000` (8.9, 10.0, 7.1). The accent never decorates.

- **Font:** `system-ui, -apple-system, "Segoe UI", Roboto, sans-serif`; code `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`.
- **Type (px/line, weight):** key label 12/14 600; strip 13/16 600; body 16/22 400; title 20/26 650; code 14/20 400; big button 18/22 650. Numbers use `tabular-nums`. Sentence case only. No letter-spacing.
- **Spacing:** 4, 8, 12, 16, 24, 32, 48. **Radius:** keys, buttons, inputs 6; nothing larger. **Shadows, blur, gradients, opacity layers:** none, except disconnected dimming.

### 4.2 Phone grid

- Root is `100dvh`, a column: strip, pager, page marks. `viewport-fit=cover`.
- Portrait: strip 44, marks 24, side padding 12, gap 6, `repeat(4,1fr)` × `repeat(6,1fr)`.
- Landscape (`orientation: landscape`): strip 36 with page marks inside it, gap 6, 6 × 4, side padding `max(12px, env(safe-area-inset-left/right))`.
- Bottom padding `max(8px, env(safe-area-inset-bottom))`; top `env(safe-area-inset-top)`.
- Keys fill their cell and need not be square. Computed cells: iPhone SE 83×75, iPhone 15 88×92 in Safari and 88×110 from the home screen, Android 360 80×89, landscape 98–117×62–80.
- Tablets: the same grid, maximum width 720 portrait and 1080 landscape, centred.

### 4.3 Key anatomy

- **Lamp:** 3 px bar flush to the top edge, inset 8 px left and right, square ends.
- **App icon:** 48% of the smaller key side, centred horizontally, 10 px below the lamp area. **Symbols:** 28 px, stroke 2.
- **Label:** bottom, centred, one line, ellipsis, 8 px side and 7 px bottom padding. If the key is under 76 px tall, icon is 28 px.
- **Session key:** no icon. Label top-left under the lamp, 13/16 600, two lines; project name bottom-left, 11/14 `--dim`; status word above it, 11/14 in the status colour.

| State | Fill | Lamp | Other |
|---|---|---|---|
| Idle | `--key` | none | |
| App running | `--key` | `--text`, 12 px wide, centred | |
| App frontmost | `--key` | `--text`, full width | |
| Toggle on (mic muted, sound muted) | `--text` | none | Icon and label `#000` |
| Pressed | `--down` | unchanged | Applied on touch-down, no transition |
| Sent, awaiting reply over 150 ms | `--key` | `--dim`, full width | |
| Macro running | `--key` | `--busy`, one segment per step, 2 px gaps, filled as done | Label becomes the step label |
| Success | `--key` | `--ok`, full width | Simple actions show it for 600 ms; macros keep it |
| Failed | `--key` | `--bad`, full width | Label shows the reason for 3 s; tapping a failed macro opens its output |
| Hold in progress | `--down` | `--accent`, grows left to right over 600 ms | Label "Keep holding"; early release shows "Hold to run" for 1.2 s |
| Disabled | `--well` | none | Icon and label `--faint` |
| Empty | `--well` | none | Not focusable |
| Disconnected | all content at 35% opacity | | Presses ignored |

**Session status:** `approval` and `question` fill the **whole key** with `--accent`, text `#000`, words "Approve?" / "Question". `waiting`: accent lamp, "At computer". `busy`: busy lamp, "Working". `done`: ok lamp, "Done". `failed`: bad lamp, "Error". `idle`: no lamp, "Idle". Colour is always paired with a word.

**Approvals key:** accent fill with the count as a 28 px number when above zero; otherwise idle with "Nothing waiting".

### 4.4 Strip and connection

- Left: profile name with a `next` symbol; tap opens the profile list (follow app, or pin one). Right: connection text.
- Connected: nothing shown, silence means healthy. Reconnecting after 1 s: "Reconnecting" in `--dim`. After 10 s: "Can't reach MacBook" in `--bad`; tap opens a sheet: same Wi-Fi, computer awake, app running, and a Retry button.
- When approvals are pending on another page, the strip becomes a full-width accent bar: "2 waiting for you". Tap opens the first.
- Page marks: a 16×3 px bar per page, current `--text`, others `--line`.

### 4.5 Approval screen (full screen, not a dialog)

Top to bottom:
1. Strip: back symbol, session name, "1 of 3" when several.
2. Title 20 px: "Run a command", "Edit a file", "Use github: create_issue". Under it project and folder in `--dim`, then Claude's description, prefixed "Claude says:".
3. **Body:** `--well`, code font, wraps, scrolls inside itself. Diffs show removed lines `--bad` with `-`, added lines `--ok` with `+`. While content is below the fold, a bar reads "14 more lines" and **Approve stays disabled until the end has been reached**.
4. Secondary row: "Always allow in this session" (hold; shows the rule), "Answer at computer".
5. Buttons, 64 px tall: **Deny** on the left, 38% width, `--key` with `--bad` text. A 24 px gap. **Approve** on the right filling the rest, `--accent` with black text. Tier `hold` reads "Hold to approve" and fills with `--text` from the left over 600 ms.

- Both buttons ignore touches for the first 400 ms after appearing, and after the item changes.
- Long-press Deny (600 ms) = "Deny and stop Claude".
- After an answer: one line, "Approved" or "Denied", for 500 ms, then the next item or back to the deck.
- Answered elsewhere: "Answered at the computer", buttons removed, auto-close after 1.5 s.
- **Questions:** each option is a full-width row, 56 px minimum, label plus description. Single choice submits on tap when there is one question; otherwise a "Send answers" button. **Plans:** plain text body, "Approve plan" and "Keep planning".

**Session sheet** (tap a session key without a pending item): name, project, status, then rows: Bring to front, Send a prompt (list of canned prompts; note "Copies the prompt. Paste it in the session."), Stop (hold).

### 4.6 Pairing on the phone

Black page. "Connecting to MacBook", then the deck. On failure one sentence and one action: "This code has expired. Click New code on the computer and scan again." Unpaired visit: "Open Sidekey on your computer and choose Connect a phone." After first pairing, one dismissible line: "Add to your home screen for full screen", opening a two-step help sheet.

### 4.7 Motion

- Touch-down: 0 ms. Release: 120 ms ease-out to the idle fill.
- Lamp colour: 120 ms. Hold fill: 600 ms linear.
- Sheets and the approval screen: 160 ms, 12 px upward slide with fade; close 120 ms.
- Nothing loops. Nothing moves on its own.
- `prefers-reduced-motion`: no slides; fades 80 ms; the hold fill stays because it is information.

### 4.8 Touch rules

`touch-action: manipulation` globally, `pan-x` on the pager, `pan-y` in the body area; `user-select: none`, `-webkit-touch-callout: none`, `-webkit-tap-highlight-color: transparent`; `overscroll-behavior: none` and `position: fixed` on the body, which also stops pull-to-refresh; `contextmenu` and `gesturestart` prevented. Visual press on `pointerdown`; send on `pointerup` if movement is under 10 px; `pointercancel` cancels. Every key is a real `<button>` with an `aria-label` including its state; focus outline 2 px `--text`.

### 4.9 Symbols (24×24, no fill, stroke 2, butt caps, miter joins)

```
mic      M9 4h6v9H9z M6 11v2a6 6 0 0 0 12 0v-2 M12 19v3
mic-off  M9 4h6v9H9z M6 11v2a6 6 0 0 0 12 0v-2 M12 19v3 M4 3l16 18
vol-down M4 9h4l5-4v14l-5-4H4z M16 12h5
vol-up   M4 9h4l5-4v14l-5-4H4z M16 12h5 M18.5 9.5v5
vol-mute M4 9h4l5-4v14l-5-4H4z M16 9.5l5 5 M21 9.5l-5 5
lock     M5 11h14v9H5z M8 11V8a4 4 0 0 1 8 0v3
run      M7 4l12 8-12 8z
stop     M6 6h12v12H6z
terminal M3 5h18v14H3z M7 9l3 3-3 3 M12 15h5
check    M4 12l5 5L20 6
cross    M6 6l12 12 M18 6L6 18
next     M9 5l7 7-7 7
back     M15 5l-7 7 7 7
link     M14 4h6v6 M20 4l-9 9 M11 5H5v14h14v-6
clip     M6 5h12v16H6z M9 3h6v4H9z
folder   M3 6h6l2 3h10v10H3z
branch   M7 4v16 M7 14c0-4 10-2 10-7 M17 7V4
test     M9 3h6 M10 3v6L5 20h14L14 9V3
day      M12 8a4 4 0 1 0 0 8a4 4 0 0 0 0-8z M12 2v3 M12 19v3 M2 12h3 M19 12h3
meet     M3 7h12v10H3z M15 11l6-4v10l-6-4z
plus     M12 4v16 M4 12h16
grid     M4 4h7v7H4z M13 4h7v7h-7z M4 13h7v7H4z M13 13h7v7h-7z
ask      M8 8a4 4 0 1 1 5 4c-1 .5-1 1-1 2 M12 17v3
warn     M12 4l9 16H3z M12 10v5 M12 16.5v2
phone    M7 2h10v20H7z M11 18h2
adjust   M4 7h10 M18 7h2 M16 4v6 M4 17h2 M10 17h10 M8 14v6
```

### 4.10 Desktop editor (same tokens, minimum width 960)

- **Left rail, 200 px:** Layout, Macros, Phones, Claude, Settings. Text only; the current item has a 3 px lamp on its left edge.
- **Layout:** centre is the phone page at real proportions (4×6), pages as tabs above, profiles in a dropdown. Right panel, 320 px: the selected key's fields, or the library when nothing is selected (Apps with search, Actions, Macros, Starters).
- **Drag:** library to slot places; key to key **swaps**; key out of the grid removes. Drop target shows a 2 px `--text` outline. Keyboard: arrows move selection, Alt+arrows move the key, Delete removes.
- **Saving:** automatic, 400 ms after the last change; "Saved" in the header. Undo with Cmd+Z, 50 steps in memory. Conflict: "Changed in another window. Reload."
- **Macros:** list on the left; steps as numbered rows, one line each, expanding on click to their fields; drag to reorder; "Add step" menu; "Test" shows progress on each row's left lamp and the output below.
- **Phones:** QR at 240 px, black modules on a white square with a 4-module quiet zone, the URL as text, a countdown; below it the device list with last seen, rename and Remove.
- **Claude:** status sentence, scope choice, "Show what will be added" with the exact JSON, then "Turn on". When on: "Turn off", and the hold policy as two plain-language choices. If another tool also answers prompts: "Logi Options+ also answers permission prompts. If phone answers are slow, turn it off there."
- **Settings:** start at login, follow the front app, keep phone awake, addresses, version.

---

## 5. Tasks for coding agents

**Rules for every agent:** touch only owned files. Do not change `internal/model`, `internal/platform/platform.go` or `web/shared` after F1. No new modules. Do not commit; the coordinator commits. Always run with `-dev -data "$(mktemp -d)"`. Never read or write `~/.claude`. Never start a Claude session. If a contract seems wrong, stop and report.

### Phase 0

**S1. Claude spike** (coordinator only; needs the user's yes, because it starts a real session and uses quota)
- *Owns:* `spike/`, `docs/claude-spike.md`.
- *Setup:* `spike/sandbox/` with `.claude/settings.local.json` and a small stdlib server that logs, holds and replies on command. In tmux: `claude --setting-sources project,local --permission-mode manual --model haiku`. This excludes the user's Logitech hook. Managed hooks still run.
- *Questions:*

| | Question | If yes | If no |
|---|---|---|---|
| a | Is the dialog visible and answerable while the hook is held? | default `hold:"race"` | keep `handoff` |
| b | After a terminal answer, does curl's connection close? | nothing | the event-based `gone` rules carry it |
| c | With one hook allowing at once and another hanging 60 s, does the allow apply at once? | nothing | the Claude page's Logitech warning becomes prominent and suggests turning it off |
| d | Does PermissionRequest fire for `AskUserQuestion`, and does `answer` work? | nothing | U2 hides the question UI; show "Question at computer" |
| e | Does `continue:false` on PreToolUse stop an interactive session? | nothing | `canStop:false` for interactive sessions |
| f | Is an unreachable agent silent with `curl …; exit 0`? | nothing | report before C2 |
| g | Does `session_id` equal the roster ID, and `$PPID` the roster `pid`? What is `CLAUDE_CODE_ENTRYPOINT` in a terminal and in Cursor? | use for per-session hold | match on `cwd`; ignore entry |
| h | Does it work in Cursor? (User opens the sandbox folder there) | nothing | document the limit |

- *Affected later tasks:* only constants and flags in C1 and U2. **No task waits on S1**, since both outcomes are built.

**F1. Foundation**
- *Goal:* freeze every contract.
- *Owns:* `go.mod`, `Makefile`, `.gitignore`, `internal/brand`, `internal/model`, `internal/platform/platform.go`, `internal/platform/windows.go`, `internal/platform/fake`, `web/embed.go`, `web/shared` (`tokens.css`, `symbols.js`, `sha256.js`, `sign.js`, `dom.js`), `cmd/mockdeck`, placeholder `index.html` files.
- *Contracts:* 3.1–3.7, 4.1, 4.9. Fixtures in `model/testdata`: one JSON file per event and per approval kind.
- *mockdeck:* serves `web/` from disk on `127.0.0.1:47900` (phone at `/`, editor at `/admin/`), accepts any signature, replays fixtures, answers actions after 300 ms; keys `1`–`5` in its terminal inject an approval, question, disconnect, macro run and failure.
- *Make targets:* `build`, `test`, `check` (vet, test, Windows build, banned-pattern grep, size check), `app`, `mock`.
- *Accept:* `make check` passes; the vectors in 3.4 pass in Go, and in JS at `/admin/vectors.html` under mockdeck.

**Integration gate 1:** coordinator reviews F1 and commits. Contracts are frozen.

### Phase 1 (all in parallel after F1)

| ID | Title | Owns | Implements | Must not | Acceptance |
|---|---|---|---|---|---|
| D1 | Apps | `internal/osx/apps` | Installed, pinned, running, front, icon, open app/path/URL, events | Use `file-label`; use `activate`; request permissions | `go test ./internal/osx/apps`: finds Notes, icon is a 180 px PNG, pinned list is not empty. A manual test brings Notes forward twice |
| D2 | Audio | `internal/osx/audio` | Volume, mute, mic, listener | Capture audio | Test sets and restores volume and mic mute; the listener fires; compares with `osascript -e 'get volume settings'` |
| D3 | Shell | `internal/osx/shell` | Main loop, menu, clipboard, lock, QR, activity, login item | Call AppKit off the main thread; run lock in tests | QR matrix decoded by `CIDetector` equals the input for 20 URLs; the menu shows in a small test program |
| A1 | Auth | `internal/auth` | 3.4, rules 2, 3, 7, 8 | Log secrets | Table tests plus vectors; time through `testing/synctest` |
| A2 | Store | `internal/store` | 3.7 | Import `osx` | Round trip, conflict, crash between write and rename, refusal of newer versions, default layout from 17 Dock apps |
| A3 | Hub | `internal/hub` | 3.5 events | Queue per client; keep only the latest of each event | Slow client never blocks; coalescing; `go test -race` |
| M1 | Macro engine | `internal/macro` | 3.8 | Interpolate into `script` | Every step on the fake platform; cancel kills a `sleep` child; a project path containing `"; touch x` has no effect |
| C1 | Approvals | `internal/claude` | 3.9: replies, states, tiers, status events | Return a non-empty body except the exact replies | Golden files for each reply; every `gone` trigger; double answer; 45 s and 580 s expiry under `synctest`; at least 40 tier cases |
| C2 | Claude CLI | `internal/claudecli`, `cmd/fakehook` | Roster, stop, new, jump file, install | Resolve the user's home itself; write outside the given path | Tests in temp dirs with a copy shaped like the user's file (10 Logitech hooks): install then uninstall gives identical bytes; invalid JSON is refused; a symlink is followed; a file changed after planning is refused |
| U1 | Phone deck | `web/phone/index.html`, `app.css`, `app.js`, `net.js`, `pair.js`, `deck.js`, `awake.js`, `awake.mp4` | 4.2–4.4, 4.6–4.8, issue 5 | Build approval screens; use `innerHTML`, any library, or colours outside the tokens | Under mockdeck in Chrome at 375×553, 393×852, 360×640, 852×343: no scrollbars, every state in 4.3 reachable, reconnects after a mock restart. `awake.mp4` under 4 KB, made once with the local ffmpeg |
| U2 | Phone sheets | `web/phone/approval.js`, `session.js`, `sheets.css` | 4.5 | Edit U1's files | Mockdeck injects each kind; Approve blocked until scrolled to the end; 400 ms guard; hold works; `gone` handled |
| U3 | Editor shell | `web/admin/index.html`, `admin.css`, `admin.js`, `api.js`, `phones.js`, `claude.js`, `settings.js` | 4.10 except Layout and Macros | | Mockdeck: pair, rename, revoke, plan, turn on and off |
| U4 | Layout editor | `web/admin/layout.js`, `layout.css` | 4.10 Layout | Edit U3's files | Place, swap, remove, undo, keyboard moves; autosave sends one request per burst |
| U5 | Macro editor | `web/admin/macros.js`, `macros.css`, `starters.js` | 4.10 Macros, starters in 3.8 | Edit U3's files | Create each starter, reorder, test-run progress, 422 errors shown on the field |

Module entry points, fixed so files join without edits:
- `approval.js` exports `mountApproval(root, {items, act, close})`
- `session.js` exports `mountSession(root, {session, prompts, act, close})`
- `layout.js`, `macros.js`, `phones.js`, `claude.js`, `settings.js` each export `mount(root, {api, config, save})`
- U1's `app.js` and U3's `admin.js` import these paths. F1 creates them as stubs, and U2, U4 and U5 replace them.

### Phase 2 (in order)

**H1. HTTP servers and actions.** *Owns* `internal/httpd`, `internal/actions`. *Depends on* A1, A2, A3, M1, C1, C2. Implements 3.5, 3.6 and all rules in 3.10 with one named test per rule (`TestRule01…TestRule16`). Static files are gzipped once at start; the name replaces `%NAME%` in the HTML. Must not hold business logic belonging to other packages. *Accept:* `go test -race ./internal/httpd ./internal/actions`.

**I1. Assembly.** *Owns* `cmd/deck`, `internal/platform/darwin.go`. *Depends on* H1, D1–D3. Flags: `-dev`, `-data`, `-lan=on|off`, `-fake`, `-version`. Wires events to the hub, PATH resolution, single instance, session building (roster plus hooks), KeepResponsive, wake handling. Under `-dev`, any settings path under `~/.claude` is refused. *Accept:* `make build && ./bin/deck -dev -fake -lan=off` serves both pages; a second launch opens the editor and exits; Ctrl-C releases held approvals within 1 s.

**B1. Packaging.** *Owns* `packaging`. Parallel with I1. `make app` produces an ad-hoc signed `.app` with `LSUIElement`. *Accept:* opens from Finder, menu shows, `codesign --verify` passes.

### Phase 3

**T1. End-to-end tests.** *Owns* `test/e2e`. *Depends on* I1. Starts the real binary with `-dev -fake`, pairs, streams, presses, approves through `fakehook` running **the exact installed command string via `sh -c`**. Covers agent killed mid-hold, answer in both orders, revoke, retry with the same `rid`. *Accept:* `make e2e`.

**V1. Budgets and visual check** (coordinator). Section 7.

**R1. Fix pass.** One agent per reported defect, with named files.

**Integration order:** F1 → (D1, D2, D3, A1, A2, A3, M1, C1, C2) and (U1, U3, then U2, U4, U5 against the stubs) → H1 → I1 + B1 → T1 → V1 → R1. Run at most four agents at once, Go tasks before UI if limited.

**Git (needs the user's yes):** `git init`, first commit of the planning notes, then one commit per gate: F1, Phase 1 Go, Phase 1 UI, Phase 2, Phase 3. Only the coordinator commits.

---

## 6. Milestones

1. **M1, after I1:** scan the QR code; Dock apps appear on the phone; launch and switch apps; volume, mic mute, lock; layouts follow the front app.
2. **M2:** edit the layout and build macros on the computer; run project start-up from the phone; tests show green or red on the key.
3. **M3:** see all Claude sessions; approve, deny and answer questions in the **sandbox project**.
4. **M4:** the user turns Claude on for real with one button, start at login, app bundle, budgets met.

The UI can be tried against fake data before M1 with `make mock`.

---

## 7. Verification

- **Unit (fakes, `-race`):** everything except `osx/*`; time-dependent code uses `testing/synctest`.
- **macOS packages:** real calls on this Mac, restoring state afterwards. Lock is checked by hand.
- **HTTP and SSE:** `httptest` for the 16 rules; then the black-box e2e suite.
- **Claude, no session:** `fakehook` replays fixtures through the exact curl command.
- **Claude, real:** the S1 sandbox against the finished agent, `-dev`, project-level settings only: approve, deny, always, question, plan, stop, agent killed mid-hold. Then one Cursor check by the user.
- **Phone UI:** Chrome at the four sizes plus the real phone: rotation, lock and unlock, Wi-Fi off and on, home-screen icon, keep-awake for 10 minutes, double-tap zoom, pull-to-refresh, VoiceOver labels.
- **Budgets:** binary under 10 MB (`-trimpath -ldflags "-s -w"`); phone page files under 50 KB in total before compression, excluding app icons; idle CPU under 0.1% over 5 minutes with no phone and under 1% with one connected; memory under 60 MB.
- **Security review** of `auth`, `httpd`, `claude`, `claudecli` before M4.


---

## 10. Foundation details

Where this section conflicts with sections 1–9, this section wins.

### 10.0 Corrections to earlier sections

| # | Correction | Why |
|---|---|---|
| A | Platform composition moves out of `internal/platform`. `internal/platform/darwin.go` and `windows.go` become `internal/native/native_darwin.go` and `internal/native/native_windows.go` | `osx/*` imports `platform`, so `platform` importing `osx/*` would be an import cycle |
| B | mockdeck uses **two ports**: phone `127.0.0.1:47900`, admin `127.0.0.1:47901` | Same URL paths as the real servers, so files need no changes |
| C | `/ping` returns an extra `"local":"name.local"` (or `""`) | The phone page otherwise cannot know which `.local` name to try |
| D | `hello` gains `"host":"MacBook"` (`Hostname()` without `.local`; `"your computer"` if empty) | Needed for "Can't reach …" |
| E | `layout` gains `"followApp":true` | The phone needs it to choose a profile |
| F | Key IDs are unique across the **whole config**, not per list | `/api/press` sends only `keyId` |
| G | The admin server also serves `GET /icon/{hash}.png`, no auth | `<img>` cannot send a header |
| H | `POST /admin/claude/plan` returns an extra `"id"`; install takes `{"planId"}` | Guarantees that what was shown is what is written |
| I | New shared file `web/shared/press.js` | Tap and hold are needed by both U1 and U2 |
| J | Vector page is `http://127.0.0.1:47901/vectors.html` and does not ship | It lives in `cmd/mockdeck` |
| K | QR SVG is shown with `img.src = 'data:image/svg+xml,' + encodeURIComponent(qr)` | `innerHTML` is banned |
| L | F1 also creates `cmd/brandinfo`, `cmd/deck/main.go` (placeholder), `internal/native`, `internal/osx/*/doc.go`, `test/e2e/doc.go` | Keeps every build green before later tasks |

**Ownership after F1:** I1 takes `cmd/deck` and `internal/native/native_darwin.go`. D1–D3 take their `internal/osx/*` folder including `doc.go`. T1 takes `test/e2e`. U1 and U3 take their `index.html`. All other F1 files are frozen.

### 10.1 `internal/brand/brand.go`

```go
package brand

const (
	Name        = "Sidekey"             // shown to users; also the config and cache folder name
	ID          = "sidekey"             // file names, log prefix
	BundleID    = "local.sidekey"       // app bundle
	LaunchAgent = "local.sidekey.agent" // LaunchAgent label
	Version     = "0.1.0"
)
```

`cmd/brandinfo/main.go` prints exactly these lines, for shell `eval`:

```
NAME='Sidekey'
ID='sidekey'
BUNDLE_ID='local.sidekey'
LAUNCH_AGENT='local.sidekey.agent'
VERSION='0.1.0'
```

### 10.2 `go.mod`

```
module deck

go 1.27
```

No `toolchain` line, no `require`, no `go.sum`. Do not use `encoding/json/v2` or `jsontext`.

### 10.3 `internal/model`

Files: `model.go` (helpers), `config.go`, `wire.go`, `requests.go`, `admin.go`, `hook.go`, `model_test.go`.

**Rules**
- JSON names are exactly those in the tags below. Times are Unix milliseconds in `int64`.
- Tagged unions are **one flat struct** with a `Type` field and every variant's fields as `omitempty`. No interfaces, no custom unmarshalling. `store.Validate` (task A2) checks that each type has its required fields and no others.
- All slices use `List[T]`, so an empty list is always `[]` and never `null`.
- `model` holds no validation beyond `ValidID`.

```go
// model.go
type List[T any] []T
func (l List[T]) MarshalJSON() ([]byte, error) // nil → []; else json.Marshal([]T(l))
func ValidID(s string) bool                    // ^[a-z0-9_-]{1,32}$
func NewID(prefix string) string               // prefix + "_" + 16 hex chars, crypto/rand
func NewToken(n int) string                    // n random bytes, base64url without padding
func Ms(t time.Time) int64                     // UnixMilli
func DecodeStrict(r io.Reader, v any) error    // DisallowUnknownFields; error on trailing data
var Symbols = []string{...}                    // the 26 names of 4.9, in that order
```

`DecodeStrict` is used for `config.json`, `devices.json` and every phone and admin request body. Hook input is decoded with plain `json.Unmarshal`, so unknown fields are ignored.

```go
// config.go
const (
	ConfigVersion = 1
	MaxProfiles = 8; MaxPages = 10; MaxMacros = 64; MaxSteps = 30; SlotsPerPage = 24
)
type Config struct {
	Version  int           `json:"version"`
	Settings Settings      `json:"settings"`
	Projects List[Project] `json:"projects"`
	Prompts  List[Prompt]  `json:"prompts"`
	Profiles List[Profile] `json:"profiles"`
	Macros   List[Macro]   `json:"macros"`
}
type Settings struct {
	Port       int            `json:"port"`
	AdminPort  int            `json:"adminPort"`
	FollowApp  bool           `json:"followApp"`
	KeepAwake  bool           `json:"keepAwake"`
	ExtraHosts List[string]   `json:"extraHosts"`
	Claude     ClaudeSettings `json:"claude"`
}
type ClaudeSettings struct {
	Hold       string `json:"hold"`       // HoldRace | HoldHandoff
	ClaudePath string `json:"claudePath"` // "" = find on PATH
}
type Project struct { ID string `json:"id"`; Name string `json:"name"`; Path string `json:"path"` }
type Prompt  struct { ID string `json:"id"`; Name string `json:"name"`; Text string `json:"text"` }
type Profile struct {
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Apps  List[string] `json:"apps"`
	Pages List[Page]   `json:"pages"`
}
type Page struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Kind string    `json:"kind"` // PageKeys | PageSessions
	Keys List[Key] `json:"keys"`
}
type Key struct {
	ID     string `json:"id"`
	Slot   int    `json:"slot"`
	Label  string `json:"label"`
	Icon   Icon   `json:"icon"`
	Hold   bool   `json:"hold"`
	Action Action `json:"action"`
}
type Icon struct {
	Type  string `json:"type"`            // IconAuto | IconApp | IconSymbol | IconText
	Value string `json:"value,omitempty"` // app ID | symbol name | 1–3 characters
}
type Action struct {
	Type     string `json:"type"`
	App      string `json:"app,omitempty"`
	URL      string `json:"url,omitempty"`
	Macro    string `json:"macro,omitempty"`
	Op       string `json:"op,omitempty"`
	Text     string `json:"text,omitempty"`
	Name     string `json:"name,omitempty"`
	Page     string `json:"page,omitempty"`    // page ID in the same profile
	Profile  string `json:"profile,omitempty"`
	Project  string `json:"project,omitempty"`
	Prompt   string `json:"prompt,omitempty"`  // claude.prompt: prompt ID. claude.new: literal text
	Mode     string `json:"mode,omitempty"`    // terminal | background
}
type Macro struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Project string     `json:"project,omitempty"`
	Icon    Icon       `json:"icon"`
	Steps   List[Step] `json:"steps"`
}
type Step struct {
	Type       string `json:"type"`
	Label      string `json:"label,omitempty"`
	TimeoutMs  int    `json:"timeoutMs,omitempty"`  // 0 = default
	OnError    string `json:"onError,omitempty"`    // "" = stop
	App        string `json:"app,omitempty"`
	Wait       string `json:"wait,omitempty"`       // "" = none
	Path       string `json:"path,omitempty"`
	URL        string `json:"url,omitempty"`
	Script     string `json:"script,omitempty"`
	Cwd        string `json:"cwd,omitempty"`
	Detach     bool   `json:"detach,omitempty"`
	UnlessPort int    `json:"unlessPort,omitempty"`
	Port       int    `json:"port,omitempty"`
	Ms         int    `json:"ms,omitempty"`
	Text       string `json:"text,omitempty"`
	Name       string `json:"name,omitempty"`
	Op         string `json:"op,omitempty"`
	Value      *bool  `json:"value,omitempty"`      // nil = toggle
	Project    string `json:"project,omitempty"`
	Prompt     string `json:"prompt,omitempty"`     // literal text
	Mode       string `json:"mode,omitempty"`
}
type Device struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Key       string `json:"key"` // base64url device key; never leaves the store and auth
	CreatedAt int64  `json:"createdAt"`
	LastSeen  int64  `json:"lastSeen"`
}
```

String constants, in `config.go`:

| Group | Names = values |
|---|---|
| Hold | `HoldRace="race"`, `HoldHandoff="handoff"` |
| Page | `PageKeys="keys"`, `PageSessions="sessions"` |
| Icon | `IconAuto="auto"`, `IconApp="app"`, `IconSymbol="symbol"`, `IconText="text"` |
| Action | `ActApp="app"`, `ActURL="url"`, `ActMacro="macro"`, `ActSystem="system"`, `ActClipboard="clipboard"`, `ActShortcut="shortcut"`, `ActPage="page"`, `ActProfile="profile"`, `ActClaudeApprovals="claude.approvals"`, `ActClaudeNew="claude.new"`, `ActClaudePrompt="claude.prompt"`, `ActInputKeys="input.keys"`, `ActInputText="input.text"` |
| Op | `OpVolumeUp="volume.up"`, `OpVolumeDown="volume.down"`, `OpVolumeMute="volume.mute"`, `OpMicMute="mic.mute"`, `OpLock="lock"` |
| Step | `StepAppOpen="app.open"`, `StepPathOpen="path.open"`, `StepURLOpen="url.open"`, `StepShell="shell"`, `StepWaitPort="wait.port"`, `StepWaitHTTP="wait.http"`, `StepWaitApp="wait.app"`, `StepDelay="delay"`, `StepClipboard="clipboard.set"`, `StepShortcut="shortcut.run"`, `StepSystem="system"`, `StepClaudeNew="claude.new"` |
| Wait | `WaitNone="none"`, `WaitRunning="running"`, `WaitFront="front"` |
| OnError | `OnErrorStop="stop"`, `OnErrorContinue="continue"` |
| Mode | `ModeTerminal="terminal"`, `ModeBackground="background"` |

```go
// wire.go: server → phone
type Hello struct {
	Inst      string      `json:"inst"`
	Name      string      `json:"name"`
	Host      string      `json:"host"`
	OS        string      `json:"os"`
	Version   string      `json:"version"`
	Now       int64       `json:"now"`
	Device    HelloDevice `json:"device"`
	KeepAwake bool        `json:"keepAwake"`
}
type HelloDevice struct { ID string `json:"id"`; Name string `json:"name"` }
type Layout struct {
	Rev       int               `json:"rev"`
	FollowApp bool              `json:"followApp"`
	Profiles  List[ProfileView] `json:"profiles"`
	Prompts   List[PromptView]  `json:"prompts"`
}
type ProfileView struct { ID string `json:"id"`; Name string `json:"name"`; Apps List[string] `json:"apps"`; Pages List[PageView] `json:"pages"` }
type PageView    struct { ID string `json:"id"`; Name string `json:"name"`; Kind string `json:"kind"`; Keys List[KeyView] `json:"keys"` }
type PromptView  struct { ID string `json:"id"`; Name string `json:"name"` }
type KeyView struct {
	ID    string   `json:"id"`
	Slot  int      `json:"slot"`
	Label string   `json:"label"`
	Icon  IconView `json:"icon"`
	Kind  string   `json:"kind"` // an Act* value
	Ref   string   `json:"ref"`
	Hold  bool     `json:"hold"`
}
type IconView struct { App string `json:"app,omitempty"`; Symbol string `json:"symbol,omitempty"`; Text string `json:"text,omitempty"` } // exactly one set
type State struct {
	Rev      int           `json:"rev"`
	Front    string        `json:"front"`
	Running  List[string]  `json:"running"`
	Audio    AudioState    `json:"audio"`
	Claude   ClaudeState   `json:"claude"`
	Sessions List[Session] `json:"sessions"`
	Runs     List[Run]     `json:"runs"`
}
type AudioState  struct { Volume int `json:"volume"`; Muted bool `json:"muted"`; MicMuted bool `json:"micMuted"`; HasMic bool `json:"hasMic"` }
type ClaudeState struct { Installed bool `json:"installed"`; Roster string `json:"roster"` } // ok | unavailable | off
type Session struct {
	ID        string `json:"id"`
	Slot      int    `json:"slot"` // global, from 0; page index = slot / 24
	Name      string `json:"name"`
	Project   string `json:"project"`
	Kind      string `json:"kind"`   // interactive | background
	Status    string `json:"status"` // St* below
	StartedAt int64  `json:"startedAt"`
	Stopping  bool   `json:"stopping"`
	CanStop   bool   `json:"canStop"`
}
type Run struct {
	ID      string `json:"id"`
	MacroID string `json:"macroId"`
	Status  string `json:"status"` // Run* below
	Step    int    `json:"step"`   // 1-based; 0 before the first step
	Steps   int    `json:"steps"`
	Label   string `json:"label"`
	Error   string `json:"error,omitempty"` // short, for the key
	EndedAt int64  `json:"endedAt,omitempty"`
}
type RunDetail struct {
	ID       string       `json:"id"`
	Status   string       `json:"status"`
	Error    string       `json:"error"`
	ExitCode *int         `json:"exitCode"` // null if no shell step ended
	Tail     List[string] `json:"tail"`
}
type Approvals struct { Rev int `json:"rev"`; Items List[Approval] `json:"items"` }
type Approval struct {
	ID        string             `json:"id"`
	SessionID string             `json:"sessionId"`
	Session   string             `json:"session"`
	Project   string             `json:"project"`
	Kind      string             `json:"kind"` // tool | question | plan
	Tool      string             `json:"tool"`
	Title     string             `json:"title"`
	Body      string             `json:"body"`
	BodyKind  string             `json:"bodyKind"` // command | diff | text | json
	Cwd       string             `json:"cwd"`
	Reason    string             `json:"reason"`
	Tier      string             `json:"tier"` // tap | hold
	Truncated bool               `json:"truncated"`
	Always    List[AlwaysChoice] `json:"always"`
	Questions List[Question]     `json:"questions,omitempty"`
	Agent     string             `json:"agent,omitempty"`
	CreatedAt int64              `json:"createdAt"`
	ExpiresAt int64              `json:"expiresAt"`
}
type AlwaysChoice struct { Index int `json:"index"`; Label string `json:"label"` }
type Question     struct { Question string `json:"question"`; Header string `json:"header"`; Multi bool `json:"multi"`; Options List[Option] `json:"options"` }
type Option       struct { Label string `json:"label"`; Description string `json:"description"` }
```

`KeyView.Ref`: `app` → app ID; `macro` → macro ID; `system` → op; `page` → page ID; `profile` → profile ID; `claude.prompt` → prompt ID; every other kind → `""`.

Diff body format: each line starts with `-`, `+` or a space; first line is the file path prefixed by `@ `.

Constants in `wire.go`:
- `StApproval="approval"`, `StQuestion="question"`, `StWaiting="waiting"`, `StBusy="busy"`, `StDone="done"`, `StFailed="failed"`, `StIdle="idle"`
- `RunRunning="running"`, `RunOK="ok"`, `RunFailed="failed"`, `RunCancelled="cancelled"`
- `KindTool="tool"`, `KindQuestion="question"`, `KindPlan="plan"`
- `BodyCommand="command"`, `BodyDiff="diff"`, `BodyText="text"`, `BodyJSON="json"`
- `TierTap="tap"`, `TierHold="hold"`
- `EvHello="hello"`, `EvLayout="layout"`, `EvState="state"`, `EvApprovals="approvals"`

```go
// requests.go: phone API
type PingResponse struct { OK bool `json:"ok"`; Inst string `json:"inst"`; Local string `json:"local"`; Now int64 `json:"now"` }
type PairRequest  struct { PairID string `json:"pairId"`; Name string `json:"name"` }
type PairResponse struct { DeviceID string `json:"deviceId"`; Name string `json:"name"`; Inst string `json:"inst"` }
type PressRequest struct { RID string `json:"rid"`; KeyID string `json:"keyId"`; Held bool `json:"held"` }
type ActionResponse struct { Status string `json:"status"`; RunID string `json:"runId,omitempty"`; Message string `json:"message,omitempty"` } // ok | started | busy
type Decision struct {
	Choice     string            `json:"decision"` // allow | always | deny | answer | release
	Held       bool              `json:"held"`
	Interrupt  bool              `json:"interrupt,omitempty"`
	Message    string            `json:"message,omitempty"` // deny only, at most 500 characters
	Suggestion *int              `json:"suggestion,omitempty"` // AlwaysChoice.Index
	Answers    map[string]string `json:"answers,omitempty"`
}
type ApprovalRequest struct { RID string `json:"rid"`; ID string `json:"id"`; Decision } // embedded, flattened
type SessionRequest  struct { RID string `json:"rid"`; SessionID string `json:"sessionId"`; Op string `json:"op"`; Held bool `json:"held"`; PromptID string `json:"promptId,omitempty"` }
type CancelRequest   struct { RID string `json:"rid"`; RunID string `json:"runId"` }
type UnpairRequest   struct { RID string `json:"rid"` }
type ErrorResponse   struct { Error string `json:"error"`; Message string `json:"message"`; Path string `json:"path,omitempty"`; Now int64 `json:"now,omitempty"` }
```

Error codes and HTTP status, constants `ErrAuth` and so on:

| Code | Status | | Code | Status |
|---|---|---|---|---|
| `auth` | 401 | | `conflict` | 409 |
| `clock` | 401 | | `invalid` | 400 (422 for config) |
| `forbidden` | 403 | | `limited` | 429 |
| `notfound` | 404 | | `unsupported` | 501 |
| `hold` | 409 | | `failed` | 500 |
| `gone` | 410 | | | |

A running macro pressed again is `200 {"status":"busy"}`, not an error; the `busy` error code of 3.5 is dropped.

```go
// admin.go
type LoginRequest  struct { Code string `json:"code"` }
type LoginResponse struct { Token string `json:"token"` }
type ConfigEnvelope struct { Rev int `json:"rev"`; Config Config `json:"config"` }
type RevResponse   struct { Rev int `json:"rev"` }
type AppView       struct { ID string `json:"id"`; Name string `json:"name"`; Icon string `json:"icon"`; Pinned bool `json:"pinned"` }
type PathInfo      struct { Exists bool `json:"exists"`; Dir bool `json:"dir"` }
type PairOffer     struct { PairID string `json:"pairId"`; URL string `json:"url"`; QR string `json:"qr"`; ExpiresAt int64 `json:"expiresAt"` }
type PairStatus    struct { Status string `json:"status"`; Device *DeviceView `json:"device,omitempty"` } // waiting | paired | expired
type DeviceView    struct { ID string `json:"id"`; Name string `json:"name"`; CreatedAt int64 `json:"createdAt"`; LastSeen int64 `json:"lastSeen"`; Online bool `json:"online"` }
type RenameRequest struct { Name string `json:"name"` }
type MacroRunRequest struct { MacroID string `json:"macroId"` }
type MacroRunView  struct { Run Run `json:"run"`; Detail RunDetail `json:"detail"` }
type ClaudeScope   struct { Scope string `json:"scope"`; Dir string `json:"dir,omitempty"` } // user | project
type ClaudeStatus  struct { Found bool `json:"found"`; Version string `json:"version"`; Installed bool `json:"installed"`; Foreign List[string] `json:"foreign"`; Policy string `json:"policy"`; Hold string `json:"hold"` }
type ClaudePlan    struct { ID string `json:"id"`; Path string `json:"path"`; Added List[string] `json:"added"`; After string `json:"after"` }
type InstallRequest struct { PlanID string `json:"planId"` }
type InstallResponse struct { Backup string `json:"backup"` }
type UninstallResponse struct { Removed int `json:"removed"` }
type SystemInfo    struct { Login bool `json:"login"`; Addresses List[string] `json:"addresses"`; Version string `json:"version"` }
type SystemUpdate  struct { Login bool `json:"login"` }
```

`GET /admin/macro/run?id=` returns `MacroRunView`. `POST /admin/macro/run` returns `ActionResponse`; `/cancel` takes `{"runId"}` as `AdminCancel struct{ RunID string "runId" }`. `DELETE` and `PATCH` on devices return `{"status":"ok"}`.

```go
// hook.go: payload from Claude Code, owned by model (used by internal/claude and cmd/fakehook)
type HookInput struct {
	SessionID        string             `json:"session_id"`
	Cwd              string             `json:"cwd"`
	HookEventName    string             `json:"hook_event_name"`
	PermissionMode   string             `json:"permission_mode,omitempty"`
	ToolName         string             `json:"tool_name,omitempty"`
	ToolInput        json.RawMessage    `json:"tool_input,omitempty"`
	Suggestions      []PermissionUpdate `json:"permission_suggestions,omitempty"`
	AgentID          string             `json:"agent_id,omitempty"`
	AgentType        string             `json:"agent_type,omitempty"`
	Prompt           string             `json:"prompt,omitempty"`
	NotificationType string             `json:"notification_type,omitempty"`
	Message          string             `json:"message,omitempty"`
	Reason           string             `json:"reason,omitempty"`
	Source           string             `json:"source,omitempty"`
	Error            string             `json:"error,omitempty"`
	BackgroundTasks  []json.RawMessage  `json:"background_tasks,omitempty"`
}
type PermissionUpdate struct {
	Type        string           `json:"type"`
	Rules       []PermissionRule `json:"rules,omitempty"`
	Behavior    string           `json:"behavior,omitempty"`
	Mode        string           `json:"mode,omitempty"`
	Directories []string         `json:"directories,omitempty"`
	Destination string           `json:"destination,omitempty"`
}
type PermissionRule struct { ToolName string `json:"toolName"`; RuleContent string `json:"ruleContent,omitempty"` }
```

Not in `model`: reply JSON, `SessionEvent`, `Notifier`, `Options` (in `internal/claude`); roster `Entry`, `Plan` (in `internal/claudecli`); `ClaudeRunner`, `Env` (in `internal/macro`); `ValidationError` (in `internal/store`).

Validation path syntax everywhere: `profiles[0].pages[1].keys[3].label`.

### 10.4 Fixtures, `internal/model/testdata`

The shapes below are complete. The coder does **not** read the online hooks reference. All JSON is 2-space indented. Fixed base time: `1798200000000`.

**`events/`**
- `hello.json`: inst `i_mock`, name `Sidekey`, host `MacBook`, os `macos`, version `0.1.0`, now base time, device `d_0123456789abcdef` / `iPhone`, keepAwake true.
- `layout.json`: rev 1, followApp true, prompts `pr_test` "Run tests" and `pr_review` "Review changes", and two profiles:
  - `main` "Main", apps `[]`, pages:
    - `apps` "Apps", kind `keys`. Slots 0–19 are app keys `k_app0`…`k_app19` in the order of the fake's app list (10.5), icon `{"app":"/icon/<slug>.png"}`. Slots 20–23: `k_mic` "Mic" `mic` ref `mic.mute`; `k_voldn` "Quieter" `vol-down` ref `volume.down`; `k_volup` "Louder" `vol-up` ref `volume.up`; `k_lock` "Lock" `lock` ref `lock`; all kind `system`, hold false.
    - `claude` "Claude", kind `sessions`, no keys.
    - `macros` "Macros", kind `keys`:

| Slot | ID | Label | Icon | Kind | Ref | Hold |
|---|---|---|---|---|---|---|
| 0 | `k_start` | Start web | symbol run | macro | `m_start` | true |
| 1 | `k_test` | Run tests | symbol test | macro | `m_test` | false |
| 2 | `k_fail` | Build | symbol terminal | macro | `m_fail` | false |
| 3 | `k_push` | Push | symbol branch | macro | `m_push` | true |
| 4 | `k_appr` | Approvals | symbol ask | claude.approvals | | false |
| 5 | `k_new` | New session | symbol plus | claude.new | | false |
| 6 | `k_prompt` | Run tests | symbol terminal | claude.prompt | `pr_test` | false |
| 7 | `k_clip` | Address | symbol clip | clipboard | | false |
| 8 | `k_url` | Local site | symbol link | url | | false |
| 9 | `k_short` | Focus | symbol day | shortcut | | false |
| 10 | `k_mute` | Mute | symbol vol-mute | system | `volume.mute` | false |
| 11 | `k_text` | Deploy notes and changelog | text GO | url | | false |
| 12 | `k_page` | Apps | symbol grid | page | `apps` | false |
| 13 | `k_prof` | Meeting | symbol meet | profile | `meeting` | false |

  - `meeting` "Meeting", apps `["us.zoom.xos"]`, one page `meet` "Meeting", kind `keys`, keys `k_m_mic` (slot 0, as `k_mic`), `k_m_lock` (slot 1, as `k_lock`).
- `state.json`: rev 1, front `com.apple.Notes`, running Notes, Slack, Cursor, iTerm, audio 38/false/false/true, claude installed true and roster `ok`, runs `[]`, eight sessions `s_0`…`s_7` in slots 0–7, project in brackets: `s_0` "API refactor" (web) approval; `s_1` "Pick a framework" (web) question; `s_2` "Database migration" (backend) waiting; `s_3` "Flaky test hunt" (backend) busy, background; `s_4` "Docs update" (site) done; `s_5` "Deploy script" (infra) failed; `s_6` "Namespace allocation preview component" (typescript) idle; `s_7` "typescript-66" (typescript) busy with `stopping:true`. `canStop` true except `s_2`. `startedAt` = base − (8−slot)·60000.
- `approvals.json`: `{"rev":1,"items":[]}`.

**`approvals/`**, one `Approval` per file. Common: `sessionId` `s_0`, `session` "API refactor", `project` "web", `cwd` `/Users/me/Work/web`, `createdAt` base, `expiresAt` base+45000, `id` `a_<file name>`.

| File | Kind, tool | Title | Body | Tier | Extras |
|---|---|---|---|---|---|
| `command-tap.json` | tool, Bash | Run a command | `npm test` | tap | reason "Run test suite"; always `[{0,"npm test"}]` |
| `command-hold.json` | tool, Bash | Run a command | `rm -rf node_modules && npm install` | hold | reason "Reinstall dependencies"; always `[]` |
| `command-long.json` | tool, Bash | Run a command | 60 lines `echo "step 1"`…`echo "step 60"` | hold | reason "Run setup steps" |
| `diff.json` | tool, Edit | Edit a file | `@ src/server.ts`, 3 context lines, 2 `-`, 3 `+` | tap | always `[{0,"Allow edits in this session"}]` |
| `mcp.json` | tool, `mcp__github__create_issue` | Use github: create_issue | indented JSON with title and body | hold | bodyKind json; agent "Explore" |
| `truncated.json` | tool, Write | Create a file | `@ data.json` and 40 `+` lines | hold | truncated true |
| `question-single.json` | question, AskUserQuestion | Question | `""` | tap | one question "Which framework?", header "Framework", options React / Component library, Vue / Progressive framework, Svelte / Compiled components |
| `question-multi.json` | question, AskUserQuestion | Question | `""` | tap | two questions: the one above, and multi "Which checks?" with Lint, Types, Tests |
| `plan.json` | plan, ExitPlanMode | Approve this plan | 25-line Markdown plan | tap | bodyKind text |

Unless stated, reason and always are empty and bodyKind follows the tool (`command`, `diff`, `text`).

**`config/`**
- `default.json`: what the default layout produces from the fake's 20 pinned apps, with Claude found.
- `full.json`: ports 47800/47901-style defaults from 3.7, projects `web` and `backend`, prompts as in the layout, the profiles and keys of `layout.json` as config (with real actions), macros `m_start` (5 steps: app.open Cursor, path.open, shell detach with `unlessPort` 3000, wait.port 3000, url.open), `m_test` (one shell step `npm test`), `m_fail` (one shell step `npm run build`), `m_push` (one shell step `git add -A && git commit -m "wip" && git push`). Settings `port` is 47800 and `adminPort` 47801.

**`hooks/`**, one payload per file. Every file has `session_id` `11111111-1111-4111-8111-111111111111`, `transcript_path` `/tmp/t.jsonl`, `cwd` `/Users/me/Work/web`, `hook_event_name`, and `permission_mode` `default` except where the event lacks it (Notification, SessionStart, SessionEnd, StopFailure).

| File | Added fields |
|---|---|
| `permission-bash.json` | tool_name Bash; tool_input command `npm test`, description "Run test suite"; suggestions: one `addRules` / allow / Bash `npm test` / `localSettings` |
| `permission-bash-danger.json` | command `rm -rf node_modules`, description "Remove node_modules"; no suggestions |
| `permission-edit.json` | Edit; file_path `/Users/me/Work/web/src/server.ts`, old_string, new_string, replace_all false; suggestion `setMode` / `acceptEdits` / `session` |
| `permission-write.json` | Write; file_path `/Users/me/Work/web/notes.txt`, content |
| `permission-mcp.json` | `mcp__github__create_issue`; title, body; `mcp_server` `{"name":"github","source":"user"}` |
| `permission-question.json` | AskUserQuestion; `questions` with `question`, `header`, `options`, `multiSelect` |
| `permission-plan.json` | ExitPlanMode; `plan`, `planFilePath` |
| `permission-subagent.json` | as `permission-bash` plus `agent_id` `ag_1`, `agent_type` `Explore` |
| `pre-tool-bash.json` | PreToolUse; Bash `npm test`; `tool_use_id` `toolu_1` |
| `post-tool-bash.json` | PostToolUse; same input and ID; `tool_response` `{"stdout":"ok"}` |
| `post-tool-failure.json` | PostToolUseFailure; same input and ID; `error` "exit 1" |
| `prompt-submit.json` | UserPromptSubmit; `prompt` "Fix the tests" |
| `stop.json` | Stop; `stop_hook_active` false, `last_assistant_message` "Done.", `background_tasks` [], `session_crons` [] |
| `stop-failure.json` | StopFailure; `error` `rate_limit` |
| `interrupt.json` | Interrupt; `source` user, `reason` stop, `via` terminal |
| `notification-permission.json` | Notification; `message` "Claude needs your permission", `notification_type` `permission_prompt` |
| `session-start.json` | SessionStart; `source` startup |
| `session-end.json` | SessionEnd; `reason` other |

**Tests in `model_test.go`:** events, approvals and config decode with `DecodeStrict`, re-encode and compare equal as generic JSON; hooks decode leniently with a non-empty `SessionID`; `List` nil encodes as `[]`; `ValidID` table; `NewID` passes `ValidID`; HMAC vectors of 3.4 computed with the stdlib directly in the test.

### 10.5 `internal/platform`, `internal/platform/fake`, `internal/native`

`platform.go`: exactly 3.2. `unsupported.go`:

```go
// Unsupported implements Platform. OS "", bools false, slices nil, everything else ErrUnsupported.
// Run calls ready(noopUI{}) then waits for ctx. Subscribe, KeepResponsive do nothing.
type Unsupported struct{}
```

`internal/native`, both files: `func New(dataDir string) (platform.Platform, error)`
- `native_darwin.go` (F1 stub, replaced by I1): returns `nil, platform.ErrUnsupported`.
- `native_windows.go`: embeds `platform.Unsupported`; `OS()` "windows"; `Hostname()` lower-case `os.Hostname()` + `.local`; `OpenURL` and `OpenPath` run `rundll32 url.dll,FileProtocolHandler <arg>` as separate arguments; `OpenPath` with a non-empty `appID` returns `ErrUnsupported`.

**OS-specific code elsewhere** goes in `<name>_darwin.go` and `<name>_other.go` (`//go:build !darwin`). `internal/osx/{apps,audio,shell}/doc.go` contain only the package clause (`package apps`, `audio`, `shell`) with no build tag; all other files there are darwin-only.

```go
package fake

type Call struct { Method string; Args []any }

func New() *Fake                                   // implements platform.Platform; safe for concurrent use
func (f *Fake) Calls() []Call                      // side-effect methods only, in order
func (f *Fake) CallsTo(method string) []Call
func (f *Fake) Reset()                             // clears calls and failures, keeps state
func (f *Fake) Fail(method string, err error)      // every later call returns err; nil clears
func (f *Fake) SetLaunchDelay(d time.Duration)     // OpenApp returns at once; running/front change after d
func (f *Fake) SetRunning(ids ...string)           // emits AppsChanged
func (f *Fake) SetFront(id string)                 // emits FrontChanged
func (f *Fake) SetAudio(a platform.Audio)          // emits AudioChanged
func (f *Fake) SetOwner(pid int, app platform.App, openCwd bool)
func (f *Fake) Emit(k platform.EventKind)
func (f *Fake) Menu() []platform.MenuItem
func (f *Fake) Attention() bool
func (f *Fake) ClickMenu(id string)                // calls onMenu; no-op before Run
func Slug(name string) string                      // lower case, runs of non a-z0-9 → "-"
func IconPNG(name string, px int) []byte           // see below
```

- Recorded: `OpenApp, OpenPath, OpenURL, SetVolume, SetMuted, SetMicMuted, Lock, SetClipboard, RunShortcut, KeepResponsive, SetLoginItem`. `Fail` works on any method that returns an error. Failed calls are still recorded.
- `OpenApp`: unknown ID → `errors.New("app not found")`; else adds to running, sets front, emits both events. Setters update `Audio()` and emit `AudioChanged`; volume is clamped to 0–100.
- `Run`: calls `ready(ui)`, stores `onMenu`, blocks until `ctx` ends, returns nil. Events are delivered synchronously to subscribers without holding the lock.
- `OwnerApp` with an unknown pid → `errors.New("no owner app")`. `Hostname()` → `macbook.local`. `OS()` → `macos`. `QRMatrix` → 21×21, cell true when `fnv32a(text + row + "," + col) % 2 == 0`.
- `IconPNG`: transparent, with a filled square from 5% to 95% of the size, colour `palette[fnv32a(name)%6]` from `#4C8BF5 #E5533D #37A66B #C9A227 #8F6AD8 #5B6470`. The method on `Fake` uses the app name found by path.
- Initial state: running Notes, Slack, Cursor, iTerm; front Notes; audio 38, unmuted, mic on, has mic.
- Pinned = the first 20 apps below; installed = all 24. Path is `/Applications/<Name>.app`.

| # | Name, ID | # | Name, ID |
|---|---|---|---|
| 0 | Calendar `com.apple.iCal` | 12 | Obsidian `md.obsidian` |
| 1 | Notes `com.apple.Notes` | 13 | Ghostty `com.mitchellh.ghostty` |
| 2 | System Settings `com.apple.systempreferences` | 14 | Safari `com.apple.Safari` |
| 3 | Terminal `com.apple.Terminal` | 15 | Mail `com.apple.mail` |
| 4 | Activity Monitor `com.apple.ActivityMonitor` | 16 | Messages `com.apple.MobileSMS` |
| 5 | iTerm `com.googlecode.iterm2` | 17 | Music `com.apple.Music` |
| 6 | Zoom `us.zoom.xos` | 18 | Preview `com.apple.Preview` |
| 7 | Spotify `com.spotify.client` | 19 | Reminders `com.apple.reminders` |
| 8 | Slack `com.tinyspeck.slackmacgap` | 20 | Docker `com.docker.docker` |
| 9 | Cursor `com.todesktop.230313mzl4w4u92` | 21 | Figma `com.figma.Desktop` |
| 10 | Dia `company.thebrowser.dia` | 22 | Xcode `com.apple.dt.Xcode` |
| 11 | Claude `com.anthropic.claudefordesktop` | 23 | TextEdit `com.apple.TextEdit` |

### 10.6 `web/embed.go`

```go
package web

import "embed"

//go:embed shared phone admin
var FS embed.FS
```

Everything under those three folders ships. No tests, notes or dev pages may be placed there.

### 10.7 Static URLs

| URL | Phone server | Admin server |
|---|---|---|
| `/` | `web/phone/index.html` | `web/admin/index.html` |
| `/s/shared/<file>` | `web/shared/<file>` | same |
| `/s/phone/<file>` | `web/phone/<file>` | 404 |
| `/s/admin/<file>` | 404 | `web/admin/<file>` |
| `/icon/<name>.png` | icon | icon |
| `/favicon.ico`, `/sw.js`, anything else | 404 | 404 |

- `index.html` is not served under `/s/`. No directory listings.
- **References are absolute paths without scheme or host**, everywhere: `/s/shared/tokens.css`, `/s/phone/app.js`. Same-folder JS imports use `./net.js`; shared imports use `/s/shared/dom.js`. API calls use `/api/...`, `/ping`, `/admin/...`. The only full URL built in JS is the `.local` address in `pair.js`.
- Types: `.html` `text/html; charset=utf-8`, `.css` `text/css; charset=utf-8`, `.js` `text/javascript; charset=utf-8`, `.mp4` `video/mp4`, `.png` `image/png`. Set explicitly, never sniffed.
- Caching: HTML and `/s/*` are `Cache-Control: no-cache` with an `ETag` (first 16 hex of the SHA-256). `/s/phone/awake.mp4` must also support range requests (Safari needs them) and is not gzipped.
- Placeholders replaced in the two `index.html` files only: `%NAME%`. JS reads the product name from `document.documentElement.dataset.name`.
- Both servers send the CSP and headers of rule 13. When `Hostname()` is empty, `connect-src` is only `'self'`. The admin CSP never includes the `.local` host. **Inline `style` attributes and `<style>` are blocked**; JS may set `node.style.x`.
- mockdeck applies the identical mapping, headers and `%NAME%` replacement, reading from disk on every request, `Cache-Control: no-store`, no gzip.

### 10.8 `web/shared`

**`tokens.css`** contains, in order:
1. `:root{color-scheme:dark}` and the 12 colours of 4.1.
2. `--font`, `--mono` (stacks of 4.1).
3. Type as `font` shorthands: `--t-key:600 12px/14px var(--font)`, `--t-strip:600 13px/16px`, `--t-small:400 11px/14px`, `--t-body:400 16px/22px`, `--t-title:650 20px/26px`, `--t-button:650 18px/22px`, all with `var(--font)`; `--t-code:400 14px/20px var(--mono)`.
4. `--s1:4px --s2:8px --s3:12px --s4:16px --s5:24px --s6:32px --s7:48px`, `--radius:6px`, `--lamp:3px`.
5. `--d-release:120ms --d-sheet:160ms --d-close:120ms --hold:600ms`; under `prefers-reduced-motion: reduce`: release and close `80ms`, sheet `80ms`.
6. Reset: `*,*::before,*::after{box-sizing:border-box}`; zero margin on `html,body,h1,h2,h3,p,ul,ol,figure`; `ul,ol{padding:0;list-style:none}`; `html{-webkit-text-size-adjust:100%}`; `body{background:var(--bg);color:var(--text);font:var(--t-body);font-variant-numeric:tabular-nums;-webkit-font-smoothing:antialiased}`; `button,input,select,textarea{font:inherit;color:inherit;background:none;border:0;border-radius:0;padding:0;appearance:none}`; `button{cursor:pointer;touch-action:manipulation;-webkit-tap-highlight-color:transparent}`; `:focus-visible{outline:2px solid var(--text);outline-offset:-2px}`; `img,svg{display:block}`; `[hidden]{display:none!important}`.

Phone-only touch rules (4.8) belong to U1's `app.css`, not here.

**`sha256.js`** (synchronous, `Uint8Array` in and out)
```js
export function sha256(bytes)
export function hmacSha256(key, bytes)
export function hex(bytes)            // lower-case string
export function utf8(str)             // Uint8Array, via TextEncoder
```

**`sign.js`**
```js
export function b64uEncode(bytes)     // string, no padding
export function b64uDecode(str)       // Uint8Array; throws Error('bad base64url')
export function randomNonce()         // 12 random bytes, encoded
export function deriveKey(secretBytes, deviceId)               // Uint8Array(32)
export function authHeader({id, key}, method, pathWithQuery, body, nowMs, nonce = randomNonce())
// body is a string ('' for GET); returns 'v1 <id> <ts> <nonce> <hexsig>' for the X-Deck-Auth header
```

**`symbols.js`**
```js
export const SYMBOLS                  // {name: pathData} for the 26 symbols, order of 4.9
export function symbol(name, size = 28) // <svg viewBox="0 0 24 24" aria-hidden="true"> with one <path>,
                                      // fill none, stroke currentColor, 2, butt, miter; unknown name → 'warn'
```
A Go test in package `web` (`web/web_test.go`) checks that the names equal `model.Symbols`.

**`dom.js`**
```js
export function el(tag, attrs = {}, ...kids)
// attrs: 'class' → className; 'data-*' and 'aria-*' → setAttribute; on + Capital (onClick) → addEventListener;
// true → empty attribute; false/null/undefined → skipped; other → setAttribute. 'style' throws.
// kids: Node, string, number, nested arrays; null/false skipped.
export function clear(node)           // removes all children, returns node
export function newId(prefix)         // prefix + '_' + 16 hex
export function clamp(n, lo, hi)
```

**`press.js`**
```js
export function attachPress(node, { onTap, onHold, onEarly, enabled = () => true, holdMs = 600 })
// returns detach()
```
- `pointerdown` (primary button, `enabled()`): sets `data-press="down"`, or `"hold"` when `onHold` exists.
- With `onHold`: after `holdMs` calls `onHold()` once, clears `data-press`, and ignores the release.
- Release earlier with movement under 10 px: calls `onTap` if given, else `onEarly` if given.
- Movement of 10 px or more, `pointercancel` or `lostpointercapture`: clears, calls nothing.
- Pointer events are never captured by script, so the pager can take over the gesture.
- Keyboard and screen readers arrive as a `click` with no pointer sequence in the last 700 ms: calls `onTap` if given; otherwise the first click calls `onEarly` and a second within 3 s calls `onHold`. All other clicks are ignored.
- Prevents `contextmenu` on the node.
- Styling is by attribute only: `[data-press]` and a CSS transition of `--hold` for the fill.

### 10.9 Stubs and placeholders

Entry-point contracts, extending section 5:
```js
mountApproval(root, {items, act, close}) → {update(items), destroy()}
mountSession(root, {session, prompts, act, close}) → {update(session), destroy()}
mount(root, {api, config, save}) → {update(config), destroy()}   // every admin page module
act(path, body) → Promise<object>   // adds rid, signs, POSTs; rejects with {code, message}
api.get(path), api.post(path, body), api.put(path, body), api.patch(path, body), api.del(path) → Promise<object>, same rejection, plus .path for 422
save(config) → void                 // schedules the autosave; the shell owns rev, conflict and "Saved"
close() → void
```

F1 creates only the files that another task's file imports:

| Path | Stub content |
|---|---|
| `web/phone/approval.js` | `mountApproval`: shows the number of items as text and a Close button |
| `web/phone/session.js` | `mountSession`: shows the session name and a Close button |
| `web/phone/sheets.css` | empty, one comment |
| `web/admin/layout.js`, `web/admin/macros.js` | `mount`: shows "Layout" / "Macros" as text |
| `web/admin/layout.css`, `web/admin/macros.css` | empty, one comment |
| `web/admin/starters.js` | `export const STARTERS = [];` |

F1 does not create `phones.js`, `claude.js`, `settings.js` (U3 does) or any other U1 or U3 file.

`web/phone/index.html` placeholder; U1 may change the body but keeps every head line:
```html
<!doctype html>
<html lang="en" data-name="%NAME%">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1,viewport-fit=cover">
<meta name="theme-color" content="#000000">
<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">
<meta name="apple-mobile-web-app-title" content="%NAME%">
<title>%NAME%</title>
<link rel="stylesheet" href="/s/shared/tokens.css">
</head>
<body><main id="app">%NAME%</main></body>
</html>
```
U1 adds links to `/s/phone/app.css` and `/s/phone/sheets.css`, and `<script type="module" src="/s/phone/app.js"></script>`.

`web/admin/index.html`: same head without the four mobile and theme lines, viewport `width=device-width,initial-scale=1`, body `<div id="app">%NAME%</div>`. U3 adds `/s/admin/admin.css`, `layout.css`, `macros.css` and `/s/admin/admin.js`.

`cmd/deck/main.go` placeholder: prints `<Name> <Version>: not assembled yet` to stderr and exits 1. `test/e2e/doc.go`: `package e2e`.

### 10.10 `cmd/mockdeck`

Flags: `-phone 127.0.0.1:47900`, `-admin 127.0.0.1:47901`, `-web web`, `-data internal/model/testdata`. Run from the project root. On start it prints:
```
Phone:  http://127.0.0.1:47900/#p=p_mock.AAECAwQFBgcICQoLDA0ODw
Admin:  http://127.0.0.1:47901/#c=mock
Vectors: http://127.0.0.1:47901/vectors.html
```
Refuses to start if a fixture fails `DecodeStrict`. State is in memory and lost on exit. Bodies are decoded strictly; unknown fields → 400 `invalid`. It does not check `Host`, `Origin` or signatures, but a missing `X-Deck-Auth` header on `/api/*` → 401 `auth`. All actions answer after 300 ms.

**Phone**

| Endpoint | Behaviour |
|---|---|
| `/ping` | inst `i_mock`, local `""`, real time |
| `POST /api/pair` | `p_mock` → device `d_0123456789abcdef`, name as sent (repeatable). `p_expired` → 410 `gone`. Other → 401 |
| `GET /api/events` | `hello` (real `now`), `layout`, `state`, `approvals`; then each changed section. Heartbeat `: hb` every 15 s |
| `POST /api/press` | Unknown key → 404. Hold key without `held` → 409 `hold`. `app` → added to running, becomes front. `system` → changes audio (volume ±6, mutes toggle; lock does nothing). `macro` → `started` and a simulated run; already running → `busy`. `url`, `clipboard`, `shortcut`, `claude.new` → `ok`. `page`, `profile`, `claude.approvals`, `claude.prompt` → 400 (handled on the phone) |
| `POST /api/approval` | Unknown → 410. `allow` or `always` on tier hold, or any `always`, without `held` → 409. `allow` or `always` when truncated → 400. `answer` without `answers` → 400. Otherwise removes the item, returns `ok` |
| `POST /api/session` | Unknown → 404. `stop` without `held` → 409, else `stopping:true`, then status `idle` after 3 s. `ack` → `done` becomes `idle`. `prompt` → message "Copied. Paste it in the session." `jump` → `ok` |
| `POST /api/run/cancel` | Run becomes `cancelled` |
| `GET /api/run` | Detail of that run; failed runs have error "Exit code 1", exitCode 1, tail of 20 lines `line 1`…`line 20` |
| `POST /api/unpair` | `ok`, closes that stream |

**Simulated run:** steps = number of steps in `config/full.json`, 800 ms each, labels "Step 1"…, ends `ok`. `m_test` takes 3 s. `m_fail` fails after 1.5 s with "Exit code 1". Finished runs stay until the next run of that macro.

**Session link:** when an approval exists for a session its status is `approval` or `question`; when its last one goes, `busy`. At start `s_0` and `s_1` therefore show `busy` until an approval is injected.

**Admin**

| Endpoint | Behaviour |
|---|---|
| `POST /admin/login` | Any non-empty code → token `mock` |
| all others | Missing Bearer token → 401; value not checked |
| `GET /admin/config` | `config/full.json`, rev 1 |
| `PUT /admin/config` | Rev mismatch → 409 `conflict`. Empty profile name → 422 path `profiles[i].name`, "Enter a name". Empty shell script → 422 path `macros[i].steps[j].script`, "Enter a script". Else rev+1. **The phone layout does not change**; it always replays the fixture |
| `GET /admin/apps` | The fake's 24 apps, pinned flag for the first 20, icon `/icon/<slug>.png` |
| `GET /admin/path` | Real `os.Stat` |
| `POST /admin/pair` | New `pairId`, a URL of the real form with IP `192.168.0.10`, QR drawn from the fake matrix, expiry in 2 min |
| `GET /admin/pair` | `waiting` for 5 s, then `paired` and a device "iPhone" is added; `expired` after 2 min; unknown → 404 |
| devices | Starts with "iPhone" (`d_0123456789abcdef`, online) and "Old Android" (`d_fedcba9876543210`, offline, last seen 3 days ago). Rename and delete work; empty name → 400 |
| macro run, cancel, status | Same simulated run as the phone |
| `GET /admin/claude` | found true, version `2.1.358`, foreign `["Logi Options+"]`, policy `ok`, hold from config |
| plan, install, uninstall | Plan: path `~/.claude/settings.json` or `<dir>/.claude/settings.local.json` as text only, `added` = the 11 event names of 3.9, `after` = a short sample JSON. Install with that `planId` → backup path, installed true. Unknown `planId` → 409. Uninstall → removed 11. **Never touches a file** |
| `/admin/system` | login false, addresses `["192.168.0.10","macbook.local"]`, version from brand; PUT updates login |
| `/vectors.html`, `/vectors.js` | From `cmd/mockdeck/static/` (embedded); shows PASS or FAIL per vector of 3.4 and sets `document.title` to `PASS` or `FAIL` |

(3.9 lists 12 hook events by name: PermissionRequest, PreToolUse, PostToolUse, PostToolUseFailure, UserPromptSubmit, Stop, StopFailure, Interrupt, SessionStart, Notification, SessionEnd. That is **11**.)

`/icon/<slug>.png` on both ports: `fake.IconPNG(slug, 180)`, any slug.

**Triggers.** Type the digit and Enter in the terminal, or `POST /mock/<digit>` on either port (returns 204). No raw terminal mode.

| Digit | Effect |
|---|---|
| 1 | Add the next tool approval, cycling: command-tap, command-hold, command-long, diff, mcp, truncated |
| 2 | Add the next of question-single, question-multi, plan (for session `s_1`) |
| 3 | Close all streams; `/ping` and `/api/*` return 503 for 10 s |
| 4 | Run `m_start` |
| 5 | The next phone action returns 500 `failed`, "Something went wrong" |
| 6 | Remove the oldest approval, as if answered at the computer |
| 0 | Reset everything to the start state |

Injected approvals get a fresh ID, `createdAt` now and `expiresAt` now+45 s; on expiry they are removed and the session becomes `waiting`.

### 10.11 `Makefile` (must work with GNU Make 3.81)

```make
BIN       := bin/deck
MAX_BIN   := 10485760
MAX_PHONE := 51200
SRC       := cmd internal web test

.PHONY: build test check fmt vet windows lint-web size-web mock app e2e clean

build:
	mkdir -p bin
	go build -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/deck
	@n=$$(wc -c < $(BIN)); echo "$(BIN): $$n bytes"; test $$n -le $(MAX_BIN)

test:
	go test -race ./...

fmt:
	@out=$$(gofmt -l $(SRC)); test -z "$$out" || { echo "gofmt needed:"; echo "$$out"; exit 1; }

vet:
	go vet ./...

windows:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...

lint-web:
	@! grep -rnE '(inner|outer)HTML|insertAdjacentHTML|document\.write|createContextualFragment|DOMParser|srcdoc|(^|[^A-Za-z0-9_])eval\(|new Function' web --include='*.js' --include='*.html'
	@! grep -rnE '<[^>]*[[:space:]](on[a-z]+|style)[[:space:]]*=|<style|<script>|<script type="module">' web --include='*.html'
	@! grep -rnE 'https?://|@import|gradient\(|backdrop-filter|box-shadow' web --include='*.html' --include='*.css'
	@! grep -rnE '#[0-9A-Fa-f]{3,8}([^A-Za-z0-9_-]|$$)' web/phone web/admin --include='*.css'

size-web:
	@n=$$(cat web/phone/* web/shared/* | wc -c); echo "phone page: $$n bytes"; test $$n -le $(MAX_PHONE)

check: fmt vet test windows lint-web size-web

mock:
	go run ./cmd/mockdeck

app: build
	@test -f packaging/build.sh || { echo "packaging/build.sh is missing (task B1)"; exit 1; }
	sh packaging/build.sh $(BIN) build

e2e: build
	go test -count=1 -tags e2e ./test/e2e/...

clean:
	rm -rf bin build
```

- `packaging/build.sh <binary> <outdir>` is B1's file; it gets names with `eval "$(go run ./cmd/brandinfo)"` and writes `<outdir>/<Name>.app`.
- CSS colours outside `web/shared` must be tokens; `#id` selectors made only of hex letters are therefore also refused, so use classes.
- `make build` after F1 builds the placeholder.

### 10.12 `.gitignore`

```
/bin/
/build/
/spike/
.DS_Store
*.test
*.out
.claude/settings.local.json
```

### 10.13 Remaining choices for F1

1. **Test JS without Node:** the vector page is the only JS test. The coordinator opens it in Chrome and checks the title is `PASS`. The coder does not install or run Node or Bun.
2. **Go tests F1 writes:** `model_test.go`, `fake/fake_test.go` (interface assertion, OpenApp events, Fail, clamp, menu click), `web/web_test.go` (symbol names, three folders embedded), `cmd/mockdeck/main_test.go` (all fixtures load; `/`, `/s/shared/tokens.css`, `/ping` and a press return 200; the stream sends the four events in order).
3. **Logging everywhere:** standard `log/slog`, text handler to stderr. Mock logs one line per request: method, path, status.
4. **Error text:** a sentence for people, sentence case, no final code or stack.
5. **Comments:** one doc comment per exported Go name; no comments that repeat the code; no TODOs.
6. **JS style:** ES2022 modules, 2 spaces, single quotes, semicolons, no classes unless state needs one, no default exports.
7. **CSS style:** 2 spaces, kebab-case classes, state through `data-*` attributes, no `!important` except `[hidden]`.
8. **Browser floor:** Safari 16.4, Chrome 111. No polyfills.
9. **Go server in the mock:** `http.ServeMux` with method patterns (`"POST /api/press"`), no write timeout on the stream, `ReadHeaderTimeout` 5 s, clean stop on Ctrl-C.
10. **File modes:** directories 0755, files 0644 in the repository.
11. **SSE framing:** `event: <name>\ndata: <json>\n\n`, flushed each time; headers `Content-Type: text/event-stream`, `Cache-Control: no-store`, `X-Accel-Buffering: no`.
12. **mockdeck layout:** `main.go` (flags, start, stdin), `phone.go`, `admin.go`, `state.go`, `static/vectors.html`, `static/vectors.js`. It may import `model`, `brand`, `platform/fake` only.
13. **README:** none in F1.
14. **F1 is done when** all of these hold: `make check` passes; `make build` passes; `make mock` serves both pages; `curl -X POST 127.0.0.1:47900/mock/1` produces an `approvals` event on an open stream; the vector page title is `PASS`; `go list -m all` prints only `deck`.

**Not verified by running:** none of this code or the Makefile was executed. I tested only the HTML and script-ban grep patterns on sample lines with this Mac's `grep`, and confirmed Make is 3.81.
---

## 11. Task details

Where this section conflicts with sections 1–10, this section wins.

### Note for the user (please pass on)

> Your company controls Claude Code's settings on this Mac. A company hook stops Claude agents from editing those settings files, and another company hook watches for changes to them. Our **Turn on** button would make exactly that kind of change, because connecting the deck to Claude means adding hook entries to a Claude settings file.
> - The company rule we hit applies to Claude's own tool calls. We don't know whether it, or CrowdStrike, also reacts to a program you click yourself.
> - The watching hook can silently cancel a change for sessions already running. New sessions may still pick it up, or IT may be alerted.
> - A click that works is not the same as permission. **Please ask IT before using Turn on here.** The button stays off until you press it, and everything except Claude control works without it.

### 11.0 Corrections

| # | Correction |
|---|---|
| A | **S1 and all real-session checks are done by the user by hand** (11.1). Nothing waits for them. The default stays `handoff` |
| B | New task **N1** and package `internal/sessions` (session table), after C1 and C2 and before H1. I1 no longer builds sessions |
| C | `hub.Subscribe(deviceID) (*Sub, error)` |
| D | `macro.New(env Env, onChange func([]model.Run)) *Engine`; `Start(m model.Macro, projects []model.Project) (string, error)` |
| E | `claude.Options` is replaced by the struct in 11.9 |
| F | Tier `tap` is stricter than 3.9; the rules in 11.9 replace it |
| G | App names are what Finder shows (`displayNameAtPath`). My remark that the Dock's "Grok Build" label is wrong was itself wrong: macOS reports that name for `/Applications/Cursor.app` today |
| H | D3 generates the LaunchAgent plist in code. `packaging/` has no LaunchAgent template |
| I | U1 also owns `web/phone/feel.js` and `web/phone/panels.js` |
| J | `mountApproval` options gain `now()` (server time in ms) and `buzz(kind)`; `mountSession` gains `buzz`. The F1 stubs ignore them |
| K | `ClaudeStatus.policy` is `ok`, `managed` or `blocked` |
| L | `config → Layout` conversion lives in `internal/actions`; the icon cache lives in `internal/httpd` |
| M | Import rule additions: `sessions` may import `claude` and `claudecli`; `actions` may import `store`, `macro`, `claude`, `claudecli`, `sessions` |
| N | Android Chrome is the first target (11.1) |

### 11.1 Rules and decisions for all tasks

**Blocked calls.** If any tool call is denied by a policy or permission, **stop and report the exact message**. Do not rephrase, encode, split, rename or reroute it, and do not use another tool for the same effect. Write Claude settings paths as one plain literal, such as `filepath.Join(home, ".claude/settings.json")`; never break the text up. No agent may press **Turn on** or **Turn off** in the real product, including through browser automation. In mockdeck it is fine, because no file is written.

**Hand checks by the user (replaces S1 and "Claude, real" in section 7).** Only after IT agrees. Possible once I1 is done:
1. Make an empty folder, for example `~/deck-sandbox`. Run `make build`, then `./bin/deck -dev -data /tmp/deck-try -lan=off`.
2. In the editor's Claude page choose "One project", enter the folder, press "Show what will be added", then "Turn on". If that fails, press "Copy" and paste the JSON by hand.
3. In a terminal: `cd ~/deck-sandbox && claude --permission-mode manual --model haiku`. Ask: "Run `touch a.txt`".
4. With the deck open on the phone or at the printed address, note: (a) is the terminal question visible and answerable while the phone shows it; (b) after answering in the terminal, does the phone item vanish; (c) after approving on the phone, does the terminal continue at once.
5. Ask: "Ask me a multiple-choice question", and answer on the phone (d). Start a long task and hold Stop on the phone (e).
6. Quit the deck and run another command: no hook error should appear (f).
7. Repeat step 3 with the folder open in Cursor (h). The agent's log prints `entry=` for each session (g).
8. Press "Turn off" and delete the folder.

| Result | Change |
|---|---|
| a = yes | `store.DefaultConfig`: hold `race` |
| h = yes and `entry` is distinct for Cursor | add that value to `claude.RaceEntries` |
| d = no | `claude.AnswerQuestions = false` |
| e = no | `claude.InteractiveStop = false` |
| b = no, c = no, f = no | report; no constant exists |

**Android decisions**

| Topic | Decision |
|---|---|
| Vibration | Works on plain HTTP. `navigator.vibrate`: `down` 8 ms, `hold` 20 ms, `fail` [30,60,30], `call` [40,80,40]. On by default, toggle on the phone. Skipped when missing (iPhone) |
| Screen awake | Chrome keeps the screen on for a **muted** playing video only if it is visible and large. So the video is `position:fixed; inset:0; width:100%; height:100%; object-fit:fill`, behind the UI, black, no audio track. No audio track also means it never interrupts phone music |
| Full screen | `requestFullscreen()` from a tap. The strip shows "Full screen" when supported and not active. This replaces installing on Android |
| Back gesture | Closes the open sheet or screen first, using the History API |
| Home screen | On HTTP Android only makes a shortcut and shares storage with Chrome, so the URL carries **no key**. The `#d=` form is used on iOS only |
| `.local` | Tried on both. It must answer **twice in a row** within 1.5 s each, else stay on the IP |
| Test order | Android Chrome first, then iPhone |

**Logitech.** Leave it untouched. If found, the Claude page says: "Logi Options+ also has Claude hooks here. You can leave them. If phone answers arrive late, remove them in Logi Options+."

**Common Go rules.** Errors are package variables named `Err…`. No package-level mutable state except in cgo packages. Every goroutine ends with its owner's `Close`, `Stop` or context. Tests need no network beyond loopback.

---

### 11.2 D1 Apps

**Files:** `doc.go`, `apps_darwin.go`, `apps_darwin.h`, `apps_darwin.m`, `apps_darwin_test.go`.
cgo flags: `-x objective-c -fobjc-arc`, `-framework AppKit -framework Foundation -framework SystemConfiguration`.

```go
var ErrNotFound = errors.New("app not found")
func Installed() ([]platform.App, error)
func Pinned() ([]platform.App, error)
func Running() []platform.App
func Front() (platform.App, bool)
func IconPNG(path string, px int) ([]byte, error)
func Open(ctx context.Context, id string) error
func OpenPath(ctx context.Context, path, appID string) error
func OpenURL(ctx context.Context, url string) error
func Owner(pid int, cwd string) (platform.App, bool, error)
func Hostname() string
func Observe(fn func(platform.EventKind))   // call once
```

- **Data across cgo:** Objective-C returns UTF-8 JSON (`NSJSONSerialization`) or PNG bytes in a `malloc` buffer with a length; Go copies and calls `C.free`. Every C function body is inside `@autoreleasepool`. C never keeps Go pointers.
- **App record:** ID is the bundle identifier; skip bundles without one. Name is `displayNameAtPath:` without a trailing `.app`. Path is the bundle path.
- **Installed:** roots in order `/Applications`, `/System/Applications`, `~/Applications`, plus `/System/Library/CoreServices/Finder.app`. Look for `*.app` in each root and one folder deeper; never inside a bundle. Skip `LSBackgroundOnly`. Keep the first per ID. Sort by name, case-insensitive. Cache for 60 s.
- **Pinned:** `NSUserDefaults initWithSuiteName:@"com.apple.dock"`, `persistent-apps`, in order; use `tile-data.file-data._CFURLString`; keep entries whose path exists and has an ID.
- **Running:** `activationPolicy == Regular`, sorted by name.
- **Icon:** `iconForFile:` drawn into an sRGB `NSBitmapImageRep` of exactly px×px, PNG. px 16–512, else error. Missing path → `ErrNotFound`.
- **Open:** `URLForApplicationWithBundleIdentifier:` (nil → `ErrNotFound`), then `openApplicationAtURL:configuration:completionHandler:` with `activates=YES`. The completion block calls an exported Go function with a `cgo.Handle` to a buffered channel. Wait for it, `ctx`, or 10 s ("Timed out opening the app"). The callback deletes the handle, also after a timeout.
- **OpenPath:** path must exist, else error "File not found". With `appID` use `openURLs:withApplicationAtURL:`; else `openURL:configuration:`. **OpenURL** the same with the string; nil URL → "Not a valid address".
- **Owner:** algorithm of 3.2 on the output of `/bin/ps -axo pid=,ppid=,command=`, in a pure function `ownerFrom(psOutput string, pid int, cwd string) (appPath string, openCwd bool, ok bool)`; at most 20 parents. Then read ID and name from the bundle.
- **Hostname:** `SCDynamicStoreCopyLocalHostName`, lower case, plus `.local`; `""` if null.
- **Observe:** blocks on `NSWorkspace.sharedWorkspace.notificationCenter`, queue nil: didLaunch and didTerminate → `AppsChanged`; didActivate → `FrontChanged`; didWake → `Woke`. They fire only while D3's main loop runs.
- Safe from any goroutine; no function requires the main thread.

**Tests:** `TestInstalledHasNotes`; `TestInstalledUniqueIDs`; `TestPinnedNotEmpty` (paths exist); `TestIconIs180PNG`; `TestIconMissing`; `TestOpenUnknown`; `TestOwnerFrom` (table with the two chains of 3.2, a loop, and an unknown pid); `TestHostname`; `TestOpenNotes`, skipped unless `DECK_UI_TESTS=1` (opens Notes twice, front is Notes within 5 s, then reopens the previous front app).
**Accept:** `go vet ./internal/osx/apps && go test -race ./internal/osx/apps && DECK_UI_TESTS=1 go test -run TestOpenNotes ./internal/osx/apps`.

### 11.3 D2 Audio

**Files:** `doc.go`, `audio_darwin.go`, `audio_darwin.h`, `audio_darwin.m`, `audio_darwin_test.go`. Frameworks CoreAudio, AudioToolbox, Foundation.

```go
var ErrNoVolume = errors.New("This output has no volume control")
var ErrNoMic    = errors.New("No microphone found")
func Get() (platform.Audio, error)
func SetVolume(pct int) error
func SetMuted(on bool) error
func SetMicMuted(on bool) error
func Observe(fn func())   // call once
```

- Use `AudioObjectGet/Set/HasProperty/IsPropertySettable` on the default output and input device; element `kAudioObjectPropertyElementMain`.
- Volume: `kAudioHardwareServiceDeviceProperty_VirtualMainVolume`, output scope. 0–100 rounded to the nearest integer; clamp input. Property missing → `Get` reports 100, `SetVolume` returns `ErrNoVolume`.
- `SetVolume` above 0 also unmutes.
- Mute: `kAudioDevicePropertyMute`, output scope. If missing or not settable: remember the volume, set 0; unmute restores it (50 if unknown).
- Mic: the same with input scope and the virtual main volume of the input; unknown restore value 75. `MicMuted` is mute = 1, or no mute property and volume 0. No input device → `HasMic` false and `ErrNoMic`.
- Remembered values are keyed by device ID in memory.
- **Observe:** `AudioObjectAddPropertyListenerBlock` on one serial dispatch queue for default-output and default-input changes on the system object, and volume and mute on both devices. When a default device changes, remove the old device's listeners and add the new ones. The block calls an exported Go function; Go merges calls within 100 ms into one `fn()`.
- Never open an audio stream or use AVFoundation.

**Tests** (restore everything with `t.Cleanup`; skip when the property is missing): `TestVolumeRoundTrip` (set 30, read 29–31, compare with `osascript -e 'output volume of (get volume settings)'`); `TestMuteRoundTrip`; `TestMicRoundTrip`; `TestObserveFires` (within 2 s); `TestClamp`.
**Accept:** `go test -race ./internal/osx/audio`. No permission dialog may appear; if one does, stop and report.

### 11.4 D3 Shell

**Files:** `doc.go`, `shell_darwin.go`, `shell_darwin.h`, `shell_darwin.m`, `login_darwin.go`, `shell_darwin_test.go`, `login_darwin_test.go`. Frameworks AppKit, CoreImage.

```go
func Run(ctx context.Context, ready func(platform.UI), onMenu func(id string)) error
func SetClipboard(text string) error
func Lock() error
func QRMatrix(text string) ([][]bool, error)
func KeepResponsive(on bool)
func LoginItem() bool
func SetLoginItem(on bool) error
```

- **Run:** if `pthread_main_np() == 0` return error "Run must be called on the main thread". The caller has locked the OS thread in `init`. Create `NSApplication`, policy accessory, status item, call `ready` in a goroutine, then `[NSApp run]`. On `ctx` end: dispatch to main `[NSApp stop:nil]` and post one dummy `NSEventTypeApplicationDefined` event so the loop returns. Only one `Run` per process.
- **UI:** `SetMenu` sends JSON to C, which rebuilds the `NSMenu` on the main queue with `dispatch_async`. Item clicks call an exported function with the item ID; Go calls `onMenu` in a new goroutine. Disabled items have no action. `autoenablesItems = NO`.
- **Icon:** 18×18 template image drawn in code: 2×2 squares of 6 pt with a 2 pt gap, centred. Normal is 1.5 pt outlines; `SetAttention(true)` is filled.
- **SetClipboard:** general pasteboard, `clearContents`, `setString:forType:NSPasteboardTypeString`, on the main queue synchronously when the loop runs, else directly.
- **Lock:** `dlopen("/System/Library/PrivateFrameworks/login.framework/Versions/Current/login", RTLD_LAZY)`, `dlsym("SACLockScreenImmediate")`, `int (*)(void)`. Missing or non-zero → run `/usr/bin/pmset displaysleepnow`.
- **QRMatrix:** filter `CIQRCodeGenerator`, message as UTF-8, correction `M`. Render with a software `CIContext` to 8-bit grey; dark is below 128. CoreImage adds a 1-module light border (measured: 39 px for a 37-module code), so trim outer all-light rows and columns. Result is square, `[row][column]`, true is dark. Empty text → error.
- **KeepResponsive:** one `beginActivityWithOptions:NSActivityUserInitiatedAllowingIdleSystemSleep` token; repeated calls with the same value do nothing.
- **Login item:** file `~/Library/LaunchAgents/<brand.LaunchAgent>.plist`, mode 0644, written atomically, `RunAtLoad` true, `ProcessType` Interactive. Arguments: if the executable is inside `X.app`, `["/usr/bin/open","-g","<X.app>"]`, else `["<executable>"]`. XML-escape paths. Off deletes the file; missing is not an error. No `launchctl`. The directory is a package variable so tests can replace it. Not in tests: the real folder.

**Tests:** `TestQRRoundTrip` (20 URLs of 20–200 bytes, drawn at 8 px per module with a 4-module border and decoded with `CIDetector`); `TestQRSquare`; `TestClipboard` (restores the old text); `TestLoginItemFile` (temp dir: on, content, off, off again); `TestKeepResponsiveTwice`; `TestMenuManual`, skipped unless `DECK_UI_TESTS=1` (a helper started from `TestMain` runs the loop for 5 s with two items). `Lock` has no test; say so in its comment.
**Accept:** `go test -race ./internal/osx/shell`.

### 11.5 A1 Auth

**Files:** `auth.go` (errors, device key), `verify.go`, `pairing.go`, `admin.go`, `limiter.go`, and one test file each.

```go
var ErrAuth  = errors.New("not signed in")
var ErrClock = errors.New("clock differs")
var ErrGone  = errors.New("code expired")

func DeviceKey(secret []byte, deviceID string) []byte
func NewVerifier(lookup func(id string) ([]byte, bool), clock func() time.Time) *Verifier
func (v *Verifier) Verify(r *http.Request, body []byte) (string, error)

func NewPairing(clock func() time.Time) *Pairing
func (p *Pairing) New() (id, secretB64 string, exp time.Time)
func (p *Pairing) Secret(id string) ([]byte, bool)         // live and unused only; use as Verifier lookup
func (p *Pairing) Complete(id, deviceID string) ([]byte, error) // once; returns the device key; else ErrGone
func (p *Pairing) Status(id string) (status, deviceID string)   // waiting | paired | expired

func NewAdmin(clock func() time.Time) *Admin
func (a *Admin) NewCode() string
func (a *Admin) Login(code string) (token string, ok bool)
func (a *Admin) Check(token string) bool

func NewLimiter(clock func() time.Time) *Limiter
func (l *Limiter) Fail(ip string)
func (l *Limiter) Blocked(ip string) bool
```

- `clock` nil → `time.Now`.
- **Verify:** split `X-Deck-Auth` on single spaces into exactly 5 parts, first `v1`. Nonce must decode to 12 bytes, signature must be 64 lower-case hex. Path is `r.RequestURI`. Order: key lookup, signature with `hmac.Equal`, then time (`ErrClock` when more than 60 s off), then nonce. A wrong signature is always `ErrAuth`, so clock details go only to a real device.
- **Nonces:** per device, stored until `ts + 61 s`; expired ones are dropped at each call; more than 4096 live → `ErrAuth`.
- **Pairing:** `pairId` is `model.NewID("p")`. A new offer expires the previous unused one. Life is 2 minutes. Keep the last 8 for `Status`; unknown → `expired`.
- **Admin:** code `NewToken(16)`, 60 s, once, at most 5 live (oldest dropped). Token `NewToken(32)`, 12 h, stored as SHA-256; at most 10 live.
- **Limiter:** 10 `Fail` calls within 60 s block that IP for 60 s from the tenth. At most 1024 IPs; drop the oldest.

**Tests:** `TestVectors`; `TestVerifyRejects` (each header part broken, changed body, path, method, query); `TestReplay`; `TestClockWindow` (59 s passes, 61 s is `ErrClock`, bad signature with bad time is `ErrAuth`); `TestPairOnce`; `TestPairExpires`; `TestNewOfferEndsOld`; `TestAdminCodeOnce`; `TestAdminExpiry`; `TestLimiter`; `TestConcurrentReplay` (one success from 50 goroutines).
**Accept:** `go test -race ./internal/auth`.

### 11.6 A2 Store

**Files:** `store.go`, `files.go`, `validate.go`, `defaults.go`, `migrate.go`, tests alongside.

```go
var ErrConflict = errors.New("changed in another window")
var ErrNewer    = errors.New("settings were made by a newer version")
type ValidationError struct{ Path, Message string }       // Error() = Path + ": " + Message

func Open(dir string) (*Store, error)
func (s *Store) Fresh() bool                 // true until config.json exists
func (s *Store) Config() (model.Config, int)
func (s *Store) SaveConfig(c model.Config, rev int) (int, error)
func (s *Store) OnConfig(fn func(model.Config, int))   // after each save, outside the lock
func (s *Store) Inst() string
func (s *Store) Devices() []model.Device
func (s *Store) DeviceKey(id string) ([]byte, bool)    // Verifier lookup
func (s *Store) PutDevice(d model.Device) error
func (s *Store) DeleteDevice(id string) error          // unknown is nil
func (s *Store) Touch(id string, t time.Time)          // memory; written at most every 10 min and on Close
func (s *Store) HookToken() string
func (s *Store) HookHeaderPath() string
func (s *Store) ControlToken() string
func (s *Store) LogDir() string
func (s *Store) Close() error
func DefaultConfig(pinned []platform.App, hasClaude bool) model.Config
func Validate(c model.Config) *ValidationError
```

- Directory 0700, files 0600. `devices.json` is `{"version":1,"inst":"i_…","devices":[]}`. Tokens are 32 random bytes, created once. `hook.hdr` is `X-Deck-Hook: <token>\n`.
- Returned configs are deep copies (marshal and unmarshal).
- **Revision** is in memory and starts at 1. Order in `SaveConfig`: validate, compare revision, write, increment, notify.
- **Atomic write:** temp file `.<name>.tmp-<random>` in the same folder, write, `Sync`, close; copy the current file to `<name>.bak` the same way; rename; sync the folder. On open, delete leftover temp files.
- **Loading:** read `version` leniently first. Higher → `ErrNewer`. Lower → `migrate`. Then `DecodeStrict` and `Validate`. If that fails: move the file to `config.json.broken-<unix seconds>`, try `.bak`; if that fails too, behave as fresh and log a warning. `devices.json` broken → same, ending with no devices.
- `migrations` is a `map[int]func(map[string]any) error`, empty now.
- **DefaultConfig:** settings of 3.7; empty projects, prompts, macros; profile `main` "Main"; page `apps` "Apps" with `k_app0…` (label = app name, icon auto, up to 20); then slot 20 `k_mic` "Mic", 21 `k_voldn` "Quieter", 22 `k_volup` "Louder", 23 `k_lock` "Lock", icons `symbol` `mic`, `vol-down`, `vol-up`, `lock`, no hold; page `claude` "Claude" when found. If F1's `config/default.json` differs, report it; do not edit it.

**Validation**, first error wins, walking in file order:

| Path | Rule | Message |
|---|---|---|
| any `id` | `ValidID`, unique in its list; key IDs unique in the whole config | "Not a valid ID" / "Used twice" |
| any `name` | 1–40 characters after trimming | "Enter a name" / "Use at most 40 characters" |
| `settings.port`, `adminPort` | 1024–65535, different | "Choose a port from 1024 to 65535" / "Ports must differ" |
| `settings.claude.hold` | known value | "Unknown value" |
| `settings.extraHosts[i]` | host name or IP without port, at most 10 | "Not a valid host name" |
| `projects[i].path`, `path`, `cwd` | starts with `/`, `~/` or `${project.path}` | "Enter a full path" |
| `prompts[i].text`, `claude.new` prompt | at most 5000 characters, not starting with `-`; prompt text not empty | "Enter the prompt" / "Too long" / "Can't start with a dash" |
| lists | limits of 3.7, at least one profile and one page each | "Too many" / "Add at least one page" |
| `keys[j].slot` | 0–23, unique on the page; no keys on `sessions` pages | "Slot is taken" / "Not a valid slot" / "This page fills itself" |
| `label` | at most 40 | "Use at most 40 characters" |
| `icon` | known type; symbol in `model.Symbols`; text 1–3 characters; app not empty; auto has no value | "Unknown icon" |
| `action.type` | known; `input.*` | "Unknown action" / "Not available in this version" |
| action and step fields | exactly those of 3.7 and 3.8; required ones present | "Missing" / "Not used here" |
| references | macro, project, prompt, page (same profile), profile exist | "No longer exists" |
| `url` | parses, has a scheme; not `file`, `javascript`, `data`; `wait.http` only http or https | "Enter a full address" / "This kind of address isn't allowed" |
| `script` | 1–10000 characters | "Enter a script" |
| ports in steps | 1–65535 | "Not a valid port" |
| `ms`, `timeoutMs` | 0–60000 (delay 1–60000), timeout 0–3600000 | "Too long" |
| `${…}` | only the two known names, and only if the macro has a project | "Choose a project for this macro" / "Unknown placeholder" |
| `clipboard` text | 1–100000 | "Enter the text" |

**Tests:** `TestFreshThenSave`; `TestDefaultMatchesFixture`; `TestFullFixtureValid`; `TestValidateTable` (one case per row); `TestConflict`; `TestLeftoverTemp` (a half-written temp file never harms the config); `TestBrokenUsesBackup`; `TestBothBroken`; `TestNewerRefused`; `TestModes`; `TestCopyIsolated`; `TestTouchBatched`; `TestDeleteDevice`.
**Accept:** `go test -race ./internal/store`.

### 11.7 A3 Hub

**Files:** `hub.go`, `hub_test.go`.

```go
var ErrFull   = errors.New("too many phones connected")
var ErrClosed = errors.New("stream closed")
func New() *Hub
func (h *Hub) SetLayout(l model.Layout)
func (h *Hub) Update(fn func(*model.State))
func (h *Hub) State() model.State                 // deep copy
func (h *Hub) SetApprovals(items []model.Approval)
func (h *Hub) Subscribe(deviceID string) (*Sub, error)
func (h *Hub) Phones() int                        // open streams
func (h *Hub) Online(deviceID string) bool
func (h *Hub) OnPhones(fn func(n int))            // call once; runs outside the lock, in order
func (h *Hub) Kick(deviceID string)
func (h *Hub) Close()
func (s *Sub) Next(ctx context.Context) (event string, data []byte, err error)
func (s *Sub) Close()
```

- The hub stores one marshalled JSON per section. A `Sub` holds three dirty flags and a 1-slot wake channel, never a queue.
- `Next` returns dirty sections in the order layout, state, approvals; a new `Sub` starts with all dirty. `hello` and heartbeats are written by `httpd`, not here.
- `Update` applies `fn` at once and schedules a send 50 ms later if none is pending. If the JSON apart from `rev` is unchanged, nothing is sent and `rev` stays. Revisions start at 1 per section. `SetLayout` and `SetApprovals` mark dirty immediately, also only on change.
- More than 3 streams of one device: the **oldest is closed**, so a reconnecting phone is never refused. More than 8 in total: `ErrFull`.
- `Close`, `Kick` and hub `Close` make `Next` return `ErrClosed`.

**Tests:** `TestInitialOrder`; `TestCoalesce` (100 updates, one event, `synctest`); `TestUnchangedSilent`; `TestSlowClientLatestOnly`; `TestFourthReplacesFirst`; `TestFull`; `TestKick`; `TestPhonesCallback`; `TestRace`.
**Accept:** `go test -race ./internal/hub`.

### 11.8 M1 Macro engine

**Files:** `engine.go`, `steps.go`, `shell.go`, `proc_darwin.go`, `proc_other.go`, `system.go`, `tail.go`, tests.

```go
var ErrBusy    = errors.New("already running")
var ErrTooMany = errors.New("Too many macros running")
type ClaudeRunner interface { NewSession(ctx context.Context, mode, cwd, prompt string) error }
type Env struct { Platform platform.Platform; Path, Home, LogDir string; Claude ClaudeRunner; Log *slog.Logger }
func New(env Env, onChange func([]model.Run)) *Engine
func (e *Engine) Start(m model.Macro, projects []model.Project) (string, error)
func (e *Engine) Cancel(runID string) bool
func (e *Engine) CancelMacro(macroID string) bool
func (e *Engine) Runs() []model.Run
func (e *Engine) Tail(runID string) (model.RunDetail, bool)
func (e *Engine) Stop()                                   // cancel all, wait at most 4 s
func System(p platform.Platform, op string, value *bool) error
```

- `onChange` gets the full list, sorted by macro ID, after every change, one call at a time, outside locks. A finished run stays until the next run of that macro or 10 minutes, then disappears with an `onChange`.
- Zero steps → ends `ok` at once. `onError: continue` logs the error and goes on; the final status is `ok`.
- **System:** volume up and down are ±6 from the current value; mutes toggle when `value` is nil; `volume.*` ignores `value`; `lock` calls `Lock`.
- **Labels** when `Step.Label` is empty: "Opening app", "Opening file", "Opening page", "Running command", "Waiting for port N", "Waiting for page", "Waiting for app", "Waiting", "Copying", "Running shortcut", "System", "Starting Claude".
- **Errors** (`Run.Error`): "App not found", "File not found", "Exit code N", "Timed out", "Port N didn't open", "Page didn't answer", "App didn't start", "App didn't come forward", "Shortcut failed", "No project chosen", "Cancelled"; anything else "Didn't work" with the detail in the tail.
- **Waits:** try at once, then every 250 ms. Port: dial `127.0.0.1` and `::1`, 200 ms each. HTTP: GET, 2 s per try, status below 500, certificate checks off for `localhost` and loopback only.
- **Paths:** substitute variables, then `~/` with `Env.Home`. `cwd` default: project path, else home; missing folder → "File not found".
- **Shell:** `exec.CommandContext("/bin/zsh","-c",script)`, own process group, `Cancel` sends SIGTERM to the group; a timer sends SIGKILL 3 s later; `WaitDelay` 4 s; `ErrWaitDelay` after exit 0 counts as success. Stdin is `/dev/null`. Environment: parent's without `CLAUDE*`, `PATH` from `Env.Path`, plus `NO_COLOR=1`, `TERM=dumb` and the two `DECK_*` variables when a project exists.
- **Output:** stdout and stderr merged; strip ANSI escapes and control characters except tab; lines cut at 500 characters; ring of 200; `Tail` gives the last 20.
- **Detach:** new session (`Setsid`), output to `LogDir/<macroID>-<step>.log` truncated at start, 0600. If it exits non-zero within 300 ms the step fails; else success. It is reaped in the background and not stopped by cancel or `Stop`.
- `proc_other.go` (`//go:build !darwin`): no process groups; `Kill` on cancel. The shell is still `/bin/zsh`, so the step fails cleanly on Windows.
- `claude.new`: `cwd` is that project's path; `Env.Claude` nil → "Claude isn't available".

**Tests:** one per step type on the fake; `TestOnErrorContinue`; `TestBusy`; `TestFifthRefused`; `TestCancelKillsChildren` (`sleep 60 & wait`, no survivors); `TestTimeout`; `TestInjection` (project path containing `"; touch x`, no file created); `TestEnvClean`; `TestTailLimits`; `TestDetachSurvivesCancel` (cleaned up by the test); `TestUnlessPort`; `TestPrune`; `TestSystemToggle`.
**Accept:** `go test -race ./internal/macro && GOOS=windows CGO_ENABLED=0 go build ./internal/macro`.

### 11.9 C1 Approvals

**Files:** `broker.go`, `hook.go`, `approval.go` (payload to `Approval`), `visible.go`, `tier.go`, `reply.go`, `flags.go`, tests, `testdata/replies/*.json`.

```go
// flags.go: changed only after the user's hand checks (11.1)
var RaceEntries = map[string]bool{}
const AnswerQuestions = true
const InteractiveStop = true
const RaceHold, HandoffHold = 580 * time.Second, 45 * time.Second

var ErrGone, ErrHold, ErrInvalid
type Notifier interface { Notify(model.Approval) }      // called in a goroutine
type Event struct {
	SessionID, Cwd, Name, AgentID, Entry string          // Name = hook event name
	Pid int; Detail string; Background bool               // Detail: notification type, error or reason
}
type Options struct {
	Hold     func() string
	Phones   func() int
	Describe func(sessionID, cwd string) (name, project string)
	Notify   Notifier                                      // may be nil
	OnChange func([]model.Approval)                        // full list, oldest first
	OnEvent  func(Event)
	Log      *slog.Logger
}
func NewBroker(o Options) *Broker
func (b *Broker) HandleHook(w http.ResponseWriter, r *http.Request, event string)
func (b *Broker) Decide(id string, d model.Decision) error
func (b *Broker) RequestStop(sessionID string) (immediate bool)
func (b *Broker) ClearStop(sessionID string)
func (b *Broker) Stopping(sessionID string) bool
func (b *Broker) PhonesChanged(n int)
func (b *Broker) ReleaseAll()
```

- `httpd` has already checked the token. `HandleHook` reads the **whole body first** (8 MB limit, else 413), so a closed connection is noticed. Unknown event, or a name differing from the body → 400. Pid from `X-Deck-Ppid`, entry from `X-Deck-Entry`; bad values are ignored.
- Call `OnEvent` for every event before replying. Log only event, session ID, tool name and entry.
- **Hold:** `race` if the setting says so or `RaceEntries[entry]`; else `handoff`. In handoff with no phone, reply empty at once. When the phone count drops to 0, release handoff items after a 5 s grace unless a phone returns. More than 20 pending → reply empty.
- `Decide` checks in order: exists (`ErrGone`), valid for the kind (`ErrInvalid`), hold (`ErrHold`). `tool`: allow, always, deny, release. `question`: answer, deny, release. `plan`: allow, deny, release. Truncated: deny and release only.
- `answer`: every question answered; single = one option label; multi = labels in option order joined by `", "`. Reply uses the original `questions` value unchanged.
- Deny message default "Denied from phone"; plan deny default "Keep planning". Cut to 500 characters.
- `RequestStop`: if that session has pending items, deny all with `interrupt:true` and return true; else set the flag. The flag answers PreToolUse, PostToolUse and PostToolUseFailure with the stop replies, and clears on Stop, StopFailure, Interrupt, UserPromptSubmit, SessionEnd or after 10 minutes.
- **Input hash:** SHA-256 of tool name + `\n` + `json.Compact` of the input.
- If `AnswerQuestions` is false, questions get an empty reply and an `OnEvent` with `Detail:"question"`.

**Building the approval**

| Tool | Title | Body, kind |
|---|---|---|
| any with a string `command` | Run a command | command; reason = `description` |
| Edit | Edit a file | diff: `@ <path relative to cwd, else full>`, common leading and trailing lines as context (at most 3 each side), then old as `-`, new as `+` |
| Write | Create a file, or Replace a file if it exists | `@ path` and `+` lines |
| NotebookEdit | Edit a notebook | `@ path`, `+` lines of `new_source` |
| Read | Read a file | path, text |
| Glob, Grep | Search files | indented JSON |
| WebFetch | Open a web page | `url`, text |
| WebSearch | Search the web | `query`, text |
| `mcp__s__t` | Use s: t | indented JSON |
| AskUserQuestion | Question | empty |
| ExitPlanMode | Approve this plan | `plan`, text |
| other | Use `<tool>` | indented JSON |

- **Visible:** all shown strings pass `visible()`: keep `\n` and `\t`; every other rune of categories Cc, Cf, Zl, Zp, and every Zs except the normal space, becomes `\uXXXX` or `\UXXXXXXXX`; invalid UTF-8 becomes `\uFFFD`.
- **Truncate** after that at 64 KB on a rune boundary; truncated means tier `hold`.
- **Always:** `index` is the position in the original `permission_suggestions`. Label: rule contents joined by ", "; without content "Every <tool> call"; `setMode` "Allow edits in this session". Drop a suggestion if any rule allows all of Bash, PowerShell or Monitor (no content or `*`).

**Tier `tap`** only if all conditions hold; else `hold`:
- *Path is safe:* inside `cwd` after cleaning and resolving links of the parent folder, and no segment starts with `.`.
- `Read`, `Glob`, `Grep` with a safe path or none; `WebSearch`; `Edit`, `Write` with a safe path; questions; plans.
- `Bash`: split on spaces; every token matches `^[A-Za-z0-9_./:@=,+%-]+$`; no token starts with `/`, contains `..`, or has a segment starting with `.` other than `.` or `./x`. Then:

| Command | Allowed arguments |
|---|---|
| `pwd`; `ls`, `cat`, `head`, `tail`, `wc` | plain names; flags `-l -a -la -n` and numbers |
| `git status`, `diff`, `log`, `show` | plain names; `--stat --cached --staged --oneline --name-only --name-status --short -s -b -p` and `-<number>` |
| `git branch` | none, `-a`, `-v`, `-vv`, `--show-current` |
| `npm`, `pnpm`, `yarn`, `bun` + `test`, or `run` + `test`, `lint`, `build`, `typecheck` | none |
| `go test`, `vet`, `build` | plain names; for `test` also `-v -race -short` and `-run=`, `-count=` |
| `cargo test`, `check`, `build`; `pytest`; `make test` | plain names, except none for `make test` |

**Tests:** `TestReplies` (golden, byte-exact); `TestPermissionFixtures` (each hook fixture gives the expected `Approval`); `TestHandoffNoPhone`; `TestHandoffTimeout`; `TestRaceTimeout`; `TestPhoneGrace`; `TestGoneByDisconnect`; `TestGoneByEvents` (table); `TestSubagentEventKeepsPending`; `TestSecondDecisionGone`; `TestHoldRequired`; `TestTruncated`; `TestAnswerValidation`; `TestAlwaysRewrite`; `TestAlwaysDropsWholeBash`; `TestStopFlow`; `TestStopWithPending`; `TestNonDecisionBodiesEmpty` (every event); `TestVisible`; `TestTier` (at least 60 cases, including `git branch -D x`, `git diff --output=x`, `cat ../x`, `cat .env`, `go test -exec x`, `FOO=1 npm test`, a trailing newline). Use `httptest.NewRecorder` with a cancellable context, inside `synctest` where time matters.
**Accept:** `go test -race ./internal/claude`.

### 11.10 C2 Claude CLI

**Files:** `cli.go`, `deeplink.go`, `jsonspan.go`, `install.go`, `policy.go`, tests; `cmd/fakehook/main.go`.

This task writes code that edits a settings file **the caller names**. Its tests use only `t.TempDir()`; those files are never loaded by a Claude session. If any tool call is blocked, stop and report it (11.1).

```go
var ErrNotFound    = errors.New("Claude Code not found")
var ErrUntrusted   = errors.New("Open Claude once in this folder first")
var ErrPrompt      = errors.New("The prompt can't start with a dash")
var ErrInvalidJSON = errors.New("This settings file isn't valid JSON")
var ErrShape       = errors.New("This settings file has an unexpected hooks section")
var ErrChanged     = errors.New("The settings file changed. Show the plan again")

type Entry struct {
	PID int `json:"pid"`; ID string `json:"id"`; Cwd string `json:"cwd"`; Kind string `json:"kind"`
	StartedAt int64 `json:"startedAt"`; SessionID string `json:"sessionId"`; Name string `json:"name"`
	Status string `json:"status"`; State string `json:"state"`; WaitingFor string `json:"waitingFor"`
}
type Plan struct { Path string; Before, After []byte; Added, Foreign []string }

func Find(path, home string) string                 // on PATH, then <home>/.local/bin/claude; "" if none
func New(bin, path string, clock func() time.Time) *CLI
func (c *CLI) Bin() string
func (c *CLI) Version(ctx context.Context) (string, error)   // first word of `claude --version`
func (c *CLI) Roster(ctx context.Context) ([]Entry, error)
func (c *CLI) Stop(ctx context.Context, shortID string) error
func (c *CLI) StartBackground(ctx context.Context, cwd, name, prompt string) (string, error)
func DeepLink(cwd, prompt string) string
func AttachCommandFile(dir, bin, id string) (string, error)
func HookCommand(event, hdrPath string, port int) string
func Events() []string                              // the 11 names, order of the table in 3.9
func PlanInstall(settingsPath, hdrPath string, port int) (Plan, error)
func Install(p Plan) (backup string, err error)
func Uninstall(settingsPath string, port int) (removed int, err error)
func Status(settingsPath string, port int) (installed bool, foreign []string, err error)
func Policy(ctx context.Context, settingsPath string) string  // ok | managed | blocked
```

- **Running claude:** limits: roster 5 s, version 5 s, stop 15 s, background 30 s. Environment without `CLAUDE*`, with the given PATH. Folder: temp dir, except `StartBackground` (cwd). `bin` empty → `ErrNotFound`.
- **Roster:** output must be a JSON array, else error. Decode elements one by one; skip those that fail or have no `sessionId`.
- **Stop:** ID must match `^[a-z0-9]{4,16}$`. **StartBackground:** arguments `--bg --name <name> <prompt>`; prompt starting with `-` → `ErrPrompt`; ID from `backgrounded · ([a-z0-9]+)`; output containing "not trusted" → `ErrUntrusted`.
- **DeepLink:** `claude-cli://open?cwd=…&q=…`, query-escaped with `%20` for spaces; `q` left out when empty.
- **AttachCommandFile:** `<dir>/attach-<id>.command`, 0700: `#!/bin/zsh`, `clear`, `exec '<bin>' attach <id>`.
- **HookCommand:** exactly 3.9; single-quote paths, with `'` written as `'\''`.
- **Editing by byte ranges, never re-encoding.** `jsonspan.go` checks `json.Valid`, then finds the start and end of members and elements. Root must be an object, `hooks` an object, each event an array; otherwise `ErrShape`.
  - Install first removes our old handlers, then appends one group per event **at the end** of its array. Missing arrays are appended at the end of `hooks`; a missing `hooks` at the end of the root.
  - Remove: delete from the end of the previous sibling to the end of ours; with no previous sibling, up to the start of the next; with none, the container becomes `[]` or `{}`. Then remove an empty event array or `hooks` object that our removal emptied. If others added handlers to our group, delete only our handler.
  - Indentation copies the file's first indented line (default 2 spaces); a one-line file gets compact text. A missing or empty file is treated as `{}` and written with a final newline.
  - Our handlers are recognised by `127.0.0.1:<port>/hook/v1/`.
- **Install:** follow a symlink to its target; the current bytes must equal `Before`, else `ErrChanged`; back up to `<file>.deck-backup-20060102-150405` if it existed; temp file, same mode (0600 if new), rename; create a missing parent folder 0700. `Uninstall` writes the same way.
- **Foreign:** other handlers on `PermissionRequest` only. Text contains `logi-` → "Logi Options+"; `http` type → the URL's host; else the base name of the command's first word. Never return the full command.
- **Policy:** `blocked` if managed settings have `allowManagedHooksOnly` true, or `disableAllHooks` is true there or in the given file; `managed` if a managed source exists; else `ok`. Sources: `/Library/Application Support/ClaudeCode/managed-settings.json` and `/Library/Managed Preferences/com.anthropic.claudecode.plist` (convert with `/usr/bin/plutil -convert json -o - <file>`; if that fails, treat as managed). Paths are package variables for tests. Read only; never log contents.
- **fakehook:** flags `-command <string>` or `-settings <file> -event <name>`, and `-payload <file>`. Runs `/bin/sh -c <command>` with the payload on stdin, prints its stdout, exits with its code.

**Tests:** with a small shell script as a fake `claude`: `TestRoster`, `TestRosterOddShapes`, `TestRosterNotArray`, `TestStopRejectsBadID`, `TestStartBackground`, `TestUntrusted`; `TestDeepLink`; `TestHookCommandQuoting`; `TestInstallIntoEmpty`, `…Missing`, `…NoHooks`, `…WithForeignHooks` (ten handlers shaped like the Logitech ones); `TestRoundTripBytes` (install then uninstall equals the original, for 2 spaces, 4 spaces, tabs, one line, no final newline); `TestReinstallOnce`; `TestUninstallKeepsNeighbours`; `TestInvalidJSON`; `TestShape`; `TestSymlink`; `TestChanged`; `TestMode`; `TestForeignNames`; `TestPolicy`.
**Accept:** `go test -race ./internal/claudecli && go vet ./cmd/fakehook`.

### 11.11 N1 Session table

**Owns** `internal/sessions`. **Depends on** C1, C2.

```go
type Info struct { ID, ShortID, Cwd, Name, Kind string; PID int; Slot int }
func New(onChange func()) *Table
func (t *Table) Apply(e claude.Event)
func (t *Table) SetRoster(entries []claudecli.Entry, err error)
func (t *Table) SetApprovals(items []model.Approval)
func (t *Table) SetStopping(id string, on bool)
func (t *Table) Ack(id string)
func (t *Table) Get(id string) (Info, bool)
func (t *Table) Describe(id, cwd string) (name, project string)
func (t *Table) View() []model.Session              // by slot
func (t *Table) RosterState() string                // ok | unavailable | off (never polled)
```

- Name: roster name, else base name of `cwd`. Project: base name of `cwd`.
- **Slots:** a new session takes the lowest free slot. The first roster fills slots by `startedAt`. A freed slot stays empty until reused; others never move. A new ID with the same known `pid` inherits the slot (after `/clear`).
- Listed: live sessions (with `pid`), and background sessions with `state` `working`, `blocked`, or `done`/`failed` for 30 minutes. With a good roster, sessions missing from **two** rosters in a row are removed. Without one, 10 minutes after the last event. `SessionEnd` removes at once.
- Status order as in 3.9. UserPromptSubmit and PreToolUse → busy until Stop, StopFailure or Interrupt; a newer roster `idle` also ends busy after 5 s without events.
- Events with an `AgentID` never change status.
- `canStop`: background true; interactive `claude.InteractiveStop` and status busy, approval or question.
- `onChange` runs outside the lock and only when `View()` differs.

**Tests:** `TestStatusOrder` (table), `TestSlotStable`, `TestClearKeepsSlot`, `TestRosterLoss`, `TestTwoMissesRemove`, `TestDoneExpires`, `TestAck`, `TestSubagentIgnored`, `TestCanStop`.
**Accept:** `go test -race ./internal/sessions`.

### 11.12 U1 Phone deck

**Files:** `index.html`, `app.css`, `app.js` (boot, state, layers), `net.js`, `pair.js`, `deck.js` (grid), `panels.js` (profile list, session chooser, output, help), `feel.js` (vibration, full screen), `awake.js`, `awake.mp4`. Budget for these: 28 KB.

**`net.js`**
```js
export function createNet({ device, onEvent, onLink, onAuthLost })
// → { act(path, body), get(path), start(), stop(), retry(), now() }
```
- Link states: `on` after `hello`; `trying` 1 s after a loss; `lost` after 10 s; `off` when hidden.
- Stream: `fetch('/api/events', {headers, cache:'no-store', signal})`; decode with a streaming `TextDecoder`, split on `\n\n`, read `event:` and `data:`. A watchdog aborts after 35 s without bytes. Reconnect waits 0.5, 1, 2, 4, 8 s (then 8), reset after `hello`.
- `visibilitychange` hidden → abort. Visible, `pageshow`, `online` → abort any old stream and connect at once.
- Clock: `now()` = `Date.now()` + offset from `/ping` at start and from each `hello`. Error `clock` → set the offset from its `now`, retry once.
- `act`: rejects at once with `{code:'offline', message:'Not connected'}` unless `on`. Adds `rid = newId('r')`, 10 s limit. On a network error retry once after 500 ms with the **same rid** and a new signature.
- 401 `auth` → `onAuthLost()`.

**`pair.js`** `export async function loadDevice()` → device or `null`, painting its own screen while busy.
1. `#d=<id>.<key>`: store, strip the fragment.
2. `#p=<pairId>.<secret>`: GET `/ping`; if `local` is set and the page is not already on it, test `http://<local>:<port>/ping` twice (1.5 s each); if both return the same `inst`, `location.replace` there with the fragment. Else pair, derive the key, store, strip.
3. Else read `localStorage['deck.device']` = `{id, key, inst, name}`.

Device name sent: "Android phone", "iPhone", "iPad", else "Phone". Texts: "Connecting to MacBook" (host from `local`, else "your computer"); 410 "This code has expired. Click New code on the computer and scan again."; network "Can't reach the computer. Check that both are on the same Wi-Fi."; unpaired "Open Sidekey on your computer and choose Connect a phone."; removed "This phone was removed. Choose Connect a phone on the computer."

**Local storage:** `deck.device`, `deck.pin` (profile ID or absent), `deck.page.<profileId>` (page ID), `deck.buzz` (`0` = off), `deck.tip` (`1` = dismissed). Wrap access in try/catch.

**DOM**
```html
<video class="awake" muted playsinline loop aria-hidden="true"></video>
<main id="app" data-link="on">
  <header class="strip" data-mode="normal|alert">
    <button class="strip-main">Main <svg/></button>
    <span class="strip-marks"></span>
    <button class="strip-side">Full screen</button>
  </header>
  <div class="pager">
    <section class="page" data-page="apps"><button class="key">…</button>×24</section>
  </div>
  <div class="marks"><i data-on></i><i></i></div>
</main>
<div id="layers"></div>

<button class="key" data-id="k1" data-fill="normal|on|call|well" data-lamp="none|short|full|dim|ok|bad|busy|call" data-holdable data-compact>
  <span class="lamp"></span><span class="fill"></span>
  <span class="art"></span><span class="label"></span>
</button>
```
`.lamp` contains one `<i>` per step while a macro runs, `data-on` for finished ones. `.fill` is the hold lamp, shown only with `data-holdable`. Session keys use `.name`, `.word`, `.project` instead of art and label. `data-compact` is set by a `ResizeObserver` when a key is under 76 px tall. The awake video sits at `z-index:-1`, `#app` has a transparent background; `body` is black.

**`deck.js`**
```js
export function createDeck(root, { press, cancel, openApproval, openSession, openPanel, setProfile, buzz })
// → { update({layout, state, approvals, link}), showPage(id) }
```
- Rebuild DOM only when the profile or `layout.rev` changes. `state` changes only patch attributes and text that differ.
- **Profile choice** as in 3.5. A change waits while a finger is down or a layer is open.
- Session pages: a page of kind `sessions` becomes `max(1, ceil((highest slot + 1)/24))` pages. Empty: centred text "No Claude sessions", or "Turn on Claude in the editor on your computer." when not installed and roster is not `ok`.
- **View by kind:** `app`: `full` if `ref` is front, `short` if running. `system` `mic.mute`: fill `on` and symbol `mic-off` when muted; disabled (`well`, `--faint`) without a mic. `volume.mute`: fill `on` when muted. `macro`: from its run. `claude.approvals`: fill `call`, count as art, when above 0; label "Approvals", else label "Nothing waiting".
- **Local overrides** per key (lamp, label, end time) win over state, except that `call` always wins.
- **Press flow:** vibrate `down` on touch-down. Send on release. After 150 ms without reply lamp `dim`. `ok` → lamp `ok` 600 ms. `started` → nothing. `busy` → label "Hold to stop" 1.2 s. Error → lamp `bad`, label = message for 3 s, vibrate `fail`.
- **Handlers** for `attachPress`:

| Key | onTap | onHold | onEarly |
|---|---|---|---|
| plain | press | | |
| macro, no hold | failed → output panel; running → "Hold to stop"; else press | running → cancel; else press | |
| hold key | | running → cancel; else press with `held:true`; vibrate `hold` | failed → output panel; running → "Hold to stop"; else "Hold to run" |
| `page`, `profile` | go there (no request) | | |
| `claude.approvals` | first approval, if any | | |
| `claude.prompt` | session chooser | | |
| session key | its pending approval, else session sheet | | |

  `enabled` is `link === 'on'`. `data-holdable` is set for hold keys and running macros.
- `aria-label`: label plus state words, such as "Notes, running", "Start web, step 2 of 5", "API refactor, needs approval".

**`app.js` layers:** `openLayer(kind, mountFn)`: `kind` `screen` (covers everything) or `sheet` (from the bottom, `--key`, 1 px `--line` on top, at most 80% high, tapping outside closes). Adds a history entry; `popstate` closes the top layer; `close()` calls `history.back()`. Only one approval layer at a time. New approvals are passed with `update(items)`; the item the user chose is placed first when opening.
- **On connecting after being hidden or at start:** if approvals exist and no layer is open, open the approval screen. When one arrives while the deck is in view, do **not** open it: strip turns to alert and vibrates `call`.
- `strip-side` shows, first match: "Can't reach MacBook" (`--bad`, opens help), "Reconnecting" (`--dim`), "Full screen" (`--dim`), nothing.
- Alert strip: "1 waiting for you" / "2 waiting for you", whole strip is the button.

**`panels.js`:** `mountProfiles`, `mountChooser`, `mountOutput`, `mountHelp`, `mountHome`, each `(root, opts) → {destroy()}`.
- Profiles: rows "Follow the front app", each profile, then "Vibration" on/off (only if supported), "Full screen" (if supported), "Add to home screen", "Disconnect this phone" (hold). The current choice shows `check`.
- Output: macro name, "Exit code 1", the lines in `--well`, buttons "Run again" (hold if the key needs it) and "Close".
- Help: "Check that the computer is awake, Sidekey is running, and both are on the same Wi-Fi." with "Try again". If the page is on an IP: "If your network changed, scan a new code."
- Home, Android: "1. Open the Chrome menu. 2. Tap Add to home screen." iOS: "1. Tap Share. 2. Tap Add to Home Screen." with `#d=` in the URL only while open. The tip line of 4.6 appears on iOS only.

**`awake.js`:** `export function startAwake(video)`: on the first `pointerup`, if `keepAwake`: use `navigator.wakeLock` when present and re-request on visible; else set `src="/s/phone/awake.mp4"` and `play()`; replay on visible. On rejection return `false`, and the profile panel shows "Set the screen timeout to its longest while using the deck."
`awake.mp4`, made once: `ffmpeg -f lavfi -i color=c=black:s=16x16:r=1:d=10 -c:v libx264 -profile:v baseline -pix_fmt yuv420p -an -movflags +faststart web/phone/awake.mp4` (about 2 KB).

**Not in U1:** approval and session content (U2). U1 only imports them, links `/s/phone/sheets.css`, and provides the layer root.
**Accept:** `make lint-web size-web`, then under `make mock` in Chrome at 360×640, 412×785, 393×852, 852×343: no page scrollbars; every row of 4.3 seen; `/mock/3` shows Reconnecting and recovers; Back closes a sheet; a swipe never fires a key; no console errors. Report with one screenshot per size.

### 11.13 U2 Phone sheets

**Files:** `approval.js`, `session.js`, `sheets.css`. Budget 12 KB. Imports only from `/s/shared/`.

**Approval DOM**
```html
<article class="ap" data-kind="tool" data-tier="hold" data-guard>
  <header class="ap-top"><button class="ap-back" aria-label="Back"></button><span class="ap-name"></span><span class="ap-count">1 of 3</span></header>
  <h1></h1><p class="ap-where"></p><p class="ap-reason"></p>
  <div class="ap-body" tabindex="0"><div class="ln" data-t="ctx|add|del|path"></div></div>
  <div class="ap-more">14 more lines</div>
  <div class="ap-extra"><button class="ap-always"></button><button class="ap-desk"></button></div>
  <footer><button class="ap-no">Deny</button><button class="ap-yes"><span class="fill"></span>Approve</button></footer>
</article>
```
- Where: "web · ~/Work/web" (home shown as `~`: replace `/Users/<name>`); with an agent add "Asked by the Explore agent".
- **State per item:** `seen` becomes true when the body has no overflow or is scrolled within 4 px of the end. Until then Approve is disabled and `.ap-more` shows `ceil(hidden px / 20)`; tapping it scrolls one page.
- **Guard:** `data-guard` for 400 ms after showing an item; `enabled` returns false.
- **Approve:** tier `tap`: tap. Tier `hold`: text "Hold to approve"; early release shows "Keep holding" 1.2 s; sends `held:true`. **Deny:** tap denies; hold 600 ms denies with `interrupt:true`, text changes to "Deny and stop" at 300 ms.
- **Always:** one button per choice, "Always allow in this session: npm test", hold. **Desk:** "Answer at computer", sends `release`.
- While sending, buttons are disabled. Results, centred for 500 ms: "Approved", "Denied", "Denied and stopped", "Sent to the computer". Then the next item or `close()`.
- Errors: `gone` → as below; `offline` → "Not connected. Answer at the computer."; others → the message, buttons active again.
- **`update(items)`:** the shown item vanished without our answer → "Answered at the computer", or "Time is up. Answer at the computer." when `now() ≥ expiresAt`; 1.5 s, then next or close. New items only change the count.
- Truncated: no Approve; text "Too long to show in full. Answer at the computer."; Deny stays.
- **Question:** header text, question 20 px, options as `<button class="opt" role="radio|checkbox" aria-checked>`. One single-choice question: tap sends. Otherwise one question per view with "Next" and finally "Send answers". Answers joined with `", "` in option order. Footer: "Deny" becomes "Skip".
- **Plan:** body text; buttons "Keep planning" and "Approve plan"; the scroll-to-end rule applies.
- Diff lines render the leading character as text; colours by `data-t`.
- Landscape: body left, 60%; buttons right, stacked, Deny above Approve with a 24 px gap.
- Vibrate `hold` when a hold completes.

**Session sheet:** name, "web · Working"; rows "Bring to front", "Send a prompt" (expands the list, note "Copies the prompt. Paste it in the session."), "Stop" (hold; hidden when `canStop` is false; "Stops at the next step" while `stopping`). On opening a `done` session send `ack`. No prompts: "Add prompts in the editor." Success text of an action replaces its label for 1.2 s ("Copied", "Brought to front").

**Accept:** `make lint-web size-web`; with `/mock/1`, `/mock/2`, `/mock/6` step through every fixture in portrait and landscape at 360×640; `command-long` cannot be approved before the end; a double tap at the Approve position never approves two items; an expired item leaves by itself.

### 11.14 U3 Editor shell

**Files:** `index.html`, `admin.css`, `admin.js`, `api.js`, `phones.js`, `claude.js`, `settings.js`.

**`api.js`** `createApi({ onSignedOut })` → `get, post, put, patch, del`; Bearer token from `sessionStorage['deck.token']`; 15 s limit; rejects `{code, message, path}`; 401 → `onSignedOut`.

**DOM:** `<nav class="rail">` with five `<button data-page data-on>`; `<header class="bar"><h1/><span class="saved"/></header>`; `<section class="view">`.
- Start: `#c=<code>` → login, `history.replaceState` to remove it. Then `GET /admin/config`. Page kept in `location.hash` (`#layout`).
- Signed out: "Open the editor from the menu bar icon."
- `save(config)`: 400 ms after the last call, one `PUT` at a time; changes during a request are sent after it. Bar: "Saving", "Saved", or the error in `--bad`. 409: "Changed in another window." with a "Reload" button. 422: pass the error to the page through `document.dispatchEvent(new CustomEvent('deck:invalid', {detail:{path, message}}))`; the pages mark the field.
- Shared classes for U4 and U5, defined in `admin.css`: `.btn`, `.btn[data-main]` (accent), `.btn[data-danger]`, `.field` (label, control, `.hint`, `.error`), `.row`, `.list`, `.panel` (320 px), `.empty`. Controls 32 px high, `--key` fill, no border, focus outline.
- Below 960 px: "Make this window wider to edit."

**Phones:** `POST /admin/pair` on opening; QR as an `<img>` 240 px in a white square with 4 modules of space; address; "Expires in 1:42"; "New code". Poll status every 1 s while visible. Paired: "Android phone is connected." Expired: dimmed QR and "New code". List rows: name (editable), "Online" or "Last seen 3 days ago", "Remove" with a second click "Remove this phone?". Note: "The first time, macOS asks whether to accept incoming connections. Choose Allow." and "Use this only on a Wi-Fi network you trust. Commands are sent unencrypted."

**Claude:**

| Situation | Text |
|---|---|
| Not found | "Claude Code wasn't found on this computer." |
| Off | "Claude isn't connected. Sessions are listed, but you can't approve from the phone." |
| On | "Claude is connected. Approvals appear on your phone while the deck is open." |
| policy `managed` | "Your company manages Claude settings on this computer. Check with IT before turning this on." (above the button) |
| policy `blocked` | "Your company's Claude settings don't allow added hooks." and no Turn on button |
| Logitech | text of 11.1. Other tools: "<name> also answers permission prompts." |

Controls: scope "All projects" or "One project" with a path field; "Show what will be added" → path, events and the JSON in a scrolling code area, with "Copy", "Cancel", "Turn on". After success: "Added. A backup is at <path>. Restart open Claude sessions if they don't appear." "Turn off" removes. Hold policy, two radio rows: "Phone first: the phone has 45 seconds, then the computer asks" (`handoff`), "Both at once: the first answer counts" (`race`).

**Settings:** "Start at login", "Follow the front app", "Keep the phone awake", addresses (read only), version. Port fields are not shown.
**Accept:** `make lint-web`; under mockdeck: all flows above, session end by deleting the token, 409 through a second window.

### 11.15 U4 Layout editor

**Files:** `layout.js`, `layout.css`.

- **Layout:** toolbar (profile `<select>`, "New profile", page tabs with "+"), centre grid, right `.panel`.
- Grid: 24 `<button class="cell" data-slot draggable>` in 4×6, cell 88×92 px, gap 6; art and label as on the phone; app icons from `/admin/apps`. A `sessions` page shows "This page fills itself with your Claude sessions."
- **Undo:** snapshots of `config.profiles` and `config.macros` before each change, 50 deep; Cmd/Ctrl+Z, Shift to redo. Typing in one field is one step until blur.
- **Panel, nothing selected:** search field, then groups Apps, Actions, Macros, Starters; each item draggable, and a click puts it in the first free slot ("This page is full" otherwise).
  - Actions: Mic mute, Quieter, Louder, Mute sound, Lock, Open address, Copy text, Run shortcut, Go to page, Switch profile, Approvals, New Claude session, Send prompt.
- **Panel, key selected:** Label; Icon (Automatic, App, Symbol grid of 26, Text); Action type and its fields; "Hold to run"; "Remove key". New keys: `newId('k')`. Hold turns on by itself for macros with a `shell` step.
- **Panel, page or profile name clicked:** name; pages: "Move left", "Move right", "Delete page"; profiles: apps that activate it ("When these apps are in front"), "Delete profile". The last page or profile can't be deleted.
- **Drag:** HTML drag events with a module variable for the payload (not the clipboard). Library → empty slot places; → used slot replaces; key → key swaps; key → outside the grid removes; key dragged over a page tab for 600 ms switches the page.
- **Keyboard:** as 4.10; Enter opens the panel's first field; Escape clears the selection.
- **Starters** come from `STARTERS` (U5): `build()` result adds the macro or prompt and the key in one undo step. If `needsProject` and there is none, ask for name and folder in the panel first (checked with `/admin/path`; "Folder not found").
- Projects are managed in Macros, not here.

**Accept:** `make lint-web`; under mockdeck: place, replace, swap, remove, undo, redo, keyboard move, page and profile add, rename, delete; one `PUT` per burst; `deck:invalid` marks the right field.

### 11.16 U5 Macro editor

**Files:** `macros.js`, `macros.css`, `starters.js`.

- **Left column, 240 px:** macros, "New macro", "New from starter"; below, tabs "Projects" and "Prompts" with simple lists (name and folder; name and text). Deleting something in use: "Used by Start web. Remove it there first."
- **Editor:** name, project (`None` or one), icon; numbered steps; "Add step"; "Test"; "Delete macro".
- Step row: number, type name, summary (first line of the main field); click expands. Types shown as: Open app, Open file or folder, Open address, Run command, Wait for port, Wait for page, Wait for app, Pause, Copy text, Run shortcut, System, New Claude session. Fields as in 3.8; "More" holds Label, Time limit (seconds), "Keep going if this fails", and for commands "Leave running" (`detach`) and "Skip if port is open".
- Script field: monospace textarea; hint "`$DECK_PROJECT_PATH` is the project folder."
- Reorder by dragging the number or Alt+Up/Down. Undo as in U4, for `config.macros`, `projects`, `prompts`.
- **Test:** waits for a pending save, `POST /admin/macro/run`, polls every 500 ms; each row's left lamp shows busy, ok or bad; output below; "Stop" while running.

**`starters.js`** `STARTERS = [{ id, name, note, icon, needsProject, build({ projectId, apps, newId }) }]`; `build` returns `{ label, hold, action, macro?, prompt? }`. `editor(apps)` = first installed of Cursor `com.todesktop.230313mzl4w4u92`, `com.microsoft.VSCode`, `dev.zed.Zed`, `com.apple.dt.Xcode`; `terminal(apps)` = iTerm, Ghostty, Terminal.

| ID, name | Contents | Hold |
|---|---|---|
| `start` Start project | path.open project in editor; path.open project in terminal; shell `npm run dev` detach, unlessPort 3000; wait.port 3000 (60 s); url.open `http://localhost:3000` | yes |
| `tests` Run tests | shell `npm test` | no |
| `build` Build | shell `npm run build` | no |
| `gitstatus` Git status | shell `git status --short --branch` | no |
| `gitpull` Git pull | shell `git pull --ff-only` | yes |
| `gitpush` Commit and push | shell `git add -A && git commit -m "Work in progress" && git push` | yes |
| `day` Start of day | app.open for Slack, Calendar, Mail if installed | no |
| `meeting` Meeting mode | system mic.mute true; app.open Zoom if installed | no |
| `snippet` Snippet | no macro; clipboard "Your text" | no |
| `newclaude` New Claude session | no macro; claude.new, terminal, empty prompt | no |
| `prompt` Send a prompt | adds prompt "Run tests" / "Run the test suite and fix failures."; claude.prompt | no |

`needsProject` is true for the first six and `newclaude`. Icons: run, test, terminal, branch, branch, branch, day, meet, clip, plus, terminal.
**Accept:** `make lint-web`; every starter saves without a 422; reorder, undo, test run with `m_fail` shows the failing row.

### 11.17 H1 HTTP servers and actions

**`internal/actions`** files: `actions.go`, `layout.go`, `claude.go`, tests.
```go
type Error struct{ Code, Message string }
type Deps struct {
	Store *store.Store; Platform platform.Platform; Macros *macro.Engine
	Broker *claude.Broker; CLI func() *claudecli.CLI; Sessions *sessions.Table
	RunDir string; Refresh func()                      // Refresh asks for a roster poll
}
func New(d Deps) *Actions
func (a *Actions) Press(ctx context.Context, keyID string, held bool) (model.ActionResponse, error)
func (a *Actions) Session(ctx context.Context, r model.SessionRequest) (model.ActionResponse, error)
func NewRunner(p platform.Platform, cli func() *claudecli.CLI) macro.ClaudeRunner
func BuildLayout(c model.Config, rev int, icon func(appID string) string) model.Layout
```
- Press: unknown → `notfound` "This key no longer exists"; hold without `held` → `hold` "Hold to run"; phone-side kinds → `invalid`. 10 s limit. Error text: app missing "App not found"; no volume "No volume control"; no mic "No microphone"; other "Didn't work".
- **Automatic icons:** app → icon URL, else the first two letters; macro → its icon (`auto` = `run`); url `link`; clipboard `clip`; shortcut `run`; page `grid`; profile `adjust`; approvals `ask`; claude.new `plus`; claude.prompt `terminal`; system by op `vol-up`, `vol-down`, `vol-mute`, `mic`, `lock`.
- Session `jump`: background → attach file opened in Terminal; else `OwnerApp`, `OpenApp`, then `OpenPath(cwd, app.ID)` when `openCwd`. `stop`: needs `held`; background → `CLI.Stop`; else `Broker.RequestStop` and `SetStopping`; message "Stops at the next step" unless immediate. `prompt`: clipboard, then jump; "Copied. Paste it in the session." `ack`: `Sessions.Ack`.
- Runner: `background` → `StartBackground` with name = folder name (empty prompt → error "Enter the prompt"); `terminal` → `OpenURL(DeepLink)`.

**`internal/httpd`** files: `phone.go`, `admin.go`, `middleware.go`, `static.go`, `icons.go`, `addrs.go`, `stream.go`, `dedupe.go`, `qr.go`, `server.go`, tests.
```go
type Deps struct {
	Store *store.Store; Hub *hub.Hub; Actions *actions.Actions; Macros *macro.Engine
	Broker *claude.Broker; Pairing *auth.Pairing; Admin *auth.Admin
	Platform platform.Platform; CLI func() *claudecli.CLI
	Icons *Icons; Static fs.FS; Dev bool
	SettingsPath func(scope, dir string) (string, error)
	EnsureLAN func() error; OpenEditor func(); Log *slog.Logger
}
func NewPhone(d Deps) http.Handler
func NewAdmin(d Deps) http.Handler
func NewIcons(p platform.Platform, dir string) *Icons     // URL(appID) string; ServeHTTP
func Addrs() []netip.Addr
func NewServer(h http.Handler) *http.Server
```
- **Order of checks, phone:** address (rule 6), Host, Origin, headers, limiter (429), size limit, signature, action rate (30 per second per device → 429), dedupe, strict decode, handler. `auth` failures count for the limiter; `ErrClock` does not.
- **Dedupe:** per device, `rid` → status and body for 2 minutes, at most 256; a duplicate waits for the first to finish. `rid` must be 1–40 characters.
- **Pair:** `Verify` with `Pairing.Secret`; header ID must equal `pairId`; name trimmed, 1–40 characters, a number added if taken ("Android phone 2"); `deviceId = NewID("d")`; `Complete`; `PutDevice`.
- **Stream:** `Subscribe` (`ErrFull` → 429), write `hello`, loop `Next` with a 15 s heartbeat; write deadline 10 s per write through `http.ResponseController`; `Store.Touch` at start and end.
- **Approval errors:** `ErrGone` 410 "Already answered", `ErrHold` 409 "Hold to approve", `ErrInvalid` 400.
- **Addrs:** up interfaces, IPv4, private only; skip loopback and names starting `utun`, `bridge`, `awdl`, `llw`, `vmnet`, `anpi`; `en*` first. Refreshed at most every 5 s. Pair URL uses the first; without one, 422 "Connect this computer to Wi-Fi first".
- **Icons:** URL is `/icon/<first 16 hex of SHA-256>.png`; files in `<cache>/icons`, `index.json` maps `path|mtime` to hash; only names matching `^[0-9a-f]{16}\.png$` are served.
- **Unpair and device delete:** `DeleteDevice`, then `Hub.Kick`.
- **Admin:** hooks at `POST /hook/v1/{event}` check `X-Deck-Hook` in constant time and refuse any `Origin`. Plans are kept in memory, last 5, by `NewID("pl")`. `SettingsPath` errors → 409 with their text. Config `PUT` → 422 from `ValidationError`.
- **Server:** `ReadHeaderTimeout` 5 s, `IdleTimeout` 120 s, no write timeout, `MaxHeaderBytes` 16 KB.

**Tests:** `TestRule01`…`TestRule16`; `TestStreamOrder`; `TestHeartbeat`; `TestDedupe`; `TestRange` for the video; `TestETag`; `TestNamePlaceholder`; `TestIconNames`; `TestLayoutHidesSecrets` (no path, URL, script or clipboard text from `config/full.json` appears in the layout JSON); `TestPressTable`; `TestSessionOps`; `TestAdminConfigFlow`; `TestPairNameTaken`.
**Accept:** `go test -race ./internal/actions ./internal/httpd && make check`.

### 11.18 I1 Assembly

**Files:** `cmd/deck/main.go`, `run.go`, `menu.go`, `path.go`, `single.go`, `claude.go`, tests; `internal/native/native_darwin.go`.

- **`native.New(dataDir)`** on macOS joins D1–D3 into `platform.Platform`. `Observe` calls are made once; events fan out to subscribers. `RunShortcut` runs `/usr/bin/shortcuts run <name>` (names starting with `-` refused).
- **Flags:** `-dev`, `-data <dir>`, `-lan=on|off` (default on), `-fake`, `-version`, `-port`, `-admin-port` (override config), `-claude <path>`, `-claude-settings <path>` (needs `-dev`), `-no-open`. With `-dev`, print `Editor: http://127.0.0.1:<port>/#c=<code>` and never open a browser.
- **Start order:** flags; data folder; single instance (POST `/admin/open` with the control token to the configured port; 2xx → exit 0); store; first run → `DefaultConfig`; platform; PATH (issue 16; on failure use `/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`); hub, sessions, broker, macros, actions, servers; admin listener; phone listener on `127.0.0.1`, or on all addresses if LAN is on and a device exists; `Platform.Run` on the main goroutine.
- `EnsureLAN` rebinds the phone listener from loopback to `0.0.0.0` (tcp4). With `-lan=off` it does nothing and pair URLs use `127.0.0.1`.
- A port in use → menu status "Port 47800 is in use" and a log line; the admin port in use by another program → exit 1 with that text.
- **Settings paths:** user scope `filepath.Join(home, ".claude/settings.json")`; project scope `<dir>/.claude/settings.local.json`, folder must exist. With `-dev`: user scope → "Not available in developer mode"; any resolved path inside `~/.claude` refused; `-claude-settings` replaces both.
- **Wiring:** broker `OnChange` → hub approvals, `sessions.SetApprovals`, menu attention; broker `OnEvent` → `sessions.Apply`, roster soon; hub `OnPhones` → `Broker.PhonesChanged`, `KeepResponsive`, start or stop polling; platform events → hub state; `Woke` → refresh addresses and roster; config saved → `BuildLayout`, hub layout; macros → hub runs. One goroutine owns roster polling with the timing of 3.9.
- **Menu:** status line (disabled): "No phone connected", "1 phone connected" or "2 approvals waiting"; "Connect a phone…" (editor at `#phones`), "Open editor", separator, "Answer Claude at the computer" (enabled only with pending items), "Start at login", separator, "Quit <Name>".
- **Stop:** on Quit, SIGINT or SIGTERM: `ReleaseAll`, `Macros.Stop`, servers `Shutdown` with 1 s, hub and store `Close`.
- Log to stderr and `logs/deck.log`, cut to the newest half at 2 MB.
- `-fake` uses `fake.New()` and never touches the system.

**Tests:** `TestDevRefusesUserSettings`, `TestSettingsPathInsideClaude` (also through a symlink), `TestPathResolve` (parser), `TestSingleInstance`, `TestMenuText`.
**Accept:** `make build`; the I1 checks of section 5; then `./bin/deck -dev -data "$(mktemp -d)" -lan=off`: Dock apps shown in the editor, a phone page paired in Chrome, launching Notes works. Do not use Turn on.

### 11.19 B1 Packaging

**Files:** `packaging/build.sh`, `packaging/Info.plist.in`.
- `build.sh <binary> <outdir>`: `set -eu`; read names from `go run ./cmd/brandinfo`; make `<outdir>/<Name>.app/Contents/{MacOS,Resources}` fresh; copy the binary to `MacOS/<ID>`; fill `@NAME@ @ID@ @BUNDLE_ID@ @VERSION@` with `sed`; `plutil -lint`; `codesign --force --sign - --identifier <BUNDLE_ID> <app>`; `codesign --verify --strict <app>`; print the path.
- Plist keys: `CFBundleName`, `CFBundleDisplayName`, `CFBundleExecutable`, `CFBundleIdentifier`, `CFBundleVersion`, `CFBundleShortVersionString`, `CFBundlePackageType` APPL, `LSUIElement` true, `LSMinimumSystemVersion` 13.0, `NSHighResolutionCapable` true. No app icon in this version. No installer; the user moves the app.

**Accept:** `make app`; opening it shows the menu icon and no Dock icon; Quit ends the process. A firewall dialog appears only after "Connect a phone…".

### 11.20 T1 End-to-end tests

**Files:** `test/e2e/e2e_test.go`, `client_test.go` (phone client: pairing, signing, stream), `claude_test.go`, `helpers_test.go`, all `//go:build e2e`.

- Start `bin/deck -dev -fake -lan=off -no-open -port <free> -admin-port <free> -data <temp> -claude <temp script> -claude-settings <temp file>`; read the `Editor:` line; stop with SIGINT and fail if it lives 3 s later. The script prints roster JSON from a file the test edits.
- The settings file is in the test's temp folder and no Claude session ever reads it. If a tool call for this is blocked, stop and report.
- Hook calls go through `go run ./cmd/fakehook -settings <temp file> -event <E> -payload <fixture>`, so the exact installed text is executed.

**Tests:** `TestPairPressUnpair`; `TestPairCodeOnce`; `TestStreamResync` (drop and reconnect, full state again); `TestSameRidOnce`; `TestApproveFromPhone` (hook output equals the golden allow reply); `TestDeny`; `TestAnsweredAtComputer` (kill curl, item vanishes within 2 s); `TestNoPhoneNoWait` (hook returns empty within 1 s); `TestAgentKilledMidHold` (hook ends with code 0 and empty output); `TestAgentNotRunning` (same, within 1 s); `TestRevoke` (stream ends within 1 s, next call 401); `TestInstallUninstallBytes`; `TestMacroRun`; `TestSecondInstance`; `TestSessionsAppear`; `TestNoSecretsInLog` (fixture commands and tokens are absent from the log).
**Accept:** `make e2e`, three times in a row.

### 11.21 Order and limits

Order: (D1, D2, D3, A1, A2, A3, M1, C1, C2) and (U1, U3) → U2, U4, U5 → N1 → H1 → I1 and B1 → T1 → the coordinator's checks → the user's hand checks when allowed.

If C2 is stopped by the policy, leave out plan, install and uninstall: the Claude page then shows only the JSON with "Copy", `installed` still comes from reading the file, and T1's hook tests take the command from `HookCommand`. Everything else is unaffected.

**Checked for this section:**
- the CoreImage QR border, by generating a code
- the Dock list through AppKit (17 apps) and the display-name behaviour
- Chromium's source for when a playing video keeps the screen on
- the size of the awake clip (about 1.7 KB in a similar container)
- the documented effect of a ConfigChange block

**Not checked:**
- anything on a real phone, including whether Android's battery saver overrides the video
- mic mute on this Mac's input device
- the private lock call
- whether `continue:false` stops an interactive session
- whether the company policy scans file contents
- none of the code above has been compiled

---

## 12. Follow-ups

This section wins over sections 1–11. The planner read the committed code, but nothing below has been compiled or run.

**Three fix tasks, no shared files.** They change no exported names.

| Task | Files | Items | When |
|---|---|---|---|
| **C1-fix** | `internal/claude/{approval,tier,hook,broker}.go` and tests | 1–5, 7 | now |
| **C2-fix** | `internal/claudecli/jsonspan.go`, `install_test.go` | 9, 13 | now |
| **F1-fix** | `cmd/mockdeck/{main,admin}.go`, `main_test.go`, `static/` | 14 | after U1 and U3 finish, since it changes the printed phone link |

The rule of 11.1 applies: a blocked tool call means stop and report.

### A. Approval safety (C1-fix)

**1. Links: change.** In `safePath`, after the parent check:
- `os.Lstat` the full path. Not existing → judge as now.
- Any other `Lstat` error → unsafe.
- If it is a symlink, resolve it with `filepath.EvalSymlinks`. A failure, including a broken link, → unsafe. The result must be inside the resolved `cwd` with no dot segment.

Also apply `safePath(cwd, arg)` to every plain-name argument of `ls`, `cat`, `head`, `tail`, `wc`, because `cat link` has the same hole. The signature becomes `safeCommand(cwd, command string) bool`.

*Tests:* extend `TestPathTier` with a link to an outside file, a broken link, a link to `.env`, a linked folder outside (all `hold`), and a link to `src/a.go` (`tap`). Run the cases for Edit, Write, Read and Grep. New `TestCommandLinks`: `cat` and `ls` on the same links.

**2. Hidden arguments: change.** Only `Bash`, `PowerShell` and `Monitor` use the command view. Every other tool with a `command` field, MCP included, follows its own row or "other", which shows the full JSON.

**3. Fields not shown: change.** Add one general rule. For each tool below, if the input has a field **not listed** whose value is not `null`, `false`, `0`, `""`, `[]` or `{}`, call `whole()`: full JSON, tier `hold`, title unchanged.

| Tool | Known fields |
|---|---|
| Bash, PowerShell, Monitor | command, description, timeout, run_in_background, dangerouslyDisableSandbox |
| Edit | file_path, old_string, new_string, replace_all |
| Write | file_path, content |
| NotebookEdit | notebook_path, new_source, cell_id, cell_type, edit_mode |
| Read | file_path, offset, limit, pages |
| WebFetch | url, prompt |
| WebSearch | query, allowed_domains, blocked_domains |
| ExitPlanMode | plan, planFilePath, allowedPrompts |

If a field with a rule below has an unexpected type, also call `whole()`.

| Case | Title | Tier |
|---|---|---|
| `dangerouslyDisableSandbox` true | Run a command outside the sandbox | hold |
| else `run_in_background` true | Run a command in the background | unchanged |
| Edit, `replace_all` true | Edit every match in a file | hold |
| NotebookEdit, `edit_mode` `insert` | Add a notebook cell | hold |
| NotebookEdit, `edit_mode` `delete` | Delete a notebook cell | hold |
| NotebookEdit, `replace` or absent | Edit a notebook | hold |
| NotebookEdit, other mode | full JSON | hold |

NotebookEdit with a `cell_id` gets a context line ` cell <id>` right after the `@ path` line. For `delete`, `new_source` may be missing and is not shown.

*Glob `pattern` and Grep `glob`:* tier `tap` also needs a safe pattern. An absent Grep `glob` is safe; a missing Glob `pattern` is not. Safe means:
- it is a string matching `^[A-Za-z0-9_*?/.{},@+-]+$`
- it does not start with `/` and does not contain `..`
- after splitting on `/`, `{`, `,` and `}`, no piece starts with `.`

The Grep `pattern` is a search text and is not checked.

*Tests:* `TestUnknownFieldsShown` (each tool with an extra `"x":"y"` shows full JSON and needs a hold; with `"x":false` nothing changes); `TestMCPCommandShowsAll`; `TestCommandTitles`; `TestReplaceAll`; `TestNotebookModes`; `TestSearchPatterns`: `**/*.ts` and `src/{a,b}/*.go` tap; `/etc/*`, `../*`, `.env`, `{.env,a}`, `a/.git/*`, `[.]env`, `~/*` and a number hold.

**4. Broad "always" rules: change.** Replace `allowsAnyCommand` with a check on every rule. If **any** rule in a suggestion fails, drop the whole suggestion.

*Bash, PowerShell, Monitor:*
- Trim spaces. Empty → fail.
- No `*` → pass.
- Otherwise exactly one `*`, at the end, written as ` *` or `:*`. The text before it must have at least two words, all matching `plainToken`. The first word must not be one of: `bash sh zsh fish dash pwsh powershell cmd python python3 node deno ruby perl php osascript sudo doas env xargs eval exec command nohup time ssh npx bunx uvx pipx find awk sed curl wget docker kubectl`.
- So `:*`, `ls *` and `npx foo *` fail; `npm test` and `git status *` pass.

*Other tools:*
- No content passes only for `WebSearch` and for names of the form `mcp__<server>__<tool>` without `*`.
- Content `*`, `**`, `/**`, `//**`, `~/**` or `domain:*` fails. Other content passes.

*Tests:* extend `TestAlwaysDropsWholeBash` with these examples; new `TestAlwaysMixedRules` (one good and one bad rule: nothing offered).

**5. `go test ./...`: change.** When the first word is `go`, a token matching `^(\./)?([A-Za-z0-9_-][A-Za-z0-9_.-]*/)*\.\.\.$` counts as a plain name for `test`, `vet` and `build`. Check it before the general token rules, and still refuse a token that contains `../`.
*Tests:* move `go test ./...` to the tap list; add `go vet ./internal/...` and `go build ./...` (tap); `go test ../...`, `go test /x/...` and `cat ./...` (hold).

**6. Spaces and `ls -5`: keep as is.** An extra hold is harmless, and number flags only read.

**7. Stop flag: change, plus one related bug.**
- `ClearStop` runs only when the event has no `agent_id`.
- Related: a `Stop` from the main agent currently also releases prompts of a background subagent in that session. Give `pending` an `agent` field (`in.AgentID`). `UserPromptSubmit`, `Stop`, `StopFailure` and `Interrupt` resolve only pending items whose `agent` equals the event's `agent_id`. `SessionEnd` resolves every item of the session, as long as the event has no `agent_id`.
- PostToolUse matching stays as is.

*Tests:* `TestStopFlagIgnoresSubagents`; `TestMainStopKeepsSubagentPrompt`; `TestSessionEndClearsAll`. Adjust `TestSubagentEventKeepsPending` only if it contradicts this.

**8. Notifier: keep as is.** The `Notifier` interface exists in `broker.go`, and `nil` means none. No no-op type is needed; "approvals.Notifier" in section 2 means `claude.Notifier`. I1 passes `nil`.

### B. Hook install (C2-fix)

**9. New files: change.** Compact text only if the file is one line **and its root object has at least one member**. Missing, empty, whitespace-only and `{}` files get 2-space indented text. Whether there is a final newline stays as now. In `layoutOf`, decide this from the parsed root.
*Tests:* in `TestInstallIntoEmpty` replace the "compact" assertion with the indented start (`{\n  "hooks": {\n    "PermissionRequest": [`). Round trip of `{}` and `{}\n` must still restore the exact bytes. `{"a":1}` stays one line.

**10. Existing empty containers: keep as is.** The meaning is the same and a backup exists.
*Test to add:* `TestEmptyContainersRemoved`, documenting it for `{"hooks":{}}` and `{"hooks":{"Stop":[]}}`: after install and uninstall the file is valid JSON, has none of our handlers, and keeps all other members.

**11. Backup names: confirmed** (`-2`, `-3`, never overwrite).

**12. `fakehook`: confirmed.** A separate parser is also a better test, because it does not share `claudecli`'s mistakes.

**13. Logitech fixture: change the shape.** The planner saw the real entries during planning, before the policy was known, and recorded their shape. Nobody needs to read the file again. Make `logiFile()` match it:
- 2-space indentation; first member `"model"`, then `"hooks"`, then other members.
- Ten events in this order: SessionStart, UserPromptSubmit, PreToolUse, PostToolUse, PostToolUseFailure, Notification, Stop, StopFailure, SessionEnd, PermissionRequest.
- `"matcher": "*"` only on the three tool events and PermissionRequest; no matcher on the others.
- Command: `curl -s --connect-timeout 0.5 -m 5 -X POST --data-binary @- "http://localhost:8765/hook?event=<Event>&client=logi-claude-desktop"; exit 0`, timeout 5. For PermissionRequest: `-m 330`, path `/permission`, timeout 330.

Keep the assertion that the name is "Logi Options+" and that uninstall restores the exact bytes.

*Hand check by the user*, only after IT agrees and with no Claude session open:
1. `shasum -a 256 ~/.claude/settings.json`
2. Press "Turn on", then run `/hooks` in a new Claude session. Expect one new entry for each of 11 events, and the Logitech entries unchanged.
3. Close that session, press "Turn off", and run the first command again. The value should match. If it differs, compare with the backup named on the page, because Claude Code may have saved a setting itself in between.

### C. Foundation (F1-fix)

**14. Browser signing check: replace the fixed vectors with a live comparison.** No secret is written to any file; each run makes new random ones. This is a different test, not another way to store the flagged value.
- Delete `static/vectors.html` and the two `/vectors.*` routes. Add `static/signing.html`, `static/signing.js`, and routes `GET /signing.html` and `GET /signing.js`.
- `signing.js`: for 20 cases, make 16 random bytes with `crypto.getRandomValues`, a random device ID, a method (GET or POST), a path (some with a query), a time and a nonce. Bodies must include empty, ASCII, text with accents and emoji, and more than 200 bytes. Call `deriveKey` and `authHeader` from `/s/shared/sign.js` with the device key; in every fifth case sign with the secret itself, as pairing does. POST each case to `/mock/sign-check`.
- `POST /mock/sign-check` on the admin port, no token, no delay. Body: `{"secret","deviceId","pairing":false,"method","path","body","ts","nonce","key","header"}`. Go recomputes key and header with the standard library, following 3.4, and answers `{"ok":true}` or `{"ok":false,"message":"key differs"}` / `"header differs"`. It logs no values.
- The page lists each case and sets the title to `PASS` or `FAIL`. Go test: `TestSignCheck` with runtime random input, one correct and one altered header.
- In `main.go`, print the phone link with `model.NewToken(16)`, made at start, instead of the fixed text, and change the third line to `Signing: http://…/signing.html`. Pairing in the mock still accepts any secret for `p_mock`.
- If writing these files is blocked too: stop, report, and leave the page out. The proof is then I1's manual step, where Chrome pairs with the real program, plus the fixed vectors that already pass in Go.

This replaces the vector-page condition in 10.4, 10.10 and 10.13 (items 1 and 14), and correction J in 10.0.

**A1, if its test file is blocked:** do not write the vectors in any form. Use keys from `crypto/rand` at run time, and compute the expected value in the test with the standard library directly from the formula in 3.4, not through the package's own functions. The fixed vectors stay only in `internal/model/model_test.go`, which already has them and passes. If A1's file was accepted as written, leave it. The coder says in its report which of the two applies.

**15. F1's readings**
- Admin page head: confirmed, all five mobile and theme lines removed.
- Plain slices in `hook.go`: confirmed. `List[T]` is for JSON we send to pages; these types read Claude's payload and omit empty values.
- Status mapping: confirmed, `model` stays without it. H1 adds an unexported `statusOf(code string) int` in `internal/httpd`, following the table in 10.3; `invalid` is 422 for `PUT /admin/config` and 400 elsewhere.
- Mock behaviour: all four confirmed. The real servers add no delay.

### Acceptance

- C1-fix: `go test -race ./internal/claude`
- C2-fix: `go test -race ./internal/claudecli ./cmd/fakehook`
- F1-fix: `go test -race ./cmd/mockdeck`, and the title of `/signing.html` is `PASS` in Chrome
- After all three: `make check`

---

## 13. Follow-ups 2

This section wins over sections 1–12. The planner read the committed code; the snippets below have not been run.

**Two small code changes come out of this:**

| Task | Files | Items | When |
|---|---|---|---|
| **U3-fix** | `web/admin/admin.js`, `web/admin/claude.js` | 1, 2, 8 | before U5 starts |
| **F1-fix** (extended) | `cmd/mockdeck/{main,admin}.go` | 8 | with the rest of F1-fix |

### 1. Waiting for a save

The shell gives every page one more function: `mount(root, {api, config, save, whenSaved})`.

`whenSaved() → Promise<void>` sends pending changes at once, without the 400 ms delay. It resolves when nothing is unsaved. It rejects with `{code, message, path}` if the last save failed, on a conflict, or when signed out. `save` still returns nothing. No page reads the `.saved` element.

**U3-fix, `admin.js`:**

```js
let failure = null; // why the last save failed
let waiters = [];   // callers of whenSaved

function whenSaved() {
  if (signedOut) {
    return Promise.reject({ code: 'auth', message: 'Open the editor from the menu bar icon.', path: '' });
  }
  if (conflict) return Promise.reject(failure);
  if (!sending && !unsent) return failure ? Promise.reject(failure) : Promise.resolve();
  const done = new Promise((resolve, reject) => { waiters.push({ resolve, reject }); });
  clearTimeout(timer);
  flush();
  return done;
}

function settle() {
  const list = waiters;
  waiters = [];
  for (const w of list) {
    if (failure) w.reject(failure);
    else w.resolve();
  }
}
```

- `save`: set `failure = null` after its early return, next to `unsent = true`.
- `flush`: set `failure = null` where it sets `sending = true`. Set `failure = err` as the first line of the `catch`.
- `flush`: replace the last two lines with:

```js
  sending = false;
  if (unsent && !conflict && !signedOut) {
    if (!timer || waiters.length) {
      clearTimeout(timer);
      flush();
    }
  } else {
    settle();
  }
```
- `show`: pass `{ api, config, save, whenSaved }` to `mount`.

**U5, "Test" button:** disable it, then `await whenSaved()`, then `POST /admin/macro/run`. On rejection, show `err.message` below the button, start nothing, and enable the button again. The shell has already sent `deck:invalid` for a 422.

### 2. Editor link to a page

Form: `http://127.0.0.1:<adminPort>/#c=<code>&p=<page>`. `&p=<page>` is optional; page is `layout`, `macros`, `phones`, `claude` or `settings`. Codes are base64url, so they never contain `&`. The short form keeps working.

**U3-fix, `admin.js`, in `start()`:**

```js
  const link = /^#c=([^&]*)(?:&p=([a-z]+))?$/.exec(location.hash);
  if (link) {
    // The code works once, so it leaves the address bar at once.
    const target = link[2] ? `#${link[2]}` : '';
    history.replaceState(null, '', location.pathname + location.search + target);
    const { token } = await api.post('/admin/login', { code: link[1] });
    sessionStorage.setItem('deck.token', token);
  }
```
An unknown page shows Layout, as today.

**I1:** one function `openEditor(page string)` makes a new code and opens the link.
- "Connect a phone…" and the first run use `phones`; "Open editor" and `/admin/open` use `""`.
- H1's `Deps.OpenEditor` stays `func()`; I1 passes `func() { openEditor("") }`.
- With `-dev`, the printed `Editor:` line uses the short form.

### 3. QR drawing (H1, `internal/httpd/qr.go`)

Confirmed: the server draws the square and the margin. `func qrSVG(matrix [][]bool) string` returns one line with no line breaks. With `N` modules and `S = N + 8`:

```
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 S S" shape-rendering="crispEdges"><rect width="S" height="S" fill="#fff"/><path fill="#000" d="…"/></svg>
```
- One module is 1 unit and the margin is 4 units on each side.
- `d` has `M<x+4> <y+4>h1v1h-1z` for each dark module, row by row. `x` is the column and `y` the row.
- No `width` or `height` on `<svg>`; the page sets 240×240.
- This matches `qrSVG` in `cmd/mockdeck/admin.go`. Write it again in `httpd`; do not import it.

*Test:* `TestQRSVG`: a 2×2 matrix with one dark module gives this exact string, and it parses as XML.

### 4. Pairing address as text

Confirmed, keep as is. It shows the same thing as the QR next to it, works once, and ends after 2 minutes. The server must never log it.

### 5. Uninstall body

Confirmed: `ClaudeScope`, the same as for plan. H1 decodes both strictly.

### 6. `Pairing.Status`

Confirmed: 11.5 is right, `(status, deviceID string)`. H1 uses `deviceID` to fill `PairStatus.device` from the store. If that device has been removed since, H1 answers `expired`, because the page reads `device.name` for `paired`.

### 7. Empty key

Confirmed. Keep the guard.

### 8. Other readings of U3

- **409 "Reload" reloads the page:** confirmed. The sign-in and the current page survive it.
- **Device list not live:** confirmed. Refreshing it on a timer would disturb a name being edited.
- **"Can't reach Sidekey":** confirmed.
- **Managed text only while off:** confirmed.
- **Blocked text on or off:** confirmed.
- **Show and Copy while blocked: change.** The editor must not help add hooks where policy forbids them.

**U3-fix, `claude.js`, in `render()`:**
```js
    show.hidden = status.installed || plan !== null || blocked;
    planBox.hidden = status.installed || plan === null || blocked;
```
- Remove the line `turnOn.hidden = blocked;`. "Turn off" stays available when installed.
- Change `BLOCKED` to `"Claude settings on this computer don't allow added hooks."`. The state can also come from the user's own `disableAllHooks`, so naming the company could be wrong. This replaces the text in 11.14.

**F1-fix, extra:** mockdeck gets a flag `-policy ok|managed|blocked`, default `ok`. Any other value is an error at start. It is returned as `policy` by `GET /admin/claude`.

### Acceptance

**U3-fix:** `make lint-web`, then under mockdeck:
1. `#c=mock&p=phones` opens Phones and the code leaves the address bar; `#c=mock` opens Layout; `#c=mock&p=nope` opens Layout.
2. Autosave behaves as before: one `PUT` per burst, and a 409 through a second window still shows "Reload".
3. `whenSaved` has no caller until U5, so U5 tests it: change a step and press Test at once → the `PUT` finishes before the run request. An empty script → the message appears and no run starts. After a 409, Test shows the conflict message and does not hang.

After F1-fix, the coordinator checks the Claude page with `-policy managed` and `-policy blocked`.

---

## 14. Follow-ups 3

This section wins over sections 1–13. The planner read `internal/sessions/table.go` and its tests; the changes below have not been run.

| Task | Files | Items | When |
|---|---|---|---|
| **S-fix** | `internal/claude/{broker,hook}.go`, `internal/sessions/table.go`, tests of both | 1, 2, 3, 5, 6, 7 | after C1-fix is committed, before H1 |
| **F1-fix**, extended | `internal/model/testdata/events/state.json`, `cmd/mockdeck/{state,phone}.go` | 8 | with the rest of F1-fix |
| **I1**, extra text | none now | 10 | with I1 |

### Rulings

**1. Clearing `Stopping`: keep the mirror, one fix.** Section 12 item 7 made the broker ignore events with an `agent_id`. The table must do the same: move the `stopUntil` reset below the `if e.AgentID != "" { return }` line.
For H1: call `SetStopping(id, true)` only when `RequestStop` returned `false`. If it returned `true`, the prompt was denied and nothing is left to stop.

**2. Waiting after a release: change.** The broker reports it.
- `internal/claude`: add `const EvReleased = "Released"`. This is not a Claude hook name, and `HandleHook` still refuses it as one.
- When a permission request goes back to the computer, call `OnEvent` with the request's own `Event`, `Name` set to `EvReleased` and `Detail` empty.

| Case | Released? |
|---|---|
| Hold timed out | yes |
| Phone grace ended | yes |
| `ReleaseAll` | yes |
| `Decide` with `release` | yes |
| Empty reply at once: no phone, list full, unreadable question, `AnswerQuestions` false | yes |
| Connection closed, or a hook event showed it was answered | no |
| Allowed, denied or answered on the phone | no |

- Code: `pending` gets `handed bool`, set before `done` is closed. `resolve` gets a parameter `handed bool`. `permission` sends the event after `<-p.done` when `p.handed`, and before each early empty return.

**3. How long "waiting" lasts: change.** Today a long command approved on the phone would read "At computer" until it ends. New rules in the table:
- `waiting` has two marks: `notified` (Notification) and `handed` (`EvReleased`, also with an `agent_id`). `markedAt` holds the time of the latest.
- The next event of the session without `agent_id` clears both, as today.
- When a session's last pending approval disappears in `SetApprovals`, clear `notified` only. `handed` stays, so the order of the two calls does not matter.
- A roster entry with status `busy` or `idle`, taken in at least 5 s after `markedAt`, clears both. This covers a prompt answered at the computer.

**4. Ten minutes of silence: confirmed.**

**5. Finished background sessions: small change.** Keep counting 30 minutes from first sight, with one exception. If the **first** entry seen for a session is already `done` or `failed`, has no `pid`, and has a `startedAt` 12 hours or more ago, treat its 30 minutes as over. An entry without `startedAt` counts as recent.

**6. Background `state`: change.** Without hooks, background sessions would otherwise never show "Done".
- Roster `state` `blocked` gives `waiting`, like `status` `waiting`. The docs define it as needing the user.
- Add `workingAt`: the time the roster state became `working` or `blocked` from anything else, or was first seen so.
- When the state changes from `working` or `blocked` to `done`, and `stoppedAt` is before `workingAt`, set `stoppedAt = now` and `acked = false`. If a Stop event already arrived for that turn, nothing changes.
- A session first seen as `done` stays `idle`.

**7. Stale roster: change.** A newer event beats an older roster.
- Add `statusSeq`. It is set to the current `seq` by UserPromptSubmit, PreToolUse, Stop, StopFailure, Interrupt, Notification and `EvReleased`; by any event that clears a mark of item 3; and when the last pending approval disappears (increase `seq` there).
- `status()` uses the roster's `Status` and `State` only when `entrySeq > statusSeq`. Name, folder, kind and presence are always used.
- PostToolUse alone does not set it, so joining a session in the middle of a turn still shows the roster's `busy`.
- A roster read just before an event but delivered after it can be wrong until the next poll. Accepted.

**8. `canStop`: 11.11 is right; the fixture is wrong.** U1 does not read the field, so nothing breaks.
- `state.json`: set `canStop` to `false` for `s_4`, `s_5` and `s_6`.
- mockdeck: compute it whenever a status changes: background, or status `busy`, `approval` or `question`.

**9. Smaller readings: all five confirmed.**

**10. Who notices what: I1, no code change in N1.** I1 has one function `publishSessions()`, which calls `hub.Update` with `Sessions = table.View()` and `Claude.Roster = table.RosterState()`. The hub drops unchanged states, so extra calls are free. It runs:
- from the table's `onChange`
- after **every** roster poll, successful or not
- when the number of phones goes from 0 to more

The poll loop calls `SetRoster` on every tick while a phone is connected, also when it failed or Claude was not found (`SetRoster(nil, err)`). Time-based changes therefore appear within one poll: 10 s with hooks, 4 s without. With no phone connected nobody sees the table, so no timer is needed. `EvReleased` counts as a hook event for the "1 s after a burst" poll.

### S-fix: code points in `table.go`

- `record`: add `handed bool`, `markedAt time.Time`, `statusSeq uint64`, `workingAt time.Time`.
- `apply`, after the pid, folder and `takeOver` code, in this order:
  1. `EvReleased`: set `handed`, `markedAt`, `statusSeq`; return.
  2. `AgentID` not empty: return.
  3. Reset `stopUntil` on the four events.
  4. If `handed` or `notified` was set, set `statusSeq`; clear both.
  5. Notification: set `notified`, `markedAt`.
  6. The existing `switch`, plus `statusSeq` for the events listed in item 7.
- `SetApprovals`: compare the old and new session IDs, then apply item 3 and item 7 to those that disappeared.
- `setRoster`: read the previous `entry.State` before overwriting it, then apply items 3, 5 and 6.
- `status`: apply items 6 and 7. The order of the cases does not change.

### Tests

*`internal/claude`*
- `TestReleasedEvent`: one case per row of the table in item 2, checking exactly one or no `EvReleased`, with session and agent IDs.
- `TestReleasedIsNotAHook`: posting it as an event gives 400.

*`internal/sessions`*
- `TestReleasedWaits`: waiting after `EvReleased`, with and without an `agent_id`, and with `SetApprovals(nil)` before or after it.
- `TestAnswerClearsNotification`: PreToolUse, Notification, approval, approval gone → `busy`.
- `TestRosterEndsWaiting`: `busy` at 4 s keeps waiting, at 5 s ends it; `waiting` keeps it.
- `TestEventBeatsOlderRoster`: roster `busy` then Stop → `done`; roster `waiting` then the approval gone → `busy`; roster `busy` then PostToolUse → `busy`.
- `TestBlockedWaits`.
- `TestBackgroundDone`: `working` → `done` gives `done`; first seen `done` gives `idle`; after Stop and Ack the later roster `done` stays `idle`; a second `working` → `done` gives `done` again.
- `TestOldFinishedHidden`: 12 hours ago is hidden, 11 hours is listed, no start time is listed.
- `TestStoppingIgnoresSubagents`.

Existing tests should keep passing. If one contradicts a rule above, change the test and name it in the report.

### Acceptance

- S-fix: `go test -race ./internal/claude ./internal/sessions && make check`
- F1-fix: `go test -race ./internal/model ./cmd/mockdeck`

---

## 15. Follow-ups 4

This section wins over sections 1–14. The planner read `internal/store/`; the changes below have not been run.

| Task | Files | Items | When |
|---|---|---|---|
| **A2-fix** | `internal/store/{store,files,validate}.go` and tests | 1, 2, 5, 6, 7, 8 | now; must be done before H1 and I1 |
| **U5**, extra text | with U5 | 8 | with U5 |
| **I1**, extra text | with I1 | 4, 5 | with I1 |

### Gaps

**1. `version`: change.** `Validate` checks it first: if `c.Version != model.ConfigVersion`, return path `version`, "Unknown value". `SaveConfig` therefore never writes another version. Loading is unchanged, because `migrate` has already brought the file to the current version.

**2. Backups with keys: change.** Only `config.json` keeps a `.bak`. For the other files a backup could bring back a removed phone or an old token, and pairing again takes seconds.
- `writeAtomic` gets a parameter `keep bool`; `true` only for `config.json`. `writeJSON` passes it on.
- `load` gets a parameter `backup bool`; `true` only for `config.json`. When `false`, `.bak` is not read.
- A damaged `devices.json` is moved to `devices.json.broken-<seconds>`. The store then starts with no devices and a new `inst`, and logs the warning.
- `Open` deletes `devices.json.bak`, `hook.hdr.bak` and `control.token.bak` if they exist. If deleting fails for another reason than "not found", `Open` returns the error.

### Readings

**3. Using the backup:** confirmed, now for `config.json` only.

**4. Fresh store returns a zero config:** confirmed. I1 must save `DefaultConfig` right after `Open` when `Fresh()` is true, before any server or watcher uses the store.

**5. `control.token` without a newline:** confirmed. One addition is needed, because a second launch must read it **without** calling `Open`: `Open` deletes temp files that the running agent may be writing.

```go
// Peek reads what a second launch needs. It changes nothing on disk.
func Peek(dir string) (controlToken string, adminPort int)
```
- `controlToken` is `""` if the file is missing or not a valid token.
- `adminPort` comes from a lenient read of `settings.adminPort` in `config.json`. If the file is missing or unreadable, or the number is outside 1024–65535, it is 47801.

*I1 start order, replacing the beginning of the list in 11.18:*
1. Flags and data folder.
2. `Peek`. The `-admin-port` flag overrides its port.
3. If there is a token, POST `/admin/open` to that port with a 1 s limit. On 2xx, exit 0.
4. **Bind the admin listener on that port.** This is also the lock against two agents starting together. If it fails, print "Port 47801 is in use" with the real number and exit 1.
5. `store.Open`, then continue as in 11.18.

I1 also ignores an `OnConfig` call whose revision is lower than the last one it handled, because watchers run outside the lock.

**6. Enums and required fields:** confirmed, with two better messages:

| Case | Path | Message |
|---|---|---|
| No profiles | `profiles` | "Add at least one profile" |
| More than 10 extra hosts | `settings.extraHosts` | "Too many" (checked before the single hosts) |

**7. 40 characters:** confirmed for names and for key and step labels. **Change for shortcut names** (action `shortcut` and step `shortcut.run`), because real shortcuts can have longer names. Path is the `name` field:

| Case | Message |
|---|---|
| Empty after trimming | "Enter a name" |
| More than 200 characters | "Too long" |
| Starts with `-` | "Can't start with a dash" |

The value is not trimmed when saved, because it must match the shortcut exactly.

**8. `claude.new`:** confirmed: `project` and `mode` required, no inheritance, `value` only with `mic.mute`. One addition: with `mode` `background`, an empty or blank `prompt` gives path `prompt`, "Enter the prompt", for the action and the step. Otherwise it saves and then always fails.

*U5:* when a "New Claude session" step is added, fill its project with the macro's project, else the first project, else leave it empty. Its mode starts as `terminal`.

**9. Placeholders:** confirmed. Key actions use their text exactly as written, so a copied snippet may contain `${…}`.

**10. `DefaultConfig`:** confirmed.

**11. What `Open` does:** confirmed, plus the deletions of item 2.

### Tests for A2-fix

- `TestValidateTable`: add rows for `version` 0 and 2, no profiles, 11 hosts, the three shortcut-name cases for action and step, and background without a prompt for action and step. A shortcut name of 41 characters must pass.
- `TestSaveRefusesVersion`: `SaveConfig` with version 2 returns the validation error, the file is unchanged, and `Open` still works.
- `TestNoDeviceBackup`: put two devices, delete one, add one. No `devices.json.bak` exists, and the removed key appears in no file of the folder.
- `TestBrokenDevices`: a damaged `devices.json` with an old `devices.json.bak` beside it gives no devices, `DeviceKey` finds nothing, the damaged file is moved aside, and the `.bak` is gone.
- `TestOldBackupsRemoved`: the three `.bak` files disappear on `Open`; `config.json.bak` stays.
- `TestPeek`: normal; empty folder; damaged config; port out of range; damaged token. The folder's file names, contents and modification times are the same afterwards, including a leftover temp file.

Existing tests that expect a backup of `devices.json` or of a token file change to match item 2. Name them in the report.

**Accept:** `go test -race ./internal/store && make check`.

---

## 16. Follow-ups 5

This section wins over sections 1–15. The planner read the code and five of the screenshots, and measured label widths in this Mac's system font. The CSS and JS below have not been run.

**U1-fix** may start now. Its files are `web/phone/{app.css,app.js,deck.js}`, `web/shared/press.js`, and in the `Makefile` only the `MAX_PHONE` line and the `size-web` target. It must not touch U2's files.

### A. Size budget

**1. Measure what the phone downloads. No trimming.**

The limit of "50 KB before compression" (section 7) was wrong: it did not match the task budgets, and it punishes readable source. The server already sends these files compressed. By the planner's count the download is 24,964 bytes today, with U2 still a stub.

| Check | Limit | Today |
|---|---|---|
| Download: each file gzipped, `.mp4` as is | 32,768 bytes | 24,964 |
| Source, so it cannot grow unnoticed | 81,920 bytes | 63,772 |

App icons and response headers are not counted. U2 keeps its 12 KB of source.

```make
MAX_PHONE     := 32768
MAX_PHONE_SRC := 81920

size-web:
	@n=0; for f in web/phone/* web/shared/*; do \
	  case $$f in *.mp4) s=$$(wc -c < $$f);; *) s=$$(gzip -9 -c $$f | wc -c);; esac; \
	  n=$$((n+s)); done; \
	r=$$(cat web/phone/* web/shared/* | wc -c); \
	echo "phone page: $$n bytes to download, $$r bytes of source"; \
	test $$n -le $(MAX_PHONE) && test $$r -le $(MAX_PHONE_SRC)
```

### B. Behaviour

**2. Alert strip: shows whenever approvals are pending (confirmed), but profiles stay reachable.** A pending item can last almost 10 minutes in `race` mode, so the profile button must not disappear. In alert mode the left part shows "1 waiting for you" and opens the approval. The right part shows the profile name and opens the profile list.

`deck.js`, import `isIOS` from `./pair.js`; in `paintStrip` replace the label lines:
```js
    let label = '';
    if (alert) label = profile?.name ?? '';
    else if (data.link === 'trying') label = 'Reconnecting';
    else if (data.link === 'lost') label = `Can't reach ${data.host}`;
    else if ((canFull() && !isFull()) || needsHome()) label = 'Full screen';
```
with, at the top of the file:
```js
// iPhones have no full screen API; there the home screen icon does it.
const needsHome = () => isIOS && !navigator.standalone && !canFull();
```
and the tap handler of `side`:
```js
    onTap: () => {
      if (strip.dataset.mode === 'alert') openPanel('profiles');
      else if (data.link === 'lost') openPanel('help');
      else if (data.link === 'trying') return;
      else if (canFull()) goFull();
      else openPanel('home');
    },
```

**3. Gap under the alert bar: change.** The bar is drawn 6 px shorter, so the grid does not move.
```css
.strip[data-mode="alert"] {
  padding: 0 0 6px;
  background: var(--accent) content-box;
  color: var(--bg);
}
.strip[data-mode="alert"] .strip-main { flex: 1; padding-left: 12px; }
.strip[data-mode="alert"] .strip-side { max-width: 50%; overflow: hidden; padding: 0 12px; color: inherit; }
.strip[data-mode="alert"] :is(.strip-marks, svg) { display: none; }
```
These replace the four current alert rules. In the landscape block use `display: flex; padding: 0 0 6px;`, with `padding-left: max(12px, env(safe-area-inset-left))` on `.strip-main` and `padding-right: max(12px, env(safe-area-inset-right))` on `.strip-side`.

**4. Labels at 360 px: shorter texts, smaller side padding.**
- While holding, the key says "Holding" instead of "Keep holding". U2's approval button keeps its own text.
- The approvals key always says "Approvals". With nothing pending, remove the "Nothing waiting" label and set `words: 'nothing waiting'` for the `aria-label`.
- Key labels get 3 px side padding; "Hold to stop" (72 px) then fits.

**5. iOS tip line: remove it.** It costs 7 px of every key. On iPhones the strip already has a free place, and "Full screen" there now opens the home-screen help (item 2). Delete the tip block in `app.js`, the imports it leaves unused, the `.tip` rules, `.tip button:active`, and the `deck.tip` key. This replaces the tip in 4.6 and 11.12.

**6. Clicks that land on a new element: fix `press.js`, remove the guard in `app.js`.** Then every page is protected, including U2's.
```js
// Any pointer input on the page: a click right after it is never from the keyboard,
// even on an element that has only just appeared under the finger.
let lastPointer = -Infinity;
for (const type of ['pointerdown', 'pointerup', 'pointercancel']) {
  addEventListener(type, () => { lastPointer = performance.now(); }, true);
}
```
Put this at module level. Remove the inner `let lastPointer` and its assignments in `up`, `abort`, `down` and `lost`. `click` keeps its test unchanged. The exports do not change. In `app.js` delete `pressed`, `lifted` and their three listeners.

**7. Back on a screen that opened by itself: keep as is.** The risk exists only on the first load, before any touch. In the worst case Back leaves the page, nothing is approved, and the approval opens again on return. Add to the coordinator's phone check: open the deck with an approval pending, press Back without touching the screen, and note what happens.

**8. Smaller readings: all confirmed.**

### C. Labels

**9. Session names: smaller type, better breaks.** "Namespace" is 74 px wide at 13 px and 69 px at 12 px; a 360 px phone gives 70 px with these rules.
```css
.key .name {
  left: 6px;
  right: 3px;
  font: var(--t-key);
  overflow-wrap: anywhere;
}
@supports (hyphenate-limit-chars: 11 4 4) {
  .key .name { hyphens: auto; hyphenate-limit-chars: 11 4 4; }
}
@container (min-height: 100px) {
  .key .name { -webkit-line-clamp: 3; }
}
```
- Keep the other `.name` properties (`top`, clamp of 2, `text-align`).
- `.word` and `.project`: `left: 6px`; `.project` also `right: 3px`; `.word` keeps `right: 2px`.
- Lamps: change `left` and `right` from 8 px to 6 px in the shared lamp rule, so they line up with the text. This replaces the 8 px in 4.3.
- Resulting rule: break at spaces and hyphens first; hyphenate only words of 11 letters or more; break inside a word only if it still does not fit; end with "…" after two lines, or three on tall keys.

**10. App and macro labels: two lines where there is room.** From a key height of 84 px; below that, one line with "…".
```css
.key .label {
  left: 3px;
  right: 3px;
}
@container (min-height: 84px) {
  .key .label {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    white-space: normal;
    overflow-wrap: anywhere;
    text-wrap: balance;
  }
  .key .art img {
    width: min(48cqmin, 100cqh - 50px);
    height: min(48cqmin, 100cqh - 50px);
  }
  .key[data-holdable][data-press="hold"] .label {
    display: block;
    white-space: nowrap;
  }
}
```
- Place this block after the existing `.label` and `.art` rules.
- The icon limit keeps two lines clear of the icon at every size. All icons on a page stay the same size, whatever the label length.
- This replaces "one line, ellipsis" in 4.3.

### Tests and acceptance

`make lint-web size-web`, then under mockdeck in Chrome at 360×640, 375×553, 412×785, 393×852 and 852×343. New screenshots of the apps, sessions and macros pages, with and without an approval pending. Check:

1. At 360×640: "System Settings" and "Activity Monitor" are on two lines; "Namespace" and "typescript-" are not broken inside; no label touches an icon.
2. At 375×553: labels are on one line and nothing overlaps.
3. With an approval pending: 6 px of black between the bar and the first row; the grid does not move when the bar appears; the right part opens the profile list.
4. Holding a key shows "Holding"; an early release shows the full hint.
5. With an iPhone user agent and `document.fullscreenEnabled` false: "Full screen" opens the home-screen help, and there is no tip row.
6. Tap a page key whose finger position holds another key on the new page: that key is not pressed. Do the same with a key that opens a sheet.
7. Keyboard: Tab and Enter still press a key; on a hold key, Enter twice within 3 s runs it.
8. The other pages that use `press.js` (U2's screens, once finished) still work.

If "typescript-66" or another label still breaks badly on the real Android phone, send the planner the screenshot: Android uses a different font, and it could not be measured here.

---

## 17. Follow-ups 6

This section wins over sections 1–16. The planner read the code; the changes below have not been run.

| Task | Files | Items | When |
|---|---|---|---|
| **M1-fix** | `internal/platform/platform.go`, `internal/platform/fake/fake.go`, `internal/macro/*`, one text in `internal/claudecli/install.go`, tests | 1–5, 8 | now; it only adds to `platform`, so H1 can keep running |
| **U3-fix2** | `web/admin/admin.js` | 6, 7, 8 | any time |
| **H1**, extra text | with H1 | 2, 8 | pass on now |
| **D1, D2**, extra text | with D1 and D2 | 2 | before they start |

### Macro engine

**1. Long pauses: change.** A `delay` step has no time limit of its own. Validation already caps it at 60 s. In `step`, use `r.ctx` without a timeout for `delay` and ignore its `timeoutMs`.

**2. "App not found": change to error values.** Text matching breaks silently. Add to the `platform` package; nothing existing changes:

```go
// Errors that have a text of their own on a key. Compare them with errors.Is.
var (
	ErrAppNotFound  = errors.New("app not found")
	ErrFileNotFound = errors.New("file not found")
	ErrNoVolume     = errors.New("no volume control")
	ErrNoMic        = errors.New("no microphone")
)
```

- `fake`: return `platform.ErrAppNotFound` in both places that use the text today.
- `macro`: replace `openFailure` with an exported function, and use it for every failed platform call that has no better text of its own, including the `system` step:

```go
// ErrorText is the short text for a failed platform call.
func ErrorText(err error) string
```

| Error | Text |
|---|---|
| `ErrAppNotFound` | App not found |
| `ErrFileNotFound` | File not found |
| `ErrNoVolume` | No volume control |
| `ErrNoMic` | No microphone |
| `ErrUnsupported` | Not available here |
| anything else | Didn't work (detail in the output, as today) |

- **H1:** `actions.Press` uses `macro.ErrorText` for its messages, instead of its own list or text matching.
- **D1:** `var ErrNotFound = platform.ErrAppNotFound`. `OpenPath` returns `platform.ErrFileNotFound` for a missing path.
- **D2:** `var ErrNoVolume = platform.ErrNoVolume` and `var ErrNoMic = platform.ErrNoMic`. These replace the texts in 11.3.
- **I1:** passes these errors through; wrapping with `%w` is allowed.

**3. Readings: confirmed, with one change.** A macro whose `Project` is set but not in the list must **not** run in the home folder. A commit-and-push macro would then act on the wrong place. Such a run fails at once with "No project chosen" and executes no step. Validation normally prevents this case, so this is a second barrier.

**4. Detach: confirmed, with one addition.** When a detached command fails within the 300 ms, copy the end of its log (at most the last 64 KB) through the normal cleaner into the run's output. The phone's output panel is empty otherwise.

**5. Environment: confirmed, with one addition.** Also remove inherited variables starting with `DECK_PROJECT_`, so a macro without a project never sees an old value. The rest stays: signals, and `onChange` from its own goroutine.

**Tests for M1-fix**
- `TestStepDelay`: a 45 s delay succeeds, and `timeoutMs: 1000` on it has no effect (`synctest`). Remove the delay case from `TestStepTimeout`; if nothing is left there, delete it, since `TestTimeout` covers "Timed out".
- `TestErrorText`: every row of the table, also with wrapped errors.
- `TestStepSystem`: add the no-volume and no-microphone cases through `fake.Fail`.
- `TestMissingProject`: failed, "No project chosen", no platform call, and a script that would create a file does not run.
- `TestDetachResult`: the failed command's output is in `Tail`.
- `TestEnvClean`: an inherited `DECK_PROJECT_PATH` is gone.

**Accept:** `go test -race ./internal/platform/... ./internal/macro ./internal/claudecli && make check`

### Editor shell (U3-fix2, `admin.js`)

**6. Sign-out while saving: change.**
```js
const SIGNED_OUT = { code: 'auth', message: 'Open the editor from the menu bar icon', path: '' };
```
Use it in `whenSaved`, and in `settle`:
```js
function settle() {
  const list = waiters;
  waiters = [];
  const why = failure ?? (signedOut ? SIGNED_OUT : null);
  for (const w of list) {
    if (why) w.reject(why);
    else w.resolve();
  }
}
```

**7. Malformed links: change.** The code must always leave the address bar.
- In `start`:
```js
  const link = /^#c=([^&]*)(?:&p=(.*))?$/.exec(location.hash);
  if (link) {
    const known = PAGES.some(([id]) => id === link[2]);
    const target = known ? `#${link[2]}` : '';
```
  The rest stays as it is.
- In `show`, after finding the page: if `wanted` is not empty and differs from `id`, call `history.replaceState(null, '', '#' + id)`. This raises no `hashchange`.

**8. Punctuation: one rule for all messages.**
- **One sentence or less: no final period.** "Changed in another window", "Folder not found".
- **Two or more sentences: each ends with a period.** "Not connected. Answer at the computer."
- Fixed explanatory text on a page, including the full-page notices, keeps its periods.

What changes:
- `admin.js`: `status('Changed in another window', true)`. The full-page notice keeps its period.
- `claudecli.ErrChanged`: "The settings file changed. Show the plan again."
- **H1:** the texts it sends follow this rule and start with a capital letter. It never sends the text of an internal Go error such as `changed in another window` or `not signed in`. It maps known errors to texts; any other becomes "Something went wrong", with the real error in the log only. Exceptions that may be sent as they are: `store.ValidationError.Message`, the exported errors of `claudecli`, and the errors of `claude.Broker.Decide`.
- **U2, U4, U5:** no rework now. The coordinator checks their texts against the rule in the visual review.

**Accept for U3-fix2:** `make lint-web`, then under mockdeck:
1. `#c=x&p=` and `#c=x&p=Nope` sign in, show Layout, and leave no code in the address bar. `#nope` becomes `#layout`.
2. Repeat the case the coder reproduced: a 401 on another request while a successful `PUT` is out and a further change is unsent. `whenSaved` rejects with code `auth`.

---

## 18. Follow-ups 7

This section wins over sections 1–17. The planner read `layout.js` and four screenshots; the changes below have not been run.

**U4-fix:** files `web/admin/layout.js` and `web/admin/layout.css`. It can start any time. It uses U5's `starters.js` as it is.

### Rulings

**1. Keys that can't be saved yet: change.** Today one empty "Open address" key makes the store refuse **every** later save, even after the user has moved on. Such a key becomes a draft:
- *Open address, Copy text, Run shortcut:* the new key is selected and shown, but not saved while its value is empty. As soon as there is a value, it saves normally. If the user leaves it empty (selects something else, places or moves another item, or changes page), the draft disappears and whatever it replaced comes back.
- *New Claude session* with no projects and *Send prompt* with no prompts: nothing is placed. Notice under the grid: "Add a project on the Macros page first" / "Add a prompt on the Macros page first".
- In the "Action" list of a key, leave out `macro`, `claude.new` and `claude.prompt` while there is no macro, project or prompt to choose, unless the key already has that type.

```js
let draft = null; // {id, before, depth}: a new key that still lacks its value

const lacks = (key) => NEEDS[key.action.type] && !key.action[NEEDS[key.action.type]];
const draftKey = () => draft && config.profiles.flatMap((p) => p.pages)
  .flatMap((p) => p.keys).find((k) => k.id === draft.id);

// Takes back a draft that was left empty.
function dropDraft(keepId) {
  if (!draft || draft.id === keepId) return;
  const { before, depth } = draft;
  const key = draftKey();
  draft = null;
  if (!key || !lacks(key)) return;
  Object.assign(config, before);
  past.length = Math.min(past.length, depth);
  typing = null;
  save(config); // a save that was waiting may have included the draft
}
```
- In `place`, when the new key lacks its value: before `change`, set `draft = { id: key.id, before: snapshot(), depth: past.length }`.
- In `change`: call `save(config)` only if there is no draft that still lacks its value.
- Call `dropDraft(next?.id)` first in `select`; `dropDraft()` first in `place`, `placeStarter` and `destroy`; `dropDraft(dropped.id)` first in `dropOnCell`, and with the dragged key's ID in `onDrop`.
- In `travel` and `update` set `draft = null`.

**2. Defaults of new keys: confirmed,** apart from item 1.

**3. Refusing to delete a page or profile in use: confirmed.**

**4. Tabs and the profile list show their panels: confirmed.**

**5. Undo includes prompts, not projects: confirmed.**

**6. A starter's own hold wins: confirmed.**

**7. Search filters apps only: confirmed.** The placeholder becomes "Search apps".

**8. Undo per mounted page: confirmed. Small change:** the page reopens on the last profile and page shown. Keep both IDs in a module-level variable, written in `normalize`, read in `mount`; unknown IDs fall back to the first.

**9, 10, 11, 13: confirmed.**

**12. Dropping outside the grid: change.** Deleting by missing a target is too easy, and dropping on a tab should do what it looks like.

| A key is dropped on | Result |
|---|---|
| A page tab | Moves to the first free slot of that page; the page shown does not change. Same page: nothing |
| A tab of a full page | Stays; "That page is full" |
| A tab of a sessions page | Stays; "That page fills itself" |
| The right panel, or the free space around the grid | Removed, as in 4.10 |
| Toolbar, header, left rail, gaps between cells, outside the window | Nothing |

- While a key is over the removing area, the line under the grid says "Release to remove"; it clears on leaving. No question is asked, and undo brings the key back.
- Holding a key over a tab for 600 ms still switches the page.
- `preventDefault` in `dragover` only for cells, tabs and the removing area, so the pointer shows where a drop works.

**14. Starters and projects: change.** "Commit and push" must not pick a project by itself. With more than one project, show the existing small form with one field, "Project" (a list, the first one preselected), and "Add" and "Cancel". With exactly one, use it. A folder that does not start with `/` or `~/` shows "Enter a full path" instead of "Folder not found".

**15. Refused fields off screen: change.** No jump, but show where the problem is. While `invalid` is set, the key's cell and the tab of its page get a 3 px `--bad` lamp (`data-bad`). It replaces the white lamp on the current tab. For an invalid page or profile, only the tab or the profile list gets it. It goes when the field is edited, on undo, or when the next save succeeds.
To notice success without a new interface: in `change`, after calling `save`, run `whenSaved().then(clearMark, () => {})` for the newest change only. `mount` receives `whenSaved` since section 13. Because `whenSaved` sends at once, wait 600 ms before calling it, and cancel the wait on the next change and in `destroy`.

**16. Starter notes: change.** Put the `note` in the entry's `title` attribute.

**17. Wording: confirmed,** apart from "Search apps".

### Three points from the screenshots

- **Labels:** the phone now shows two lines on keys of this size (section 16, item 10). Use the same here, so the editor shows what the phone shows:
```css
.layout .cell .label {
  right: 3px;
  left: 3px;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow-wrap: anywhere;
  white-space: normal;
  text-wrap: balance;
}
```
- **Toolbar:** profiles and pages look like one row of equal buttons. Use two rows: first the profile list and "New profile", then the page tabs and "+". That is two `.l-bar` elements with the current styles.
- **App list:** show each app's icon, 20×20 px, before its name in the library. `.l-item` becomes a flex row with an 8 px gap for apps; the other groups stay text only.

### Acceptance

`make lint-web`, then under mockdeck in Chrome at 1280×800 and 960×700:
1. Drop "Open address" on a used key, then click another key: the old key is back, undo has no extra step, and no refused save remains. Do it again, type `https://example.com`: it saves, and one undo brings the old key back.
2. Change something else and, within 400 ms, place "Copy text" and leave it empty: the first change is saved.
3. With no prompts, "Send prompt" shows the notice and places nothing.
4. Every row of the drop table in item 12.
5. Two projects and "Commit and push": the form asks; the macro gets the chosen project.
6. Empty a profile name (the mock refuses it): the profile list gets the red lamp, and it goes after the name is filled in.
7. Leave for another editor page and return: the same profile and page are shown.
8. New screenshots: the grid with two-line labels, the drag with "Release to remove", a red lamp, and the library with icons.

---

## 19. Follow-ups 8

This section wins over sections 1–18. The planner read the three files and five screenshots; the changes below have not been run.

**U2-fix** can start now. Its files are:
- `web/phone/{approval.js,sheets.css}`
- `internal/claude/approval.go` and its tests
- the label in `internal/model/testdata/approvals/diff.json`

### 1. Size

- **U2's own budget is dropped.** Per-file budgets served only the page limit, and U2's code is compact. Do not shorten code to save bytes.
- **Both page limits stay:** 32,768 bytes to download and 81,920 bytes of source. Measured 30,435 and 79,132 today. U1-fix removes about as much as it adds, and U2-fix adds well under 1 KB of source.
- If either limit is crossed later, stop and report. Do not raise it and do not minify.

### Visible choices

**2. "Always allow" also waits for the end of the body: confirmed.** A standing rule needs at least as much care as one approval.

**3. and 4. Result texts and the long hold: change.** "Approved" and "Denied" are wrong for answers and plans.

| Kind | Sent | Short tap on the left button | Text from 300 ms of holding | After holding |
|---|---|---|---|---|
| Tool | Approved | Denied | Deny and stop | Denied and stopped |
| Question | Answer sent | Skipped | Stop Claude | Stopped |
| Plan | Plan approved | Sent back | Stop Claude | Stopped |

"Always allow" shows "Approved". Holding still sends `interrupt: true` for all kinds. A skipped question also sends a message, so Claude is not told "Denied from phone":

```js
    const [sent, refused, stopWord, stopped] = {
      question: ['Answer sent', 'Skipped', 'Stop Claude', 'Stopped'],
      plan: ['Plan approved', 'Sent back', 'Stop Claude', 'Stopped'],
    }[item.kind] ?? ['Approved', 'Denied', 'Deny and stop', 'Denied and stopped'];
    const why = question ? { message: 'The user skipped this question' } : {};
```
- Use `sent` in `answer()` and for Approve, `refused` and `stopped` for the left button, and `stopWord` in the observer.
- Pass `why` with both deny calls: `send(refused, 'deny', why)` and `held(stopped, 'deny', { interrupt: true, ...why })`.

**5. Questions are not gated by scrolling: confirmed.**

**6. "Always" texts: change, on the server.** The phone keeps the prefix "Always allow in this session: ". `alwaysChoices` supplies the rest:

| Suggestion | Label |
|---|---|
| Rules with content | the contents, joined by ", " (as today) |
| Rule without content | `every <tool> call` |
| `setMode` `acceptEdits` | `file edits, and commands such as mv and cp` |

The last text is longer on purpose: the docs say this mode also allows common file commands, so "edits" alone would be untrue. Update `diff.json` to it.

**7. Long rules: change, on both sides.**
- *Server:* drop a suggestion whose label is longer than 200 characters after `visible()`. Offer at most 3 choices: the first three that pass.
- *Phone:* an "Always" button works only while it is completely visible. A tap on one that is partly hidden scrolls it into view.

```js
    // A rule must be readable in full while it is held.
    const whole = (node) => {
      const a = node.getBoundingClientRect();
      const b = extra.getBoundingClientRect();
      return a.top >= b.top - 1 && a.bottom <= b.bottom + 1;
    };
```
- Give `button` an optional last test for `enabled`, used only by the "Always" buttons: `whole(node)`.
- On their `pointerup`, if `!whole(node)`, call `node.scrollIntoView({ block: 'nearest' })`.
- A rule taller than the area can never be held. That is intended; Approve and "Answer at computer" remain.

**8. Expiry text: tolerance of 1 second.**
```js
  const elsewhere = () => finish(now() + 1000 >= view.item.expiresAt
```
The clock can only lag by the network delay, and an answer at the computer in the very last second is rare and harmless to mislabel.

**9. Smaller readings: all confirmed.**

### Two points from the screenshots

- **Wrapped lines look like new lines.** In a command that matters: a wrapped line must not be mistaken for a second command. Indent every continuation:
```css
.ln { min-height: 20px; padding-left: 2ch; text-indent: -2ch; }
```
- **"@ src/server.ts":** show the path without the "@ ". In the body lines use `line.slice(2)` as the text when `data-t` is `path`. The `-`, `+` and space of the other lines stay.

### Tests and acceptance

*Go, `internal/claude`:*
- `TestAlwaysLabels`: one case per row of item 6.
- `TestAlwaysLongDropped`: a label of 200 characters is offered, one of 201 is not; hidden characters count in their written form.
- `TestAlwaysAtMostThree`: five valid suggestions give the first three, with their original indexes, and `Decide` refuses the index of the fourth.
- Adjust existing tests that contain the old labels, and name them in the report.

*Accept:* `go test -race ./internal/claude ./internal/model && make check`, then under mockdeck in Chrome at 360×640 and 640×360:
1. Each result text of the table, for tap and hold.
2. A skipped question sends the message (check the request body).
3. The set-mode entry reads "Always allow in this session: file edits, and commands such as mv and cp".
4. With the long-text test data: a half-hidden "Always" button cannot be held; a tap brings it into view; then holding works.
5. A long single command shows its wrapped parts indented, and a real second line is not.
6. New screenshots of the diff, a long command and the "Always" states.

---

## 20. Follow-ups 9

This section wins over sections 1–19. The planner read `internal/httpd` and `internal/actions`; the changes below have not been compiled.

**H1-fix** (before I1). Its files are:
- `internal/httpd/{server,admin,addrs}.go`
- `internal/actions/{actions,claude}.go`
- `internal/store/store.go`
- `internal/macro/engine.go`
- the tests of these four packages

### 1. Pair address (blocks I1): I1 supplies it

`httpd` should not need to know about flags. In `Deps`, replace `EnsureLAN` and remove `Dev`, which nothing uses:

```go
	// PhoneURL makes the phone port reachable and returns its address without a
	// final slash, such as "http://192.168.0.10:47800". It returns ErrNoNetwork
	// if this computer has no address a phone could reach.
	PhoneURL func() (string, error)
```
```go
// addrs.go
var ErrNoNetwork = errors.New("no network")
```

*H1-fix, `newOffer`:* call `PhoneURL` first, then make the offer; the address is `base + "/#p=" + id + "." + secret`.
- `errors.Is(err, ErrNoNetwork)` → 422, "Connect this computer to Wi-Fi first".
- Any other error → log it, 500, "Can't listen on the network".
- No code is made when `PhoneURL` fails.
- `newOffer` no longer reads `settings.port` or `Addrs()`.

*I1 implements it, with one mutex:*
1. `-lan=off`: return `http://127.0.0.1:<port>`.
2. Otherwise `httpd.Addrs()`; empty → `httpd.ErrNoNetwork`.
3. Rebind the phone listener from loopback to `0.0.0.0` if that has not happened yet; an error is returned.
4. Return `http://<first address>:<port>`.

`<port>` is the port the listener is really bound to, so `-port` is always right. This replaces `EnsureLAN` in 11.17 and 11.18.

### For I1

**2. Confirmed:** `NewIcons` gets `<cache>/icons`; the 5 s address cache is fine; `SettingsPath` errors are written for the page. `Dev` is gone (item 1).

### Statuses and limits

**3. Confirmed.** **4. Confirmed.** **5. Confirmed.** **8. Confirmed.**

**6. Two better texts: change.** In `actions.failure` and `Press`:
- `macro.ErrTooMany` is sent as "Too many macros running". Add it to the list of known errors.
- A failed shortcut key: if `macro.ErrorText(err)` is "Didn't work", send "Shortcut failed", as in macros.

**7. Session operations: three changes.**
- *Time:* the phone gives up after 10 s, exactly when the server does. Set `limit` to 8 s, so the phone gets the real answer.
- *Starting Claude in the background* may take up to 30 s the first time. Cutting it off could report a failure for a session that did start. For a `claude.new` key with `mode` `background`, let it continue:

```go
const (
	startWait  = 7 * time.Second  // how long a key waits for the outcome
	startLimit = 30 * time.Second // how long starting may take
)
```
  Run `NewSession` in a goroutine with `context.WithTimeout(context.WithoutCancel(ctx), startLimit)`. If it ends within `startWait`, answer with its result. Otherwise answer `ok`, and log a later failure. `actions.Deps` gets `Log *slog.Logger`; `nil` discards. Terminal mode and macros stay as they are.
- *Prompt copied, jump failed:* send code `failed` with "Copied, but the session didn't open". The current text hides that the prompt is ready to paste.

`stop` without checking `canStop`: confirmed. The flag clears by itself. One addition: if `claude.InteractiveStop` is `false`, an interactive session answers `unsupported`, "Stop it at the computer".

### Defects

**9. Macro log: change.** In `engine.go`, where a step fails and the macro goes on, log only the short text (`f.short`) and the step's type, never `f.Error()`. The detail stays in the run's output, which only the phone and the editor see. The other log calls checked (`claude`, `claudecli`, `store`, `httpd`, `actions`) carry no prompt, command or address.

**10. Device rename: change.** It is not harmless: writing the old entry back would make a removed phone's key valid again. Make it one step in the store:

```go
// RenameDevice changes the name of a paired device. It reports whether there
// is one with this ID.
func (s *Store) RenameDevice(id, name string) (bool, error)
```
It changes only the name, under the store's lock, so it can never add an entry. `admin.rename` uses it (`false` → `errNoPhone`). The `devices` mutex in `admin` is then no longer needed and goes.

### Tests

*`httpd`*
- `TestPairOffer`: the address starts with what `PhoneURL` returned, port included.
- `TestPairNoNetwork`: 422 and its text; no code was made.
- `TestPairListenError`: 500; the error text is not in the answer.
- `TestRenameUnknown`: 404.
- Replace the uses of `EnsureLAN` in `admin_test.go`.

*`store`*
- `TestRenameDevice`: known, unknown, and the key unchanged.
- `TestRenameNeverRestores`: rename and delete in parallel, many times, with `-race`. After both, the device is gone and `DeviceKey` finds nothing.

*`actions`*
- `TestPressTable`: rows for "Too many macros running" and "Shortcut failed".
- `TestBackgroundStart`, with a small script as `claude`: a quick success, a quick failure with its text, and one that takes longer than `startWait`: the answer is `ok` and the script runs to its end. Make `startWait` a package variable, so the test can shorten it.
- `TestPromptWithoutJump`: the text is on the clipboard and the message is the new one.

*`macro`*
- `TestLogHidesDetail`: a step with `onError: continue` and a platform error containing a marker text. The marker is in `Tail` and not in the log.

**Accept:** `go test -race ./internal/httpd ./internal/actions ./internal/store ./internal/macro && make check`
All 16 rule tests must still pass unchanged, apart from the setup that used `EnsureLAN` or `Dev`.

---

## 21. Follow-ups 10

This section wins over sections 1–20. The Makefile and code changes below have not been run.

| Task | Files | Items | When |
|---|---|---|---|
| **U3-fix2**, extended | `web/admin/phones.js`, in addition to its other files | 1 | before the first real launch |
| **B1-fix** | `Makefile` (two variables and `export`), `packaging/build.sh` | 2 | after the task that is editing the `Makefile` now; before I1 is accepted |
| **D3-fix** | `internal/osx/shell/login_darwin.go` and its test | 4 | before I1 |
| **I1**, extra text | `internal/native/native_darwin.go` | 4 | with I1 |

### 1. Firewall dialog: the Phones page asks only on a click

The network port must never open because a page was loaded. This replaces "`POST /admin/pair` on opening" in 11.14 and step 2 of issue 2 in section 2.

*`phones.js`:*
- Remove the `newCode()` call at the end of `mount`. Loading, reloading or returning to the page makes no code.
- The button starts as the main button "Show code" (`data-main`). After the first code it is a normal button, "New code".
- Put the two notes about macOS and Wi-Fi **above** the button, so they are read before the click. The order in the box is: notes, button, code, "is connected" text, error, list, list error.
- Create the button with the text "Show code" and `'data-main': true`. In `newCode`, right after `code.hidden = false`:
```js
      again.textContent = 'New code';
      again.removeAttribute('data-main');
```

Everything else stays: the first run and "Connect a phone…" open `&p=phones`, and `PhoneURL` opens the port. If a phone is already paired, I1 opens the port at start, as 11.18 says. The user has agreed to that by pairing.

*Check:* under mockdeck, opening Phones sends no `POST /admin/pair`; one click sends exactly one.
*Check on the real first launch:* no dialog, and `lsof -nP -iTCP:47800 -sTCP:LISTEN` shows `127.0.0.1` until "Show code" is clicked.

### 2. Minimum macOS: 13.0, set in the `Makefile`

13.0 is also the oldest version this Go release targets. **No code needs an availability check:** the planner compiled the Objective-C of D1, D2 and D3 against 13.0 with the availability warnings on and got none.

The setting must reach every cgo package, including Go's own `runtime/cgo`. `#cgo` lines in our packages would miss that one. `MACOSX_DEPLOYMENT_TARGET` is not part of Go's build cache key, so old objects could be reused. Therefore, at the top of the `Makefile`:

```make
MACOS_MIN   := 13.0
CGO_CFLAGS  := -O2 -g -mmacosx-version-min=$(MACOS_MIN)
CGO_LDFLAGS := -O2 -g -mmacosx-version-min=$(MACOS_MIN)
export CGO_CFLAGS CGO_LDFLAGS
```
(`-O2 -g` are Go's defaults, which setting the variables would otherwise drop.) The Windows target is unaffected, because it builds without cgo. A plain `go build` or `go run` outside `make` still targets this Mac's version; that is fine for development.

*`packaging/build.sh`* refuses a mismatch, after `plutil -lint`:
```sh
want=$(plutil -extract LSMinimumSystemVersion raw "$app/Contents/Info.plist")
have=$(otool -l "$binary" | awk '/LC_BUILD_VERSION/ {f=1} f && /minos/ {print $2; exit}')
if [ "$have" != "$want" ]; then
	echo "The binary needs macOS $have, but Info.plist says $want" >&2
	exit 1
fi
```

*Check once I1 links the packages:* `make build && otool -l bin/deck | grep -A4 LC_BUILD_VERSION` shows `minos 13.0`, and the linker prints no "built for newer macOS version" warning. If `minos` is still higher, stop and report; do not raise the plist value.

What may be claimed: "built for macOS 13 or later, tested on macOS 26.7 only".

### 3. `build.sh`

Confirmed: the two-step form, and running from the project root.

### 4. A moved app: the product repairs the login item

A login item that silently stops working is hard to notice, and the fix is small. Never overwrite a working entry, so a development build cannot take over from the installed app.

*D3-fix, `login_darwin.go`:*
```go
// RepairLoginItem points the login item at this app if the app it names is
// gone, as after moving it. Otherwise it changes nothing.
func RepairLoginItem() error
```
It rewrites the file through `SetLoginItem(true)` only if **all** of these hold:
1. The login item file exists and can be read.
2. The path it starts no longer exists. The path is the last string of `ProgramArguments`, read with `encoding/xml`.
3. This program runs from inside an `.app` bundle, and its path does not contain `/AppTranslocation/`, a temporary location macOS uses for downloaded apps.

Also, `SetLoginItem(true)` writes nothing if the file already has the same content, so macOS does not announce a new background item without reason.

*I1:* `native.New` on macOS calls `shell.RepairLoginItem()` once and only logs an error.

*Tests* (temp folder and replaced `executable`, as today): `TestRepairMovedApp`; `TestRepairKeepsWorkingEntry`; `TestRepairOutsideBundle`; `TestRepairTranslocated`; `TestRepairWithoutLoginItem`; `TestSetLoginItemUnchanged` (modification time stays the same).

*Text for the user's hand check:* "Move Sidekey to its final folder, then turn on Start at login. If you move it later, open it once from the new place and the login item is corrected. A normal start keeps its data in `~/Library/Application Support/Sidekey`; delete that folder to start over."

**Accept:** `go test -race ./internal/osx/shell && make lint-web && make app`. Until I1 is done, `make app` packages the placeholder, whose `minos` is already 13.0.

---

## 22. Follow-ups 11

This section wins over sections 1–21. The CSS below has not been run.

**U2-fix2** can start now. Its files are `web/phone/approval.js`, `web/phone/sheets.css`, and `internal/model/testdata/approvals/command-long.json`.

### 1. Real lines and wrapped rows: number the real lines of a command

Indentation alone can be imitated by the command itself. A line number in its own column cannot, because the command's text never reaches that column. A row with a number is a new line; a row without one continues the line above. Blank lines and leading spaces show too, since every real line has its number.

*`approval.js`:* give the body its kind:
```js
    const body = el('div', { class: 'ap-body', tabindex: '0', 'data-body': item.bodyKind }, /* as today */);
```

*`sheets.css`,* after the `.ln` rule:
```css
/* A number marks each real line of a command; a wrapped row has none. */
.ap-body[data-body="command"] { counter-reset: ln; }
[data-body="command"] .ln { position: relative; padding-left: 32px; text-indent: 0; counter-increment: ln; }
[data-body="command"] .ln::before {
  content: counter(ln); position: absolute; top: 0; left: 0; width: 26px;
  color: var(--faint); font-size: 11px; text-align: right;
}
```

- The numbers show for one-line commands too, so the column always means the same thing.
- **Diffs, JSON and plain text keep the hanging indent, without numbers.** In a diff, every added or removed line starts with a coloured `+` or `-` in the first column, and wrapped rows start further in. Only an unchanged context line can look like a wrapped row, and it changes nothing. Numbers there could also be mistaken for line numbers in the file.

*Fixture `command-long.json`:* keep 60 lines, and replace two of them, so the case stays covered:
- line 2: `echo "step 2 with a text that is long enough to wrap on every phone in portrait and in landscape"`
- line 3: `  rm -rf build` (starts with two spaces)

### 2. `whole(node)` also checked in `onHold`: confirmed

That is what the comment asks for. Keep it.

### 3. Size: both limits stay

This change adds about 450 bytes of source, so it fits in the 1,671 left. Roughly 1.2 KB then remains for fixes after the real-phone test. If one of those does not fit, stop and report as before; correctness comes first, and the planner will then decide about the source limit.

### 4. Readings: all confirmed

### Acceptance

`make lint-web size-web`, `go test -race ./internal/model ./cmd/mockdeck`, then under mockdeck in Chrome at 360×640 and 640×360, with `/mock/1` until each item appears:
1. `command-long`: line 2 wraps, and its wrapped rows have no number. Line 3 has the number 3, and its two leading spaces are visible.
2. Numbers 9, 10 and 60 are right-aligned and do not touch the text.
3. `command-tap` shows "1".
4. `diff`, `mcp` and `plan` show no numbers and look as before.
5. Approve still unlocks only at the end of `command-long`.
6. New screenshots of `command-long` at both sizes.

---

## 23. Follow-ups 12

This section wins over sections 1–22. The planner read `macros.js`, `starters.js` and two screenshots; the changes below have not been run.

**U5-fix** can start now. Its files are:
- `web/admin/macros.js`, `web/admin/starters.js`
- `internal/model/wire.go`, `internal/macro/engine.go` and its tests

I1 does not touch any of these.

### 1. Starters with several projects: the same rule applies

"New from starter" with more than one project shows the form with one field, "Project" (a list, the first one preselected), and "Add" and "Cancel". With one project it is used directly; with none, the Name and Folder form stays. A folder that does not start with `/` or `~/` shows "Enter a full path" here too. Projects held back by item 3 are not in the list.

### 2. Notes

`macro()` takes the note as a new parameter after `name`. `macros.js` sets it as the `title` of the entry in the starter menu, as the layout editor does.

| Starter | Note |
|---|---|
| start | Opens the project in your editor and terminal, runs npm run dev, then opens localhost:3000 |
| tests | Runs npm test in the project folder |
| build | Runs npm run build in the project folder |
| gitstatus | Green when everything is committed, red when there are changes. Tap a red key to see them. |
| gitpull | Pulls new commits. Stops if a merge would be needed. |
| gitpush | Commits all changes as "Work in progress" and pushes them |
| day | Opens Slack, Calendar and Mail, if installed |
| meeting | Mutes the microphone and opens Zoom, if installed |
| snippet | Copies a text you choose to the clipboard |
| newclaude | Opens Claude in the project folder, in a new terminal window |
| prompt | Copies a prompt and brings the chosen session to the front |

**"Git status" script: change.** On the phone, the output of a successful run is never shown, so today's version tells the user nothing. New script:
```
git status --short --branch && test -z "$(git status --porcelain)"
```
A clean project ends green. With changes it ends red, and tapping the key opens the list. This replaces the script in 11.16.

### 3. New items that aren't filled in: hold them back

Unlike a key, a step is often filled in later, so it must not disappear while the user works on the macro. A **new** step, project or prompt stays visible but is left out of what is saved until its required fields have a value. Everything else keeps saving.

| Item | Required |
|---|---|
| `claude.new` step | `project` |
| Any other step | its main field in `TYPES` |
| Project | `name`, `path` |
| Prompt | `name`, `text` |

```js
  const fresh = new Set(); // numbers of items added since the page was opened
  let sent; // the items of the last save, in its order

  const NEEDED = { projects: ['name', 'path'], prompts: ['name', 'text'] };
  const lacks = (item, names) => names.some((name) => !item[name]);
  const needs = (step) => [step.type === 'claude.new' ? 'project' : TYPES[step.type]?.[1]];
  const heldStep = (step) => fresh.has(uid(step)) && lacks(step, needs(step));
  const heldItem = (list, item) => fresh.has(uid(item)) && lacks(item, NEEDED[list])
    && userOf(list, item) === undefined;

  // Saves everything but the new items that are not filled in yet.
  function publish() {
    const macros = config.macros.map((m) => ({ item: m, steps: m.steps.filter((s) => !heldStep(s)) }));
    const keep = (list) => config[list].filter((item) => !heldItem(list, item));
    sent = { macros, projects: keep('projects'), prompts: keep('prompts') };
    save({
      ...config,
      projects: sent.projects,
      prompts: sent.prompts,
      macros: macros.map(({ item, steps }) => (steps.length === item.steps.length ? item : { ...item, steps })),
    });
  }
```
- `change` and `travel` call `publish()` instead of `save(config)`.
- `addStep` and `addItem` add the new item's `uid` to `fresh` before `change`. Starters do not; their items are complete.
- `mark`: the server's indexes refer to what was sent. Look items up in `sent` (`sent.macros[i].item`, `sent.macros[i].steps[j]`, `sent.projects[i]`, `sent.prompts[i]`), and in `config` only if nothing has been saved yet.
- A held step shows "Not filled in" as its summary. A held project or prompt shows "Saved once it is filled in" as a `.hint` below its fields. Both go as soon as the item is complete.
- Held projects are left out of every "Project" list.
- **Test with a held step:** start nothing. Open the first one and show "Fill in step N first" below Test. Otherwise the run would silently skip it.
- Leaving the page drops held items without a question. An item that was saved once and is emptied later is still refused by the server and marked, as today.

### 4. Hold: confirmed

Undo leaving hold on errs on the safe side, and the user can switch it off on the key. The starter table stands: those three scripts change nothing outside the project's build output.

### 5. Lamps

- **Cancelled step without a lamp: confirmed.**
- **A failed step that shows green: change.** The detail of a run gets the missing information, so `Run` and the phone's events stay as they are:

```go
	Failed   List[int]    `json:"failed"` // steps, from 1, that failed while the macro went on
```
at the end of `RunDetail`. The engine appends the step number when a step fails and `onError` is `continue`; `Tail` returns a copy. At the same place it adds the line `Step N failed: <short text>` to the run's output, before the detail. mockdeck needs no change, since a nil `List` is sent as `[]`.
- `follow` stores `test.failed = detail.failed`. In `lampOf`, right after `n` is known to be a step: `if (test.failed?.includes(n)) return 'bad';`

### Readings

**6.** Confirmed. **7.** Confirmed. **8.** Confirmed.

One addition for the "Pause" step: its field is in milliseconds, while "Time limit" is in seconds. Use seconds in both. Label "Seconds", `step="0.1"`, value `ms / 1000`, stored with `whole(value, 1000)`; the summary reads `2.5 s`.

### Tests and acceptance

*Go:* `TestFailedStepsListed` in `internal/macro`: a macro whose steps 1 and 3 fail with `continue` ends `ok`, `Failed` is `[1, 3]`, and the output has both lines; changing the returned list does not change the engine's. A normal run gives an empty list, which encodes as `[]`.

*Accept:* `go test -race ./internal/model ./internal/macro ./cmd/mockdeck && make check`, then under mockdeck in Chrome:
1. Add "Run command" and leave it empty, then rename the macro: the `PUT` has the new name and not the step, and the header says "Saved". Fill in the script: the next `PUT` has the step.
2. With an empty step before a refused one (a script the mock rejects, made by emptying a saved script), the message appears on the refused step.
3. Test with an empty step: "Fill in step 2 first", that step opens, and no request is sent.
4. "New project" without a folder: nothing is refused, and it is in no Project list. With a folder it is saved and listed.
5. Undo and redo across adding and filling in a step.
6. Two projects and "Commit and push": the form asks, and the macro gets the chosen project.
7. Pause 2.5 is saved as `"ms": 2500`.
8. New screenshots: an empty new step, the project form with the list, and the starter menu.

---

## 24. Follow-ups 13

This section wins over sections 1–23. The changes below have not been run.

### 1. Line numbers of 1000 and above: fix in both places

**CSS alone is not enough.** 64 KiB can hold up to 65,537 lines, so numbers could reach five digits and run into the text. The phone would also have to draw that many rows. Nobody can judge a command of that length on a phone, so the server limits the lines and the CSS makes sure no number can wrap.

*`web/phone/sheets.css`:* in the `.ln::before` rule for commands, change `width: 26px` to `width: 28px` and add `white-space: nowrap`:
```css
[data-body="command"] .ln::before {
  content: counter(ln); position: absolute; top: 0; left: 0; width: 28px;
  color: var(--faint); font-size: 11px; text-align: right; white-space: nowrap;
}
```
Four digits need 26.5 px, which leaves more than 4 px before the text. This adds about 21 bytes of source.

*`internal/claude/approval.go`:* a body of more than 2,000 lines counts as cut, like one of more than 64 KiB. It then needs a hold, offers no "Always", and cannot be approved on the phone. The phone already shows "Too long to show in full. Answer at the computer."

```go
const maxLines = 2000 // lines of a shown body

// showBody is show for a body, which is also cut after maxLines lines.
func (s *shower) showBody(v string) string {
	v = s.show(v)
	at := 0
	for range maxLines {
		i := strings.IndexByte(v[at:], '\n')
		if i < 0 {
			return v
		}
		at += i + 1
	}
	s.cut = true
	return v[:at-1]
}
```
Use it only for `a.Body = s.showBody(body)`. It applies to every kind of body, diffs and plans included. Lines are counted as the phone counts them: a final newline starts one more, empty line.

### Who does it

Added to **U5-fix**, as a separate part with its own commit. It touches none of the same files as the rest of U5-fix.

### Checks

*Go, `internal/claude`:* `TestBodyLineLimit`
- 2,000 lines without a final newline: complete, and not truncated.
- 2,001 lines, and 2,000 lines with a final newline: cut to exactly 2,000 lines, `Truncated` true, tier `hold`, no "Always", and `Decide` with `allow` gives `ErrInvalid`.
- The same for a `Write` diff.

*Chrome, under mockdeck at 360×640 and 640×360:* show `command-long`, then run this in the console, so its lines count from 996:
```js
document.querySelector('[data-body="command"]').style.counterReset = 'ln 995'
```
- 999 and 1000 are each on one row, right-aligned, with a visible gap before the text.
- With `'ln 1940'` the last line shows 2000, and there is no number on an empty row below it.

**Accept:** `go test -race ./internal/claude && make lint-web size-web`.

---

## 25. Follow-ups 14

This section wins over sections 1–24. The changes below have not been run.

**I1-fix** can start now, as separate commits per item. Its files are:
- `cmd/deck/*`, `internal/claudecli/cli.go` and `cli_test.go`
- `internal/httpd/admin.go` (one constant) and the time limits in its tests
- the time limits in `internal/actions/actions_test.go`
- a new `internal/native/native_darwin_test.go`
- the `test` and `e2e` targets of the `Makefile`
- one line in `web/admin/admin.js`

No other running or queued task edits these.

### 1. Flaky tests

The cause is not proven, so the fix must not depend on it. **Rule for all tests:** a time limit that only protects against hanging is 60 s. A short limit is used only where the limit itself is tested, and that test then waits on something far longer, so a slow machine cannot change the result. Waiting longer costs nothing when a test passes.

| Where | Change |
|---|---|
| `Makefile` | `go test -race -p 4 ./...`, and `-p 1` for `e2e`. This Mac has 14 cores, so up to 14 packages run at once today |
| `claudecli/cli.go` | the four limits become package variables |
| `claudecli/cli_test.go` | `TestMain` sets all four to one minute. `TestContextEndsRun`: the script sleeps 60 s, the test's own limit stays 200 ms, the upper bound is 30 s |
| `cmd/deck/main_test.go`, `TestPathResolve` | successful cases pass `time.Minute`; the timeout case passes 200 ms, runs `sleep 60`, upper bound 30 s |
| `cmd/deck/helpers_test.go` | `patience` 60 s |
| `actions_test.go`, `httpd` tests | every 5 s or 10 s wait for something that **should** happen becomes 60 s |
| `httpd` rule tests | `ended(time.Second)` becomes `ended(10*time.Second)`. The stream ends by an event, not by a timer, so the longer bound still proves it |

- Not changed: tests inside `synctest`, waits that check that something does **not** happen, and the upper bounds in `macro` (they tell SIGTERM from the SIGKILL after 3 s). If one of those fails under `-p 4`, stop and report it with its duration.
- Tests that run a script print how long it took when they fail.

**Check:** `make check` five times in a row. Report the slowest package time of each run.

**The product's own limits: change.** The same delay can hit real use, for example at login, or when Claude Code has just updated itself.

| Limit | Now | New |
|---|---|---|
| PATH lookup | 5 s | 15 s. On success, save the result to `<data>/path` (0600). On failure use that file, then the fixed fallback. Otherwise one slow login would leave every macro without the user's tools until the next start |
| `claude --version` | 5 s | 10 s |
| Roster | 5 s | 10 s, and `pollRoster` tries once more at once if it fails for any reason but `ErrNotFound`. A single slow answer then no longer changes the tiles |

### 2. Smaller points

| Point | Ruling |
|---|---|
| Cache and run folders | Confirmed |
| `claude.installed` with a "One project" install | **Change:** true if the user file has the hooks **or** any hook event has arrived since the start. Keep that in an `atomic.Bool` set in `OnEvent`, and use it in `pollRoster` and `phonesChanged` too |
| `-no-open` | Confirmed |
| `-claude-settings` inside `~/.claude` | Confirmed |
| `-data` inside `~/.claude` under `-dev` | **Change:** refuse with "Not available in developer mode" and exit 2, using `insideClaude`, before anything is created |
| "Port N is in use" for every failure | **Change:** only for `errors.Is(err, syscall.EADDRINUSE)`; otherwise "Can't open port N". The same in the menu |
| Second launch while the first is starting | **Change:** 1 s to connect (`net.Dialer.Timeout`), 20 s in total for the answer. The first agent already holds the port, so the request waits there and is answered once it serves |
| Slow shutdown with a phone connected | **Change:** call `hub.Close()` right after `ReleaseAll()`, then one `Shutdown` of at most 1 s for both servers, then `Close`. Remove `streamWait`. Calls to the hub after `Close` must be harmless; if one is not, stop and report |
| Repeated header name | **Change:** export it as `httpd.ControlHeader` and use it in `cmd/deck` |
| No tests for `internal/native` | **Add** the tests below |

*Tests to add*
- `internal/native`: `TestShortcutDash` (refused, nothing started); `TestShortcutRuns` and `TestShortcutFails` with a stand-in script in `d.shortcuts`, checking the arguments `run <name>`; `TestEventsReachSubscribers`. Build the `darwin` value directly; do not call `New`, which registers with the system.
- `cmd/deck`: `TestPathSavedAndReused`; `TestPathFallback`; `TestInstalledByEvent`; `TestDevRefusesDataFolder`; `TestPortMessages`; `TestSecondLaunchWaits` (the listener answers after 2 s; the call succeeds); `TestStopWithPhone` (with an open stream, stopping takes less than the 1 s of `Shutdown`; measure with a much longer `shutdownWait` set by the test, so make it a variable).
- `claudecli` or `cmd/deck`: `TestRosterRetry` (a script that fails the first time).

### 3. Links with an unknown rest

It hardly matters, since the product never makes such links, but the code should always leave the address bar. In `admin.js`, remove the final `$` from the expression: `/^#c=([^&]*)(?:&p=(.*))?/`. Then `#c=x&p` and `#c=x&q=1` also sign in, lose the code and show Layout.

### What T1 must do

1. **Build once:** `TestMain` builds `cmd/fakehook` into a temp folder and runs that program. No `go run` in tests.
2. **Warm up:** run the stand-in `claude` script and `fakehook` once each, with a 60 s limit, before the first test.
3. **Limits:** 60 s for everything that should happen. No `t.Parallel()`.
4. **"Within 1 s" checks of 11.20** become bounds that a slow machine still meets, but a wrong behaviour does not:

| Test | Bound | Why it still proves the point |
|---|---|---|
| `TestNoPhoneNoWait` | 20 s | holding would take 45 s |
| `TestAgentKilledMidHold` | 20 s after the kill | the hook would otherwise wait 590 s |
| `TestAgentNotRunning` | 20 s | same |
| `TestAnsweredAtComputer` | 20 s | the item would otherwise stay 45 s |
| `TestRevoke`, stream end | 10 s | the next heartbeat comes after 15 s |
| Exit after SIGINT | 20 s | a held approval would otherwise keep it for 45 s |

5. **Real times** are measured once, not asserted: each of these tests logs its duration. The coordinator reads them from one run on an idle machine and reports any above the 1 s, 2 s or 3 s of 11.20.
6. On failure, print the agent's stderr, `deck.log` and the duration.

**Accept for I1-fix:** `make check` five times, then `make build`, and the I1 checks of section 5 once more.

---

## 26. Follow-ups 15

This section wins over sections 1–25. The planner read `layout.js` and `layout.css`; the code below has not been run.

**U4-fix2** can start now. Its files are `web/admin/layout.js` and `web/admin/layout.css`. U5-fix edits neither.

### 1. Editor height: the grid scales

The editor must work without scrolling the grid from **960×620 of window content**. At 720 px of visible page height, keys have their full 88×92 px. Below that the rows get lower, down to 62 px, exactly as keys do on a low phone. Only below that does the area scroll. The line stays under the grid, and its space is always reserved, so nothing jumps.

In `layout.js` give the line a class: `el('p', { class: 'error l-say', role: 'alert' })`. In `layout.css` replace the rules for `.l-board`, `.l-grid`, `.cell img` and `.cell .label`:

```css
/* The page of keys: 4 x 6 cells of 88 x 92 px, 6 px apart. Rows get lower in a
   low window, down to 62 px. */
.layout .l-board {
  container-type: size;
  flex: 1 1 0;
  width: 370px;
  min-height: 402px;
  max-height: 582px;
}
.layout .l-grid {
  display: grid;
  grid-template-columns: repeat(4, 88px);
  grid-auto-rows: calc((100cqh - 30px) / 6);
  gap: 6px;
}
.layout .l-say { flex: none; min-height: 22px; }

.layout .cell { container-type: size; }
.layout .cell img {
  width: min(48cqmin, 100cqh - 36px);
  height: min(48cqmin, 100cqh - 36px);
}
.layout .cell .label {
  position: absolute; right: 3px; bottom: 7px; left: 3px; overflow: hidden;
  font: var(--t-key); text-align: center; text-overflow: ellipsis; white-space: nowrap;
}
/* Two lines where there is room, as on the phone */
@container (min-height: 84px) {
  .layout .cell .label {
    display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2;
    overflow-wrap: anywhere; text-wrap: balance; white-space: normal;
  }
  .layout .cell img {
    width: min(48cqmin, 100cqh - 50px);
    height: min(48cqmin, 100cqh - 50px);
  }
}
```
Keep the other `.cell` properties. The toolbar rows get `flex: none`.

### 2, 3, 5–9. Drafts: simpler rule, new code

The earlier draft logic put the unfinished key into the configuration and tried to take it out again. That caused all of these cases. **New rule: an unfinished key is never in the configuration.** It is held beside it and only drawn in its place. This covers new keys, existing keys whose action is switched, and keys whose value is erased.

Replace the draft code and `change` with:

```js
  let draft = null; // {key, page}: a key that lacks its value, kept out of config

  const lacks = (key) => NEEDS[key.action.type] && !key.action[NEEDS[key.action.type]];

  function dropDraft(keepId) {
    if (!draft || draft.key.id === keepId) return;
    draft = null;
    typing = null;
  }

  function remember() {
    past.push(snapshot());
    if (past.length > MAX_UNDO) past.shift();
    future = [];
  }

  function commit() {
    notice = '';
    inUse = '';
    clearTimeout(waiting);
    const mine = ++newest;
    save(config);
    // A save that succeeds takes the red lamp away. whenSaved sends at once,
    // so the autosave goes first.
    waiting = setTimeout(() => whenSaved().then(() => {
      if (mine === newest) clearMark();
    }, () => {}), SAVED_AFTER);
  }

  // Every change goes through here. Typing in one field is one step until blur.
  function change(apply, field = null) {
    if (draft) {
      apply(); // it edits the draft, which is not in config
      typing = field;
      if (lacks(draft.key)) return;
      const { key, page: id } = draft;
      draft = null;
      remember();
      put(profile().pages.find((p) => p.id === id), key);
      commit();
      return;
    }
    const redo = future;
    const first = !field || field !== typing;
    if (first) remember();
    typing = field;
    apply();
    const key = selectedKey();
    if (key && lacks(key)) {
      // Config goes back to before this edit; the key waits outside it.
      draft = { key, page: pageId };
      Object.assign(config, past.pop());
      future = redo;
      if (!first) save(config); // earlier letters of this edit may have been saved
      return;
    }
    commit();
  }
```

With it:
- `selectedKey`: for a selected key, return `draft.key` if its ID matches, else look in the page as today.
- `keyAt(slot)`: return `draft.key` first if `draft.page === page().id` and its slot matches.
- `normalize`: a selected key is also "there" if it is the draft and `draft.page === pageId`.
- `place`: if `lacks(key)`, set `selection = { type: 'key', id: key.id }` **before** `change(() => put(on, key))`. Remove `before`, `depth`, `draftKey` and `unfinished`.
- `travel`: at the start,
```js
    if (draft) {
      draft = null;
      typing = null;
      if (from === past) { // the first undo closes the draft
        render();
        return;
      }
    }
```
- Everything that changes something other than the open key calls `dropDraft()` first: `place`, `placeStarter`, `addPage`, `addProfile`, `dropOnCell`, `onDrop`, and Alt+arrow and Delete on another key. `select` calls `dropDraft(next?.id)`. This confirms the coder's additions.
- A draft cannot be moved: `dragstart` on it calls `preventDefault()`, and Alt+arrow on it does nothing. "Remove key" and Delete on it call `dropDraft()`, clear the selection and render.

What the user now sees:

| Case | Result |
|---|---|
| Redo after undoing an open draft (5) | The draft is gone; nothing empty comes back |
| Full undo history (6) | No empty undo steps |
| Draft dropped on a tab (7) | Can't be dragged until it has a value |
| Value erased, then left (8) | The key keeps the value from before the erasing |
| Existing key switched to an action without a value, then left (9) | The key keeps its old action |

### 4. Readings: confirmed, with one change

- Lamp above the outline, the removing area, the form for every starter with a project, and "This page is full" first: confirmed.
- **A refused key in another profile must show somewhere.** In `markLamps`, the profile list gets the red lamp also when the refused item is not in the profile shown:
```js
    const here = !!invalid && profile().pages.some((p) => p.id === invalid.id
      || p.keys.some((k) => k.id === invalid.id));
    pick.toggleAttribute('data-bad', !!invalid && !here);
```
  A refused profile is never "here", so it is still marked as today.

### 10. Starter notes: nothing to do

`layout.js` uses only the finished starter objects (`note`, `name`, `build` and so on). The parameter order of `macro()` is private to `starters.js`. The tooltips appear as soon as U5-fix lands.

### Acceptance

`make lint-web`, then under mockdeck in Chrome:
1. At 960×700 and with 620 px of visible height: the whole grid and the line under it are visible; "Release to remove" appears without a jump. At 1280×800, keys are 88×92 px. With 10 pages whose tabs wrap, nothing overlaps.
2. The five rows of the table above, each also followed by undo and redo.
3. Drop "Open address" on a used key and type an address: one undo brings the old key back, one redo the new one.
4. Watch the `PUT` requests during 2 and 3: no key in any of them has an empty address, text or shortcut name.
5. Change something else and, within 400 ms, place "Copy text" and leave it: the first change is saved.
6. The eight checks of section 18 again.
7. A refused key in the second profile, seen from the first: the profile list has the red lamp. The mock refuses only names, so set this up by emptying a page name there and switching the profile.
8. New screenshots at 960×700: grid with labels, "Release to remove", and a draft.

---

## 27. Follow-ups 16

This section wins over sections 1–26. The code below has not been compiled or run. It follows the user's first real run, in which macOS hid the menu-bar icon for lack of room.

| Task | Files | Items |
|---|---|---|
| **V1-fix** (first) | `internal/platform/platform.go`, `internal/osx/shell/shell_darwin.{m,h,go}` and test, `cmd/deck/{menu,run}.go` and tests, `internal/httpd/{server,admin}.go` and tests, `cmd/mockdeck/admin.go`, `web/admin/{settings,phones}.js` | 1 |
| **U4-fix3** | `web/admin/layout.js`, `layout.css` | 2 |
| **U5-fix2** | `web/admin/macros.js` | 3 |
| **T1-fix** | `test/e2e/*` | 3, 4; after V1-fix |

The first three can run at the same time.

### 1. A hidden menu-bar icon

**There is a real bug behind this.** Opening the app again opens the editor only for the terminal program. For the app bundle, macOS starts no second process; it sends a "reopen" event to the running one, and the code ignores it. Without a visible icon, the app bundle has no way back at all today.

**Detection: none.** `NSStatusItem.visible` stays true when macOS hides an item for lack of room. There is no documented way to detect this, and on macOS 26 the item's window belongs to Control Centre. The product must therefore work without knowing.

**a. Opening the app again opens the editor**

*`platform.go`:*
```go
// MenuReopen is given to Run's onMenu when the user opens the app again while
// it runs.
const MenuReopen = "reopen"
```
*`shell_darwin.m`:*
```objc
@interface DeckShellDelegate : NSObject <NSApplicationDelegate>
@end

@implementation DeckShellDelegate
// The user opened the app again. Without room, the menu bar item is hidden, and
// this is then the only way in.
- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)visible {
	deckShellClicked("reopen");
	return NO;
}
@end

static DeckShellDelegate *delegate; // the application does not keep it
```
In `deckShellSetup`: `delegate = [[DeckShellDelegate alloc] init]; NSApp.delegate = delegate;`. If the compiler objects to the constant string, cast it to `char *`.
*`menu.go`, `click`:* `case menuOpen, platform.MenuReopen: a.openEditor("")`.

**b. The icon itself**

`deckShellSetup` takes the product name (`brand.Name`) and also sets:
```objc
statusItem.autosaveName = @"main"; // keeps the place the user drags it to
statusItem.button.toolTip = name;
statusItem.button.accessibilityLabel = name;
```
Width and behaviour stay. A slightly narrower icon would not solve the problem.

**c. The menu's actions in the editor**

Two new admin routes, both needing the usual token, without a body, answering `{"status":"ok"}`:

| Route | Effect |
|---|---|
| `POST /admin/release` | `Broker.ReleaseAll()` |
| `POST /admin/quit` | writes the answer, then calls the new `Deps.Quit func()` |

`cmd/deck` sets `Quit` to the same function as the menu's Quit: keep it as a field of `app`. mockdeck answers both; its quit does nothing.

*`settings.js`,* below "Version", a field with the label "Menu bar":
- Text: "If you can't see the icon in the menu bar, there is no room for it. Open <name> again to get back here, or hold Command and drag the icon to the right to keep it visible."
- Button "Answer Claude at the computer". After success, its text is "Sent to the computer" for 1.5 s.
- Button "Quit <name>" (`data-danger`). The first click changes it to "Quit now?", the second quits. Then replace the whole page (`document.getElementById('app')`) with a `notice`: "<name> has quit. Open the app to start it again."
- `<name>` comes from `document.documentElement.dataset.name`.

*`phones.js`,* a second line after "Android phone is connected.": "To come back here later, use the menu bar icon or open <name> again."

The phone needs nothing: it already has "Answer at computer", and it works without the icon.

**Tests**
- `TestReopenCallsMenu` in `shell`: a small C function for tests makes a delegate and calls the method; `onMenu` gets `reopen`.
- `TestMenuAndEvents` in `cmd/deck`: `ClickMenu(platform.MenuReopen)` prints a new editor address.
- `TestQuitAndRelease` in `httpd`: 401 without a token; with one, the answer arrives and `Quit` is called once; a held approval is released.

**Hand check by the user:** `make app`, open the app, then open it again from Finder: the editor opens in the browser. In Settings, "Quit" ends it.

### 2. Layout editor (U4-fix3)

| Point | Ruling |
|---|---|
| a. Stale notice | **Change:** set `notice = ''; inUse = '';` as the first lines of `change` |
| b. Remove on a key that is a draft | **Change:** "Remove key" must remove it. See below |
| c. Drag given up after switching page | **Change:** call `dropDraft()` in the timer of `enterTab`, before `pageId = id` |
| d. Label and icon edits lost with a draft; a value typed and erased in one visit | Confirmed |
| e. Oldest undo step lost | **Change:** see below |
| f. Red list after removing a refused key | **Change:** see below |
| g. Many page names | **Change:** one row that scrolls sideways. See below |
| h. Dropping under the message on a sessions page | Confirmed: doing nothing is the safer result |
| i. Both adaptations of section 26 (`display: block` on `.l-say`; redo with an open draft renders) | Confirmed |

```js
  // b
  function removeKey(on, id) {
    if (draft?.key.id === id) dropDraft();
    if (on.keys.some((k) => k.id === id)) change(() => { on.keys = on.keys.filter((k) => k.id !== id); });
    if (selection?.id === id) selection = null;
    render();
  }

  // e: remember returns the step that fell out of a full history
  function remember() {
    past.push(snapshot());
    future = [];
    return past.length > MAX_UNDO ? past.shift() : null;
  }
  // in change: const lost = first ? remember() : null;
  // and right after Object.assign(config, past.pop()): if (lost) past.unshift(lost);

  // f, in markLamps, in place of "here"
    const owner = invalid && config.profiles.find((p) => p.id === invalid.id
      || p.pages.some((g) => g.id === invalid.id || g.keys.some((k) => k.id === invalid.id)));
    pick.toggleAttribute('data-bad', !!owner && (invalid.type === 'profile' || owner !== profile()));
```
```css
/* g: the page tabs stay on one row */
.layout .l-bar { max-width: 100%; }
.layout .l-bar:has(.l-tabs) { flex-wrap: nowrap; }
.layout .l-tabs {
  flex-wrap: nowrap; justify-content: safe center;
  min-width: 0; overflow-x: auto; scrollbar-width: thin;
}
.layout .l-tab { flex: none; max-width: 120px; }
```
For g, `renderBar` also scrolls the current tab into view (`scrollIntoView({ block: 'nearest', inline: 'nearest' })`), only when the current page has changed since the last call.

*Check under mockdeck:* each row of the table; with 10 pages with 40-character names at 960×620, the grid needs no scrolling, and "+" stays visible.

### 3. Macro editor (U5-fix2)

- **Emptied again after being saved: keep the code.** The item does not vanish silently: its row says "Not filled in" (or "Saved once it is filled in"), and Test refuses to run. Rule: an item added during this visit is held back whenever a required field is empty. Items that were there before are refused by the server and marked, as today. This replaces the sentence in section 23 item 3 about an item that was saved once.
- **Hold turned on by an empty command: change.** Only steps that are saved count:
```js
    .filter((m) => m.steps.some((s) => s.type === 'shell' && !heldStep(s)))
```
  in `scripted`. Hold then turns on when the script is filled in.
- **Failed-step lamp:** the server side gets an end-to-end test (item 4). The page side was checked with an answer of the same shape, which is enough.

*Check:* add an empty "Run command" to a macro whose key has no hold: the `PUT` still has `"hold": false`. Fill it in: the next one has `true`.

### 4. End-to-end tests (T1-fix)

Add the case; it is the reason for the bound, and the installed hook text takes part only here.
- `TestQuitWhileHeld`: with an approval held, send SIGINT. The hook ends with code 0 and empty output, and the agent exits with 0, both within 20 s.
- `TestQuitFromEditor`: `POST /admin/quit` answers 200 and the agent exits with 0 within 20 s.
- `TestMacroRun`, extended: a macro whose first step fails with "Keep going" ends `ok`, and `GET /admin/macro/run` has `"failed":[1]`.

**Accept for all:** `make check && make e2e && make app`.

---

## 28. Bring a session's own tab to the front

This section wins over sections 1–27. The facts marked "checked" were checked read-only, and no Apple Event was sent. The code has not been compiled. It follows the user's report that "Bring to front" brought iTerm forward but did not switch to the session's tab.

### 28.0 Corrections

| Earlier | Now |
|---|---|
| Section 2, item 7f: "Exact iTerm tab: needs an Automation permission prompt; deferred" | **Wrong.** iTerm2 has a documented link that reveals one session, and it needs no permission. The rule "no permission prompts" stays intact |

### 28.1 Mechanism

iTerm2 gives every session an ID, which programs started in it inherit as `ITERM_SESSION_ID`. Opening `iterm2:reveal?sessionid=<ID>` brings that session's window, tab and split pane to the front.

Checked:
- iTerm2's documentation describes the link and lists it as safe to trigger from other apps. Its changelog has it since 3.5.0; this Mac has 3.6.4.
- The 3.6.4 source accepts exactly this form (no slashes) and compares only the part after the first `:`. A moved tab is therefore still found, because `w0t1p0` is ignored.
- All four iTerm sessions here carry a valid ID, and an ordinary process of the same user can read it. No hooks are needed for this.

| | iTerm2 link | Apple Events by tty |
|---|---|---|
| Permission | none | a macOS prompt per app, asked again for another build |
| Info.plist | nothing | `NSAppleEventsUsageDescription` |
| `./bin/deck` from a terminal | same behaviour | macOS holds the terminal responsible, not our app |
| Finds split panes | yes | yes |

**Decision: the link. No Apple Events in the product.**

| Session runs in | "Bring to front" does |
|---|---|
| iTerm2 | the app, then its exact tab |
| iTerm2, inside tmux | the app only: the inherited ID can belong to another tab |
| Terminal.app, Ghostty, others | the app, as today. Terminal.app would need Apple Events |
| Cursor, VS Code | the window with the session's folder, as today |
| Background session | a new terminal attached to it, as today |

Cursor's Claude extension also has a link for one session, and its code brings an open tab forward. It acts on whichever window is focused, though, and starts a **new** conversation if the session isn't found there. Deferred until the user asks for it.

### 28.2 Code

**Task J1** (alone; may run beside everything in section 29). Files:
- `internal/platform/{platform,unsupported}.go`, `internal/platform/fake/fake.go`
- `internal/osx/apps/*`, `internal/native/native_darwin.go`
- `internal/actions/claude.go`, and the tests of these packages

*`platform.go`,* new method:
```go
  // ProcessEnv returns one environment variable of a running process of this
  // user. ok is false if the process, the variable or the right to read it is
  // missing.
  ProcessEnv(pid int, name string) (value string, ok bool)
```
- `Unsupported` returns `"", false`. The fake gets `SetEnv(pid int, name, value string)`.
- *`osx/apps`:* `func ProcessEnv(pid int, name string) (string, bool)`. In C, `sysctl` with `CTL_KERN, KERN_PROCARGS2, pid`: skip `argc`, the program path, the padding zeros and `argc` arguments, then look for `name=`. Return only that value (at most 1024 bytes). **Overwrite the buffer with zeros before `free`:** it holds the process's whole environment, which can contain secrets. Nothing from it is logged. Every read stays inside the returned length.

*`actions/claude.go`:*
```go
const itermID = "com.googlecode.iterm2"

// itermSession is iTerm2's session ID, such as w0t1p0:<UUID>.
var itermSession = regexp.MustCompile(`^w[0-9]{1,4}t[0-9]{1,4}p[0-9]{1,4}:[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)

// itermLink returns the link that shows the iTerm2 tab a process runs in, or "".
func itermLink(p platform.Platform, pid int) string {
	if _, inside := p.ProcessEnv(pid, "TMUX"); inside {
		return ""
	}
	id, ok := p.ProcessEnv(pid, "ITERM_SESSION_ID")
	if !ok || !itermSession.MatchString(id) {
		return ""
	}
	return "iterm2:reveal?sessionid=" + id
}
```
In `jump`, after `OpenApp` succeeded: if `app.ID == itermID` and the link is not empty, call `OpenURL(ctx, link)`. If that fails, log "iTerm2 tab not shown" without the link and still return success, since the app is in front.

**Safety:** the only outside value in the link is one that matched the expression above. No session name, prompt or path is ever part of it, and there is no script.

**Tests**
- `osx/apps`: `TestProcessEnv` starts a child with a known variable. It covers: found, missing, an empty value, a name that is only the start of another name, an argument that looks like `NAME=x`, a pid that has ended, and pid 1 (`false`).
- `actions`: `TestJumpITermTab` (order: open app, then the exact link); `TestJumpITermWithoutTab` (tmux, no ID, malformed IDs such as one with `&` or a line break: app only); `TestJumpLinkFails` (still success); `TestJumpOtherApps` (no link).

**Accept:** `go test -race ./internal/platform/... ./internal/osx/apps ./internal/native ./internal/actions && make check && make app`

**Hand check by the user:** open three Claude sessions in iTerm: two tabs in one window, and one in a second window. From the phone, tap each session and "Bring to front". The right tab comes forward every time, also after dragging a tab to another place, and with one window minimised. macOS shows no prompt.

---

## 29. Private connection

This section wins over sections 1–27. The planner read the documentation and Tailscale's current source, and checked this Mac read-only. Nothing was changed. It follows the user's request: "Make the connection private. Signed requests don't encrypt the HTTP page, commands or diffs. Offer a trusted HTTPS path, such as an opt-in private tailnet, before expanding beyond trusted Wi-Fi. Keep the editor Mac-only."

**Tailscale is not installed on this Mac** (no app, no command, no running process). See 29.8.

### 29.0 Corrections

| Earlier | Now |
|---|---|
| Rule 4: the admin port accepts the same `Host` names as the phone port | Admin accepts only `localhost` and `127.0.0.1` |
| Section 2, issue 4: `extraHosts` would serve HTTPS | Not used for it. The private name is kept separately and only the program sets it |
| Rules 4, 5, 6, 8, 12, 13 | extended in 29.5 |

### 29.1 What the user sees

On the **Phones** page, above "Show code", a block "Connection". Nothing is contacted until "Make it private…" is clicked.

| State | Text | Buttons |
|---|---|---|
| `wifi` (off) | "Wi-Fi: what the phone shows is sent unencrypted. Use this only on a network you trust." | Make it private… |
| `missing` | "This needs Tailscale on this Mac and on the phone, signed in to the same account. <name> doesn't install it. Get it from tailscale.com." | Check again |
| `stopped` | "Tailscale is installed but not connected. Open it and sign in." | Check again |
| `nohttps` | "Your tailnet doesn't issue HTTPS certificates yet. Turn on MagicDNS and HTTPS Certificates on the DNS page of Tailscale's admin console." | Check again |
| `busy` | "Tailscale already uses port 47802 for something else." | Check again |
| `ready` | the plan below | Make private, Cancel |
| `on` | "Private: phones connect encrypted, through your tailnet. The Wi-Fi port is closed." and the address | Go back to Wi-Fi |
| `broken` | "Private, but not reachable: Tailscale is off, or its rule is missing. Phones can't connect. The Wi-Fi port stays closed." | Repair, Go back to Wi-Fi |

**The plan (`ready`):**
> - Tailscale will offer `https://<mac>.<tailnet>.ts.net:47802` inside your tailnet and pass it to <name> on this Mac.
> - It runs: `tailscale serve --bg --https=47802 http://127.0.0.1:47800`
> - The Wi-Fi port closes. Paired phones are removed and must be paired again, with Tailscale turned on.
> - The name `<mac>.<tailnet>.ts.net` will appear in public certificate logs. Rename the Mac in Tailscale first if it says too much.
> - Others in your tailnet can open the page, but can't use it without pairing.

- "Go back to Wi-Fi" changes to "Go back? Phones must be paired again." and acts on the second click.
- The two notes about macOS and trusted Wi-Fi show only in state `wifi`.
- Pairing does not change: "Show code" draws a QR with the private address. The phone needs Tailscale installed, signed in and on. The first visit can take up to a minute while the certificate is made.
- On the phone, the profile sheet ends with a line: "Private connection: encrypted" or "Wi-Fi connection: not encrypted".

### 29.2 Mechanism

New package `internal/tailnet`, standard library only. It runs the user's own command-line tool, at the first of:
1. the flag `-tailscale <path>`
2. `tailscale` on the resolved PATH
3. `/usr/local/bin/tailscale`, `/opt/homebrew/bin/tailscale`
4. `/Applications/Tailscale.app/Contents/MacOS/Tailscale`

It runs with `TAILSCALE_BE_CLI=1`, empty stdin and a 20 s limit. With `-fake`, only the flag counts.

| Purpose | Command | Used from it |
|---|---|---|
| State and name | `status --json --peers=false` | `BackendState == "Running"`; `Self.DNSName` without the final dot; HTTPS if `CertDomains` is not empty |
| Current rules | `serve status --json` | `TCP`, `Web`, `AllowFunnel` |
| On | `serve --bg --https=47802 http://127.0.0.1:<phone port>` | then the rules are read again and must be exactly ours |
| Off | `serve --https=47802 off` | only if the rule is exactly ours |

- **Never used:** `serve reset`, `funnel`, `up`, `set`, `cert`.
- **Port 47802 on purpose:** Funnel, Tailscale's public sharing, can only use 443, 8443 and 10000. This port therefore cannot be made public by mistake.
- **"Ours"** means: `TCP["47802"].HTTPS`; `Web["<name>:47802"]` has the single handler `/` with `Proxy` `http://127.0.0.1:<phone port>`; and no `AllowFunnel` for it. Nothing on 47802 → `none`. Anything else → `other`, which is never touched.
- **HTTPS is not enabled by us.** `serve` can start an interactive step for that, so `CertDomains` is checked first and `nohttps` is shown.
- **Certificates:** Tailscale obtains and renews them and ends the encryption on this Mac. The Mac's name and the tailnet's name are published in certificate logs. Page contents are not.
- The rule survives restarts of the Mac and stays when our program is not running. That is why "Go back to Wi-Fi" removes it, and why it should be used before deleting the app.
- The name, the command's output and tailnet details are never logged.

```go
package tailnet

const Port = 47802
type Info struct { Running, HTTPS bool; Name string }
type Rule int
const ( RuleNone Rule = iota; RuleOurs; RuleOther )

func Find(path string) string                   // "" if there is none
func New(bin, path string) *CLI
func (c *CLI) Info(ctx context.Context) (Info, error)
func (c *CLI) Rule(ctx context.Context, name string, phonePort int) (Rule, error)
func (c *CLI) Reaches(ctx context.Context, port int) (bool, error) // any Proxy or TCPForward to this local port
func (c *CLI) On(ctx context.Context, phonePort int) error
func (c *CLI) Off(ctx context.Context) error
func Command(phonePort int) string              // the text shown in the plan
```
A name must be a valid host name ending in `.ts.net`. Unknown JSON fields are ignored; a missing one counts as "not running" or "no HTTPS".

### 29.3 The editor stays on this Mac

Testable as rule 17 in 29.5. How a mistake is caught:
1. The program only ever passes the phone port to Tailscale; the admin port is not a parameter anywhere in `tailnet`, apart from `Reaches`.
2. The admin server refuses every request that came through a proxy, even if the user points Tailscale at port 47801 by hand. Its web proxy always adds `X-Forwarded-Host`, and the `Host` name is refused as well.
3. A raw TCP rule adds no header, so it cannot be recognised that way. `Reaches(adminPort)` finds it, and the Phones page shows in `--bad`: "A Tailscale rule points at the editor's port. Remove it: the editor is meant for this Mac only." The sign-in token still protects the editor in that case.

### 29.4 The plain Wi-Fi port

- **Private on = phone port on `127.0.0.1` only.** Pairing over plain HTTP is then impossible.
- **No silent fallback.** If Tailscale is off, phones cannot connect; the port never reopens to Wi-Fi by itself. Only "Go back to Wi-Fi" does that.
- **Switching removes all paired phones,** in both directions. Their browser storage belongs to the old address, so they could not connect anyway. Keys made over an unencrypted page should also not live on.
- The choice is stored in `<data>/private.json` (`{"version":1,"on":true,"name":"…"}`, 0600), not in `config.json`, so a save from the editor can never change it.
- `-lan=off` still allows the private connection; it needs no network port.

**Turning on:** state must be `ready` → run On → rule must be ours → store → bind the phone port to loopback → set the name → delete all devices and kick their streams. If a step before "store" fails, run Off if the rule is ours, and change nothing else.
**Turning off:** store → clear the name → delete devices and kick → run Off if ours. The network port opens only at the next "Show code". If Off fails, the page says: "Tailscale still has the rule. To remove it, run: tailscale serve --https=47802 off". The leftover rule leads nowhere, because its `Host` name is refused.
**Repair:** run On again. If the name changed, treat it like turning on, phones included.

### 29.5 Security rules

"Private" means the private connection is on; "the name" is the stored name with port 47802.

| Rule | Change |
|---|---|
| 4 | **Phone port, private:** `Host` must be the name **and** `X-Forwarded-Proto` must be `https`; or `localhost`/`127.0.0.1` with the local port and no `X-Forwarded-*` header. IP addresses, `.local` and `extraHosts` get 403. **Private off:** as before; the name gets 403. **Admin port, always:** only `localhost` and `127.0.0.1` with its port |
| 5 | Under the name, the own origin is `https://<name>:47802`; `http://` with the same host is refused |
| 6 | Private: both ends of the connection must be loopback, checked **per request**, so a Wi-Fi connection opened before the switch is useless too |
| 8 | Behind the proxy every request comes from `127.0.0.1`. For the failure limit only, private requests under the name are counted by the last valid address in `X-Forwarded-For` |
| 13 | Private: `connect-src 'self'` only |
| **17** new | The admin port answers 403 to any request with `Forwarded`, `X-Forwarded-For`, `X-Forwarded-Host`, `X-Forwarded-Proto`, or any header starting with `Tailscale-`, and to any connection whose two ends are not loopback. This includes pages, hooks and `/admin/open` |
| **18** new | Private: the phone port listens on loopback only, after start, after "Show code" and after a wake |
| **19** new | A request with `Tailscale-Funnel-Request` gets 403 on both ports |
| **20** new | Identity headers from Tailscale (`Tailscale-User-*`) are never used, passed on or logged. Access still needs the device signature of rule 2 |
| **21** new | Private and Tailscale unavailable: no request from the network is answered, and "Show code" fails with "The private connection isn't available" |
| **22** new | Switching in either direction leaves no paired device, and every old key gets 401 |

- **`.local` hop:** while private, `/ping` returns `"local":""`, so the pairing page never tries it. No page loads anything over HTTP, so there is no mixed content.
- **Cookies** stay unused.
- **Now protected:** reading and changing the traffic between phone and Mac, including the page itself.
- **Still not protected:** a stolen unlocked phone (remove it on the Phones page), and malware running as the user.

### 29.6 What HTTPS brings in this round

| Feature | Now |
|---|---|
| Real wake lock | Yes, with no new code: `awake.js` already prefers it, and the video is then not loaded |
| Use away from home | Yes, wherever both devices reach the tailnet |
| Installable page, service worker | Deferred |
| **Alerts on a locked phone** | **Deferred, and the best next step.** It needs a service worker, push encryption (possible with Go's standard library), and delivery through Google's or Apple's servers, which is its own decision for the user |

**Phone page size:** both limits stay. This needs about 500 bytes of source; about 1.2 KB is left. The push round will need more, and the limits are ruled on then.

### 29.7 Interfaces, tasks and tests

*`internal/model/private.go`:*
```go
type PrivateView struct {
	On      bool   `json:"on"`
	State   string `json:"state"`   // ready | missing | stopped | nohttps | busy | on | broken
	Address string `json:"address"` // https://name:47802, or ""
	Command string `json:"command"` // what turning on runs
	Exposed bool   `json:"exposed"` // a Tailscale rule points at the editor
	Message string `json:"message,omitempty"`
}
type PrivateRequest struct { On bool `json:"on"` }
```
*`httpd.Deps`:*
```go
	Private Private

type Private interface {
	Host() string                                   // "name:47802" while on, else ""
	View(ctx context.Context) model.PrivateView
	Set(ctx context.Context, on bool) (model.PrivateView, error)
}
```
Admin routes, with the usual token: `GET /admin/private` → `PrivateView`; `POST /admin/private` `PrivateRequest` → `PrivateView`. State `wifi` exists only on the page: off, and not asked yet. `GET` is sent when the page opens **only if** `GET /admin/system` says `"private":true` (new field in `SystemInfo`), else on the click.
*`store`:* `Private() (on bool, name string)`, `SetPrivate(on bool, name string) error`, `DeleteAllDevices() error`.

| Task | Owns | Depends on |
|---|---|---|
| **P1** Tailscale command | `internal/tailnet/*` | nothing |
| **P2** Program and rules | `internal/model/{private,admin}.go`, `internal/store/*`, `internal/httpd/*`, `cmd/deck/*` (new `private.go`; flag `-tailscale`; `phonePort`) | P1 for the final wiring; start with an interface and a fake |
| **P3** Pages | `web/admin/{phones.js,admin.css}`, `web/phone/{pair,panels}.js`, `cmd/mockdeck/*` (flag `-private <state>`, default `missing`; POST switches between `ready` and `on`) | the model types above |
| **P4** End-to-end | `test/e2e/*` | P1, P2 |

J1 (section 28), P1, P2 and P3 can run at the same time. P4 comes last.

*P3, phone texts:*
- `pair.js`: export `const SECURE = location.protocol === 'https:'`. The network error ends with "Check that Tailscale is on, on both." when secure, else as today. `mountHelp` does the same.
- `mountProfiles`: the last line of 29.1.

*Tests*
- **P1**, with a stand-in script in a temporary folder that keeps its rules in a file: each state; malformed and partial JSON; `RuleOther` for another target, two handlers, or Funnel; Off never called for a rule that isn't ours; no command outside the table in 29.2; a limit hit; no output in errors.
- **P2:** one test per changed or new rule (`TestRule04`, `05`, `06`, `08`, `13` extended; `TestRule17` to `TestRule22`); `TestPrivateOnFailsClean` (each step failing); `TestPrivateSurvivesRestart`; `TestPrivateNoFallback`; `TestConfigSaveKeepsPrivate`.
- **P4:** the stand-in command, plus a small HTTPS proxy in the test that does what Tailscale's does: keeps `Host`, and sets `X-Forwarded-Host`, `-Proto`, `-For` and the identity headers. `TestPrivatePairAndPress` (turn on, pair, stream, press, approve through it); `TestPrivateClosesWifi`; `TestEditorNotThroughProxy` (the same proxy pointed at the admin port: 403 for page, API and hook); `TestBackToWifi`.

**No agent runs a real `tailscale` command,** not even `status`. Its output names the user's devices.

**Accept:** `make check && make e2e && make app`, and the Phones page in Chrome in all states of 29.1.

**Hand check by the user** (needs 29.8 settled first):
1. Install Tailscale on the Mac and the Android phone, and sign in to the same account.
2. Phones page → "Make it private…". Follow what it asks, read the plan, then "Make private".
3. "Show code", scan. Chrome shows a lock and the deck works; the profile sheet says "Private connection: encrypted".
4. Turn Wi-Fi off on the phone, keep Tailscale on: the deck still works over mobile data.
5. On the Wi-Fi, open `http://<Mac's IP>:47800` on the phone: it must not load.
6. On the phone, open `https://<name>:47801`: it must not load.
7. Turn Tailscale off on the phone: "Can't reach …". Turn it on: it returns.
8. Leave the deck open for 10 minutes: the screen stays on.
9. "Go back to Wi-Fi": the old phone entry is gone, and `tailscale serve status` no longer lists port 47802.

### 29.8 Note for the user

The private connection needs Tailscale on the Mac and on the phone. It is not installed on this Mac, and the product does not install it. On a company Mac, Tailscale is a VPN that would let the phone reach a program that can run commands on the Mac from anywhere; that is a bigger step than home Wi-Fi and could conflict with a company VPN, so IT should be asked before installing it. The Mac's name would appear in public certificate logs, so a neutral name should be chosen in Tailscale first. Until then the product is for home Wi-Fi only. Section 28 does not depend on any of this.

### 29.9 Not verified

- Any real run of Tailscale: its current source and documentation were read, not the version the user would install.
- How the App Store version of the command behaves when started by the program.
- Streaming through its proxy for hours; the 15 s heartbeat should keep it open.
- Whether the company's MDM, Falcon or web filter blocks it.

---

## 30. Follow-ups 17

This section wins over sections 1–29. The planner read the committed code and Tailscale's current source; nothing below has been compiled or run.

| Task | Files | Items | When |
|---|---|---|---|
| **P5** | `internal/tailnet/*`, `internal/store/*`, `internal/model/private.go`, `internal/httpd/{server,admin}.go` and tests, `cmd/deck/{private,run}.go` and tests | 1–4, 7 | now |
| **P6** | `web/admin/phones.js`, `cmd/mockdeck/*` | 1, 5 | now, beside P5 |
| **U4-fix4** | `web/admin/layout.{js,css}` | 8–11 | now |
| **P4** | `test/e2e/*` | 1 | finish its private tests after P5: a switch now answers before it is done |

### 1. Time: a switch runs in the background

`POST /admin/private` starts the change and answers at once. The page asks again until it is done. No request waits for a long chain of commands.

| Limit | Value |
|---|---|
| One Tailscale command | 10 s (was 20 s) |
| A whole change | 60 s |
| Cleaning up after a failed change | 20 s, counted separately |
| One look (`GET /admin/private`, "Show code") | 12 s in total, below the page's 15 s |

*`httpd.Private`:*
```go
type Private interface {
	Host() string                              // as today
	Known() bool                               // on, being changed, or a rule may be left
	View(ctx context.Context) model.PrivateView
	Set(on bool) model.PrivateView             // starts the change and returns state "working"
}
```
- `PrivateView.State` gets the value `working`. Then `on` is the present state, and `address` and `message` are empty.
- *`privateConn`:* a second, short-lived lock guards `job` (`""`, `"on"`, `"off"`) and `message`. `Set` with a job under way starts nothing and returns `working`. Otherwise it clears `message`, sets `job`, and runs the change in `workers.Go` with a context derived from the program's, limited to 60 s. The result goes into `message`.
- `View` during a job returns `working` at once, without waiting for `mu`. Otherwise it returns `message` with every view until the next change.
- "Show code" during a job: 422, "The connection is being changed. Try again in a moment."
- `SystemInfo.Private` becomes `Known()`, so a page opened during a change finds it.
- When the program quits, the running command is cut off. Item 2 makes sure the rule is not forgotten.

*`phones.js`:* on `working`, show "Switching the connection. This can take a minute." without buttons, disable "Show code", and ask `GET /admin/private` again after 1 s until the state is another one. Stop when the page is left.

### 2 and 3. Remember the rule we set

Both cases, and a quit in the middle, come from not knowing which rule is ours. `private.json` gets one more field, written **before** `On` runs and removed only once the rule is known to be gone:
```json
{"version":1,"on":true,"name":"…","rule":{"name":"…","port":47800}}
```
```go
type PrivateRule struct { Name string `json:"name"`; Port int `json:"port"` }
func (s *Store) PrivateRule() (PrivateRule, bool)
func (s *Store) SetPrivateRule(r *PrivateRule) error   // nil removes it
```
One function does all cleaning up:
```go
// cleanup removes the rule we recorded, if it is still there, and reports
// whether it is gone. It has its own time limit.
func (p *privateConn) cleanup(ctx context.Context, ts tailscaleCLI) bool
```
1. Nothing recorded → true.
2. No command, or `Info` or `Rule(recorded name, recorded port)` fails → false, and the record stays.
3. The Mac has another name now → remove the record, true (see item 7).
4. `RuleOurs` → `Off`; if that fails, false. `RuleNone` or `RuleOther` → true. On true, remove the record.

- `turnOn`: record the rule first; if it can't be recorded, stop with "Something went wrong". Every failure after that calls `cleanup`.
- `repair`: if the recorded name or port differs from the present one, call `cleanup` first, then record the new rule and run `On`. This covers a changed port.
- `turnOff`: `cleanup` replaces its own code for the rule. With a damaged `private.json` there is no record, so it answers with the "still has the rule" message, as today.
- **While off with a rule recorded,** every view has the message `msgRuleLeft`. `Set(false)` then only runs `cleanup`. The page shows the message with a button "Try again" for this.

### 4. Device file not writable: change the order

Old keys must not come back after a restart. So the phones are removed **on disk first**, and the switch happens only if that worked.
- `DeleteAllDevices` writes first and changes memory only after success.
- `turnOn` and `turnOff`: remove the phones and kick their streams, then `SetPrivate`, then the rest. If removing fails: stop with "Something went wrong", stay in the present state (when turning on: `cleanup`), and phones keep working as before.
- A renamed Mac in `repair` follows the same order.

### 5. After switching: change (P6)

- After "Go back to Wi-Fi" succeeded and no message is left, set `view = null`, so the page shows `wifi` with its notes.
- When a switch starts, take back any code on screen:
```js
  function resetCode() {
    asked++;
    stop();
    offer = null;
    code.hidden = true;
    paired.hidden = true;
    codeError.textContent = '';
    again.textContent = 'Show code';
    again.setAttribute('data-main', '');
  }
```
- mockdeck: a `POST` answers `working` for 2 s, then the new state. The flag `-private` also takes `working` and `left` (off, with the rule message).

### 6. Readings

All confirmed. A stopped or slow Tailscale never opens the Wi-Fi port, and that is the point of rules 18 and 21.

### 7. The command package

- `Off` only after `Rule` or `On`: confirmed. Upper-case names, foreground and service rules: confirmed.
- **After a rename: change.** In the current source, `serve … off` looks the rule up under the Mac's **present** name, so it cannot remove one under the old name. It is harmless: the old name no longer leads here, and our server refuses it. So the program must neither need `Off` there nor report the port as taken.
  - In `rule()`, ignore an entry on the port under **another** name if it has only the handler `/` with exactly our target, and no Funnel. If nothing else uses the port, the answer is `RuleNone`; if our own entry is there too, `RuleOurs`.
  - Everything else stays `RuleOther`, also a `TCP` entry without any web entry.
  - Repair then runs `On` directly. Test cases "another name" → `RuleNone` and "a second name" → `RuleOurs`; both with Funnel, a second handler or another target → `RuleOther`.

**iTerm (J1):** a value longer than 1,024 bytes is cut and not reported as missing; the fake does not record `ProcessEnv` calls. Both confirmed.

### 8–11. Layout editor (U4-fix4)

**8. Change.** Don't scroll the tabs while something is dragged. In `renderBar` the condition becomes `if (current !== inView && !drag)`. `endDrag` is followed by `render`, which then brings the tab into view.

**9. Change.** `.layout .l-main { gap: var(--s3); }` instead of `var(--s4)`. That frees 12 px.

**10. Change.** In `movePage`, set `inView = null` before `render()`.

**11. Change.** Keep the lost step for the whole visit to the field:
```js
  let lost = null; // the step that fell out when the present edit began
```
In `change`: `if (first) lost = remember();` in place of the local constant, and on the way back `if (lost) past.unshift(lost); lost = null;`.

### Tests

*P5*
- `TestSetAnswersAtOnce`: with a command that takes 5 s, `Set` returns within 1 s with `working`; `View` and a second `Set` return `working` too.
- `TestChangeLimit`: commands that never end. The change ends after its limit, the message is set, and the rule stays recorded. The limits are variables, so the test can shorten them.
- `TestRuleRemembered`: the program ends right after `On`; after a restart `Known()` is true, the view has the message, and `Set(false)` removes the rule.
- `TestPortChanged`: turn on, restart with another port, repair: one rule, for the new port. The same with turning off: no rule left.
- `TestFailedOnUnreadableRules`: the message is there and the rule is recorded.
- `TestDevicesNotWritable`, in both directions: the mode, the phones and their keys are as before, also after a restart.
- `TestRenamedMac`: repair without `Off`; afterwards the new name works and the phones are gone.
- `TestShowCodeDuringChange`.
- All 22 rule tests still pass.

*P4:* a helper `setPrivate(on)` posts, then asks until the state is not `working`, at most 60 s. Add `TestQuitDuringSwitch`: SIGINT while `On` runs; the agent ends with 0, and after a restart turning off removes the rule.

*P6 and U4-fix4,* in Chrome under mockdeck: all states including `working` and `left`; leaving the page during `working` and coming back; a code on screen disappears when switching. For the layout: a key held over the last visible tab for 5 s changes the page once; at 960×620 with scroll bars always shown, the grid does not scroll; "Move right" six times keeps the tab in view.

**Accept:** `make check && make e2e && make app`.

---

## 31. Follow-ups 18

This section wins over sections 1–30. The changes below have not been run.

Two small tasks, which can run at the same time:

| Task | Files | Items |
|---|---|---|
| **P7** | `internal/model/{private,admin}.go`, `cmd/deck/private.go` and tests, `cmd/mockdeck/*`, `web/admin/phones.js` | 9, 10, 11 |
| **U4-fix5** | `web/admin/layout.js` | 13, 14 |

### Program side

1. **Confirmed.** `removeLatecomers` (a second removal of phones after the switch, for a pairing that landed in between) is right; keep it and its test.
2. **Keep it.** `turnOff` with no rule recorded answers the "still has the rule" message without running anything. No connection from before the record exists anywhere, and the message names the command that removes the rule.
3. **Confirmed.** Signed out is not a rename.
4. **Confirmed.** The old record must not be lost.
5. **Confirmed,** the lock included.
6. **Confirmed.** A leftover rule leads nowhere, so Wi-Fi pairing may go on.
7. **Confirmed.** Losing the pairings is the safe side of such a failure.
8. **Confirmed.**
9. **Change the comment** on `SystemInfo.Private` to `// the private connection is on, being changed, or a rule may be left`.

### Pages

10. **Change: add a field,** so the page doesn't compare texts. In `PrivateView`:
```go
	Left bool `json:"left"` // off, but the rule we set may still be there
```
   - True when the connection is off and a rule is recorded; false while `working`.
   - "Try again" shows for `view.left`. Remove `RULE_LEFT` from `phones.js`.
   - With a damaged `private.json` nothing is recorded, so only the message with the command shows. "Try again" could do nothing there.
   - The mock sets it for `left`.

11. **Change: a leftover shows on the Wi-Fi view, not on the plan.** The plan should appear only after "Make it private…".
   - The page may hold a view with `state: 'wifi'`. It shows like `null` (Wi-Fi text, notes, "Make it private…"), plus the message and, for `left`, "Try again".
   - Use it in three places, as `{ ...next, state: 'wifi' }`:
     - in `open()`, when the answer is off and not `working`
     - after a change that ends off and has `left` or a message
     - for "Cancel", when `view.left`; otherwise `null` as today
   - A turn-on that ends off **without** a message keeps its state (`missing`, `stopped` and so on), since that says what is needed.
   - The notes are hidden by state: shown for `null` and `wifi`.

12. **Confirmed.** The mock is good enough for these.

### Layout editor

13. **Change.** In the draft branch of `change`, `remember();` becomes `lost = remember();`. The erase that follows then puts the step back, as in the other branch.
14. **Chrome's own scrolling: confirmed.** A page opens only after 600 ms of rest, and it is then the tab under the pointer. **Change for the end of a drag:** set `inView = null;` in `endDrag`, so the following `render` always brings the current tab into view.

### End-to-end

**Enough.** Opening a real network port in an automated run would raise the firewall dialog on the user's Mac, and the check with the fake listener covers the logic. The user's hand check stays as written in 29.7, steps 5 and 9. Add one to step 9: after "Go back to Wi-Fi" and "Show code", `http://<Mac's IP>:47800` loads again.

### Tests

*P7*
- `TestPrivateLeft`: true after a turn-off whose rule could not be removed, also after a restart; false while `working`, while on, after a successful "Try again", and with a damaged file.
- In Chrome under mockdeck with `-private left`: the page opens with the Wi-Fi text, the notes, the message and "Try again". "Make it private…" shows the plan; "Cancel" returns to the same view with the message. "Try again" clears it.
- With `-private stopped`: "Make it private…" shows the Tailscale text as before.

*U4-fix5,* in Chrome under mockdeck with 50 undo steps:
- Erase, type and erase an address in one visit, then leave: 50 steps remain. The same after placing "Open address", filling and erasing it in one visit.
- Drag a key along a scrolled tab row and give up: the current tab is in view afterwards.

**Accept:** `make check && make e2e`.
---

## 32. Own certificate mode

Design only. I changed no project file, made no key or certificate, and touched no trust setting. "Checked" means I read it in the named source today. Chrome, Android and Apple source is the current main branch, so a given phone may differ. Nothing was tried on a real phone.

### 32.0 Decisions in short

| # | Decision | Reason |
|---|---|---|
| 1 | The Mac makes an authority, signs **one** server certificate with it, and drops the authority's private key. It is never written, logged or sent | Afterwards nobody, not even this Mac, can make another certificate the phone would trust |
| 2 | The certificate covers `<mac>.local` and all 254 addresses of the current `/24` network | A new address from the router needs no new certificate |
| 3 | No automatic re-issue. Another network, or the end of validity, means setting up again | Re-issue would need the authority key to be kept |
| 4 | Three ports, one job each: **47800** plain HTTP (Wi-Fi and Tailscale, as today), **47803** TLS only, **47804** setup page, open only during a setup | No port ever speaks both |
| 5 | Wi-Fi keeps working during setup. The switch is a separate click, possible only after a device has accepted the certificate | A failed setup costs nothing |
| 6 | The user compares the fingerprint in Android's own settings screen with the editor | The first download is unencrypted, and a changed page could lie about anything it shows |
| 7 | Own certificate and Tailscale can only be started from Wi-Fi | Only one kind is ever active |
| 8 | No HSTS, no redirects, no HTTP/2 | See 32.4 |

**Correction to earlier thinking:** name constraints do not protect an Android phone. Chrome adds user-installed authorities as plain trust anchors, and for those its verifier uses only the name and public key. It ignores constraints and even the expiry date. Dropping the key is therefore the real protection.

**Core principles**

| Principle | How it is met |
|---|---|
| Lightweight | No background work. One small file. Two extra ports: one open only in this mode, one only during a setup |
| Few dependencies | `crypto/x509`, `crypto/tls`, `crypto/ecdsa`. No module, no cgo, no command, nothing installed on the Mac |
| Best UX | Existing tokens and Phones-page patterns, one setup page, exact texts below, live progress in the editor |
| Security | Rules 23–32, one test each. Every change starts with a click after its effects are shown. No fallback |
| Build process | Tasks C0–C6 with exclusive files. No decision left open |

### 32.1 Certificates

New package `internal/cert`, no file access:

```go
type Made struct {
	Tag       string // four characters, such as "K7QF"
	Host      string // "macbook.local" or ""
	Network   netip.Prefix // always /24
	Ends      time.Time
	Authority []byte // DER, public
	Server    []byte // DER, public
	Key       []byte // PKCS#8 DER of the server key
}
func Make(host string, addr netip.Addr, now time.Time) (Made, error)
func (m Made) Check(now time.Time) error       // parses, key fits, Server verifies against Authority; not expiry
func (m Made) TLS() (tls.Certificate, error)
func (m Made) Covers(host string) bool         // name without case, or an address in the certificate
func Fingerprint(der []byte) string            // SHA-256, upper case, "AB:CD:..."
```

`Make` keeps the authority key in one local variable and returns no trace of it. Go cannot promise to wipe memory; say so in the package comment.

| Field | Authority | Server |
|---|---|---|
| Key, signature | ECDSA P-256, SHA-256 | same, a separate key |
| Subject | O = `brand.Name`, CN = `<Tag> <host without .local>` | O = `brand.Name`, **no CN** |
| Serial | nil (Go makes a random one) | same |
| NotBefore / NotAfter | now − 24 h / now + 800 days | same |
| Basic constraints | CA, `MaxPathLenZero` | not a CA |
| Key usage | `CertSign` | `DigitalSignature` |
| Extended key usage | none | `ServerAuth` |
| Names | none | DNS: Host, if any. IP: `.1` to `.254` of the network |
| Name constraints, critical | DNS: Host, or `deck.invalid` without one. IP: the `/24` | none |

- `Tag`: four random characters from `ABCDEFGHJKLMNPQRSTUVWXYZ23456789`. It tells certificates apart in Android's list and in file names.
- 801 days in total is below Apple's limit of 825 (checked, support.apple.com/103769).
- The constraints stay for iPhone. Apple's published trust code processes DNS and IP constraints from the root downwards (checked, `trust/trustd/SecPolicyServer.c`, `nameconstraints.c`; not tried on a phone).
- `TLS()` sends only the server certificate; the phone has the authority.

**Storage:** `certificate.json` in the data folder, 0600, atomic, no `.bak`: `{"version":1,"tag","host","network","ends","authority","server","key"}`, bytes as base64. **The file's existence means the mode is on.** A certificate still being set up lives only in memory.

- **No keychain:** it would need cgo, may prompt after each new build because the app has no signing identity, and does not stop malware running as the user.
- **A stolen server key** lets someone pose as this Mac to these phones, on the names above only. It does not open recorded traffic, because TLS 1.3 uses fresh keys. Backups of the data folder contain it.

*Rejected:* clicking through a self-signed warning (teaches a bad habit); one certificate as both authority and server (the signing key would stay live); keeping the authority key (permanent danger to the phone); a public authority (needs a domain and a third party).

### 32.2 Names and addresses

| Event | Result |
|---|---|
| New address in the same `/24` | Nothing on the Mac changes. A phone paired by address scans a new code, as today. One paired by name carries on |
| Another network | State `moved`. The HTTPS port stays open and nothing falls back. Coming home ends the state |
| Mac renamed | Address codes still work. The old name is no longer offered |
| `.local` | Kept as today: used only if it answers twice, now over HTTPS |

The network is the `/24` around the first address of `httpd.Addrs()`. With `-lan=off` it is the one around `127.0.0.1`, which is also what the tests use.

### 32.3 Getting it onto the phone

**What was checked**

| Claim | Status |
|---|---|
| Chrome on Android loads user-installed authorities, and reloads them when the list changes | Checked: Chromium `trust_store_android.cc`, `X509Util.java` |
| Chrome ignores constraints and expiry on them | Checked: same file, plus BoringSSL `trust_store_in_memory.cc`, `verify_certificate_chain.cc` |
| Chrome accepts a plain address if it is in the certificate | Checked: `x509_certificate.cc`, `VerifyHostname` |
| A `.crt` over HTTP gives "File can't be downloaded securely" with **Keep** / **Discard** | Checked: `insecure_download_blocking.cc`, `android_chrome_strings.grd` |
| Chrome's new HTTPS-by-default asks only for public sites, so private addresses still open | Checked: Google security blog, October 2025. Applies to today's Wi-Fi mode too |
| Tapping the file does not install it: "Install CA certificates in Settings" | Checked: Android CertInstaller strings |
| Settings asks for the screen lock, warns "Your data won't be private", button "Install anyway" | Checked: Android Settings and CertInstaller source |
| "Network may be monitored" | Checked: Android Settings strings |
| From Android 15, also a notification after installing and after each restart | Checked: AdGuard help page only |
| Trusted credentials > User shows the SHA-256 fingerprint as `AB:CD:…` and has "Uninstall" | Checked: Android source |
| The list shows the organisation first, then the common name | Checked: same |
| Menu names on Samsung and others | Not checked; they differ. Hence "search for" in the texts |
| iPhone: "Profile Downloaded" in Settings, Install, within 8 minutes. Stolen Device Protection may block it away from familiar places | Checked: support.apple.com/102400 |
| iPhone: also General > About > Certificate Trust Settings, turn it on | Checked: support.apple.com/102390 |
| Safari's prompt for a `.crt`, where iPhone shows the fingerprint, wake lock in this mode | Not checked |

**During setup, someone on the same Wi-Fi could** replace the setup page or certificate with their own. If the user installs that one, they could read much of the phone's browser traffic. The comparison in step 3 is the only defence, so the page never shows a fingerprint itself. Someone who only listens learns nothing useful: the certificate is public.

**Setup page**, `web/setup/{index.html,setup.css,setup.js}`. It uses `tokens.css`, static HTML with one list per system, and shows the list that fits. Desktop browsers see the Android list. `%NAME%` is filled in by the server; `<file>` and `<tag>` by the script.

- **Title:** "Let this phone trust your Mac"
- **Intro:** "%NAME% made a certificate so that this phone can talk to your Mac encrypted. You do this once."

*Android*
1. **Download the certificate.** Button "Download certificate". "Chrome says the file can't be downloaded securely. Choose Keep. You check the file in step 3."
2. **Install it.** "Open Settings and search for "CA certificate". Tap it, then Install anyway. Enter your screen lock and choose `<file>`." Below, dim: "Android shows this warning for every certificate you add yourself."
3. **Check it.** "In Settings, search for "Trusted credentials". Open User and tap %NAME% `<tag>`. Compare the SHA-256 fingerprint with the one on your Mac's screen. If they differ, tap Uninstall."

*iPhone*
1. **Download the certificate.** Same button. "If Safari asks, choose Allow."
2. **Install it.** "Open Settings, tap Profile Downloaded, then Install."
3. **Trust it.** "In Settings, open General, About, Certificate Trust Settings, and turn on %NAME% `<tag>`."
4. **Check it.** "Open the certificate's details in Settings and compare the SHA-256 fingerprint with the one on your Mac's screen."

*Last line, `role="status"`:* "Waiting for the certificate" → "This phone trusts the certificate. Continue on your Mac." → or "This setup has ended. Start it again on your Mac."

While visible, the script fetches the `check` address every 2 s with a 4 s limit. Success gives the second text and stops. If `/about` answers 404, it shows the third.

### 32.4 Serving

**47803, HTTPS**
- `http.Server` with `ServeTLS`, `MinVersion: tls.VersionTLS13`, HTTP/1 only through `http.Protocols`. One stream plus short requests gains nothing from HTTP/2, and streams then behave exactly as tested today.
- `ErrorLog` discards. Otherwise every refused handshake would write a phone's address to the log.
- The same phone handler as port 47800. A new `http.Server` is made each time the port opens; closing it ends all its connections.
- Opened on all addresses, or on `127.0.0.1` with `-lan=off`. At start only if a phone is paired, else by "Show code" or a setup, as today.

**47804, setup, plain HTTP**
- Open for 15 minutes from the click, or until switched, cancelled or done. The end time is also checked per request by wall clock, because timers pause in sleep.
- Serves only `GET`/`HEAD`: `/`, `/s/shared/*`, `/s/setup/*`, `/about`, and `/<brand.ID>-<tag>.crt` (DER, `application/x-x509-ca-cert`, no `Content-Disposition`). Anything else is 404.

**47800** is closed while the mode is on.

- **No HSTS:** it applies to a host name on all its ports, so `<mac>.local` would then break on Wi-Fi mode and on any other local server.
- **No redirect:** a plain request that is answered at all can be answered by an attacker.
- **Firewall:** macOS decides per app, so no second question is expected. Not checked.

### 32.5 The Phones page

New file `web/admin/own.js`, used by `phones.js`. "Show code" and the device list stay below, and are hidden in the choice, plan and setup views.

**Wi-Fi:** text and button "Make it private…" as today. The button now opens:

> **Choice**
> - **Own certificate.** "Encrypts on your own Wi-Fi. You install a certificate once on each phone. No other app or service."
> - **Tailscale.** "Encrypts anywhere, also away from home. Needs the Tailscale app on this Mac and on the phone."
>
> Buttons: "Own certificate…", "Tailscale…", "Cancel". "Tailscale…" leads to the flow of 29.1, unchanged.

**Plan** (nothing has been made yet)
- "%NAME% makes a certificate that is valid only for `macbook.local` and `192.168.1.1` to `192.168.1.254`. The key that signs it is destroyed right away."
- "You install it once on each phone. Android then says the network may be monitored, as for any certificate you add yourself."
- "While you do that, a page with the certificate is open on port 47804, for 15 minutes at most."
- "Nothing changes for your phones until you click Switch. Then the Wi-Fi port closes, and paired phones are removed and must be paired again."
- "It works on this network only and lasts about two years."

Buttons: "Make the certificate", "Cancel".

**Setup**
1. "Scan this with the phone and follow the steps there." QR code, address, "This page closes in 14:32"
2. "Compare this SHA-256 fingerprint with the one in the phone's settings." The fingerprint in `--t-code`, four lines of eight pairs
3. Status: "Waiting for the phone" → "A phone trusts the certificate."

Buttons: "Numbers match, switch now" (disabled until a phone was seen), "Numbers differ", "Cancel".
- Time over: instead of the QR code, "The setup page has closed." and the button "Open it again".
- "Numbers differ" cancels and shows: "Remove the certificate from the phone now: in Settings, search for "Trusted credentials", open User, tap %NAME% `<tag>`, then Uninstall. Someone on this network may have changed the download. Try again on a network you trust."

**On**
- "Own certificate: phones connect encrypted on this network. The Wi-Fi port is closed."
- The address. Dim: "Certificate K7QF, valid until 5 March 2029. A phone that has it only needs Show code."
- In the last 30 days: "The certificate ends on 5 March 2029. To make a new one, go back to Wi-Fi and set it up again."
- Buttons: "Set up another phone", "Go back to Wi-Fi" (two clicks, existing text). The first opens the setup view with the buttons "Done" and "Numbers differ"; the mode stays on.

| State | Text | Buttons |
|---|---|---|
| `moved` | "Own certificate, but made for another network. Phones can't connect here. The Wi-Fi port stays closed." | "Check again", "Go back to Wi-Fi" |
| `ended` | "The certificate has ended. Phones can't connect. The Wi-Fi port stays closed." | "Go back to Wi-Fi" |
| `broken` | "The certificate file can't be read. Phones can't connect. The Wi-Fi port stays closed." | "Go back to Wi-Fi" |

**After turning off or cancelling**, on the Wi-Fi view until "Done" is clicked or the program ends: "Remove the certificate from each phone: in Settings, search for "Trusted credentials", open User, tap %NAME% `<tag>`, then Uninstall. It's of no use any more, but Android keeps warning about it." Without a known tag, leave the tag out.

The page asks for the state every second only while a setup is open.

### 32.6 The phone page

- **Pairing:** as today, over HTTPS. In `pair.js` the `.local` address uses `location.protocol` instead of `http:`.
- **Texts:** `pair.js` exports `TAILNET = /\.ts\.net$/.test(location.hostname)`. The two "Check that Tailscale is on, on both." lines depend on `TAILNET` instead of `SECURE`; otherwise the same-Wi-Fi text shows. The line "Private connection: encrypted" is already right for both kinds.
- **Limits:** the phone limits stay (32,768 / 81,920 bytes); this adds about 60 bytes. The setup folder gets its own: **6,144** to download, **16,384** source.
- **Unlocked now:** the real screen wake lock, with no new code. **Later:** installable page, alerts.

### 32.7 Security rules

| Rule | Change or new statement |
|---|---|
| 4 | On 47803, `Host` must have that port and be the certificate's name, or an address that is in the certificate **and** is this Mac's. `localhost` and `extraHosts` get 403 |
| 5 | On 47803 the own origin is `https://<Host>` |
| 6 | On 47803 and 47804 both ends must be on a private network or this computer |
| 13 | On 47803 `connect-src` may add only `https://<name>:<port>`. On 47804 only the HTTPS origin of the same host |
| 17 | Unchanged. Ports 47803 and 47804 serve no `/admin` and no `/hook` path |
| 22 | Also holds for this mode, in both directions |
| **23** | The authority's private key is in no file, log or answer |
| **24** | The certificate has exactly the fields of 32.1. One signed by the same authority for another name or address fails verification |
| **25** | 47803 answers TLS 1.3 only. Before the switch it answers only `GET /ping` |
| **26** | While the mode is on, 47800 is not listening, and a connection opened earlier gets 403 for every request |
| **27** | 47804 is open only during a setup and serves only the paths in 32.4 |
| **28** | A damaged file, ended certificate, other network or taken port never opens a plain port or removes the mode |
| **29** | Only one kind is active or being set up. Starting another is refused |
| **30** | The switch is refused until a device has completed a TLS request in this setup |
| **31** | No answer has `Strict-Transport-Security`, and no port redirects |
| **32** | The server key is in no answer. The log holds no key, fingerprint, tag, name or address of this mode |

Rule 30 only prevents a useless switch: a device that ignores certificates could also satisfy it. The user's comparison is the security step.

- **Protected:** everything between phone and Mac, including the page itself, against anyone on the Wi-Fi, provided the fingerprint was compared.
- **Not protected:** a stolen unlocked phone; malware running as the user; the minutes between installing a wrong certificate and comparing; use away from home.

### 32.8 Program

**`internal/model/own.go`** (C0). Times use the type of `PairOffer.ExpiresAt`.
```go
type OwnView struct {
	State, Host, Network, Address, Tag, Fingerprint // strings; json in lower case
	// State: off | setup | on | moved | ended | broken.  Network: "192.168.1"
	Ends    (time)    `json:"ends"`
	Setup   *OwnSetup `json:"setup,omitempty"`
	Remove  bool      `json:"remove"` // tell the user to remove certificate Tag
	Message string    `json:"message,omitempty"`
}
type OwnSetup struct { URL, QR string; EndsAt (time); Seen bool } // url, qr, endsAt, seen
type OwnRequest struct { Do string } // prepare | open | done | switch | cancel | off | dismiss
type SetupInfo struct { Name, File, Check string } // name, file, check
```
`SystemInfo` gets `Own bool` (`own`): not off, or `Remove` is set. `internal/platform` and `web/shared` do not change.

**`httpd.Deps.Own`**; nil means off:
```go
type Own interface {
	Current() string          // not "" while the mode is on, also when unusable; differs per certificate
	Covers(host string) bool
	Known() bool
	View() model.OwnView      // Setup.QR empty; httpd draws it and keeps the last one by URL
	Do(do string) (model.OwnView, error)
	Setup() (tag string, authority []byte, id string, tlsPort int, ok bool)
	Seen(id string)
}
```
- Routes: `GET` and `POST /admin/own`. An action that does not fit the state gives 409 "Changed in another window". Failures are told in `Message`.
- The phone handler tells the ports apart by `r.TLS != nil`. TLS and mode off: `GET /ping` only. Plain and mode on: 403 "This address isn't allowed".
- `/ping?setup=<id>` over TLS calls `Seen`.
- `complete()` compares one string from `Private.Host()` and `Own.Current()` before and after storing.
- `httpd.NewSetup(Deps)` is the setup handler. `check` = `https://<host of the request>:<tlsPort>/ping?setup=<id>`.
- "Show code" errors: "The certificate was made for another network", "The certificate has ended", "The certificate can't be used".

**`cmd/deck/own.go`**, type `ownConn`. Every action is short and runs in the request under one lock. `Current` and `Covers` use a second, briefly held lock.

| Action | Allowed in | Steps |
|---|---|---|
| `prepare` | off | Claim the connection; make the certificate in memory; open 47803 and 47804. On any failure close both, forget it, release |
| `open` | setup, on | New window ID, 15 minutes, both ports open |
| `done` | on | Close 47804 |
| `switch` | setup, seen | **1** delete all phones on disk, **2** write `certificate.json`, **3** close 47800, **4** make `Current` non-empty, **5** end streams and remove latecomers, **6** close 47804 |
| `cancel` | setup | Close both ports, forget the certificate, release, set `Remove` |
| `off` | on, moved, ended, broken | Delete all phones on disk; delete the file; close 47803; empty `Current`; let 47800 open at the next code; remove latecomers; release; set `Remove` |
| `dismiss` | any | Clear `Remove` |

- `switch` step 1 fails: nothing changed, "Something went wrong". Step 2 fails: the phones are gone, Wi-Fi and the setup stay, same message.
- When a window ends before the switch, 47803 closes too. The certificate stays in memory for "Open it again".
- `phonePort` gets `claim(kind) bool`, `release(kind)`, `shut()` and `reopen()`. While shut, `bind` and `url` fail. `privateConn` claims before turning on and releases when it ends off. If refused it says "Another connection is being set up".
- `removePhones`/`removeLatecomers` move to a small shared type used by both kinds.
- Store: `Certificate() (c Certificate, on, usable bool)`, `SetCertificate(c)`, `DeleteCertificate()`. A newer version gives `ErrNewer`; anything unreadable means on but not usable.
- Flags `-tls-port` and `-setup-port`, 0 = 47803 and 47804.

| Situation | Behaviour |
|---|---|
| Start | Single-instance check and admin lock unchanged. Then: Tailscale on → as today; else certificate file → 47800 never opens; else Wi-Fi |
| Both files say on | Tailscale wins, 47803 stays closed, one log line without names. Turning Tailscale off then shows this mode |
| Sleep and wake | Nothing to do; listeners stay |
| Quit | 47803 and 47804 shut down with the other servers, after the streams end |
| `-dev`, `-fake` | Work the same; the data folder decides |
| App bundle | No change |

### 32.9 Tests and hand check

**For all agents**
- Certificates and keys are made by the running test only, in memory or `t.TempDir()`. No PEM or base64 of one goes into any file or report.
- No agent runs `security`, opens Keychain Access, adds a profile, or changes any trust setting. Test clients trust the test's authority through their own `RootCAs`, never `InsecureSkipVerify`, except to show that rule 30 is not a security step.
- A blocked tool call means stop and report.
- Section 25 applies: no result may depend on machine speed.

**Unit:** one test per rule 23–32, and rules 4, 5, 6, 13 and 22 extended. Also: `TestMake` (every field), `TestSwitchFails` (each step), `TestWindowEnds` (short limit), `TestOwnDamagedFile`, `TestOwnMoved`, `TestOwnEnded`, `TestOneKind` (both orders).

**End-to-end**, real TLS on `127.0.0.1` with `-lan=off`:
- `TestOwnPairAndPress`: prepare, fetch the certificate from the setup port, trust it in the client, check, switch, pair, stream, press, approve
- `TestOwnUntrusted`: a client without the authority cannot connect
- `TestOwnClosesWifi`, `TestOwnBackToWifi`, `TestOwnSurvivesRestart`
- `TestOwnNoSecrets`: log and answers

**By the user, on the Android phone, at home**
1. Phones page → "Make it private…" → "Own certificate…". Read the plan. "Make the certificate".
2. Before going on, press a key on the already paired phone: it still works.
3. Scan the code. Follow steps 1 to 3 on the phone. Note any menu name that differs.
4. Compare all 32 pairs. The Mac says "A phone trusts the certificate."
5. "Numbers match, switch now". The old phone entry is gone.
6. "Show code", scan. Chrome shows no warning, and the deck works. The profile sheet says "Private connection: encrypted".
7. Open `http://<Mac's address>:47800` and `:47804` on the phone: neither loads. `https://<Mac's address>:47801` doesn't either.
8. Leave the deck open for 10 minutes: the screen stays on.
9. Restart the Mac app: the deck returns by itself.
10. Restart the phone: note which warnings Android shows, and whether you can live with them.
11. "Go back to Wi-Fi", remove the certificate as shown, and check that "Network may be monitored" is gone.

### 32.10 Tasks

| Task | Owns | Needs |
|---|---|---|
| **C0** Contracts | `internal/model/{own,admin}.go` | nothing |
| **C1** Certificates | `internal/cert/*` | nothing |
| **C2** Servers and store | `internal/httpd/*`, `internal/store/*` | C0, C3 |
| **C3** Phone side | `web/setup/*`, `web/embed.go`, `web/web_test.go`, `web/phone/{pair,panels}.js`, `Makefile` | C0 |
| **C4** Program | `cmd/deck/*` | C0, C1, C2 |
| **C5** Editor | `web/admin/{own,phones}.js`, `web/admin/admin.css`, `cmd/mockdeck/*` (flag `-own <state>`, default `off`; plus `seen` and `closed` for the setup view) | C0 |
| **C6** End-to-end | `test/e2e/*` | C4 |

Order: C0; then C1, C3 and C5 together; then C2; then C4; then C6.

**Accept**
- C1: `go test -race ./internal/cert`; rules 23 (package part) and 24 pass.
- C2: rules 4, 5, 6, 13, 25, 27, 31 and 32 pass; every existing rule test passes unchanged.
- C3: `make lint-web size-web`, with the new setup limits in `size-web`; the page is usable at 360 px width.
- C4: rules 22, 23 and 26–30 pass; all Tailscale tests pass, changed only where a constructor changed.
- C5: every state of 32.5 checked in Chrome against the mock, light on text wrapping at 900 px; no card, gradient or toast.
- C6 and the whole: `make check && make e2e && make app`; binary below its 10 MiB limit (8.79 MB today).

### 32.11 Deferred, and decisions for the user

**Deferred:** alerts, installable page, saving the certificate as a file for transfer by cable, more than one network, renewal without a new setup, IPv6.

**The user decides**
1. **Is it worth it without alerts?** My recommendation: yes, if Tailscale is not welcome on the company Mac. It closes the gap that commands and diffs travel readable over Wi-Fi, and HTTPS is also what alerts will need later. If the deck is only used on a home Wi-Fi with trusted people, staying on Wi-Fi mode is a fair choice.
2. **Validity:** about two years (recommended), or one. Shorter limits a stolen server key, but means installing again sooner.
3. **Android's warnings:** possibly after every restart. If that is not acceptable, don't build this.

### 32.12 Note for the user

- **Company Mac:** nothing is installed and no Mac setting changes. But the app opens port 47803 to the network, plus 47804 during a setup, and it can run commands. Your earlier yes covered the listener for phone testing. Everyday use, and running your own certificate authority, may fall under company rules, so ask IT if unsure.
- **Personal phone:** a certificate authority is a strong permission. A wrong one could let someone read much of your browser traffic, which is why the comparison matters. Ours can sign nothing more once made. Install it only at home, and remove it when you stop using this mode. A phone managed by an employer may refuse it (not checked).

### 32.13 Decisions taken by the user

The user approved this design as written on 26 December 2026 and started the build without changing the three questions of 32.11, so the recommended answers apply: the mode is built now, before alerts exist; the certificate lasts about two years (800 days, as in 32.1); and Android's warnings for a certificate the user adds are accepted.

---

## 33. Follow-ups 19

This section wins over sections 1–32. It settles four details of the own-certificate contract that two tasks must agree on, and corrects two things in section 32.

### 1. `SetupInfo`: `Tag`, not `Name` (C3, C2)

```go
type SetupInfo struct {
	Tag   string `json:"tag"`   // "K7QF"
	File  string `json:"file"`  // "sidekey-K7QF.crt", without a slash
	Check string `json:"check"` // "https://192.168.1.20:47803/ping?setup=<id>"
}
```
- There is no `name` field. The product name reaches the page only through `%NAME%`, which the server fills in `index.html`.
- The script fills `<tag>` from `tag` and `<file>` from `file`. The download link is `/` + `file`.
- Until `/about` has answered, the download button has no `href` and is shown disabled.

### 2. `OwnView.Address`

- Form: `https://<IPv4 address>:<port>`, no final slash, for example `https://192.168.1.20:47803`. The port is the one really open.
- **Always the address, never the `.local` name**, even if the certificate has both, because `.local` is unreliable on Android. The phone moves to the name by itself during pairing if it answers twice. It is the same address "Show code" uses: the first of `httpd.Addrs()` that lies in the certificate's network, or `127.0.0.1` with `-lan=off`.
- Filled **only in state `on`**. Empty in every other state, and in `on` while the Mac has no network at all. The editor then leaves the address line out.

### 3. `OwnView.Fingerprint`

The fingerprint of the **authority's** certificate, over exactly the bytes the phone downloads. It is never that of the server certificate.

| State | `host`, `network` | `tag` | `fingerprint`, `ends` |
|---|---|---|---|
| `off` | what a certificate made now would cover | `""`; with `remove`, the old tag if known | `""`, 0 |
| `setup`, `on`, `moved`, `ended` | from the certificate | filled | filled |
| `broken` | `""` | `""` | `""`, 0 |

### 4. `OwnView.Setup`

It is non-nil **exactly while port 47804 is open**, so only in `setup` or `on`. Otherwise it is nil.

| `state` | `setup` | Meaning | Editor shows |
|---|---|---|---|
| `setup` | non-nil | Setup under way | Code, fingerprint, status |
| `setup` | nil | Time over | "The setup page has closed.", "Open it again", "Cancel" |
| `on` | non-nil | Adding another phone | Setup view with "Done" and "Numbers differ" |
| `on` | nil | No setup, or its time is over | See below |

- For `on` with nil, the page keeps one local flag, `adding`. It is set when "Set up another phone" succeeds, or when the page finds `on` with a non-nil `setup`. "Done", "Numbers differ" and any other state clear it.
- `on`, nil and `adding`: time over, with "Open it again" and "Done". Without `adding`: the normal On view. After a reload the flag is gone, so the normal view shows; that is intended.
- "Open it again" sends `open` in both states.
- `seen` belongs to one window. A new window starts with false, and `switch` needs an open window whose `seen` is true, else 409.
- The page asks every second while `setup` is non-nil, and once more when its countdown reaches zero.

### 5. Types as written by C0: confirmed, with one correction

- `ends` and `endsAt` as `int64` Unix milliseconds: confirmed. `omitempty` only on `setup` and `message`: confirmed.
- **Correction:** with the mode off, not all strings are empty. `host` and `network` are filled, because the plan text needs them, and `tag` may be filled while `remove` is true.
- Plan text, for C5: without `host`, name only the addresses. Without `network`, show only "Connect this computer to Wi-Fi first" and the button "Cancel".

### 6. Correction to 32.3: how the setup page notices the end (C3)

Section 32.3 says `/about` answers 404 when the setup is over. Usually the port is closed by then, so the request fails instead. The rule is now:

- Each round, every 2 s while the page is visible, fetch `/about` first, with the 4 s limit, then the newest `check` address.
- `/about` answers and `check` fails: keep "Waiting for the certificate".
- `/about` answers 404, **or fails twice in a row**: show "This setup has ended. Start it again on your Mac." and stop.
- `check` succeeds: show the trusted text and stop.

---

## 34. Follow-ups 20

This section wins over sections 1–33. It rules on the readings the coders of C1, C3 and C5 took. Three points need code: **12**, **15** and **17**. Everything else is confirmed as built.

### C1 (`internal/cert`)

1. With no host, the authority's CN is the tag alone. Confirmed.
2. The package's errors stay unexported. C4 picks the address, so "no network" is known before `Make` is called. Any `Make` error becomes "Something went wrong". Damage is found by the store (`usable`).
3. `Check` never reports an ended certificate, and a clock more than 24 h before creation fails it: both confirmed. State `ended` is `!now.Before(Ends)`, by the Mac's clock. A clock before the start is **no state**: the mode stays `on`, because the store checks as of `Ends` and the phone judges with its own clock. C4 does not call `Check` with the present time.
4. The stored fields `Tag`, `Host`, `Network` and `Ends` are trusted as written. Only this program writes the file, whoever can change it can change the program's other files too, and the Host check uses `Covers`, which reads the certificate itself.
5. `Covers(host)` takes a host with no port. Confirmed; the server strips the port with `hostName` first.

### C3 (`web/setup`)

6. The setup page's limits count `web/setup/*` only. Confirmed.
7. Until `/about` has answered, the file name and tag are empty and the button is disabled. Confirmed: `/about` normally answers long before step 2 is read.
8. The status line is the last line and may be below the first screen. Confirmed: the Mac shows the same news.
9. The download link has no `download` attribute. Confirmed.
10. In the round where `/about` fails for the second time, `check` is still tried and a success wins; a 404 ends at once. Confirmed.

### C5 (`web/admin`)

11. "Numbers differ" while the mode is on sends `done`, the mode stays on, and the page shows the removal text with "Done". Confirmed. The Mac does nothing more: its certificate and key are not affected, and the phone is not paired yet.
12. **Correction (C5b, `web/admin/own.js`).** If the time runs out while the user is comparing, the numbers must not vanish. The "time over" view shows, in both states:
    - "The setup page has closed."
    - the sentence "Compare this SHA-256 fingerprint with the one in the phone's settings." and the fingerprint, as in the setup view
    - the buttons "Open it again", "Numbers differ", then "Cancel" (`setup`) or "Done" (`on`)

    "Numbers differ" acts as in the open setup. This replaces the "time over" rows of 33.4.
13. The "Numbers differ" text replaces the general reminder and lives only in page memory. Confirmed.
14. The tag in the code type in the two removal texts and plain in "Certificate TEST, …"; the empty `alt` of the setup code (the address stands below it as text); a failure message that stays until the next action. All confirmed.
15. **Correction.**
    - **Unknown `do`:** 400 "The request isn't valid". C2 checks it in `setOwn` (`internal/httpd/own.go`) against the seven names of 32.8, before calling `Do`.
    - **`prepare` while Tailscale is on or being changed:** 200 with state `off` and the `message` "Another connection is on or being set up". C4 does this in `cmd/deck/own.go`. The Tailscale side uses the **same text** when it is refused; it replaces "Another connection is being set up" from 32.8. The mock stays as it is.

### Tailscale side

16. The leftover-rule message is hidden on the plan view. Confirmed, no code. Turning on again reuses or replaces the leftover rule, so the message would only distract from the plan. "Cancel" brings it back.
17. **Correction (C5b, `web/admin/phones.js`).** Replace the module variable `goingBack` with `turningOn`, false at first.
    - `ask(on)` sets it to `on` when `on` is given.
    - In `take`, when a switch has ended off (`was` and not `next.on`): with `left` or a message, show `{ ...next, state: 'wifi' }`, as today. Otherwise, if `turningOn` is false, show `null`. Otherwise keep the state, which says what is missing.
    - Set it to false once the switch has ended.
    - After a reload nothing is known about the click, so a switch that ends off shows Wi-Fi, never the plan.

**Task C5b:** `web/admin/{own,phones}.js`. *Checks in Chrome under the mock:*
- `-own closed` shows the fingerprint and "Numbers differ".
- Reload during "Go back to Wi-Fi": it ends on the Wi-Fi view.
- Reload during "Make private": it ends on the On view.
- "Make private" that ends off without a message, not reloaded: it still says what is missing.

### What C4 must take beyond 32.8

1. **The kind lives in `phonePort` alone** (`wifi`, `tailscale`, `own`), as the one source for `claim`, `release`, `Current`, `Known` and `View`. If both files say on, the kind is `tailscale`. Until that ends, `Current` is `""`, `Known` false, the state `off`, and `prepare` is refused. When Tailscale is turned off, `leavePrivate` goes to `own` instead of `wifi` if there is a certificate file, and closes 47800 in the same step, so no plain port can open in between.
2. **View (33.2–33.4, 33.5):** `Address` as `https://<IPv4>:<port>`, only in `on`. The fingerprint is the authority's. `Host` and `Network` are filled while `off` too. `Setup` is non-nil exactly while the window is open by the wall clock. If several states apply: `broken`, then `ended`, then `moved`, then `on`.
3. **Actions:** `switch` needs an open window whose own `Seen` is true. `done` in `on` and `cancel` in `setup` also succeed when the window has already closed. `open` in `setup` on another network opens nothing and gives the message "The certificate was made for another network". `Message` stays in the view until the next action. An action that doesn't fit returns an error, which C2 turns into 409.
4. **Server:** build it with `httpd.NewServer`, add the certificate to its `TLSConfig`, and call `ServeTLS(l, "", "")`. C2's version already sets TLS 1.3, HTTP/1 only and the silent error log.

*Extra tests for C4:* `TestBothFiles` (Tailscale wins; after turning it off, 47800 is closed and the certificate mode shows) and `TestDoneAfterWindow` (`done` and `cancel` after the time is over).

---

## 35. Follow-ups 21

This section wins over sections 1–34. It rules on the readings C2 took and on its notes for C4. One reading gets a small addition (3), and one unsteady test gets a task.

### C2's readings

1. Encrypted port while the mode is off (a setup is under way): only `GET /ping` is served; every other request gets 403 "This address isn't allowed". Confirmed.
2. Setup port: rules 4, 5 and 19 apply on it as on the plain phone port. Confirmed.
3. The TLS settings live in `httpd.NewServer`, whose error log is silent for a server holding a certificate and for the setup handler. Confirmed, with an **addition (C2b)**. The silent log would also hide a crash in a handler, because Go reports those there too. Refused handshakes and all other lines stay silent.
   - In `errorLog.Write` (`internal/httpd/server.go`), for a silent server: if the line starts with `http: panic serving`, log the fixed text `request handler crashed` with the part from `\ngoroutine ` onwards.
   - The part before it is dropped, as it holds the phone's address and perhaps content. If `\ngoroutine ` is not found, log only the fixed text.
4. `/ping` over TLS gives `local` only if the certificate covers the name. Confirmed.
5. If drawing the QR fails in `/admin/own`, the view is returned with an empty `QR`, and the message "The code couldn't be drawn" if it had none. Confirmed.
6. `certificate.json`: `network` as "192.168.1.0/24", `ends` as RFC 3339, the three byte fields as standard base64; `store.Certificate` has the fields of `cert.Made`. Confirmed.
7. "Usable" means strict version-1 fields, a tag, an IPv4 /24 and `cert.Made.Check` as of `Ends`; `Open` removes a stray `certificate.json.bak`. Confirmed, the stray backup included, because it could hold a key.
8. Plain port while this mode is on: every request gets 403. Encrypted port while Tailscale is on: 403. Confirmed.
9. While this mode is on, the `PhoneURL` error text is not logged. Confirmed.

### Notes passed to C4

C2's notes on how the server package expects to be used are all confirmed. Three additions, none of which changes a note:

- **Closing:** `off`, `cancel`, `done`, `switch` and the end of the window use `Close()`, not `Shutdown`, on 47803 and 47804, so open connections end at once. Only quitting the program uses `Shutdown`, together with the other servers. For both, the lock rule in the notes holds.
- **`Current`:** the authority's fingerprint, or the fixed text `broken`. It is never logged.
- **Log lines for the two new ports:** `certificate port open`, `setup page open`, and `... not opened`, with the port number and whether it is taken. No address and no error text. The switch logs `own certificate on` and `own certificate off`.

### `TestAdminMacro`: a small task

The test failed once under load. The cause can be seen in the code:

- Cancelling answers before the run has ended, which is correct.
- If the cancelled `m_start` still counts as running, the fourth extra macro is refused. The test ignores that error (`i < 3`).
- `m_start` then ends, only three macros are left, and the last check gets a started run instead of "Too many macros running".

The product is right; only the test changes.

**Change** in `internal/httpd/admin_test.go`:
1. After the successful cancel, wait until the run is no longer `running`, with a limit of 60 s. `phone_test.go` already does this after its own cancel; use the same loop.
2. In the loop that starts the four extra macros, every error is fatal. Remove `&& i < 3`.

The rest of the test stays. With this, no result depends on speed, as section 25 asks.

### Task C2b

| | |
|---|---|
| **Files** | `internal/httpd/{server,own_test,admin_test}.go` |
| **When** | Beside C4. No file in common |
| **Test for 3** | Over real TLS on loopback, a handler that panics with a marker text: the log has `request handler crashed` and a stack, but neither the marker nor `127.0.0.1`. A refused handshake writes nothing. The marker goes in at run time, so it isn't in the stack |
| **Accept** | `go test -race -count=20 -run 'TestAdminMacro' ./internal/httpd`, then `make check` |

---

## 36. Follow-ups 22

This section wins over sections 1–35. It rules on the readings C4 took, on one choice of C2b and on one defect in a test. Only point 13 changes code.

### C4's readings

1. `moved` means that no address of this Mac lies in the certificate's /24. With no address at all, the state stays `on`. Confirmed.
2. `open` with no network gives "Connect this computer to Wi-Fi first". Confirmed.
3. `Address` in state `on` is filled even when the encrypted port is not listening, using the configured port. Confirmed. It is the address the next code will use, whether or not the port is open yet. This replaces "the port is the one really open" in 33.2. With no network it stays empty.
4. `Remove` is cleared only by `dismiss`, so the view can carry `remove: true` with a newer tag in `setup` or `on`. Confirmed. If two certificates are left over, only the newer one is named. That is harmless, as neither can be used any more.
5. A setup window ends by the wall clock or by elapsed time, whichever comes first; a window in `on` also closes if the state becomes `moved` or `ended`. Confirmed.
6. The Tailscale side takes its claim as soon as a change is asked for, including a job that only cleans up a leftover rule, and holds it until the job ends. Confirmed.
7. No extra log line if a serving goroutine of the two new ports ends unexpectedly; failures of making, saving and removing have their own error lines, with no key, name or address. Confirmed.
8. Start-up with a certificate file and Tailscale off: the plain port is never opened; the encrypted port opens at start only if a phone is paired and the file is usable (also when `moved` or `ended`), otherwise at "Show code" or `open`; the setup port stays closed. Confirmed.
9. A certificate file of a newer version stops the program at start (exit 1) with nothing opened. Confirmed, as for `private.json`.
10. Both files on: Tailscale wins, the encrypted port stays closed, the state is `off`, and one line is logged: "Tailscale and the own certificate are both on, Tailscale is used". A damaged `private.json` counts as Tailscale on. Confirmed.
11. `switch`: (1) delete the phones on disk; if that fails nothing changes. (2) write `certificate.json`; if that fails the phones are gone and their streams ended, and Wi-Fi and the setup stay. (3, 4) close the plain port and set `Current` in one step. (5) end streams and remove latecomers. (6) close the setup port. Confirmed.
12. `off`: delete the phones (if that fails nothing changes); delete the file (if that fails the phones are gone and the mode stays); close the setup port and the encrypted port; make the plain port available for the next code; remove latecomers; release; set `Remove` (with no tag if `broken`). Confirmed.

### Gaps

13. **Correction (C4: `cmd/deck/{own,run,own_test}.go`).** An encrypted port that cannot be opened must show in the menu bar. A text exists: the menu already builds "Port 47803 is in use" from `setBlocked(port, err)`. Without it, phones that can't connect after a start have no visible reason.
    - `ownConn` gets `blocked func(port int, err error)`, set to `a.menu.setBlocked`.
    - **Only while the mode is on** (`holder()` says shut): a failed listen on the encrypted port calls `blocked(port, err)`, a successful one calls `blocked(0, nil)`.
    - `off` calls `blocked(0, nil)` after closing the ports.
    - During a setup it is not called, because the menu then belongs to the plain port. It is never called for the setup port.
    - *Test* `TestOwnBlockedMenu`: port taken at start with a paired phone → reported; port free and "Show code" → cleared; `off` → cleared; port taken during `prepare` → not reported.
14. With a leftover Tailscale rule, a refused "Make private" shows the leftover-rule message, not "Another connection is on or being set up". Confirmed. The page never offers this.
15. "Setup with the window closed" is not tested end to end; `cmd/deck` covers it. Confirmed: C6 leaves it out. No flag for the window time is added.
16. Size: a stripped build is 9,434,930 bytes (8,789,922 before this mode). Nothing follows now. The limit stays at 10,485,760; about 1.05 MB is left. The next feature that adds to the program, such as alerts, must state its size before it is built.

### C2b and the defect

17. `errorLog.Write` cuts at the last `\ngoroutine `, not the first. Confirmed. The stack is of one goroutine, so the last match is the real start.
18. `TestRule23` failed once because the test helper `keyFinder` counted one key twice when its base64 text held neither `+` nor `/`. Confirmed fix: count each public key once, and a test `TestKeyFinder` that makes keys until one has such a text and asserts it is counted once. It is a fault in the test only. The program stores one key.

### What C6 must know

C4's notes for C6 are confirmed: the flags are `-tls-port` and `-setup-port`; with `-dev -fake -lan=off` the network is `127.0.0`, the name `macbook.local`, the address `https://127.0.0.1:<tls>` and the setup page `http://127.0.0.1:<setup>/`; `POST /admin/own {"do":"prepare"}`, then `<setup url>about` gives `tag`, `file` and `check`, `<setup url><file>` is the authority's certificate, and a GET of `check` with that authority in `RootCAs` sets `seen`; `moved`, `ended` and `broken` are reached by preparing the data folder before start (`store.SetCertificate` of a `cert.Make` for another network or dated 900 days back, or garbage in `certificate.json`); with a certificate file the plain port does not listen at all, so helpers must not wait for it, and the encrypted port listens at start only if `devices.json` has a phone. In addition:

- `freePorts` must hold **four** ports at once. All runs get `-tls-port` and `-setup-port`, also those of the older tests.
- A taken encrypted or setup port does not stop the program at start, so the retry in `startDeck` does not see it. Such a clash shows as "Port … is in use" in the answer to `prepare`.
- The data folder is changed only while the program is stopped, then the program is restarted with the same folder.
- Every HTTPS client gets the authority from the setup port into its own `RootCAs`. No `InsecureSkipVerify`, no certificate or key text in any file, no trust setting touched.
- Error answers: "Show code" gives 422, an action that doesn't fit gives 409, a refused connection kind gives 200 with a `message`.

**Tests C6 writes, in `test/e2e/own_test.go`:**

| Test | Content |
|---|---|
| `TestOwnPairAndPress` | Pair a phone over Wi-Fi first. `prepare`; that phone can still press. `switch` before `seen` → 409. Fetch `about`, the certificate and `check`; `seen` is true. The authority's fingerprint, calculated by the test, equals the view's. `switch`, pair over HTTPS, stream, press, approve through a hook. `/ping` over TLS gives `local` as `macbook.local`, and a request with that name as `Host` is answered |
| `TestOwnUntrusted` | A client without the authority fails with an unknown-authority error, during the setup and after the switch. `seen` stays false. A plain HTTP request to the encrypted port never gets a page |
| `TestOwnClosesWifi` | With an open Wi-Fi stream: `switch` ends it. The plain and setup ports refuse connections. The old key gets 401 over HTTPS. `/admin`, `/admin/own` and `/hook/v1/PermissionRequest` on the encrypted port give 404 |
| `TestOwnBackToWifi` | `off`: the encrypted port refuses connections, `certificate.json` is gone, the state is `off` with `remove` and the tag. `dismiss` clears it. "Show code" gives an `http://` address again, and the plain page loads. The HTTPS phone's key gets 401 |
| `TestOwnSurvivesRestart` | With a paired phone: after a restart the same fingerprint, the phone works without pairing, the plain port refuses connections. After removing the phone and restarting: the encrypted port opens only at "Show code" |
| `TestOwnNoSecrets` | After a whole round (setup, switch, pair, off): no server key in any answer; no key, tag, fingerprint, name or address of the mode in the log |
| `TestOwnUnusable` (new) | `moved`, `ended`, `broken`, each prepared in the data folder: the state, the matching "Show code" text of 32.8, the plain port refuses connections, and `off` leads back to Wi-Fi |
| `TestOwnAndTailscale` (new) | With the existing Tailscale stand-in: mode on → "Make private" is refused and the stand-in records no change. Tailscale on → `prepare` is refused. The text is "Another connection is on or being set up" both times |

**Changes from 32.9:** two tests are new because of sections 33 and 34 (the three unusable states, one kind at a time). The closed setup window is not tested end to end.

**Accept C6:** `make check && make e2e && make app`, with the binary below its limit, and `make e2e` three times in a row without a failure.

After that, only the user's hand check of 32.9 remains.

---

## 37. Follow-ups 23

This section wins over sections 1–36. It closes the round for the own-certificate mode: the last readings in tests, the result of the final acceptance, and the user's hand check in its final form. No product change is needed.

### Readings in tests

1. `holdsTag` in the tests of `cmd/deck` removes the `time=`, `level=`, `port=`, `editor=`, `address=` and `device=` fields before searching the log for the tag. Confirmed. It still proves rule 32 for the tag. The removed fields hold only times, levels, numbers, addresses and device IDs, which the program writes itself. Messages, error texts and all other fields are still searched, and names and addresses are searched in the whole log.
2. The end-to-end tag search matches the tag only as a standalone word, after removing time, port, address, id and count fields. Confirmed, for the same reason.
3. "A plain HTTP request to the encrypted port never gets a page": the test accepts Go's own 400 with one line of text, or no answer, but no markup and no redirect. Confirmed. That one line comes from Go before our code runs, and holds nothing of ours.
4. "A client without the authority" is an empty certificate pool, and a second authority made by the test; not the system roots. Confirmed. The system roots would prove nothing more.
5. The end-to-end assertion for rule 26 relies on the server's 120 s idle limit not passing between two requests. Acceptable. The 120 s are longer than the 60 s limit for any single wait, so a run slow enough to reach them has already failed. The test must never answer such a case by opening a new connection.
6. The assertions C6 added beyond the table of section 36 (rule 25 before the switch and TLS 1.2 refused; rule 27 paths; rule 31; the taken setup port in `TestOwnNoSecrets`). Confirmed, all of them.

### Final acceptance (26 December 2026, commit `1032647`, in a copy made with `git archive`)

- `make check`: passes, 21 packages.
- `make e2e`: three runs in a row pass, each with the eight tests of section 36.
- `make app`: the bundle's signature verifies, `minos 13.0`, the program is 9,434,818 bytes (limit 10,485,760).
- Rules 1 to 32 each have a test with their number.
- Not tried: anything on a real phone.

### Hand check by the user (replaces the one in 32.9)

**Before you start**

- **Company Mac:** the app takes connections from your network on two more ports. **47803** stays open while the mode is on, and **47804** is open for up to 15 minutes during a setup. Company software may block this. If so, stop at step 4 and ask IT; don't work around it. Nothing on the Mac needs to be trusted or changed in its settings.
- **Phone:** if your employer manages it, it may refuse the certificate.
- **Where:** do steps 1 to 14 at home, with Mac and phone on your own Wi-Fi. Guest networks often keep devices apart. Steps 15 to 17 work anywhere, except the last check in step 16.
- Quit Sidekey from its menu, then start the new build. If macOS asks about incoming connections, choose Allow.

**Set it up**

| # | Do this | You should see |
|---|---|---|
| 1 | Pair the phone over Wi-Fi as usual, if it isn't | The deck works |
| 2 | On the Mac: Phones page, "Make it private…", "Own certificate…". Read the list, then "Make the certificate" | A QR code, a countdown from 15 minutes, and a fingerprint |
| 3 | Press a key on the phone's deck | It still works: nothing has changed yet |
| 4 | Scan the QR code with the phone | "Let this phone trust your Mac". **If nothing loads,** the network or company software blocks the port: click "Cancel" and stop here |
| 5 | Tap "Download certificate". Chrome warns that the file can't be downloaded securely. Tap **Keep** | A file named like `sidekey-K7QF.crt` |
| 6 | Open the phone's Settings, search for "CA certificate", tap it, then "Install anyway". Enter your screen lock and choose the file | "CA certificate installed". Android also warns that your data won't be private; that is expected |
| 7 | In Settings, search for "Trusted credentials", open User, tap Sidekey with the same four characters. Compare **all** pairs of the SHA-256 fingerprint with the Mac | They are the same |
| 8 | Go back to the setup page in Chrome | Page: "This phone trusts the certificate. Continue on your Mac." Mac: "A phone trusts the certificate." |

- **Numbers not the same?** Tap Uninstall on the phone at once, then click "Numbers differ" on the Mac. That ends the setup, and Wi-Fi mode stays as it was. Don't try again on that network until you know why.
- **Time ran out?** The fingerprint stays on the Mac's screen, so you can finish comparing. Click "Open it again" and scan the new code. You don't need to install the certificate again.

**Switch and use it**

| # | Do this | You should see |
|---|---|---|
| 9 | Click "Numbers match, switch now" | "Own certificate: phones connect encrypted…" and an address starting with `https://`. The old phone entry is gone |
| 10 | "Show code", scan it with the phone | Chrome opens the deck without a warning. Press a few keys and answer one Claude request |
| 11 | Tap the line at the top of the deck | The last line says "Private connection: encrypted" |
| 12 | On the phone, open `http://<Mac's address>:47800`, then `http://<Mac's address>:47804`, then `https://<Mac's address>:47801` | None of them loads |
| 13 | Leave the deck open for 10 minutes without touching it | The screen stays on |
| 14 | Quit Sidekey and open it again. Then restart the phone and open the deck | The deck comes back both times without a new code. Note which warnings Android shows after the restart, and whether you can live with them |

An old home-screen shortcut still points to the old address. Delete it and add it again from the deck. If the Mac can't open its port, the first line of the menu says "Port 47803 is in use" or "Can't open port 47803".

**Go back to Wi-Fi**

| # | Do this | You should see |
|---|---|---|
| 15 | On the Mac: "Go back to Wi-Fi", then click again to confirm | The Wi-Fi text, a reminder to remove the certificate, and no paired phone |
| 16 | "Show code" and pair the phone again (at home) | The deck works. Its last line says "Wi-Fi connection: not encrypted" |
| 17 | On the phone: Settings, search for "Trusted credentials", User, Sidekey, **Uninstall**. Then click "Done" on the Mac | Sidekey is no longer in the list, and the notice about a monitored network is gone, unless you have other certificates of your own |

To keep the mode, stop after step 14, or do steps 15 to 17 and then set it up again.

**Please report:** the phone's model and Android version, any menu name that differs from the steps, any warning not listed here, and the number of the step where something went differently.

**Not covered by this check:** iPhone, another network, and the end of the certificate after about two years. The last two are covered by automated tests. iPhone has never been tried.

---

## 38. Easier certificate setup

Design only. I read the report, its notes and the current code. I changed no file and ran nothing on a phone. "Checked" and "not checked" are used as in 32.3.

### 38.0 Result

| | Today | After this round |
|---|---|---|
| Scans, phone already connected | 2 | **1** |
| Scans, new phone | 2 | 2 |
| Mac clicks up to the pairing code | 5 | **4** |
| Fingerprint | 32 pairs | 32 pairs |
| Steps shown on the Mac | no | yes |

**One point needs the user's decision first.** The approval that was to replace the second scan can't be made safe on this setup page (38.1). So this round removes the **first** scan for connected phones instead, and keeps the second, because it is what authenticates the phone. All tasks in 38.8 can be built whatever the user decides about approval.

### 38.1 Why there is no approval flow

The instruction asks for a *properly authenticated* approval. The report calls a short code safe because "the encrypted link already exists". That is wrong, and I didn't see it earlier either: **the user can't tell that the code comes from the encrypted page.**

The setup page is plain HTTP, so someone who can change traffic on the Wi-Fi can do this:

1. They leave the certificate alone. The fingerprint matches, correctly.
2. Their own device asks the Mac to be connected and gets a code.
3. They change the setup page on the user's phone so that it shows **that** code.
4. The user sees matching numbers and a matching code, and approves the attacker's device. It can now run macros and answer Claude.

- To the Mac, both devices look the same: neither has a secret yet.
- A code typed from the Mac into the phone has the same hole, as the false page would collect it.
- Only something the attacker can't draw helps: a camera reading the Mac's screen, or the browser's own address bar.

The pairing QR code has no such hole. It takes the secret from the Mac's screen by camera and opens the encrypted address itself.

**A code also can't replace the fingerprint comparison.** With a swapped certificate, the attacker sits inside the encrypted connection and passes any code along. The fingerprint proves *which certificate* the phone trusts; a code only tells *which device* is asking.

**What approval would look like, if the user wants it anyway.** Not to be built from this table; it would get its own section.

| Question | Answer |
|---|---|
| Code | Six digits, random, made by the Mac for each request; shown as `482 193` so it can't be taken for the tag or the fingerprint |
| Binding | The phone sends its request over the encrypted port. The answer holds a request ID, a 16-byte secret and the code. Later questions are signed with that secret, and the device key is derived from it as today |
| Waiting requests | One. A second gets 409, and the Mac says "Another device asked at the same time" |
| Life | 2 minutes, never longer than the setup window |
| Mismatch | "Codes differ" ends the request and the setup |
| With `switch` | The request counts as `seen`. One click would delete the old phones, switch, then add this one |
| Mac's screen | Two separate confirmations, each with its own button: first the fingerprint, then code and address bar |
| "Show code" | Stays for phones that already trust the certificate |
| **Extra human check** | The phone's address bar must show the Mac's address on port 47803 **without** "Not secure". An attacker can imitate the address over plain HTTP, so only that small mark tells them apart |

That last check makes it weaker than the scan. **My recommendation is not to build it.** It saves one scan for a new phone only.

### 38.2 Candidates: in or out

| Candidate | Ruling |
|---|---|
| Notice on a connected phone | **In.** It removes a scan and is harmless: it only opens the setup page |
| One click that confirms and moves on | **In.** The pairing code appears by itself after the switch |
| Honest status texts | **In:** page opened, certificate trusted, connected. "Downloaded" is left out: the Mac sees a request, not whether the file was kept |
| Clear path for a phone that has the certificate | **In** |
| Android 17 "Nearby devices" | **In, on the Mac**, beside the QR code. If the page loaded, the permission isn't the problem, so the phone page doesn't mention it |
| Copy button and selectable words | **In** |
| Settings link | **Out until tested.** I agree with you: a page can't tell whether the link led to the right screen, so there is no clean fallback |
| `.mobileconfig` | **Deferred.** It removes no step, and iPhone was never tried |
| Setup not tied to one network | **Deferred.** It depends on `.local`, which is unproven on Android |
| Options B, C, public certificates | Out of scope |

### 38.3 The notice on a connected phone

While a certificate is being set up and its window is open, every paired phone gets the setup port in its state and shows this sheet once:

- Title: "Your Mac wants to encrypt this connection"
- Text: "You install a certificate on this phone once. The steps open in a new tab."
- "Open the steps", "Not now"

"Open the steps" is a real link (`target="_blank"`, `rel="noopener"`) to `http://<location.hostname>:<port>/`. The deck stays open in its own tab.

*In `app.js`:* `offered` holds the sheet's layer.
- `offer()` opens the sheet if `data.state.setup` is set, `offered` is empty, no layer is open, and the page is visible.
- Call `offer()` after each `state` event, and after a closed layer has been removed.
- If a `state` event has no `setup`, close `offered` if it is still open, and empty it.

### 38.4 The Mac's views (`web/admin/own.js`, `phones.js`)

**Plan:** new third item: "Phones that are connected now show a notice that leads to the steps."

**Setup, state `setup`**

1. "Open the setup page on the phone: scan this code, or tap "Open the steps" on a phone that is already connected." QR code, address and countdown as today.
   - Before the page was opened, dim: "Doesn't it load? Check that the phone is on this Wi-Fi. On Android 17, Chrome may also need the "Nearby devices" permission: in the phone's Settings, open Apps, Chrome, Permissions."
   - After: "The phone has opened the setup page."
2. "Install the certificate. The phone's page shows the same steps."
   - Before the page was opened, dim: "The steps appear here once the phone has opened the page."
   - *Android:*
     - "On the setup page, tap Download certificate, then Keep."
     - "Open the phone's Settings, search for "CA certificate", tap it, then Install anyway."
     - "Enter the phone's screen lock and choose `<file>`."
   - *iPhone:*
     - "On the setup page, tap Download certificate. If Safari asks, choose Allow."
     - "Within 8 minutes, open Settings, tap Profile Downloaded, then Install."
     - "Open General, About, Certificate Trust Settings, and turn on %NAME% `<tag>`."
3. Compare, then the fingerprint as today:
   - *Android, or not known:* "In the phone's Settings, search for "Trusted credentials", open User and tap %NAME% `<tag>`. Compare all 32 pairs of its SHA-256 fingerprint with these:"
   - *iPhone:* "Open the certificate's details in the phone's Settings. Compare all 32 pairs of its SHA-256 fingerprint with these:"
4. Status: "Waiting for the phone to trust the certificate" → "A phone trusts the certificate. Now compare the numbers."

Buttons are unchanged. After a successful "Numbers match, switch now", the page runs "Show code" by itself.

**Adding a phone, state `on`:** the same list. Buttons: "Numbers match, show code" (disabled until seen; sends `done`, then runs "Show code"), "Numbers differ", "Cancel" (sends `done`).

The "time over" view stays as it is.

**On view**
- Dim: "Certificate K7QF, valid until 5 March 2029."
- "A phone that already has certificate K7QF only needs Show code, also if it was removed here. Don't install it again."
- "Set up another phone" becomes "Install the certificate on another phone".

**Above a pairing code, only while the mode is on:** "Scan this with the phone. The deck opens encrypted." Below it, dim: "If the phone shows a warning, stop there: it doesn't have this certificate yet."

*Code:*
- `createOwn` gets `onConnect`, called after the last render of a `switch` or "show code" action that ended in state `on` without a `message`. `phones.js` passes `newCode`.
- `own` exposes a getter `on`.
- The setup list is still updated in place. Step 2 is rebuilt only when `setup.phone` changes.

### 38.5 The setup page (`web/setup/*`)

The intro and step 1 stay. All other steps:

*Android*
- **2. Install it.** "Open Settings and search for these words:" [`CA certificate`] "Tap the result, then Install anyway. Enter your screen lock and choose `<file>`." The dim line stays.
- **3. Check it.** "In Settings, search for these words:" [`Trusted credentials`] "Open User and tap %NAME% `<tag>`. Compare all 32 pairs of the SHA-256 fingerprint with the ones on your Mac's screen. If they differ, tap Uninstall."
- **4. Connect.** "When the numbers match, click Numbers match on your Mac. Then scan the code it shows."

*iPhone:* steps 2 to 4 stay, with "all 32 pairs of" added in step 4. New **5. Connect**, same text as above.

*Status when trusted:* "This phone trusts the certificate. Now compare the numbers."

**The words** stand in `<code>` with `user-select: all`, followed by a button "Copy". The button is `hidden` in the HTML and shown by the script.
- A tap selects the words and calls `document.execCommand('copy')`, which doesn't need HTTPS.
- Success: the button reads "Copied". Failure: "Press and hold the words".
- Below the first pair, dim: "Or press and hold the words to copy them."
- Whether the copy works in Chrome on Android from an HTTP page: not checked. The words stay selectable either way.

**The phone's system:** until the first successful `/about` of a page load, the script asks `/about?system=android` or `/about?system=iphone`. If it is neither, it asks plain `/about`.

### 38.6 Contracts

```go
// model/own.go, OwnSetup:
	File  string `json:"file"`  // "sidekey-K7QF.crt"
	Phone string `json:"phone"` // "" until the page was opened by a phone, then "android" or "iphone"

// model/wire.go, State:
	Setup int `json:"setup,omitempty"` // port of the setup page while a certificate is being set up, else 0

// httpd:
func CertFile(tag string) string // the file name; also used by the setup handler
// new in the interface Own:
	Opened(id, system string) // the setup page was opened, in this window, by "android" or "iphone"
```

- No new route, action or state.
- **Setup handler:** on `GET /about`, if `system` is exactly `android` or `iphone`, call `Opened(id, system)`. Any other value is ignored, and the answer doesn't change.
- **`ownConn`:** `ownWindow` gets `phone`. `Opened` works like `Seen`: other IDs and ended windows are ignored. The latest page load wins. A new window starts empty.
- **`State.Setup`** is the setup port while the kind is `own`, the mode isn't on yet and a window is open; otherwise 0. It is set from `setWindow`, after `held` is released, through `hub.Update`.

### 38.7 Rules and sizes

Rules 1–31 keep their wording and meaning. **Rule 32** changes:
- *Old:* "The log holds no key, fingerprint, tag, name or address of this mode"
- *New:* "The log holds no key, fingerprint, tag, name or address of this mode, **nor the phone's system**"

| Rule | Statement | Test |
|---|---|---|
| **33** | A phone is paired only with the secret of a code shown on the Mac's screen. No phone or setup route gives out a pairing secret or device key, or pairs a phone that has none | `TestRule33`, `internal/httpd`: every route of both phone ports and the setup port, before and after the switch, unsigned and wrongly signed; no device is stored, and no answer holds the live secret |
| **34** | The phone's system is one of two fixed words, kept in memory for one window, and in no file or log | `TestRule34`, `cmd/deck`; accepted values in `internal/httpd` |
| **35** | The notice carries only a port number, and only while a certificate is being set up and its window is open | `TestRule35`, `cmd/deck`: 0 before `prepare`, after the time is over, `cancel` and `switch`, and always while on |
| **36** | The setup page shows no fingerprint of its own and has no link into the phone's settings | `TestRule36`, `web`: no `intent:` and no pairs like `AB:CD:` in `web/setup`. The fields of `/about` stay `tag`, `file`, `check` |
| **37** | The test page is not in the program | `TestRule37`, `web`: the embedded folders are exactly `admin`, `phone`, `setup`, `shared` |

**Sizes, estimated before building**

| | Now | Expected | Limit |
|---|---|---|---|
| Binary | 9,434,818 | below 9,460,000 | 10,485,760; stop and report above 9,500,000 |
| Phone page, download | 31,126 | about 31,550 | 32,768 |
| Phone page, source | 81,165 | about 82,100 | **raised from 81,920 to 83,968** |
| Setup page, download | 2,409 | about 2,800 | 6,144 |
| Setup page, source | 5,311 | about 6,500 | 16,384 |

- The source limit is only a guard for us; what the phone loads is the download, and that limit stays.
- If a limit is still hit, the notice loses its text line first. After that, stop and report.

### 38.8 Tasks

| Task | Owns | Needs |
|---|---|---|
| **E0** Contracts | `internal/model/{own,wire}.go` | nothing |
| **E1** Servers | `internal/httpd/{own,setup}.go` and their tests | E0 |
| **E2** Phone side | `web/setup/*`, `web/phone/{app,panels}.js`, `web/phone/app.css`, `web/web_test.go`, `Makefile` | E0 |
| **E3** Program | `cmd/deck/{own,own_test}.go` | E1 |
| **E4** Editor and mock | `web/admin/{own,phones}.js`, `web/admin/admin.css`, `cmd/mockdeck/*` | E0 |
| **E5** End-to-end | `test/e2e/*` | E1–E3 |
| **E6** Test page | `experiments/phone-check.html` | nothing |

Order: E0; then E1, E2, E4 and E6 together; then E3; then E5. `make check` is red between E1 and E3, because the interface has grown. That is expected.

**Checks**
- **E1:** `go test -race ./internal/httpd`. Rules 27 and 33 pass, and other `system` values are ignored.
- **E2:** `make lint-web size-web`, rules 36 and 37. In Chrome at 360 px, against the mock with `-own setup`: the notice appears once, not over another sheet, and closes when the setup ends.
- **E3:** rules 32, 34 and 35, and all older tests unchanged.
- **E4:** the mock's `-own` gets `android` and `iphone` (setup, page opened). While its window is open in state `setup`, the mock's phone state has `setup` 47804. In Chrome: every view of 38.4; one click from comparing to the pairing code; a failed switch shows no code.
- **E5:**
  - `TestOwnPairAndPress`: the paired phone's stream shows the setup port after `prepare`. `/about?system=android` fills `setup.phone`, and `setup.file` equals `file` of `/about`.
  - `TestOwnBackToWifi`: after a further `prepare` and `cancel`, the stream has no `setup`.
  - `TestOwnNoSecrets`: the log has neither `android` nor `iphone`.
- **Whole:** `make check && make e2e && make app`, with the measured sizes in the report.

**All agents:** never start or stop the user's copy. Never use ports 47800–47804 or `/tmp/deck-try`. No key or certificate text in any file or report. No trust setting. No agent publishes the test page. A blocked tool call means stop and report.

### 38.9 The test page (E6)

One HTML file, below 20 KB, with inline style and script. It is not part of the product.

**Facts from the code**
- `/ping` answers a page from another site, with `Access-Control-Allow-Origin: *`. So the page can **read** the answer, not just see that one arrived. No product change is needed.
- It answers only by the Mac's private address or `.local` name, and in Wi-Fi mode only while the port is open to the network: with a phone paired, or after "Show code".
- The answer also holds the Mac's name and an install ID. The page checks only `ok` and never shows or stores the rest.
- If Chrome sent an extra preflight request, `/ping` would refuse it, and the page would report a failure. That is a result to report, not a reason to change the product.

**The certificate test uses no certificate.** The page offers a file `sidekey-test.crt` with the certificate file type, containing only "This is a test file, not a certificate." That is enough to see Chrome's warning and whether Android's file chooser offers the file. Android should refuse to install it, so there is nothing to trust or remove. An authority made in the browser would be far more code and leave something to clean up.

**Page head:** `Content-Security-Policy` in a `meta` tag: `default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; connect-src http:; base-uri 'none'; form-action 'none'`. Referrer policy `no-referrer`. No analytics, no external file.

**What it shows.** Title "Phone check". "This page tests what your phone's browser allows. It sends your results to nobody."

| Part | Shows | Records |
|---|---|---|
| **About** | Fields "Phone model" and "Android or iOS version"; choice "First visit", "After closing Chrome", "After restarting the phone" | These, the user agent, and whether the page is a secure context |
| **1. Ask the Mac** | Field "The Mac's address", such as `192.168.1.20`; button "Ask the Mac"; then "Did the browser ask for permission?" Yes / No | Permission `local-network` before and after, or "not known"; answer read, failed (error name only) or no answer; milliseconds |
| **2. Does it last?** | "Close Chrome, open this page again and repeat part 1. Then do the same after restarting the phone." | One line per round |
| **3. Download** | Button "Download the test file"; "What happened?" Saved at once / Asked first / Blocked; "Could you choose it under CA certificate in Settings?" Yes / Shown but not selectable / Not shown | The choices |
| **4. Settings** (Android only) | Links "Open security settings" and "Open settings"; for each: The right page / Another page / Nothing | The choices, and whether the fallback was used |
| **Results** | The text, "Copy results", "Clear everything" | |

- **Part 1:** `fetch('http://<address>/ping', {targetAddressSpace: 'local', cache: 'no-store', credentials: 'omit'})`, 60 s limit because the question waits for the user. Port 47800 if none is typed. Accept only `10.*`, `172.16–31.*`, `192.168.*` and `127.*`. Don't query the older permission name; the notes say it can crash older versions.
- **Part 3:** a `Blob` of type `application/x-x509-ca-cert` and a link with `download`.
- **Part 4:** `intent:#Intent;action=android.settings.SECURITY_SETTINGS;S.browser_fallback_url=<this page, encoded>%23fallback;end`, and the same with `android.settings.SETTINGS`. If the page opens with `#fallback`, it records that.
- **Safari:** parts 1 to 3 run as they are. Part 1 is expected to fail there.
- **Storage:** `localStorage` only, so that rounds survive a restart. The Mac's address is remembered on the phone but never appears in the results.

**Checks by the coder:** size; no `src=`, no `import`, no address in the file except the `http://` that part 1 builds; no pairing, signature or `/api` text. In Chrome on the Mac against the mock on other ports: part 1 reads the answer, wrong addresses are refused, and results survive a reload.

**Publishing: the user's own action.** First make sure company policy permits it. Use a personal account, not a company one.
1. On a static host of your choice, make a new, empty site. On GitHub: a new public repository.
2. Upload only this file, renamed to `index.html`.
3. Turn on the site. On GitHub: Settings, Pages, "Deploy from a branch", `main`.
4. When all rounds are done, delete the site. The file holds nothing about you or your Mac.

**Reporting back:** tap "Copy results" and paste the text into the chat. Nothing is decided about a hosted page before that.

### 38.10 Hand checks

**A. The new setup** (at home, phone already connected over Wi-Fi, new app opened)

| # | Do this | You should see |
|---|---|---|
| 1 | Phones page: "Make it private…", "Own certificate…", "Make the certificate" | A QR code and the fingerprint. The phone shows "Your Mac wants to encrypt this connection" |
| 2 | On the phone, tap "Open the steps" | The setup page in a new tab. The Mac says "The phone has opened the setup page." and lists the Android steps |
| 3 | Tap "Download certificate", then Keep | A file like `sidekey-K7QF.crt` |
| 4 | Tap "Copy" beside "CA certificate", open Settings, paste it into the search | Note whether "Copied" appeared and pasting worked. If not, press and hold the words |
| 5 | Tap the result, "Install anyway", screen lock, choose the file | "CA certificate installed" |
| 6 | Search for "Trusted credentials", open User, tap Sidekey with the same four characters, compare **all 32 pairs** | The same numbers. If not: Uninstall, then "Numbers differ" on the Mac |
| 7 | Click "Numbers match, switch now" | The pairing code appears by itself |
| 8 | Scan it | The deck opens without a warning. The profile sheet says "Private connection: encrypted" |
| 9 | Remove the phone on the Phones page, then "Show code" and scan again | It connects without installing anything |

Then continue with steps 12 to 17 of section 37. The first of these is opening the closed ports.

**B. The test page** (Sidekey in **Wi-Fi mode** with a phone connected; the page published by you)

| # | Do this | You should see |
|---|---|---|
| 1 | Open your page's address in Chrome on the phone. Fill in model and version | "Phone check" |
| 2 | Type the Mac's address from the Phones page, tap "Ask the Mac" | Probably a permission question. Allow it. Then "The Mac answered, and the page could read it" |
| 3 | Close Chrome completely, open the page, choose "After closing Chrome", repeat step 2 | Note whether it asks again |
| 4 | Restart the phone, choose "After restarting the phone", repeat step 2 | The same |
| 5 | Tap "Download the test file" | Note whether Chrome warns |
| 6 | Settings, "CA certificate", "Install anyway", choose `sidekey-test.crt` | Note whether it can be chosen. Android should refuse it. Check that Trusted credentials, User has no new entry |
| 7 | Tap both links in part 4 | Note which page opens |
| 8 | "Copy results" and paste them here. Then delete the test file and the published page | |

If you have an iPhone at hand, do steps 1, 2, 5 and 8 in Safari too.

### 38.11 For the user to decide

1. **The second scan stays** (recommended), or approval by code with the address-bar check of 38.1, which is weaker.
2. **Publishing the test page,** where, and whether company policy permits it.

### 38.12 Basis, and what is built

Added by the coordinator, not the planner.

- **Basis.** On 26 December 2026 the user forwarded a review of the notes on easier certificate setup as their direction: build the tidy-up with the changes listed at the top of this section's brief (approval on the Mac instead of the second scan, the steps on the Mac, the full fingerprint, the Settings link only after a test on a real phone, selectable search words), and prepare one standalone test page locally without publishing it. No hand-made encryption, no weaker certificate check, and results from a real phone before any design that depends on a hosted page.
- **Not built: approval on the Mac.** 38.1 shows that it cannot be made safe on a plain-HTTP setup page. The direction asked for it, so this is open until the user decides (38.11, point 1). Nothing in tasks E0 to E6 depends on that decision.
- **Built: tasks E0 to E6 of 38.8.**
- **A limit changed.** 38.7 raises the phone page's source limit from 81,920 to 83,968 bytes. The download limit of 32,768 bytes, which is what a phone loads, is unchanged.

---

## 39. Follow-ups 24

I read the committed code for points 1 to 3. I ran nothing. Two small changes follow: **E2b** (point 1) and **E4b** (point 3). Point 2 needs no code.

### 39.1 The three open points

**1. Notice and approvals: change (E2b, `web/phone/app.js`).** The coder's suggestion is right, and is extended to approvals that arrive later. An approval always goes first:

- The notice waits until the connection's first `approvals` event, and while any approval is waiting.
- If one arrives while the notice is open, the notice closes. It comes back once no approval is waiting.
- After a load or a return from being hidden, a waiting approval opens by itself, also over a notice that is still open.
- A notice that the user dismissed stays dismissed.

```js
  // Shows the notice once for each certificate setup, and ends it with the
  // setup. An approval goes first: the notice waits, or closes and comes back.
  function offer() {
    const port = data.state?.setup;
    const waiting = data.approvals.items.length > 0;
    if (offered && (!port || waiting)) {
      const top = layers.at(-1) === offered;
      offered.close(); // does nothing under another layer; asked again when that closes
      if (top || (!port && !layers.includes(offered))) offered = null;
    } else if (port && !offered && !waiting && !fresh && !layers.length && !document.hidden) {
      offered = openPanel('setup', { port });
    }
  }
```
In `arrived()`:
- The condition for opening by itself becomes `fresh && items.length && (!layers.length || layers.at(-1) === offered) && !document.hidden`.
- After `fresh = false;` at the end, call `offer()`.

The other calls of `offer()` stay. This also covers a case nobody reported: a setup that ends while the notice lies under an approval. The present code would then forget the notice and leave it open.

**2. Order of the hub updates: no guard needed.** The wrong order can't happen. `held` is released before `hub.Update`, but `c.mu` is not: all callers of `setWindow` (`Do`, `View`, the timer, `stop`) hold it for the whole call, and `hub.Update` changes the state before it returns. So `prepare` and `cancel` can't overlap.
- **Up to about a second late when the time ends, also after sleep:** acceptable. The setup page itself checks the clock on every request, so an old notice leads nowhere.
- **The moment during `switch`:** acceptable. The plain port already refuses everyone, the old streams are being ended, and nobody can be connected over HTTPS yet.

*Rule 35, new wording so that it says what is true:*
- *Old:* "The notice carries only a port number, and only while a certificate is being set up and its window is open"
- *New:* "The notice carries only a port number, and only while a certificate is being set up and its window is open. **It is withdrawn at once by `cancel`, by the end of `switch`, and within about a second when the time is over**"

`TestRule35` stays as it is.

**3. Button too long: change (E4b, `web/admin/own.js`).** The label becomes **"Install on another phone"**. It is 16 characters shorter, which should save more than the 62 px. No wrapping, for the reason the coder gave.

### 39.2 Readings

| # | Ruling |
|---|---|
| 4 | Accepted. It is useful when the user comes back to the deck's tab |
| 5 | Accepted |
| 6 | Accepted. The QR code on the Mac still leads to the new setup |
| 7 | Accepted. It stays in hand check A, step 4 |
| 8 | Accepted |
| 9 | Accepted |
| 10 | Accepted |
| 11 | Accepted. The warning may be about another phone, so only its own "Done" or a new setup ends it |
| 12 | Accepted |
| 13 | Accepted |
| 14 | Accepted, the 13 s with `-race` included |
| 15 | Accepted. Only the setup handler can call `Opened`, so one check is enough |
| 16 | Accepted. **This corrects 38.9:** `targetAddressSpace` is `'loopback'` for `127.*` and `'local'` for the private ranges. The user's check uses the second |
| 17 | Accepted |
| 18 | Accepted. It belongs there |

### 39.3 Tasks

| Task | Owns | Checks |
|---|---|---|
| **E2b** | `web/phone/app.js` | `make lint-web size-web` (expected about 82,700 of 83,968 source). In Chrome at 360 px against the mock, the cases below |
| **E4b** | `web/admin/own.js` | On view at the normal column width, with "Go back?" armed: both buttons inside the column. If they still don't fit, stop and report the overlap |

Both can run now, together and beside E5. Neither touches a contract, a rule test or an end-to-end test.

*Cases for E2b, with a setup running:*
1. Load with an approval waiting: the approval opens, no notice. Answer it: the notice appears.
2. Load with nothing waiting: the notice appears.
3. An approval arrives while the notice is open: the notice closes, the strip shows the approval. Answer it: the notice returns.
4. Notice open, hide the page, an approval arrives, show the page: the approval opens by itself. Close it unanswered: the notice closes too, and the strip shows the approval.
5. "Not now", then an approval comes and is answered: no notice.
6. The setup ends while an approval lies over the notice. Close the approval: the notice goes as well.
7. The Back button closes one layer at a time in cases 3, 4 and 6, and never leaves the page too early.

**Accept the round:** `make check && make e2e && make app` after E2b, E4b and E5, with the measured sizes in the report.

### 39.4 Hand checks: changed steps

*In A of 38.10,* add after step 1:

| # | Do this | You should see |
|---|---|---|
| 1a | If you have a Claude session open: before tapping anything, let Claude ask for a permission | The notice goes away and the top line shows the request. Answer it: the notice comes back |

*In B of 38.10,* step 7 becomes:

| # | Do this | You should see |
|---|---|---|
| 7 | Tap each of the two links in part 4 (Android only). After each, come back and choose what happened | One choice recorded for each link |

All other steps stay. Two notes for B: type the Mac's address without `http://`. Each try is added to the results, so a second tap does no harm.

### 39.5 Still open for the user

Unchanged from 38.11: whether the second scan stays (recommended), and where, if at all, the test page may be published.

### 39.6 Acceptance, and two notes left open

Added by the coordinator, not the planner.

**Acceptance of the round**, in a `git archive` copy of commit `216e542`, 26 December 2026:

| Check | Result |
|---|---|
| `make check` | exit 0, 21 packages ok |
| `make e2e`, three times | ok each time (16.0 s, 15.2 s, 15.4 s) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | 9,434,834 bytes of 10,485,760 (before the round: 9,434,818) |
| Phone page | 31,624 bytes to download of 32,768; 82,759 of source of 83,968 |
| Setup page | 2,935 bytes to download of 6,144; 6,952 of source of 16,384 |
| Test page | 12,714 bytes, not in the program |

Nothing was tried on a phone. The copy for the user's hand check is `bin/deck-setup`.

**Two notes from E2b, not ruled on.** Neither was seen in a run; both come from reading the code and from how Chrome is known to behave.

1. After "Not now", the notice's layer stays in `layers` until `popstate` arrives. An `approvals` event in that gap of a few milliseconds lets `offer()` forget the dismissal, so the notice could come back once after the approval is answered. Harmless; left as built.
2. Chrome's own Back button can skip history entries that were added before the user tapped anything. The notice, and an approval that opens by itself, add such entries, so Back straight after a load might leave the page. This applies to the code before this round too. It needs a phone: hand check A gets step 1b below.

*In A of 38.10,* add after step 1a:

| # | Do this | You should see |
|---|---|---|
| 1b | Reload the deck's tab, touch nothing, and press the phone's Back button once while the notice is showing | The notice closes and the deck stays. Note it if Chrome leaves the page instead |

---

## 40. Roadmap: six feature areas

Design only. I read the four notes and the current code; I ran nothing. The notes were read through a tool that shortens pages, and nothing in them was tried. So each phase re-reads its key sources before it is designed.

**Closed by the user on 27 December 2026:** 38.11. The pairing scan stays. No approval by code, no public certificate, no hosted page.

### 40.1 Phases and order

| Phase | Content | Why here |
|---|---|---|
| **1** | Permissions per phone, view-only | Everything after it needs it. Uses only what exists. Section 41 |
| **2** | Keyboard shortcuts, stored text, media keys | The biggest missing piece. **Only if** hand test T1 (40.4) passes; otherwise skipped for now |
| **3** | A boundary for several agents, then Codex | Later phases should be written once, for all agents |
| **4** | Git, pull request, checks, last test run | No unstable file format, no system permission |
| **5** | Conversation and usage limits | Last: most sensitive content, least stable sources |

- **Changed from your proposal:** Git comes before history. Everything it reads is documented, and it needs no agent files.
- Phase 2 depends on nothing in 3 to 5. If T1 is settled later, it is built then.
- **Remote access (item 6) needs no code.** Tailscale mode is that feature. What is missing is the user's hand check of 29.7, which was never done, and the company's consent to a VPN on this Mac. A second kind of remote access would not be safer or simpler. One limit stays: own certificate and Tailscale exclude each other, and changing means pairing again.

### 40.2 Rulings for all phases

**1. Permissions.** A phone has a set of rights, chosen on the Mac and checked on the Mac at every request. What isn't granted is refused, and so is anything the program doesn't know.

| Right | Covers | From |
|---|---|---|
| `keys` | Apps, links, sound, lock, copy text, bring a session to the front | Phase 1 |
| `macros` | Macros and Shortcuts, stopping them, their output | Phase 1 |
| `approve` | Seeing and answering agents' requests | Phase 1 |
| `sessions` | Starting and stopping sessions, prompts | Phase 1 |
| `type` | Keyboard shortcuts, stored text, media keys | Phase 2 |
| `read` | Conversations, pull request titles, check names, test output | Phase 5, partly 4 |

- No rights at all is "View only".
- `type` and `read` are **never** part of "Full control". They are off until ticked, for every phone.
- Rules 1 to 37 stay as they are. A right only narrows what a paired phone may do; it never replaces the signature.

**2. Phone page size.** The limit of 32,768 bytes stays for what loads when the deck opens. New screens become separate files in `web/extra/`, loaded with `import()` when first opened.
- Each at most 8,192 bytes to download and 24,576 of source; all together at most 32,768 to download.
- If one doesn't load, the sheet says "Didn't load. Try again."
- If the base page runs full, rarely used sheets (help, output, home screen, setup notice) move there first. The limit is not raised.

**3. Several agents**

| Common | Owned by each agent's adapter |
|---|---|
| Session table and its states, holding a request, time limits, tiers, approval screen, prompts, conversation view, limits view | Reading its events, writing its answer, finding sessions, its settings file (plan, install, uninstall), bringing to front, stopping, starting |

- An adapter states what it can do: approve, deny with a message, "always", stop, start, limits. The phone shows only that.
- `Session` and `Approval` get a field `source` (`claude`, `codex`). `Approval.agent` already means a subagent and stays.
- Claude's hook addresses stay. Others use `/hook/v1/<source>/<event>`.
- Phase 3 first moves Claude behind this boundary with **no change in behaviour**, checked by the existing tests. Codex follows.

**4. Content and connection**

| Content | Plain Wi-Fi | Encrypted |
|---|---|---|
| What is shown today, including commands and diffs of requests | Yes, as accepted earlier | Yes |
| Branch name, counts, passed or failed | Yes | Yes |
| `type` and `read` | **No. No switch to allow it** | If ticked |

Encrypted means own certificate or Tailscale. It is checked per request.

**5. The company Mac: who does what**

| Need | Phase | By whom |
|---|---|---|
| Accessibility permission | 2 | User, in System Settings. The product asks only after a click on the Mac, never because of a phone |
| Signing identity | 2 | User, by hand. `make app` gets an optional name; without it, it signs as today |
| Codex's `hooks.json` | 3 | Product, on a click, with a preview, a backup and removal, as for Claude. The user then trusts it in Codex with `/hooks` |
| `gh` and its login | 4 | User. The product only calls it, never reads or stores a token |
| Claude's status line setting | 5 | Product, on a click, as for hooks |

**Agents** never touch a keychain, a trust setting, or an agent's real settings or session files. They never run a real `claude`, `codex` or `gh` against the user's accounts, and never list other processes' command lines or environments. Tests use stand-ins in temporary folders.

### 40.3 Verdicts

| Item | Verdict |
|---|---|
| **Permissions, view-only** | Build as asked |
| **Shortcuts, stored text** | Build, if T1 passes. Text comes from the editor, not from the phone. Line breaks are refused unless the key has "Press Return at the end". The program can't know that text arrived, so it reports only what it can check |
| **Typing freely from the phone** | Not yet. It would let a phone run any command in a terminal and breaks rule 10. Needs decision 2 |
| **Media keys** | Build with phase 2. Whether they need the same permission is unconfirmed; assume yes |
| **Now playing** | Not yet. There is no public way for all apps. Music and Spotify alone could follow, through undocumented notifications |
| **Codex** | Reduced: sessions, waiting state and approvals through its documented hooks. Left out: joining its background service (experimental) and starting sessions. **Unconfirmed:** whether requests still reach the hook when Codex reviews them itself, now the default for some sessions. T2 settles it |
| **Other agents** | Not yet. Copilot CLI and opencode are next. Gemini CLI and the former Cursor CLI can block but not approve. Aider has no hooks |
| **Git status** | Build as asked, only in folders where an agent session already runs, never with a lock. No fetch, so "behind" is as of the last one |
| **Pull request, checks** | Build with one `gh` call per branch. Off until switched on. GitHub only. Left out: logs, merging, pushing |
| **Test results** | Reduced: the last test command an agent ran, passed or failed, with its age. Not "all tests pass", because the result of a piped or background command is unreliable |
| **Conversation** | Reduced: from the hooks we already receive, since the program started, kept in memory only, last 50 entries per session. Left out: older conversation, because the file format is internal and may change with any release |
| **Usage limits** | Claude: through its status line, by wrapping the user's present command. Codex: from its session file, shown as unknown if unreadable. Always with the reading's age. No unpublished address is ever called |

### 40.4 What only the user can settle

| # | Decision | My recommendation | Blocks |
|---|---|---|---|
| 1 | May Sidekey get the Accessibility permission on this company Mac, and may you create a signing identity? It would be able to type into any app | Yes if IT agrees; do T1 first | Phase 2 |
| 2 | Should a phone be able to type any text, not only stored text? | Not now | Part of phase 2 |
| 3 | Do you use Codex, and may Sidekey add its hooks to Codex's settings? | Only if you use it. Otherwise phase 3 shrinks to the boundary | Phase 3 |
| 4 | May Sidekey ask GitHub about your branches, with your `gh` login? | Yes, as a switch that is off at first | Part of phase 4 |
| 5 | Does company policy allow agents' conversations on your personal phone? | Ask first | Phase 5 |
| 6 | May Sidekey wrap your present Claude status line? | Yes; it shows the change first and can undo it | Limits in phase 5 |
| 7 | Typing and conversations only over an encrypted connection? | Yes | Phases 2 and 5 |

**None of them blocks phase 1.**

**T1, now, two minutes.** System Settings, Privacy & Security, Accessibility. Click +, choose Sidekey, and switch it on.
- Note whether it is refused, wants an administrator's password, or just works. Then remove the entry again. Nothing uses the permission yet.
- Whether a self-made signing identity then keeps the permission across new builds is unconfirmed. It is tested at the start of phase 2.

**T2, at the end of phase 3.** One real Codex session: does a request reach the phone, and does the answer count?

### 40.5 Size budget

| Phase | Binary, at most | Base page, download | Extra files, download |
|---|---|---|---|
| Now | 9,434,834 | 31,624 | none |
| 1 | + 25,000 | + 350 | none |
| 2 | + 80,000 | + 300 | none |
| 3 | + 100,000 | + 150 | none |
| 4 | + 100,000 | + 200 | 6,000 |
| 5 | + 100,000 | + 100 | 8,000 |
| **Sum** | **9,840,000 of 10,485,760** | **32,724 of 32,768** | **14,000 of 32,768** |

The base page would end with 44 bytes left, so phase 2 starts by moving the rarely used sheets out. A phase that passes its own line stops and reports.

---

## 41. Phase 1: what each phone may do

### 41.0 Decisions in short

| # | Decision | Reason |
|---|---|---|
| 1 | Four rights: `keys`, `macros`, `approve`, `sessions`. None = view only | They match how much harm each can do |
| 2 | Phones paired before keep all four | Nobody loses anything by updating |
| 3 | A new phone gets "Full control" or "View only", chosen on the Mac **before** the code is shown and tied to that code | The phone has no say |
| 4 | Keys a phone may not use look unavailable; the Mac refuses them anyway | The look is help, not protection |
| 5 | A change ends the phone's stream, and it reconnects with the new rights | One path, effective at once |
| 6 | Claude waits only for a phone that may answer | Otherwise a view-only phone would hold Claude up for nothing |

**What every phone sees, view-only included:** the deck and its labels, which apps run, sound state, names and states of sessions and macros. **Not without the right:** the text of requests, the output of macros.

### 41.1 Contracts

*New `internal/model/access.go`:*
```go
const (
	MayKeys     = "keys"
	MayMacros   = "macros"
	MayApprove  = "approve"
	MaySessions = "sessions"
)

// FullControl returns all rights, in this order.
func FullControl() List[string]
// Allows reports whether may contains need. An empty or unknown need is never allowed.
func Allows(may List[string], need string) bool
// ValidMay reports whether may is not nil, holds only known rights and none twice.
func ValidMay(may List[string]) bool
// NeedOf returns the right an action type needs, "" for page and profile, which
// the phone handles itself. ok is false for an unknown type.
func NeedOf(action string) (need string, ok bool)
```

| Action type | Right |
|---|---|
| `ActApp`, `ActURL`, `ActSystem`, `ActClipboard` | `keys` |
| `ActMacro`, `ActShortcut` | `macros` |
| `ActClaudeNew`, `ActClaudePrompt` | `sessions` |
| `ActClaudeApprovals` | `approve` |

*Changed types:*
```go
Device.May      List[string] `json:"may"`
DeviceView.May  List[string] `json:"may"`
HelloDevice.May List[string] `json:"may"`
KeyView.Need    string       `json:"need"` // the right this key needs, or ""

type PairOfferRequest struct { May List[string] `json:"may"` }
type DeviceUpdate struct { // exactly one is given
	Name *string       `json:"name"`
	May  *List[string] `json:"may"`
}
```

**Routes on the editor's port**

| Route | Change |
|---|---|
| `POST /admin/pair` | Body `PairOfferRequest`. An **empty body** means full control, as before. A body with missing or invalid `may`: 400 |
| `PATCH /admin/devices/{id}` | Body `DeviceUpdate` instead of `RenameRequest`. None or both given, or invalid `may`: 400. Order for `may`: save, then end the streams with `Hub.Kick`, even if nothing changed |
| `GET /admin/devices` | With `may` |

**Phone port.** No new route or field in a request.

| Request | Right |
|---|---|
| `POST /api/press` | By the key's action, from the same configuration that is then run |
| `POST /api/session`: `jump` | `keys` |
| `POST /api/session`: `stop`, `prompt`, `ack` | `sessions` |
| `POST /api/approval` | `approve` |
| `POST /api/run/cancel`, `GET /api/run` | `macros` |
| `GET /api/events`, `POST /api/unpair` | none |

- Refusal: 403, code `forbidden`, "Not allowed on this phone".
- Order for a press: unknown key 404, then the right, then "Hold to run".
- An unknown session operation stays 400. An action type for which `NeedOf` isn't `ok` is refused with 403.

**Code**
- `actions.Press(ctx, keyID, held, may)` and `actions.Session(ctx, r, may)` check the right themselves. `BuildLayout` sets `Need`.
- `httpd` reads `Store.May(device)` once per request, after the signature.
- **Stream:** before each `approvals` event, `httpd` reads the rights again. Without `approve` it sends the same `rev` with an empty list.
- `store`: `May(id) List[string]` (none for an unknown phone) and `SetDeviceMay(id, may) (found bool, err error)`.
- `auth.Pairing`: `New(may)` keeps the rights with the offer. `Complete` returns `(key, may, err)`, and the phone is stored with that `may`.
- `hub.Devices() []string`: the device of each open stream.
- `cmd/deck`: `approvers()` counts open streams whose device has `approve`. The broker gets it as `Phones`, and `phonesChanged` passes it to `PhonesChanged`. The roster poll, the menu and staying awake go on counting every phone.

**`devices.json` becomes version 2.**
- Version 1 is read as before, and every phone in it gets full control. The next write saves version 2.
- In version 2, a missing `may` means no rights. An unknown name is kept in the file and grants nothing, so a later version's right survives.
- An **older copy** of the program refuses to start on such a folder, as it does for any newer file.

### 41.2 The editor (Phones page)

**Before the code,** above "Show code": label "A new phone gets", a choice with "Full control" (preset) and "View only".
- Changing it while a code is on screen takes the code back.
- The code shown by itself after a certificate switch uses the present choice.
- After pairing with "View only": "iPhone is connected. It can only view."

**In the list,** a second line under each phone, with the button "Change…":

| Rights | Text |
|---|---|
| All four | "Full control" |
| None | "View only" |
| Others | The short names, separated by commas, first letter capital: "Press keys, answer Claude" |

**"Change…" opens under the row:**

| Tick box | Short name | Dim text |
|---|---|---|
| "Press keys" | press keys | "Open apps and links, sound, lock, copy text, bring a session to the front" |
| "Run macros and shortcuts" | run macros | "They can run commands on this Mac. Includes stopping them and seeing their output" |
| "Answer Claude" | answer Claude | "See and answer Claude's requests, with the commands and changes in them" |
| "Manage sessions" | manage sessions | "Start and stop sessions, send prompts" |

- Below, dim: "Every phone sees the deck, which apps run, and the names and states of sessions."
- Buttons: "Save", "Cancel", and as plain buttons "Tick all", "Untick all".
- "Save" sends one `PATCH`, closes the box and reloads the list. An error shows in the row, and the box stays open.
- Only one box is open at a time. Reloading the list for another reason keeps an open box and its ticks.

### 41.3 The phone

- `can(need)` in `app.js`: `!need || data.hello.device.may.includes(need)`. It is passed to `createDeck` and `mountSession`.
- **Key without the right:** in `look()`, last: `fill: 'well'`, `lamp: 'none'`, words "not allowed". `disabled` already follows from `well`.
- **Session sheet:** "Bring to front" only with `keys`; "Send a prompt" and "Stop" only with `sessions`. With neither, one line: "This phone can only view." `ack` is sent only with `sessions`.
- Session tiles look the same for everyone. "Approve?" tells a view-only phone that somebody is needed.
- After a change on the Mac, the phone reconnects by itself, and the keys change.

### 41.4 Rules

Rules 1–37 are unchanged.

| Rule | Statement | Test |
|---|---|---|
| **38** | Every action a phone asks for needs the right listed in 41.1, checked on the Mac at that request. Without it: 403 and no effect. An unknown kind of action is refused | `TestRule38`, `internal/httpd`: every request and every action type, with each right alone, with none and with all |
| **39** | The text of a request goes only to phones with `approve`, macro output only to phones with `macros` | `TestRule39`, `internal/httpd`: two streams at once, only one with the right |
| **40** | A change of rights ends the phone's streams within 1 s, and the next request follows the new rights | `TestRule40`, `internal/httpd` |
| **41** | A phone can't choose or change its rights. They come from the code made on the Mac, or from the editor | `TestRule41`, `internal/httpd`: `PairRequest` has only `name` and `pairId`; an added `may` gives 400; a "View only" code gives a phone without rights |
| **42** | Claude is held only while a phone that may answer is connected | `TestRule42`, `cmd/deck`: view-only alone, both, then the other leaves, then the right is taken away |
| **43** | A missing or unknown right in the file grants nothing. A version 1 file gives each phone full control | `TestRule43`, `internal/store` |

### 41.5 Sizes, estimated before building

| | Now | Expected | Limit |
|---|---|---|---|
| Binary | 9,434,834 | below 9,455,000 | stop and report above 9,460,000 |
| Phone page, download | 31,624 | about 31,900 | 32,768 |
| Phone page, source | 82,759 | about 83,400 | 83,968 |

If the source limit is hit, the line "This phone can only view." goes first. After that, stop and report.

### 41.6 Tasks

| Task | Owns | Needs |
|---|---|---|
| **G0** Contracts | `internal/model/*` with its test data (`hello.json` with all rights, `layout.json` with `need`). `RenameRequest` stays for now | nothing |
| **G1** Store, pairing, hub | `internal/store/*`, `internal/auth/*`, `internal/hub/*` | G0 |
| **G2** Servers | `internal/actions/*`, `internal/httpd/*` | G1 |
| **G3** Program | `cmd/deck/*` | G2 |
| **G4** Editor and mock | `web/admin/phones.js`, `web/admin/admin.css`, `cmd/mockdeck/*` | G0 |
| **G5** Phone | `web/phone/{app,deck,session}.js` | G0 |
| **G6** End-to-end | `test/e2e/*` | G3 |
| **G0b** | `internal/model/admin.go`: remove `RenameRequest` | G2, G4 |

Order: G0; then G1, G4 and G5 together; then G2; then G3 and G0b; then G6. `make check` is red between G1 and G3, because signatures change. That is expected.

**Checks**
- **G0:** `go test ./internal/model`. A test goes through all action types, so a new one can't be added without a right.
- **G1:** rule 43; `Complete` returns the offer's rights; `SetDeviceMay` changes nothing if the file can't be written.
- **G2:** rules 38 to 41. All older rule tests pass; only their helper that adds a phone now gives full control. A 403 doesn't count as a failed signature (rule 8).
- **G3:** rule 42 and all older tests.
- **G4:** the mock gets `-may full|view|<rights with commas>`, default `full`, for its paired phone: `hello`, an empty approvals list and 403 as in the program. It also handles `PATCH` and the offer's rights. In Chrome: every text of 41.2, one box at a time, no overflow of the column.
- **G5:** `make lint-web size-web`. In Chrome at 360 px against the mock with `full`, `view`, `keys` and `approve`: every key kind, the session sheet, no error in the console.
- **G6:**
  - `TestViewOnly`: pair with a "View only" code. A press, a macro and a session operation each give 403 and nothing happens. With only this phone connected, a request goes back to the computer without waiting. With a second, full phone, that one gets the request and the first gets an empty list.
  - `TestRightsChange`: `PATCH` ends the stream; after reconnecting, `hello` has the new rights and the press works.
  - `TestOldDevices`: a paired phone, program stopped, file set back to version 1 without `may`: the phone still works fully, and the file becomes version 2 at the next write.
- **Whole:** `make check && make e2e && make app`, with the measured sizes in the report.

**All agents:** never start or stop the user's copy. Never use ports 47800–47804 or `/tmp/deck-try`. No key or certificate text in any file or report. No trust setting. Never list other processes' command lines or environments. Do nothing for later phases. A blocked tool call means stop and report.

### 41.7 Hand check by the user

Before starting: older copies of Sidekey will refuse to start on this data folder afterwards. That is intended.

| # | Do this | You should see |
|---|---|---|
| 1 | Quit Sidekey, start the new copy, open the Phones page | Your phone is still there, with "Full control" |
| 2 | Press a few keys and answer one Claude request on the phone | Works as before |
| 3 | "Change…", untick "Run macros and shortcuts", "Save" | The phone reconnects by itself. Macro keys look unavailable, the others work |
| 4 | "Change…", "Untick all", "Save" | The list says "View only". All keys that do something on the Mac look unavailable; changing pages still works |
| 5 | Let Claude ask for a permission | It asks in the terminal straight away. The phone's session tile says "Approve?" but shows no text of the request |
| 6 | Tap that session on the phone | "This phone can only view." |
| 7 | "Change…", "Tick all", "Save" | Everything works again |
| 8 | If you have a second phone or a tablet: choose "View only", "Show code", scan. Then let Claude ask again | "… is connected. It can only view." Only the first phone shows the request |

**Please also do T1** of 40.4 when it suits you. Its result decides whether phase 2 or phase 3 comes next.

---

## 42. Follow-ups 25

I read the committed code of G0 to G5. I ran nothing. Three small tasks follow (H1 to H3), all outside `cmd/deck` and `test/e2e`, so they can run now beside G6.

### 42.1 Size (A1)

**This phase is accepted at 9,484,386 bytes.** The size is explained, and 1,001,374 bytes are left. Stopping to report was right. My estimate ignored that the file grows in steps of 16,384 bytes.

**From now on, budgets are given in steps of 16,384 bytes,** and a phase stops and reports only when it passes its own line. This replaces the binary column of 40.5:

| Phase | At most | Highest total |
|---|---|---|
| 1 (built) | | 9,484,386 |
| 2 | 8 steps | 9,615,458 |
| 3 | 8 steps | 9,746,530 |
| 4 | 8 steps | 9,877,602 |
| 5 | 8 steps | 10,008,674 |

The limit of 10,485,760 stays. H1 to H3 may add one step. The phone columns of 40.5 stay, but only 945 bytes of download and 615 of source are left, so phase 2 does start by moving the rarely used sheets out.

### 42.2 Changes (B)

**2. A code taken back must stop working: change (H1, H2).**
- *H1:* `func (p *Pairing) End(id string)` ends an offer that is not used yet, as `New` does with the previous one. An unknown or used ID changes nothing.
- *H1:* new route `DELETE /admin/pair?id=<pairId>`: `End`, then the same answer as `GET /admin/pair` (200, `PairStatus`: `expired`, or `paired` with the phone if it was quicker).
- *H2,* in `phones.js`:
  - `resetCode()` notes first whether a code is on screen and not expired. If so, it sends the `DELETE` after hiding it. This covers the changed choice and the switch of the connection.
  - Answer `paired`: show the usual "… is connected." line. In every case, reload the list.
  - The request fails: "The old code may still work for up to 2 minutes" in the code's error line.
  - In `newCode()`, an answer that comes too late (`!alive || mine !== asked`) also gets a `DELETE`. Its failure is ignored, because that code was never shown.
  - Leaving the page still doesn't end a code, so a phone that has just scanned it can finish.
- The mock gets the same route.

| Rule | Statement | Test |
|---|---|---|
| **44** | A code that the editor takes off the screen, because the choice or the connection changes, stops working at once | `TestRule44`, `internal/httpd`: after `DELETE`, pairing with that code gives 401 and no phone is stored; `DELETE` without the editor's token gives 401 and ends nothing |

**3 and 5. The look of keys a phone may not use: change (H3).** My rule in 41.3 was wrong. It turned the lamp off, although 41.0 promises that a view-only phone sees which apps run and how macros are doing. New rule: **the state stays visible, only the key itself looks unavailable.**
- `deck.js`, last line of `look()`: `if (!can(key.need)) set({ fill: 'well', holdable: false, words: view.words ? `${view.words}, not allowed` : 'not allowed' });`. Lamp, label and symbol stay as the state says.
- So the running step and the 3 s failure text on a macro key are right as built.
- `app.css`: `.key[data-fill="well"] .art img { opacity: 0.35; filter: grayscale(1); }`

**4. Wrong sentence: change (H3, `session.js`).** The text becomes **"This phone can't change anything here."** It is true for every phone that sees it. The condition stays.

**6. Wrong message when `approve` is taken away: change (H3, `app.js`).**
- On `hello`, if an approval is open and `!can('approve')`: `approval.layer.close()`.
- In `arrived()`, update the open approval only if `can('approve')`. `hello` always comes before `approvals`, so the false message no longer appears.

**7. A later version's right: accepted as built,** and 41.1 is corrected. Saving in the editor replaces the whole list. If someone chooses "View only", nothing hidden may come back with a later version. *New text for 41.1:* "An unknown name grants nothing. It survives other changes to the file, but not a change of this phone's rights in the editor."

**8. The 5 s: accepted.** A phone that reconnects must not lose a request, and changing rights itself causes a reconnect.

### 42.3 Readings (C)

| # | Ruling |
|---|---|
| 9 | Accepted. Phase 2 separates "all known rights" from "Full control" |
| 10 | Accepted |
| 11 | Accepted |
| 12 | Accepted. Nothing runs a second time |
| 13 | Accepted. It is a state, not output |
| 14 | Accepted. Showing the session is part of sending a prompt |
| 15 | Accepted |
| 16 | Accepted, without a further test |
| 17 | Accepted, the lost focus included. The list reloads only after pairing or removing a phone |
| 18 | Accepted |

### 42.4 Tasks

| Task | Owns | Checks |
|---|---|---|
| **H1** | `internal/auth/{pairing,pairing_test}.go`, `internal/httpd/{admin,rules_test}.go` | Rule 44. `End` after use leaves the phone paired. All older tests |
| **H2** | `web/admin/phones.js`, `cmd/mockdeck/*` | In Chrome: change the choice with a code on screen; change it while a code is on its way; with an expired code (no request sent); with the mock stopped (the error text) |
| **H3** | `web/phone/{app,deck,session}.js`, `web/phone/app.css` | `make lint-web size-web`: about 83,650 of 83,968 source. In Chrome at 360 px with `view`, `approve` and `macros`: pale icons, lamps of running apps visible, the new sentence. Taking `approve` away with a request open closes the screen without a message |

H2's page needs H1's route in the real program, but its check runs against the mock. No contract type changes.

**Accept the phase:** `make check && make e2e && make app` after G6 and H1 to H3, with the measured sizes in the report.

### 42.5 Hand check of 41.7: changed steps

| # | Do this | You should see |
|---|---|---|
| 3 | "Change…", untick "Run macros and shortcuts", "Save" | The phone reconnects by itself. Macro keys are dimmed and don't react; the others work |
| 4 | "Change…", "Untick all", "Save" | The list says "View only". Keys are dimmed, with pale icons, but you still see which apps run. Changing pages still works |
| 6 | Tap that session on the phone | "This phone can't change anything here." |

*New, after step 7:*

| # | Do this | You should see |
|---|---|---|
| 7a | "Full control", "Show code". Don't scan it, but take a photo of it with another device. Change the choice to "View only", then scan the photo with the phone | "This code has expired. Click New code on the computer and scan again." No new phone in the list. Your phone's old pairing stays; open the deck's normal address again |

All other steps stay.

### 42.6 Acceptance of phase 1, and notes left open

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `fd0562f`, 27 December 2026:

| Check | Result |
|---|---|
| `make check` | exit 0, 21 packages ok |
| `make e2e`, three times | ok each time (16.7 s, 16.1 s, 16.3 s) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | 9,484,402 bytes of 10,485,760 (accepted in 42.1 at 9,484,386; H1 to H3 added 16 bytes) |
| Phone page | 31,950 bytes to download of 32,768; 83,679 of source of 83,968 |
| Setup page | 2,935 and 6,952, unchanged |

Rules 38 to 44 each have their numbered test. Nothing was tried on a phone. The copy for the user's hand check (41.7 with the changes of 42.5) is `bin/deck-rights`. Older copies refuse this data folder once the new copy has written the device file.

**Notes from H1, H2, H3 and G6, not ruled on.** They go to the planner with the next phase.

1. (H1) For a moment during pairing, the offer is marked used but the phone is not stored yet. A `DELETE` in that moment answers `expired`, and the editor's single reload of the list could miss the phone until the list is loaded again.
2. (H2) If "New code" itself fails, the editor hides the old code without ending it, and a later change of the choice sends nothing. The old code could then work for the rest of its two minutes. The request goes to this Mac only, so it fails when the program is not running, and then no code works either.
3. (H2) In the own-certificate step views the pairing section is hidden, so a line set there by the `DELETE` is not visible until those views end, and the automatic new code after a switch clears the error line.
4. (H2) The mock answers 404 for an unknown offer where the program answers `expired`, and its pretend phone counts as having used a code 5 s after it was made.
5. (H3) A view-only phone's Approvals key is read aloud as "Approvals, nothing waiting, not allowed", although a session tile may say "Approve?". While a key shows a temporary label, such as a failed macro's text, its spoken name has no "not allowed". The new CSS rule greys image icons only; a colour emoji used as a key's text would probably keep its colour.
6. (G6) "A session operation" in `TestViewOnly` is `stop` on a background session. "The next write" in `TestOldDevices` is the phone's first stream after the restart, which records when it was last seen; a press does not write the file.

---

## 43. Phase 3: a boundary for several agents, and Codex

Design only. I read the present code and, for Codex, its own documentation and source on 27 December 2026. I ran no agent and tried nothing. "Checked" and "not checked" are used as in 32.3.

### 43.0 Notes of 42.6

| # | Ruling |
|---|---|
| 1 | Accepted. The phone is in the list at the next load |
| 2 | Accepted. If the request can't reach the program, no code works |
| 3 | Accepted |
| 4 | Accepted |
| 5 | **Change** (K7): an Approvals key without the right is read as "Approvals, not allowed". "Nothing waiting" could be false. The other two points are accepted |
| 6 | Accepted |

### 43.1 Decisions in short

| # | Decision | Reason |
|---|---|---|
| 1 | The part that holds requests moves to a new package `internal/agent`. Claude becomes its first adapter | Codex is then the second, not a special case |
| 2 | Claude's present answers and events are **recorded before** the move and compared after it | "Tests pass" alone doesn't show that nothing changed |
| 3 | Codex is connected through its documented hooks only | Stable, needs no other program |
| 4 | Every Codex request needs a hold | Codex asks when it wants to go beyond its usual limits |
| 5 | A Codex request is always "phone first, 45 s". "Both at once" isn't possible | Codex shows no prompt while a hook runs |
| 6 | Stopping, "always" and "deny and stop" are not offered for Codex | It has no working answer for them |
| 7 | A setting lets Codex show sessions only, without asking the phone | The hook runs **before** Codex's own review, so the phone would be asked more often than Codex would ask a person |

### 43.2 What is known about Codex

*Sources: `learn.chatgpt.com/docs/hooks`; `github.com/openai/codex`, `main`, and tag `rust-v0.180.0` where noted.*

| Fact | Status |
|---|---|
| Events: SessionStart, SessionEnd, SubagentStart, SubagentStop, PreToolUse, PermissionRequest, PostToolUse, PreModelRequest, PostModelRequest, PreCompact, PostCompact, UserPromptSubmit, Stop, Interrupt. No notification and no failure event | Checked, documentation |
| Input of PermissionRequest: `session_id`, `transcript_path`, `cwd`, `hook_event_name`, `model`, `permission_mode`, `turn_id`, `tool_name`, `tool_input`; for a subagent also `agent_id`, `agent_type`. A subagent uses its parent's session ID | Checked, generated schema |
| Allow: `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`. Deny: `"behavior":"deny","message":"…"`. Empty output: no decision | Checked, documentation and `permission_request.rs` |
| `updatedInput`, `updatedPermissions` and `interrupt: true` must not be sent; they fail | Checked, schema. The answer schema of 0.180.0 and `main` is the same file |
| **The hook runs before Codex's own review and before the user's prompt.** Allow and deny count directly; without a decision, the review or the prompt follows | **Checked, `approvals.rs` at 0.180.0.** This settles the open question of 40.3 on paper. T2 confirms it in practice |
| If company rules demand a person, an allow from a hook isn't enough, and Codex still asks | Checked, same file |
| Kinds of request: `Bash` with `command`, `description`, sometimes `sandbox_permissions`; network access as `Bash` with the description `network-access <target>`; `apply_patch` with the patch in `command`; MCP tools with their arguments; `write_stdin`; `request_permissions` with `reason`, `permissions` | Checked, same file |
| Time limit 600 s unless set; Interrupt and SessionEnd at most 3 s | Checked, documentation |
| Hooks are read from `$CODEX_HOME/hooks.json`, else `~/.codex/hooks.json`. Same shape as Claude's `hooks` section. Unknown fields at the top level are refused | Checked, documentation and `hook_config.rs` |
| **Each new or changed hook is skipped until the user trusts it with `/hooks`.** The trust is noted in `config.toml` | Checked, documentation and source |
| A hook runs through the user's login shell, with the environment of the Codex process | Checked, `command_runner.rs`, `registry.rs` |
| `async` hooks don't hold Codex up and can't answer | Checked, documentation |
| SessionEnd also runs after 30 idle minutes without a connected client | Checked, documentation |
| Company rules in `/etc/codex/requirements.toml` or managed preferences of `com.openai.codex` can block added hooks | Checked, documentation and `macos.rs` |
| Whether "Bring to front" finds the right window. Codex usually runs in a shared background process, which may have no window above it | **Not checked.** T2 |
| Whether hooks also run for `codex exec` and the editor extension | Not checked, not claimed |

**A Codex session, as we see it:** known by `session_id`, tied to a folder by `cwd`. Codex sends no name and no terminal.

**Left out:** the background service (experimental); starting and stopping sessions; questions Codex asks in the terminal (no event for them); history and limits (phase 5).

### 43.3 Phase 3a: the boundary

**New packages**

| Package | Content | From |
|---|---|---|
| `internal/agent` | Holding, time limits, grace, list, checking a decision, `visible`, cutting long texts | `claude/{broker,visible}.go`, the common part of `hook.go` and `approval.go` |
| `internal/hookfile` | Planning, writing, backing up and removing hooks in a JSON file | `claudecli/{install,jsonspan}.go` |

**Stays in `internal/claude`:** reading Claude's payload, building its requests, tiers, answers, flags. **Stays in `claudecli`:** the program itself, the roster, Claude's list of events and its command text.

```go
package agent

type Event struct { Source, SessionID, Cwd, Name, AgentID, Entry string; Pid int; Detail string; Background bool }

type Can struct{ Always, Stop, Race bool } // Stop: a running session, and "deny and stop"

type Request struct {
	Approval model.Approval // without ID, source, session, project and times
	Allow    func() []byte
	Always   func(index int) ([]byte, bool)
	Answer   func(answers map[string]string) ([]byte, bool)
	Deny     func(message string, stop bool) []byte // "" = the adapter's own text
}

type Call struct {
	Event   Event
	Tool    string
	Hash    [sha256.Size]byte
	Race    bool // held in race mode whatever the setting says
	// Request is nil if this is no permission request, or one to give back at once.
	Request func(name, project string) (Request, bool)
}

type Adapter interface {
	Source() string
	Can() Can
	Parse(event string, body []byte, h http.Header) (Call, bool) // false: 400
	StopReply(after bool) []byte // nil if it can't stop
}

func (b *Broker) HandleHook(w http.ResponseWriter, r *http.Request, source, event string)
```
- `Options` gets `Adapters []Adapter`, and `Hold func(source string) string`.
- `Event.Name` keeps today's words (`UserPromptSubmit`, `Stop` …). Another adapter translates its events into them.
- Order inside a request stays: event out, hold mode, phones, describe, build, list, wait.
- `hookfile`: `Event{Name, Matcher, Command, Status string; Timeout int; Async bool}`; `PlanInstall(path, mark, events)`, `Install`, `Uninstall(path, mark)`, `Status(path, mark)`. Claude's functions in `claudecli` stay as thin wrappers with the same signatures.
- `sessions.Table`, `actions` and `httpd` use `agent.Event` and `agent.Broker`. Nothing else changes in them in 3a.

**Proof that nothing changed for Claude**
1. **Before the move (K0):** `TestRule48` sends all 18 hook test files through the real editor port with a phone connected, and answers each request in every way it allows. It records the reply bytes, the approvals and the sessions in `internal/httpd/testdata/boundary/`. Random IDs, times, ports and paths are replaced by fixed words.
2. **After the move (K1):** the same test passes with the files untouched.
3. The existing tests move with their code. Only imports, package names and the construction of the broker may change, never an expected value. The coder lists every other changed line of a test in the report.
4. `make e2e` passes with no change in `test/e2e`.

### 43.4 Phase 3b: contracts

```go
// model
const ( SourceClaude = "claude"; SourceCodex = "codex" )
Session.Source  string `json:"source"`
Approval.Source string `json:"source"`
Approval.Stop   bool   `json:"stop"` // "deny and stop" is possible
Settings.Codex  CodexSettings `json:"codex"`
type CodexSettings struct { Ask bool `json:"ask"` } // ask the phone; false: sessions only

type CodexStatus struct {
	Found     bool   `json:"found"`     // the Codex folder exists
	Installed bool   `json:"installed"`
	Seen      bool   `json:"seen"`      // a hook has called since the program started
	Policy    string `json:"policy"`    // ok | managed | blocked
	Both      bool   `json:"both"`      // config.toml has hooks too
}
```
- **Configuration version 2.** The step from 1 to 2 adds `settings.codex.ask = true`; the default is true as well. Older copies refuse the folder, as they already do because of the device file.
- `TestRule48` now expects `source` = `claude` and, for approvals, `stop` = true, and nothing else.

**Routes on the editor's port**

| Route | Meaning |
|---|---|
| `POST /hook/v1/codex/<event>` | Codex's hooks, with the same `X-Deck-Hook` token. Claude's addresses stay |
| `GET /admin/codex` | `CodexStatus` |
| `POST /admin/codex/plan` | No body. Answer as for Claude (`ClaudePlan`) |
| `POST /admin/codex/install` | `InstallRequest`. A plan made for the other agent gives 409 |
| `POST /admin/codex/uninstall` | No body; `UninstallResponse` |

**The Codex folder:** flag `-codex-home` (only with `-dev`), else `$CODEX_HOME`, else `~/.codex`. In developer mode without the flag, and for any path inside the real folder: "Not available in developer mode".

**`Policy`:** `blocked` if `requirements.toml` has a line `allow_managed_hooks_only = true`; else `managed` if that file or `/Library/Managed Preferences/com.openai.codex.plist` exists; else `ok`. **`Both`:** `config.toml` has a line starting with `[[hooks.`. The product only reads these files.

### 43.5 The Codex adapter (`internal/codex`)

**Installed hooks**

| Event | Matcher | Limit | Runs |
|---|---|---|---|
| PermissionRequest | `*` | curl 55 s, hook 60 s, status text "Checking your phone" | Codex waits |
| SessionStart, UserPromptSubmit, Stop | | curl 3 s, hook 5 s | `async` |
| PostToolUse | `*` | curl 3 s, hook 5 s | `async` |
| Interrupt, SessionEnd | | curl 2 s, hook 3 s | Codex waits |

The command is Claude's with the address `/hook/v1/codex/<event>` and without the `X-Deck-Entry` header. Its text depends only on the port and the token file, so the user's trust lasts across updates of Sidekey unless we change the text.

**Sessions**
- ID: `codex/` + `session_id`, so it can never meet a Claude session.
- Name: the folder's name; a second session in the same folder gets " 2", and so on. Project line: **"Codex"**.
- States: prompt → working; Stop → done; Interrupt → idle; a request given back → "At computer" until the next event.
- The roster, its absence rule and the takeover of a slot by process apply only to Claude. The shared background process would otherwise merge all Codex sessions.
- A Codex session disappears at SessionEnd, or 2 hours after its last event.
- Codex events don't trigger a roster poll.

**Requests.** Tier always `hold`. Any field not listed, or of another type, shows the whole input as JSON.

| Request | Title | Body |
|---|---|---|
| `Bash` | "Run a command" | Command |
| `Bash`, `sandbox_permissions` = `require_escalated` | "Run a command outside the sandbox" | Command |
| `Bash`, description starts with `network-access ` | "Allow network access" | Command |
| `apply_patch` | "Change files" | Diff |
| `request_permissions` | "Give more permissions" | JSON |
| `write_stdin` | "Type into a running command" | JSON |
| `mcp__…` | as for Claude | JSON |
| Anything else | "Use <name>" | JSON |

- Reason: `description`, or `reason` for `request_permissions`.
- **Patch to diff:** `*** Update File: x` → `@ x`; `*** Add File: x` → `@ x (new)`; `*** Delete File: x` → `@ x (deleted)`; `*** Move to: y` → `@ moved to y`. Lines with `+`, `-` or a space stay. `@@ …` and `*** End of File` get a space in front. Begin and end marks are dropped. If any line fits none of these, or the marks are missing, the whole patch is shown as JSON.
- **Answers:** exactly the two of 43.2. Deny without a text: "Denied from phone". Everything else is an empty body.
- `Can`: all false. `always` is empty, `stop` false.
- With `ask` off, a request is given back at once, and the session's state doesn't change.

**On the phone's side of the program**
- `stop` for a Codex session: "Stop it at the computer" (501, as already defined). `CanStop` is false.
- `jump` works as for Claude. If no window is found: "Open it at the computer".

### 43.6 The editor

New page "Codex" after "Claude" (`web/admin/codex.js`), same layout and parts as the Claude page, without the choice of projects.

| State | Text |
|---|---|
| Folder missing | "Codex wasn't found on this computer." |
| Blocked | "Codex settings on this computer don't allow added hooks." |
| Managed, not installed | "Your company manages Codex settings on this computer. Check with IT before turning this on." |
| Off | "Codex isn't connected." Button "Show what will be added" |
| Plan | Path, events and new text as for Claude, then: "After this, Codex asks you to trust these hooks. Until you do, it ignores them." Buttons "Copy", "Cancel", "Turn on" |
| Just added | "Added. A backup is at …" (without the second sentence if there was no file) |
| Installed, not seen | "The hooks are in place, but Codex hasn't called yet. In Codex, type /hooks, look at the entries for %NAME% and trust them. Then send a prompt." |
| Installed, seen | "Codex is connected. Its requests appear on your phone while the deck is open." |
| `both` | "Codex's config.toml has hooks too. Codex uses both and shows a warning at the start." |
| Turned off | "Removed. Codex may keep a note that you trusted the hooks. It has no effect." |

*Under it, while installed,* two choices:
- "Ask the phone first, for 45 seconds"
- "Only show sessions"
- Dim: "Codex can review some requests by itself. With the first choice, your phone is asked before that review."

While "not seen" shows, the page asks again every 2 s.

**Texts that change because there are two agents**

| Where | New |
|---|---|
| Phones page, right `approve` | "Answer requests"; short "answer requests"; dim "See and answer Claude's and Codex's requests, with the commands and changes in them" |
| Menu and Settings | "Answer at the computer" |
| Layout editor, empty sessions page | "This page fills itself with your sessions." |

**The rights** of phase 1 apply unchanged to every agent. No right is per agent.

### 43.7 The phone

- A Codex tile looks like any other; its last line says "Codex".
- `approval.js`: "Codex says: …" for `source` `codex`. Holding "Deny" does something only if `item.stop`.
- `deck.js`, `panels.js`: "No Claude sessions" → "No sessions". "Turn on Claude in the editor on your computer." → "Connect Claude or Codex in the editor on your computer." Plus note 5 of 43.0.

**No sheet has to move.** This needs about 150 bytes of source and 80 of download.

### 43.8 Rules

Rules 1–41, 43 and 44 are unchanged. Rules 11, 12, 16 and 38 to 40 now also cover Codex and get test cases for it.

**Rule 42,** *old:* "Claude is held only while a phone that may answer is connected". *New:* "**An agent** is held only while a phone that may answer is connected".

| Rule | Statement | Test |
|---|---|---|
| **45** | The address alone decides which agent a hook belongs to. An unknown one gets 404. A Codex event can't touch a Claude session or request, nor the other way round, even with the same session ID | `TestRule45`, `internal/httpd` |
| **46** | Codex gets either nothing or one of two exact answers, never `updatedInput`, `updatedPermissions` or `interrupt` | `TestRule46`, `internal/codex` |
| **47** | Every Codex request needs a hold. What can't be shown in full can't be allowed | `TestRule47`, `internal/codex` |
| **48** | Claude's answers and events are those recorded before the boundary existed | `TestRule48`, `internal/httpd` |
| **49** | Codex's `hooks.json` changes only after a click, exactly as shown, with a backup, leaving all other bytes alone. No other Codex file is ever written | `TestRule49`, `internal/httpd` |
| **50** | What an agent can't do is not offered, and is refused if asked for | `TestRule50`, `internal/httpd`: `always`, deny with `interrupt`, and `stop` for Codex |

### 43.9 Sizes

| | Now | Expected | Line |
|---|---|---|---|
| Binary | 9,484,402 | + 3 to 4 steps | + 8 steps: 9,615,474 |
| Phone page, download | 31,950 | about 32,030 | 32,768 |
| Phone page, source | 83,679 | about 83,830 | 83,968 |

If the source limit is hit: stop and report. Then the output sheet moves to `web/extra/` as its own task.

### 43.10 Tasks

| Task | Owns | Needs |
|---|---|---|
| **K0** Record | `internal/httpd/boundary_test.go`, `internal/httpd/testdata/boundary/*` | nothing |
| **K1** Move, no change in behaviour | `internal/{agent,hookfile,claude,claudecli,sessions,actions}/*`; in `internal/httpd` and `cmd/deck` only what the new names need | K0 |
| *Gate* | Coordinator: `make check && make e2e`, and the test differences read line by line. 3a is committed and could ship | K1 |
| **K2** Contracts | `internal/model/*`, `internal/store/*` | gate |
| **K3** Codex and sources | `internal/codex/*`, `internal/{agent,claude,sessions,actions}/*` | K2 |
| **K4** Servers | `internal/httpd/*` | K3 |
| **K5** Program | `cmd/deck/*`, `cmd/fakehook/*` | K4 |
| **K6** Editor and mock | `web/admin/*`, `cmd/mockdeck/*` | K2 |
| **K7** Phone | `web/phone/{approval,deck,panels}.js` | K2 |
| **K8** End-to-end | `test/e2e/*` | K5 |

Order: K0, K1, gate, K2; then K3, K6 and K7 together; then K4, K5, K8.

**Stand-in for Codex:** `cmd/fakehook` gets `-login`, which runs the command with `sh -lc` as Codex does. It already reads this file format. The payloads are new files in `internal/model/testdata/hooks/codex/`, written by K2 from the published schemas, one per event and per kind of request in 43.5. They are made up, not taken from a real session.

**Checks**
- **K1:** 43.3, points 2 to 4.
- **K2:** a version 1 configuration becomes version 2 with `ask` true; a newer one is still refused.
- **K3:** rules 46 and 47; every line kind of a patch, and broken patches; two Codex sessions in one folder and with the same process; the 2 hours; the Claude roster never removes a Codex session.
- **K4:** rules 45, 48, 49 and 50.
- **K5:** rule 42 with a Codex request; `ask` off; the developer mode never opens the real folder. `hooked` stays Claude's alone.
- **K6:** the mock gets `-codex missing|blocked|managed|off|waiting|on` (default `off`), one Codex session and one waiting patch in `on`. In Chrome: every state of 43.6.
- **K7:** `make lint-web size-web`. In Chrome at 360 px: a Codex command and patch, holding "Deny" does nothing extra, Claude's screens unchanged.
- **K8:**
  - `TestCodexApprove`: turn on through the editor, compare the file with the plan, a request for a command and one for a patch, allow and deny, exact output bytes.
  - `TestCodexGivenBack`: no phone, view-only phone, `ask` off: an empty answer without waiting. The hook killed while waiting: the request disappears from the phone.
  - `TestCodexSessions`: start, prompt, stop, end; a Claude session beside it with its own requests.
  - `TestCodexUninstallBytes`: a file with other hooks is byte for byte as before.
- **Whole:** `make check && make e2e && make app`, with the measured sizes.

**All agents:** never start or stop the user's copy. Never use ports 47800–47804 or `/tmp/deck-try`. No key or certificate text in any file or report. No trust setting. Never run a real `claude`, `codex` or `gh`. Never read or write any agent's real settings or session files. Never list other processes' command lines or environments. A blocked tool call means stop and report.

### 43.11 Hand checks by the user

**A. Claude, after the update.** Older copies refuse the data folder afterwards.

| # | Do this | You should see |
|---|---|---|
| 1 | Start the new copy and open the deck | Phone, layout and Claude connection as before |
| 2 | Let Claude ask for a command and for a file change. Allow one, hold to deny the other | As before, "Deny and stop" included |
| 3 | Bring a Claude session to the front, then stop a running one | As before |

**B. Codex, with T2.** Only if you use Codex and company rules allow added hooks. **Your own steps in Codex** are 3 and 4; Sidekey can't do them for you.

| # | Do this | You should see |
|---|---|---|
| 1 | Editor, "Codex", "Show what will be added". Read it, then "Turn on" | "Added." and the hint about `/hooks` |
| 2 | Close all Codex sessions and start one in a project | Codex says that hooks need a review |
| 3 | Type `/hooks`, look at the seven entries that call `127.0.0.1`, and trust them | Codex marks them as trusted |
| 4 | Send a harmless prompt | The editor says "Codex is connected." The deck shows a tile with the folder's name and "Codex" |
| 5 | With the deck open, ask Codex for something that needs approval, such as creating a file in your home folder | The request on the phone, with "Hold to approve". Codex shows "Checking your phone" |
| 6 | Approve it | Codex does it without asking again |
| 7 | Ask for something similar and deny it | Codex says it was denied |
| 8 | Ask once more and don't answer | After 45 seconds, Codex asks in the terminal or reviews the request itself. **Note which** |
| 9 | Tap the tile, "Bring to front" | The right window, or "Open it at the computer". **Note which** |
| 10 | Choose "Only show sessions" and repeat step 5 | The phone isn't asked |
| 11 | "Turn off" | "Removed." Codex works as before |

If the phone isn't asked in step 5, note your Codex version and stop there.

### 43.12 Later

- **Copilot CLI:** its hooks can allow and deny, and could be the third adapter. Reports disagree on whether they also fire for requests it approves itself.
- **opencode:** it has its own local web interface with answers to requests, so its adapter would be a client instead of hooks, and needs a design for its password.

---

## 44. Follow-ups 26

I read the committed code of K1 and Codex's source at tag `rust-v0.180.0`. I ran nothing. The gate of 43.10 is accepted, and K3 can start.

### 44.1 Exact answers for K3

**1. The keys in Codex's `hooks.json`: `hookfile` already writes the right ones.** Codex uses the same names as Claude. Nothing in `hookfile` changes.

| Place | Key | Meaning | Status |
|---|---|---|---|
| Top level | `hooks`, optional `description` | Any other key makes Codex refuse the **whole file**, with a warning | Checked: `HooksFile`, `deny_unknown_fields` |
| Event | `PermissionRequest`, `SessionStart` … | An unknown event name is ignored | Checked: the type doesn't refuse unknown names |
| Group | `matcher`, `hooks` | `matcher` may be left out | Checked: `MatcherGroup` |
| Handler | `type` | `"command"` | Checked: `HookHandlerConfig` |
| Handler | `command` | Must not be empty | Checked |
| Handler | `timeout` | Whole **seconds** | Checked: `timeout_sec`, written as `timeout` |
| Handler | `async` | true or false. On `SessionEnd` it is ignored, with a warning | Checked |
| Handler | `statusMessage` | Text shown while the hook runs | Checked |
| Handler | Any other key | Ignored | Checked in the type, which doesn't refuse unknown keys; not tried |

- **The file must always be valid as a whole.** One wrong value makes Codex drop every hook in it, the user's own included. So `PlanInstall` for Codex also refuses a file that has a top-level key other than `hooks` and `description`, with the existing "This settings file has an unexpected hooks section". Codex wouldn't read such a file anyway. K3 does this in `internal/codex`, before calling `hookfile`.
- **Trust covers more than the command.** The hash also contains the event, the matcher, `timeout`, `async` and `statusMessage`. So 43.5 now reads: the user must trust the hooks again if we change **any** of these.

**2. Error texts:** accepted as they are, for both agents.

**3. `Event.Source`: Claude's events carry `claude` inside the program too.** The expected events in `TestEvents` and `TestReleasedEvent` may gain `Source: "claude"`, and nothing else. An empty source with a hidden meaning would be the special case that this boundary is meant to remove.

*For rule 45, exactly:*
- `HandleHook` sets `Event.Source` from the address, not from the adapter's word.
- After `Parse`, a session ID must fit its source: for `claude` it contains no `/`; for any other it starts with `<source>/`. Otherwise 400, and nothing happens. IDs of different agents can then never be equal, so the session table and the phone's requests go on using the ID alone.
- Pending requests also keep their source, and `apply` compares source **and** session.

**4. Confirmed. The refusals, exactly:**

| Case | Where | Answer |
|---|---|---|
| `always` or `answer` without a function | Broker, as built | `ErrInvalid`: 400 "This answer is not possible here" |
| `deny` with `interrupt` when `Can().Stop` is false | Broker, new in K3 | the same; the request stays open |
| `stop` for a session of an agent that can't stop | `actions`, K3 | 501 "Stop it at the computer" |
| `Race` false | Broker, K3 | Always phone first, whatever `Hold` returns |

- `Hold` may also return `agent.HoldOff` (`"off"`), a new constant that is not a configuration value. The broker then answers with an empty body at once. It still sends the request's own event, but **not** `EvReleased`, so the tile doesn't say "At computer".
- K4 tests rule 50 through the real port.

**5. Confirmed.** The broker fills in session and project. The two arguments stay for adapters that need them; both present ones ignore them.

### 44.2 Readings

| # | Ruling |
|---|---|
| 6 | Accepted |
| 7 | Accepted. Codex's broker tests go to `internal/codex` in the same way |
| 8 | Accepted |
| 9 | Accepted. The path isn't used today |
| 10 | Accepted |
| 11 | Accepted, the 14 s included |

**What may differ in the new recording:** only what you name.
- `"source": "claude"` in every session and every approval.
- `"stop": true` in **every** approval, also for questions and plans, because Claude can stop there too.
- No reply byte, no order, no count and no other field.

### 44.3 Who does what, and when tests are red

- After **K2**, `TestRule48` fails, because the new fields are there but empty. That is expected until K4.
- **K3** sets `source` and `stop`, and doesn't touch `internal/httpd/testdata/boundary/`.
- **K4** makes the new recording, once, after K3. It reports the difference in counts: files, lines with `source`, lines with `stop`, other lines. The last must be 0.
- No new task. The changes above belong to K3, whose files stay as in 43.10.

---

## 45. Backlog

Design only. I read the report, the notes I rely on, the current code and, for note 2, Codex's source at `rust-v0.180.0`. I ran no agent. All contrast figures in section 46 are calculated.

### 45.1 Notes of phase 3

| # | Ruling |
|---|---|
| 1 | Accepted. Codex waits while we hold, so nothing else can answer there |
| 2 | **Change** (K9). Both lines are valid in Codex's own parser. A line that is `@@` after trimming its end shows as ` @@`. A completely empty line is an empty context line and shows as one space, but only inside an `Update File` section. After `Add File` or `Delete File` it stays invalid, and the whole patch is shown as JSON |
| 3 | Accepted |
| 4 | **Change** (K9). Any other value of `sandbox_permissions` shows the whole input as JSON, as rule 47 demands. The escalated title winning is accepted |
| 5–14 | Accepted |
| 15 | **Change,** with section 46 (L0, L4): the default page is called "Sessions" and is added if Claude or Codex is found |
| 16 | Accepted, both points |
| 17 | Accepted. 43.11 A now reads: "Older copies refuse the data folder once the new copy has saved something" |

**K9:** `internal/codex/{patch,approval}.go` and their tests. Can run beside K8. *Check:* a patch with several bare `@@` parts and empty context lines shows as a diff; an empty line after `Add File` doesn't.

### 45.2 The list, in order

| # | Item | Verdict | Why here |
|---|---|---|---|
| **1** | Room on the first load; styles and themes (section 46) | Build | Everything on the phone needs the room; most visible |
| **2** | Git, pull request, checks, last test run | Reduced, as in 40.3. Asking GitHub is off until switched on | Asked for twice; feeds the widgets |
| **3** | Key sizes, volume slider, widget keys (Git, sessions) | Reduced: 1×1, 2×1, 1×2, 2×2; one slider; a widget is a key. No free sizes, dashboards or charts | Changes the layout format, so before templates |
| **4** | Alerts in the open page; switching on agent state | Build. Switching is off at first | **Moved before 5:** small, no private content, useful at once |
| **5** | Usage limits with widget; conversation view | Reduced, as in 40.3. The status line is wrapped only after a click; `read` is never given by itself | Largest and least stable sources |
| **6** | Follow-ups to an agent | Reduced: deny with a stored reason; then stored prompts to a waiting Claude session, off at first. No free typing | Needs new hooks, so after the other Claude work |
| **7** | Script key (instead of a plugin SDK) | Reduced: a command written on the Mac, run on a press or at an interval, with text, value and state | Uses the widgets of 3 |
| **8** | Templates | Reduced: one readable file, imported switched off. No gallery, no links | Must know every kind of key |
| **9** | Locked-phone notifications | Reduced, off by default, neutral texts, only over an encrypted connection | New outside contact; can't be proven here |
| **10** | Keyboard, stored text, media keys | As in 40.3, behind the permission check | May never be usable on this Mac |

**Not in this run**

| Item | Why |
|---|---|
| Marketplace, running other products' plugins | Needs review and a service; other people's code with full rights |
| Smart home, streaming | No device to test with. Apple Shortcuts, and later the script key, cover part of it |
| Free typing from the phone | Would let a phone run any command. Breaks rule 10 |
| **Windows** | **Not even the self-test.** `make windows` already proves that it compiles. A self-test needs the Windows functions first, and those can't be checked here at all. It would be the least reliable code in the product and nobody would see it. Start when a person with a Windows PC exists |

### 45.3 Rulings for the later sections

**Layout format** (item 3)
- A key keeps `slot`, the top left cell in the upright 4×6 grid, and gets `w` and `h`, each 1 or 2. Keys may not overlap or leave the grid; the editor refuses it and moves nothing aside.
- Sideways, the phone places the keys in reading order into 6×4, each in the first free place. If one doesn't fit, that page shows its upright grid instead. The result is never saved.

**Look:** two independent words in the configuration, `style` and `theme`, chosen on the Mac for all phones. Only `web/extra/look.css` may hold gradients, shadows and blur. No custom CSS, no pictures.

**Files loaded when needed**

| File | From |
|---|---|
| `sheets.js`, `session.js`, `look.css` | Item 1 |
| `git.js` | 2 |
| `widgets.js` (with the slider), only if a page has one | 3 |
| `talk.js` | 5 |
| `push.js` and `/sw.js` | 9 |

**Rights:** none beyond `type` and `read`. Script keys need `macros`; follow-ups need `sessions`; the slider needs `keys`. Counts, percentages and passed/failed are for everyone; titles, names of checks, output and conversation need `read`.

**Encrypted connection only:** `type`, `read`, and signing up for locked-phone notifications. No switch to allow it otherwise.

**A widget key** is an ordinary key with an action `widget.<kind>` or `slider.volume`. Its content comes in `state.widgets[<key ID>]`: `text`, `value` (0 to 100 or none), `state` (`ok`, `warn`, `bad` or none) and `at`. The Mac works it out only while the key is in the layout and a phone is connected. Old values are shown dimmed, with their age.

**Secrets of later features** go into files of their own in the data folder, 0600, never into `config.json`, a template or the log. `gh`'s token is never read.

### 45.4 Budget

Binary counted from the line of phase 3 (9,615,474). 53 steps are left to the limit.

| # | Binary, steps at most | First load, download | Extra files, download |
|---|---|---|---|
| Now | | 32,028 | 0 |
| 1 | 2 | −2,100 | 5,300 |
| 2 | 6 | + 150 | 1,800 |
| 3 | 5 | + 700 | 2,000 |
| 4 | 2 | + 350 | 0 |
| 5 | 8 | + 100 | 3,000 |
| 6 | 4 | + 100 | 300 |
| 7 | 3 | + 50 | 0 |
| 8 | 5 | 0 | 0 |
| 9 | 6 | + 250 | 1,000 |
| 10 | 8 | + 100 | 0 |
| **Sum** | **49 of 53: 10,418,290** | **about 31,730 of 32,768** | **about 13,400 of 32,768** |

A task that passes its own line stops and reports. Unused steps are not handed on.

### 45.5 What only a phone, a real agent or the user can show

| # | Points for the morning list |
|---|---|
| 1 | Legibility in daylight, above all Glass. Smooth paging with Glass |
| 2 | One real branch with a pull request: the same state as on GitHub |
| 3 | Whether the slider feels right and never moves while paging |
| 4 | Sound and vibration. Whether switching pages helps or annoys |
| 5 | Percentages the same as Claude's and Codex's own display. The old status line looks unchanged |
| 6 | Whether Claude acts on a stored prompt it is woken with, and what Escape does |
| 7 | Nothing; optional: a script of your own |
| 8 | Import on a second computer |
| 9 | Whether anything arrives on the locked phone, and with the own certificate at all |
| 10 | T1; then whether text arrives, and whether the permission survives a new build |

---

## 46. Room on the first load; styles and themes

### 46.0 Decisions in short

| # | Decision | Reason |
|---|---|---|
| 1 | Sheets opened by a tap move to `web/extra/` and are fetched quietly 3 s after the deck is up | No waiting on the tap, and a light first load |
| 2 | The help sheet stays in the first load | It is needed exactly when nothing can be loaded |
| 3 | Four styles (Matte, Soft, Glass, Contrast) and four themes (Graphite, Midnight, Moss, Paper), in any combination | Real choice, and every combination can be checked |
| 4 | Matte with Graphite stays the default and loads nothing extra | Today's look costs nobody anything |
| 5 | Glass is a tint over two soft pools of colour, without blur on keys. The only blur is on a sheet | It looks frosted, costs nothing, and its contrast can be calculated |
| 6 | Orange means "needs you" in every look | The one rule that holds the design together |
| 7 | The key's styles move to `web/shared/keys.css` | The editor's preview then shows the real thing |

### 46.1 Contracts

```go
type LookSettings struct {
	Style string `json:"style"` // matte | soft | glass | contrast
	Theme string `json:"theme"` // graphite | midnight | moss | paper
}
Settings.Look LookSettings `json:"look"`
Layout.Look   LookSettings `json:"look"`
```
- `ConfigVersion` 3. The step from 2 adds `matte`, `graphite`. Any other word: "Unknown value" at `settings.look.style` or `.theme`.
- `store.DefaultConfig(pinned, hasAgent bool)`: page `{ID: "sessions", Name: "Sessions"}`. `cmd/deck` passes true if Claude's program or the Codex folder is found.
- `BuildLayout` copies the look. No new route.
- `loadStatic(files, page, log, folders...)`: the phone gets `shared`, `phone`, `extra`; the editor `shared`, `admin`, `extra`; the setup page `shared`, `setup` only.

### 46.2 The move

| File | Content |
|---|---|
| `web/phone/panels.js` | `button`, `holdButton`, `panel`, `complain` (exported) and `mountHelp` |
| `web/extra/sheets.js` | `mountProfiles`, `mountChooser`, `mountOutput`, `mountHome`, `mountSetup`, unchanged |
| `web/extra/session.js` | Today's `web/phone/session.js`, unchanged but for its import paths |
| `web/shared/keys.css` | Everything between "Keys" and "Layers" in `app.css`, without the parts for `.panel`, plus the changes below |

*In `app.js`:*
```js
  // Fills a sheet from a file that is loaded when it is first needed.
  const lazy = (file, mount) => (box, close) => {
    let handle;
    let last;
    let gone = false;
    import(`/s/extra/${file}.js`).then((module) => {
      if (gone) return;
      handle = mount(module, box, close);
      if (last) handle.update?.(last);
    }, () => {
      if (!gone) box.append(el('div', { class: 'panel' }, el('p', { class: 'note' }, "Didn't load. Try again.")));
    });
    return {
      update(value) {
        last = value;
        handle?.update?.(value);
      },
      destroy() {
        gone = true;
        handle?.destroy();
      },
    };
  };
```
- Every sheet but `help` opens through it.
- 3 s after the first `layout` event, both files are imported once. A failure there is ignored.

*In `keys.css`:*
- `.key .lamp` and `.key .fill`: `top: var(--lamp-y, 0px); left: var(--lamp-x, 6px); right: var(--lamp-x, 6px)`.
- `.key .name`: `top: calc(clamp(3px, 100cqh - 66px, 8px) + var(--name-y, 0px))`.
- New: `.wall { background: var(--wall, var(--bg)); }`. The phone's `<body>` gets the class `wall`.

### 46.3 Putting on a look

```js
let looks;
const tint = () => {
  document.querySelector('meta[name="theme-color"]').content = getComputedStyle(document.documentElement)
    .getPropertyValue('--bg').trim();
};
// Dresses the page. The file with the looks is loaded only for one that isn't the default.
function dress(look) {
  const { dataset } = document.documentElement;
  const plain = !look || (look.style === 'matte' && look.theme === 'graphite');
  if (plain) {
    delete dataset.style;
    delete dataset.theme;
  } else {
    Object.assign(dataset, { style: look.style, theme: look.theme });
    looks ??= document.head.appendChild(el('link', { rel: 'stylesheet', href: '/s/extra/look.css', onLoad: tint }));
  }
  tint();
  store.set('deck.look', plain ? null : JSON.stringify(look));
}
```
- Called before the device is loaded, with the stored look (nothing, if it can't be read), and at every `layout` event.
- If the file doesn't load, the deck simply stays in the default look.

### 46.4 `web/extra/look.css`, complete

The coder copies this and changes no value. It holds the only gradients, shadows and blur in the product.

```css
/* The looks of the deck. A theme sets colours, a style sets surfaces. Matte with
   Graphite is the look of tokens.css and needs nothing from here. */

[data-theme] {
  --sheen: #FFFFFF0F;
  --lift: #FFFFFF1F;
  --shade: #00000080;
  --edge: #FFFFFF1A;
  --edge-top: #FFFFFF38;
  --glass: #FFFFFF14;
  --glass-down: #FFFFFF33;
  --glass-well: #0000004D;
  --g-accent: #FFA552;
  --g-bad: #FF9F97;
}

[data-theme="graphite"] {
  --sheet: #1C1C1CF2;
  --pool-a: #1B3344;
  --pool-b: #3A2A1E;
  --g-dim: #C2C2BE;
  --g-faint: #A09F9B;
  --g-ok: #5BD896;
  --g-busy: #8CC1FF;
}

[data-theme="midnight"] {
  --bg: #070B14;
  --key: #172033;
  --down: #2C3A57;
  --well: #0C1220;
  --line: #2A3650;
  --text: #EEF2FA;
  --dim: #A3AEC4;
  --faint: #8591AA;
  --accent: #FF8A1F;
  --ok: #3CCB7F;
  --bad: #FF6E63;
  --busy: #7AB8FF;
  --sheet: #172033F2;
  --pool-a: #1C3468;
  --pool-b: #183C44;
  --g-dim: #C0CADC;
  --g-faint: #9AA5BB;
  --g-ok: #5BD896;
  --g-busy: #94C6FF;
}

[data-theme="moss"] {
  --bg: #080C09;
  --key: #1A231D;
  --down: #324038;
  --well: #0E1410;
  --line: #2B372F;
  --text: #F0F4EE;
  --dim: #A3AFA5;
  --faint: #87938A;
  --accent: #FF8A1F;
  --ok: #4ED08A;
  --bad: #FF6E63;
  --busy: #7AB8FF;
  --sheet: #1A231DF2;
  --pool-a: #1F402E;
  --pool-b: #35391B;
  --g-dim: #C0CBC2;
  --g-faint: #9BA79E;
  --g-ok: #66DB9C;
  --g-busy: #94C6FF;
}

[data-theme="paper"] {
  color-scheme: light;
  --bg: #E9E7E1;
  --key: #FBFAF7;
  --down: #D3D0C7;
  --well: #DEDBD3;
  --line: #C4C0B5;
  --text: #1B1B19;
  --dim: #55544F;
  --faint: #5C5B55;
  --accent: #A84300;
  --ok: #0F6B3C;
  --bad: #B3261E;
  --busy: #0B57A4;
  --sheen: #FFFFFF00;
  --lift: #FFFFFF;
  --shade: #00000033;
  --edge: #FFFFFF80;
  --edge-top: #FFFFFFE6;
  --glass: #FFFFFF8C;
  --glass-down: #00000026;
  --glass-well: #0000000F;
  --sheet: #FBFAF7F2;
  --pool-a: #C6DBE6;
  --pool-b: #F0D8BC;
  --g-accent: #9A3D00;
  --g-dim: #4C4B47;
  --g-faint: #53524D;
  --g-bad: #A8231B;
  --g-ok: #0D6136;
  --g-busy: #0A5096;
}

/* Soft: slightly raised keys with a light upper edge. */
[data-style="soft"] {
  --radius: 12px;
  --lamp-x: 14px;
  --lamp-y: 2px;
}

[data-style="soft"] .key {
  background-image: linear-gradient(var(--sheen), transparent 60%);
  box-shadow: inset 0 1px 0 var(--lift), 0 1px 3px var(--shade);
}

[data-style="soft"] .key[data-fill] {
  background-image: none;
}

[data-style="soft"] .key[data-fill="normal"] {
  background-image: linear-gradient(var(--sheen), transparent 60%);
}

[data-style="soft"] .key[data-fill="well"] {
  box-shadow: none;
}

[data-style="soft"] .key[data-press] {
  background-image: none;
  box-shadow: inset 0 1px 4px var(--shade);
  transform: translateY(1px);
}

/* Glass: clear keys over two soft pools of colour. Only a sheet blurs. */
[data-style="glass"] {
  --radius: 14px;
  --lamp-x: 16px;
  --lamp-y: 2px;
  --wall: radial-gradient(85% 50% at 12% 38%, var(--pool-a), transparent 72%),
    radial-gradient(85% 50% at 92% 86%, var(--pool-b), transparent 72%), var(--bg);
}

[data-style="glass"] :is(.key, .strip, .empty) {
  --accent: var(--g-accent);
  --dim: var(--g-dim);
  --faint: var(--g-faint);
  --ok: var(--g-ok);
  --bad: var(--g-bad);
  --busy: var(--g-busy);
}

[data-style="glass"] .key {
  --key: var(--glass);
  --down: var(--glass-down);
  --well: var(--glass-well);
  box-shadow: inset 0 0 0 1px var(--edge), inset 0 1px 0 var(--edge-top);
}

[data-style="glass"] .key[data-press] {
  box-shadow: inset 0 0 0 1px var(--edge-top);
}

[data-style="glass"] .sheet {
  border-top: 0;
  border-radius: 18px 18px 0 0;
  background: var(--sheet);
  box-shadow: inset 0 1px 0 var(--edge-top);
  -webkit-backdrop-filter: blur(24px);
  backdrop-filter: blur(24px);
}

/* The rounded ends of the lamp belong to the round keys. */
:is([data-style="soft"], [data-style="glass"]) .key :is(.lamp, .fill) {
  border-radius: 2px;
}

/* Contrast: outlines instead of surfaces. */
[data-style="contrast"] {
  --radius: 4px;
  --lamp: 5px;
  --lamp-x: 2px;
  --lamp-y: 2px;
  --name-y: 2px;
  --dim: var(--text);
}

[data-style="contrast"] .key {
  --key: var(--bg);
  --well: var(--bg);
  box-shadow: inset 0 0 0 2px var(--text);
}

[data-style="contrast"] .key[data-fill="well"] {
  box-shadow: inset 0 0 0 1px var(--faint);
}

[data-style="contrast"] .key :is(.label, .name) {
  font-weight: 700;
}

[data-style="contrast"] .sheet {
  border-top: 2px solid var(--text);
}

/* The system's own wish for less transparency. */
@media (prefers-reduced-transparency: reduce) {
  [data-style="glass"] {
    --wall: var(--bg);
  }

  [data-style="glass"] .key {
    --key: inherit;
    --down: inherit;
    --well: inherit;
  }

  [data-style="glass"] .sheet {
    background: var(--key);
  }
}
```

**Lowest calculated contrast,** always against the worst point behind the text (4.5 is needed):

| Theme | On solid surfaces | Soft | Glass |
|---|---|---|---|
| Graphite | 5.7 | 4.9 | 5.2 |
| Midnight | 5.9 | 5.0 | 4.7 |
| Moss | 5.8 | 4.9 | 4.6 |
| Paper | 4.7 | 5.8 | 4.8 |

Contrast style: at least 13.9 for text, 5.5 for the outline of an unavailable key.

### 46.5 The editor: page "Look"

New entry "Look" after "Layout" (`web/admin/look.js`, `web/admin/look.css`). It loads `keys.css` in `index.html`, and `/s/extra/look.css` when the page opens.

- **Left:** the preview, a box of 360 px with 12 real keys (4 across, 92 px high, gap and padding as on the phone). Class `deck wall`, with the chosen `data-style` and `data-theme`; its text colour is `var(--text)`.
- **Right:** two groups of four choices, "Style" and "Theme". Each choice is a radio button drawn as one real key in a small box of 112×104 px, with its name and a dim line below. Style choices show the present theme; theme choices show the present style.
- **Chosen:** a 2 px outline in `var(--text)`, 2 px outside the box. Keyboard focus shows the usual outline on the same box.
- A click saves like every other setting, and all phones change at once.

| Style | Line | Theme | Line |
|---|---|---|---|
| Matte | "Solid keys, dark seams" | Graphite | "Neutral, on black" |
| Soft | "Slightly raised, light edge" | Midnight | "Dark blue" |
| Glass | "Clear keys, soft colour" | Moss | "Dark green" |
| Contrast | "Strong outlines, bold text" | Paper | "Light, for bright rooms" |

Below, dim: "Orange means that something needs you, in every look." Only with Glass, a second dim line: "Phones that ask for less transparency show solid keys."

**The 12 preview keys**

| # | Key | State |
|---|---|---|
| 1 | "Browser", letters `Br` | In front: full lamp |
| 2 | "Mail", `Ma` | Running: short lamp |
| 3 | "Notes", `No` | Normal |
| 4 | "Lock", symbol `lock` | Normal |
| 5 | "Mute", `vol-mute` | On |
| 6 | "Approvals", count 2 | Needs you |
| 7 | "Start day", `day` | Running macro, step 2 of 3 |
| 8 | "Deploy", `run` | Failed: red lamp |
| 9 | Session "web", "Working", "Claude" | Busy |
| 10 | Session "api", "Done", "Codex" | Done |
| 11 | Session "docs", "At computer", "Claude" | Waiting |
| 12 | "Mic", `mic` | Unavailable |

Hovering changes nothing. Holding the mouse on a key shows its pressed state.

### 46.6 Rules

Rules 1–50 are unchanged. The test of rule 37 now expects `admin`, `extra`, `phone`, `setup`, `shared`.

| Rule | Statement | Test (package `web` unless noted) |
|---|---|---|
| **51** | The first load consists of `web/phone` and `web/shared` only. Nothing there names a file in `web/extra` outside a dynamic `import()` or the look's link | `TestRule51` |
| **52** | In every theme and style, all text reaches 4.5:1 against the worst point behind it | `TestRule52`: calculates it from `tokens.css` and `look.css`, with the pairs below |
| **53** | Gradients, shadows and blur are only in `look.css`, and colour values only there and in `tokens.css`. `look.css` has no `url(`, `@import` or address | `TestRule53`; `make lint-web` as well |
| **54** | A look can't hide or fake anything. `look.css` uses only custom properties and these: `color-scheme`, `background`, `background-image`, `box-shadow`, `border-top`, `border-radius`, `backdrop-filter` with its prefix, `font-weight`, `transform`. It never names a class of the approval screen (`.ap…`, `.opt`, `.ln`) | `TestRule54` |
| **55** | Only the fixed words are accepted as a look. The phone treats anything else as the default look | `TestRule55`, `internal/store`; the phone's part in Chrome |

**Pairs for rule 52**
- *Solid:* text, dim, accent, ok, bad, busy on `key`; text, dim, faint, accent, bad on `bg`; dim, faint, ok, bad on `well`; text on `down`; `bg` on `accent` and on `text`.
- *Soft:* the six on `key` with `--sheen` over it.
- *Glass:* the six `--g-…` colours and text on `--glass`, faint on `--glass-well`, text on `--glass-down`, dim and bad on the bare wall; each over `bg`, `--pool-a` and `--pool-b`.

### 46.7 Sizes

| | Now | Expected | Line |
|---|---|---|---|
| Binary | see 45.4 | + 1 step | + 2 steps |
| First load, download | 32,028 | about 29,900 | 32,768 |
| First load, source | 83,849 | about 77,000 | 83,968 |
| `sheets.js`, download | | about 2,000 | 8,192 |
| `session.js`, download | | about 1,500 | 8,192 |
| `look.css`, download | | about 1,500 | 8,192 |

`make size-web` also checks `web/extra`: each file at most 8,192 to download and 24,576 of source, all together at most 32,768 to download.

`make lint-web`: `look.css` is left out of the two checks for effects and colours and gets its own: no `https?://`, `@import` or `url(`. `web/extra` joins the colour check for its other files.

### 46.8 Tasks

| Task | Owns | Needs |
|---|---|---|
| **L0** Contracts | `internal/model/*`, `internal/store/*` | K8 done |
| **L1** Phone, looks | `web/phone/*`, `web/extra/*`, `web/shared/keys.css`, `web/embed.go`, `web/web_test.go`, `Makefile` | L0 |
| **L2** Servers | `internal/httpd/*`, `internal/actions/layout.go` and its test | L1 |
| **L3** Editor and mock | `web/admin/*`, `cmd/mockdeck/*` | L1 |
| **L4** Program | `cmd/deck/*` | L2 |
| **L5** End-to-end | `test/e2e/*` | L4 |

Order: L0, L1; then L2 and L3 together; then L4, L5.

**Checks**
- **L0:** versions 1 and 2 become 3 with the default look; rule 55.
- **L1:** rules 51 to 54, `make lint-web size-web`. In Chrome at 360 px against the mock: every sheet opens; with `web/extra` blocked, the sheet says "Didn't load. Try again." and help still opens; a stored look shows from the first moment after a reload. With the default look, screenshots before and after are the same.
- **L2:** the phone and the editor serve `/s/extra/…`; the setup page answers 404 there.
- **L3:** the mock serves `extra` and sends the look of its configuration. In Chrome at 960 and 1400 px: all choices, keyboard use of both groups, nothing cut off. The new styles change nothing on the other pages; if a class name collides, stop and report.
- **L4:** the "Sessions" page with Claude only, Codex only, both, neither.
- **L5:** `TestLook`: save Glass with Moss through the editor; the open stream gets a `layout` event with both words, without a reconnect. An unknown word gives 422.

**Acceptance by the coordinator:** `make check && make e2e && make app`, the measured sizes, and screenshots of all 16 combinations at 360×740 with keys, sessions, an open sheet and an approval. Look for: text cut by round corners, lamps touching text on low keys, pale app icons on Paper, sheets readable over Glass. If something looks wrong, it comes back to me; no coder changes a value.

**All agents:** the standing rules of 43.10, and never contact any device or service on the network.

### 46.9 Hand check by the user

| # | Do this | You should see |
|---|---|---|
| 1 | Start the new copy, open the deck | It looks exactly as before |
| 2 | Tap the top line, a session, "Add to home screen" | Every sheet opens at once |
| 3 | Editor, "Look": click through the styles with the deck in view | The phone changes within a second |
| 4 | Glass: swipe between pages | Smooth. **Note it if it stutters** |
| 5 | Glass and Paper in a bright room, and at the lowest brightness at night | **Note** which texts are hard to read |
| 6 | Let Claude ask for something, in your favourite look | Orange, and as clear as before |
| 7 | Reload the page | The look is there from the start |
| 8 | Turn the phone sideways in each style | Nothing cut off |

---

## 47. Acceptance of phase 3

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `8b0eb9c`, 27 December 2026:

| Check | Result |
|---|---|
| `make check` | exit 0, 24 packages ok |
| `make e2e`, three times | ok each time |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | 9,534,066 bytes of 10,485,760 (line for this phase: 9,615,474) |
| Phone page | 32,028 bytes to download of 32,768; 83,849 of source of 83,968 |
| Setup page | 2,935 and 6,952, unchanged |

Rules 45 to 50 each have their numbered test, and rule 48's recording was renewed once with exactly the two expected kinds of added lines. No real Codex was run. The copy for the user's hand checks of 43.11 (A for Claude, B with T2 for Codex) is `bin/deck-codex`.

**Notes of K5, K8 and K9, not ruled on.** They go to the planner with the next round.

1. (K5) The developer-mode guard now also keeps a developer run out of `~/.codex` for the data folder and Claude's settings paths.
2. (K5) Outside developer mode a custom `CODEX_HOME` comes from the program's own environment. A start from Finder or at login does not see one set in shell start-up files, so Sidekey would look in `~/.codex`.
3. (K5) The stand-in's `-login` uses `sh -lc`; Codex uses the user's own login shell, which may be another one.
4. (K8) `GET /admin/codex` also reads this Mac's own two system-wide Codex policy paths, and developer mode has no flag to point elsewhere. The tests do not assert `policy`.
5. (K9) Whether real Codex sends `sandbox_permissions: use_default` on ordinary commands is not known. If it does, those commands show as JSON on the phone. To be seen in the hand check with real Codex.
6. (K9) A bare `@@` is accepted in any section of a patch; only empty lines are limited to `Update File`.

---

## 48. Git, pull request, checks and the last test run

Design only. I read Git's manual and source, the source of `gh` (`cli/cli`, `trunk`), Codex's source at `rust-v0.180.0`, Claude Code's hook documentation and our own code. I ran one read-only command here: the planned `git status` in this project's folder, to see that this Mac's Git (2.54.0) accepts every option inside the planned sandbox. It took 0.02 s. I didn't run `gh`.

### 48.0 Notes

| # | Ruling |
|---|---|
| 1–4 | Accepted |
| 5 | Accepted, left to the hand check. In Codex's source the field is sent only for an escalated command |
| 6 | Accepted |
| 7 | Accepted, the same as for any other damaged setting |
| 8 | Accepted |
| 9 | **Change** (Q6). `TestDetachResult` depends on speed: a detached command counts as started if it is still running after 300 ms, and a slow machine needs longer than that to run `exit 7`. `detachWait` becomes a package variable. `TestDetachResult` sets it to 60 s; every command in it ends by itself, so this costs no time. The tests whose command keeps running stay at 300 ms |

**Q6** owns `internal/macro/{shell.go,shell_darwin_test.go}` and can run at any time. *Check:* `go test -race -count=20 -run TestDetach ./internal/macro`.

### 48.1 Decisions in short

| # | Decision | Reason |
|---|---|---|
| 1 | Git runs inside macOS's own sandbox: no network, no writing, no other program | A repository's settings can start programs. This closes that completely instead of listing the known cases |
| 2 | Git status is on, GitHub is off until switched on | The first stays on this Mac, the second doesn't |
| 3 | Everyone sees counts and passed or failed. Titles and names of checks need the new right `read` and an encrypted connection | 45.3 |
| 4 | The last test run is only shown for Claude | **Codex's hook carries the output but no exit code** (checked). We don't guess |
| 5 | A session's tile shows a problem in place of the project's name, and nothing when all is well | No new marks on the tile, hardly any bytes |

### 48.2 Git

**Which folder.** For each listed session, walk up from its folder to the first one that has `.git` (at most 40 levels, plain file reads). Nothing runs if there is none, or if it is the home folder. Sessions in one repository share the result.

**Which Git.** The first `git` in the program's PATH, with links resolved. If that is `/usr/bin/git`, ask `/usr/bin/xcode-select -p` and use `<answer>/usr/bin/git`, if it exists. The file `/usr/bin/git` itself is never run: without the developer tools it opens a dialog asking to install them.

**The command,** run in the repository's top folder:
```
/usr/bin/sandbox-exec -D GIT=<git> -p <profile> <git> --no-pager
  -c core.fsmonitor=false -c core.hooksPath=/dev/null
  status --porcelain=v2 --branch --show-stash --ahead-behind
  --untracked-files=normal --ignore-submodules=all --no-renames -z
```
```
(version 1)(allow default)(deny network*)(deny file-write*)(allow file-write* (literal "/dev/null"))(deny process-exec*)(allow process-exec* (literal (param "GIT")))
```
**Environment, nothing else:** `HOME`, `PATH=/usr/bin:/bin`, `LC_ALL=C`, `GIT_OPTIONAL_LOCKS=0`, `GIT_TERMINAL_PROMPT=0`, `GIT_NO_LAZY_FETCH=1`, `GIT_ATTR_SOURCE=4b825dc642cb6eb9a060e54bf8d69288fbee4904` (Git's empty tree, so that filters named in `.gitattributes` aren't used).

**Limits:** 5 s and 4 MiB of output. Anything beyond, or an exit code other than 0, counts as failed.

**Reading the output** (parts end with NUL)

| Part | Result |
|---|---|
| `# branch.oid <commit>` | First 7 characters; `(initial)` → none |
| `# branch.head <name>` | Branch; `(detached)` → no branch |
| `# branch.upstream …` | Has an upstream |
| `# branch.ab +A -B` | Ahead, behind |
| `# stash N` | Stash |
| `1 …` or `2 …` | Changed + 1. After a `2` line, the next part is the old path and is skipped |
| `u …` | Conflicts + 1 |
| `? …` | Untracked + 1. A new folder counts once |
| Anything else | Ignored, as the manual asks |

No path is kept.

**From files only, without Git:** `.git` is a file that points into `…/worktrees/…` → worktree. In the Git folder: `rebase-merge` or `rebase-apply` → rebase, `MERGE_HEAD` → merge, `CHERRY_PICK_HEAD` → cherry-pick, `REVERT_HEAD` → revert, `BISECT_LOG` → bisect; the first match wins.

**When**
- Only while a phone is connected and the setting is on.
- 1 s after an event of a session in the repository, but at least 5 s after the last run there. Otherwise every 60 s. All repositories once when the first phone connects.
- One run at a time, at most 12 repositories, those with the latest events.
- After a failure: not again for 5 minutes. The old values stay, marked as failed.

**What it can't show:** "behind" is as of the last fetch, because we never fetch. Changes inside submodules aren't counted. A file handled by Git LFS that was touched but not changed can count as changed.

### 48.3 GitHub

**Off** until switched on in the editor. The command, in the repository's top folder, 15 s limit, 1 MiB:
```
gh pr view --json number,title,url,state,isDraft,reviewDecision,mergeable,statusCheckRollup
```
- Without a further argument, `gh` finds the pull request that belongs to the current branch.
- **Environment:** `HOME`, `PATH` of the program, `LC_ALL=C`, `GH_PROMPT_DISABLED=1`, `GH_NO_UPDATE_NOTIFIER=1`, `GH_NO_EXTENSION_UPDATE_NOTIFIER=1`, `GH_TELEMETRY=false`, `NO_COLOR=1`, `GIT_TERMINAL_PROMPT=0`, `GIT_OPTIONAL_LOCKS=0`. No token variable is passed on.
- `gh` runs `git` itself, but for this only to read settings, remotes and the branch (checked in its source).
- Not called on a detached head, or while Git status failed.

**Answers**

| Result | Meaning |
|---|---|
| Exit 0 | Pull request |
| Exit 4 | Not signed in |
| Exit 1, error text contains `no pull requests found` | None. Not an error |
| Exit 1, contains `none of the git remotes` or `no git remotes` | Not a GitHub repository. Not asked again until the program restarts |
| Anything else, or the time limit | Couldn't be asked. The old values stay with their age |
| No `gh` in the PATH | Not installed. Looked for again every minute |

**Checks.** `CheckRun` with a `status` other than `COMPLETED`: running. Otherwise by `conclusion`: `SUCCESS`, `NEUTRAL`, `SKIPPED` passed; `FAILURE`, `CANCELLED`, `TIMED_OUT`, `ACTION_REQUIRED`, `STARTUP_FAILURE` failed; anything else running. `StatusContext` by `state`: `SUCCESS` passed; `FAILURE`, `ERROR` failed; anything else running. This is `gh`'s own reading, except that it counts `STARTUP_FAILURE` as pending.

**How often,** per branch: once when it is first seen; 10 s after the agent ran `git push` or `gh pr …`; every 60 s while checks are running; otherwise every 10 minutes. Never two within 10 s, and at most 60 an hour in all. After "not signed in": every 10 minutes.

**What leaves the computer:** `gh` tells GitHub which repository and branch are asked about, with the user's own sign-in. So GitHub learns when someone works there. Nothing else is sent. Sidekey never sees or stores the sign-in.

### 48.4 The last test run (Claude only)

**A command counts only if all of this is true:**
1. The tool is `Bash`, and `run_in_background` isn't true.
2. It is one simple command. Allowed around it: one leading `cd <path> &&`, leading `NAME=value`, and `2>&1` at the end. Any other `|`, `;`, `&`, `&&`, `||`, `<`, `>`, `$(`, backtick, bracket or line break: it doesn't count.
3. It begins with one of these:

| Begins with | Name shown |
|---|---|
| `go test` | go test |
| `npm`, `pnpm`, `yarn` or `bun`, then `test`, `run test` or `run test:…` | npm test (and so on) |
| `npx` or nothing, then `jest`, `vitest` or `playwright test` | jest, vitest, playwright |
| `pytest`, `python -m pytest`, `python3 -m pytest` | pytest |
| `cargo test`, `cargo nextest run` | cargo test |
| `make test`, `make check` | make test, make check |
| `swift test`, `dotnet test`, `deno test`, `mix test` | as typed |
| `mvn test`, `mvn verify`, `./gradlew test`, `gradle test` | mvn test, gradle test |
| `rspec`, `bundle exec rspec`, `phpunit`, `ctest` | rspec, phpunit, ctest |

**Result:** `PostToolUse` with `interrupted` not true → passed. `PostToolUseFailure` with `is_interrupt` not true and a first line `Exit code N` → failed. Anything else is ignored, and the last result stays.

**Kept,** in memory, for the session: name, passed or failed, time, and whether the agent has edited files since (a later successful `Edit`, `Write` or `NotebookEdit`). Never the command or its output.

### 48.5 Contracts

```go
// model
const MayRead = "read"
func Rights() List[string] // FullControl and MayRead; used by Allows, ValidMay and store.May

type RepoView struct {
	Branch    string  `json:"branch"`             // "" on a detached head
	Commit    string  `json:"commit"`             // 7 characters, or ""
	Op        string  `json:"op,omitempty"`       // merge | rebase | cherry-pick | revert | bisect
	Worktree  bool    `json:"worktree,omitempty"`
	Upstream  bool    `json:"upstream"`
	Ahead     int     `json:"ahead"`
	Behind    int     `json:"behind"`
	Changed   int     `json:"changed"`
	Untracked int     `json:"untracked"`
	Conflicts int     `json:"conflicts"`
	Stash     int     `json:"stash"`
	Failed    bool    `json:"failed,omitempty"`   // the last try failed; the rest is older
	At        int64   `json:"at"`
	PR        *PRView `json:"pr,omitempty"`
}
type PRView struct {
	Number    int    `json:"number"`
	State     string `json:"state"`            // open | draft | merged | closed
	Review    string `json:"review,omitempty"` // approved | changes | required
	Conflicts bool   `json:"conflicts,omitempty"`
	Passed    int    `json:"passed"`
	Failed    int    `json:"failed"`
	Running   int    `json:"running"`
	At        int64  `json:"at"`
}
type TestView struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Edited bool   `json:"edited,omitempty"` // files were edited since
	At     int64  `json:"at"`
}
Session.Repo *RepoView `json:"repo,omitempty"`
Session.Test *TestView `json:"test,omitempty"`
Session.Note string    `json:"note,omitempty"` // a problem for the tile

type RepoDetail struct {
	Title  string          `json:"title"`
	Checks List[CheckView] `json:"checks"` // failed first, then running, then passed; at most 100
}
type CheckView struct { Name, State string } // name; passed | failed | running

Settings.Git GitSettings `json:"git"`
type GitSettings struct { Show bool `json:"show"`; GitHub bool `json:"github"` }
type GitStatus struct { // GET /admin/git
	Git    bool   `json:"git"`    // a usable git was found
	GitHub string `json:"github"` // off | waiting | ok | missing | signedout | failed
	At     int64  `json:"at"`     // last answer from GitHub, or 0
}
```
- `ConfigVersion` 4; the step from 3 adds `{"show":true,"github":false}`.
- All texts go through `visible`; branch at most 80 characters, title 200, check name 100.
- **`Note`,** first match: `conflicts` → "Conflicts"; failed checks → "Checks failed"; last test failed and nothing edited since → "Tests failed".

**`agent.Event`** gets `Test *TestRun` (`Name string; OK bool`), `Edited bool` and `Pushed bool`. Claude's adapter fills all three, Codex's `Edited` (`apply_patch`) and `Pushed`. The rules of 48.4 live in `internal/agent/testrun.go`.

**New package `internal/repo`** (Git, GitHub, timing):
```go
type Session struct{ ID, Cwd string }
type Options struct {
	Git, GH  func() string // full path, or ""
	Path     string
	Home     string
	Sessions func() []Session
	Active   func() bool // a phone is connected
	Settings func() model.GitSettings
	OnChange func()
	Log      *slog.Logger
}
func New(Options) *Watcher
func (w *Watcher) Run(ctx context.Context)
func (w *Watcher) Event(e agent.Event)   // never blocks
func (w *Watcher) Wake()                 // the first phone connected, or a setting changed
func (w *Watcher) Fill([]model.Session)  // sets Repo, Test and Note
func (w *Watcher) Detail(id string) (model.RepoDetail, bool)
func (w *Watcher) URL(id string) string  // of the pull request, or ""
func (w *Watcher) Status() model.GitStatus
```
`publishSessions` calls `Fill`. Flags `-git` and `-gh` name other programs; with `-fake` and without them, neither exists.

**Phone port**

| Request | Right |
|---|---|
| `GET /api/repo?id=<session>` → `RepoDetail` | `read`, **and** the request came encrypted (`r.TLS`, or under the Tailscale name). Otherwise 403: "Not allowed on this phone" or "Needs an encrypted connection". No pull request: 404 "No pull request" |
| `POST /api/session` with `op` `pr`: opens the pull request on the Mac | `keys`. The address comes from `gh`'s answer, only `https://` and without a user name |

### 48.6 Texts

**Editor, Settings page, new part "Git"**
- Tick box "Show the Git status of sessions' folders" (on).
- Tick box "Ask GitHub about pull requests" (off). Below, always, dim: "The command gh then asks GitHub about the pull request of each session's branch, with your own sign-in. GitHub learns the repository, the branch and when you work there. Nothing else is sent, and %NAME% never sees your sign-in."
- State line, while the page is open every 5 s:

| State | Text |
|---|---|
| `git` false | "Git wasn't found on this computer." |
| `missing` | "The command gh isn't installed." |
| `signedout` | "gh isn't signed in. In a terminal, run: gh auth login" |
| `failed` | "GitHub couldn't be asked. It is tried again by itself." |
| `waiting` | "Nothing asked yet. It starts when a phone is connected." |
| `ok` | "Last answer from GitHub: 2 min ago" |

**Editor, Phones page:** fifth right `read`: "Read titles and names"; short "read titles"; dim "Titles of pull requests and names of checks. Only over an encrypted connection." It isn't part of "Full control"; with all five the line says "Full control, read titles". "Tick all" ticks the first four.

**Phone, tile:** `note` replaces the project line, in the colour of errors.

**Phone, session sheet,** under the head, drawn by `web/extra/git.js`:

| Line | Example |
|---|---|
| Branch | "main", "main, 2 ahead, 1 behind", "main, no upstream", "At commit 1a2b3c4". A worktree adds ", worktree" |
| Operation | "Rebase in progress" |
| Files | "5 changed, 2 untracked", "3 conflicts, 5 changed", "No changes". A stash adds ", 1 stashed" |
| Failed | "Git status isn't available", only without older values; else the values and their age |
| Pull request | "Pull request 123, open, approved". Words: open, draft, merged, closed; approved, changes requested, review required; has conflicts |
| Checks | "Checks: 12 passed, 1 failed, 2 running". Parts with 0 are left out; none at all: "No checks" |
| Tests | "Last test command passed, 4 min ago: go test". Failed: "failed". With `edited`: ", before the latest edits" |

- With `read` and encrypted: the title below the pull request line, and the names of failed and running checks, at most 10.
- With `keys` and a pull request: row "Open pull request on the Mac".
- **View-only:** the same lines without title, names and row. **Plain Wi-Fi:** the same, and never title or names.

### 48.7 Safety of running Git where an agent works

| Risk | Closed or accepted |
|---|---|
| Repository settings or hooks start a program (`core.fsmonitor`, filters, hooks, pager) | **Closed.** The sandbox lets only the Git program itself run. It passes the sandbox on to anything it starts. The options for fsmonitor, hooks and LFS also keep Git from trying. A repository can make Git start Git again. That one can do nothing more than the first |
| An agent in its own sandbox writes such a setting so that we run it outside | **Closed** by the same rule. This is the reason for the sandbox |
| Git writes or locks something and disturbs the agent | **Closed.** No writing at all, and no optional locks |
| Git contacts a server (missing objects, credentials) | **Closed.** No network |
| A very large repository | Accepted: 5 s, then 5 minutes of rest |
| Git reads a prepared repository and crashes, or is taken over through a bug | Accepted, contained by the sandbox. It can still read files, but can't write, send or start anything |
| `gh` reads the repository's remotes and contacts a server | Accepted, only with the switch on. It talks to hosts it knows |
| macOS asks whether Sidekey may read Documents, Desktop or Downloads | Accepted: once, if a project lies there. "Don't Allow" means no Git status for it |
| `sandbox-exec` is marked as deprecated by Apple | Accepted. If it is missing or fails, there is no Git status. **Never without the sandbox** |

### 48.8 Rules

Rules 1–55 are unchanged. Rule 38's table gets the two requests above. Rule 48's recording stays as it is, since the new fields are left out when empty.

| Rule | Statement | Test |
|---|---|---|
| **56** | Git runs only for folders of listed sessions, only while a phone is connected and the setting is on, and within the limits of 48.2 | `TestRule56`, `internal/repo`, with a stand-in |
| **57** | Nothing in a repository can start a program other than Git itself, write a file or use the network through us. A Git started that way stays in the same sandbox. Without the sandbox, Git isn't run | `TestRule57`, `internal/repo`: the real Git on a repository in a temporary folder with a filter (in `.gitattributes` and in `info/attributes`), an fsmonitor program, a hook and a pager, each of which would leave a file |
| **58** | Reading the status changes nothing in the repository | `TestRule58`, same place: every file's bytes and time before and after, also with a touched file and a lock present |
| **59** | GitHub is asked only with the switch on, with exactly the command and environment of 48.3, and never more often than stated there | `TestRule59`, `internal/repo`, with a stand-in for `gh` |
| **60** | Titles and names of checks leave the Mac only in answer to a phone with `read`, over an encrypted connection. They are never in the stream | `TestRule60`, `internal/httpd` |
| **61** | A test result is shown only for one plain test command whose exit code is known | `TestRule61`, `internal/agent` and `internal/claude`: a table with at least 40 commands |
| **62** | The log holds no branch, title, check name, address or folder | `TestRule62`, `cmd/deck` |

### 48.9 Sizes

| | Line |
|---|---|
| Binary | + 6 steps on what item 1 ends with |
| First load, download | + 150 bytes (tile line and its colour) |
| `git.js` | 1,800 to download |

### 48.10 Tasks

| Task | Owns | Needs |
|---|---|---|
| **Q0** Contracts | `internal/model/*`, `internal/store/*` | item 1 accepted |
| **Q1** Git and GitHub | `internal/repo/*` | Q0 |
| **Q2** Events | `internal/{agent,claude,codex}/*` | Q0 |
| **Q3** Servers | `internal/httpd/*`, `internal/actions/*` | Q1, Q2 |
| **Q4** Program | `cmd/deck/*` | Q3 |
| **Q5** Pages and mock | `web/phone/deck.js`, `web/shared/keys.css`, `web/extra/{session,git}.js`, `web/admin/{settings,phones}.js`, `cmd/mockdeck/*` | Q0 |
| **Q7** End-to-end | `test/e2e/*` | Q4 |

Order: Q0; then Q1, Q2 and Q5 together; then Q3, Q4, Q7. `Q1` needs `agent.Event`'s new fields: Q0 adds them to `internal/agent/agent.go` once, and Q2 takes that file over.

**Stand-ins**
- **Git:** tests use the real Git, but only on repositories they create in `t.TempDir()`, with `HOME` set to an empty folder there. Tests about timing use a script.
- **`gh`:** always a script in a temporary folder that notes its arguments and environment and prints a prepared answer. The real one is never started.

**Checks**
- **Q0:** version 3 becomes 4; `FullControl` stays four; `read` can be stored and is refused nowhere but at use.
- **Q1:** rules 56 to 59; every line kind of the status; each operation; worktree, detached head, empty repository, path with a line break; every answer of `gh`; the hour limit.
- **Q2:** rule 61; the recording of rule 48 unchanged.
- **Q3:** rule 60; `pr` without a pull request; an address that isn't `https`.
- **Q4:** rule 62; with `-fake` and no flags, no program is started.
- **Q5:** the mock gets `-git none|clean|busy|failed` (default `busy`: conflicts, a rebase, failed checks, a failed test on three sessions). In Chrome at 360 px: all lines of 48.6, with `view`, `full` and `read`, in Matte, Glass and Paper; the settings states.
- **Q7:** `TestGitStatus` (a temporary repository; a change and an event; the counts arrive; the index file is untouched), `TestGitHubSwitch` (off: the stand-in was never called; on: called once with the exact arguments; counts in the stream, title only for a phone with `read` over TLS).

**Accept:** `make check && make e2e && make app`, the measured sizes, and screenshots of a session sheet with everything on it in two looks.

**All agents:** the standing rules of 43.10. Never run `gh`. Never run Git in a repository that isn't made by the test itself; the project's own is only for the coordinator. Never contact anything on the network.

### 48.11 Hand check by the user

| # | Do this | You should see |
|---|---|---|
| 1 | Open the deck, tap a session in a project with Git | Branch and counts, the same as `git status` says. macOS may ask once about a folder such as Documents |
| 2 | Let Claude change a file | The count follows within a few seconds |
| 3 | Let Claude run the project's tests | "Last test command passed" or "failed", with the right name |
| 4 | Editor, Settings, "Git": read the text, then tick "Ask GitHub about pull requests" | "Last answer from GitHub: …", or what is missing |
| 5 | A session on a branch with a pull request | Number, state and check counts as on GitHub. **Note any difference** |
| 6 | "Open pull request on the Mac" | The right page |
| 7 | Phones page, "Change…", tick "Read titles and names". Only over an encrypted connection | Title and names of failed checks on the phone |
| 8 | Work for an hour with a phone connected | Claude and Git as quick as before, no message about a lock |

---

## 49. Follow-ups 27

I read the committed code of L1, the macro tests, and Chrome's source for its video wake lock. I ran nothing.

### 49.1 Rulings

**A. The video hides the look: change (L1b).** The coder's idea is right, and it doesn't weaken keeping awake.

- **Checked in Chrome's source** (`video_wake_lock.cc`, `main`): the screen stays on while the video plays, the page is visible, and the video's box lies more than 75 % inside the window and fills more than 20 % of it. Whether something is painted **over** it isn't looked at. The box doesn't change, so nothing changes for Chrome.
- iPhone: not checked, as before. A real phone confirms it (49.4).

*In `web/phone/app.css`,* after `.awake`:
```css
/* The wall again, above the video, which would hide the one of the body. */
.wall::after {
  content: "";
  position: fixed;
  inset: 0;
  z-index: -1;
  background: var(--wall, var(--bg));
  pointer-events: none;
}
```
It comes after the video in the same layer, so it covers the video and stays behind the keys. `.wall` in `keys.css` stays, for the editor's preview and the first moment. `.awake` stays exactly as it is: no `opacity`, `visibility`, `display` or size may be set on it.

**B. The pair leaves the list.** Faint text is only ever drawn on wells. The glass line of 46.6 now reads: "*Glass:* text and the five colours `--g-accent`, `--g-dim`, `--g-ok`, `--g-bad`, `--g-busy` on `--glass`; `--g-faint` on `--glass-well`; …". No value changes. `TestRule52` drops the logged pair, so nothing is measured without being asserted.

**C. The look comes late: change (L1b).** The deck now waits for the look, but at most 1.5 s. The single black frame before it is accepted: avoiding it would need a script that blocks every load.

**D. Lamps on low keys: change (L1b).** In `look.css`, all three lines `--lamp-y: 2px;` (Soft, Glass, Contrast) become:
```css
  --lamp-y: clamp(0px, 100cqh - 69px, 2px);
```
The lamp then ends where the name's box begins at every height, as in Matte: at the edge up to 69 px, 1 px down at 70, 2 px down from 71. The height is that of the key, because the value is worked out where it is used.

**E. Words broken in Contrast: change (L1b, L3).** Names and labels are already set in 600, and 700 only makes them wider. The rule goes:
```css
[data-style="contrast"] .key :is(.label, .name) {
  font-weight: 700;
}
```
- `font-weight` also leaves the list of allowed properties in rule 54.
- The line for Contrast in the editor becomes "Strong outlines, no shades" (L3, `web/admin/look.js`).

**F. `wear()`: accepted.** It is the phone's part of rule 55.

**G. All accepted.** Pale icons on Paper stay a point for the real icons on the user's phone.

**H. Macro tests (Q6b)**

| Test | Ruling |
|---|---|
| `TestInjection`, `TestUnlessPort` | `detachWait` to 60 s, as in `TestDetachResult`. Their commands end by themselves |
| `TestCancelWhileDetaching` | `detachWait` to 60 s as well. The step's own 100 ms then always end first, however slow the machine |
| `TestDetachSurvivesCancel` | Stays at 300 ms. Instead of sleeping 500 ms, it waits until the run shows step 2, at most 60 s |
| `rig.finish`, `pidFrom` | Give up after 60 s by the clock, not after a number of rounds |

The four overrides use one helper that restores the value.

### 49.2 `dress`, new version (C)

Replaces the code from `let looks;` to the end of `dress`:
```js
let looks; // settled once the file with the looks is there, or can't be had
const tint = () => {
  document.querySelector('meta[name="theme-color"]').content = getComputedStyle(document.documentElement)
    .getPropertyValue('--bg').trim();
};
// Dresses the page. The file with the looks is loaded only for one that isn't the default.
function dress(look) {
  const { dataset } = document.documentElement;
  const plain = !look || (look.style === 'matte' && look.theme === 'graphite');
  if (plain) {
    delete dataset.style;
    delete dataset.theme;
  } else {
    Object.assign(dataset, { style: look.style, theme: look.theme });
    looks ??= new Promise((settle) => {
      document.head.append(el('link', {
        rel: 'stylesheet',
        href: '/s/extra/look.css',
        onLoad: () => {
          tint();
          settle();
        },
        onError: settle,
      }));
    });
  }
  tint();
  store.set('deck.look', plain ? null : JSON.stringify(look));
}
```
The last lines of the file:
```js
wear(stored);
const device = await loadDevice();
// The deck appears in its look, but doesn't wait for it for long.
await Promise.race([looks, new Promise((go) => { setTimeout(go, 1500); })]);
if (device) start(device);
```
With the default look, `looks` is empty and nothing waits.

### 49.3 Tasks

| Task | Owns | Checks |
|---|---|---|
| **L1b** | `web/phone/{app.js,app.css}`, `web/extra/look.css`, `web/web_test.go` | `make lint-web size-web`, rules 51 to 54, and the cases below |
| **L3** | One text in `web/admin/look.js`, in its running task | |
| **Q6b** | `internal/macro/{shell_darwin_test,engine_test}.go` | `go test -race -count=10 ./internal/macro` |

L1b and Q6b can run now, beside L2 and L3.

*Cases for L1b, in Chrome at 360×740 against the mock:*
1. `navigator.wakeLock` removed, one tap, then all four themes in Matte and Glass: the wall looks the same before and after the tap. The video still plays, and its box still fills the window.
2. Default look: the 11 screens are the same as before, pixel for pixel, also after the tap.
3. `look.css` 1 s late, with a stored look: the deck appears only in its look. Blocked: it appears at once in the default look. 3 s late: in the default look after 1.5 s, then it changes.
4. Session keys of 60, 67, 70, 71 and 92 px height in all four styles, with "typescript-66": lamp and letters don't touch.
5. Contrast at 360 px with "Namespace allocation": the same line breaks as in Matte.

**For the acceptance of item 1,** the 16 screenshots of 46.8 are taken with `wakeLock` removed and after a tap, since that is how most of the deck is used today.

### 49.4 Hand check of 46.9: added steps

| # | Do this | You should see |
|---|---|---|
| 3a | Over plain Wi-Fi, with Paper or Glass: tap any key once | The background stays as it is. It doesn't turn black |
| 8a | Over plain Wi-Fi, with a look other than the default: leave the deck open for 10 minutes without touching it, longer than the phone's screen timeout | The screen stays on. **Note it if it goes dark** |

---

## 50. Acceptance of item 1: room on the first load, styles and themes

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `b612311`, 27 December 2026:

| Check | Result |
|---|---|
| `make check` | exit 0, 24 packages ok |
| `make e2e`, three times | ok each time |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | 9,567,106 bytes of 10,485,760 (after phase 3: 9,534,066; the line of 45.4 for this item is 9,648,242) |
| First load | 30,969 bytes to download of 32,768 (before: 32,028); 79,929 of source of 83,968 |
| On-demand files | `look.css` 1,555, `sheets.js` 1,655, `session.js` 1,464; 4,674 together of 32,768 |
| Setup page | 2,935 and 6,952, unchanged |

Rules 51 to 55 each have their numbered test. `web/extra/look.css` was compared with 46.4 byte for byte after L1, and after L1b differs only by the changes of 49.1 D and E.

**Screenshots I reviewed** (360×740, the keep-awake video playing, as most of the deck is used today): all four styles in all four themes on a page of keys and a page of sessions; Glass and Paper with an open sheet and an approval; the editor's Look page in Glass with Moss and in Contrast with Paper. Nothing cut by round corners, lamps clear of text, sheets readable over Glass, the approval screen untouched by any look. Not judged: pale app icons on Paper, because the mock draws flat squares; daylight legibility and paging speed, which need a real phone.

The copy for the user's hand check (46.9 with the steps of 49.4) is `bin/deck-looks`.

**A coordinator's choice, for the planner to confirm or correct.** The editor's preview box has `padding: 12px` instead of `0 12px`. With "padding as on the phone" read literally, the top row's lamps lay on the box's edge and the preview looked cropped; on a phone the top line and the page marks give that room.

**Notes of L1b, L2, L3, L4 and Q6b, not ruled on.**

1. (L1b) After the tap that starts the video, the labels of the top strip differ by one level of 255 at their edges; the wall below the strip is identical in all eight looks checked.
2. (L1b) The first load right after pairing has no stored look, so the 1.5 s wait does not apply and the default look can show briefly.
3. (L2) `folders...` is read as the full list of a page's folders. The editor's port serves `sheets.js` and `session.js`, which could not be imported there, since they import from `/s/phone/`; the editor loads only `look.css`.
4. (L3) A choice's key shows only the choice's name; preview keys are out of the tab order and hidden from screen readers; the dim lines under the choices use the small type size; at 960×700 the Look page scrolls, so the preview can leave the view while a theme is chosen; the mock does not refuse unknown look words.
5. (L4) `codexFound` checks only the folder, while the editor also refuses a `-codex-home` whose files link into the real folder. With `-fake` and without `-dev`, the user's Codex folder is checked for existence. Two existing tests gained `t.Setenv("CODEX_HOME", "")`.
6. (Q6b) Two tests run `exec sleep 30`, so a stall of more than 30 s would still fail them; `waitGone` gives up after 200 rounds; a test cannot raise the product's 200 ms dial timeout.

---

## 51. Key sizes, the volume slider and widgets

Item 3 of 45.2. Starts when item 2 (section 48) is accepted. Nothing here is built yet.

### 51.0 Notes of section 50

| Note | Ruling |
|---|---|
| 0. Preview box `padding: 12px` | Confirmed |
| 1. Strip labels differ by one level of 255 | Accepted |
| 2. Default look can show briefly right after pairing | Accepted, happens once per phone |
| 3. `folders...` is the full list; the editor loads only `look.css` | Accepted. The editor doesn't load the new files either |
| 4. Look page | Accepted, with one change: the preview stays in view while the page scrolls (`position: sticky; top: 0; align-self: start` on its box). Task R3 |
| 5. `codexFound`, `-fake` without `-dev`, two `t.Setenv` | Accepted |
| 6. `exec sleep 30`, 200 rounds, 200 ms dial timeout | Accepted |

### 51.1 Decisions in short

- **Four sizes:** 1×1, 2×1 (wide), 1×2 (high), 2×2. Any key can have any size. The slider is always two high.
- **Sideways, every page fits.** The Mac works out the places, not the phone. This replaces the fallback to the upright grid in 45.3 (reason in 51.3).
- **The slider is vertical.** Up and down belong to it, sideways still turns the page. A tap does nothing.
- **Three widgets:** Sessions, Git status, Clock. All three use what the phone already has, so **the Mac does no extra work and sends nothing extra**.
- `state.widgets` of 45.3 isn't built now. It comes with its first user, the usage widget of item 5. Its place is fixed in 51.6.
- One new request: `POST /api/slide`.
- Styles for large keys, slider and widgets are in a file loaded on demand. The first load grows by 500 bytes at most.

### 51.2 Contracts

```go
// model
const ConfigVersion = 5
const MaxSpan = 2
const (
	ActSliderVolume   = "slider.volume"
	ActWidgetSessions = "widget.sessions"
	ActWidgetGit      = "widget.git"
	ActWidgetClock    = "widget.clock"
)
Key.W, Key.H int         // `json:"w"`, `json:"h"`: 1 or 2, always written, after Slot
KeyView.Side, W, H int   // `json:"side"`, `json:"w"`, `json:"h"`; Side: top left cell in the sideways 6×4 grid
AudioState.HasVolume bool // `json:"hasVolume"`

type SlideRequest struct { // POST /api/slide
	RID   string `json:"rid"`
	KeyID string `json:"keyId"`
	Value *int   `json:"value"` // 0 to 100; nil is refused, so a missing value never means silence
}

// platform
Audio.HasVolume bool // there is an output whose volume can be set
```

- **Migration 4 → 5:** every key of every page gets `"w":1,"h":1`. Nothing else changes, so an old deck looks the same.
- **Rights** (`actionNeeds`): `slider.volume` → `keys`; the three widgets → `""`.
- **Fields** (`actionFields`): none for `slider.volume`, `widget.sessions` and `widget.clock`; `widget.git` takes `project`, optional, checked with `refProblem`.
- **Symbols:** one new, `clock`: `M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18M12 7v5l3 2`. In `model.Symbols` and `symbols.js`, last in both.
- **Automatic symbols:** slider `vol-up`, Sessions `terminal`, Git `branch`, Clock `clock`.
- **`ref`:** for `widget.git` the **name** of the project, or `""`. The phone already sees project names on session tiles. Never the ID or the folder.
- **`BuildLayout`** sorts the keys of a page by `slot` and fills `Side`, `W`, `H`.
- **`HasVolume`:** `d != 0 && m.canSet(d, output, volume)` in `mixer.get`; true by default in the fake platform. `readPlatform` copies it.

**Validation,** per key, in this order. The first problem is reported.

| Check | Path | Text |
|---|---|---|
| Key on a sessions page | `.slot` | as today |
| Slot outside 0–23 | `.slot` | as today |
| `w` or `h` not 1 or 2 | `.w` or `.h` | "Not a valid size" |
| Leaves the 4×6 grid | `.slot` | "The key doesn't fit there" |
| Covers a cell of an earlier key | `.slot` | "Slot is taken" |
| `slider.volume` with `h` 1 | `.h` | "A slider is two keys high" |

**Session pages** fill themselves. They have no keys and so no sizes; all tiles stay 1×1.

**`POST /api/slide`** goes through `p.act` like every other action (rate, request ID) and calls `Actions.Slide(ctx, keyID string, value *int, may)`:

| Case | Answer |
|---|---|
| Key not in the configuration | as in `Press`: "This key no longer exists" |
| Key isn't `slider.volume` | `ErrInvalid`, "This key isn't a slider" |
| No right `keys` | `ErrForbidden`, by `permit` |
| `value` missing, under 0 or over 100 | `ErrInvalid`, "The request isn't valid" |
| Otherwise | `Platform.SetVolume(value)`, errors through `failure`; status `ok` |

- The right is checked before the kind of key, as in `Press`.
- `SetVolume` above 0 also unmutes; that stays.
- `Press` on the slider or a widget ends in the existing default: "This key is handled on the phone".
- No log line per request.

### 51.3 Placement

**Upright:** `slot` is the top left cell; the key covers `w` × `h` cells.

**Sideways,** in `internal/actions/layout.go`:
```go
// sideways returns the top left cell of each key in the sideways grid of 6 by 4.
// keys are in the order of their slots.
func sideways(keys []model.Key) []int
```
1. Take the keys in the order of `slot`. Give each the first cell, row by row, where all its cells are inside the grid and free.
2. If a key finds none, drop the result and start again in this order: 2×2, then 1×2, then 2×1, then 1×1; within one size by `slot`.

**The second try always works:**
- 2×2 keys fill a band of two rows from the left, then the next band. 1×2 keys go on from there in the same way.
- With an even number of 1×2 keys, every row then has an even number of free cells side by side, so the 2×1 keys use all of them.
- With an odd number, each of two rows loses one cell. But then the upright page has at least two cells with 1×1 keys or nothing, because each of its rows has four cells. So there is room.

I also simulated 200,000 random pages: the first try failed on 25,064, the second on none. If the function still finds no place, that is a bug: it returns `slot` for all keys and the test fails.

**On the phone** (`deck.js`, exact):
```js
const area = (slot, columns, { w = 1, h = 1 } = {}) => `${Math.floor(slot / columns) + 1} / ${(slot % columns) + 1} / span ${h} / span ${w}`;

// The cells that no key covers.
function free(keys, at, columns) {
  const taken = new Set(keys.flatMap((k) => [0, 1, columns, columns + 1]
    .filter((_, i) => i % 2 < k.w && i >> 1 < k.h).map((d) => k[at] + d)));
  return Array.from({ length: 24 }, (_, i) => i).filter((i) => !taken.has(i));
}
```
- In `rebuild`, a page of keys appends one node per key in the order received, then one empty cell for each entry of `free(keys, 'slot', 4)`. Its sideways cell is the entry with the same index in `free(keys, 'side', 6)`. Both lists have the same length.
- Each of these nodes gets two properties with `node.style.setProperty`: `--up` = `area(slot, 4, key)` and `--side` = `area(side, 6, key)`. The page's rules for styles allow this; it isn't a `style` attribute.
- Key nodes get `data-w` and `data-h`. Session tiles get none of this.
- `app.css`: `.page > .key { grid-area: var(--up, auto); }`, and in the block for sideways `.page > .key { grid-area: var(--side, auto); }`. Turning the phone needs no script.

### 51.4 Files loaded on demand

New: `web/extra/widgets.js` and `web/extra/widgets.css`. Needed if any page of the shown profile has a key that is wider or higher than 1, or one whose kind starts with `slider.` or `widget.` ("live").

**`widgets.js`** imports only from `/s/shared/` and exports:
- `ready`: a promise. The module appends `<link rel="stylesheet" href="/s/extra/widgets.css">` to the head; `ready` settles on load and on error.
- `mountLive(node, key, tools)` → `{ update(data, allowed), destroy() }`.

**`deck.js`:**
```js
const isLive = (key) => /^(slider|widget)\./.test(key?.kind);
let widgets = null; // the module, once it is there
let asked = false;

function bringWidgets() {
  if (widgets || asked) return;
  asked = true;
  import('/s/extra/widgets.js').then(async (module) => {
    await module.ready;
    widgets = module;
    update(data);
  }, () => {}); // asked for again after the next loss of the connection
}
```
- `update` sets `asked = false` while `data.link !== 'on'`. After `rebuild` it calls `bringWidgets()` if the profile needs the file and the link is on.
- The `mark` in `rebuild` gets ` ${!!widgets}` at its end, so the page is built again once, and never under a finger.
- `makeKey`: with `widgets` there and a live key, after `keys.push(record)`: `record.live = widgets.mountLive(node, record.key, tools); return node;`. No `attachPress` from the deck.
- `patch`: `if (record.live) { record.live.update(data, can(key.need)); return; }` first.
- `rebuild` calls `destroy` of all live records before it clears `keys`.
- `handlers`: `if (isLive(key)) return {};` before the `switch`.
- `tools`: `slide(id, value)`, `openApproval`, `openSession`, `showPage`, `sessionsPage()` (ID of the first sessions page in `pages`, or undefined), `buzz`, `now`. `app.js` passes `slide: (keyId, value) => net.act('/api/slide', { keyId, value })` and `now: net.now`.

**Until the file is there, or if it can't be loaded,** a live key shows its symbol and label and does nothing. A large ordinary key works and has the small picture.

### 51.5 `web/extra/widgets.css`, complete

No colour value, shadow or gradient, so rule 53 holds. All four styles come from the existing variables.

```css
/* Large keys, the slider and the widgets. Colours and type come from tokens.css,
   surfaces from the look. */

.key[data-h="2"] .art {
  top: 8px;
  bottom: 36px;
  align-items: center;
}

.key[data-h="2"] .label {
  -webkit-line-clamp: 3;
}

.key[data-w="2"][data-h="2"] .art img {
  width: min(44cqmin, 100cqh - 84px);
  height: min(44cqmin, 100cqh - 84px);
}

.key[data-w="2"][data-h="2"] .art svg {
  width: 44px;
  height: 44px;
}

.key[data-w="2"][data-h="2"] .art b {
  font-size: 32px;
  line-height: 44px;
}

.key[data-w="2"][data-h="2"] .art .count {
  font-size: 44px;
}

.key[data-w="2"][data-h="2"]:not([data-holdable][data-press="hold"]) .label {
  font: var(--t-button);
  -webkit-line-clamp: 2;
}

/* The slider: the level rises from the lower edge, a lamp marks its height. */
.key[data-live="slider"] {
  touch-action: pan-x;
}

.key .level {
  position: absolute;
  right: var(--inset, 0px);
  bottom: var(--inset, 0px);
  left: var(--inset, 0px);
  height: max(var(--lamp), (100% - 2 * var(--inset, 0px)) * var(--level, 0) / 100);
  border-top: var(--lamp) solid var(--text);
  background: var(--down);
  transition: height var(--d-release) ease-out;
}

.key[data-drag] .level {
  transition: none;
}

.key[data-muted] .level {
  border-color: var(--dim);
}

.key[data-fill="well"] .level {
  border-color: var(--faint);
  background: none;
}

.key .num {
  position: absolute;
  top: 11px;
  right: 0;
  left: 0;
  font: var(--t-title);
  text-align: center;
}

.key .num[data-word] {
  font: var(--t-small);
}

.key[data-live="slider"] .art {
  top: 39px;
}

.key[data-w="2"][data-live="slider"] .num:not([data-word]) {
  font-size: 28px;
  line-height: 28px;
}

/* Widgets: a few lines of text, placed like the text of a session tile. */
.key .facts {
  position: absolute;
  inset: calc(clamp(3px, 100cqh - 66px, 8px) + var(--name-y, 0px)) 3px clamp(0px, 100cqh - 66px, 7px) 6px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  color: var(--dim);
  font: var(--t-small);
  text-align: left;
}

.key .facts > * {
  flex: none;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.key .facts > b {
  color: var(--text);
  font: var(--t-key);
}

.key:not([data-compact], [data-w="2"]) .facts > b {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow-wrap: anywhere;
  white-space: normal;
}

.key[data-w="2"][data-h="2"] .facts > b {
  font: var(--t-button);
}

.key .facts > small {
  margin-top: auto;
  font: inherit;
}

.key .facts > [data-tone="call"] { color: var(--accent); }
.key .facts > [data-tone="busy"] { color: var(--busy); }
.key .facts > [data-tone="ok"] { color: var(--ok); }
.key .facts > [data-tone="bad"] { color: var(--bad); }

.key[data-old] .facts > * {
  color: var(--dim);
}

/* Sessions */
.key[data-live="sessions"] .facts > p {
  font: var(--t-key);
}

.key[data-live="sessions"][data-h="2"] .facts > p {
  line-height: 24px;
}

.key[data-live="sessions"][data-h="2"] .facts > p b {
  font: var(--t-title);
  line-height: 24px;
}

.key[data-live="sessions"][data-w="2"][data-h="2"] .facts > p {
  font: var(--t-body);
  line-height: 24px;
}

.key[data-live="sessions"][data-w="2"][data-h="1"] .facts {
  flex-direction: row;
  align-items: center;
}

.key[data-live="sessions"][data-w="2"][data-h="1"] .facts > p {
  flex: 1;
  text-align: center;
}

.key[data-live="sessions"][data-w="2"][data-h="1"] .facts > p b {
  display: block;
  font: var(--t-title);
}

/* Clock */
.key[data-live="clock"] .facts {
  align-items: center;
  justify-content: center;
}

.key[data-live="clock"] .facts > b {
  display: block;
  font: var(--t-title);
  white-space: nowrap;
}

.key[data-live="clock"][data-w="2"] .facts > b {
  font-size: 40px;
  line-height: 44px;
}

.key[data-live="clock"][data-w="2"] .facts > p {
  font: var(--t-key);
}
```

**`look.css`:** one new line, `--inset: 2px;`, in `[data-style="contrast"]`, so that the level stays inside the outline.

| Style | Large key | Slider |
|---|---|---|
| Matte | Same surface, radius 6 | Level in the pressed colour, line 3 px |
| Soft | Radius 12, the light edge once around the whole key | The same, clipped by the round corners |
| Glass | Radius 14, one outline | Level is clear (`--glass-down` over `--glass`), so the wall shows through |
| Contrast | Radius 4, outline 2 px | Level 2 px inside the outline, line 5 px |

Text on the level, calculated: at least 9.8:1 on the solid themes; in Glass 5.2 (Graphite), 4.8 (Midnight), 4.7 (Moss), 10.5 (Paper). The level alone stands out only 1.4 to 1.5:1 from the key. That is why it has the line, which reaches at least 14:1.

**What a larger ordinary key shows:** 1×2 has three lines of label instead of two. 2×1 has the same picture and a longer label. 2×2 has a larger picture, number and label. No other content. Press, hold and lamp work as on a small key and span the whole width; the hold time stays 600 ms.

### 51.6 Widgets

**Drawing.** `mountLive` sets `data-live` to `slider`, `sessions`, `git` or `clock`. A widget's node holds `.lamp` and `.facts`. In `.facts`: at most one `b` (main line), then `p` lines with an optional `data-tone`, then at most one `small` (last line). Everything goes in as text, never as markup. Content is set only when it changed.

**One timer** for all live keys: at each full minute of the phone's clock and when the page becomes visible again, it redraws clocks and ages. It stops when the last live key is destroyed.

**Order of sessions** ("first" below): `approval`, `question`, `waiting`, `failed`, `busy`, `done`, `idle`; within one status the later `startedAt` first.

| | **Sessions** `widget.sessions` | **Git status** `widget.git` | **Clock** `widget.clock` |
|---|---|---|---|
| Source | `state.sessions` | `repo`, `test` and `note` of the first session that has `repo`; with a project, only sessions whose `project` equals `key.ref` | The phone's clock |
| Main line | none | Branch; detached "At 1a2b3c4" | Time in the phone's own form, without AM/PM |
| Lines | Below | Below | Date: "Sun, Dec 27" in the phone's language |
| Last line | Label, only with `h` 2 | Project | none |
| Lamp | `call` with any waiting, else `busy` with any working, else `bad` with any failed, else `ok` with any done, else none | `bad` with a `note`, else none | none |
| Nothing to show | "No sessions" | "No Git status" and, with a project, its name as last line | |
| Tap | Below | Opens that session's sheet | Nothing; the node is `disabled` but keeps its normal surface |

**Sessions, lines,** in this order, those with 0 left out; in 1×1 only the first three:

| Text | Counts | Tone |
|---|---|---|
| "2 waiting" | `approval`, `question`, `waiting` | `call` |
| "1 working" | `busy` | `busy` |
| "1 failed" | `failed` | `bad` |
| "3 done" | `done` | `ok` |
| "4 idle" | `idle`, only if all others are 0 | none |

The number is in a `b` inside the `p`.

**Sessions, tap,** the first that applies: an item in `approvals` → `openApproval` of the first; a session that waits → `openSession`; a sessions page in this profile → `showPage`; any session → `openSession` of the first; else nothing.

**Git status, lines,** in this order. A 1×1 key shows 1, 2×1 shows 2, 1×2 shows 4, 2×2 all.

| # | Text | Left out |
|---|---|---|
| 1 | `note`, tone `bad` | without a note |
| 2 | "Merge in progress", "Rebase in progress", "Cherry-pick in progress", "Revert in progress", "Bisect in progress" | without an operation |
| 3 | "3 conflicts", else "5 changed", else "2 untracked", else "No changes" | "3 conflicts" when the note is "Conflicts" and the key is 1×1 |
| 4 | "2 ahead, 1 behind", parts with 0 left out; "No upstream" | both 0 |
| 5 | "PR 123, open" (open, draft, merged, closed) | no pull request |
| 6 | "12 passed, 1 failed, 2 running", parts with 0 left out | all 0 |

**Age:** if `repo.failed`, or `repo.at` is more than 10 minutes before `now()`, the node gets `data-old` and the last line is the age instead of the project: "12 min ago", from 60 minutes "2 h ago". `at` is the Mac's time, so `now` is the corrected one.

**View-only phones** see all three widgets. They hold nothing that a session tile or its sheet doesn't already show there.

**Read aloud:** `aria-label` is label, colon, all lines joined with commas, e.g. "Sessions: 2 waiting, 1 working". Nothing is announced by itself.

**Place for usage (item 5):** kind `widget.usage`. Its content comes in `state.widgets[<key ID>]` with the four fields of 45.3 (`text`, `value`, `state`, `at`), worked out only while such a key exists and a phone is connected. It is drawn in the same `.facts`: `text` as main line, `value` as a bar, `at` for the same age rule. Until then the Mac refuses the kind as "Unknown action".

**Not built**

| Candidate | Why not |
|---|---|
| Battery of the Mac | Needs new system code and its own events. Of little use at a desk |
| Battery of the phone | Not available on iPhones, and on Android only over HTTPS |
| Read-only volume meter | The slider is that already on a phone without `keys` |

### 51.7 The slider

**Behaviour**

| Step | What happens |
|---|---|
| Finger down | Position noted, pointer captured. **Nothing changes and nothing lights up** |
| Tap | Nothing. The volume never jumps to the finger |
| Movement under 8 px, or more sideways than up or down | Nothing. On a sideways swipe the browser takes over and turns the page |
| 8 px up or down | Dragging starts **from the current value**, without a jump. Short vibration |
| Dragging | The key's height, but at least 160 px, is 0 to 100. The finger may leave the key. At 0 and 100 it buzzes once, and moving back works at once |
| Release | The last value stays and is always sent |
| Interrupted (`pointercancel`, lost capture, connection lost) | Same as release |
| Second finger | Ignored |

Page swipes that start on another key and cross the slider never move it, because it didn't get the first touch.

**Sending:** one request at a time, at most one every 80 ms, always the newest value. That is 12 a second, so 18 of the 30 allowed remain for other keys.

**The Mac's value** is ignored while dragging, while a request is under way, and for 500 ms after the last answer. Then it counts again, also when someone uses the volume keys of the Mac.

**Shown**

| Case | Number | Symbol | Surface |
|---|---|---|---|
| Normal | "38%" | `vol-up` | normal |
| Muted | "Muted"; the level stays, its line dims | `vol-mute` | normal. Dragging shows the number and unmutes |
| No output, or one without a volume control | "Unavailable" (small) | `vol-up` | `well`, disabled, level 0 |
| Without the right `keys` | "38%" or "Muted" | as above | `well`, disabled. This is the read-only meter |
| Request failed | The Mac's value again | | Label shows the message for 3 s, buzz `fail`, dragging ends |

**Accessibility:** the node keeps `button` as element and gets `role="slider"`, `aria-orientation="vertical"`, `aria-valuemin="0"`, `aria-valuemax="100"`, `aria-valuenow`, `aria-valuetext` ("38 percent", "Muted, 38 percent", "Unavailable") and `aria-label` (the label). Keys: arrows 5, Page Up and Down 20, Home 0, End 100. The keys "Louder" and "Quieter" remain the simple way for everyone else.

**Code,** exact:
```js
const DEAD = 8; // px before a finger moves the value
const TRAVEL = 160; // px, the shortest way from 0 to 100
const GAP = 80; // ms between two requests
const QUIET = 500; // ms after an answer in which the Mac's value waits
const STEPS = {
  ArrowUp: 5, ArrowRight: 5, ArrowDown: -5, ArrowLeft: -5, PageUp: 20, PageDown: -20, Home: -100, End: 100,
};
const pause = (ms) => new Promise((go) => { setTimeout(go, Math.max(ms, 0)); });

function mountSlider(node, key, { slide, buzz }) {
  const level = el('span', { class: 'level' });
  const num = el('span', { class: 'num' });
  const art = el('span', { class: 'art' });
  const label = el('span', { class: 'label' });
  node.replaceChildren(level, num, art, label);
  let audio = null;
  let on = false; // it can be moved
  let allowed = false;
  let value = 0; // the one on screen
  let drag = null; // {id, x, y, base, moving}
  let wanted = null; // still to be sent
  let sending = false;
  let quiet = 0;
  let later = 0;
  let problem = '';
  let problemTimer = 0;

  const busy = () => !!drag?.moving || sending;

  function draw() {
    if (!audio) return;
    if (!busy() && performance.now() >= quiet) value = audio.volume;
    const muted = audio.muted && !busy();
    const word = audio.hasVolume ? '' : 'Unavailable';
    const well = !allowed || !audio.hasVolume;
    node.dataset.fill = well ? 'well' : 'normal';
    node.disabled = well;
    node.toggleAttribute('data-muted', muted);
    node.toggleAttribute('data-drag', !!drag?.moving);
    node.style.setProperty('--level', word ? 0 : value);
    num.toggleAttribute('data-word', !!word);
    num.textContent = word || (muted ? 'Muted' : `${value}%`);
    const name = muted ? 'vol-mute' : 'vol-up';
    if (art.dataset.art !== name) {
      art.dataset.art = name;
      art.replaceChildren(symbol(name));
    }
    label.textContent = problem || key.label;
    node.setAttribute('aria-valuenow', value);
    node.setAttribute('aria-valuetext', word || `${muted ? 'Muted, ' : ''}${value} percent`);
  }

  function say(message) {
    clearTimeout(problemTimer);
    problem = message;
    problemTimer = setTimeout(() => {
      problem = '';
      draw();
    }, 3000);
  }

  async function send() {
    if (sending) return;
    sending = true;
    while (wanted !== null) {
      const next = wanted;
      const started = performance.now();
      wanted = null;
      try {
        await slide(key.id, next);
        quiet = performance.now() + QUIET;
      } catch (error) {
        wanted = null;
        drag = null;
        quiet = 0;
        say(error.message);
        buzz('fail');
      }
      await pause(GAP - (performance.now() - started));
    }
    sending = false;
    draw();
    clearTimeout(later);
    later = setTimeout(draw, QUIET + 20);
  }

  function set(next) {
    if (next === value) return;
    value = next;
    wanted = next;
    if (next === 0 || next === 100) buzz('down');
    send(); // first, so that draw knows that a value is under way
    draw();
  }

  function end() {
    if (!drag) return;
    drag = null;
    draw();
  }

  const listeners = {
    pointerdown(e) {
      if (drag || e.button !== 0 || !on) return;
      drag = { id: e.pointerId, x: e.clientX, y: e.clientY };
      node.setPointerCapture(e.pointerId);
    },
    pointermove(e) {
      if (e.pointerId !== drag?.id) return;
      if (!drag.moving) {
        const dy = Math.abs(e.clientY - drag.y);
        if (dy < DEAD || dy <= Math.abs(e.clientX - drag.x)) return;
        Object.assign(drag, { moving: true, y: e.clientY, base: value });
        buzz('down');
        draw();
      }
      const raw = drag.base + ((drag.y - e.clientY) / Math.max(node.offsetHeight, TRAVEL)) * 100;
      const next = clamp(Math.round(raw), 0, 100);
      // At an end the start goes along, so that turning back works at once.
      if (raw < 0 || raw > 100) Object.assign(drag, { y: e.clientY, base: next });
      set(next);
    },
    pointerup(e) {
      if (e.pointerId !== drag?.id) return;
      listeners.pointermove(e);
      end();
    },
    pointercancel(e) { if (e.pointerId === drag?.id) end(); },
    lostpointercapture(e) { if (e.pointerId === drag?.id) end(); },
    // A drag that turns sideways stays a drag.
    touchmove(e) { if (drag?.moving && e.cancelable) e.preventDefault(); },
    contextmenu(e) { e.preventDefault(); },
    keydown(e) {
      const step = STEPS[e.key];
      if (!step || !on) return;
      e.preventDefault();
      set(clamp(value + step, 0, 100));
    },
  };
  for (const [type, fn] of Object.entries(listeners)) node.addEventListener(type, fn, { passive: false });
  // role, aria-orientation, aria-valuemin, aria-valuemax and aria-label are set here once.

  return {
    update(data, may) {
      audio = data.state.audio;
      allowed = may;
      on = may && audio.hasVolume && data.link === 'on';
      if (!on) end();
      draw();
    },
    destroy() {
      clearTimeout(later);
      clearTimeout(problemTimer);
    },
  };
}
```
If anything in this code doesn't work as the table says, the coder stops and reports. No value is changed without asking.

### 51.8 The editor (Layout page)

**Library:** new group "Widgets" between "Actions" and "Macros", with "Volume slider", "Sessions", "Git status", "Clock". Same rows, same drag. New keys get `w: 1, h: 1`; the slider `w: 1, h: 2`. The label is the name; the slider's is "Volume".

**Grid**
- All 24 cells get a fixed place (`cell.style.gridArea`). A cell with a key spans `w` × `h` and carries `data-w` and `data-h`; the cells it covers are `hidden`.
- Widgets show their symbol and label there, not live content.
- The cell under the pointer is worked out from the pointer's position and the grid's rectangle, for dragging over and dropping. Both listeners move from the cells to the grid, so gaps count too.
- When a large key is dragged, the cell where it was grabbed is remembered. The new top left cell is the one under the pointer minus that offset.
- While dragging or resizing, one frame (`div.l-drop`) shows the exact target area: in the text colour if it fits, in red if not. It replaces `data-drop` on cells.

**What may go where.** The target area is `w` × `h` from the target cell.

| Case | Result |
|---|---|
| Area inside the grid, no other key in it | Moves or is placed |
| Library item on a cell where a key starts, and the area touches only that key | Replaces it, as today. The new key has its own first size |
| Moved key; the area touches exactly one key, of the same size, that starts at the target cell | The two swap, as today |
| Anything else | Refused. **Nothing moves aside.** Text below |

**Resizing with the pointer**
- The selected key has a corner mark at its lower right (`button.l-size`, `tabindex="-1"`, `aria-hidden="true"`). None on a draft.
- Drag with pointer capture. The width becomes 2 when the pointer is more than 1.5 cells right of the key's left edge, else 1; the height likewise. So it snaps to the nearest corner.
- The frame shows the size. Release applies it as **one** undo step. Escape and `pointercancel` drop it. A size that doesn't fit is refused on release.

**Resizing with the keyboard,** on a selected cell: Shift+Alt+Right two wide, Shift+Alt+Left one wide, Shift+Alt+Down two high, Shift+Alt+Up one high. Tested before the existing Alt+arrow, which still moves by one cell. Plain arrows step over the whole key and land on the key that covers the next cell; at the edge the focus stays.

**Panel of a key:** new choice "Size" after the fields of the action: "Normal", "2 wide", "2 high", "2 wide, 2 high". The slider has only the last two. If the choice doesn't fit, the list goes back and the text shows below it.

| Action | Fields shown |
|---|---|
| Volume slider, Sessions | Label, Action, Size |
| Git status | Action, "Project" (first entry "Whichever needs you first", then the projects), Size |
| Clock | Action, Size |
| All others | As today, and Size |

- When the action changes to one of the four, `icon` becomes automatic, `hold` false and the label the new name.
- "Volume slider" is offered under "Action" only if the key is two high or could be.
- A project that a Git status key uses can't be deleted on the Macros page, in the same way as one used by a "New Claude session" key.

**Texts,** in the line under the grid or below "Size":

| Case | Text |
|---|---|
| Dropped or moved where it can't go | "It doesn't fit there" |
| Larger, another key there | "Another key is in the way" |
| Larger, at the edge | "The key would leave the page" |
| Slider made one high | "A slider is two keys high" |
| No free place for a normal key | "This page is full", "That page is full" (as today) |
| No free place for a larger one | "No room for this size", on another tab "No room for this size on that page" |

**`layout.css`,** added; `.cell[data-drop]` goes:
```css
.layout .l-drop {
  z-index: 2;
  border-radius: var(--radius);
  outline: 2px solid var(--text);
  outline-offset: -2px;
  pointer-events: none;
}
.layout .l-drop[data-bad] { outline-color: var(--bad); }
.layout .l-size {
  position: relative;
  z-index: 3;
  place-self: end;
  width: 24px;
  height: 24px;
  padding: 0;
  border: 0;
  background: none;
  cursor: nwse-resize;
  touch-action: none;
}
.layout .l-size::after {
  content: "";
  position: absolute;
  right: 6px;
  bottom: 6px;
  width: 9px;
  height: 9px;
  border: solid var(--text);
  border-width: 0 2px 2px 0;
}
.layout .cell[data-h="2"] .art { top: 8px; bottom: 36px; align-items: center; }
.layout .cell[data-h="2"] .label { -webkit-line-clamp: 3; }
.layout .cell[data-w="2"][data-h="2"] img {
  width: min(44cqmin, 100cqh - 84px);
  height: min(44cqmin, 100cqh - 84px);
}
.layout .cell[data-w="2"][data-h="2"] svg { width: 44px; height: 44px; }
.layout .cell[data-w="2"][data-h="2"] b { font-size: 32px; line-height: 44px; }
.layout .cell[data-w="2"][data-h="2"] .label { font: var(--t-button); -webkit-line-clamp: 2; }
```

### 51.9 Rules

Rules 1–62 are unchanged. Rule 10's list gets `SlideRequest` ("keyId rid value"), rule 38's table the new request and the four kinds. Rule 52 gets one pair: Glass, text on `--glass-down` over `--glass`, each over `bg`, `--pool-a` and `--pool-b`.

| Rule | Statement | Test |
|---|---|---|
| **63** | Only the four sizes are stored. No key leaves the grid or overlaps another, and a slider is two high | `TestRule63`, `internal/store` |
| **64** | Sideways, every key of every valid page has a place, inside the grid and without overlap | `TestRule64`, `internal/actions`: the pages of the test data and 20,000 random valid pages with a fixed seed, filled at different densities; it must meet pages where the first try fails |
| **65** | `/api/slide` can only set the volume, only from 0 to 100, only for a slider key of the layout and only with `keys`. A missing value is refused | `TestRule65`, `internal/httpd` |
| **66** | A widget makes the Mac do and send nothing: the state is the same with and without widgets, pressing one is refused, and the layout holds at most a project's name | `TestRule66`, `internal/httpd` |
| **67** | A tap or a sideways swipe never changes the volume | `TestRule67`, `web`: the slider's only `touch-action` is `pan-x`, and `none` appears nowhere in `widgets.css`. The behaviour itself: Chrome checks of R1 and the hand check |

### 51.10 Sizes

| | Line | Estimate |
|---|---|---|
| Binary | + 4 steps on what item 2 ends with (45.4 allowed 5) | 2 to 3 |
| First load, download | **+ 500** (45.4 allowed 700) | about 430 |
| `widgets.js` | 2,800 to download | about 2,300 |
| `widgets.css` | 900 to download | about 700 |

**Why 500:** item 1 ended at 30,969, about 1,040 above the plan of 45.4. 1,799 bytes are left, and the other items may use 1,100 of them. 700 here would leave nothing.

**On demand:** 3,700 instead of 2,000. Item 1 ended 626 under its figure, so the sum of 45.4 grows to about 14,500 of 32,768.

A task that passes its line stops and reports.

### 51.11 Tasks

| Task | Owns | Needs |
|---|---|---|
| **R0** Contracts | `internal/model/*`, `internal/store/*`, `internal/platform/*`, `internal/osx/audio/*`, `web/shared/symbols.js` | item 2 accepted |
| **R1** Servers, program and mock | `internal/actions/*`, `internal/httpd/*`, `cmd/deck/*`, `cmd/mockdeck/*` | R0 |
| **R2** Phone | `web/phone/{deck,app}.js`, `web/phone/app.css`, `web/extra/{widgets.js,widgets.css,look.css}`, `web/web_test.go` | R1 |
| **R3** Editor | `web/admin/{layout,look,macros}.js`, `web/admin/{layout,look}.css` | R1 |
| **R4** End-to-end | `test/e2e/*` | R1 |

Order: R0, R1; then R2, R3 and R4 together.

**Mock:** `BuildLayout` as in the program; `/api/slide` with the same answers; flags `-audio ok|muted|none` (default `ok`) and `-lag <ms>` (delay of the answer to `/api/slide`, default 0). `full.json` gets a second page of keys, valid as a whole, with one key of each size, the slider in 1×2 and 2×2, and each widget in all four sizes where they fit; what doesn't fit goes on a third page.

**Checks**
- **R0:** rule 63; versions 1 to 4 become 5, all keys 1×1; `HasVolume` with a device, without one, and with one that has no control (the existing stand-in for the hardware; **never the real volume**).
- **R1:** rules 64 to 66, 10 and 38. 13 slides within one second pass the rate limit.
- **R2,** in Chrome at 360×740 and 740×360, against the mock, with touch emulation:
  - All sizes, all four styles in Graphite and Paper; keys as low as 62 px (window 360×480): no text on another.
  - Turning the phone and back: every key keeps its size, nothing is missing.
  - Slider: tap, 7 px, sideways swipe starting on it (page turns, value the same), slow and fast drag, past both ends and back, release outside the key, second finger, `pointercancel` during a drag, `-lag 400` (no jumping back), `-audio muted` and `none`, a phone without `keys`, connection lost during a drag, all keyboard steps.
  - `web/extra/widgets.js` blocked: symbols and labels show, ordinary keys work; after a reconnect with the file back, the widgets appear.
  - A deck without large or live keys never requests the two files.
- **R3,** in Chrome at 960×700 and 1400×900: place, move, swap, refuse and resize with pointer and keyboard; each is one undo step; a large key grabbed at its lower right cell lands where the frame showed; Escape during a resize; the panel fields of 51.8; the project in use.
- **R4:** `TestSizes`: a stored version 4 opens as 5; a 2×2 saved through the editor arrives in a `layout` event with `w`, `h`, `side`; an overlap gives 422 with the path. `TestSlide`: 40 sets the fake volume to 40 and unmutes, and the state follows; 101 and a missing value are refused; a view-only phone gets "Not allowed on this phone". All with `-fake`.

**Acceptance by the coordinator:** `make check && make e2e && make app`, the measured sizes, rules 63 to 67 each with its test, and these screenshots:
1. The mock's page with all sizes at 360×740 in the 16 looks.
2. The same page sideways in Matte and Glass.
3. The slider at 0, 38, 100, muted, unavailable and without the right, in all four styles with Graphite and Paper.
4. All widgets in all sizes in Matte, Glass and Paper; an old Git status; no sessions.
5. The editor with a selected 2×2 key, and with the red frame.

Look for: text on text at the lowest height, the level line clipped at round corners, branch names cut in the middle of a word, orange used for anything that doesn't wait for the user. If something looks wrong, it comes back to me; no coder changes a value.

**All agents:** the standing rules of 43.10. Never change the Mac's volume or mute; only the fake platform and the mock. Never contact anything on the network.

### 51.12 Hand check by the user

| # | Do this | You should see |
|---|---|---|
| 1 | Open the deck after the update | Everything where it was |
| 2 | Editor, Layout: select a key and drag its corner | It snaps to two wide or high. Over another key the frame is red and nothing changes |
| 3 | Drag "Volume slider", "Sessions", "Git status" and "Clock" onto a page | They appear on the phone within a second |
| 4 | Tap the slider | Nothing |
| 5 | Drag up and down on it, slowly and quickly, with sound playing | The volume follows without jumps. **Note if it feels late or too sensitive** |
| 6 | Swipe sideways, starting on the slider, ten times | The page turns each time, the volume never changes |
| 7 | Start dragging up, then move sideways without lifting | The volume keeps following, the page stays |
| 8 | Press the volume keys of the Mac | The slider follows |
| 9 | Mute, then drag | "Muted", then the number, and sound again |
| 10 | Connect a monitor or dock without a volume control, if you have one | "Unavailable" |
| 11 | Turn the phone sideways | All keys are there, in their sizes |
| 12 | Tap "Sessions" while Claude waits | The request opens |
| 13 | Compare "Git status" with `git status` | Same branch and counts |

### 51.13 Left out, and why

| Left out | Reason |
|---|---|
| Free sizes, 3 or more cells | On a phone, a 2×2 key already takes half the width. Four sizes also always fit sideways |
| Moving other keys aside | One drag could rearrange a page the user knows by heart |
| Sideways slider | It would fight with turning pages |
| Mute by tapping the slider | A tap is too easily an accident. "Mute sound" is a key of its own |
| Dials | On glass a dial is a slider that is harder to use |
| Charts | A number and a colour answer the question at a glance, without a library |
| Brightness | No public system function for it |
| Volume per app | Needs an audio driver on the Mac |
| Separate layout for sideways | Twice the work for the user. The sideways order follows from the upright one |

### 51.14 What was checked

- **Checked:** the code this changes; the placement by argument and by 200,000 random pages; the contrast values by calculation; that the page's rule for styles covers attributes and files, not properties set by script.
- **Not checked, only on a phone:** the feel of 8 px, 160 px and 80 ms; that iPhones respect `pan-x` here; that a drag turning sideways stays a drag on both systems. For the last two the code has a second safeguard (`touchmove`, and `pointercancel` ends the drag cleanly). Whether TalkBack and VoiceOver can move the slider is open; "Louder" and "Quieter" remain.
- **Not measured:** all sizes in 51.10 are estimates.

---

## 52. Follow-ups 28

Section 51 was already delivered and stays valid, with the corrections in 52.6.

### 52.1 The three gaps in reading Git (A)

**1 and 2. Attributes are read again.** `GIT_ATTR_SOURCE` goes. The sandbox alone already keeps filters from starting, so the variable cost correct counts and gained nothing. SHA-256 repositories work again as well.

Git LFS needs three more options. LFS marks its filter as required, so a touched file would otherwise make the whole status fail.

**3. The folder is fixed.** `--work-tree=<top>` goes before everything else. It overrides `core.worktree`, so the status is always about the folder with `.git`, and that is never the home folder.

**The command of 48.2 becomes:**
```
/usr/bin/sandbox-exec -D GIT=<git> -p <profile> <git> --no-pager --work-tree=<top>
  -c core.fsmonitor=false -c core.hooksPath=/dev/null
  -c filter.lfs.clean= -c filter.lfs.process= -c filter.lfs.required=false
  status --porcelain=v2 --branch --show-stash --ahead-behind
  --untracked-files=normal --ignore-submodules=all --no-renames -z
```
The environment is the same without `GIT_ATTR_SOURCE`; the profile is unchanged. I ran this form read-only in the project's own repository with Git 2.54.0. It exits 0, and the output is the same with and without `--work-tree`. **Not checked by me:** the `eol=crlf` case, SHA-256, LFS and `core.worktree`. The tests below must show them.

**48.7, first row,** now reads: "**Closed.** The sandbox lets only the Git program itself run. It passes the sandbox on to anything it starts. The options for fsmonitor, hooks and LFS also keep Git from trying."

**What can still differ from `git status`** (added to 48.2):

| Case | Shown |
|---|---|
| A file renamed and staged | Two changed files instead of one |
| A touched file with LFS or another filter | Can count as changed until Git is next used there |
| A touched file with another filter marked as required (git-crypt, for example) | "Git status isn't available", or the older values with their age |
| A repository whose `core.worktree` really is elsewhere | Counts for the folder with `.git` |

**Tests** (rule 57 keeps its number and statement)
- The five traps, with attributes now read: each still leaves a file without the sandbox and none with it.
- New traps: `filter.x.process`; a filter marked as required; a filter whose program is Git itself (`<git> init <marker folder>`). None may leave anything.
- `*.txt text eol=crlf`, file just checked out: 0 changed.
- An LFS attribute with `filter.lfs.required=true` and a trap as its program, file touched: the status succeeds and the trap leaves nothing.
- `git init --object-format=sha256`: right counts.
- `core.worktree` pointing to a folder with three files, and to the test's home folder: neither is counted.

**If any trap leaves something, stop and report.** Don't add options until it passes.

### 52.2 Rulings (B to E)

| # | Ruling |
|---|---|
| 4 | **Confirmed.** Both are right |
| 5 | **Change:** `agent` exports `Visible`; `repo` uses it and its copy goes. What is shown for approval and elsewhere must not drift apart. The test cases stay in `agent` |
| 6 | Accepted, with one **change:** a pull request counts for the note only while it is `open` or `draft`. Otherwise a merged one with a failed check would mark the tile until the branch changes |
| 7 | Accepted |
| 8 | **`at: 0` is the contract** for "no older values". `git.js` uses `repo.at > 0` instead of `branch \|\| commit`. In practice both give the same result |
| 9 | **Change to `OnChange`:** also call it when the new `At` is 5 minutes or more after the one last announced for that repository. Otherwise a quiet repository looks old on the phone although it is read every minute. The rest is accepted: the last test run comes from hooks, not from Git |
| 10 | Accepted, both |
| 11 | Accepted. A program started from the Finder doesn't have these variables anyway |
| 12 | Accepted; exact requirements for Q4 in 52.4 |
| 13 | Accepted |
| 14 | **Change,** see 52.3. Agents often use `-run 'A\|B'` |
| 15 | **Change,** see 52.3 |
| 16 | **Yes, wider, for `Pushed` only,** see 52.3. A wrong hit costs one question to GitHub |
| 17 | Accepted |
| 18 | **Change:** the payload gets `"error": "Exit code 1"`. The recording of rule 48 must stay byte for byte the same; if it doesn't, stop and report |
| 19 | See 52.5 |
| 20 | Accepted, also the cut at 320 px. **Change:** the spoken label of a tile gets the note at its end, after a comma |
| 21 | Accepted, all |
| 22 | **Two changes** in `git.js`. (a) The state follows each name: "lint: failed", "build: running". (b) If `pr.at` is more than 20 minutes before `now()`, the pull request line ends with its age: "Pull request 123, open, 35 min ago". The normal rhythm is 10 minutes, so this shows only when asking fails or is held back. The title that isn't asked for again: accepted, reopening the sheet does it |
| 23 | Accepted |
| 24 | Accepted |

### 52.3 Test commands and pushes (`internal/agent/testrun.go`)

**Quotes (14).** A character is refused only where the shell would act on it.

| Where | Refused |
|---|---|
| Outside quotes | As now: `\|` `;` `&` `<` `>` backtick, brackets, `#` at the start of a word |
| Inside `'…'`, or after `\` | Nothing |
| Inside `"…"` | Only a backtick and `$(` |
| Anywhere | A line break, as now |

The allowed `&&` and `2>&1` count only when they are not quoted. Row `go test -run 'TestA|TestB' ./...` of the table now gives "go test". New rows:

| Command | Name |
|---|---|
| `go test -run "TestA\|TestB" ./...` | go test |
| `pytest -k 'a and (b or c)'` | pytest |
| `pytest "tests/a.py::t[1]"` | pytest |
| `go test "$(go list ./...)"` | none |
| ``go test "`go list`"`` | none |
| `go test 'a' \| tail` | none |

**Runs that test nothing (15).** No result if any word after the beginning is one of these, or is one of these followed by `=`:

| For | Words |
|---|---|
| All | `-h`, `--help`, `--version`, `--list`, `--list-tests`, `--listTests`, `--collect-only`, `--co`, `--no-run`, `--dry-run`, `--show-only`, `--showConfig` |
| go test | `-c`, `-list`, `-n` |
| make test, make check | `-n`, `--just-print`, `--recon`, `-q`, `--question`, `-t`, `--touch` |
| mvn test | `-DskipTests`, `-Dmaven.test.skip` |
| gradle test | `-m` |
| ctest | `-N` |
| dotnet test | `-t` |
| vitest | `list` |

One row in the table for each word. If a word is refused wrongly, only a result is missing.

**Failures that aren't test failures:** exit codes from 126 up give no result: not executable, not found, ended by a signal. A failing `cd` still shows "failed". Accepted: it is rare, and the agent's own output says why.

**`Pushes`** no longer needs a simple command. The tool must be `Bash` and the command must match:
```
(?:^|[^\w.-])(?:git(?:\s+-C\s+\S+)?\s+push|gh\s+pr\s+(?:create|ready|merge|close|reopen|edit|review))\b
```
- `gh pr view` and `gh pr checks` no longer count. They change nothing, and an agent that waits in a loop would use up the 60 questions an hour.
- It applies to Claude and Codex, after success and failure, as now.
- Rows that match: `git add -A && git commit -m x && git push`; `git -C web push`; `gh pr create --body "$(cat <<EOF …)"` over several lines.
- Rows that don't: `git stash push`; `git pushed`; `mygit push`; `gh pr view`; `gh pr checks --watch`.

### 52.4 What Q4 must guarantee (12)

| Option | Exactly |
|---|---|
| `Git` | Found as in 48.2, all links resolved, never `/usr/bin/git`. The answer is kept. Look again only if there was none (at most once a minute) or the file is gone |
| `GH` | `exec.LookPath` with links resolved, or `""`. Not kept; it only looks at files |
| `Settings` | From an `atomic.Pointer[model.GitSettings]`, set at the start and after each saved configuration, **before** `Wake`. Never through `Store.Config()`: that decodes the whole configuration, and `Fill` runs with every state |
| `Active` | `hub.Phones() > 0` |
| `OnChange` | `publishSessions` |
| `Fill` | Inside `hub.Update` in `publishSessions`, right after `s.Sessions = a.table.View()` |

**Order of locks:** hub, then watcher. I checked that the watcher calls `Active`, `Sessions`, `Settings` and `OnChange` without holding its own lock. That must stay so.

### 52.5 Public documentation (19)

The rule becomes, for all sections: **"Never contact a device, an account or a service. Reading public documentation and public source code is allowed."** Conditions:
- Requests hold no name, path, text or code of this project or its user.
- Tests and the program itself never do it.
- The report lists the pages that were read.

What the Q2 coder did was right.

### 52.6 Corrections to section 51

| Where | Change |
|---|---|
| 51.6, age | A `repo` with `failed` and `at` 0 has no values: treat it as "No Git status". The 10 minutes stay and are safe because of ruling 9 |
| 51.10, first load | 31,101 now, so 1,667 are left. Items 4 to 10 may use 950. The 500 of item 3 leave 217 |
| 51.10, on demand | 6,459 now. With item 3 and the rest of 45.4 about 14,460 of 32,768 |
| 51.11, order | R0 starts when Q7 is accepted |

### 52.7 Tasks

| Task | Owns | Needs | Beside Q3 |
|---|---|---|---|
| **V1** Test commands, pushes, `Visible` | `internal/agent/*`, `internal/claude/*`, `internal/codex/*`, `internal/model/testdata/hooks/post-tool-failure.json` | none | Yes |
| **V2** Reading Git | `internal/repo/*` | V1, for `agent.Visible` only; everything else can start at once | Yes |
| **V3** Pages | `web/extra/git.js`, `web/phone/deck.js`, `cmd/mockdeck/git.go` and its test | none | Yes |
| **Q4** Program | as before | Q3, V2 | |

**Checks**
- **V1:** the tables of 52.3; rule 61; the recording of rule 48 unchanged; exit codes 1, 2, 125, 126, 127, 130.
- **V2:** the tests of 52.1; rules 56 to 59, with the new command and environment pinned; a merged pull request with failed checks gives no note; an unchanged repository calls `OnChange` again after 5 minutes and not before (with a changed clock, no waiting).
- **V3:** the mock can give `at: 0` for a first failure and a `pr.at` 35 minutes old. In Chrome at 360 px: names with their state, the age on the pull request line, no "years ago" anywhere, the note in the spoken label. First load at most + 40 bytes.

**Coordinator:** after V1 and V2, `make check`; after Q7, the acceptance of 48.10.

**All agents:** the rules of 48.10, with the new wording of 52.5.

### 52.8 Hand check of 48.11: changes

| # | Change |
|---|---|
| 1 | Compare with `git status`. A staged rename counts as two; a new folder counts once |
| 3 | Also with a command such as `go test -run 'A\|B'`. A command that ends in `\| tail` shows no result: its exit code is that of `tail` |
| 5 | Let Claude commit and push in one command: the pull request follows within about 15 seconds. If the push itself takes longer, it can take up to 10 minutes |

---

## 53. Follow-ups 29

### 53.1 Rulings

| # | Ruling |
|---|---|
| 1 | Accepted: `notfound` |
| 2 | Accepted. Two checks at a place where an address is opened are right |
| 3 | Accepted, also for `-fake` |
| 4 | Accepted. Q7 must then do it for real: watcher, stream and `/api/repo` in one test, with a phone with `read` and one without |
| 5 | Accepted, and right. My table forgot `$'…'` |
| 6 | Accepted. `make test -nk` shows "passed" for a run that tested nothing. Rare, and only a label |
| 7 | Accepted. The pull request then follows within 10 minutes |
| 8 | Accepted, all as intended |
| 9 | The block is right. "Before everything else" meant before the `-c` options and the command |
| 10 | Right, that was meant |
| 11 | Accepted |
| 12 | **Enough; no code change, only words** (below) |
| 13 | Accepted. The table of 52.1 already says so. Not tested stays noted |
| 14 | Noted, no consequence |
| 15 | Accepted, and right |

### 53.2 Git as its own filter (12)

What the coder found is what the profile says: Git may start Git. It is harmless for these reasons:
- The second Git is in the same sandbox: no writing, no network, no other program.
- A filter of one word can't carry arguments. With arguments Git needs a shell, and the shell is refused.
- Its output goes back to the first Git only, which uses it to compare a file.
- The limit of 5 s ends both.

**Rule 57** now reads: "Nothing in a repository can start a program other than Git itself, write a file or use the network through us. A Git started that way stays in the same sandbox. Without the sandbox, Git isn't run."

**48.7, first row,** as in 52.1, with this at its end: "A repository can make Git start Git again. That one can do nothing more than the first."

No task. The coordinator changes both texts. The statement in the comment of `TestRule57` follows when that file is next touched.

---

## 54. Alerts in the open page; switching on agent state

Item 4 of 45.2. Nothing here is built yet.

### 54.1 Decisions in short

| Decision | Why |
|---|---|
| **Everything happens on the phone.** The Mac isn't changed: no setting, no new request, configuration version stays 5 | The stream already carries every status |
| **Each phone chooses for itself,** in the sheet behind the profile name, next to "Vibration" | The phone on the desk may ring and switch, the one in the pocket not |
| **Alerts for:** needs you, error, done. Done only after at least 30 s of work | Short turns are watched at the computer anyway. More would be noise |
| **The message is one line at the right of the top strip.** It stays until you have seen it. No pop-up, no cards | A message that vanishes after some seconds is missed by whoever looks up later |
| **Vibration on, sound off, switching off** at first | Vibration is on today. Sound disturbs others |
| **Switching goes to the sessions page, never into a request** | A screen that opens by itself could take a tap meant for something else |
| **It comes back by itself** | Otherwise every request would leave the deck on the wrong page |
| Code in `web/extra/alerts.js`, loaded once the deck is up | The first load has 1,644 bytes left for seven items |

45.4 planned no extra file for this item. That changes to one.

### 54.2 What alerts, and when

**Moments,** from the change of a session's status:

| Moment | Condition | Vibration | Sound | Line in the strip |
|---|---|---|---|---|
| **Needs you,** answered on this phone | A new approval or question, phone has `approve` | `call`, as today | `call` | None. The orange strip "1 waiting for you" shows it, as today |
| **Needs you,** otherwise | `approval` or `question` on a phone without `approve`; `waiting` on any phone | `call` | `call` | "At computer: API refactor" |
| **Error** | → `failed` | `fail`, as today for keys | `fail` | "Error: API refactor" |
| **Done** | → `done`, at least 30 s after the session began to work, and "Alert when done" is on | `done` (new: 40 ms) | `done` | "Done: API refactor" |

- **Began to work:** the last change from `idle`, `done` or `failed` to any other status. A session already at work when the page is opened counts as long.
- **Done and Error wait 1.5 s.** The status must still be the same then. All that end in this time make one alert, the most serious.
- **No alert** when `approval` or `question` becomes `waiting`: you know about that one. Only the line appears.
- **No alert** for a session whose own sheet is open.

**The line in the strip**

| | |
|---|---|
| Place | Right side, where "Full screen" is otherwise. "Reconnecting" and "Can't reach …" come first, then this line, then "Full screen" |
| While something waits for you | The strip is orange as today; its right side shows the profile |
| One session | "Needs approval: ", "Question: ", "At computer: ", "Error: " or "Done: ", then the name of the session |
| Several | "1 waiting, 1 failed, 3 done", parts with 0 left out |
| Colour | Orange if one needs you, else red with an error, else the normal text colour |
| Too long | Cut with "…" at the end; the word at the start always shows. At most 60 % of the width |
| Tap | One: its sheet opens. Several: the sessions page; without one in this profile, the sheet of the most serious |
| Ends | With the tap, or when the status changes: a new prompt, someone looked at it on another phone, or 30 minutes after "done" |

Names of sessions are already on every phone's tiles, so nothing private is added. The line never shows a title, a branch or a prompt.

**Situations**

| Situation | Behaviour |
|---|---|
| Page just opened | What is there is the start. No alert |
| Page was hidden or the phone locked | No alert at that time. On return: what ended meanwhile is in the line, without vibration or sound. A waiting request opens at once, as today |
| Connection lost with the page visible | What changed meanwhile alerts after reconnecting |
| Several phones | Each alerts by its own choices. An answer or a look on one ends the line on all |
| View-only phone | Alerts and line, as in the table |
| Plain Wi-Fi | Everything works. Vibration and sound need no encrypted connection |
| Keep-awake video | Not affected. It has no sound track and stays muted |
| iPhone | No vibration, because Safari has none. Sound is the only signal there |

**Sound:** short tones made by the browser, no files.

| Kind | Tones |
|---|---|
| `call` | 660 Hz, then 880 Hz |
| `done` | 784 Hz |
| `fail` | 440 Hz, then 330 Hz |

Browsers allow sound only after a tap on the page. After opening the deck, the first tap anywhere allows it. An alert before that is silent.

### 54.3 Going to the sessions page

Only with "Go to sessions when needed" on.

1. A session starts to need you: `approval`, `question` or `waiting`, coming from any other status.
2. The deck goes to the sessions page of the shown profile, to the part with that session. If the profile has none, or it is already shown, nothing happens.
3. It goes only when the deck is **calm**: no finger down, no sheet or screen open, and no touch in the last 2 s. It waits for that for up to 10 s, then gives up. The strip and the tile still show the request.
4. It returns to the page from before, when all sessions that called have not needed you for 10 s, and the deck is calm again.
5. If you change the page yourself, or the profile changes, it doesn't return. Leaving the sessions page during a request is respected: only a **new** one goes there again.

**After each such change, keys don't react for 0.4 s.** So a tap on its way can't press a key that has just appeared.

A reload opens the page you chose yourself; pages reached this way are not remembered. The profile never changes.

### 54.4 The sheet

The rows below the profiles, in this order, each with "On" or "Off" at its right like "Vibration" today:

| Row | At first | Stored as |
|---|---|---|
| "Vibration", only where the phone can | On | `deck.buzz` (as today) |
| "Sound". Switching it on plays the `call` tones | Off | `deck.sound` |
| "Alert when done" | On | `deck.done` |
| "Go to sessions when needed", only if any profile has a sessions page | Off | `deck.visit` |

Below them the dim line: "Alerts work while the deck is open."

### 54.5 Code

**`web/phone/feel.js`:** `PATTERNS` gets `done: 40`. `buzzOn` and `toggleBuzz` are replaced by:
```js
// A choice of this phone, kept in its storage.
const choice = (key, first) => {
  const on = () => (store.get(key) ?? (first ? '1' : '0')) === '1';
  return { on, toggle: () => store.set(key, on() ? '0' : '1') };
};
export const choices = {
  buzz: choice('deck.buzz', true),
  sound: choice('deck.sound', false),
  done: choice('deck.done', true),
  visit: choice('deck.visit', false),
};
```

**`web/extra/alerts.js`,** complete:
```js
// Alerts in the open page: the line in the strip, sound, and going to the
// sessions page. It reads the status of sessions and sends nothing.

import { buzz, choices } from '/s/phone/feel.js';

const LONG = 30000; // ms a session must have worked for its end to alert
const SETTLE = 1500; // ms an end must last; those within it are told together
const CALM = 2000; // ms without a touch before the page may change
const PATIENCE = 10000; // ms in which it may still change for a request
const LINGER = 10000; // ms without a request before it changes back
const NEEDS = ['approval', 'question', 'waiting'];
const RESTING = ['idle', 'done', 'failed'];
const WORDS = {
  approval: 'Needs approval', question: 'Question', waiting: 'At computer', failed: 'Error', done: 'Done',
};
// kind: tones, as frequency and start in seconds
const NOTES = {
  call: [[660, 0], [880, 0.14]],
  done: [[784, 0]],
  fail: [[440, 0], [330, 0.16]],
};

let audio = null;
let unlocked = false;
let pauseTimer = 0;

// Wakes the sound output and lets it sleep again soon.
async function wake() {
  audio ??= new AudioContext();
  clearTimeout(pauseTimer);
  await audio.resume();
  pauseTimer = setTimeout(() => audio.suspend(), 1500);
}

async function play(kind) {
  if (!choices.sound.on()) return;
  const asked = Date.now();
  try { await wake(); } catch { return; }
  if (Date.now() - asked > 1000) return; // allowed too late, by a later tap
  for (const [frequency, start] of NOTES[kind]) {
    const at = audio.currentTime + start;
    const tone = audio.createOscillator();
    const gain = audio.createGain();
    tone.frequency.value = frequency;
    gain.gain.setValueAtTime(0.0001, at);
    gain.gain.exponentialRampToValueAtTime(0.25, at + 0.01);
    gain.gain.exponentialRampToValueAtTime(0.0001, at + 0.22);
    tone.connect(gain).connect(audio.destination);
    tone.start(at);
    tone.stop(at + 0.24);
  }
}

// Some browsers let a page make sound only once a tap has started it.
addEventListener('pointerup', () => {
  if (unlocked || !choices.sound.on()) return;
  unlocked = true;
  wake().catch(() => { unlocked = false; });
}, true);

export function createAlerts({ can, deck, openSession, isOpen, changed }) {
  let seen = null; // session ID → {status, since}; since: when its work began, or null
  let list = [];
  const news = new Map(); // session ID → the status it is in the line for
  const ending = new Set(); // sessions that have just ended
  let endTimer = 0;
  let trip = null; // {ids, until}; once on the sessions page {ids, from, at, free}
  let tripTimer = 0;

  const statusOf = (id) => seen.get(id)?.status;
  const needy = (id) => NEEDS.includes(statusOf(id));

  function signal(kind) {
    buzz(kind);
    play(kind);
  }

  function settle() {
    endTimer = 0;
    const ended = [...ending].filter((id) => ['done', 'failed'].includes(statusOf(id)) && !isOpen(id));
    ending.clear();
    if (!ended.length) return;
    for (const id of ended) news.set(id, statusOf(id));
    signal(ended.some((id) => statusOf(id) === 'failed') ? 'fail' : 'done');
    changed();
  }

  // One step of going to the sessions page and back.
  function step() {
    tripTimer = 0;
    const now = Date.now();
    trip.ids = trip.ids.filter(needy);
    if (trip.from) {
      if (deck.spot() !== trip.at) trip = null; // the user has moved on
      else if (trip.ids.length) trip.free = 0;
      else if (!trip.free) trip.free = now;
      else if (now - trip.free >= LINGER && deck.calm(CALM)) {
        deck.goTo(trip.from);
        trip = null;
      }
    } else if (!trip.ids.length || now > trip.until) {
      trip = null;
    } else if (deck.calm(CALM)) {
      const from = deck.spot();
      const at = deck.sessionsSpot(list.find((s) => s.id === trip.ids[0]).slot);
      trip = at && at !== from && deck.goTo(at) ? { ids: trip.ids, from, at, free: 0 } : null;
    }
    if (trip) tripTimer = setTimeout(step, 500);
  }

  function visit(id) {
    if (!choices.visit.on()) return;
    trip ??= { ids: [] };
    trip.ids.push(id);
    trip.until = Date.now() + PATIENCE;
    tripTimer ||= setTimeout(step); // after the deck has drawn this state
  }

  // Takes in the sessions of a state. quiet: the page was hidden meanwhile.
  function update(sessions, quiet) {
    const first = !seen;
    const before = seen ?? new Map();
    const now = Date.now();
    let loud = false;
    seen = new Map();
    list = sessions;
    for (const { id, status } of sessions) {
      const was = before.get(id);
      const prior = was?.status ?? 'idle';
      const since = RESTING.includes(status) ? null : was?.since ?? (first ? -Infinity : now);
      seen.set(id, { status, since });
      if (first || prior === status) continue;
      if (NEEDS.includes(status)) {
        const fresh = !NEEDS.includes(prior);
        // What this phone can answer has the orange strip and its own signal.
        if (status === 'waiting' || !can('approve')) {
          news.set(id, status);
          loud ||= fresh;
        }
        if (fresh && !quiet) visit(id);
      } else if (status === 'failed' || (status === 'done' && choices.done.on()
        && was && was.since !== null && now - was.since >= LONG)) {
        if (quiet) news.set(id, status);
        else ending.add(id);
      }
    }
    for (const [id, status] of news) if (statusOf(id) !== status) news.delete(id);
    if (loud && !quiet) signal('call');
    if (ending.size) endTimer ||= setTimeout(settle, SETTLE);
  }

  // The line for the strip, or null.
  function line() {
    if (!news.size) return null;
    const ids = [...news.keys()];
    const failed = (id) => news.get(id) === 'failed';
    const top = ids.find(needy) ?? ids.find(failed) ?? ids[0];
    const { name, slot } = list.find((s) => s.id === top);
    const counts = [
      [ids.filter(needy).length, 'waiting'],
      [ids.filter(failed).length, 'failed'],
      [ids.filter((id) => news.get(id) === 'done').length, 'done'],
    ];
    return {
      text: ids.length === 1 ? `${WORDS[news.get(top)]}: ${name}`
        : counts.filter(([n]) => n).map(([n, word]) => `${n} ${word}`).join(', '),
      tone: (needy(top) && 'call') || (failed(top) && 'bad') || 'news',
      open() {
        news.clear();
        changed();
        if (ids.length === 1 || !deck.goTo(deck.sessionsSpot(slot))) openSession(top);
      },
    };
  }

  return { update, line, signal };
}
```

**`web/phone/deck.js`**
- State: `let touched = -Infinity; let deaf = 0;`. `release` sets `touched = performance.now()`.
- `enabled` in `makeKey` gets `&& performance.now() >= deaf`.
- New, and returned next to `update` and `showPage`:
```js
  // For changes of the page that no finger asked for.
  const nameOf = (page) => `${profile.id} ${page.id} ${page.n}`;
  const spot = () => (profile ? nameOf(pages[index]) : '');
  const calm = (ms) => !held && !document.getElementById('layers').childElementCount
    && performance.now() - touched >= ms;
  function sessionsSpot(slot) {
    const page = pages.find((p) => p.sessions && p.n === Math.floor(slot / 24));
    return page ? nameOf(page) : '';
  }
  function goTo(want) {
    const i = pages.findIndex((p) => nameOf(p) === want);
    if (i < 0) return false;
    go(i); // not remembered: a reload opens the page the user chose
    deaf = performance.now() + 400;
    return true;
  }
```
- `side` gets a child `el('span', { 'aria-live': 'polite' })`; its text goes there.
- `paintStrip`: after the two lines for a lost connection comes `else if (data.news) label = data.news.text;`. `data-tone`: `null` while `alert`; else `bad` when lost; else `data.news.tone` if the news is what is shown; else `null`.
- The tap on `side`: after the line for `trying` comes `else if (data.news) data.news.open();`.

**`web/phone/app.js`**
- `refresh` becomes `() => { data.news = alerts?.line() ?? null; deck.update(data); }`.
- New state: `alerts = null`, `asking = false`, `away = false`. On link `off`, `away = true`. On any link but `on`, `asking = false`.
- In `onEvent` for `state`, **before** `refresh()`:
```js
    if (name === 'state') {
      alerts?.update(value.sessions, away);
      away = false;
      bringAlerts();
    }
```
```js
  // The alerts come once the deck is up; without them only new approvals buzz.
  function bringAlerts() {
    if (alerts || asking) return;
    asking = true;
    import('/s/extra/alerts.js').then(({ createAlerts }) => {
      alerts = createAlerts({
        can, deck, openSession, isOpen: (id) => session?.id === id, changed: refresh,
      });
      alerts.update(data.state.sessions, true);
    }, () => {});
  }
```
- `arrived`: `buzz('call')` becomes `(alerts?.signal ?? buzz)('call')`.
- The profile sheet gets `switches` instead of `vibration`: an array of `[label, on, toggle]` as in 54.4, entries that don't apply left out. The toggle of "Sound" calls `choices.sound.toggle()` and then, if it is now on, `alerts?.signal('call')`.

**`web/extra/sheets.js`:** `mountProfiles` draws one row for each entry of `switches`, in the way it draws "Vibration" now, then the dim line of 54.4 as `p.note`.

**`web/phone/app.css`:** `.strip-main span` becomes `.strip button span`. Added:
```css
.strip-side { min-width: 0; max-width: 60%; }
.strip-side[data-tone="news"] { color: var(--text); }
.strip-side[data-tone="call"] { color: var(--accent); }
```

If this code doesn't do what 54.2 and 54.3 say, the coder stops and reports.

### 54.6 Rules

Rules 1–67 are unchanged. Rule 52 gets one pair: Glass, text and accent on the bare wall. Calculated: accent at least 4.8:1 (Paper), text at least 10.3:1.

| Rule | Statement | Test (package `web`) |
|---|---|---|
| **68** | Alerts send nothing and contact nothing, and use only a session's ID, name, slot and status | `TestRule68`: `alerts.js` imports only `feel.js`. It contains no `fetch`, `XMLHttpRequest`, `sendBeacon`, `Notification`, `serviceWorker`, `/api/`, and no `.repo`, `.test`, `.note`, `.project` |
| **69** | The page never changes by itself under a finger, with a sheet or screen open, or within 2 s of a touch. After a change, keys are deaf for 0.4 s | `TestRule69`: `goTo` is named only in `deck.js` and `alerts.js`; `goTo` sets `deaf`, and `enabled` checks it. The behaviour: Chrome checks and hand check |
| **70** | Sound and going to the sessions page are off until switched on, on that phone | `TestRule70`: the four lines of `choices`, exactly |

### 54.7 Sizes

| | Line | Estimate |
|---|---|---|
| Binary | + 1 step (45.4 allowed 2) | 0 to 1 |
| First load, download | + 350, as in 45.4 | about 280 |
| `alerts.js` | 2,300 to download | about 1,900 |

**First load:** 31,124 now, so 1,644 are left. Item 3 takes 500, this item 350, items 5 to 10 may take 600. That leaves 194. **On demand:** about 16,850 of 32,768 when all items are built.

A task that passes its line stops and reports.

### 54.8 Tasks

| Task | Owns | Needs | Beside section 51 |
|---|---|---|---|
| **W1** Mock | `cmd/mockdeck/*` | R1 | Beside R2, R3, R4 |
| **W2** Phone | `web/phone/{app,deck,feel}.js`, `web/phone/app.css`, `web/extra/{alerts,sheets}.js`, `web/web_test.go` | R2, W1 | Beside R3 and R4 |

No task for the Mac's program. The existing end-to-end tests must stay green unchanged.

**W1:** flag `-story`. After the first stream opens, by session ID of the test data:

| Second | Change |
|---|---|
| 0 | `s_2` idle, so that nothing waits |
| 8 | `s_3` done |
| 14 | `s_7` failed |
| 20 and 20.5 | `s_0` done, `s_1` done |
| 28 and 32 | `s_6` busy, then done (4 s of work) |
| 36, 40, 50 | `s_5` busy, waiting, busy |
| 66 | A tool approval, as with the existing trigger 1 |
| 120 | Back to the start, and again |

Tests of the mock run the table with a shortened unit of time.

**W2, checks in Chrome** at 360×740 and 740×360 against `-story`, with touch emulation. `navigator.vibrate` is replaced by a function that notes its calls, and `AudioContext.prototype.createOscillator` by one that counts.

*Alerts*
- One alert each at 8, 14 and 20 s (together, "2 done" added to the line), none at 32 s, one at 40 s, one at 66 s (not two).
- "Alert when done" off: nothing at 8 and 20 s, still at 14 s.
- `-may view`: the approval at 66 s alerts once and shows "Needs approval: …"; the strip isn't orange.
- Page hidden from 5 to 25 s: no alert, on return the line shows the counts.
- Line with one and with several sessions; tap; a name of 60 characters; "Reconnecting" has priority; "Full screen" comes back afterwards.
- `alerts.js` blocked: the deck works, new approvals still vibrate; after a reconnect with the file back, alerts work.
- Without a tap since loading and with sound on: no error in the console, and no late tone after the first tap.

*Switching*
- On: goes at 40 s, back at about 60 s. Off: never.
- A finger held down from 39 to 45 s: goes about 2 s after release. A sheet open from 39 to 55 s: never goes.
- Page changed by hand at 45 s: doesn't return.
- A tap 200 ms after a change does nothing; one after 500 ms works.
- Reload at 45 s: opens the user's page.
- A profile without a sessions page: nothing.

**Acceptance by the coordinator:** `make check && make e2e && make app`, the measured sizes, and screenshots at 360×740: the line with "Done", "Error" and "At computer", in the four styles with Graphite and Paper; three counts with a long profile name; the sheet with all rows; one sideways. Look for: orange only where something needs the user, no text on another, the strip calm with nothing to say.

**All agents:** the standing rules of 43.10 with the wording of 52.5.

### 54.9 Hand check by the user

| # | Do this | You should see |
|---|---|---|
| 1 | Tap the profile name | Four rows with "On" or "Off" |
| 2 | Switch "Sound" on | Two short tones. **Note whether they are loud enough, too loud or unpleasant** |
| 3 | Give Claude a task of a minute, phone on a page of keys | At the end a vibration, a tone, and "Done: …" at the top right. A tap opens the session |
| 4 | Give it one of a few seconds | Nothing |
| 5 | Play music on the phone, then let a session end | **Note whether the music stops or gets quieter** |
| 6 | Switch the phone to silent | **Note whether tones and vibration still come** |
| 7 | Switch "Go to sessions when needed" on, stay on a page of keys, let Claude ask for something | The sessions page comes. After your answer, about 10 s later, your page is back |
| 8 | The same while your finger rests on a key | Nothing moves until you let go |
| 9 | Use it for half a day | **Does the switching help or annoy? Is 30 s for "done" right?** |
| 10 | Lock the phone while Claude works, unlock later | No old alarms, but the line says what ended |

### 54.10 Left out, and why

| Left out | Reason |
|---|---|
| Alerts with the phone locked | Item 9. An open page can't do it |
| System notifications while the page is open | They need a service worker and an encrypted connection, and show nothing the page doesn't |
| Opening a request by itself | It could take a tap meant for something else. One tap on the strip opens it |
| Switching to another profile | Two things that switch profiles, the front app and an agent, would fight |
| Rules of the user's own ("when X, show page Y") | An editor of rules for one useful case |
| Alerts for macros | You started them yourself, and their key shows the result |
| Choice of tones, volume, quiet hours | Three switches cover it. The phone has its own volume |
| Notifications on the Mac | Claude Code and Codex have their own |
| A switch on the Mac for all phones | See 54.1 |

### 54.11 What was checked

- **In the code:** how each status comes about; that Claude's hook reports only permission prompts and dialogs as a notification, so an idle session doesn't become "waiting"; that approvals reach only phones with `approve`; that opening a session's sheet acknowledges "done" for all phones; that a page is remembered only by a swipe or a key.
- **By calculation:** the two new contrast pairs.
- **From documentation** (research notes): vibration and sound need an earlier tap; iPhones have no vibration; both work without an encrypted connection.
- **Not run:** the code above. I could only read here.
- **Open until a real phone shows it:** whether the tones interrupt music; what silent mode does to them; whether sound still works on an iPhone after it was paused between two tones. If it doesn't, the fix is to leave out `audio.suspend()`, which costs some battery.
- **A guess, not measured:** 30 s, 2 s and 10 s. The hand check asks about them.

---

## 55. Usage limits with a widget; the conversation view

Item 5 of 45.2. Nothing here is built yet. All parts are off until the user switches them on.

### 55.1 Decisions in short

| Decision | Why |
|---|---|
| **Claude's limits come from its status line,** the only documented source. Our command is put **around** the user's own, inside the same setting | Claude Code allows one status line. The old one keeps running, also when Sidekey is closed or gone |
| **Codex's limits come from the end of its session file,** after a click | Codex's hooks name that file. Its format is unpublished, so anything unexpected means "Unknown" |
| **Shown as "used", for both** | Codex itself shows what is **left**. Mixing both would be read wrongly |
| **Conversations come only from the hooks we already get** | Documented, and no agent file is opened |
| Kept in memory, 50 entries per session, never a tool's output | Output is the largest part and the likeliest to hold secrets |
| The phone asks for the conversation while the view is open; the stream never carries it | So no phone gets text it may not read |
| **No `state.widgets` yet.** Limits go into the state as `usage`, and the phone draws the widget from it | One value per widget (45.3) is too little for two windows. `state.widgets` comes with the script key, item 7. Rule 66 stays true |
| Configuration version 6 | Two switches, both off |

**An important limit:** Claude Code's documentation says these numbers exist only on the Pro, Max and Ultra plans, or behind a company gateway with a spend limit. On a Team or Enterprise plan the widget will probably stay "Unknown". The editor says so before the click.

### 55.2 Sources, and what is read

**Claude: input of the status line** (documented; `rate_limits` since 2.1.80)

| Field | Use |
|---|---|
| `rate_limits.five_hour`, `.seven_day`, `.spend_limit`, each with `used_percentage` and `resets_at` (seconds) | The windows "5 h", "Week", "Spend" |
| `session_id`, `cost.total_api_duration_ms` | Only to tell a new reading from an old one sent again |

- **A reading is new** if the API duration differs from the last one of this session. Without that field: if any number changed. Other readings are ignored, because an idle session repeats old numbers.
- A new reading with `rate_limits` replaces all windows of Claude. One without `rate_limits` changes nothing: it can come from a session with an API key.
- A window is ignored if a number is missing, `used` is under 0 or over 1000, or `resets_at` is past or more than 400 days ahead.

**Codex: session file** (public source, `rust-v0.180.0`; not documented)
```
{"timestamp":"…","type":"event_msg","payload":{"type":"token_count","info":…,"rate_limits":{"limit_id":…,"primary":{"used_percent":…,"window_minutes":…,"resets_at":…},"secondary":{…}}}}
```
- **Which file:** `transcript_path` of the hook. It is opened only if, with all links resolved, it lies in `<Codex folder>/sessions`, is a regular file, and is named `rollout-….jsonl`. In developer mode the user's own folder is refused, as today.
- **When:** 1 s after `Stop`; after `PostToolUse` at most every 30 s per session. One file at a time.
- **What:** the last 512 KiB. From the end, the first complete line that is a `token_count` with `rate_limits`, and whose `limit_id` is missing, null or `codex`. Everything else is thrown away at once.
- `at` is the line's `timestamp`. An older line never replaces a newer one.
- **Window names** by `window_minutes`, within 5 %, as in Codex: 300 → "5 h", 1,440 → "Day", 10,080 → "Week", 43,200 → "Month", else "Limit".

**Percentage shown:** Claude `round(used)`; Codex `100 − round(100 − used)`, so that it fits Codex's own "% left".

**Conversation: hook fields**

| Event | Entry |
|---|---|
| `UserPromptSubmit` | `prompt`: field `prompt` |
| `PostToolUse`, `PostToolUseFailure` | `tool`: a word and one line, below |
| `Stop` | `answer`: `last_assistant_message`, if not empty |
| `StopFailure` (Claude) | `error`: `last_assistant_message`, else `error` |
| `Interrupt` | `stop`, without text |

- Events with an `agent_id` are left out: they belong to subagents.
- Claude also sends `UserPromptSubmit` for turns it starts itself. So the heading is "Prompt", not "You".
- Texts between two tools are in no hook we have. Only the last answer of a turn is shown.

| Tool | Word | Line |
|---|---|---|
| `Bash` | Ran | First line of `command`; " …" if there are more |
| `Edit`, `Write`, `NotebookEdit` | Changed | `file_path` or `notebook_path` |
| `Read` | Read | `file_path` |
| `Grep`, `Glob` | Searched | `pattern` |
| `WebSearch` | Searched | `query` |
| `WebFetch` | Opened | `url` |
| `Task`, `Agent` | Subagent | `description` |
| `apply_patch` (Codex) | Changed | Names from the `*** … File:` lines, joined with ", " |
| Anything else | Used | Name of the tool |

A path inside the session's folder is shown from that folder on. A field that is missing or not a text leaves the line empty.

### 55.3 Contracts

```go
// model
const ConfigVersion = 6
const ActWidgetUsage = "widget.usage"
Action.Agent string `json:"agent,omitempty"` // widget.usage: claude | codex; required there, refused elsewhere

Settings.Talk  TalkSettings  `json:"talk"`  // {Keep bool `json:"keep"`}
Settings.Usage UsageSettings `json:"usage"` // {Codex bool `json:"codex"`}

type UsageWindow struct {
	Agent    string `json:"agent"`    // claude | codex
	Kind     string `json:"kind"`     // 5h | day | week | month | spend | other
	Used     int    `json:"used"`     // percent, can exceed 100
	ResetsAt int64  `json:"resetsAt"` // ms
	At       int64  `json:"at"`       // ms
}
State.Usage List[UsageWindow] `json:"usage,omitempty"` // by agent, then the shorter window first

type TalkView struct {
	Kept    bool            `json:"kept"`  // false: the switch is off
	Since   int64           `json:"since"` // when keeping began
	Entries List[TalkEntry] `json:"entries"`
}
type TalkEntry struct {
	N    int64  `json:"n"`    // grows; starts at the program's start in ms, so never repeats
	Kind string `json:"kind"` // prompt | answer | tool | error | stop
	Word string `json:"word,omitempty"`
	Text string `json:"text"`
	OK   bool   `json:"ok"`
	Cut  bool   `json:"cut,omitempty"`
	At   int64  `json:"at"`
}

type UsageStatus struct { // GET /admin/usage
	Wrap    string            `json:"wrap"`    // off | on | edited | unusable
	Line    bool              `json:"line"`    // the user has a status line
	Policy  string            `json:"policy"`  // as in ClaudeStatus
	Windows List[UsageWindow] `json:"windows"`
}
type UsagePlan struct { ID, Path, Before, After string } // id, path, before, after: the command only

// agent.Event
Said       []Said // for the conversation; nil if there is nothing
Transcript string // Codex only
type Said struct { Kind, Word, Text string; OK bool }
```
- **Migration 5 → 6:** adds `"talk":{"keep":false}` and `"usage":{"codex":false}`.
- `widget.usage` needs no right; `ref` is the agent; automatic symbol `adjust`. All four sizes.

**New packages**
```go
// internal/usage
func New(o Options) *Table // Options{CodexDir func() string; CodexOn func() bool; OnChange func(); Log}
func (t *Table) Claude(body []byte)      // one status line input
func (t *Table) Event(e agent.Event)     // never blocks
func (t *Table) Run(ctx context.Context) // reads Codex's files
func (t *Table) Windows() []model.UsageWindow
func (t *Table) Clear(agent string)

// internal/talk
func New(keep func() bool) *Log
func (l *Log) Event(e agent.Event)
func (l *Log) View(session string, after int64) model.TalkView
func (l *Log) Clear()
```
- `usage`: `OnChange` when a number or window changes, or `At` is 5 minutes past the one last announced. Windows past `resetsAt` are left out of `Windows`.
- `talk`, limits:

| Limit | Value |
|---|---|
| Text of a prompt, answer or error | 8,192 bytes, then `cut` |
| Line of a tool | 512 bytes |
| Entries per session | 50. When full, the oldest `tool` goes first while there are more than 25, else the oldest entry |
| One session | 256 KiB |
| All together | 8 MiB; the session silent for longest goes first |
| Session silent for 12 hours, or `SessionEnd` | Removed |

- All texts go through `agent.Visible` before they are cut, and cuts respect whole characters.
- Switching "Keep" off calls `Clear` at once. While it is off, nothing is stored.

**Requests**

| Port | Request | Right |
|---|---|---|
| Phone | `GET /api/talk?id=<session>&after=<n>` → `TalkView`, entries with `n` above `after` | `read` **and** encrypted, checked as for `/api/repo`, with the same two messages. An unknown session gives an empty list |
| Editor | `GET /admin/usage` | Editor's token, as all below |
| | `POST /admin/usage/plan` → `UsagePlan` | |
| | `POST /admin/usage/install` `{planId}` → `InstallResponse` | |
| | `POST /admin/usage/uninstall` → `UninstallResponse` | |
| Editor's port | `POST /hook/v1/usage` | Hook token. Handled **before** the broker; body at most 1 MiB; always answers 200 and nothing |

### 55.4 The status line

**File:** only the user's own `settings.json`, from `SettingsPath("user")`. A project's own status line overrides it; there Claude reports nothing to us.

**The new command** is prefix + the old command + suffix. The prefix is one line and ends with a line break; the suffix starts with one:
```
deck_in=$(/bin/cat; printf x); deck_in=${deck_in%x}; { printf %s "$deck_in" | /usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 2 -H 'Content-Type: application/json' -H @'<token file>' --data-binary @- 'http://127.0.0.1:<port>/hook/v1/usage'; } >/dev/null 2>&1 & printf %s "$deck_in" | {
<old command>
}
```
- The old command gets the same bytes, runs in the same shell with the same environment, and its output and exit code are passed on.
- Sending runs beside it and never holds it up. The token stays in its file.
- **I ran this form** in `sh`, `bash`, `zsh` and `dash` with 11 kinds of command and 3 inputs. Output and exit code were the same in all cases, except for the line number in the shell's own message for a missing command. It took 10 ms.
- **No status line yet:** the member `"statusLine":{"type":"command","command":"…"}` is added, with `:` as the old command. Claude then shows an empty line.

**Edits.** New file `internal/hookfile/wrap.go`, with the file's existing means (edits by byte ranges, backup, `ErrChanged`, rename):
```go
type Wrap struct {
	Prefix, Suffix string
	Ours           *regexp.Regexp // matches the prefix of every version, port and token file
}
func PlanWrap(path, member string, w Wrap) (p Plan, before, after string, err error)
func Unwrap(path, member string, w Wrap) (removed bool, err error)
func WrapState(path, member string, w Wrap) (state string, exists bool, err error)
```

| Step | Rule |
|---|---|
| Wrap | Only the content of the `command` text changes. **The old command's own bytes in the file stay as they are**; prefix and suffix are written around them in JSON form. `padding`, `refreshInterval` and all else stay |
| Wrap again | An older wrap of ours is taken off first |
| Unwrap | Prefix and suffix are cut off, by their bytes. If another program wrote the file anew, so that the bytes differ, the decoded text is cut and written again |
| Unwrap, we had added the member | If the old command is `:`, the whole member goes |

**States**

| State | When |
|---|---|
| `on` | Prefix for the present port and token file, and the suffix |
| `off` | No status line, or one without our address. Also with an older port: planning again repairs it |
| `edited` | Our address is there, but prefix or suffix don't fit |
| `unusable` | `statusLine` isn't an object with `"type":"command"` and a text as `command` |

**What happens if …**

| Case | Result |
|---|---|
| The file changed between showing and "Turn on" | Refused: "The settings file changed. Show the plan again." |
| The user changes the inner command later | Works. Turning off keeps the change |
| The user or `/statusline` replaces the whole command | State `off`. Nothing to undo |
| Someone cut into our part | State `edited`. **We change nothing** and say what to remove |
| Claude Code is updated | The setting stays. If the fields change, the limits become "Unknown"; the old status line still works |
| Sidekey is updated | The command stays valid. A changed prefix is a new version; `Ours` must match all former ones |
| Sidekey isn't running, or is removed without turning off | Sending fails unseen. The old status line works as before |
| The user's shell for this isn't `sh`-like (fish) | Not tested; the status line would be blank. "Turn off" restores it |

### 55.5 Texts

**Editor, Claude page,** new part "Usage limits" at the end, shown whether hooks are on or not

| State | Text and buttons |
|---|---|
| Always | "Claude Code tells its limits only to its status line. %NAME% can listen there with a short command around your own. What you see in Claude stays the same." Dim: "Claude reports limits only on the Pro, Max and Ultra plans, or behind a company gateway with a spend limit." |
| `off` | Button "Show the change" |
| `off`, no status line | Also: "You have no status line now. With one, Claude hides some hints, such as '? for shortcuts'." |
| Plan shown | Path; "Now" with the old command or "None"; "After" with the new one; "Copy", "Cancel", "Turn on" |
| Just turned on | "Added. A backup is at …." |
| `on`, no reading | "On. No reading yet. It comes with Claude's next answer in a terminal." |
| `on`, with reading | "On. 5 h 42% used, week 18% used. Read 2 min ago." |
| `on` | Button "Turn off" |
| `edited` | "Your status line was changed by hand, so it can't be restored here. In settings.json, remove everything in front of your own command, up to and including deck_end." |
| `unusable` | "This status line has an unexpected form and is left alone." |
| Policy `blocked`, `managed` | The two sentences already used on this page |

The page asks every 5 s while it is open.

**Editor, Codex page,** at the end, only while the hooks are installed: tick box "Show Codex's usage limits". Dim: "Read from the end of Codex's session file after each answer. Only the percentages are kept. Codex doesn't publish this format. If it changes, the limits show as unknown."

**Editor, Settings page,** new part "Conversations"
- Tick box "Keep conversations for your phones" (off).
- Dim: "Prompts, answers and which tools ran, never their output. The last 50 entries of each session, in memory only, gone when %NAME% quits. Only over an encrypted connection."
- Dim: "Before you turn this on for a work computer, check that your company allows it on your phone."
- While on: "Phones that can read them: Pixel, iPad", or "No phone can read them yet. Allow it on the Phones page."

**Editor, Phones page,** the right `read`: "Read titles, names and conversations"; short "read conversations"; dim "Titles of pull requests, names of checks, and conversations if you keep them. Only over an encrypted connection."

**Editor, Layout page:** library entry "Usage limits" in "Widgets", for Claude. Panel: "Agent" (Claude, Codex) and "Size". No label, no icon, no hold.

**Phone, session sheet**
- In the head, for the session's agent, if known: "Limits used: 5 h 42%, week 18%". Older than 30 minutes: ", 45 min ago" at the end.
- Row "Conversation", between "Bring to front" and "Open pull request on the Mac". Only with `read` and an encrypted connection.

**Phone, conversation**

| Case | Text |
|---|---|
| Head | Name of the session, below "Since 14:05. Nothing earlier is kept." |
| Not kept | "Conversations aren't kept. Turn this on in the editor, under Settings." |
| Nothing yet | "Nothing yet. New prompts and answers appear here." |
| Headings | "Prompt", "Claude" or "Codex", "Error", "Interrupted", each with the time |
| Tool | "Ran go test ./…"; failed: "Ran, failed" |
| Cut | "Cut here. The rest is on the computer." |
| Something waits for you | Orange button at the lower edge: "1 waiting for you". Opens the request |
| Not reached | The message of the request; the entries stay |

### 55.6 The widget

Kind `usage`, drawn in `widgets.js` as in 51.6. Windows of `key.ref` whose `resetsAt` is after `now()`; `at` is the newest of them.

| Size | Content |
|---|---|
| 1×1 | The window with the highest use: "42%" as main line, "5 h" below, bar; last line the agent |
| 2×1 | Two windows, each "5 h" left and "42%" right with a bar below; no last line |
| 1×2 | Two windows, each "42%" large, "5 h", bar, "until 16:30"; last line the agent |
| 2×2 | As 1×2 with larger type, three windows at most |

- **"until":** time today, else weekday and time ("until Thu 09:00"), in the phone's form.
- **From 90 %:** number and bar in the colour of errors, lamp `bad`. Never orange, because orange means "needs you". No other step.
- **Older than 30 minutes:** `data-old`, and the last line is the age: "45 min ago". In 2×1 a last line appears for it.
- **Nothing known:** "Unknown" and the agent.
- **Tap:** nothing; `disabled` with its normal surface, like the clock.
- **Read aloud:** "Claude limits: 5 h 42 percent used until 16:30, week 18 percent used until Thu 09:00".

**Added to `widgets.css`:**
```css
.key .bar {
  display: block;
  height: var(--lamp);
  margin: 2px 3px 4px 0;
  background: var(--down);
}
.key .bar i {
  display: block;
  width: min(var(--value, 0) * 1%, 100%);
  height: 100%;
  background: var(--text);
}
.key .bar[data-tone="bad"] i { background: var(--bad); }
.key[data-old] .bar i { background: var(--dim); }
.key[data-live="usage"] .facts > b { font: var(--t-title); }
.key[data-live="usage"] .facts > .pair {
  display: flex;
  justify-content: space-between;
  padding-right: 3px;
  color: var(--text);
  font: var(--t-key);
}
.key[data-live="usage"][data-w="2"][data-h="2"] .facts > b { font-size: 28px; line-height: 30px; }
```
In `.facts` the order is `b`, `p`, `.bar`, `p` for each window; in 2×1 `.pair`, `.bar`.

### 55.7 The conversation view

Opened as a sheet above the session's sheet. `web/extra/talk.js`, complete:
```js
// The conversation of a session, as plain text. Nothing of it is stored on the phone.

import { button, panel } from '/s/phone/panels.js';
import { el } from '/s/shared/dom.js';

const EVERY = 3000; // ms between two questions while the sheet is open
const MOST = 50;
const NEAR = 60; // px from the end within which new entries are followed
const HEADS = { prompt: 'Prompt', error: 'Error', stop: 'Interrupted' };

document.head.append(el('link', { rel: 'stylesheet', href: '/s/extra/talk.css' }));

const time = (ms) => new Date(ms).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });

export function mountTalk(root, { session, load, answer }) {
  const agent = session.source === 'codex' ? 'Codex' : 'Claude';
  const note = el('p', { class: 'dim', role: 'status' });
  const list = el('div', { class: 'talk' });
  const wait = button('talk-wait', '', { onTap: answer });
  const own = panel(root, el('div', { class: 'head' }, el('h2', {}, session.name), note), list, wait);
  let last = 0;
  let timer = 0;
  let round = 0; // an answer to an earlier question is dropped
  wait.hidden = true;

  // Text between ``` lines is shown as code. Nothing else is interpreted.
  const body = (text) => text.split(/^ {0,3}```.*$/m)
    .map((part, i) => part.trim() && el(i % 2 ? 'pre' : 'p', {}, part.replace(/^\n+|\s+$/g, '')));

  function entry({ kind, word, text, ok, cut, at }) {
    if (kind === 'tool') {
      return el('p', { class: 'talk-tool', 'data-bad': !ok }, `${word}${ok ? '' : ', failed'} `, el('code', {}, text));
    }
    return el('section', { 'data-kind': kind },
      el('h3', {}, HEADS[kind] ?? agent, el('time', {}, time(at))),
      body(text),
      cut && el('p', { class: 'dim' }, 'Cut here. The rest is on the computer.'));
  }

  function show(view) {
    if (!view.kept) {
      empty();
      note.textContent = 'Conversations aren\'t kept. Turn this on in the editor, under Settings.';
      return;
    }
    const follow = !last || root.scrollHeight - root.scrollTop - root.clientHeight < NEAR;
    for (const item of view.entries) {
      list.append(entry(item));
      last = item.n;
    }
    while (list.childElementCount > MOST) list.firstChild.remove();
    note.textContent = last ? `Since ${time(view.since)}. Nothing earlier is kept.`
      : 'Nothing yet. New prompts and answers appear here.';
    if (follow && view.entries.length) root.scrollTop = root.scrollHeight;
  }

  function empty() {
    list.replaceChildren();
    last = 0;
  }

  async function ask() {
    clearTimeout(timer);
    if (document.hidden) return;
    const mine = ++round;
    try {
      const view = await load(last);
      if (mine === round) show(view);
    } catch (error) {
      if (mine === round) note.textContent = error.message;
    }
    if (mine === round) timer = setTimeout(ask, EVERY);
  }

  // Not left on screen while another app is in front.
  function visibility() {
    round++;
    clearTimeout(timer);
    empty();
    ask();
  }

  document.addEventListener('visibilitychange', visibility);
  ask();

  return {
    update({ waiting }) {
      wait.hidden = !waiting;
      wait.firstChild.textContent = `${waiting} waiting for you`;
    },
    destroy() {
      round++;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', visibility);
      own.destroy();
    },
  };
}
```
`web/extra/talk.css`, complete:
```css
/* The conversation view. */

.sheet:has(.talk) { height: 80%; }
.talk { padding: 0 var(--s4) var(--s4); }
.talk section { margin-top: var(--s4); }
.talk h3 { display: flex; justify-content: space-between; color: var(--dim); font: var(--t-strip); }
.talk h3 time { font: var(--t-small); }
.talk :is(p, pre) { overflow-wrap: anywhere; white-space: pre-wrap; }
.talk section > p { margin-top: var(--s1); }
.talk section > .dim { color: var(--dim); font: var(--t-small); }
.talk pre {
  margin: var(--s2) 0;
  padding: var(--s3);
  border-radius: var(--radius);
  background: var(--well);
  font: var(--t-code);
}
.talk [data-kind="error"] p { color: var(--bad); }
.talk-tool { margin-top: var(--s2); color: var(--dim); font: var(--t-small); }
.talk-tool code { font-family: var(--mono); }
.talk-tool[data-bad] { color: var(--bad); }
.talk-wait {
  position: sticky;
  bottom: 0;
  width: 100%;
  min-height: 48px;
  background: var(--accent);
  color: var(--bg);
  font: var(--t-button);
}
```
**`app.js`:** `openTalk(id)` opens `openLayer('sheet', lazy('talk', …))` with `session`, `load: (after) => net.get(…)` and `answer`, which opens the first waiting request. The layer is kept in `talk`, updated with `{ waiting: data.approvals.items.length }` when opened and with each `state` and `approvals` event, and forgotten in `popstate`. The session sheet gets `openTalk` and `usage: () => data.state.usage ?? []`. When the `read` right is taken away (`hello`), the sheet closes.

### 55.8 Safety

| Risk | Answer |
|---|---|
| A prepared text runs code or loads something | Texts go in as text nodes only. No Markdown, links or pictures. The page's own rule blocks other sources too |
| A text imitates a button or a request | It can't be tapped, and always stands under its heading. Requests are answered only on their own screen |
| Hidden or reversed characters | Written out by `Visible`, as for requests |
| Very long texts | The limits of 55.3 |
| Private text reaches a phone that may not read it | `read` and encryption are checked at each request. The stream holds nothing of it |
| Private text reaches the disk or the log | Memory only. The log names event, session and tool, as today |
| Another program sends false limits or texts | It would need the token file, which only this user can read. The damage: wrong numbers on a widget |
| Memory of the program | Can be read by this user's own programs, as Claude's own files can |
| Someone looks at the phone | The view empties when another app comes to the front. The system's own preview picture may still show it. Accepted |
| The status line breaks | The old command never depends on us; tested in rule 71. Backup and "Turn off" |

### 55.9 Rules

Rules 1–70 are unchanged. Rule 38's table gets `/api/talk` and `widget.usage`.

| Rule | Statement | Test |
|---|---|---|
| **71** | Around the user's status line nothing changes: same input, environment, output and exit code, also without Sidekey and without the token file. It isn't held up by us | `TestRule71`, `internal/claudecli`: the 11 commands of 55.10 in `sh`, `bash` and `zsh`; a receiver that never answers |
| **72** | Turning off gives back the file byte for byte. Changes made meanwhile stay. Without a clear match nothing is written | `TestRule72`, `internal/hookfile`: at least 20 files (indentation, one line, escapes, line breaks, other members, twice the same member) |
| **73** | The status line changes only after the change was shown, and only if the file is still the same | `TestRule73`, `internal/httpd` |
| **74** | Of the status line's input and of Codex's file only the fields of 55.2 are used. Codex's file is opened only with the switch on, only inside its sessions folder, and only its end is read | `TestRule74`, `internal/usage` |
| **75** | Conversations exist only in memory and only while the switch is on. Switching off empties them at once | `TestRule75`, `cmd/deck`: a marked text runs through prompt, tool and answer; it is then in no file of the data folder, no log, no stream and no answer but `/api/talk` |
| **76** | `/api/talk` needs `read` and an encrypted connection | `TestRule76`, `internal/httpd` |
| **77** | Conversation text is shown as text only | `TestRule77`, `web`: `talk.js` sets no `href` but its style file's, and no attribute from an entry except `data-kind` and `data-bad` |
| **78** | A limit is never shown without its age once it is older than 30 minutes, and never after its reset | `TestRule78`, `internal/usage`, for the reset; the age in Chrome |

### 55.10 Sizes and tasks

| | Line | Estimate |
|---|---|---|
| Binary | + 8 steps, as in 45.4 | 5 |
| First load, download | + 100 | about 90 |
| `talk.js`, `talk.css` | 1,800 and 600 | 1,500 and 450 |
| `widgets.js`, `widgets.css` | 3,300 and 1,100 (before: 2,800 and 900) | |
| `session.js` | 1,850 | |

On demand with all items: about 17,100 of 32,768.

| Task | Owns | Needs | May run beside |
|---|---|---|---|
| **X1** Wrapping | `internal/hookfile/*`, `internal/claudecli/*` | nothing | Everything, from now on |
| **X0** Contracts | `internal/model/*`, `internal/store/*`, `internal/agent/agent.go` | R0 accepted | R1 to R4, W1, W2 |
| **X2** Limits and conversation | `internal/usage/*`, `internal/talk/*` | X0 | R, W, X3 |
| **X3** Adapters | `internal/claude/*`, `internal/codex/*` | X0 | R, W, X2 |
| **X4** Servers, program, mock | `internal/httpd/*`, `internal/actions/*`, `cmd/deck/*`, `cmd/mockdeck/*` | R1, W1, X1 to X3 | R2 to R4, W2 |
| **X5** Phone | `web/phone/app.js`, `web/extra/{talk.js,talk.css,widgets.js,widgets.css,session.js}`, `web/web_test.go` | W2, X4 | X6, X7 |
| **X6** Editor | `web/admin/*` | R3, X4 | X5, X7 |
| **X7** End-to-end | `test/e2e/*` | R4, X4 | X5, X6 |

**Checks**
- **X0:** version 5 becomes 6; `agent` is refused for other kinds.
- **X1:** rules 71 and 72. The 11 commands: `cat`; `/usr/bin/wc -c`; `input=$(cat); echo "$input" | tr a b`; a comment at the end; `exit 3`; `read -r l; echo "$l"`; `echo one; false`; `awk '{print $0}'`; a here-document; output to stderr with `$COLUMNS`, `$0`, `$#`; a missing command with `|| echo fallback`. Each with input without, with one and with two line breaks at the end. Compare stdout and exit code.
- **X2:** rules 74 and 78; repeated old readings from a second session; a session with an API key; a session file with other lines, half a last line, a line over 512 KiB, a link that leads out; each limit of 55.3; `-race`.
- **X3:** each event and tool of 55.2; fields missing or of another type; subagents left out; the recording of rule 48 unchanged.
- **X4:** rules 73, 75, 76. In developer mode neither the user's settings nor Codex's folder is touched. Mock: `-usage none|normal|high|old` (default `normal`), `-talk off|empty|long|hostile` (default `long`), all states of `wrap`. `hostile` holds HTML, a script address, reversed text, 8 KB without a space, and "Approve" in many forms.
- **X5,** Chrome at 360×740 and 740×360: the widget in all sizes and all four `-usage` states, in Matte, Glass, Contrast and Paper; the conversation in all `-talk` states; following at the end, staying put when scrolled up; another app in front and back; a request arriving; right taken away; no `read`; plain Wi-Fi (no row, no request sent).
- **X6,** Chrome at 960 and 1400 px: every text of 55.5; a plan with a long command.
- **X7:** `TestUsage` (a settings file in a temporary folder: plan, install, run the command with a prepared input, the stream shows the numbers, turn off, the file is the same), `TestTalk` (prompt, tool, answer over TLS with `read`; refused without; switched off: empty).

**Acceptance by the coordinator:** `make check && make e2e && make app`, the sizes, rules 71 to 78, and screenshots of the widget in 1×1 and 2×2 (normal, high, old, unknown), the conversation (`long`, `hostile`) in Matte and Paper, and the plan in the editor.

**All agents:** the standing rules of 43.10 with 52.5. **Never read or write anything under `~/.claude` or `~/.codex`.** If a tool call is blocked, stop and report. Test data is written by hand from 55.2.

### 55.11 Hand check by the user

| # | Do this | You should see |
|---|---|---|
| 1 | Editor, Claude, "Usage limits", "Show the change". **Compare "Now" with your own status line** | Your command, unchanged inside "After" |
| 2 | "Turn on", then use Claude in a terminal | The status line looks as before |
| 3 | After Claude's next answer | A reading in the editor. **If none comes within a few answers, note your plan** |
| 4 | Add the widget "Usage limits"; type `/usage` in Claude | The same percentages. **Note differences of more than 1** |
| 5 | Quit Sidekey, use Claude | Status line as before |
| 6 | "Turn off" | Status line as before. If you like, compare settings.json with the backup |
| 7 | Codex page: tick "Show Codex's usage limits", send a prompt; then `/status` in Codex | Codex shows what is **left**: its number and ours make 100 |
| 8 | **Only if your company allows it:** Settings, "Keep conversations for your phones"; Phones page, allow reading for one phone; open a session, "Conversation" | Prompt, tools and answer, a few seconds after they happen |
| 9 | Switch to another app and back | The view is filled anew |
| 10 | Switch keeping off while the view is open | "Conversations aren't kept. …" |

### 55.12 Left out, and why

| Left out | Reason |
|---|---|
| Asking a server of Anthropic or OpenAI for limits | No documented address. It would need the user's sign-in |
| Older conversations | Only in the agents' own files. Internal format |
| Output of tools, thinking, texts between tools | Secrets and size; the last two are in no hook we use |
| Listening to every text while Claude writes | A further hook that runs many times per answer |
| Limits per model, costs, tokens | Not in the status line's input, or estimates |
| Charts over time | Would have to be stored. A number and its reset answer the question |
| Search, copy, share | More places for private text on the phone |
| Answering from this view | Item 6 |
| An alert at a high limit | The widget turns red. Can follow if asked for |
| Limits kept over a restart | They return with the next answer |

### 55.13 What was checked

- **Documentation of Claude Code, read today:** the status line's setting, its input, when it runs and is cancelled, that a failing or empty command leaves it blank, that company rules and untrusted folders switch it off, and which plans report limits; the hook fields used in 55.2.
- **Public source of Codex, `rust-v0.180.0`, read today:** the token record and its names, that it is written to the session file, the file's name and folder, the window names, "% left", and `transcript_path`, `prompt` and `last_assistant_message` in its hooks.
- **Run by me:** the wrapped command against the plain one, in four shells, with a stand-in for `curl` and no files.
- **In our code:** how settings files are changed today, the token check, that the log holds no texts, and the check for `/api/repo` that is used again.

**Not checked**
- Whether this user's plan reports limits at all.
- Which shell Claude Code uses for the status line on this Mac. The page only says "a shell".
- Whether the status line also runs in VS Code, the desktop app or background sessions.
- Whether Claude Code ends our sending when it cancels a run. Then the next run sends again.
- Whether Codex has written the last record 1 s after `Stop`. If not, the numbers are one answer behind.
- How each program rounds. A difference of 1 is possible.
- Real files of either agent. I read none, and no agent may.

**Pages read:** `code.claude.com/docs/en/statusline`, `code.claude.com/docs/en/hooks`; on `raw.githubusercontent.com/openai/codex/rust-v0.180.0`: `protocol.rs`, `history/src/lib.rs`, `history/src/rollout_payload.rs`, `rollout/src/{policy,recorder,compression}.rs`, `hooks/src/schema.rs`, `tui/src/status/{rate_limits,helpers}.rs`, `tui/src/chatwidget/rate_limits.rs`.

---

## 56. Acceptance of item 2: Git, pull request, checks and the last test run

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `83fa8a4`, 27 December 2026:

| Check | Result |
|---|---|
| `make check` | exit 0, 25 packages ok |
| `make e2e`, three times | ok each time (39 to 41 s) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | **9,682,866 bytes** of 10,485,760. Item 1 ended at 9,567,106; the line of 45.4 for this item is 9,665,410. **17,456 over the line** (7.07 steps of the 6 allowed). Open for the planner, see below |
| First load | 31,124 bytes to download of 32,768; 80,350 of source of 83,968 |
| On-demand files | `git.js` 1,764 (line: 1,800), `look.css` 1,555, `session.js` 1,575, `sheets.js` 1,655; 6,549 together of 32,768 |
| Setup page | 2,935 and 6,952, unchanged |

Rules 56 to 62 each have their numbered test (`internal/repo`, `internal/httpd`, `internal/agent` and `internal/claude`, `cmd/deck`). The recording of rule 48 is unchanged since phase 3.

**Screenshots I reviewed** (360 px wide, from V3's checks against the mock, after which no web file changed): the session sheet with every line of 48.6 on it — branch with ahead, behind and worktree, the operation, the counts with a stash, the pull request with its title, the checks with the names and states of the failed and running ones, the last test command with its age and "before the latest edits", and the row "Open pull request on the Mac" — in Matte with Graphite and in Glass with Paper. All lines are legible in both; a check's name of 55 characters without a space breaks inside the word and stays in the sheet.

The copy for the user's hand check (48.11 with the changes of 52.8) is `bin/deck-git`.

**Nothing here was tried with** a real phone, a real `gh` or GitHub, a real Claude or Codex session, or a repository of the user. The tests use the real Git only on repositories they make in temporary folders, and a script in place of `gh`.

**The binary.** `internal/repo` is linked into the program for the first time with Q4, and with it the item passes its line by one step. The whole plan of 45.4 still fits: items 3 to 10 may use 41 steps (671,744 bytes), which gives 10,354,610 at most. I accepted the item as it is, as with phase 1 (42.1), and started R0. If the planner wants the bytes back, a size task on `internal/repo` can follow.

**Notes of Q4, Q7 and X1, not ruled on.**

Q4 (program):
1. With `-fake` and neither `-git` nor `-gh`, no watcher is created at all. Such a run also shows no last test run and no note, although those come from hooks.
2. With `-fake` and only one of the two flags, the other program is not looked for.
3. `-git` naming `/usr/bin/git` is treated like finding it in the PATH: the developer tools' Git is used in its place. A flag that names no program means none.
4. "The program's PATH" is the one read from the user's shell, not the process's own. `gh` is found with `exec.LookPath` on each folder of it. Folders of the PATH that are not named in full are passed over for both programs.
5. The system's Git is also recognised under another spelling or a link to the same file.
6. `xcode-select -p` gets a limit of 10 s, which the spec doesn't give.
7. In `hookEvent` the watcher gets the event before the session table, so the table's own publish already includes it.

Q7 (end-to-end):
8. The project has a `.git` folder, so `go build` runs `git` there to stamp the binary, in `make build` and in the tests' `TestMain`. The coder ran everything with `GOFLAGS=-buildvcs=false` to stay within the rule about Git.
9. The test session is listed through the stand-in roster, not by hooks alone: a Claude session known only from hooks is dropped after two roster reads that don't name it.
10. To show that the event caused the second read, `TestGitStatus` requires the two `at` values to be less than the 60 s period apart. It fails wrongly only if the machine stalls for nearly a minute.
11. `TestGitStatus` has a control: after the program ends, a plain `git status` in the temporary repository must change the index. Without it "untouched" could pass with nothing to write.
12. The prepared answer of `gh` has no running check, because one would have `gh` asked again after 60 s. So `running` is only checked as 0.
13. "Never called with the switch off" is checked after two Git reads at least 5 s apart.
14. `test/e2e/client_test.go` gained a field and one line, so that every event of a stream can be searched.

X1 (wrapping the status line, section 55):
15. **Rule 71 does not hold for some commands outside the 11 of 55.10.** With the form of 55.4: an empty command, one of only spaces, or only a comment gives a syntax error and exit 2 instead of 0 (not in zsh); a command ending in `\` gives a syntax error and loses the output in `sh` and `bash`, and loses a trailing space in zsh; a here-document without its end line gives a syntax error; `trap 'echo bye' EXIT` does not run its trap in `sh` and `bash`.
16. Turning off removes the whole member when the old command is `:`, also if the `:` was the user's own, or if they added `padding` to the member we made.
17. A missing or empty file comes back as `{}` and a line break, as with the hooks. From the code, not tested: `{ }` comes back as `{}`.
18. `Ours` is the exact prefix line with any port and token file. A looser pattern took a prefix someone had cut into for an older version, and turning off then wrote the file. If our address is removed altogether the state is `off`, and planning wraps around what is left.
19. The suffix is only a line break and `}`. Text added after our part that also ends that way is not seen as `edited`, and turning off would leave a broken command.
20. `Wrap` has no field for our address, so `internal/hookfile/wrap.go` holds the pattern `127.0.0.1:<port>/hook/v1/usage` itself, and the two texts of 55.5 as `ErrEdited` and `ErrUnusable`.
21. After a change of the port, "Now" in the plan shows the old wrapped command, not only the user's own.
22. `TestRule71` has a twelfth command that compares the whole environment, and runs in `/bin/sh`, `/bin/bash`, Homebrew's `bash` and `/bin/zsh`. Its "not held up" part raises `curl`'s two limits to 50 s and checks that `curl` is still waiting when the command has ended.

---

## 57. Follow-ups 30

### 57.1 Rulings

| # | Ruling |
|---|---|
| **A. Binary** | **Confirmed, no size task.** Items count from where the one before really ended. Item 3: 9,682,866 + 4 steps (51.10) = **9,748,402**. Items 3 to 10 may use 39 steps, because sections 51 and 54 ask for one less than 45.4 each. That gives 10,321,842 at most and leaves 163,918 |
| 1 | **Change** (57.4). The watcher always exists. With `-fake` and no flag it finds neither program, but keeps test runs and notes |
| 2, 3, 5, 7 | Accepted |
| 4 | Accepted, and right. A program started from the Finder gets a PATH without the user's own folders |
| 6 | Accepted: 10 s |
| 8 | **Change** (57.5). The build itself switches the stamp off. Nothing reads it, and the binary no longer depends on the state of the repository |
| 9 to 14 | Accepted. 11 is a good control |
| 15 | **Another form of the command** (57.2). Nothing is refused |
| 16 | **Change** for the user's own `:` (57.3). For `padding` in the member we made: accepted, the whole member goes. Without a status line it means nothing, and the backup has it |
| 17 | Accepted, as with the hooks. Rule 72 names it |
| 18 | Accepted, and right |
| 19 | Gone with the new form: there is no suffix any more |
| 20 | The address pattern moves out of `hookfile` (57.3). The two texts stay where they are |
| 21 | **Change** (57.3): "Now" always shows the user's own command |
| 22 | Accepted. Homebrew's `bash` only where it exists |

### 57.2 The new command

**What was wrong:** the old command stood between `{` and `}`, in a part of its own. So it had to be a complete list of commands, and it wasn't the last thing the shell ran.

**Now nothing comes after it.** Our part gives the shell itself a new input; then the old command follows exactly as it would alone. Four lines, the fourth is the old command:
```
deck_in=$(/bin/cat); ( { printf %s "$deck_in" | /usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 2 -H 'Content-Type: application/json' -H @'<token file>' --data-binary @- 'http://127.0.0.1:<port>/hook/v1/usage'; } >/dev/null 2>&1 & ); exec <<deck_end; unset deck_in
$deck_in
deck_end
<old command>
```
- **The prefix** is the first three lines with their line breaks. There is no suffix.
- **The brackets around `… &`** keep our sending out of the old command's own jobs, so its `wait` doesn't wait for us.
- **The input isn't searched for `deck_end`** and nothing in it is replaced: the shell looks for the end line before it puts in the value.

**In place of 55.4:** the command, the sentence about bytes, and "What I ran". 55.4's other parts stay.

**What differs from running the old command alone**

| Difference | Why it is accepted |
|---|---|
| The input always ends with exactly one line break | It is one JSON object. For `read` this is even safer |
| The shell may keep the input in a temporary file while the command runs. It is readable only by this user, and its name is removed at once | That is how shells do `<<`. The same content is in Claude's own files |
| Line numbers in the shell's own error messages; the shell's record of its own command text | Claude shows only the output |

**What I ran:** 37 commands, each with none, one and two line breaks at the end of the input, in `/bin/sh`, `/bin/bash`, `/bin/zsh`, `/bin/dash` and Homebrew's `bash`: 555 comparisons of output and exit code with the plain command.
- 546 were the same, among them all of note 15: empty, spaces, only a comment, ending in `\`, a here-document without its end, both traps.
- The other 9 are one command, `set | grep -c deck`, in the three kinds of `bash`. It counts lines of the shell's own record of the command.
- Also: 400 KB of input; an empty input; a missing temporary folder (`TMPDIR=/nonexistent`); a receiver that takes 3 s, which held nothing up (at most 10 ms).

### 57.3 Changes in the code (X1b)

**`internal/claudecli/wrap.go`**
```go
func statusPrefix(token, port string) string {
	return `deck_in=$(/bin/cat); ( { printf %s "$deck_in" | ` +
		`/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 2 -H 'Content-Type: application/json' -H @` +
		token + ` --data-binary @- 'http://127.0.0.1:` + port + `/hook/v1/usage'; } >/dev/null 2>&1 & ); ` +
		"exec <<deck_end; unset deck_in\n$deck_in\ndeck_end\n"
}
```
- `Ours` is built from it as now. **It doesn't match the former form.** No copy of the program ever wrote that one.

**`internal/hookfile/wrap.go`**

| What | New |
|---|---|
| `Wrap` | `Prefix string`; `Ours *regexp.Regexp`; `Address *regexp.Regexp` ("names us in a command, whatever the port"). `Suffix` goes, with everything that handles it |
| `address` | Goes. `claudecli` passes `127\.0\.0\.1:[0-9]+/hook/v1/usage` |
| `none` | `: no status line before`. The shell ignores the words after `:`. A user's own `:` is then an ordinary command and is given back |
| `before` of `PlanWrap` | The command after our wraps are taken off; `""` if there is no member or only `none` is left. So also after a change of the port |

**States, in place of the table in 55.4**

| State | When |
|---|---|
| `on` | The command begins with the prefix for the present port and token file |
| `off` | No status line; or none of our address; or it begins with our prefix for another port or token file |
| `edited` | Our address is in it, but it doesn't begin with a prefix of ours |
| `unusable` | As before |

Whatever follows the prefix is the user's. Text added there is kept when turning off.

**Rules**
- **71** now reads: "Around the user's status line nothing changes: same input but for line breaks at its end, same environment, output and exit code, also without Sidekey and without the token file. It isn't held up by us, and its own `wait` isn't either."
- **72** now reads: "Turning off gives back the file byte for byte; only blanks in an otherwise empty object may go. Changes made meanwhile stay. Without a clear match nothing is written."

**`TestRule71`:** the plain command gets the input with one line break at its end. The wrapped one gets it with none, one and two. Compared are stdout and exit code. The 12 commands of now, and these:

| Group | Commands |
|---|---|
| Note 15 | empty; three spaces; `# only a comment`; `echo a \`; `cat\`; a here-document without its end line; `trap 'echo bye' EXIT`; `trap 'echo bye' EXIT; cat; exit 4` |
| Jobs | `echo "[$!]"; wait; echo waited`; `sleep 0.1 & wait; echo x`; `jobs; echo j` |
| Input | `cat; cat`; `(cat) \| cat`; `exec cat`; `exec 3<&0; cat <&3`; an input with `$HOME`, backticks, quotes, backslashes, an "é", and a line `deck_end` |
| Shell | `echo "[$?]"`; `set -e; false; echo no`; `}`; `if true`; `:` |

- `not held up` also runs with `wait` as the old command.
- One run with `TMPDIR` naming a folder that doesn't exist.

**`TestRule72`:** add a user's own `:`, also with `padding`; text added after the old command; "Now" after a change of the port, and for a member that we made.

If a command gives a difference that isn't in the table of 57.2, stop and report.

### 57.4 The watcher in a `-fake` run (for R1)

In `cmd/deck/repo.go`, `repoOptions` always returns options and no longer `ok`. With `-fake`, `search` stays `""`, so without a flag both programs are `""`, and nothing is started. `a.repos` always exists; the checks for nil in `internal/httpd` stay for its own tests.

**Checks:** `-fake` without flags: a test run from hooks appears with its note; no program is started; `GET /admin/git` answers as before. The end-to-end tests stay green unchanged.

### 57.5 Building without the stamp (Q8)

- `Makefile`, below the `export` line: `export GOFLAGS += -buildvcs=false`. It covers `build`, `windows`, `mock` and all else.
- `test/e2e/helpers_test.go`, `build`: `"-buildvcs=false"` after `"-trimpath"`.

**Checks:** `go version -m bin/deck` names no `vcs` line, also in a folder with `.git`. `make check` and `make e2e` pass. No agent needs its own `GOFLAGS` any more.

### 57.6 Tasks

| Task | Owns | Needs | May run beside |
|---|---|---|---|
| **X1b** The new command | `internal/hookfile/wrap.go`, `internal/claudecli/wrap.go`, and their tests | nothing | R0, R1, all others |
| **Q8** Build | `Makefile`, `test/e2e/helpers_test.go` | nothing | R0, R1. Done before R4 starts |
| **R1**, one more point | 57.4, in its own files | R0 | as before |

**For X4 and X6:** nothing changes. The states, routes and texts of 55.3 and 55.5 stay. In the plan, "After" is now a little longer.

### 57.7 What was checked

- **Run by me,** read-only and without any file of the project or an agent: the comparisons of 57.2, with a harmless program in place of `curl`. `fish` isn't on this Mac and stays untested.
- **Read:** section 56, `wrap.go` in both packages, `repo.go` in `cmd/deck`, the end-to-end build, and Go's help on `-buildvcs`. No code here reads the stamp.
- **Not checked:** the new prefix in the real `curl` call against the program (X1b and X7 do it); that Claude Code runs the status line with one of these shells; whether `go run` of the mock stamped at all.

---

## 58. Follow-ups 31

### 58.1 Rulings

| # | Ruling |
|---|---|
| **A1** to **A3** | **Confirmed, all three.** They are what 51 meant and didn't say |
| **B1** | As A2 |
| **B2. Git widget and project** | **Change** (58.2). The Mac says which of the user's projects a session works in; the phone compares that. **R2 changes one comparison, R3 nothing** |
| **B3. Unmuting in the fake** | **The fake follows the real one** (58.3). `TestSlide` keeps "and unmutes" |
| B4 | Accepted. `missing` is true then, and more useful than `off` |
| B5 | Accepted. That is the order 51.2 asks for |
| B6 | Accepted |
| B7 | For R2: choose the profile "Meeting" in the sheet, reload, and look at the requests. It has no large and no live key. No second data folder is needed |
| B8 | Accepted, all. A key saved without `w` and `h` can't come from R3's editor any more |
| B9 | Accepted. The file stays: `internal/model/access_test.go` reads it |
| B10, B11 | Accepted |
| **C1** | In R4's brief (58.6). Until then `make e2e` is known to be red |
| C2 | Accepted. **No build goes to the user before R3 and R4 are in** |
| C3, C4 | Accepted |
| D1, D2, D6 | Accepted |
| **D3. 57 to 65 s** | **Change** (58.4). The test does much of its work several times. No flag |
| **D4. The text** | **Change** (58.4) |
| D5 | The call to our own address stays with X7. The 400 KB and the empty input go into `TestRule71`. The slow receiver is covered by `notHeldUp` |
| E1 | Accepted. Nobody has set one here |

### 58.2 Which project a session belongs to

**Mistake of 51.6:** it compared the name typed in the editor with the name of the session's folder. These are two different things.

**Contract**
```go
// model.Session, after Project
In string `json:"in,omitempty"` // name of the user's project the session works in
```
- A session belongs to a project if its folder is the project's folder or lies inside it. With several, the one with the longest path wins.
- Names are compared as in `within` of `cmd/deck` (letter case is ignored). A project's folder counts as typed, with `~/` replaced, and also with its links resolved. Links are resolved only when the configuration changes, not at each state.
- The name is sent, not the ID or the folder. Phones already get it in the layout.
- It works for Codex too, whose `project` is always "Codex".

**Not covered:** a Git worktree that lies outside the project's folder. The widget without a chosen project shows it.

**Program,** new file `cmd/deck/projects.go`:
```go
type projectDir struct{ name, path string } // up to two for one project
func projectDirs(projects []model.Project, home string) []projectDir
func projectOf(cwd string, dirs []projectDir) string // "" for none
```
- `setLayout` stores the result in an `atomic.Pointer` before `BuildLayout`. If it changed, it calls `publishSessions` at its end.
- `publishSessions` sets `In` after `a.repos.Fill`, with the folder from `a.table.Get(id)`. The order of the locks stays: hub, then table.

**Phone (R2),** in `widgets.js`, in place of 51.6:

| What | New |
|---|---|
| Choosing the session, with a project | Only sessions whose `in` equals `key.ref` |
| Last line of the widget, with a project | `key.ref`, the user's own name for it. Without one: the session's `project`, as before |

**Editor (R3):** no change. It keeps offering the user's projects, and the Macros page keeps refusing to delete one in use.

**Test data:** in `events/state.json`, `s_0` and `s_1` get `"in": "Web"`, `s_2` and `s_3` get `"in": "Backend"`. Then `k_git_web` shows a status in the mock.

### 58.3 The fake platform

```go
// SetVolume sets the volume, clamped to 0–100. Above 0 it also unmutes, like the
// real one.
func (f *Fake) SetVolume(pct int) error {
	return f.changeAudio("SetVolume", pct, func(a *platform.Audio) {
		a.Volume = clampVolume(pct)
		if a.Volume > 0 {
			a.Muted = false
		}
	})
}
```
- `fake_test.go`: muted, then 40 → unmuted; muted, then 0 → still muted.
- `TestSystemToggle` changes the volume only before it mutes, so it should pass unchanged. If it doesn't, stop and report.
- **Mock:** its `/api/slide` already unmutes. Nothing to do.

### 58.4 The status line: test and text

**`TestRule71`** covers the same questions with fewer runs:

| Part | Now |
|---|---|
| Each command, each shell | With a receiver: input with none, one and two line breaks. In the other three cases (no receiver, no token file, a silent one): once, without a line break |
| Hostile input, same 7 commands | The same split |
| No temporary folder | Only `cat`, `/usr/bin/wc -c`, the here-document, and `trap 'echo bye' EXIT; cat; exit 4`; once each |
| `notHeldUp` | Only `cat` with all three inputs, `exit 3` and `wait` with one. Its wait of 100 ms each time was the largest fixed part |
| New: size | 400,000 bytes and an empty input through `/usr/bin/wc -c`, once in each shell |

- **Aim:** under 30 s with `-race` on this Mac. That is a figure for the report, not a limit in the test. If it takes longer, report where the time goes; no shell and no command is left out.

**`ErrEdited`,** and the same text in 55.5:
> "Your status line was changed by hand, so it can't be restored here. In settings.json, remove everything in front of your own command, up to and including deck_end."

### 58.5 Tasks

| Task | Owns | Needs | May run beside |
|---|---|---|---|
| **R1b** Projects of sessions, the fake's volume | `internal/model/wire.go`, `internal/model/testdata/events/state.json`, `internal/platform/fake/*`, `cmd/deck/{projects,claude,run}.go` and their tests | R1 | R2, R3, W1, X1c |
| **X1c** Status line test and text | `internal/hookfile/wrap.go`, `internal/claudecli/wrap_test.go` | X1b | Everything |
| **R2**, one more point | 58.2, in its own files. **Tell it now** | R1b only for seeing it in the mock | as before |

**W1** runs in `cmd/mockdeck`, which reads `state.json`. R1b commits `wire.go` and `state.json` together, so the mock starts at any time. If a test of the mock compares whole states, R1b reports it and changes nothing there.

**X0** (section 55) owns `internal/model/*` and so starts after R1b.

**Checks**
- **R1b:** the project's folder itself; a folder inside it; a neighbour whose name begins the same (`web` and `web-old`): no match; two projects inside each other; a typed path that is a link; `~/`; other letter case; no project; a Codex session; a changed project reaches the stream without another event. The recording of rule 48 is unchanged. Rule 66 still holds: `in` is there with and without widgets.
- **X1c:** rule 71 with the table above, the time before and after.
- **R2:** `k_git_web` in the mock shows a branch and, as its last line, "Web".

### 58.6 R4's brief, beyond 51.11

R4 starts when R1b is in. It owns `test/e2e/*`.

1. **The helper `key`** in `e2e_test.go` sends `"w": 1, "h": 1`. Nothing else in the existing tests changes. All of them must be green again; one that is still red is reported, not adapted.
2. **`TestSizes`**
   - Start with a stored configuration of version 4 with several keys: it opens as version 5, all keys 1×1, the order the same.
   - Save a 2×2 key through the editor: the open stream gets a `layout` event with `w`, `h` and `side`, without a reconnect.
   - An overlap gives 422 with the path of the later key and "Slot is taken". A slider one high gives 422 at `.h`. After each, the stored configuration is the old one.
3. **`TestSlide`**
   - Press a "Mute sound" key: the state says muted. Slide to 40: the state says 40, not muted.
   - Mute again, slide to 0: the state says 0 and still muted.
   - 101, −1 and a missing value: refused, the state stays the same.
   - A Git widget's key: "This key isn't a slider".
   - A view-only phone on the slider: "Not allowed on this phone".
4. **Waiting:** for the state in the stream, never for a fixed time, with the 60 s limit of section 25.
5. **All with `-fake`.** Never the Mac's volume.
6. **Report:** `make e2e` three times, and the time it takes.

### 58.7 What was checked

- **Read:** the wrap test and its parts, the fake platform and all users of `SetVolume`, `BuildLayout` and `ref`, `publishSessions` and `setLayout`, how a session's `project` comes about, the mock's `/api/slide`, the test data with its profiles, who reads `layout.json`, and the end-to-end helper. `widgets.js` doesn't exist yet, so R2 loses nothing by 58.2.
- **Counted in the code, not measured:** `TestRule71` now starts about 2,000 shells beside the plain ones, and waits 156 times 100 ms. The table of 58.4 cuts that to roughly half and to 20 waits.
- **Not run:** any test. That `TestSystemToggle` stays green is read from its order, not tried.
- **Not checked:** whether a real Claude session reports its folder with links resolved. Both forms of the project's folder are compared, which covers the usual cases.

---

## 59. Follow-ups 32

I looked at the screenshots. Points B1 to B6 are mistakes of my design, not of the coder. They are changed below with exact code.

### 59.1 Sizes (A)

**Nothing is cut and no limit is raised.** One file was counted in the first load by mistake: `awake.mp4`. The page asks for it only after the first tap, and only where the browser can't keep the screen on by itself. It moves to `web/extra`.

| | Now | After R2b, estimate | New line |
|---|---|---|---|
| First load, download | 31,935 | about 30,360 | **30,500** |
| First load, source | 82,718 | about 81,200 | 83,968, as before |
| `widgets.js` | 4,461 | about 4,500 | **4,900** |
| `widgets.css` | 1,133 | about 1,600 | **1,800** |
| `web/extra` together | 12,147 | about 14,300 | 32,768 |

- **The 787 bytes for item 3 are accepted.** My 500 left out the wiring.
- **What is left of the first load:** 32,768 − 30,500 = 2,268. Items 4 to 10 may use 950. So 54.7 and 55.10 keep their lines of 350 and 100.
- **55.10 changes:** `widgets.js` 5,600 and `widgets.css` 2,100, with the usage widget. All items together: about 21,000 of 32,768 on demand.
- **Binary:** the line of item 3 stays 9,748,402.

**The move:** `web/phone/awake.mp4` → `web/extra/awake.mp4`; in `awake.js` the address becomes `/s/extra/awake.mp4`. Rule 51 allows a third place next to `import()` and the look's link: `video.src = '/s/extra/awake.mp4'`.

### 59.2 What changes in the look (B)

| # | Ruling |
|---|---|
| 1. Sessions 2×1 | Two columns, two rows: number and word side by side, as in the other sizes. Nothing is cut upright or sideways |
| 2. Branch in 2×2 | Two lines where the key is high enough; smaller type on low keys, where one line then holds about 22 characters |
| 3. Cut words in narrow keys | Other words that fit (59.4). The text may use 2 px more at the right |
| 4. Empty lower half | Rows spread over the height, and the type grows on high keys |
| 5. Cut last line on low keys | Each size shows only as many lines as fit, by the height of the key. Calculated for every size, 59.6 |
| 6. Level line of the slider | **The line goes, except for two short marks at the edges.** The middle stays free for number, symbol and label. The filled area still shows the height at a glance |
| New | The slider's symbol was "louder", a speaker with a plus. It looked like a button. It gets a speaker with waves |
| New | The clock stood 1.5 px off the middle. Fixed. In 2×2 it grows |

### 59.3 `web/extra/widgets.css`, complete

It replaces 51.5.
```css
/* Large keys, the slider and the widgets. Colours and type come from tokens.css,
   surfaces from the look. */

.key[data-h="2"] .art {
  top: 8px;
  bottom: 36px;
  align-items: center;
}

.key[data-h="2"] .label {
  -webkit-line-clamp: 3;
}

.key[data-w="2"][data-h="2"] .art img {
  width: min(44cqmin, 100cqh - 84px);
  height: min(44cqmin, 100cqh - 84px);
}

.key[data-w="2"][data-h="2"] .art svg {
  width: 44px;
  height: 44px;
}

.key[data-w="2"][data-h="2"] .art b {
  font-size: 32px;
  line-height: 44px;
}

.key[data-w="2"][data-h="2"] .art .count {
  font-size: 44px;
}

.key[data-w="2"][data-h="2"]:not([data-holdable][data-press="hold"]) .label {
  font: var(--t-button);
  -webkit-line-clamp: 2;
}

/* The slider: an area that rises, and two marks at the edges for its height. The
   marks leave the middle free and stay clear of round corners. */
.key[data-live="slider"] {
  touch-action: pan-x;
}

.key .level {
  position: absolute;
  inset: var(--inset, 0px);
}

.key .level::before, .key .level::after {
  content: "";
  position: absolute;
  transition: height var(--d-release) ease-out, bottom var(--d-release) ease-out;
}

.key .level::before {
  right: 0;
  bottom: 0;
  left: 0;
  height: calc(var(--level, 0) * 1%);
  background: var(--down);
}

.key .level::after {
  right: 4px;
  bottom: clamp(5px, var(--level, 0) * 1% - var(--lamp), 100% - 8px - var(--lamp));
  left: 4px;
  height: var(--lamp);
  border: solid var(--text);
  border-width: 0 6px;
}

.key[data-drag] .level::before, .key[data-drag] .level::after {
  transition: none;
}

.key[data-muted] .level::after {
  border-color: var(--dim);
}

.key[data-fill="well"] .level::before {
  background: none;
}

.key[data-fill="well"] .level::after {
  border-color: var(--faint);
}

.key .num {
  position: absolute;
  top: 11px;
  right: 0;
  left: 0;
  font: var(--t-title);
  text-align: center;
}

.key .num[data-word] {
  font: var(--t-small);
}

.key[data-live="slider"] .art {
  top: 39px;
}

.key[data-live="slider"] .label {
  right: 12px;
  left: 12px;
}

.key[data-w="2"][data-live="slider"] .num:not([data-word]) {
  font-size: 28px;
  line-height: 28px;
}

/* Widgets: a few lines of text, placed like the text of a session tile. */
.key .facts {
  position: absolute;
  inset: calc(clamp(3px, 100cqh - 66px, 8px) + var(--name-y, 0px)) 1px clamp(0px, 100cqh - 66px, 7px) 6px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  color: var(--dim);
  font: var(--t-small);
  text-align: left;
}

.key .facts > * {
  flex: none;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.key .facts > b {
  color: var(--text);
  font: var(--t-key);
}

.key .facts > small {
  margin-top: auto;
  font: inherit;
}

.key .facts > [data-tone="call"] { color: var(--accent); }
.key .facts > [data-tone="busy"] { color: var(--busy); }
.key .facts > [data-tone="ok"] { color: var(--ok); }
.key .facts > [data-tone="bad"] { color: var(--bad); }

.key[data-old] .facts > * {
  color: var(--dim);
}

/* Sessions: number and word in rows that share the height. */
.key[data-live="sessions"] .facts > p {
  font: var(--t-key);
}

.key[data-live="sessions"]:is([data-w="2"], [data-h="2"]) .facts > p {
  display: flex;
  flex: 1 1 0;
  gap: 5px;
  align-items: baseline;
  max-height: 40px;
}

.key[data-live="sessions"]:is([data-w="2"], [data-h="2"]) .facts > p b {
  font: var(--t-title);
  line-height: 24px;
}

.key[data-live="sessions"][data-w="2"][data-h="1"] .facts {
  display: grid;
  grid-template-columns: 1fr 1fr;
  row-gap: 4px;
  align-content: center;
}

@container (max-height: 83.9px) {
  .key[data-live="sessions"][data-w="1"][data-h="1"] .facts > p:nth-of-type(n + 4) { display: none; }
}

@container (min-height: 100px) {
  .key[data-live="sessions"][data-w="1"][data-h="1"] .facts > p { line-height: 18px; }
}

@container (min-height: 170px) {
  .key[data-live="sessions"][data-w="2"][data-h="2"] .facts > p {
    max-height: 46px;
    font: var(--t-body);
  }
  .key[data-live="sessions"][data-w="2"][data-h="2"] .facts > p b {
    font-size: 28px;
    line-height: 32px;
  }
}

/* Git status: the height decides how many lines show. The first ones matter most. */
.key[data-live="git"][data-w="2"][data-h="2"] .facts > b {
  font-size: 14px;
  line-height: 18px;
}

@container (min-height: 72px) {
  .key[data-live="git"]:not([data-w="2"]) .facts > b {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    overflow-wrap: anywhere;
    white-space: normal;
  }
}

@container (max-height: 99.9px) {
  .key[data-live="git"][data-w="1"][data-h="1"] .facts > p:nth-of-type(n + 2),
  .key[data-live="git"][data-w="2"][data-h="1"] .facts > p:nth-of-type(n + 3) { display: none; }
}

@container (min-height: 100px) {
  .key[data-live="git"][data-w="1"][data-h="1"] .facts > p:nth-of-type(n + 3),
  .key[data-live="git"][data-w="2"][data-h="1"] .facts > p:nth-of-type(n + 4) { display: none; }
}

@container (max-height: 149.9px) {
  .key[data-live="git"][data-h="2"] .facts > p:nth-of-type(n + 6) { display: none; }
}

@container (min-height: 150px) and (max-height: 199.9px) {
  .key[data-live="git"][data-h="2"] .facts > p:nth-of-type(n + 7) { display: none; }
}

@container (min-height: 200px) {
  .key[data-live="git"][data-h="2"] .facts > p { line-height: 18px; }
  .key[data-live="git"][data-h="2"]:not([data-w="2"]) .facts > b { -webkit-line-clamp: 3; }
  .key[data-live="git"][data-w="2"][data-h="2"] .facts > b {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    font: var(--t-button);
    overflow-wrap: anywhere;
    white-space: normal;
  }
  .key[data-live="git"][data-w="2"][data-h="2"] .facts > p {
    font-size: 14px;
    line-height: 20px;
  }
}

/* Clock */
.key[data-live="clock"] .facts {
  right: 3px;
  left: 3px;
  align-items: center;
  justify-content: center;
}

.key[data-live="clock"] .facts > b {
  font: var(--t-title);
}

.key[data-live="clock"][data-w="2"] .facts > b {
  font-size: 40px;
  line-height: 40px;
}

.key[data-live="clock"][data-w="2"] .facts > p {
  font: var(--t-key);
}

@container (min-height: 170px) {
  .key[data-live="clock"][data-w="2"][data-h="2"] .facts > b {
    font-size: 56px;
    line-height: 60px;
  }
  .key[data-live="clock"][data-w="2"][data-h="2"] .facts > p { font: var(--t-body); }
}
```
**For item 5:** the rules `.bar` and `usage` of 55.6 are added at the end, unchanged.

### 59.4 `web/extra/widgets.js`: what is replaced

The script now gives **all** lines; the style file hides what doesn't fit. The slider's code stays, except for one word: `muted ? 'vol-mute' : 'volume'`.

**Sessions:** the `slice` goes, all counts become lines.

**Git status:**
```js
const OPS = {
  merge: 'Merging', rebase: 'Rebasing', 'cherry-pick': 'Cherry-pick', revert: 'Reverting', bisect: 'Bisecting',
};

// The state of the checks. On a narrow key the note tells of failed ones.
function checks({ passed, failed, running }, wide) {
  const all = passed + failed + running;
  const noun = all === 1 ? 'check' : 'checks';
  if (!all) return null;
  if (failed) return wide && line('p', `${failed} of ${all} ${noun} failed`, 'bad');
  if (running) return line('p', wide ? `${running} of ${all} ${noun} running` : 'Checking', 'busy');
  return line('p', wide ? `${all} ${noun} passed` : 'Checks OK', 'ok');
}

function git(key, data, { openSession, now }) {
  // A first try that failed has left no values.
  const session = first(data.state.sessions).find((s) => s.repo && (s.repo.at || !s.repo.failed)
    && (!key.ref || s.in === key.ref));
  if (!session) {
    return { lines: [line('p', 'No Git status'), key.ref && line('small', key.ref)] };
  }
  const { repo, note } = session;
  const {
    branch, op, conflicts, changed, untracked, ahead, behind, upstream, pr,
  } = repo;
  const wide = key.w === 2;
  const ran = ['open', 'draft'].includes(pr?.state) && checks(pr, wide);
  // The number says more than the note, where there is room for it.
  const instead = note === 'Checks failed' && wide && ran;
  const files = some(changed, 'changed') || some(untracked, 'untracked') || (!conflicts && 'No changes');
  const apart = [some(ahead, 'ahead'), some(behind, 'behind')];
  let remote = wide ? [list(...apart)] : apart;
  if (!upstream) remote = [branch && 'No upstream'];
  const lines = [
    conflicts ? line('p', `${conflicts} conflict${conflicts > 1 ? 's' : ''}`, 'bad')
      : instead || (note && line('p', note, 'bad')),
    op && line('p', OPS[op]),
    files && line('p', files),
    ...remote.map((text) => text && line('p', text)),
    pr && line('p', wide ? `PR ${pr.number}, ${pr.state}` : `#${pr.number} ${pr.state}`),
    (conflicts || !instead) && ran,
  ];
  const since = now() - repo.at;
  const old = repo.failed || since > 600000;
  return {
    lines: [
      line('b', branch || `At ${repo.commit}`),
      ...lines,
      line('small', old ? age(since) : key.ref || session.project),
    ],
    lamp: (note || conflicts > 0) && 'bad',
    old,
    tap: () => openSession(session.id),
  };
}
```
- `age`: under one minute "just now".
- **Read aloud:** made from all lines, also those the size hides. A `small` that equals the key's label is left out, so it isn't said twice.
- `key.w * key.h` and the limit of lines aren't used any more.

**These replace in 51.6:** the table of Git lines, "A 1×1 key shows 1 …", and "in 1×1 only the first three".

**New symbol `volume`:** `M4 9h4l5-4v14l-5-4H4z M16 9a4.5 4.5 0 0 1 0 6 M18.5 6.5a8 8 0 0 1 0 11`. Last in `symbols.js` and `model.Symbols`. It is the automatic symbol of `slider.volume` in `symbolOf` and in the editor's `TYPES`.

### 59.5 Notes

| # | Ruling |
|---|---|
| **C** The parts not run | They are part of R2b's checks |
| C, blocking in DevTools | Accepted. A missing file and a cut connection are the real cases, and both work |
| **D1** | Right: it means `touch-action: none` |
| D2 | **Skip it** and take the next session with values. In the code above |
| D3 | **Left out** on a detached head, as in the session's sheet. In the code above |
| D4 | **"just now"** |
| D5 | **Changed**, see "Read aloud" |
| D6, D7 | Accepted. The time before `widgets.js` is there is very short |
| D8 | Accepted. The 1×1 exception is gone |
| D9 | Stays open for a real iPhone |
| **E1** | Accepted. `TestProjectChanged` and the code show it |
| E2, E3 | Accepted |
| E4 | Accepted. Without a match the widget says "No Git status"; without a chosen project it works |
| E5 | Noted |
| **F1, F2, F3** | Accepted. W2's checks use the first round only (59.8). The mock isn't changed |
| F4 to F7 | Accepted |
| **G1, G2** | Accepted. 21 s is good |

### 59.6 Does it fit? Calculated

Free height inside a widget against what it shows. In Contrast there are 2 px less, which also fits.

| Widget | Key at least | Free | Needed |
|---|---|---|---|
| Git 1×1 | 62 / 72 / 100 | 59 / 60 / 85 | 42 / 56 / 70 |
| Git 2×1 | 62 / 100 | 59 / 85 | 56 / 70 |
| Git 1×2 | 130 / 150 / 200 | 115 / 135 / 185 | 112 / 126 / 182 |
| Git 2×2 | 130 / 150 / 200 | 115 / 135 / 185 | 102 / 116 / 178 |
| Sessions 1×1 | 62 / 84 / 100 | 59 / 69 / 85 | 42 / 56 / 72 |
| Sessions 2×1 | 62 | 59 | 52 |
| Sessions, two high | 130 / 170 | 115 / 155 | 110 / 142 |
| Clock 2×1, 2×2 | 62 / 170 | 59 / 155 | 54 / 84 |

**Widths** I estimated from the screenshots: "Checks failed" takes 70 px, a narrow key has 72.5. The longest others are "12 untracked", "#1234 merged" and "12 waiting". R2b measures them.

### 59.7 Task R2b: finish item 3 on the phone

**Owns:** all files of R2; also `web/phone/awake.js`, the video's move, `web/shared/symbols.js`, `internal/model/*` for the new symbol only, `internal/actions/layout.go` and its test.
**May run beside:** R3, R4. **X0** starts after R2b.
**R3, one word:** in `TYPES`, the symbol of `slider.volume` is `volume`. If R3 is already finished, R2b does it.

**Order**
1. The symbol and the video's move. Commit, so that others can go on.
2. 59.3 and 59.4 as given.
3. All checks below.

**Checks in Chrome,** with touch emulation

| Part | What |
|---|---|
| **No text cut in the middle of a word** | At 360×740, 390×844, 360×640, 360×480 and each sideways, with all `-git` states. For every line in `.facts`, `.num` and `.label`, `scrollWidth` must not exceed `clientWidth`. Only branch names, project names and the user's own labels may be cut |
| **No text cut at the lower edge** | Same sizes: `scrollHeight` of `.facts` must not exceed `clientHeight` |
| Long values | 12 waiting, 12 working; "#1234 merged"; "10 of 123 checks running"; a branch of 60 characters; a project of 40 |
| Slider, marks | At 0, 1, 5, 38, 50, 72, 95, 100 in 1×2 and 2×2 and all four styles: the marks touch neither number, symbol nor label "Volume", and aren't cut by round corners |
| Slider, not run before | Lower end and back; second finger; `-lag 400`; `-audio muted` and `none`; a phone without `keys`; connection lost during a drag |
| Widgets | An old Git status, a failed first try with a later good session, no sessions, only idle ones, detached head |
| Screen kept awake | Over plain Wi-Fi addresses the video still plays: 200, `video/mp4`, from `/s/extra/`. Rule 51's test knows the third place |
| Requests | The profile "Meeting" asks for neither file of the widgets |

**If a word of ours is cut, stop and report the measured widths.** Don't shorten or shrink anything yourself.

**Screenshots for the coordinator** (as in 51.11, now all): the pages "Sizes" and "Widgets" in the 16 looks upright; both sideways in Matte and Glass; both at 360×480; the slider's states in four styles with Graphite and Paper; the widgets' special states in Matte, Glass and Paper.

**The coordinator looks for,** beyond 51.11: empty halves of large keys; whether the filled area of the slider is easy to see in every theme without the line. If it isn't, it comes back to me.

### 59.8 W2's brief, beyond 54.8

- **Start:** after R2b. `web/web_test.go`, `deck.js` and `app.js` are then in their final form for item 3.
- **Mock:** start it anew for every check and use only the first 119 s. "Second" in 54.8 counts from the opening of the stream.
- **At second 111** the unanswered request ends and `s_0` becomes "waiting". Expected: the line "At computer: API refactor", **no** vibration, **no** sound. That is the rule for `approval` → `waiting`.
- **At second 120** the mock starts over. "Error: Deploy script" is then right and not a fault.
- **`s_2`** is "waiting" in the very first state and idle at once after it. Neither may alert, and no line may show.
- **Live keys** (sessions, Git) open sheets by a tap of their own. They aren't deaf after a change of page. Accepted, because they only open something to read.
- **First load:** at most + 350 on what R2b ends with.
- **`goTo` and large keys:** check once that going to the sessions page and back keeps a page with a slider intact.

### 59.9 What was checked

- **Looked at:** five of R2's screenshots (both pages at 360×740 and 360×480, widgets sideways).
- **Read:** `widgets.js` and the changes to the phone's files as they are in the working tree, the sizes of all files of the first load, who uses the video and the volume symbols, and how both servers deliver a video from the extra folder.
- **Calculated:** the heights of 59.6.
- **Not run:** the new code and styles. I can only read here, so no screenshot of the new look exists yet. The widths are estimates from the pictures.
- **Not settled:** whether the slider's filled area is clear enough in the middle. Its edge there has only 1.4 to 1.5:1; the marks at the sides carry the contrast.

---

## 60. Follow-ups 33

The new screenshots are right in their layout. What is left is wording. **On narrow keys our words get shorter; type below 11 px and wrapping aren't used.** A text that can wrap would push the last line out.

### 60.1 The measure for "fits" (A)

| Views | A text of ours must need at most |
|---|---|
| **Real phones:** 360×640, 360×740, 390×844, 412×915, and each sideways | **90 %** of its room. That leaves 10 % for another phone's font |
| **Smaller than any current phone:** 360×480 and 480×360, 320×568 | 100 % |

**Why this margin:** the fonts of Android and iPhone aren't on this Mac as they are on the phone. All checks also run a second time with `--font` set to Arial, whose letters are wider than those of this Mac at some places and narrower at others. So we see whether a text depends on one font.

**What the coder does if a text misses its measure**

| Case | Then |
|---|---|
| Needs 90 to 100 % on a real phone | Go on, list it in the report |
| Cut on a real phone | Stop and report |
| Cut only in the small views | Go on, list it in the report |

### 60.2 `widgets.js`: shorter words on narrow keys

| Now | Two wide | One wide |
|---|---|---|
| "Checks failed" (note) | "Checks: 1 failed" | "Checks fail" |
| "Tests failed" (note) | as now | "Tests fail" |
| "10 of 123 checks running" | "Checks: 10 running", as in the session's sheet | "Checking" |
| "15 checks passed" | "Checks: 15 passed" | "Checks OK" |
| "12 untracked" | as now | "12 new" |
| "No upstream" | as now | left out; the session's sheet has it |
| "#1234 merged" | "PR 1234, merged" | "PR merged", "PR closed", "PR draft"; open: "PR 1234" |
| "No Git status" | as now | "No Git" |
| Counts over 99 in Git status | "99+" | "99+" |

```js
const upTo99 = (n) => (n > 99 ? '99+' : n);
const some = (n, word) => n > 0 && `${upTo99(n)} ${word}`;

const SHORT = { 'Checks failed': 'Checks fail', 'Tests failed': 'Tests fail' };

// The state of the checks. On a narrow key the note tells of failed ones.
function checks({ passed, failed, running }, wide) {
  if (failed) return wide && line('p', `Checks: ${some(failed, 'failed')}`, 'bad');
  if (running) return line('p', wide ? `Checks: ${some(running, 'running')}` : 'Checking', 'busy');
  return passed > 0 && line('p', wide ? `Checks: ${some(passed, 'passed')}` : 'Checks OK', 'ok');
}
```
In `git`:
- No session: `line('p', key.w === 2 ? 'No Git status' : 'No Git')`.
- `files`: `some(untracked, wide ? 'untracked' : 'new')`.
- `remote` without upstream: `[wide && branch && 'No upstream']`.
- Conflicts: `` line('p', some(conflicts, conflicts > 1 ? 'conflicts' : 'conflict'), 'bad') ``.
- The note: `` line('p', wide ? note : SHORT[note] ?? note, 'bad') ``.
- Pull request, one wide: `` `PR ${pr.state === 'open' ? pr.number : pr.state}` ``.

**Clock:** only the hour and the minute are taken, joined with ":". Some languages add a word or a dot, which would be too wide:
```js
const time = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' }).formatToParts(date)
  .filter(({ type }) => type === 'hour' || type === 'minute').map(({ value }) => value).join(':');
```

### 60.3 `widgets.css`: changes to 59.3

**Sessions:** the word in the small regular type, the number bold. That is narrower and easier to read, because the number leads. Replaced:
```css
.key[data-live="sessions"] .facts > p {
  font: var(--t-small);
}

.key[data-live="sessions"] .facts > p b {
  font: var(--t-key);
}

.key[data-live="sessions"]:is([data-w="2"], [data-h="2"]) .facts > p {
  display: flex;
  flex: 1 1 0;
  gap: 4px;
  align-items: baseline;
  max-height: 40px;
}

/* On very narrow keys the number gives way, not the word. */
.key[data-live="sessions"]:is([data-w="2"], [data-h="2"]) .facts > p b {
  font: 650 clamp(16px, 25cqw, 20px)/24px var(--font);
}
```
The rule for 2×2 from 170 px of height stays: 16 px words and 28 px numbers.

**Clock:** the date may wrap, since other languages write it longer. The large time gets more room:
```css
.key[data-live="clock"] .facts > p {
  text-align: center;
  white-space: normal;
}
```
In 2×2 from 170 px: `font-size: 52px; line-height: 56px` instead of 56 and 60.

**Slider:** "Muted" is wider than any number and could touch the marks:
```css
.key[data-muted] .num {
  font-size: 16px;
}
```
It stands before the rule for two wide keys, which keeps its 28 px.

**Expected needs, estimated from your measurements**

| Text | Needs | Room at 360×740 | Share |
|---|---|---|---|
| "Checks fail" | 59 | 73 | 81 % |
| "12 changed", "PR merged" | 57, 52 | 73 | 78 %, 71 % |
| "12 conflicts" | 61 | 73 | 84 % |
| "12 working", 1×2 | 66 | 73 | 90 % |
| "12 working", 2×1 | 66 | 78 | 85 % |
| "No sessions" | 60 | 73 | 82 % |
| "Checks: 10 running", 2×2 | 118 | 158 | 75 % |
| "10:22", 2×2 | 137 | 159 | 86 % |

**Large keys with little to say** stay partly empty. Accepted: each count and line keeps its place, so a glance is enough, and nothing jumps when a second line comes.

**The clock's and slider's digits** measuring 2 to 3 px more than their line: accepted, nothing is cut.

### 60.4 Notes of R3, R4 and the Makefile

| # | Ruling |
|---|---|
| **B, Makefile** | **R2c changes it.** In the loop over `web/extra`: `case $$f in *.mp4) s=$$(($$(wc -c < $$f)));; *) s=$$(($$(gzip -9 -c $$f \| wc -c)));; esac;` |
| B, status 206 | Right. My "200" was wrong: a browser asks for videos in parts |
| C1 | "Volume" is right |
| C2 to C10, C12 | Accepted |
| **C11, corner mark** | **Change:** it moves out of the key, onto its corner. It then covers no text |
| **C11, red frame** | **Change:** a thin dark line inside the frame, so that it stands out on any icon |
| **C11, two "Git status"** | **Change:** the starter is called "Show git status" |
| **C11, "Wid"** | **Change:** narrower tabs, so that five pages fit at 960 px. With more pages the row still scrolls, and a cut tab shows that there is more. Accepted |
| D1 | Accepted. The `rev` of the `layout` event only says "something changed" and may never be compared with the configuration's. `TestLook` stays as it is, since it never restarts |
| D2 | Accepted, good |

**`web/admin/layout.css`**
```css
.layout .l-size::after {
  content: "";
  position: absolute;
  right: -4px;
  bottom: -4px;
  width: 10px;
  height: 10px;
  border: 2px solid var(--bg);
  border-radius: 3px;
  background: var(--text);
}
.layout .l-drop { border: 3px solid var(--bg); }
.layout .l-tab { padding: 0 var(--s2); }
```
- The frame's coloured outline covers the outer 2 px of that border; 1 px stays visible inside.
- The area to grab stays 24 × 24 px.

### 60.5 Task R2c: finish the phone

**Owns:** `web/extra/widgets.js`, `web/extra/widgets.css`, `Makefile` (one line). **Beside:** R3b.

**Lines:** `widgets.js` 4,900, `widgets.css` 1,800, first load 30,500, binary 9,748,402. All unchanged.

**1. Widths,** by the measure of 60.1, with the normal font and with Arial. For each text of ours: need, room, share. Values: all `-git` states and the made-up ones of R2b, with 1 and 12 of each count, 123 files changed and untracked, pull request 12345 in each state, 100 checks running, "Muted", "Unavailable", "100%".

**2. Heights,** as in R2b, all again, because the type of Sessions changed.

**3. What R2b didn't run**

| Part | Checks |
|---|---|
| Marks of the slider | At 0, 1, 5, 38, 50, 72, 95 and 100, in 1×2 and 2×2, all four styles, normal and muted: they touch neither number, symbol nor "Volume", and no round corner cuts them |
| Slider | Lower end and back; second finger; `-lag 400` (no jumping back); `-audio muted` and `none`; a phone without `keys`; connection lost during a drag |
| Widgets | Old Git status; a failed first try with a later good session; no sessions; only idle ones; detached head; German and Finnish as the browser's language for the clock |

**4. Screenshots for the coordinator:** "Sizes" and "Widgets" in the 16 looks at 360×740; both sideways in Matte and Glass; both at 360×480; the slider at 0, 38, 100, muted, unavailable and without the right, in four styles with Graphite and Paper; the special states in Matte, Glass and Paper.

**Stop and report** if a word of ours is cut on a real phone's size, if marks touch a text, or if a line of size is passed. Everything else goes into the report without stopping.

### 60.6 Task R3b: the editor's four points

**Owns:** `web/admin/layout.css`, `web/admin/starters.js`. **Beside:** R2c.

**Checks in Chrome** at 960×560, 960×700 and 1400×900: the mark on 1×1, 2×1 and 2×2 with a long label, also in the last column and the last row (not cut); dragging it still works; the frame in both colours over the Calendar icon and on an empty cell; five pages without a cut tab at 960; ten pages scroll; the current tab's lamp still sits right.

### 60.7 After these two

1. Coordinator: acceptance of item 3 as in 51.11 and 59.7.
2. Then X0, and W2 with the brief of 59.8. They can run side by side.

### 60.8 What stays open for a real phone

Added to the hand check of 51.12:

| # | Do this | You should see |
|---|---|---|
| 14 | Look at all widgets, upright and sideways | No word cut with "…" but for branch and project names. **Note any other, with your phone's model** |
| 15 | If you use larger text in Android's or Chrome's settings, look again | The same. The page asks the browser not to enlarge text by itself; whether every setting respects that is unknown |
| 16 | Slider at about 95 %, then mute | The marks at the edges don't touch the number or "Muted" |

### 60.9 What was checked

- **Looked at:** four of R2b's and two of R3's screenshots.
- **Read:** `widgets.js` as it is now, the Makefile's loops, the editor's styles and the starters.
- **Calculated from the coder's measurements,** not measured: the needs in 60.3.
- **Not run:** none of the new code and styles.
- **Not known:** the exact widths on Android and iPhone. The measure of 60.1 covers a font up to 11 % wider than the one measured.

---

## 61. Follow-ups 34

### 61.1 The slider's messages (A)

**A message now takes over the lower part of the key for its 3 s.** The symbol and the two marks go away, and the text gets the whole width. On a narrow key it uses the small type. The number and the filled area stay, so the Mac's value can still be read.

**`widgets.js`,** in `draw`:
```js
    node.toggleAttribute('data-problem', !!problem);
```
and the spoken value names the message first:
```js
    node.setAttribute('aria-valuetext', problem || word || `${muted ? 'Muted, ' : ''}${value} percent`);
```

**`widgets.css`,** after the rule for `.key[data-live="slider"] .label`:
```css
/* A message has the lower part of the key for itself. */
.key[data-problem] .art, .key[data-problem] .level::after {
  display: none;
}

.key[data-live="slider"][data-problem] .label {
  right: 3px;
  left: 3px;
  -webkit-line-clamp: 5;
}

.key[data-live="slider"][data-problem]:not([data-w="2"]) .label {
  font: var(--t-small);
}
```
- **Room:** 73 px in place of 56. The longest words, "Something" and "connected", need about 54 in the small type, so about 74 %. They also fit in the small views.
- **Height:** five small lines take 77 px. On the lowest key (130 px) that leaves 16 px below the number.
- **Two wide:** two lines of the large type, now without the symbol, so nothing lies on it.

**Every message this key can get:** "Not connected", "Not allowed on this phone", "This key no longer exists", "This key isn't a slider", "The request isn't valid", "Too many presses", "No volume control", "Didn't work", "Something went wrong". The wording stays; the same texts are used elsewhere.

### 61.2 Every other text of ours on a key of item 3

| Text | Where | Ruling |
|---|---|---|
| "Unavailable", "Muted", numbers | Slider | As in 60 |
| All lines of Sessions, Git status and Clock | Widgets | As in 60 |
| "Holding", "Hold to run", "Hold to stop", and messages on an ordinary key that is wide, high or both | Label of the key | **Stay.** The label has 73 px or more, with up to three lines, two on a key that is wide |
| The same on a 1×1 key | Label, two lines at most | **Not part of item 3.** Built and accepted long ago; stays |
| Symbol and label before `widgets.js` is there | Live keys | Stay |
| The user's own label on a slider | 56 px, three lines | A long word may split. Accepted: it is the user's to shorten |

There are no others.

### 61.3 B, C and E

| Part | Ruling |
|---|---|
| **B** | All four accepted. "99+" is rare, and the font of this Mac is the wider one of the two |
| B, small views | Accepted |
| **C** | All three accepted. The digits don't touch the mark, and nothing is clipped |
| **E** | Right, both |

### 61.4 The editor (F)

| # | Ruling |
|---|---|
| 1 | **Change:** 6 px between the tabs instead of 8. Five tabs then need 344 of 350 px |
| 2 | **Change:** the mark sticks out 3 px instead of 4, so no scrollbar appears. That five tabs scroll when scrollbars take up room: accepted |
| 3 | Accepted, was there before. The size can also be chosen in the panel and by keyboard |
| 4 | **Change:** the key gets the label "Git status"; the starter and the macro keep "Show git status" |
| 5 | Noted |

**`web/admin/layout.css`:** `.layout .l-tabs` gets `gap: 6px;` in its later rule (the one with `flex-wrap: nowrap`). In `.layout .l-size::after`: `right: -3px; bottom: -3px;`.

**`web/admin/starters.js`:** the options of `macro` get one more, `label = name`:
```js
function macro(id, name, note, icon, { needsProject = false, hold = false, label = name }, steps) {
```
`build` returns `label` in place of `label: name`. The starter `gitstatus` passes `label: 'Git status'`.

### 61.5 Tasks

**They can run side by side. Neither stops for a measure.** What misses one is listed in the report, with its numbers and a screenshot. The coordinator decides whether it matters.

**Stop only if** the given code doesn't work as described and no reading of it does, if a check would need another file, or if a tool call is blocked.

| Task | Owns |
|---|---|
| **R2d** Phone | `web/extra/widgets.js`, `web/extra/widgets.css`, and what is left of 60.5 |
| **R3c** Editor | `web/admin/layout.css`, `web/admin/starters.js` |

**New lines:** `widgets.js` **5,000**, `widgets.css` **1,900**. First load 30,500 and binary 9,748,402 as before. For item 5 (59.1): `widgets.js` 5,700, `widgets.css` 2,200.

**R2d, checks**
1. All nine messages of 61.1 in 1×2 and 2×2, at 360×640, 360×740, 390×844, 412×915, each sideways, and 360×480; Matte and Contrast; both fonts. Listed: any word split, any line cut, any text on text.
2. Through the real flows, as before: the mock stopped during a drag; a refused request; a phone whose right is taken away during a drag.
3. After 3 s symbol, marks and label are back. A second message during the first starts the 3 s anew.
4. A message at 0 %, 38 % and 100 %.
5. An ordinary 1×2, 2×1 and 2×2 key: "Hold to run", "Holding", and "Not allowed on this phone".
6. What is still open of 60.5, once. The parts already done in R2c with the same files count; they aren't repeated, except for the screenshots of the slider.
7. `make lint-web size-web`, `go test -race ./web/...`.

**R3c, checks** at 960×560, 960×700 and 1400×900: five tabs not cut at 960; the current tab's lamp; the mark in the last column and last row without a scrollbar, also with one of 15 px styled in; dragging it; the starter's key says "Git status", its macro "Show git status".

### 61.6 Acceptance of item 3

After both, the coordinator accepts item 3. **Beyond 51.11, 59.7 and 60.5:**

| # | What to see |
|---|---|
| 1 | `make check`, `make e2e` three times, `make app`; sizes against 61.5 |
| 2 | Rules 63 to 67 each with its test; rule 51 with the third place |
| 3 | The three screenshots of messages, new: no word split on a real phone's size, nothing under the text |
| 4 | The two lists of what misses a measure, from R2c and R2d. **Accept what is above 90 % but not cut.** What is cut on a real phone comes back to me, as one list, with the item otherwise accepted |
| 5 | The 16 looks: the filled area of the slider can be told from the key in each. If not in one of them, that look comes back to me; the item is still accepted |
| 6 | The editor at 960: five tabs, the mark, the red frame |

**So nothing small holds up X0 and W2 any more.** They start with the acceptance.

### 61.7 What was checked

- **Looked at:** the refused message at 360×740 (R2c).
- **Read:** the slider's code and styles as committed, the starters, the editor's tab and mark styles, and all short messages of the two servers' packages. From these the list of 61.1 was made.
- **Calculated:** the widths and heights in 61.1 from the coder's measurements at 12 px, and the sum of the five tabs.
- **Not run:** the new code and styles.
- **Not certain:** that the list of messages is complete. A text from the system that isn't in it would get the same space and up to five lines.

---

## 62. Acceptance of item 3: key sizes, the volume slider and widgets

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `c768b22`, 27 December 2026, as 51.11, 59.7, 60.5 and 61.6 ask:

| Check | Result |
|---|---|
| `make check` | exit 0, 25 packages ok |
| `make e2e`, three times | ok each time (40 to 41 s) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | 9,732,434 bytes of 10,485,760 (item 2 ended at 9,682,866; the line of this item is 9,748,402) |
| First load | 30,342 bytes to download (line 30,500, limit 32,768); 81,183 of source of 83,968 |
| On-demand files | `widgets.js` 4,857 (line 5,000), `widgets.css` 1,790 (line 1,900), `awake.mp4` 1,619, `git.js` 1,764, `look.css` 1,559, `session.js` 1,575, `sheets.js` 1,655; 14,819 together of 32,768 |
| Setup page | 2,935 and 6,952, unchanged |

Rules 63 to 67 each have their numbered test (`internal/store`, `internal/actions`, `internal/httpd` twice, `web`); rule 51's test knows the video as its third place. The recording of rule 48 is unchanged.

**What I looked at** (61.6), all made by R2d and R3c with the final code, in `/private/tmp/claude-502/s/858612263311/scratchpad/R2/shots-final/sheets/` and `/private/tmp/claude-502/s/858612263311/scratchpad/R3/c/shots/`:

| # | Seen |
|---|---|
| 3 | The messages "Not connected", "Something went wrong" and "Not allowed on this phone" on a slider 1×2 and 2×2 at 360×740 and 360×480, in Matte and Contrast: whole, no word split, nothing under the text. On the 2×2 at 360×480 the text lies across the upper edge of the filled area and stays readable |
| 4 | The list of what misses a measure, below. Nothing of ours is cut on the size of a real phone. Accepted |
| 5 | The pages "Sizes" and "Widgets" in the 16 looks at 360×740: the slider's filled area can be told from the key in every one. Paper is the palest. No word of ours cut, no text on text, the large keys use their height, orange only for what waits |
| 6 | The editor at 960: five tabs whole with room before the "+"; the mark on the key's corner, clear of the label; the red frame with its dark line over the Calendar icon |

**What misses a measure of 60.1, accepted as 61.6 says:**

| Text | Key | Real phones (90 %) | Small views (100 %) |
|---|---|---|---|
| "99+ ahead, 99+ behind" | Git 2×2 | 96 % (Arial 91 %) | fits |
| "99+ changed" | Git 1×1, 1×2 | 95 % | cut: 69.6 in 64 and 63 |
| "99+ conflicts" | Git 1×1, 1×2 | 95 % | cut: 69.3 in 64 and 63 |
| "12 working" | Sessions 1×2 | 91 % | cut: 64.6 in 64 |
| "No sessions" | Sessions 1×1, 1×2 | 87 % | cut: 63.3 in 63 |

**Checks in Chrome that the coders ran and I did not repeat:** the slider's behaviour (tap, 7 px, sideways swipe, both ends, second finger, `-lag 400`, muted, no control, no right, connection lost, keyboard); 648 labels of messages in nine views, two styles and two fonts; heights in 2,552 views; the marks in 1,408 views; the widgets' special states; the clock in German and Finnish; the editor's 338, 39 and 216 checks.

The copy for the user's hand check (51.12 with the rows of 60.8) is `bin/deck-sizes`.

**Nothing here was tried on a real phone.** Open for one: the fonts of Android and iPhone (60.8, rows 14 to 16); whether the slider feels right under a finger; whether a short sideways swipe that starts on a slider turns the page (the coder's simulated swipes of 120 px often did not, also from ordinary keys; swipes longer than half the page did, 5 of 5).

**For the planner, not ruled on.**

1. (R2d) **Paper at 100 %:** the whole slider key turns a grey very close to that of an unavailable slider. Only the dark text and the marks at the top tell them apart.
2. (R2d) **A view-only phone** shows the slider without its filled area (59.3), so the level is read from the number and the two marks only.
3. (R2d) Contrast, muted: the marks don't dim, because that style makes dim the same as text.
4. (R2d) Marks on a slider one wide: at 100 % they stand close to the number, most in Contrast; at 0 % they look like underscores beside "Volume".
5. (R2d) Glass: "failed" turns salmon, closer to the orange of waiting than in other styles; Paper: waiting (rust) and failed (red) are close too. Both still differ.
6. (R2d) The growing bar on a key that is held is orange; that is older than item 3.
7. (R3c) With a scrollbar that takes room, five tabs are about 9 px short at 960×560 (calculated). Accepted by 61.4.
8. (R2c) `--font` of 60.1 was read as the CSS variable of `tokens.css`, set to Arial on the root element.

---

## 63. Follow-ups 35

### 63.1 Room on the first load, for the whole backlog (A)

**The approval screen leaves the first load.** It is 5,359 bytes of 31,179 and 14,661 of 83,923 of source, and it isn't needed to show the deck. It is asked for **first of all** once the deck is up, without the 3 s the other files wait. So it is there long before anyone can answer.

**Why this and not smaller cuts:** pairing would free 526 bytes, all comments 2,191. Both would have to be repeated soon.

**The move**

| From | To |
|---|---|
| `web/phone/approval.js` | `web/extra/approval.js` |
| `web/phone/sheets.css` (it holds only this screen) | `web/extra/approval.css` |

- `index.html` loses the link to `sheets.css`, `app.js` the import of `./approval.js`.
- `approval.js` gets, after its imports:
```js
export const ready = new Promise((settle) => {
  document.head.append(el('link', {
    rel: 'stylesheet', href: '/s/extra/approval.css', onLoad: settle, onError: settle,
  }));
});
```
**`app.js`**
```js
  // Fills a layer from a file that is loaded when it is first needed.
  const lazy = (file, mount) => (box, close) => {
    let handle;
    let last;
    let gone = false;
    import(`/s/extra/${file}.js`).then(async (module) => {
      await module.ready; // its own styles, if it has some
      if (gone) return;
      handle = mount(module, box, close);
      if (last) handle.update?.(last);
    }, () => {
      if (gone) return;
      box.append(el('div', { class: 'panel' }, el('p', { class: 'note' }, "Didn't load. Try again."),
        el('div', { class: 'actions' }, button('btn', 'Close', { onTap: close }))));
    });
```
The rest of `lazy` stays. `button` comes from `./panels.js`. The button is new: a full screen has no edge to tap beside.
```js
    approval.layer = openLayer('screen', lazy('approval', (module, box, close) => module.mountApproval(box, {
      items: ordered(id), act: net.act, close, now: net.now, buzz,
    })));
```
```js
  // Fetches those files ahead, so that no tap waits for them.
  function warm() {
    if (warmed) return;
    warmed = true;
    const ahead = (file) => import(`/s/extra/${file}.js`).catch(() => {});
    ahead('approval');
    setTimeout(() => ['sheets', 'session'].forEach(ahead), 3000);
  }
```
**What this costs:** if the file can't be loaded, a request can't be answered on the phone until it can. But then the Mac isn't reachable, and the answer couldn't be sent either. Once loaded, it stays for as long as the page is open.

**Limits**

| Limit | Ruling |
|---|---|
| First load, download: 32,768 | Stays. It is what a phone feels |
| First load, source: 83,968 | Stays, but only as a guard against a large table that packs well. After the move about 69,500, so it is no longer in the way |
| `web/extra`, each file: 8,192 and 24,576 | Stays. It is what a tap feels |
| `web/extra`, all together: 32,768 | **Raised to 40,960** (`MAX_EXTRA`). Nobody ever loads all of it at once |

**Lines for the rest of the backlog.** My estimates were too low by a factor of about 2.4, so these are larger:

| After | First load, at most | On demand, new files and growth |
|---|---|---|
| Item 4 (W2b) | **26,200** | `alerts.js` 2,800; `approval.js` 3,900; `approval.css` 1,700; `widgets.js` 5,000 as before |
| 5 | + 400 | `talk.js` 2,200, `talk.css` 700, `widgets.js` 5,900, `widgets.css` 2,300, `session.js` 2,000 |
| 6 | + 400 | 700 |
| 7 | + 200 | 300 |
| 8 | 0 | 0 |
| 9 | + 600 | 1,800 |
| 10 | + 400 | 300 |
| **Sum** | **28,200 of 32,768** | **about 29,000 of 40,960** |

These replace the lines of 45.4, 55.10 and 59.1. Those for the binary stay.

### 63.2 The alerts' code (B, E)

| # | Ruling |
|---|---|
| **B1** | **Fixed** below. While a session's own sheet is open, `waiting` and, without `approve`, any request give no alert and no line: the sheet shows it |
| **B2** | **Stays as built, and 54.2 changes:** a new request that this phone can answer always gives its signal. The sheet covers the orange strip, and only the signal says that something waits for an answer |
| **E1** Slider after a change of page | **Fixed.** It is deaf for the same 0.4 s |
| **E2** Began and ended while hidden | **Fixed:** "Done" shows in the line. How long it worked isn't known, so the 30 s don't apply. A request that began while hidden doesn't start a trip: accepted. One that this phone can answer opens by itself on return, the others are in the line |
| **E3** More than 24 sessions | Accepted |
| **E4** Tone on a hidden page | **Fixed:** the line yes, the signal no |
| **E5** Sideways | **Fixed:** the line may use its whole column |
| **E6** "Sound" also vibrates | **Fixed:** it only plays |

**`alerts.js`**
```js
    // in settle, in place of the call of signal
    if (!document.hidden) signal(ended.some((id) => statusOf(id) === 'failed') ? 'fail' : 'done');
```
```js
    // in update, in place of the part from "if (NEEDS.includes(status))" to its end
      if (NEEDS.includes(status)) {
        const fresh = !NEEDS.includes(prior);
        // What this phone can answer has the orange strip and its own signal. An
        // open sheet of the session shows the rest.
        if ((status === 'waiting' || !can('approve')) && !isOpen(id)) {
          news.set(id, status);
          loud ||= fresh;
        }
        if (fresh && !quiet) visit(id);
      } else if (status === 'failed' || (status === 'done' && choices.done.on()
        && (quiet || (was && was.since !== null && now - was.since >= LONG)))) {
        if (quiet) news.set(id, status);
        else ending.add(id);
      }
```
The last line returns `{ update, line, signal, play }`.

**`app.js`:** the switch "Sound" calls `alerts?.play('call')` instead of `signal`.

**`deck.js`:** `tools` gets `deaf: () => performance.now() < deaf`. **`widgets.js`:** `mountSlider` takes it, and `pointerdown` begins `if (drag || e.button !== 0 || !on || deaf()) return;`. The two widgets that open sheets stay as they are (59.8).

**`app.css`,** in the block for sideways: `.strip-side { max-width: 100%; }`.

**54.2 now reads,** last two points: "**No alert** for a session whose own sheet is open, except for a new request that this phone can answer." And under "Situations", hidden page: "… what ended meanwhile is in the line, however long it took …".

**D, all four readings:** accepted.

### 63.3 Notes of X0 (F)

| # | Ruling |
|---|---|
| 1 | Confirmed, both lines |
| 2, 3, 6 | Accepted |
| 4 | Yes, X4: `ref` returns the agent, `symbolOf` returns `adjust` |
| 5 | **X4 adds the test data** and owns these two files for it: `internal/model/testdata/events/state.json` gets `usage` (Claude 5 h 42 %, week 18 %; Codex 5 h 7 %, week 63 %), and `config/full.json` a new page "Usage" after "Widgets" with `widget.usage` for Claude in all four sizes and one 1×1 for Codex. The mock's flag `-usage` decides what is shown |

### 63.4 Notes of section 62

| # | Ruling |
|---|---|
| 1. Paper at 100 % | Accepted. "Unavailable" is written on the other one, and its text is pale |
| 2. No filled area on a view-only phone | Accepted. Pale text on the filled area would fall below 4.5:1 |
| 3. Contrast, muted | Accepted. "Muted" and the crossed speaker say it |
| 4. Marks at 0 and 100 % | Accepted |
| 5. Colours close in Glass and Paper | Accepted. Each always stands with its word |
| 6. Orange bar while holding | Accepted since the first design: it means that the key waits for you to finish |
| 7, 8 | Accepted |
| Short swipe that doesn't turn the page | The browser's own paging, also from ordinary keys. Row for the hand check: "Swipe quickly and shortly: does the page turn?" |

### 63.5 Task W2b: finish item 4

**Owns:** `web/phone/{app,deck}.js`, `web/phone/app.css`, `web/phone/index.html`, the two moved files, `web/extra/{alerts,widgets,approval}.js`, `web/extra/approval.css`, `web/web_test.go`, `Makefile` (`MAX_EXTRA`).
**Beside:** X2, X3. **X5** starts after it.

**Lines:** as in 63.1; binary + 1 step on item 3's 9,732,434 → 9,748,818.

**Order**
1. The move of the approval screen. Its own commit, with checks 1 to 3.
2. The fixes of 63.2.
3. All checks that are left.

**Checks,** Chrome with touch emulation

| # | What |
|---|---|
| 1 | Every kind of request looks and works as before: tap, hold, long body, diff, question with one and several choices, plan, "Always", two waiting, answered elsewhere, time over. Upright, sideways; Matte and Glass. Screenshots before and after the move are the same |
| 2 | A request that already waits when the page opens: the screen comes with its styles from the first moment, never without. Also with the network slowed to 200 ms per request |
| 3 | `approval.js` blocked: "Didn't load. Try again." with "Close"; after unblocking, the next tap shows the request. The file is asked for before `sheets.js` |
| 4 | All of "Alerts" and "Switching" in 54.8 with the brief of 59.8, which W2 didn't reach |
| 5 | B1, with the sheet of "Deploy script" open at second 40: no signal, no line. A request for a session whose sheet is open: signal, and the strip is orange after closing |
| 6 | E1: after a trip, a drag begun within 0.4 s on a slider changes nothing; one begun later does. The slider's page is intact after going and coming back |
| 7 | E2: hidden from second 26 to 34: "Done: Namespace …" is in the line, without a signal |
| 8 | E4: hidden 0.5 s after an end: no tone, no vibration; the line is there on return |
| 9 | E5: at 740×360 a long line uses its column and doesn't touch the page marks |
| 10 | E6: switching on "Sound": tones, no vibration |
| 11 | Rules 51, 52, 68 to 70; `make lint-web size-web`; `go test -race ./web/...`; the end-to-end tests unchanged |

**As in 61.5:** what misses a measure goes into the report. Stop only if the given code can't work, a check needs another file, or a call is blocked.

**Acceptance by the coordinator,** beyond 54.8: the approval screen in Matte and Paper, upright and sideways, after the move. It is the most important screen and the only one that this item touches without meaning to.

### 63.6 What changes for later items

- **X5:** needs W2b. The first load line is what W2b ends with + 400.
- **X4:** has the two files of 63.3 in addition.
- **The usage page** in the mock is the sixth tab in the editor. X6 checks that the row scrolls with it.
- **Every later section** counts code for wiring in `app.js` and `deck.js` in full, and names a file on demand for everything that isn't needed to draw the first page.

### 63.7 What was checked

- **Measured by me,** without writing files: the size of every file of the first load; what the approval screen, pairing and comments take.
- **Read:** all phone files as committed, `alerts.js`, the approval screen and its styles, who names the two moved files (only `index.html` and `app.js`), how files are cached, the test of rule 51, section 62, and the free places in the test data.
- **Not run:** the new code. That the approval screen looks the same after the move is what check 1 is for.
- **Estimates:** the first load after W2b (about 25,950), and all lines for items 5 to 10.

---

## 64. Follow-ups 36

### 64.1 X3 (adapters)

| # | Ruling |
|---|---|
| 1 | **Change, in `internal/talk`** (64.3): a `prompt`, `answer` or `error` without text isn't kept. The adapters stay |
| 2 | Accepted. Refusing a whole hook for one unreadable text was worse. For a permission request nothing changes: its input is checked as before |
| 3, 4 | Accepted, better than my wording |
| 5, 6 | Accepted |
| 7 | Accepted. A subagent's file holds the same account's limits |
| 8, 9 | Accepted |

### 64.2 X2 (`internal/usage`, `internal/talk`)

| # | Ruling |
|---|---|
| **1** | **Change** (64.3). Use only rises until a reset, so an old first reading can be recognised |
| 2, 3 | Accepted |
| 4, 5, 6, 7 | Accepted |
| 8 | Accepted, right about sleep |
| **9** | **`Clear("claude")` is called after "Turn off" of the status line has worked,** by the route `POST /admin/usage/uninstall`. Not when it was refused. That the sessions are remembered is right |
| 10, 11, 12 | Accepted |
| 13 | Accepted. The entry says "Cut here" |
| 14 | Accepted, good |
| 15 | Confirmed, all four points |

### 64.3 Task X2b

**Owns:** `internal/usage/*`, `internal/talk/*`. **Beside:** W2b, X4.

- **`usage`:** the first reading of a session is taken only if one of these is true; else it is only remembered.
  - No window of Claude is known.
  - A window of the reading is not known yet, or its reset is later than the known one by more than 60 s.
  - For the same reset (60 s apart at most), its number is higher than the known one.
- **`talk`:** an entry of the kinds `prompt`, `answer` and `error` whose text is empty or only blanks is dropped before it is counted. `tool` and `stop` stay.

**Checks:** after a restart, an idle session with 10 % doesn't replace 42 % of an active one; after a reset, a first reading with 1 % does; the second reading of a session counts as before. Empty prompt: no entry, `n` doesn't jump.

**X4** needs one more line for 9 in its own files. If X4 is finished, X2b does it in `internal/httpd` and says so.

---

## 65. Follow-ups to an agent

Item 6 of 45.2. Nothing here is built yet. Everything is off or empty at first.

### 65.1 Decisions in short

| Decision | Why |
|---|---|
| **Deny with a stored reason,** for Claude and Codex | Documented for both: the text tells the agent why. Needs no new hook |
| **Stored prompts wake a Claude session that has finished.** By a second `Stop` hook that waits in the background | The documentation says that such a hook "wakes an idle session immediately". It needs no extra software in Claude |
| **A hold sends it** | The session starts working at once, perhaps without asking, depending on its mode |
| **The phone sends IDs, never a text** | Rule 10 |
| **A gap is closed on the way:** today a phone could send a free text of 500 characters when denying. That field goes | Nothing used it but "The user skipped this question", which the Mac now says itself |
| **No plugin ("mod") inside Claude** | It would give a real user turn, but runs unprotected with all rights inside Claude and may be blocked on a company Mac |
| **Not for Codex** | Its background hooks can't wake a session. `codex queue` depends on its experimental service |
| **"Send a prompt" stays one row.** Where a session waits for it, holding sends; elsewhere it copies, as today | One place, no second concept |

**Needs Claude Code 2.1.333 or newer.** An older one might not know this kind of hook and would then wait for it at the end of each turn. In 2.1.333 endless waking was fixed too.

### 65.2 What Claude does with it

| Fact | Source |
|---|---|
| `"asyncRewake": true`: runs in the background, wakes Claude on exit code 2. Its error output is shown to Claude as a system reminder | Documentation, read today |
| "An `asyncRewake` hook that exits with code 2 wakes an idle session immediately" | Same |
| `timeout` is enforced on it, 600 s if not set. No maximum is given | Same |
| `claude -p` ends such hooks when it ends | Same |
| Texts should state facts. One that reads like a system command can be shown to the user instead of being followed | Same |
| After 8 wakes in a row that end quickly, waking stops | Changelog 2.1.333 |
| `message` of a denial "tells Claude why the permission was denied" | Documentation, read today |
| **A script of others says a hook on `Stop` doesn't wake an idle session.** It ended at once at each `Stop` and so had nothing left waiting. Ours waits | One source. **Step 1 of the hand check settles it** |

### 65.3 Contracts

```go
// model
const ConfigVersion = 7
Config.Reasons List[Reason] `json:"reasons"` // at most 12
type Reason struct {
	ID   string `json:"id"`
	Text string `json:"text"` // 1 to 200 characters, one line
}
Approvals.Reasons List[Reason] `json:"reasons,omitempty"` // only in the event of phones with `approve`
Session.CanFollow bool `json:"canFollow,omitempty"`       // it waits for a stored prompt

Decision.Message  string `json:"-"`                  // set on the Mac only
Decision.ReasonID string `json:"reasonId,omitempty"` // deny only, not with interrupt

ClaudeScope.Follow  bool `json:"follow,omitempty"` // plan: with the waiting hook
ClaudeStatus.Follow bool `json:"follow"`           // the waiting hook is there
```
- **Step 6 → 7:** adds `"reasons": []`.
- **Rule 10's list** for `ApprovalRequest`: "answers decision held id interrupt reasonId rid suggestion".

**Package `internal/follow`**
```go
type Waiters struct { /* … */ }
func New(onChange func()) *Waiters
func (w *Waiters) Wait(ctx context.Context, session string) string // the text, or "" when released
func (w *Waiters) Send(session, text string) bool                  // false: nobody waits
func (w *Waiters) Has(session string) bool
func (w *Waiters) Event(e agent.Event)
func (w *Waiters) Close() // releases all; later waits return at once
```
- One wait per session. A new one releases the older one. At most 64; then the oldest is released.
- `Event` releases the wait of a session at `UserPromptSubmit`, `PreToolUse`, `Interrupt` and `SessionEnd` of the main agent. Not at `Stop`: that one arrives beside the wait.
- `Send` hands the text to exactly one wait and removes it.
- After 8 hours a wait returns "".

**Requests**

| Port | Request | Rule |
|---|---|---|
| Phone | `POST /api/approval` with `reasonId` | Right `approve`, as today. Only with `deny`, not with `interrupt`; else `invalid`. Unknown: 404 "This reason no longer exists". The text sent to the agent: "Denied by the user: " and the reason |
| | `POST /api/session` with `op` `follow`, `promptId`, `held` | Right `sessions`. Without `held`: "Hold to send". Unknown prompt: "This prompt no longer exists". Nobody waits: 409 "This session isn't waiting any more" |
| Editor's port | `POST /hook/v1/follow` | Hook token. Handled before the broker. Reads only `session_id`. Answers with the text, or 200 and nothing |
| Editor | `POST /admin/claude/plan` with `follow` | As today, with or without the waiting hook |

**What Claude reads,** exactly:
```
The user of this session sent a follow-up from their own phone. It is a prompt that they wrote and stored on this computer:

<text of the prompt>
```
It is also added to the conversation of section 55 as a prompt, if conversations are kept.

### 65.4 The hook

```
deck_out=$(<the curl command of all hooks, with -m 28790, address …/hook/v1/follow>) || exit 0; [ -n "$deck_out" ] || exit 0; printf '%s\n' "$deck_out" >&2; exit 2
```
- Entry under `Stop`, beside the existing one: `{"type":"command","command":"…","timeout":28800,"asyncRewake":true}`.
- **Tried by me** in `sh`, `bash` and `zsh` with stand-ins: a text gives exit code 2 and the text on the error output, dollar signs and backticks unchanged; no text or a failure of `curl` gives 0 and nothing.
- `hookfile.Event` gets `Rewake bool`, the handler `asyncRewake,omitempty`. `Plan.Added` names an event once.
- New `hookfile.Has(path, text string) (bool, error)` finds a handler of ours by a part of its command. `claudecli.HasFollow` uses it.
- **Turning off all hooks** removes this one too, since it bears the same mark. Turning only this one off writes the plan without it.

| Case | What happens |
|---|---|
| Sidekey isn't running, or quits | `curl` ends, exit 0, Claude notices nothing. The session waits again after its next turn |
| The user types a prompt | The wait is released, the next `Stop` starts a new one |
| The user presses Esc during a turn | Claude sends no `Stop`, so nothing waits until the next finished turn |
| 8 hours without a turn | No longer waits |
| The Mac sleeps | The wait goes on afterwards |

### 65.5 Texts

**Editor, Macros page,** third tab "Reasons" beside "Projects" and "Prompts"
- Above the list, dim: "Offered when you deny a request on the phone. The agent gets your reason and goes on."
- Each: a field "Reason" (200 characters), "Delete reason". Below: "New reason".
- Empty list: button "Add examples" adds these three: "Explain first what this does and why.", "Find a way that changes fewer files.", "Don't install anything new."
- With 12, "New reason" is off.

**Editor, Claude page,** new part "Follow-ups" after "Usage limits"

| State | Text and buttons |
|---|---|
| Always | "Send a stored prompt from the phone to a Claude session that has finished. Claude then works on it with the permissions that session has, perhaps without asking." |
| Hooks are off | "Turn Claude on above first." |
| Version older or unknown | "Needs Claude Code 2.1.333 or newer." |
| Off | "Show what will be added", then the plan as for the hooks, "Turn on" |
| Just turned on | "Added. A backup is at …. Restart open Claude sessions." |
| On | "On. A session that has finished waits up to 8 hours for a prompt." Button "Turn off" |

**Phone, approval screen,** for tools and plans, only if there are reasons: button "Deny with a reason" (for a plan "Keep planning, with a reason") above "Answer at computer". A tap shows the reasons in its place, each a button, and "Back". A tap on one denies. Result: "Denied with your reason".

**Phone, session sheet,** under "Send a prompt"

| Session | Note above the prompts | Row |
|---|---|---|
| Waits | "Hold a prompt to send it. Claude starts at once." | Hold; a tap shows "Hold to send" for 1.2 s; then "Sent" |
| Doesn't | "Copies the prompt. Paste it in the session." (as today) | Tap: "Copied" |

**Phone, key "Send prompt":** in the list of sessions, a waiting one is a hold row and sends; the others copy. Note above, only if one waits: "Hold to send. The others get it on the clipboard."

### 65.6 Code on the phone

**`approval.js`:** `mountApproval` gets `reasons`. The constant `why` goes, and with it `message`.
```js
    // The reasons take the place of the other choices until one is tapped.
    function offer() {
      ap.toggleAttribute('data-guard', true);
      guard = setTimeout(() => ap.removeAttribute('data-guard'), 400);
      extra.replaceChildren(
        ...reasons.map(({ id, text }) => button({}, {
          onTap: () => send('Denied with your reason', 'deny', { reasonId: id }),
        }, text)),
        button({}, { onTap: () => { extra.replaceChildren(...usual); sync(); } }, 'Back'));
      sync();
    }
    const usual = [
      ...(item.truncated ? [] : item.always.map(always)),
      reasons.length > 0 && !question && button({ class: 'ap-why' }, { onTap: offer },
        item.kind === 'plan' ? 'Keep planning, with a reason' : 'Deny with a reason'),
      button({ class: 'ap-desk' }, { onTap: () => send('Sent to the computer', 'release') }, 'Answer at computer'),
    ].filter(Boolean);
    const extra = el('div', { class: 'ap-extra' }, usual);
```
- `guard` becomes a `let` declared with `keep` and `swap`.
- The guard keeps a double tap on "Deny with a reason" from choosing the first reason.
- `app.js` passes `reasons: data.approvals.reasons ?? []`.

**`session.js`:** two lists in place of one, `copies` (as today) and `sends` (hold rows, `op: 'follow'`, `held: true`). `render` shows the one that fits `current.canFollow`, if the row is open.

**`sheets.js`:** in `mountChooser`, a session with `canFollow` gets `holdButton` and calls `follow(session)`; `app.js` passes `follow` beside `send`.

### 65.7 Safety

| Risk | Answer |
|---|---|
| A phone makes an agent do something of its own choosing | It can only name a prompt or reason stored on the Mac. Rule 79 |
| An accident | Hold, on the phone and checked on the Mac. Reasons only deny, so a tap is enough |
| Claude works without asking | Said before switching on. It is the mode that the user chose for that session. "Stop" on the phone still works |
| A lost phone | It could wake sessions with stored prompts, if it has `sessions`. That right already starts sessions with stored prompts |
| An endless loop | Nothing is sent by itself. Each follow-up is one hold |
| Another program sends a text | It would need the token file. With it, it could already answer requests |
| Claude takes the text for an attack | It states a fact and names the user. If Claude shows it instead of acting, the hand check finds out |
| Reasons seen by others | They come only to phones with `approve`, with the requests |
| Texts in the log | None. Only event, session and the kind of request |

### 65.8 Rules

Rules 1–78 are unchanged but for rule 10's list.

| Rule | Statement | Test |
|---|---|---|
| **79** | No text that a phone sends reaches an agent. Reasons and prompts are looked up on the Mac; answers to questions must be among those offered | `TestRule79`, `internal/httpd`: every field of every request filled with a marked text; it is in no reply to a hook |
| **80** | A follow-up is sent only by a hold, with `sessions`, to a session that waits, once, and as stored | `TestRule80`, `internal/httpd` and `internal/follow` |
| **81** | The wait never holds up Claude or the end of Sidekey | `TestRule81`: `internal/claudecli` runs the command in three shells without a receiver, with an empty and with a full answer; `internal/follow` checks each release; `cmd/deck` quits with ten waits within the usual time |
| **82** | The waiting hook is written only after it was shown, and only for a version that knows it. Turning it off gives back the file as it was with the hooks alone | `TestRule82`, `internal/httpd` |
| **83** | Neither reasons nor prompts are in the log or in the stream of a phone without the right | `TestRule83`, `cmd/deck` |

**Rule 48's recording:** the cases "deny with a message" and "deny and stop with a message" send a field that no longer exists, and "deny with a long message" can't occur. The first becomes "deny with a reason", the other two go. **All other lines stay byte for byte the same.**

### 65.9 Sizes

| | Line |
|---|---|
| Binary | + 4 steps, as in 45.4 |
| First load, download | + 100 on what item 5 ends with (63.1 allows 400) |
| `approval.js` | 4,300 (63.1: 3,900) |
| `session.js`, `sheets.js` | + 250 and + 150 |

### 65.10 Tasks

| Task | Owns | Needs | May run beside |
|---|---|---|---|
| **Y1** Waiting | `internal/follow/*`, `internal/hookfile/hookfile.go`, `internal/claudecli/install.go`, their tests | nothing | Everything of section 55 |
| **Y0** Contracts | `internal/model/*`, `internal/store/*`, `test/e2e/sizes_test.go` (the version) | Item 5 accepted | Y1 |
| **Y2** Agents | `internal/agent/*`, `internal/claude/*`, `internal/codex/*` | Y0 | Y1, Y4, Y5 |
| **Y3** Servers, program, mock | `internal/httpd/*`, `internal/actions/*`, `cmd/deck/*`, `cmd/mockdeck/*` | Y1, Y2 | Y4, Y5 |
| **Y4** Phone | `web/extra/{approval,session,sheets}.js`, `web/phone/app.js`, `web/web_test.go` | Y0; Y3's mock for its checks | Y5 |
| **Y5** Editor | `web/admin/{macros,claude}.js` and their styles | Y0; Y3's mock for its checks | Y4 |
| **Y6** End-to-end | `test/e2e/*` | Y3 | Y4, Y5 |

**Details**
- **Y2:** a denied question says "The user skipped this question" from the Mac. `Decision.Message` stays inside the program.
- **Y3:** `publishSessions` sets `CanFollow`: someone waits and the status is `done`, `idle` or `failed`. Changed reasons publish the approvals again. Mock: `-follow on|off` (default `on`: every finished Claude session waits), `-reasons 0|3|12`.

**Checks**
- **Y0:** version 6 becomes 7; a reason with a line break, empty, 201 characters, a 13th.
- **Y1:** rule 81's parts; two waits of one session; 65 waits; sent exactly once with ten senders at the same time; `-race`. The hooks written without `Follow` are byte for byte those of today.
- **Y3:** rules 79, 80, 82, 83; a reason with `allow` and with `interrupt`; the version 2.1.332, 2.1.333, unknown.
- **Y4,** Chrome at 360×740 and 740×360: reasons with 0, 3 and 12, one of 200 characters; double tap; Back; tool, plan, question, Codex; a truncated request (denying with a reason is possible); two requests one after another; the session's list changing while open; hold, early release, error; the key "Send prompt" with both kinds of session; without `sessions` no list, without `approve` no reasons.
- **Y5,** Chrome at 960 and 1400: the tab with every state; all states of "Follow-ups"; undo.
- **Y6:** `TestReason` (a stand-in hook gets "Denied by the user: …"), `TestFollow` (the real command of the settings file in a temporary folder, run by `sh`: exit code 2 and the exact text; a second phone gets "isn't waiting any more").

**As in 61.5:** misses go into the report; stop only if the given code can't work, a check needs another file, or a call is blocked. **No agent starts a real Claude or Codex.**

**Acceptance by the coordinator:** `make check && make e2e && make app`, sizes, rules 79 to 83, the changed lines of the recording, screenshots of the approval screen with three and twelve reasons (upright, sideways, Matte, Paper), the session's list in both states, both parts of the editor.

### 65.11 Hand check by the user

| # | Do this | You should see |
|---|---|---|
| **1** | Editor, Claude, "Follow-ups": turn on. Start a **new** Claude session in a test folder, ask something short, wait until "Done". On the phone: the session, "Send a prompt", hold one | **Claude starts by itself and works on the prompt. If nothing happens, or it only shows the text, note which**, and what the terminal prints |
| 2 | While the session has finished, look at the terminal | Nothing unusual, no running mark. **Note anything you see** |
| 3 | Type a prompt yourself while it waits | Works as ever; afterwards it waits again |
| 4 | Press Esc while Claude works on a follow-up | It stops. **Note whether a further follow-up still wakes it** |
| 5 | Two follow-ups one after the other | Both are done |
| 6 | Quit Sidekey while a session waits | Claude notices nothing |
| 7 | Editor, Macros, "Reasons": "Add examples". Let Claude ask for a command, "Deny with a reason" | Claude takes the reason up and goes on |
| 8 | The same with Codex, if you use it | The same |
| 9 | "Turn off" | The hook is gone, the others are still there |

**If step 1 fails,** turn it off. Reasons and copying aren't affected. The part can then be left out without loss.

### 65.12 Left out, and why

| Left out | Reason |
|---|---|
| Typing or speaking a text on the phone | Decision 40.4 #2. It would let a phone run anything |
| A prompt for a session that is still working | It would mix into the running work. The phone shows it only for finished ones |
| Approving with a remark | No such answer for tools |
| Mods, channels, the socket between sessions | Unprotected plugin, a start option each time, an undocumented form |
| `claude -p --resume` | Two programs would write one conversation |
| Codex follow-ups | See 65.1. Possible later with `codex queue` |
| A new session that hasn't had a turn | No `Stop` yet. The same kind of hook at the start was reported to block the start |
| Waiting longer than 8 hours | No maximum is documented. A working day is enough |

### 65.13 What was checked

- **Documentation of Claude Code, read today:** the fields of this hook, its time limit, waking an idle session, the end of `-p`, the advice on wording, the size limits, the answers of `Stop`, the denial's `message`. The changelog: the hook appears in 2.1.287 and 2.1.333.
- **From the research notes, not read again:** what Codex's background hooks can't do.
- **In our code:** what a phone may send with a denial today (the gap above), that answers to questions are matched against those offered, how prompts are copied, that requests come only to phones with `approve`, that the server sets no limit on long answers, and the three cases of the recording.
- **Tried by me:** the hook's shell form, with stand-ins.
- **Not checked:** that waking works in practice for a hook on `Stop` that waits for hours; what the terminal shows; what Esc does to it; whether Claude acts on the text; whether it works in VS Code; since which version the hook exists. A copy of Claude inside an editor can be older than the one we ask for its version.

---

## 66. Follow-ups 37

### 66.1 The binary (A)

**Items 4 and 5 get one line together,** because parts of item 5 land before item 4 is accepted. A line for item 4 alone no longer says anything.

| | Bytes |
|---|---|
| Item 3 ended at | 9,732,434 |
| Now, after X4 | 9,864,850 |
| **Line for items 4 and 5 together** (11 steps) | **9,912,658** |
| Items 6 to 10, 26 steps | 10,338,642 at most |
| Then left to the limit | 147,118 |

- **Two steps more than planned.** The rest of item 5 is mainly embedded web files, which count as they are. X5 and X6 have 47,808 bytes.
- **Where the bytes went:** about 1,550 lines of new Go code in two dozen files, above all `usage`, `talk`, `follow` and the two adapters' texts, and 9,500 bytes of web files. A few hundred lines of small packages, not one large thing. No size task.
- **A reserve, not used now:** the embedded web files are 325,700 bytes as they are and are packed only when the program starts. Packing them before the build would save about 200,000 bytes, but it would be a build step. That stays the last resort.

### 66.2 Closing the gap in denials (B): task Y2a, now

**It needn't wait for Y0.** It only takes something away; nothing is stored, so the configuration version isn't touched.

**How serious it is:** the text can come only from a paired phone with `approve`, only as the reason of a denial, and the page never offered it. But it breaks rule 10's intent.

**Changes**

| Where | What |
|---|---|
| `internal/model/requests.go` | `Decision.Message` gets `json:"-"` and the comment "set on the Mac only". A request with `message` is then refused as unknown: 400, "The request isn't valid" |
| `internal/claude/approval.go` | `replies`: without a text, a denied question says "The user skipped this question" |
| `web/extra/approval.js` | The constant `why` and its two uses go |
| `internal/httpd/rules_test.go` | Rule 10: `ApprovalRequest` has "answers decision held id interrupt rid suggestion" |
| `internal/httpd` | **Rule 79 gets its test now:** every text field of every request filled with a marked text; it is in no reply to a hook. `answers` must be refused with it |

**The recording of rule 48.** It is written anew with its own switch (`-record-boundary`). Allowed differences, and no others:

| File | Difference |
|---|---|
| The 8 files `permission-*.txt` | The blocks "deny with a message", "deny with a long message" and "deny and stop with a message" go |
| The same 8 | One new block in the place of the first: "a denial with a text of its own". The phone sends it, is told 400, the request is still held |
| `permission-question.txt` only | In the blocks "deny", "deny and stop", "answers that are refused" and "stopped from the session's tile": in the hook's answer, "Denied from phone" becomes "The user skipped this question" |

- All other files, `extra-questions.txt` and `extra-sessions.txt` too, stay byte for byte. No other block names one of the three, so no reference changes.
- **Proof in the report:** `git diff --stat` with exactly 8 files, and the whole difference of `permission-question.txt` and of one other file.
- `maxBoundaryMessage` in the test goes. The limit of 500 in the broker stays for the Mac's own texts.

**Owns:** the files above, `internal/claude/*_test.go`, `internal/httpd/{boundary,rules}_test.go`, `internal/httpd/testdata/boundary/*`.
**Beside:** W2b, X5, X6, X7, Y1b. **W2b must be told now:** it owned `approval.js` for the move, which is done. It doesn't change the file any more.

**Checks:** `make check`; in Chrome against the mock: skip a question, stop at a question, deny, keep planning. The tests of the broker with a text stay: inside the program it still exists.

**What stays for later:** Y0 `Reasons` and `ReasonID`; Y2 nothing more in `internal/agent` and `internal/claude` than what they need for it; Y3 looking up the reason, the new block "deny with a reason", and the new requests in `TestRule79`. The paragraph on the recording in 65.8 is replaced by this one.

**For the user's copies:** the next one, with item 4, closes the gap. The older ones in `bin` should then no longer be used. No extra build is needed.

### 66.3 Y1 (C)

| # | Ruling |
|---|---|
| **1** | **Change.** The command becomes `deck_out=$(…) || exit 0; [ -n "$deck_out" ] || exit 0; printf '%s\n' "$deck_out" >&2; exit 2`. I tried it in `sh`, `bash` and `zsh`: a cut answer (`curl` ends with 18) gives 0 and nothing, a whole one 2 and the text. The program's answer must have a length, so that `curl` notices a cut; Y3 sets it |
| 2 | Accepted. The session then doesn't start working, which the phone shows |
| 3 | Accepted |
| **4** | **Change:** `Send` with an empty or blank text returns false and leaves the wait. The rest accepted. The version is checked in Y3 |
| 5 | Accepted, good |

### 66.4 X2b (D)

| # | Ruling |
|---|---|
| 1, 2, 4, 5 | Accepted |
| **3** | **Change.** A first reading is taken only if at least one window qualifies, as now, **and none speaks against it.** One speaks against it if its reset is more than 60 s before the known one, or if, with the same reset, its number is lower. So the idle session of the example is only remembered. A window that the reading lacks doesn't count against it. No merging: a reading is one moment |

### 66.5 X4 (E)

| # | Ruling |
|---|---|
| 1, 2, 3, 5, 7, 8, 10, 11, 12 | Accepted |
| 4 | Accepted. In 55.5 the period goes |
| 6 | Accepted. The editor shows "You have no status line now" only while it is off |
| **9** | **Change,** one line: `cloneState` also copies `Usage`. It is harmless today only by luck |

### 66.6 Task Y1b: three small corrections

**Owns:** `internal/claudecli/install.go`, `internal/follow/*`, `internal/usage/*`, `internal/hub/*`, and their tests.
**Beside:** everything that runs now, and Y2a.

**Content:** C1 and C4 of 66.3, D3 of 66.4, E9 of 66.5.

**Checks**
- The new command word for word; rule 81 with a cut answer, in three shells; no text; an answer of only blanks.
- A blank text doesn't end a wait.
- **First reading:** the example of D3; a lower week with a new 5 h window (not taken); the same week with a new 5 h window (taken); an earlier reset; a lacking window; after a restart with nothing known.
- Changing the copy that `Hub.State()` returns doesn't change the hub's.

### 66.7 Order from here

1. Now: Y2a and Y1b, beside W2b, X6 and X7.
2. X5 after W2b, as planned.
3. Acceptance of item 4, then of item 5, each against the common line of 66.1.
4. Then Y0, and the rest of 65.10. **Y3** builds on Y1b, **Y4** on the `approval.js` of Y2a.

As in 61.5: misses go into the report. Stop only if the given code can't work, a check needs another file, or a call is blocked.

### 66.8 What was checked

- **Read:** the recording's cases, how it is written, and that no block refers to one that goes; which blocks hold today's text for denied questions; the waiting package and its command; the rule for a first reading; the hub's copy; what changed in the code since item 3.
- **Tried by me,** with stand-ins and no files: the corrected command in three shells with a cut, a whole, a failed and an empty answer.
- **Counted:** lines of Go since item 3, and the web files' sizes.
- **Not measured:** which package takes how many bytes in the binary; what packing the web files would save (an estimate from their packed sizes).
- **Not run:** any test, and none of the changes.

---

## 67. Follow-ups 38

### 67.1 Rulings

| # | Ruling |
|---|---|
| **A1** | **Confirmed,** all three tests |
| A2 to A5 | Accepted |
| **B1. Unknown widget** | **Change** (67.2). It shows "Reload this page", and a tap does it. An old page meets a newer layout only after an update, and then reloading is the cure |
| **B2. Blank screen while loading** | **Change:** after 0.4 s "Loading" and "Close" |
| B3 | Accepted. Nothing is lost, only a sentence |
| B4 | Row for the hand check of item 4: "On an iPhone: Wi-Fi off, reload, Wi-Fi on, tap a request. If it says 'Didn't load', does a second tap help?" |
| B5 | Accepted. 12 pixels by one level can't be seen |
| **B6** | **Change,** all three (67.2) |
| B7, B8, B9 | Accepted, noted |
| **C1** | **Change:** one neutral text on the server, "This is out of date. Show it again.", and after any refusal the editor takes the plan away, so that the button to show it is back |
| C2 | Accepted. Each part explains its own missing button |
| C3 to C9 | Accepted |
| **C10** | **Change:** the label is set with the agent, "Claude limits" or "Codex limits" |
| C11, D1 to D3 | Accepted |
| E1, E2, E3 | Accepted. E3 mends itself with the next answer |
| **E4** | The comment changes: "a copy; the sessions' Repo and Test are shared and never changed" |
| **E5** | Y3: a stored prompt of only blanks is refused with "Enter the prompt". It stays storable, or an existing configuration might not open any more |
| E6 | Right |

### 67.2 Task X8: small corrections

**Owns:** `web/extra/widgets.js`, `web/phone/{app.js,app.css}`, `web/admin/{claude,codex,layout}.js`, `internal/httpd/admin.go`, `internal/hub/hub.go`, and tests that name the changed text.
**Needs:** X5. **Before** the acceptance of item 5.

**`widgets.js`**
```js
// A kind this page doesn't know: the page is older than the program.
const newer = () => ({ lines: [line('p', 'Reload this page')], tap: () => location.reload() });
```
`WIDGETS[name](…)` becomes `(WIDGETS[name] ?? newer)(…)`. In `mountLive`, only `slider.volume` is a slider; any other kind is a widget.

**`app.js`,** in `lazy`: before the import
```js
    const slow = el('div', { class: 'panel' }, el('p', { class: 'note' }, 'Loading'),
      el('div', { class: 'actions' }, button('btn', 'Close', { onTap: close })));
    const wait = setTimeout(() => box.append(slow), 400);
```
Both outcomes of the import and `destroy` first do `clearTimeout(wait); slow.remove();`, the good one after `module.ready`.

**`app.css`**
```css
.strip svg { flex: none; }
.strip-side { flex: none; }
.panel .note:has(+ .row) { padding-bottom: var(--s3); }
```
The profile's name now gives way, not the line at the right; that one still ends at 60 %.

**Checks:** a made-up kind `widget.x` in a layout: the other keys work, a tap reloads. A sheet and a request with 1.7 s of loading: "Loading" and "Close", then the content, no flicker when it is fast. The strip at 360 px with a profile name of 40 characters and the three counts, in alert mode, and sideways. The profile sheet. In the editor, a plan refused in all three places. `make check`.

---

## 68. The script key

Item 7 of 45.2. Nothing here is built yet.

### 68.1 Decisions in short

| Decision | Why |
|---|---|
| **A widget of a new kind,** `widget.script`: a command written in the editor, whose output is the key's content | This is what most plugins do: ask something, show it, do something on a tap. No SDK, no package, no other people's code |
| **What it prints is what it shows.** Two optional marks set a bar and a colour | Anyone who can write a line for the terminal can make a key. Nothing to learn |
| **Runs on a tap, or by itself** every 30 s to every hour | |
| **Same right as macros,** also for seeing the output | It is a command of the user's, like a macro's |
| **Its own event in the stream,** not `state.widgets` as in 45.3 | Only phones with `macros` get it, and a new value doesn't send all sessions again |
| Colours: only `ok` and `bad`; no `warn` as in 45.3 | The deck has no third colour, and orange is taken |
| 30 s at most, always | What takes longer is a macro |
| Three examples in the editor | Battery, free disk space, commits today. So the Mac's battery, left out in 51.6, comes without new system code |

**Against a macro**

| | Macro | Script key |
|---|---|---|
| Purpose | Do something in several steps | Show something, and one thing on a tap |
| Output | On a sheet, after a failure | On the key |
| Time | Up to 10 minutes and more, or in the background | 30 s |
| By itself | Never | If wanted |
| How a command is run and ended | **The same code** | |

### 68.2 What a script prints

| Printed | Shown |
|---|---|
| First line | Large, if at most 5 characters ("42%"); else as main line, up to two rows |
| Lines 2 to 6 | Below, small |
| `@value 42` | A bar, 0 to 100. A fraction is rounded, beyond is cut off |
| `@state ok` or `@state bad` | Colour of the main line and the lamp |

- Marks stand on a line of their own, anywhere; the last one counts. A line that looks almost like a mark is text.
- Empty lines are left out. Colour codes are removed, as for macros. Each line at most 80 characters. Hidden characters are written out.
- Only the standard output counts. The error output is seen in the editor's test.
- **Exit code other than 0, or 30 s over:** the last good content stays, pale, with "Exit code 1" or "Timed out" as last line and a red lamp.
- Nothing printed and code 0: "Done".

**Environment:** as for a macro's command (`zsh`, the user's PATH, `NO_COLOR`), the project in `DECK_PROJECT_PATH` and `DECK_PROJECT_NAME`, and `DECK_PRESSED=1` when a tap started it. So one script can show something and act on a tap.

**The three examples** (I ran them here)
```sh
p=$(pmset -g batt | grep -Eo "[0-9]+%" | head -1 | tr -d %)
[ -n "$p" ] || { echo "No battery"; exit; }
echo "$p%"
pmset -g batt | grep -q "AC Power" && echo "Charging" || echo "On battery"
echo "@value $p"
[ "$p" -gt 15 ] || echo "@state bad"
```
```sh
df -H /System/Volumes/Data | awk 'NR == 2 { print $4 "B"; print "free"; sub("%", "", $5); print "@value " $5; if ($5 > 90) print "@state bad" }'
```
```sh
n=$(git log --since=midnight --oneline | wc -l | tr -d " ")
echo "$n"
echo "commits today"
```
They run every 5 minutes, every hour, and every 5 minutes. The third needs a project.

### 68.3 Contracts

```go
// model
const ConfigVersion = 8 // the step from 7 changes nothing; older programs refuse the file
const ActWidgetScript = "widget.script" // needs `macros`
const EvWidgets = "widgets"
Action.Script string `json:"script,omitempty"` // required, at most 10,000 characters
Action.Every  int    `json:"every,omitempty"`  // seconds: 0 (only on a tap), 30, 60, 300, 900, 3600
// Action.Project: optional, the folder; else the home folder. Key.Hold counts.

type Widgets struct { // the event "widgets"
	Rev   int                   `json:"rev"`
	Items map[string]WidgetView `json:"items"` // by key ID
}
type WidgetView struct {
	Lines   List[string] `json:"lines"`           // at most 6
	Value   *int         `json:"value,omitempty"` // 0 to 100
	State   string       `json:"state,omitempty"` // ok | bad
	Error   string       `json:"error,omitempty"` // of the last run
	At      int64        `json:"at"`              // of the last good run, 0: none
	Running bool         `json:"running,omitempty"` // started by a tap
}
```
- **At most 16 script keys** in a configuration. The 17th: "Too many script keys".
- **Layout:** `ref` is empty; no phone ever gets a script. `need` is `macros`.
- **Hub:** a fourth section, `SetWidgets(map[string]model.WidgetView)`, sent after `approvals`. For a phone without `macros` the event has no items, checked at each sending as for requests.
- **Rule 66** speaks of the kinds `sessions`, `git`, `clock` and `usage` from now on.

**`internal/macro`,** new file `script.go`, on the parts of the shell step:
```go
type Script struct { Text, Dir string; Project *model.Project; Pressed bool }
type Output struct { Out, Err []string; Code int; TimedOut, Flooded bool }
func (e *Engine) RunScript(ctx context.Context, s Script) (Output, error)
```
- Own process group, ended with all it started: first asked, killed after 3 s.
- Of each output the first 64 KiB are kept, the rest is read and dropped. After 1 MiB it is ended: "Printed too much".

**New package `internal/script`**
```go
type Key struct { ID, Text, Dir string; Project *model.Project; Every time.Duration }
type Options struct {
	Run      func(context.Context, macro.Script) (macro.Output, error)
	Active   func() bool // a phone with `macros` is connected
	OnChange func()
	Log      *slog.Logger
}
func New(Options) *Runner
func (r *Runner) Set(keys []Key)
func (r *Runner) Press(id string) (started, known bool)
func (r *Runner) Wake() // such a phone has connected
func (r *Runner) Views() map[string]View
func (r *Runner) Run(ctx context.Context) // ends all runs before it returns
func Read(o macro.Output) View            // the format of 68.2; also used by the test
```

**When it runs**
- By itself only while `Active`. When the first such phone connects, each key whose last run is older than its interval runs. A run that is under way when the last phone leaves is finished.
- The interval counts from the end of a run. **One run per key at a time, three in all;** the others wait in line, a tap first.
- After three failures in a row at most every 15 minutes, until a tap, a good run or a change.
- A changed command, folder or interval clears the content and runs anew. A removed key ends its run.
- Nothing is stored. After a restart all is empty.

**Requests**

| Port | Request | Answer |
|---|---|---|
| Phone | `POST /api/press` with the key's ID | Right `macros`. A key with "Hold to run" needs `held`, as for others. `started`, or `busy` if it is running |
| Editor | `POST /admin/script/test` `{script, project}` | Runs it once, as a tap would, also without a phone: the `WidgetView`, `exitCode`, and both outputs with at most 200 lines. One test at a time, else 409 "A test is still running" |

### 68.4 The key

Drawn in `widgets.js`, in the way of the usage widget.

| Part | Content |
|---|---|
| Main line `b` | First line; class `big` if at most 5 characters |
| Then | Bar, if there is a value; then the other lines |
| Last line | Error; else the age, if old; else the key's label |
| Lamp | Red with `bad` or an error; blue while a tapped run lasts; green with `ok` |
| Old | An error, or older than twice the interval but at least 5 minutes; without an interval, older than 30 minutes |
| Nothing yet | "Tap to run", with an interval "Waiting" |
| Without `macros` | Unavailable surface, "Not allowed" |
| A tap | Runs it. With "Hold to run" the lamp fills as on any key; a tap shows "Hold to run" for 1.2 s |
| A refused tap | The message as last line for 3 s |

- **All sizes.** Lines that don't fit are left out whole, never cut in half: the rule that X5 made for the usage widget applies to both.
- Long words in the user's own text may be cut with "…".
- Read aloud: label, all lines, value in percent, error or age.

```js
function script(key, data, { now }, may) {
  if (!may) return { lines: [line('p', 'Not allowed'), line('small', key.label)], well: true };
  const view = data.widgets?.items[key.id];
  if (!view) return { lines: [line('p', 'Waiting'), line('small', key.label)] };
  const [head, ...rest] = view.lines;
  const since = now() - view.at;
  const old = !!view.error || (view.at > 0 && since > OLD_SCRIPT(key));
  const lines = head === undefined
    ? [!view.error && line('p', view.at ? 'Done' : 'Tap to run')]
    : [{ tag: 'b', text: head, cls: head.length <= 5 ? 'big' : undefined, tone: view.state },
      view.value !== undefined && { tag: 'span', cls: 'bar', tone: view.state, value: view.value, kids: [line('i')] },
      ...rest.map((text) => line('p', text))];
  return {
    lines: [...lines, line('small', view.error || (old ? age(since) : key.label))],
    lamp: (view.error || view.state === 'bad') ? 'bad' : (view.running && 'busy') || (view.state === 'ok' && 'ok'),
    old,
  };
}
```
- The layout sends `every` for this kind, as `ref` ("300", or ""). `OLD_SCRIPT(key)` is `Math.max(2 * key.ref * 1000, 300000)`, or 30 minutes without `ref`. "Tap to run" is shown only without `ref`, else "Waiting".
- `mountWidget` passes `may` as fourth argument, sets `data-fill` to `well` with `well`, and for this kind draws `.fill`, sets `data-holdable` and gives `attachPress` the hold of the key.
- `deck.js`: `tools` gets `press`. Its errors go to the widget, not to the deck's own messages.

**`widgets.css`:** `:is([data-live="usage"], [data-live="script"])` in X5's rules for lines without room; `.key .facts > b.big { font: var(--t-title); }`; the two-row main line as for Git from 72 px of height.

### 68.5 The editor

**Library:** "Script" under "Widgets"; under "Starters" "Battery", "Free disk space" and "Commits today". A new key gets the label "Script".

**Panel**

| Field | |
|---|---|
| "Label" | |
| "Command" | Several lines, the type of code, at least 6 rows |
| "Folder" | "Home folder", then the projects |
| "Runs" | "Only when tapped", "Every 30 seconds", "Every minute", "Every 5 minutes", "Every 15 minutes", "Every hour" |
| Button "Test" | Below it the key as it will look, in its size, and under "Output" what was printed; errors in red; "Exit code 1" |
| "Size", "Hold to run" | "Hold to run" is off at first |

**Dim, below "Command":** "What it prints is shown on the key. A line '@value 42' draws a bar, '@state ok' or '@state bad' gives it a colour. It may take up to 30 seconds."

**Dim, below "Runs":** "Runs only while a phone is connected that may run macros. Such phones see what it prints."

- A key without a command isn't saved yet, like one without an address.
- A script with an interval of 30 s that takes longer than 3 s in the test: "This took 7 s. A longer interval is easier on your Mac."
- "Too many script keys" stands in the line under the grid.

### 68.6 Safety

| Risk | Answer |
|---|---|
| A phone runs a command of its own | It names a key. The command is in the configuration on the Mac |
| A script runs again and again without anyone watching | Said in the editor. Only with a phone connected, at most 30 s, three at once, slower after failures |
| It hangs, floods or starts others | Ended with all it started; output is limited while it is read |
| Its output is private | Only for phones with `macros`, as a macro's output. Not in the log. **Over plain Wi-Fi it travels unencrypted, as today's macro output does** |
| Its output pretends to be something else | Text only, on its own key, no orange, no buttons |
| It reads secrets of the program | It runs as the user, like any macro. Variables of Claude are left out, as for macros |
| Someone else's configuration brings a script | Not possible yet. Templates (item 8) must import such keys switched off |
| macOS asks for a permission because of a script | It asks for Sidekey. Accepted, as for macros |

### 68.7 Rules

| Rule | Statement | Test |
|---|---|---|
| **84** | A script runs only as stored on the Mac. It is in no layout, stream or log | `TestRule84`, `cmd/deck`, with a marked script |
| **85** | Without a connected phone with `macros` nothing starts by itself. Never two runs of a key, never more than three | `TestRule85`, `internal/script`, with a changed clock |
| **86** | Every run ends after 30 s with all it started, whatever it prints or ignores | `TestRule86`, `internal/macro`: a script that ignores the request to end, one with children, one that prints without end |
| **87** | What it prints reaches only phones with `macros` | `TestRule87`, `internal/httpd`; also when the right is taken away |
| **88** | What it prints is only text, within the limits of 68.2 | `TestRule88`, `internal/script`: a table with at least 40 outputs |

### 68.8 Sizes

| | Line |
|---|---|
| Binary | + 3 steps on what item 6 ends with |
| First load, download | + 60 (63.1 allows 200) |
| `widgets.js`, `widgets.css` | 6,400 and 2,450. Now, with X5's work under way, 5,658 and 2,183. This replaces 63.1's + 300 |

### 68.9 Tasks

| Task | Owns | Needs | May run beside |
|---|---|---|---|
| **Z1** Running and reading | `internal/macro/*`, `internal/script/*` | nothing | Everything, from now on |
| **Z0** Contracts | `internal/model/*`, `internal/store/*`, `test/e2e/sizes_test.go` | Item 6 accepted | Z1 |
| **Z2** Servers, program, mock | `internal/hub/*`, `internal/httpd/*`, `internal/actions/*`, `cmd/deck/*`, `cmd/mockdeck/*`, `internal/model/testdata/*` | Z0, Z1 | |
| **Z3** Phone | `web/extra/{widgets.js,widgets.css}`, `web/phone/deck.js`, `web/web_test.go` | Z2 | Z4, Z5 |
| **Z4** Editor | `web/admin/*` | Z2 | Z3, Z5 |
| **Z5** End-to-end | `test/e2e/*` | Z2 | Z3, Z4 |

**Details**
- **Z1:** `environ` is split so that both callers use it. All existing tests of `internal/macro` stay unchanged.
- **Z2:** the mock never runs a command. `-script ok|bad|old|failed|long|empty|slow` (default `ok`); a tap changes the content; the test route answers with prepared outputs. New page "Scripts" in `full.json` with all four sizes.

**Checks**
- **Z1:** rules 85, 86, 88; removing and changing keys during a run; quitting with three runs in 4 s at most; `-race`.
- **Z2:** rules 84, 87; hold; `busy`; the rate limit counts taps; the order of the events in the stream; phones of an older page ignore the new event.
- **Z3,** Chrome at 360×740, 740×360 and 360×480, Matte, Glass, Contrast, Paper: all states in all sizes, no line cut at the lower edge, six lines of 80 characters, one word of 80; hold and early release; without the right; an old value; a refused tap.
- **Z4,** Chrome at 960 and 1400: every field, the test with each prepared output, the starters, undo, the 17th key.
- **Z5:** `TestScript`: a key with `echo` and a counter in a temporary folder; it runs when a phone connects and on a tap (`DECK_PRESSED`), not without a phone; a phone without `macros` gets no items; quitting ends a `sleep`.

As in 61.5: misses go into the report. Stop only if the given code can't work, a check needs another file, or a call is blocked.

**Acceptance by the coordinator:** `make check && make e2e && make app`, sizes, rules 84 to 88, screenshots of the page "Scripts" in four styles with Graphite and Paper, of the panel with a test, and of a failed one.

### 68.10 Hand check by the user

| # | Do this | You should see |
|---|---|---|
| 1 | Editor, Layout: drag "Battery" from "Starters" onto a page | Percentage and bar on the phone within seconds |
| 2 | Unplug the charger, wait up to 5 minutes or tap | "On battery" |
| 3 | "Script": enter `date +%H:%M:%S`, "Test" | The time on the small key in the panel |
| 4 | Tap it on the phone | A new time |
| 5 | Enter `exit 1`, tap | Red lamp, "Exit code 1", the old time pale |
| 6 | **Optional: a command of your own** | **Note what you missed** |

### 68.11 Left out, and why

| Left out | Reason |
|---|---|
| A plugin SDK, a store | 45.2. The script key covers the need with nothing to install |
| Running plugins of other decks | Other people's programs with all rights |
| Pictures and icons from a script | A picture of the user's in the page needs checks of its own. A bar and a colour cover most |
| Reacting while a script goes on running | Would need a protocol. An interval of 30 s is enough for a glance |
| Output on a sheet | The editor's test shows it. On the phone the key says what is wrong |
| Settings per key for a script | They stand in the command itself |
| Other shells | `#!` in a file of one's own works: the command calls the file |
| Shortcuts as a source | `shortcuts run …` in a command does it |
| A stricter limit such as a sandbox | The user's own command should be able to do what it does in the terminal |

### 68.12 What was checked

- **Read:** how a macro's command is started, limited, cleaned and ended; the output's right; how the stream hides requests from phones without the right; the hub's sections; the widgets with X5's unfinished work; the panel of a key; the length limit of scripts.
- **Run by me,** all only reading: the three examples in `zsh` on this Mac. They printed "100%", "Charging", `@value 100`; "365GB", "free", `@value 62`; "98", "commits today".
- **Not checked:** the battery example on a Mac without one or without a charger; whether macOS asks for a permission for a script in Documents or Desktop; how often a phone's battery notices an update every 30 s.
- **Not run:** the code above.
- **Changed against 45.3:** an event of its own in place of `state.widgets`, `lines` in place of `text`, no `warn`.

---

## 69. Acceptance of item 4: alerts in the open page; switching on agent state

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `a491f8e`, 27 December 2026, as 54.8 and 63.5 ask. That commit also holds what has landed of item 5 (X0 to X4, X6, X7), of item 6 (Y1, Y1b) and the closing of the denial's free text (Y2a); the binary is measured against the common line of 66.1.

| Check | Result |
|---|---|
| `make check` | exit 0, 28 packages ok |
| `make e2e`, three times | ok each time (41 s) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | 9,881,378 bytes of 10,485,760 (line for items 4 and 5 together: 9,912,658) |
| First load | 25,925 bytes to download (line 26,200, limit 32,768); 69,475 of source of 83,968 |
| On-demand files | `alerts.js` 2,545 (line 2,800), `approval.js` 3,782 (3,900), `approval.css` 1,631 (1,700), `widgets.js` 4,869 (5,000); 22,818 together of 40,960 |

Rules 68, 69 and 70 each have their numbered test in package `web`; rule 79 has its test in `internal/httpd`; rule 51 and rule 52's new pair pass.

**What I looked at**, made by W2b with the final code, in `/private/tmp/claude-502/s/858612263311/scratchpad/W2/shots-final/`:
- **The approval screen after its move** (63.5's own demand), in Matte with Graphite and with Paper, upright and sideways: a tool request with a long command, a diff, a question with several choices, a plan. Nothing differs from before that an eye can see. The coder's 114 pairs of screenshots before and after: 112 identical, two differ by one level of 255 in 2 and in 12 pixels.
- **The alerts' line** with "Done", "Error" and "At computer" in the four styles with Graphite and Paper: "Done" in the text colour, "Error" red, "At computer" orange; the strip is calm otherwise, and no text lies on another.

**Checks in Chrome that the coder ran and I did not repeat:** all of "Alerts" and "Switching" of 54.8 with 59.8 against the mock's story, 174 checks in both orientations; the corrections of 63.2 (B1, E1, E2, E4, E5, E6); a request that waits when the page opens, also at 200 ms a request; the approval file blocked and unblocked.

**No copy for the user from this commit.** The editor of this commit can already add a usage widget (X6), which the phone of this commit can't draw and which stops its page (67.1, B1). The copy with item 5 holds item 4 and Y2a too.

**Nothing here was tried on a real phone.** Open for one, as 54.9 and 54.11 say: whether the tones are loud enough and what silent mode and playing music do to them; whether switching pages helps; and on an iPhone, where there is no vibration, whether sound still works after a pause, and what a failed load of the approval file needs (67.1, B4).

---

## 70. Follow-ups 39

### 70.1 Rulings

| # | Ruling |
|---|---|
| **A. "until Thu 09:00"** | **Change.** On a key one cell wide a later day shows only its name: "until Thu". From six days on it is a date on every size: "until 2 Jan". That also settles which Wednesday is meant (C5) |
| A, "until 4:30 PM" at 96 % | Accepted, it isn't cut |
| **B1. The last line stays** | **Confirmed,** the five rules and the check in `TestRule78` |
| **B2. The third window in 2×2** | **Change:** with three windows the 2×2 key uses rows like the 2×1. All three then fit on every size |
| B2, 2×2 with two windows | **Change:** name and "until" share one line. The second "until" is no longer lost sideways |
| B2, 1×1 and old 2×1 sideways | **Change:** less space under the bar on keys one high. The bars are back |
| B2, a number without its name at 360×480 | **Change:** on low keys the "until" goes, not the name |
| **B3** | Confirmed, both rules |
| **C1. A higher third window isn't shown** | **Change:** a key with room for fewer windows shows the ones **most used**, in the usual order |
| C2, C3, C4 | Accepted |
| C5, up to 60 s after a reset | Accepted |
| C6, old in Contrast | Accepted, the age tells |
| **C6, code block like a button** | **Change:** no box any more, only a line at its left |
| C6, orange button over the last lines | Accepted. It takes its place at the end, so scrolling shows everything |
| C7 | Accepted. No trust setting was touched |
| C8 | In X8, as planned |
| C9, C10 | Noted |

### 70.2 Code for the usage widget

**`widgets.js`**
```js
// A reset today is a time, one within six days a weekday, a later one a date. A
// narrow key has no room for weekday and time.
function until(ms, time, wide) {
  const date = new Date(ms);
  const clock = date.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  if (date.toDateString() === new Date(time).toDateString()) return `until ${clock}`;
  if (ms - time > 6 * 86400000) return `until ${date.toLocaleDateString([], { day: 'numeric', month: 'short' })}`;
  const day = date.toLocaleDateString([], { weekday: 'short' });
  return `until ${wide ? `${day} ${clock}` : day}`;
}
```
In `usage`, from `const row` to the end of `lines`:
```js
  const wide = key.w === 2;
  const large = wide && key.h === 2;
  const flat = wide && key.h === 1;
  const row = flat || windows.length > 2 && large; // name and number side by side
  // Where not all have room, those most used show, in their usual order.
  const room = large ? 3 : key.w * key.h;
  const top = [...windows].sort((a, b) => b.used - a.used).slice(0, room);
  const shown = windows.filter((w) => top.includes(w));
  const tone = (w) => (w.used >= 90 ? 'bad' : undefined);
  const bar = (w) => ({
    tag: 'span', cls: 'bar', tone: tone(w), value: w.used, kids: [line('i')],
  });
  const lines = shown.flatMap((w) => {
    const end = until(w.resetsAt, time, wide);
    const name = large ? `${kind(w)}, ${end}` : kind(w);
    return row
      ? [{ tag: 'p', cls: 'pair', kids: [line('span', name), line('span', `${w.used}%`, tone(w))] }, bar(w)]
      : [line('b', `${w.used}%`, tone(w)), line('p', name), bar(w),
        !wide && key.h === 2 && { ...line('p', end), cls: 'until' }];
  });
```
- `said` calls `until(w.resetsAt, time, true)`.
- The last line: `old ? line('small', age(since)) : !flat && line('small', agent)`.

**`widgets.css`,** before the comment "In a pair only the number takes the tone":
```css
.key[data-live="usage"][data-h="1"] .facts > b { line-height: 24px; }
.key[data-live="usage"][data-h="1"] .facts > .bar { margin-bottom: 1px; }
.key[data-live="usage"][data-h="2"] .facts > .pair + .bar { margin-bottom: 12px; }
@container (max-height: 149.9px) {
  .key[data-live="usage"] .facts > .until { display: none; }
}
```

**Calculated,** height free against needed, with the last line:

| Key | Lowest height | Free | Needed |
|---|---|---|---|
| 1×1 | 62 | 59 | 58 |
| 2×1, old | 62 | 59 | 54 |
| 1×2 without "until" | 130 | 115 | 112 |
| 1×2 with "until" | 155 | 140 | 140 |
| 2×2, two windows | 155 | 140 | 120 |
| 2×2, three windows | 130 | 115 | 107 |

At 360×480 a 2×2 key with two windows loses only its second bar. In Contrast there are 2 px less and the bar is 2 px higher, so there a 1×1 key may lose its bar at 62 px. Both accepted.

**`talk.css`,** in place of the rule for `.talk pre`:
```css
.talk pre {
  margin: var(--s2) 0;
  padding: 0 var(--s3);
  border-left: 2px solid var(--line);
  font: var(--t-code);
}
```

### 70.3 Task X8, complete

It replaces 67.2 and is all that is left of item 5's code. **Nothing here waits for another ruling.**

**Owns:** `web/extra/{widgets.js,widgets.css,talk.css}`, `web/phone/{app.js,app.css}`, `web/admin/{claude,codex,layout}.js`, `web/web_test.go`, `internal/httpd/admin.go`, `internal/hub/hub.go`, and the tests that name the changed text.
**Beside:** Z1.

| # | Content | Where |
|---|---|---|
| 1 | The usage widget as in 70.2 | `widgets.js`, `widgets.css` |
| 2 | Code blocks as in 70.2 | `talk.css` |
| 3 | An unknown widget shows "Reload this page", a tap reloads. Code in 67.2 | `widgets.js` |
| 4 | "Loading" and "Close" after 0.4 s. Code in 67.2 | `app.js` |
| 5 | The strip and the space in the profile sheet. The three rules of 67.2 | `app.css` |
| 6 | The server's text for a plan that is out of date: "This is out of date. Show it again." After any refusal of "Turn on" the editor drops the plan, so that the button to show it is back. In the hooks' part, the usage part and on the Codex page | `admin.go`, `claude.js`, `codex.js` |
| 7 | The label of a usage key: "Claude limits" or "Codex limits", set when it is made and when its agent changes, in one undo step with it. Keys that exist keep their label until then | `layout.js` |
| 8 | The comment of `State()`: "a copy; the sessions' Repo and Test are shared and never changed" | `hub.go` |

**Lines**

| | Now | Line |
|---|---|---|
| First load, download | 26,163 | 26,325 |
| `widgets.js` | 5,658 | **6,050** |
| `widgets.css` | 2,183 | **2,400** |
| `talk.css` | 446 | 700 |
| Binary | 9,881,378 without others' work | 9,912,658 |

For item 7 (68.8) the lines rise with it: `widgets.js` 6,550, `widgets.css` 2,600.

**Checks**

*Usage widget,* Chrome, with the sizes and measure of 60.1, both fonts, Matte and Contrast; one, two and three windows; normal, high, old, unknown:
1. No text of ours cut in the middle of a word on a real phone's size, also with a 12-hour clock.
2. The last line whole on every size. Every number shown has its name.
3. 2×2 with three windows shows all three, upright and sideways.
4. 5 h 20 %, week 95 %, spend 40 %: 1×2 and 2×1 show week and spend, 1×1 the week. The lamp is red.
5. A reset today, tomorrow, in 5 days, in 6 days and 1 hour, in 20 days.
6. Read aloud: all windows, with weekday and time.

*The rest*

7. A made-up kind `widget.x`: the other keys work, a tap reloads.
8. A sheet and a request that take 1.7 s to load: "Loading" with "Close", then the content. Closing while it loads leaves nothing behind. At normal speed "Loading" never shows.
9. The strip at 360 px with a name of 40 characters and "1 waiting, 1 failed, 3 done": the name gives way, the counts are whole. The arrow keeps its size. The same in alert mode and sideways.
10. The profile sheet: space between the dim line and "Full screen".
11. The conversation with `-talk hostile`: the block "Approve" doesn't look like a button.
12. In the editor: a plan refused as out of date, and one because the file changed, in all three places: the message, and the button to show it again.
13. A new usage widget for each agent, changing the agent, undo.
14. `make check`; the end-to-end tests stay green, changed only where one names the old text.

**As in 61.5:** what misses a measure is listed with its numbers. Stop only if the given code can't work, a check needs another file, or a call is blocked.

**Screenshots for the coordinator:** the usage page in the four styles with Graphite and Paper, normal and with three high windows, upright and sideways; "Loading"; the strip with the long name; the conversation `long` and `hostile` in Matte and Paper.

### 70.4 Then

The coordinator accepts item 5 as in 55.10, with the common line of 66.1, and gives the user the next build. **It is the first one without the gap of 66.2 besides that of item 4.** Then Y0.

### 70.5 What was checked

- **Looked at:** the usage widget in Matte in all four states, and sideways, old and high.
- **Read:** `usage` and its styles, the conversation's code and styles, `TestRule78`, all as committed.
- **Calculated:** the heights of 70.2 from the values in the style files.
- **Estimated, not measured:** the widths of the new texts. "until Thu" and "until 2 Jan" are shorter than "until 16:30", which fits. "Week, until Wed 15:18" with "104%" needs about 150 of 158 px. If it is cut, it is listed; the weekday and the number matter most, and both would still be seen.
- **Not run:** none of the new code.

---

## 71. Follow-ups 40

### 71.1 X8 (A)

| # | Ruling |
|---|---|
| **1** | **Your rule is confirmed and stays:** a number must never lose a digit, whatever the text beside it. **In addition the words get shorter:** in a row a later day shows only its name, "Week, until Wed". Then nothing of ours ends in "…" |
| **2** | **Change:** on a key one cell wide only "Reload" |
| 3 | Accepted, no real phone |
| **4** | **Change** (71.3) |
| 5 | Accepted. In Contrast the number and its name always stay |
| 6, 7, 8 | Accepted |
| 9 | Noted, good |

**`widgets.js`,** two places:
```js
    const end = until(w.resetsAt, time, wide && !row);
```
```js
const newer = (key) => ({
  lines: [line('p', key.w === 2 ? 'Reload this page' : 'Reload')], tap: () => location.reload(),
});
```
The spoken text keeps weekday and time.

### 71.2 Z1 (B)

| # | Ruling |
|---|---|
| 1 | Accepted, also "Done" in large type |
| **2** | **Change of 68.4's code** for Z3: without lines `key.ref ? 'Waiting' : 'Tap to run'`; the branch with "Done" goes |
| 3, 4, 6 to 11 | Accepted |
| **5** | **Change:** text lines lose blanks on both sides, so that `wc -l` shows its number large. A mark still has to stand at the start of the line. Z2 makes this in `internal/script/read.go` with its table |
| 12 | In Z2's brief, all three points. The test route's context ends with the program and with the editor's request, and `stop` waits for it |

### 71.3 Task X8b, complete

**Owns:** `web/extra/{widgets.js,widgets.css}`, `cmd/mockdeck/{admin,codex,usage}.go` and their tests. If it has already finished with the rule in `widgets.css`, a second short run does the rest.

- The rule of A1, the two changes of 71.1, and in the mock "This is out of date. Show it again." in all three files.

**Checks:** 2×2 with three windows at all 11 sizes, both fonts, both clocks: every number whole, no name of ours cut on a real phone's size; an unknown kind in 1×1 and 2×1; the mock's refusal in the editor in all three places. `make check`. Lines as in 70.3.

**Then item 5 is accepted.** What misses a measure is listed and doesn't hold it up.

---

## 72. Templates

Item 8 of 45.2. Nothing here is built yet.

### 72.1 Decisions in short

| Decision | Why |
|---|---|
| **A template is one readable text file** with some pages and what their keys need | It can be read before it is used, by eye or in a pull request |
| **Export and import by hand, in the editor.** Sidekey sends nothing and fetches nothing | No server, no link that someone else could change |
| **Importing only adds.** New pages, new IDs, nothing of the user's is changed or replaced | So a bad file can't destroy anything, and undo removes all of it |
| **What can run or reach out comes switched off** and stays so until the user has seen it and turned it on, on the Mac | This is the protection. A warning alone is clicked away |
| **The switch is on the content:** a key, a macro, a prompt | One look, one switch, also if five keys use a macro |
| **The file is made from a list of allowed fields,** not from the configuration minus some | A later field can't slip out by accident |
| No approval by a checksum | Nothing from outside can change an item that exists. Only the user edits it |
| Phones have no part in it | They can neither import nor turn on |

### 72.2 The file

Name: `<name>.deck.json`. JSON with two blanks of indentation. IDs are given anew, so none of this Mac's appear.
```json
{
  "kind": "deck-template",
  "format": 1,
  "name": "Web work",
  "note": "Start, test and look after a web project.",
  "apps": {
    "com.google.Chrome": "Google Chrome"
  },
  "projects": [
    { "id": "project1", "name": "Project 1" }
  ],
  "prompts": [
    { "id": "prompt1", "name": "Fix tests", "text": "Run the test suite and fix what fails." }
  ],
  "macros": [
    {
      "id": "macro1",
      "name": "Run tests",
      "project": "project1",
      "icon": { "type": "symbol", "value": "test" },
      "steps": [
        { "type": "shell", "script": "npm test" }
      ]
    }
  ],
  "pages": [
    {
      "id": "page1",
      "name": "Web",
      "kind": "keys",
      "keys": [
        { "slot": 0, "w": 1, "h": 1, "label": "Chrome", "icon": { "type": "auto" }, "hold": false,
          "action": { "type": "app", "app": "com.google.Chrome" } },
        { "slot": 1, "w": 1, "h": 1, "label": "Tests", "icon": { "type": "auto" }, "hold": true,
          "action": { "type": "macro", "macro": "macro1" } },
        { "slot": 2, "w": 2, "h": 2, "label": "Git status", "icon": { "type": "auto" }, "hold": false,
          "action": { "type": "widget.git", "project": "project1" } },
        { "slot": 4, "w": 1, "h": 1, "label": "Commits", "icon": { "type": "auto" }, "hold": false,
          "action": { "type": "widget.script", "project": "project1", "every": 300,
            "script": "git log --since=midnight --oneline | wc -l\necho commits today" } }
      ]
    }
  ]
}
```

**What goes in, and what doesn't**

| In | Not in |
|---|---|
| The chosen pages with their keys, sizes, labels, icons | Settings, ports, addresses, look |
| Macros and prompts that these keys use | Other macros and prompts, reasons |
| Names of the apps used, so that a missing one can be named | The list of apps a profile follows |
| Projects as "Project 1", "Project 2" | **Their names and folders** |
| Paths in macro steps; the home folder becomes `~/` | Phones, rights, keys, certificates, tokens, sessions, conversations, limits |
| | The name of this Mac, its user, the date, the version of Sidekey |

- A key that leads to a page or profile that isn't exported is left out. The preview says so.
- **Switched-off items** are exported like others. On import everything is switched off anyway.

### 72.3 What "switched off" means

| Kind | On import | What the user sees before turning it on |
|---|---|---|
| `page`, `system`, `slider.volume`, `claude.approvals`, `widget.sessions`, `widget.git`, `widget.clock`, `widget.usage` | **On.** They run nothing and open nothing | |
| `app` | Off | Name and ID, "Not on this Mac" if so |
| `url` | Off | The whole address |
| `clipboard` | Off | The whole text. Pasted into a terminal, it is a command |
| `shortcut` | Off | The name, and: "Runs whatever Shortcut of this name you have" |
| `claude.new` | Off | Project, the whole prompt, terminal or background |
| `widget.script` | Off | The whole command, the folder, how often it runs by itself |
| Macro | Off | Every step with every field |
| Prompt | Off | The whole text |

- A key that runs a switched-off macro, or sends a switched-off prompt, is off too, without a switch of its own.
- **Checked on the Mac** at every press, start and send: "Turn this on in the editor first". A switched-off script never runs, also not in the test's interval.
- **On the phone:** the unavailable surface; a script key says "Switched off". A switched-off prompt isn't in the lists.
- Editing doesn't turn it on. Duplicating or moving keeps it off.

### 72.4 Contracts

```go
// model
const ConfigVersion = 9 // the step from 8 changes nothing
Key.Off, Macro.Off, Prompt.Off bool `json:"off,omitempty"`
KeyView.Off bool `json:"off,omitempty"` // the key, its macro or its prompt

type TemplateExport struct { // POST /admin/template/export
	Profile string       `json:"profile"`
	Pages   List[string] `json:"pages"`
	Name    string       `json:"name"` // 1 to 40 characters
	Note    string       `json:"note"` // up to 300
}
type TemplateFile struct {
	Text  string             `json:"text"`
	Notes List[TemplateNote] `json:"notes"`
}
type TemplateNote struct { Line int; What string } // line, what

// POST /admin/template/read {text} → what the editor adds
type TemplateParts struct {
	Name     string            `json:"name"`
	Note     string            `json:"note"`
	Pages    List[Page]        `json:"pages"`    // new IDs, switched off where needed
	Macros   List[Macro]       `json:"macros"`
	Prompts  List[Prompt]      `json:"prompts"`
	Projects List[Hole]        `json:"projects"` // {id, name, needed}
	Apps     map[string]string `json:"apps"`
	LeftOut  List[string]      `json:"leftOut"`  // sentences
}
```
**Package `internal/template`:** `Export(c model.Config, o model.TemplateExport) (model.TemplateFile, error)` and `Read(text []byte) (model.TemplateParts, error)`. It touches no file, no network and no configuration.

- **The editor adds the parts itself** and saves in the usual way, so undo, limits and conflicts work as for any change. Both routes only calculate.
- Projects: in `Read` their new IDs stand in the parts. The editor replaces them by those of the projects the user chose.

**Reading a file**

| Check | Refusal |
|---|---|
| Over 256 KiB | "This file is too large for a template." |
| Not JSON, or not `"kind": "deck-template"` | "This isn't a template." |
| `format` above 1 | "This template needs a newer version of %NAME%." |
| An unknown field at the top, in `projects` or `prompts` | "This template is damaged." |
| Hidden characters in anything that can run or be sent (commands, addresses, texts, paths, names of shortcuts and apps): control characters but line break and tab, reversing and zero-width characters | "This template holds hidden characters, so it isn't opened." |
| Everything together against the rules of the configuration (`Validate`) | "This template is damaged: " and the place |

- **A key or a macro step that this program doesn't know,** by its type or by one field: the key is left out, for a step the whole macro with its keys. Said in the preview: "2 keys need a newer version and are left out." An old program must never run something while passing over a field that it doesn't understand.
- A key whose app, macro, prompt, project or page is missing in the file is left out in the same way.
- A macro with a command sets "Hold to run" on its keys.

**Notes on export.** Lines are named that hold: something like a key or token (`sk-`, `ghp_`, `github_pat_`, `AKIA`, `xox`, `-----BEGIN`, `Bearer `, `password`, `secret`, `token=`), an address with a user name, an e-mail address, a full path outside `~/`, the user's short name, a private or `.local` address. A note never keeps from exporting.

### 72.5 The editor

**Layout page,** button "Templates" beside "New profile". It shows in the panel at the right:

**"Make a template"**
- "Pages": the pages of this profile, each with a tick, all ticked.
- "Name", "What it is for" (note).
- Button "Show the file". Then the whole file as text, and above it the notes, e.g. "Line 24: looks like a token".
- Dim: "Projects are exported without name and folder. Read the file before you pass it on, above all commands and labels."
- Buttons "Save file", "Copy". They appear only with the file shown.

**"Use a template"**
- Button "Choose a file", and a field "or paste it here". A file can also be dropped on the panel.
- Then the preview: name and note; "3 pages, 14 keys, 2 macros, 1 prompt"; what is left out; "Not on this Mac: Slack, Zoom".
- For each project a choice: "Project 1", the user's projects, "New project" with name and folder. It must be made where a macro or command needs it.
- "Add as": "A new profile" or "Pages of ⟨this profile⟩". What has no room is off, with "There is no room for a new profile" or "There is no room for 3 more pages".
- Button "Add". One undo step.
- Then: "Added. 9 things are switched off until you have looked at them." and "Look at them".

**"Switched off",** a list in the panel. While anything is off, a line stands under the grid: "9 things are switched off", button "Look at them".

| Part | Content |
|---|---|
| Heading by kind | "Apps", "Addresses", "Texts", "Commands", "Macros", "Prompts", "New sessions", "Shortcuts" |
| Each | Name, where its key is, and everything of 72.3, in full, commands in the type of code |
| Button | "Turn on". For a macro and a command only below the whole text |
| Apps and addresses only | "Turn on all 6". **Never for anything else** |
| Commands and macros, above the list | "These run with all your rights on this Mac. Turn on only what you understand." |

- In the grid a switched-off key is pale. Its panel has, above all fields, "Switched off" and "Turn on"; for a key with a macro or prompt, "Its macro is switched off" with a way to it. The Macros page shows the same for macros and prompts.

### 72.6 Safety

| Risk | Answer |
|---|---|
| A template runs something when it is added | Nothing runs, opens or loads. Reading is only calculating |
| The user turns on a harmful command | Shown in full, one at a time, with the sentence above. **What a person reads and allows can't be prevented** |
| The text shown is not the text that runs | Hidden characters are refused; shown is what is stored |
| It declares itself switched on | `off` isn't a field of the file. Such a key is unknown and left out |
| It changes settings, rights or existing keys | There is no field for it, and only new items are made |
| A later version of the same template changes a command | It is a new import with new, switched-off items |
| A huge or nested file | Size, counts and fixed structures; the usual limits of the configuration |
| Someone's secrets leave with an export | Listed fields only, notes, and the whole file is shown. **The notes can miss something,** and the text says to read it |
| Company knowledge in labels or commands | Same sentence. Whether sharing is allowed is the user's to know |
| A Shortcut or app with the same name does something else | Said for Shortcuts; apps are named by their ID |

### 72.7 Rules

| Rule | Statement | Test |
|---|---|---|
| **89** | A template holds only the fields of 72.2. Nothing of this Mac, its user, its phones or its secrets | `TestRule89`, `internal/template`: a configuration with a marked text in every field that must not go; and a new field in `Action` or `Step` fails the test until it is decided |
| **90** | Everything imported that can run, open or send is switched off, whatever the file says | `TestRule90`, `internal/template`: every kind of key and step; a new kind fails the test until it is decided |
| **91** | What is switched off does nothing: no press, macro, script, prompt or follow-up | `TestRule91`, `internal/httpd` and `internal/script` |
| **92** | A file that isn't right changes nothing and is refused with a reason. An unknown key is left out, never half understood | `TestRule92`, `internal/template`: at least 40 files, and a fuzz test |
| **93** | Reading or making a template runs, opens, loads and writes nothing | `TestRule93`, `internal/httpd`, with the fake platform and the data folder before and after |

### 72.8 Sizes

| | Line |
|---|---|
| Binary | + 5 steps, as in 45.4 |
| First load, download | + 60 (63.1 said 0; its reserve covers it) |
| `widgets.js` | + 50 |

### 72.9 Tasks

| Task | Owns | Needs | May run beside |
|---|---|---|---|
| **O0** Contracts | `internal/model/*`, `internal/store/*`, `test/e2e/sizes_test.go` | Item 7 accepted | |
| **O1** Templates | `internal/template/*` | O0 | O2 |
| **O2** Switched off | `internal/actions/*`, `internal/script/*`, `internal/httpd/*`, `cmd/deck/*`, `cmd/mockdeck/*` | O0; O1 for the two routes, which come last | O1 |
| **O3** Phone | `web/phone/deck.js`, `web/extra/{widgets,sheets,session}.js`, `web/web_test.go` | O2 | O4, O5 |
| **O4** Editor | `web/admin/*`, new `templates.js` | O2 | O3, O5 |
| **O5** End-to-end | `test/e2e/*` | O2 | O3, O4 |

**Checks**
- **O0:** version 8 becomes 9 without a change; `off` is left out when false.
- **O1:** rules 89, 90, 92; export and import again gives the same pages but for IDs, projects and `off`; each sentence of what is left out; a page of sessions; sizes and sliders; the notes, each with a hit and a near miss.
- **O2:** rules 91, 93; a macro turned off while it runs goes on to its end; a script that is turned on runs at once if it has an interval; the layout's `off`. Mock: `full.json` gets a page "From a template" with one switched-off key of each kind.
- **O3,** Chrome at 360×740: every kind switched off, all sizes, four styles; turned on while the page is open; prompts missing in the session's list.
- **O4,** Chrome at 960 and 1400: every text of 72.5; a template with everything; a damaged one, a newer one, one with hidden characters; dropping a file; no room; choosing and making a project; undo after adding and after turning on; "Save file" makes a file with the shown text; a command of 10,000 characters is shown whole.
- **O5:** `TestTemplate`: export from one started program, import into a second with an empty data folder: the pages are there, the command doesn't run by a press, is turned on, then runs. No path of the first folder and no project name is in the file.

As in 61.5: misses go into the report. Stop only if the given code can't work, a check needs another file, or a call is blocked.

**Acceptance by the coordinator:** `make check && make e2e && make app`, sizes, rules 89 to 93; one exported file read from top to bottom; screenshots of the export, the preview, the list of what is switched off, the grid with pale keys, and the phone's page in Matte and Paper.

### 72.10 Hand check by the user

| # | Do this | You should see |
|---|---|---|
| 1 | Layout, "Templates", choose two pages, "Show the file". **Read it** | Nothing in it that you wouldn't give away. **Note anything that surprises you** |
| 2 | "Save file", then "Use a template" with the same file, "A new profile" | The same pages again, some keys pale |
| 3 | Tap a pale key on the phone | Nothing happens |
| 4 | "Look at them", turn on an app and a command | Both work on the phone |
| 5 | Undo until the profile is gone | Everything as before |
| 6 | Optional: use the file on a second Mac | The same; missing apps are named |

### 72.11 Left out, and why

| Left out | Reason |
|---|---|
| A gallery, links, loading from an address | 45.2. It needs review and someone who answers for it |
| Built-in templates | The starters are that already |
| Icons as pictures | The deck has none of its own |
| Look in the file | It is a matter of taste, not of a page |
| A backup of everything | Another purpose with other contents. The configuration is one file that can be copied |
| Signatures | They show who made it, not that it is harmless |
| "Turn on all" for commands | The one place where a click should cost something |
| Templates of other decks | Other people's formats, and most need their plugins |
| Updating an imported template | See 72.6 |

### 72.12 What was checked

- **Read:** the research notes on formats, dangers and privacy; the configuration's types, validation, limits and saving; how the editor saves and undoes; the starters' form for projects; the editor's page policy; the script package.
- **Decided against the notes:** no approval by checksum and no second file for it, for the reason in 72.1; no backup format.
- **Not checked:** whether a browser saves a file made in the page under our page policy. If not, "Copy" remains, and O4 reports it.
- **Not known:** how complete the notes on export are. They are a help, not a guarantee, and the text says so.
- **Not run:** nothing of this exists yet.

---

## 73. Acceptance of item 5: usage limits with a widget; the conversation view

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `373aa3b`, 27 December 2026, as 55.10, 70.3 and 71.3 ask, against the common line of 66.1. The commit also holds item 4 (accepted in section 69), the closing of the denial's free text (Y2a), and what has landed of items 6 and 7 without being used yet (Y1, Y1b, Z1).

| Check | Result |
|---|---|
| `make check` | exit 0, 29 packages ok |
| `make e2e`, three times | ok each time (41 s) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | 9,897,890 bytes of 10,485,760 (line for items 4 and 5 together: 9,912,658) |
| First load | 26,258 bytes to download (line 26,325, limit 32,768); 70,869 of source of 83,968 |
| On-demand files | `talk.js` 1,538 (line 2,200), `talk.css` 445 (700), `widgets.js` 5,960 (6,050), `widgets.css` 2,260 (2,400), `session.js` 1,984 (2,000); 26,771 together of 40,960 |

Rules 71 to 78 each have their numbered test (`internal/claudecli`, `internal/hookfile`, `internal/httpd` twice, `internal/usage`, `cmd/deck` with `internal/talk`, `web`), and rule 79 its own. The recording of rule 48 differs from phase 3 only as 66.2 allows.

**What I looked at**, made by X5, X6 and X8b with the final code:
- **The usage widget** (`/private/tmp/claude-502/s/858612263311/scratchpad/X5/shots-final/`): 1×1, 2×1, 1×2 and 2×2 in the four styles with Paper, with normal values and with three high windows; the rows of a large key at 360×740 and 390×844 with a 24-hour and a 12-hour clock. Every number is whole and has its name, all three windows show in 2×2, the last line is there, a high limit is red and never orange, Paper reads well.
- **The conversation** (`/private/tmp/claude-502/s/858612263311/scratchpad/X5/shots/sheet-talk-long.png`): headings, tool lines and "Cut here" as 55.5 says, in Matte and Paper.
- **The editor** (`/private/tmp/claude-502/s/858612263311/scratchpad/X6/shots/usage-four-states.png`): "Usage limits" off, with the plan shown ("Now" and "After" wrapped, never wider than the page), on with a reading, and changed by hand.
- **The two request handlers** `internal/httpd/talk.go` and `usage.go`, and how `internal/usage` opens Codex's session file.

**What misses a measure of 60.1, accepted as 61.6 says** (nothing of ours is cut on the size of a real phone):
- On the two smallest views only (480×360 and 320×568): a row's name ends in "…" ("Spend, until J…"), and "until 3:23 PM" is cut on a key one cell wide with a 12-hour clock.
- For lack of height: at 360×480 a bar or an "until" is left out; in Contrast, sideways phones also lose the bar of a 1×1 key, the second bar of 2×1 and the second "until" of 1×2. The number and its name always stay.

**Checks that the coders ran and I did not repeat:** the widget's widths at 11 sizes in two fonts and both clocks (2,816 rows, 5,720 looks of keys); the conversation in all `-talk` states with following, staying put, another app in front, a request arriving, the right taken away, no right, plain Wi-Fi; the hostile conversation (nothing runs, loads or can be tapped); the editor's texts in every state at two sizes; `TestUsage`, which lets a plain shell run the command written into a temporary settings file, and `TestTalk`, ten times each.

The copy for the user's hand check (54.9 with 67.1 B4, and 55.11) is `bin/deck-usage`. **It is the first one without the gap of 66.2:** a phone can no longer send a text of its own with a denial. The older copies in `bin` should no longer be used.

**Nothing here was tried with** a real phone, a real Claude or Codex, a real status line or a real session file. Open for the user's hand check, as 55.13 says: whether this user's plan reports limits at all; which shell Claude Code uses for the status line on this Mac; whether the percentages equal those of `/usage` and of Codex's `/status`; and, only if the company allows it, the conversation on the phone.

---

## 74. Notifications on a locked phone

Item 9 of 45.2. Nothing here is built yet. Off by default on the Mac and on each phone.

### 74.1 Decisions in short

| Decision | Why |
|---|---|
| **Web Push,** the browsers' own standard | The only way to a locked phone without an app or a service of ours |
| **The first feature in which the Mac contacts the outside.** Only three makers' push servers, only once switched on | See 74.3 |
| **Neutral texts:** "An agent needs you". No name, project or command | They stand on a lock screen that others can see. The encryption isn't the reason |
| **One notification at a time.** A new one replaces the old | It says how things stand, not what happened |
| **Only after 20 s,** and only if it still holds | Whoever sits at the computer has answered by then |
| **A tap opens the deck.** No "Approve" in the notification | A request is answered only on its own screen, after reading it |
| All cryptography from Go's library | 74.4 |
| The service worker keeps nothing and answers no requests | It can't change what the deck loads |
| **No manifest file.** So an iPhone needs iOS 26 or newer | With a manifest an iPhone would open the start address and lose the credential that the saved icon carries |

**What it can't do:** if requests are set to "Phone first", a request goes to the computer at once when no phone is connected. Then the notification says that something waits, but it can only be answered at the computer. With "Both at once" it can still be answered on the phone for some minutes. The editor says so. The holding itself isn't changed: otherwise every request would stop the terminal for 45 s while the phone lies locked on the desk.

### 74.2 What browsers require

| Fact | Source |
|---|---|
| A service worker and push need a secure page: https with a certificate the phone trusts. Not plain Wi-Fi | MDN, research notes |
| iPhone: only for a page on the Home Screen, permission only from a tap. Since iOS 26 without a manifest | WebKit, notes |
| Safari takes the permission away if a push shows nothing | Apple, read today |
| Chrome demands `userVisibleOnly: true` | Notes |
| Apple: only `https://*.push.apple.com`; at most 4 KB; the token's `sub` must be an address or `mailto:`, `aud` the origin, `exp` at most a day ahead; not renewed more than once an hour; 410 = gone | Apple, read today |
| `TTL` is mandatory, `Topic` at most 32 characters and replaces, `Urgency` has four words, 201 = accepted, not delivered | RFC 8030, read today |
| Known hosts: `fcm.googleapis.com`, `jmt17.google.com` (Chrome), `updates.push.services.mozilla.com` (Firefox), `*.push.apple.com` | Public list `pushpad/known-push-services`, read today; Apple's own page for its host |
| **Whether it works with our own certificate** | **No source says so.** Technically the page is secure and the push service never contacts the Mac. The hand check decides |

### 74.3 What leaves the Mac

**To whom:** only the host of the phone's own registration, and only if it is one of the four of 74.2, by `https` on port 443. No redirects are followed. Nothing is sent before a phone has signed up.

| They learn | They don't learn |
|---|---|
| That this installation sent something to this phone's browser, and when | What it says |
| The Mac's public address (or the company's) | Names of sessions, projects, phones, or this Mac |
| How urgent it is and how long it may wait | Which agent, how many |
| A public key that is the same for all its messages | |
| The size, **always the same**, because every message is filled up | |

### 74.4 The message

**Text, chosen on the phone from two values** (`kind`, `n`):

| Kind | n = 1 | n > 1 |
|---|---|---|
| `need` | "An agent needs you" | "2 agents need you" |
| `failed` | "An agent stopped with an error" | "2 agents stopped with an error" |
| `done` | "An agent has finished" | "2 agents have finished" |
| `test` | "This is a test" | |

`need` goes before `failed`, `failed` before `done`; only the first that applies is shown.

**Encryption** (RFC 8291, 8188) and signing (RFC 8292), all with Go's own packages:

| Step | Package |
|---|---|
| Key pair for each message, shared secret | `crypto/ecdh`, `P256` |
| The three derivations | `crypto/hkdf`, `Key` with SHA-256 |
| Encryption | `crypto/aes`, `crypto/cipher` (GCM) |
| Signature of the token (ES256) | `crypto/ecdsa`, `Sign`; both numbers as 32 bytes |
| Sending | `net/http`, with the system's certificates |

Only the order of the bytes is ours. **It is tested with the worked example of RFC 8291,** byte for byte.

- Content: `{"kind":"need","n":2}`, the byte 2, zeros up to 256 bytes. The body is then always 358 bytes.
- Headers: `TTL` 600 for `need` and `test`, 3600 else; `Urgency` `high` for `need` and `test`, else `normal`; `Topic` always `deck`.
- Token: valid for 12 hours, kept for each push service. `sub` is `https://example.com/`, one constant in `internal/brand`. **Whether Apple takes it is not known;** if not, the editor shows Apple's reason.

### 74.5 Contracts

```go
// model
const ConfigVersion = 10 // the step from 9 adds "push": {"on": false}
Settings.Push PushSettings `json:"push"` // {On bool `json:"on"`}
Hello.Push string `json:"push,omitempty"` // the public key; only when on and over an encrypted connection

type PushRequest struct { // POST /api/push
	RID      string `json:"rid"`
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
	Done     bool   `json:"done"` // also when a session has finished
}
type PushPhone struct { Device, Name string; At int64; Error string } // At: last accepted, 0: none
```
**File `push.json`** in the data folder, 0600, no `.bak`: version, the private key, and for each phone its registration. It is made when the switch is turned on and **deleted when it is turned off.** Never in `config.json`, a template, the log or an answer.

**Package `internal/push`**
```go
func Encrypt(sub Subscription, content []byte, key *ecdh.PrivateKey, salt []byte) ([]byte, error)
func (k *Key) Token(origin string, now time.Time) string
type Watcher // Options: Phones, Online func(device string) bool, Send, Log
func (w *Watcher) State(sessions []model.Session) // never blocks
func (w *Watcher) Run(ctx context.Context)
```

**When something is sent,** for each registered phone apart

| Rule | |
|---|---|
| Moments | Those of 54.2: a session starts to need you, has failed, or has finished after at least 30 s of work. At the program's start nothing counts |
| Not | While this phone has the deck open and visible: then it is connected. Not for `done` if the phone doesn't want it |
| Wait | 20 s. Then it is counted anew what still holds: sessions that need you, unacknowledged errors and ends that began since the phone last had the deck open |
| At most | One a minute and 12 an hour. What is held back is counted into the next, if it still holds |
| No repeat | The same kind with the same or a smaller number isn't sent again |

| Answer | Then |
|---|---|
| 200, 201, 202 | Sent |
| 404, 410 | The registration is deleted. The phone signs up again when it opens the deck |
| 429, 5xx, no answer in 10 s | Once more after the time named, at least 60 s, if it still holds |
| Other | Error shown in the editor: "Refused (403, BadJwtToken)". Not sent again before the next moment |

**Requests**

| Port | Request | Rule |
|---|---|---|
| Phone | `POST /api/push` | Any paired phone; no right is needed, because nothing of the work is told. **Encrypted connection only,** else "Needs an encrypted connection". Off: 409 "Notifications are off on the computer". Host not allowed, key not a valid point, `auth` not 16 bytes, over 1,024 characters: `invalid` |
| | `POST /api/push/off` | Deletes this phone's registration |
| | `POST /api/push/test` | At most one a minute |
| | `GET /sw.js` | The worker. Only over an encrypted connection and while on; else 404 |
| Editor | `GET /admin/push` → list of `PushPhone` | |
| | `POST /admin/push/test` `{device}` | |

- A phone that is removed, or all of them when the connection is switched, loses its registration at once.
- `POST /api/push` replaces an earlier one of the same phone.

### 74.6 The phone

**Files:** `web/extra/push.js` and `web/extra/sw.js`. The second is also served as `/sw.js`, since a worker may only care for addresses below its own.

**`sw.js`,** complete:
```js
// Shows what the computer sends while the deck isn't open. It keeps nothing and
// leaves all requests of the page alone.
const TEXTS = {
  need: ['An agent needs you', 'agents need you'],
  failed: ['An agent stopped with an error', 'agents stopped with an error'],
  done: ['An agent has finished', 'agents have finished'],
  test: ['This is a test', ''],
};

self.addEventListener('push', (event) => {
  let data = {};
  try { data = event.data.json(); } catch { /* shown as the most general text */ }
  const [one, many] = TEXTS[data.kind] ?? TEXTS.need;
  const text = data.n > 1 && many ? `${Math.min(data.n, 99)} ${many}` : one;
  // Something must always be shown, or the browser takes the permission away.
  event.waitUntil(self.registration.showNotification(text, { tag: 'deck', renotify: true }));
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  event.waitUntil(self.clients.matchAll({ type: 'window' })
    .then(([open]) => (open ? open.focus() : self.clients.openWindow('/'))));
});
```

**Profile sheet:** row "Notify when locked", "On" or "Off", below "Alert when done". Shown only with `hello.push` and a browser that can do it. A tap opens a sheet of `push.js`:

| Case | Text and buttons |
|---|---|
| Off | Head "Notify when locked". "This phone then tells you when an agent needs you or has finished, also when it is locked." "The message goes through Google's servers. They see that your computer sent something, and when, but not what." Button "Turn on", "Not now" |
| iPhone | "Apple's servers" in place of "Google's"; Firefox: "Mozilla's" |
| iPhone, not from the Home Screen | "Add the deck to your home screen first and open it from there." Button "Show me how" |
| Permission was refused | "Notifications are blocked for this page. Allow them in your browser's settings for it." |
| On | "On. You also get a message when an agent has finished." or, by "Alert when done", "On. You get a message only when an agent needs you or fails." Buttons "Send a test", "Turn off" |
| Test sent | "Sent. It can take a few seconds. Lock the phone to see it there." (The test is sent 5 s after the tap.) |
| Failed | The message of the request |
| Browser can't sign up | "This phone couldn't sign up for notifications." |

- **"Turn on"** asks for the permission in the tap itself, then registers the worker, signs up with `userVisibleOnly: true`, and sends the registration.
- **When the deck opens,** if this phone has it on: `push.js` is loaded, closes a notification that is still shown, and compares the registration with the one it sent; if it differs, it sends it again. If the Mac has it off (`hello.push` missing), it signs off and forgets it.
- "Alert when done" being changed sends the registration again.
- `app.js` gets only this wiring; everything else is in `push.js`.

### 74.7 The editor

**Phones page,** new part "Notifications"

| Case | Text |
|---|---|
| Always | Tick box "Let phones be notified while they are locked" (off) |
| Dim | "Your Mac then sends a short, encrypted message through the servers of Google, Apple or Mozilla, whichever your phone's browser uses. They learn that and when it was sent, not what it says. It never names a session, project or command." |
| Dim | "Before you turn this on for a work computer, check that your company allows it to contact these servers." |
| No encrypted connection | Box off. "This needs a private connection first. Turn one on above." |
| On, "Phone first" is set | "With 'Phone first', requests go to the computer while the phone is locked. To answer them on the phone, choose 'Both at once' on the Claude page." |
| On, nobody signed up | "On each phone: tap the profile name, then 'Notify when locked'." |
| On | For each phone: "Pixel: last sent 12 min ago", "Pixel: nothing sent yet", or "Pixel: Refused (403, BadJwtToken)"; button "Send a test" |
| Unticking | At once. "Off. The phones forget it the next time they open the deck." |

### 74.8 Safety and privacy

| Risk | Answer |
|---|---|
| A phone makes the Mac call an address of its choosing | Only the four hosts, only `https`, port 443, no redirects, a fixed request without any answer passed on |
| Someone reads the message on the way | Encrypted for the phone; besides, it says nothing |
| Someone reads the lock screen | Neutral text |
| Someone sends the phone false messages | They would need the private key and the registration, both only in `push.json`. The damage: a wrong "An agent needs you" |
| The worker changes the page | It has no handler for requests and no store. Its file comes from the Mac, over the encrypted connection |
| Too many messages | 74.5; a browser could otherwise take the permission away |
| A lost phone | It gets neutral messages until it is removed. Removing deletes the registration |
| The company's network blocks the servers | Error in the editor. Proxies that only the system knows aren't used |
| Notifications tell the makers when you work | Said before switching on. This is the price of the feature |

### 74.9 Rules

| Rule | Statement | Test |
|---|---|---|
| **94** | Nothing is sent outside before the switch is on and a phone has signed up, and then only to the four hosts | `TestRule94`, `internal/push`: at least 30 addresses (user names, other ports, `http`, similar names, IP addresses, redirects) |
| **95** | A message holds only its kind and a number, and all have the same length | `TestRule95`, `internal/push`: the receiver of the test decrypts; and the example of RFC 8291 |
| **96** | Signing up needs an encrypted connection and the switch | `TestRule96`, `internal/httpd` |
| **97** | Key and registrations are only in `push.json`, 0600, and go with the switch or the phone | `TestRule97`, `internal/store` and `cmd/deck` |
| **98** | The limits of 74.5. None to a phone whose deck is open | `TestRule98`, `internal/push`, with a changed clock |
| **99** | The worker has only the two listeners, keeps nothing and asks nothing | `TestRule99`, `web`: no `fetch`, `caches`, `indexedDB`, `importScripts`; `/sw.js` is named only in `push.js` |

**Rule 10** gets the three requests. **Rule 51** is unchanged: neither file belongs to the first load, and `push.js` alone names the worker. **Rule 37's** list of folders stays.

### 74.10 Sizes

| | Line |
|---|---|
| Binary | + 6 steps, as in 45.4 |
| First load, download | + 250 (63.1 allows 600) |
| `push.js`, `sw.js` | 1,500 and 600 |

### 74.11 Tasks

| Task | Owns | Needs | May run beside |
|---|---|---|---|
| **AA1** Message and sending | `internal/push/*` (types of its own) | nothing | Everything, from now on |
| **AA0** Contracts | `internal/model/*`, `internal/store/*`, `internal/brand/*`, `test/e2e/sizes_test.go` | Item 8 accepted | AA1 |
| **AA2** Servers, program, mock | `internal/httpd/*`, `cmd/deck/*`, `cmd/mockdeck/*` | AA0, AA1 | |
| **AA3** Phone | `web/extra/{push,sw,sheets}.js`, `web/phone/app.js`, `web/web_test.go` | AA2 | AA4, AA5 |
| **AA4** Editor | `web/admin/phones.js` and its styles | AA2 | AA3, AA5 |
| **AA5** End-to-end | `test/e2e/*` | AA2 | AA3, AA4 |

**No agent, coder or test contacts a real push service.**
- `internal/push` gets the check of the host and the HTTP client from its options. Tests put in a receiver of their own on 127.0.0.1.
- The program has a flag `-push-host 127.0.0.1:<port>`, accepted only together with `-fake`. It is then the only host allowed, over plain `http`.

**Checks**
- **AA1:** rules 94, 95, 98; the signature checked with the public key; each answer of 74.5; three phones, one of which never answers; `-race`.
- **AA2:** rules 96, 97; switched off with messages waiting; a phone removed; the connection switched; the program quits while one is being sent; log without address, key and text. Mock: `-push off|on|refused` (default `off`), signing up accepted and nothing sent.
- **AA3,** Chrome at 360×740: every text of 74.6, with stand-ins for the browser's three functions; allowed, refused, not decided; signing up fails; the registration changed; off on the Mac; "Alert when done" changed; plain Wi-Fi: no row. **One run with the real functions of Chrome on `localhost` up to showing a notification:** DevTools can deliver a message to a worker without any server. Signing up isn't tried, since it would contact Google.
- **AA4,** Chrome at 960 and 1400: every text of 74.7.
- **AA5:** `TestPush`: a stand-in phone with its own key signs up over TLS; a session needs an answer; the receiver gets one message after 20 s that decrypts to `need`, 1; none while the stream is open; switched off: the file is gone.

As in 61.5: misses go into the report. Stop only if the given code can't work, a check needs another file, or a call is blocked.

**Acceptance by the coordinator:** `make check && make e2e && make app`, sizes, rules 94 to 99, screenshots of both sheets and the editor's part. **It says in the report that nothing of this was tried with a real push service or phone.**

### 74.12 Hand check by the user

First ask your company, if this is a work computer. A private connection must be on.

| # | Do this | You should see |
|---|---|---|
| 1 | Editor, Phones, "Notifications": read the text, tick the box | "On each phone: …" |
| 2 | Phone: profile name, "Notify when locked", "Turn on", allow | "On." **If "couldn't sign up": note it, and which private connection you use.** With the own certificate this is the open question |
| 3 | "Send a test", lock the phone at once | "This is a test" within seconds. If not: what does the editor say beside the phone? |
| 4 | Tap it | The deck opens |
| 5 | Lock the phone, let Claude ask for something, wait 30 s | "An agent needs you" |
| 6 | Set to "Both at once": the same, then tap | The request opens and can be answered |
| 7 | Lock the phone, a task of a minute | "An agent has finished" |
| 8 | Deck open and visible, the same | No notification, only the alert in the deck |
| 9 | Leave it on for a day | **Too many, too few, too late?** Android's battery saver can delay them |
| 10 | Untick in the editor, open the deck | The row is gone |

**If step 2 or 3 fails with the own certificate,** untick it. Nothing else depends on it. The private network with Tailscale has a certificate every phone trusts and is the likelier way.

### 74.13 Left out, and why

| Left out | Reason |
|---|---|
| Names and details in the text | Lock screen |
| Approving from the notification | It would go past reading the request |
| Taking a notification back once it is settled | It would need a silent message, which Safari punishes |
| Services such as ntfy, Slack, Telegram | They could read the text or need an app |
| Holding requests longer because a phone could be called | 74.1 |
| iPhone before iOS 26 | 74.1 |
| A number on the icon | Only on iPhone, and one more thing to keep right |
| Knowing whether you sit at the Mac | It would need the system's idle time. The 20 s do most of it |
| Quiet hours | The phone has them |

### 74.14 What was checked

- **Read today:** Apple's page on sending web push, WebKit's article on iPhones, RFC 8030 section 5, RFC 8291 (derivation, limits, the example's values, what a push service sees), RFC 8292 section 2, and the public list of push hosts.
- **From the research notes, not read again:** Chrome's rules, iOS 26 without a manifest, reports that Apple refuses a made-up `sub` such as `.local`.
- **On this Mac:** that Go 1.27.3 has `crypto/hkdf`, `crypto/ecdh` and `crypto/ecdsa` with the functions named.
- **In our code:** that a page which is hidden ends its stream, so that "connected" means "visible"; how requests are released without a phone; how private files are kept; that the page's policy allows a worker of its own.
- **Not checked, only a real phone can show it:** whether a page with our own certificate can sign up at all; whether Google, Apple or Mozilla accept our messages; whether Apple accepts `https://example.com/`; how late messages come on a locked phone.
- **Not tried:** any contact with a push service.
- **Uncertain:** the host `jmt17.google.com` comes only from the public list, not from Google. If Chrome uses another one, signing up is refused with "invalid", and the list must grow.

---

## 75. Keyboard shortcuts, stored text and media keys

Item 10 of 45.2, the last design of this list. Nothing here is built yet. It may never be usable on this Mac: that depends on the company and on T1 (75.11).

### 75.1 Decisions in short

| Decision | Why |
|---|---|
| **A switch, off at first,** then macOS's own permission. Nothing asks for it by itself | With it the program could type into any app |
| **A phone names a key.** The shortcut or text stands on the Mac and is never sent to a phone | Rule 10 |
| **Shortcuts and text need `type` and an encrypted connection.** `type` isn't part of "Full control" | 45.3 |
| **Media keys need only `keys`,** also over plain Wi-Fi. This changes 40.2 | "Pause" does no more harm than "Mute", which `keys` already covers |
| Media keys are three more **system operations,** not a new kind | They then work in macros and templates as they are |
| **A text key must say in which app it may type** | Text in the wrong window is the real danger. "Any app" is possible, but has to be chosen |
| It checks before and between, and **says "sent", never "arrived"** | macOS doesn't tell whether an app took it |
| A shortcut is chosen with four buttons and a field, not recorded | A browser can't record ⌘W or ⌘Q; it would close |
| **"Copy text" stays** and is the way without a permission | One paste by hand, works on every Mac |
| "Send a prompt" stays as in section 65 | A waiting hook is safer than typing into a terminal |

### 75.2 What macOS requires

**System calls,** all public, through cgo

| Call | For | Permission | Said in |
|---|---|---|---|
| `CGPreflightPostEventAccess` | May we send keys? Asks nobody | None | SDK header: "Checks whether the current process already has event synthesizing access" |
| `CGRequestPostEventAccess` | Asks macOS to ask the user | Shows a dialog | Header: "potentially prompting". **Called only by the button in the editor** |
| `CGEventCreateKeyboardEvent`, `CGEventSetFlags`, `CGEventKeyboardSetUnicodeString`, `CGEventPost` | Sending | **Yes.** Without it nothing happens, and no error comes | Header; research notes |
| `+[NSEvent otherEventWithType:…]` (system-defined, subtype 8) and `CGEventPost` | Media keys | Assumed the same. Reports differ | `ev_keymap.h`: play 16, next 17, previous 18 |
| `TISCopyCurrentKeyboardLayoutInputSource`, `UCKeyTranslate` | Which key gives "p" on this keyboard | None. Main thread only | Header; notes |
| `IsSecureEventInputEnabled` | Is a password field active, in any app? | None. "Not thread safe": main thread | Header |
| `CGEventSourceFlagsState` | Are ⌘, ⇧, ⌥ or ⌃ held on the Mac? | None | Header |

**Other facts**
- The permission is in System Settings, Privacy & Security: "Accessibility" up to macOS 26 (this Mac: 26.7.3), "Device Control and Data Access" in 27.0 to 27.2, "System & App Protection Override" from 27.3. From 27.3 macOS shows a sign while an app controls others.
- The answer of `CGPreflightPostEventAccess` may stay as it was until the program starts again (reports).
- A text event carries about 20 characters; more is dropped (reports, not Apple).
- Whether a password field blocks sent keys isn't settled. We refuse in any case.

**Signing.** macOS ties the permission to the signature.
- **Today's builds are signed "ad hoc".** I read it from the present app: its requirement is a checksum of exactly this build. So **every new build loses the permission.** The entry in System Settings still looks switched on; it has to be removed and added again.
- With a signing certificate of the user's own, made once, the requirement names the certificate, and the permission should last over new builds. Several projects report this; it isn't tried here.
- **Only the app counts, not the loose files in `bin`.** Started from a terminal, macOS may ask about the terminal instead. This item is used with `build/Sidekey.app`.

### 75.3 Contracts

**What exists today:** the names `input.keys` and `input.text` in the model, and the refusal "Not available in this version" for both. Nothing else.

```go
// model
const ConfigVersion = 11 // the step from 10 adds "input": {"on": false}
const MayType = "type"   // in Rights(), not in FullControl()
Settings.Input InputSettings `json:"input"` // {On bool `json:"on"`}

ActInputKeys, ActInputText // now allowed; need `type`
Action.Keys  string `json:"keys,omitempty"`  // input.keys: "cmd+shift+p"
Action.Enter bool   `json:"enter,omitempty"` // input.text: Return at the end
// Action.Text for input.text; Action.App for both: only while this app is in
// front, "*" for any. Required for input.text, optional for input.keys.

OpMediaPlay, OpMediaNext, OpMediaBack = "media.play", "media.next", "media.back" // of `system`; need `keys`

type InputStatus struct { // GET /admin/input
	On      bool   `json:"on"`
	Allowed bool   `json:"allowed"`
	Asked   bool   `json:"asked"`  // since the program started
	Pane    string `json:"pane"`   // the name in System Settings of this macOS
	Stable  bool   `json:"stable"` // signed with a certificate, not ad hoc
}

// platform
CanInput() bool
AskInput()
SendKeys(ctx context.Context, keys, app string) error
SendText(ctx context.Context, text string, enter bool, app string) error
SendMedia(op string) error
```
- **`keys`:** any of `cmd`, `shift`, `alt`, `ctrl` in this order, then one key: a visible character in lower case, or `return tab space delete forwarddelete escape left right up down home end pageup pagedown f1` to `f20`. A character needs `cmd`, `alt` or `ctrl`; plain letters are what text keys are for.
- **`text`:** 1 to 2,000 characters. Refused: control characters but line break and tab, reversing and zero-width characters. **A line break only with `enter`:** "A line break presses Return. Turn on 'Press Return at the end' to allow it."
- **`KeyView`:** `ref` stays empty. The automatic picture of a shortcut is its signs, "⌘⇧P"; of a text key the new symbol `keyboard`. No text and no `app` in the layout.
- **On an unencrypted connection** the Mac leaves `type` out of the rights it tells the phone. Such keys then look unavailable without a line of code on the phone.
- **Templates** (section 72): `input.keys` and `input.text` come switched off, with everything shown.

**Errors,** each with its text on the key

| Error | Text |
|---|---|
| Switch off, or no permission | "Not allowed on this Mac" |
| Another app in front | "Only in iTerm" (its name) |
| Password field active | "A password field is active" |
| Screen locked | "The Mac is locked" |
| ⌘, ⇧, ⌥ or ⌃ held for more than 1 s | "A key is held on the Mac" |
| Another app comes to the front while typing | "Stopped. Another app came forward" |
| The keyboard has no such key | "Not on this keyboard" |
| Another text is being typed | "Still typing" |
| Not encrypted | "Needs an encrypted connection" |

### 75.4 Sending (`internal/osx/input`)

**Before every key, in this order:** switch, `CanInput`, front app (`com.apple.loginwindow` means locked), the app the key names, password field, held keys.

| Part | How |
|---|---|
| Shortcut | The key code is looked up at each press: characters through the present layout, others fixed. Modifiers down, key down, key up, modifiers up, all with the right flags, 8 ms apart |
| Text | Pieces of at most 20 UTF-16 units, never through the middle of a character. Down and up for each, then 8 ms. A line break and a tab are sent as their keys |
| Between two pieces | Same app still in front, no password field, not quitting. Else it stops |
| At the end, with `enter` | 30 ms, checks again, Return |
| Media | Down and up of the one key |
| One at a time | For the whole program |

- 2,000 characters take about 2 s. A press answers when all is sent; it has the usual limit for requests, so longer texts would not fit.
- All calls for layout and password field run on the main thread.
- **`CGEventPost` stands behind one small function.** In a test program it stops the test at once (`testing.Testing()`), so no test can ever send a key. Everything before it is tested with a stand-in that notes the events.

### 75.5 The editor

**Settings page,** new part "Keyboard"

| State | Text and buttons |
|---|---|
| Always | Tick box "Let keys type and press shortcuts" (off) |
| Dim | "%NAME% can then press keys in any app of this Mac, and only the shortcuts and texts that you write here. macOS asks for its permission as well. On a work computer, ask your company first." |
| On, not allowed | "macOS doesn't allow it yet." Button "Ask macOS". Below: "Or add %NAME% in System Settings, Privacy & Security, Accessibility." (the name for this macOS) |
| Asked, still not allowed | Also: "If you have just allowed it, quit %NAME% and open it again. If it is listed and switched on, remove it there and add it again: a new version counts as another program." |
| Allowed | "On." |
| Allowed, signed ad hoc | "On. This lasts until the next version of %NAME%. Then remove it in System Settings and add it again." |
| Not started as an app | "Open %NAME% as an app for this, not from a terminal." |

**Phones page,** sixth right `type`: "Press shortcuts and type stored text"; short "type"; dim "Only what you have written in the editor. Only over an encrypted connection." "Tick all" leaves it out.

**Layout page,** library under "Actions": "Play or pause", "Next track", "Previous track", "Shortcut", "Type text"

| Kind | Fields |
|---|---|
| Shortcut | Four buttons ⌘ ⇧ ⌥ ⌃, a field "Key" (one character) or a list of named keys; "Only in" ("Any app", then the apps) |
| Type text | "Text" (several lines); "Press Return at the end"; "Only in" ("Choose where it may type", "Any app", the apps). Hold is on by itself when Return is |
| Dim under "Text" | "Don't store passwords here: the text is in your configuration. In a terminal, Return runs what was typed." |
| Dim, while not usable | "Not usable yet. See Settings, 'Keyboard'." |

- New symbols: `keyboard`, `play`, `track-next`, `track-back`.
- "Type text" without a chosen app isn't saved yet, like an address without a value.

**On the phone** nothing is new: the keys look and work like all others. A key without the right, the switch or the permission shows as unavailable or says why.

### 75.6 Safety

| Risk | Answer |
|---|---|
| Text goes into the wrong window | "Only in", checked before, between and before Return. **What can't be checked:** which window or field of that app has the focus |
| Return runs something in a terminal | Only with the tick, with hold, and the sentence above |
| A password field is active | Refused |
| A phone types what it wants | It can't. Rule 79 |
| Two phones at once | One after the other; the second is told "Still typing" |
| A lost phone | It can press what is stored, if it has `type`. Removing it ends that at once |
| Someone listens on the Wi-Fi | `type` works only encrypted |
| Stored text is read | It is in `config.json`, which only this user can read, not in the layout, stream or log. The log names the key's ID and the result |
| A program on the Mac uses us to type | It would need the editor's token or a paired phone's key |
| Company rules or its security program object | Then the permission isn't given, or the program is reported. **That is why it is asked first** |

### 75.7 Rules

| Rule | Statement | Test |
|---|---|---|
| **100** | Nothing asks for the permission but the button in the editor | `TestRule100`, `internal/httpd` with the fake platform: every other route and every press; and only one place in the code names the request |
| **101** | Nothing is sent without the switch, the permission, the right and, for shortcuts and text, an encrypted connection | `TestRule101`, `internal/actions` and `internal/httpd`: all combinations |
| **102** | The checks of 75.4 come before the first key and between all pieces | `TestRule102`, `internal/osx/input`, with a stand-in that changes the state after each piece |
| **103** | Exactly the stored text or shortcut is sent, whole characters, nothing more | `TestRule103`, same place: emoji, accents, 20, 21 and 2,000 characters; four keyboard layouts as prepared data |
| **104** | Stored texts and shortcuts reach no phone and no log | `TestRule104`, `cmd/deck` |
| **105** | No test sends a key | `TestRule105`, `internal/osx/input`: the last function refuses in a test program |

Rules 38 and 79 get the new kinds. Rule 90's test asks for the decision above.

### 75.8 Sizes

| | Line |
|---|---|
| Binary | + 8 steps, as in 45.4 |
| First load, download | + 250, for four symbols (63.1 allows 400) |
| On demand | 0 |

### 75.9 Building with a certificate of one's own

**`packaging/build.sh`:** `codesign --sign "${SIGN:--}"` in place of `--sign -`. Without `SIGN` nothing changes. With it, the script then reads the requirement and stops if it still is a checksum: "Signed, but not with a lasting identity".
- Use: `make app SIGN="Sidekey Local"`.
- **Only the user does this,** and macOS will ask for the keychain. No agent sets `SIGN`, and none runs `security` or opens a keychain. The coder tests only the way without it and reads the other.

**Making the certificate,** by the user, once: Keychain Access, menu Keychain Access, Certificate Assistant, "Create a Certificate…"; name "Sidekey Local", "Self-Signed Root", type "Code Signing". Nothing else is changed; it needs no trust setting. **On a work computer, ask first.**

### 75.10 Tasks

| Task | Owns | Needs | May run beside |
|---|---|---|---|
| **AB1** Sending, and the build script | `internal/osx/input/*` (own errors and types), `packaging/build.sh` | nothing | Everything, from now on |
| **AB0** Contracts | `internal/model/*`, `internal/store/*`, `internal/platform/*`, `internal/template/*`, `web/shared/symbols.js`, `test/e2e/sizes_test.go` | Item 9 accepted | AB1 |
| **AB2** Servers, program, mock | `internal/native/*`, `internal/macro/system.go`, `internal/actions/*`, `internal/httpd/*`, `cmd/deck/*`, `cmd/mockdeck/*` | AB0, AB1 | |
| **AB3** Editor, and the look on the phone | `web/admin/*`, `web/web_test.go` | AB2 | AB4 |
| **AB4** End-to-end | `test/e2e/*` | AB2 | AB3 |

**For all:** never call the sending functions or `CGRequestPostEventAccess`, never open System Settings, never change a privacy setting or the volume. `CGPreflightPostEventAccess` may be called: it only reads. The program is started only with `-fake`.

**Checks**
- **AB1:** rules 102, 103, 105; the layout of this Mac is read once and gives a key for "p"; `go vet`; the built binary names no function beyond 75.2 (`nm`).
- **AB0:** version 10 becomes 11; each refusal of 75.3; a template with both kinds.
- **AB2:** rules 100, 101, 104; each error's text; quitting while a text is typed; the fake platform notes what would be sent. Mock: `-input off|no|asked|ok|adhoc|terminal` (default `off`).
- **AB3,** Chrome at 960 and 1400: every text and field; signs of all four modifiers; a character that is Shift plus another. On the phone at 360×740: the new keys in four styles, unavailable without the right and over plain Wi-Fi.
- **AB4:** `TestInput`: with `-fake`, over TLS with `type`: a text is noted exactly; over plain Wi-Fi, without the right and with the switch off it is not.

As in 61.5: misses go into the report. Stop only if the given code can't work, a check needs another file, or a call is blocked.

**Acceptance by the coordinator:** `make check && make e2e && make app`, sizes, rules 100 to 105, screenshots of the part "Keyboard" in all states and of both panels. The report says that no key was ever sent.

### 75.11 Hand check by the user

**T1 first. If it fails, stop here;** everything else of the program is unaffected.

| # | Do this | You should see |
|---|---|---|
| **T1** | On a work computer ask IT first. Then System Settings, Privacy & Security, Accessibility: +, choose `build/Sidekey.app`, switch it on | **Note: refused, asks for an administrator, or just works** |
| 2 | Start the app. Editor, Settings, "Keyboard": tick | "On. This lasts until the next version …" If not: quit and open again |
| 3 | A key "Play or pause", with music playing | It pauses. **Note which app reacts** |
| 4 | Phones page: give `type` to a phone with an encrypted connection. A key "Shortcut" ⌘⇧P only in your editor | The palette opens there; with another app in front "Only in …" |
| 5 | "Type text" with an accent and an emoji, only in TextEdit | Exactly this text. **Note missing or doubled letters** |
| 6 | The same in your terminal, without Return | It stands there and isn't run |
| 7 | Click a password field, tap the key | "A password field is active" |
| 8 | Lock the Mac, tap the key | "The Mac is locked" |
| 9 | A new build: `make app`, start | "macOS doesn't allow it yet." Remove the entry and add it again |
| 10 | Optional: make the certificate (75.9), `make app SIGN=…`, allow once more, build again | **Does the permission stay?** |

### 75.12 Left out, and why

| Left out | Reason |
|---|---|
| Free typing from the phone | Not decided (40.4 #2) |
| Typing as a step of a macro | It would come under `macros` and go past `type` |
| Pasting instead of typing | It has to read and restore the clipboard, which macOS now guards |
| Mouse, scrolling, holding a key | Another tool |
| Recording a shortcut | 75.1 |
| What is playing now | No public way for all apps |
| Typing through AppleScript | The same permission and one more |
| Choosing the window or field | Would need reading other apps' contents |
| Limiting text by window title | Same |

### 75.13 The order of what is left

**Now running:** Y0, AA1. **Built:** Y1, Y1b, Y2a, Z1.

| Step | Tasks | Side by side | Then |
|---|---|---|---|
| **At any time** | AB1 | Beside everything | |
| 1 | Y2 | alone | |
| 2 | Y3 | alone | |
| 3 | Y4, Y5, Y6 | all three | **Accept item 6** |
| 4 | Z0 | alone | |
| 5 | Z2 | alone | |
| 6 | Z3, Z4, Z5 | all three | **Accept item 7** |
| 7 | O0 | alone | |
| 8 | O1, O2 | both; O2's two routes last, once O1 is in | |
| 9 | O3, O4, O5 | all three | **Accept item 8** |
| 10 | AA0 | alone | |
| 11 | AA2 | alone; needs AA1 | |
| 12 | AA3, AA4, AA5 | all three | **Accept item 9** |
| 13 | AB0 | alone | |
| 14 | AB2 | alone; needs AB1 | |
| 15 | AB3, AB4 | both | **Accept item 10** |

- **26 tasks, AB1 counted.** A contracts task (Y0, Z0, O0, AA0, AB0) always waits for the acceptance before it: it raises the configuration version, which the end-to-end tests of the finished item hold fast.
- **In every item** the servers come before pages, because the mock belongs to them.
- **After each acceptance** the user gets the next build. Items 6, 7 and 8 are useful without any outside condition; 9 waits for a real phone, 10 for T1.
- **If something must give:** item 10 first, then 9. Both depend on things nobody here can test. Nothing else needs them.
- Rulings on notes are collected at each acceptance. Only what blocks a task comes earlier.

### 75.14 What was checked

- **Read in this Mac's SDK:** the headers for all calls of 75.2 but the sending ones' pages, the key numbers, the numbers of the media keys, and what the headers say about threads and prompts.
- **Read here:** how the app is built and signed, and its present requirement (a checksum); what exists of the two reserved kinds; the platform interface; the version of macOS.
- **From the research notes, not read again:** the names of the page in newer macOS versions, about 20 characters per event, the kept answer of the permission, reports on self-made certificates.
- **Not tried, on purpose:** sending any key, asking for the permission, System Settings, any certificate.
- **Not known:** whether this company allows it; whether media keys need the permission; whether a certificate of one's own keeps it; whether a sent shortcut reaches every app; how a loose binary started from a terminal is treated; whether sending works while the phone's page is what woke the program.

---

## 76. Follow-ups 41

### 76.1 Decisions in short

| # | Decision |
|---|---|
| 1 | **The reasons get the screen to themselves.** After "Deny with a reason", the body, "Deny" and "Approve" go away until the user goes back. The arrow at the top left goes back. The button "Back" is dropped. This settles A1, A3 and A6 |
| 2 | **Sideways, before the tap:** "Deny with a reason" and "Answer at computer" stand side by side, with the "Always" rules below them. This applies only when reasons are stored |
| 3 | **A list that goes on says so:** a bar "2 more choices" or "9 more reasons" at its lower edge. A tap scrolls |
| 4 | An open screen takes changed reasons at once |
| 5 | The key's list has two groups, each with its own line of text: hold to send, tap to copy |
| 6 | The editor's reason field is a box of two rows. A line break in it becomes a blank |
| 7 | **`internal/`, `cmd/` and `test/` don't change** |
| 8 | Two tasks side by side: **Y4b** (phone) and **Y5b** (editor). Then item 6 is accepted |

**Addition to 60.1:** the measure is for texts that must stay on one line, and for single words. A text that may wrap can take a second line. It is a miss only if a word is split or a line is clipped.

### 76.2 A: the phone

| Note | Ruling |
|---|---|
| 1 | Fixed. The arrow is deaf for 400 ms after each change, and so is every answer. A double tap on it ends on the choices |
| 2 | Fixed by decisions 2 and 3 |
| 3 | Fixed by decisions 1 and 3 |
| 4 | Fixed: `update` takes `{ items, reasons }`. After "This reason no longer exists" the list renews itself through the stream. If no reason is left, the usual choices come back |
| 5 | Fixed by decision 5 |
| 6 | Gone, there is no such button any more |
| 7 | Fixed: `complain` becomes `say`, which remembers the real label |
| 8 | Wrapping is fine, see the addition to 60.1. Both hold notes get a shorter text. A reason of 200 characters takes about 3 lines sideways in the new view |
| 9 | Accepted, and it must stay so |
| 10 | (a), (b) and (d) accepted. (c) changes: an early release now says "Hold to send" there too |

**The phone's own back gesture** still closes the whole screen, also from the reasons. The request goes on waiting. Accepted.

**One more, found while reading:** a second quick tap on the bar "n more lines" can land on an option of a question, because the bar vanishes at the end. The same 400 ms guard now covers it. Nothing changes to the eye.

### 76.3 `web/extra/approval.js`

**1.** In `mountApproval`, after `let list = items;`:
```js
  let texts = reasons; // the stored reasons, as last heard
```

**2.** In `show`, beside `let guard;`:
```js
    let why = false; // the reasons have the screen
```

**3.** After `button`:
```js
    // What lies under the finger has changed: every answer is deaf for 400 ms.
    const hush = () => {
      clearTimeout(guard);
      ap.dataset.guard = 'moved';
      guard = setTimeout(() => ap.removeAttribute('data-guard'), 400);
    };
```

**4.** `whole` leaves out what the bar covers. Its last line becomes:
```js
      return a.top >= b.top - 1 && a.bottom <= b.bottom - rest.offsetHeight + 1;
```

**5.** The arrow and the body's bar:
```js
    const back = press(el('button', { class: 'ap-back', type: 'button', 'aria-label': 'Back' }, symbol('back', 24)), {
      enabled: () => ap.dataset.guard !== 'moved',
      onTap: () => (why ? turn(false) : close()),
    });
```
```js
    const more = press(el('div', { class: 'ap-more', hidden: true }), {
      onTap: () => {
        hush();
        body.scrollBy(0, body.clientHeight);
      },
    });
```

**6.** `offer`, `usual` and the old `extra` go. In their place:
```js
    const rules = item.truncated ? [] : item.always.map(always);
    const because = item.kind === 'plan' ? 'Keep planning, with a reason' : 'Deny with a reason';
    const ask = button({ class: 'ap-why' }, { onTap: () => turn(true) }, because);
    const desk = button({ class: 'ap-desk' }, { onTap: () => send('Sent to the computer', 'release') }, 'Answer at computer');
    // Says that the list goes on, while it does.
    const rest = press(el('div', { class: 'ap-more', hidden: true }), {
      onTap: () => {
        hush();
        extra.scrollBy(0, extra.clientHeight - rest.offsetHeight);
      },
    });
    const extra = el('div', { class: 'ap-extra' });
    const title = el('h1', {}, item.title);
```
In `ap`, `el('h1', {}, item.title)` becomes `title`.

**7.** Directly after `ap`:
```js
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
      reach();
    }
    function turn(on) {
      why = on;
      hush();
      fill();
    }
    // Shows the bar while a choice lies below it. Without reasons there is none.
    function reach() {
      const bar = rest.hidden ? 0 : rest.offsetHeight + 8; // with the gap above it
      const below = extra.scrollHeight - extra.clientHeight - extra.scrollTop - bar;
      rest.hidden = !ap.hasAttribute('data-reasons') || below <= 4;
      if (rest.hidden) return;
      const end = extra.getBoundingClientRect().bottom - rest.offsetHeight + 1;
      const n = [...extra.querySelectorAll('button')]
        .filter((node) => node.getBoundingClientRect().bottom > end).length;
      rest.textContent = `${n} more ${why ? 'reason' : 'choice'}${n === 1 ? '' : 's'}`;
    }
    extra.addEventListener('scroll', reach, { passive: true });
```

**8.** The rest of `show`:
```js
    const sizes = new ResizeObserver(() => {
      measure();
      reach();
    });
```
- Beside `me.count`: `me.refill = () => turn(why);`
- After `root.replaceChildren(ap)`, the call `sync()` becomes `fill()`. The line that sets `guard` stays as it is.
- After `sizes.observe(body)`: `sizes.observe(extra);`

**9.** `update`:
```js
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
```

**Why the shown reasons are detached on each fill:** a reason changed in the editor while a finger is on it must not be sent on release. The user would be sending a text they had not read.

### 76.4 `web/extra/approval.css`

At the end of the file, after the landscape block, in this order:
```css
/* With stored reasons. The list says when it goes on. */
.ap[data-reasons] > .ap-extra { scroll-padding-bottom: 44px; }
.ap-extra .ap-more { position: sticky; bottom: 0; border-radius: 0; background: var(--bg); }
@media (orientation: portrait) {
  .ap[data-reasons] > .ap-extra { max-height: 36dvh; }
}
@media (orientation: landscape) {
  .ap[data-reasons] > .ap-extra { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); grid-auto-rows: max-content; }
  .ap[data-reasons] .ap-extra button { padding: var(--s2); font-size: 14px; line-height: 18px; }
  .ap-extra :is(.ap-always, .ap-more) { grid-column: 1 / -1; }
}
/* The reasons have the screen until one is tapped, or the arrow. */
.ap[data-why] { display: flex; }
.ap[data-why] > :is(.ap-where, .ap-reason, .ap-body, .ap-more, footer) { display: none; }
.ap[data-why] > .ap-extra { display: flex; flex: 1; margin: 0; max-height: none; }
.ap[data-why] .ap-extra button { padding: var(--s2) var(--s3); font: var(--t-body); text-align: left; }
```
- `max-content` for the rows is needed. Otherwise the height limit may press rows down to 48 px and clip a text of two lines.
- `look.css` stays as it is.

**What should come out** (calculated from text widths, for the coder to measure):

| View | Before the tap | Reasons |
|---|---|---|
| 640×360, one rule | 112 px of 144: all three whole, no bar | 3 of 3 whole; of 12, about 4 whole and the bar |
| 480×360, one rule | 130 px of 144: all whole. "computer" needs 95 % of its room | the same |
| 360×740, one rule | 160 px: all whole | 3 of 3; of 12, about 10 whole and the bar |
| Two rules or more | "Deny with a reason" and "Answer at computer" whole, the bar for the rest | – |

### 76.5 `panels.js`, `sheets.js`, `session.js`, `app.js`

**`web/phone/panels.js`:**
```js
// A button that acts only after a hold.
export function holdButton(kind, label, onHold, onEarly) {
  return button(`${kind} hold`, label, { onHold, onEarly }, el('span', { class: 'fill' }));
}
```
In `panel`:
```js
    later(fn, ms) {
      const timer = setTimeout(fn, ms);
      timers.push(timer);
      return timer;
    },
```
In place of `complain`:
```js
const said = new WeakMap(); // for a node with a message: its label and the timer

// Shows a message in place of the label, for 3 s unless told otherwise.
export function say(own, node, message, ms = 3000) {
  const label = node.firstChild;
  const { word, timer } = said.get(node) ?? { word: label.textContent };
  clearTimeout(timer);
  label.textContent = message;
  said.set(node, {
    word,
    timer: own.later(() => {
      label.textContent = word;
      said.delete(node);
    }, ms),
  });
}
```

**`web/extra/sheets.js`:** import `say` in place of `complain`; "Disconnect this phone" calls `say`. The chooser:
```js
export function mountChooser(root, {
  sessions, send, follow, close, buzz,
}) {
  let busy = false;
  const row = (session) => {
    const run = async () => {
      busy = true;
      try {
        const reply = await (session.canFollow ? follow : send)(session);
        say(own, node, reply.message || (session.canFollow ? 'Sent' : 'Copied'));
        own.later(close, 1200);
      } catch (error) {
        busy = false;
        say(own, node, error.message);
      }
    };
    const node = session.canFollow
      ? holdButton('row', session.name, () => {
        if (busy) return;
        buzz('hold');
        run();
      }, () => {
        if (!busy) say(own, node, 'Hold to send', 1200);
      })
      : button('row', session.name, { enabled: () => !busy, onTap: run });
    node.append(el('span', { class: 'dim' }, session.project));
    return node;
  };
  const note = (text) => el('p', { class: 'note' }, text);
  const waits = sessions.filter((s) => s.canFollow);
  const others = sessions.filter((s) => !s.canFollow);
  const own = panel(root,
    waits.length > 0 && [note('Hold to send. Claude starts at once.'), waits.map(row)],
    waits.length > 0 && others.length > 0 && note('Tap to copy. Paste it in the session.'),
    others.map(row),
    !sessions.length && note('No sessions'));
  return own;
}
```
If no session waits, the list is as it was before item 6, without a note.

**`web/extra/session.js`:** the note 'Hold a prompt to send it. Claude starts at once.' becomes 'Hold to send. Claude starts at once.' Nothing else.

**`web/phone/app.js`:** after `ordered`:
```js
  const asked = (first) => ({ items: ordered(first), reasons: data.approvals.reasons ?? [] });
```
`openApproval` passes `...asked(id), act: net.act, close, now: net.now, buzz`. `arrived` calls `approval.layer.handle.update(asked(approval.first))`.

### 76.6 B: the editor

| Note | Ruling |
|---|---|
| 1 | Fixed: a box of two rows, code below |
| 2, 3, 4 | Accepted. An emoji counting as two only makes the editor a little stricter |
| 5 | **Changed for safety.** If the waiting hook is there and the version is too old or unknown, "On." isn't shown and the sentence says to turn it off. An older Claude may not know that this hook runs beside it, and may then wait for it |
| 6 | **Can't happen.** The server counts every hook of ours, the waiting one too, as "installed" (`isOurs` in `internal/hookfile/hookfile.go` looks for `/hook/v1/`, which its address also holds). If only the waiting hook is left, the page says "Claude is connected" and offers "Turn off" twice. The upper one takes everything out, after which "Show what will be added" is back. No change |
| 7, 9 | Accepted |
| 8 | Accepted, also the sentence that shows twice after a 409 |
| 10 | Accepted. Hooks off with the waiting hook there can't occur, see 6. The other states are covered by the server's tests |

**`web/admin/macros.js`,** in `reasonItem`:
```js
    const box = area({ rows: 2, maxlength: 200 });
    // A reason is one line: a break that is typed or pasted becomes a blank.
    box.addEventListener('input', () => {
      if (!/[\n\u2028\u2029]/.test(box.value)) return;
      const at = box.selectionEnd;
      box.value = box.value.replace(/[\n\u2028\u2029]/g, ' ');
      box.setSelectionRange(at, at);
    });
```
`typed(reason, 'text', 'Reason', box, …)` takes `box` in place of `line({ maxlength: 200 })`. The listener must be added before `typed` is called, so that `typed` reads the cleaned text.

**`web/admin/follow.js`:**
```js
const TOO_OLD_ON = `${TOO_OLD} Turn it off, or Claude may wait after every answer.`;
```
In `render`:
```js
    tooOld.textContent = waits ? TOO_OLD_ON : TOO_OLD;
    on.hidden = !waits || !known;
```

### 76.7 C and D: servers, contracts, tests

**All accepted, no change.** Remarks:

| Note | Remark |
|---|---|
| C1 | Right: the stream adds what each phone may see |
| C2 | Right: the user sees what they sent |
| C4 | Right. The phone offers it only with `canFollow`; whoever waits can take a prompt at any time |
| C5 | Fine. On 404 the phone looks whether the request is still listed, and otherwise says "Answered at the computer" |
| C7 | Prompt names are labels of keys, so they belong to the layout. **Rule 83 means the texts of prompts.** Those never leave the Mac |
| C8 | Right, see D2 |
| D1 | A `Message` never comes from a phone, so the broker need not refuse it with `interrupt`. The rarer line breaks U+2028 and U+2029 do no harm in a reason; the editor now turns them into blanks |
| D2 | Right. A reason says more than "The user skipped this question". The phone doesn't offer it for questions |
| D3, D4 | Fine |

### 76.8 Tasks

Both side by side, on top of `cec9e09`. The coder decides nothing. As in 61.5, whatever misses a measure goes into the report with numbers and a screenshot. **Stop only if** the given code can't work, a check needs another file, or a tool call is blocked. The standing rules for agents apply; no real Claude or Codex session.

**Y4b, phone. Owns:** `web/extra/{approval,session,sheets}.js`, `web/extra/approval.css`, `web/phone/{app,panels}.js`. Does 76.3 to 76.5.

| Line | Value |
|---|---|
| `approval.js` | 4,500 (was 4,300) |
| `approval.css` | 1,950 |
| `sheets.js`, `session.js` | 1,950 and 2,234 |
| First load, download | 26,500 (was 26,358) |
| `web/extra` together | 28,600 |

Checks in Chrome with the mock. States it can't make are mounted directly with made-up requests, as `pixonly.mjs` does:

| # | Check |
|---|---|
| 1 | **Without reasons nothing changes:** the 12 states of A9, pixel for pixel against `6fcf092` |
| 2 | Before the tap: 0 to 3 "Always" rules × tool, plan, Codex, truncated, in 360×640, 360×740, 390×844, 412×915, each sideways, 360×480, 480×360, 320×568. With one rule on a real phone all choices are whole and there is no bar. In every other case each choice is whole, or the bar is there with the right number |
| 3 | The reasons with 1, 3 and 12, one of 200 characters, in the same views: the arrow in view; the bar until the end, gone at the end; every reason can be brought fully into view; no word split |
| 4 | Two taps 100, 150 and 300 ms apart on "Deny with a reason", the arrow, a reason, both bars: at most one answer is sent, and never "Answer at computer" or "Approve". On the arrow: the choices show and the screen stays open |
| 5 | Reasons changed, one deleted, all deleted, first one added, while the screen is open, in both views; also while a finger is on a reason: nothing is sent on release |
| 6 | A reason that is gone on the Mac: the message shows, the buttons work again |
| 7 | "Always" with two and three rules: a tap on one partly under the bar brings it into view; a hold on it does nothing until it is whole |
| 8 | Body half read, reasons opened, back: "Approve" stays locked until the end was seen. Body read, then the same: it is unlocked |
| 9 | Phone turned sideways and back in both views. Two requests one after another: the second starts with the usual choices |
| 10 | A question has neither reasons nor the bar in the list |
| 11 | The key's list: only waiting sessions, only others, both, none; early release, hold, error, two errors within 3 s, an error right after an early release: the name always comes back |
| 12 | "Disconnect this phone" with an error twice within 3 s |
| 13 | All again with `--font` set to Arial for 2 and 3. `make check` |

Screenshots for the coordinator, in Matte Graphite and Matte Paper: before the tap with one and with three rules, upright (360×740) and sideways (640×360); reasons with 3 and 12, both ways; the key's list with both groups.

**Y5b, editor. Owns:** `web/admin/{macros,follow}.js`. Does 76.6. `web/admin` has no line of its own; the binary stays within item 6's line of 9,963,426.

| # | Check, Chrome at 960 and 1400 |
|---|---|
| 1 | All three examples can be read in full, without scrolling |
| 2 | Enter, and a pasted text of three lines: blanks instead, the caret stays where it was, the saved text is the shown one. Undo and redo |
| 3 | A text of 200 characters; an emptied stored reason; a new one: messages as before |
| 4 | "Follow-ups" on with a version that is too old, unknown, and new enough. If the mock can't make a version, answer `GET /admin/claude` in the page's test |
| 5 | Projects and prompts look as before. `make check` |

Screenshots: the tab with the three examples, and "Follow-ups" on with a version that is too old.

**Then the coordinator accepts item 6** as in 65.10, with the screenshots above in place of the older ones of the approval screen. **Next: Z0,** as in 75.13.

**The hand check of 65.11, row 7, gets one sentence:** "The arrow at the top left goes back to the choices."

### 76.9 What was checked

- **Read in the code as built (`cec9e09`):** `approval.js` and `.css`, `session.js`, `sheets.js`, `panels.js`, `press.js`, `dom.js`, the parts of `app.js` that open and update the screen, `macros.js`, `follow.js`, `claude.js`, the hook routes in `internal/httpd/admin.go`, `internal/hookfile/hookfile.go`, `internal/claudecli/install.go`.
- **B6:** `inspect` and `isOurs` count any command with `127.0.0.1:<port>/hook/v1/`; the waiting hook's address begins with it.
- **Who uses `complain`:** only `sheets.js`, twice. The changed notes appear in no test.
- **Text widths** calculated on this Mac in the system font and Arial: at 14 px "Deny with a" 75, "computer" 62, "Keep planning," 96; at 16 px both new notes under 260 of 328.
- **Not checked:** the code of this section hasn't run, not even for its syntax. The heights in 76.4 are calculated; no browser was used. The new lines are estimates from today's sizes. That an older Claude would wait for the hook is a precaution, not something I saw.
- I changed no file, started no agent and contacted no service.

---

## 77. Acceptance of item 6: follow-ups to an agent

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `63ac1dd`, 27 December 2026, as 65.10 and 76.8 ask. The commit also holds what has landed of items 7 and 9 without being used yet (Z1, AA1).

| Check | Result |
|---|---|
| `make check` | exit 0, 30 packages ok |
| `make e2e`, three times | ok each time (43 s) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | 9,930,962 bytes of 10,485,760 (item 5 ended at 9,897,890; the line of this item is 9,963,426) |
| First load | 26,426 bytes to download (line 26,500, limit 32,768); 71,408 of source of 83,968 |
| On-demand files | `approval.js` **4,560 (line 4,500: 60 over)**, `approval.css` 1,891 (1,950), `sheets.js` 1,861 (1,950), `session.js` 2,224 (2,234); 28,226 together (line 28,600, limit 40,960) |

Rules 79 to 83 each have their numbered test (`internal/httpd`, `internal/follow`, `internal/claudecli`, `cmd/deck`). The recording of rule 48 gained one block, "deny with a reason", in its eight permission files (96 lines added, none removed; checked with `git diff`).

**What I looked at**, made by Y4b, Y4c and Y5b with the final code:
- **The approval screen** (`/private/tmp/claude-502/s/858612263311/scratchpad/Y4/shots-final/`): before the tap with one and with three "Always" rules, upright and sideways, in Matte with Graphite and Paper — sideways "Deny with a reason" and "Answer at computer" stand side by side with the rule below, and three rules show the bar "3 more choices"; the reasons with 3 and with 12, both ways, with the arrow at the top left, the whole width, and the bar "2 more reasons" or "8 more reasons" until the end. No choice is cut through its text in these views, and no text lies on another.
- **The editor** (`/private/tmp/claude-502/s/858612263311/scratchpad/Y5/shots/` and `shots-final/`): the tab "Reasons" and the part "Follow-ups" in its three states.

**Checks that the coders ran and I did not repeat:** without stored reasons the approval screen is pixel for pixel what it was before this item (48 pictures; one differs by one level in 18 pixels on round corners, which the old page shows between two of its own runs); 462 double taps on "Deny with a reason", the arrow, a reason and both bars never sent a second answer and never "Answer at computer" or an approval; reasons changed, deleted or added while the screen is open, also under a finger; the key's list in every mix of sessions; the editor's tab and part in every state at two sizes; `TestReason` and `TestFollow`, which lets a plain shell run the waiting hook's command from a temporary settings file, ten times each.

**A coordinator's choice, for the planner to confirm or correct** (Y4c): `.ap[data-why] > .ap-extra { align-self: stretch; }` in `approval.css`. With the styles of 76.4 alone, a short list of reasons used only a column of 286 px at the right of a sideways screen, because the landscape rule `align-self: end` still applied.

**What misses a measure or is left for polish, accepted for now as 61.6 says:**
1. `approval.js` is 60 bytes over its line of 4,500.
2. (Y4b) The bar "n more choices" covers part of a choice in some views: a rule shows 31 % at 360×640 with three rules, 42 to 50 % at 844×390, 21 % at 360×480 and 23 % for a plan at 480×360; elsewhere a thin strip shows above the bar like an empty button (360×480 with two rules; 12 reasons sideways).
3. (Y4b) A rule that looks whole can ignore the first hold when 4 px of it lie under the bar (640×360 and 480×360 with two or three rules). Letting go scrolls it into view, and the next hold works.
4. (Y4b) Tapping the bar alone never shows some of 12 reasons whole sideways; scrolling by finger does.
5. (Y4b) The list's bar looks like plain text, unlike the bar "n more lines" of the body.
6. (Y4b) At 360×480, for a plan or a Codex request with two or three rules, the bar covers the last 4 px of "Answer at computer"; 76.4 expected both main choices whole. At 480×360 the list has 112 px, not 130, and a plan needs 148 with "Keep planning, with a reason" on four lines.
7. (Y5b) A reason of 200 characters needs 170 px and the box shows 60, so it scrolls inside the box; Enter twice stores two blanks; a real paste of Windows line endings was not tried, only Chrome's text insertion.
8. (Y4) The examples and the two notes take a second line on narrow views, which 76.1's addition to 60.1 allows.

The copy for the user's hand check (65.11, with the sentence of 76.8) is `bin/deck-follow`.

**Nothing here was tried with a real Claude or Codex, or on a real phone.** Whether a hook on `Stop` that waits really wakes an idle Claude session, what the terminal shows meanwhile, what Esc does, and whether Claude acts on the text or only shows it, is step 1 of the hand check (65.2, 65.13). If it fails, the waiting hook is turned off; reasons and copying are not affected.

---

## 78. Follow-ups 42

### 78.1 Decisions in short

| # | Decision |
|---|---|
| 1 | Y4c's `align-self: stretch` is **right and stays** |
| 2 | **The bar covers what isn't whole.** It grows from the last whole choice to the lower edge, and looks like the body's "n more lines". No half choice and no strip shows while the list rests at its start or after a tap on the bar |
| 3 | A tap on the bar brings the first choice that wasn't whole to the top |
| 4 | On low upright screens the two main choices stand side by side, as they do sideways |
| 5 | The editor's reason box grows with its text, in browsers that can do it |
| 6 | **Found while reading, important for item 9:** without a connected phone, Claude's list of sessions isn't read at all. Notifications would then rest on hooks alone. AA2 changes that (78.5) |
| 7 | The watcher's look once a second goes. The program tells it when a deck opens or closes |

**Two small tasks, now:** **Y4d** (phone, one line in the editor) and **AA1b** (`internal/push`). They may run side by side and beside Z0 and Z2.

### 78.2 A and B: the approval screen

| Note | Ruling |
|---|---|
| A1 | Confirmed. The line moves into the rule above it, see 78.3 |
| A2 | Accepted. New line for `approval.js`: 4,800 |
| B1 | Fixed by decision 2 |
| B2 | Fixed: a rule is either whole or under the bar, except in the middle of scrolling by finger. There, the present behaviour stays |
| B3 | Fixed by decision 3 |
| B4 | Fixed by decision 2 |
| B5, 360×480 | Fixed by decision 4: the pair needs 52 px in place of 104 |
| B5, 480×360 | Fine: 148 of 152 px fit. With more rules the pair stays whole and the bar takes the rest |
| B6 | Accepted, thank you |

**What it costs:** when only a small part of a choice would fit, the bar is up to about 100 px high. While a finger scrolls, a choice appears at the lower edge only once it is whole. Both are better than half a rule.

### 78.3 Code

**`web/extra/approval.js`**

**1.** `rest` becomes:
```js
    // Says that the list goes on, while it does, and covers what isn't whole.
    let hop = 0; // from the top of the list to the first choice that isn't whole
    const label = el('div', { class: 'ap-more' });
    const rest = press(el('div', { class: 'ap-rest', hidden: true }, label), {
      onTap: () => {
        hush();
        // A choice higher than the list is read page by page.
        extra.scrollBy(0, hop > 1 ? hop : extra.clientHeight - rest.offsetHeight);
      },
    });
```
Further down, inside `if (!item.truncated && …)`, there is another `const label`. It lies in its own block and stays as it is.

**2.** `reach` becomes:
```js
    // Shows the bar while a choice lies below. It reaches up to the last whole one,
    // but is at least 44 px high, with 8 px above. Without reasons there is none.
    function reach() {
      const bar = rest.hidden ? 0 : rest.offsetHeight + 8; // with the gap above it
      const below = extra.scrollHeight - extra.clientHeight - extra.scrollTop - bar;
      rest.hidden = !ap.hasAttribute('data-reasons') || below <= 4;
      if (rest.hidden) return;
      const { top, bottom } = extra.getBoundingClientRect();
      const boxes = [...extra.querySelectorAll('button')].map((node) => node.getBoundingClientRect());
      const ends = boxes.filter((b) => b.top >= top - 1 && b.bottom <= bottom - 51).map((b) => b.bottom);
      rest.style.height = `${ends.length ? bottom - Math.max(...ends) : 52}px`;
      const covered = boxes.filter((b) => b.bottom > bottom - rest.offsetHeight + 1);
      hop = covered[0].top - top;
      label.textContent = `${covered.length} more ${why ? 'reason' : 'choice'}${covered.length === 1 ? '' : 's'}`;
    }
```
`covered` is never empty: more than 4 px lie below, so the last button ends under the edge. `whole`, `fill`, `turn` and the rest stay as they are.

**`web/extra/approval.css`:** everything from `/* With stored reasons.` to the end of the file becomes:
```css
/* With stored reasons. The list says when it goes on. */
.ap[data-reasons] > .ap-extra { scroll-padding-bottom: 52px; }
.ap-rest { position: sticky; bottom: 0; flex: none; padding-top: var(--s2); background: var(--bg); }
.ap-rest .ap-more { display: grid; place-content: center; height: 100%; }
@media (orientation: portrait) {
  .ap[data-reasons] > .ap-extra { max-height: 36dvh; }
}
/* Where height is short, the two main choices stand side by side. */
@media (orientation: landscape), (max-height: 560px) {
  .ap[data-reasons] > .ap-extra { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); grid-auto-rows: max-content; }
  .ap[data-reasons] .ap-extra button { padding: var(--s2); font-size: 14px; line-height: 18px; }
  .ap-extra :is(.ap-always, .ap-rest) { grid-column: 1 / -1; }
}
/* The reasons have the screen until one is tapped, or the arrow. */
.ap[data-why] { display: flex; }
.ap[data-why] > :is(.ap-where, .ap-reason, .ap-body, .ap-more, footer) { display: none; }
.ap[data-why] > .ap-extra { display: flex; flex: 1; align-self: stretch; margin: 0; max-height: none; }
.ap[data-why] .ap-extra button { padding: var(--s2) var(--s3); font: var(--t-body); text-align: left; }
```

**`web/admin/macros.css`,** after the rule for `textarea`:
```css
/* The box of a reason grows with its text, where the browser can do that. */
.macros .m-items textarea[rows="2"] {
  min-height: 60px;
  field-sizing: content;
}
```

**What should come out** (calculated):

| View | At the start |
|---|---|
| 640×360, one rule | As now: all whole, no bar |
| 640×360, three rules | The pair whole, below it the bar "3 more choices", about 100 px high |
| 844×390, three rules | The pair and the first rule whole, "2 more choices" |
| 360×640, three rules | The pair and the first rule whole, "2 more choices" |
| 360×480, one rule | All whole, no bar, also for a plan |
| 640×360, 12 reasons | Four whole, "8 more reasons". One tap: the fifth is at the top |

### 78.4 C: the editor

| Note | Ruling |
|---|---|
| 1 | Changed: the box grows, see above. Where a browser can't do that, it scrolls inside as now |
| 2 | Accepted. Blanks at the end do no harm |
| 3 | Accepted. Two places are no matter; the text is right in every case |
| 4 | Accepted. A column that scrolls at 700 px of height is normal |

### 78.5 D: rulings for AA2

| Note | Ruling |
|---|---|
| 1 | Right. All messages have the same length, which is what rule 95 asks |
| 2 | **Confirmed, both.** Otherwise the second request of the day would stay silent |
| 3 | **Decided:** `State` is first called once the roster has been read, see step 2 below |
| 4 | Confirmed. "Needs you" is about now, not about news. What starts a message is still only a new moment |
| 5 | Confirmed |
| 6 | **Changed:** `Look` in place of the look once a second, see 78.6 |
| 7 | The texts are fine. The editor shows them behind the name: "Pixel: No answer" |
| 8 | Confirmed. For the limit of tests see step 5 |
| 9 | Confirmed. An app started from the Finder doesn't normally have `HTTPS_PROXY`. If it is set, the user wants the proxy, and that sees only the name of the push service |
| 10 | Confirmed. **`SenderOptions.Key` is a function:** it returns nil while notifications are off |

**Why the reading of the roster must change.** `poller.run` in `cmd/deck/claude.go` reads only while a phone is connected. A phone to be notified is locked, so it isn't connected. Without hooks nothing would ever be noticed. With hooks, "waiting at the computer" would often stand after the user has answered there, because the roster is what clears it. The 20 s would then not keep needless messages away.

**What AA2 does, in addition to 74:**

**1. Reading the roster for a locked phone.** "Someone is signed up" means: the switch is on and `push.json` holds at least one registration.

| Situation | Roster is read |
|---|---|
| A phone is connected | As today |
| None connected, nobody signed up | Never, as today |
| None connected, someone signed up | At the program's start, 1 s after hook events, and when the last phone leaves |
| The same, and hooks are off, or a session is neither `idle`, `done` nor `failed` | Also every 30 s (`pollAway`) |

In code: `poller` gets `away func() bool` beside `phones`. In all three places `p.phones() > 0` becomes `p.phones() > 0 || p.away()`. `pollRoster` returns 0 for "no timer", and `run` then sets none. The program calls `poller.refresh()` once at the start and after each registration or change of the switch.

**2. `State`** is called in `publishSessions`, inside `hub.Update`, after the sessions are complete, and **only if `a.table.RosterState()` isn't `off`**. The first call is then the start with everything known. A roster that can't be read counts as read; otherwise nothing would be sent for someone who uses only Codex.

**3. `Look`** is called at the end of `phonesChanged`, after each registration and its removal, and after the switch.

**4. Not slowed down by macOS:** `keepAwake` also counts "someone is signed up and a session isn't `idle`". Otherwise macOS may delay the 20 s by minutes while nobody is connected. The Mac may still go to sleep. The reason text in `shell_darwin.m` stays.

**5. Tests:** one a minute for each phone, counted together for `/api/push/test` and `/admin/push/test`. Else 409 `conflict`: "Wait a minute before the next test". Delay 5 s from the phone, 0 from the editor.

**6. Locks:** `Phones`, `Online` and `Gone` are called without the watcher's lock and may take the hub's and the store's. `State` takes only the watcher's.

**7. "Last sent" isn't stored.** After a restart it is empty.

**Further checks for AA2:** the table of step 1 with a changed clock; no read while nobody is signed up; a session that is already waiting at the start gives no message, also when the first read takes 5 s; answered at the computer within 20 s, with and without hooks: no message; two tests from two places within a minute.

**Changes for AA4** (74.7):

| Text | Becomes |
|---|---|
| "Pixel: nothing sent yet" | "Pixel: nothing sent since %NAME% was started" |
| New, dim, below the text about the company | "While your Mac sleeps, nothing is sent." |

### 78.6 `internal/push/watcher.go`

```go
// Look makes Run look at the phones again. Call it when a deck is opened or
// closed, and when a registration or the switch changes. It never blocks.
func (w *Watcher) Look() { w.signal() }
```
- The constant `look` goes, and in `step` the variable `holds` with its loop and the `sooner(now.Add(look))`.
- The comment of `Options.Online` gets: "Call Look when it changes."

Without this, a locked phone would cost one wake-up a second for as long as a finished session is listed.

### 78.7 Tasks

The coders decide nothing. As in 61.5, whatever misses a measure goes into the report with numbers and a screenshot. **Stop only if** the given code can't work, a check needs another file, or a tool call is blocked. The standing rules for agents apply.

**Y4d, phone. Owns:** `web/extra/approval.js`, `web/extra/approval.css`, `web/admin/macros.css`. Beside Z0, Z2 and AA1b. It must be done before Z4, which owns `web/admin/*`. It needs nothing of Z3's files.

| Line | Value |
|---|---|
| `approval.js`, `approval.css` | 4,800 and 2,050 |
| `web/extra` together | 28,600, as before |
| First load, binary | Unchanged: 26,500 and 9,963,426 |

| # | Check, Chrome with the mock, the views of 76.8 |
|---|---|
| 1 | Without reasons, pixel for pixel as in `63ac1dd` |
| 2 | 0 to 3 rules × tool, plan, Codex, truncated: at the start each choice is whole or not to be seen at all. The number on the bar is the number of those not seen. "Answer at computer" is whole in every view |
| 3 | 3 and 12 reasons, one of 200 characters: **only by tapping the bar** each reason is whole at least once, and the end is reached |
| 4 | A reason higher than the list (200 characters, 480×360, with `--font` set to Arial): the taps don't get stuck |
| 5 | Every visible rule takes the first hold, at the start and after each tap on the bar |
| 6 | Scrolling slowly by finger up and down: no flicker at the end of the list, the bar neither jumps back nor stays |
| 7 | The double taps of 76.8 #4, on the bar at three heights. Turning the phone. Reasons changed while open |
| 8 | Keyboard: Tab goes through all choices, the focused one is visible |
| 9 | Editor at 960 and 1400: a reason of 200 characters is readable without scrolling in its box; the box shrinks again; prompts look as before |
| 10 | 2 and 3 again in Arial. `make check` |

Screenshots in Matte Graphite and Paper: one and three rules at 640×360, 360×640 and 360×480; 12 reasons at 640×360 at the start, after one tap and at the end.

**AA1b, notifications. Owns:** `internal/push/*`. Beside everything. Does 78.6.

| # | Check |
|---|---|
| 1 | The tests of rule 98 with `Look` in place of the waiting second |
| 2 | A deck open for 100 ms, with `Look` at both changes: what was there counts as seen |
| 3 | With a finished session and a locked phone, `step` names no time to look again |
| 4 | `-race`, `make check` |

**The coordinator** accepts both with their reports and the screenshots; no `make e2e` is needed for them alone, the next acceptance runs it. **The order of 75.13 stays.** The build `bin/deck-follow` remains good for the hand check.

### 78.8 What was checked

- **Read as built:** `approval.js` and `approval.css` at `e666176`, `macros.js` and `macros.css`, all four files of `internal/push`, the roster poller, `publishSessions`, `phonesChanged` and `keepAwake` in `cmd/deck`, `internal/sessions/table.go`, the stream functions of `internal/hub`, the use of the macOS activity.
- **Looked at:** Y4b's and Y4c's pictures of the choices upright and sideways, of the reasons sideways, and of the bar's edges.
- **Decision 6:** the poller asks `phones() > 0` in all three places where it could read, and the start of the program asks for no read. The table clears "waiting at the computer" by the roster or by a later event of the session.
- **`bar` and the end of the list:** the test for the end takes the bar's height off, so a bar that grows can't keep itself alive. Thought through, not run.
- **`style.height` from a script:** other pages set styles the same way (`widgets.js`, `layout.js`), so the page's policy allows it.
- **Not checked:** the code of this section hasn't run. Heights are calculated from Y4b's numbers and pictures. How often macOS would delay the 20 s without step 4 wasn't measured, nor what a read every 30 s costs in battery. `field-sizing` wasn't tried in a browser here.
- I changed no file, started no agent and contacted no service.

---

## 79. Acceptance of item 7: the script key

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `8dd982a`, 27 December 2026, as 68.9 asks. The commit also holds the polish of the approval screen (Y4d, section 78) and what has landed of item 9 without being used yet (AA1, AA1b).

| Check | Result |
|---|---|
| `make check` | exit 0, 30 packages ok |
| `make e2e`, three times | ok each time (43 s) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | **9,997,090 bytes** of 10,485,760. Item 6 ended at 9,930,962; the line of this item is 9,980,114. **16,976 over the line.** 488,670 are left to the limit; items 8 to 10 are planned with 19 steps (311,296). Open for the planner |
| First load | 26,426 bytes to download (line 26,560, limit 32,768); 71,415 of source of 83,968 |
| On-demand files | `widgets.js` **6,657 (line 6,550: 107 over)**, `widgets.css` 2,372 (2,600), `approval.js` 4,794 (4,800); 29,323 together of 40,960 |

Rules 84 to 88 each have their numbered test (`cmd/deck`, `internal/script`, `internal/macro`, `internal/httpd`). The recording of rule 48 is unchanged by this item.

**What I looked at**, made by Z3 and Z4 with the final code:
- **The phone** (`/private/tmp/claude-502/s/858612263311/scratchpad/Z3/shots/`): the page "Scripts" in the four styles with Graphite, and the states `bad`, `old`, `failed`, `long`, `empty` and without the right in Matte. The key follows the usage widget: the first line large, a bar, the other lines, the label or an error or the age at the end; the lamp is red, green or blue and never orange; a failed run keeps the last good content pale with "Exit code 1".
- **The editor** (`/private/tmp/claude-502/s/858612263311/scratchpad/Z4/shots/ok-1x1-1400x900.png`): the panel of a script key with its two dim texts, "Folder", "Runs", "Test", the preview of the key and "Output".

**Checks that the coders ran and I did not repeat:** the key in all states, sizes and four looks at three window sizes, with six lines of 80 characters and words of 80 characters; hold, early release, the four refusals, the right taken away and given back (52 checks); the editor's fields, the test with every prepared output, the starters word for word, undo, the 17th key, a command of 10,000 characters; the editor's preview against the phone's key in 48 combinations; `TestScript` ten times, and broken in two ways.

**No command of a script key was run on this Mac but by tests,** with short commands the tests wrote themselves in temporary folders. The three starters' commands were run by the planner once, reading only (68.12).

The copy for the user's hand check (68.10) is `bin/deck-script`.

**A coder's addition, for the planner to confirm or correct** (Z3): `.key .facts { pointer-events: none; }` in `widgets.css`. Without it a finger that lands on a widget's text loses its `touchend` when the key redraws under it, the deck believes the finger is still down, and page changes wait for the next touch. For a script key with "Hold to run" this is the normal path, since the lamp turns blue while the finger is down.

**What misses a measure, accepted for now as 61.6 says. Cut on the size of a real phone, so it goes back to the planner as one list:**

| Text | Where | Needs / worst share |
|---|---|---|
| "Printed too much" | last line of a script key one cell wide | 90 px, 124 % |
| "Too many presses" | the same | 94 px, 130 % |
| "Not allowed on this phone" (a refused tap) | the same | 136 px, 188 % |
| "This key no longer exists" (a refused tap) | the same | 130 px, 179 % |

Keys two cells wide show all four whole. All other texts of ours on a script key need at most 85 %.

**Notes not ruled on.**

Z0: 1. A command over 10,000 characters gets "Enter a script", the shell step's message for both empty and too long. 2. "Too many script keys" comes at `.action.type` of the 17th key in the file's order.

Z2: 3. `ref` of a script key is its `every` as a text, "" for only on a tap (68.4 and 71.2 B2 need it; 68.3 said empty). 4. A phone without `macros` gets an empty `widgets` event with a new `rev` each time an output changes. 5. The automatic symbol of a script key is `run`; the editor's grid shows `terminal` (Z4). 6. The test route answers `{view, exitCode, out, err}`; "at most 200 lines" keeps the first 200 of each output. 7. Text lines lose spaces and tabs only. 8. The stream now starts with five events; six test files that read the first events follow.

Z3: 9. The two-row main line applies to script keys of every size from 72 px of height. 10. A key that runs only on a tap and isn't in `items` yet shows "Waiting" for a moment. 11. A script key ignores touches just after the page moved by itself; a refused tap vibrates and leaves the lamp alone; `busy` shows nothing. 12. With `@state ok` the lamp of an old value stays green. 13. On low keys the second printed line is left out whole, so "Commits today" shows the number and the label.

Z4: 14. Leaving the panel drops the test's request, which ends the run on the Mac; a command that does something when tapped would be cut off. 15. The result stays after the command is edited, until the next test. 16. A failed test shows only "Exit code 1" in the preview, since a test has no earlier good run. 17. The test request has its own limit of 40 s in `api.js`. 18. `look.js` exports `loadLooks()` for the preview. 19. The mock doesn't enforce the save rules for script keys; the server's refusals were answered from Chrome.

Z5: 20. "Not without a phone" is checked by order and by the command noting whether the test had begun to connect the phone. 21. The key with `sleep` has its 30 s from the tap to the quit; that gap is milliseconds in practice.

Y4d (approval screen, section 78), all ten checks but one pass: 22. After the last tap on the bar the choice at the top is cut through or shows as a strip, because the list is held at its end. 23. At 320×568 with three rules the last rule looks whole but ignores the first hold: `reach` hides the bar when 4 px or less lie below, while `whole` allows only 1 px (7 of 146 holds, all with three rules). 24. After the last tap there is no bar back up. 25. The bar can be 106 px high at rest and 151 px while scrolling at 320×568. 26. Chrome 159 knows `field-sizing`: the reason's box grows from 60 to 170 px and shrinks back.


---

## 80. Follow-ups 43

### 80.1 Decisions in short

| # | Decision |
|---|---|
| 1 | **The reserve is drawn now** (task P1). It should give back about 245,000 bytes, and all later lines get room |
| 2 | Its form: the page files are only packed with `gzip`, by the Makefile. **No tool, no new dependency, no changed page.** Plain `go build` still works without it |
| 3 | Narrow script keys use shorter words, as Git does with `SHORT` |
| 4 | `.facts { pointer-events: none }` is **right and stays** |
| 5 | **The list of choices gets pages in place of scrolling,** if reasons are stored. This settles D1 to D4 together. It replaces decisions 2 and 3 of 78.1 |
| 6 | A test in the editor runs to its end when the panel is left |

**Three small tasks, now, side by side and beside O0:** **P1**, **Z6**, **Y4e**. Z6 must be done before O3 and O4.

### 80.2 A: the binary

**Why now:** with the old plan about 177,000 bytes would be left, if nothing passed its line. Items 8 to 10 bring many page files, and those count about a third once packed. Doing it later means doing it under pressure.

| | Bytes |
|---|---|
| Page files today, 50 of them | 378,732 |
| Each packed with `gzip -9` | 127,953 |
| Expected gain, in whole steps | about 245,760 |
| Expected size of today's program | about 9,751,330 = **B** |

**Lines from here on.** B is what P1 measures on `1d508b7` with its own change, not the estimate.

| After | Steps, new (old) | Line | With the estimate |
|---|---|---|---|
| P1 | | 9,767,714 | |
| Item 8 | 6 (5) | B + 98,304 | 9,849,634 |
| Item 9 | 8 (6) | B + 229,376 | 9,980,706 |
| Item 10 | 9 (8) | B + 376,832 | 10,128,162 |
| Left to the limit | | | 357,598 |

- One step more for each item, two for item 9, as experience shows.
- **If a program at an acceptance has more than 10,240,000 bytes,** I get a size task before anything else is added.
- The limit of 10,485,760 stays.

**Task P1, the code**

`web/embed.go` gets as its first line `//go:build !packed`, then a blank line. Otherwise it stays.

New `web/packed.go`:
```go
//go:build packed

package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io"
	"io/fs"
	"path"
	"strings"
)

// The files of FS as "make pack" writes them: each one packed by gzip, with .gz
// added to its name. Only the released program is built this way.
//
//go:embed packed
var files embed.FS

const packedDir = "packed"

// FS holds the same files as in a build without the tag, under the same names.
// Use fs.ReadFile and fs.ReadDir: a file can't be opened.
var FS fs.FS = unpacked{}

type unpacked struct{}

func (unpacked) Open(name string) (fs.File, error) {
	return files.Open(path.Join(packedDir, name))
}

func (unpacked) ReadFile(name string) ([]byte, error) {
	data, err := files.ReadFile(path.Join(packedDir, name+".gz"))
	if err != nil {
		return nil, err
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func (unpacked) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := files.ReadDir(path.Join(packedDir, name))
	for i, e := range entries {
		entries[i] = entry{e}
	}
	return entries, err
}

// entry is a file under its own name.
type entry struct{ fs.DirEntry }

func (e entry) Name() string { return strings.TrimSuffix(e.DirEntry.Name(), ".gz") }
```

`Makefile` (add `pack` and `test-packed` to `.PHONY`; recipe lines start with a tab):
```make
WEB_DIRS  := shared phone extra admin setup

# The page files as they are, only packed, so that the program is smaller.
pack:
	@rm -rf web/packed
	@for d in $(WEB_DIRS); do \
	  mkdir -p web/packed/$$d || exit 1; \
	  for f in web/$$d/*; do gzip -9 -n -c $$f > web/packed/$$d/$${f##*/}.gz || exit 1; done; \
	done

test-packed: pack
	go vet -tags packed ./web
	go test -count=1 -tags packed -run '^TestPacked$$' ./web
```
- `build` depends on `pack`, and its `go build` gets `-tags packed`.
- `check` gets `test-packed` at the end.
- `clean` also removes `web/packed`. `.gitignore` gets `/web/packed/`.

New `web/packed_test.go` with the tag `packed`, `TestPacked`: for each of the five folders, `fs.ReadDir(FS, dir)` has exactly the names on the disk, and `fs.ReadFile(FS, name)` gives exactly the bytes on the disk. An unknown name gives an error.

**What stays the same:** `internal/httpd/static.go`, what a phone receives, byte for byte, and its ETags. Tests, `go run` and the mock use the unpacked files.

**The rule "no build step" keeps its meaning:** nobody has to build pages to change them, and nothing is translated, joined or shortened.

**If two agents run `make build` in the same folder at the same moment,** one of them can fail over the missing folder `web/packed`. Then run it once more; it isn't a fault.

### 80.3 B: messages on narrow keys

Shorter words rather than a second row: a second row would push out a line of the user's own text.

**`web/extra/widgets.js`,** before `script`:
```js
// Shorter words for a narrow key.
const BRIEF = {
  'Printed too much': 'Too much',
  'Too many presses': 'Too fast',
  'Not allowed on this phone': 'Not allowed',
  'This key no longer exists': 'Key is gone',
  'Not connected': 'Offline',
};
const brief = (text, key) => (key.w === 2 ? text : BRIEF[text] ?? text);
```
- In `script`, the last line: `line('small', view.error ? brief(view.error, key) : (old ? age(since) : key.label))`
- In `draw`: `if (note) lines[lines.length - 1] = line('small', brief(note, key));`

"Not connected" wasn't in the list. It can come when the connection breaks during a tap, and needs 78 of 72 px.

| Word | Needs, of 72 px | In small views, of 63 |
|---|---|---|
| "Not allowed" | 62 (85 %) | 98 % |
| "Key is gone" | 60 (83 %) | 96 % |
| "Too much" | 51 | fits |
| "Too fast" | 42 | fits |
| "Offline" | 35 | fits |

### 80.4 C: the other notes

| Note | Ruling |
|---|---|
| C1 | **Confirmed.** The key takes the touch, not a line that may vanish. It holds for all widgets |
| C2 | Accepted. New line for `widgets.js`: 6,850, with 80.3 |
| C3 | Confirmed. 68.3 was wrong, 68.4 and 71.2 count |
| C4 | Fine. The helper needn't know more than it checks |
| 1 | Accepted. Nobody writes 10,000 characters there by chance |
| 2, 3, 5 to 11, 13 | Accepted |
| 4 | Accepted. The event is empty; it tells only that something changed |
| **12** | **Changed:** green only while the value is current. In `script`: `(view.state === 'ok' && !old && 'ok')`. Red stays red |
| **14** | **Changed:** stopping a command halfway is worse than letting it end. In `web/admin/script.js`, `destroy` no longer calls `request?.abort()`. Its comment becomes "A run goes on without its panel, as after a tap. The Mac ends it after 30 s." Until then another test gets "A test is still running". Closing the editor still ends the run |
| 15 to 21 | Accepted |
| 26 | Fine |

### 80.5 D: the approval screen

**Why pages:** a list that scrolls stops where its content ends, not where a choice begins. Each repair so far moved that fault to another place. With pages there is no half choice, no hold that does nothing, and the bar is always 44 px high at the same spot. The lists are short: at most 12 reasons and a few rules.

| Note | With pages |
|---|---|
| 1 | Every page starts and ends with a whole choice |
| 2 | One limit, half a pixel. If it doesn't fit, there is a second page |
| 3 | The last page's bar says "Back to the first" |
| 4 | Always 44 px |

**What it costs:** a swipe on the list does nothing, and there is some empty space above the bar. **Without reasons nothing changes,** there the list scrolls as before.

**`web/extra/approval.js`**

**1.** `whole` no longer needs the bar. Its last line becomes:
```js
      return a.top >= b.top - 1 && a.bottom <= b.bottom + 1;
```

**2.** `hop`, the outer `label` and `rest` become:
```js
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
```

**3.** In `fill`, `reach();` becomes:
```js
      from = 0;
      page();
```

**4.** `reach` and the line that adds it as a listener for `scroll` go. In their place:
```js
    function page() {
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
    }
```

**5.** In the `ResizeObserver`, `reach();` becomes `page();`.

**`web/extra/approval.css`:** from `/* With stored reasons.` up to, but without, `/* The reasons have the screen` it becomes:
```css
/* With stored reasons the list has pages, and a bar that leads on. */
.ap[data-reasons] .ap-extra .ap-more { height: 44px; min-height: 0; padding: 0; color: var(--dim); font: var(--t-strip); text-align: center; }
@media (orientation: portrait) {
  .ap[data-reasons] > .ap-extra { max-height: 36dvh; }
}
/* Where height is short, the two main choices stand side by side. */
@media (orientation: landscape), (max-height: 560px) {
  .ap[data-reasons] > .ap-extra { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); grid-auto-rows: max-content; }
  .ap[data-reasons] .ap-extra button { min-height: 44px; padding: var(--s2); font-size: 14px; line-height: 18px; }
  .ap-extra :is(.ap-always, .ap-more) { grid-column: 1 / -1; }
}
```
The rest of the file stays.

**What should come out** (calculated):

| View | Pages |
|---|---|
| One rule, every view of a real phone | One page, no bar |
| 640×360, three rules | The pair; then one rule on each page, because each takes two lines |
| 640×360, 12 reasons | Four on the first page, four or fewer on the others |
| 360×740, 12 reasons | About ten, then the rest |

**Accepted from the start:** a rule of five lines or more on a low view can be higher than a page. It then has the page to itself and the list scrolls, as it does without reasons.

### 80.6 Tasks

The coders decide nothing. As in 61.5, whatever misses a measure goes into the report with numbers and a screenshot. **Stop only if** the given code can't work, a check needs another file, or a tool call is blocked. The standing rules for agents apply.

**P1, size. Owns:** `Makefile`, `.gitignore`, `web/embed.go`, `web/packed.go`, `web/packed_test.go`. Does 80.2.

| # | Check, in a copy of `1d508b7` with this change |
|---|---|
| 1 | `make check`, `make e2e`, `make app`; `git status` names no packed file |
| 2 | The size of `bin/deck`. **Report it as B.** Line 9,767,714 |
| 3 | From a program built with and one without the tag, both started with `-fake` in temporary folders and on free ports: each file of the phone, the editor and the setup page has the same bytes and the same ETag, with and without gzip |
| 4 | `go build ./...` and `go test ./web` work after `make clean` |
| 5 | A page file is deleted from the copy, then `make build`: it is no longer in the program |
| 6 | Two builds one after the other are byte for byte the same |
| 7 | The time from start to the first answer, both programs, ten times. Only reported |

**Z6, script key. Owns:** `web/extra/widgets.js`, `web/admin/script.js`. Does 80.3 and notes 12 and 14. Lines: `widgets.js` 6,850.

| # | Check, Chrome with the mock |
|---|---|
| 1 | The five messages on keys 1×1, 1×2, 2×1 and 2×2 in the views of 60.1, normal and Arial: short on narrow keys, full on wide ones, none cut |
| 2 | The editor's preview shows the same words as the phone |
| 3 | `@state ok` and an old value: no green lamp. `@state bad` and old: red. A fresh one: green |
| 4 | A test is started and the panel left at once: the run ends by itself, checked with a stand-in for the answer or a Go test's short command. Back in the panel, a second test meanwhile: "A test is still running". No error in the console |
| 5 | Git, Sessions, usage and clock look as before. `make check` |

**Y4e, approval screen. Owns:** `web/extra/approval.js`, `web/extra/approval.css`. Does 80.5. Lines: 4,800 and 2,050.

| # | Check, Chrome with the mock, the views of 76.8 |
|---|---|
| 1 | Without reasons, pixel for pixel as in `1d508b7`; the list there still scrolls |
| 2 | 0 to 3 rules × tool, plan, Codex, truncated, and 1, 3 and 12 reasons, one of 200 characters, **on every page:** each choice is whole or not there; the number is right; the bar is 44 px high and at the same place; all choices appear exactly once from the first page to the last |
| 3 | "Back to the first" shows the first page again |
| 4 | **Every rule on every page takes the first hold,** also at 320×568 with three rules |
| 5 | Two taps 100, 150 and 300 ms apart on the bar and on each choice: never an answer from a tap that was meant for the bar, never two answers |
| 6 | Turning the phone on the second page; reasons changed, deleted, added while on the second page; back with the arrow and in again |
| 7 | The list doesn't redraw without end: `page` runs at most three times after opening and after turning |
| 8 | Keyboard: Tab reaches the bar, Enter turns the page |
| 9 | 2 and 4 again in Arial. `make check` |

Screenshots, Matte Graphite and Paper: three rules at 640×360 and 360×640, each page; 12 reasons at 640×360, first, second and last page.

**The coordinator** accepts Z6 and Y4e with their reports and screenshots. For P1 it repeats `make check`, `make e2e` and `make app`, then writes the lines of 80.2 with the measured B. **The order of 75.13 stays.** Whoever takes the next item's web files starts after Z6.

### 80.7 What was checked

- **Read as built at `1d508b7`:** `widgets.js` and `.css`, `approval.js` and `.css`, `web/admin/script.js`, `internal/httpd/script.go` and `static.go`, `web/embed.go`, the Makefile, the places that use `web.FS`, all messages in `internal/script` and those a tap can get.
- **Measured:** all page files as they are and packed one by one; the sections of `deck-follow` and `deck-script`; the packages the program links. `compress/gzip` is already among them.
- **`loadStatic`** uses only `fs.ReadFile` and `fs.ReadDir`, so the packed form suits it without a change.
- **Widths** of the short words calculated on this Mac at 11 px, in the system font and Arial.
- **Looked at:** Z3's pictures of the refused taps and errors, and Y4d's of the choices at 640×360.
- **Not checked:** none of this code has run, and nothing was built. The gain of 245,760 and the table of pages are calculated. How long unpacking takes at the start wasn't measured; I expect a few milliseconds.
- I changed no file, started no agent and contacted no service.

---

## 81. The packed build is in: lines from here on

Added by the coordinator, not the planner.

**P1 of 80.6** is built (`53dc180`) and repeated by me in a `git archive` copy of that commit: `make check` exit 0 (30 packages and the packed test), `make e2e` ok (44 s), `make app` exit 0 with `codesign --verify --deep --strict` accepting the bundle.

**B = 9,749,426 bytes**, measured by the coder on `1d508b7` with the change and again by me. Without the tag the same code is 9,997,090: the gain is 247,664 (80.2 estimated 245,760). `web/packed` holds 50 files with 127,475 bytes, from 378,732.

| After | Line (80.2, with the measured B) |
|---|---|
| P1 | 9,767,714 (met: 18,288 under) |
| Item 8 | B + 98,304 = **9,847,730** |
| Item 9 | B + 229,376 = **9,978,802** |
| Item 10 | B + 376,832 = **10,126,258** |
| Left to the limit of 10,485,760 | 359,502 |

A program of more than 10,240,000 bytes at an acceptance goes back to the planner for a size task first (80.2).

**What the coder checked and I did not repeat:** 28 addresses on the phone's port and 38 on the editor's, each with and without gzip, from a program with and one without the tag: all 132 requests gave the same status, bytes, ETag and headers. A deleted page file is no longer in the program. Two builds are byte for byte the same. From start to the first answer: 80.7 ms without the tag, 84.3 ms with it (medians of ten). The three files of the setup page could not be fetched, since its port opens only once the own certificate is switched on; `TestPacked` compares their bytes.

**Departs from 80.2, decided by the coordinator, for the planner to confirm or correct:** `web/web_test.go` is compiled with the tag too; it has a function `files` and calls `FS.ReadFile` and `FS.ReadDir`. So in `web/packed.go` the embedded variable is named `packed`, and `var FS = unpacked{}` has its own type in place of `fs.FS`. The test file is untouched.

**Notes not ruled on.**
1. A `.DS_Store` in a page folder makes `TestPacked` fail: the test compares with every name on the disk, while the Makefile's `*` and both embeds leave hidden files out. The folders hold no hidden file today. The coder suggests that the test skips names that start with a dot.
2. One of the coder's commands was denied by the harness: it wrote the Makefile through the shell, and its text held the `rm -rf` lines, which the check could not read. Nothing of it ran. The files were then written with the edit tools, and every plain `make` call ran. Coders must not write files that hold `rm` lines through a shell here-document.
3. `make check` and `make build` now write `web/packed` into the folder where they run (ignored by git). Two runs at the same moment in one folder can fail once (80.2).


---

## 82. Follow-ups 44

### 82.1 Decisions in short

| # | Decision |
|---|---|
| 1 | P1's correction is **confirmed.** The packed test skips hidden files |
| 2 | **Emoji go through a template, hidden characters still don't.** The check also gets stricter: it misses a kind of character today that can carry invisible text (82.4) |
| 3 | What nobody could open again isn't exported. The message names the key |
| 4 | `Export` itself says which keys it leaves out: a new list `leftOut` in `TemplateFile` |
| 5 | An unknown symbol no longer refuses the whole file. The usual one is shown instead |
| 6 | **"Test" isn't offered while a script key or macro is switched off.** The servers stay as they are |
| 7 | The failed test of `internal/macro` is a **race in the test**, not a slow Mac. It gets fixed |

**Task O1b** first (small, Go only), then O4 and O5. O3 goes on, with one addition (82.3).

### 82.2 A and C

| Note | Ruling |
|---|---|
| A1 | Confirmed. The names are better, and a type of its own does no harm |
| A2 | Yes, skip them, code in 82.7 |
| A3 | Good |
| C1 | Confirmed |
| C2 | Accepted. The limits belong where they are checked |

### 82.3 B: the script key

| Note | Ruling |
|---|---|
| 1 | **Changed:** the full message is spoken. The coder of O3 does it, since `widgets.js` is there |
| 2 | Accepted. **New line for `widgets.js`: 6,950** |

**Addition to O3,** in `widgets.js`. After `brief`:
```js
// A message as last line. Read aloud, it is whole.
const message = (text, key) => ({ ...line('small', brief(text, key)), full: text });
```
- In `script`, the last line: `view.error ? message(view.error, key) : line('small', old ? age(since) : key.label)`
- In `draw`: `if (note) lines[lines.length - 1] = message(note, key);`
- In the spoken text, `` `${l.n ?? ''}${l.text}` `` becomes `` `${l.n ?? ''}${l.full ?? l.text}` ``.

Check: on a narrow and a wide key, `aria-label` holds "Not allowed on this phone" and "Printed too much"; what is drawn stays the same.

### 82.4 D: templates

| Note | Ruling |
|---|---|
| **1** | See below |
| 2 | Accepted. The environment isn't a file, and both values are only used to leave something out or to warn. The first sentence of the package gets: "It reads the home folder and the user's short name from the environment." |
| 3 | Accepted |
| **4** | Changed: `Export` says it, see below |
| 5 | Accepted, all five |
| **6** | Accepted, but for paths: **paths of the system aren't named any more.** `2>/dev/null` stands in many commands, and a warning at every one hides the important ones |
| 7 | Accepted, also the common sentence. A missing part occurs only in a file edited by hand |
| **8** | Changed for symbols and operations, see below. The rest is accepted |
| **9** | Accepted, plus the characters below |
| 10 | Accepted |
| 11 | See 82.6 |
| 12 | Accepted. A home folder inside a command is named by the note on paths |

**1. Characters**

| | |
|---|---|
| Joiner U+200D | Allowed only between two emoji |
| Selector U+FE0F | Allowed only after an emoji, or in a key sign such as "1️⃣" |
| **All other variation selectors** | **Now refused.** They are invisible, and any text can be written with them. In a prompt, Claude would read what the user can't see. The check lets them through today |
| `\r\n` | On export it becomes `\n` |
| A lone `\r` and all else | Hidden, as now |

```go
// hidden reports whether r does not show where it stands, or turns around what
// is shown: a control character but line break and tab, a reversing or a
// zero-width character, or a variation selector.
func hidden(r rune) bool {
	return r != '\n' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp,
		unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

const (
	joiner   = 0x200D // joins two emoji into one
	selector = 0xFE0F // asks for the coloured form of the sign before it
	keycap   = 0x20E3
)

// emoji reports whether r is a sign that a joiner or the selector can belong to.
func emoji(r rune) bool {
	return r >= 0x1F000 && r <= 0x1FAFF || r > 0x7F && unicode.In(r, unicode.So, unicode.Sm) ||
		slices.Contains([]rune{0x203C, 0x2049, 0x2139, 0x3030}, r)
}

// hasHidden reports whether s holds a hidden character. The two that belong to
// emoji are none in their place: what they do is seen.
func hasHidden(s string) bool {
	runes := []rune(s)
	at := func(i int) rune {
		if i < 0 || i >= len(runes) {
			return 0
		}
		return runes[i]
	}
	for i, r := range runes {
		if !hidden(r) {
			continue
		}
		before, after := at(i-1), at(i+1)
		sign := before >= '0' && before <= '9' || before == '#' || before == '*'
		switch {
		case r == selector && (emoji(before) || sign && after == keycap):
		case r == joiner && emoji(after) && (emoji(before) || before == selector && emoji(at(i-2))):
		default:
			return true
		}
	}
	return false
}
```
**On export,** `\r\n` becomes `\n` in: a prompt's text; `text`, `script` and `prompt` of keys and steps. Then the finished file is searched with `hasHidden` in the same fields as in `Read`. The first hit refuses, as a plain error:

`The key "Deploy" holds hidden characters, so nobody could open this file. Type its text again.`

For a macro or prompt it starts with `The macro "…"` or `The prompt "…"`. A key without a label, or with hidden characters in it, is called `A key on the page "…"`.

**4. Left-out keys.** In `model`, `TemplateFile` gets:
```go
	LeftOut List[string] `json:"leftOut"` // sentences
```
`Export` counts the keys for which `b.key` says false. The list is never null.

| Count | Sentence |
|---|---|
| 1 | "1 key leads to a page or profile that isn't in this template, and is left out." |
| More | "2 keys lead to a page or profile that isn't in this template, and are left out." |

**6. Paths.** `noteFullPath` asks a function in place of `fullPath.MatchString`:
```go
	// A path begins a word and has a folder. Group 1 is its first folder.
	fullPath = regexp.MustCompile("(?:^|[\\s\"'`=(\\[{>|;&,:])(/[\\p{L}\\p{N}._-]+/)")
	// Folders that are the same on every Mac say nothing about this one.
	systemFolders = set("/dev/", "/bin/", "/sbin/", "/usr/", "/tmp/", "/etc/", "/var/", "/Applications/", "/System/")
```
A note is made if one of the matches isn't in `systemFolders`. So `/Users/…`, `/Volumes/…` and `/opt/…` are named; `/dev/null` and a `/help` in a prompt aren't. The table of the tests changes to match.

**8. Unknown values**

| In the file | Then |
|---|---|
| An icon with an unknown type, symbol or field, on a key or macro | Read as `auto`. It only decorates |
| An unknown `op` of a key or step | Like an unknown kind: the key, or the macro with its keys, is left out |
| An empty type, symbol or `op` | As now |
| Everything else | As now |

One more sentence in `TemplateParts.LeftOut`: "1 symbol isn't known here. The usual one is shown instead." or "2 symbols aren't known here. The usual ones are shown instead." It counts only the keys and macros that are taken.

`knownIcon` no longer leaves anything out; `reading.icon` gets the raw icon too and decides. `knownOps` is a `set` of the five operations beside `knownSteps`.

### 82.5 E: switched off

| Note | Ruling |
|---|---|
| **1** | **The editor hides "Test"** (82.6). The request stays: it comes only from the editor, with its token, and with a text the user has before them. An ID would protect nothing, since the text can be edited before it is saved. "Run" of a macro stays refused on the Mac |
| 2 | Confirmed: 409, and the order right, off, hold |
| 3 | Confirmed, that is what was meant |
| 4 | Confirmed |
| 5 | Accepted. The switch belongs to the key, and the prompt is on. A template switches off prompts themselves |
| 6 | Accepted |
| 7 | Confirmed. For a key that has both, see 82.6 |
| 8 | See below |
| 9 | Good, 81,792 bytes are left for the rest |

**8. The race.** The command is `yes >&2 & echo $! > a; wait`. The flood can reach the limit before the shell gets to `echo`. The program then ends the whole group, as it should, and the file is never written. No waiting time helps. The number must be written **before** the flood starts, by the process itself. In `internal/macro/script_darwin_test.go`:

| Case | New command |
|---|---|
| "floods" | `` `echo $$ > a; sh -c 'echo $$ > b; exec yes' & wait` `` |
| "floods the errors" | `` `sh -c 'echo $$ > a; exec yes >&2' & wait` `` |
| "floods and ignores the request" | `` `trap '' TERM; sh -c 'trap "" TERM; echo $$ > a; exec yes' & wait` `` |

`exec` keeps the number. The minute in `pidFrom` only guards against hanging and stays.

### 82.6 Additions to 72.5, for O4

**"Make a template"**
- Above the notes, the sentences of `leftOut`.
- If `Export` refuses, its message stands below "Show the file".

**"Use a template"**

| Case | What the editor does |
|---|---|
| A project with `needed` | First entry "Choose a project". Until one is chosen, "Add" is off, and below it stands "Choose a project for Project 1" |
| A project without `needed` | First entry "No project", chosen at the start. If it stays, `project` is removed from the keys that name it |
| The template has more macros than there is room for | "There is no room for 3 more macros" |
| The same with script keys | "There is no room for 2 more script keys" |

- Both limits (64 macros, 16 script keys in the whole configuration) hold for both ways to add. The sentence stands under "Add as", and "Add" is off. The number is that of the template. For one: "There is no room for 1 more macro".
- `leftOut` of `Read` is shown in the preview as it comes.
- What is refused by the server while saving is said as for any other change.

**While something is switched off**

| Place | Behaviour |
|---|---|
| Panel of a script key | "Test", its preview and "Output" aren't there. After "Turn on" they appear. The command, folder and interval can be edited, and it stays off |
| Macros page, a macro | "Test" isn't there. A run that is still going keeps "Stop" |
| List "Switched off" | Never a "Test" |
| A key with its own `off` whose macro or prompt is off too | Both are said, one below the other, each with its own way: "Switched off" with "Turn on", then "Its macro is switched off" with the way to it |

**What counts as one thing** in "9 things are switched off": each key with its own `off`, each macro with `off`, each prompt with `off`. Keys that are off only because of their macro or prompt aren't counted.

**A key of a kind without a heading of its own** (possible only by editing the file by hand) stands under "Other keys", with name and place and "Turn on".

**Further checks for O4:** the table above; an emoji in a command goes out and in again; a template with 64 macros into an empty and into a used configuration; a template without projects; "Turn on" and undo with a script key open in the panel.

### 82.7 Task O1b

**Owns:** `internal/template/*`, `internal/model/template.go`, `internal/macro/script_darwin_test.go`, `web/packed_test.go`. May run beside O2's second part and O3. **It must be in before O4 and O5 start.** Does 82.4, the race of 82.5 and A2. The coder decides nothing; misses are listed as in 61.5, and the standing rules for agents apply.

`web/packed_test.go`, after `os.ReadDir` (with the import `strings`):
```go
		// Hidden files, such as the Finder's, are in no program.
		disk = slices.DeleteFunc(disk, func(e fs.DirEntry) bool { return strings.HasPrefix(e.Name(), ".") })
```

| # | Check |
|---|---|
| 1 | Out and in again: "👩‍💻", "❤️", "👍🏽", "1️⃣", "ℹ️", a flag of two letters, in a command, prompt, address text and shortcut name |
| 2 | Refused by `Read`: a joiner between letters, at the start, at the end; U+FE0F after a letter, after a digit without the key sign, twice in a row; U+FE00; U+E0100; the tags of the flag of England |
| 3 | `Export`: `\r\n` becomes `\n`; a lone `\r`, U+200B and U+E0101 refuse with the right name, for a key with and without label, a macro and a prompt |
| 4 | **Whatever `Export` makes, `Read` accepts:** a fuzz test over the texts of keys, steps and prompts, 60 s |
| 5 | `leftOut` with 0, 1 and 2 keys, to a page and to a profile |
| 6 | Notes: hits and near misses for paths, among them `2>/dev/null`, `/usr/bin:/Users/x/bin`, `/help` |
| 7 | An unknown symbol, icon type and icon field on a key and on a macro; an unknown `op` in a key and a step |
| 8 | Rules 89, 90 and 92 as before; the fuzz test of `Read` 60 s |
| 9 | `TestRule86` 50 times with `-race`, while the Mac is busy with a second run of the same test |
| 10 | `TestPacked` with a hidden file in a page folder of a copy. `make check` |

**If a test of O2's route compares a whole answer,** `"leftOut":[]` is new in it. O2 follows; that is no fault of O1b.

**Order:** O1b and O2's second part, then O4 and O5 side by side, O3 beside all of it. Then the acceptance of item 8, as in 72.9. No line changes but that of `widgets.js`.

### 82.8 What was checked

- **Read as built:** all of `internal/template` but its tests in full, `internal/model/template.go`, the route file `internal/httpd/template.go` as it stands in the working folder, `script.go` and `macroRun` in `internal/httpd`, the icon and operation checks of `internal/store`, the table of `TestRule86` and `pidFrom`, `web/packed.go` and its test, `web/admin/script.js`, the test buttons and limits in `macros.js` and `layout.js`.
- **Variation selectors:** `hidden` asks for `Cc`, `Cf`, `Zl`, `Zp` and `Other_Default_Ignorable_Code_Point`. By their definition in Unicode, the selectors are in none of these; they are marks with a property of their own. Check 2 confirms it by test.
- **E8:** concluded from the command and from how `pidFrom` waits. I didn't reproduce it.
- **Not checked:** none of the code of this section has run or been compiled. That the list in `emoji` covers every emoji in use isn't certain; one that is missing is refused with a message, not let through.
- I changed no file, started no agent and contacted no service.


---

## 83. Follow-ups 45

### 83.1 Decisions in short

| # | Decision |
|---|---|
| 1 | **No size task.** The growth is ordinary code, not tables or regular expressions. The lines are set again from where things are |
| 2 | **A macro that runs can always be stopped from the phone,** also if it was switched off meanwhile |
| 3 | On narrow keys "Switched off" becomes "Turned off" |
| 4 | The bar keeps the keyboard's focus when a page is turned |
| 5 | Everything else is accepted |

**Two small tasks:** **Y4f** and **O3b,** beside O4 and O5. Both must be in before item 8 is accepted.

### 83.2 A: the binary

**Where the bytes went,** from the sections of the program after P1 and of `618b27f`:

| Section | P1 | Now | More |
|---|---|---|---|
| Code | 4,212,396 | 4,266,892 | 54,496 |
| Go's table of functions and lines | 3,488,975 | 3,525,164 | 36,189 |
| Types | 961,496 | 970,816 | 9,320 |
| Constants and texts | 411,417 | 413,849 | 2,432 |
| Data with starting values, where the Unicode tables belong | 307,937 | 308,065 | 128 |

- **The Unicode tables and `regexp` were in the program before.** `regexp` is used by ten other packages of ours. Writing `internal/template` without it would save almost nothing and make it harder to read.
- **Most of it is `internal/template`:** about 1,400 lines of code. As a rule of thumb, a line of Go costs about 70 bytes in the program.

**The new lines:**

| After | Steps | Line |
|---|---|---|
| Now | | 9,865,138 (measured) |
| **Item 8,** with O4, O5 and the two tasks here | + 2 | **9,897,906** |
| **Item 9** | + 8 | **10,028,978** |
| **Item 10** | + 9 | **10,176,434** |
| Left to the limit | | 309,326 |

- **By the rule of thumb,** item 9 needs about 95,000 of its 131,072 bytes: 900 lines of `internal/push`, about 400 of AA2, and the packed page files.
- The mark of 10,240,000 bytes from 80.2 stays: above it I get a size task first.

### 83.3 B: the approval screen

| Note | Ruling |
|---|---|
| 1 | Accepted. New line for `approval.js`: 4,900 |
| **2** | **Fixed,** code below |
| 3 | Accepted. Nothing is sent, and quick turning is useful |
| 4 | Accepted. Three rules on a low screen are rare, and three taps lead back |
| 5 | Accepted. A bar that stays in one place is worth the empty space |
| 6 | Accepted |

In `page`, as the first line:
```js
      const focused = document.activeElement === rest;
```
As its last line, after `rest.hidden = false;`:
```js
      if (focused) rest.focus({ preventScroll: true }); // hiding it took the focus away
```

### 83.4 C: the routes

| Note | Ruling |
|---|---|
| 1 | Confirmed. They are sentences shown on their own in the editor |
| 2 | Confirmed |
| 3 | Accepted. A browser replaces such bytes when it reads the file, before anything is sent. The replacement character is visible, and what is shown is what is stored |
| 4 | Right |
| 5 | Noted. It changed nothing |

### 83.5 D: the phone

| Note | Ruling |
|---|---|
| **1** | **Changed:** "Turned off" on narrow keys. It needs 55 px: 76 % of 72, 87 % of 63 |
| **2** | For script keys solved with the same table. **For ordinary keys accepted:** it needs a press in the very moment of switching off, and three seconds later the key shows its state |
| **3** | **Changed,** see below |
| **4** | **Changed:** the text now fits both cases. That an open sheet doesn't follow edits stays as it is |
| 5 | Accepted, all of it. White in Contrast is right: there, dim text is as bright as any other |
| 6 | Good |

**`web/phone/deck.js`,** in `look`:
```js
    // Without the right the list of approvals is empty, so its count says nothing.
    // Switched off is the same surface; the right comes first, as on the Mac. A
    // macro that still runs stays as it is, so that it can be stopped.
    const off = key.off && view.lamp !== 'busy' && 'unavailable';
    const why = can(key.need) ? off : 'not allowed';
```
The line after it stays. Only a running macro has the lamp `busy` here. Once it has ended, the next state shows the key as switched off. A hold that comes just after the end is refused by the Mac.

**`web/extra/widgets.js`:** `BRIEF` gets two lines:
```js
  'Switched off': 'Turned off',
  'Turn this on in the editor first': 'Turned off',
```
In `script`, the line for `why` becomes:
```js
  if (why) return { lines: [{ ...message(why, key), tag: 'p' }, line('small', key.label)], well: true };
```
It is still spoken as "Commits: Switched off".

**`web/extra/session.js`:** 'Add prompts in the editor.' becomes 'Add or turn on prompts in the editor.'

### 83.6 E: templates

| Note | Ruling |
|---|---|
| 1 | Right |
| 2 | Confirmed, all of it. Removing an unknown icon before decoding is better than what I wrote |
| 3 | Accepted. The user sees the name in their own editor |
| 4 | Accepted. `/Users` alone says nothing. The flag of England is refused as 82.4 wants |
| 5 | Good. The race is settled |

### 83.7 Tasks

The coders decide nothing. As in 61.5, whatever misses a measure goes into the report with numbers and a screenshot. **Stop only if** the given code can't work, a check needs another file, or a tool call is blocked. The standing rules for agents apply.

**Y4f. Owns:** `web/extra/approval.js`. Does 83.3. Line: 4,900.

| # | Check, Chrome with the mock |
|---|---|
| 1 | Tab to the bar, then Enter once for each page, twice round: each Enter turns one page, and the focus stays on the bar. With rules and with 12 reasons, 360×640 and 640×360 |
| 2 | With a finger: the focus isn't moved to the bar if it was elsewhere |
| 3 | Turning the phone with the focus on the bar: it stays, unless everything fits on one page |
| 4 | Without reasons, pixel for pixel as in `618b27f`. `make check` |

**O3b. Owns:** `web/phone/deck.js`, `web/extra/widgets.js`, `web/extra/session.js`. Does 83.5.

| Line | Value |
|---|---|
| `widgets.js` | 6,990 |
| `session.js` | 2,260 |
| First load | 26,620, as before |

| # | Check, Chrome with the mock |
|---|---|
| 1 | A switched-off script key in all sizes and views of 60.1, normal and Arial: "Turned off" on narrow keys, "Switched off" on wide ones, none cut. `aria-label` says "Switched off" everywhere |
| 2 | A script key switched off in the moment of the press, narrow and wide: the message isn't cut on the narrow one |
| 3 | A macro is switched off while it runs, with and without "Hold to run": the key keeps lamp, steps and label; a tap says "Hold to stop"; **a hold stops it.** Afterwards it is pale and can't be pressed |
| 4 | The same macro ends by itself, well and with an error: pale afterwards |
| 5 | Without the right `macros`, a running macro stays "not allowed", as before |
| 6 | The session's sheet without prompts and with all of them switched off: the new text, on one line or two, not cut |
| 7 | All other keys and widgets as before. `make check` |

Screenshots: a switched-off script key in the four sizes at 360×740; check 3 before, during and after.

**Before the acceptance of item 8** (72.9) must be in: O4, O5, Y4f, O3b. The binary is measured against 9,897,906. **Then Item 9,** as in 75.13. AA2 keeps the additions of 78.5.

### 83.8 What was checked

- **Compared:** the sections of the programs in the scratch folders of P1, O2 and the build of `618b27f`; which of our packages use `regexp`; the lines of code of each package.
- **Read as built:** `page` in `approval.js`, all of `deck.js`, the script key and its short words in `widgets.js`, the text in `session.js`, how the Mac takes a cancel (`cancelRun` in `internal/httpd/phone.go` asks nothing about `off`).
- **Widths** of the words calculated on this Mac at 11 px, in the system font and Arial.
- **Not checked:** none of the code of this section has run. How many bytes the editor's files of O4 add isn't known; the two steps of item 8 are an estimate. That a browser replaces bad bytes on reading a file is how the standard describes it; I didn't try it.
- I changed no file, started no agent and contacted no service.

---

## 84. Acceptance of item 8: templates

Added by the coordinator, not the planner.

**Acceptance**, in a `git archive` copy of commit `99ab088`, 27 December 2026, as 72.9 and 83.7 ask. The commit also holds the packed build (P1), the follow-ups of sections 80, 82 and 83 (Z6, Y4e, Y4f, O1b, O3b) and what has landed of item 9 without being used yet (AA1, AA1b).

| Check | Result |
|---|---|
| `make check` | exit 0, 31 packages and the packed test ok |
| `make e2e`, three times | ok each time (44 to 55 s) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | **9,881,650 bytes** of 10,485,760. The line of item 8 (83.2) is 9,897,906: 16,256 under |
| First load | 26,533 bytes to download (line 26,620, limit 32,768); 71,661 of source of 83,968 |
| On-demand files | `widgets.js` 6,933 (line 6,990), `approval.js` 4,883 (4,900), `session.js` 2,230 (2,260), `widgets.css` 2,372, `approval.css` 1,925; 29,674 together of 40,960 |
| The editor's files | 254,873 bytes of source in 20 files; the new `templates.js` is 24,987 (8,081 packed) |

Rules 89 to 93 each have their numbered test (`internal/template` for 89, 90 and 92; `internal/httpd` and `internal/script` for 91; `internal/httpd` for 93). The recording of rule 48 is unchanged by this item.

**What I read and looked at:**
- **One exported file from top to bottom** (`/private/tmp/claude-502/s/858612263311/scratchpad/O4/downloads-tGAZ8o/My set.deck.json`, 164 lines, made by "Save file" in the mock's editor from the page "From a template"): `kind`, `format`, `name`, `note`, `apps`, `projects`, `prompts`, `macros`, `pages`, and in them only the fields of 72.2. No `off`, no path, no name of a folder or user; the project is `project1` "Project 1"; the IDs are numbered anew.
- **The editor** (`/private/tmp/claude-502/s/858612263311/scratchpad/O4/shots/`): the export with the file, a note and a left-out key; the preview with what is left out, "Not on this Mac", a project to choose and one without, "Add" off with "Choose a project for Project 1"; the list of what is switched off with a command and a macro, "Turn on" below each; the grid with pale keys and "8 things are switched off".
- **The phone** (`/private/tmp/claude-502/s/858612263311/scratchpad/O3/shots/sheet-template-off.png`, `/private/tmp/claude-502/s/858612263311/scratchpad/O3b/shots/sheet-check1-sizes.png`): the page "From a template" in the four styles and with Paper; a switched-off script key in the four sizes with "Turned off" on narrow and "Switched off" on wide keys.

**Checks that the coders ran and I did not repeat:** the editor's 460 checks at 960×700 and 1400×900 (every refusal, the room for profiles, pages, macros and script keys, undo, a command of 10,000 characters, the keyboard); 76 switched-off keys in five looks on the phone and 4,415 comparisons of the other keys; a macro switched off while it runs, stopped by a hold; `TestTemplate` ten times and broken in two ways; the fuzz tests of `Read` and `Export`, 60 s each; `TestRule86` 50 times with `-race` in two runs at once.

**Simulated, not real, in the editor's checks:** the clipboard, the file chooser and the drop of a file. Not produced: a save that the server refuses after "Add", and the export's "This file is too large for a template."

**No command of a template was run on this Mac but by tests,** with short commands the tests wrote themselves in temporary folders.

The copy for the user's hand check (72.10) is `bin/deck-templates`.

**What misses a measure, accepted for now as 61.6 says:**

| Text | Where | Needs / worst share |
|---|---|---|
| "Turn this on in the editor first" | last line of a script key two cells wide, only when the key is held in the moment it is switched off | 152.5 px: 97 % on phones 360 wide (line 90); cut at 480×360 (108 %) and 320×568 (111 %) |

**Notes not ruled on.**

O4 (editor): **"Turn on" can be pressed without the text having been in view:** 1. In the list, Tab from a long row goes to its "Turn on" and jumps to the end; in the test 3,806 px of a command of 4,056 px were above the panel. 2. A key's panel has "Turn on" above all fields, as 72.5 says; a script's command box shows 6 rows. 3. The Macros page has it above the fields too; macro steps are collapsed to their first line and a prompt's box shows 3 rows. Other gaps: 4. Notes say "Line 84", but the shown file has no line numbers and its lines wrap. Readings: 5. Texts not given: "Its prompt is switched off"; the way there is a button "Look at it", which opens the Macros page at that macro or prompt; "1 thing is switched off"; "Added. 1 thing is switched off until you have looked at it."; "Added." alone when nothing added is off. 6. "Turn on all N" is one button under Apps and one under Addresses, only for two or more rows. 7. "Added. N" counts what was just added; the line and the list count everything; the preview always shows all four counts ("0 macros"). 8. "Add as" is a select with "A new profile" first; the new profile takes the template's name and follows no apps; the grid shows the first added page; a new project is checked on "Add". 9. The layout's undo did not restore projects; it now does for the template's step only. 10. The shown file sits in a box of at most 320 px that scrolls; it disappears when ticks, name, note or the configuration change; the dim sentence stands between the file and "Save file"; name and note have `maxlength` 40 and 300. 11. Pasted text is read 300 ms after the last input; a file over 256 KiB or not UTF-8 is refused in the editor with the server's sentence. 12. The place is written "Profile, Page"; a step's field the list doesn't know is shown under its raw name; the sentence about all rights stands above the whole list; when the list empties, the library returns. 13. Not in the spec, added for safety: the second click of a double click on "Turn on" is ignored, and after turning on the focus goes to a row or field, never to another "Turn on" or "Test". 14. A file dropped outside the panel is opened by the browser, which leaves the editor. 15. Pale keys use the phone's unavailable look, so on black they are close to empty slots.

O5 (end-to-end): 16. `${project.path}` is never put into a `script`; the test's commands use `$DECK_PROJECT_PATH`, and `${project.path}` as a step's `cwd`. 17. "Nothing changed" compares `config.json` and the editor's answer, not every file of the data folder, since other files there are written in the background. 18. The second program saves a project of its own before `read`, so that its configuration file exists.

O3b (phone): 19. A switched-off macro that fails can't show its output from the phone, because its key is disabled once the run ends; only the reason shows for 3 s. 20. While a finger holds a script key that was just switched off, the key still looks usable and reads "Waiting" above the message until the finger lifts. 21. After a tap in the moment of switching off no message appears: the key is rebuilt when the finger lifts.

Y4f (approval screen): 22. If the reasons change on the Mac while the keyboard is on the bar, the focus still goes to the document: the list is filled anew, which removes the bar before `page` runs. 23. After a finger's tap the focus now stays on the bar when the phone is turned; no ring shows.


---

## 85. Follow-ups 46

### 85.1 Decisions in short

| # | Decision |
|---|---|
| 1 | **Things are turned on in one place only: the list "Switched off".** A key's panel and the Macros page lead there. 72.5 was wrong to put "Turn on" above the fields; it contradicts "only below the whole text" |
| 2 | **In the list, "Turn on" appears only once everything above it has been in view,** by mouse, finger or keyboard. Until then the button says "Show the rest" and leads to the first part not yet seen |
| 3 | The shown file gets line numbers, and lines with a note stand out |
| 4 | A file dropped beside the panel no longer opens in the browser |
| 5 | The phone, the approval screen and the end-to-end test stay as they are |

**One task, O4b,** beside AA0 to AA3. **It must be in before AA4,** because both change `admin.css`.

**`bin/deck-templates` still has the gap.** For the hand check of 72.10 the user should get the build with O4b. Until then: no template from someone else.

### 85.2 A: rulings

| Note | Ruling |
|---|---|
| 1 | Fixed by decision 2. Tab still goes to the button, but there it says "Show the rest" |
| 2 | Fixed by decision 1. The panel says "Switched off" with the button "Look at it" |
| 3 | The same |
| 4 | **Confirmed, both.** They stay |

**What this can't do:** know whether someone has read a text. It makes sure that it was on the screen.

### 85.3 Code for A

**`web/admin/templates.js`**

**1.** Before "The list":
```js
// Something switched off that another page wants to be shown in the list.
let wanted = null;
export const wantOff = (id) => { wanted = id; };
export function takeWanted() {
  const id = wanted;
  wanted = null;
  return id;
}

// How far what stands above each "Turn on" has been in view. It is kept, because
// the list is built anew after each change.
const seen = new Map(); // data-focus of the button to {mark, width, read, done}

// A button below the content of box, for items. It acts only once all that is
// above it has been in view without a gap; before, it leads to what has not.
// gates gets the function that looks at this.
function gate(box, focus, label, items, act, gates) {
  const mark = JSON.stringify(items);
  let state = seen.get(focus);
  if (state?.mark !== mark) {
    state = { mark, width: 0, read: 0, done: false };
    seen.set(focus, state);
  }
  const word = () => (state.done ? label : 'Show the rest');
  const node = button(focus, word(), once(() => {
    if (state.done) {
      act();
      return;
    }
    const panel = box.closest('.panel');
    // One line of what was seen is shown again.
    const from = box.getBoundingClientRect().top + Math.max(0, state.read - 24);
    panel.scrollTop += from - panel.getBoundingClientRect().top;
    // Not on the button, so that a key held down turns on nothing.
    (box.matches('[tabindex]') ? box : box.querySelector('[tabindex]')).focus({ preventScroll: true });
  }));
  gates.push(() => {
    if (state.done || !box.isConnected) return;
    if (box.clientWidth !== state.width) {
      state.width = box.clientWidth; // the lines break elsewhere now
      state.read = 0;
    }
    const view = box.closest('.panel').getBoundingClientRect();
    const { top } = box.getBoundingClientRect();
    const first = Math.max(view.top, 0) - top;
    const last = Math.min(view.bottom, innerHeight) - top;
    if (first <= state.read + 1) state.read = Math.max(state.read, last);
    state.done = state.read >= node.getBoundingClientRect().top - top;
    node.textContent = word();
  });
  return node;
}
```

**2.** `offList` takes `gates` too. In `row`, the button becomes the last child in a second step:
```js
    node.append(gate(node, `on:${item.id}`, 'Turn on', [item], () => turnOn([item], node), gates));
```
In `section`, the same for "Turn on all": build the section with heading and list, then
```js
    if (ALL_AT_ONCE.includes(heading) && listed.length > 1) {
      node.append(gate(node, `all:${heading}`, `Turn on all ${listed.length}`, listed.map((e) => e.item),
        () => turnOn(listed.map((e) => e.item), rows[0]), gates));
    }
```

**3.** `offBlock` always leads to the list, so it loses its label:
```js
// What stands above the fields of something that is switched off. It is turned on
// in the list only, below its whole text.
export function offBlock(text, focus, onClick) {
  return el('div', { class: 'off-block' }, el('strong', {}, text), button(focus, 'Look at it', once(onClick)));
}
```

**`web/admin/layout.js`**

**1.** Beside `panel`:
```js
  let gates = []; // each looks whether what is above its "Turn on" has been in view
  const lookAtGates = () => gates.forEach((look) => look());
  panel.addEventListener('scroll', lookAtGates, { passive: true });
  const panelSize = new ResizeObserver(lookAtGates);
  panelSize.observe(panel);
```
`destroy` calls `panelSize.disconnect()`.

**2.** In `renderPanel`: `gates = [];` before the panel is built, and `requestAnimationFrame(lookAtGates);` as the last line. Only the next frame counts, so that nothing counts as seen that was passed over by a jump. `offPanel` passes `gates` to `offList`.

**3.** `showOff` can go to one row:
```js
  function showOff(id) {
    select({ type: 'off' });
    panel.scrollTop = 0;
    const row = id && panel.querySelector(`[data-focus="${CSS.escape(`off:${id}`)}"]`);
    row?.scrollIntoView({ block: 'start' });
    (row || panel.querySelector('.off-item'))?.focus({ preventScroll: true });
  }
```
The two places that pass `showOff` as a click handler now pass `() => showOff()`.

**4.** `offBlocks`:
```js
  function offBlocks(key) {
    const { type, macro, prompt } = key.action;
    let its = null;
    if (type === 'macro' && macroById(macro)?.off) its = ['macro', macro];
    else if (type === 'claude.prompt' && config.prompts.find((p) => p.id === prompt)?.off) its = ['prompt', prompt];
    return [
      key.off && offBlock('Switched off', 'look', () => showOff(key.id)),
      its && offBlock(`Its ${its[0]} is switched off`, 'look-its', () => showOff(its[1])),
    ].filter(Boolean);
  }
```

**5.** After the first `render()` of `mount`:
```js
  const asked = takeWanted();
  if (asked) showOff(asked);
```
If that name is taken there, use `wantedOff`. If the thing isn't switched off any more, the library shows, as `normalize` already does for an empty list.

**`web/admin/macros.js`**
- `switchedOff` becomes:
```js
  const switchedOff = (item) => item.off && offBlock('Switched off', `${uid(item)}.off`, () => {
    wantOff(item.id);
    location.hash = 'layout';
  });
```
- `turnOn`, `lookAt`, the outer `wanted` and what `mount` does with it at its end go. Nothing calls them any more.

**The rest of 72.5 stays:** the count under the grid, "Turn on all" only for apps and addresses, no "Test" while something is off.

### 85.4 B: the other gaps

| Note | Ruling |
|---|---|
| **1** | **Changed,** code below |
| 2 | All texts confirmed. "Look at it" now leads to the list |
| 3 | Confirmed: one button for each of the two kinds. One for both would sit below neither |
| 4 | Confirmed. The template's step is one step, so undo takes back all of it. A starter's project stays, as before |
| **5** | **Changed,** code below |
| 6 | Accepted. The icon and label tell a pale key from an empty slot |
| 7, 8, 10 to 13 | Accepted, none changes anything |

**Line numbers,** `templates.js`, in `drawFile`. The `pre` gets lines in place of the text; "Save file" and "Copy" still use `file.text`:
```js
    const noted = new Set(file.notes.map((n) => n.line));
    const lines = file.text.replace(/\n$/, '').split('\n')
      .map((line, i) => el('span', { 'data-note': noted.has(i + 1) }, `${line}\n`));
```
`el('pre', { class: 'tpl-file', … }, lines)`

`layout.css`, after `.layout .tpl-file`:
```css
.layout .tpl-file { counter-reset: line; }
.layout .tpl-file span { position: relative; display: block; padding-left: 40px; counter-increment: line; }
.layout .tpl-file span::before {
  content: counter(line);
  position: absolute;
  left: 0;
  width: 28px;
  color: var(--dim);
  text-align: right;
}
.layout .tpl-file span[data-note] { color: var(--bad); }
```

**Dropped files,** `web/admin/admin.js`, at the top level:
```js
// A file dropped where none is taken would replace the editor in this tab.
for (const type of ['dragover', 'drop']) {
  addEventListener(type, (e) => {
    if (e.defaultPrevented || !e.dataTransfer?.types.includes('Files')) return;
    e.preventDefault();
    if (type === 'dragover') e.dataTransfer.dropEffect = 'none';
  });
}
```

### 85.5 C and D

| Note | Ruling |
|---|---|
| C1 | Accepted. It fits on every real phone, shows only in a rare moment, and the key says "Switched off" right after |
| C2 | Accepted. The reason is shown, and whoever switched the macro off is at the Mac |
| C3 | Accepted. The Mac refuses in any case, and the picture is right once the finger lifts |
| C4 | Accepted. A changed list may take the focus away. The second part is harmless without a ring |
| D 16 | Right. Text put into a command could change its meaning, so commands get the path from the environment |
| D 17 | Fine. Rule 93's own test in `internal/httpd` compares the data folder |
| D 18 | Fine |

### 85.6 Task O4b

**Owns:** `web/admin/{templates,layout,macros,admin}.js`, `web/admin/{admin,layout}.css`. Does 85.3 and 85.4. The coder decides nothing. As in 61.5, misses go into the report with numbers and a screenshot. **Stop only if** the given code can't work, a check needs another file, or a tool call is blocked. The standing rules for agents apply. The binary stays under item 9's line of 10,028,978; report what it adds.

| # | Check, Chrome with the mock, 960×700 and 1400×900 |
|---|---|
| 1 | **A command of 200 lines, and one with a single line of 10,000 characters:** "Turn on" appears only after the last line was in view. By wheel, by dragging the scrollbar to the end, by Tab, End, Page Down |
| 2 | Tab from the row to the button, then Enter held down for 3 s: nothing is turned on |
| 3 | "Show the rest" pressed again and again, with the pointer resting on the same spot: each press shows the next part, no part is left out, and nothing is turned on by a double click |
| 4 | A short row that is fully in view says "Turn on" at once. One below the edge doesn't count as seen before it was scrolled to |
| 5 | "Look at it" from a key, for its own switch, for its macro and for its prompt, and from the Macros page for a macro and a prompt: the list opens at that row. **The rows that were jumped over don't count as seen** |
| 6 | After a row is turned on, a save arrives, or the apps are loaded: what was seen stays seen. The text is edited, or the panel gets another width before the end was reached: it counts anew |
| 7 | "Turn on all" for apps and for addresses, with more rows than fit |
| 8 | **No other way:** no button in a key's panel or on the Macros page removes `off`; searched in the code too |
| 9 | Undo after turning on; the last row is turned on and the library returns |
| 10 | Line numbers with wrapped lines and with notes; copied by selecting, the text holds no numbers; "Copy" and "Save file" give the same bytes as before; a file of 256 KiB |
| 11 | A file dropped on the grid, the side list, the header and another page: the editor stays. Dropped on the panel "Templates": it is read. Dragging keys, items and macro steps works as before |
| 12 | `make check` |

Screenshots: the list with a long command before and after, a key's panel with both lines, a prompt on the Macros page, the shown file with a note.

**The coordinator** accepts it with this report, and builds the copy for the hand check of 72.10 anew. Row 4 of 72.10 gets: "A long command must be scrolled to its end before 'Turn on' appears."

### 85.7 What was checked

- **Read as built at `99ab088`:** all of `templates.js`; in `layout.js` the list, the panel, dragging and dropping; in `macros.js` the switched-off parts and the way from the layout; `admin.js` for the pages; the styles they use.
- **Looked at:** O4's pictures of the list after Tab, of a script key's panel, of the export's note and of the pale keys.
- **`lookAt`** is used in one place only, the one that changes here.
- **Scrolling:** the panel scrolls by itself (`overflow: auto` in `admin.css`), so its edges and those of the window are what limits the view.
- **Not checked:** none of the code of this section has run. That the browser calls `requestAnimationFrame` before it paints the new list is how the standard describes it; check 5 shows whether it holds. How dragging the scrollbar quickly behaves is for check 1: a gap then leads back to the first part not seen.
- I changed no file, started no agent and contacted no service.


---

## 86. Follow-ups 47

### 86.1 Decisions in short

| # | Decision |
|---|---|
| 1 | The coder is right on both cases. **The hello says two things: the Mac's key (`push`, as planned) and whether the Mac holds a registration of this phone (`pushed`, new)** |
| 2 | The phone remembers with which key, address and wish it signed up, and compares at every hello |
| 3 | **If the key differs or the Mac holds nothing, the phone throws its registration away and makes a new one.** Also in case 1: after a 404 or 410 the old address is dead, and sending it again would not help |
| 4 | This needs no tap, since the permission is already given. If a browser refuses all the same, the row says "Turn on again" |
| 5 | **A third gap, found while reading:** a deck that is open while the switch is changed learns nothing of it, because the hello comes only at the start of a stream. The stream sends it again |
| 6 | No task for `internal/store`. The one new field is added by AA2 |

### 86.2 Contract

In `internal/model/wire.go`, `Hello`, after `Push`:
```go
	// Pushed says that the Mac holds a registration of this phone. It is there
	// only together with Push.
	Pushed bool `json:"pushed,omitempty"`
```
AA2 may change `internal/model/wire.go` and its test for this.

### 86.3 Addition to AA2

**1. `hello`** sets `Push` and `Pushed` only while notifications are on and the stream is encrypted: `Push` from `PushKey().Public()`, `Pushed` if `PushPhones()` has this device.

**2. The hello again.** The stream keeps the `Push` that it sent. When a save wakes it (`saved.Err() != nil`, where the reasons are looked at too), it compares with the current value. If it differs, it sends the hello again, made anew. This happens for the switch only, not for every save. The phone takes a second hello as it takes the first.

**3. A registration that was deleted while the deck is open** isn't told. The next opening does it.

**4. Mock:** with `-push on`, the hello has a key, and `pushed` follows what the phone sent. Two editor-side actions for tests, in the way the mock offers its others: "forget the registrations" and "new key". Turning the switch off and on in the mock's editor does both and sends the hello again.

| Check for AA2 | |
|---|---|
| 1 | `push` and `pushed`: off; on without a registration; on with one; another phone's registration doesn't count; plain Wi-Fi: neither field |
| 2 | Switch on, off, and on again while a stream is open: three further hellos, the last with another key. A save of anything else: none |
| 3 | After a 410 the next stream says `pushed` false |

### 86.4 Addition to 74.6 for AA3

**What the phone keeps:** `deck.push` in its store, JSON: `{key, endpoint, done}`, or with `again: true`. Nothing there means off.

| Seen at a hello, with `deck.push` there | Then |
|---|---|
| No `push` | Sign off and forget, as 74.6 says |
| `again` | Nothing, until the user taps |
| The browser has no registration, `push` differs from `key`, or `pushed` is missing | Throw away the old one, make a new one, send it |
| The address or the wish "Alert when done" differs | Send it |
| Else | Nothing is sent |

**In `push.js`:**
```js
const MINE = 'deck.push'; // {key, endpoint, done}, or with again: a tap is needed
const mine = () => {
  try { return JSON.parse(store.get(MINE)); } catch { return null; }
};
const keep = (value) => store.set(MINE, value && JSON.stringify(value));

// A new registration for this key. One for another key has to go first.
async function signUp(key) {
  const worker = await navigator.serviceWorker.register('/sw.js');
  await navigator.serviceWorker.ready;
  await (await worker.pushManager.getSubscription())?.unsubscribe();
  return worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key });
}

// Tells the Mac, and remembers what it was told.
async function report(sub, { hello, act, done }) {
  const { endpoint, keys } = sub.toJSON();
  await act('/api/push', { endpoint, p256dh: keys.p256dh, auth: keys.auth, done });
  hello.pushed = true;
  keep({ key: hello.push, endpoint, done });
}

// Forgets everything about notifications on this phone.
export async function forget() {
  keep(null);
  const worker = await navigator.serviceWorker.getRegistration('/');
  await (await worker?.pushManager.getSubscription())?.unsubscribe();
  await worker?.unregister();
}

// Brings phone and Mac together again, after each hello and each change of
// "Alert when done". What fails for want of a connection is tried next time.
async function settle(all) {
  const { hello, done } = all;
  const had = mine();
  if (!had) return;
  if (!hello.push) {
    await forget();
    return;
  }
  const worker = await navigator.serviceWorker.getRegistration('/');
  (await worker?.getNotifications() ?? []).forEach((shown) => shown.close());
  if (had.again) return;
  let sub = await worker?.pushManager.getSubscription();
  if (!sub || had.key !== hello.push || !hello.pushed) {
    try {
      sub = await signUp(hello.push);
    } catch {
      keep({ again: true }); // no permission any more, or the browser wants a tap
      return;
    }
  } else if (sub.endpoint === had.endpoint && had.done === done) return;
  try {
    await report(sub, all);
  } catch (error) {
    if (error.code === 'invalid') keep({ again: true });
  }
}

let busy = Promise.resolve();
export function agree(all) {
  busy = busy.then(() => settle(all)).catch(() => {});
  return busy;
}
```
The button "Turn on" uses the same `signUp` and `report`, after the permission. "Turn off" sends `/api/push/off` and calls `forget`.

**In `app.js`:**
```js
  const agree = () => SECURE && store.get('deck.push') && import('/s/extra/push.js')
    .then((push) => push.agree({ hello: data.hello, act: net.act, done: choices.done.on() }), () => {});
```
- Called in `onEvent` for `hello`, and after `choices.done.toggle`.
- After a successful "Disconnect this phone": if `deck.push` is there, `forget()` is called; the page doesn't wait for it.
- `leave` after "This phone was removed" doesn't touch it. If the phone is paired again in the same browser, `pushed` is missing and it signs up anew. The consent was given on this phone and still stands, the Mac's switch too.

**Row and sheet**

| Place | Text |
|---|---|
| Row "Notify when locked", with `again` | "Turn on again" in place of "On" or "Off" |
| Its sheet | "This phone has to sign up again." Then the text and buttons of "Off". If the permission was refused, the text for that |

The row reads `deck.push` itself, so `push.js` isn't loaded for it.

**Sizes:** `push.js` 2,000 in place of 1,500. The first load keeps its line of 74.10.

**Further checks for AA3,** with stand-ins for the browser's functions:

| # | Case | Expected |
|---|---|---|
| 1 | Nothing changed | No request, no new registration, at each of five hellos |
| 2 | The Mac forgot the registration | The old one is ended, a new one made and sent, without a tap |
| 3 | New key, deck closed meanwhile | The same, with the new key |
| 4 | Switch off and on while the deck is open | At "off" the phone signs off and the row goes; at "on" the row comes back and says "Off" |
| 5 | Off on the Mac, deck closed, then opened | Signed off, `deck.push` is gone |
| 6 | Signing up fails; the permission was taken away | "Turn on again", no further try by itself, and a tap leads through |
| 7 | The connection breaks while sending | The next hello finishes it |
| 8 | Two hellos at once | One new registration at most |
| 9 | Disconnected on the phone; removed on the Mac and paired again | Forgotten; signed up anew |
| 10 | "Alert when done" changed right after "Turn on" | One request, no new registration |

**Case 4 follows from 74.7** ("The phones forget it the next time they open the deck"). Turning the switch on again is a new decision, so an open phone asks again. A phone that saw nothing of the "off" goes on by itself, as in case 3.

### 86.5 Addition to AA5

`TestPush` also: the receiver answers 410 once; the registration is gone, the next stream says `pushed` false; the stand-in phone signs up again and gets the next message. Off and on again: the old registration gets nothing any more.

### 86.6 B: readings of AA0

| Note | Ruling |
|---|---|
| 1 | **Confirmed.** Tied to the switch, key and registrations can't outlive it. A save that leaves the switch on keeps the key |
| 2 | Confirmed. A copy of a key that was thrown away would be wrong here |
| 3 | Confirmed |
| 4 | Confirmed. Removing a phone must never fail |
| 5 | Confirmed, all three |
| 6 | Confirmed. `DeletePushSubscription` is right for `Gone`: a newer registration stays |

### 86.7 Order

| Step | |
|---|---|
| 1 | **The coder of AA2 gets 86.2 and 86.3 now** |
| 2 | AA2 is in, with the mock. **AA3 starts only then** |
| 3 | O4b is in. **AA4 starts only then** (85.1). It is untouched by this section |
| 4 | AA3, AA4 and AA5 side by side, then the acceptance of item 9 |

**One more row for the hand check of 74.12,** after row 8: "Editor: untick and tick again while the phone is locked. Open the deck, lock the phone, let Claude ask" → "The notification comes, without a tap on 'Turn on'. If not: what does the row 'Notify when locked' say?"

### 86.8 What was checked

- **Read:** `internal/store/push.go`; the stream and its hello in `internal/httpd/stream.go`, which sends the hello once and looks at saves only for the reasons; how `app.js` and `net.js` take a hello; the contracts of AA0.
- **Push API of the W3C, read today:** signing up asks for the permission and goes on if it is given; no step there demands a tap; with an existing registration and another key it fails with `InvalidStateError`, so the old one has to go first; the key may be given as text.
- **MDN, read today:** it advises a tap for signing up and says that Firefox demands one since version 72. It doesn't say whether that also holds once the permission is given. **WebKit's article** demands a tap for the permission and says nothing about signing up later.
- **So not certain:** whether every browser makes the new registration without a tap. If one doesn't, decision 4 catches it. The hand check shows it for the user's phone.
- **Not checked:** none of the code of this section has run.
- I changed no file, started no agent and contacted no push service; only the three public pages were read.


---

## 87. Follow-ups 48

### 87.1 Decisions in short

| # | Decision |
|---|---|
| 1 | **Before a message goes, the Mac looks once more.** The watcher asks for one fresh read of the roster and then decides anew. `pollAway` stays at 30 s |
| 2 | **`-fake` without `-push-host` sends to nobody,** and no phone can sign up there |
| 3 | The switch for notifications isn't turned off together with the private connection. The editor shows that nothing can be sent |
| 4 | After "Send a test" the editor reads its list every second until the result is there |

**One task, AA2b,** now, beside AA3 and O4b. **It must be in before AA5's test is accepted,** since that test's stand-in for `claude` is asked one time more.

### 87.2 A: one read before sending

**Why not a shorter `pollAway`:** below 20 s there would still be a gap between the last read and the message, and it would run all day. One read at the right moment closes the gap and costs almost nothing.

| | Reads of the roster while the phone is locked |
|---|---|
| As built | Every 30 s without hooks, or while a session works or waits |
| New, in addition | One before each message that is due. At most three a minute, usually a few an hour |

**`internal/push/watcher.go`**

In `Options`, after `Online`:
```go
	// Refresh brings the sessions up to date by a call of State, as far as asking
	// can do that. It is called before a message goes, never twice at a time, and
	// must return when ctx ends. nil: the sessions are always up to date.
	Refresh func(ctx context.Context)
```
Constants:
```go
	freshFor     = 2 * time.Second  // after a Refresh, before another is asked for
	refreshLimit = 15 * time.Second // for a Refresh; then what is known counts
```
In `Watcher`, below `mu`:
```go
	asking bool      // a Refresh is under way
	fresh  time.Time // when the last one ended
```
In `step`, after the block `if now.Before(due) { … }` and before `m := w.count(p)`:
```go
		// What is told must hold now, not only at the last look. The end of the
		// Refresh wakes Run, and this phone is looked at again.
		if w.o.Refresh != nil && !w.fresh.After(now.Add(-freshFor)) {
			w.refresh(ctx)
			continue
		}
```
```go
// refresh asks for the sessions as they are now, unless that is under way. The
// caller holds w.mu.
func (w *Watcher) refresh(ctx context.Context) {
	if w.asking {
		return
	}
	w.asking = true
	w.sent.Go(func() {
		limited, cancel := context.WithTimeout(ctx, refreshLimit)
		defer cancel()
		w.o.Refresh(limited)
		w.mu.Lock()
		w.asking, w.fresh = false, time.Now()
		w.mu.Unlock()
		w.signal()
	})
}
```
Test messages don't ask. If the read fails or takes too long, the message goes by what is known.

**`cmd/deck/claude.go`.** The poller stays the only one that reads, so that an older answer never overwrites a newer one. `poller` gets `asked chan chan struct{}` (made in `newPoller`, without a buffer) and:
```go
// read asks for a poll that starts now, and waits until it is done or ctx ends.
func (p *poller) read(ctx context.Context) {
	done := make(chan struct{})
	select {
	case p.asked <- done:
	case <-ctx.Done():
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
}
```
In `run`:
```go
	for {
		var done chan struct{} // of the one who waits for this poll
		select {
		// the cases as they are, and:
		case done = <-p.asked:
		}
		// polling as it is
		if done != nil {
			close(done)
		}
	}
```
`pollRoster` publishes the sessions before it returns, so `State` has been called when `read` returns.

**`cmd/deck/push.go`,** in `newNotifier`:
```go
			Refresh: func(ctx context.Context) { a.poller.read(ctx) },
```
`a.poller` is made later than the notifier. That is fine, since it is used only once the watcher runs.

### 87.3 B: nobody with `-fake`

`cmd/deck/push.go`, in place of the `if` about the flag:
```go
	switch {
	case a.opts.pushHost != "":
		// The flag's receiver is then the only address that may be contacted.
		options.Allowed = onlyPushHost(a.opts.pushHost)
	case a.opts.fake && a.pushClient == nil:
		// A program for tests contacts no push service, whatever a test signs up.
		options.Allowed = func(*url.URL) bool { return false }
	}
```
- Signing up then answers 400 `invalid`, because `Check` asks the same function.
- The help text of `-push-host` becomes: "stand-in for the push services, as 127.0.0.1:port (needs -fake; without it, -fake sends to nobody)".

**Addition to rule 94:** "A program started with `-fake` contacts at most the receiver named by `-push-host`." Test: `TestRule94Fake`, `cmd/deck`.

### 87.4 C: the other readings

| Note | Ruling |
|---|---|
| 1, 2, 3 | Confirmed |
| **4** | See below |
| 5 | Accepted. Without timers, a program that is kept responsive uses next to nothing, and the Mac may sleep |
| 6 | Confirmed. The limit itself has its own test |
| 7 | Good |
| **8** | See below |

**C4, for AA4.** Switching the connection removes the phones, and their registrations with them. So nothing can be sent, and the user's wish may stand until a private connection is there again.

| Private connection | Switch | The box | Below it |
|---|---|---|---|
| Off | Off | Not ticked, can't be ticked | "This needs a private connection first. Turn one on above." |
| **Off** | **On** | **Ticked, can be unticked** | "Nothing can be sent now: this needs a private connection. Turn one on above." |
| On | Off or on | As in 74.7 | As in 74.7 |

While the connection is being switched, the box can't be changed. "Connection" means either of the two private ways.

**C8, for AA4.** `error` wins over `at`.

| Moment | The row |
|---|---|
| "Send a test" pressed | The button is off and says "Sending". The list is read again after each second, until `at` or `error` differs from before, but at most 12 times |
| `at` is newer | "Pixel: last sent just now" |
| `error` is new | "Pixel: " and the error |
| Nothing changed after 12 s | If `error` was there before, it stays. Else, for this row: "Pixel: no answer yet" until the next read |
| The request is refused | Its message in place of the row's text for 5 s, e.g. "Wait a minute before the next test" |

- "just now" up to one minute, then "1 min ago", "12 min ago", "3 h ago", "2 days ago".
- While the page is visible, the list is read every 30 s if a phone has signed up, and at once when it becomes visible.
- Several rows can be sending at the same time. Leaving the page ends the reading.

### 87.5 Tasks

The coders decide nothing. As in 61.5, misses go into the report. **Stop only if** the given code can't work, a check needs another file, or a tool call is blocked. The standing rules for agents apply; nobody contacts a push service.

**AA2b. Owns:** `internal/push/*`, `cmd/deck/{push,claude,main}.go` and their tests. Does 87.2 and 87.3. The line of the binary stays 10,028,978 for the whole item.

| # | Check, with the changed clock |
|---|---|
| 1 | **Without hooks:** the need is read at 30 s, answered at 35 s: a read at 50 s, no message |
| 2 | **With hooks:** a request at the computer, approved after 5 s, then a command of ten minutes: a read 20 s after the request, no message. The next request in the same session is told |
| 3 | Not answered: the message goes 20 s after the need was seen, right after the read |
| 4 | The read takes 5 s: the message comes 5 s later, once. The need ends during the read: none |
| 5 | The read fails: the message goes. It hangs: the message goes after 15 s |
| 6 | Three phones due at the same time: one read, three messages |
| 7 | A deck is opened during the read: no message to that phone |
| 8 | The program quits during the read: within the usual time |
| 9 | Two requests of `read` and a `refresh` during a slow poll: the polls run one after another, and each `read` returns only after a poll that began after it was asked for |
| 10 | Nobody due: no read beyond the table of 78.5 |
| 11 | `TestRule94Fake`: with `fake` and no host, each of the four real hosts and an address on 127.0.0.1 is refused by `Check`, and `Send` says "Address not allowed" without a request reaching a counting client; the started program answers 400 to signing up. With `-push-host`, only that receiver. Without `-fake`, `Check` takes the four hosts; nothing is sent in the test |
| 12 | Rule 98 as before, `-race`, `make check` |

**Tests that count the reads** (`TestPollAway` and others) get one read more before each message, and the 30 s run anew from it. That is expected; the coder changes the expected times and lists them.

**For AA5:** the stand-in for `claude` must say `waiting` for the session for as long as the request is open. If it says `busy` or `idle`, the read before sending rightly ends the need, and no message comes. One more case for `TestPush`: the stand-in changes to `busy` within the 20 s, and the receiver gets nothing.

**AA4** follows 87.4 in addition to 74.7, 78.5 and 86. It waits for O4b as before, not for AA2b.

**In the hand check of 74.12,** row 5 gets: "Then once more, but answer at the computer within 10 s: no notification."

### 87.6 What was checked

- **Read at `1ccca84`:** `cmd/deck/push.go`, the poller, `pollRoster` and `publishSessions` in `claude.go`, the start in `run.go`, `internal/httpd/push.go`, the watcher's `step`, `start` and `answered`, the setup of the program's push tests, the stand-in of the end-to-end tests, the beginning of `phones.js`.
- **The session table:** a roster that says `busy` or `idle` ends "waiting at the computer" 5 s after it began at the earliest. The read comes after 20 s, so it takes effect.
- **Limits:** one read of the roster may take 10 s and is tried twice; the watcher waits 15 s at most.
- **Locks:** the watcher calls `Refresh` without its lock; the way back to `State` goes through the hub's lock first and then the watcher's, as everywhere.
- **Not checked:** none of this code has run. What one read costs in time and battery on this Mac hasn't been measured; nobody has started a real `claude` for it. That Claude's roster really says `busy` while an approved command runs is taken from the earlier sections; the new half of row 5 of the hand check shows it.
- I changed no file, started no agent and contacted no service.


---

## 88. Follow-ups 49

### 88.1 Decisions in short

| # | Decision |
|---|---|
| 1 | Both of the O4b coder's additions are **confirmed.** The first closed a real hole |
| 2 | **E4 is real.** A request that goes back to the computer must never look answered in between. The broker gets a fixed order |
| 3 | **"Turn off" on the phone always turns off,** also without a connection and with the permission refused |
| 4 | The editor notices a first sign-up within 5 s |
| 5 | The second registration of C2 is avoided with a counter |
| 6 | The rest is accepted |

**Four small tasks,** all side by side: **AA2c** (broker), **AA3b** (phone), **AA4b** (editor, phones), **O4c** (editor, list).

| Must be in before item 9 is accepted | May wait |
|---|---|
| AA5, AA2c, AA3b, AA4b | O4c. It belongs to item 8 and blocks nothing |

### 88.2 A: the list "Switched off"

| Note | Ruling |
|---|---|
| 1 | **Confirmed.** What has no size hasn't been seen |
| 2 | Confirmed. A file of 256 KiB with 10,000 lines would hold almost nothing but line breaks |
| **3** | **Changed,** code below |
| 4 | Accepted. Whoever presses `End` and then "Turn on" skips the text on purpose. A limit of speed would also catch people who scroll briskly while reading |
| 5 | Accepted. It is about apps and addresses only, and one press on each row's button does the same |
| 6 | Confirmed. Redo repeats a step that the user took after seeing the text |

**`web/admin/layout.js`,** at the end of `mount`. Both answers of `/admin/apps` call `ready()` in place of `render()`:
```js
  // The names of the apps make the rows higher, so the one asked for is shown
  // again, unless the user has gone on meanwhile.
  function ready() {
    render();
    if (asked && selection?.type === 'off' && document.activeElement?.dataset.focus === `off:${asked}`) showOff(asked);
  }
```

### 88.3 B: AA2b

| Note | Ruling |
|---|---|
| 1 | Accepted. **87.2 is corrected:** if the read fails, the message goes by what the hooks said. What only the roster said is no longer known, and then saying nothing is right. The next read comes 30 s later |
| 2 | Accepted. **87.2 is corrected:** "at most three a minute" is the usual case, not a limit. Each read still needs a new moment that is 20 s old, and the poller does them one after another |

### 88.4 C: the phone

| Note | Ruling |
|---|---|
| 1 | Accepted. **New line for `push.js`: 2,300** |
| **2** | **Changed,** below |
| **3** | **Changed.** The browser's registration is ended in any case. The Mac's next message is then answered with 404 or 410, and the Mac forgets it too |
| **4** | **Changed:** "Turn off" also stands there if the phone has it on, or says "Turn on again" |
| 5 | Accepted. All of it is right again when the sheet is opened anew |
| 6 | Confirmed, all, but for the button of note 4 |
| 7 | Good. Nothing of it stays on this Mac |

**`web/extra/push.js`:**

**1.** Before `report`:
```js
let reports = 0; // registrations that the Mac has taken from this page
```
In `report`, directly after `await act(…)`: `reports += 1;`

**2.** `settle` and `agree`:
```js
async function settle(all, told) {
```
Its condition becomes:
```js
  if (!sub || had.key !== hello.push || !(hello.pushed || told)) {
```
```js
let busy = Promise.resolve();
export function agree(all) {
  const before = reports;
  // A hello that came while a registration was on its way doesn't know of it.
  busy = busy.then(() => settle(all, reports > before)).catch(() => {});
  return busy;
}
```

**3.** `off`:
```js
  const off = () => step(async () => {
    // Without a connection the Mac learns it from the push service.
    await act('/api/push/off', {}).catch(() => {});
    await forget();
    changed();
  });
```

**4.** In `draw`, for the refused permission:
```js
      show([again, "Notifications are blocked for this page. Allow them in your browser's settings for it."],
        ...(had ? [tap('Turn off', off)] : []));
```

### 88.5 D: the editor

| Note | Ruling |
|---|---|
| **1** | **Changed:** while the page is visible, the switch is on and a private connection is there, the list is always read: every 30 s, and every 5 s as long as nobody has signed up. This replaces the condition in 87.4 |
| 2 | Confirmed. What counts is whether phones are paired over a private connection, not whether it works at this moment |
| 3 | Accepted. The sentence is true without hooks too |
| 4 | Confirmed, all |

**`web/admin/phones.js`:**
```js
const LIST_FIRST = 5000; // while nobody has signed up yet
```
```js
  // Reads again in a while, as long as the page is visible.
  function arrange() {
    if (!alive || document.hidden || !sends()) {
      clearTimeout(timer);
      timer = 0;
    } else if (!timer) {
      timer = setTimeout(read, phones?.length ? LIST_EVERY : LIST_FIRST);
    }
  }
```
```js
  function seen() {
    if (!document.hidden && sends()) read();
    else arrange();
  }
```

### 88.6 E: the end-to-end test, and the broker

| Note | Ruling |
|---|---|
| 1 | Fine. A 410 means the same, whatever the message was |
| 2, 3 | Fine |
| **4** | **Changed,** below |

**What happens today:** `resolve` closes the request and then publishes the shorter list. The goroutine that held the request says `Released` by itself. If the list comes first, the table has neither a request nor the mark "waiting at the computer". For a moment the session counts as working, then as waiting again. The watcher sees a new need. A phone whose deck had just shown the request would be told of it 20 s later, though the user has seen it. By chance it goes one way or the other. `Decide` with "Answer at computer" has the same gap.

**The order becomes fixed:** first the event, then the answer to the agent, then the list.

**`internal/agent/broker.go`:**
- `pending` gets `event Event // the request, for its release`. `newPending` in `hook.go` sets it from `c.Event`.
```go
// finish ends requests that are off the list. One that goes back to the computer
// is reported first, so that its session waits without a gap.
func (b *Broker) finish(list []*pending) {
	for _, p := range list {
		if p.handed {
			b.released(p.event)
		}
		close(p.done)
	}
	b.publish()
}
```
- `Decide`: `close(p.done)` goes; after `b.mu.Unlock()` stands `b.finish([]*pending{p})` in place of `b.publish()`.
- `resolve` collects the matching requests and no longer closes them:
```go
	b.mu.Lock()
	var out []*pending
	b.items = slices.DeleteFunc(b.items, func(p *pending) bool {
		if !match(p) {
			return false
		}
		if reply != nil {
			p.reply = reply(p)
		}
		p.handed = handed
		out = append(out, p)
		return true
	})
	b.mu.Unlock()
	if len(out) == 0 {
		return false
	}
	b.finish(out)
	return true
```
**`internal/agent/hook.go`,** in `permission`: `if p.handed { b.released(ev) }` after `<-p.done` goes. The three other calls of `released` stay; those requests never were on the list.

A request that was taken off the list can't be found by anyone else, so each `done` is closed once.

### 88.7 Tasks

The coders decide nothing. As in 61.5, misses go into the report. **Stop only if** the given code can't work, a check needs another file, or a tool call is blocked. The standing rules for agents apply; nobody contacts a push service.

**AA2c. Owns:** `internal/agent/*`, and `cmd/deck/push_test.go` for check 3. Does 88.6.

| # | Check |
|---|---|
| 1 | **For each way back to the computer** (last deck closed, time over, "Answer at computer", the program's end): `Released` comes before the list without the request, 1,000 times with `-race` |
| 2 | The session's status goes from `approval` or `question` straight to `waiting`, seen at every change of the table |
| 3 | The request was seen on an open deck, the deck is closed, the request goes back: **no message.** The next new request is told |
| 4 | A request answered by the phone, or finished by the agent's own event: no `Released`, as before |
| 5 | The connection of the hook breaks while the request goes back: nothing hangs, `done` is closed once |
| 6 | The recording of rule 48 is byte for byte the same. `make check` |

**AA3b. Owns:** `web/extra/push.js`. Does 88.4. Line: 2,300.

| # | Check, with the stand-ins of AA3 |
|---|---|
| 1 | A new hello while the renewal's request is under way: one registration, one request |
| 2 | The same, but the hello has another key: a second registration with the new key |
| 3 | The ten cases of 86.4 again |
| 4 | "Turn off" without a connection, with a server error, and normally: afterwards "Off", the browser's registration ended |
| 5 | Permission refused: "Turn off" with it on and with "Turn on again", not when off |

**AA4b. Owns:** `web/admin/phones.js`. Does 88.5.

| # | Check, Chrome with the mock |
|---|---|
| 1 | Nobody signed up, page visible: a phone signs up, its row comes within 5 s, and the reading goes over to 30 s |
| 2 | Hidden: no reading. Visible again: at once |
| 3 | Switch off, connection off, page left: no reading |
| 4 | A failing read: the error stays below, tried again after 5 s or 30 s, no second timer |

**O4c. Owns:** `web/admin/layout.js`. Does 88.2.

| # | Check |
|---|---|
| 1 | From the Macros page with 6 and 40 switched-off apps above, answers after 0, 300 and 2,000 ms: the row stands at the top |
| 2 | The user has tabbed on or opened a key before the answer: nothing jumps |
| 3 | The answer is an error: the same |

**For AA5:** its test runs once more with AA2c. It may count on the order of 88.6, not on the moment.

**Acceptance of item 9** as in 74.11, with rule 94's addition of 87.3 and the lines of 83.2 and of here: first load 26,870, `push.js` 2,300, `sw.js` 600, binary 10,028,978. **`bin/deck-templates-2`** is the right copy for the hand check of 72.10.

### 88.8 What was checked

- **Read at `8a6d5c3`:** `push.js`, the wiring in `app.js` and `sheets.js`; the gate in `templates.js` and the end of `mount` in `layout.js`; the whole part "Notifications" in `phones.js`; `broker.go` and `hook.go`; how the session table takes `Released` and a new list.
- **E4:** in the table, `Released` sets a mark that a later list leaves alone. The other way round, the status falls to "working" or "idle" in between, and the watcher counts the change as a new moment. I followed this in the code and didn't make it happen.
- **C3:** that a push service answers 404 or 410 after the browser has ended its registration is what the standards foresee (RFC 8030); how soon each service does so isn't known.
- **Not checked:** none of the code of this section has run.
- I changed no file, started no agent and contacted no service.

---

## 89. Acceptance of item 9: notifications on a locked phone

Added by the coordinator, not the planner.

**Nothing of this was tried with a real push service or a real phone.** No agent, coder or test contacted a push service: the tests of `internal/push` and `cmd/deck` and the end-to-end test send to receivers of their own on 127.0.0.1, the tests of `internal/httpd` use a stand-in for the sending, the mock sends nothing, and in Chrome the real `pushManager.subscribe` never ran. Whether a browser signs up against a page with the own certificate, whether Apple takes the token's `sub`, and whether a browser makes a new registration without a tap (86.8) are open until the hand check of 74.12.

**Acceptance**, in a `git archive` copy of commit `9404a44`, 28 December 2026, as 74.11 and 88.7 ask. The commit also holds O4b and O4c (sections 85 and 88, which belong to item 8).

| Check | Result |
|---|---|
| `make check` | exit 0, 31 packages and the packed test ok |
| `make e2e`, three times | ok each time (105 to 106 s; `TestPush` alone takes about 61 s, since the 20 s of the watcher are real there) |
| `make app` | exit 0; `codesign --verify --deep --strict` accepts the bundle |
| Binary | **9,997,474 bytes** of 10,485,760. The line of item 9 (83.2) is 10,028,978: 31,504 under |
| First load | 26,757 bytes to download (line 26,870, limit 32,768); 72,416 of source of 83,968 |
| On-demand files | `push.js` 2,294 (line 2,300), `sw.js` 589 (600), `sheets.js` 2,209; 32,905 together of 40,960 |
| The editor's files | 268,245 bytes of source |

Rules 94 to 99 each have their numbered test (`internal/push` for 94, 95 and 98; `internal/httpd` for 96; `internal/store` and `cmd/deck` for 97; `web` for 99), and rule 94's addition of 87.3 has `TestRule94Fake` in `cmd/deck`. Rule 10's list has the three requests. The recording of rule 48 is unchanged by this item.

**What I looked at:**
- **The phone** (`/private/tmp/claude-502/s/858612263311/scratchpad/AA3/shots/`): the profile sheet with the row "Notify when locked" as "Off", "On" and "Turn on again", with Graphite and Paper; the sheet in its states: off, on, test sent, permission refused, "Turn on again" (also refused), couldn't sign up, iPhone not from the Home Screen.
- **The editor** (`/private/tmp/claude-502/s/858612263311/scratchpad/AA4/shots/on-phones-1400x900.png`): the part "Notifications" with the box, the three dim texts, the sentence about "Phone first", and rows with a time, with nothing sent and with a refusal.
- **`web/extra/sw.js`**, read in full: it is the text of 74.6, with the two listeners and nothing else.

**Checks that the coders ran and I did not repeat:** every text of 74.6, 74.7, 78.5, 86.4 and 87.4 word for word with stand-ins for the browser's functions and with answers the mock can't make; the ten cases of 86.4, twice; one run with Chrome's real worker and notifications on `localhost`, a message delivered by DevTools for each kind (a tap on a notification was not tried, and headless Chrome shows none on the screen); the twelve checks of 87.5 with a changed clock; each way back to the computer 1,000 times with `-race`; `TestPush` five times and broken in four ways.

**In `TestPush`** the program runs with `-fake` and `-push-host`; the receiver's complete list of requests is compared at the end, and no real host is named in the file.

The copy for the user's hand check (74.12) is `bin/deck-notify`. It holds item 8 with O4b and O4c too. Its configuration is version 10.

**Notes not ruled on.**

AA2c (the broker): 1. **Another request at the same instant can still show the shorter list first.** The order is fixed for the call that ends a request, but a request that arrives or is answered in between runs its own `publish`, whose list already lacks the removed one (confirmed with a temporary test). If the two belong to different sessions, the first can look at work for a moment, and a phone that had seen the request would be told again. It needs two events within microseconds. Closing it would mean that no `publish` runs between the removal and the report. 2. In the harness of `cmd/deck/push_test.go`, `a.poller.refresh()` now comes before the poller starts; the other way round there were sometimes two reads at 0 s. The program itself starts in the old order and may read twice at its start.

AA3b (phone): 3. After "Turn off" without a connection the Mac still holds the phone until the push service answers 404 or 410; until then the editor lists it. 4. From reading `net.js`, not reproduced: on a connection that has silently died while the deck still counts it as on, "Turn off" can wait up to the 10 s of a request before it ends the browser's registration; if the page is closed within that time, nothing is turned off.

AA4b (editor): 5. With the switch on and the connection off there is one read on entering the page, sent before the program has said how the connection is. 6. A slow answer of the list causes one extra read: the 5 s timer set meanwhile stays although phones are signed up. Clearing the timer in `read()` just before `draw()` would end it (not applied). 7. The list is still read while "Install on another phone" hides the part.

O4c (editor, item 8): 8. If the user presses Tab before the apps arrive, nothing jumps, but the content still moves down by 22 px for each app line above. 9. A scroll by wheel doesn't count as going on: the focus stays on the row, so the list jumps back to it when the answer comes.

AA5 (end-to-end): 10. The case "answered within the 20 s" also depends on the read 1 s after the next hook being too early to end the wait (which takes 5 s); on a very slow machine that read could end it, and the run would pass without proving the read before sending.


---

## 90. Follow-ups 50

### 90.1 Decisions in short

| # | Decision |
|---|---|
| 1 | **A is closed.** The lock that orders the lists is held from taking a request off the list until the shorter list is out |
| 2 | "Turn off" on the phone ends the browser's registration first and tells the Mac afterwards |
| 3 | Two one-line changes go into AB2 and AB3. All else is accepted |
| 4 | **No flag that shortens the 20 s** |

**Two small tasks, now,** beside AB0 and AB1: **AA2d** (broker) and **AA3c** (phone). Neither holds up AB2, but both must be in before item 10 is accepted. `bin/deck-notify` stays the right copy for the hand check of 74.12.

### 90.2 A: `internal/agent/broker.go`

`emit` already lets only one list out at a time. It now also covers the removal and the report.

**1.** The comment of the field:
```go
	// emit keeps the calls of OnChange in order. Whoever takes a request off the
	// list holds it until the shorter list is out, so that no list lacks a request
	// whose release is not reported yet. It is taken before mu, never after it.
	emit sync.Mutex
```

**2.** `Decide` and `resolve` begin with
```go
	b.emit.Lock()
	defer b.emit.Unlock()
```
before their `b.mu.Lock()`. The rest of both stays.

**3.** `finish` calls `b.send()` in place of `b.publish()`. Its comment gets: "b.emit is held."

**4.** `publish` is split:
```go
// publish sends the current list to OnChange.
func (b *Broker) publish() {
	b.emit.Lock()
	defer b.emit.Unlock()
	b.send()
}

// send does it for a caller that holds b.emit.
func (b *Broker) send() {
	b.mu.Lock()
	list := make([]model.Approval, len(b.items))
	for i, p := range b.items {
		list[i] = p.approval
	}
	b.mu.Unlock()
	b.o.OnChange(list)
}
```
`add` stays as it is. The comment of `Options` gets: "OnChange and OnEvent must not call the Broker's Decide, RequestStop or ReleaseAll, nor hand it a hook."

**Why nothing can lock itself up:** `emit` always comes before `mu`, and nobody asks for `emit` with `mu` held. `OnChange` runs under `emit` today already; `OnEvent` now does for `Released` only. Both lead to the session table, the hub and the watchers, and none of these calls one of the functions above. What the hub's callback uses, `PhonesChanged`, takes `mu` only.

**What it costs:** an answer or a hook event may wait for a list that is just going out. That is as long as one update of the state takes.

### 90.3 B: the others

| Note | Ruling |
|---|---|
| **2** | **Changed, in AB2:** in `cmd/deck/run.go`, `a.poller.refresh()` with its comment moves before the line that starts `a.poller.run`. Requests from before the start then become one read. The second read did no harm |
| 3 | Confirmed, as 88.4 intends |
| **4** | **Changed,** below |
| 5 | Accepted. One small read on this Mac, without effect |
| **6** | **Changed, in AB3:** in `read()` of `web/admin/phones.js`, `clearTimeout(timer); timer = 0;` stands once more directly after `taken = mine;` |
| 7 | Accepted, for the same reason as 5 |
| 8, 9 | Accepted. It is about the moment until the apps are there, usually well under a second |
| 10 | Accepted. The end-to-end test shows that the parts fit together; the rule is proven with the changed clock |
| 11 | **Fine as it is.** A program whose timing is changed for the test would no longer be the one that is tested. If the end-to-end tests ever take over three minutes, that is the time to look at it again |

**`web/extra/push.js`,** `off`:
```js
  const off = () => step(async () => {
    // The phone is off even if the page is closed now. The Mac is told if it can
    // be; else it learns it from the push service.
    await forget();
    changed();
    draw();
    await act('/api/push/off', {}).catch(() => {});
  });
```
Until the request has ended, the buttons stay deaf, as during every step. So a "Turn on" can't overtake it, and the Mac doesn't delete a newer registration.

### 90.4 Tasks

The coders decide nothing. As in 61.5, misses go into the report. **Stop only if** the given code can't work, a check needs another file, or a tool call is blocked. The standing rules for agents apply; nobody contacts a push service.

**AA2d. Owns:** `internal/agent/*`. Does 90.2.

| # | Check |
|---|---|
| 1 | The coder's temporary test as a lasting one: `OnEvent` is held up while it reports the release of a request; meanwhile a second request of another session arrives, a third is answered, a fourth is ended by its agent's event. **No list without the first request comes before its report has ended** |
| 2 | The same at random: 20 sessions, all ways a request can end, 10,000 rounds, `-race`. For each request that went back to the computer: report, then the first list without it. At the end no request is left and nobody waits |
| 3 | A real session table behind `OnChange` and `OnEvent`: no session goes from `approval` or `question` to anything but `waiting` when its request goes back |
| 4 | The end of the program with 20 open requests, and `PhonesChanged` called from many goroutines meanwhile: within the usual time |
| 5 | The recording of rule 48 is byte for byte the same. `make check` |

**AA3c. Owns:** `web/extra/push.js`. Line 2,300 as before.

| # | Check, with the stand-ins of AA3 |
|---|---|
| 1 | "Turn off" with an answer after 0 s, 3 s, never, and an error: the browser's registration is ended at once, the sheet says "Off", the row too |
| 2 | The page is closed while the request is under way: after opening it again, off |
| 3 | "Turn on" tapped while that request is under way: nothing happens; afterwards it works |
| 4 | The ten cases of 86.4 again |

**AB2** gets note 2, **AB3** gets note 6, each in addition to section 75. Checks: at the program's start with a phone signed up, the roster is read once; an answer of the list that takes 8 s causes no extra read, and the 30 s run from it.

**Order:** AA2d and AA3c at any time from now on. The order of 75.13 stays.

### 90.5 What was checked

- **Read at `3ddeab6`:** all of `broker.go`; `permission` in `hook.go`; what `OnEvent` and `OnChange` do in `cmd/deck` (`hookEvent`, `approvalsChanged`); the start of the workers in `run.go`; `off` in `push.js`; the reading of the list in `phones.js`; `ready` in `layout.js`.
- **The gap of A:** `Decide` and `resolve` take the request off under `mu` and let go of it before `finish` reports. A `publish` of another goroutine fits in between. With 90.2 it waits at `emit`.
- **That no callback comes back into the broker** I followed by reading, through the table, the hub, the watchers and the menu. Check 4 of AA2d is there to show it.
- **Not checked:** none of this code has run.
- I changed no file, started no agent and contacted no service.


---

## 91. Follow-ups 51

### 91.1 Decisions in short

| # | Decision |
|---|---|
| 1 | **The errors move to `internal/platform`,** where those of the other calls are. All of them have one type whose text is the one for the key |
| 2 | **The platform itself checks switch and permission,** the real one before every piece, the fake one before it notes. So there is one place for keys and for macro steps |
| 3 | The end-to-end test reads a **file that only `-fake` writes** |
| 4 | A new platform call, `InputInfo`, says the name in System Settings, whether the signature lasts, and whether the program was started as an app |
| 5 | **Media keys are checked for switch and permission only.** Pausing music on a locked Mac is harmless and useful |
| 6 | A sheet that is opened anew can no longer overtake "Turn off" (D2) |

**AB0b** (contracts, small) comes first; **AB2 starts when it is in.** AA3d (phone) at any time.

### 91.2 Task AB0b: contracts

**Owns:** `internal/platform/*`, `internal/osx/input/*`, `internal/model/admin.go`, `internal/template/read.go` and their tests.

**1. New `internal/platform/input.go`:**
```go
package platform

// InputError says why a key was not sent, or not all of it. Its text is the one
// for the key and holds nothing of what was to be sent.
type InputError string

func (e InputError) Error() string { return string(e) }

const (
	ErrInputNotAllowed InputError = "Not allowed on this Mac" // the switch or the permission
	ErrInputPassword   InputError = "A password field is active"
	ErrInputLocked     InputError = "The Mac is locked"
	ErrInputHeld       InputError = "A key is held on the Mac"
	ErrInputStopped    InputError = "Stopped. Another app came forward"
	ErrInputNoKey      InputError = "Not on this keyboard"
	ErrInputBusy       InputError = "Still typing"
	ErrInputFailed     InputError = "Couldn't send it"
	// The configuration refuses these before.
	ErrInputKeys  InputError = "Not a shortcut"
	ErrInputText  InputError = "Not a text that can be typed"
	ErrInputApp   InputError = "Choose where it may type"
	ErrInputMedia InputError = "Not a media key"
)

// OnlyIn means that another app is in front than the one the key names.
func OnlyIn(name string) InputError { return InputError("Only in " + name) }

// InputInfo is what the editor tells about the permission to send keys.
type InputInfo struct {
	Pane   string // the name in System Settings of this macOS, "" if there is none
	Stable bool   // signed with a certificate, so that a new build keeps the permission
	App    bool   // started as an app, not from a terminal
}
```
A stored text with a line break and without `enter` gives `ErrInputText`; the store has said the long sentence before.

**2. `platform.go`:** `InputInfo() InputInfo`, "It asks nobody." The comment of the three `Send…` gets: "Without the switch given to the platform, or without the permission, they send nothing and return ErrInputNotAllowed." `Unsupported` returns the empty value.

**3. The fake:**

| Function | Does |
|---|---|
| `SetInputOn(on func() bool)` | The switch. Without it, it counts as on |
| `SetInputInfo(InputInfo)` | At first `{"Accessibility", true, true}` |
| `NoteInput(w io.Writer)` | From then on writes one JSON object and a line break for each call |

`SendKeys`, `SendText` and `SendMedia` check in this order, then `Fail`, then record and write: switch and `canInput` → `ErrInputNotAllowed`; for keys and text, `app` neither `""` nor `"*"` nor the front app → `OnlyIn` with the name of the app among those the fake has, else its ID. What is refused is neither recorded nor written.
```
{"keys":"cmd+shift+p","app":"*"}
{"text":"a\nb","enter":true,"app":"com.apple.TextEdit"}
{"media":"media.play"}
{"ask":true}
```

**4. `internal/osx/input`:**
- `errors.go` goes. The package returns the errors of `platform`; `onlyIn` returns `platform.OnlyIn(name)`.
- Its own copy of the check for hidden characters goes: `CheckText` calls `model.HasHidden`. `AnyApp` and the three media names are those of `model`.
- `Media` no longer calls `check`. It looks at `On` and `Allowed` only:
```go
	if s.o.On == nil || !s.o.On() || !s.o.Allowed() {
		return platform.ErrInputNotAllowed
	}
```
- `mainWait` in `input_darwin.m`: 3 seconds. A press has 8 in all.
- New `info_darwin.go`, with C in the present files:
```go
// Info is what the editor tells about the permission. It asks nobody.
func Info() platform.InputInfo
```

| Field | How |
|---|---|
| `Pane` | `syscall.Sysctl("kern.osproductversion")`: below 27 "Accessibility"; 27.0 to 27.2 "Device Control and Data Access"; from 27.3 "System & App Protection Override"; not readable: "Accessibility" |
| `Stable` | `SecCodeCopySelf`, `SecCodeCopyStaticCode`, `SecCodeCopyDesignatedRequirement`, `SecRequirementCopyString`: the text is there and doesn't hold `cdhash`. Any failure: false. Read once and kept |
| `App` | `os.Executable()` lies in `….app/Contents/MacOS/`, and `os.Getppid()` is 1. Read once at the first call |

On other systems it returns the empty value. The four calls only read the program's own signature; they need no keychain. They are added to the list of 75.2, with `TISGetInputSourceProperty` and `LMGetKbdType` (B1).

**5. `model.InputStatus`** gets `App bool` with the name `json:"app"`: "started as an app, not from a terminal".

**6. `internal/template/read.go`:** a text key that presses Return is held, as a command is:
```go
		Hold: k.Hold || a.Type == model.ActMacro && r.commands[out.Macro] || a.Type == model.ActInputText && a.Enter,
```

| Check | |
|---|---|
| 1 | Rules 102, 103 and 105 as before, but media: sent with a locked Mac, a password field and held keys; not without switch or permission |
| 2 | The fake: each refusal, the file line for line, nothing written for a refusal |
| 3 | `Info` on this Mac: "Accessibility"; `Stable` false for the test program; `App` false. The mapping of versions as a table: 26.7.3, 27.0, 27.2.1, 27.3, 28.0, empty |
| 4 | `nm`: no function beyond 75.2 with the additions |
| 5 | A template with a text key with and without Return: held, not held. `go vet` and the tests of the four packages; the whole program still doesn't build |

### 91.3 Additions to 75.10 for AB2

It also owns `internal/macro/steps.go` (`ErrorText`).

**1. The switch.** `native.New(dataDir string, inputOn func() bool)`, also for Windows. In `run.go`:
- `a.inputOn atomic.Bool`; `followSwitches` stores `set.Input.On`; it is set once from the stored configuration before the platform is made.
- `native.New(dataDir, a.inputOn.Load)`; for the fake `SetInputOn(a.inputOn.Load)`.
- `native_darwin.go` makes one `input.New(input.Options{On: inputOn, Front: …, Name: …})`. `Front` is `apps.Front`. `Name` looks among the running apps, then the installed ones. `AskInput` is `input.Ask`, `CanInput` is `input.Allowed`, `InputInfo` is `input.Info`.

**2. A press.** In `actions.Press`:
```go
	case model.ActInputKeys:
		err = private(a.d.Platform.SendKeys(ctx, act.Keys, act.App))
	case model.ActInputText:
		err = private(a.d.Platform.SendText(ctx, act.Text, act.Enter, act.App))
```
- `actions` doesn't look at the switch itself.
- **Quitting:** the request's context doesn't end with the program. `Deps` gets `Ctx context.Context` (nil: never ends), and `Press` begins with
```go
	if a.d.Ctx != nil {
		defer context.AfterFunc(a.d.Ctx, cancel)()
	}
```
  directly after its own `cancel`. The program passes `a.ctx`.
- `macro.ErrorText` begins with:
```go
	var input platform.InputError
	if errors.As(err, &input) {
		return input.Error()
	}
```
  Keys and macro steps then say the same.

**3. Media.** `macro.System`: `case model.OpMediaPlay, model.OpMediaNext, model.OpMediaBack: return p.SendMedia(op)` before the sound is read. Their automatic symbols: `play`, `track-next`, `track-back`.

**4. The right `type` over a plain connection.** `api` in `phone.go`:
```go
	by := caller{device: device, may: p.d.Store.May(device)}
	// Typing needs an encrypted connection, so elsewhere the phone lacks the right.
	if !secret && model.Allows(by.may, model.MayType) {
		by.may, by.plain = without(by.may, model.MayType), true
	}
```
`caller` gets `plain bool`: "it has the right to type, but the connection is not encrypted". `without` returns a copy. The hello is told the same rights. In `press`: if the error is `actions.ErrForbidden`, `by.plain` is true and the key needs `type`, the answer is 403 "Needs an encrypted connection". For this `Actions` gets `Need(keyID string) string`, the right a stored key needs, "" for none.

**5. The picture of a shortcut** (`iconView`, automatic): its signs as `Text`, if they are at most 4 characters, else the symbol `keyboard`. A text key: `keyboard`.

| Key | Sign | Key | Sign |
|---|---|---|---|
| cmd shift alt ctrl | ⌘ ⇧ ⌥ ⌃ | left right up down | ← → ↑ ↓ |
| return | ↩ | home end | ↖ ↘ |
| tab | ⇥ | pageup pagedown | ⇞ ⇟ |
| space | ␣ | f1 to f20 | F1 to F20 |
| delete, forwarddelete | ⌫ ⌦ | a character | in upper case |
| escape | ⎋ | | |

**Rule 104 is made exact:** the phone gets these signs as a picture, never the stored form, the text or the app's ID. An app's name reaches it only in "Only in …".

**6. The editor's port**

| Request | Answer |
|---|---|
| `GET /admin/input` | `InputStatus`: `On` from the configuration, `Allowed` from `CanInput`, `Asked` since the start, the rest from `InputInfo` |
| `POST /admin/input/ask` | With the switch off 409 `conflict`: "Turn this on first". Else `AskInput`, `Asked` becomes true, and the answer is the new `InputStatus`. **The only place that calls it** |

**7. The file for the tests.** Flag `-input-file <path>`, only with `-fake`: "write what would be sent to this file, one JSON object per line". It is opened for appending, 0600, and given to `NoteInput`. Without `-fake`: "-input-file needs -fake".

**8. `run.go`:** `a.poller.refresh()` with its comment moves before the line that starts `a.poller.run` (90.3).

**9. The mock:** `-input off|no|asked|ok|adhoc|terminal`. `terminal` gives `app` false. A press answers as the real program would; `no`, `asked` and `terminal` say "Not allowed on this Mac".

**Further checks for AB2**

| # | Check |
|---|---|
| 1 | Rule 101: switch × permission × right × encrypted, for a shortcut, a text, a media key, and a media step of a macro. Only the full row sends; each other says its text |
| 2 | Rule 100: `CGRequestPostEventAccess` stands in one C function, `input.Ask` is named only in `internal/native`, `AskInput` only in the route |
| 3 | The switch is turned off while a text is typed (a stand-in `Sender`): it stops before the next piece |
| 4 | The program quits while a text is typed: the same |
| 5 | Rule 104: a marked text, shortcut and app ID are in no event to a phone, no answer and no log line, also after an error |
| 6 | With `-fake` and without `-input-file` nothing is written anywhere |
| 7 | At the start with a phone signed up for notifications the roster is read once |
| 8 | The tests that name the old state, as listed by AB0 |

### 91.4 Additions for AB3 and AB4

**AB3**

| # | Addition |
|---|---|
| 1 | **Order of the texts in "Keyboard"** while the box is ticked: `app` false → only "Open %NAME% as an app for this, not from a terminal."; else as in 75.5. The name in the sentence is `pane` |
| 2 | While the box is ticked, `allowed` is false and the page is visible, the state is read every 5 s, and at once when the page becomes visible |
| 3 | "Ask macOS" sends `/admin/input/ask` and shows its answer. The button stays, but nothing asks by itself |
| 4 | Media keys show the dim line "Not usable yet. See Settings, 'Keyboard'." too |
| 5 | In `read()` of `phones.js`, `clearTimeout(timer); timer = 0;` stands once more directly after `taken = mine;` (90.3) |
| 6 | **Pictures on the phone:** the widest of four signs, "⌘⇧⌥⌃" and "⌘F12", at 360×740, 360×480 and sideways, in the four styles. If they don't fit, list it |

**AB4,** `TestInput`: started with `-fake -input-file <file in the test's folder>`. After each press the file is compared as a whole.

| Case | Line in the file |
|---|---|
| Over TLS with `type`: a text of 60 characters with an accent, an emoji and a line break, `enter` | Exactly this text |
| A shortcut; a media key over plain Wi-Fi with `keys` only | One line each |
| A macro with a media step | One line |
| Over plain Wi-Fi; without the right; switch off; key switched off; only in another app | None. The answers: "Needs an encrypted connection", "Not allowed on this phone", "Not allowed on this Mac", "Turn this on in the editor first", "Only in …" |
| At the end | The file has no `ask`; neither text nor shortcut is in the log or in any event |

### 91.5 B, C and D

| Note | Ruling |
|---|---|
| B1 | Confirmed, both calls belong to reading the layout |
| B2 | Yes, it calls `model` (91.2) |
| B3, B4 | Confirmed. For media keys see decision 5 |
| B5 | Confirmed |
| B6 | Confirmed. The wait becomes 3 s |
| B7 | Confirmed, but for "Couldn't send it" |
| B8 | Accepted. 16 KB are a fair price for a guard that can't be forgotten |
| C1, C2 | Confirmed |
| C3 | See 91.3 |
| C4 | The first is confirmed. **Hold on import is set** (91.2). The store doesn't force it: the user may untick it in the editor |
| C5 | Confirmed |
| C6 | Changed in 91.2 |
| C7, C8 | Good |
| D1 | Accepted. New line for `push.js`: 2,400 |
| **D2** | **Changed,** below |
| **D3** | **Changed:** the Mac is told in any case. Its registration is then gone, so nothing comes any more, whatever the browser says |

**Task AA3d, `web/extra/push.js`:**
- `let working = false;` moves out of `mountPush` to the top of the file: "// one step at a time, also after the sheet was closed and opened again". The rest of its uses stay.
- In `off`: `await forget().catch(() => {});`

| # | Check |
|---|---|
| 1 | "off" held back, the sheet closed and opened, "Turn on" tapped: nothing happens; after the answer it works, and one registration is there |
| 2 | Ending the browser's registration fails: the Mac is told, the sheet says "Off" without an error |
| 3 | The checks of AA3c again |

### 91.6 Order

| Step | Task | |
|---|---|---|
| 1 | AB0b | Alone on its files. AA2d and AA3d beside it |
| 2 | AB2 | Needs AB0b and AA2d |
| 3 | AB3, AB4 | Side by side |
| 4 | Acceptance of item 10 as in 75.10 | |

The coders decide nothing. As in 61.5, misses go into the report. **Stop only if** the given code can't work, a check needs another file, or a tool call is blocked. **The standing rule stays: nobody sends a key, asks for the permission or opens System Settings.** No line changes but that of `push.js`.

**For the hand check of 75.11:** row 3 gets "Lock the Mac and tap it again: it still works, or note what happens." One more row: "Look at the shortcut key on the phone: are its signs shown, or empty boxes?" Whether Android's fonts hold all of them isn't known. If not, the user can choose the symbol `keyboard` or a text.

### 91.7 What was checked

- **Read at `817a2bd`:** all of `internal/osx/input` but its tests, the changes of AB0 in `internal/platform` and `internal/model`, `internal/native`, `macro/system.go` and `ErrorText`, `Press`, `iconView` and `permit` in `internal/actions`, how a phone's request gets its rights, `followSwitches`, the build script, `push.js`.
- **In this Mac's SDK:** the four calls for the program's own signature, in `SecCode.h` and `SecRequirement.h`. **On this Mac:** the version is readable without a program (26.7.3); the present app's requirement is a checksum.
- **A gap closed:** a press runs with a context that doesn't end with the program, so "stops when quitting" of 75.4 would not have held.
- **Not checked:** none of this code has run. That a program opened from the Finder has parent 1 is how macOS usually does it; I didn't start one to see. The names of the page in macOS 27 come from the research notes.
- I sent no key, asked for no permission, changed no file, started no agent and contacted no service.
