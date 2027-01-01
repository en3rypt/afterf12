package main

// The way in and the connection: -stream refuses the event stream, -page old has
// the program send another page's mark, -ends says when the certificate ends,
// -pairing how a pairing fails, and -setup serves the setup page of the
// own-certificate connection on a port of its own. Nothing here makes or reads a
// certificate.

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"deck/internal/model"
)

// The values of -stream, -page and -pairing.
var (
	streamStates  = []string{model.CauseFull, model.CauseNetwork, model.CauseAddress, model.CauseAttempts}
	pageStates    = []string{"current", "old"}
	pairingStates = []string{"expired", "refused", "address", "many", "slow", "silent"}
)

const (
	// The marks of the phone page: the one the mock writes into it, and another
	// for -page old.
	pageMark  = "0123456789abcdef"
	otherMark = "fedcba9876543210"

	// How long -pairing slow takes: past the 5 s after which the page says so, and
	// within the phone's limit of 10 s.
	slowPairTime = 7 * time.Second
	// How long -pairing silent keeps a request that nobody gives up.
	silentTime = time.Minute

	// The program sends when its certificate ends only in the last days of it.
	endsWithin = 30

	certText = "This is not a certificate. The mock made it up.\n"
)

// wayFlags is what those flags say. It is set before the mock serves.
type wayFlags struct {
	stream  string
	old     bool
	ends    int // days; -1: not said
	setup   string
	port    int // of the -setup listener
	pairing string
	slow    time.Duration // of -pairing slow; tests shorten it
}

// wayState is what a reset returns to the start, guarded by mu.
type wayState struct {
	refusing string    // the cause the stream is refused for, until trigger stream
	until    time.Time // when the setup page closes while -own is off
	trusted  bool      // trigger trust
	closed   bool      // trigger closed
}

// withWay sets -stream, -page, -ends, -setup and -pairing.
func withWay(stream, page string, ends int, setup, pairing string) func(*mock) error {
	return func(m *mock) error {
		switch {
		case stream != "" && !slices.Contains(streamStates, stream):
			return fmt.Errorf("-stream must be one of %s, not %q", strings.Join(streamStates, ", "), stream)
		case !slices.Contains(pageStates, page):
			return fmt.Errorf("-page must be %s, not %q", strings.Join(pageStates, " or "), page)
		case ends < -1:
			return fmt.Errorf("-ends must not be negative, not %d", ends)
		case pairing != "" && !slices.Contains(pairingStates, pairing):
			return fmt.Errorf("-pairing must be one of %s, not %q", strings.Join(pairingStates, ", "), pairing)
		}
		m.way.stream, m.way.old, m.way.ends = stream, page == "old", ends
		m.way.setup, m.way.pairing = setup, pairing
		return nil
	}
}

// resetWay returns to the start state. The caller holds the lock.
func (m *mock) resetWay(now time.Time) {
	m.wayNow = wayState{refusing: m.way.stream, until: now.Add(ownWindow)}
}

// refusals are the program's answers to a phone it turns away, with the word
// that says why.
var refusals = map[string]reply{
	model.CauseFull:     refusal(model.ErrLimited, "Too many phones connected", model.CauseFull),
	model.CauseNetwork:  refusal(model.ErrForbidden, "Only this network can connect", model.CauseNetwork),
	model.CauseAddress:  refusal(model.ErrForbidden, "This address isn't allowed", model.CauseAddress),
	model.CauseAttempts: refusal(model.ErrLimited, "Too many attempts", model.CauseAttempts),
}

func refusal(code, message, cause string) reply {
	status := http.StatusForbidden
	if code == model.ErrLimited {
		status = http.StatusTooManyRequests
	}
	return reply{status, model.ErrorResponse{Error: code, Message: message, Cause: cause}}
}

// refusedStream answers, and reports true, while the stream is refused.
func (m *mock) refusedStream(w http.ResponseWriter) bool {
	m.mu.Lock()
	cause := m.wayNow.refusing
	m.mu.Unlock()
	if cause == "" {
		return false
	}
	write(w, refusals[cause])
	return true
}

