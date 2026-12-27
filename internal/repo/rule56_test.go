package repo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/agent"
	"deck/internal/model"
)

func dirs(runs []ran) []string {
	var list []string
	for _, r := range runs {
		list = append(list, r.dir)
	}
	slices.Sort(list)
	return list
}

// TestRule56: Git runs only for folders of listed sessions, only while a phone
// is connected and the setting is on, and within the limits of 48.2.
func TestRule56(t *testing.T) {
	t.Run("who and when", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			a, b, unlisted := h.repo(statusOf("main")), h.repo(statusOf("main")), h.repo(statusOf("main"))
			write(t, filepath.Join(a, "sub", "file"), "", 0o644)
			// The home folder is a repository, and a session works below it.
			write(t, filepath.Join(h.home, ".git", "HEAD"), "ref: refs/heads/main\n", 0o644)
			write(t, filepath.Join(h.home, ".git", "commondir"), ".", 0o644)
			write(t, filepath.Join(h.home, "work", "file"), "", 0o644)
			plain := tempDir(t)
			h.list = []Session{
				{"a", a}, {"a2", filepath.Join(a, "sub")}, {"b", b}, {"home", h.home},
				{"below", filepath.Join(h.home, "work")}, {"plain", plain},
				{"gone", filepath.Join(plain, "gone")}, {"none", ""}, {"relative", "."},
			}
			h.active = false
			h.start()

			// No phone.
			h.w.Wake()
			h.event("a", agent.Event{Cwd: a})
			pass(20 * time.Minute)
			if n := len(h.git()); n != 0 {
				t.Fatalf("%d runs with no phone", n)
			}

			// The setting is off.
			h.change(func() { h.active, h.set.Show = true, false })
			h.w.Wake()
			h.event("a", agent.Event{Cwd: a})
			pass(20 * time.Minute)
			if n := len(h.git()); n != 0 {
				t.Fatalf("%d runs with the setting off", n)
			}

			// On: each repository of a listed session once, in its top folder.
			h.change(func() { h.set.Show = true })
			h.w.Wake()
			pass(0)
			want := []string{a, b}
			slices.Sort(want)
			if got := dirs(h.git()); !slices.Equal(got, want) {
				t.Fatalf("ran in %v, want %v", got, want)
			}
			for _, r := range h.git() {
				if !slices.Equal(r.args, gitCommand(h.standIn, "/stand-in/git", r.dir)) || !slices.Equal(r.env, gitEnv(h.home)) {
					t.Errorf("ran %q with %q", r.args, r.env)
				}
			}
			for _, id := range []string{"home", "below", "plain", "gone", "none", "relative"} {
				if s := h.fill(id); s.Repo != nil {
					t.Errorf("%s has a status", id)
				}
			}
			if s := h.fill("a2"); s.Repo == nil || s.Repo.Branch != "main" || s.Repo.Commit != "1a2b3c4" {
				t.Errorf("a2: %+v", s.Repo)
			}

			// An event of a session that isn't listed runs nothing there.
			h.reset()
			h.event("other", agent.Event{Cwd: unlisted})
			pass(5 * time.Minute)
			for _, r := range h.git() {
				if r.dir != a && r.dir != b {
					t.Errorf("ran in %s", r.dir)
				}
			}

			// Without events every 60 s.
			h.reset()
			pass(3 * time.Minute)
			if n := len(h.git()); n != 6 {
				t.Errorf("%d runs in 3 minutes, want 6", n)
			}

			// The phone leaves, and then the setting goes off.
			for _, off := range []func(){
				func() { h.active = false },
				func() { h.active, h.set.Show = true, false },
			} {
				h.change(off)
				h.reset()
				h.event("a", agent.Event{})
				pass(10 * time.Minute)
				if n := len(h.git()); n != 0 {
					t.Errorf("%d runs while off", n)
				}
			}
		})
	})

	t.Run("delays", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			a := h.repo(statusOf("main"))
			h.list = []Session{{"a", a}}
			h.start()
			pass(0)
			start := time.Now()
			since := func() []time.Duration {
				var list []time.Duration
				for _, r := range h.git() {
					list = append(list, r.at.Sub(start))
				}
				return list
			}
			pass(20 * time.Second)
			h.event("a", agent.Event{}) // at 20 s: 1 s later
			pass(2 * time.Second)
			h.event("a", agent.Event{}) // at 22 s: 5 s after the run at 21 s
			pass(2 * time.Second)
			h.event("a", agent.Event{}) // at 24 s: joins it
			pass(10 * time.Second)      // 34 s
			// A stream of events doesn't put the run off.
			for range 100 {
				h.event("a", agent.Event{})
				pass(100 * time.Millisecond)
			}
			// 44 s: it ran at 35 s and 40 s; the last events are run at 45 s.
			pass(2 * time.Minute)
			want := []time.Duration{0, 21, 26, 35, 40, 45, 105}
			for i := range want {
				want[i] *= time.Second
			}
			if got := since(); !slices.Equal(got, want) {
				t.Errorf("ran at %v, want %v", got, want)
			}
		})
	})

	t.Run("at most 12, one at a time", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			var tops []string
			for i := range 15 {
				tops = append(tops, h.repo(statusOf("main")))
				h.list = append(h.list, Session{fmt.Sprint(i), tops[i]})
			}
			// The last three have events, the latest ones.
			h.active = false
			h.start()
			for i := 12; i < 15; i++ {
				h.event(fmt.Sprint(i), agent.Event{})
				pass(time.Second)
			}
			h.change(func() { h.active = true })
			h.w.Wake()
			pass(2 * time.Second)
			got := dirs(h.git())
			want := slices.Concat(tops[:9], tops[12:])
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("ran in\n%v\nwant\n%v", got, want)
			}
			for i := range 15 {
				if has := h.fill(fmt.Sprint(i)).Repo != nil; has != slices.Contains(want, tops[i]) {
					t.Errorf("repository %d shown: %v", i, has)
				}
			}
			pass(5 * time.Minute)
			if h.most != 1 {
				t.Errorf("%d runs at once", h.most)
			}

			// An event brings one of the others in, and the oldest goes.
			h.reset()
			h.event("10", agent.Event{})
			pass(3 * time.Second)
			if got := dirs(h.git()); !slices.Contains(got, tops[10]) {
				t.Errorf("after its event: ran in %v", got)
			}
			if h.fill("10").Repo == nil || h.fill("8").Repo != nil {
				t.Error("the choice didn't follow the event")
			}
		})
	})

	t.Run("rest after a failure", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			a := h.repo(statusOf("main", "? new"))
			h.list = []Session{{"a", a}}
			h.start()
			pass(0)
			first := h.fill("a").Repo
			write(t, filepath.Join(a, ".exit"), "128", 0o644)
			write(t, filepath.Join(a, ".status"), statusOf("other"), 0o644)
			pass(time.Minute)
			failed := h.fill("a").Repo
			want := *first
			want.Failed = true
			if failed == nil || *failed != want {
				t.Fatalf("after a failure: %+v, want %+v", failed, want)
			}
			h.reset()
			start := time.Now()
			for range 29 {
				h.event("a", agent.Event{})
				h.w.Wake()
				pass(10 * time.Second)
			}
			if n := len(h.git()); n != 0 {
				t.Fatalf("%d runs within %v of a failure", n, time.Since(start))
			}
			remove(t, filepath.Join(a, ".exit"))
			pass(10 * time.Second)
			if n := len(h.git()); n != 1 || h.git()[0].at.Sub(start) != 5*time.Minute {
				t.Errorf("after the rest: %d runs %v", n, h.git())
			}
			if got := h.fill("a").Repo; got == nil || got.Failed || got.Branch != "other" || got.Untracked != 0 {
				t.Errorf("after the rest: %+v", got)
			}

			// Without older values only the failure is known.
			b := h.repo("")
			write(t, filepath.Join(b, ".exit"), "1", 0o644)
			h.change(func() { h.list = []Session{{"b", b}} })
			h.event("b", agent.Event{})
			pass(2 * time.Second)
			if got := h.fill("b").Repo; got == nil || *got != (model.RepoView{Failed: true}) {
				t.Errorf("a first failure: %+v", got)
			}
			// at 0 says that there are no older values: it is sent, and a
			// second failure leaves it.
			pass(6 * time.Minute)
			got := h.fill("b").Repo
			data, err := json.Marshal(got)
			if err != nil || got.At != 0 || !strings.Contains(string(data), `"at":0`) {
				t.Errorf("after a second failure: %s %v", data, err)
			}
			if first.At <= 0 || failed.At != first.At {
				t.Errorf("older values: at %d, then %d", first.At, failed.At)
			}
		})
	})

	t.Run("5 s and 4 MiB", func(t *testing.T) {
		h := newHarness(t)
		if h.w.gitLimit != 5*time.Second || gitMax != 4<<20 {
			t.Errorf("limits %v and %d", h.w.gitLimit, gitMax)
		}
		status := func(file, content string) gitResult {
			dir := h.repo(statusOf("main"))
			write(t, filepath.Join(dir, file), content, 0o644)
			return h.w.status(t.Context(), find(dir, h.home))
		}
		h.w.gitLimit = time.Minute
		if res := status(".big", "4000"); res.failed || res.branch != "main" {
			t.Errorf("under 4 MiB: %+v", res)
		}
		if res := status(".big", "5000"); !res.failed {
			t.Error("over 4 MiB: not failed")
		}
		if res := status(".exit", "1"); !res.failed {
			t.Error("exit 1: not failed")
		}
		h.w.gitLimit = 200 * time.Millisecond
		start := time.Now()
		if res := status(".sleep", ""); !res.failed {
			t.Error("too slow: not failed")
		}
		if d := time.Since(start); d > 30*time.Second {
			t.Errorf("too slow: ended after %v", d)
		}
	})

	t.Run("Event never blocks", func(t *testing.T) {
		h := newHarness(t)
		// Nothing runs the Watcher.
		for i := range 3 * maxSessions {
			h.event(fmt.Sprint(i), agent.Event{Edited: true})
		}
		if n := len(h.w.sessions); n != maxSessions {
			t.Errorf("%d sessions kept", n)
		}
	})

	t.Run("no Git", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.list = []Session{{"a", h.repo(statusOf("main"))}}
			h.gitPath = ""
			h.start()
			pass(3 * time.Minute)
			if len(h.git()) != 0 || h.fill("a").Repo != nil {
				t.Error("ran or shows a status without a Git")
			}
			if got := h.w.Status(); got != (model.GitStatus{GitHub: "off"}) {
				t.Errorf("Status() = %+v", got)
			}
			h.change(func() { h.gitPath = "git" })
			pass(3 * time.Minute)
			if len(h.git()) != 0 {
				t.Error("ran a Git that isn't a full path")
			}
		})
	})

	t.Run("nothing of the repository is logged", func(t *testing.T) {
		var log strings.Builder
		h := newHarness(t)
		h.w.o.Log, h.w.gitLimit = textLog(&log), time.Minute
		dir := h.repo(statusOf("secret-branch"))
		write(t, filepath.Join(dir, ".exit"), "1", 0o644)
		h.w.status(t.Context(), find(dir, h.home))
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		h.w.status(t.Context(), place{top: dir}) // the folder is gone
		if got := log.String(); !strings.Contains(got, "git status failed") ||
			strings.Contains(got, dir) || strings.Contains(got, "secret") {
			t.Errorf("log: %s", got)
		}
	})
}
