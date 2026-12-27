package model

// LoginRequest exchanges a one-time code for a token.
type LoginRequest struct {
	Code string `json:"code"`
}

// LoginResponse carries the editor's token.
type LoginResponse struct {
	Token string `json:"token"`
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
	May List[string] `json:"may"`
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

// MacroRunView is a test run with its output.
type MacroRunView struct {
	Run    Run       `json:"run"`
	Detail RunDetail `json:"detail"`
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
