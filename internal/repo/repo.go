// Package repo reads the Git status of the folders that sessions work in, asks
// GitHub about their pull requests and keeps the last test run of each session.
// It never logs a branch, a title, a name of a check, an address or a folder.
package repo

import (
	"cmp"
	"context"
	"log/slog"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"deck/internal/agent"
	"deck/internal/model"
)

// Session is a listed session and the folder it works in.
type Session struct{ ID, Cwd string }

// Options is what a Watcher needs. Every function must be safe to call from any
// goroutine. Settings is called by Fill, so it must not wait for Fill's caller.
type Options struct {
	Git, GH  func() string // full path with links resolved, or ""
	Path     string        // PATH for gh
	Home     string
	Sessions func() []Session
	Active   func() bool // a phone is connected
	Settings func() model.GitSettings
	OnChange func() // what Fill sets may have changed
	Log      *slog.Logger
}

const (
	maxRepos    = 12
	eventDelay  = time.Second      // from an event to the run
	minGap      = 5 * time.Second  // between two runs in one repository
	period      = time.Minute      // between runs without events
	reannounce  = 5 * time.Minute  // OnChange for unchanged values, so they don't look old
	failRest    = 5 * time.Minute  // after a failed run
	gitLimit    = 5 * time.Second  // for one run of Git
	gitMax      = 4 << 20          // bytes of its output
	ghLimit     = 15 * time.Second // for one run of gh
	ghMax       = 1 << 20          // bytes of its output
	pushDelay   = 10 * time.Second // from a push to asking GitHub
	askGap      = 10 * time.Second // between two questions about a branch
	checkPeriod = time.Minute      // while checks are running
	idlePeriod  = 10 * time.Minute // otherwise
	hourly      = 60               // questions in any hour
	signedRest  = 10 * time.Minute // after "not signed in"
	missingRest = time.Minute      // while there is no gh
	forget      = time.Hour        // an unlisted session without events
	maxSessions = 512
	maxBranches = 100
)

type session struct {
	scanned bool
	top     string    // of its repository, "" if none
	last    time.Time // latest event
	fresh   time.Time // first event no scan has seen yet
	pushed  time.Time // latest push no scan has seen yet
	test    *model.TestView
}

type repo struct {
	place
	chosen bool
	latest time.Time // latest event of its sessions
	ran    time.Time // end of the last run
	soon   time.Time // run for an event; zero: there is none
	rest   time.Time // no run before, after a failure
	push   time.Time // ask GitHub then; zero: there was no push
	view   *model.RepoView
	branch string // as Git wrote it, "" on a detached head
	told   int64  // view.At at the last OnChange for this repository
}

type branchKey struct{ top, name string }

type branch struct {
	asked      time.Time
	none       bool // the last answer was that there is no pull request
	failed     bool // the last question got no answer
	pr         *model.PRView
	title, url string
	checks     []model.CheckView
}

// Watcher keeps what is known about sessions' repositories and test runs.
type Watcher struct {
	o    Options
	wake chan struct{}

	// Tests change these.
	sandbox           string
	run               func(*exec.Cmd) error
	gitLimit, ghLimit time.Duration

	mu        sync.Mutex
	sessions  map[string]*session // by session ID
	repos     map[string]*repo    // by top folder
	order     []*repo             // the chosen ones, latest events first
	branches  map[branchKey]*branch
	notGitHub map[string]bool // by top folder, until the program restarts
	woken     bool
	woke      time.Time // GitHub is asked only about what was read since
	changed   bool      // OnChange is due
	calls     []time.Time
	signedOut time.Time // no question before
	missing   time.Time // no look for gh before
	ghState   string
	ghAt      int64
}

// New returns a Watcher. It does nothing until Run.
func New(o Options) *Watcher {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Watcher{
		o: o, wake: make(chan struct{}, 1),
		sandbox: sandboxPath, run: (*exec.Cmd).Run, gitLimit: gitLimit, ghLimit: ghLimit,
		sessions: map[string]*session{}, repos: map[string]*repo{},
		branches: map[branchKey]*branch{}, notGitHub: map[string]bool{},
	}
}

