package model

// Session status.
const (
	StApproval = "approval"
	StQuestion = "question"
	StWaiting  = "waiting"
	StBusy     = "busy"
	StDone     = "done"
	StFailed   = "failed"
	StIdle     = "idle"
)

// The agents a session or an approval can come from.
const (
	SourceClaude = "claude"
	SourceCodex  = "codex"
)

// Macro run status.
const (
	RunRunning   = "running"
	RunOK        = "ok"
	RunFailed    = "failed"
	RunCancelled = "cancelled"
)

// Kinds of approval.
const (
	KindTool     = "tool"
	KindQuestion = "question"
	KindPlan     = "plan"
)

// How an approval body is shown.
const (
	BodyCommand = "command"
	BodyDiff    = "diff"
	BodyText    = "text"
	BodyJSON    = "json"
)

// How an approval is confirmed.
const (
	TierTap  = "tap"
	TierHold = "hold"
)

// The parts of a request that can be cut to fit. Approval.Cut names them in this
// order.
const (
	PartTitle    = "title" // the title and the name of the tool
	PartBody     = "body"
	PartReason   = "reason"
	PartFolder   = "folder"
	PartSession  = "session" // the names of the session and of its project
	PartQuestion = "question"
	PartAgent    = "agent"
)

// Why an approval takes a tap or a hold.
const (
	WhyHarmless = "harmless" // a command on the list
	WhyListed   = "listed"   // a command that is not on it
	WhySandbox  = "sandbox"  // a command outside the sandbox
	WhyNetwork  = "network"  // a command with network access
	WhyInside   = "inside"   // a file or a search inside the session's folder
	WhyOutside  = "outside"  // the same, and not
	WhySimple   = "simple"   // a change that is not a simple one
	WhyHidden   = "hidden"   // the name of the file holds a hidden character
	WhyWeb      = "web"
	WhySearch   = "search"
	WhyService  = "service" // a tool of a connected service
	WhyPlan     = "plan"
	WhyUnknown  = "unknown" // shown as it arrived, or a tool without a view
	WhyCodex    = "codex"
)

// What happens to the file that a line of a diff names.
const (
	FileUpdated  = ""
	FileNew      = "new"
	FileDeleted  = "deleted"
	FileMoved    = "moved"    // the name it is moved to
	FileReplaced = "replaced" // a file that is there is written anew
)

// Names of the stream events.
const (
	EvHello     = "hello"
	EvLayout    = "layout"
	EvState     = "state"
	EvApprovals = "approvals"
	EvWidgets   = "widgets"
)

