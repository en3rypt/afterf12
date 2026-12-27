package main

// The script keys of the mock. No command is ever run: what a key shows and
// what the editor's test answers is made up, as -script says.

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/script"
)

// The values of -script.
var scriptStates = []string{"ok", "bad", "old", "failed", "long", "empty", "slow"}

const (
	scriptTap  = time.Second      // how long a tapped run lasts
	scriptSlow = 7 * time.Second  // with -script slow, also the editor's test
	scriptAge  = 3 * time.Hour    // with -script old: old at every interval
	failedAge  = 10 * time.Minute // with -script failed: the last good run
)

// scriptMock is what the mock's script keys show.
type scriptMock struct {
	rev     int                    // of the widgets event
	keys    map[string]*scriptView // by key ID, made when first asked for
	testing bool                   // the editor's test is running
}

// scriptView is one key.
type scriptView struct {
	runs int // taps so far
	view model.WidgetView
}

// scriptTest is the body of POST /admin/script/test.
type scriptTest struct {
	Script  string `json:"script"`
	Project string `json:"project,omitempty"`
}

// scriptTested is its answer, as the program's.
type scriptTested struct {
	View     model.WidgetView   `json:"view"`
	ExitCode *int               `json:"exitCode"`
	Out      model.List[string] `json:"out"`
	Err      model.List[string] `json:"err"`
}

// withScript sets -script.
func withScript(state string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(scriptStates, state) {
			return fmt.Errorf("-script must be ok, bad, old, failed, long, empty or slow, not %q", state)
		}
		m.scriptStart = state
		return nil
	}
}

// resetScript forgets what taps have changed. Without a tap the keys stay as
// they are, so that no widgets are sent without need. The caller holds the lock.
func (m *mock) resetScript() {
	tapped := m.script.keys == nil // the first time
	for _, k := range m.script.keys {
		tapped = tapped || k.runs > 0
	}
	if tapped {
		m.script = scriptMock{rev: m.script.rev + 1, keys: map[string]*scriptView{}, testing: m.script.testing}
	}
}

// printed is what the script of a key "prints" in this state at its nth run.
func printed(state string, n int) macro.Output {
	percent := func(start int) []string {
		p := (start + n) % 101
		return []string{fmt.Sprintf("%d%%", p), "Charging", fmt.Sprintf("@value %d", p), "@state ok"}
	}
	switch state {
	case "bad":
		p := (9 + n) % 101
		return macro.Output{Out: []string{fmt.Sprintf("%d%%", p), "On battery",
			fmt.Sprintf("@value %d", p), "@state bad"}}
	case "long":
		// Six lines of 80 characters, one of them a single word.
		line := func(text string) string {
			return strings.Repeat(text, 80/len(text)+1)[:80]
		}
		return macro.Output{Out: []string{
			line(fmt.Sprintf("Run %d of a long first line ", n)), line("W"), line("the third line of words "),
			line("and a fourth one "), line("a fifth, much like it "), line("and the sixth and last "),
			"@value 100",
		}, Err: []string{line("a warning on the error output ")}}
	case "empty":
		return macro.Output{}
	}
	return macro.Output{Out: percent(42)}
}

// shown is what a key shows after a good run that printed o.
func shown(o macro.Output, at time.Time) model.WidgetView {
	v := model.WidgetView(script.Read(o))
	v.At = model.Ms(at)
	return v
}

// failedRun is a run that ended with code 1.
func failedRun() macro.Output {
	return macro.Output{Code: 1, Out: []string{"Checking the battery"}, Err: []string{"zsh:1: command not found: pmset"}}
}

// scriptKey returns the key with the ID as the mock has it. The caller holds the
// lock.
func (m *mock) scriptKey(id string) *scriptView {
	if k := m.script.keys[id]; k != nil {
		return k
	}
	now := time.Now()
	k := &scriptView{}
	switch m.scriptStart {
	case "empty": // nothing has run yet
	case "old":
		k.view = shown(printed("old", 0), now.Add(-scriptAge))
	case "failed":
		k.view = shown(printed("ok", 0), now.Add(-failedAge))
		k.view.Error = script.Read(failedRun()).Error
	default:
		k.view = shown(printed(m.scriptStart, 0), now)
	}
	m.script.keys[id] = k
	return k
}

// widgets is the widgets event of a phone. Without macros it has no items. The
// caller holds the lock.
func (m *mock) widgets(device string) model.Widgets {
	w := model.Widgets{Rev: m.script.rev, Items: map[string]model.WidgetView{}}
	if !model.Allows(m.mayOf(device), model.MayMacros) {
		return w
	}
	for id, key := range m.keys {
		switch {
		case key.Kind != model.ActWidgetScript:
		case key.Off:
			delete(m.script.keys, id) // turned on, it starts anew
			w.Items[id] = model.WidgetView{}
		default:
			w.Items[id] = m.scriptKey(id).view
		}
	}
	return w
}

// publishWidgets sends the widgets again. The caller holds the lock.
func (m *mock) publishWidgets() {
	m.script.rev++
	m.publish(false, false)
}

// runTime is how long a tapped run lasts.
func (m *mock) runTime() time.Duration {
	if m.scriptStart == "slow" {
		return m.slowRun
	}
	return m.tapRun
}

// tapScript is a tap on a script key: it runs for a while and then shows
// something new. With -script failed every second tap works.
func (m *mock) tapScript(id string) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.scriptKey(id)
	if k.view.Running {
		return ok(model.ActionResponse{Status: "busy"})
	}
	k.view.Running = true
	k.runs++
	m.publishWidgets()
	gen := m.gen
	time.AfterFunc(m.runTime(), func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if gen != m.gen {
			return
		}
		switch {
		case m.scriptStart == "failed" && k.view.Error == "":
			// The last good content stays.
			k.view.Error, k.view.Running = script.Read(failedRun()).Error, false
		default:
			k.view = shown(printed(m.scriptStart, k.runs), time.Now())
		}
		m.publishWidgets()
	})
	return ok(model.ActionResponse{Status: "started"})
}

// testScript is the editor's test. It answers with a prepared output.
func (m *mock) testScript(r *http.Request, req scriptTest) reply {
	if req.Script == "" || len([]rune(req.Script)) > 10000 {
		return fail(model.ErrInvalid, "Enter a script")
	}
	m.mu.Lock()
	if req.Project != "" && !slices.ContainsFunc(m.config.Config.Projects,
		func(p model.Project) bool { return p.ID == req.Project }) {
		m.mu.Unlock()
		return fail(model.ErrNotFound, "This project no longer exists")
	}
	if m.script.testing {
		m.mu.Unlock()
		return fail(model.ErrConflict, "A test is still running")
	}
	m.script.testing = true
	state := m.scriptStart
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.script.testing = false
	}()

	if state == "slow" {
		select {
		case <-time.After(m.slowRun):
		case <-r.Context().Done():
		}
	}
	o, code := printed(state, 0), 0
	if state == "failed" {
		o, code = failedRun(), 1
	}
	view := model.WidgetView(script.Read(o))
	if view.Error == "" {
		view.At = model.Ms(time.Now())
	}
	return ok(scriptTested{View: view, ExitCode: &code, Out: o.Out, Err: o.Err})
}
