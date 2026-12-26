// Package auth holds pairing, request signatures, nonces, rate limits and admin
// sessions.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"time"
)

// The errors of this package.
var (
	ErrAuth  = errors.New("not signed in")
	ErrClock = errors.New("clock differs")
	ErrGone  = errors.New("code expired")
)

// DeviceKey derives the key of a device from a pairing secret.
func DeviceKey(secret []byte, deviceID string) []byte {
	return hmacSHA256(secret, "deck-device-v1\n"+deviceID)
}

func hmacSHA256(key []byte, message string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(message))
	return h.Sum(nil)
}

// clockOrNow returns clock, or time.Now when clock is nil.
func clockOrNow(clock func() time.Time) func() time.Time {
	if clock == nil {
		return time.Now
	}
	return clock
}
