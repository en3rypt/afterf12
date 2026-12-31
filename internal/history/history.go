// Package history keeps what was changed lately in a configuration. It only
// calculates: it touches no file and has no clock of its own.
package history

import (
	"encoding/json"
	"slices"
	"time"

	"deck/internal/model"
)

// Version is the version of the file of a Log.
const Version = 1

const (
	maxAge     = 30 * 24 * time.Hour
	maxEntries = 200
	maxBytes   = 2 << 20     // of the Log as JSON
	maxConfig  = 1 << 20     // a larger configuration gets no history
	joinWithin = time.Minute // saves of one thing that follow this closely are one entry
)

// A Log is what was changed lately: the pages as they were before each change, and
// the whole configuration as it was before the last one.
type Log struct {
	Version int               `json:"version"` // 1
	Config  int               `json:"config"`  // model.ConfigVersion of what it holds
	Entries model.List[Entry] `json:"entries"` // newest first
	// Previous is the configuration before Entries[0]. It is nil if there is
	// none to go back to.
	Previous json.RawMessage `json:"previous,omitempty"`
}

// Entry is one change, or several of one thing that followed closely.
type Entry struct {
	ID    string             `json:"id"`    // "h_…"
	From  int64              `json:"from"`  // the first save that belongs to it, ms
	At    int64              `json:"at"`    // the last one
	What  model.List[string] `json:"what"`  // sentences, at most 4, then how many more
	Pages model.List[Before] `json:"pages"` // the pages it changed, as they were
	// only is the one thing it is about, "" for several. It is not stored: a
	// save after a restart starts an entry of its own.
	only string
}

// Before is a page as it was before a change.
type Before struct {
	Profile string      `json:"profile"` // ID
	Page    string      `json:"page"`    // ID
	Name    string      `json:"name"`    // of the page, as it was
	Was     *model.Page `json:"was"`     // nil if the page was made by this change
}

// Note records that before became after. what, if not empty, is what the change
// is called, in place of what it did; such an entry is joined by no other. A save
// that changes nothing that can be seen is not noted.
func (l *Log) Note(before, after model.Config, what string, now time.Time) {
	l.Version, l.Config = Version, model.ConfigVersion
	was := encode(before)
	if len(was) > maxConfig || len(encode(after)) > maxConfig {
		l.Entries, l.Previous = nil, nil
		return
	}
	says, pages, only := Changes(before, after)
	if len(says) == 0 {
		return
	}
	switch {
	case what != "":
		says, only = []string{what}, ""
	case l.join(after, only, now):
		l.Trim(now)
		return
	}
	at := model.Ms(now)
	entry := Entry{ID: model.NewID("h"), From: at, At: at, What: says, Pages: pages, only: only}
	l.Entries = append(model.List[Entry]{entry}, l.Entries...)
	l.Previous = was
	l.Trim(now)
}

// join adds a save to the newest entry, if both are about the same one thing and
// close in time, and reports whether it did. What the entry says is worked out
// anew from before its first save, so a change that was undone leaves no entry.
func (l *Log) join(after model.Config, only string, now time.Time) bool {
	if only == "" || len(l.Entries) == 0 || l.Previous == nil {
		return false
	}
	e := &l.Entries[0]
	if e.only != only || model.Ms(now)-e.At >= joinWithin.Milliseconds() {
		return false
	}
	var first model.Config
	if json.Unmarshal(l.Previous, &first) != nil {
		return false
	}
	says, pages, _ := Changes(first, after)
	if len(says) == 0 {
		// The older entries stay, but what was before them is not kept.
		l.Entries, l.Previous = l.Entries[1:], nil
		return true
	}
	e.At, e.What, e.Pages = model.Ms(now), says, pages
	return true
}

// Trim forgets what is too old or too much, the oldest first.
func (l *Log) Trim(now time.Time) {
	var newest string
	if len(l.Entries) > 0 {
		newest = l.Entries[0].ID
	}
	oldest := model.Ms(now.Add(-maxAge))
	l.Entries = slices.DeleteFunc(l.Entries, func(e Entry) bool { return e.At < oldest })
	l.Entries = l.Entries[:min(len(l.Entries), maxEntries)]
	// Previous belongs to the newest entry and goes with it.
	if len(l.Entries) == 0 || l.Entries[0].ID != newest {
		l.Previous = nil
	}

	head := *l
	head.Entries = nil
	size := len(encode(head))
	for i, e := range l.Entries {
		if size += len(encode(e)) + 1; size > maxBytes { // one for the comma
			l.Entries = l.Entries[:i]
			break
		}
	}
	if len(l.Entries) == 0 {
		l.Previous = nil
	}
}

// encode returns v as JSON. What it is given always can be.
func encode(v any) []byte {
	data, _ := json.Marshal(v)
	return data
}
