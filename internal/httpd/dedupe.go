package httpd

import (
	"slices"
	"sync"
	"time"
)

const (
	replayLife = 2 * time.Minute
	maxReplays = 256 // per device
)

// replay is the answer to one request, kept for when the phone sends it again.
type replay struct {
	rid    string
	done   chan struct{} // closed once status and body are set
	status int
	body   []byte
	at     time.Time // when it was answered
}

func (r *replay) finished() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// dedupe runs each request ID of a device once.
type dedupe struct {
	mu      sync.Mutex
	devices map[string][]*replay // oldest first
}

// begin returns the entry for rid. If first is true the caller runs the request
// and calls finish; otherwise it waits for done.
func (d *dedupe) begin(device, rid string) (entry *replay, first bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	list := slices.DeleteFunc(d.devices[device], func(r *replay) bool {
		return r.finished() && now.Sub(r.at) >= replayLife
	})
	if i := slices.IndexFunc(list, func(r *replay) bool { return r.rid == rid }); i >= 0 {
		d.devices[device] = list
		return list[i], false
	}
	if len(list) >= maxReplays {
		// The oldest answered one goes; a request still running only if all are.
		i := max(slices.IndexFunc(list, (*replay).finished), 0)
		list = slices.Delete(list, i, i+1)
	}
	entry = &replay{rid: rid, done: make(chan struct{})}
	if d.devices == nil {
		d.devices = map[string][]*replay{}
	}
	d.devices[device] = append(list, entry)
	return entry, true
}

// finish stores the answer and lets the waiting duplicates go.
func (d *dedupe) finish(entry *replay, status int, body []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	entry.status, entry.body, entry.at = status, body, time.Now()
	close(entry.done)
}
