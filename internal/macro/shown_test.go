package macro

import (
	"errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// A phone gets the label, state, time and short error of each step of a run that
// has more than one, and how long the run has taken.
func TestStepsShown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		detail := func(id string) model.RunDetail {
			t.Helper()
			d, ok := r.e.Tail(id)
			if !ok {
				t.Fatalf("run %s is gone", id)
			}
			return d
		}
		named := delay(1500)
		named.Label = "Wait for the build"
		id := r.start(named, delay(2000), delay(500))
		time.Sleep(2200 * time.Millisecond)
		synctest.Wait()
		d := detail(id)
		want := model.List[model.StepShown]{
			{Label: "Wait for the build", Status: "ok", Ms: 1500},
			{Label: "Waiting", Status: "running", Ms: 700},
			{Label: "Waiting"},
		}
		if d.Ms != 2200 || !reflect.DeepEqual(d.Steps, want) {
			t.Errorf("while running: %d ms, %+v", d.Ms, d.Steps)
		}
		r.finish(id)
		time.Sleep(time.Minute)
		if d := detail(id); d.Ms != 4000 || d.Steps[2].Ms != 500 || d.Steps[2].Status != "ok" {
			t.Errorf("a minute after the end: %d ms, %+v", d.Ms, d.Steps)
		}

		r.f.Fail("OpenURL", errors.New("no browser"))
		id = r.start(model.Step{Type: model.StepURLOpen, URL: "http://localhost/marker"}, delay(100))
		r.finish(id)
		want = model.List[model.StepShown]{
			{Label: "Opening page", Status: "failed", Error: "Didn't work"}, {Label: "Waiting"},
		}
		if d := detail(id); !reflect.DeepEqual(d.Steps, want) {
			t.Errorf("failed: %+v", d.Steps)
		}

		// One step says everything itself.
		id = r.start(delay(700))
		time.Sleep(300 * time.Millisecond)
		if d := detail(id); d.Steps != nil || d.Ms != 300 {
			t.Errorf("one step: %d ms, %+v", d.Ms, d.Steps)
		}
		r.finish(id)
	})
}
