// Package sessions keeps the table of agent sessions that the phone shows: it
// merges hook events, Claude's roster and the pending approvals, and gives every
// session a slot that it keeps for life.
//
// The ID of a session says which agent it belongs to: Claude's hold no "/", and
// those of any other agent start with "<source>/" (agent.Broker checks it). The
// roster, the rule for a session that is missing in it and the takeover of a
// slot by process are Claude's alone.
package sessions

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/model"
)

// Roster states.
const (
	rosterOff         = "off" // never polled
	rosterOK          = "ok"
	rosterUnavailable = "unavailable"
)

// Kinds of session.
const (
	kindInteractive = "interactive"
	kindBackground  = "background"
)

const (
	doneLimit    = 30 * time.Minute // done status, and finished background sessions
	silenceLimit = 10 * time.Minute // without a good roster
	eventLimit   = 2 * time.Hour    // without events, before a session with no roster goes
	idleAfter    = 5 * time.Second  // without events, before a roster "idle" ends busy
	stopTTL      = 10 * time.Minute // the life of the broker's stop flag
	staleRoster  = 5 * time.Second  // a roster read before a session ended may still list it
	answerAfter  = 5 * time.Second  // after a mark, before a roster "busy" or "idle" ends the wait
	oldAge       = 12 * time.Hour   // age at which a session first seen finished is not shown
	maxMisses    = 2                // rosters in a row without a session
	noSlot       = -1
)

// Info is what the program needs to act on a session.
type Info struct {
	ID, ShortID, Cwd, Name, Kind string
	PID                          int
	Slot                         int
}

// Source names the agent of the session.
func (i Info) Source() string { return sourceOf(i.ID) }

// record is one session the table knows, listed or not.
type record struct {
	id, cwd   string
	source    string // the agent
	number    int    // its place among that agent's sessions in one folder, from 1; not Claude
	numbered  string // the folder that number was given for
	pid       int
	slot      int // noSlot while not listed
	startedAt int64

	entry     claudecli.Entry // the last roster entry, if hasEntry
	hasEntry  bool
	present   bool      // in the last good roster
	entrySeq  uint64    // when entry was taken in
	misses    int       // good rosters in a row without this session
	doneSince time.Time // when the roster first said done or failed
	workingAt time.Time // when the roster state last became working or blocked

	seenAt    time.Time // last event or roster listing
	eventAt   time.Time // last event
	eventSeq  uint64    // orders events against rosters
	statusSeq uint64    // the roster's status and state count only if entrySeq is later

	busy      bool      // a prompt or tool started and has not ended
	notified  bool      // waiting at the computer, from a Notification
	handed    bool      // waiting at the computer, for a released permission request
	markedAt  time.Time // when the latest of notified and handed was set
	failed    bool      // the last turn ended in StopFailure
	stoppedAt time.Time // the last Stop since the last prompt, or background turn end
	acked     bool      // that Stop was acknowledged
	stopUntil time.Time // end of the stop flag

	viewed string    // the status of the latest view; "" before the first
	since  time.Time // when a view first had that status
}

// waiting says which kinds of approval a session has pending.
type waiting struct{ tool, ask bool }

// Table is the list of sessions. It is safe for concurrent use.
type Table struct {
	onChange func()
	onLeft   func(id string)

	mu      sync.Mutex
	records map[string]*record
	pending map[string]waiting
	roster  string
	seq     uint64
	freed   map[int]int          // pid to the slot its session left
	ended   map[string]time.Time // sessions that ended or were replaced
	last    []model.Session      // the view at the last change
	left    []string             // sessions that left the list and are not yet told to onLeft
}

// New returns an empty table. onChange may be nil.
func New(onChange func()) *Table {
	return &Table{
		onChange: onChange,
		records:  map[string]*record{},
		pending:  map[string]waiting{},
		roster:   rosterOff,
		freed:    map[int]int{},
		ended:    map[string]time.Time{},
	}
}

// OnLeft sets the function told the ID of each session that leaves the list,
// whatever the cause. Call it once, before the table is used. f is called
// outside the table's lock and must not call the table.
func (t *Table) OnLeft(f func(id string)) { t.onLeft = f }

