// Package native returns the platform of the system the program runs on.
package native

import "deck/internal/platform"

// New returns the macOS platform. It is not assembled yet.
func New(dataDir string) (platform.Platform, error) {
	return nil, platform.ErrUnsupported
}
