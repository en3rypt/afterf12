package httpd

// Keys that type and press shortcuts: what the editor is told about them, and
// the one request that has macOS ask for its permission (spec 75, rule 100).

import (
	"net/http"

	"deck/internal/model"
)

const msgInputOff = "Turn this on first"

// inputStatus says whether keys can type and press shortcuts. It asks nobody.
func (a *admin) inputStatus() model.InputStatus {
	config, _ := a.d.Store.Config()
	info := a.d.Platform.InputInfo()
	return model.InputStatus{
		On:      config.Settings.Input.On,
		Allowed: a.d.Platform.CanInput(),
		Asked:   a.inputAsked.Load(),
		Pane:    info.Pane,
		Stable:  info.Stable,
		App:     info.App,
	}
}

func (a *admin) getInput(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.inputStatus())
}

// askInput is the button in the editor, and the only place that asks for the
// permission.
func (a *admin) askInput(w http.ResponseWriter, _ *http.Request) {
	if config, _ := a.d.Store.Config(); !config.Settings.Input.On {
		writeError(w, model.ErrConflict, msgInputOff)
		return
	}
	a.d.Platform.AskInput()
	a.inputAsked.Store(true)
	writeJSON(w, http.StatusOK, a.inputStatus())
}
