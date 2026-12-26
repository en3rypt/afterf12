// Package macro runs macros: lists of steps started by one key press.
package macro

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"deck/internal/model"
	"deck/internal/platform"
)

// Errors returned by Start.
var (
	ErrBusy    = errors.New("already running")
	ErrTooMany = errors.New("Too many macros running")
)

var errStopped = errors.New("macros are stopped")

const (
	maxRunning = 4
	keepFor    = 10 * time.Minute // how long a finished run stays
	stopLimit  = 4 * time.Second
)

// ClaudeRunner starts Claude sessions for claude.new steps.
type ClaudeRunner interface {
	NewSession(ctx context.Context, mode, cwd, prompt string) error
}

// Env is what the engine works with.
type Env struct {
	Platform platform.Platform
	Path     string // PATH of the commands
	Home     string
	LogDir   string // output of detached commands
	Claude   ClaudeRunner
	Log      *slog.Logger
}

// Engine runs macros. It is safe for concurrent use.
type Engine struct {
	env      Env
	onChange func([]model.Run)

	mu      sync.Mutex
	runs    map[string]*run // by macro ID: the running or the last finished run
	queue   [][]model.Run   // lists still to be given to onChange
	sending bool
	stopped bool
	wg      sync.WaitGroup // runs and the sender of lists
}

type run struct {
	view     model.Run
	ctx      context.Context
	cancel   context.CancelFunc
	out      *ring
	exitCode *int
	failed   []int // steps that failed while the run went on
	prune    *time.Timer

	// Fixed when the run starts.
	steps    []model.Step
	projects []model.Project
	project  *model.Project // the macro's project, nil if it has none
}

// New returns an engine. onChange may be nil. It gets the full list of runs
// after every change, one call at a time.
func New(env Env, onChange func([]model.Run)) *Engine {
	if env.Log == nil {
		env.Log = slog.New(slog.DiscardHandler)
	}
	return &Engine{env: env, onChange: onChange, runs: map[string]*run{}}
}

// Start begins a run of m and returns its ID.
func (e *Engine) Start(m model.Macro, projects []model.Project) (string, error) {
	r := &run{
		out:      &ring{},
		steps:    cloneSteps(m.Steps),
		projects: slices.Clone(projects),
	}
	if m.Project != "" {
		r.project = r.findProject(m.Project)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopped {
		return "", errStopped
	}
	old := e.runs[m.ID]
	if old != nil && old.view.Status == model.RunRunning {
		return "", ErrBusy
	}
	running := 0
	for _, other := range e.runs {
		if other.view.Status == model.RunRunning {
			running++
		}
	}
	if running >= maxRunning {
		return "", ErrTooMany
	}
	if old != nil && old.prune != nil {
		old.prune.Stop()
	}
	r.view = model.Run{ID: model.NewID("r"), MacroID: m.ID, Status: model.RunRunning, Steps: len(r.steps)}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	e.runs[m.ID] = r
	// Running without the project would act on the wrong folder.
	if m.Project != "" && r.project == nil {
		e.finishLocked(r, model.RunFailed, msgNoProject)
		return r.view.ID, nil
	}
	if len(r.steps) == 0 {
		e.finishLocked(r, model.RunOK, "")
		return r.view.ID, nil
	}
	e.changedLocked()
	e.wg.Add(1)
	go e.execute(r)
	return r.view.ID, nil
}

// Cancel cancels a running run. It reports whether there was one.
func (e *Engine) Cancel(runID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.findLocked(runID)
	return r != nil && cancelLocked(r)
}

// CancelMacro cancels the running run of a macro. It reports whether there was
// one.
func (e *Engine) CancelMacro(macroID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.runs[macroID]
	return r != nil && cancelLocked(r)
}

func cancelLocked(r *run) bool {
	if r.view.Status != model.RunRunning {
		return false
	}
	r.cancel()
	return true
}

// Runs returns the running and the recently finished runs, sorted by macro ID.
func (e *Engine) Runs() []model.Run {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.listLocked()
}

// Tail returns the state and the last output lines of a run.
func (e *Engine) Tail(runID string) (model.RunDetail, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.findLocked(runID)
	if r == nil {
		return model.RunDetail{}, false
	}
	d := model.RunDetail{
		ID: r.view.ID, Status: r.view.Status, Error: r.view.Error,
		Tail: r.out.last(tailLines), Failed: slices.Clone(r.failed),
	}
	if r.exitCode != nil {
		code := *r.exitCode
		d.ExitCode = &code
	}
	return d, true
}

// Stop cancels every run and waits at most 4 s for them to end. Start fails
// afterwards. Detached commands keep running.
func (e *Engine) Stop() {
	e.mu.Lock()
	e.stopped = true
	for _, r := range e.runs {
		r.cancel()
		if r.prune != nil {
			r.prune.Stop()
		}
	}
	e.mu.Unlock()

	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(stopLimit):
	}
}