// unlock releases t.mu and then tells which sessions have left.
func (t *Table) unlock() {
	left := t.left
	t.left = nil
	t.mu.Unlock()
	if t.onLeft != nil {
		for _, id := range left {
			t.onLeft(id)
		}
	}
}

// Apply takes in a hook event.
func (t *Table) Apply(e agent.Event) {
	if e.SessionID == "" {
		return
	}
	t.change(func(now time.Time) { t.apply(e, now) })
}

func (t *Table) apply(e agent.Event, now time.Time) {
	if e.Name == "SessionEnd" {
		// The end of a subagent is not the end of the session.
		if e.AgentID == "" {
			t.end(e.SessionID, now)
		}
		return
	}
	delete(t.ended, e.SessionID)

	r, known := t.records[e.SessionID]
	if !known {
		r = t.add(e.SessionID, now)
	}
	t.seq++
	r.eventSeq, r.eventAt, r.seenAt = t.seq, now, now
	if e.Pid > 0 {
		r.pid = e.Pid
	}
	// The roster's folder wins, and a subagent may work somewhere else.
	if e.Cwd != "" && r.entry.Cwd == "" && (e.AgentID == "" || r.cwd == "") {
		r.cwd = e.Cwd
	}
	t.number(r)
	// Other agents run many sessions in one background process.
	if !known && r.pid > 0 && r.ofClaude() {
		t.takeOver(r, nil, now)
	}

	// A subagent's released prompt waits at the computer like any other.
	if e.Name == agent.EvReleased {
		r.handed, r.markedAt, r.statusSeq = true, now, t.seq
		return
	}
	if e.AgentID != "" {
		return
	}

	// These end the broker's stop flag.
	switch e.Name {
	case "UserPromptSubmit", "Stop", "StopFailure", "Interrupt":
		r.stopUntil = time.Time{}
	}
	if r.handed || r.notified {
		r.handed, r.notified, r.statusSeq = false, false, t.seq
	}
	if e.Name == "Notification" {
		r.notified, r.markedAt = true, now
	}
	switch e.Name {
	case "UserPromptSubmit":
		r.busy, r.failed, r.stoppedAt = true, false, time.Time{}
	case "PreToolUse":
		r.busy, r.failed = true, false
	case "Stop":
		r.busy, r.failed, r.stoppedAt, r.acked = false, false, now, false
	case "StopFailure":
		r.busy, r.failed = false, true
	case "Interrupt":
		r.busy = false
		// Without a roster, an interrupted turn leaves no earlier "done" behind.
		if !r.ofClaude() {
			r.stoppedAt = time.Time{}
		}
	}
	switch e.Name {
	case "UserPromptSubmit", "PreToolUse", "Stop", "StopFailure", "Interrupt", "Notification":
		r.statusSeq = t.seq
	}
}

// SetRoster takes in the result of a roster poll.
func (t *Table) SetRoster(entries []claudecli.Entry, err error) {
	t.change(func(now time.Time) { t.setRoster(entries, err, now) })
}

