package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/model"
)

// newMacroRig is a mock with -run and -choose, and its editor's server.
func newMacroRig(t *testing.T, run, choose string) *safeRig {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	if err := withMacros(run, choose)(m); err != nil {
		t.Fatal(err)
	}
	m.safeStart.slow = 200 * time.Millisecond
	m.reset()
	s := httptest.NewServer(m.adminHandler())
	t.Cleanup(s.Close)
	return &safeRig{t, m, s.URL}
}

func TestMockChoose(t *testing.T) {
	for state, want := range map[string]string{"ok": "~/Work/web", "gaveup": "", "slow": "~/Work/web"} {
		r := newMacroRig(t, "ok", state)
		if got := into[model.ChosenFolder](r, "POST", "/admin/choose", nil); got.Path != want {
			t.Errorf("%s: %q", state, got.Path)
		}
	}
	newMacroRig(t, "ok", "busy").refusal("POST", "/admin/choose", nil, 409, "A folder is being chosen already")
	newMacroRig(t, "ok", "unsupported").refusal("POST", "/admin/choose", nil, 501,
		"A folder can't be chosen on this computer")

	// One window at a time.
	r := newMacroRig(t, "ok", "slow")
	var both sync.WaitGroup
	var statuses [2]int
	for i := range statuses {
		both.Go(func() { statuses[i], _ = r.call("POST", "/admin/choose", nil) })
	}
	both.Wait()
	slices.Sort(statuses[:])
	if statuses != [2]int{200, 409} {
		t.Errorf("two at once: %v", statuses)
	}

	for _, flags := range [][2]string{{"some", "ok"}, {"ok", "some"}} {
		if err := withMacros(flags[0], flags[1])(&mock{}); err == nil {
			t.Errorf("%v: accepted", flags)
		}
	}
}

// view waits until the run of a macro of the mock is as done says.
func (r *safeRig) view(macro string, done func(model.MacroRunView) bool) model.MacroRunView {
	r.t.Helper()
	id := into[model.ActionResponse](r, "POST", "/admin/macro/run", model.MacroRunRequest{MacroID: macro}).RunID
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		view := into[model.MacroRunView](r, "GET", "/admin/macro/run?id="+id, nil)
		if done(view) {
			return view
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("the run is %+v", view)
		}
	}
}

func stepStatuses(v model.MacroRunView) string {
	var out []string
	for _, s := range v.Steps {
		out = append(out, s.Status)
	}
	return strings.Join(out, ",")
}

// The states of a macro's test that the pages have: each step with its time, and
// the lines of the step that was left running when a wait after it failed.
func TestMockRunSteps(t *testing.T) {
	ended := func(v model.MacroRunView) bool { return v.Run.Status != model.RunRunning }

	v := newMacroRig(t, "ok", "ok").view("m_start", ended)
	if stepStatuses(v) != "ok,ok,ok,ok,ok" || v.Steps[0].Ms != 1200 || v.Because != nil {
		t.Errorf("ok: %+v", v)
	}

	r := newMacroRig(t, "running", "ok")
	v = r.view("m_start", func(v model.MacroRunView) bool { return v.Run.Step == 2 })
	time.Sleep(1200 * time.Millisecond)
	later := into[model.MacroRunView](r, "GET", "/admin/macro/run?id="+v.Run.ID, nil)
	if stepStatuses(later) != "ok,running,,," || later.Steps[1].Ms == 0 || later.Run.Status != model.RunRunning {
		t.Errorf("running: %+v", later)
	}
	into[model.ActionResponse](r, "POST", "/admin/macro/cancel", model.AdminCancel{RunID: v.Run.ID})
	later = into[model.MacroRunView](r, "GET", "/admin/macro/run?id="+v.Run.ID, nil)
	if stepStatuses(later) != "ok,failed,,," || later.Steps[1].Error != "Cancelled" {
		t.Errorf("cancelled: %+v", later)
	}

	v = newMacroRig(t, "failed", "ok").view("m_start", ended)
	if stepStatuses(v) != "ok,ok,ok,failed," || v.Steps[3].Ms != 30000 || v.Steps[3].Error != "Port 3000 didn't open" ||
		v.Run.Step != 4 || v.Run.Error != "Port 3000 didn't open" || v.Detail.ExitCode != nil {
		t.Errorf("failed: %+v", v)
	}
	if v.Because == nil || v.Because.Step != 3 || len(v.Because.Lines) != 3 {
		t.Errorf("because: %+v", v.Because)
	}

	v = newMacroRig(t, "skipped", "ok").view("m_start", ended)
	if stepStatuses(v) != "ok,ok,skipped,ok,ok" {
		t.Errorf("skipped: %+v", v)
	}

	// The macro that always failed still does, and its answer has its steps.
	v = newMacroRig(t, "ok", "ok").view("m_fail", ended)
	if stepStatuses(v) != "failed" || v.Steps[0].Error != "Exit code 1" {
		t.Errorf("m_fail: %+v", v)
	}
}

// A refused template says what was found right.
func TestMockTemplateChecks(t *testing.T) {
	r := newMacroRig(t, "ok", "ok")
	status, data := r.call("POST", "/admin/template/read", templateText{`{"kind":"deck-template","format":2}`})
	var refused model.ErrorResponse
	if status != http.StatusBadRequest || json.Unmarshal(data, &refused) != nil ||
		!slices.Equal(refused.Checks, []bool{true, true, false}) {
		t.Errorf("%d %s", status, data)
	}
}
