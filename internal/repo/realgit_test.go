package repo

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// findGit finds the Git program as 48.2 says, or skips the test.
func findGit(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("the sandbox exists on macOS only")
	}
	if _, err := os.Stat(sandboxPath); err != nil {
		t.Skip("there is no sandbox-exec here")
	}
	git, err := exec.LookPath("git")
	if err == nil {
		git, err = filepath.EvalSymlinks(git)
	}
	if err != nil {
		t.Skip("there is no git in the PATH")
	}
	// /usr/bin/git is never run: it may open a dialog.
	if git == "/usr/bin/git" {
		out, err := exec.Command("/usr/bin/xcode-select", "-p").Output()
		git = filepath.Join(strings.TrimSpace(string(out)), "usr", "bin", "git")
		if _, statErr := os.Stat(git); err != nil || statErr != nil {
			t.Skip("there is no usable git: the developer tools are missing")
		}
	}
	return git
}

// real is a repository that the test made, and a Watcher that reads it with the
// real Git in the real sandbox. HOME is an empty folder.
type real struct {
	t         *testing.T
	w         *Watcher
	git, home string
	root, dir string // dir is the repository, root the folder around it
}

func newReal(t *testing.T) *real {
	t.Helper()
	git := findGit(t)
	r := &real{t: t, git: git, home: tempDir(t), root: tempDir(t)}
	r.dir = filepath.Join(r.root, "repo")
	if err := os.Mkdir(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.w = New(Options{
		Git:  func() string { return git },
		Home: r.home,
		// Only Status reads this.
		Settings: func() model.GitSettings { return model.GitSettings{} },
	})
	r.w.gitLimit = time.Minute
	r.run("init", "-q", "-b", "main")
	return r
}

// env is the environment the test makes its repositories with.
func (r *real) env() []string {
	return []string{
		"HOME=" + r.home, "PATH=/usr/bin:/bin", "LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES=" + r.root,
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid",
		"GIT_EDITOR=/usr/bin/true",
	}
}

// try runs git in the repository, without sandbox and options.
func (r *real) try(args ...string) error {
	cmd := exec.Command(r.git, args...)
	cmd.Dir, cmd.Env = r.dir, r.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %v: %w: %s", args, err, out)
	}
	return nil
}

func (r *real) run(args ...string) {
	r.t.Helper()
	if err := r.try(args...); err != nil {
		r.t.Fatal(err)
	}
}

// commit writes the files and commits everything.
func (r *real) commit(files map[string]string) {
	r.t.Helper()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		write(r.t, filepath.Join(r.dir, name), files[name], 0o644)
	}
	r.run("add", "-A")
	r.run("commit", "-q", "-m", "c")
}

// status is what the Watcher reads in the repository.
func (r *real) status() gitResult {
	r.t.Helper()
	p := find(r.dir, r.home)
	if p.top != r.dir {
		r.t.Fatalf("found %q, want %q", p.top, r.dir)
	}
	return r.w.status(r.t.Context(), p)
}

func (r *real) view() model.RepoView {
	r.t.Helper()
	res := r.status()
	if res.failed || res.none {
		r.t.Fatalf("no status: %+v", res)
	}
	return res.view
}

// snapshot is every file and folder below dir with its bytes and time.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sum := ""
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum = fmt.Sprintf("%x", sha256.Sum256(data))
		}
		all[path] = fmt.Sprintf("%v %d %d %s", info.Mode(), info.Size(), info.ModTime().UnixNano(), sum)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// touch gives a file another time, so that Git reads it again.
func (r *real) touch(name string) {
	r.t.Helper()
	at := time.Now().Add(-time.Duration(1+len(r.t.Name())) * time.Hour)
	if info, err := os.Stat(filepath.Join(r.dir, name)); err != nil {
		r.t.Fatal(err)
	} else if !info.ModTime().After(at.Add(time.Minute)) {
		at = info.ModTime().Add(-time.Hour)
	}
	if err := os.Chtimes(filepath.Join(r.dir, name), at, at); err != nil {
		r.t.Fatal(err)
	}
}
