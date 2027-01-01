package httpd

// The connection with the program's own certificate: what the program does for
// it, the editor's routes, and the Host check of the port that serves with the
// certificate.

import (
	"net/http"
	"net/netip"
	"slices"
	"time"

	"deck/internal/model"
)

// Own is the own certificate mode: the phone port stays closed, and phones
// connect over TLS to a port that serves with a certificate this computer made.
type Own interface {
	Current() string                     // not "" while the mode is on, also when unusable; differs per certificate
	Covers(host string) bool             // host, without a port, is the name or an address of the certificate in use or being set up
	Known() bool                         // on or being set up, or a certificate is to be removed from the phones
	View() model.OwnView                 // Setup.QR is empty
	Do(do string) (model.OwnView, error) // an error means that the action does not fit the state
	// Setup is what the setup page serves. ok is false unless the page is open,
	// by the wall clock. id names this opening of it, and left is how long it
	// stays open.
	Setup() (tag string, authority []byte, id string, tlsPort int, left time.Duration, ok bool)
	// Ends is when the certificate in use ends, or the zero time while none is.
	Ends() time.Time
	Seen(id string)           // a device that trusts the certificate has asked, naming this opening
	Opened(id, system string) // the setup page was opened, in this window, by "android" or "iphone"
}

// The states of an own certificate that is on and cannot be used.
const (
	stateMoved  = "moved"
	stateEnded  = "ended"
	stateBroken = "broken"
)

const (
	msgOwnMoved  = "The certificate was made for another network"
	msgOwnEnded  = "The certificate has ended"
	msgOwnBroken = "The certificate can't be used"
)

// ownCurrent names the certificate in use while the mode is on, else "".
func (d Deps) ownCurrent() string {
	if d.Own == nil {
		return ""
	}
	return d.Own.Current()
}

// certEndsSoon is how long before its certificate ends a phone is told.
const certEndsSoon = 30 * 24 * time.Hour

// endsSoon is when the certificate of r's connection ends, in ms, or 0: only
// over that certificate, with the private connection off, and in its last days.
func (d Deps) endsSoon(r *http.Request) int64 {
	if r.TLS == nil || d.privateHost() != "" || d.ownCurrent() == "" {
		return 0
	}
	ends := d.Own.Ends()
	if left := time.Until(ends); left <= 0 || left > certEndsSoon {
		return 0
	}
	return model.Ms(ends)
}

// certified reports whether the Host of r, with the port the request came in on,
// is the certificate's name, or an address that is in the certificate and is
// this computer's.
func (h hosts) certified(r *http.Request) bool {
	host, ok := hostName(r)
	if !ok || h.d.Own == nil || !h.d.Own.Covers(host) {
		return false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return true // the certificate's name
	}
	// As in allowed, the address the connection arrived on counts even if the
	// list has not caught up yet.
	local, _ := localAddr(r)
	return ip == local.Addr().Unmap() || slices.Contains(h.addrs.get(), ip)
}

// noOwnCode says why no code can be shown for a certificate that is on, or "".
func (a *admin) noOwnCode() string {
	// While the private connection is on it wins, whatever the certificate's
	// state is.
	if a.d.privateHost() != "" || a.d.ownCurrent() == "" {
		return ""
	}
	switch a.d.Own.View().State {
	case stateMoved:
		return msgOwnMoved
	case stateEnded:
		return msgOwnEnded
	case stateBroken:
		return msgOwnBroken
	}
	return ""
}

// ownActions are the actions of model.OwnRequest.
var ownActions = []string{"prepare", "open", "done", "switch", "cancel", "off", "dismiss"}

// drawn is view with the code of its setup page. The last code is kept, as the
// page asks every second. The address is never logged.
func (a *admin) drawn(view model.OwnView) model.OwnView {
	if view.Setup == nil {
		return view
	}
	setup := *view.Setup // the caller's stays as it was
	view.Setup = &setup

	a.mu.Lock()
	defer a.mu.Unlock()
	if setup.URL != a.setupURL {
		matrix, err := a.d.Platform.QRMatrix(setup.URL)
		if err != nil {
			// The error is not logged, because it could repeat the address.
			a.log.Error("setup code not drawn")
			if view.Message == "" {
				view.Message = msgNotDrawn
			}
			return view
		}
		a.setupURL, a.setupCode = setup.URL, qrSVG(matrix)
	}
	setup.QR = a.setupCode
	return view
}

func (a *admin) getOwn(w http.ResponseWriter, _ *http.Request) {
	if a.d.Own == nil {
		writeError(w, model.ErrNotFound, msgNotFound)
		return
	}
	writeJSON(w, http.StatusOK, a.drawn(a.d.Own.View()))
}

func (a *admin) setOwn(w http.ResponseWriter, r *http.Request) {
	if a.d.Own == nil {
		writeError(w, model.ErrNotFound, msgNotFound)
		return
	}
	var req model.OwnRequest
	if !a.read(w, r, &req) {
		return
	}
	if !slices.Contains(ownActions, req.Do) {
		writeError(w, model.ErrInvalid, msgBadRequest)
		return
	}
	view, err := a.d.Own.Do(req.Do)
	if err != nil {
		// Not logged: what failed is in the view's message instead.
		writeError(w, model.ErrConflict, msgChanged)
		return
	}
	// A code typed from now on could go to a false setup page.
	if a.settingUp() {
		a.d.Pairing.EndTyped()
	}
	writeJSON(w, http.StatusOK, a.drawn(view))
}
