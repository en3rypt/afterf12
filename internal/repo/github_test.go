package repo

import (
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

const running = `{"__typename":"CheckRun","name":"slow","status":"IN_PROGRESS"}`

// prJSON is what gh prints for a pull request with these checks.
func prJSON(checks ...string) string {
	return `{"number":123,"title":"A title","url":"https://github.example/o/r/pull/123","state":"OPEN",` +
		`"isDraft":false,"reviewDecision":"APPROVED","mergeable":"MERGEABLE","statusCheckRollup":[` +
		strings.Join(checks, ",") + `]}`
}

// ghRepo is a repository on main where gh answers with out.
func (h *harness) ghRepo(out string) string {
	dir := h.repo(statusOf("main"))
	write(h.t, filepath.Join(dir, ".gh"), out, 0o644)
	return dir
}

// answers sets how gh ends in dir.
func (h *harness) answers(dir, errText string, code int) {
	write(h.t, filepath.Join(dir, ".gherr"), errText+"\n", 0o644)
	write(h.t, filepath.Join(dir, ".ghexit"), fmt.Sprint(code), 0o644)
}

// asked returns when gh was started, counted from start.
func (h *harness) asked(start time.Time) []time.Duration {
	var list []time.Duration
	for _, r := range h.ghs() {
		list = append(list, r.at.Sub(start))
	}
	return list
}

func seconds(list ...int) []time.Duration {
	var d []time.Duration
	for _, s := range list {
		d = append(d, time.Duration(s)*time.Second)
	}
	return d
}

// oneRepo runs f in a bubble with a session "a" in a repository where gh
// answers out. The first question has been asked when f starts.
func oneRepo(t *testing.T, out string, f func(t *testing.T, h *harness, dir string, start time.Time)) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.set.GitHub = true
		dir := h.ghRepo(out)
		h.list = []Session{{"a", dir}}
		start := time.Now()
		h.start()
		pass(0)
		f(t, h, dir, start)
	})
}

