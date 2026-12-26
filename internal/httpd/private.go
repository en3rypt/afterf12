package httpd

import (
	"context"
	"net/http"
	"net/netip"
	"strings"

	"deck/internal/model"
)

// Private is the private connection: the phone port takes connections from this
// computer only, and the user's own Tailscale passes phones on to it.
type Private interface {
	Host() string // "name:47802" while on, else ""
	Known() bool  // on, being changed, or a rule may be left
	View(ctx context.Context) model.PrivateView
	Set(on bool) model.PrivateView // starts the change and returns state "working"
}

const (
	stateOn      = "on"      // the state of a private connection that works
	stateWorking = "working" // the state while it is being changed
	msgNoPrivate = "The private connection isn't available"
	msgChanging  = "The connection is being changed. Try again in a moment."
	funnelHeader = "Tailscale-Funnel-Request"
)

// privateHost is the private name with its port while the private connection is
// on, else "".
func (d Deps) privateHost() string {
	if d.Private == nil {
		return ""
	}
	return d.Private.Host()
}

// underName reports whether r asks for the private name. A name that is not
// known, which leaves only the port, matches nothing.
func underName(r *http.Request, private string) bool {
	return private != "" && !strings.HasPrefix(private, ":") && strings.EqualFold(r.Host, private)
}

// hasHeader reports whether r has a header whose name starts with prefix.
func hasHeader(r *http.Request, prefix string) bool {
	for name := range r.Header {
		if len(name) >= len(prefix) && strings.EqualFold(name[:len(prefix)], prefix) {
			return true
		}
	}
	return false
}

// proxied reports whether r says that a proxy passed it on.
func proxied(r *http.Request) bool {
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
		if len(r.Header.Values(name)) > 0 {
			return true
		}
	}
	return hasHeader(r, "Tailscale-")
}

// loopbackEnds reports whether both ends of the connection are on this computer.
func loopbackEnds(r *http.Request) bool {
	local, ok := localAddr(r)
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	return ok && err == nil && local.Addr().Unmap().IsLoopback() && remote.Addr().Unmap().IsLoopback()
}

// forwardedFor is the last valid address in X-Forwarded-For.
func forwardedFor(r *http.Request) (string, bool) {
	list := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(list) - 1; i >= 0; i-- {
		if addr, err := netip.ParseAddr(strings.TrimSpace(list[i])); err == nil {
			return addr.Unmap().WithZone("").String(), true
		}
	}
	return "", false
}

func (a *admin) getPrivate(w http.ResponseWriter, r *http.Request) {
	if a.d.Private == nil {
		writeError(w, model.ErrNotFound, msgNotFound)
		return
	}
	writeJSON(w, http.StatusOK, a.d.Private.View(r.Context()))
}

func (a *admin) setPrivate(w http.ResponseWriter, r *http.Request) {
	if a.d.Private == nil {
		writeError(w, model.ErrNotFound, msgNotFound)
		return
	}
	var req model.PrivateRequest
	if !a.read(w, r, &req) {
		return
	}
	// The change runs on after this answer; the page asks until it is done.
	writeJSON(w, http.StatusOK, a.d.Private.Set(req.On))
}
