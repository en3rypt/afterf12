package main

import (
	"net/http"
	"strings"
	"time"

	"deck/internal/model"
	"deck/internal/platform/fake"
)

// The own-certificate connection of the mock. It makes no certificate, runs no
// command and writes no file: every value below is made up.
const (
	ownHost     = "macbook.local"
	ownNetwork  = "192.168.1"
	ownTag      = "TEST"
	ownAddress  = "https://192.168.1.20:47803"
	ownSetupURL = "http://192.168.1.20:47804/"
	ownValidity = 800 * 24 * time.Hour
	ownWindow   = 15 * time.Minute // how long the setup page stays open
)

// ownFingerprint is 32 pairs that are plainly no fingerprint of anything.
var ownFingerprint = strings.TrimSuffix(strings.Repeat("AB:CD:", 16), ":")

// The values of -own. "seen" and "closed" are a setup that a phone has seen and
// one whose time is over.
var ownStates = []string{"off", "setup", "seen", "closed", "on", "moved", "ended", "broken"}

// Why "Show code" fails while the certificate can't be used.
var ownNoCode = map[string]string{
	"moved":  "The certificate was made for another network",
	"ended":  "The certificate has ended",
	"broken": "The certificate can't be used",
}

// ownMock is the state of that connection.
type ownMock struct {
	state  string    // off | setup | on | moved | ended | broken
	tag    string    // of the certificate, also of the one to remove
	ends   time.Time // when the certificate ends
	until  time.Time // when the setup page closes; zero if it was not opened
	seenAt time.Time // when the pretend phone accepts it; zero for never
	remove bool
}

// resetOwn returns to the state of -own. The caller holds the lock or is the
// only user of m.
func (m *mock) resetOwn() {
	now := time.Now()
	m.own = ownMock{state: m.ownStart, tag: ownTag, ends: now.Add(ownValidity)}
	switch m.ownStart {
	case "off":
		m.own.tag, m.own.ends = "", time.Time{}
	case "setup": // stays waiting, so that the view can be looked at
		m.own.until = now.Add(ownWindow)
	case "seen":
		m.own.state, m.own.until, m.own.seenAt = "setup", now.Add(ownWindow), now
	case "closed":
		m.own.state = "setup"
	case "ended":
		m.own.ends = now.Add(-24 * time.Hour)
	case "broken": // nothing can be read from the file
		m.own.tag, m.own.ends = "", time.Time{}
	}
}

// openSetup opens the setup page. A phone is seen a moment later.
func (m *mock) openSetup() {
	now := time.Now()
	m.own.until, m.own.seenAt = now.Add(ownWindow), now.Add(m.seenAfter)
}

func (m *mock) setupOpen() bool { return time.Now().Before(m.own.until) }

func (m *mock) setupSeen() bool {
	return !m.own.seenAt.IsZero() && !time.Now().Before(m.own.seenAt)
}

// ownKnown is what the system info says. The caller holds the lock.
func (m *mock) ownKnown() bool { return m.own.state != "off" || m.own.remove }

// ownView describes the connection. The caller holds the lock.
func (m *mock) ownView() model.OwnView {
	view := model.OwnView{State: m.own.state, Remove: m.own.remove}
	switch m.own.state {
	case "off":
		view.Host, view.Network = ownHost, ownNetwork
		if m.own.remove {
			view.Tag = m.own.tag
		}
		return view
	case "broken":
		return view
	}
	view.Host, view.Network, view.Tag = ownHost, ownNetwork, m.own.tag
	view.Fingerprint, view.Ends = ownFingerprint, model.Ms(m.own.ends)
	if m.own.state == "on" {
		view.Address = ownAddress
	}
	if (m.own.state == "setup" || m.own.state == "on") && m.setupOpen() {
		view.Setup = &model.OwnSetup{URL: ownSetupURL, EndsAt: model.Ms(m.own.until), Seen: m.setupSeen()}
		if matrix, err := fake.New().QRMatrix(ownSetupURL); err == nil {
			view.Setup.QR = qrSVG(matrix)
		}
	}
	return view
}

// doOwn carries out one action and reports whether it fits the state. The
// caller holds the lock.
func (m *mock) doOwn(do string) bool {
	state := m.own.state
	switch {
	case do == "prepare" && state == "off":
		m.own = ownMock{state: "setup", tag: ownTag, ends: time.Now().Add(ownValidity)}
		m.openSetup()
	case do == "open" && (state == "setup" || state == "on"):
		m.openSetup()
	case do == "done" && state == "on":
		m.own.until = time.Time{}
	case do == "switch" && state == "setup" && m.setupOpen() && m.setupSeen():
		m.own.state, m.own.until, m.devices = "on", time.Time{}, nil
	case do == "cancel" && state == "setup":
		m.own.state, m.own.until, m.own.remove = "off", time.Time{}, true
	case do == "off" && state != "off" && state != "setup":
		m.own.state, m.own.until, m.own.remove = "off", time.Time{}, true
		m.devices = nil
	case do == "dismiss":
		m.own.remove = false
	default:
		return false
	}
	return true
}

func (m *mock) getOwn(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	view := m.ownView()
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, view)
}

func (m *mock) postOwn(_ *http.Request, req model.OwnRequest) reply {
	switch req.Do {
	case "prepare", "open", "done", "switch", "cancel", "off", "dismiss":
	default:
		return fail(model.ErrInvalid, "Unknown action")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.doOwn(req.Do) {
		return fail(model.ErrConflict, "Changed in another window")
	}
	return ok(m.ownView())
}