// TestRule59: GitHub is asked only with the switch on, with exactly the command
// and environment of 48.3, and never more often than stated there.
func TestRule59(t *testing.T) {
	t.Setenv("GH_TOKEN", "not-to-be-passed-on")
	t.Setenv("GITHUB_TOKEN", "not-to-be-passed-on")

	t.Run("only with the switch on", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			dir := h.ghRepo(prJSON())
			h.list = []Session{{"a", dir}}
			h.start()
			h.event("a", agent.Event{Pushed: true})
			pass(time.Hour)
			if len(h.ghs()) != 0 || h.lookups != 0 {
				t.Fatalf("switched off: %d runs, %d lookups", len(h.ghs()), h.lookups)
			}
			// The Git setting is needed too, and a phone.
			h.change(func() { h.set = model.GitSettings{GitHub: true} })
			h.w.Wake()
			pass(time.Hour)
			h.change(func() { h.set.Show, h.active = true, false })
			h.w.Wake()
			pass(time.Hour)
			if n := len(h.ghs()); n != 0 {
				t.Fatalf("%d runs without Git status or phone", n)
			}
			if got := h.w.Status(); got != (model.GitStatus{Git: true, GitHub: "waiting"}) {
				t.Errorf("Status() = %+v", got)
			}
			h.change(func() { h.active = true })
			h.w.Wake()
			pass(5 * time.Second)
			runs := h.ghs()
			if len(runs) != 1 {
				t.Fatalf("switched on: %d runs", len(runs))
			}

			// The exact command, folder and environment.
			args := []string{h.ghStand, "pr", "view", "--json",
				"number,title,url,state,isDraft,reviewDecision,mergeable,statusCheckRollup"}
			env := []string{
				"HOME=" + h.home, "PATH=/usr/bin:/bin", "LC_ALL=C", "GH_PROMPT_DISABLED=1",
				"GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "GH_TELEMETRY=false",
				"NO_COLOR=1", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0",
			}
			if r := runs[0]; !slices.Equal(r.args, args) || !slices.Equal(r.env, env) || r.dir != dir {
				t.Errorf("ran %q in %s with %q", r.args, r.dir, r.env)
			}
			read := func(name string) []string {
				data, err := os.ReadFile(filepath.Join(h.logDir, name))
				if err != nil {
					t.Fatal(err)
				}
				return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
			}
			if got := read("args"); !slices.Equal(got, args[1:]) {
				t.Errorf("gh got %q", got)
			}
			// The shell adds its own three.
			got := slices.DeleteFunc(read("env"), func(v string) bool {
				name, _, _ := strings.Cut(v, "=")
				return name == "PWD" || name == "SHLVL" || name == "_"
			})
			slices.Sort(got)
			slices.Sort(env)
			if !slices.Equal(got, env) {
				t.Errorf("gh saw %q, want %q", got, env)
			}
			if got := h.w.Status(); got.GitHub != "ok" || got.At != model.Ms(runs[0].at) {
				t.Errorf("Status() = %+v", got)
			}

			// Switched off again: not asked and not shown.
			h.change(func() { h.set.GitHub = false })
			h.w.Wake()
			h.event("a", agent.Event{Pushed: true})
			pass(time.Hour)
			if n := len(h.ghs()); n != 1 {
				t.Errorf("%d runs after switching off", n-1)
			}
			if h.fill("a").Repo.PR != nil || h.w.URL("a") != "" {
				t.Error("still shown after switching off")
			}
			if _, ok := h.w.Detail("a"); ok {
				t.Error("still has details after switching off")
			}
			if got := h.w.Status(); got != (model.GitStatus{Git: true, GitHub: "off"}) {
				t.Errorf("Status() = %+v", got)
			}
		})
	})

	t.Run("every 10 minutes, 60 s while checks run", func(t *testing.T) {
		oneRepo(t, prJSON(), func(t *testing.T, h *harness, dir string, start time.Time) {
			pass(25 * time.Minute)
			write(t, filepath.Join(dir, ".gh"), prJSON(running), 0o644)
			pass(8 * time.Minute) // 33 min: asked at 30, 31, 32, 33
			write(t, filepath.Join(dir, ".gh"), prJSON(), 0o644)
			pass(12 * time.Minute) // 45 min: asked at 34, then 44
			want := seconds(0, 600, 1200, 1800, 1860, 1920, 1980, 2040, 2640)
			if got := h.asked(start); !slices.Equal(got, want) {
				t.Errorf("asked at %v, want %v", got, want)
			}
		})
	})

	t.Run("10 s after a push, never two within 10 s", func(t *testing.T) {
		oneRepo(t, prJSON(), func(t *testing.T, h *harness, dir string, start time.Time) {
			pass(time.Minute)
			h.event("a", agent.Event{Pushed: true}) // 60: asked at 70
			pass(time.Minute)
			h.event("a", agent.Event{Pushed: true}) // 120: a later push puts it off
			pass(5 * time.Second)
			h.event("a", agent.Event{Pushed: true}) // 125: asked at 135
			pass(11 * time.Second)                  // 136
			h.event("a", agent.Event{Pushed: true}) // 136: 10 s later, at 146
			pass(10*time.Minute - 5*time.Second)    // 731
			// The next regular question is at 746. A push 5 s before it: that one
			// is asked, and the push 10 s after it.
			pass(10 * time.Second) // 741
			h.event("a", agent.Event{Pushed: true})
			pass(30 * time.Second)
			want := seconds(0, 70, 135, 146, 746, 756)
			if got := h.asked(start); !slices.Equal(got, want) {
				t.Errorf("asked at %v, want %v", got, want)
			}
		})
	})

	t.Run("a branch is asked about when first seen", func(t *testing.T) {
		oneRepo(t, prJSON(), func(t *testing.T, h *harness, dir string, start time.Time) {
			on := func(branch string, after time.Duration) {
				pass(after)
				write(t, filepath.Join(dir, ".status"), statusOf(branch), 0o644)
				h.event("a", agent.Event{})
			}
			on("topic", 20*time.Second) // Git runs at 21
			on("main", 20*time.Second)  // seen before: nothing
			on("topic", 20*time.Second)
			on("main", 20*time.Second)
			pass(time.Minute)
			if got, want := h.asked(start), seconds(0, 21); !slices.Equal(got, want) {
				t.Errorf("asked at %v, want %v", got, want)
			}
		})
	})

	t.Run("60 an hour in all", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.set.GitHub = true
			for i := range maxRepos {
				h.list = append(h.list, Session{fmt.Sprint(i), h.ghRepo(prJSON(running))})
			}
			start := time.Now()
			h.start()
			for range 2 * 60 {
				h.event("0", agent.Event{Pushed: true})
				pass(time.Minute)
			}
			got := h.asked(start)
			for i, at := range got {
				n := 0
				for _, later := range got[i:] {
					if later-at < time.Hour {
						n++
					}
				}
				if n > hourly {
					t.Fatalf("%d questions in the hour after %v", n, at)
				}
			}
			// The full allowance, and no more, in each of the two hours.
			early := slices.IndexFunc(got, func(d time.Duration) bool { return d >= 2*time.Hour })
			if early != 2*hourly {
				t.Errorf("%d questions in 2 hours", early)
			}
		})
	})

	// When the limit holds every branch back, the one that has waited longest
	// goes first, not the one with the latest events.
	t.Run("the hour limit passes nobody over", func(t *testing.T) {
		oneRepo(t, prJSON(running), func(t *testing.T, h *harness, dir string, start time.Time) {
			// Alone it asks once a minute, which is just the limit.
			pass(90 * time.Minute)
			other := h.ghRepo(prJSON(running))
			h.change(func() { h.list = append(h.list, Session{"b", other}) })
			for range 5 {
				h.event("a", agent.Event{})
				pass(time.Minute)
			}
			if r := h.fill("b").Repo; r == nil || r.PR == nil {
				t.Errorf("the second repository was never asked about: %+v", r)
			}
		})
	})

	t.Run("not signed in", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.set.GitHub = true
			a, b := h.ghRepo(""), h.ghRepo("")
			h.answers(a, "To get started with GitHub CLI, please run: gh auth login", 4)
			h.answers(b, "To get started with GitHub CLI, please run: gh auth login", 4)
			h.list = []Session{{"a", a}, {"b", b}}
			start := time.Now()
			h.start()
			for range 25 {
				h.event("a", agent.Event{Pushed: true})
				pass(time.Minute)
			}
			if got, want := h.asked(start), seconds(0, 600, 1200); !slices.Equal(got, want) {
				t.Errorf("asked at %v, want %v", got, want)
			}
			if got := h.w.Status(); got.GitHub != "signedout" || got.At != 0 {
				t.Errorf("Status() = %+v", got)
			}
		})
	})

	t.Run("not on a detached head or after a failed status", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.set.GitHub = true
			detached, failed := h.ghRepo(prJSON()), h.ghRepo(prJSON())
			write(t, filepath.Join(detached, ".status"), statusOf("(detached)"), 0o644)
			write(t, filepath.Join(failed, ".exit"), "128", 0o644)
			h.list = []Session{{"a", detached}, {"b", failed}}
			h.start()
			for range 20 {
				h.event("a", agent.Event{Pushed: true})
				h.event("b", agent.Event{Pushed: true})
				pass(time.Minute)
			}
			if n := len(h.ghs()); n != 0 {
				t.Errorf("%d questions", n)
			}
			// Git works again, and then fails: asked only in between.
			remove(t, filepath.Join(failed, ".exit"))
			pass(5 * time.Minute)
			if n := len(h.ghs()); n != 1 {
				t.Fatalf("%d questions once Git works", n)
			}
			write(t, filepath.Join(failed, ".exit"), "128", 0o644)
			pass(30 * time.Minute)
			if n := len(h.ghs()); n != 1 {
				t.Errorf("%d questions while Git fails", n-1)
			}
			if r := h.fill("b").Repo; r == nil || !r.Failed || r.PR == nil {
				t.Errorf("the old values didn't stay: %+v", r)
			}
		})
	})

	t.Run("no gh", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			h.set.GitHub, h.gh = true, ""
			h.list = []Session{{"a", h.ghRepo(prJSON())}}
			h.start()
			for range 10 {
				h.event("a", agent.Event{Pushed: true})
				pass(time.Minute)
			}
			if len(h.ghs()) != 0 || h.lookups < 9 || h.lookups > 11 {
				t.Errorf("%d runs, %d lookups in 10 minutes", len(h.ghs()), h.lookups)
			}
			if got := h.w.Status(); got.GitHub != "missing" {
				t.Errorf("Status() = %+v", got)
			}
			h.change(func() { h.gh = h.ghStand })
			if got := h.w.Status(); got.GitHub != "waiting" {
				t.Errorf("once installed: %+v", got)
			}
			pass(time.Minute)
			if len(h.ghs()) != 1 || h.w.Status().GitHub != "ok" {
				t.Errorf("%d runs once installed, %+v", len(h.ghs()), h.w.Status())
			}
		})
	})

	for _, text := range []string{
		"none of the git remotes configured for this repository point to a known GitHub host",
		"no git remotes found",
	} {
		t.Run("never again: "+text[:8], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				h.set.GitHub = true
				dir := h.ghRepo("")
				h.answers(dir, text, 1)
				h.list = []Session{{"a", dir}}
				h.start()
				for i := range 30 {
					write(t, filepath.Join(dir, ".status"), statusOf(fmt.Sprint("b", i%3)), 0o644)
					h.event("a", agent.Event{Pushed: true})
					pass(time.Minute)
				}
				// The session ends and another starts there.
				h.change(func() { h.list = nil })
				pass(2 * time.Hour)
				h.change(func() { h.list = []Session{{"c", dir}} })
				h.w.Wake()
				pass(time.Hour)
				if n := len(h.ghs()); n != 1 {
					t.Errorf("%d questions", n)
				}
				if r := h.fill("c").Repo; r == nil || r.PR != nil {
					t.Errorf("shown: %+v", r)
				}
			})
		})
	}
}

