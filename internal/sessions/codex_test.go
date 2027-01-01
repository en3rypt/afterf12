package sessions

import (
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/agent"
	"deck/internal/model"
)

// codex is an event of the Codex session with the ID text, in cwd.
func codex(text, name, cwd string, pid int) agent.Event {
	return agent.Event{Source: "codex", SessionID: "codex/" + text, Name: name, Cwd: cwd, Pid: pid}
}

func wantNames(t *testing.T, tb *Table, names map[string]string) {
	t.Helper()
	view := tb.View()
	if len(view) != len(names) {
		t.Errorf("listed %+v, want %v", view, names)
	}
	for id, name := range names {
		if got := want(t, tb, id).Name; got != name {
			t.Errorf("name of %q = %q, want %q", id, got, name)
		}
	}
}

func TestCodexSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		tb.Apply(codex("a", "SessionStart", "/work/web", 7))
		got := want(t, tb, "codex/a")
		wanted := model.Session{
			ID: "codex/a", Source: "codex", Name: "web", Project: "Codex", Kind: "interactive",
			Status: model.StIdle, StartedAt: model.Ms(time.Now()), Since: model.Ms(time.Now()),
		}
		if got != wanted {
			t.Errorf("session %+v, want %+v", got, wanted)
		}
		if name, project := tb.Describe("codex/a", "/work/web/server"); name != "web" || project != "Codex" {
			t.Errorf("Describe: %q %q", name, project)
		}
		info, ok := tb.Get("codex/a")
		wantInfo := Info{ID: "codex/a", Cwd: "/work/web", Name: "web", Kind: "interactive", PID: 7}
		if !ok || info != wantInfo || info.Source() != "codex" {
			t.Errorf("Get = %+v %v", info, ok)
		}
		if (Info{ID: "a"}).Source() != "claude" {
			t.Error("a session without a prefix is Claude's")
		}

		// The states; none of them can be stopped.
		apply := func(name string) { tb.Apply(codex("a", name, "/work/web", 7)) }
		for _, step := range []struct{ event, status string }{
			{"UserPromptSubmit", model.StBusy},
			{"PermissionRequest", model.StBusy},
			{agent.EvReleased, model.StWaiting},
			{"PostToolUse", model.StBusy},
			{"Stop", model.StDone},
			{"Interrupt", model.StIdle},
			{"UserPromptSubmit", model.StBusy},
			{"Interrupt", model.StIdle},
			{agent.EvReleased, model.StWaiting},
			{"SessionStart", model.StIdle},
		} {
			apply(step.event)
			got := want(t, tb, "codex/a")
			if got.Status != step.status || got.CanStop {
				t.Errorf("after %s: %q, can stop %v, want %q", step.event, got.Status, got.CanStop, step.status)
			}
		}
		apply("UserPromptSubmit")
		tb.SetApprovals([]model.Approval{approval("codex/a", model.KindTool)})
		if got := want(t, tb, "codex/a"); got.Status != model.StApproval || got.CanStop {
			t.Errorf("with a request: %+v", got)
		}
	})
}

func TestCodexSameFolder(t *testing.T) {
	tb := New(nil)
	tb.Apply(codex("a", "SessionStart", "/work/web", 0))
	tb.Apply(codex("b", "SessionStart", "/work/web", 0))
	tb.Apply(codex("c", "SessionStart", "/work/web", 0))
	tb.Apply(codex("d", "SessionStart", "/work/api", 0))
	// A Claude session keeps the folder's name, and does not count.
	tb.Apply(agent.Event{Source: "claude", SessionID: "e", Name: "SessionStart", Cwd: "/work/web"})
	wantNames(t, tb, map[string]string{
		"codex/a": "web", "codex/b": "web 2", "codex/c": "web 3", "codex/d": "api", "e": "web",
	})

	// A name stays for life, and a free number is given again.
	tb.Apply(codex("a", "SessionEnd", "/work/web", 0))
	tb.Apply(codex("b", "Stop", "/work/web", 0))
	wantNames(t, tb, map[string]string{"codex/b": "web 2", "codex/c": "web 3", "codex/d": "api", "e": "web"})
	tb.Apply(codex("f", "SessionStart", "/work/web", 0))
	wantNames(t, tb, map[string]string{
		"codex/b": "web 2", "codex/c": "web 3", "codex/d": "api", "e": "web", "codex/f": "web",
	})
	// A session that changes its folder is named after the new one.
	tb.Apply(codex("c", "UserPromptSubmit", "/work/api", 0))
	wantNames(t, tb, map[string]string{
		"codex/b": "web 2", "codex/c": "api 2", "codex/d": "api", "e": "web", "codex/f": "web",
	})
}

