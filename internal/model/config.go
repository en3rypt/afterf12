package model

// Limits of a configuration.
const (
	ConfigVersion = 14
	MaxProfiles   = 8
	MaxPages      = 30 // a page of 24 places can become three; the editor offers at most 10
	MaxMacros     = 64
	MaxReasons    = 12
	MaxSteps      = 30
	MaxScriptKeys = 16 // across the configuration
	MaxSpan       = 2  // the widest and the highest a key can be, in cells
)

// The grid of a page.
const (
	SlotsPerPage    = Columns * Rows
	Columns         = 6 // of a page held sideways, which the slots count row by row
	Rows            = 3
	UprightColumns  = 3
	UprightRows     = 6 // a page with many wide keys has up to 9
	SessionsPerPage = 7
)

// How long a permission prompt is held for the phone.
const (
	HoldRace    = "race"
	HoldHandoff = "handoff"
)

// Styles of the deck: how its surfaces look. StyleGlass is the default.
const (
	StyleMatte    = "matte"
	StyleSoft     = "soft"
	StyleGlass    = "glass"
	StyleContrast = "contrast"
)

// Themes of the deck: its colours. ThemeTide is the default. The phone draws
// tide, graphite and mono; the others are worked out like a person's style.
const (
	ThemeTide     = "tide"
	ThemeMono     = "mono"
	ThemeGraphite = "graphite"
	ThemeMidnight = "midnight"
	ThemeMoss     = "moss"
	ThemePaper    = "paper"
)

// A DeckStyle is a look that a person made: twelve settings and a name. Every
// colour is worked out from them.
type DeckStyle struct {
	ID       string `json:"id"`             // "st_…"
	Name     string `json:"name"`           // 1 to MaxStyleName characters
	From     string `json:"from,omitempty"` // the look of the program it was made from
	Light    bool   `json:"light"`
	Hue      int    `json:"hue"`      // 0 to MaxHue
	Tint     int    `json:"tint"`     // 0 to MaxTint
	Contrast string `json:"contrast"` // Contrast* below
	Pools    bool   `json:"pools"`
	Hue2     int    `json:"hue2"`    // 0 to MaxHue, used with pools
	Surface  string `json:"surface"` // Style* above
	Corners  int    `json:"corners"` // 0 to MaxCorners px
	Gap      int    `json:"gap"`     // MinGap to MaxGap px
	Weight   int    `json:"weight"`  // Weight* below
	Mark     string `json:"mark"`    // Mark* below
	Hold     string `json:"hold"`    // Signal* below
}

// The clock of the deck. "" is as the phone has it.
const (
	Clock12 = "12"
	Clock24 = "24"
)

// Limits of a style.
const (
	MaxStyles    = 12
	MaxStyleName = 40
	MaxHue       = 359
	MaxTint      = 100
	MaxCorners   = 18
	MinGap       = 4
	MaxGap       = 10
)

// How far the keys of a style stand out from its ground.
const (
	ContrastGentle = "gentle"
	ContrastNormal = "normal"
	ContrastStrong = "strong"
)

// The weights a style can give the names on its keys.
const (
	WeightMedium   = 500
	WeightSemibold = 600
	WeightBold     = 700
)

// How the mark of a key stands on it.
const (
	MarkPlain = "plain" // a line drawing
	MarkPlate = "plate" // on a coloured plate
)

// How a key shows that it must be held. A ring needs a plate to go round.
const (
	SignalRing = "ring"
	SignalLine = "line" // on the lower edge
	SignalKey  = "key"  // the whole key fills
)

// Kinds of page.
const (
	PageKeys     = "keys"
	PageSessions = "sessions"
)

// Types of icon.
const (
	IconAuto   = "auto"
	IconApp    = "app"
	IconSymbol = "symbol"
	IconText   = "text"
)

// Types of key action.
const (
	ActApp             = "app"
	ActURL             = "url"
	ActMacro           = "macro"
	ActSystem          = "system"
	ActClipboard       = "clipboard"
	ActShortcut        = "shortcut"
	ActPage            = "page"
	ActProfile         = "profile"
	ActClaudeApprovals = "claude.approvals"
	ActClaudeNew       = "claude.new"
	ActClaudePrompt    = "claude.prompt"
	ActInputKeys       = "input.keys"
	ActInputText       = "input.text"
	ActSliderVolume    = "slider.volume"
	ActWidgetSessions  = "widget.sessions"
	ActWidgetGit       = "widget.git"
	ActWidgetClock     = "widget.clock"
	ActWidgetUsage     = "widget.usage"
	ActWidgetScript    = "widget.script"
)

