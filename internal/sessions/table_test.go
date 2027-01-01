package sessions

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/model"
)

var errRoster = errors.New("no roster")

func ev(id, name string) agent.Event {
	return agent.Event{SessionID: id, Name: name, Cwd: "/work/" + id}
}

func evPid(id, name string, pid int) agent.Event {
	e := ev(id, name)
	e.Pid = pid
	return e
}

func sub(id, name string) agent.Event {
	e := ev(id, name)
	e.AgentID = "agent1"
	return e
}

func live(id string, pid int, started int64) claudecli.Entry {
	return claudecli.Entry{
		SessionID: id, ID: "short" + id, PID: pid, Cwd: "/work/" + id,
		Kind: "interactive", StartedAt: started,
	}
}

func background(id, state string) claudecli.Entry {
	return claudecli.Entry{SessionID: id, ID: "short" + id, Cwd: "/work/" + id, Kind: "background", State: state}
}

func roster(t *Table, entries ...claudecli.Entry) { t.SetRoster(entries, nil) }

func approval(id, kind string) model.Approval {
	return model.Approval{SessionID: id, Kind: kind}
}

func find(t *testing.T, tb *Table, id string) (model.Session, bool) {
	t.Helper()
	view := tb.View()
	i := slices.IndexFunc(view, func(s model.Session) bool { return s.ID == id })
	if i < 0 {
		return model.Session{}, false
	}
	return view[i], true
}

func want(t *testing.T, tb *Table, id string) model.Session {
	t.Helper()
	s, ok := find(t, tb, id)
	if !ok {
		t.Fatalf("session %q is not listed: %+v", id, tb.View())
	}
	return s
}

func wantStatus(t *testing.T, tb *Table, id, status string) {
	t.Helper()
	if got := want(t, tb, id).Status; got != status {
		t.Errorf("status of %q = %q, want %q", id, got, status)
	}
}

// wantSlots checks that exactly these sessions are listed, by slot.
func wantSlots(t *testing.T, tb *Table, slots map[string]int) {
	t.Helper()
	got := map[string]int{}
	last := -1
	for _, s := range tb.View() {
		got[s.ID] = s.Slot
		if s.Slot <= last {
			t.Errorf("view is not ordered by slot: %+v", tb.View())
		}
		last = s.Slot
	}
	if len(got) != len(slots) {
		t.Errorf("slots = %v, want %v", got, slots)
		return
	}
	for id, slot := range slots {
		if s, ok := got[id]; !ok || s != slot {
			t.Errorf("slots = %v, want %v", got, slots)
			return
		}
	}
}

