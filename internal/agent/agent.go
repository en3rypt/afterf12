// Package agent holds what coding agents ask for until it is answered on a
// phone, at the computer or not at all. An Adapter reads one agent's hooks and
// writes its replies.
package agent

import (
	"crypto/sha256"
	"net/http"

	"deck/internal/model"
)

// HoldOff is what Options.Hold returns to leave every permission request of an
// agent to the computer. It is not a value of the configuration.
const HoldOff = "off"

// EvReleased is the name of the Event sent when a permission request goes back
// to the computer. It is not a hook.
const EvReleased = "Released"

// Event is one hook event.
type Event struct {
	// Source is set by the Broker from the address of the hook, and a
	// SessionID fits it: see HandleHook. Name is a hook event name or
	// EvReleased.
	Source, SessionID, Cwd, Name, AgentID, Entry string
	Pid                                          int
	Detail                                       string // notification type, error or reason
	Background                                   bool
	Test                                         *TestRun // the test command that just ran, if its result is known
	Edited                                       bool     // the agent has edited files
	Pushed                                       bool     // the agent seems to have pushed or changed a pull request
	Said                                         []Said   // for the conversation; nil if there is nothing
	Transcript                                   string   // Codex only
}

// Said is one thing a hook says about the conversation of its session.
type Said struct {
	Kind, Word, Text string
	OK               bool
}

// TestRun is the result of one test command: the name to show, never the
// command, and whether it passed.
type TestRun struct {
	Name string
	OK   bool
}

// Can says what an agent is able to do.
type Can struct{ Always, Stop, Race bool } // Stop: a running session, and "deny and stop"

// Request is a permission request that can be shown, and the replies to it.
type Request struct {
	Approval model.Approval // without ID, source, stop, session, project and times
	Allow    func() []byte
	Always   func(index int) ([]byte, bool)
	Answer   func(answers map[string]string) ([]byte, bool)
	Deny     func(message string, stop bool) []byte // "" = the adapter's own text
}

// Call is one hook call as an Adapter has read it.
type Call struct {
	Event Event
	Tool  string
	Hash  [sha256.Size]byte // identifies the tool call
	Race  bool              // held in race mode whatever the setting says
	// Request is nil if this is no permission request, or one to give back at once.
	Request func(name, project string) (Request, bool)
}

// Adapter reads the hooks of one agent and writes what that agent understands.
type Adapter interface {
	Source() string
	Can() Can
	Parse(event string, body []byte, h http.Header) (Call, bool) // false: 400
	StopReply(after bool) []byte                                 // nil if it can't stop
}
