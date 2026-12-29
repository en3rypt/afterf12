// Package talk keeps the conversations of the sessions, as the agents' hooks tell
// them. They are in memory only, and only while keeping is on. It writes no file
// and no log.
package talk

import (
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"deck/internal/agent"
	"deck/internal/model"
)

const (
	maxText     = 8192      // bytes of a prompt, an answer or an error
	maxLine     = 512       // bytes of a tool's line
	maxEntries  = 50        // of a session
	keptTools   = 25        // with more of them in a full session, a tool goes first
	maxSession  = 256 << 10 // bytes of the texts of a session
	maxAll      = 8 << 20   // bytes of the texts of all of them
	maxSessions = 256       // of which the quietest goes
	silence     = 12 * time.Hour
)

// The kinds of model.TalkEntry.
const (
	kindPrompt = "prompt"
	kindAnswer = "answer"
	kindTool   = "tool"
	kindError  = "error"
	kindStop   = "stop"
)

type session struct {
	last    time.Time // latest event
	entries []model.TalkEntry
	bytes   int // of their texts
}

// Log holds the conversations.
type Log struct {
	keep func() bool

	mu       sync.Mutex
	since    int64 // when keeping began; 0 while it is off
	n        int64 // of the next entry
	sessions map[string]*session
	bytes    int // of all texts
}

// New returns an empty Log. keep says whether keeping is on. It is called while
// the Log is locked, so it must not wait for a caller of the Log.
func New(keep func() bool) *Log {
	l := &Log{keep: keep, n: model.Ms(time.Now()), sessions: map[string]*session{}}
	l.on()
	return l
}

// on reports whether keeping is on. While it is off nothing is held. The caller
// holds l.mu.
func (l *Log) on() bool {
	switch {
	case !l.keep():
		l.wipe()
		return false
	case l.since == 0:
		l.since = model.Ms(time.Now())
	}
	return true
}

func (l *Log) wipe() {
	l.sessions, l.bytes, l.since = map[string]*session{}, 0, 0
}

// Clear forgets every conversation. It is for switching keeping off, after the
// switch has changed.
func (l *Log) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wipe()
	l.on()
}

// Event takes what a hook event says about the conversation of its session.
func (l *Log) Event(e agent.Event) {
	if e.SessionID == "" {
		return
	}
	var add []model.TalkEntry
	// What has an agent ID belongs to a subagent. A released request is no hook
	// of its own.
	if e.AgentID == "" && e.Name != agent.EvReleased {
		for _, said := range e.Said {
			if entry, ok := entryOf(said); ok {
				add = append(add, entry)
			}
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.on() {
		return
	}
	now := time.Now()
	l.expire(now)
	if e.Name == "SessionEnd" && e.AgentID == "" {
		l.remove(e.SessionID)
		return
	}
	s := l.sessions[e.SessionID]
	if s == nil {
		if len(add) == 0 {
			return
		}
		s = &session{}
		l.sessions[e.SessionID] = s
	}
	s.last = now
	for _, entry := range add {
		entry.N, entry.At = l.n, model.Ms(now)
		l.n++
		s.entries = append(s.entries, entry)
		s.bytes += size(entry)
		l.bytes += size(entry)
	}
	for len(s.entries) > maxEntries || s.bytes > maxSession {
		l.drop(s)
	}
	for l.bytes > maxAll || len(l.sessions) > maxSessions {
		l.remove(l.quietest(e.SessionID))
	}
}

// View returns the entries of a session with a number above after.
func (l *Log) View(session string, after int64) model.TalkView {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.on() {
		return model.TalkView{}
	}
	l.expire(time.Now())
	view := model.TalkView{Kept: true, Since: l.since}
	if s := l.sessions[session]; s != nil {
		for _, entry := range s.entries {
			if entry.N > after {
				view.Entries = append(view.Entries, entry)
			}
		}
	}
	return view
}

// expire removes the sessions that have been silent too long.
func (l *Log) expire(now time.Time) {
	for id, s := range l.sessions {
		if now.Sub(s.last) >= silence {
			l.remove(id)
		}
	}
}

func (l *Log) remove(id string) {
	if s := l.sessions[id]; s != nil {
		l.bytes -= s.bytes
		delete(l.sessions, id)
	}
}

// quietest returns the session silent for longest, which is never except.
func (l *Log) quietest(except string) string {
	var id string
	var oldest time.Time
	for k, s := range l.sessions {
		if k != except && (oldest.IsZero() || s.last.Before(oldest)) {
			id, oldest = k, s.last
		}
	}
	return id
}

// drop takes one entry out of a full session: the oldest tool while there are
// many, else the oldest entry.
func (l *Log) drop(s *session) {
	tools, first := 0, -1
	for i, entry := range s.entries {
		if entry.Kind == kindTool {
			tools++
			if first < 0 {
				first = i
			}
		}
	}
	at := 0
	if tools > keptTools {
		at = first
	}
	n := size(s.entries[at])
	s.bytes -= n
	l.bytes -= n
	s.entries = slices.Delete(s.entries, at, at+1)
}

func size(e model.TalkEntry) int { return len(e.Word) + len(e.Text) }

// entryOf makes an entry, without its number and time. It makes none of a prompt,
// an answer or an error without text.
func entryOf(said agent.Said) (model.TalkEntry, bool) {
	e := model.TalkEntry{Kind: said.Kind, OK: said.OK}
	limit := maxText
	switch said.Kind {
	case kindPrompt, kindAnswer, kindError:
		if strings.TrimSpace(said.Text) == "" {
			return e, false
		}
	case kindTool:
		limit = maxLine
		e.Word, _ = short(said.Word, maxLine)
	case kindStop:
		return e, true // it has no text
	default:
		return e, false
	}
	e.Text, e.Cut = short(said.Text, limit)
	return e, true
}

// short returns s with its hidden characters written out, at most limit bytes of
// it and only whole characters, and whether something was cut.
func short(s string, limit int) (string, bool) {
	cut := false
	// Visible makes nothing shorter, so what lies further on can't show. This
	// spares the work for a very long text.
	if most := limit + utf8.UTFMax; len(s) > most {
		s, cut = s[:most], true
	}
	s = agent.Visible(s)
	if len(s) > limit {
		n := limit
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s, cut = s[:n], true
	}
	return strings.Clone(s), cut // not the whole text's memory
}