// TestAnswers: every row of the table of 48.3.
func TestAnswers(t *testing.T) {
	for _, c := range []struct {
		name, out, errText string
		code               int
		want               ghKind
	}{
		{"a pull request", prJSON(), "", 0, ghFound},
		{"not signed in", "", "please run gh auth login", 4, ghSignedOut},
		{"none", "", `no pull requests found for branch "x"`, 1, ghNone},
		{"other remotes", "", "none of the git remotes configured for this repository point to a known GitHub host", 1, ghNotGitHub},
		{"no remotes", "", "no git remotes found", 1, ghNotGitHub},
		{"another error", "", "HTTP 502", 1, ghFailed},
		{"another code", "", "no pull requests found", 2, ghFailed},
		{"ended by force", "", "", -1, ghFailed},
		{"no JSON", "hello", "", 0, ghFailed},
		{"no number", "{}", "", 0, ghFailed},
		{"a state that isn't known", `{"number":1,"state":"LATER"}`, "", 0, ghFailed},
	} {
		if got := readAnswer([]byte(c.out), []byte(c.errText), c.code); got.kind != c.want {
			t.Errorf("%s: %d, want %d", c.name, got.kind, c.want)
		}
	}

	t.Run("limits", func(t *testing.T) {
		h := newHarness(t)
		if h.w.ghLimit != 15*time.Second || ghMax != 1<<20 {
			t.Errorf("limits %v and %d", h.w.ghLimit, ghMax)
		}
		ask := func(file, content string) ghKind {
			dir := h.ghRepo(prJSON())
			write(t, filepath.Join(dir, file), content, 0o644)
			return h.w.ask(t.Context(), find(dir, h.home), branchKey{dir, "main"}, time.Now()).kind
		}
		h.w.ghLimit = time.Minute
		if got := ask(".big-gh", "2000"); got != ghFailed {
			t.Errorf("over 1 MiB: %d", got)
		}
		h.w.ghLimit = 200 * time.Millisecond
		start := time.Now()
		if got := ask(".sleep-gh", ""); got != ghFailed {
			t.Errorf("too slow: %d", got)
		}
		if d := time.Since(start); d > 30*time.Second {
			t.Errorf("too slow: ended after %v", d)
		}
	})

	t.Run("a head that moved", func(t *testing.T) {
		h := newHarness(t)
		h.w.ghLimit = time.Minute
		dir := h.ghRepo(prJSON())
		for head, want := range map[string]ghKind{
			"ref: refs/heads/main\n":                     ghFound,
			"ref: refs/heads/.invalid\n":                 ghFound, // reftable
			"ref: refs/heads/other\n":                    ghMoved,
			"0123456789012345678901234567890123456789\n": ghMoved,
		} {
			write(t, filepath.Join(dir, ".git", "HEAD"), head, 0o644)
			if got := h.w.ask(t.Context(), find(dir, h.home), branchKey{dir, "main"}, time.Now()).kind; got != want {
				t.Errorf("head %q: %d, want %d", head, got, want)
			}
		}
	})

	t.Run("old values stay, none removes them", func(t *testing.T) {
		oneRepo(t, prJSON(), func(t *testing.T, h *harness, dir string, start time.Time) {
			first := *h.fill("a").Repo.PR
			h.answers(dir, "HTTP 502", 1)
			pass(10 * time.Minute)
			if got := h.fill("a").Repo.PR; got == nil || *got != first {
				t.Errorf("after a failure: %+v, want %+v", got, first)
			}
			if got := h.w.Status(); got.GitHub != "failed" || got.At != first.At {
				t.Errorf("Status() = %+v", got)
			}
			h.answers(dir, `no pull requests found for branch "main"`, 1)
			pass(10 * time.Minute)
			if got := h.fill("a").Repo.PR; got != nil || h.w.URL("a") != "" {
				t.Errorf("after none: %+v", got)
			}
			if got := h.w.Status(); got.GitHub != "ok" || got.At == first.At {
				t.Errorf("Status() = %+v", got)
			}
			if n := len(h.ghs()); n != 3 {
				t.Errorf("%d questions", n)
			}
		})
	})
}

