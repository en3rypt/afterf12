package auth

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"slices"
	"sync"
	"time"

	"deck/internal/model"
)

const (
	pairLife    = 2 * time.Minute
	pairsKept   = 8 // offers remembered for Status
	secretBytes = 16
)

// The answers of Status.
const (
	statusWaiting = "waiting"
	statusPaired  = "paired"
	statusExpired = "expired"
)

type offer struct {
	id     string
	secret []byte // nil once used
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

// New makes an offer for a phone with the rights may and ends the previous
// unused one.
func (p *Pairing) New(may model.List[string]) (id, secretB64 string, exp time.Time) {
	secret := make([]byte, secretBytes)
	rand.Read(secret)

	p.mu.Lock()
	defer p.mu.Unlock()
	for _, o := range p.offers {
		o.end()
	}
	o := &offer{id: model.NewID("p"), secret: secret, exp: p.clock().Add(pairLife), may: slices.Clone(may)}
	p.offers = append(p.offers, o)
	if len(p.offers) > pairsKept {
		p.offers = p.offers[1:]
	}
	return o.id, base64.RawURLEncoding.EncodeToString(secret), o.exp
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
