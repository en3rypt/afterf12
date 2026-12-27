// Package model holds the types shared by every part of the program.
package model

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"time"
)

// List is a slice that always encodes as a JSON array, never as null.
type List[T any] []T

// MarshalJSON encodes a nil list as [].
func (l List[T]) MarshalJSON() ([]byte, error) {
	if l == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]T(l))
}

var idPattern = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// ValidID reports whether s may be used as an ID.
func ValidID(s string) bool {
	return idPattern.MatchString(s)
}

// NewID returns prefix, an underscore and 16 random hex characters.
func NewID(prefix string) string {
	var b [8]byte
	rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

// NewToken returns n random bytes as base64url without padding.
func NewToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Ms returns t in Unix milliseconds.
func Ms(t time.Time) int64 {
	return t.UnixMilli()
}

// DecodeStrict decodes exactly one JSON value into v and refuses unknown
// fields and trailing data.
func DecodeStrict(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("Unexpected data after the JSON value")
	}
	return nil
}

// Symbols lists the names of the built-in icons.
var Symbols = []string{
	"mic", "mic-off", "vol-down", "vol-up", "vol-mute", "lock", "run", "stop",
	"terminal", "check", "cross", "next", "back", "link", "clip", "folder",
	"branch", "test", "day", "meet", "plus", "grid", "ask", "warn", "phone",
	"adjust", "clock", "volume", "keyboard", "play", "track-next", "track-back",
}
