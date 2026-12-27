// Package brand is the only place that names the product.
package brand

// The names of the product.
const (
	Name        = "Sidekey"             // shown to users; also the config and cache folder name
	ID          = "sidekey"             // file names, log prefix
	BundleID    = "local.sidekey"       // app bundle
	LaunchAgent = "local.sidekey.agent" // LaunchAgent label
	Version     = "0.1.0"
)

// PushSubject is the "sub" of the token that goes with a notification: the
// address a push service is given for whoever sends.
const PushSubject = "https://example.com/"
