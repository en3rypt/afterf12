package repo

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestRule57: nothing in a repository can start a program, write a file or use
// the network through us. Without the sandbox, Git isn't run.
func TestRule57(t *testing.T) {
	t.Run("the command", func(t *testing.T) {
		if runtime.GOOS == "darwin" && sandboxPath != "/usr/bin/sandbox-exec" {
			t.Errorf("the sandbox is %s", sandboxPath)
		}
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			dir := h.repo(statusOf("main"))
			h.list = []Session{{"a", dir}}
			h.start()
			pass(0)
			runs := h.git()
			if len(runs) != 1 {
				t.Fatalf("%d runs", len(runs))
			}
			r := runs[0]
			want := []string{
				h.standIn, "-D", "GIT=/stand-in/git", "-p",
				`(version 1)(allow default)(deny network*)(deny file-write*)(allow file-write* (literal "/dev/null"))(deny process-exec*)(allow process-exec* (literal (param "GIT")))`,
				"/stand-in/git", "--no-pager", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null",
				"status", "--porcelain=v2", "--branch", "--show-stash", "--ahead-behind",
				"--untracked-files=normal", "--ignore-submodules=all", "--no-renames", "-z",
			}
			if r.name != h.standIn || r.dir != dir || !slices.Equal(r.args, want) {
				t.Errorf("ran %s in %s:\n%q\nwant\n%q", r.name, r.dir, r.args, want)
			}
			env := []string{
				"HOME=" + h.home, "PATH=/usr/bin:/bin", "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0",
				"GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1",
				"GIT_ATTR_SOURCE=4b825dc642cb6eb9a060e54bf8d69288fbee4904",
			}
			if !slices.Equal(r.env, env) {
				t.Errorf("environment %q, want %q", r.env, env)
			}
		})
	})

	t.Run("no sandbox, no Git", func(t *testing.T) {
		for _, sandbox := range []string{"", "/nowhere/sandbox-exec"} {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				h.list = []Session{{"a", h.repo(statusOf("main"))}}
				h.w.sandbox = sandbox
				h.start()
				pass(10 * time.Minute)
				if len(h.runs) != 0 || h.fill("a").Repo != nil || h.w.Status().Git {
					t.Errorf("sandbox %q: runs %v", sandbox, h.runs)
				}
			})
		}
		// A sandbox that fails is not gone around.
		h := newHarness(t)
		h.w.gitLimit = time.Minute
		write(t, h.standIn, "#!/bin/sh\nexit 71\n", 0o755)
		dir := h.repo(statusOf("main"))
		if res := h.w.status(t.Context(), find(dir, h.home)); !res.failed {
			t.Errorf("a failing sandbox: %+v", res)
		}
		if runs := h.git(); len(runs) != 1 || runs[0].name != h.standIn {
			t.Errorf("ran %v", runs)
		}
	})

	t.Run("the profile", func(t *testing.T) {
		findGit(t) // skips without a sandbox
		dir := tempDir(t)
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		_, port, _ := net.SplitHostPort(listener.Addr().String())
		// The profile lets one program run: what it may not do is tried with
		// that program.
		for _, c := range []struct{ name, program, arg1, arg2, arg3 string }{
			{"write a file", "/usr/bin/touch", "-a", "-m", filepath.Join(dir, "written")},
			{"use the network", "/usr/bin/nc", "-z", "127.0.0.1", port},
			{"start a program", "/usr/bin/env", "-i", "/usr/bin/true", "--"},
		} {
			args := []string{c.arg1, c.arg2, c.arg3}
			if c.arg3 == "--" {
				args = args[:2]
			}
			if out, err := exec.Command(c.program, args...).CombinedOutput(); err != nil {
				t.Fatalf("%s without the sandbox: %v: %s", c.name, err, out)
			}
			os.Remove(filepath.Join(dir, "written"))
			inside := slices.Concat([]string{"-D", "GIT=" + c.program, "-p", profile, c.program}, args)
			out, err := exec.Command(sandboxPath, inside...).CombinedOutput()
			if err == nil {
				t.Errorf("%s: the sandbox let it: %s", c.name, out)
			}
		}
		if exists(dir, "written") {
			t.Error("a file was written")
		}
	})

	t.Run("traps", traps)
}