// Codex runs its sessions in one background process, so a process ID says
// nothing about which session replaced which.
func TestCodexSameProcess(t *testing.T) {
	tb := New(nil)
	tb.Apply(evPid("claude-1", "SessionStart", 7))
	tb.Apply(codex("a", "SessionStart", "/work/web", 7))
	tb.Apply(codex("b", "SessionStart", "/work/api", 7))
	wantSlots(t, tb, map[string]int{"claude-1": 0, "codex/a": 1, "codex/b": 2})

	// A new Claude session of that process takes over Claude's slot only.
	tb.Apply(evPid("claude-2", "SessionStart", 7))
	wantSlots(t, tb, map[string]int{"claude-2": 0, "codex/a": 1, "codex/b": 2})
	roster(tb, live("claude-3", 7, 1))
	wantSlots(t, tb, map[string]int{"claude-3": 0, "codex/a": 1, "codex/b": 2})

	// And the slot a Codex session left is not saved for its process: a Claude
	// session of that process gets the lowest free slot, not the one left last.
	tb = New(nil)
	tb.Apply(codex("a", "SessionStart", "/work/web", 9))
	tb.Apply(codex("b", "SessionStart", "/work/web", 9))
	tb.Apply(codex("c", "SessionStart", "/work/web", 9))
	tb.Apply(codex("a", "SessionEnd", "/work/web", 9))
	tb.Apply(codex("b", "SessionEnd", "/work/web", 9))
	wantSlots(t, tb, map[string]int{"codex/c": 2})
	tb.Apply(evPid("claude-1", "SessionStart", 9))
	wantSlots(t, tb, map[string]int{"claude-1": 0, "codex/c": 2})
}

func TestCodexTwoHours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		tb.Apply(codex("a", "Stop", "/work/web", 0))
		// Claude's 10 minutes without a roster are not for Codex.
		time.Sleep(2*time.Hour - time.Millisecond)
		want(t, tb, "codex/a")
		// Any event starts the two hours again, a subagent's too.
		e := codex("a", "PostToolUse", "/work/web", 0)
		e.AgentID = "ag_1"
		tb.Apply(e)
		time.Sleep(2*time.Hour - time.Millisecond)
		want(t, tb, "codex/a")
		time.Sleep(time.Millisecond)
		if view := tb.View(); len(view) != 0 {
			t.Errorf("still listed: %+v", view)
		}
		if _, ok := tb.Get("codex/a"); ok {
			t.Error("still known")
		}
		// Its number is free again.
		tb.Apply(codex("b", "SessionStart", "/work/web", 0))
		wantNames(t, tb, map[string]string{"codex/b": "web"})
	})
}

func TestCodexRosterNeverRemoves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := New(nil)
		roster(tb, live("claude-1", 100, 1))
		tb.Apply(codex("a", "UserPromptSubmit", "/work/web", 100))
		for range 3 {
			time.Sleep(time.Minute)
			roster(tb)
		}
		wantSlots(t, tb, map[string]int{"codex/a": 1})
		wantStatus(t, tb, "codex/a", model.StBusy)

		tb.SetRoster(nil, errRoster)
		time.Sleep(time.Hour)
		wantStatus(t, tb, "codex/a", model.StBusy)

		// What a roster says never reaches a Codex session.
		e := live("codex/a", 100, 1)
		e.Name, e.Status = "from the roster", "waiting"
		roster(tb, e)
		got := want(t, tb, "codex/a")
		if got.Name != "web" || got.Status != model.StBusy {
			t.Errorf("session %+v", got)
		}
	})
}