func TestStatusOrder(t *testing.T) {
	entry := func(kind, status, state string) claudecli.Entry {
		e := live("a", 1, 1)
		e.Kind, e.Status, e.State = kind, status, state
		return e
	}
	apply := func(names ...string) func(*Table) {
		return func(tb *Table) {
			for _, n := range names {
				tb.Apply(ev("a", n))
			}
		}
	}
	tests := []struct {
		name string
		do   func(*Table)
		want string
	}{
		{"nothing", apply("SessionStart"), model.StIdle},
		{"prompt", apply("UserPromptSubmit"), model.StBusy},
		{"tool", apply("PreToolUse"), model.StBusy},
		{"post tool alone", apply("PostToolUse"), model.StIdle},
		{"stop", apply("UserPromptSubmit", "Stop"), model.StDone},
		{"stop failure", apply("UserPromptSubmit", "StopFailure"), model.StFailed},
		{"interrupt", apply("UserPromptSubmit", "Interrupt"), model.StIdle},
		{"interrupt after stop", apply("Stop", "PreToolUse", "Interrupt"), model.StDone},
		{"new prompt after stop", apply("Stop", "UserPromptSubmit"), model.StBusy},
		{"new prompt after stop, interrupted", apply("Stop", "UserPromptSubmit", "Interrupt"), model.StIdle},
		{"new prompt after failure, interrupted", apply("StopFailure", "UserPromptSubmit", "Interrupt"), model.StIdle},
		{"stop after failure", apply("StopFailure", "Stop"), model.StDone},
		{"notification", apply("UserPromptSubmit", "Notification"), model.StWaiting},
		{"tool after notification", apply("PreToolUse", "Notification", "PostToolUse"), model.StBusy},
		{"stop after notification", apply("Notification", "Stop"), model.StDone},
		{"tool approval over everything", func(tb *Table) {
			roster(tb, entry("interactive", "waiting", ""))
			tb.Apply(ev("a", "Notification"))
			tb.SetApprovals([]model.Approval{approval("a", model.KindQuestion), approval("a", model.KindTool)})
		}, model.StApproval},
		{"question over waiting", func(tb *Table) {
			tb.Apply(ev("a", "Notification"))
			tb.SetApprovals([]model.Approval{approval("a", model.KindQuestion)})
		}, model.StQuestion},
		{"plan is a question", func(tb *Table) {
			tb.Apply(ev("a", "PreToolUse"))
			tb.SetApprovals([]model.Approval{approval("a", model.KindPlan)})
		}, model.StQuestion},
		{"approval of another session", func(tb *Table) {
			tb.Apply(ev("a", "SessionStart"))
			tb.SetApprovals([]model.Approval{approval("b", model.KindTool)})
		}, model.StIdle},
		{"approval gone", func(tb *Table) {
			tb.Apply(ev("a", "PreToolUse"))
			tb.SetApprovals([]model.Approval{approval("a", model.KindTool)})
			tb.SetApprovals(nil)
		}, model.StBusy},
		{"roster waiting over busy", func(tb *Table) {
			tb.Apply(ev("a", "PreToolUse"))
			roster(tb, entry("interactive", "waiting", ""))
		}, model.StWaiting},
		{"roster busy over failed", func(tb *Table) {
			tb.Apply(ev("a", "StopFailure"))
			roster(tb, entry("interactive", "busy", ""))
		}, model.StBusy},
		{"roster busy over done", func(tb *Table) {
			tb.Apply(ev("a", "Stop"))
			roster(tb, entry("interactive", "busy", ""))
		}, model.StBusy},
		{"background working", func(tb *Table) {
			roster(tb, entry("background", "", "working"))
		}, model.StBusy},
		{"roster failed", func(tb *Table) {
			tb.Apply(ev("a", "Stop"))
			roster(tb, entry("background", "", "failed"))
		}, model.StFailed},
		{"roster unavailable is ignored", func(tb *Table) {
			roster(tb, entry("interactive", "waiting", ""))
			tb.SetRoster(nil, errRoster)
		}, model.StIdle},
		{"missing from the last roster", func(tb *Table) {
			roster(tb, entry("interactive", "busy", ""))
			roster(tb)
		}, model.StIdle},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tb := New(nil)
			test.do(tb)
			wantStatus(t, tb, "a", test.want)
		})
	}
}

func TestRosterIdleEndsBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		idle := live("a", 1, 1)
		idle.Status = "idle"

		// An older roster says nothing about a newer prompt.
		roster(tb, idle)
		tb.Apply(ev("a", "UserPromptSubmit"))
		time.Sleep(time.Minute)
		wantStatus(t, tb, "a", model.StBusy)

		tb.Apply(ev("a", "PreToolUse"))
		time.Sleep(4 * time.Second)
		roster(tb, idle)
		wantStatus(t, tb, "a", model.StBusy)
		time.Sleep(time.Second)
		wantStatus(t, tb, "a", model.StIdle)

		// A later event does not bring busy back.
		tb.Apply(ev("a", "PostToolUse"))
		wantStatus(t, tb, "a", model.StIdle)

		// A subagent's events count as events.
		tb.Apply(ev("a", "PreToolUse"))
		roster(tb, idle)
		time.Sleep(4 * time.Second)
		tb.Apply(sub("a", "PreToolUse"))
		time.Sleep(4 * time.Second)
		wantStatus(t, tb, "a", model.StBusy)
	})
}

