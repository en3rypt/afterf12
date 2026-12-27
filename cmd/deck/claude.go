package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"deck/internal/claudecli"
	"deck/internal/model"
)

// The scopes of the hooks.
const (
	scopeUser    = "user"
	scopeProject = "project"
)

// The errors of settingsPaths. The editor shows their text.
var (
	errDevSettings = errors.New("Not available in developer mode")
	errScope       = errors.New("Unknown value")
	errFullPath    = errors.New("Enter a full path")
	errNoFolder    = errors.New("Folder not found")
)

// settingsPaths returns the function that names the Claude settings file of a
// scope. In developer mode it never names the user's own file, nor anything
// else inside the .claude or .codex folder of home. override replaces the file of
// both scopes.
func settingsPaths(home string, dev bool, override string) func(scope, dir string) (string, error) {
	return func(scope, dir string) (string, error) {
		if scope != scopeUser && scope != scopeProject {
			return "", errScope
		}
		path := override
		switch {
		case path != "":
		case scope == scopeUser:
			if dev {
				return "", errDevSettings
			}
			if home == "" {
				return "", errNoFolder
			}
			path = filepath.Join(home, ".claude/settings.json")
		default:
			dir = expandHome(dir, home)
			if !filepath.IsAbs(dir) {
				return "", errFullPath
			}
			info, err := os.Stat(dir)
			if err != nil {
				return "", err
			}
			if !info.IsDir() {
				return "", errNoFolder
			}
			path = filepath.Join(dir, ".claude/settings.local.json")
		}
		if dev && insideAgents(path, home) {
			return "", errDevSettings
		}
		return path, nil
	}
}

// expandHome replaces a leading "~/" with the home folder.
func expandHome(path, home string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok && home != "" {
		return filepath.Join(home, rest)
	}
	return path
}

// insideAgents reports whether path is in the .claude or .codex folder of home,
// directly or through links. What cannot be found out counts as inside.
func insideAgents(path, home string) bool {
	if home == "" {
		return true
	}
	dirs := []string{filepath.Join(home, ".claude"), filepath.Join(home, ".codex")}
	// The text alone decides first, so that nothing in either folder is looked at.
	if slices.ContainsFunc(dirs, func(dir string) bool { return within(path, dir) }) {
		return true
	}
	return slices.ContainsFunc(dirs, func(dir string) bool { return inside(path, dir) })
}

