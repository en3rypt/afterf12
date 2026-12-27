// Package httpd holds the three servers: the one for phones on the local network,
// plain or with the program's own certificate, the one for the editor and the
// agents' hooks on this computer only, and the one for the setup page of that
// certificate.
package httpd

import (
	"context"
	"crypto/tls"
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
	"deck/internal/store"
)

const (
	readHeaderLimit = 5 * time.Second
	idleLimit       = 120 * time.Second
	headerLimit     = 16 << 10
)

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
	Log  *slog.Logger
}

// NewServer returns a server for h. It has no write timeout, because streams
// and held hooks stay open.
//
// The same server can serve with a certificate: the caller adds it to TLSConfig
// and calls ServeTLS. It then speaks TLS 1.3 and HTTP/1 only.
func NewServer(h http.Handler) *http.Server {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	s := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: readHeaderLimit,
		IdleTimeout:       idleLimit,
		MaxHeaderBytes:    headerLimit,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS13},
		Protocols:         protocols,
		// "OPTIONS *" goes to the handler too, so that only it decides.
		DisableGeneralOptionsHandler: true,
	}
	s.ErrorLog = log.New(errorLog{s}, "", 0)
	return s
}

// errorLog takes what a server writes on its own. A server that serves with a
// certificate, and the one of the setup page, say nothing: every refused
// handshake would write a phone's address. Only a crash in a handler is still
// told, without what precedes its stack. The others write to the standard log,
// as a server without an ErrorLog does.
type errorLog struct{ s *http.Server }

func (e errorLog) Write(line []byte) (int, error) {
	_, setup := e.s.Handler.(*setupPage)
	c := e.s.TLSConfig
	certified := c != nil && (len(c.Certificates) > 0 || c.GetCertificate != nil || c.GetConfigForClient != nil)
	if !setup && !certified {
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