func (t *Table) setRoster(entries []claudecli.Entry, err error, now time.Time) {
	if err != nil {
		t.roster = rosterUnavailable
		for _, r := range t.records {
			r.misses = 0
		}
		return
	}
	t.roster = rosterOK
	t.seq++

	for id, at := range t.ended {
		if now.Sub(at) >= staleRoster {
			delete(t.ended, id)
		}
	}

	// One entry per session, a live one first.
	listed := map[string]claudecli.Entry{}
	var order []string
	for _, e := range entries {
		// Claude's roster names Claude's sessions only.
		if _, gone := t.ended[e.SessionID]; e.SessionID == "" || sourceOf(e.SessionID) != model.SourceClaude || gone && e.PID > 0 {
			continue
		}
		old, seen := listed[e.SessionID]
		if !seen {
			order = append(order, e.SessionID)
		}
		if !seen || old.PID <= 0 {
			listed[e.SessionID] = e
		}
	}

	for _, id := range order {
		e := listed[id]
		r, known := t.records[id]
		if !known {
			r = t.add(id, now)
		}
		first, was := !r.hasEntry, r.entry.State
		r.entry, r.hasEntry, r.present, r.entrySeq = e, true, true, t.seq
		r.misses, r.seenAt = 0, now
		if e.PID > 0 {
			r.pid = e.PID
		}
		if e.Cwd != "" {
			r.cwd = e.Cwd
		}
		if e.StartedAt > 0 {
			r.startedAt = e.StartedAt
		}
		switch {
		case e.State != "done" && e.State != "failed":
			r.doneSince = time.Time{}
		case first && e.PID <= 0 && e.StartedAt > 0 && now.Sub(time.UnixMilli(e.StartedAt)) >= oldAge:
			// Finished long before it was first seen.
			r.doneSince = now.Add(-doneLimit)
		case r.doneSince.IsZero():
			r.doneSince = now
		}
		// Without hooks, the roster state is all that shows the end of a turn.
		switch {
		case active(e.State) && !active(was):
			r.workingAt = now
		case e.State == "done" && active(was) && r.stoppedAt.Before(r.workingAt):
			r.stoppedAt, r.acked = now, false
		}
		// The prompt was answered at the computer.
		if (e.Status == "busy" || e.Status == "idle") && now.Sub(r.markedAt) >= answerAfter {
			r.handed, r.notified = false, false
		}
		if !known && e.PID > 0 {
			t.takeOver(r, listed, now)
		}
	}

	for id, r := range t.records {
		if _, ok := listed[id]; ok || !r.ofClaude() {
			continue
		}
		r.present = false
		r.misses++
		if r.misses >= maxMisses {
			t.release(r)
			delete(t.records, id)
		}
	}
}

// SetApprovals takes in the whole list of pending approvals.
func (t *Table) SetApprovals(items []model.Approval) {
	t.change(func(time.Time) {
		old := t.pending
		t.pending = map[string]waiting{}
		for _, a := range items {
			w := t.pending[a.SessionID]
			switch a.Kind {
			case model.KindTool:
				w.tool = true
			case model.KindQuestion, model.KindPlan:
				w.ask = true
			}
			t.pending[a.SessionID] = w
		}
		// A session whose last prompt is gone no longer waits for a
		// Notification, and an older roster says nothing about it. A released
		// prompt still waits: handed stays.
		for id := range old {
			if _, ok := t.pending[id]; ok {
				continue
			}
			if r, ok := t.records[id]; ok {
				t.seq++
				r.notified, r.statusSeq = false, t.seq
			}
		}
	})
}

// SetStopping marks a session as told to stop. The mark ends with the broker's
// stop flag.
func (t *Table) SetStopping(id string, on bool) {
	t.change(func(now time.Time) {
		r, ok := t.records[id]
		if !ok {
			return
		}
		r.stopUntil = time.Time{}
		if on {
			r.stopUntil = now.Add(stopTTL)
		}
	})
}

// Ack acknowledges that a session is done.
func (t *Table) Ack(id string) {
	t.change(func(time.Time) {
		if r, ok := t.records[id]; ok {
			r.acked = true
		}
	})
}

// Get returns a listed session.
func (t *Table) Get(id string) (Info, bool) {
	t.mu.Lock()
	defer t.unlock()
	t.settle(time.Now())
	r, ok := t.records[id]
	if !ok || r.slot == noSlot {
		return Info{}, false
	}
	return Info{
		ID:      r.id,
		ShortID: r.entry.ID,
		Cwd:     r.cwd,
		Name:    r.name(r.cwd),
		Kind:    r.kind(),
		PID:     r.pid,
		Slot:    r.slot,
	}, true
}

// Describe returns the name and project of a session, known or not, that works
// in cwd. For a Codex session the table knows, they are those of its tile.
func (t *Table) Describe(id, cwd string) (name, project string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	r, ok := t.records[id]
	if !ok {
		return folder(cwd), folder(cwd)
	}
	if cwd == "" {
		cwd = r.cwd
	}
	return r.name(cwd), r.project(cwd)
}

// View returns the listed sessions by slot.
func (t *Table) View() []model.Session {
	t.mu.Lock()
	defer t.unlock()
	now := time.Now()
	t.settle(now)
	return t.view(now)
}

// RosterState returns ok, unavailable, or off if the roster was never polled.
func (t *Table) RosterState() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.roster
}

