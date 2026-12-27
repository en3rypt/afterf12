package macro

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// setScriptLimit shortens the 30 s of a script for one test.
func setScriptLimit(t *testing.T, d time.Duration) {
	old := scriptLimit
	t.Cleanup(func() { scriptLimit = old })
	scriptLimit = d
}

// runScript runs s in the folder of project "web", if s has no other.
func (r *rig) runScript(s Script) Output {
	r.t.Helper()
	if s.Dir == "" {
		s.Dir = r.web
	}
	start := time.Now()
	o, err := r.e.RunScript(context.Background(), s)
	if err != nil {
		r.t.Fatalf("after %v: %v", time.Since(start), err)
	}
	return o
}

func TestRule86(t *testing.T) {
	if scriptLimit != 30*time.Second || killAfter != 3*time.Second {
		t.Fatalf("limit %v, kill after %v", scriptLimit, killAfter)
	}
	const (
		short = 2 * time.Second // long enough for zsh to get to its sleep
		real  = 30 * time.Second
	)
	// Every script leaves the IDs of its processes in the files "a" and "b",
	// and would go on for 60 s or for ever.
	for _, c := range []struct {
		name, script      string
		limit             time.Duration
		timedOut, flooded bool
		atLeast, under    time.Duration
	}{
		{"one sleep", `sleep 60 & echo $! > a; wait`, short, true, false, short, real},
		{"ignores the request", `trap '' TERM; echo $$ > a; while :; do sleep 60; done`,
			short, true, false, short + killAfter, real},
		{"has children", `sleep 60 & echo $! > a; (sleep 60 & echo $! > b; wait) & wait`, short, true, false, short, real},
		{"children ignore the request", `trap '' TERM; (trap '' TERM; exec sleep 60) & echo $! > a; wait`,
			short, true, false, short + killAfter, real},
		{"exits with 0 when asked", `trap 'exit 0' TERM; sleep 60 & echo $! > a; wait`, short, true, false, short, real},
		{"prints for ever", `echo $$ > a; while :; do echo x; sleep 0.05; done`, short, true, false, short, real},
		// The real limit: the flood ends these, not the time.
		{"floods", `echo $$ > a; sh -c 'echo $$ > b; exec yes' & wait`, real, false, true, 0, 25 * time.Second},
		{"floods the errors", `sh -c 'echo $$ > a; exec yes >&2' & wait`, real, false, true, 0, 25 * time.Second},
		{"floods and ignores the request", `trap '' TERM; sh -c 'trap "" TERM; echo $$ > a; exec yes' & wait`,
			real, false, true, killAfter, 25 * time.Second},
		{"floods with its own words", `echo $$ > a; while :; do printf '%01000d\n' 1; done`,
			real, false, true, 0, 25 * time.Second},
		{"a child holds the output", `sleep 60 & echo $! > a`, real, false, false, waitDelay - 100*time.Millisecond, real},
		{"a child holds the output past the limit", `sleep 60 & echo $! > a`, short, true, false, short, real},
		{"a child without output", `sleep 60 >/dev/null 2>&1 & echo $! > a`, real, false, false, 0, real},
		{"a stubborn child without output",
			`(trap '' TERM; echo > ready; exec sleep 60) >/dev/null 2>&1 & echo $! > a; while [[ ! -s ready ]]; do sleep 0.01; done`,
			real, false, false, killAfter, real},
	} {
		t.Run(c.name, func(t *testing.T) {
			setScriptLimit(t, c.limit)
			r := newRig(t)
			start := time.Now()
			o := r.runScript(Script{Text: c.script})
			took := time.Since(start)
			if o.TimedOut != c.timedOut || o.Flooded != c.flooded {
				t.Errorf("after %v: timed out %v, flooded %v", took, o.TimedOut, o.Flooded)
			}
			if took < c.atLeast || took >= c.under {
				t.Errorf("took %v, want from %v to %v", took, c.atLeast, c.under)
			}
			found := 0
			for _, name := range []string{"a", "b"} {
				if strings.Contains(c.script, "> "+name+";") || strings.HasSuffix(c.script, "> "+name) {
					waitGone(t, pidFrom(t, filepath.Join(r.web, name)))
					found++
				}
			}
			if found == 0 {
				t.Error("no process was checked")
			}
		})
	}
}

func TestScriptOutput(t *testing.T) {
	r := newRig(t)
	o := r.runScript(Script{Text: `echo one; printf '\033[1;31mtwo\033[0m\a\r\n\n'; echo oops >&2; printf three; exit 3`})
	if !slices.Equal(o.Out, []string{"one", "two", "", "three"}) || !slices.Equal(o.Err, []string{"oops"}) {
		t.Errorf("out = %q, err = %q", o.Out, o.Err)
	}
	if o.Code != 3 || o.TimedOut || o.Flooded {
		t.Errorf("output = %+v", o)
	}
	if o = r.runScript(Script{Text: "true"}); len(o.Out) != 0 || len(o.Err) != 0 || o.Code != 0 {
		t.Errorf("output = %+v", o)
	}
	if o = r.runScript(Script{Text: "kill -KILL $$"}); o.Code != -1 {
		t.Errorf("code = %d", o.Code)
	}
	// Standard input is empty.
	if o = r.runScript(Script{Text: `read line; echo "read $?"`}); !slices.Equal(o.Out, []string{"read 1"}) {
		t.Errorf("out = %q", o.Out)
	}
}

