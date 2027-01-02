package main

// The flag -claim: a pairing makes a phone of its own in the list, as the program does, and one that opens no stream
// within that time is removed. Without the flag a pairing answers the mock's one paired phone, so that the pages can be
// tried again and again.

import (
	"fmt"
	"slices"
	"time"

	"deck/internal/model"
	"deck/internal/recent"
)

// withClaim sets -claim.
func withClaim(claim time.Duration) func(*mock) error {
	return func(m *mock) error {
		if claim < 0 {
			return fmt.Errorf("-claim must not be negative, not %s", claim)
		}
		m.claim = claim
		return nil
	}
}

// newPhone lists a phone with the name and rights, and waits for it to open its stream. It returns its ID. The caller
// holds the lock.
func (m *mock) newPhone(name string, may model.List[string]) string {
	now := model.Ms(m.now())
	device := model.DeviceView{ID: model.NewID("d"), Name: name, CreatedAt: now, LastSeen: now, May: may}
	m.devices = append(m.devices, device)
	if m.claims == nil {
		m.claims = map[string]*time.Timer{}
	}
	m.claims[device.ID] = time.AfterFunc(m.claim, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, waits := m.claims[device.ID]; !waits {
			return
		}
		delete(m.claims, device.ID)
		if m.removePhone(device.ID) {
			m.recent.Arrived(recent.Arrival{What: recent.Abandoned})
		}
	})
	return device.ID
}

// claimed ends the wait for the phone: it has opened its stream.
func (m *mock) claimed(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if timer, waits := m.claims[id]; waits {
		timer.Stop()
		delete(m.claims, id)
	}
}

// removePhone takes the phone off the list and reports whether it was on it. The caller holds the lock.
func (m *mock) removePhone(id string) bool {
	i := m.findDevice(id)
	if i < 0 {
		return false
	}
	m.closeStreams(id)
	m.dropPush(id)
	m.devices = slices.Delete(m.devices, i, i+1)
	return true
}
