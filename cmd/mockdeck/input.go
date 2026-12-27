package main

// Keys that type and press shortcuts, as -input says. Nothing is ever sent and
// nothing asks for a permission: the mock only answers as the program would.

import (
	"fmt"
	"net/http"
	"slices"

	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/platform/fake"
)

// The values of -input. "off" has the switch off; the others have it on. "no" is
// not allowed by macOS, "asked" was asked for and still is not, "ok" is allowed,
// "adhoc" is allowed until the next build, and "terminal" is a program that was
// not started as an app.
var inputStates = []string{"off", "no", "asked", "ok", "adhoc", "terminal"}

// withInput sets -input.
func withInput(state string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(inputStates, state) {
			return fmt.Errorf("-input must be off, no, asked, ok, adhoc or terminal, not %q", state)
		}
		m.inputStart = state
		return nil
	}
}

// resetInput puts the mock into the state of -input. The caller holds the lock.
func (m *mock) resetInput() {
	m.config.Config.Settings.Input.On = m.inputStart != "off"
	m.inputAsked = m.inputStart == "asked"
}

// inputStatus is what GET /admin/input answers. The switch is the one of the
// configuration, so that the editor can turn it. The caller holds the lock.
func (m *mock) inputStatus() model.InputStatus {
	return model.InputStatus{
		On:      m.config.Config.Settings.Input.On,
		Allowed: m.inputStart == "ok" || m.inputStart == "adhoc",
		Asked:   m.inputAsked,
		Pane:    "Accessibility",
		Stable:  m.inputStart != "adhoc",
		App:     m.inputStart != "terminal",
	}
}

func (m *mock) getInput(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	status := m.inputStatus()
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, status)
}

// askInput is POST /admin/input/ask. The mock shows no dialog.
func (m *mock) askInput(http.ResponseWriter, *http.Request) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.config.Config.Settings.Input.On {
		return fail(model.ErrConflict, "Turn this on first")
	}
	m.inputAsked = true
	return ok(m.inputStatus())
}

// sends answers a press that would send keys: without the switch or the
// permission, or while another app than app is in front, it is refused. An app of
// "" or "*" is any. The caller holds the lock.
func (m *mock) sends(app string) reply {
	switch status := m.inputStatus(); {
	case !status.On || !status.Allowed:
		return fail(model.ErrFailed, platform.ErrInputNotAllowed.Error())
	case app != "" && app != model.AnyApp && app != m.state.Front:
		return fail(model.ErrFailed, platform.OnlyIn(appName(app)).Error())
	}
	return done
}

// appName is the name of one of the mock's apps, else the ID.
func appName(id string) string {
	apps, _ := fake.New().InstalledApps() // a new fake never fails
	for _, a := range apps {
		if a.ID == id {
			return a.Name
		}
	}
	return id
}

// actionOf is the action of the stored key with the ID. The caller holds the
// lock.
func (m *mock) actionOf(keyID string) model.Action {
	for _, profile := range m.config.Config.Profiles {
		for _, page := range profile.Pages {
			for _, key := range page.Keys {
				if key.ID == keyID {
					return key.Action
				}
			}
		}
	}
	return model.Action{}
}
