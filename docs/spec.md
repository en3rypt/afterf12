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

