package repo

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"deck/internal/agent"
	"deck/internal/model"
)

// profile is the sandbox Git runs in: no network, no writing, and no program
// but Git itself. That is what keeps a repository's settings from doing harm.
const profile = `(version 1)(allow default)(deny network*)(deny file-write*)(allow file-write* (literal "/dev/null"))(deny process-exec*)(allow process-exec* (literal (param "GIT")))`

const maxLevels = 40

// place is a repository as found from its files.
type place struct {
	top      string // the folder with .git, "" for none
	gitDir   string
	worktree bool
}

// find walks up from cwd to the first folder with .git. The home folder is
// never a repository.
func find(cwd, home string) place {
	if !filepath.IsAbs(cwd) {
		return place{}
	}
	dir, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return place{}
	}
	for range maxLevels {
		dot := filepath.Join(dir, ".git")
		info, err := os.Stat(dot)
		if errors.Is(err, fs.ErrNotExist) && filepath.Dir(dir) != dir {
			dir = filepath.Dir(dir)
			continue
		}
		if err != nil || sameFile(dir, home) {
			break
		}
		if info.IsDir() {
			// Git passes over a folder that is no repository and would go on to
			// an outer one, which could be that of the home folder.
			if !exists(dot, "HEAD") || !exists(dot, "commondir") && !(exists(dot, "objects") && exists(dot, "refs")) {
				break
			}
			return place{top: dir, gitDir: dot}
		}
		p := place{top: dir}
		if to, ok := strings.CutPrefix(readSmall(dot), "gitdir: "); ok {
			p.gitDir = strings.TrimRight(to, "\r\n")
			if !filepath.IsAbs(p.gitDir) {
				p.gitDir = filepath.Join(dir, p.gitDir)
			}
			p.worktree = filepath.Base(filepath.Dir(p.gitDir)) == "worktrees"
		}
		return p
	}
	return place{}
}

func sameFile(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

// readSmall returns the start of a regular file, or "".
func readSmall(path string) string {
	// Opening a pipe would wait for a writer.
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, 4096))
	return string(data)
}

// operation is what is in progress in a Git folder; the first match wins.
func operation(gitDir string) string {
	if gitDir == "" {
		return ""
	}
	for _, o := range []struct{ file, op string }{
		{"rebase-merge", "rebase"},
		{"rebase-apply", "rebase"},
		{"MERGE_HEAD", "merge"},
		{"CHERRY_PICK_HEAD", "cherry-pick"},
		{"REVERT_HEAD", "revert"},
		{"BISECT_LOG", "bisect"},
	} {
		if exists(gitDir, o.file) {
			return o.op
		}
	}
	return ""
}

type gitResult struct {
	top          string
	view         model.RepoView
	branch       string
	none, failed bool // none: there is no Git or no sandbox to run it in
}

func (w *Watcher) sandboxed() bool {
	if w.sandbox == "" {
		return false
	}
	_, err := os.Stat(w.sandbox)
	return err == nil
}

// status runs git status in the sandbox. There is no other way here to run Git.
func (w *Watcher) status(ctx context.Context, p place) gitResult {
	res := gitResult{top: p.top}
	git := w.o.Git()
	if !w.sandboxed() || !filepath.IsAbs(git) {
		res.none = true
		return res
	}
	env := []string{
		"HOME=" + w.o.Home,
		"PATH=/usr/bin:/bin",
		"LC_ALL=C",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_NO_LAZY_FETCH=1",
	}
	out, _, code := w.command(ctx, w.gitLimit, gitMax, p.top, env, w.sandbox,
		"-D", "GIT="+git, "-p", profile, git, "--no-pager",
		// The folder with .git, whatever core.worktree says.
		"--work-tree="+p.top,
		"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null",
		// The sandbox stops LFS's filter, which LFS marks as required: without
		// these a touched file would make the whole status fail.
		"-c", "filter.lfs.clean=", "-c", "filter.lfs.process=", "-c", "filter.lfs.required=false",
		"status", "--porcelain=v2", "--branch", "--show-stash", "--ahead-behind",
		"--untracked-files=normal", "--ignore-submodules=all", "--no-renames", "-z")
	if code != 0 {
		if ctx.Err() == nil {
			w.o.Log.Warn("git status failed", "exit", code)
		}
		res.failed = true
		return res
	}
	res.view, res.branch = parseStatus(out)
	res.view.Op, res.view.Worktree = operation(p.gitDir), p.worktree
	return res
}

// parseStatus reads the output of git status --porcelain=v2 -z. It keeps no
// path. It also returns the branch as Git wrote it.
func parseStatus(out []byte) (model.RepoView, string) {
	var v model.RepoView
	var branch string
	parts := strings.Split(string(out), "\x00")
	for i := 0; i < len(parts); i++ {
		kind, rest, _ := strings.Cut(parts[i], " ")
		switch kind {
		case "#":
			key, value, _ := strings.Cut(rest, " ")
			switch key {
			case "branch.oid":
				if value != "(initial)" {
					v.Commit = clip(agent.Visible(value), 7)
				}
			case "branch.head":
				if value != "(detached)" {
					branch = value
				}
			case "branch.upstream":
				v.Upstream = true
			case "branch.ab":
				ahead, behind, _ := strings.Cut(value, " ")
				v.Ahead, _ = strconv.Atoi(strings.TrimPrefix(ahead, "+"))
				v.Behind, _ = strconv.Atoi(strings.TrimPrefix(behind, "-"))
			case "stash":
				v.Stash, _ = strconv.Atoi(value)
			}
		case "1":
			v.Changed++
		case "2":
			v.Changed++
			i++ // the old path
		case "u":
			v.Conflicts++
		case "?":
			v.Untracked++
		}
	}
	v.Branch = clip(agent.Visible(branch), 80)
	return v, branch
}
