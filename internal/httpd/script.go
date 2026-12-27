package httpd

// The editor's test of a script key, spec 68.3: one run, as a tap would start
// it. Neither the command nor what it prints is logged.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"deck/internal/agent"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/script"
)

const (
	maxScript = 10000 // characters, as in a stored key
	maxTested = 200   // lines of each output that the editor is shown
)

// scriptTest is the body of POST /admin/script/test.
type scriptTest struct {
	Script  string `json:"script"`
	Project string `json:"project,omitempty"` // its ID; "" is the home folder
}

// scriptTested is the answer: what the key would show, how the script ended and
// what it printed.
type scriptTested struct {
	View     model.WidgetView   `json:"view"`
	ExitCode *int               `json:"exitCode"` // null if it didn't start or a signal ended it
	Out      model.List[string] `json:"out"`
	Err      model.List[string] `json:"err"`
}

// scriptTest runs a script of the editor's, also without a phone.
func (a *admin) scriptTest(w http.ResponseWriter, r *http.Request) {
	var req scriptTest
	if !a.read(w, r, &req) {
		return
	}
	if req.Script == "" || utf8.RuneCountInString(req.Script) > maxScript {
		writeError(w, model.ErrInvalid, "Enter a script")
		return
	}
	s := macro.Script{Text: req.Script, Pressed: true}
	if req.Project != "" {
		config, _ := a.d.Store.Config()
		i := slices.IndexFunc(config.Projects, func(p model.Project) bool { return p.ID == req.Project })
		if i < 0 {
			writeError(w, model.ErrNotFound, "This project no longer exists")
			return
		}
		s.Project = &config.Projects[i]
	}
	if !a.testing.CompareAndSwap(false, true) {
		writeError(w, model.ErrConflict, "A test is still running")
		return
	}
	answer, err := a.tested(r.Context(), s)
	a.answer(w, answer, err)
}

// tested runs s and says what came of it. It frees the place of the one test
// before the editor is answered.
func (a *admin) tested(ctx context.Context, s macro.Script) (scriptTested, error) {
	defer a.testing.Store(false)
	run := a.d.RunScript
	if run == nil {
		run = a.d.Macros.RunScript
	}
	o, err := run(ctx, s)
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		// The editor has gone or the program is ending.
		return scriptTested{}, &apiError{model.ErrFailed, msgSomething}
	case err != nil:
		// It didn't start. The key would show the reason.
		return scriptTested{View: model.WidgetView{Error: err.Error()}}, nil
	}
	view := model.WidgetView(script.Read(o))
	if view.Error == "" {
		view.At = model.Ms(time.Now())
	}
	answer := scriptTested{View: view, Out: visible(o.Out), Err: visible(o.Err)}
	if o.Code >= 0 {
		answer.ExitCode = &o.Code
	}
	return answer, nil
}

// visible is the start of an output with its hidden characters written out.
func visible(lines []string) model.List[string] {
	var out model.List[string]
	for _, line := range lines[:min(len(lines), maxTested)] {
		out = append(out, agent.Visible(line))
	}
	return out
}