// inside is insideAgents for one folder, once the text of path is not in it.
func inside(path, dir string) bool {
	real, err := followLinks(path)
	if err != nil || within(real, dir) {
		return true
	}
	realDir, err := followLinks(dir)
	if err != nil || within(real, realDir) {
		return true
	}
	// Another spelling of the same folder.
	folder, err := os.Stat(dir)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	for p := real; ; p = filepath.Dir(p) {
		if info, err := os.Stat(p); err == nil && os.SameFile(info, folder) {
			return true
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
}

// within reports whether path is dir or below it. Letter case is ignored,
// because the usual file system of macOS ignores it.
func within(path, dir string) bool {
	path, dir = strings.ToLower(filepath.Clean(path)), strings.ToLower(filepath.Clean(dir))
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// followLinks resolves every symbolic link on the way to an absolute path, also
// one whose target does not exist yet. What does not exist stays as written.
func followLinks(path string) (string, error) {
	split := func(p string) []string {
		return strings.Split(filepath.ToSlash(p[len(filepath.VolumeName(p)):]), "/")
	}
	root := filepath.VolumeName(path) + string(filepath.Separator)
	done, rest := root, split(path)
	for links := 0; len(rest) > 0; {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			done = filepath.Dir(done)
			continue
		}
		next := filepath.Join(done, part)
		info, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			return filepath.Join(append([]string{next}, rest...)...), nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			done = next
			continue
		}
		if links++; links > 40 {
			return "", errors.New("too many symbolic links")
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			done = root
		}
		rest = slices.Concat(split(target), rest)
	}
	return done, nil
}

// cli returns the Claude Code program, or nil if there is none. The flag wins
// over the setting, and the setting over a search of the PATH.
func (a *app) cli() *claudecli.CLI {
	bin := a.opts.claude
	if bin == "" {
		config, _ := a.store.Config()
		bin = expandHome(config.Settings.Claude.ClaudePath, a.home)
	}
	// A made-up system does not go looking for the real program.
	if bin == "" && !a.opts.fake {
		bin = claudecli.Find(a.path, a.home)
	}
	if bin == "" {
		return nil
	}
	return claudecli.New(bin, a.path, time.Now)
}

// hooksInstalled reports whether our hooks are in the settings file of the
// user scope, or one of them has called since the start: an install for one
// project is only seen that way.
func (a *app) hooksInstalled() bool {
	if a.hooked.Load() {
		return true
	}
	path, err := a.settingsPath(scopeUser, "")
	if err != nil {
		return false
	}
	installed, _, err := claudecli.Status(path, a.adminPort)
	return err == nil && installed
}

// publishSessions sends what the session table holds to the phones. The hub
// drops a state that has not changed.
func (a *app) publishSessions() {
	a.hub.Update(func(s *model.State) {
		// Read under the hub's lock, so that the latest call wins.
		s.Sessions = a.table.View()
		a.repos.Fill(s.Sessions) // the hub's lock first, then the watcher's
		for i := range s.Sessions {
			// The hub's lock first, then that of the waits.
			s.Sessions[i].CanFollow = finished(s.Sessions[i].Status) && a.follow.Has(s.Sessions[i].ID)
		}
		if dirs := a.projects.Load(); dirs != nil {
			for i := range s.Sessions {
				// The hub's lock first, then the table's.
				if info, ok := a.table.Get(s.Sessions[i].ID); ok {
					s.Sessions[i].In = projectOf(info.Cwd, *dirs)
				}
			}
		}
		s.Claude.Roster = a.table.RosterState()
		s.Claude.Installed = a.installed.Load() || a.hooked.Load()
		// The first call of State is the start, from which nothing is news, so
		// there is none before the roster was read. One that can't be read
		// counts as read.
		if s.Claude.Roster != "off" {
			a.notify.watcher.State(s.Sessions) // the hub's lock first, then the watcher's
		}
	})
	a.keepForPush()
}

// finished reports whether a session with the status has ended its turn, so that
// a stored prompt can be sent to it if it waits for one.
func finished(status string) bool {
	switch status {
	case model.StDone, model.StIdle, model.StFailed:
		return true
	}
	return false
}

// readRoster asks Claude Code for its sessions.
func (a *app) readRoster(ctx context.Context) ([]claudecli.Entry, error) {
	cli := a.cli()
	if cli == nil {
		return nil, claudecli.ErrNotFound
	}
	entries, err := cli.Roster(ctx)
	// A single slow or failed answer should not change the tiles.
	if err != nil && !errors.Is(err, claudecli.ErrNotFound) {
		entries, err = cli.Roster(ctx)
	}
	return entries, err
}

// pollRoster reads the roster once and returns when to read it again, 0 for not
// by time.
func (a *app) pollRoster(ctx context.Context) time.Duration {
	entries, err := a.roster(ctx)
	installed := a.hooksInstalled()
	// A poll cut off by the end of the program says nothing about Claude.
	if ctx.Err() == nil {
		a.installed.Store(installed)
		a.table.SetRoster(entries, err)
		a.publishSessions()
	}
	// With no phone connected it is read only for a phone that is locked. With
	// hooks and no turn under way, their events alone say when to read again.
	if a.hub.Phones() == 0 && a.signedUp() {
		unfinished := func(s model.Session) bool { return !finished(s.Status) }
		if installed && !slices.ContainsFunc(a.table.View(), unfinished) {
			return 0
		}
		return pollAway
	}
	if installed {
		return pollWithHooks
	}
	return pollWithoutHooks
}

// The timing of the roster polls.
const (
	pollWithHooks    = 10 * time.Second
	pollWithoutHooks = 4 * time.Second
	pollAway         = 30 * time.Second // for a locked phone
	burstDelay       = time.Second
)

// poller decides when the roster is read: only while a phone is connected or a
// locked one is to be told, when asked, one second after a burst of hook events,
// and at an interval.
type poller struct {
	phones func() int
	away   func() bool                                // a phone is to be told while it is locked
	poll   func(context.Context) (next time.Duration) // 0: not by time
	now    chan struct{}
	hooks  chan struct{}
	asked  chan chan struct{} // closed once a poll that began then is done
}

func newPoller(phones func() int, poll func(context.Context) time.Duration) *poller {
	return &poller{
		phones: phones,
		away:   func() bool { return false },
		poll:   poll,
		now:    make(chan struct{}, 1),
		hooks:  make(chan struct{}, 1),
		asked:  make(chan chan struct{}),
	}
}

// refresh asks for a poll at once. It never blocks.
func (p *poller) refresh() { signalOn(p.now) }

// hookEvent asks for a poll after the burst of events this one belongs to. It
// never blocks.
func (p *poller) hookEvent() { signalOn(p.hooks) }

// read asks for a poll that starts now, and waits until it is done or ctx ends.
func (p *poller) read(ctx context.Context) {
	done := make(chan struct{})
	select {
	case p.asked <- done:
	case <-ctx.Done():
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// signalOn leaves a signal in a channel of one, unless there is one already.
func signalOn(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// run polls until ctx ends. It is the only caller of poll.
func (p *poller) run(ctx context.Context) {
	var periodic, burst <-chan time.Time
	for {
		var done chan struct{} // of the one who waits for this poll
		select {
		case <-ctx.Done():
			return
		case <-p.hooks:
			if p.phones() > 0 || p.away() {
				burst = time.After(burstDelay)
			}
			continue
		case <-p.now:
		case <-periodic:
		case <-burst:
		case done = <-p.asked:
		}
		periodic, burst = nil, nil
		if p.phones() > 0 || p.away() {
			if next := p.poll(ctx); next > 0 {
				periodic = time.After(next)
			}
		}
		if done != nil {
			close(done)
		}
	}
}
