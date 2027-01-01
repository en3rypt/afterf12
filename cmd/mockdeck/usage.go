package main

// The usage limits of the mock's agents, and what the editor shows of the status
// line. No settings or session file is read or written: every value is made up.

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"deck/internal/brand"
	"deck/internal/claudecli"
	"deck/internal/model"
)

// The values of -usage and -wrap. "noline" is off with no status line at all.
var (
	usageStates = []string{"none", "normal", "high", "old"}
	wrapStates  = []string{"off", "noline", "on", "edited", "unusable"}
)

// How old the mock's readings are. With -usage old they are old enough for the
// phone to show it.
const (
	usageAge = 2 * time.Minute
	oldUsage = 45 * time.Minute
)

// The status line that the mock's user has: a long one, as some are.
const ownStatusLine = `input=$(cat); model=$(printf %s "$input" | /usr/bin/jq -r .model.display_name); ` +
	`branch=$(git branch --show-current 2>/dev/null); ` +
	`printf '%s  %s  %s' "$model" "${branch:-no branch}" ` +
	`"$(printf %s "$input" | /usr/bin/jq -r .workspace.current_dir | sed "s|^$HOME|~|")"`

// usageMock is what the mock knows of the status line.
type usageMock struct {
	wrap  string // as -wrap, without "noline"
	line  bool   // the user has a status line of their own
	plans map[string]bool
}

// withUsage sets -usage and -wrap.
func withUsage(usage, wrap string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(usageStates, usage) {
			return fmt.Errorf("-usage must be none, normal, high or old, not %q", usage)
		}
		if !slices.Contains(wrapStates, wrap) {
			return fmt.Errorf("-wrap must be off, noline, on, edited or unusable, not %q", wrap)
		}
		m.usageStart, m.wrapStart = usage, wrap
		return nil
	}
}

// resetUsage gives the windows of the fixtures the numbers of -usage and times
// around now. The caller holds the lock.
func (m *mock) resetUsage(now time.Time) {
	m.usage = usageMock{wrap: m.wrapStart, line: m.wrapStart != "noline", plans: map[string]bool{}}
	if m.usage.wrap == "noline" {
		m.usage.wrap = "off"
	}
	if m.usageStart == "none" {
		m.state.Usage = nil
		return
	}
	// Codex's limits are read only with its switch on, so -usage turns it on.
	m.config.Config.Settings.Usage.Codex = true
	if m.design && m.usageStart == "normal" {
		return // the design's sample has its own numbers and times
	}

	windows := m.state.Usage // a copy of the fixture's
	if m.usageStart == "high" {
		// 90 and more is shown in another way, over 100 is possible, and Claude
		// can have a third window.
		high := map[string]int{"claude 5h": 96, "claude week": 90, "codex 5h": 89, "codex week": 100}
		for i, w := range windows {
			windows[i].Used = high[w.Agent+" "+w.Kind]
		}
		spend := model.UsageWindow{Agent: model.SourceClaude, Kind: "spend", Used: 104}
		windows = slices.Insert(windows, 2, spend)
	}
	age := usageAge
	if m.usageStart == "old" {
		age = oldUsage
	}
	ahead := map[string]time.Duration{"5h": 150 * time.Minute, "week": 75 * time.Hour, "spend": 240 * time.Hour}
	for i := range windows {
		windows[i].At = model.Ms(now.Add(-age))
		windows[i].ResetsAt = model.Ms(now.Add(ahead[windows[i].Kind]))
	}
	m.state.Usage = windows
}

// dropUsage forgets the windows of an agent. The caller holds the lock.
func (m *mock) dropUsage(agent string) {
	n := len(m.state.Usage)
	m.state.Usage = slices.DeleteFunc(m.state.Usage, func(w model.UsageWindow) bool { return w.Agent == agent })
	if len(m.state.Usage) != n {
		m.publish(true, false)
	}
}

func (m *mock) usageStatus(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	// The member that the program adds is a status line too.
	status := model.UsageStatus{Wrap: m.usage.wrap, Line: m.usage.line || m.usage.wrap == "on", Policy: m.policy}
	for _, window := range m.state.Usage {
		if window.Agent == model.SourceClaude {
			status.Windows = append(status.Windows, window)
		}
	}
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, status)
}

// wrapRefusal is what the program says of a status line it leaves alone. The
// caller holds the lock.
func (m *mock) wrapRefusal() (reply, bool) {
	switch m.usage.wrap {
	case "edited":
		return fail(model.ErrConflict, claudecli.ErrEdited.Error()), true
	case "unusable":
		return fail(model.ErrConflict, strings.TrimSuffix(claudecli.ErrUnusable.Error(), ".")), true
	}
	return reply{}, false
}

func (m *mock) usagePlan(http.ResponseWriter, *http.Request) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if refused, ok := m.wrapRefusal(); ok {
		return refused
	}
	before, old := "", ": no status line before"
	if m.usage.line {
		before, old = ownStatusLine, ownStatusLine
	}
	prefix := claudecli.StatusWrap("/Users/me/Library/Application Support/"+brand.Name+"/hook.hdr",
		m.config.Config.Settings.AdminPort).Prefix
	id := model.NewID("plan")
	m.usage.plans[id] = true
	return ok(model.UsagePlan{ID: id, Path: "~/.claude/settings.json", Before: before, After: prefix + old})
}

func (m *mock) usageInstall(_ *http.Request, req model.InstallRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.usage.plans[req.PlanID] {
		return fail(model.ErrConflict, "This is out of date. Show it again.")
	}
	m.usage.wrap = "on"
	return ok(model.InstallResponse{Backup: "~/.claude/settings.json.bak"})
}

func (m *mock) usageUninstall(http.ResponseWriter, *http.Request) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if refused, ok := m.wrapRefusal(); ok {
		return refused
	}
	removed := 0
	if m.usage.wrap == "on" {
		removed = 1
	}
	m.usage.wrap = "off"
	m.dropUsage(model.SourceClaude)
	return ok(model.UninstallResponse{Removed: removed})
}

// followSwitches takes in the two switches of a saved configuration, as the
// program does. old are the settings before. The caller holds the lock.
func (m *mock) followSwitches(old model.Settings) {
	set := m.config.Config.Settings
	if m.keep.Swap(set.Talk.Keep) != set.Talk.Keep {
		m.talk.Clear()
	}
	if old.Usage.Codex && !set.Usage.Codex {
		m.dropUsage(model.SourceCodex)
	}
	m.followPush(old)
}
