package main

// The flags for the pages about sessions and work: -page-of shapes the first
// session as the design's pages draw it, -starts and -start are the prepared
// sessions and how starting one ends, -open what copying a prompt ends in, and
// -step how long a step of a run takes. The values of -run for those pages are
// here too.

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/internal/claudecli"
	"deck/internal/model"
)

// The values of -page-of and -start, and the counts of -starts.
var (
	pageOfStates = []string{"working", "request", "done", "failed", "stopping", "wifi", "refused", "bare", "allowed", "two"}
	startStates  = []string{"ok", "slow", "untrusted", "failed"}
)

// How long -start slow takes: long enough to see, and within the phone's limit.
const slowStartTime = 5 * time.Second

// workFlags is what those flags say. It is set before the mock serves.
type workFlags struct {
	pageOf string
	asks   []model.Approval // of -page-of request and two
	starts int              // of -starts; -1: as the configuration has them
	start  string
	slow   time.Duration // of -start slow; tests shorten it
	noOpen bool          // -open no
	step   time.Duration // of -step; 0: as the mock has it
}

// The prepared sessions of the design's page of new sessions.
var designStarts = model.List[model.StartView]{
	{Key: "k_new_web", Name: "web", Project: "web", Mode: model.ModeTerminal},
	{Key: "k_new_tests", Name: "backend: Write tests", Project: "backend", Mode: model.ModeBackground, Prompt: true},
	{Key: "k_new_review", Name: "web: Review my changes", Project: "web", Mode: model.ModeBackground, Prompt: true},
}

// withPageOf sets -page-of. The requests it needs are those of design/asks.json
// in dir.
func withPageOf(state, dir string) func(*mock) error {
	return func(m *mock) error {
		if state == "" {
			return nil
		}
		if !slices.Contains(pageOfStates, state) {
			return fmt.Errorf("-page-of must be one of %s, not %q", strings.Join(pageOfStates, ", "), state)
		}
		m.work.pageOf = state
		all, _, err := readAsks(dir)
		if err != nil {
			return err
		}
		switch state {
		case "request":
			m.work.asks = []model.Approval{all["tap"]}
		case "two":
			m.work.asks = []model.Approval{all["tap"], all["edit"]}
		}
		return nil
	}
}

// withStarts sets -starts, -start, -open and -step (in milliseconds).
func withStarts(starts int, start, open string, step int) func(*mock) error {
	return func(m *mock) error {
		switch {
		case starts != -1 && starts != 0 && starts != len(designStarts):
			return fmt.Errorf("-starts must be 0 or %d, not %d", len(designStarts), starts)
		case !slices.Contains(startStates, start):
			return fmt.Errorf("-start must be one of %s, not %q", strings.Join(startStates, ", "), start)
		case open != "yes" && open != "no":
			return fmt.Errorf("-open must be yes or no, not %q", open)
		case step < 0:
			return fmt.Errorf("-step must not be negative, not %d", step)
		}
		m.work.starts, m.work.start, m.work.noOpen = starts, start, open == "no"
		m.work.step = time.Duration(step) * time.Millisecond
		return nil
	}
}

// resetPageOf gives the first session the shape of -page-of, with what the page
// of that state shows of it. It runs before the requests get their time. The
// caller holds the lock.
func (m *mock) resetPageOf(now time.Time) {
	state := m.work.pageOf
	if state == "" || len(m.state.Sessions) == 0 {
		return
	}
	ago := func(d time.Duration) int64 { return model.Ms(now.Add(-d)) }
	s := &m.state.Sessions[0]
	*s = model.Session{ID: s.ID, Slot: s.Slot, Source: model.SourceClaude, Kind: "interactive", Status: model.StBusy,
		Name: "Namespace allocation preview component", Project: "backend",
		StartedAt: ago(40 * time.Minute), Since: ago(12 * time.Minute)}
	switch state {
	case "request", "two":
		s.Name, s.Project = "API refactor", "web"
	case "allowed":
		s.Name, s.Project, s.Since = "API refactor", "web", ago(time.Minute)
	case "done":
		s.Source, s.Status = model.SourceCodex, model.StDone
		s.Name, s.Project, s.Since = "api", "web", ago(20*time.Minute)
	case "failed":
		s.Status, s.Name, s.Project, s.Since = model.StFailed, "typescript-66", "infra", ago(6*time.Minute)
	case "bare": // in the background, so that it can be stopped while idle
		s.Status, s.Kind, s.Name, s.Project, s.Since = model.StIdle, "background", "web 2", "scripts", 0
	case "stopping":
		s.Stopping = true
	}
	s.In = s.Project

	known := gitSession{
		repo: &model.RepoView{Branch: "feature/db-migration", Commit: "1a2b3c4", Upstream: true, Ahead: 2, Behind: 1,
			Conflicts: 3, Changed: 5, Untracked: 2, At: ago(4 * time.Minute),
			PR: &model.PRView{Number: 123, State: "open", Review: "approved", Passed: 12, Failed: 1, Running: 2,
				At: ago(githubAge)}},
		test:  &model.TestView{Name: "go test", OK: true, Edited: true, At: ago(4 * time.Minute)},
		title: "Move the sessions table to the new schema",
	}
	switch state {
	case "failed":
		known.test = &model.TestView{Name: "npm test", At: ago(6 * time.Minute)}
	case "request": // GitHub is said to be off for this session alone
		known = gitSession{repo: &model.RepoView{Branch: "api-refactor", Commit: "1a2b3c4", Upstream: true, Changed: 4,
			At: ago(4 * time.Minute)}, pull: model.MissingOff}
	case "bare":
		known = gitSession{}
	}
	if m.gitStart == "none" {
		known.repo = nil
	}
	if m.repos == nil {
		m.repos = map[string]gitSession{}
	}
	m.repos[s.ID] = known

	m.approvals.Items = slices.DeleteFunc(m.approvals.Items, func(a model.Approval) bool { return a.SessionID == s.ID })
	for i, a := range m.work.asks {
		a = clone(a)
		a.ID = model.NewID("a")
		a.SessionID, a.Session, a.Project = s.ID, s.Name, s.Project
		// The page of the state shows 0:38 left.
		life := 38 * time.Second
		if m.ask.wait != 0 {
			life = m.ask.wait
		}
		a.CreatedAt, a.ExpiresAt = model.Ms(now)+int64(i), model.Ms(now.Add(life))
		a.Both = a.Both || m.ask.both
		m.approvals.Items = append(m.approvals.Items, a)
	}
	if state == "allowed" {
		m.ended.allowed = append(m.ended.allowed, model.AllowedRule{Session: s.ID, Label: "npm test"})
	}
}

