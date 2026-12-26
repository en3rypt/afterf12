// Package httpd holds the two servers: the one for phones on the local network,
// and the one for the editor and Claude's hooks on this computer only.
package httpd

import (
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"deck/internal/actions"
	"deck/internal/auth"
	"deck/internal/claude"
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
	Broker       *claude.Broker
	Pairing      *auth.Pairing
	Admin        *auth.Admin
	Platform     platform.Platform
	CLI          func() *claudecli.CLI
	Icons        *Icons
	Static       fs.FS
	SettingsPath func(scope, dir string) (string, error)
	// PhoneURL makes the phone port reachable and returns its address without a
	// final slash, such as "http://192.168.0.10:47800". It returns ErrNoNetwork
	// if this computer has no address a phone could reach.
	PhoneURL   func() (string, error)
	OpenEditor func()
	// Private is the private connection. nil means there is none, so it is off.
	Private Private
	// Quit ends the program, as the menu's Quit does.
	Quit func()
	Log  *slog.Logger
}

// NewServer returns a server for h. It has no write timeout, because streams
// and held hooks stay open.
func NewServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: readHeaderLimit,
		IdleTimeout:       idleLimit,
		MaxHeaderBytes:    headerLimit,
	}
}
