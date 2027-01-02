package httpd

import (
	"sync"
	"time"

	"deck/internal/recent"
)

// takeUp is how long a pairing waits for its phone to open the stream.
const takeUp = 2 * time.Minute

// unclaimed are the phones that a pairing has stored and that have not opened
// their stream yet. The answer to a pairing carries what the phone needs to be
// that phone: if it never arrives, or the page is closed before it does, the
// computer lists a phone that nothing holds the key of. Such a phone is removed.
// They are kept in memory only, so after a restart such a phone stays listed.
type unclaimed struct {
	mu      sync.Mutex
	waiting map[string]*time.Timer // by device ID
}

// add waits takeUp for the phone id to be claimed, and else runs lapsed.
func (u *unclaimed) add(id string, lapsed func()) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.waiting == nil {
		u.waiting = map[string]*time.Timer{}
	}
	u.waiting[id] = time.AfterFunc(takeUp, func() {
		if u.claim(id) {
			lapsed()
		}
	})
}

// claim ends the wait for the phone id. It reports whether there was one, which
// only the first to ask is told.
func (u *unclaimed) claim(id string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	timer, waits := u.waiting[id]
	if waits {
		timer.Stop()
		delete(u.waiting, id)
	}
	return waits
}

// drop removes the phone of a pairing that was not taken up.
func (p *phone) drop(id string) {
	// It may be gone already: removed under Phones, or by itself.
	if _, there := p.d.Store.DeviceKey(id); !there {
		return
	}
	if err := p.d.Store.DeleteDevice(id); err != nil {
		p.log.Error("a pairing that no phone took up was not removed", "device", id, "err", err)
		return
	}
	if p.d.Hub != nil {
		p.d.Hub.Kick(id)
	}
	p.d.pushChanged()
	// As for a removed phone, no ID is noted: the editor shows no line of one that is not paired.
	p.d.Recent.Arrived(recent.Arrival{What: recent.Abandoned})
	p.log.Info("phone removed: its pairing was not taken up", "device", id)
}
