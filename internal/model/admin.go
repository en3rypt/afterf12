package model

import "deck/internal/recent"

// LoginRequest exchanges a one-time code for a token.
type LoginRequest struct {
	Code string `json:"code"`
}

// LoginResponse carries the editor's token.
type LoginResponse struct {
	Token string `json:"token"`
	Start string `json:"start"` // another one after each start of the program
	// Kept is the name under which settings that could not be read were kept. It
	// is said once, with the first sign-in after that start.
	Kept string `json:"kept,omitempty"`
}

// ConfigEnvelope is a configuration with its revision.
type ConfigEnvelope struct {
	Rev    int    `json:"rev"`
	Config Config `json:"config"`
}

// RevResponse carries the revision after a save.
type RevResponse struct {
	Rev int `json:"rev"`
}

// AppView is an installed app as the editor sees it.
type AppView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	Pinned bool   `json:"pinned"`
}

// PathInfo says what is at a path.
type PathInfo struct {
	Exists bool `json:"exists"`
	Dir    bool `json:"dir"`
}

// PairOffer is a pairing code to show.
type PairOffer struct {
	PairID    string `json:"pairId"`
	URL       string `json:"url"`
	QR        string `json:"qr"`
	ExpiresAt int64  `json:"expiresAt"`
	// Code and Address are there only if the code is to be typed: the secret of
	// the picture in letters, and where the phone finds this computer, such as
	// "192.168.1.20:47800", with "https://" before it if it is encrypted.
	Code    string `json:"code,omitempty"`
	Address string `json:"address,omitempty"`
}

// PairStatus says how far a pairing has got.
type PairStatus struct {
	Status string      `json:"status"` // waiting | paired | expired
	Device *DeviceView `json:"device,omitempty"`
}

// DeviceView is a paired phone as the editor sees it.
type DeviceView struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	CreatedAt int64        `json:"createdAt"`
	LastSeen  int64        `json:"lastSeen"`
	Online    bool         `json:"online"`
	May       List[string] `json:"may"`
}

// PushPhone is a phone that has signed up for notifications, as the editor sees
// it.
type PushPhone struct {
	Device string `json:"device"`
	Name   string `json:"name"`
	At     int64  `json:"at"`    // when a message was last accepted, ms, 0: none
	Error  string `json:"error"` // why the last one was not, "" for no problem
}

// InputStatus says whether keys can type and press shortcuts.
type InputStatus struct {
	On      bool   `json:"on"`      // the switch
	Allowed bool   `json:"allowed"` // macOS permits it
	Asked   bool   `json:"asked"`   // the permission was asked for since the program started
	Pane    string `json:"pane"`    // the name in System Settings of this macOS
	Stable  bool   `json:"stable"`  // signed with a certificate, not ad hoc
	App     bool   `json:"app"`     // started as an app, not from a terminal
}

// PairOfferRequest asks for a pairing code and says what its phone may do.
type PairOfferRequest struct {
	May   List[string] `json:"may"`
	Typed bool         `json:"typed,omitempty"` // the code is also to be typed
}

// DeviceUpdate renames a phone or changes what it may do. Exactly one field is
// given.
type DeviceUpdate struct {
	Name *string       `json:"name"`
	May  *List[string] `json:"may"`
}

// MacroRunRequest test-runs a macro.
type MacroRunRequest struct {
	MacroID string `json:"macroId"`
}

// MacroRunView is a test run with its output, its steps and what may explain a
// failure. It is for the editor alone: a phone gets a RunDetail and no more.
type MacroRunView struct {
	Run     Run            `json:"run"`
	Detail  RunDetail      `json:"detail"`
	Steps   List[StepView] `json:"steps"`
	Because *Because       `json:"because,omitempty"`
}

// StatusSkipped is the status of a command that was not started because its port
// was open. The other statuses of a step are those of a run, and "" for a step
// that has not started.
const StatusSkipped = "skipped"

// StepView is one step of a test run.
type StepView struct {
	Status string `json:"status"` // "", running, ok, failed, skipped
	Ms     int64  `json:"ms"`     // how long it took or has taken
	Error  string `json:"error,omitempty"`
}

