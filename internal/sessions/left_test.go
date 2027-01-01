package sessions

// Every way out of the list is told, so that what was allowed for a session goes
// with it, also when its agent was killed and never said that it ended.

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// leavers returns a table and what it has told, cleared by each call of told.
func leavers() (tb *Table, told func() []string) {
	var left []string
	tb = New(nil)
	tb.OnLeft(func(id string) { left = append(left, id) })
	return tb, func() []string {
		out := left
		left = nil
		slices.Sort(out)
		return out
	}
}

func TestLeft(t *testing.T) {
	t.Run("its own end", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tb, told := leavers()
			tb.Apply(ev("a", "UserPromptSubmit"))
			tb.Apply(ev("b", "UserPromptSubmit"))
			tb.Apply(sub("a", "SessionEnd")) // of a subagent alone
			if got := told(); got != nil {
				t.Errorf("after a subagent ended: %q", got)
			}
			tb.Apply(ev("a", "SessionEnd"))
			tb.Apply(ev("a", "SessionEnd"))
			tb.Apply(ev("never", "SessionEnd"))
			if got := told(); !slices.Equal(got, []string{"a"}) {
				t.Errorf("after its end: %q", got)
			}
		})
	})

	t.Run("a killed agent leaves the roster", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tb, told := leavers()
			roster(tb, live("a", 10, 1), live("b", 11, 2))
			tb.Apply(ev("a", "UserPromptSubmit"))
			roster(tb, live("b", 11, 2))
			if got := told(); got != nil {
				t.Errorf("after one roster without it: %q", got)
			}
			roster(tb, live("b", 11, 2))
			if got := told(); !slices.Equal(got, []string{"a"}) {
				t.Errorf("after two: %q", got)
			}
		})
	})

	t.Run("its process starts another", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tb, told := leavers()
			tb.Apply(evPid("a", "UserPromptSubmit", 10))
			tb.Apply(evPid("b", "UserPromptSubmit", 10)) // as after /clear
			if got := told(); !slices.Equal(got, []string{"a"}) {
				t.Errorf("after /clear: %q", got)
			}
		})
	})

	t.Run("silence without a roster", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tb, told := leavers()
			tb.Apply(ev("a", "Stop"))
			tb.Apply(ev("codex/b", "Stop"))
			time.Sleep(silenceLimit)
			tb.View() // a look alone settles what time changes
			if got := told(); !slices.Equal(got, []string{"a"}) {
				t.Errorf("Claude after ten silent minutes: %q", got)
			}
			time.Sleep(eventLimit - silenceLimit)
			tb.Get("codex/b")
			if got := told(); !slices.Equal(got, []string{"codex/b"}) {
				t.Errorf("Codex after two hours: %q", got)
			}
		})
	})

	t.Run("a finished background session", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tb, told := leavers()
			roster(tb, background("a", "working"))
			roster(tb, background("a", "done"))
			time.Sleep(doneLimit)
			roster(tb, background("a", "done"))
			if got := told(); !slices.Equal(got, []string{"a"}) {
				t.Errorf("half an hour after it finished: %q", got)
			}
		})
	})
}