func TestScriptLimits(t *testing.T) {
	r := newRig(t)
	// 100,000 bytes on each: the first 64 KiB are 6553 lines and a part of one.
	o := r.runScript(Script{Text: `printf '%09d\n' {1..10000}; printf '%09d\n' {1..10000} >&2`})
	for name, lines := range map[string][]string{"out": o.Out, "err": o.Err} {
		if len(lines) != 6554 || lines[0] != "000000001" || lines[6552] != "000006553" || lines[6553] != "000006" {
			t.Errorf("%s: %d lines", name, len(lines))
		}
	}
	if o.Flooded || o.Code != 0 {
		t.Errorf("flooded %v, code %d", o.Flooded, o.Code)
	}
	for script, flooded := range map[string]bool{
		"head -c 1048576 /dev/zero":                              false,
		"head -c 1048577 /dev/zero":                              true,
		"head -c 600000 /dev/zero; head -c 600000 /dev/zero >&2": true,
	} {
		if o := r.runScript(Script{Text: script}); o.Flooded != flooded || o.TimedOut {
			t.Errorf("%s: flooded %v, timed out %v", script, o.Flooded, o.TimedOut)
		}
	}
}

func TestScriptEnvironment(t *testing.T) {
	r := newRig(t)
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("DECK_PRESSED", "inherited")
	t.Setenv("DECK_PROJECT_PATH", "/old/project")
	t.Setenv("DECK_PROJECT_NAME", "Old")
	const script = `for v in DECK_PROJECT_PATH DECK_PROJECT_NAME DECK_PRESSED NO_COLOR TERM PATH CLAUDECODE; do echo "${(P)v-unset}"; done`
	project := &r.projects[0]
	for _, c := range []struct {
		s    Script
		want []string
	}{
		{Script{Project: project}, []string{r.web, "Web", "unset", "1", "dumb", "/usr/bin:/bin", "unset"}},
		{Script{Project: project, Pressed: true}, []string{r.web, "Web", "1", "1", "dumb", "/usr/bin:/bin", "unset"}},
		{Script{}, []string{"unset", "unset", "unset", "1", "dumb", "/usr/bin:/bin", "unset"}},
	} {
		c.s.Text = script
		if o := r.runScript(c.s); !slices.Equal(o.Out, c.want) {
			t.Errorf("project %v, pressed %v: %q", c.s.Project != nil, c.s.Pressed, o.Out)
		}
	}
}

func TestScriptFolder(t *testing.T) {
	r := newRig(t)
	sub := filepath.Join(r.web, "Web")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(r.web, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	project := &r.projects[0]
	for _, c := range []struct {
		dir     string
		project *model.Project
		want    string
	}{
		{"", nil, r.home},
		{"", project, r.web},
		{"~/web/Web", project, sub},
		{r.root, nil, r.root},
	} {
		o, err := r.e.RunScript(context.Background(), Script{Text: "pwd -P", Dir: c.dir, Project: c.project})
		want, _ := filepath.EvalSymlinks(c.want)
		if err != nil || !slices.Equal(o.Out, []string{want}) {
			t.Errorf("folder %q: ran in %q, %v", c.dir, o.Out, err)
		}
	}
	for _, s := range []Script{
		{Dir: "~/nothing"}, {Dir: file}, {Project: &model.Project{Name: "Gone", Path: "~/nothing"}},
	} {
		s.Text = "touch ran"
		if _, err := r.e.RunScript(context.Background(), s); err == nil || err.Error() != "File not found" {
			t.Errorf("folder %q: %v", s.Dir, err)
		}
	}
	noFile(t, r.root, "ran")
}

func TestScriptCancel(t *testing.T) {
	r := newRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.e.RunScript(ctx, Script{Text: "touch ran"}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	noFile(t, r.root, "ran")

	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	type end struct {
		o   Output
		err error
	}
	done := make(chan end, 1)
	go func() {
		o, err := r.e.RunScript(ctx, Script{Text: `echo begun; sleep 60 & echo $! > pid; wait`, Dir: r.web})
		done <- end{o, err}
	}()
	pid := pidFrom(t, filepath.Join(r.web, "pid"))
	cancel()
	e := <-done
	if !errors.Is(e.err, context.Canceled) || e.o.TimedOut || e.o.Flooded || !slices.Equal(e.o.Out, []string{"begun"}) {
		t.Errorf("output %+v, %v", e.o, e.err)
	}
	waitGone(t, pid)
}
