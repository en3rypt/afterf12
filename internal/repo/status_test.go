package repo

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

func TestParseStatus(t *testing.T) {
	parts := func(p ...string) []byte { return []byte(strings.Join(p, "\x00") + "\x00") }
	long := strings.Repeat("é", 100)
	for _, c := range []struct {
		name   string
		out    []byte
		want   model.RepoView
		branch string
	}{
		{"nothing", nil, model.RepoView{}, ""},
		{"empty repository", parts("# branch.oid (initial)", "# branch.head main"),
			model.RepoView{Branch: "main"}, "main"},
		{"detached", parts("# branch.oid 0123456789abcdef", "# branch.head (detached)"),
			model.RepoView{Commit: "0123456"}, ""},
		{"every line", parts(
			"# branch.oid 0123456789abcdef", "# branch.head topic/x", "# branch.upstream origin/topic/x",
			"# branch.ab +12 -3", "# stash 4", "# branch.new something", "#",
			"1 .M N... 100644 100644 100644 aaa aaa one", "1 M. N... 100644 100644 100644 aaa bbb two",
			"2 R. N... 100644 100644 100644 aaa aaa R100 new name", "? the old path",
			"u UU N... 100644 100644 100644 100644 aaa bbb ccc both",
			"? file", "? folder/", "? with\nline\nbreak\n1 x\nu y", "! ignored", "3 later", ""),
			model.RepoView{
				Branch: "topic/x", Commit: "0123456", Upstream: true, Ahead: 12, Behind: 3, Stash: 4,
				Changed: 3, Conflicts: 1, Untracked: 3,
			}, "topic/x"},
		{"a long and hidden branch", parts("# branch.head a\u202Eb" + long),
			model.RepoView{Branch: `a\u202Eb` + strings.Repeat("é", 72)}, "a\u202Eb" + long},
	} {
		got, branch := parseStatus(c.out)
		if got != c.want || branch != c.branch {
			t.Errorf("%s: %+v %q, want %+v %q", c.name, got, branch, c.want, c.branch)
		}
	}
}

