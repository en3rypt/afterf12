// Package usage keeps the limits of the agents' plans: Claude's from the input of
// its status line, Codex's from the end of its session file. It keeps them in
// memory only and never logs a number, a path or a text of either.
package usage

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"deck/internal/agent"
	"deck/internal/model"
)

// Options is what a Table needs. Every function must be safe to call from any
// goroutine. Only Run calls them.
type Options struct {
	// CodexDir is the Codex folder as a full path, or "" if no file of it may be
	// read: in developer mode that includes the user's own.
	CodexDir func() string
	CodexOn  func() bool // the user wants Codex's limits
	OnChange func()      // what Windows returns has changed, or is newer
	Log      *slog.Logger
}

const (
	maxUsed      = 1000                 // percent
	maxAhead     = 400 * 24 * time.Hour // from now to a reset
	reannounce   = 5 * time.Minute      // OnChange for unchanged values, so they don't look old
	stopDelay    = time.Second          // from Codex's Stop to reading its file
	toolGap      = 30 * time.Second     // between two reads after a tool of one session
	lookAgain    = time.Minute          // timers stand still while the computer sleeps
	sameReset    = time.Minute          // two resets this close are the same one
	maxSessions  = 512
	maxSessionID = 128 // bytes of Claude's that are told apart
)

// The kinds of model.UsageWindow.
const (
	kind5h    = "5h"
	kindDay   = "day"
	kindWeek  = "week"
	kindMonth = "month"
	kindSpend = "spend"
	kindOther = "other"
)

type window struct {
	model.UsageWindow
	minutes float64 // its length, for the order
}

// claudeWindows are the windows of the status line's input.
var claudeWindows = [...]struct {
	field, kind string
	minutes     float64
}{
	{"five_hour", kind5h, 300},
	{"seven_day", kindWeek, 10080},
	{"spend_limit", kindSpend, math.MaxFloat64}, // it has no length: last
}

// num is a number that may be missing.
type num struct {
	v  float64
	ok bool
}

// status is what the last new reading of a Claude session said.
type status struct {
	seen     time.Time // latest reading, new or not
	duration num       // cost.total_api_duration_ms
	numbers  [2 * len(claudeWindows)]num
}

// Table holds the known limits.
type Table struct {
	o    Options
	wake chan struct{}
	open func(*os.Root, string) (*os.File, error) // tests change this

	mu      sync.Mutex
	windows map[string][]window // by agent, the shorter window first
	told    map[string]int64    // by agent: At at the last OnChange
	changed bool                // OnChange is due
	claude  map[string]*status  // by session_id
	codex   map[string]*reading // by session ID
	codexAt int64               // of the line Codex's windows are from
	cleared uint64              // counts Clear of Codex
}

// New returns an empty Table. It reads no file and calls nothing until Run.
func New(o Options) *Table {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Table{
		o: o, wake: make(chan struct{}, 1), open: (*os.Root).Open,
		windows: map[string][]window{}, told: map[string]int64{},
		claude: map[string]*status{}, codex: map[string]*reading{},
	}
}

func (t *Table) signal() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// Claude takes one input of the status line. What it can't read changes nothing.
func (t *Table) Claude(body []byte) {
	top := object(body)
	limits := object(top["rate_limits"])
	if limits == nil {
		return // a session with an API key has none
	}
	now := time.Now()
	at := model.Ms(now)
	var numbers [2 * len(claudeWindows)]num
	var list []window
	for i, c := range claudeWindows {
		members := object(limits[c.field])
		used, resets := number(members["used_percentage"]), number(members["resets_at"])
		numbers[2*i], numbers[2*i+1] = used, resets
		if !usable(used, resets, now) {
			continue
		}
		list = append(list, window{model.UsageWindow{
			Agent: model.SourceClaude, Kind: c.kind, Used: int(math.Round(used.v)),
			ResetsAt: int64(resets.v * 1000), At: at,
		}, c.minutes})
	}
	duration := number(object(top["cost"])["total_api_duration_ms"])
	id := text(top["session_id"])
	id = strings.Clone(id[:min(len(id), maxSessionID)])

	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.claude[id]
	known := s != nil
	if !known {
		if len(t.claude) >= maxSessions {
			t.dropOldest()
		}
		s = &status{}
		t.claude[id] = s
	}
	s.seen = now
	// An idle session repeats old numbers.
	if known && (duration.ok && duration == s.duration || !duration.ok && numbers == s.numbers) {
		return
	}
	s.duration, s.numbers = duration, numbers
	// A session heard for the first time may be idle: then it is only remembered.
	if !known && !t.newer(list, at) {
		return
	}
	t.replace(model.SourceClaude, list, at)
	t.signal()
}

// newer reports whether list, the first reading of a Claude session, can be newer
// than what is known at now: use only rises until a reset. One window must say so
// and none may say otherwise; a window that list lacks says nothing. The caller
// holds t.mu.
func (t *Table) newer(list []window, now int64) bool {
	held := map[string]model.UsageWindow{} // by kind
	for _, w := range t.windows[model.SourceClaude] {
		if w.ResetsAt > now {
			held[w.Kind] = w.UsageWindow
		}
	}
	if len(held) == 0 {
		return true
	}
	says := false
	for _, w := range list {
		h, ok := held[w.Kind]
		later, same := w.ResetsAt-h.ResetsAt, sameReset.Milliseconds()
		switch {
		case !ok || later > same:
			says = true
		case later < -same || w.Used < h.Used:
			return false
		case w.Used > h.Used:
			says = true
		}
	}
	return says
}

