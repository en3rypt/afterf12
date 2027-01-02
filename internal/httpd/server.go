// Package httpd holds the three servers: the one for phones on the local network,
// plain or with the program's own certificate, the one for the editor and the
// agents' hooks on this computer only, and the one for the setup page of that
// certificate.
package httpd

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"deck/internal/actions"
	"deck/internal/agent"
	"deck/internal/auth"
	"deck/internal/claudecli"
	"deck/internal/hub"
	"deck/internal/macro"
	"deck/internal/platform"
	"deck/internal/recent"
	"deck/internal/store"
)

const (
	readHeaderLimit = 5 * time.Second
	idleLimit       = 120 * time.Second
	headerLimit     = 16 << 10
)

// bodyLimit is how long a request may take to send its body. The server itself
// has no limit for reading, because that would end streams and held hooks.
const bodyLimit = 10 * time.Second

// timedBody calls ended when the body has been read to its end.
type timedBody struct {
	io.ReadCloser
	ended func()
}

func (b *timedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.ended()
	}
	return n, err
}

// timeBodies gives each request with a body bodyLimit to send it. The deadline
// goes once the body is there: from then on the server reads only to notice that
// the other side has gone. It stays for a body that nobody reads to its end; the
// server sets its own for the next request.
func timeBodies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		control := http.NewResponseController(w)
		// A writer without deadlines, as in tests, answers ErrNotSupported.
		_ = control.SetReadDeadline(time.Now().Add(bodyLimit))
		timed := *r
		timed.Body = &timedBody{r.Body, func() { _ = control.SetReadDeadline(time.Time{}) }}
		next.ServeHTTP(w, &timed)
	})
}

// Deps is what the servers work with.
type Deps struct {
	Store        *store.Store
	Hub          *hub.Hub
	Actions      *actions.Actions
	Macros       *macro.Engine
	Broker       *agent.Broker
	Pairing      *auth.Pairing
	Admin        *auth.Admin
	Platform     platform.Platform
	CLI          func() *claudecli.CLI
	Icons        *Icons
	Static       fs.FS
	SettingsPath func(scope, dir string) (string, error)
	// CodexDir is the Codex folder as a full path: with Dev the folder of
	// -codex-home, and "" without that flag; else $CODEX_HOME or ~/.codex. With
	// "" or a path that isn't full, Codex is not found.
	CodexDir string
	// CodexRequirements and CodexPreferences are the files with company rules,
	// codex.RequirementsFile and codex.PreferencesFile. They are only read.
	CodexRequirements, CodexPreferences string
	// Dev is developer mode. The Codex routes then refuse to work without
	// CodexDir, and with anything in the user's own ~/.codex.
	Dev bool
	// PhoneURL makes the phone port reachable and returns its address without a
	// final slash, such as "http://192.168.0.10:47800". It returns ErrNoNetwork
	// if this computer has no address a phone could reach.
	PhoneURL   func() (string, error)
	OpenEditor func()
	// Private is the private connection. nil means there is none, so it is off.
	Private Private
	// Own is the own certificate mode. nil means there is none, so it is off.
	Own Own
	// Repos tells about the repositories of the sessions. nil means that there
	// is no repository.
	Repos Repos
	// Talk holds the conversations of the sessions. nil means that none are kept.
	Talk Talk
	// Follow is where the hooks wait for a stored prompt. nil means that nothing
	// waits, so such a hook is answered at once.
	Follow Follow
	// Usage holds the limits of the agents. nil means that none are known, and
	// that the status line's input is dropped.
	Usage Usage
	// Push sends notifications to locked phones. nil means that none are sent,
	// so no phone can sign up.
	Push Push
	// RunScript runs a script for the editor's test. ctx ends with the editor's
	// request; the program also ends the run when it quits, and waits for it. nil
	// means Macros.RunScript.
	RunScript func(ctx context.Context, s macro.Script) (macro.Output, error)
	// Quit ends the program, as the menu's Quit does.
	Quit func()
	// Reset makes the deck new, if rev is the current revision, and returns the
	// new one and what could not be done, or "". nil means that it can't be.
	Reset func(rev int) (int, string, error)
	Log   *slog.Logger
	// Started is when the program started. Phones are told it. The zero time
	// means when NewPhone is called.
	Started time.Time
	// Recent is where what the phones and agents did lately is noted for the
	// editor. nil means that nothing is kept.
	Recent *recent.Log
	// PhoneAt is the address a phone would use now, without a final slash, for
	// the help guide to try. Unlike PhoneURL it opens nothing. It returns
	// ErrNoNetwork, a *PortError, or ErrNotOpen if no phone is let in now. nil
	// means that nothing is tried.
	PhoneAt func() (string, error)
}

// ErrNotOpen is PhoneAt's error while the port is not open to phones.
var ErrNotOpen = errors.New("httpd: the port isn't open to phones")

// PortError is PhoneURL's error for a port that another program has. Message is
// what the user is told.
type PortError struct {
	Message string
	Err     error
}

func (e *PortError) Error() string { return e.Err.Error() }

// Unwrap returns why the port was not opened.
func (e *PortError) Unwrap() error { return e.Err }

// NewServer returns a server for h. It has no write timeout, because streams
// and held hooks stay open.
//
// The same server can serve with a certificate: the caller adds it to TLSConfig
// and calls ServeTLS. It then speaks TLS 1.3 and HTTP/1 only.
func NewServer(h http.Handler) *http.Server {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	s := &http.Server{
		Handler:           timeBodies(h),
		ReadHeaderTimeout: readHeaderLimit,
		IdleTimeout:       idleLimit,
		MaxHeaderBytes:    headerLimit,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS13},
		Protocols:         protocols,
		// "OPTIONS *" goes to the handler too, so that only it decides.
		DisableGeneralOptionsHandler: true,
	}
	_, setup := h.(*setupPage)
	s.ErrorLog = log.New(errorLog{s, setup}, "", 0)
	return s
}

// errorLog takes what a server writes on its own. A server that serves with a
// certificate, and the one of the setup page, say nothing: every refused
// handshake would write a phone's address. Only a crash in a handler is still
// told, without what precedes its stack. The others write to the standard log,
// as a server without an ErrorLog does.
type errorLog struct {
	s     *http.Server
	setup bool // of the setup page
}

func (e errorLog) Write(line []byte) (int, error) {
	c := e.s.TLSConfig
	certified := c != nil && (len(c.Certificates) > 0 || c.GetCertificate != nil || c.GetConfigForClient != nil)
	if !e.setup && !certified {
		log.Print(string(line))
	} else if text := string(line); strings.HasPrefix(text, "http: panic serving") {
		// Before the stack are the phone's address and perhaps content.
		stack := ""
		if i := strings.LastIndex(text, "\ngoroutine "); i >= 0 {
			stack = text[i:]
		}
		log.Print("request handler crashed" + stack)
	}
	return len(line), nil
}
