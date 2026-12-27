package actions

// Stored prompts and their sending to a session that waits, spec 65.3.

import (
	"slices"
	"strings"

	"deck/internal/agent"
	"deck/internal/model"
)

// followIntro is what Claude reads before a prompt that is sent to it. It states
// facts, because a text that reads like a command of the system may be shown to
// the user instead of being followed.
const followIntro = "The user of this session sent a follow-up from their own phone. " +
	"It is a prompt that they wrote and stored on this computer:\n\n"

var errNotWaiting = &Error{model.ErrConflict, "This session isn't waiting any more"}

// Follower sends a text to a session that waits for one, *follow.Waiters. It
// reports false if the session doesn't wait.
type Follower interface {
	Send(session, text string) bool
}

// Talk takes what is said in a session, *talk.Log.
type Talk interface {
	Event(agent.Event)
}

// prompt returns the text of the stored prompt with the ID, unless it is
// switched off.
func (a *Actions) prompt(id string) (string, error) {
	config, _ := a.d.Store.Config()
	i := slices.IndexFunc(config.Prompts, func(p model.Prompt) bool { return p.ID == id })
	if i < 0 {
		return "", &Error{model.ErrNotFound, "This prompt no longer exists"}
	}
	if config.Prompts[i].Off {
		return "", ErrOff
	}
	return config.Prompts[i].Text, nil
}

// follow sends the stored prompt to the session, and adds it to the session's
// conversation.
func (a *Actions) follow(sessionID, promptID string) error {
	text, err := a.prompt(promptID)
	if err != nil {
		return err
	}
	// A prompt of only blanks may be stored, but says nothing.
	if strings.TrimSpace(text) == "" {
		return errNoPrompt
	}
	if a.d.Follow == nil || !a.d.Follow.Send(sessionID, followIntro+text) {
		return errNotWaiting
	}
	if a.d.Talk != nil {
		a.d.Talk.Event(agent.Event{SessionID: sessionID, Name: "UserPromptSubmit",
			Said: []agent.Said{{Kind: "prompt", Text: text}}})
	}
	return nil
}
