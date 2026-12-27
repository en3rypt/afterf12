package main

// The usage limits and the conversations, spec 55: what the program gives
// internal/usage and internal/talk, and how they follow their two switches.

import (
	"path/filepath"

	"deck/internal/model"
)

// codexSessions is the Codex folder whose session files may be read for the
// limits, or "" for none. In developer mode neither a folder of the user's own
// is taken, nor one whose session files lie there.
func (a *app) codexSessions() string {
	dir := a.codexFolder()
	if dir == "" || a.opts.dev && insideAgents(filepath.Join(dir, "sessions"), a.home) {
		return ""
	}
	return dir
}

// publishUsage sends the known limits to the phones.
func (a *app) publishUsage() {
	a.hub.Update(func(s *model.State) {
		// Read under the hub's lock, so that the latest call wins.
		s.Usage = a.usage.Windows()
	})
}

// followSwitches takes in the switches of a saved configuration. What is
// switched off is forgotten at once, and typing stops before its next key.
func (a *app) followSwitches(set model.Settings) {
	a.inputOn.Store(set.Input.On)
	// The switch first, then Clear: nothing read meanwhile is kept.
	if a.codexLimits.Swap(set.Usage.Codex) && !set.Usage.Codex {
		a.usage.Clear(model.SourceCodex)
	}
	if a.keepTalk.Swap(set.Talk.Keep) != set.Talk.Keep {
		a.talk.Clear()
	}
	// The store has made or removed the key and the registrations already.
	if a.pushOn.Swap(set.Push.On) != set.Push.On {
		a.pushChanged()
	}
}