// dropOldest forgets the Claude session silent for longest. The caller holds
// t.mu.
func (t *Table) dropOldest() {
	var id string
	var oldest time.Time
	for k, s := range t.claude {
		if oldest.IsZero() || s.seen.Before(oldest) {
			id, oldest = k, s.seen
		}
	}
	delete(t.claude, id)
}

// usable reports whether a window with these numbers is taken.
func usable(used, resets num, now time.Time) bool {
	if !used.ok || !resets.ok || used.v < 0 || used.v > maxUsed {
		return false
	}
	ahead := resets.v - float64(now.UnixMilli())/1000
	return ahead > 0 && ahead <= maxAhead.Seconds()
}

// replace takes list, read at at, as all windows of the agent. The caller holds
// t.mu.
func (t *Table) replace(agent string, list []window, at int64) {
	slices.SortStableFunc(list, func(a, b window) int { return cmp.Compare(a.minutes, b.minutes) })
	same := slices.EqualFunc(t.windows[agent], list, func(a, b window) bool {
		a.At, b.At = 0, 0
		return a == b
	})
	t.windows[agent] = list
	if !same || len(list) > 0 && at-t.told[agent] >= reannounce.Milliseconds() {
		t.told[agent], t.changed = at, true
	}
}

// Windows returns the windows that have not been reset yet: by agent, then the
// shorter window first.
func (t *Table) Windows() []model.UsageWindow {
	now := model.Ms(time.Now())
	var out []model.UsageWindow
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, source := range []string{model.SourceClaude, model.SourceCodex} {
		for _, w := range t.windows[source] {
			if w.ResetsAt > now {
				out = append(out, w.UsageWindow)
			}
		}
	}
	return out
}

// Clear forgets the windows of an agent. It is for turning its limits off.
func (t *Table) Clear(agent string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.windows[agent]) > 0 {
		t.changed = true
	}
	delete(t.windows, agent)
	delete(t.told, agent)
	// Claude's sessions are remembered, or an idle one would bring old numbers back.
	if agent == model.SourceCodex {
		t.cleared++
		t.codexAt = 0
		clear(t.codex)
	}
	t.signal()
}

// Run reads Codex's files when they are due and calls OnChange, until ctx ends.
// It reads one file at a time.
func (t *Table) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.wake:
		case <-timer.C:
		}
		if session, path, ok := t.due(); ok {
			t.readCodex(session, path)
		}
		next, changed := t.sweep()
		if changed && t.o.OnChange != nil {
			t.o.OnChange()
		}
		if next.IsZero() {
			timer.Stop()
		} else {
			timer.Reset(time.Until(next))
		}
	}
}

// sweep drops the windows that have been reset and the reads that are done. It
// returns when to look again, zero meaning only when woken, and whether OnChange
// is due.
func (t *Table) sweep() (next time.Time, changed bool) {
	now := time.Now()
	ms := model.Ms(now)
	soonest := func(at time.Time) {
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for source, list := range t.windows {
		n := len(list)
		list = slices.DeleteFunc(list, func(w window) bool { return w.ResetsAt <= ms })
		t.windows[source] = list
		t.changed = t.changed || len(list) != n
		for _, w := range list {
			soonest(time.UnixMilli(w.ResetsAt))
			soonest(now.Add(lookAgain))
		}
	}
	for id, r := range t.codex {
		switch {
		case !r.due.IsZero():
			soonest(r.due)
		case now.Sub(r.tool) >= toolGap:
			delete(t.codex, id)
		}
	}
	changed, t.changed = t.changed, false
	return next, changed
}

// object returns the members of a JSON object, or nil if raw is none.
func object(raw []byte) map[string]json.RawMessage {
	var members map[string]json.RawMessage
	if json.Unmarshal(raw, &members) != nil {
		return nil
	}
	return members
}

func number(raw []byte) num {
	var v *float64 // stays nil for null
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return num{}
	}
	return num{*v, true}
}

// text returns a JSON string, or "" if raw is none.
func text(raw []byte) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// Event notes that a Codex session's file is to be read. It never blocks.
func (t *Table) Event(e agent.Event) {
	if e.Source != model.SourceCodex || e.Transcript == "" {
		return
	}
	stop := e.Name == "Stop"
	if !stop && e.Name != "PostToolUse" {
		return
	}
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.codex[e.SessionID]
	if r == nil {
		if len(t.codex) >= maxSessions {
			return
		}
		r = &reading{}
		t.codex[e.SessionID] = r
	}
	switch {
	case stop:
		r.due = now.Add(stopDelay)
	case !r.due.IsZero(): // a read is coming anyway
	case now.Sub(r.tool) >= toolGap:
		r.due, r.tool = now, now
	default:
		return
	}
	r.path = e.Transcript
	t.signal()
}
