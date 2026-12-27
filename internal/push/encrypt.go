// Package push tells a phone by Web Push that an agent needs its user: it makes
// the message (RFC 8291, 8188), signs the request (RFC 8292), sends it to the
// push service of the phone's browser and decides when. A message holds only its
// kind and a number, and all messages have the same length. Nothing is logged of
// an address, a key, a token or a text.
package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Subscription is the registration of a phone's browser, as the browser gives it.
type Subscription struct {
	Endpoint string `json:"endpoint"` // the address at the push service
	P256dh   string `json:"p256dh"`   // the phone's public key, base64url
	Auth     string `json:"auth"`     // its secret of 16 bytes, base64url
}

// The kinds of a Message.
const (
	KindNeed   = "need"
	KindFailed = "failed"
	KindDone   = "done"
	KindTest   = "test"
)

// Message is all that a phone is told. The text is the phone's.
type Message struct {
	Kind string `json:"kind"` // Kind*
	N    int    `json:"n"`    // how many sessions
}

const (
	recordSize = 4096
	saltSize   = 16
	authSize   = 16
	delimiter  = 2    // ends the content of the last record
	filled     = 256  // bytes of content, delimiter and zeros: the body is 358
	maxContent = 3993 // a push service need not take more (RFC 8291, 4)
)

// Encrypt returns the body of the request that brings content to the phone of
// sub. key and salt, of 16 bytes, must be new for each message. It adds no
// padding of its own.
func Encrypt(sub Subscription, content []byte, key *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(content) > maxContent {
		return nil, errors.New("push: content too long")
	}
	return seal(sub, append(slices.Clip(content), delimiter), key, salt)
}

// body returns m encrypted for sub, filled up so that all have the same length.
func body(sub Subscription, m Message) ([]byte, error) {
	content, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if len(content) >= filled {
		return nil, errors.New("push: content too long")
	}
	record := make([]byte, filled)
	record[copy(record, content)] = delimiter
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, saltSize)
	rand.Read(salt)
	return seal(sub, record, key, salt)
}

// keys returns the phone's public key and its secret.
func (s Subscription) keys() (*ecdh.PublicKey, []byte, error) {
	point, err := decode(s.P256dh)
	if err != nil {
		return nil, nil, errors.New("push: bad key")
	}
	public, err := ecdh.P256().NewPublicKey(point)
	if err != nil {
		return nil, nil, errors.New("push: bad key")
	}
	auth, err := decode(s.Auth)
	if err != nil || len(auth) != authSize {
		return nil, nil, errors.New("push: bad secret")
	}
	return public, auth, nil
}

func decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// seal encrypts one record, which already ends with its delimiter and padding.
func seal(sub Subscription, record []byte, key *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(salt) != saltSize {
		return nil, errors.New("push: bad salt")
	}
	phone, auth, err := sub.keys()
	if err != nil {
		return nil, err
	}
	secret, err := key.ECDH(phone)
	if err != nil {
		return nil, err
	}
	ours := key.PublicKey().Bytes()
	info := slices.Concat([]byte("WebPush: info\x00"), phone.Bytes(), ours)
	ikm, err := hkdf.Key(sha256.New, secret, auth, string(info), sha256.Size)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(salt)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, byte(len(ours)))
	out = append(out, ours...)
	return gcm.Seal(out, nonce, record, nil), nil
}
