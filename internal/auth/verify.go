package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	clockWindow = 60 * time.Second // how far a request time may be off
	nonceLife   = 61 * time.Second // counted from the request time
	maxNonces   = 4096             // live nonces per device
	nonceBytes  = 12
	sigHexLen   = 2 * sha256.Size
)

// Verifier checks the X-Deck-Auth header of requests and refuses replays.
type Verifier struct {
	lookup func(id string) ([]byte, bool)
	clock  func() time.Time

	mu     sync.Mutex
	nonces map[string]map[string]int64 // device ID, nonce → expiry in Unix ms
}

// NewVerifier returns a Verifier that finds keys with lookup. A nil clock means
// time.Now.
func NewVerifier(lookup func(id string) ([]byte, bool), clock func() time.Time) *Verifier {
	return &Verifier{
		lookup: lookup,
		clock:  clockOrNow(clock),
		nonces: make(map[string]map[string]int64),
	}
}

// Verify checks the signature of r, whose body is body, and returns the ID that
// signed it. It returns ErrClock only for a correctly signed request whose time
// is off, and ErrAuth for every other failure.
func (v *Verifier) Verify(r *http.Request, body []byte) (string, error) {
	// X-Deck-Auth: v1 <deviceId> <tsMillis> <nonceB64url> <hexsig>
	parts := strings.Split(r.Header.Get("X-Deck-Auth"), " ")
	if len(parts) != 5 || parts[0] != "v1" {
		return "", ErrAuth
	}
	id, ts, nonce, sig := parts[1], parts[2], parts[3], parts[4]
	sent, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return "", ErrAuth
	}
	if raw, err := base64.RawURLEncoding.DecodeString(nonce); err != nil || len(raw) != nonceBytes {
		return "", ErrAuth
	}
	// hex.DecodeString also takes upper case, which the header may not use.
	if len(sig) != sigHexLen || sig != strings.ToLower(sig) {
		return "", ErrAuth
	}
	got, err := hex.DecodeString(sig)
	if err != nil {
		return "", ErrAuth
	}

	key, ok := v.lookup(id)
	if !ok || len(key) == 0 {
		return "", ErrAuth
	}
	sum := sha256.Sum256(body)
	want := hmacSHA256(key, "v1\n"+r.Method+"\n"+r.RequestURI+"\n"+ts+"\n"+nonce+"\n"+hex.EncodeToString(sum[:]))
	if !hmac.Equal(got, want) {
		return "", ErrAuth
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	// The clock is read under the lock, so that no call can accept a time for
	// which another call has already dropped the nonce.
	now := v.clock().UnixMilli()
	v.dropExpired(now)
	window := clockWindow.Milliseconds()
	if sent < now-window || sent > now+window {
		return "", ErrClock
	}
	seen := v.nonces[id]
	if _, used := seen[nonce]; used || len(seen) >= maxNonces {
		return "", ErrAuth
	}
	if seen == nil {
		seen = make(map[string]int64)
		v.nonces[id] = seen
	}
	seen[nonce] = sent + nonceLife.Milliseconds()
	return id, nil
}

// dropExpired forgets the nonces that can no longer be replayed. v.mu is held.
func (v *Verifier) dropExpired(now int64) {
	for id, seen := range v.nonces {
		for nonce, exp := range seen {
			if now > exp {
				delete(seen, nonce)
			}
		}
		if len(seen) == 0 {
			delete(v.nonces, id)
		}
	}
}
