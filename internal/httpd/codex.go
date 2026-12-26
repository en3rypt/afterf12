package httpd

// The editor's routes for Codex, and the rule that keeps developer mode out of
// the user's own Codex folder. Codex's hooks.json is the only file of Codex's
// that is written here.

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"deck/internal/codex"
	"deck/internal/model"
)

const msgNoCodex = "Codex wasn't found on this computer"

var errCodexDev = &apiError{model.ErrConflict, "Not available in developer mode"}

// codexFolder returns the Codex folder, "" if there is no full path to one, and
// whether it exists. It refuses in developer mode what is the user's own.
func (a *admin) codexFolder() (dir string, found bool, err error) {
	dir = a.d.CodexDir
	if a.d.Dev && ownCodex(dir) {
		return "", false, errCodexDev
	}
	if !filepath.IsAbs(dir) {
		return "", false, nil
	}
	info, err := os.Stat(dir)
	return dir, err == nil && info.IsDir(), nil
}

func (a *admin) codexStatus(w http.ResponseWriter, r *http.Request) {
	dir, _, err := a.codexFolder()
	if err != nil {
		a.answer(w, nil, err)
		return
	}
	status := model.CodexStatus{Policy: "ok"}
	// Without a path nothing is read: the names would be those of files in the
	// working folder.
	if dir != "" {
		status, err = codex.Status(dir, a.d.CodexRequirements, a.d.CodexPreferences, adminPort(r))
		if err != nil {
			a.answer(w, nil, err)
			return
		}
	}
	status.Seen = a.codexSeen.Load()
	writeJSON(w, http.StatusOK, status)
}

// codexToWrite returns the Codex folder for planning and installing, which would
// create a missing one. It answers itself if there is none to work in.
func (a *admin) codexToWrite(w http.ResponseWriter) (string, bool) {
	dir, found, err := a.codexFolder()
	switch {
	case err != nil:
		a.answer(w, nil, err)
	case !found:
		writeError(w, model.ErrConflict, msgNoCodex)
	default:
		return dir, true
	}
	return "", false
}

// codexPlan shows what turning Codex on would write, and keeps it, so that
// install writes exactly that.
func (a *admin) codexPlan(w http.ResponseWriter, r *http.Request) {
	dir, ok := a.codexToWrite(w)
	if !ok {
		return
	}
	p, err := codex.PlanInstall(dir, a.d.Store.HookHeaderPath(), adminPort(r))
	if err != nil {
		a.answer(w, nil, err)
		return
	}
	writeJSON(w, http.StatusOK, a.keep(codex.Source, p))
}

func (a *admin) codexInstall(w http.ResponseWriter, r *http.Request) {
	var req model.InstallRequest
	if !a.read(w, r, &req) {
		return
	}
	// Asked again: a link may lead elsewhere, or the folder be gone.
	if _, ok := a.codexToWrite(w); !ok {
		return
	}
	p, ok := a.planned(w, codex.Source, req.PlanID)
	if !ok {
		return
	}
	backup, err := codex.Install(p)
	a.answer(w, model.InstallResponse{Backup: backup}, err)
}

func (a *admin) codexUninstall(w http.ResponseWriter, r *http.Request) {
	dir, found, err := a.codexFolder()
	if err != nil || !found {
		a.answer(w, model.UninstallResponse{}, err)
		return
	}
	removed, err := codex.Uninstall(dir, adminPort(r))
	a.answer(w, model.UninstallResponse{Removed: removed}, err)
}

// ownCodex reports whether dir is not a full path, or whether it, or a file that
// is read or written in it, is in the user's own ~/.codex.
func ownCodex(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || !filepath.IsAbs(dir) {
		return true
	}
	own := filepath.Join(home, ".codex")
	// The folder comes first, so that nothing is looked at in one that is refused.
	paths := []string{dir, codex.HooksFile(dir), filepath.Join(dir, "config.toml")}
	return slices.ContainsFunc(paths, func(path string) bool { return inside(path, own) })
}

// inside reports whether path is dir or below it, directly or through links.
// What cannot be found out counts as inside. cmd/deck guards Claude's folder in
// the same way.
func inside(path, dir string) bool {
	// The text alone decides first, so that nothing in the folder is looked at.
	if within(path, dir) {
		return true
	}
	target, err := followLinks(path)
	if err != nil || within(target, dir) {
		return true
	}
	realDir, err := followLinks(dir)
	if err != nil || within(target, realDir) {
		return true
	}
	// Another spelling of the same folder.
	folder, err := os.Stat(dir)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	for p := target; ; p = filepath.Dir(p) {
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