// greeting fills in what a hello says of the page and the certificate.
func (m *mock) greeting(hello *model.Hello) {
	hello.Page = pageMark
	if m.way.old {
		hello.Page = otherMark
	}
	if days := m.way.ends; days >= 0 && days <= endsWithin {
		// An hour over, so that the day is the one that was asked for.
		hello.Ends = model.Ms(m.now().Add(time.Duration(days)*24*time.Hour + time.Hour))
	}
}

// failedPairing is the answer of -pairing to a pairing, if it fails. With slow
// it waits and then lets the pairing go on.
func (m *mock) failedPairing(r *http.Request) (reply, bool) {
	switch m.way.pairing {
	case "expired":
		return fail(model.ErrGone, "This code has expired"), true
	case "refused":
		return refusals[model.CauseNetwork], true
	case "address":
		return refusals[model.CauseAddress], true
	case "many":
		return refusals[model.CauseAttempts], true
	case "slow":
		select {
		case <-time.After(m.way.slow):
		case <-r.Context().Done():
		}
	case "silent": // no answer at all
		select {
		case <-time.After(silentTime):
		case <-r.Context().Done():
		}
		panic(http.ErrAbortHandler)
	}
	return reply{}, false
}

// setupHandler serves the port of -setup: the setup page, what it asks, the file
// that stands for the certificate and the check, as the program's setup port has
// them.
func (m *mock) setupHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		serveFile(w, r, filepath.Join(m.web, "setup", "index.html"))
	})
	mux.HandleFunc("GET /s/shared/{file}", m.static("shared"))
	mux.HandleFunc("GET /s/setup/{file}", m.static("setup"))
	for _, file := range []string{"frame.js", "frame.css"} { // and no other of extra
		mux.HandleFunc("GET /s/extra/"+file, func(w http.ResponseWriter, r *http.Request) {
			serveFile(w, r, filepath.Join(m.web, "extra", file))
		})
	}
	mux.HandleFunc("GET /about", m.about)
	mux.HandleFunc("GET /"+ownFile, m.certificate)
	mux.HandleFunc("GET /ping", m.setupPing)
	mux.HandleFunc("POST /mock/{digit}", m.mockTrigger)
	return withHeaders(mux)
}

// setupLeft is how long the setup page stays open. With -own off it is open from
// the start, and else as long as the connection's own window. The caller holds
// the lock.
func (m *mock) setupLeft() (time.Duration, bool) {
	until := m.own.until
	if m.own.state == "off" {
		until = m.wayNow.until
	}
	left := until.Sub(m.now())
	return left, left > 0 && !m.wayNow.closed
}

// about is GET /about of the setup port. The check is on the same port, since the
// mock speaks no TLS.
func (m *mock) about(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	left, open := m.setupLeft()
	if !open {
		write(w, fail(model.ErrNotFound, "Not found"))
		return
	}
	if system := r.URL.Query().Get("system"); m.own.state == "setup" && (system == "android" || system == "iphone") {
		m.own.phone = system
	}
	writeJSON(w, http.StatusOK, model.SetupInfo{Tag: ownTag, File: ownFile,
		Check: "http://" + r.Host + "/ping?setup=mock", Left: int(left / time.Second)})
}

func (m *mock) certificate(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	_, open := m.setupLeft()
	m.mu.Unlock()
	if !open {
		write(w, fail(model.ErrNotFound, "Not found"))
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, certText) // the phone has gone if this fails
}

// setupPing answers the check only once the pretend phone trusts the
// certificate: -own seen or on, a setup that has been seen, or trigger trust.
func (m *mock) setupPing(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	trusted := m.wayNow.trusted || m.own.state == "on" || m.own.state == "setup" && m.setupSeen()
	m.mu.Unlock()
	if !trusted {
		write(w, reply{http.StatusServiceUnavailable,
			model.ErrorResponse{Error: model.ErrFailed, Message: "Not trusted"}})
		return
	}
	m.ping(w, r)
}
