package main

// Git and GitHub, spec 48.2 and 52.4: what the program gives the watcher of the
// sessions' repositories.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"deck/internal/model"
	"deck/internal/repo"
)

const (
	// systemGit only stands in for the developer tools' Git. It is never run:
	// without them it opens a dialog that asks to install them.
	systemGit   = "/usr/bin/git"
	xcodeSelect = "/usr/bin/xcode-select"
	xcodeLimit  = 10 * time.Second
	gitLookGap  = time.Minute // between two looks that find no Git
)

// repoOptions returns what the watcher is made of. ok is false if there is to be
// none: a made-up system has one only if a flag names Git or gh, and then it
// looks for neither.
func (a *app) repoOptions() (o repo.Options, ok bool) {
	search := a.path
	if a.opts.fake {
		if a.opts.git == "" && a.opts.gh == "" {
			return repo.Options{}, false
		}
		search = ""
	}
	git := &gitFinder{ctx: a.ctx, path: search, named: a.opts.git, system: systemGit, xcode: xcodeSelect}
	return repo.Options{
		Git:      git.find,
		GH:       func() string { return findGH(search, a.opts.gh) },
		Path:     a.path,
		Home:     a.home,
		Sessions: a.repoSessions,
		Active:   func() bool { return a.hub.Phones() > 0 },
		Settings: a.gitSettings,
		OnChange: a.publishSessions,
		Log:      a.log,
	}, true
}

// repoSessions returns the listed sessions with their folders.
func (a *app) repoSessions() []repo.Session {
	var list []repo.Session
	for _, s := range a.table.View() {
		if info, ok := a.table.Get(s.ID); ok {
			list = append(list, repo.Session{ID: s.ID, Cwd: info.Cwd})
		}
	}
	return list
}

// gitSettings returns the settings of the latest configuration. The watcher asks
// for them with every state, under the hub's lock.
func (a *app) gitSettings() model.GitSettings {
	if set := a.git.Load(); set != nil {
		return *set
	}
	return model.GitSettings{}
}

// gitFinder finds the Git program and keeps the answer. It is safe for
// concurrent use.
type gitFinder struct {
	ctx    context.Context
	path   string // the PATH that is searched
	named  string // the program of -git, in place of the first in path
	system string // systemGit; tests name another file
	xcode  string // xcodeSelect; tests name a stand-in

	mu     sync.Mutex
	found  string
	looked time.Time
}

// find returns the Git program with all links resolved, or "". It looks again
// only if the file it found is gone, or a minute after it found none.
func (f *gitFinder) find() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.found != "" {
		if _, err := os.Stat(f.found); err == nil {
			return f.found
		}
	} else if !f.looked.IsZero() && time.Since(f.looked) < gitLookGap {
		return ""
	}
	f.looked = time.Now()
	f.found = f.look()
	return f.found
}

// look takes the first git of the PATH. If that is the system's, the Git of the
// developer tools is taken in its place.
func (f *gitFinder) look() string {
	first := f.named
	if first == "" {
		first = inPath(f.path, "git")
	}
	git := program(first)
	if git == "" || !f.isSystem(git) {
		return git
	}
	ctx, cancel := context.WithTimeout(f.ctx, xcodeLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.xcode, "-p")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	dir := strings.TrimSpace(string(out))
	if err != nil || !filepath.IsAbs(dir) {
		return ""
	}
	git = program(filepath.Join(dir, "usr", "bin", "git"))
	if git == "" || f.isSystem(git) {
		return ""
	}
	return git
}

// isSystem reports whether file is the system's git, also under another
// spelling.
func (f *gitFinder) isSystem(file string) bool {
	if file == f.system {
		return true
	}
	a, errA := os.Stat(file)
	b, errB := os.Stat(f.system)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

// findGH returns the gh program with all links resolved, or "": the one of -gh,
// or the first in path. It only looks at files.
func findGH(path, named string) string {
	if named == "" {
		named = inPath(path, "gh")
	}
	return program(named)
}

// inPath returns the first program of the name in the folders of path, or "". A
// folder that is not named in full is passed over: it would depend on where
// this program happens to run.
func inPath(path, name string) string {
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if file, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return file
		}
	}
	return ""
}

// program returns file with all links resolved, if it is a program that is
// named in full, else "".
func program(file string) string {
	if !filepath.IsAbs(file) {
		return ""
	}
	real, err := filepath.EvalSymlinks(file)
	if err != nil {
		return ""
	}
	if _, err := exec.LookPath(real); err != nil {
		return ""
	}
	return real
}
