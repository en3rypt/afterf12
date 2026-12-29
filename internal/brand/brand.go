// Package brand is the only place that names the product.
package brand

const (
	Name    = "AfterF12"
	ID      = "afterf12"
	Version = "0.1.0"

	BundleID    = "com.en3rypt." + ID
	LaunchAgent = BundleID + ".agent"
)

// PushSubject is the "sub" of the token that goes with a notification: the
// address a push service is given for whoever sends.
const PushSubject = "https://afterf12.en3rypt.com/"
