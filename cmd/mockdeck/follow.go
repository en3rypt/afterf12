package main

// Follow-ups to an agent: the stored reasons of -reasons and the sessions that
// wait for a stored prompt with -follow. No settings file is read or written.

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"deck/internal/model"
)

// The values of -follow.
var followStates = []string{"on", "off", "gone"}

// mockReasons are the twelve of the design's page of reasons, as many as can be
// stored; -reasons 3 takes the first three, the examples of the editor.
var mockReasons = []string{
	"Explain first what this does and why.",
	"Find a way that changes fewer files.",
	"Don't install anything new.",
	"Use the tools that are already in the project.",
	"Do it in a branch of its own.",
	"Show me the plan first.",
	"Leave the tests as they are.",
	"Not now. Finish the current task first.",
	"Ask again with a smaller command.",
	"Do not touch files outside this folder.",
	"Do not delete anything.",
	"Write down what you found and stop.",
}

// withFollow sets -follow and -reasons.
func withFollow(follow string, reasons int) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(followStates, follow) {
			return fmt.Errorf("-follow must be on, off or gone, not %q", follow)
		}
		if reasons != 0 && reasons != 3 && reasons != model.MaxReasons {
			return fmt.Errorf("-reasons must be 0, 3 or 12, not %d", reasons)
		}
		m.followStart, m.followGone, m.reasonsStart = follow != "off", follow == "gone", reasons
		return nil
	}
}

// resetFollow gives the configuration the reasons of -reasons and takes the
// waiting hook out. The caller holds the lock.
func (m *mock) resetFollow() {
	m.followHook, m.followPlans = false, map[string]bool{}
	if m.reasonsStart == 0 {
		return
	}
	var reasons model.List[model.Reason]
	for i, text := range mockReasons[:m.reasonsStart] {
		reasons = append(reasons, model.Reason{ID: fmt.Sprintf("rs_%d", i+1), Text: text})
	}
	m.config.Config.Reasons = reasons
}

// reason reports whether a reason with the ID is stored. The caller holds the
// lock.
func (m *mock) reason(id string) bool {
	return slices.ContainsFunc(m.config.Config.Reasons, func(r model.Reason) bool { return r.ID == id })
}

// reasonProblem says what the program would say of the stored reasons, if
// anything.
func reasonProblem(reasons []model.Reason) (where, message string) {
	if len(reasons) > model.MaxReasons {
		return "reasons", "Too many"
	}
	for i, r := range reasons {
		where = fmt.Sprintf("reasons[%d].text", i)
		switch {
		case strings.TrimSpace(r.Text) == "":
			return where, "Enter the text"
		case utf8.RuneCountInString(r.Text) > 200:
			return where, "Too long"
		case strings.ContainsAny(r.Text, "\n\r"):
			return where, "Use one line"
		}
	}
	return "", ""
}

// waits reports whether a session waits for a stored prompt: with -follow on or
// gone, every finished one of Claude's. The session is one as it is sent.
func (m *mock) waits(s model.Session) bool {
	finished := s.Status == model.StDone || s.Status == model.StIdle || s.Status == model.StFailed
	return m.followStart && s.Source != model.SourceCodex && finished
}

// followUp is the operation "follow". The session works on the prompt for a
// while and then waits again. The caller holds the lock.
func (m *mock) followUp(req model.SessionRequest) reply {
	if !req.Held {
		return fail(model.ErrHold, "Hold to send")
	}
	prompts := m.config.Config.Prompts
	i := slices.IndexFunc(prompts, func(p model.Prompt) bool { return p.ID == req.PromptID })
	if i < 0 {
		return fail(model.ErrNotFound, "This prompt no longer exists")
	}
	if prompts[i].Off {
		return switchedOff
	}
	if strings.TrimSpace(prompts[i].Text) == "" {
		return fail(model.ErrInvalid, "Enter the prompt")
	}
	state, _ := m.snapshot()
	if !slices.ContainsFunc(state.Sessions, func(s model.Session) bool { return s.ID == req.SessionID && s.CanFollow }) {
		return fail(model.ErrConflict, "This session isn't waiting any more")
	}
	if m.followGone { // it was typed into at the computer just before
		m.session(req.SessionID).Status = model.StBusy
		m.publish(true, false)
		return fail(model.ErrConflict, "This session isn't waiting any more")
	}
	m.hear(req.SessionID, prompt(prompts[i].Text))
	m.session(req.SessionID).Status = model.StBusy
	m.publish(true, false)
	gen := m.gen
	time.AfterFunc(followTime, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if s := m.session(req.SessionID); s != nil && gen == m.gen && s.Status == model.StBusy {
			s.Status = model.StDone
			m.publish(true, false)
		}
	})
	return done
}
