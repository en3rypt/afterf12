package main

// The Git side of the mock. It runs neither git nor gh and reads no repository:
// every value below is made up.

import (
	"net/http"
	"time"

	"deck/internal/model"
)

// The values of -git and -github.
var (
	gitStates    = []string{"none", "clean", "busy", "failed", "off", "many", "wait"}
	githubStates = []string{"ok", "waiting", "missing", "signedout", "failed", "nogit", "off", "elsewhere", "none"}
)

// Why a phone gets no pull request under each value of -github that takes it
// away.
var githubMissing = map[string]string{
	"waiting": model.MissingWait, "missing": model.MissingTool, "signedout": model.MissingSignedOut,
	"failed": model.MissingFailed, "elsewhere": model.MissingElsewhere, "none": model.MissingNone,
}

// How long ago the mock's last answer from GitHub was.
const githubAge = 2 * time.Minute

// With -git failed, the age of a pull request that could not be asked about
// again. The phone shows an age from 20 minutes on.
const oldPRAge = 35 * time.Minute

// gitSession is what is known of the repository and tests of one session.
type gitSession struct {
	repo  *model.RepoView
	test  *model.TestView
	title string // of the pull request
	pull  string // why there is none, for this session alone
}

// The names of checks, handed out to the failed, running and passed ones in turn.
var checkNames = []string{
	"test (macos-14)",
	"integration_tests_with_the_race_detector_on_linux_amd64_and_arm64",
	"build", "lint", "test (ubuntu-latest)", "e2e", "codeql", "docs", "deploy preview",
	"size", "race", "vet", "fmt", "license", "coverage",
}

// gitSessions is what -git says about the sessions of the fixtures, by ID.
func gitSessions(state string, now time.Time) map[string]gitSession {
	if state == "none" || state == "many" || state == "wait" {
		return nil
	}
	ago := func(d time.Duration) int64 { return model.Ms(now.Add(-d)) }
	// repo is a branch with an upstream and nothing to report.
	repo := func(change func(*model.RepoView)) *model.RepoView {
		r := &model.RepoView{Branch: "main", Commit: "1a2b3c4", Upstream: true, At: ago(4 * time.Minute)}
		if change != nil {
			change(r)
		}
		return r
	}
	pr := func(number int, state string, passed, failed, running int) *model.PRView {
		return &model.PRView{Number: number, State: state, Passed: passed, Failed: failed, Running: running,
			At: ago(githubAge)}
	}
	test := func(name string, ok, edited bool) *model.TestView {
		return &model.TestView{Name: name, OK: ok, Edited: edited, At: ago(4 * time.Minute)}
	}
	if state == "clean" || state == "failed" {
		all := map[string]gitSession{}
		for _, id := range []string{"s_0", "s_1", "s_3", "s_4", "s_5", "s_6", "s_7"} {
			all[id] = gitSession{repo: repo(nil), test: test("go test", true, false)}
		}
		all["s_2"] = gitSession{repo: repo(func(r *model.RepoView) {
			r.Branch, r.Changed, r.Untracked, r.PR = "feature/db-migration", 5, 2, pr(123, "open", 15, 0, 0)
		}), title: "Move the sessions table to the new schema"}
		if state == "failed" {
			for id, s := range all {
				s.repo.Failed = true
				all[id] = s
			}
			// This one has failed and running checks, as they were long ago.
			old := all["s_2"].repo.PR
			old.Passed, old.Failed, old.Running, old.At = 12, 1, 2, ago(oldPRAge)
			// The first try of this one failed, so there is nothing older.
			all["s_1"] = gitSession{repo: &model.RepoView{Failed: true}}
		}
		return all
	}
	return map[string]gitSession{
		// Many checks still running, and nothing wrong.
		"s_0": {repo: repo(func(r *model.RepoView) {
			r.Branch, r.Ahead, r.PR = "api-refactor", 2, pr(98, "open", 3, 0, 12)
			r.PR.Review = "required"
		}), title: "Split the API handlers", test: test("npm test", true, false)},
		// Conflicts in a rebase, which leaves the head detached.
		"s_1": {repo: repo(func(r *model.RepoView) {
			r.Branch, r.Upstream, r.Op, r.Conflicts, r.Changed = "", false, "rebase", 3, 5
		})},
		// Everything at once.
		"s_2": {repo: repo(func(r *model.RepoView) {
			r.Branch, r.Ahead, r.Behind, r.Worktree = "feature/db-migration", 2, 1, true
			r.Changed, r.Untracked, r.Stash, r.PR = 5, 2, 1, pr(123, "open", 12, 1, 2)
			r.Op = "merge"
			r.PR.Review = "approved"
		}), title: "Move the sessions table to the new schema", test: test("go test", true, true)},
		"s_3": {repo: repo(func(r *model.RepoView) { r.Upstream = false }), test: test("go test", false, false)},
		"s_4": {repo: repo(nil), test: test("go test", true, false)},
		"s_5": {repo: repo(func(r *model.RepoView) {
			r.Branch, r.Worktree, r.Changed, r.PR = "deploy", true, 1, pr(7, "draft", 0, 0, 0)
			r.PR.Review, r.PR.Conflicts = "changes", true
		}), title: "Deploy from a tag", test: test("pytest", false, true)},
		"s_6": {repo: repo(func(r *model.RepoView) {
			r.Behind, r.PR = 4, pr(41, "merged", 6, 0, 0)
		}), title: "Preview of the namespace allocation"},
		"s_7": {repo: repo(func(r *model.RepoView) {
			r.Branch, r.Op, r.PR = "typescript-66", "cherry-pick", pr(66, "closed", 2, 0, 0)
		}), title: "Try TypeScript 6.6"},
	}
}

