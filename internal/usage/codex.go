package usage

import (
	"bytes"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deck/internal/model"
)

// maxTail is how much of the end of a session file is read.
const maxTail = 512 << 10

// reading is the read that a Codex session's events have asked for.
type reading struct {
	path string    // of its file, as the hook named it
	due  time.Time // zero: there is none
	tool time.Time // latest read asked for by a tool
}

var errRefused = errors.New("not a session file of Codex")

// due takes the read that has waited longest, if it is time for one.
func (t *Table) due() (session, path string, ok bool) {
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	var first *reading
	for id, r := range t.codex {
		if !r.due.IsZero() && !r.due.After(now) && (first == nil || r.due.Before(first.due)) {
			session, first = id, r
		}
	}
	if first == nil {
		return "", "", false
	}
	first.due = time.Time{}
	return session, first.path, true
}

// readCodex takes the limits from the end of a session's file.
func (t *Table) readCodex(session, path string) {
	// Taken before the switch is asked: what Clear follows is dropped.
	t.mu.Lock()
	cleared := t.cleared
	t.mu.Unlock()
	if t.o.CodexOn == nil || !t.o.CodexOn() || t.o.CodexDir == nil {
		return
	}
	data, whole, err := t.tail(t.o.CodexDir(), path)
	if err != nil {
		// The error would name the path.
		t.o.Log.Debug("usage: session file not read", "session", session)
		return
	}
	list, at, ok := lastLimits(data, whole, time.Now())
	if !ok {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cleared != cleared || at < t.codexAt {
		return
	}
	t.codexAt = at
	t.replace(model.SourceCodex, list, at)
}

// tail returns the end of the file path if it is a session file of the Codex
// folder dir, and whether that is all of it. With all links resolved it must lie
// in the sessions folder.
func (t *Table) tail(dir, path string) (data []byte, whole bool, err error) {
	if !filepath.IsAbs(dir) || !filepath.IsAbs(path) {
		return nil, false, errRefused
	}
	sessions, err := filepath.EvalSymlinks(filepath.Join(dir, "sessions"))
	if err != nil {
		return nil, false, err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, false, err
	}
	rel, err := filepath.Rel(sessions, resolved)
	name := filepath.Base(resolved)
	if err != nil || !filepath.IsLocal(rel) || !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") {
		return nil, false, errRefused
	}
	// Looked at before it is opened: opening a pipe would wait for a writer.
	seen, err := os.Lstat(resolved)
	if err != nil || !seen.Mode().IsRegular() {
		return nil, false, errRefused
	}
	// Through the folder, so that a link put there meanwhile can't lead out.
	root, err := os.OpenRoot(sessions)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	f, err := t.open(root, rel)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(seen, info) {
		return nil, false, errRefused
	}
	from := max(0, info.Size()-maxTail)
	data, err = io.ReadAll(io.NewSectionReader(f, from, info.Size()-from))
	return data, from == 0, err
}

// lastLimits returns the windows of the last complete line of data that tells
// Codex's limits, and the time of that line. whole says that data begins where
// the file does.
func lastLimits(data []byte, whole bool, now time.Time) (list []window, at int64, ok bool) {
	// What follows the last line break is still being written.
	end := bytes.LastIndexByte(data, '\n')
	for end >= 0 {
		start := bytes.LastIndexByte(data[:end], '\n')
		if start < 0 && !whole {
			break // its beginning was not read
		}
		line := data[start+1 : end]
		end = start
		if !bytes.Contains(line, []byte("token_count")) {
			continue
		}
		top := object(line)
		payload := object(top["payload"])
		limits := object(payload["rate_limits"])
		if text(top["type"]) != "event_msg" || text(payload["type"]) != "token_count" || limits == nil {
			continue
		}
		if id, has := limits["limit_id"]; has && string(id) != "null" && text(id) != "codex" {
			continue
		}
		stamp, err := time.Parse(time.RFC3339Nano, text(top["timestamp"]))
		if err != nil {
			return nil, 0, false
		}
		at = model.Ms(stamp)
		for _, field := range []string{"primary", "secondary"} {
			members := object(limits[field])
			used, resets := number(members["used_percent"]), number(members["resets_at"])
			if !usable(used, resets, now) {
				continue
			}
			kind, minutes := windowKind(number(members["window_minutes"]))
			list = append(list, window{model.UsageWindow{
				Agent: model.SourceCodex, Kind: kind,
				// So that it and Codex's own "% left" make 100.
				Used:     100 - int(math.Round(100-used.v)),
				ResetsAt: int64(resets.v * 1000), At: at,
			}, minutes})
		}
		return list, at, true
	}
	return nil, 0, false
}

// windowKind names a window of Codex by its length, within 5 %, and returns the
// length to sort by.
func windowKind(length num) (kind string, minutes float64) {
	if !length.ok {
		return kindOther, math.MaxFloat64
	}
	for _, k := range []struct {
		kind    string
		minutes float64
	}{{kind5h, 300}, {kindDay, 1440}, {kindWeek, 10080}, {kindMonth, 43200}} {
		if math.Abs(length.v-k.minutes) <= k.minutes/20 {
			return k.kind, k.minutes
		}
	}
	return kindOther, length.v
}
