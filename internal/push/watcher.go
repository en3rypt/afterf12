package push

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"deck/internal/model"
)

const (
	settleWait = 20 * time.Second // before something is told
	longWork   = 30 * time.Second // a session must have worked for its end to count
	minGap     = time.Minute      // between two messages to a phone
	perHour    = 12               // messages to a phone in any hour
	minAgain   = time.Minute      // before the one further try

	freshFor     = 2 * time.Second  // after a Refresh, before another is asked for
	refreshLimit = 15 * time.Second // for a Refresh; then what is known counts
)

// Phone is a phone that has signed up.
type Phone struct {
	Device       string
	Subscription Subscription
	Done         bool // also when a session has finished
}

// Options is what a Watcher needs. Every function must be safe to call from any
// goroutine. None is called by State.
type Options struct {
	// Phones returns the phones that have signed up: none while notifications are
	// off.
	Phones func() []Phone
	// Online reports whether the deck is open and visible on the phone. Call Look
	// when it changes.
	Online func(device string) bool
	// Refresh brings the sessions up to date by a call of State, as far as asking
	// can do that. It is called before a message goes, never twice at a time, and
	// must return when ctx ends. nil: the sessions are always up to date.
	Refresh func(ctx context.Context)
	// Send sends one message, as (*Sender).Send does. It must return when ctx ends.
	Send func(ctx context.Context, sub Subscription, m Message) Reply
	// Gone deletes the registration of the phone, if it is still sub.
	Gone func(device string, sub Subscription)
	Log  *slog.Logger
}

// Watcher decides what each phone is told and when.
type Watcher struct {
	o    Options
	wake chan struct{}
	wait time.Duration // settleWait; tests change this
	sent sync.WaitGroup

	mu       sync.Mutex
	asking   bool      // a Refresh is under way
	fresh    time.Time // when the last one ended
	started  bool      // the first State has been taken
	sessions map[string]session
	moments  uint64 // counts them, so that "since" needs no clock
	phones   map[string]*phone
	tests    map[string]time.Time // device → when to send a test
}

type session struct {
	group   string    // KindNeed, KindFailed, KindDone or "": what its status is
	working bool      // at work, which a need is part of
	since   time.Time // when the work began, zero: before the start
	moment  uint64    // that of its group, 0: none
	at      time.Time // of the moment
}

type phone struct {
	sub    Subscription // the registration that all but at and times are about
	done   bool
	seen   uint64      // moments up to here were there while the deck was open
	dealt  uint64      // moments up to here need no message any more
	told   Message     // the last message, "" when it no longer says how things stand
	again  uint64      // moments up to here are being tried once more, 0: none
	after  time.Time   // the push service wants nothing before this
	times  []time.Time // of the messages of the last hour
	busy   bool        // a message is on its way
	at     int64       // when a message was last accepted, ms
	reason string      // why the last one was not
}

type job struct {
	device string
	sub    Subscription
	msg    Message
	upto   uint64 // the moments that msg takes in
	retry  bool
}

// New returns a Watcher. It does nothing until Run, but State already counts.
func New(o Options) *Watcher {
	if o.Phones == nil {
		o.Phones = func() []Phone { return nil }
	}
	if o.Online == nil {
		o.Online = func(string) bool { return false }
	}
	if o.Gone == nil {
		o.Gone = func(string, Subscription) {}
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Watcher{
		o: o, wake: make(chan struct{}, 1), wait: settleWait,
		sessions: map[string]session{}, phones: map[string]*phone{}, tests: map[string]time.Time{},
	}
}

func (w *Watcher) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func group(status string) string {
	switch status {
	case model.StApproval, model.StQuestion, model.StWaiting:
		return KindNeed
	case model.StFailed:
		return KindFailed
	case model.StDone:
		return KindDone
	}
	return ""
}

// State takes in the sessions as they are now. It never blocks, and keeps
// nothing of the slice. The first call is the start: nothing in it is news.
func (w *Watcher) State(sessions []model.Session) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	first := !w.started
	w.started = true
	next := make(map[string]session, len(sessions))
	for _, s := range sessions {
		was := w.sessions[s.ID]
		cur := was
		cur.group = group(s.Status)
		cur.working = s.Status != model.StIdle && s.Status != model.StDone && s.Status != model.StFailed
		switch {
		case !cur.working:
			cur.since = time.Time{}
		case first:
		case !was.working:
			cur.since = now
		}
		if cur.group != was.group {
			cur.moment, cur.at = 0, time.Time{}
			long := was.working && (was.since.IsZero() || now.Sub(was.since) >= longWork)
			if !first && (cur.group == KindNeed || cur.group == KindFailed || cur.group == KindDone && long) {
				w.moments++
				cur.moment, cur.at = w.moments, now
			}
		}
		next[s.ID] = cur
	}
	w.sessions = next
	for _, p := range w.phones {
		w.outdate(p)
	}
	w.signal()
}

