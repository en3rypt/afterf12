package httpd

// The usage limits of the agents, spec 55.3: the input of Claude's status line,
// and the editor's routes that put our command around the user's own. Only the
// user's own settings file is changed, and only after a click.

import (
	"io"
	"net/http"

	"deck/internal/claudecli"
	"deck/internal/model"
)

// Usage is what the servers need of the limits of the agents, *usage.Table.
type Usage interface {
	Claude(body []byte) // one input of Claude's status line
	Windows() []model.UsageWindow
	Clear(agent string) // for turning its limits off
}

const (
	usageEvent   = "usage" // the address of the status line, after hookPrefix
	maxUsageBody = 1 << 20

	usagePlan = "usage" // the source of a plan for the status line
	userScope = "user"  // of SettingsPath: a project's own status line is not touched
)

// usageInput takes one input of Claude's status line. The command around the
// user's own status line waits for nothing and shows nothing, so the answer is
// always 200 without a body.
func (a *admin) usageInput(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUsageBody))
	if err == nil && a.d.Usage != nil {
		a.d.Usage.Claude(body)
	}
}

func (a *admin) usageStatus(w http.ResponseWriter, r *http.Request) {
	path, ok := a.settingsPath(w, userScope, "")
	if !ok {
		return
	}
	state, line, err := claudecli.WrapState(path, a.d.Store.HookHeaderPath(), adminPort(r))
	if err != nil {
		a.answer(w, nil, err)
		return
	}
	status := model.UsageStatus{Wrap: state, Line: line, Policy: a.policy(r.Context(), path)}
	if a.d.Usage != nil {
		for _, window := range a.d.Usage.Windows() {
			if window.Agent == model.SourceClaude {
				status.Windows = append(status.Windows, window)
			}
		}
	}
	writeJSON(w, http.StatusOK, status)
}

// usagePlan shows what wrapping the status line would write, and keeps it, so
// that install writes exactly that.
func (a *admin) usagePlan(w http.ResponseWriter, r *http.Request) {
	path, ok := a.settingsPath(w, userScope, "")
	if !ok {
		return
	}
	p, before, after, err := claudecli.PlanWrap(path, a.d.Store.HookHeaderPath(), adminPort(r))
	if err != nil {
		a.answer(w, nil, err)
		return
	}
	id := a.remember(usagePlan, p)
	writeJSON(w, http.StatusOK, model.UsagePlan{ID: id, Path: p.Path, Before: before, After: after})
}

func (a *admin) usageInstall(w http.ResponseWriter, r *http.Request) {
	var req model.InstallRequest
	if !a.read(w, r, &req) {
		return
	}
	// Asked again, as for Codex: in developer mode a link may lead elsewhere by
	// now.
	if _, ok := a.settingsPath(w, userScope, ""); !ok {
		return
	}
	p, ok := a.planned(w, usagePlan, req.PlanID)
	if !ok {
		return
	}
	backup, err := claudecli.Install(p)
	a.answer(w, model.InstallResponse{Backup: backup}, err)
}

func (a *admin) usageUninstall(w http.ResponseWriter, r *http.Request) {
	path, ok := a.settingsPath(w, userScope, "")
	if !ok {
		return
	}
	removed, err := claudecli.Unwrap(path, a.d.Store.HookHeaderPath(), adminPort(r))
	// Turned off: no number will be read again, so none stays. What was refused
	// or failed changes nothing.
	if err == nil && a.d.Usage != nil {
		a.d.Usage.Clear(model.SourceClaude)
	}
	answer := model.UninstallResponse{}
	if removed {
		answer.Removed = 1
	}
	a.answer(w, answer, err)
}
