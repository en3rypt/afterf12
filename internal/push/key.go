package push

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"sync"
	"time"
)

const (
	tokenLife = 12 * time.Hour
	// A token with less left than this is made anew, so that none arrives spent.
	// A push service thus gets a new one far less than once an hour.
	tokenSpare = time.Hour
)

// Key is the key that signs the Mac's requests (RFC 8292). It keeps one token
// for each push service, so keep the Key as long as its private key.
type Key struct {
	private *ecdsa.PrivateKey
	public  string
	subject string

	mu     sync.Mutex
	tokens map[string]token // by origin
}

type token struct {
	text    string
	expires int64 // Unix seconds: a timer's clock stands while the computer sleeps
}

// NewPrivate returns a new private key, to be stored and given to NewKey.
func NewPrivate() ([]byte, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return k.Bytes()
}

// NewKey returns the Key of a private key made by NewPrivate. subject is the
// token's "sub": an https: or mailto: address.
func NewKey(private []byte, subject string) (*Key, error) {
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), private)
	if err != nil {
		return nil, err
	}
	point, err := k.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	return &Key{
		private: k,
		public:  base64.RawURLEncoding.EncodeToString(point),
		subject: subject,
		tokens:  map[string]token{},
	}, nil
}

// Public returns the public key as a browser wants it to sign up: the
// uncompressed point in base64url.
func (k *Key) Public() string { return k.public }

// Token returns the signed token for the push service at origin, or "" if it
// can't be signed.
func (k *Key) Token(origin string, now time.Time) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	at := now.Unix()
	if t, ok := k.tokens[origin]; ok {
		// More than its life left means that the clock was set back.
		left := time.Duration(t.expires-at) * time.Second
		if left > tokenSpare && left <= tokenLife {
			return t.text
		}
	}
	expires := at + int64(tokenLife/time.Second)
	claims, err := json.Marshal(struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}{origin, expires, k.subject})
	if err != nil {
		return ""
	}
	enc := base64.RawURLEncoding
	signed := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, k.private, digest[:])
	if err != nil {
		return ""
	}
	var signature [64]byte
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	text := signed + "." + enc.EncodeToString(signature[:])
	k.tokens[origin] = token{text, expires}
	return text
}
