package repo

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"deck/internal/agent"
	"deck/internal/model"
)

type ghKind int

const (
	ghFound ghKind = iota
	ghNone         // the branch has no pull request
	ghNotGitHub
	ghSignedOut
	ghMissing // there is no gh
	ghFailed  // couldn't be asked
	ghMoved   // the branch changed while asking
)

type answer struct {
	kind       ghKind
	pr         model.PRView
	title, url string
	checks     []model.CheckView
}

type ghResult struct {
	answer
	key     branchKey
	started time.Time
}

// ask asks GitHub about the pull request of the current branch of p.
func (w *Watcher) ask(ctx context.Context, p place, key branchKey, started time.Time) ghResult {
	res := ghResult{key: key, started: started}
	gh := w.o.GH()
	if !filepath.IsAbs(gh) {
		res.kind = ghMissing
		return res
	}
	// No token variable is passed on.
	env := []string{
		"HOME=" + w.o.Home,
		"PATH=" + w.o.Path,
		"LC_ALL=C",
		"GH_PROMPT_DISABLED=1",
		"GH_NO_UPDATE_NOTIFIER=1",
		"GH_NO_EXTENSION_UPDATE_NOTIFIER=1",
		"GH_TELEMETRY=false",
		"NO_COLOR=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0",
	}
	out, errOut, code := w.command(ctx, w.ghLimit, ghMax, p.top, env, gh,
		"pr", "view", "--json", "number,title,url,state,isDraft,reviewDecision,mergeable,statusCheckRollup")
	res.answer = readAnswer(out, errOut, code)
	if res.kind == ghFailed && ctx.Err() == nil {
		w.o.Log.Warn("GitHub couldn't be asked", "exit", code)
	}
	// gh reads the branch itself, so its answer may be about another one.
	if (res.kind == ghFound || res.kind == ghNone) && moved(p.gitDir, key.name) {
		res.answer = answer{kind: ghMoved}
	}
	return res
}

// moved says whether the head of a Git folder is known to be off the branch.
func moved(gitDir, name string) bool {
	if gitDir == "" {
		return false
	}
	head := strings.TrimRight(readSmall(filepath.Join(gitDir, "HEAD")), "\r\n")
	now, ok := strings.CutPrefix(head, "ref: refs/heads/")
	// With the reftable format HEAD names .invalid and says nothing.
	return head != "" && (!ok || now != name && now != ".invalid")
}

// readAnswer reads what gh printed and how it ended.
func readAnswer(out, errOut []byte, code int) answer {
	switch {
	case code == 0:
		return readPR(out)
	case code == 4:
		return answer{kind: ghSignedOut}
	case code == 1 && bytes.Contains(errOut, []byte("no pull requests found")):
		return answer{kind: ghNone}
	case code == 1 && (bytes.Contains(errOut, []byte("none of the git remotes")) ||
		bytes.Contains(errOut, []byte("no git remotes"))):
		return answer{kind: ghNotGitHub}
	}
	return answer{kind: ghFailed}
}

func readPR(out []byte) answer {
	var p struct {
		Number         int    `json:"number"`
		Title          string `json:"title"`
		URL            string `json:"url"`
		State          string `json:"state"`
		IsDraft        bool   `json:"isDraft"`
		ReviewDecision string `json:"reviewDecision"`
		Mergeable      string `json:"mergeable"`
		Checks         []struct {
			Type       string `json:"__typename"`
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			Context    string `json:"context"`
			State      string `json:"state"`
		} `json:"statusCheckRollup"`
	}
	if json.Unmarshal(out, &p) != nil || p.Number <= 0 {
		return answer{kind: ghFailed}
	}
	a := answer{title: clip(agent.Visible(p.Title), 200), url: webAddress(p.URL)}
	a.pr = model.PRView{Number: p.Number, Conflicts: p.Mergeable == "CONFLICTING"}
	switch p.State {
	case "OPEN":
		a.pr.State = "open"
		if p.IsDraft {
			a.pr.State = "draft"
		}
	case "MERGED":
		a.pr.State = "merged"
	case "CLOSED":
		a.pr.State = "closed"
	default:
		return answer{kind: ghFailed}
	}
	switch p.ReviewDecision {
	case "APPROVED":
		a.pr.Review = "approved"
	case "CHANGES_REQUESTED":
		a.pr.Review = "changes"
	case "REVIEW_REQUIRED":
		a.pr.Review = "required"
	}
	var failed, running, passed []model.CheckView
	for _, c := range p.Checks {
		name, result, done := c.Name, c.Conclusion, c.Status == "COMPLETED"
		if c.Type == "StatusContext" {
			name, result, done = c.Context, c.State, true
		}
		check := model.CheckView{Name: clip(agent.Visible(name), 100), State: "running"}
		switch {
		case !done:
		case result == "SUCCESS" || c.Type != "StatusContext" && (result == "NEUTRAL" || result == "SKIPPED"):
			check.State = "passed"
		case result == "FAILURE" || c.Type == "StatusContext" && result == "ERROR" ||
			c.Type != "StatusContext" && slices.Contains([]string{"CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE"}, result):
			check.State = "failed"
		}
		switch check.State {
		case "passed":
			passed = append(passed, check)
		case "failed":
			failed = append(failed, check)
		default:
			running = append(running, check)
		}
	}
	a.pr.Passed, a.pr.Failed, a.pr.Running = len(passed), len(failed), len(running)
	a.checks = slices.Concat(failed, running, passed)
	a.checks = a.checks[:min(len(a.checks), 100)]
	return a
}

// webAddress returns raw if it is an https address without a user name, else "".
func webAddress(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(raw, "https://") || u.User != nil || u.Host == "" {
		return ""
	}
	return u.String()
}
