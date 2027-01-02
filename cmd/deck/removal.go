package main

import (
	"errors"
	"log/slog"

	"deck/internal/hub"
	"deck/internal/store"
)

// removal removes the paired phones, as every switch of either private
// connection does.
type removal struct {
	store   *store.Store
	hub     *hub.Hub
	log     *slog.Logger
	removed func() // follows the removal; nil means nothing does
}

// end ends the streams of phones that were removed.
func (r removal) end(ids []string) {
	for _, id := range ids {
		r.hub.Kick(id)
	}
	r.log.Info("phones removed", "count", len(ids))
	// Their registrations for notifications went with them.
	if r.removed != nil {
		r.removed()
	}
}

// switched follows a switch of the store that removes the phones with it: it ends
// the streams of those that are gone. It returns what to say if the switch was not
// made, else "".
func (r removal) switched(gone []string, err error) string {
	if len(gone) > 0 {
		r.end(gone)
	}
	if err == nil {
		return ""
	}
	r.log.Error("connection not saved", "err", err)
	if errors.Is(err, store.ErrPhonesLost) {
		return msgPhonesLost
	}
	return msgNotSaved
}

// all removes every phone, on disk first, and then ends its streams.
func (r removal) all() bool {
	devices := r.store.Devices()
	if err := r.store.DeleteAllDevices(); err != nil {
		r.log.Error("phones not removed from disk", "err", err)
		return false
	}
	var ids []string
	for _, d := range devices {
		ids = append(ids, d.ID)
	}
	r.end(ids)
	return true
}

// latecomers removes a phone that was paired after the others were removed,
// while the connection was not switched yet. One stored after the switch is
// seen, and refused, by the pairing itself.
func (r removal) latecomers() bool {
	return len(r.store.Devices()) == 0 || r.all()
}