func (w *Watcher) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Wake runs every repository once, soon. It is for the first phone that
// connects and for a changed setting.
func (w *Watcher) Wake() {
	w.mu.Lock()
	w.woken, w.changed = true, true
	w.mu.Unlock()
	w.signal()
}

// Event takes the test run, the edit and the push of a hook event. It never
// blocks.
func (w *Watcher) Event(e agent.Event) {
	if e.SessionID == "" {
		return
	}
	now := time.Now()
	w.mu.Lock()
	s := w.sessions[e.SessionID]
	if s == nil {
		if len(w.sessions) >= maxSessions {
			w.dropOldest()
		}
		s = &session{}
		w.sessions[e.SessionID] = s
	}
	s.last = now
	if s.fresh.IsZero() {
		s.fresh = now
	}
	if e.Pushed {
		s.pushed = now
	}
	if e.Edited && s.test != nil && !s.test.Edited {
		s.test.Edited, w.changed = true, true
	}
	if e.Test != nil {
		s.test = &model.TestView{Name: agent.Visible(e.Test.Name), OK: e.Test.OK, At: model.Ms(now)}
		w.changed = true
	}
	w.mu.Unlock()
	w.signal()
}

func (w *Watcher) dropOldest() {
	var id string
	var oldest time.Time
	for k, s := range w.sessions {
		if id == "" || s.last.Before(oldest) {
			id, oldest = k, s.last
		}
	}
	delete(w.sessions, id)
}

// Fill sets Repo, Test, Note and Missing of the sessions. It reads memory only.
func (w *Watcher) Fill(list []model.Session) {
	set := w.o.Settings()
	unknown := false
	w.mu.Lock()
	for i := range list {
		out := &list[i]
		out.Repo, out.Test, out.Missing = nil, nil, nil
		var missing model.MissingView
		if !set.Show {
			missing.Git = model.MissingOff
		}
		s := w.sessions[out.ID]
		if s == nil || !s.scanned {
			unknown = true
		}
		if s != nil {
			if s.test != nil {
				test := *s.test
				out.Test = &test
			}
			if r := w.shown(s, set); r != nil {
				view := *r.view
				if b := w.pull(r, set); b != nil {
					pr := *b.pr
					view.PR = &pr
				} else {
					missing.Pull = w.noPull(r, set)
				}
				out.Repo = &view
			}
		}
		if out.Repo == nil && set.Show {
			missing.Git = w.noGit(s)
		}
		if missing != (model.MissingView{}) {
			out.Missing = &missing
		}
		out.Note = note(out.Repo, out.Test)
	}
	w.mu.Unlock()
	if unknown {
		w.signal()
	}
}

// noGit is why the status of the folder of s, which may be nil, is not shown
// while the setting is on, or "" if it is. The caller holds w.mu.
func (w *Watcher) noGit(s *session) string {
	if s == nil || !s.scanned {
		return model.MissingWait
	}
	if s.top == "" {
		return model.MissingNone
	}
	switch r := w.repos[s.top]; {
	case r == nil:
		return model.MissingWait
	case !r.chosen:
		return model.MissingMany
	case r.view == nil:
		return model.MissingWait
	}
	return ""
}

// noPull is why r, which is shown, has no pull request to show. The caller holds
// w.mu.
func (w *Watcher) noPull(r *repo, set model.GitSettings) string {
	switch {
	case !set.GitHub:
		return model.MissingOff
	case r.branch == "": // a detached head has none
		return model.MissingNone
	case w.notGitHub[r.top]:
		return model.MissingElsewhere
	case w.ghState == "missing":
		return model.MissingTool
	case w.ghState == "signedout":
		return model.MissingSignedOut
	}
	switch b := w.branches[branchKey{r.top, r.branch}]; {
	case b == nil:
		return model.MissingWait
	case b.failed:
		return model.MissingFailed
	case b.none:
		return model.MissingNone
	}
	return model.MissingWait
}