// fillGit sets what the program sets of a session, as far as the settings allow.
// The caller holds the lock.
func (m *mock) fillGit(sessions []model.Session) {
	settings := m.config.Config.Settings.Git
	for i := range sessions {
		s := &sessions[i]
		known := m.repos[s.ID]
		s.Repo, s.Test, s.Missing = nil, known.test, nil
		var missing model.MissingView
		switch {
		case !settings.Show:
			missing.Git = model.MissingOff
		case m.gitStart == "many" || m.gitStart == "wait":
			missing.Git = m.gitStart // the words are those of the program
		case known.repo == nil:
			missing.Git = model.MissingNone
		default:
			repo := *known.repo
			if missing.Pull = m.noPull(known, settings); missing.Pull != "" {
				repo.PR = nil
			}
			s.Repo = &repo
		}
		if missing != (model.MissingView{}) {
			s.Missing = &missing
		}
		s.Note = note(s.Repo, s.Test)
	}
}

// noPull is why the repository of a session shows no pull request, or "" if it
// has one to show.
func (m *mock) noPull(known gitSession, settings model.GitSettings) string {
	switch {
	case !settings.GitHub:
		return model.MissingOff
	case known.repo.Branch == "": // a detached head has none
		return model.MissingNone
	case githubMissing[m.githubStart] != "":
		return githubMissing[m.githubStart]
	case known.pull != "":
		return known.pull
	case known.repo.PR == nil:
		return model.MissingNone
	}
	return ""
}

// note is the problem that a tile shows, the first that fits.
func note(repo *model.RepoView, test *model.TestView) string {
	switch {
	case repo != nil && repo.Conflicts > 0:
		return "Conflicts"
	case repo != nil && repo.PR != nil && repo.PR.Failed > 0:
		return "Checks failed"
	case test != nil && !test.OK && !test.Edited:
		return "Tests failed"
	}
	return ""
}

// pullRequest returns the pull request of a session as the settings show it, or
// nil. The caller holds the lock.
func (m *mock) pullRequest(id string) *model.PRView {
	settings := m.config.Config.Settings.Git
	if known := m.repos[id]; known.repo != nil && settings.Show && m.noPull(known, settings) == "" {
		return known.repo.PR
	}
	return nil
}

// reads answers itself, and reports false, unless the phone may read and its
// request counts as encrypted.
func (m *mock) reads(w http.ResponseWriter, r *http.Request) bool {
	m.mu.Lock()
	may := model.Allows(m.mayOf(deviceOf(r)), model.MayRead)
	encrypted := m.encrypted()
	m.mu.Unlock()
	switch {
	case !may:
		write(w, notAllowed)
	case !encrypted:
		write(w, fail(model.ErrForbidden, "Needs an encrypted connection"))
	default:
		return true
	}
	return false
}

// repoDetail is GET /api/repo.
func (m *mock) repoDetail(w http.ResponseWriter, r *http.Request) {
	if !m.reads(w, r) {
		return
	}
	id := r.URL.Query().Get("id")
	m.mu.Lock()
	pr, title := m.pullRequest(id), m.repos[id].title
	m.mu.Unlock()
	switch {
	case pr == nil:
		write(w, fail(model.ErrNotFound, "No pull request"))
	default:
		writeJSON(w, http.StatusOK, model.RepoDetail{Title: title, Checks: checks(pr)})
	}
}

// checks names the checks of a pull request: failed first, then running, then
// passed.
func checks(pr *model.PRView) model.List[model.CheckView] {
	var all model.List[model.CheckView]
	for _, group := range []struct {
		state string
		n     int
	}{{"failed", pr.Failed}, {"running", pr.Running}, {"passed", pr.Passed}} {
		for range group.n {
			all = append(all, model.CheckView{Name: checkNames[len(all)%len(checkNames)], State: group.state})
		}
	}
	return all
}

// gitStatus is GET /admin/git: what -github says, and "off" while the setting is.
func (m *mock) gitStatus(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	on, state := m.config.Config.Settings.Git.GitHub, m.githubStart
	m.mu.Unlock()
	status := model.GitStatus{Git: state != "nogit", GitHub: state}
	switch {
	case !on || state == "nogit":
		status.GitHub = "off"
	case state == "ok" || state == "off" || state == "elsewhere" || state == "none":
		// GitHub itself is well; off is here once it is switched on again.
		status.GitHub = "ok"
		status.At = model.Ms(m.now().Add(-githubAge))
	}
	writeJSON(w, http.StatusOK, status)
}
