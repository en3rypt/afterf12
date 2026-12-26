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
	Dev          bool
	SettingsPath func(scope, dir string) (string, error)
	EnsureLAN    func() error
	OpenEditor   func()
	Log          *slog.Logger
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