// change runs f and calls onChange, outside the lock, if the view differs.
func (t *Table) change(f func(now time.Time)) {
	t.mu.Lock()
	now := time.Now()
	// What has expired goes first, so that f cannot bring it back.
	t.settle(now)
	f(now)
	t.settle(now)
	t.assign(now)
	view := t.view(now)
	changed := !slices.Equal(view, t.last)
	t.last = view
	t.unlock()
	if changed && t.onChange != nil {
		t.onChange()
	}
}

// settle applies what time alone changes.
func (t *Table) settle(now time.Time) {
	for id, r := range t.records {
		if r.busy && t.roster == rosterOK && r.present && r.entry.Status == "idle" &&
			r.entrySeq > r.eventSeq && now.Sub(r.eventAt) >= idleAfter {
			r.busy = false
		}
		if t.listed(r, now) {
			continue
		}
		t.release(r)
		// A finished background session is kept, so that it does not count
		// as newly finished when the roster returns.
		if !r.ofClaude() || t.silent(r, now) && r.doneSince.IsZero() {
			delete(t.records, id)
		}
	}
}

// silent reports whether there is no good roster and nothing has been heard of
// r for too long.
func (t *Table) silent(r *record, now time.Time) bool {
	return t.roster != rosterOK && now.Sub(r.seenAt) >= silenceLimit
}

// listed reports whether r belongs in the view.
func (t *Table) listed(r *record, now time.Time) bool {
	// Only events say anything about a session with no roster.
	if !r.ofClaude() {
		return now.Sub(r.eventAt) < eventLimit
	}
	if t.silent(r, now) {
		return false
	}
	// An event newer than the roster shows that the session is live.
	if !r.hasEntry || r.eventSeq > r.entrySeq || r.entry.PID > 0 {
		return true
	}
	if r.entry.Kind != kindBackground {
		return false
	}
	switch r.entry.State {
	case "working", "blocked":
		return true
	case "done", "failed":
		return now.Sub(r.doneSince) < doneLimit
	}
	return false
}

// add puts a new session in the table. It gets its slot from assign.
func (t *Table) add(id string, now time.Time) *record {
	r := &record{id: id, source: sourceOf(id), slot: noSlot, startedAt: model.Ms(now)}
	t.records[id] = r
	return r
}

// number gives a session that has no name of its own the lowest number that no
// other session of its agent in its folder has. It keeps it while it stays there.
func (t *Table) number(r *record) {
	if r.ofClaude() || r.cwd == r.numbered {
		return
	}
	used := map[int]bool{}
	for _, other := range t.records {
		if other != r && other.source == r.source && other.cwd == r.cwd {
			used[other.number] = true
		}
	}
	n := 1
	for used[n] {
		n++
	}
	r.number, r.numbered = n, r.cwd
}

// takeOver gives r the slot of the session that had its process before, as
// after /clear. Sessions in keep are still there and are left alone.
func (t *Table) takeOver(r *record, keep map[string]claudecli.Entry, now time.Time) {
	for id, old := range t.records {
		if old == r || old.pid != r.pid || !old.ofClaude() {
			continue
		}
		if _, ok := keep[id]; ok {
			continue
		}
		if old.slot != noSlot {
			r.slot = old.slot
			t.left = append(t.left, id)
		}
		delete(t.records, id)
		t.ended[id] = now
	}
}

// end removes a session at once.
func (t *Table) end(id string, now time.Time) {
	// Only a roster can bring a session back, and only Claude has one.
	if sourceOf(id) == model.SourceClaude {
		t.ended[id] = now
	}
	if r, ok := t.records[id]; ok {
		t.release(r)
		delete(t.records, id)
	}
}

// release frees the slot of r and remembers it for the same process.
func (t *Table) release(r *record) {
	if r.slot == noSlot {
		return
	}
	if r.pid > 0 && r.ofClaude() {
		t.freed[r.pid] = r.slot
	}
	r.slot = noSlot
	t.left = append(t.left, r.id)
}