// Hello is the first event of a stream.
type Hello struct {
	Inst    string `json:"inst"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	OS      string `json:"os"`
	Version string `json:"version"`
	Now     int64  `json:"now"`
	// Start is when the program started, in ms. It forgets what it answered when
	// it starts anew.
	Start     int64       `json:"start"`
	Device    HelloDevice `json:"device"`
	KeepAwake bool        `json:"keepAwake"`
	// Push is the public key to sign up for notifications with. It is there only
	// while they are on and over an encrypted connection.
	Push string `json:"push,omitempty"`
	// Pushed says that the Mac holds a registration of this phone. It is there
	// only together with Push.
	Pushed bool `json:"pushed,omitempty"`
}

// HelloDevice names the phone that opened the stream.
type HelloDevice struct {
	ID   string       `json:"id"`
	Name string       `json:"name"`
	May  List[string] `json:"may"`
}

// Layout is what the phone shows: profiles, pages and keys.
type Layout struct {
	Rev       int               `json:"rev"`
	FollowApp bool              `json:"followApp"`
	Look      LookView          `json:"look"`
	Clock     string            `json:"clock,omitempty"` // Clock*, or "" as the phone has it
	Profiles  List[ProfileView] `json:"profiles"`
	Prompts   List[PromptView]  `json:"prompts"`
}

// ThemeMade is the theme of a deck whose colours are in the file /style.css.
const ThemeMade = "made"

// LookView says what the deck wears. The last four fields are there only where
// Theme is ThemeMade; Sheet is then the mark of the file /style.css.
type LookView struct {
	Theme string `json:"theme"` // tide | graphite | mono | made
	Sheet string `json:"sheet,omitempty"`
	Light bool   `json:"light,omitempty"`
	Mark  string `json:"mark,omitempty"`
	Hold  string `json:"hold,omitempty"`
}

// ProfileView is the phone's view of a profile.
type ProfileView struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Apps  List[string]   `json:"apps"`
	Pages List[PageView] `json:"pages"`
}

// PageView is the phone's view of a page.
type PageView struct {
	ID   string        `json:"id"`
	Name string        `json:"name"`
	Kind string        `json:"kind"`
	Rows int           `json:"rows"` // upright: 6 to 9; 0 for a page of sessions
	Keys List[KeyView] `json:"keys"`
}

// PromptView is the phone's view of a canned prompt.
type PromptView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// KeyView is the phone's view of a key. It never carries scripts, paths,
// clipboard text or URLs, nor the text or the app of a key that types. The Ref
// of a key that types or presses a shortcut is empty.
type KeyView struct {
	ID    string   `json:"id"`
	Slot  int      `json:"slot"` // the top left cell, in 6 columns
	Up    int      `json:"up"`   // the same on a phone held upright, in 3 columns
	W     int      `json:"w"`    // cells wide
	H     int      `json:"h"`    // cells high
	Label string   `json:"label"`
	Icon  IconView `json:"icon"`
	// Colour is a word of Colours, or "" for the colour of what the key does.
	Colour string `json:"colour,omitempty"`
	Kind   string `json:"kind"` // an Act* value
	Ref    string `json:"ref"`
	Hold   bool   `json:"hold"`
	Need   string `json:"need"` // the right this key needs, or ""
	// Off says that the key, its macro or its prompt is switched off.
	Off bool `json:"off,omitempty"`
	// Draft says that the key is not finished. Off is then set as well.
	Draft bool `json:"draft,omitempty"`
}

// IconView is the phone's view of an icon. Exactly one field is set.
type IconView struct {
	App    string `json:"app,omitempty"`
	Symbol string `json:"symbol,omitempty"`
	Text   string `json:"text,omitempty"`
}

// State is everything that changes while the deck is open.
type State struct {
	Rev      int           `json:"rev"`
	Front    string        `json:"front"`
	Running  List[string]  `json:"running"`
	Audio    AudioState    `json:"audio"`
	Claude   ClaudeState   `json:"claude"`
	Sessions List[Session] `json:"sessions"`
	Runs     List[Run]     `json:"runs"`
	Setup    int           `json:"setup,omitempty"` // port of the setup page while a certificate is being set up, else 0
	// Usage is the known limits of the agents, by agent, then the shorter window
	// first. Left out when none is known.
	Usage List[UsageWindow] `json:"usage,omitempty"`
}

// AudioState is the sound and microphone state.
type AudioState struct {
	Volume   int  `json:"volume"`
	Muted    bool `json:"muted"`
	MicMuted bool `json:"micMuted"`
	HasMic   bool `json:"hasMic"`
	// HasVolume says that there is an output whose volume can be set.
	HasVolume bool `json:"hasVolume"`
}

// ClaudeState says whether Claude is connected.
type ClaudeState struct {
	Installed bool   `json:"installed"`
	Roster    string `json:"roster"` // ok | unavailable | off
}

// Session is one session of an agent.
type Session struct {
	ID        string `json:"id"`
	Source    string `json:"source"` // Source* above
	Slot      int    `json:"slot"`   // global, from 0; page index = slot / SessionsPerPage
	Name      string `json:"name"`
	Project   string `json:"project"`
	In        string `json:"in,omitempty"` // name of the user's project the session works in
	Kind      string `json:"kind"`         // interactive | background
	Status    string `json:"status"`       // St* below
	StartedAt int64  `json:"startedAt"`
	Since     int64  `json:"since,omitempty"` // when it came into this status, Unix ms
	Stopping  bool   `json:"stopping"`
	CanStop   bool   `json:"canStop"`
	CanFollow bool   `json:"canFollow,omitempty"` // it waits for a stored prompt
	// What is known about the session's folder and its work. Left out when
	// there is nothing to say.
	Repo *RepoView `json:"repo,omitempty"`
	Test *TestView `json:"test,omitempty"`
	Note string    `json:"note,omitempty"` // a problem for the tile
}

// Run is one execution of a macro.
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

// RunDetail is the output of a run.
type RunDetail struct {
	ID       string       `json:"id"`
	Status   string       `json:"status"`
	Error    string       `json:"error"`
	ExitCode *int         `json:"exitCode"` // null if no shell step ended
	Tail     List[string] `json:"tail"`
	Failed   List[int]    `json:"failed"` // steps, from 1, that failed while the macro went on
}

// Approvals is the list of prompts waiting for an answer.
type Approvals struct {
	Rev   int            `json:"rev"`
	Items List[Approval] `json:"items"`
	// Reasons are the stored reasons for a denial. Only the event of phones with
	// the right to approve has them. Left out when there are none.
	Reasons List[Reason] `json:"reasons,omitempty"`
}

// Approval is one prompt waiting for an answer.
type Approval struct {
	ID        string             `json:"id"`
	SessionID string             `json:"sessionId"`
	Source    string             `json:"source"` // Source* above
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
	Stop      bool               `json:"stop"` // "deny and stop" is possible
	Always    List[AlwaysChoice] `json:"always"`
	Questions List[Question]     `json:"questions,omitempty"`
	Agent     string             `json:"agent,omitempty"`
	// Cut names the parts that were cut, as Part* above. There is one whenever
	// Truncated is set.
	Cut List[string] `json:"cut,omitempty"`
	// Both says that the computer shows its own prompt at the same time.
	Both bool `json:"both,omitempty"`
	// Why says why Tier is what it is, as Why* above. It is left out for a
	// question and for a request that was cut.
	Why string `json:"why,omitempty"`
	// Raw says that the request is shown as it arrived, because a part of it is
	// not known.
	Raw bool `json:"raw,omitempty"`
	// Files has a word, File* above, for each line of a diff that names a file,
	// in their order. The words a line ends with can be part of a name.
	Files List[string] `json:"files,omitempty"`
	// Hidden is where a hidden character was written out in the body, the reason
	// or the folder, by Part*: where each escape starts, counted in UTF-16 units
	// of the text as sent.
	Hidden    map[string]List[int] `json:"hidden,omitempty"`
	CreatedAt int64                `json:"createdAt"`
	ExpiresAt int64                `json:"expiresAt"`
}

// AlwaysChoice is one "always allow" rule on offer.
type AlwaysChoice struct {
	Index int    `json:"index"`
	Label string `json:"label"`
}

// Question is one question Claude asks.
type Question struct {
	Question string       `json:"question"`
	Header   string       `json:"header"`
	Multi    bool         `json:"multi"`
	Options  List[Option] `json:"options"`
}

// Option is one answer to a question.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Widgets is what the script keys show. A phone without the right to run macros
// gets no items.
type Widgets struct {
	Rev   int                   `json:"rev"`
	Items map[string]WidgetView `json:"items"` // by key ID
}

// WidgetView is what one script key shows.
type WidgetView struct {
	Lines   List[string] `json:"lines"`             // at most 6
	Value   *int         `json:"value,omitempty"`   // of the bar, 0 to 100
	State   string       `json:"state,omitempty"`   // "", ok or bad
	Error   string       `json:"error,omitempty"`   // of the last run
	At      int64        `json:"at"`                // of the last good run in Unix ms, 0: none
	Running bool         `json:"running,omitempty"` // started by a tap
}
