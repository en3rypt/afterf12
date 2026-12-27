// Package script runs the commands of the script keys, on a tap or at their
// interval, and keeps what the keys show. It keeps this in memory only and logs
// no script, output or folder.
package script

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"deck/internal/macro"
	"deck/internal/model"
)

const (
	maxRunning = 3                // runs at a time, of all keys
	maxFails   = 3                // failures in a row after which a key slows down
	slowEvery  = 15 * time.Minute // the shortest interval of such a key
	lookAgain  = time.Minute      // timers stand still while the computer sleeps
)

// Key is one script key.
type Key struct {
	ID, Text, Dir string
	Project       *model.Project
	Every         time.Duration // 0: only on a tap
	Off           bool          // switched off: it never runs
}

// Options is what a Runner needs. Every function must be safe to call from any
// goroutine.
type Options struct {
	Run      func(context.Context, macro.Script) (macro.Output, error)
	Active   func() bool // a phone with `macros` is connected
	OnChange func()      // what Views returns has changed; called by Run only
	Log      *slog.Logger
}

// item is a key and its state. A changed key gets a new one.
type item struct {
	key     Key
	view    View      // without Running
	ended   time.Time // of the last run, by the wall clock; zero: no run yet
	fails   int       // in a row
	waiting uint64    // its place in line, 0: not waiting
	tapped  bool      // the run it waits for or has was started by a tap
}

// job is a run that is under way.
type job struct {
	item   *item
	cancel context.CancelFunc
}

// Runner runs the script keys. It is safe for concurrent use.
type Runner struct {
	o    Options
	wake chan struct{}

	mu      sync.Mutex
	items   map[string]*item // by key ID
	order   []string         // the key IDs as given to Set
	jobs    map[string]*job  // by key ID; also of keys since removed or changed
	places  uint64           // the last place in line given out
	changed bool             // OnChange is due
	stopped bool
}

// New returns a Runner without keys. Nothing runs until Run.
func New(o Options) *Runner {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Active == nil {
		o.Active = func() bool { return false }
	}
	if o.OnChange == nil {
		o.OnChange = func() {}
	}
	return &Runner{o: o, wake: make(chan struct{}, 1), items: map[string]*item{}, jobs: map[string]*job{}}
}

func (r *Runner) signal() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Set takes the keys of the configuration. A new key and one with a changed
// command, folder or interval, or that was switched off or on, starts empty; the
// run of a changed or removed key is ended.
func (r *Runner) Set(keys []Key) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := make(map[string]*item, len(keys))
	order := make([]string, 0, len(keys))
	changed := len(keys) != len(r.items)
	for _, k := range keys {
		if _, twice := items[k.ID]; twice {
			continue
		}
		if k.Project != nil {
			p := *k.Project // the caller may change it
			k.Project = &p
		}
		it := r.items[k.ID]
		if it == nil || it.key.Text != k.Text || it.key.Every != k.Every || it.key.Off != k.Off ||
			folder(it.key) != folder(k) {
			it, changed = &item{}, true
		}
		it.key = k
		items[k.ID] = it
		order = append(order, k.ID)
	}
	for id, j := range r.jobs {
		if items[id] != j.item {
			j.cancel()
		}
	}
	r.items, r.order = items, order
	r.changed = r.changed || changed
	r.signal()
}

// folder is what decides where a key's script runs.
func folder(k Key) [2]string {
	if k.Project == nil {
		return [2]string{k.Dir}
	}
	return [2]string{k.Dir, k.Project.Path}
}

// Press is a tap on a key: it runs before the keys that wait for their interval.
// started is false if the key is unknown or switched off, or already runs or
// waits for a tap.
func (r *Runner) Press(id string) (started, known bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it := r.items[id]
	if it == nil {
		return false, false
	}
	if it.key.Off {
		return false, true
	}
	it.fails = 0
	if j := r.jobs[id]; r.stopped || it.tapped || j != nil && j.item == it {
		return false, true
	}
	r.places++
	it.waiting, it.tapped, r.changed = r.places, true, true
	r.signal()
	return true, true
}

// Wake is for when a phone with `macros` has connected: the keys that are due
// run.
func (r *Runner) Wake() { r.signal() }

