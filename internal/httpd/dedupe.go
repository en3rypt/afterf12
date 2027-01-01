package httpd

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"deck/internal/model"
)

const (
	replayLife = 2 * time.Minute
	maxReplays = 256 // per device
)

// msgTooLate answers a request that arrives after it was asked about.
const msgTooLate = "This came too late"

// replay is the answer to one request, kept for when the phone sends it again.
type replay struct {
	rid    string
	done   chan struct{} // closed once status and body are set
	status int
	body   []byte
	at     time.Time // when it was answered
	closed bool      // it was asked about before it arrived, and is never run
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
	// When an answer of a device was last forgotten before its time. From then
	// on, an ID that isn't here may have been run all the same.
	dropped map[string]time.Time
}

// kept forgets the answers of a device that are past their time and returns the
// others. The caller holds the lock.
func (d *dedupe) kept(device string, now time.Time) []*replay {
	list := slices.DeleteFunc(d.devices[device], func(r *replay) bool {
		return r.finished() && now.Sub(r.at) >= replayLife
	})
	if d.devices == nil {
		d.devices = map[string][]*replay{}
	}
	d.devices[device] = list
	return list
}

// add keeps one more entry of a device. The caller holds the lock and has called
// kept.
func (d *dedupe) add(device string, entry *replay, now time.Time) {
	list := d.devices[device]
	if len(list) >= maxReplays {
		// The oldest answered one goes; a request still running only if all are.
		i := max(slices.IndexFunc(list, (*replay).finished), 0)
		list = slices.Delete(list, i, i+1)
		if d.dropped == nil {
			d.dropped = map[string]time.Time{}
		}
		d.dropped[device] = now
	}
	d.devices[device] = append(list, entry)
}

func find(list []*replay, rid string) (*replay, bool) {
	if i := slices.IndexFunc(list, func(r *replay) bool { return r.rid == rid }); i >= 0 {
		return list[i], true
	}
	return nil, false
}

// begin returns the entry for rid. If first is true the caller runs the request
// and calls finish; otherwise it waits for done.
func (d *dedupe) begin(device, rid string) (entry *replay, first bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	if entry, ok := find(d.kept(device, now), rid); ok {
		return entry, false
	}
	entry = &replay{rid: rid, done: make(chan struct{})}
	d.add(device, entry, now)
	return entry, true
}

// finish stores the answer and lets the waiting duplicates go.
func (d *dedupe) finish(entry *replay, status int, body []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	entry.status, entry.body, entry.at = status, body, time.Now()
	close(entry.done)
}

// once answers the request rid of a device with what run returns the first time
// it comes. ok is false if ctx ended while the first was still running.
func (d *dedupe) once(ctx context.Context, device, rid string, run func() (int, []byte)) (status int, body []byte, ok bool) {
	entry, first := d.begin(device, rid)
	if !first {
		select {
		case <-entry.done:
			return entry.status, entry.body, true
		case <-ctx.Done():
			return 0, nil, false
		}
	}
	// What a waiting duplicate gets if the request panics.
	status, body = http.StatusInternalServerError, errorBody(model.ErrFailed, msgSomething)
	defer func() { d.finish(entry, status, body) }()
	status, body = run()
	return status, body, true
}

// errorBody is the body of one of the fixed errors above.
func errorBody(code, message string) []byte {
	_, body := encodeReply(nil, model.ErrorResponse{Error: code, Message: message}, nil) // it always encodes
	return body
}

// settle tells what became of the request rid of a device. One that is not known
// is closed: should it still arrive, it gets the answer late and nothing is
// done. known says that the request did arrive. Without an entry, answers were
// forgotten before their time, so nothing can be said and nothing is closed.
func (d *dedupe) settle(device, rid string, late []byte) (entry *replay, known bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	if entry, ok := find(d.kept(device, now), rid); ok {
		return entry, !entry.closed
	}
	if at, ok := d.dropped[device]; ok && now.Sub(at) < replayLife {
		return nil, false
	}
	entry = &replay{rid: rid, done: make(chan struct{}), status: http.StatusGone, body: late, at: now, closed: true}
	close(entry.done)
	d.add(device, entry, now)
	return entry, false
}

// outcome answers the request rid of a device, which asks what became of its
// request of. It waits for one that is still running until asked ends.
func (d *dedupe) outcome(asked context.Context, device, rid, of string) (model.OutcomeResponse, error) {
	var none model.OutcomeResponse
	// Asking about itself, a request would wait for itself.
	if n := utf8.RuneCountInString(of); n < 1 || n > maxRID || of == rid {
		return none, errBadRequest
	}
	entry, known := d.settle(device, of, errorBody(model.ErrGone, msgTooLate))
	if !known {
		return model.OutcomeResponse{Lost: entry == nil}, nil
	}
	select {
	case <-entry.done:
	case <-asked.Done():
		return none, &apiError{model.ErrFailed, msgSomething}
	}
	return model.OutcomeResponse{Known: true, OK: entry.status == http.StatusOK, Answer: entry.body}, nil
}

// Replays is this memory for a program that stands in for the server, the mock:
// its requests then run once and can be asked about as the server's can.
type Replays struct{ seen dedupe }

// Once answers the request rid of a device with what run returns the first time
// it comes. ok is false if ctx ended while the first was still running.
func (r *Replays) Once(ctx context.Context, device, rid string, run func() (int, []byte)) (status int, body []byte, ok bool) {
	return r.seen.once(ctx, device, rid, run)
}

// Outcome answers a request of a device as POST /api/outcome does. The error is
// for one that isn't valid.
func (r *Replays) Outcome(ctx context.Context, device string, req model.OutcomeRequest) (model.OutcomeResponse, error) {
	return r.seen.outcome(ctx, device, req.RID, req.Of)
}