// execute runs the steps of r one after the other.
func (e *Engine) execute(r *run) {
	defer e.wg.Done()
	for i, step := range r.steps {
		n := i + 1
		e.mu.Lock()
		if r.ctx.Err() != nil {
			e.mu.Unlock()
			break
		}
		r.view.Step, r.view.Label = n, label(step)
		e.changedLocked()
		e.mu.Unlock()

		f := e.step(r, n, step)
		if f == nil {
			continue
		}
		if r.ctx.Err() != nil {
			break
		}
		goOn := step.OnError == model.OnErrorContinue
		if goOn {
			e.mu.Lock()
			r.failed = append(r.failed, n)
			e.mu.Unlock()
			r.out.add(fmt.Sprintf("Step %d failed: %s", n, f.short))
		}
		if f.detail != nil {
			r.out.add(f.detail.Error())
		}
		if goOn {
			e.env.Log.Warn("macro step failed, going on",
				"macro", r.view.MacroID, "step", n, "type", step.Type, "error", f.short)
			continue
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		e.finishLocked(r, model.RunFailed, f.short)
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.finishLocked(r, model.RunOK, "")
}

// finishLocked ends r. A cancelled run ends as cancelled, whatever the caller
// found.
func (e *Engine) finishLocked(r *run, status, short string) {
	if r.ctx.Err() != nil {
		status, short = model.RunCancelled, msgCancelled
	}
	r.cancel()
	r.view.Status, r.view.Error, r.view.EndedAt = status, short, model.Ms(time.Now())
	if !e.stopped {
		r.prune = time.AfterFunc(keepFor, func() { e.drop(r) })
	}
	e.changedLocked()
}

// drop removes a finished run.
func (e *Engine) drop(r *run) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopped || e.runs[r.view.MacroID] != r {
		return
	}
	delete(e.runs, r.view.MacroID)
	e.changedLocked()
}

func (e *Engine) setExitCode(r *run, code int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r.exitCode = &code
}

func (e *Engine) findLocked(runID string) *run {
	for _, r := range e.runs {
		if r.view.ID == runID {
			return r
		}
	}
	return nil
}

func (e *Engine) listLocked() []model.Run {
	list := make([]model.Run, 0, len(e.runs))
	for _, r := range e.runs {
		list = append(list, r.view)
	}
	slices.SortFunc(list, func(a, b model.Run) int { return cmp.Compare(a.MacroID, b.MacroID) })
	return list
}

// changedLocked queues the list for onChange, which is called from a goroutine
// that holds no lock and ends when the queue is empty.
func (e *Engine) changedLocked() {
	if e.onChange == nil {
		return
	}
	e.queue = append(e.queue, e.listLocked())
	if !e.sending {
		e.sending = true
		e.wg.Add(1)
		go e.send()
	}
}

func (e *Engine) send() {
	defer e.wg.Done()
	for {
		e.mu.Lock()
		if len(e.queue) == 0 {
			e.sending = false
			e.mu.Unlock()
			return
		}
		list := e.queue[0]
		e.queue = e.queue[1:]
		e.mu.Unlock()
		e.onChange(list)
	}
}

func (r *run) findProject(id string) *model.Project {
	for _, p := range r.projects {
		if p.ID == id {
			return &p
		}
	}
	return nil
}

// cloneSteps copies the steps, so that the caller may change the macro.
func cloneSteps(steps []model.Step) []model.Step {
	out := slices.Clone(steps)
	for i := range out {
		if v := out[i].Value; v != nil {
			value := *v
			out[i].Value = &value
		}
	}
	return out
}
