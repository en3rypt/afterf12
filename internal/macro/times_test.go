package macro

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// steps returns the steps of a run as the editor gets them.
func (r *rig) steps(id string) []model.StepView {
	r.t.Helper()
	v, ok := r.e.Detail(id)
	if !ok {
		r.t.Fatalf("run %s is gone", id)
	}
	return v.Steps
}

// The editor is told how long each step took or has taken. The time is that of
// the bubble, which goes on only when every goroutine waits.
func TestStepTimes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		id := r.start(delay(1500), delay(2000), delay(500))
		time.Sleep(2200 * time.Millisecond)
		synctest.Wait()
		want := []model.StepView{{Status: "ok", Ms: 1500}, {Status: "running", Ms: 700}, {}}
		if got := r.steps(id); !slices.Equal(got, want) {
			t.Errorf("while running: %+v", got)
		}
		v, _ := r.e.Detail(id)
		if v.Run.ID != id || v.Run.Step != 2 || v.Detail.ID != id || v.Detail.Status != model.RunRunning || v.Because != nil {
			t.Errorf("view = %+v", v)
		}
		r.finish(id)
		want = []model.StepView{{Status: "ok", Ms: 1500}, {Status: "ok", Ms: 2000}, {Status: "ok", Ms: 500}}
		if got := r.steps(id); !slices.Equal(got, want) {
			t.Errorf("at the end: %+v", got)
		}

		// A step that fails and lets the run go on, and one that stops it.
		r.f.Fail("OpenURL", errors.New("no browser"))
		r.f.Fail("SetClipboard", errors.New("no clipboard"))
		id = r.start(
			model.Step{Type: model.StepURLOpen, URL: "http://localhost", OnError: model.OnErrorContinue},
			model.Step{Type: model.StepClipboard, Text: "x"},
			delay(100))
		r.finish(id)
		want = []model.StepView{
			{Status: "failed", Error: "Didn't work"}, {Status: "failed", Error: "Didn't work"}, {},
		}
		if got := r.steps(id); !slices.Equal(got, want) {
			t.Errorf("failed: %+v", got)
		}

		id = r.start(delay(10000), delay(100))
		time.Sleep(300 * time.Millisecond)
		r.e.Cancel(id)
		r.finish(id)
		want = []model.StepView{{Status: "failed", Ms: 300, Error: "Cancelled"}, {}}
		if got := r.steps(id); !slices.Equal(got, want) {
			t.Errorf("cancelled: %+v", got)
		}

		// A run that can't start has no step that did.
		id = r.startMacro(model.Macro{ID: "lost", Project: "gone", Steps: []model.Step{delay(1)}})
		if got := r.steps(id); !slices.Equal(got, []model.StepView{{}}) {
			t.Errorf("no project: %+v", got)
		}
		if _, ok := r.e.Detail("r_none"); ok {
			t.Error("a run that isn't there")
		}
	})
}