// Because is an earlier step of a run that was left running, when a wait after
// it failed.
type Because struct {
	Step  int          `json:"step"`  // its number, from 1
	Lines List[string] `json:"lines"` // the end of what it has printed since
}

// ChosenFolder is the folder chosen in the system's own window, "" if the user
// gave up.
type ChosenFolder struct {
	Path string `json:"path"`
}

// AdminCancel cancels a test run.
type AdminCancel struct {
	RunID string `json:"runId"`
}

// ClaudeScope chooses which settings file Claude hooks go into.
type ClaudeScope struct {
	Scope  string `json:"scope"` // user | project
	Dir    string `json:"dir,omitempty"`
	Follow bool   `json:"follow,omitempty"` // plan: with the waiting hook
}

// ClaudeStatus describes the Claude installation.
type ClaudeStatus struct {
	Found     bool         `json:"found"`
	Version   string       `json:"version"`
	Installed bool         `json:"installed"`
	Foreign   List[string] `json:"foreign"`
	Policy    string       `json:"policy"`
	Hold      string       `json:"hold"`
	Follow    bool         `json:"follow"` // the waiting hook is there
}

// CodexStatus describes the Codex installation.
type CodexStatus struct {
	Found     bool   `json:"found"` // the Codex folder exists
	Installed bool   `json:"installed"`
	Seen      bool   `json:"seen"`   // a hook has called since the program started
	Policy    string `json:"policy"` // ok | managed | blocked
	Both      bool   `json:"both"`   // config.toml has hooks too
}

// ClaudePlan is the change that would turn Claude on.
type ClaudePlan struct {
	ID    string       `json:"id"`
	Path  string       `json:"path"`
	Added List[string] `json:"added"`
	After string       `json:"after"`
}

// InstallRequest applies a plan that was shown.
type InstallRequest struct {
	PlanID string `json:"planId"`
}

// InstallResponse names the backup made by an install.
type InstallResponse struct {
	Backup string `json:"backup"`
}

// UninstallResponse counts the removed handlers.
type UninstallResponse struct {
	Removed int `json:"removed"`
}

// SystemInfo describes the running program.
type SystemInfo struct {
	Login     bool         `json:"login"`
	Addresses List[string] `json:"addresses"`
	Version   string       `json:"version"`
	Private   bool         `json:"private"` // the private connection is on, being changed, or a rule may be left
	Own       bool         `json:"own"`     // the own-certificate mode is not off, or its certificate is to be removed
}

// SystemUpdate changes system options.
type SystemUpdate struct {
	Login bool `json:"login"`
}

// RevRequest names the revision that a change starts from.
type RevRequest struct {
	Rev int `json:"rev"`
}

// HistoryView is what was changed lately, as the editor sees it, newest first.
type HistoryView struct {
	Entries  List[HistoryEntry] `json:"entries"`
	Previous *HistoryChange     `json:"previous,omitempty"` // the change that going back would take back
}

// HistoryChange says what was changed, and when.
type HistoryChange struct {
	At   int64        `json:"at"`
	What List[string] `json:"what"`
}

// HistoryEntry is one change of the history.
type HistoryEntry struct {
	ID    string            `json:"id"`
	From  int64             `json:"from"` // the first save that belongs to it, ms
	At    int64             `json:"at"`   // the last one
	What  List[string]      `json:"what"`
	Pages List[HistoryPage] `json:"pages"` // the pages it changed
}

// HistoryPage names a page that a change touched.
type HistoryPage struct {
	Profile string `json:"profile"` // ID
	Page    string `json:"page"`    // ID
	Name    string `json:"name"`    // of the page, as it was
	Made    bool   `json:"made"`    // the change made the page, so it has no earlier state
}

// BackupDownload is a backup to be saved as a file.
type BackupDownload struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// BackupRequest carries the text of a backup that is to be looked at.
type BackupRequest struct {
	Text string `json:"text"`
}

// RestoreRequest carries the text of a backup that is to be restored.
type RestoreRequest struct {
	Text string `json:"text"`
	Rev  int    `json:"rev"`
}