func TestSlotStable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		// The first roster fills slots by start time.
		roster(tb, live("c", 3, 30), live("a", 1, 10), live("b", 2, 20))
		wantSlots(t, tb, map[string]int{"a": 0, "b": 1, "c": 2})

		// A freed slot stays empty and nothing moves.
		tb.Apply(ev("b", "SessionEnd"))
		wantSlots(t, tb, map[string]int{"a": 0, "c": 2})
		tb.Apply(ev("c", "UserPromptSubmit"))
		tb.SetApprovals([]model.Approval{approval("c", model.KindTool)})
		wantSlots(t, tb, map[string]int{"a": 0, "c": 2})

		// A new session takes the lowest free slot, however old it says it is.
		tb.Apply(ev("d", "SessionStart"))
		wantSlots(t, tb, map[string]int{"a": 0, "d": 1, "c": 2})
		roster(tb, live("a", 1, 10), live("c", 3, 30), live("d", 4, 5), live("e", 5, 1))
		wantSlots(t, tb, map[string]int{"a": 0, "d": 1, "c": 2, "e": 3})
		if got := want(t, tb, "d").StartedAt; got != 5 {
			t.Errorf("startedAt = %d, want the roster's 5", got)
		}
	})
}

func TestClearKeepsSlot(t *testing.T) {
	setup := func() *Table {
		tb := New(nil)
		for i, id := range []string{"a", "b", "c"} {
			tb.Apply(evPid(id, "SessionStart", 100+i))
		}
		return tb
	}
	after := map[string]int{"a": 0, "b2": 1, "c": 2}

	t.Run("end then start", func(t *testing.T) {
		tb := setup()
		tb.Apply(evPid("a", "SessionEnd", 100))
		tb.Apply(evPid("b", "SessionEnd", 101))
		// Not slot 0, the lowest free one.
		tb.Apply(evPid("b2", "SessionStart", 101))
		wantSlots(t, tb, map[string]int{"b2": 1, "c": 2})
	})
	t.Run("start without an end", func(t *testing.T) {
		tb := setup()
		tb.Apply(evPid("b2", "SessionStart", 101))
		wantSlots(t, tb, after)
	})
	t.Run("seen by the roster", func(t *testing.T) {
		tb := New(nil)
		roster(tb, live("a", 100, 1), live("b", 101, 2), live("c", 102, 3))
		roster(tb, live("a", 100, 1), live("b2", 101, 9), live("c", 102, 3))
		wantSlots(t, tb, after)
	})
	t.Run("a roster read before the end", func(t *testing.T) {
		tb := setup()
		tb.Apply(evPid("b", "SessionEnd", 101))
		tb.Apply(evPid("b2", "SessionStart", 101))
		roster(tb, live("a", 100, 1), live("b", 101, 2), live("c", 102, 3))
		wantSlots(t, tb, after)
	})
	t.Run("same process in one roster", func(t *testing.T) {
		tb := New(nil)
		roster(tb, live("a", 100, 1))
		roster(tb, live("a", 100, 1), live("a2", 100, 2))
		wantSlots(t, tb, map[string]int{"a": 0, "a2": 1})
	})
	t.Run("unknown pid", func(t *testing.T) {
		tb := New(nil)
		tb.Apply(ev("a", "SessionStart"))
		tb.Apply(ev("b", "SessionStart"))
		wantSlots(t, tb, map[string]int{"a": 0, "b": 1})
	})
}

func TestRosterLoss(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		if got := tb.RosterState(); got != "off" {
			t.Errorf("state = %q, want off", got)
		}
		tb.Apply(ev("early", "SessionStart"))
		time.Sleep(silenceLimit - time.Second)
		wantSlots(t, tb, map[string]int{"early": 0})
		time.Sleep(time.Second)
		wantSlots(t, tb, map[string]int{})

		named := live("a", 1, 1)
		named.Name = "API refactor"
		named.Status = "busy"
		roster(tb, named)
		if got := tb.RosterState(); got != "ok" {
			t.Errorf("state = %q, want ok", got)
		}
		// With a good roster, silence removes nothing.
		tb.Apply(ev("b", "SessionStart"))
		time.Sleep(time.Hour)
		wantSlots(t, tb, map[string]int{"a": 0, "b": 1})

		roster(tb, named, live("b", 2, 2))
		tb.SetRoster(nil, errRoster)
		if got := tb.RosterState(); got != "unavailable" {
			t.Errorf("state = %q, want unavailable", got)
		}
		// Tiles stay where they are, and keep their names.
		wantSlots(t, tb, map[string]int{"a": 0, "b": 1})
		if got := want(t, tb, "a").Name; got != "API refactor" {
			t.Errorf("name = %q", got)
		}

		time.Sleep(6 * time.Minute)
		tb.Apply(ev("b", "PostToolUse"))
		time.Sleep(4 * time.Minute)
		tb.SetRoster(nil, errRoster)
		wantSlots(t, tb, map[string]int{"b": 1})
		time.Sleep(6 * time.Minute)
		wantSlots(t, tb, map[string]int{})

		// Hook events alone still build sessions.
		tb.Apply(ev("c", "UserPromptSubmit"))
		wantSlots(t, tb, map[string]int{"c": 0})
		wantStatus(t, tb, "c", model.StBusy)
		if s := want(t, tb, "c"); s.Name != "c" || s.Project != "c" || s.Kind != "interactive" {
			t.Errorf("session = %+v", s)
		}
	})
}