// count returns what holds for p: the first kind that applies, or N 0. The
// caller holds w.mu.
func (w *Watcher) count(p *phone) Message {
	var need, failed, done int
	for _, s := range w.sessions {
		switch {
		case s.group == KindNeed:
			need++
		case s.moment <= p.seen:
		case s.group == KindFailed:
			failed++
		case s.group == KindDone && p.done:
			done++
		}
	}
	switch {
	case need > 0:
		return Message{KindNeed, need}
	case failed > 0:
		return Message{KindFailed, failed}
	case done > 0:
		return Message{KindDone, done}
	}
	return Message{}
}

// outdate forgets what p was told once nothing of that kind holds any more, so
// that the next one is told again. The caller holds w.mu.
func (w *Watcher) outdate(p *phone) {
	if p.told.Kind == "" {
		return
	}
	for _, s := range w.sessions {
		if s.group == p.told.Kind && (s.group == KindNeed || s.moment > p.seen) {
			return
		}
	}
	p.told = Message{}
}

// Look makes Run look at the phones again. Call it when a deck is opened or
// closed, and when a registration or the switch changes. It never blocks.
func (w *Watcher) Look() { w.signal() }

// Test sends the test message to the phone after the given time, whether its deck
// is open or not. It never blocks. The caller limits how often it is asked.
func (w *Watcher) Test(device string, after time.Duration) {
	w.mu.Lock()
	w.tests[device] = time.Now().Add(after)
	w.mu.Unlock()
	w.signal()
}

// Status returns when a message to the phone was last accepted, in ms, 0 for
// never, and why the last one was not, "" for no problem.
func (w *Watcher) Status(device string) (at int64, problem string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if p := w.phones[device]; p != nil {
		return p.at, p.reason
	}
	return 0, ""
}

// Run sends what is due until ctx ends, and returns when no message is on its way
// any more. Call it once.
func (w *Watcher) Run(ctx context.Context) {
	defer w.sent.Wait()
	for ctx.Err() == nil {
		next := w.step(ctx)
		var timer <-chan time.Time
		if !next.IsZero() {
			timer = time.After(time.Until(next))
		}
		select {
		case <-ctx.Done():
		case <-w.wake:
		case <-timer:
		}
	}
}

