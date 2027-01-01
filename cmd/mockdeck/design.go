package main

// The sample of the design's pages (-deck design), and the flags that say what
// the deck shows at the start: -now, -calm, -waits and -look.

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"deck/internal/model"
)

// designDay is the day of the design's sample, on which -now sets the time.
const designDay = "2026-12-30"

// The values of -deck, -waits and -look. "" is as the fixtures have it.
var (
	deckStates  = []string{"full", "design"}
	waitsStates = []string{"", "computer"}
	lookStates  = []string{"", "tide", model.ThemeGraphite, model.ThemeMono, model.StyleContrast}
)

// calmFlag is -calm, which stands alone or is -calm=first.
type calmFlag string

func (c *calmFlag) String() string { return string(*c) }

// IsBoolFlag lets -calm stand alone.
func (c *calmFlag) IsBoolFlag() bool { return true }

func (c *calmFlag) Set(value string) error {
	switch value {
	case "true":
		*c = "on"
	case "false":
		*c = ""
	case "first":
		*c = "first"
	default:
		return errors.New("write -calm or -calm=first")
	}
	return nil
}

// withDeck sets -deck. The design's sample lies in the folder design of dir. The
// requests of the triggers stay those of the fixtures.
func withDeck(deck, dir string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(deckStates, deck) {
			return fmt.Errorf("-deck must be %s, not %q", strings.Join(deckStates, " or "), deck)
		}
		if deck != "design" {
			return nil
		}
		fx := &fixtures{tools: m.fx.tools, asks: m.fx.asks}
		err := readFixtures(filepath.Join(dir, "design"), map[string]any{
			"hello": &fx.hello, "state": &fx.state, "approvals": &fx.approvals, "config": &fx.config,
		})
		if err != nil {
			return err
		}
		m.fx, m.design = fx, true
		return nil
	}
}

// withNow sets -now.
func withNow(clock string) func(*mock) error {
	return func(m *mock) error {
		if clock == "" {
			return nil
		}
		at, err := time.ParseInLocation("2006-01-02 15:04", designDay+" "+clock, time.Local)
		if err != nil {
			return fmt.Errorf("-now must be a time such as 16:32, not %q", clock)
		}
		m.shift, m.started = time.Until(at), model.Ms(at)
		return nil
	}
}

// now is the time the mock says it is. It runs on from that of -now.
func (m *mock) now() time.Time { return time.Now().Add(m.shift) }

// withStart sets -calm, -waits and -look.
func withStart(calm calmFlag, waits, look string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(waitsStates, waits) {
			return fmt.Errorf("-waits must be computer, not %q", waits)
		}
		if !slices.Contains(lookStates, look) {
			return fmt.Errorf("-look must be %s, not %q", strings.Join(lookStates[1:], ", "), look)
		}
		m.calmStart, m.waitsStart, m.lookStart = string(calm), waits, look
		return nil
	}
}

// resetLook puts the look of -look into the configuration. The caller holds the
// lock.
func (m *mock) resetLook() {
	look := &m.config.Config.Settings.Look
	switch m.lookStart {
	case "":
	case model.StyleContrast:
		look.Style = model.StyleContrast
	default:
		look.Theme = m.lookStart
	}
}

// rebase moves the times of the design's sample, which are written around the
// time of its hello, to around now. The caller holds the lock.
func (m *mock) rebase(now time.Time) {
	if !m.design {
		return
	}
	by := model.Ms(now) - m.fx.hello.Now
	move := func(times ...*int64) {
		for _, at := range times {
			*at += by
		}
	}
	for i := range m.state.Sessions {
		s := &m.state.Sessions[i]
		move(&s.StartedAt, &s.Since)
		if s.Repo != nil {
			move(&s.Repo.At)
			if s.Repo.PR != nil {
				move(&s.Repo.PR.At)
			}
		}
	}
	for i := range m.state.Runs {
		move(&m.state.Runs[i].EndedAt)
	}
	for i := range m.state.Usage {
		move(&m.state.Usage[i].At, &m.state.Usage[i].ResetsAt)
	}
	for i := range m.approvals.Items {
		move(&m.approvals.Items[i].CreatedAt, &m.approvals.Items[i].ExpiresAt)
	}
}

// designRepos is the Git status that the design's sample gives its sessions.
func designRepos(sessions []model.Session) map[string]gitSession {
	repos := map[string]gitSession{}
	for _, s := range sessions {
		if s.Repo != nil {
			repos[s.ID] = gitSession{repo: s.Repo, test: s.Test, title: "Move the sessions table to the new schema"}
		}
	}
	return repos
}

// resetOpening applies -calm and -waits, starts the time of the requests and
// notes since when each session has its status. It is the last part of a reset.
// The caller holds the lock.
func (m *mock) resetOpening(now time.Time) {
	if m.calmStart != "" || m.waitsStart != "" {
		m.approvals.Items = nil
		for i, s := range m.state.Sessions {
			if s.Status == model.StWaiting && m.waitsStart == "" {
				m.state.Sessions[i].Status = model.StBusy
			}
		}
	}
	// The design's card names a session that its board does not have.
	if m.design && m.waitsStart == "computer" {
		m.state.Sessions = append(m.state.Sessions, model.Session{
			ID: "s_5", Source: model.SourceClaude, Slot: 5, Name: "docs", Project: "docs", In: "docs",
			Kind: "interactive", Status: model.StWaiting,
			StartedAt: model.Ms(now.Add(-15 * time.Minute)), Since: model.Ms(now.Add(-3 * time.Minute)),
		})
	}
	for _, a := range m.approvals.Items {
		m.expireLater(a.ID, time.UnixMilli(a.ExpiresAt).Sub(now))
	}
	for _, s := range m.state.Sessions {
		if s.Since != 0 {
			m.since[s.ID] = stamped{s.Status, s.Since}
		}
	}
	m.snapshot() // which notes the others
}

// stamped is a status and when a session came into it, in ms.
type stamped struct {
	status string
	at     int64
}

// stamp gives each session the time it came into its status, as the program
// does. The caller holds the lock.
func (m *mock) stamp(sessions []model.Session) {
	for i := range sessions {
		s := &sessions[i]
		was, seen := m.since[s.ID]
		if was.status != s.Status {
			at := model.Ms(m.now())
			// A session first seen at work has worked since it started.
			if !seen && s.Status == model.StBusy {
				at = s.StartedAt
			}
			was = stamped{s.Status, at}
			m.since[s.ID] = was
		}
		s.Since = was.at
	}
}