func TestReadPR(t *testing.T) {
	var checks, want []string
	run := func(name, status, conclusion, state string) {
		checks = append(checks, fmt.Sprintf(`{"__typename":"CheckRun","name":%q,"status":%q,"conclusion":%q}`, name, status, conclusion))
		want = append(want, name+" "+state)
	}
	context := func(name, state, is string) {
		checks = append(checks, fmt.Sprintf(`{"__typename":"StatusContext","context":%q,"state":%q}`, name, state))
		want = append(want, name+" "+is)
	}
	for _, status := range []string{"QUEUED", "IN_PROGRESS", "WAITING", "PENDING", "REQUESTED"} {
		run(status, status, "", "running")
	}
	for _, c := range []string{"SUCCESS", "NEUTRAL", "SKIPPED"} {
		run(c, "COMPLETED", c, "passed")
	}
	for _, c := range []string{"FAILURE", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE"} {
		run(c, "COMPLETED", c, "failed")
	}
	for _, c := range []string{"STALE", "", "ERROR"} {
		run("run "+c, "COMPLETED", c, "running")
	}
	context("s ok", "SUCCESS", "passed")
	context("s failure", "FAILURE", "failed")
	context("s error", "ERROR", "failed")
	for _, s := range []string{"PENDING", "EXPECTED", "NEUTRAL", "SKIPPED", "CANCELLED"} {
		context("s "+s, s, "running")
	}
	a := readPR([]byte(prJSON(checks...)))
	var got []string
	for _, c := range a.checks {
		got = append(got, c.Name+" "+c.State)
	}
	// Failed first, then running, then passed, each in the order given.
	rank := func(s string) int {
		return slices.Index([]string{"failed", "running", "passed"}, s[strings.LastIndex(s, " ")+1:])
	}
	slices.SortStableFunc(want, func(a, b string) int { return rank(a) - rank(b) })
	if !slices.Equal(got, want) {
		t.Errorf("checks\n%q\nwant\n%q", got, want)
	}
	pr := model.PRView{Number: 123, State: "open", Review: "approved", Passed: 4, Failed: 7, Running: 13}
	if a.kind != ghFound || a.pr != pr || a.title != "A title" || a.url != "https://github.example/o/r/pull/123" {
		t.Errorf("answer %+v", a)
	}

	// More than 100 checks are all counted; names and titles are cut.
	checks = nil
	for range 101 {
		run("p", "COMPLETED", "SUCCESS", "")
	}
	run("\u202E"+strings.Repeat("é", 200), "COMPLETED", "FAILURE", "")
	a = readPR([]byte(strings.Replace(prJSON(checks...), "A title", "T\u200B"+strings.Repeat("é", 300), 1)))
	if len(a.checks) != 100 || a.pr.Passed != 101 || a.pr.Failed != 1 {
		t.Errorf("%d checks, %+v", len(a.checks), a.pr)
	}
	if want := `\u202E` + strings.Repeat("é", 94); a.checks[0].Name != want {
		t.Errorf("name %q", a.checks[0].Name)
	}
	if want := `T\u200B` + strings.Repeat("é", 193); a.title != want {
		t.Errorf("title %q", a.title)
	}

	for _, c := range []struct {
		json string
		want model.PRView
	}{
		{`"state":"OPEN","isDraft":true`, model.PRView{State: "draft"}},
		{`"state":"MERGED","isDraft":true,"mergeable":"UNKNOWN"`, model.PRView{State: "merged"}},
		{`"state":"CLOSED","reviewDecision":""`, model.PRView{State: "closed"}},
		{`"state":"OPEN","reviewDecision":"CHANGES_REQUESTED"`, model.PRView{State: "open", Review: "changes"}},
		{`"state":"OPEN","reviewDecision":"REVIEW_REQUIRED","mergeable":"CONFLICTING","statusCheckRollup":null`,
			model.PRView{State: "open", Review: "required", Conflicts: true}},
	} {
		c.want.Number = 7
		if a := readPR([]byte(`{"number":7,` + c.json + `}`)); a.kind != ghFound || a.pr != c.want {
			t.Errorf("%s: %+v, want %+v", c.json, a.pr, c.want)
		}
	}
}

func TestURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://github.com/o/r/pull/1":          true,
		"https://git.example:8443/o/r/pull/1":    true,
		"http://github.com/o/r/pull/1":           false,
		"HTTPS://github.com/o/r/pull/1":          false,
		"https://user@github.com/o/r/pull/1":     false,
		"https://user:pw@github.com/o/r/pull/1":  false,
		"https://@github.com/o/r/pull/1":         false,
		"https://github.com\\@evil.example/pull": false,
		"https:///o/r":                           false,
		"https:github.com":                       false,
		"file:///etc/passwd":                     false,
		"javascript:alert(1)":                    false,
		"https://github.com/\n":                  false,
		"":                                       false,
	} {
		want := ""
		if ok {
			want = raw
		}
		if got := webAddress(raw); got != want {
			t.Errorf("webAddress(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, raw := range []string{"http://github.example/o/r/pull/123", "https://me@github.example/o/r/pull/123"} {
		out := strings.Replace(prJSON(), "https://github.example/o/r/pull/123", raw, 1)
		oneRepo(t, out, func(t *testing.T, h *harness, dir string, start time.Time) {
			if h.fill("a").Repo.PR == nil || h.w.URL("a") != "" {
				t.Errorf("%s: URL %q", raw, h.w.URL("a"))
			}
		})
	}
}

// TestShown: what Fill, Detail and URL say.
func TestShown(t *testing.T) {
	failing := `{"__typename":"CheckRun","name":"build","status":"COMPLETED","conclusion":"FAILURE"}`
	oneRepo(t, prJSON(failing, running), func(t *testing.T, h *harness, dir string, start time.Time) {
		s := h.fill("a")
		pr := model.PRView{Number: 123, State: "open", Review: "approved", Failed: 1, Running: 1, At: model.Ms(start)}
		if s.Repo == nil || s.Repo.PR == nil || *s.Repo.PR != pr || s.Note != "Checks failed" {
			t.Fatalf("Fill: %+v %+v %q", s.Repo, s.Repo.PR, s.Note)
		}
		// What Fill gave out is a copy.
		s.Repo.Branch, s.Repo.PR.Number = "changed", 1
		if again := h.fill("a"); again.Repo.Branch != "main" || again.Repo.PR.Number != 123 {
			t.Errorf("Fill shares its values: %+v", again.Repo)
		}
		if got := h.w.URL("a"); got != "https://github.example/o/r/pull/123" {
			t.Errorf("URL %q", got)
		}
		d, ok := h.w.Detail("a")
		want := []model.CheckView{{Name: "build", State: "failed"}, {Name: "slow", State: "running"}}
		if !ok || d.Title != "A title" || !slices.Equal(d.Checks, model.List[model.CheckView](want)) {
			t.Errorf("Detail: %v %+v", ok, d)
		}
		if _, ok := h.w.Detail("other"); ok || h.w.URL("other") != "" {
			t.Error("details of a session that isn't there")
		}

		// Test runs, edits and the note.
		write(t, filepath.Join(dir, ".gh"), prJSON(), 0o644)
		h.event("a", agent.Event{Pushed: true})
		pass(20 * time.Second)
		note := func(want string) model.Session {
			t.Helper()
			s := h.fill("a")
			if s.Note != want {
				t.Errorf("note %q, want %q", s.Note, want)
			}
			return s
		}
		note("")
		changes := func() int { h.mu.Lock(); defer h.mu.Unlock(); return h.changes }
		before := changes()
		h.event("a", testEvent("go test", false))
		pass(0)
		if changes() == before {
			t.Error("a test run changed nothing")
		}
		at := model.Ms(time.Now())
		if s := note("Tests failed"); s.Test == nil || *s.Test != (model.TestView{Name: "go test", At: at}) {
			t.Errorf("test %+v", s.Test)
		}
		before = changes()
		h.event("a", agent.Event{Edited: true})
		pass(0)
		if s := note(""); !s.Test.Edited || changes() == before {
			t.Errorf("after an edit: %+v", s.Test)
		}
		h.event("a", testEvent("npm test", true))
		if s := note(""); s.Test.Edited || !s.Test.OK || s.Test.Name != "npm test" {
			t.Errorf("a new run: %+v", s.Test)
		}

		// Conflicts come first.
		h.event("a", testEvent("go test", false))
		write(t, filepath.Join(dir, ".status"), statusOf("main", "u UU both"), 0o644)
		pass(10 * time.Second)
		h.event("a", agent.Event{})
		pass(10 * time.Second)
		note("Conflicts")
		// Those of the pull request too.
		write(t, filepath.Join(dir, ".status"), statusOf("main"), 0o644)
		write(t, filepath.Join(dir, ".gh"), strings.Replace(prJSON(), `"MERGEABLE"`, `"CONFLICTING"`, 1), 0o644)
		h.event("a", agent.Event{Pushed: true})
		pass(30 * time.Second)
		note("Conflicts")

		// Without the Git status the test run stays.
		h.change(func() { h.set.Show = false })
		h.w.Wake()
		pass(0)
		if s := note("Tests failed"); s.Repo != nil || s.Test == nil {
			t.Errorf("setting off: %+v", s.Repo)
		}
	})
}

// TestNoteState: only an open or a draft pull request marks the tile.
func TestNoteState(t *testing.T) {
	failing := `{"__typename":"CheckRun","name":"build","status":"COMPLETED","conclusion":"FAILURE"}`
	for _, c := range []struct{ name, old, new, note string }{
		{"open", `"state":"OPEN"`, `"state":"OPEN"`, "Checks failed"},
		{"draft", `"isDraft":false`, `"isDraft":true`, "Checks failed"},
		{"merged", `"state":"OPEN"`, `"state":"MERGED"`, ""},
		{"closed", `"state":"OPEN"`, `"state":"CLOSED"`, ""},
		{"open with conflicts", `"MERGEABLE"`, `"CONFLICTING"`, "Conflicts"},
		{"closed with conflicts", `"state":"OPEN","isDraft":false,"reviewDecision":"APPROVED","mergeable":"MERGEABLE"`,
			`"state":"CLOSED","isDraft":false,"reviewDecision":"APPROVED","mergeable":"CONFLICTING"`, ""},
	} {
		out := strings.Replace(prJSON(failing), c.old, c.new, 1)
		oneRepo(t, out, func(t *testing.T, h *harness, dir string, start time.Time) {
			s := h.fill("a")
			if s.Repo == nil || s.Repo.PR == nil || s.Repo.PR.Failed != 1 || s.Note != c.note {
				t.Errorf("%s: note %q, want %q: %+v", c.name, s.Note, c.note, s.Repo)
			}
			// A failed test still shows.
			h.event("a", testEvent("go test", false))
			want := c.note
			if want == "" {
				want = "Tests failed"
			}
			if got := h.fill("a").Note; got != want {
				t.Errorf("%s with a failed test: note %q, want %q", c.name, got, want)
			}
		})
	}
}

// TestAnnouncedAgain: values that stay the same are announced again once they
// are 5 minutes newer than those last announced, so they don't look old.
func TestAnnouncedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.list = []Session{{"a", h.repo(statusOf("main"))}}
		h.start()
		pass(0)
		changes := func() int { h.mu.Lock(); defer h.mu.Unlock(); return h.changes }
		if n := changes(); n != 1 {
			t.Fatalf("%d calls of OnChange for the first status", n)
		}
		first := h.fill("a").Repo.At
		for i := 1; i <= 3; i++ {
			pass(5*time.Minute - time.Second)
			if n := changes(); n != i {
				t.Fatalf("%d calls just before %d minutes, want %d", n, 5*i, i)
			}
			pass(time.Second)
			if n, at := changes(), h.fill("a").Repo.At; n != i+1 || at-first != int64(i)*5*60_000 {
				t.Fatalf("%d calls after %d minutes, want %d; at %d ms after the first", n, 5*i, i+1, at-first)
			}
		}
		// Git ran every minute all along.
		if n := len(h.git()); n != 16 {
			t.Errorf("%d runs in 15 minutes", n)
		}
	})
}