// step sends what is due now and returns when to look again, zero: not before
// something happens.
func (w *Watcher) step(ctx context.Context) (next time.Time) {
	list := w.o.Phones()
	online := make(map[string]bool, len(list))
	for _, p := range list {
		online[p.Device] = w.o.Online(p.Device)
	}
	sooner := func(t time.Time) {
		if next.IsZero() || t.Before(next) {
			next = t
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	listed := make(map[string]Subscription, len(list))
	for _, ph := range list {
		listed[ph.Device] = ph.Subscription
	}
	for device, p := range w.phones {
		if _, ok := listed[device]; !ok {
			p.sub = Subscription{} // should it come back, it is new
		}
	}
	for _, ph := range list {
		p := w.phones[ph.Device]
		if p == nil {
			p = &phone{}
			w.phones[ph.Device] = p
		}
		if p.sub != ph.Subscription {
			// A new registration: what is older than the wait was there while the
			// phone signed up, so it has been seen.
			var old uint64
			for _, s := range w.sessions {
				if s.moment > old && now.Sub(s.at) >= w.wait {
					old = s.moment
				}
			}
			p.sub, p.reason, p.told, p.again, p.after = ph.Subscription, "", Message{}, 0, time.Time{}
			p.seen, p.dealt = max(p.seen, old), max(p.dealt, old)
		}
		p.done = ph.Done
		w.outdate(p)
		if online[ph.Device] {
			p.seen, p.dealt, p.again, p.told = w.moments, w.moments, 0, Message{}
			continue
		}
		if p.busy {
			continue // the answer wakes Run
		}
		var oldest time.Time // of the moments that still hold and are news
		retry := false
		for _, s := range w.sessions {
			if s.moment <= p.dealt || s.group == KindDone && !p.done {
				continue
			}
			retry = retry || s.moment <= p.again
			if oldest.IsZero() || s.at.Before(oldest) {
				oldest = s.at
			}
		}
		if !retry {
			p.again = 0
		}
		if oldest.IsZero() {
			continue
		}
		for len(p.times) > 0 && now.Sub(p.times[0]) >= time.Hour {
			p.times = p.times[1:]
		}
		due := latest(oldest.Add(w.wait), p.after)
		if n := len(p.times); n > 0 {
			due = latest(due, p.times[n-1].Add(minGap))
			if n >= perHour {
				due = latest(due, p.times[n-perHour].Add(time.Hour))
			}
		}
		if now.Before(due) {
			sooner(due)
			continue
		}
		// What is told must hold now, not only at the last look. The end of the
		// Refresh wakes Run, and this phone is looked at again.
		if w.o.Refresh != nil && !w.fresh.After(now.Add(-freshFor)) {
			w.refresh(ctx)
			continue
		}
		m := w.count(p)
		if m.N == 0 || m.Kind == p.told.Kind && m.N <= p.told.N {
			p.dealt, p.again = w.moments, 0
			continue
		}
		p.busy, p.times = true, append(p.times, now)
		w.start(ctx, job{ph.Device, ph.Subscription, m, w.moments, retry}, w.answered)
	}

	for device, at := range w.tests {
		if now.Before(at) {
			sooner(at)
			continue
		}
		delete(w.tests, device)
		if sub, ok := listed[device]; ok {
			w.start(ctx, job{device: device, sub: sub, msg: Message{KindTest, 1}}, w.tested)
		}
	}
	return next
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// refresh asks for the sessions as they are now, unless that is under way. The
// caller holds w.mu.
func (w *Watcher) refresh(ctx context.Context) {
	if w.asking {
		return
	}
	w.asking = true
	w.sent.Go(func() {
		limited, cancel := context.WithTimeout(ctx, refreshLimit)
		defer cancel()
		w.o.Refresh(limited)
		w.mu.Lock()
		w.asking, w.fresh = false, time.Now()
		w.mu.Unlock()
		w.signal()
	})
}

// start sends j on its own, so that no phone waits for another. take gets the
// answer with w.mu held.
func (w *Watcher) start(ctx context.Context, j job, take func(*phone, job, Reply)) {
	w.sent.Go(func() {
		r := w.o.Send(ctx, j.sub, j.msg)
		if ctx.Err() != nil {
			return
		}
		switch r.Outcome {
		case Sent:
			w.o.Log.Debug("notification sent", "device", j.device, "status", r.Status)
		case Gone:
			w.o.Log.Info("notification registration gone", "device", j.device, "status", r.Status)
			w.o.Gone(j.device, j.sub)
		default:
			w.o.Log.Warn("notification not sent", "device", j.device, "status", r.Status)
		}
		w.mu.Lock()
		p := w.phones[j.device]
		if p != nil {
			take(p, j, r)
		}
		w.mu.Unlock()
		w.signal()
	})
}

// record notes for the editor what came of a message.
func (p *phone) record(r Reply) {
	p.reason = r.Text()
	if r.Outcome == Sent {
		p.at = model.Ms(time.Now())
	}
}

func (w *Watcher) tested(p *phone, j job, r Reply) {
	if p.sub == j.sub {
		p.record(r)
	}
}

func (w *Watcher) answered(p *phone, j job, r Reply) {
	p.busy = false
	if p.sub != j.sub {
		return // signed up anew meanwhile
	}
	p.record(r)
	if r.Outcome == Later {
		p.after = time.Now().Add(max(r.After, minAgain))
		if !j.retry {
			p.again = j.upto // they stay news for one more try
			return
		}
	}
	p.dealt, p.again = max(p.dealt, j.upto), 0
	if r.Outcome == Sent && p.seen < j.upto {
		p.told = j.msg
		w.outdate(p)
	}
}
