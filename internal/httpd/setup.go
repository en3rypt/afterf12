package httpd

// The setup port: plain HTTP, open only while a phone is being set up. It serves
// the setup page and the certificate to install, and nothing else.

import (
	"bytes"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"deck/internal/brand"
	"deck/internal/model"
)

const (
	aboutPath = "/about"
	certType  = "application/x-x509-ca-cert"
)

// CertFile is the name of the file of the certificate with the tag.
func CertFile(tag string) string { return brand.ID + "-" + tag + ".crt" }

// phoneSystem is the system that the setup page says its phone has: "android" or
// "iphone", named once in a GET. Anything else is none. It is never logged.
func phoneSystem(r *http.Request) (string, bool) {
	named := r.URL.Query()["system"]
	if r.Method != http.MethodGet || len(named) != 1 || named[0] != "android" && named[0] != "iphone" {
		return "", false
	}
	return named[0], true
}

type setupPage struct {
	d     Deps
	hosts hosts
	files static
}

// NewSetup returns the handler of the setup port.
func NewSetup(d Deps) http.Handler {
	return &setupPage{
		d:     d,
		hosts: hosts{d: d, addrs: newAddrCache()},
		// Of what the deck loads later, the page takes the frame's two files.
		files: loadStatic(d.Static, "setup", logger(d), "shared", "setup", "extra/frame.js", "extra/frame.css"),
	}
}

// ServeHTTP checks what the plain phone port checks: the addresses of the
// connection, the Host and the Origin. Then it answers only while the page is
// open. Nothing here logs.
func (s *setupPage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var (
		tag, id   string
		authority []byte
		tlsPort   int
		left      time.Duration
		open      bool
	)
	if s.d.Own != nil {
		tag, authority, id, tlsPort, left, open = s.d.Own.Setup()
	}
	// The Host is used below only once it is known to be one of this computer's.
	ours := s.hosts.allowed(r, "")
	// The page fetches from the same host over HTTPS, and from nowhere else.
	origin := ""
	if host, ok := hostName(r); ok && ours && open {
		origin = "https://" + net.JoinHostPort(host, strconv.Itoa(tlsPort))
	}
	secure(w.Header(), origin)

	switch {
	case len(r.Header.Values(funnelHeader)) > 0:
		writeRefused(w, model.ErrForbidden, "This address isn't allowed", model.CauseAddress)
	case !nearby(r):
		writeRefused(w, model.ErrForbidden, "Only this network can connect", model.CauseNetwork)
	case !ours:
		writeRefused(w, model.ErrForbidden, "This address isn't allowed", model.CauseAddress)
	case !ownOrigin(r, ""):
		writeError(w, model.ErrForbidden, "This page isn't allowed")
	case !open || r.Method != http.MethodGet && r.Method != http.MethodHead:
		writeError(w, model.ErrNotFound, msgNotFound)
	default:
		file := CertFile(tag)
		switch r.URL.Path {
		case aboutPath:
			if system, ok := phoneSystem(r); ok {
				s.d.Own.Opened(id, system)
			}
			writeJSON(w, http.StatusOK, model.SetupInfo{
				Tag:   tag,
				File:  file,
				Check: origin + "/ping?setup=" + url.QueryEscape(id),
				Left:  max(0, int(left/time.Second)),
			})
		case "/" + file:
			h := w.Header()
			h.Set("Content-Type", certType)
			h.Set("Cache-Control", "no-store")
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(authority))
		default:
			if !s.files.serve(w, r) {
				writeError(w, model.ErrNotFound, msgNotFound)
			}
		}
	}
}
