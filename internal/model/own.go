package model

// OwnView is the own-certificate connection as the editor sees it.
type OwnView struct {
	// State is off | setup | on | moved | ended | broken.
	State string `json:"state"`
	// Host is the .local name in the certificate, such as "macbook.local", or while off the one a new certificate would have; or "".
	Host string `json:"host"`
	// Network is the /24 the certificate is made for, or while off the one a new certificate would have, as its first three numbers: "192.168.1"; or "".
	Network string `json:"network"`
	// Address is https://192.168.1.20:47803 in state on, else "".
	Address string `json:"address"`
	// Tag is the four characters that tell certificates apart, such as "K7QF".
	Tag string `json:"tag"`
	// Fingerprint is the SHA-256 fingerprint of the authority's certificate, to compare on the phone, as "AB:CD:...".
	Fingerprint string `json:"fingerprint"`
	// Ends is when the certificate ends, in Unix milliseconds.
	Ends int64 `json:"ends"`
	// Setup is non-nil exactly while the setup page is open.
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
	// File is the certificate's file name, such as "afterf12-K7QF.crt".
	File string `json:"file"`
	// Phone is "" until the page was opened by a phone, then "android" or "iphone".
	Phone string `json:"phone"`
}

// OwnRequest asks for an action on the own-certificate connection.
type OwnRequest struct {
	// Do is prepare | open | done | switch | cancel | off | dismiss.
	Do string `json:"do"`
}

// SetupInfo is what the setup page is told about the certificate being set up.
type SetupInfo struct {
	// Tag is the four characters of the certificate being set up, such as "K7QF".
	Tag string `json:"tag"`
	// File is the file name of the certificate to download.
	File string `json:"file"`
	// Check is the HTTPS address the page fetches to learn that the phone trusts the certificate.
	Check string `json:"check"`
	// Left is how many whole seconds the page stays open.
	Left int `json:"left"`
}