func TestVisible(t *testing.T) {
	// The cases of internal/agent.
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"plain text é 日本 🎉", "plain text é 日本 🎉"},
		{"a\nb\tc d", "a\nb\tc d"},
		{"a\rb", `a\u000Db`},
		{"\x00\x1b[31m\x7f\u0085", `\u0000\u001B[31m\u007F\u0085`},
		{"\u202E\u202D\u2066\u2069\u200E", `\u202E\u202D\u2066\u2069\u200E`},
		{"\u200B\u200D\ufeff\u00ad", `\u200B\u200D\uFEFF\u00AD`},
		{"\u2028\u2029", `\u2028\u2029`},
		{"\u00a0\u2003\u3000", `\u00A0\u2003\u3000`},
		{"\U000E0041", `\U000E0041`},
		{"a\xffb\xc3", `a\uFFFDb\uFFFD`},
		{"\ufffd", "\ufffd"},
		{`\u202E`, `\u202E`},
	} {
		if got := visible(c.in); got != c.want {
			t.Errorf("visible(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for in, want := range map[string]string{"": "", "ab": "ab", "abc": "abc", "abcd": "abc", "日本語版": "日本語"} {
		if got := clip(in, 3); got != want {
			t.Errorf("clip(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFind(t *testing.T) {
	root := tempDir(t)
	gitDir := func(dir string) {
		write(t, filepath.Join(dir, "HEAD"), "ref: refs/heads/main\n", 0o644)
		write(t, filepath.Join(dir, "objects", "x"), "", 0o644)
		write(t, filepath.Join(dir, "refs", "x"), "", 0o644)
	}
	folder := func(path ...string) string {
		dir := filepath.Join(append([]string{root}, path...)...)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	home := folder("home")
	gitDir(filepath.Join(home, ".git"))
	repo := folder("home", "repo")
	gitDir(filepath.Join(repo, ".git"))
	sub := folder("home", "repo", "a", "b")
	tree := folder("tree")
	write(t, filepath.Join(tree, ".git"), "gitdir: ../home/repo/.git/worktrees/tree\r\n", 0o644)
	module := folder("home", "repo", "module")
	write(t, filepath.Join(module, ".git"), "gitdir: "+filepath.Join(repo, ".git", "modules", "module")+"\n", 0o644)
	other := folder("other")
	write(t, filepath.Join(other, ".git"), "something else", 0o644)
	// An empty .git is no repository, and Git would go on to the one outside.
	broken := folder("home", "repo", "broken", ".git")
	deep := func(levels int) string {
		return folder("home", "repo", strings.TrimSuffix(strings.Repeat("d/", levels), "/"))
	}
	at := func(dir string) place { return place{top: dir, gitDir: filepath.Join(dir, ".git")} }

	for _, c := range []struct {
		name, cwd string
		want      place
	}{
		{"the top", repo, at(repo)},
		{"below", sub, at(repo)},
		{"39 levels below", deep(39), at(repo)},
		{"40 levels below", deep(40), place{}},
		{"the home folder", home, place{}},
		{"below the home folder, outside a repository", folder("home", "docs"), place{}},
		{"a worktree", tree, place{top: tree, gitDir: filepath.Join(repo, ".git", "worktrees", "tree"), worktree: true}},
		{"a submodule", module, place{top: module, gitDir: filepath.Join(repo, ".git", "modules", "module")}},
		{"a .git file of another kind", other, place{top: other}},
		{"an empty .git", filepath.Dir(broken), place{}},
		{"no repository", folder("plain"), place{}},
		{"no folder", filepath.Join(root, "gone"), place{}},
		{"a relative folder", ".", place{}},
		{"no folder named", "", place{}},
	} {
		if got := find(c.cwd, home); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	// Two names of one folder give one repository.
	link := filepath.Join(root, "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Fatal(err)
	}
	if got := find(link, home); got != at(repo) {
		t.Errorf("through a link: %+v", got)
	}
	// The home folder by another name is still the home folder.
	homeLink := filepath.Join(root, "home-link")
	if err := os.Symlink(home, homeLink); err != nil {
		t.Fatal(err)
	}
	if got := find(home, homeLink); got != (place{}) {
		t.Errorf("the home folder through a link: %+v", got)
	}
}

// TestRealStatus reads repositories in each state with the real Git.
func TestRealStatus(t *testing.T) {
	check := func(t *testing.T, r *real, want model.RepoView) {
		t.Helper()
		got := r.view()
		if want.Commit == "?" {
			if len(got.Commit) != 7 {
				t.Errorf("commit %q", got.Commit)
			}
			want.Commit = got.Commit
		}
		if got != want {
			t.Errorf("status %+v, want %+v", got, want)
		}
	}
	// diverged leaves main and side with different contents of the file a.
	diverged := func(t *testing.T) *real {
		r := newReal(t)
		r.commit(map[string]string{"a": "1\n"})
		r.run("checkout", "-q", "-b", "side")
		r.commit(map[string]string{"a": "side\n"})
		r.run("checkout", "-q", "main")
		r.commit(map[string]string{"a": "main\n"})
		return r
	}
	// stops runs a command that has to stop on a conflict.
	stops := func(t *testing.T, r *real, args ...string) {
		t.Helper()
		if err := r.try(args...); err == nil {
			t.Fatalf("git %v: no conflict", args)
		}
	}
	conflict := model.RepoView{Branch: "main", Commit: "?", Conflicts: 1}

	t.Run("empty repository", func(t *testing.T) {
		r := newReal(t)
		check(t, r, model.RepoView{Branch: "main"})
		write(t, filepath.Join(r.dir, "line\nbreak"), "x", 0o644)
		write(t, filepath.Join(r.dir, "new", "one"), "x", 0o644)
		write(t, filepath.Join(r.dir, "new", "two"), "x", 0o644)
		check(t, r, model.RepoView{Branch: "main", Untracked: 2})
	})
	t.Run("changes, a rename and a stash", func(t *testing.T) {
		r := newReal(t)
		r.commit(map[string]string{"a": "1\n", "b": "1\n", "line\nbreak": "1\n"})
		write(t, filepath.Join(r.dir, "a"), "2\n", 0o644)
		r.run("stash", "-q")
		r.run("mv", "b", "c") // without renames: a file gone and a new one
		write(t, filepath.Join(r.dir, "line\nbreak"), "2\n", 0o644)
		check(t, r, model.RepoView{Branch: "main", Commit: "?", Changed: 3, Stash: 1})
	})
	t.Run("detached head", func(t *testing.T) {
		r := newReal(t)
		r.commit(map[string]string{"a": "1\n"})
		r.run("checkout", "-q", "--detach")
		check(t, r, model.RepoView{Commit: "?"})
	})
	t.Run("upstream", func(t *testing.T) {
		r := newReal(t)
		r.commit(map[string]string{"a": "1\n"})
		r.run("branch", "base")
		r.run("branch", "-q", "--set-upstream-to=base")
		check(t, r, model.RepoView{Branch: "main", Commit: "?", Upstream: true})
		r.commit(map[string]string{"a": "2\n"})
		r.commit(map[string]string{"a": "3\n"})
		r.run("checkout", "-q", "base")
		r.commit(map[string]string{"b": "1\n"})
		r.run("checkout", "-q", "main")
		check(t, r, model.RepoView{Branch: "main", Commit: "?", Upstream: true, Ahead: 2, Behind: 1})
	})
	t.Run("merge", func(t *testing.T) {
		r := diverged(t)
		stops(t, r, "merge", "side")
		want := conflict
		want.Op = "merge"
		check(t, r, want)
	})
	for name, flag := range map[string]string{"rebase": "--merge", "rebase with patches": "--apply"} {
		t.Run(name, func(t *testing.T) {
			r := diverged(t)
			stops(t, r, "rebase", flag, "side")
			check(t, r, model.RepoView{Commit: "?", Op: "rebase", Conflicts: 1})
		})
	}
	t.Run("cherry-pick", func(t *testing.T) {
		r := diverged(t)
		stops(t, r, "cherry-pick", "side")
		want := conflict
		want.Op = "cherry-pick"
		check(t, r, want)
	})
	t.Run("revert", func(t *testing.T) {
		r := newReal(t)
		r.commit(map[string]string{"a": "1\n"})
		r.commit(map[string]string{"a": "2\n"})
		r.commit(map[string]string{"a": "3\n"})
		stops(t, r, "revert", "--no-edit", "HEAD~1")
		want := conflict
		want.Op = "revert"
		check(t, r, want)
	})
	t.Run("bisect", func(t *testing.T) {
		r := newReal(t)
		r.commit(map[string]string{"a": "1\n"})
		r.run("bisect", "start")
		check(t, r, model.RepoView{Branch: "main", Commit: "?", Op: "bisect"})
	})
	t.Run("worktree", func(t *testing.T) {
		r := diverged(t)
		tree := filepath.Join(r.root, "tree")
		r.run("worktree", "add", "-q", tree, "side")
		r.dir = tree
		check(t, r, model.RepoView{Branch: "side", Commit: "?", Worktree: true})
		stops(t, r, "merge", "main")
		check(t, r, model.RepoView{Branch: "side", Commit: "?", Worktree: true, Op: "merge", Conflicts: 1})
		if moved(find(tree, r.home).gitDir, "side") || !moved(find(tree, r.home).gitDir, "main") {
			t.Error("the head of the worktree isn't read")
		}
	})
	t.Run("through Run", func(t *testing.T) {
		r := newReal(t)
		r.commit(map[string]string{"a": "1\n"})
		changed := make(chan struct{}, 1)
		r.w.o.Sessions = func() []Session { return []Session{{"s", r.dir}} }
		r.w.o.Active = func() bool { return true }
		r.w.o.Settings = func() model.GitSettings { return model.GitSettings{Show: true} }
		r.w.o.OnChange = func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			r.w.Run(t.Context())
		}()
		t.Cleanup(func() { <-done })
		select {
		case <-changed:
		case <-time.After(time.Minute):
			t.Fatal("nothing changed")
		}
		list := []model.Session{{ID: "s"}}
		r.w.Fill(list)
		if list[0].Repo == nil || list[0].Repo.Branch != "main" || list[0].Repo.At == 0 {
			t.Errorf("Fill: %+v", list[0].Repo)
		}
		if got := r.w.Status(); got != (model.GitStatus{Git: true, GitHub: "off"}) {
			t.Errorf("Status() = %+v", got)
		}
	})
}

// TestStatusTime logs the time of one status run on a small repository.
func TestStatusTime(t *testing.T) {
	r := newReal(t)
	files := map[string]string{}
	for i := range 100 {
		files[fmt.Sprintf("d%d/f%d", i%10, i)] = "content\n"
	}
	r.commit(files)
	var times []time.Duration
	for range 11 {
		start := time.Now()
		r.view()
		times = append(times, time.Since(start))
	}
	slices.Sort(times)
	t.Logf("one status run, 100 files: median %v, fastest %v", times[5], times[0])
}

// TestForgetting: a session is kept for a while without being listed, so that
// its test run isn't lost, and then dropped.
func TestForgetting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		dir := h.repo(statusOf("main"))
		h.start()
		h.event("late", testEvent("go test", false))
		pass(10 * time.Minute)
		// Listed later, it still has its test run.
		h.change(func() { h.list = []Session{{"late", dir}} })
		if s := h.fill("late"); s.Test == nil || s.Note != "Tests failed" {
			t.Errorf("before the scan: %+v", s)
		}
		pass(2 * time.Second) // Fill asked for a scan
		if h.fill("late").Repo == nil {
			t.Error("a new session got no status")
		}
		h.change(func() { h.list = nil })
		pass(2 * time.Hour)
		if len(h.w.sessions) != 0 || len(h.w.repos) != 0 {
			t.Errorf("kept %d sessions and %d repositories", len(h.w.sessions), len(h.w.repos))
		}
	})
}
