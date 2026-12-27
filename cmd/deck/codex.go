package main

import (
	"os"
	"path/filepath"

	agents "deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/codex"
	"deck/internal/model"
)

// codexDir returns the Codex folder for the editor's server. In developer mode it
// is that of the flag, or none: neither $CODEX_HOME nor the user's own folder is
// taken. Without a home folder there is none either.
func codexDir(dev bool, flag, home string) string {
	if dev {
		return flag
	}
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return dir
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// codexFolder returns the Codex folder the program itself may look into, as a
// full path, or "". In developer mode a folder among the agents' own of the
// user's home doesn't count, and isn't looked at.
func (a *app) codexFolder() string {
	dir := codexDir(a.opts.dev, a.opts.codexHome, a.home)
	if !filepath.IsAbs(dir) || a.opts.dev && insideAgents(dir, a.home) {
		return ""
	}
	return dir
}

// codexFound reports whether there is a Codex folder, as the editor's Codex page
// means it.
func (a *app) codexFound() bool {
	dir := a.codexFolder()
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

// hold returns how the permission requests of the agent source are held. Codex
// shows no prompt while a hook runs, so it is asked phone first or not at all.
func (a *app) hold(source string) string {
	config, _ := a.store.Config()
	switch {
	case source != codex.Source:
		return config.Settings.Claude.Hold
	case config.Settings.Codex.Ask:
		return model.HoldHandoff
	}
	return agents.HoldOff
}

// hookEvent takes in an event of an agent's hook. Only Claude's show that its
// hooks are installed and only they call for a roster poll: Codex has no roster.
func (a *app) hookEvent(e agents.Event) {
	ofClaude := e.Source == claude.Source
	if ofClaude {
		a.hooked.Store(true) // before the table's change is published
	}
	a.follow.Event(e) // ends the wait of a session that goes on or ends
	a.usage.Event(e)
	a.talk.Event(e)
	a.repos.Event(e) // first, so that the table's change is published with it
	a.table.Apply(e)
	if ofClaude {
		a.poller.hookEvent()
	}
}
