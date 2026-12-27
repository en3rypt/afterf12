package main

import (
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

// delete removes every phone on disk and returns their IDs, whose streams are
// then to be ended. If it fails, the phones keep working.
func (r removal) delete() (ids []string, ok bool) {
	devices := r.store.Devices()
	if err := r.store.DeleteAllDevices(); err != nil {
		r.log.Error("phones not removed from disk", "err", err)
		return nil, false
	}
	for _, d := range devices {
		ids = append(ids, d.ID)
	}
	return ids, true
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

// all removes every phone, on disk first, and then ends its streams.
func (r removal) all() bool {
	ids, ok := r.delete()
	if ok {
		r.end(ids)
	}
	return ok
}

// latecomers removes a phone that was paired after the others were removed,
// while the connection was not switched yet. One stored after the switch is
// seen, and refused, by the pairing itself.
func (r removal) latecomers() bool {
	return len(r.store.Devices()) == 0 || r.all()
}