// shown returns the repository of s if its status is to be shown.
func (w *Watcher) shown(s *session, set model.GitSettings) *repo {
	if r := w.repos[s.top]; set.Show && r != nil && r.chosen && r.view != nil {
		return r
	}
	return nil
}

// pull returns the current branch of r if it has a pull request to show.
func (w *Watcher) pull(r *repo, set model.GitSettings) *branch {
	if b := w.branches[branchKey{r.top, r.branch}]; set.GitHub && r.branch != "" && b != nil && b.pr != nil {
		return b
	}
	return nil
}

// pullOf is pull for a session ID. The caller holds w.mu.
func (w *Watcher) pullOf(id string, set model.GitSettings) *branch {
	if s := w.sessions[id]; s != nil {
		if r := w.shown(s, set); r != nil {
			return w.pull(r, set)
		}
	}
	return nil
}

// note is the problem that a session's tile shows; the first match wins.
func note(r *model.RepoView, t *model.TestView) string {
	var pr model.PRView
	// A merged or closed pull request would keep its mark until the branch changes.
	if r != nil && r.PR != nil && (r.PR.State == "open" || r.PR.State == "draft") {
		pr = *r.PR
	}
	switch {
	case r != nil && r.Conflicts > 0 || pr.Conflicts:
		return "Conflicts"
	case pr.Failed > 0:
		return "Checks failed"
	case t != nil && !t.OK && !t.Edited:
		return "Tests failed"
	}
	return ""
}

// Detail returns the title and the checks of the pull request of a session.
func (w *Watcher) Detail(id string) (model.RepoDetail, bool) {
	set := w.o.Settings()
	w.mu.Lock()
	defer w.mu.Unlock()
	b := w.pullOf(id, set)
	if b == nil {
		return model.RepoDetail{}, false
	}
	return model.RepoDetail{Title: b.title, Checks: slices.Clone(b.checks)}, true
}

// URL returns the address of the pull request of a session, or "".
func (w *Watcher) URL(id string) string {
	set := w.o.Settings()
	w.mu.Lock()
	defer w.mu.Unlock()
	if b := w.pullOf(id, set); b != nil {
		return b.url
	}
	return ""
}

// Status says to the editor whether Git and GitHub can be asked.
func (w *Watcher) Status() model.GitStatus {
	set := w.o.Settings()
	status := model.GitStatus{Git: w.sandboxed() && filepath.IsAbs(w.o.Git()), GitHub: "off"}
	if !set.GitHub {
		return status
	}
	installed := filepath.IsAbs(w.o.GH())
	w.mu.Lock()
	defer w.mu.Unlock()
	status.GitHub, status.At = w.ghState, w.ghAt
	switch {
	case !installed:
		status.GitHub = "missing"
	case status.GitHub == "" || status.GitHub == "missing":
		status.GitHub = "waiting"
	}
	return status
}

type jobs struct {
	wg          sync.WaitGroup
	git         chan gitResult
	gh          chan ghResult
	gitOn, ghOn bool
}

// Run runs Git and gh when they are due, until ctx ends. It runs at most one of
// each at a time.
func (w *Watcher) Run(ctx context.Context) {
	j := &jobs{git: make(chan gitResult, 1), gh: make(chan ghResult, 1)}
	defer j.wg.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-timer.C:
		case r := <-j.git:
			j.gitOn = false
			if ctx.Err() == nil {
				w.gitDone(r)
			}
		case r := <-j.gh:
			j.ghOn = false
			if ctx.Err() == nil {
				w.ghDone(r)
			}
		}
		if next := w.step(ctx, j); next.IsZero() {
			timer.Stop()
		} else {
			timer.Reset(time.Until(next))
		}
		w.mu.Lock()
		changed := w.changed
		w.changed = false
		w.mu.Unlock()
		if changed && w.o.OnChange != nil {
			w.o.OnChange()
		}
	}
}