func TestTwoMissesRemove(t *testing.T) {
	tb := New(nil)
	a, b := live("a", 1, 1), live("b", 2, 2)
	roster(tb, a, b)
	tb.Apply(ev("hook", "SessionStart"))

	roster(tb, b)
	wantSlots(t, tb, map[string]int{"a": 0, "b": 1, "hook": 2})
	// Coming back starts the count again.
	roster(tb, a, b)
	wantSlots(t, tb, map[string]int{"a": 0, "b": 1})
	roster(tb, b)
	wantSlots(t, tb, map[string]int{"a": 0, "b": 1})
	// A failed poll is not a roster.
	tb.SetRoster(nil, errRoster)
	roster(tb, b)
	wantSlots(t, tb, map[string]int{"a": 0, "b": 1})
	roster(tb, b)
	wantSlots(t, tb, map[string]int{"b": 1})
}

func TestListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		dead := live("dead", 0, 1)
		entries := []claudecli.Entry{
			dead,
			background("working", "working"),
			background("blocked", "blocked"),
			background("done", "done"),
			background("failed", "failed"),
			background("stopped", "stopped"),
		}
		roster(tb, entries...)
		listed := []string{"working", "blocked", "done", "failed"}
		check := func(ids []string) {
			t.Helper()
			var got []string
			for _, s := range tb.View() {
				got = append(got, s.ID)
			}
			slices.Sort(got)
			ids = slices.Clone(ids)
			slices.Sort(ids)
			if !slices.Equal(got, ids) {
				t.Errorf("listed = %v, want %v", got, ids)
			}
		}
		check(listed)
		if _, ok := tb.Get("dead"); ok {
			t.Error("Get found a session that is not listed")
		}
		time.Sleep(doneLimit - time.Second)
		roster(tb, entries...)
		check(listed)
		time.Sleep(time.Second)
		roster(tb, entries...)
		check([]string{"working", "blocked"})

		// A long roster outage does not make finished sessions new again.
		tb.SetRoster(nil, errRoster)
		time.Sleep(time.Hour)
		roster(tb, entries...)
		check([]string{"working", "blocked"})
	})
}

func TestDoneExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		roster(tb, live("a", 1, 1))
		tb.Apply(ev("a", "UserPromptSubmit"))
		tb.Apply(ev("a", "Stop"))
		wantStatus(t, tb, "a", model.StDone)
		time.Sleep(doneLimit - time.Second)
		wantStatus(t, tb, "a", model.StDone)
		time.Sleep(time.Second)
		wantStatus(t, tb, "a", model.StIdle)

		tb.SetRoster([]claudecli.Entry{background("bg", "done")}, nil)
		wantSlots(t, tb, map[string]int{"a": 0, "bg": 1})
		time.Sleep(doneLimit)
		wantSlots(t, tb, map[string]int{"a": 0})
	})
}

func TestAck(t *testing.T) {
	changes := 0
	tb := New(func() { changes++ })
	tb.Apply(ev("a", "UserPromptSubmit"))
	tb.Apply(ev("a", "Stop"))
	wantStatus(t, tb, "a", model.StDone)

	changes = 0
	tb.Ack("a")
	wantStatus(t, tb, "a", model.StIdle)
	tb.Ack("a")
	tb.Ack("unknown")
	if changes != 1 {
		t.Errorf("onChange ran %d times, want 1", changes)
	}

	tb.Apply(ev("a", "Stop"))
	wantStatus(t, tb, "a", model.StDone)

	// Ack leaves a failure alone.
	tb.Apply(ev("a", "StopFailure"))
	tb.Ack("a")
	wantStatus(t, tb, "a", model.StFailed)
}

