package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"deck/internal/model"
)

// plain is what git status says in the repository, without sandbox and options.
// It is called after the Watcher's status, since it writes the index.
func (r *real) plain() (model.RepoView, error) {
	cmd := exec.Command(r.git, "status", "--porcelain=v2", "--branch", "--show-stash",
		"--ahead-behind", "--untracked-files=normal", "--ignore-submodules=all", "--no-renames", "-z")
	cmd.Dir, cmd.Env = r.dir, r.env()
	out, err := cmd.Output()
	v, _ := parseStatus(out)
	return v, err
}

// counts are the numbers of a status.
type counts struct{ changed, untracked, conflicts, stash int }

func countsOf(v model.RepoView) counts {
	return counts{v.Changed, v.Untracked, v.Conflicts, v.Stash}
}

// compare logs the Watcher's counts beside those of git status, and checks both.
func (r *real) compare(state string, want, plainWant counts) {
	r.t.Helper()
	got := countsOf(r.view())
	v, err := r.plain()
	if err != nil {
		r.t.Fatalf("%s: git status: %v", state, err)
	}
	r.t.Logf("%s: the Watcher %+v, git status %+v", state, got, countsOf(v))
	if got != want || countsOf(v) != plainWant {
		r.t.Errorf("%s: %+v and %+v, want %+v and %+v", state, got, countsOf(v), want, plainWant)
	}
}

// Attributes are read, so line endings are converted as git status does it.
func TestLineEndings(t *testing.T) {
	r := newReal(t)
	r.commit(map[string]string{".gitattributes": "*.txt text eol=crlf\n", "a.txt": "one\ntwo\n"})
	name := filepath.Join(r.dir, "a.txt")
	remove(t, name)
	r.run("checkout", "-q", "--", "a.txt")
	if data, err := os.ReadFile(name); err != nil || string(data) != "one\r\ntwo\r\n" {
		t.Fatalf("checked out %q, %v", data, err)
	}
	r.compare("just checked out", counts{}, counts{})
	// Now Git has to read the file to know.
	r.touch("a.txt")
	r.compare("touched", counts{}, counts{})
}

// Git LFS marks its filter as required. The sandbox stops the filter, so only
// the three options keep a touched file from failing the whole status.
func TestLFS(t *testing.T) {
	r := newReal(t)
	r.commit(map[string]string{
		".gitattributes": "*.bin filter=lfs diff=lfs merge=lfs -text\n",
		"a.bin":          "data\n",
	})
	marks := tempDir(t)
	trap := func(name string) string { return "/usr/bin/touch '" + filepath.Join(marks, name) + "'" }
	r.run("config", "filter.lfs.clean", trap("clean")+"; /bin/cat")
	r.run("config", "filter.lfs.process", trap("process"))
	r.run("config", "filter.lfs.required", "true")
	left := func() string {
		list, err := os.ReadDir(marks)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range list {
			names = append(names, e.Name())
			remove(t, filepath.Join(marks, e.Name()))
		}
		return strings.Join(names, " ")
	}
	left()

	r.touch("a.bin")
	res := r.status()
	if got := left(); got != "" || res.failed || res.none || countsOf(res.view) != (counts{}) {
		t.Errorf("the Watcher's status: left %q, %+v", got, res)
	}
	t.Logf("the Watcher: failed %v, %+v", res.failed, countsOf(res.view))

	// The sandbox alone: without the options the status fails.
	r.touch("a.bin")
	cmd := exec.Command(sandboxPath, "-D", "GIT="+r.git, "-p", profile, r.git, "status")
	cmd.Dir, cmd.Env = r.dir, r.env()
	out, err := cmd.CombinedOutput()
	if got := left(); got != "" || err == nil {
		t.Errorf("sandbox alone: left %q, %v: %s", got, err, out)
	}
	t.Logf("sandbox alone: %v", err)

	// The controls: Git prefers the process filter, which here speaks no
	// protocol; without it, it runs the clean filter.
	r.touch("a.bin")
	_, err = r.plain()
	if got := left(); got != "process" {
		t.Errorf("git status left %q, want the process filter's file", got)
	}
	t.Logf("git status with the trap as process filter: %v", err)
	r.run("config", "--unset", "filter.lfs.process")
	r.touch("a.bin")
	v, err := r.plain()
	if got := left(); got != "clean" || err != nil || countsOf(v) != (counts{}) {
		t.Errorf("git status left %q, %v, %+v", got, err, v)
	}
	t.Logf("git status with only the clean filter: %+v", countsOf(v))
}

func TestSHA256(t *testing.T) {
	r := newReal(t)
	if err := os.RemoveAll(filepath.Join(r.dir, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := r.try("init", "-q", "-b", "main", "--object-format=sha256"); err != nil {
		t.Skipf("this Git can't make a SHA-256 repository: %v", err)
	}
	r.commit(map[string]string{"a": "1\n", "b": "1\n", "c": "1\n"})
	if config := readSmall(filepath.Join(r.dir, ".git", "config")); !strings.Contains(config, "sha256") {
		t.Fatalf("not a SHA-256 repository: %s", config)
	}
	r.compare("clean", counts{}, counts{})
	write(t, filepath.Join(r.dir, "b"), "2\n", 0o644)
	r.run("stash", "-q")
	write(t, filepath.Join(r.dir, "b"), "3\n", 0o644)
	write(t, filepath.Join(r.dir, "c"), "3\n", 0o644)
	r.run("add", "c")
	write(t, filepath.Join(r.dir, "new"), "n\n", 0o644)
	want := counts{changed: 2, untracked: 1, stash: 1}
	r.compare("changed", want, want)
	if v := r.view(); v.Branch != "main" || len(v.Commit) != 7 {
		t.Errorf("status %+v", v)
	}
}

// The status is about the folder with .git, whatever core.worktree says.
func TestWorkTree(t *testing.T) {
	r := newReal(t)
	r.commit(map[string]string{"a": "1\n", "b": "1\n"})
	write(t, filepath.Join(r.dir, "a"), "2\n", 0o644)
	write(t, filepath.Join(r.dir, "new"), "n\n", 0o644)
	own := counts{changed: 1, untracked: 1}
	r.compare("without core.worktree", own, own)

	other := tempDir(t)
	for _, name := range []string{"x", "y", "z"} {
		write(t, filepath.Join(other, name), name, 0o644)
	}
	r.run("config", "core.worktree", other)
	// For git status a and b are gone, and the three files are new.
	r.compare("a folder with three files", own, counts{changed: 2, untracked: 3})

	for _, name := range []string{"h1", "h2", "h3", "h4"} {
		write(t, filepath.Join(r.home, name), name, 0o644)
	}
	r.run("config", "core.worktree", r.home)
	r.compare("the home folder", own, counts{changed: 2, untracked: 4})
}
