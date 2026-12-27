package repo

import (
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// differences names what changed between two snapshots.
func differences(a, b map[string]string) []string {
	all := maps.Clone(a)
	maps.Copy(all, b)
	var list []string
	for _, path := range slices.Sorted(maps.Keys(all)) {
		if a[path] != b[path] {
			list = append(list, path)
		}
	}
	return list
}

// TestRule58: reading the status changes nothing in the repository.
func TestRule58(t *testing.T) {
	r := newReal(t)
	r.commit(map[string]string{"a": "1\n", "b": "1\n", "c": "1\n"})
	write(t, filepath.Join(r.dir, "b"), "2\n", 0o644)
	r.run("stash", "-q")
	write(t, filepath.Join(r.dir, "b"), "3\n", 0o644)
	write(t, filepath.Join(r.dir, "c"), "3\n", 0o644)
	r.run("add", "c")
	write(t, filepath.Join(r.dir, "new", "file"), "n\n", 0o644)
	// Only the time of a changes: Git reads it again and would note that.
	r.touch("a")
	r.w.run = func(cmd *exec.Cmd) error {
		top := find(r.dir, r.home).top
		if !slices.Equal(cmd.Args, gitCommand(sandboxPath, r.git, top)) || !slices.Equal(cmd.Env, gitEnv(r.home)) {
			t.Errorf("ran %q with %q", cmd.Args, cmd.Env)
		}
		return cmd.Run()
	}

	read := func(state string) {
		t.Helper()
		before := snapshot(t, r.dir)
		time.Sleep(20 * time.Millisecond)
		v := r.view()
		if v.Changed != 2 || v.Untracked != 1 || v.Stash != 1 || v.Branch != "main" {
			t.Errorf("%s: %+v", state, v)
		}
		if d := differences(before, snapshot(t, r.dir)); d != nil {
			t.Errorf("%s: reading changed %v", state, d)
		}
	}
	read("a touched file")
	lock := filepath.Join(r.dir, ".git", "index.lock")
	write(t, lock, "held by another\n", 0o644)
	read("a touched file and a lock")
	remove(t, lock)

	// The control: the same status without protection does write.
	before := snapshot(t, r.dir)
	r.run("status")
	d := differences(before, snapshot(t, r.dir))
	if !slices.Contains(d, filepath.Join(r.dir, ".git", "index")) {
		t.Errorf("without protection only %v changed: the test would not see a write", d)
	}
}