func TestSubagentIgnored(t *testing.T) {
	tb := New(nil)
	tb.Apply(ev("a", "UserPromptSubmit"))
	for _, name := range []string{"Stop", "StopFailure", "Interrupt", "Notification", "SessionEnd"} {
		e := sub("a", name)
		e.Cwd = "/elsewhere/worktree"
		tb.Apply(e)
		if s := want(t, tb, "a"); s.Status != model.StBusy || s.Project != "a" {
			t.Errorf("after subagent %s: %+v", name, s)
		}
	}
	tb.Apply(ev("a", "Stop"))
	for _, name := range []string{"PreToolUse", "UserPromptSubmit", "PermissionRequest"} {
		tb.Apply(sub("a", name))
		wantStatus(t, tb, "a", model.StDone)
	}
}

func TestCanStop(t *testing.T) {
	tests := []struct {
		status string
		do     func(*Table)
		can    bool
	}{
		{model.StBusy, func(tb *Table) { tb.Apply(ev("a", "PreToolUse")) }, true},
		{model.StApproval, func(tb *Table) { tb.SetApprovals([]model.Approval{approval("a", model.KindTool)}) }, true},
		{model.StQuestion, func(tb *Table) { tb.SetApprovals([]model.Approval{approval("a", model.KindQuestion)}) }, true},
		{model.StWaiting, func(tb *Table) { tb.Apply(ev("a", "Notification")) }, false},
		{model.StDone, func(tb *Table) { tb.Apply(ev("a", "Stop")) }, false},
		{model.StFailed, func(tb *Table) { tb.Apply(ev("a", "StopFailure")) }, false},
		{model.StIdle, func(*Table) {}, false},
	}
	for _, test := range tests {
		t.Run(test.status, func(t *testing.T) {
			tb := New(nil)
			tb.Apply(ev("a", "SessionStart"))
			test.do(tb)
			s := want(t, tb, "a")
			if s.Status != test.status || s.CanStop != (test.can && claude.InteractiveStop) {
				t.Errorf("status %q canStop %v, want %q %v", s.Status, s.CanStop, test.status, test.can)
			}
		})
	}
	t.Run("background", func(t *testing.T) {
		tb := New(nil)
		roster(tb, background("a", "blocked"))
		if s := want(t, tb, "a"); !s.CanStop || s.Kind != "background" {
			t.Errorf("session = %+v", s)
		}
	})
}

func TestStopping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		// A good roster keeps the session through the long waits below.
		roster(tb, live("a", 1, 1))
		tb.Apply(ev("a", "UserPromptSubmit"))
		stopping := func(on bool) {
			t.Helper()
			if got := want(t, tb, "a").Stopping; got != on {
				t.Errorf("stopping = %v, want %v", got, on)
			}
		}
		for _, name := range []string{"UserPromptSubmit", "Stop", "StopFailure", "Interrupt"} {
			tb.SetStopping("a", true)
			tb.Apply(ev("a", "PostToolUse"))
			stopping(true)
			tb.Apply(ev("a", name))
			stopping(false)
		}
		tb.SetStopping("a", true)
		tb.SetStopping("a", false)
		stopping(false)

		tb.SetStopping("a", true)
		time.Sleep(stopTTL - time.Second)
		stopping(true)
		time.Sleep(time.Second)
		stopping(false)

		tb.SetStopping("unknown", true)
		wantSlots(t, tb, map[string]int{"a": 0})
	})
}

func TestGetAndDescribe(t *testing.T) {
	tb := New(nil)
	if name, project := tb.Describe("a", "/work/web"); name != "web" || project != "web" {
		t.Errorf("unknown: %q %q", name, project)
	}
	if name, project := tb.Describe("a", ""); name != "" || project != "" {
		t.Errorf("no folder: %q %q", name, project)
	}
	if _, ok := tb.Get("a"); ok {
		t.Error("Get found an unknown session")
	}

	e := live("a", 7, 1)
	e.Name, e.Cwd, e.Kind = "API refactor", "/work/web", "background"
	roster(tb, e)
	got, ok := tb.Get("a")
	wantInfo := Info{ID: "a", ShortID: "shorta", Cwd: "/work/web", Name: "API refactor", Kind: "background", PID: 7, Slot: 0}
	if !ok || got != wantInfo {
		t.Errorf("Get = %+v %v, want %+v", got, ok, wantInfo)
	}
	if name, project := tb.Describe("a", "/work/web/server"); name != "API refactor" || project != "server" {
		t.Errorf("known: %q %q", name, project)
	}
	if name, project := tb.Describe("a", ""); name != "API refactor" || project != "web" {
		t.Errorf("known without folder: %q %q", name, project)
	}
}

