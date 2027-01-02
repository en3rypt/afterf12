// Package hub holds what the phones see and fans it out to their live streams.
package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"deck/internal/model"
)

// Errors of the live streams.
var (
	ErrFull   = errors.New("too many phones connected")
	ErrClosed = errors.New("stream closed")
)

const (
	maxPerDevice = 3
	maxStreams   = 8
	stateDelay   = 50 * time.Millisecond
)

// The sections of a stream, in the order they are sent.
const (
	secLayout = iota
	secState
	secApprovals
	secWidgets
	numSections
)

// section is the latest JSON of one event.
type section struct {
	rev  int
	data []byte // never changed in place
}

// Hub holds the current layout, state, approvals and widgets.
type Hub struct {
	mu       sync.Mutex
	sections [numSections]section
	state    model.State // may be ahead of the stored JSON until the timer fires
	timer    *time.Timer // the pending state send, or nil
	subs     []*Sub      // open streams, oldest first
	closed   bool

	onPhones  func(n int)
	counts    []int // phone counts not yet reported
	onGone    func(device string)
	gone      []string // devices whose last stream closed, not yet reported
	reporting bool     // a goroutine is reporting counts and devices
}

// Sub is one live stream of one device.
type Sub struct {
	hub    *Hub
	device string
	dirty  [numSections]bool
	wake   chan struct{} // closed together with the stream
	closed bool
}

// New returns a hub with empty sections at revision 1.
func New() *Hub {
	h := &Hub{state: model.State{Rev: 1}}
	h.sections[secLayout] = section{1, encode(model.Layout{Rev: 1})}
	h.sections[secState] = section{1, encode(h.state)}
	h.sections[secApprovals] = section{1, encode(model.Approvals{Rev: 1})}
	h.sections[secWidgets] = section{1, encode(widgets(1, nil))}
	return h
}

// SetLayout replaces the layout. l.Rev is ignored.
func (h *Hub) SetLayout(l model.Layout) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.publish(secLayout, &l, &l.Rev)
}

// Update changes the state at once and sends it 50 ms later, together with
// any other change made in that time. fn runs under the hub's lock, so it must
// not call the hub.
func (h *Hub) Update(fn func(*model.State)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn(&h.state)
	// The caller may keep the slices it put in.
	h.state = cloneState(h.state)
	h.state.Rev = h.sections[secState].rev
	if h.timer == nil && !h.closed {
		h.timer = time.AfterFunc(stateDelay, h.flush)
	}
}

// State returns a copy; the sessions' Repo and Test are shared and never changed.
func (h *Hub) State() model.State {
	h.mu.Lock()
	defer h.mu.Unlock()
	return cloneState(h.state)
}

// SetApprovals replaces the list of approvals.
func (h *Hub) SetApprovals(items []model.Approval) {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := model.Approvals{Items: items}
	h.publish(secApprovals, &a, &a.Rev)
}

// SetWidgets replaces what the script keys show, by key ID.
func (h *Hub) SetWidgets(items map[string]model.WidgetView) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w := widgets(0, items)
	h.publish(secWidgets, &w, &w.Rev)
}

// widgets is the event of the script keys. Its items are never null, which the
// phone could not read.
func widgets(rev int, items map[string]model.WidgetView) model.Widgets {
	if items == nil {
		items = map[string]model.WidgetView{}
	}
	return model.Widgets{Rev: rev, Items: items}
}

// Subscribe opens a stream for a device. A fourth stream of a device closes
// its oldest one.
func (h *Hub) Subscribe(deviceID string) (*Sub, error) {
	s, err := h.add(deviceID)
	h.report()
	return s, err
}

func (h *Hub) add(deviceID string) (*Sub, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrClosed
	}
	before := len(h.subs)
	var oldest *Sub
	own := 0
	for _, s := range h.subs {
		if s.device != deviceID {
			continue
		}
		if oldest == nil {
			oldest = s
		}
		own++
	}
	if own >= maxPerDevice {
		h.drop(func(s *Sub) bool { return s == oldest })
	}
	if len(h.subs) >= maxStreams {
		return nil, ErrFull
	}
	s := &Sub{
		hub:    h,
		device: deviceID,
		dirty:  [numSections]bool{true, true, true, true},
		wake:   make(chan struct{}, 1),
	}
	h.subs = append(h.subs, s)
	h.count(before)
	return s, nil
}

// Phones returns the number of open streams.
func (h *Hub) Phones() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Devices returns the device of each open stream: a device appears once for
// every stream it has.
func (h *Hub) Devices() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	devices := make([]string, len(h.subs))
	for i, s := range h.subs {
		devices[i] = s.device
	}
	return devices
}

// Online reports whether the device has an open stream.
func (h *Hub) Online(deviceID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.ContainsFunc(h.subs, func(s *Sub) bool { return s.device == deviceID })
}

