package script

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/macro"
	"deck/internal/model"
)

// fake runs no command: a script takes and prints what the test says. The first
// word of a script is the ID of its key.
type fake struct {
	mu     sync.Mutex
	began  time.Time
	takes  map[string]time.Duration // by script, else 1 s
	out    map[string]macro.Output  // by script, else the script itself
	fail   map[string]error         // by script
	ending time.Duration            // how long an ended run takes to be over

	calls   []call
	running map[string]int // by key ID
	all     int
	most    int // runs at once
	perKey  int // runs of one key at once
	ended   []string
}

type call struct {
	s  macro.Script
	at time.Duration // since the start
}

func (f *fake) run(ctx context.Context, s macro.Script) (macro.Output, error) {
	id := strings.Fields(s.Text)[0]
	f.mu.Lock()
	f.calls = append(f.calls, call{s, time.Since(f.began)})
	f.running[id]++
	f.all++
	f.most, f.perKey = max(f.most, f.all), max(f.perKey, f.running[id])
	takes, ok := f.takes[s.Text]
	if !ok {
		takes = time.Second
	}
	ending := f.ending
	f.mu.Unlock()

	var err error
	select {
	case <-time.After(takes):
	case <-ctx.Done():
		time.Sleep(ending)
		err = ctx.Err()
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.running[id]--
	f.all--
	if err != nil {
		f.ended = append(f.ended, s.Text)
		return macro.Output{}, err
	}
	o := f.out[s.Text]
	if o.Out == nil {
		o.Out = []string{s.Text}
	}
	return o, f.fail[s.Text]
}

// set changes what the fake does while the runner runs.
func (f *fake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// counts is what the fake has seen.
func (f *fake) counts() (ended []string, all, most, perKey int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.ended), f.all, f.most, f.perKey
}

// harness is a Runner that runs, in a synctest bubble, whose clock the test
// moves.
type harness struct {
	t       *testing.T
	r       *Runner
	f       *fake
	active  atomic.Bool
	changes atomic.Int32
	log     bytes.Buffer
	cancel  context.CancelFunc
	done    chan struct{}
}

func start(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, done: make(chan struct{}), f: &fake{
		began: time.Now(), takes: map[string]time.Duration{}, out: map[string]macro.Output{},
		fail: map[string]error{}, running: map[string]int{},
	}}
	h.r = New(Options{
		Run:      h.f.run,
		Active:   h.active.Load,
		OnChange: func() { h.changes.Add(1); h.r.Views() },
		Log:      slog.New(slog.NewTextHandler(&h.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	var ctx context.Context
	ctx, h.cancel = context.WithCancel(context.Background())
	go func() {
		defer close(h.done)
		h.r.Run(ctx)
	}()
	t.Cleanup(func() {
		h.cancel()
		<-h.done
	})
	synctest.Wait()
	return h
}

func (h *harness) wait(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func (h *harness) set(keys ...Key) {
	h.r.Set(keys)
	synctest.Wait()
}

func (h *harness) connect() {
	h.active.Store(true)
	h.r.Wake()
	synctest.Wait()
}

func (h *harness) leave() { h.active.Store(false) }

func (h *harness) press(id string, wantStarted, wantKnown bool) {
	h.t.Helper()
	started, known := h.r.Press(id)
	synctest.Wait()
	if started != wantStarted || known != wantKnown {
		h.t.Errorf("Press(%q) = %v, %v; want %v, %v", id, started, known, wantStarted, wantKnown)
	}
}

func (h *harness) calls() []call {
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	return slices.Clone(h.f.calls)
}

// ran is the scripts that were started from the nth on, sorted.
func (h *harness) ran(n int) string {
	var scripts []string
	for _, c := range h.calls()[n:] {
		scripts = append(scripts, c.s.Text)
	}
	slices.Sort(scripts)
	return strings.Join(scripts, ",")
}

// times is when the script of a key was started, in seconds since the start.
func (h *harness) times(script string) []int {
	var at []int
	for _, c := range h.calls() {
		if c.s.Text == script {
			at = append(at, int(c.at/time.Second))
		}
	}
	return at
}

func (h *harness) view(id string) View {
	h.t.Helper()
	v, ok := h.r.Views()[id]
	if !ok {
		h.t.Fatalf("no view of %q", id)
	}
	return v
}

// shows checks the lines and the error of a key.
func (h *harness) shows(id, lines, errText string) {
	h.t.Helper()
	if v := h.view(id); strings.Join(v.Lines, ",") != lines || v.Error != errText {
		h.t.Errorf("%s shows %q, %q; want %q, %q", id, v.Lines, v.Error, lines, errText)
	}
}

func key(id string, every time.Duration) Key { return Key{ID: id, Text: id, Every: every} }

const every = 30 * time.Second

func bubble(t *testing.T, name string, test func(t *testing.T, h *harness)) {
	t.Run(name, func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) { test(t, start(t)) })
	})
}

func TestRule85(t *testing.T) {
	bubble(t, "nothing by itself without a phone", func(t *testing.T, h *harness) {
		h.set(key("a", every), key("b", time.Hour), key("c", 0))
		h.r.Wake() // whatever wakes it, Active decides
		h.wait(5 * time.Hour)
		if got := h.ran(0); got != "" {
			t.Fatalf("ran %q", got)
		}
		h.press("c", true, true)
		h.press("a", true, true)
		h.press("x", false, false)
		h.wait(5 * time.Hour)
		if got := h.ran(0); got != "a,c" {
			t.Errorf("ran %q", got)
		}
		for _, c := range h.calls() {
			if !c.s.Pressed {
				t.Errorf("%q: not marked as tapped", c.s.Text)
			}
		}
	})

	bubble(t, "the interval counts from the end", func(t *testing.T, h *harness) {
		h.f.set(func() { h.f.takes["a"] = 10 * time.Second })
		h.set(key("a", every), key("c", 0))
		h.wait(time.Minute)
		h.connect()
		h.wait(100 * time.Second)
		if got := h.times("a"); !slices.Equal(got, []int{60, 100, 140}) {
			t.Errorf("a started at %v", got)
		}
		if got := h.times("c"); len(got) != 0 {
			t.Errorf("a key without an interval started at %v", got)
		}
		if h.calls()[0].s.Pressed {
			t.Error("marked as tapped")
		}
	})

	bubble(t, "a run under way when the phone leaves is finished", func(t *testing.T, h *harness) {
		h.f.set(func() { h.f.takes["a"] = 10 * time.Second })
		h.set(key("a", every))
		h.connect()
		h.wait(5 * time.Second)
		h.leave()
		h.wait(time.Hour)
		h.shows("a", "a", "")
		if got := h.times("a"); !slices.Equal(got, []int{0}) {
			t.Errorf("a started at %v", got)
		}
		if at, want := h.view("a").At, model.Ms(h.f.began.Add(10*time.Second)); at != want {
			t.Errorf("at = %d, want %d", at, want)
		}
	})

	bubble(t, "a phone connects again", func(t *testing.T, h *harness) {
		h.set(key("a", every), key("b", time.Hour))
		h.connect()
		h.wait(5 * time.Second)
		h.leave()
		h.wait(5 * time.Second)
		h.connect() // nothing is due yet
		h.wait(5 * time.Second)
		h.leave()
		if got := h.ran(0); got != "a,b" {
			t.Fatalf("ran %q", got)
		}
		h.wait(5 * time.Minute)
		h.connect()
		if got := h.ran(2); got != "a" {
			t.Errorf("ran %q", got)
		}
	})

	bubble(t, "one run of a key, three in all, a tap first", func(t *testing.T, h *harness) {
		var keys []Key
		for i, id := range []string{"a", "b", "c", "d", "e", "f"} {
			keys = append(keys, key(id, time.Hour))
			h.f.set(func() { h.f.takes[id] = time.Duration(i+1) * 10 * time.Second })
		}
		h.set(keys...)
		h.connect()
		if got := h.ran(0); got != "a,b,c" {
			t.Fatalf("ran %q", got)
		}
		h.press("a", false, true) // busy
		h.press("f", true, true)
		h.press("f", false, true) // its tap waits already
		if !h.view("f").Running || h.view("a").Running || h.view("d").Running {
			t.Errorf("running: %+v", h.r.Views())
		}
		h.wait(10 * time.Second)
		if got := h.ran(3); got != "f" {
			t.Fatalf("after a: ran %q", got)
		}
		h.wait(10 * time.Second)
		if got := h.ran(4); got != "d" {
			t.Fatalf("after b: ran %q", got)
		}
		h.wait(10 * time.Second)
		if got := h.ran(5); got != "e" {
			t.Fatalf("after c: ran %q", got)
		}
		if _, _, most, perKey := h.f.counts(); most != 3 || perKey != 1 {
			t.Errorf("%d at once, %d of a key", most, perKey)
		}
	})

	bubble(t, "a tap on a key that waits in line", func(t *testing.T, h *harness) {
		var keys []Key
		for _, id := range []string{"a", "b", "c", "d", "e"} {
			keys = append(keys, key(id, time.Hour))
			h.f.set(func() { h.f.takes[id] = time.Minute })
		}
		h.f.set(func() { h.f.takes["a"] = 10 * time.Second })
		h.set(keys...)
		h.connect()
		h.press("e", true, true)
		h.wait(10 * time.Second)
		if got := h.ran(3); got != "e" || !h.calls()[3].s.Pressed {
			t.Errorf("ran %q", got)
		}
	})

	bubble(t, "who waits in line when the phone leaves", func(t *testing.T, h *harness) {
		var keys []Key
		for i, id := range []string{"a", "b", "c", "d", "e"} {
			keys = append(keys, key(id, time.Hour))
			h.f.set(func() { h.f.takes[id] = time.Duration(i+1) * 10 * time.Second })
		}
		h.set(keys...)
		h.connect()
		h.press("e", true, true)
		h.leave()
		h.wait(2 * time.Hour)
		if got := h.ran(0); got != "a,b,c,e" { // e was tapped, d was not
			t.Errorf("ran %q", got)
		}
	})

	bubble(t, "taps, changes and phones in any order", func(t *testing.T, h *harness) {
		h.f.set(func() { h.f.ending = 3 * time.Second })
		ids := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
		var keys []Key
		for i, id := range ids {
			keys = append(keys, key(id, time.Duration(i%3)*every))
			h.f.set(func() { h.f.takes[id] = time.Duration(i*4) * time.Second })
		}
		h.set(keys...)
		h.connect()
		for i := range 3000 {
			k := i * 7 % len(ids)
			switch i % 13 {
			case 0, 4, 8:
				h.r.Press(ids[k])
			case 2: // another command
				keys[k].Text = fmt.Sprintf("%s %d", ids[k], i%5)
				h.set(keys...)
			case 5: // removed and back at once
				h.set(slices.Delete(slices.Clone(keys), k, k+1)...)
				h.set(keys...)
			case 7:
				h.leave()
			case 9:
				h.connect()
			}
			h.wait(time.Duration(i%4) * time.Second)
		}
		if _, _, most, perKey := h.f.counts(); most != 3 || perKey != 1 {
			t.Errorf("%d at once, %d of a key", most, perKey)
		}
		if n := len(h.calls()); n < 500 {
			t.Errorf("only %d runs", n)
		}
	})

	bubble(t, "failures slow a key down", func(t *testing.T, h *harness) {
		bad := macro.Output{Code: 1}
		h.f.set(func() { h.f.out["a"] = bad })
		h.set(key("a", every))
		h.connect()
		h.wait(20 * time.Minute)
		if got := h.times("a"); !slices.Equal(got, []int{0, 31, 62, 963}) {
			t.Fatalf("a started at %v", got)
		}
		h.leave()
		h.wait(time.Second)
		h.connect() // not early only because a phone connects
		if n := len(h.calls()); n != 4 {
			t.Fatalf("%d runs", n)
		}
		h.press("a", true, true) // a tap: at 1201
		h.wait(100 * time.Second)
		if got := h.times("a")[4:]; !slices.Equal(got, []int{1201, 1232, 1263}) {
			t.Fatalf("after a tap: %v", got)
		}
		h.f.set(func() { delete(h.f.out, "a") }) // the next run, at 2164, is good
		h.wait(2196*time.Second - 1301*time.Second)
		if got := h.times("a")[7:]; !slices.Equal(got, []int{2164, 2195}) {
			t.Fatalf("after a good run: %v", got)
		}
		h.f.set(func() { h.f.out["a"], h.f.out["a 2"] = bad, bad })
		h.wait(5 * time.Minute)
		n := len(h.calls())
		h.set(Key{ID: "a", Text: "a 2", Every: every}) // a change: at once, and three quick runs again
		h.wait(100 * time.Second)
		if got := h.times("a 2"); len(got) != 3 || len(h.calls()) != n+3 || got[2]-got[0] != 62 {
			t.Errorf("after a change: %v", got)
		}
	})

	bubble(t, "a long interval is not shortened by failures", func(t *testing.T, h *harness) {
		h.f.set(func() { h.f.out["a"] = macro.Output{Code: 1} })
		h.set(key("a", time.Hour))
		h.connect()
		h.wait(5*time.Hour + time.Minute)
		if got := h.times("a"); !slices.Equal(got, []int{0, 3601, 7202, 10803, 14404, 18005}) {
			t.Errorf("a started at %v", got)
		}
	})
}

func TestRemoveDuringRun(t *testing.T) {
	bubble(t, "removed", func(t *testing.T, h *harness) {
		h.f.set(func() { h.f.takes["a"], h.f.ending = 20*time.Second, 3*time.Second })
		h.set(key("a", every), key("b", 0))
		h.connect()
		h.wait(5 * time.Second)
		n := h.changes.Load()
		h.set(key("b", 0))
		if v := h.r.Views(); !slices.Equal(slices.Collect(maps.Keys(v)), []string{"b"}) {
			t.Errorf("views = %+v", v)
		}
		if h.changes.Load() == n {
			t.Error("no OnChange")
		}
		h.press("a", false, false)
		h.wait(time.Hour)
		if ended, _, _, _ := h.f.counts(); !slices.Equal(ended, []string{"a"}) || h.ran(0) != "a" {
			t.Errorf("ran %q, ended %q", h.ran(0), ended)
		}
	})

	bubble(t, "removed and added again", func(t *testing.T, h *harness) {
		h.f.set(func() { h.f.takes["a"], h.f.ending = 20*time.Second, 3*time.Second })
		h.set(key("a", every))
		h.connect()
		h.wait(5 * time.Second)
		h.set()
		h.set(key("a", every))
		h.press("a", true, true) // the old run is only ending
		h.press("a", false, true)
		h.wait(30 * time.Second)
		_, _, _, perKey := h.f.counts()
		if got := h.times("a"); !slices.Equal(got, []int{0, 8}) || perKey != 1 || !h.calls()[1].s.Pressed {
			t.Errorf("a started at %v, %d at once", got, perKey)
		}
		h.shows("a", "a", "")
	})
}

func TestChangeKeys(t *testing.T) {
	bubble(t, "command during a run", func(t *testing.T, h *harness) {
		h.f.set(func() {
			h.f.takes["a"], h.f.takes["a 2"], h.f.ending = 20*time.Second, 20*time.Second, 3*time.Second
		})
		h.set(key("a", every))
		h.connect()
		h.wait(5 * time.Second)
		h.press("a", false, true)
		h.set(Key{ID: "a", Text: "a 2", Every: every})
		if ended, _, _, _ := h.f.counts(); len(ended) != 0 {
			t.Errorf("ended %q before the old run was over", ended)
		}
		h.wait(3 * time.Second)
		if ended, _, _, _ := h.f.counts(); !slices.Equal(ended, []string{"a"}) {
			t.Errorf("ended %q", ended)
		}
		h.shows("a", "", "") // nothing of the old run
		h.wait(20 * time.Second)
		h.shows("a", "a 2", "")
		_, _, _, perKey := h.f.counts()
		if got := h.times("a 2"); !slices.Equal(got, []int{8}) || perKey != 1 {
			t.Errorf("the new command started at %v", got)
		}
	})

	bubble(t, "command, folder and interval", func(t *testing.T, h *harness) {
		project := &model.Project{ID: "p", Name: "Web", Path: "/one"}
		k := Key{ID: "a", Text: "a", Every: time.Hour, Project: project}
		tap := key("t", 0)
		h.set(k, tap)
		h.connect()
		h.press("t", true, true)
		h.wait(time.Minute)

		// The same keys again, and another name of the project: all stays.
		n := h.changes.Load()
		h.set(k, tap)
		project.Name = "New name" // the runner has a copy
		h.set(k, tap)
		h.wait(time.Minute)
		h.shows("a", "a", "")
		if h.changes.Load() != n || len(h.calls()) != 2 {
			t.Errorf("%d changes, ran %q", h.changes.Load()-n, h.ran(2))
		}

		h.f.set(func() { h.f.takes["a"] = 10 * time.Second })
		for what, change := range map[string]func(){
			"folder":   func() { k.Dir = "/two" },
			"project":  func() { k.Project = &model.Project{ID: "q", Name: "Other", Path: "/two"} },
			"interval": func() { k.Every = 2 * time.Hour },
		} {
			n := len(h.calls())
			change()
			h.set(k, tap)
			h.shows("a", "", "")
			if got := h.ran(n); got != "a" {
				t.Fatalf("%s: ran %q", what, got)
			}
			h.wait(time.Minute)
			h.shows("a", "a", "")
		}
		if s := h.calls()[len(h.calls())-1].s; s.Dir != "/two" || s.Project.Name != "Other" {
			t.Errorf("script = %+v", s)
		}

		// Without an interval nothing starts by itself, also after a change.
		n2 := len(h.calls())
		k.Every = 0
		tap.Text = "t 2"
		h.set(k, tap)
		h.wait(5 * time.Hour)
		h.shows("a", "", "")
		h.shows("t", "", "")
		if got := h.ran(n2); got != "" {
			t.Errorf("ran %q", got)
		}
	})
}

func TestViews(t *testing.T) {
	bubble(t, "a tapped run", func(t *testing.T, h *harness) {
		h.f.set(func() {
			h.f.out["a"] = macro.Output{Out: []string{"42%", "full", "@value 42", "@state ok"}, Err: []string{"MARK-err"}}
			h.f.takes["a"] = 5 * time.Second
		})
		h.set(key("a", 0))
		if v := h.view("a"); v.Lines != nil || v.At != 0 || v.Running || v.Error != "" {
			t.Errorf("never run: %+v", v)
		}
		n := h.changes.Load()
		h.press("a", true, true)
		if !h.view("a").Running || h.changes.Load() != n+1 {
			t.Errorf("%+v, %d changes", h.view("a"), h.changes.Load()-n)
		}
		h.wait(5 * time.Second)
		good := h.view("a")
		if good.Running || good.State != "ok" || good.Value == nil || *good.Value != 42 || good.At != model.Ms(time.Now()) ||
			h.changes.Load() != n+2 {
			t.Errorf("%+v, %d changes", good, h.changes.Load()-n)
		}
		h.shows("a", "42%,full", "")

		// What Views returns is the caller's.
		v := h.view("a")
		v.Lines[0], *v.Value = "x", 7
		if again := h.view("a"); again.Lines[0] != "42%" || *again.Value != 42 {
			t.Errorf("changed from outside: %+v", again)
		}

		// A failed run keeps the last good content.
		for _, c := range []struct {
			o    macro.Output
			err  error
			want string
		}{
			{macro.Output{Out: []string{"half"}, Code: 1}, nil, "Exit code 1"},
			{macro.Output{Out: []string{"half"}, Code: -1, TimedOut: true}, nil, "Timed out"},
			{macro.Output{Flooded: true, Code: -1}, nil, "Printed too much"},
			{macro.Output{}, errors.New("File not found"), "File not found"},
		} {
			h.f.set(func() { h.f.out["a"], h.f.fail["a"] = c.o, c.err })
			h.wait(time.Minute)
			h.press("a", true, true)
			h.wait(5 * time.Second)
			h.shows("a", "42%,full", c.want)
			if v := h.view("a"); v.At != good.At || v.State != "ok" || *v.Value != 42 || v.Running {
				t.Errorf("%s: %+v", c.want, v)
			}
		}
		h.f.set(func() { h.f.out["a"], h.f.fail["a"] = macro.Output{Out: []string{}}, nil })
		h.press("a", true, true)
		h.wait(5 * time.Second)
		if v := h.view("a"); v.Value != nil || v.State != "" || v.At <= good.At {
			t.Errorf("%+v", v)
		}
		h.shows("a", "Done", "")
	})

	bubble(t, "the log", func(t *testing.T, h *harness) {
		text := "a MARK-script"
		h.f.set(func() {
			h.f.out[text] = macro.Output{Out: []string{"MARK-out"}, Err: []string{"MARK-err"}, Code: 7}
		})
		h.set(Key{ID: "a", Text: text, Dir: "/MARK-dir", Every: every,
			Project: &model.Project{Name: "MARK-name", Path: "/MARK-path"}})
		h.connect()
		h.wait(time.Minute * 2)
		log := h.log.String()
		if strings.Contains(log, "MARK") || strings.Count(log, `key=a error="Exit code 7"`) != 1 {
			t.Errorf("log = %s", log)
		}
	})
}

func TestRunEndsAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := start(t)
		h.f.set(func() {
			h.f.ending = 3 * time.Second
			for _, id := range []string{"a", "b", "c", "d"} {
				h.f.takes[id] = time.Minute
			}
		})
		h.set(key("a", every), key("b", every), key("c", every), key("d", every))
		h.connect()
		h.wait(time.Second)
		before := time.Now()
		h.cancel()
		<-h.done
		if took := time.Since(before); took != 3*time.Second {
			t.Errorf("Run returned after %v", took)
		}
		ended, all, _, _ := h.f.counts()
		slices.Sort(ended)
		if !slices.Equal(ended, []string{"a", "b", "c"}) || all != 0 || len(h.calls()) != 3 {
			t.Errorf("ended %q, %d still run, %d started", ended, all, len(h.calls()))
		}
		h.press("d", false, true)
		h.press("a", false, true)
	})
}

// A tap that comes before Run is not lost.
func TestPressBeforeRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var ran atomic.Int32
		r := New(Options{Run: func(context.Context, macro.Script) (macro.Output, error) {
			ran.Add(1)
			return macro.Output{}, nil
		}})
		r.Set([]Key{key("a", every)})
		if started, known := r.Press("a"); !started || !known {
			t.Fatal("not started")
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go r.Run(ctx)
		time.Sleep(time.Hour) // no Active: only the tap
		synctest.Wait()
		if ran.Load() != 1 || r.Views()["a"].At == 0 {
			t.Errorf("%d runs, %+v", ran.Load(), r.Views()["a"])
		}
	})
}