func TestOnChange(t *testing.T) {
	var tb *Table
	var views [][]model.Session
	// Reading the table from onChange must not block.
	tb = New(func() {
		tb.RosterState()
		views = append(views, tb.View())
	})
	runs := func(n int) {
		t.Helper()
		if len(views) != n {
			t.Errorf("onChange ran %d times, want %d", len(views), n)
		}
	}
	tb.SetRoster(nil, errRoster)
	tb.SetApprovals(nil)
	tb.Apply(agent.Event{Name: "Stop"})
	tb.Apply(ev("unknown", "SessionEnd"))
	runs(0)
	tb.Apply(ev("a", "SessionStart"))
	tb.Apply(ev("a", "PostToolUse"))
	runs(1)
	tb.Apply(ev("a", "PreToolUse"))
	runs(2)
	tb.Apply(ev("a", "SessionEnd"))
	runs(3)
}

func TestOnChangeAfterExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		changes := 0
		tb := New(func() { changes++ })
		tb.Apply(ev("a", "SessionStart"))
		time.Sleep(silenceLimit)
		// Reading does not use up the change.
		wantSlots(t, tb, map[string]int{})
		tb.SetRoster(nil, errRoster)
		if changes != 2 {
			t.Errorf("onChange ran %d times, want 2", changes)
		}
	})
}

func TestConcurrent(t *testing.T) {
	var tb *Table
	tb = New(func() { tb.View() })
	var wg sync.WaitGroup
	for _, id := range []string{"a", "b", "c", "d"} {
		wg.Go(func() {
			for range 50 {
				tb.Apply(ev(id, "PreToolUse"))
				tb.SetRoster([]claudecli.Entry{live(id, 1+int(id[0]), 1)}, nil)
				tb.SetApprovals([]model.Approval{approval(id, model.KindTool)})
				tb.SetStopping(id, true)
				tb.Ack(id)
				tb.Get(id)
				tb.Describe(id, "")
				tb.Apply(ev(id, "SessionEnd"))
			}
		})
	}
	wg.Wait()
}

func TestReleasedWaits(t *testing.T) {
	released := map[string]agent.Event{
		"main agent": ev("a", agent.EvReleased),
		"subagent":   sub("a", agent.EvReleased),
	}
	for name, e := range released {
		for _, goneFirst := range []bool{true, false} {
			order := "released first"
			if goneFirst {
				order = "approval gone first"
			}
			t.Run(name+", "+order, func(t *testing.T) {
				tb := New(nil)
				tb.Apply(ev("a", "PreToolUse"))
				tb.SetApprovals([]model.Approval{approval("a", model.KindTool)})
				if goneFirst {
					tb.SetApprovals(nil)
					tb.Apply(e)
				} else {
					tb.Apply(e)
					wantStatus(t, tb, "a", model.StApproval)
					tb.SetApprovals(nil)
				}
				wantStatus(t, tb, "a", model.StWaiting)

				// A subagent's event keeps it; the main agent's ends it.
				tb.Apply(sub("a", "PostToolUse"))
				wantStatus(t, tb, "a", model.StWaiting)
				tb.Apply(ev("a", "PostToolUse"))
				wantStatus(t, tb, "a", model.StBusy)
			})
		}
	}
}

func TestAnswerClearsNotification(t *testing.T) {
	tb := New(nil)
	tb.Apply(ev("a", "PreToolUse"))
	tb.Apply(ev("a", "Notification"))
	tb.SetApprovals([]model.Approval{approval("a", model.KindTool)})
	wantStatus(t, tb, "a", model.StApproval)
	// Another prompt of the session is still pending, so nothing is cleared.
	tb.SetApprovals([]model.Approval{approval("a", model.KindQuestion)})
	wantStatus(t, tb, "a", model.StQuestion)
	tb.SetApprovals(nil)
	wantStatus(t, tb, "a", model.StBusy)
}