// System operations.
const (
	OpVolumeUp   = "volume.up"
	OpVolumeDown = "volume.down"
	OpVolumeMute = "volume.mute"
	OpMicMute    = "mic.mute"
	OpLock       = "lock"
	OpMediaPlay  = "media.play"
	OpMediaNext  = "media.next"
	OpMediaBack  = "media.back"
)

// AnyApp is the App of an input.keys or input.text action that may type whatever
// app is in front.
const AnyApp = "*"

// Types of macro step.
const (
	StepAppOpen   = "app.open"
	StepPathOpen  = "path.open"
	StepURLOpen   = "url.open"
	StepShell     = "shell"
	StepWaitPort  = "wait.port"
	StepWaitHTTP  = "wait.http"
	StepWaitApp   = "wait.app"
	StepDelay     = "delay"
	StepClipboard = "clipboard.set"
	StepShortcut  = "shortcut.run"
	StepSystem    = "system"
	StepClaudeNew = "claude.new"
)

// What an app.open step waits for.
const (
	WaitNone    = "none"
	WaitRunning = "running"
	WaitFront   = "front"
)

// What a macro does when a step fails.
const (
	OnErrorStop     = "stop"
	OnErrorContinue = "continue"
)

// Where a new Claude session starts.
const (
	ModeTerminal   = "terminal"
	ModeBackground = "background"
)

// Config is the whole of config.json.
type Config struct {
	Version  int           `json:"version"`
	Settings Settings      `json:"settings"`
	Projects List[Project] `json:"projects"`
	Prompts  List[Prompt]  `json:"prompts"`
	Reasons  List[Reason]  `json:"reasons"` // at most MaxReasons
	Profiles List[Profile] `json:"profiles"`
	Macros   List[Macro]   `json:"macros"`
	// Styles are the looks that a person made.
	Styles List[DeckStyle] `json:"styles"` // at most MaxStyles
}

// Settings holds the options that are not part of a layout.
type Settings struct {
	Port       int            `json:"port"`
	AdminPort  int            `json:"adminPort"`
	FollowApp  bool           `json:"followApp"`
	KeepAwake  bool           `json:"keepAwake"`
	ExtraHosts List[string]   `json:"extraHosts"`
	Claude     ClaudeSettings `json:"claude"`
	Codex      CodexSettings  `json:"codex"`
	Look       LookSettings   `json:"look"`
	Git        GitSettings    `json:"git"`
	Talk       TalkSettings   `json:"talk"`
	Usage      UsageSettings  `json:"usage"`
	Push       PushSettings   `json:"push"`
	Input      InputSettings  `json:"input"`
	// Clock is how every time on the deck is written: "", Clock12 or Clock24.
	Clock string `json:"clock"`
}

// LookSettings says how the deck looks on every phone. Wear decides, and without
// it Theme; of the styles only StyleContrast still has an effect, on a look of
// the program.
type LookSettings struct {
	Style string `json:"style"` // Style* above
	Theme string `json:"theme"` // Theme* above
	Wear  string `json:"wear"`  // the ID of a style of Config.Styles, or "" for Theme
}

// GitSettings says what is shown of the repositories of sessions.
type GitSettings struct {
	Show   bool `json:"show"`   // the Git status, read on this computer
	GitHub bool `json:"github"` // ask GitHub about pull requests
}

// TalkSettings says whether conversations are kept for the phones.
type TalkSettings struct {
	Keep bool `json:"keep"` // in memory only, from the agents' hooks
}

// UsageSettings says which usage limits are read after a click.
type UsageSettings struct {
	Codex bool `json:"codex"` // from the end of Codex's session files
}

// PushSettings says whether phones may be notified while they are locked.
type PushSettings struct {
	On bool `json:"on"` // only then is anything sent outside
}

// InputSettings says whether keys may type and press shortcuts.
type InputSettings struct {
	On bool `json:"on"` // macOS needs its own permission as well
}

// ClaudeSettings holds the Claude options.
type ClaudeSettings struct {
	Hold       string `json:"hold"`       // HoldRace | HoldHandoff
	ClaudePath string `json:"claudePath"` // "" = find on PATH
}

// CodexSettings holds the Codex options.
type CodexSettings struct {
	Ask bool `json:"ask"` // ask the phone; false: sessions only
}

// Project is a folder that macros and sessions can refer to.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// Prompt is a canned prompt.
type Prompt struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
	Off  bool   `json:"off,omitempty"` // switched off: it is not sent
}

