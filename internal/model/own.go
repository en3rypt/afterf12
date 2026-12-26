package model

// OwnView is the own-certificate connection as the editor sees it.
type OwnView struct {
	// State is off | setup | on | moved | ended | broken.
	State string `json:"state"`
	// Host is the .local name in the certificate, such as "macbook.local", or "".
	Host string `json:"host"`
	// Network is the /24 the certificate is made for, as its first three numbers: "192.168.1".
	Network string `json:"network"`
	// Address is the address of the connection.
	Address string `json:"address"`
	// Tag is the four characters that tell certificates apart, such as "K7QF".
	Tag string `json:"tag"`
	// Fingerprint is the SHA-256 fingerprint to compare on the phone, as "AB:CD:...".
	Fingerprint string `json:"fingerprint"`
	// Ends is when the certificate ends, in Unix milliseconds.
	Ends int64 `json:"ends"`
	// Setup is the setup window.
	Setup *OwnSetup `json:"setup,omitempty"`
	// Remove says to tell the user to remove certificate Tag from each phone.
	Remove bool `json:"remove"`
	// Message says what failed.
	Message string `json:"message,omitempty"`
}

// OwnSetup is the window in which the setup page is open.
type OwnSetup struct {
	// URL is the address of the setup page.
	URL string `json:"url"`
	// QR is the QR code of URL.
	QR string `json:"qr"`
	// EndsAt is when the setup page closes, in Unix milliseconds.
	EndsAt int64 `json:"endsAt"`
	// Seen says that a device has accepted the certificate in this setup.
	Seen bool `json:"seen"`
}

// OwnRequest asks for an action on the own-certificate connection.
type OwnRequest struct {
	// Do is prepare | open | done | switch | cancel | off | dismiss.
	Do string `json:"do"`
}

// SetupInfo is what the setup page is told about the certificate being set up.
type SetupInfo struct {
	// Name is the name shown on the setup page.
	Name string `json:"name"`
	// File is the file name of the certificate to download.
	File string `json:"file"`
	// Check is the HTTPS address the page fetches to learn that the phone trusts the certificate.
	Check string `json:"check"`
}