// BackupView says what restoring a backup would do.
type BackupView struct {
	At      int64        `json:"at"`
	App     string       `json:"app"` // the version that saved it
	Own     bool         `json:"own"` // made here, and not changed since
	Changes List[string] `json:"changes"`
	Holds   BackupHolds  `json:"holds"`
	Off     int          `json:"off"` // things that arrive switched off, of someone else's
}

// BackupHolds counts what a backup holds.
type BackupHolds struct {
	Profiles int `json:"profiles"`
	Pages    int `json:"pages"`
	Keys     int `json:"keys"`
	Macros   int `json:"macros"`
	Prompts  int `json:"prompts"`
	Reasons  int `json:"reasons"`
}

// ResetResponse answers a start from nothing.
type ResetResponse struct {
	Rev     int    `json:"rev"`
	Message string `json:"message"` // what could not be done, or ""
}

// ShownRequest says what the calling phone shows, for the editor's help. It
// changes nothing but that line there.
type ShownRequest struct {
	RID     string `json:"rid"`
	Profile string `json:"profile"` // ID
	Pinned  bool   `json:"pinned"`  // it stays on it, whatever app is in front
}

// HelpView is what the editor's help guide is told: what the program has just
// checked, and what it remembers of the last hour, newest first. It holds no
// name, command, text or question.
type HelpView struct {
	Now      int64                `json:"now"`
	Network  HelpNetwork          `json:"network"`
	Page     HelpPage             `json:"page"`
	Arrivals List[recent.Arrival] `json:"arrivals"`
	Presses  List[recent.Press]   `json:"presses"`
	Asked    List[recent.Asked]   `json:"asked"`
	Phones   List[HelpPhone]      `json:"phones"`
}

// HelpNetwork says whether this computer is on a network a phone could reach.
type HelpNetwork struct {
	OK      bool   `json:"ok"`
	Address string `json:"address"` // this computer's on it, or ""
}

// HelpPage says whether the page for phones answers, asked from this computer at
// the address a phone would use. It does not show that a phone gets through.
type HelpPage struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"` // why not, or "" if there is nothing to add
	// Cause is "port" if another program has the port, "closed" if it is not
	// open to phones now, and else "".
	Cause string `json:"cause,omitempty"`
}

// HelpPhone is what is known of one paired phone.
type HelpPhone struct {
	Device  string `json:"device"`
	Online  bool   `json:"online"`
	Left    int64  `json:"left"`    // when it was last connected, ms; 0: it is, or not since the start
	Profile string `json:"profile"` // the one it shows, or "" if that is not known
	Pinned  bool   `json:"pinned"`
}

// StyleLook is a look of the program as the editor offers it. Style holds what a
// style made from it starts with: the twelve settings, no ID and no name.
type StyleLook struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Drawn  bool      `json:"drawn"`  // the phone has it in its own files
	Swatch [2]string `json:"swatch"` // two colours for a small picture
	Style  DeckStyle `json:"style"`
}

// StyleLooks answers GET /admin/style. Max is the most styles there can be.
type StyleLooks struct {
	Looks List[StyleLook] `json:"looks"`
	Max   int             `json:"max"`
}

// StyleRequest carries a style to be worked out or to be made into a file.
type StyleRequest struct {
	Style DeckStyle `json:"style"`
}

// StylePreview is what a style looks like. Values are the tokens of the deck;
// Notes say what was not taken as the settings have it.
type StylePreview struct {
	Values map[string]string `json:"values"`
	Light  bool              `json:"light"`
	Mark   string            `json:"mark"`
	Hold   string            `json:"hold"`
	Swatch [2]string         `json:"swatch"`
	Notes  List[string]      `json:"notes"`
}

// StyleFile is a style as the file that is passed on. Name is the file's.
type StyleFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// StyleText carries the text of a file that is to be read.
type StyleText struct {
	Text string `json:"text"`
}

// StyleRead is the style of a file, without an ID. Nothing is stored by reading.
type StyleRead struct {
	Style DeckStyle    `json:"style"`
	Notes List[string] `json:"notes"`
}