// preparedStarts puts the prepared sessions of -starts in place of those of the
// layout.
func (m *mock) preparedStarts(layout *model.Layout) {
	if m.work.starts >= 0 {
		layout.Starts = designStarts[:m.work.starts]
	}
}

// startKeys adds the keys of the prepared sessions of -starts, which are on no
// page of the mock's deck, to those that can be pressed. The caller holds the
// lock.
func (m *mock) startKeys() {
	if m.work.starts < 0 {
		return
	}
	for _, s := range m.shown.Starts {
		m.keys[s.Key] = model.KeyView{ID: s.Key, Label: s.Name, Kind: model.ActClaudeNew, Need: model.MaySessions}
	}
}

// startSession ends the press of a key that starts a session as -start says.
func (m *mock) startSession(r *http.Request) reply {
	switch m.work.start {
	case "slow":
		select {
		case <-time.After(m.work.slow):
		case <-r.Context().Done():
		}
	case "untrusted":
		return fail(model.ErrFailed, claudecli.ErrUntrusted.Error())
	case "failed":
		return fail(model.ErrFailed, "Something went wrong")
	}
	return done
}

// The values of -run that give every run the steps and the end of one of the
// design's pages of a macro's output.
var runShapes = []string{"long", "steps", "silent", "passed"}

// Of -run long: the step it stays at, and how long it has run.
const (
	longStep = 15
	longRan  = 4*time.Minute + 12*time.Second
)

// The lines of the design's page of a run that passed.
var passedLines = model.List[string]{"Tests:  47 passed, 47 total", "Time:   3.1 s"}

// sampleSteps are the steps of a run of that shape.
func sampleSteps(shape string) []model.Step {
	switch shape {
	case "long":
		steps := make([]model.Step, 30)
		for i := range steps {
			steps[i] = model.Step{Type: model.StepShell}
			if i%4 == 1 {
				steps[i] = model.Step{Type: model.StepWaitPort, Port: 3000}
			}
		}
		return steps
	case "steps":
		return []model.Step{
			{Type: model.StepAppOpen},
			{Type: model.StepShell, Detach: true},
			{Type: model.StepWaitPort, Port: 3000},
			{Type: model.StepURLOpen},
		}
	}
	return []model.Step{{Type: model.StepShell}}
}

// stepLabel is what the program shows while s runs.
func stepLabel(s model.Step) string {
	if s.Label != "" {
		return s.Label
	}
	switch s.Type {
	case model.StepAppOpen:
		return "Opening app"
	case model.StepPathOpen:
		return "Opening file"
	case model.StepURLOpen:
		return "Opening page"
	case model.StepShell:
		return "Running command"
	case model.StepWaitPort:
		return "Waiting for port " + strconv.Itoa(s.Port)
	case model.StepWaitHTTP:
		return "Waiting for page"
	case model.StepWaitApp:
		return "Waiting for app"
	case model.StepDelay:
		return "Waiting"
	case model.StepClipboard:
		return "Copying"
	case model.StepShortcut:
		return "Running shortcut"
	case model.StepSystem:
		return "System"
	case model.StepClaudeNew:
		return "Starting Claude"
	}
	return ""
}

// outputOf fills in what the phone's page of a run shows: how long it has taken,
// its steps and the last lines it printed. The caller holds the lock.
func (m *mock) outputOf(r model.Run, detail *model.RunDetail) {
	exit := func(code int) { detail.ExitCode = &code }
	began, started := m.runBegan[r.ID]
	if started {
		switch {
		case r.Status == model.RunRunning:
			detail.Ms = m.now().Sub(began).Milliseconds()
		case m.runStart == "passed" && r.Status == model.RunOK:
			detail.Ms, detail.Tail = 3100, passedLines
			exit(0)
		case m.runStart == "silent" && r.Status == model.RunFailed:
			detail.Ms = 200
			exit(1)
		case m.runStart == "steps" && r.Status == model.RunFailed:
			detail.Ms, detail.Tail = 32_000, leftLines
		default:
			detail.Ms = r.EndedAt - model.Ms(began)
		}
	}
	// The tail of any other command that failed.
	if detail.ExitCode == nil && r.Status == model.RunFailed && r.Error == "Exit code 1" {
		exit(1)
		for line := 1; line <= 20; line++ {
			detail.Tail = append(detail.Tail, fmt.Sprintf("line %d", line))
		}
	}
	steps := m.runSteps[r.ID]
	if len(steps) < 2 {
		return
	}
	for i, view := range m.stepsOf(r) {
		detail.Steps = append(detail.Steps, model.StepShown{
			Label: stepLabel(steps[i]), Status: view.Status, Ms: view.Ms, Error: view.Error})
	}
}