func TestRosterEndsWaiting(t *testing.T) {
	// status is the roster entry of "a" with this status.
	status := func(status string) claudecli.Entry {
		e := live("a", 1, 1)
		e.Status = status
		return e
	}
	for _, mark := range []string{"Notification", agent.EvReleased} {
		for after, done := range map[string]string{"busy": model.StBusy, "idle": model.StIdle} {
			t.Run(mark+", "+after, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					tb := New(nil)
					tb.Apply(ev("a", "PreToolUse"))
					tb.Apply(ev("a", mark))
					time.Sleep(4 * time.Second)
					roster(tb, status(after))
					wantStatus(t, tb, "a", model.StWaiting)
					time.Sleep(time.Second)
					roster(tb, status(after))
					wantStatus(t, tb, "a", done)
				})
			})
		}
		t.Run(mark+", waiting", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tb := New(nil)
				tb.Apply(ev("a", mark))
				time.Sleep(time.Minute)
				roster(tb, status("waiting"))
				wantStatus(t, tb, "a", model.StWaiting)
				// The mark is still there without the roster.
				tb.SetRoster(nil, errRoster)
				wantStatus(t, tb, "a", model.StWaiting)
			})
		})
	}
	t.Run("the latest mark counts", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tb := New(nil)
			tb.Apply(ev("a", "Notification"))
			time.Sleep(time.Minute)
			tb.Apply(sub("a", agent.EvReleased))
			time.Sleep(4 * time.Second)
			roster(tb, status("busy"))
			wantStatus(t, tb, "a", model.StWaiting)
		})
	})
}

func TestEventBeatsOlderRoster(t *testing.T) {
	entry := func(status string) claudecli.Entry {
		e := live("a", 1, 1)
		e.Status, e.Name = status, "API refactor"
		return e
	}
	t.Run("stop", func(t *testing.T) {
		tb := New(nil)
		roster(tb, entry("busy"))
		tb.Apply(ev("a", "Stop"))
		wantStatus(t, tb, "a", model.StDone)
		// The rest of the older roster still counts.
		if got := want(t, tb, "a").Name; got != "API refactor" {
			t.Errorf("name = %q", got)
		}
		// A newer roster counts again.
		roster(tb, entry("busy"))
		wantStatus(t, tb, "a", model.StBusy)
	})
	t.Run("approval gone", func(t *testing.T) {
		tb := New(nil)
		tb.Apply(ev("a", "PreToolUse"))
		tb.SetApprovals([]model.Approval{approval("a", model.KindTool)})
		roster(tb, entry("waiting"))
		tb.SetApprovals(nil)
		wantStatus(t, tb, "a", model.StBusy)
	})
	t.Run("post tool", func(t *testing.T) {
		tb := New(nil)
		roster(tb, entry("busy"))
		tb.Apply(ev("a", "PostToolUse"))
		wantStatus(t, tb, "a", model.StBusy)
	})
}

func TestBlockedWaits(t *testing.T) {
	tb := New(nil)
	roster(tb, background("a", "blocked"))
	wantStatus(t, tb, "a", model.StWaiting)
	roster(tb, background("a", "working"))
	wantStatus(t, tb, "a", model.StBusy)
	roster(tb, background("a", "blocked"))
	wantStatus(t, tb, "a", model.StWaiting)
}

func TestBackgroundDone(t *testing.T) {
	step := func(tb *Table, state string) {
		time.Sleep(time.Second)
		roster(tb, background("a", state))
	}
	for _, from := range []string{"working", "blocked"} {
		t.Run(from+" to done", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tb := New(nil)
				step(tb, from)
				step(tb, "done")
				wantStatus(t, tb, "a", model.StDone)
				tb.Ack("a")
				step(tb, "done")
				wantStatus(t, tb, "a", model.StIdle)
			})
		})
	}
	t.Run("first seen done", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tb := New(nil)
			step(tb, "done")
			wantStatus(t, tb, "a", model.StIdle)
			step(tb, "done")
			wantStatus(t, tb, "a", model.StIdle)
		})
	})
	t.Run("after a Stop", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tb := New(nil)
			step(tb, "working")
			time.Sleep(time.Second)
			tb.Apply(ev("a", "Stop"))
			tb.Ack("a")
			step(tb, "done")
			wantStatus(t, tb, "a", model.StIdle)

			// The next turn is a new one.
			step(tb, "working")
			step(tb, "done")
			wantStatus(t, tb, "a", model.StDone)
		})
	})
}