// Views returns what each key shows, by key ID.
func (r *Runner) Views() map[string]View {
	r.mu.Lock()
	defer r.mu.Unlock()
	views := make(map[string]View, len(r.items))
	for id, it := range r.items {
		v := it.view
		v.Lines = slices.Clone(v.Lines)
		if v.Value != nil {
			n := *v.Value
			v.Value = &n
		}
		v.Running = it.tapped
		views[id] = v
	}
	return views
}

// Run starts the scripts when they are due and calls OnChange, until ctx ends.
// It then ends all runs and returns when they are over. It is called once.
func (r *Runner) Run(ctx context.Context) {
	var runs sync.WaitGroup
	defer runs.Wait() // their contexts end with ctx
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
		case <-r.wake:
		case <-timer.C:
		}
		if ctx.Err() != nil {
			r.mu.Lock()
			r.stopped = true
			r.mu.Unlock()
			return
		}
		next, changed := r.step(ctx, &runs, r.o.Active())
		if changed {
			r.o.OnChange()
		}
		if next.IsZero() {
			timer.Stop()
		} else {
			timer.Reset(time.Until(next))
		}
	}
}

// step puts the keys that are due in line and starts what may start. It returns
// when to look again, zero meaning only when woken, and whether OnChange is due.
func (r *Runner) step(ctx context.Context, runs *sync.WaitGroup, active bool) (next time.Time, changed bool) {
	now := time.Now().Round(0) // by the wall clock, which goes on during sleep
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range r.order {
		it := r.items[id]
		switch {
		case it.key.Off: // it never waits, so it never runs
		case !active:
			if !it.tapped {
				it.waiting = 0 // nothing starts by itself
			}
		case it.key.Every <= 0 || it.waiting != 0 || r.jobs[id] != nil:
		default:
			// A clock that was set back must not stop a key for long.
			if due := it.due(); !now.Before(due) || now.Before(it.ended) {
				r.places++
				it.waiting = r.places
			} else if next.IsZero() || due.Before(next) {
				next = due
			}
		}
	}
	for len(r.jobs) < maxRunning {
		it := r.first()
		if it == nil {
			break
		}
		r.start(ctx, runs, it)
	}
	if latest := now.Add(lookAgain); next.After(latest) {
		next = latest
	}
	changed, r.changed = r.changed, false
	return next, changed
}

// due is when a key with an interval runs next.
func (it *item) due() time.Time {
	if it.ended.IsZero() {
		return time.Time{}
	}
	every := it.key.Every
	if it.fails >= maxFails {
		every = max(every, slowEvery)
	}
	return it.ended.Add(every)
}

// first is the key to start next: a tapped one, else the one longest in line.
// The caller holds r.mu.
func (r *Runner) first() *item {
	var best *item
	for id, it := range r.items {
		if it.waiting == 0 || r.jobs[id] != nil {
			continue
		}
		if best == nil || it.tapped && !best.tapped || it.tapped == best.tapped && it.waiting < best.waiting {
			best = it
		}
	}
	return best
}

// start runs the script of it. The caller holds r.mu.
func (r *Runner) start(ctx context.Context, runs *sync.WaitGroup, it *item) {
	ctx, cancel := context.WithCancel(ctx)
	j := &job{item: it, cancel: cancel}
	it.waiting = 0
	r.jobs[it.key.ID] = j
	s := macro.Script{Text: it.key.Text, Dir: it.key.Dir, Project: it.key.Project, Pressed: it.tapped}
	runs.Go(func() {
		defer cancel()
		o, err := r.o.Run(ctx, s)
		r.finish(j, o, err)
	})
}

// finish takes the end of a run.
func (r *Runner) finish(j *job, o macro.Output, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	defer r.signal()
	it := j.item
	id := it.key.ID
	delete(r.jobs, id)
	if r.stopped || r.items[id] != it {
		return // removed or changed: nobody wants the result
	}
	it.ended = time.Now().Round(0)
	var v View
	if err != nil {
		v.Error = err.Error() // a short text, see macro.Engine.RunScript
	} else {
		v = Read(o)
	}
	if v.Error == "" {
		v.At, it.fails = model.Ms(it.ended), 0
	} else {
		// The last good content stays.
		v.Lines, v.Value, v.State, v.At = it.view.Lines, it.view.Value, it.view.State, it.view.At
		if it.fails++; it.fails == 1 {
			r.o.Log.Warn("script key failed", "key", id, "error", v.Error)
		}
	}
	it.view, it.tapped, r.changed = v, false, true
}
