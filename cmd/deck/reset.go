package main

import (
	"strings"

	"deck/internal/store"
)

const (
	msgResetPhones  = "Your deck is new, but the phones couldn't be removed. Remove them under Phones."
	msgResetHistory = "Your deck is new, but its history couldn't be removed."
)

// reset makes the deck new, if rev is the current revision: the configuration of
// a first run with the ports as they are, no phone, and nothing kept of what was
// there. The connection and the agents' files stay as they are. It returns the
// new revision and what could not be done, or "". It is httpd's Reset.
func (a *app) reset(rev int) (int, string, error) {
	config, _ := a.store.Config()
	pinned, err := a.platform.PinnedApps()
	if err != nil {
		a.log.Warn("Dock apps not read", "err", err)
	}
	next := store.DefaultConfig(pinned, a.cli() != nil || a.codexFound())
	next.Settings.Port, next.Settings.AdminPort = config.Settings.Port, config.Settings.AdminPort
	// First, because it is refused if the revision is another one.
	newRev, err := a.store.SaveConfigAs(next, rev, "")
	if err != nil {
		return 0, "", err
	}
	message := ""
	if !(removal{a.store, a.hub, a.log, a.pushChanged}).all() {
		message = msgResetPhones
	}
	// Last, so that the save above leaves nothing behind.
	if err := a.store.ForgetHistory(); err != nil {
		a.log.Error("history not removed") // no detail: it names files
		message = strings.TrimSpace(message + " " + msgResetHistory)
	}
	return newRev, message, nil
}
