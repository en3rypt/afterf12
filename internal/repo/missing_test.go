package repo

// A session says why it shows no Git status, or none of a pull request.

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// missing is what Fill says of the session id: "git=x pull=y", or "" if nothing
// is missing.
func (h *harness) missing(id string) string {
	m := h.fill(id).Missing
	if m == nil {
		return ""
	}
	return fmt.Sprintf("git=%s pull=%s", m.Git, m.Pull)
}

func TestMissing(t *testing.T) {
	t.Run("git", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.list = []Session{{"a", h.repo(statusOf("main"))}, {"plain", tempDir(t)}}
			h.active = false
			h.start()
			pass(0)
			if got := h.missing("a"); got != "git=wait pull=" {
				t.Errorf("before a look: %q", got)
			}
			if got := h.missing("unknown"); got != "git=wait pull=" {
				t.Errorf("a session never heard of: %q", got)
			}
			h.change(func() { h.set.Show = false })
			if got := h.missing("a"); got != "git=off pull=" {
				t.Errorf("switched off: %q", got)
			}
			h.change(func() { h.set.Show, h.active = true, true })
			h.w.Wake()
			pass(0)
			if got := h.missing("plain"); got != "git=none pull=" {
				t.Errorf("no repository: %q", got)
			}
			// The switch of GitHub is off, and the status is there.
			if got := h.missing("a"); got != "git= pull=off" {
				t.Errorf("read: %q", got)
			}
		})
	})

	t.Run("too many", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			for i := range 13 {
				h.list = append(h.list, Session{fmt.Sprint(i), h.repo(statusOf("main"))})
				h.event(fmt.Sprint(i), testEvent("go test", true))
				time.Sleep(time.Millisecond)
			}
			h.start()
			pass(time.Minute)
			if got := h.missing("0"); got != "git=many pull=" {
				t.Errorf("the one with the oldest event: %q", got)
			}
			if got := h.missing("12"); got != "git= pull=off" {
				t.Errorf("the one with the latest: %q", got)
			}
		})
	})

	// A reason that changes is news, though no status comes with it.
	t.Run("a changed reason is told", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.list = []Session{{"plain", tempDir(t)}}
			h.start()
			pass(0)
			h.change(func() {
				if h.changes != 1 {
					t.Errorf("%d calls of OnChange once it is known that there is no repository", h.changes)
				}
				h.changes = 0
			})
			pass(5 * time.Minute)
			h.change(func() {
				if h.changes != 0 {
					t.Errorf("%d calls of OnChange without a change", h.changes)
				}
			})
		})
	})

	for _, c := range []struct {
		name, out, stderr string
		code              int
		pull              string
	}{
		{"found", prJSON(), "", 0, ""},
		{"none", "", "no pull requests found for branch \"main\"", 1, "none"},
		{"not on GitHub", "", "none of the git remotes configured for this repository point to a known GitHub host", 1, "elsewhere"},
		{"signed out", "", "gh auth login", 4, "signedout"},
		{"no answer", "", "could not connect", 1, "failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				h.set.GitHub = true
				dir := h.ghRepo(c.out)
				if c.code != 0 {
					h.answers(dir, c.stderr, c.code)
				}
				h.list = []Session{{"a", dir}}
				h.start()
				pass(time.Minute)
				want := ""
				if c.pull != "" {
					want = "git= pull=" + c.pull
				}
				if got := h.missing("a"); got != want {
					t.Errorf("%q, want %q", got, want)
				}
			})
		})
	}

	t.Run("no tool", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.set.GitHub, h.gh = true, ""
			h.list = []Session{{"a", h.repo(statusOf("main"))}}
			h.start()
			pass(time.Second)
			if got := h.missing("a"); got != "git= pull=tool" {
				t.Errorf("%q", got)
			}
		})
	})

	t.Run("not asked yet", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.list = []Session{{"a", h.repo(statusOf("main"))}}
			h.start()
			pass(0)
			// The switch goes on, and nothing has run since.
			h.change(func() { h.set.GitHub = true })
			if got := h.missing("a"); got != "git= pull=wait" {
				t.Errorf("%q", got)
			}
		})
	})

	t.Run("detached", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.set.GitHub = true
			h.list = []Session{{"a", h.repo(statusOf("(detached)"))}}
			h.start()
			pass(time.Minute)
			if got := h.missing("a"); got != "git= pull=none" || len(h.ghs()) != 0 {
				t.Errorf("%q after %d questions", got, len(h.ghs()))
			}
		})
	})

	t.Run("words", func(t *testing.T) {
		got := []string{
			model.MissingOff, model.MissingNone, model.MissingWait, model.MissingMany,
			model.MissingTool, model.MissingSignedOut, model.MissingFailed, model.MissingElsewhere,
		}
		if fmt.Sprint(got) != "[off none wait many tool signedout failed elsewhere]" {
			t.Errorf("%v", got)
		}
	})
}
