package macro

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
	"deck/internal/platform/fake"
)

type recorder struct {
	active     atomic.Int32
	overlapped atomic.Bool

	mu    sync.Mutex
	lists [][]model.Run
}

func (r *recorder) change(list []model.Run) {
	if r.active.Add(1) != 1 {
		r.overlapped.Store(true)
	}
	defer r.active.Add(-1)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lists = append(r.lists, list)
}

func (r *recorder) all() [][]model.Run {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.lists)
}

type claudeCall struct{ mode, cwd, prompt string }

type claudeRunner struct {
	mu    sync.Mutex
	calls []claudeCall
	err   error
}

func (c *claudeRunner) NewSession(_ context.Context, mode, cwd, prompt string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, claudeCall{mode, cwd, prompt})
	return c.err
}

type rig struct {
	t      *testing.T
	e      *Engine
	f      *fake.Fake
	rec    *recorder
	claude *claudeRunner

	root, home, logs, web string // web is the folder of project "web"
	projects              []model.Project
}

// newRig returns an engine on the fake platform that writes only inside a
// temporary folder. Commands do not read the user's zsh files.
func newRig(t *testing.T) *rig {
	t.Helper()
	root := t.TempDir()
	r := &rig{t: t, f: fake.New(), rec: &recorder{}, claude: &claudeRunner{},
		root: root, home: filepath.Join(root, "home"), logs: filepath.Join(root, "logs")}
	r.web = filepath.Join(r.home, "web")
	if err := os.MkdirAll(r.web, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", r.home)
	t.Setenv("ZDOTDIR", r.home)
	r.projects = []model.Project{{ID: "web", Name: "Web", Path: "~/web"}}
	r.e = New(r.env(), r.rec.change)
	t.Cleanup(r.e.Stop)
	return r
}

func (r *rig) env() Env {
	return Env{Platform: r.f, Path: "/usr/bin:/bin", Home: r.home, LogDir: r.logs, Claude: r.claude}
}

// start runs a macro "m" of the project "web".
func (r *rig) start(steps ...model.Step) string {
	r.t.Helper()
	return r.startMacro(model.Macro{ID: "m", Project: "web", Steps: steps})
}

func (r *rig) startMacro(m model.Macro) string {
	r.t.Helper()
	id, err := r.e.Start(m, r.projects)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

// finish waits for the run to end.
func (r *rig) finish(id string) model.RunDetail {
	r.t.Helper()
	for deadline := time.Now().Add(time.Minute); ; {
		d, ok := r.e.Tail(id)
		if !ok {
			r.t.Fatalf("run %s is gone", id)
		}
		if d.Status != model.RunRunning {
			return d
		}
		if time.Now().After(deadline) {
			r.t.Fatal("the run did not end")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (r *rig) run(steps ...model.Step) model.RunDetail {
	r.t.Helper()
	return r.finish(r.start(steps...))
}

func (r *rig) view(id string) model.Run {
	r.t.Helper()
	for _, v := range r.e.Runs() {
		if v.ID == id {
			return v
		}
	}
	r.t.Fatalf("run %s is not listed", id)
	return model.Run{}
}

func wantOK(t *testing.T, d model.RunDetail) {
	t.Helper()
	if d.Status != model.RunOK || d.Error != "" {
		t.Fatalf("status %q, error %q, tail %q; want ok", d.Status, d.Error, d.Tail)
	}
}

func wantFailed(t *testing.T, d model.RunDetail, short string) {
	t.Helper()
	if d.Status != model.RunFailed || d.Error != short {
		t.Fatalf("status %q, error %q, tail %q; want failed, %q", d.Status, d.Error, d.Tail, short)
	}
}

func delay(ms int) model.Step { return model.Step{Type: model.StepDelay, Ms: ms} }

func TestZeroSteps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		id := r.start()
		v := r.view(id)
		if v.Status != model.RunOK || v.Step != 0 || v.Steps != 0 || v.EndedAt != model.Ms(time.Now()) {
			t.Fatalf("run = %+v", v)
		}
		synctest.Wait()
		if lists := r.rec.all(); len(lists) != 1 || lists[0][0].Status != model.RunOK {
			t.Fatalf("lists = %+v", lists)
		}
	})
}

func TestProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		second := delay(2000)
		second.Label = "Second"
		id := r.start(delay(1000), second)
		synctest.Wait()
		if v := r.view(id); v.Status != model.RunRunning || v.Step != 1 || v.Steps != 2 || v.Label != "Waiting" || v.EndedAt != 0 {
			t.Fatalf("first step: %+v", v)
		}
		if d, _ := r.e.Tail(id); d.ExitCode != nil {
			t.Errorf("exit code without a command: %d", *d.ExitCode)
		}
		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if v := r.view(id); v.Step != 2 || v.Label != "Second" {
			t.Fatalf("second step: %+v", v)
		}
		wantOK(t, r.finish(id))
		synctest.Wait()
		var got []string
		for _, list := range r.rec.all() {
			got = append(got, list[0].Status+" "+strconv.Itoa(list[0].Step))
		}
		want := []string{"running 0", "running 1", "running 2", "ok 2"}
		if !slices.Equal(got, want) {
			t.Errorf("changes = %v, want %v", got, want)
		}
	})
}

func TestBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		first := r.start(delay(10000))
		if _, err := r.e.Start(model.Macro{ID: "m", Steps: []model.Step{delay(1)}}, nil); !errors.Is(err, ErrBusy) {
			t.Fatalf("err = %v, want ErrBusy", err)
		}
		if _, err := r.e.Start(model.Macro{ID: "m"}, nil); !errors.Is(err, ErrBusy) {
			t.Fatalf("no steps: err = %v, want ErrBusy", err)
		}
		wantOK(t, r.finish(first))
		second := r.start(delay(1))
		if second == first {
			t.Error("the run ID was used again")
		}
		if _, ok := r.e.Tail(first); ok {
			t.Error("the finished run stayed after the next one")
		}
		if got := len(r.e.Runs()); got != 1 {
			t.Errorf("%d runs listed, want 1", got)
		}
	})
}

func TestFifthRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		macro := func(id string) model.Macro {
			return model.Macro{ID: id, Steps: []model.Step{delay(20000)}}
		}
		for _, id := range []string{"d", "b", "c", "a"} {
			r.startMacro(macro(id))
		}
		if _, err := r.e.Start(macro("e"), nil); !errors.Is(err, ErrTooMany) {
			t.Fatalf("err = %v, want ErrTooMany", err)
		}
		if ErrTooMany.Error() != "Too many macros running" {
			t.Errorf("message = %q", ErrTooMany)
		}
		if _, err := r.e.Start(macro("a"), nil); !errors.Is(err, ErrBusy) {
			t.Fatalf("err = %v, want ErrBusy", err)
		}
		var ids []string
		for _, v := range r.e.Runs() {
			ids = append(ids, v.MacroID)
		}
		if !slices.Equal(ids, []string{"a", "b", "c", "d"}) {
			t.Errorf("order = %v", ids)
		}
		if !r.e.CancelMacro("b") {
			t.Fatal("CancelMacro = false")
		}
		synctest.Wait()
		r.startMacro(macro("e"))
		synctest.Wait()
		for _, list := range r.rec.all() {
			if !slices.IsSortedFunc(list, func(a, b model.Run) int {
				if a.MacroID < b.MacroID {
					return -1
				}
				return 1
			}) {
				t.Errorf("list not sorted: %+v", list)
			}
		}
		if r.rec.overlapped.Load() {
			t.Error("onChange was called twice at once")
		}
	})
}

func TestCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		first := delay(20000)
		first.OnError = model.OnErrorContinue // does not apply to a cancel
		id := r.start(first, model.Step{Type: model.StepSystem, Op: model.OpLock})
		synctest.Wait()
		if r.e.Cancel("r_nothing") || r.e.CancelMacro("nothing") {
			t.Error("cancelled something that does not exist")
		}
		start := time.Now()
		if !r.e.Cancel(id) {
			t.Fatal("Cancel = false")
		}
		d := r.finish(id)
		if d.Status != model.RunCancelled || d.Error != "Cancelled" {
			t.Fatalf("detail = %+v", d)
		}
		if time.Since(start) > time.Second {
			t.Error("cancel was slow")
		}
		if r.e.Cancel(id) || r.e.CancelMacro("m") {
			t.Error("cancelled a finished run")
		}
		if len(r.f.CallsTo("Lock")) != 0 {
			t.Error("a step ran after the cancel")
		}
	})
}

func TestStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		id := r.start(delay(20000))
		synctest.Wait()
		start := time.Now()
		r.e.Stop()
		if waited := time.Since(start); waited != 0 {
			t.Errorf("Stop waited %v", waited)
		}
		if v := r.view(id); v.Status != model.RunCancelled {
			t.Errorf("run = %+v", v)
		}
		if lists := r.rec.all(); lists[len(lists)-1][0].Status != model.RunCancelled {
			t.Error("Stop returned before the last change was delivered")
		}
		if _, err := r.e.Start(model.Macro{ID: "x"}, nil); err == nil {
			t.Error("Start worked after Stop")
		}
		r.e.Stop()
	})
}

func TestStopGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		e := New(Env{Platform: fake.New()}, func([]model.Run) { <-release })
		if _, err := e.Start(model.Macro{ID: "m"}, nil); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		e.Stop()
		if waited := time.Since(start); waited != 4*time.Second {
			t.Errorf("Stop waited %v, want 4s", waited)
		}
		close(release)
		synctest.Wait()
	})
}

func TestOnChangeMayCallTheEngine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var e *Engine
		var seen atomic.Int32
		e = New(Env{Platform: fake.New()}, func([]model.Run) {
			seen.Add(int32(len(e.Runs())))
		})
		defer e.Stop()
		if _, err := e.Start(model.Macro{ID: "m", Steps: []model.Step{delay(5)}}, nil); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if seen.Load() == 0 {
			t.Error("onChange did not run")
		}
	})
}

