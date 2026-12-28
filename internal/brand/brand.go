// Package brand is the only place that names the product.
package brand

const (
	Name    = "AfterF12"
	ID      = "afterf12"
	Version = "0.1.0"

	// Keep the installed app's identity and login item stable across the rename.
	BundleID    = "local.sidekey"
	LaunchAgent = BundleID + ".agent"
	PreviewName = "Tapwren"
	LegacyName  = "Sidekey"
)

// PushSubject is the "sub" of the token that goes with a notification: the
// address a push service is given for whoever sends.
const PushSubject = "https://example.com/"