// traps sets up a repository that tries to start programs, and shows that Git
// alone runs each of them and the Watcher none.
func traps(t *testing.T) {
	r := newReal(t)
	marks := tempDir(t)
	mark := func(name string) string { return "/usr/bin/touch '" + filepath.Join(marks, name) + "'" }
	all := []string{"attributes-filter", "info-filter", "fsmonitor", "hook", "pager"}

	r.commit(map[string]string{
		".gitattributes": "*.txt filter=inTree\n",
		"a.txt":          "a\n",
		"b.md":           "b\n",
	})
	write(t, filepath.Join(r.dir, ".git", "info", "attributes"), "*.md filter=inInfo\n", 0o644)
	r.run("config", "filter.inTree.clean", mark("attributes-filter")+"; /bin/cat")
	r.run("config", "filter.inInfo.clean", mark("info-filter")+"; /bin/cat")
	monitor := filepath.Join(r.root, "monitor")
	write(t, monitor, "#!/bin/sh\n"+mark("fsmonitor")+"\n", 0o755)
	write(t, filepath.Join(r.dir, ".git", "hooks", "post-index-change"), "#!/bin/sh\n"+mark("hook")+"\n", 0o755)
	r.run("config", "core.fsmonitor", monitor)
	r.run("config", "core.pager", mark("pager")+"; /bin/cat")
	r.run("config", "pager.status", "true")

	left := func() []string {
		var list []string
		for _, name := range all {
			if exists(marks, name) {
				list = append(list, name)
				remove(t, filepath.Join(marks, name))
			}
		}
		return list
	}
	touch := func() {
		r.touch("a.txt")
		r.touch("b.md")
	}
	// terminal runs a command with a terminal, without which Git starts no pager.
	terminal := func(env []string, args ...string) (string, error) {
		cmd := exec.Command("/usr/bin/script", append([]string{"-q", "/dev/null"}, args...)...)
		cmd.Dir, cmd.Env = r.dir, env
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	left() // the commands above may have run some

	// The control: Git without sandbox and options, in the same repository.
	touch()
	if out, err := terminal(r.env(), r.git, "status"); err != nil {
		t.Fatalf("git status: %v: %s", err, out)
	}
	if got := left(); !slices.Equal(got, all) {
		t.Fatalf("without protection only %v left a file, want %v", got, all)
	}
	t.Logf("git status without protection ran: %v", all)

	// As the Watcher runs it.
	var last *exec.Cmd
	r.w.run = func(cmd *exec.Cmd) error {
		last = cmd
		return cmd.Run()
	}
	touch()
	before := snapshot(t, r.dir)
	view := r.view()
	if got := left(); got != nil {
		t.Errorf("the Watcher's status ran %v", got)
	}
	if view.Branch != "main" || view.Changed+view.Untracked+view.Conflicts != 0 {
		t.Errorf("status: %+v", view)
	}
	if after := snapshot(t, r.dir); len(after) != len(before) {
		t.Error("the Watcher's status wrote a file")
	}
	// And with a terminal, as for the control.
	if out, err := terminal(last.Env, last.Args...); err != nil || !strings.Contains(out, "# branch.head main") {
		t.Errorf("with a terminal: %v: %q", err, out)
	}
	if got := left(); got != nil {
		t.Errorf("the Watcher's command with a terminal ran %v", got)
	}

	// The sandbox alone, with none of the options.
	touch()
	cmd := exec.Command(sandboxPath, "-D", "GIT="+r.git, "-p", profile, r.git, "status")
	cmd.Dir, cmd.Env = r.dir, r.env()
	out, err := cmd.CombinedOutput()
	if got := left(); got != nil {
		t.Errorf("in the sandbox without options Git ran %v", got)
	}
	t.Logf("sandbox alone: %v: %s", err, out)
	touch()
	said, err := terminal(r.env(), sandboxPath, "-D", "GIT="+r.git, "-p", profile, r.git, "status")
	// Git gives up here: it may not start the pager.
	t.Logf("sandbox alone with a terminal: %v: %s", err, said)
	if got := left(); got != nil {
		t.Errorf("in the sandbox without options, with a terminal, Git ran %v", got)
	}

	// A filter that Git insists on doesn't run either.
	r.run("config", "filter.inInfo.required", "true")
	left()
	touch()
	res := r.status()
	if got := left(); got != nil {
		t.Errorf("a required filter: ran %v", got)
	}
	t.Logf("with a required filter the status failed: %v", res.failed)
}