// Reason is a stored reason for denying a request. The phone names it by its ID
// and never sends its text.
type Reason struct {
	ID   string `json:"id"`
	Text string `json:"text"` // 1 to 200 characters, one line
}

// Profile is a set of pages, optionally tied to apps.
type Profile struct {
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Apps  List[string] `json:"apps"`
	Pages List[Page]   `json:"pages"`
}

// Page is one screen of keys or sessions.
type Page struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Kind string    `json:"kind"` // PageKeys | PageSessions
	Keys List[Key] `json:"keys"`
	// Moved is the ID of the page whose keys stand here because it had no place
	// for them (version 13). The editor removes it once the person has seen it.
	Moved string `json:"moved,omitempty"`
}

// Key is one configured key.
type Key struct {
	ID    string `json:"id"`
	Slot  int    `json:"slot"` // the top left cell
	W     int    `json:"w"`    // cells wide, 1 or 2
	H     int    `json:"h"`    // cells high, 1 or 2
	Label string `json:"label"`
	Icon  Icon   `json:"icon"`
	// Colour is a word of Colours, or "" for the colour of what it does.
	Colour string `json:"colour,omitempty"`
	Hold   bool   `json:"hold"`
	Action Action `json:"action"`
	Off    bool   `json:"off,omitempty"` // switched off: a press does nothing
	// Draft says that the key is not finished: it lacks what it needs, and a
	// press does nothing.
	Draft bool `json:"draft,omitempty"`
}

// Colours are the colours a key can have. There is no red, green or orange:
// those say something about a key.
var Colours = []string{"blue", "sky", "violet", "teal", "pink", "slate"}

// Icon says what a key or macro shows.
type Icon struct {
	Type  string `json:"type"`            // IconAuto | IconApp | IconSymbol | IconText
	Value string `json:"value,omitempty"` // app ID | symbol name | 1–3 characters
}

// Action says what a key does. Type selects which other fields apply.
type Action struct {
	Type string `json:"type"`
	// App is the app to open. For input.keys and input.text it is the only app
	// that may be in front, AnyApp for any.
	App     string `json:"app,omitempty"`
	URL     string `json:"url,omitempty"`
	Macro   string `json:"macro,omitempty"`
	Op      string `json:"op,omitempty"`
	Text    string `json:"text,omitempty"`
	Name    string `json:"name,omitempty"`
	Page    string `json:"page,omitempty"` // page ID in the same profile
	Profile string `json:"profile,omitempty"`
	Project string `json:"project,omitempty"`
	Prompt  string `json:"prompt,omitempty"` // claude.prompt: prompt ID. claude.new: literal text
	Mode    string `json:"mode,omitempty"`   // terminal | background
	Agent   string `json:"agent,omitempty"`  // widget.usage: claude | codex
	Script  string `json:"script,omitempty"` // widget.script: the command, at most 10,000 characters
	// Every is how often a widget.script runs by itself, in seconds: 30, 60,
	// 300, 900 or 3600, or 0 for only on a tap.
	Every int `json:"every,omitempty"`
	// Keys is the shortcut of input.keys, such as "cmd+shift+p".
	Keys  string `json:"keys,omitempty"`
	Enter bool   `json:"enter,omitempty"` // input.text: press Return at the end
}

// Macro is a named list of steps.
type Macro struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Project string     `json:"project,omitempty"`
	Icon    Icon       `json:"icon"`
	Steps   List[Step] `json:"steps"`
	Off     bool       `json:"off,omitempty"` // switched off: it does not run
}

// Step is one step of a macro. Type selects which other fields apply.
type Step struct {
	Type       string `json:"type"`
	Label      string `json:"label,omitempty"`
	TimeoutMs  int    `json:"timeoutMs,omitempty"` // 0 = default
	OnError    string `json:"onError,omitempty"`   // "" = stop
	App        string `json:"app,omitempty"`
	Wait       string `json:"wait,omitempty"` // "" = none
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
	Value      *bool  `json:"value,omitempty"` // nil = toggle
	Project    string `json:"project,omitempty"`
	Prompt     string `json:"prompt,omitempty"` // literal text
	Mode       string `json:"mode,omitempty"`
}

// Device is a paired phone.
type Device struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Key       string       `json:"key"` // base64url device key; never leaves the store and auth
	CreatedAt int64        `json:"createdAt"`
	LastSeen  int64        `json:"lastSeen"`
	May       List[string] `json:"may"`
}