func TestMacroIsCopied(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		on := true
		steps := []model.Step{delay(100), {Type: model.StepSystem, Op: model.OpMicMute, Value: &on}}
		id := r.start(steps...)
		synctest.Wait()
		on = false
		steps[1].Op = model.OpLock
		r.projects[0].Name = "changed"
		wantOK(t, r.finish(id))
		if calls := r.f.CallsTo("SetMicMuted"); len(calls) != 1 || calls[0].Args[0] != true {
			t.Errorf("calls = %v", r.f.Calls())
		}
	})
}

func TestPrune(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		id := r.start()
		time.Sleep(10*time.Minute - time.Millisecond)
		synctest.Wait()
		if len(r.e.Runs()) != 1 {
			t.Fatal("the run disappeared early")
		}
		before := len(r.rec.all())
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if len(r.e.Runs()) != 0 {
			t.Fatal("the run stayed")
		}
		if _, ok := r.e.Tail(id); ok {
			t.Error("Tail still knows the run")
		}
		lists := r.rec.all()
		if len(lists) != before+1 || len(lists[len(lists)-1]) != 0 {
			t.Errorf("no change with an empty list: %+v", lists)
		}

		// A newer run of the macro is not removed by the timer of the old one.
		r.start()
		time.Sleep(6 * time.Minute)
		second := r.start()
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if runs := r.e.Runs(); len(runs) != 1 || runs[0].ID != second {
			t.Errorf("runs = %+v", runs)
		}
	})
}

func TestOnErrorContinue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		missing := model.Step{Type: model.StepAppOpen, App: "no.such.app"}
		clip := model.Step{Type: model.StepClipboard, Text: "after"}

		for _, onError := range []string{"", model.OnErrorStop} {
			r.f.Reset()
			missing.OnError = onError
			id := r.start(missing, clip)
			wantFailed(t, r.finish(id), "App not found")
			if v := r.view(id); v.Step != 1 || v.Error != "App not found" {
				t.Errorf("run = %+v", v)
			}
			if len(r.f.CallsTo("SetClipboard")) != 0 {
				t.Errorf("onError %q went on", onError)
			}
		}

		missing.OnError = model.OnErrorContinue
		wantOK(t, r.run(missing, clip))
		if len(r.f.CallsTo("SetClipboard")) != 1 {
			t.Error("the step after the failed one did not run")
		}
		// Also when the last step fails.
		wantOK(t, r.run(clip, missing))
	})
}

func TestFailedStepsListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		missing := model.Step{Type: model.StepAppOpen, App: "no.such.app", OnError: model.OnErrorContinue}
		clip := model.Step{Type: model.StepClipboard, Text: "between"}

		id := r.start(missing, clip, missing)
		d := r.finish(id)
		wantOK(t, d)
		if !slices.Equal(d.Failed, []int{1, 3}) {
			t.Fatalf("failed = %v, want [1 3]", d.Failed)
		}
		want := []string{"Step 1 failed: App not found", "Step 3 failed: App not found"}
		lines := slices.DeleteFunc(slices.Clone(d.Tail), func(l string) bool { return !strings.HasPrefix(l, "Step ") })
		if !slices.Equal(lines, want) {
			t.Errorf("tail = %q, want the lines %q", d.Tail, want)
		}

		d.Failed[0] = 9
		if again, _ := r.e.Tail(id); !slices.Equal(again.Failed, []int{1, 3}) {
			t.Errorf("the returned list is the engine's: %v", again.Failed)
		}

		d = r.run(clip)
		wantOK(t, d)
		encoded, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Failed) != 0 || !strings.Contains(string(encoded), `"failed":[]`) {
			t.Errorf("a run without a failure: %s", encoded)
		}
	})
}

func TestLogHidesDetail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		var log bytes.Buffer
		env := r.env()
		env.Log = slog.New(slog.NewTextHandler(&log, nil))
		r.e.Stop()
		r.e = New(env, nil)
		defer r.e.Stop()

		const marker = "marker-http://inside.example/secret"
		r.f.Fail("OpenApp", errors.New("cannot open "+marker))
		d := r.run(model.Step{Type: model.StepAppOpen, App: safari, OnError: model.OnErrorContinue})
		wantOK(t, d)
		if !slices.Equal(d.Tail, []string{"Step 1 failed: Didn't work", "cannot open " + marker}) {
			t.Errorf("tail = %q", d.Tail)
		}
		written := log.String()
		if strings.Contains(written, "marker-") || strings.Contains(written, "cannot open") {
			t.Errorf("the log holds the detail: %s", written)
		}
		for _, want := range []string{"macro step failed", "type=" + model.StepAppOpen, `error="Didn't work"`} {
			if !strings.Contains(written, want) {
				t.Errorf("the log lacks %q: %s", want, written)
			}
		}
	})
}
