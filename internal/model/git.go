package model

// RepoView is the Git status of the repository a session works in. It holds
// counts, and no path.
type RepoView struct {
	Branch    string  `json:"branch"`       // "" on a detached head
	Commit    string  `json:"commit"`       // 7 characters, or ""
	Op        string  `json:"op,omitempty"` // merge | rebase | cherry-pick | revert | bisect
	Worktree  bool    `json:"worktree,omitempty"`
	Upstream  bool    `json:"upstream"`
	Ahead     int     `json:"ahead"`
	Behind    int     `json:"behind"`
	Changed   int     `json:"changed"`
	Untracked int     `json:"untracked"`
	Conflicts int     `json:"conflicts"`
	Stash     int     `json:"stash"`
	Failed    bool    `json:"failed,omitempty"` // the last try failed; the rest is older
	At        int64   `json:"at"`
	PR        *PRView `json:"pr,omitempty"`
}

// PRView is the pull request of a branch. It never carries the title, the
// address or the name of a check.
type PRView struct {
	Number    int    `json:"number"`
	State     string `json:"state"`            // open | draft | merged | closed
	Review    string `json:"review,omitempty"` // approved | changes | required
	Conflicts bool   `json:"conflicts,omitempty"`
	Passed    int    `json:"passed"` // checks
	Failed    int    `json:"failed"`
	Running   int    `json:"running"`
	At        int64  `json:"at"`
}

// MissingView says why a session shows no Git status, or none of a pull
// request: a Missing* word for the one that is missing.
type MissingView struct {
	Git  string `json:"git,omitempty"`
	Pull string `json:"pull,omitempty"` // only where there is a Git status
}

// Why a fact about a session's folder is missing.
const (
	MissingOff       = "off"       // git, pull: switched off on the computer
	MissingNone      = "none"      // git: no repository; pull: asked, there is none
	MissingWait      = "wait"      // git, pull: not read yet
	MissingMany      = "many"      // git: more repositories are open than are read
	MissingTool      = "tool"      // pull: the GitHub tool isn't there
	MissingSignedOut = "signedout" // pull
	MissingFailed    = "failed"    // pull: the last question failed
	MissingElsewhere = "elsewhere" // pull: the repository is not on GitHub
)

// TestView is the last test command of a session. It never carries the command
// or its output.
type TestView struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Edited bool   `json:"edited,omitempty"` // files were edited since
	At     int64  `json:"at"`
}

// RepoDetail is what only a phone with MayRead gets about a pull request.
type RepoDetail struct {
	Title  string          `json:"title"`
	Checks List[CheckView] `json:"checks"` // failed first, then running, then passed; at most 100
}

// CheckView is one check of a pull request.
type CheckView struct {
	Name  string `json:"name"`
	State string `json:"state"` // passed | failed | running
}

// GitStatus says to the editor whether Git and GitHub can be asked.
type GitStatus struct {
	Git    bool   `json:"git"`    // a usable git was found
	GitHub string `json:"github"` // off | waiting | ok | missing | signedout | failed
	At     int64  `json:"at"`     // last answer from GitHub, or 0
}