// step starts what is due and returns when to look again. Zero means only when
// woken: nothing runs without a phone or with the setting off.
func (w *Watcher) step(ctx context.Context, j *jobs) time.Time {
	set := w.o.Settings()
	if !set.Show || !w.o.Active() {
		return time.Time{}
	}
	w.scan(w.o.Sessions())

	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if w.woken {
		w.woken, w.woke = false, now
		for _, r := range w.repos {
			r.soon = now
		}
	}
	next := now.Add(period) // to see folders that have changed

	if !j.gitOn {
		var first *repo
		var at time.Time
		for _, r := range w.order {
			if due := r.due(); first == nil || due.Before(at) {
				first, at = r, due
			}
		}
		switch {
		case first == nil:
		case now.Before(at):
			next = earlier(next, at)
		default:
			first.soon = time.Time{}
			j.gitOn = true
			p := first.place
			j.wg.Go(func() { j.git <- w.status(ctx, p) })
		}
	}

	if set.GitHub && !j.ghOn {
		var first *repo
		var at time.Time
		for _, r := range w.order {
			if r.view == nil || r.view.Failed || r.branch == "" || r.ran.Before(w.woke) || w.notGitHub[r.top] {
				continue
			}
			if due := w.askAt(r); first == nil || due.Before(at) {
				first, at = r, due
			}
		}
		// What holds all branches back doesn't say which one has waited longest.
		at = w.notBefore(at)
		switch {
		case first == nil:
		case now.Before(at):
			next = earlier(next, at)
		default:
			j.ghOn = true
			p, key := first.place, branchKey{first.top, first.branch}
			j.wg.Go(func() { j.gh <- w.ask(ctx, p, key, now) })
		}
	}
	return next
}

// scan finds the repositories of the listed sessions and chooses those to read.
func (w *Watcher) scan(listed []Session) {
	places := make([]place, len(listed))
	for i, l := range listed {
		places[i] = find(l.Cwd, w.o.Home)
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	here := map[string]bool{}
	found := map[string]*repo{}
	var order []*repo
	// Why each had no status until now: a changed reason is news too.
	before := make([]string, len(listed))
	for i, l := range listed {
		before[i] = w.noGit(w.sessions[l.ID])
	}
	for i, l := range listed {
		here[l.ID] = true
		s := w.sessions[l.ID]
		if s == nil {
			s = &session{}
			w.sessions[l.ID] = s
		}
		p := places[i]
		if s.top != p.top && (w.hasView(s.top) || w.hasView(p.top)) {
			w.changed = true
		}
		s.scanned, s.top = true, p.top
		fresh, pushed := s.fresh, s.pushed
		s.fresh, s.pushed = time.Time{}, time.Time{}
		if p.top == "" {
			continue
		}
		r := found[p.top]
		if r == nil {
			if r = w.repos[p.top]; r == nil {
				r = &repo{}
			}
			r.place, r.latest = p, time.Time{}
			found[p.top] = r
			order = append(order, r)
		}
		r.latest = later(r.latest, s.last)
		if !fresh.IsZero() && r.soon.IsZero() {
			r.soon = fresh.Add(eventDelay)
		}
		if !pushed.IsZero() {
			r.push = pushed.Add(pushDelay)
		}
	}
	for id, s := range w.sessions {
		if here[id] {
			continue
		}
		s.scanned = false
		if now.Sub(s.last) > forget {
			delete(w.sessions, id)
		}
	}
	w.repos = found
	slices.SortStableFunc(order, func(a, b *repo) int { return b.latest.Compare(a.latest) })
	for i, r := range order {
		chosen := i < maxRepos
		if r.chosen != chosen && r.view != nil {
			w.changed = true
		}
		r.chosen = chosen
	}
	w.order = order[:min(len(order), maxRepos)]
	for i, l := range listed {
		if w.noGit(w.sessions[l.ID]) != before[i] {
			w.changed = true
		}
	}
}

func (w *Watcher) hasView(top string) bool {
	r := w.repos[top]
	return r != nil && r.view != nil
}

// due is when Git is to run in r.
func (r *repo) due() time.Time {
	var due time.Time
	switch {
	case !r.soon.IsZero():
		due = later(r.soon, r.ran.Add(minGap))
	case !r.ran.IsZero():
		due = r.ran.Add(period)
	}
	return later(due, r.rest)
}

func (w *Watcher) gitDone(res gitResult) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.repos[res.top]
	if r == nil {
		return
	}
	now := time.Now()
	r.ran = now
	old := r.view
	switch {
	case res.none:
		r.view, r.branch = nil, ""
	case res.failed:
		view := model.RepoView{}
		if old != nil {
			view = *old
		}
		view.Failed = true
		r.view, r.rest = &view, now.Add(failRest)
	default:
		res.view.At = model.Ms(now)
		r.view, r.branch, r.rest = &res.view, res.branch, time.Time{}
	}
	// The time alone is news only now and then: without it the phone would take
	// values that stay the same for old ones.
	var a, b model.RepoView
	if old != nil {
		a = *old
	}
	if r.view != nil {
		b = *r.view
	}
	at := b.At
	a.At, b.At = 0, 0
	if (old == nil) != (r.view == nil) || a != b || at-r.told >= reannounce.Milliseconds() {
		w.changed, r.told = true, at
	}
}