// TestQuiet: the phones are told of a change and not of a mere time.
func TestQuiet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		dir := h.repo(statusOf("main"))
		h.list = []Session{{"a", dir}}
		h.start()
		pass(0)
		h.fill("a")
		pass(0)
		h.change(func() { h.changes = 0 })
		first := h.fill("a").Repo.At
		pass(3 * time.Minute)
		if h.changes != 0 || h.fill("a").Repo.At == first {
			t.Errorf("%d calls of OnChange without a change; at %d", h.changes, h.fill("a").Repo.At)
		}
		write(t, filepath.Join(dir, ".status"), statusOf("main", "? new"), 0o644)
		pass(time.Minute)
		if h.changes != 1 {
			t.Errorf("%d calls of OnChange for a change", h.changes)
		}
	})
}

// TestLogged: the log of gh's failures holds nothing of the repository.
func TestLogged(t *testing.T) {
	var log strings.Builder
	h := newHarness(t)
	h.w.o.Log, h.w.ghLimit = textLog(&log), time.Minute
	dir := h.ghRepo("")
	h.answers(dir, "could not read secret-branch at https://github.example/secret", 1)
	h.w.ask(t.Context(), find(dir, h.home), branchKey{dir, "main"}, time.Now())
	if got := log.String(); !strings.Contains(got, "GitHub couldn't be asked") ||
		strings.Contains(got, "secret") || strings.Contains(got, dir) {
		t.Errorf("log: %s", got)
	}
}