// OnPhones sets the function told the number of open streams whenever it
// changes. Call it once. fn runs outside the hub's lock, one call at a time and
// in order.
func (h *Hub) OnPhones(fn func(n int)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.onPhones = fn
}

// OnGone sets the function told each device whose last stream has closed. Call
// it once. fn is called as that of OnPhones is.
func (h *Hub) OnGone(fn func(device string)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.onGone = fn
}

// Kick closes every stream of a device.
func (h *Hub) Kick(deviceID string) {
	h.remove(func(s *Sub) bool { return s.device == deviceID })
}

// Close closes every stream and stops the pending send.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	h.mu.Unlock()
	h.remove(func(*Sub) bool { return true })
}

// Next waits for a section the stream has not had and returns its event name
// and latest JSON, in the order layout, state, approvals, widgets.
func (s *Sub) Next(ctx context.Context) (event string, data []byte, err error) {
	for {
		event, data, err = s.take(ctx)
		if event != "" || err != nil {
			return event, data, err
		}
		select {
		case <-s.wake:
		case <-ctx.Done():
		}
	}
}

// take returns the first dirty section, or nothing if there is none.
func (s *Sub) take(ctx context.Context) (string, []byte, error) {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	if s.closed {
		return "", nil, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	for i, event := range [numSections]string{model.EvLayout, model.EvState, model.EvApprovals, model.EvWidgets} {
		if s.dirty[i] {
			s.dirty[i] = false
			return event, bytes.Clone(s.hub.sections[i].data), nil
		}
	}
	return "", nil, nil
}

// Close closes the stream. It may be called more than once.
func (s *Sub) Close() {
	s.hub.remove(func(o *Sub) bool { return o == s })
}

// publish stores v as section i and marks every stream, unless only the
// revision would change. rev points at the revision field of v. The caller
// holds h.mu.
func (h *Hub) publish(i int, v any, rev *int) {
	sec := &h.sections[i]
	*rev = sec.rev
	if bytes.Equal(encode(v), sec.data) {
		return
	}
	sec.rev++
	*rev = sec.rev
	sec.data = encode(v)
	for _, s := range h.subs {
		s.dirty[i] = true
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

// flush sends the state when the delay of Update is over.
func (h *Hub) flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.timer = nil
	h.publish(secState, &h.state, &h.state.Rev)
}

func (h *Hub) remove(match func(*Sub) bool) {
	h.mu.Lock()
	before := len(h.subs)
	var closed []string
	h.drop(func(s *Sub) bool {
		if !match(s) {
			return false
		}
		closed = append(closed, s.device)
		return true
	})
	h.count(before)
	h.left(closed)
	h.mu.Unlock()
	h.report()
}

// left queues those of the devices that have no stream any more, each once. The
// caller holds h.mu.
func (h *Hub) left(devices []string) {
	if h.onGone == nil {
		return
	}
	slices.Sort(devices)
	for _, id := range slices.Compact(devices) {
		if !slices.ContainsFunc(h.subs, func(s *Sub) bool { return s.device == id }) {
			h.gone = append(h.gone, id)
		}
	}
}

// drop closes and forgets the matching streams. The caller holds h.mu.
func (h *Hub) drop(match func(*Sub) bool) {
	h.subs = slices.DeleteFunc(h.subs, func(s *Sub) bool {
		if !match(s) {
			return false
		}
		s.closed = true
		close(s.wake)
		return true
	})
}

// count queues the number of streams if it differs from before. The caller
// holds h.mu.
func (h *Hub) count(before int) {
	if h.onPhones != nil && len(h.subs) != before {
		h.counts = append(h.counts, len(h.subs))
	}
}

// report delivers the queued counts and devices outside the lock. Only one
// goroutine delivers at a time, which keeps them in order and lets the callbacks
// use the hub.
func (h *Hub) report() {
	h.mu.Lock()
	if h.reporting {
		h.mu.Unlock()
		return
	}
	h.reporting = true
	for len(h.counts) > 0 || len(h.gone) > 0 {
		var call func()
		if len(h.counts) > 0 {
			n, fn := h.counts[0], h.onPhones
			h.counts = h.counts[1:]
			call = func() { fn(n) }
		} else {
			id, fn := h.gone[0], h.onGone
			h.gone = h.gone[1:]
			call = func() { fn(id) }
		}
		h.mu.Unlock()
		call()
		h.mu.Lock()
	}
	h.reporting = false
	h.mu.Unlock()
}

func cloneState(s model.State) model.State {
	s.Running = slices.Clone(s.Running)
	s.Sessions = slices.Clone(s.Sessions)
	s.Runs = slices.Clone(s.Runs)
	s.Usage = slices.Clone(s.Usage)
	return s
}

func encode(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		// The model's event types always encode.
		panic(err)
	}
	return data
}