// askAt is when the current branch of r is due, as far as it alone goes.
func (w *Watcher) askAt(r *repo) time.Time {
	var due time.Time
	if b := w.branches[branchKey{r.top, r.branch}]; b != nil {
		every := idlePeriod
		if b.pr != nil && b.pr.Running > 0 {
			every = checkPeriod
		}
		due = b.asked.Add(every)
		if !r.push.IsZero() {
			due = earlier(due, r.push)
		}
		due = later(due, b.asked.Add(askGap))
	}
	return due
}

// notBefore applies to due what holds for all branches together.
func (w *Watcher) notBefore(due time.Time) time.Time {
	due = later(later(due, w.signedOut), w.missing)
	if n := len(w.calls); n >= hourly {
		due = later(due, w.calls[n-hourly].Add(time.Hour))
	}
	return due
}

func (w *Watcher) ghDone(res ghResult) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	w.changed = true
	if res.kind == ghMissing {
		w.missing, w.ghState = now.Add(missingRest), "missing"
		return
	}
	w.calls = append(w.calls, res.started)
	w.calls = w.calls[max(0, len(w.calls)-hourly):]
	if r := w.repos[res.key.top]; r != nil && !r.push.After(res.started) {
		r.push = time.Time{}
	}
	b := w.branches[res.key]
	if b == nil {
		if len(w.branches) >= maxBranches {
			w.dropBranch()
		}
		b = &branch{}
		w.branches[res.key] = b
	}
	b.asked = now
	switch res.kind {
	case ghFound:
		res.pr.At = model.Ms(now)
		b.pr, b.title, b.url, b.checks = &res.pr, res.title, res.url, res.checks
		b.none, b.failed = false, false
		w.ghState, w.ghAt = "ok", model.Ms(now)
	case ghNone:
		*b = branch{asked: now, none: true}
		w.ghState, w.ghAt = "ok", model.Ms(now)
	case ghNotGitHub:
		*b = branch{asked: now}
		w.notGitHub[res.key.top] = true
	case ghSignedOut:
		w.signedOut, w.ghState = now.Add(signedRest), "signedout"
	case ghFailed:
		b.failed = true
		w.ghState = "failed"
	}
}

func (w *Watcher) dropBranch() {
	var oldest branchKey
	var at time.Time
	for k, b := range w.branches {
		if cmp.Or(at.IsZero(), b.asked.Before(at)) {
			oldest, at = k, b.asked
		}
	}
	delete(w.branches, oldest)
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