// assign gives a slot to every listed session that has none.
func (t *Table) assign(now time.Time) {
	used := map[int]bool{}
	var fresh []*record
	for _, r := range t.records {
		switch {
		case r.slot != noSlot:
			used[r.slot] = true
		case t.listed(r, now):
			fresh = append(fresh, r)
		}
	}
	slices.SortFunc(fresh, func(a, b *record) int {
		return cmp.Or(cmp.Compare(a.startedAt, b.startedAt), cmp.Compare(a.id, b.id))
	})
	take := func(r *record, slot int) {
		r.slot = slot
		used[slot] = true
		for pid, s := range t.freed {
			if s == slot {
				delete(t.freed, pid)
			}
		}
	}
	// Inherited slots go first, so that no other session takes them.
	for _, r := range fresh {
		if slot, ok := t.freed[r.pid]; ok && r.ofClaude() && !used[slot] {
			take(r, slot)
		}
	}
	for _, r := range fresh {
		if r.slot != noSlot {
			continue
		}
		slot := 0
		for used[slot] {
			slot++
		}
		take(r, slot)
	}
}

// view builds the list of listed sessions by slot.
func (t *Table) view(now time.Time) []model.Session {
	list := []model.Session{}
	for _, r := range t.records {
		if r.slot == noSlot {
			continue
		}
		kind, status := r.kind(), t.status(r, now)
		canStop := kind == kindBackground
		if !canStop && r.ofClaude() && claude.InteractiveStop {
			canStop = status == model.StBusy || status == model.StApproval || status == model.StQuestion
		}
		if status != r.viewed {
			r.since = now
			// A session first seen at work has worked since it started.
			if r.viewed == "" && status == model.StBusy {
				r.since = time.UnixMilli(r.startedAt)
			}
			r.viewed = status
		}
		list = append(list, model.Session{
			ID:        r.id,
			Source:    r.source,
			Slot:      r.slot,
			Name:      r.name(r.cwd),
			Project:   r.project(r.cwd),
			Kind:      kind,
			Status:    status,
			StartedAt: r.startedAt,
			Since:     model.Ms(r.since),
			Stopping:  now.Before(r.stopUntil),
			CanStop:   canStop,
		})
	}
	slices.SortFunc(list, func(a, b model.Session) int { return cmp.Compare(a.Slot, b.Slot) })
	return list
}

// status returns the status of r; the first match wins.
func (t *Table) status(r *record, now time.Time) string {
	// What the roster says counts only while it is good, lists the session and
	// is newer than the last event that says something about the status.
	var roster claudecli.Entry
	if t.roster == rosterOK && r.present && r.entrySeq > r.statusSeq {
		roster = r.entry
	}
	switch w := t.pending[r.id]; {
	case w.tool:
		return model.StApproval
	case w.ask:
		return model.StQuestion
	case roster.Status == "waiting" || roster.State == "blocked" || r.notified || r.handed:
		return model.StWaiting
	case roster.Status == "busy" || roster.State == "working" || r.busy:
		return model.StBusy
	case r.failed || roster.State == "failed":
		return model.StFailed
	case !r.stoppedAt.IsZero() && !r.acked && now.Sub(r.stoppedAt) < doneLimit:
		return model.StDone
	}
	return model.StIdle
}

// name is the roster name, or else the name of the folder cwd. A session of
// another agent is named after its own folder, with " 2" and so on if it is not
// the first there.
func (r *record) name(cwd string) string {
	if r.ofClaude() {
		return cmp.Or(r.entry.Name, folder(cwd))
	}
	name := folder(r.cwd)
	if r.number > 1 {
		name += " " + strconv.Itoa(r.number)
	}
	return name
}

// project is the second line of a session that works in cwd.
func (r *record) project(cwd string) string {
	if r.source == model.SourceCodex {
		return "Codex"
	}
	return folder(cwd)
}

func (r *record) ofClaude() bool { return r.source == model.SourceClaude }

// sourceOf names the agent of a session ID.
func sourceOf(id string) string {
	if source, _, ok := strings.Cut(id, "/"); ok {
		return source
	}
	return model.SourceClaude
}

func (r *record) kind() string {
	if r.entry.Kind == kindBackground {
		return kindBackground
	}
	return kindInteractive
}

// active reports whether a roster state is that of an unfinished turn.
func active(state string) bool { return state == "working" || state == "blocked" }

// folder is the base name of cwd, or "" without one.
func folder(cwd string) string {
	if cwd == "" {
		return ""
	}
	return filepath.Base(cwd)
}
