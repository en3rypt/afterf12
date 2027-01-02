package auth

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"slices"
	"sync"
	"time"

	"deck/internal/model"
)

// How long an offer lives.
const (
	PairLife  = 2 * time.Minute // its picture is scanned
	TypedLife = 5 * time.Minute // its code and the address may have to be typed
)

const (
	pairsKept   = 8 // offers remembered for Status and Why
	secretBytes = 16
)

// The answers of Status. Why answers expired too.
const (
	statusWaiting = "waiting"
	statusPaired  = "paired"
	statusExpired = "expired"
)

// The other answers of Why.
const (
	whyUsed    = "used"
	whyUnknown = "unknown"
)

type offer struct {
	id     string
	secret []byte // nil once used
	made   time.Time
	exp    time.Time
	used   bool
	device string             // the device that used it
	may    model.List[string] // what the device that uses it may do
}

func (o *offer) live(now time.Time) bool {
	return !o.used && now.Before(o.exp)
}

// end takes an unused offer out of use. A used one stays as it is.
func (o *offer) end() {
	if !o.used {
		o.exp = time.Time{}
		o.secret = nil
	}
}

// Pairing holds the pairing offers. At most one of them is live.
type Pairing struct {
	clock func() time.Time

	mu     sync.Mutex
	offers []*offer // oldest first
}

// NewPairing returns an empty Pairing. A nil clock means time.Now.
func NewPairing(clock func() time.Time) *Pairing {
	return &Pairing{clock: clockOrNow(clock)}
}

// pairID is the ID of the offer with secret. It follows from the secret, so that
// a phone that has only the typed code can name the offer. It says nothing about
// 128 random bits, and is still never logged.
func pairID(secret []byte) string {
	sum := sha256.Sum256(append([]byte("afterf12-pair-id-v1\n"), secret...))
	return "p_" + hex.EncodeToString(sum[:])[:20]
}

// New makes an offer for a phone with the rights may, which lives for life, and
// ends the previous unused one.
func (p *Pairing) New(may model.List[string], life time.Duration) (id, secretB64 string, exp time.Time) {
	secret := make([]byte, secretBytes)
	rand.Read(secret)

	p.mu.Lock()
	defer p.mu.Unlock()
	for _, o := range p.offers {
		o.end()
	}
	now := p.clock()
	o := &offer{id: pairID(secret), secret: secret, made: now, exp: now.Add(life), may: slices.Clone(may)}
	p.offers = append(p.offers, o)
	if len(p.offers) > pairsKept {
		p.offers = p.offers[1:]
	}
	return o.id, base64.RawURLEncoding.EncodeToString(secret), o.exp
}

// Why says why a pairing request that named id was refused, and when that offer
// was made: expired, also for one that a newer one or the editor has ended, used,
// or unknown. Unknown is an offer that is not kept, with no time, and one that is
// still live, whose request then was not signed with its secret. It is for the
// editor alone: a phone is told the same for each.
func (p *Pairing) Why(id string) (what string, made time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch o := p.find(id); {
	case o == nil:
		return whyUnknown, time.Time{}
	case o.used:
		return whyUsed, o.made
	case o.live(p.clock()):
		return whyUnknown, o.made
	default:
		return statusExpired, o.made
	}
}

// End ends an offer that is not used yet. An unknown or used ID changes
// nothing.
func (p *Pairing) End(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if o := p.find(id); o != nil {
		o.end()
	}
}

// EndTyped ends every offer that was made to be typed and is not used yet, for
// when the setup of the certificate begins: its page is not encrypted, so a false
// one could collect a code that was made before. Such an offer is one that lives
// longer than a picture's.
func (p *Pairing) EndTyped() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, o := range p.offers {
		if o.exp.Sub(o.made) > PairLife {
			o.end()
		}
	}
}

// Secret returns the secret of a live and unused offer. It is the key lookup of
// the Verifier that checks the pairing request.
func (p *Pairing) Secret(id string) ([]byte, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	o := p.find(id)
	if o == nil || !o.live(p.clock()) {
		return nil, false
	}
	return bytes.Clone(o.secret), true
}

// Complete uses an offer for a device and returns the device key and the rights
// the offer was made with. It succeeds once per offer and returns ErrGone
// otherwise.
func (p *Pairing) Complete(id, deviceID string) (key []byte, may model.List[string], err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	o := p.find(id)
	if o == nil || !o.live(p.clock()) {
		return nil, nil, ErrGone
	}
	key = DeviceKey(o.secret, deviceID)
	o.used, o.device, o.secret = true, deviceID, nil
	return key, slices.Clone(o.may), nil
}

// Status returns waiting, paired or expired, and for paired the device.
func (p *Pairing) Status(id string) (status, deviceID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch o := p.find(id); {
	case o == nil:
		return statusExpired, ""
	case o.used:
		return statusPaired, o.device
	case o.live(p.clock()):
		return statusWaiting, ""
	default:
		return statusExpired, ""
	}
}

// find returns the offer with the ID, or nil. p.mu is held.
func (p *Pairing) find(id string) *offer {
	for _, o := range p.offers {
		if o.id == id {
			return o
		}
	}
	return nil
}