func TestOldFinishedHidden(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		finished := func(id, state string, age time.Duration) claudecli.Entry {
			e := background(id, state)
			e.StartedAt = model.Ms(time.Now().Add(-age))
			return e
		}
		entries := []claudecli.Entry{
			finished("olddone", "done", 12*time.Hour),
			finished("oldfailed", "failed", 13*time.Hour),
			finished("recent", "done", 11*time.Hour),
			background("nostart", "done"),
		}
		roster(tb, entries...)
		listed := map[string]int{"recent": 0, "nostart": 1}
		wantSlots(t, tb, listed)
		roster(tb, entries...)
		wantSlots(t, tb, listed)

		// Only the first entry is judged by its age: a turn that ends later
		// counts from then.
		roster(tb, append(entries, finished("long", "working", 24*time.Hour))...)
		roster(tb, append(entries, finished("long", "done", 24*time.Hour))...)
		if _, ok := find(t, tb, "long"); !ok {
			t.Errorf("a session that just finished is hidden: %+v", tb.View())
		}
	})
}

func TestStoppingIgnoresSubagents(t *testing.T) {
	tb := New(nil)
	tb.Apply(ev("a", "UserPromptSubmit"))
	tb.SetStopping("a", true)
	for _, name := range []string{"UserPromptSubmit", "Stop", "StopFailure", "Interrupt", agent.EvReleased} {
		tb.Apply(sub("a", name))
		if !want(t, tb, "a").Stopping {
			t.Fatalf("%s from a subagent cleared stopping", name)
		}
	}
	tb.Apply(ev("a", "Stop"))
	if want(t, tb, "a").Stopping {
		t.Error("the main agent's Stop left stopping")
	}
}

func TestSince(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		since := func(id string) int64 { return want(t, tb, id).Since }
		check := func(what, id, status string, at time.Time) {
			t.Helper()
			wantStatus(t, tb, id, status)
			if got := since(id); got != at.UnixMilli() {
				t.Errorf("%s: since = %d, want %d", what, got, at.UnixMilli())
			}
		}
		started := time.Now()
		time.Sleep(time.Hour)

		// Seen first by the roster: one at work has worked since it started, any
		// other came into its status when it was seen.
		busy, idle := live("busy", 1, started.UnixMilli()), live("idle", 2, started.UnixMilli())
		busy.Status, idle.Status = "busy", "idle"
		seen := time.Now()
		roster(tb, busy, idle)
		check("first seen busy", "busy", model.StBusy, started)
		check("first seen idle", "idle", model.StIdle, seen)

		// A poll without a change keeps the time.
		time.Sleep(time.Minute)
		roster(tb, busy, idle)
		check("polled again", "busy", model.StBusy, started)
		check("polled again", "idle", model.StIdle, seen)

		// Each change of the status sets it, by an event or by a request.
		time.Sleep(time.Minute)
		changed := time.Now()
		tb.Apply(ev("idle", "UserPromptSubmit"))
		check("a prompt", "idle", model.StBusy, changed)
		time.Sleep(time.Minute)
		changed = time.Now()
		tb.SetApprovals([]model.Approval{approval("idle", model.KindTool)})
		check("a request", "idle", model.StApproval, changed)
		time.Sleep(time.Minute)
		changed = time.Now()
		tb.Apply(ev("idle", "Stop"))
		tb.SetApprovals(nil)
		check("done", "idle", model.StDone, changed)

		// So does what time alone changes, from the view that first shows it.
		time.Sleep(doneLimit)
		changed = time.Now()
		check("no longer done", "idle", model.StIdle, changed)

		// A session that an event brings has its status since then.
		time.Sleep(time.Minute)
		changed = time.Now()
		tb.Apply(ev("new", "PreToolUse"))
		check("a new one", "new", model.StBusy, changed)
	})
}
