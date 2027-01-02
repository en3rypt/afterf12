package httpd

// The route that shows the system's own window for choosing a folder. It is for
// the editor alone, behind its token. The folder is in no log line.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"deck/internal/model"
	"deck/internal/platform"
)

const (
	chooseLimit = 5 * time.Minute // a window that is forgotten closes

	msgChoosing = "A folder is being chosen already"
	msgNoChoose = "A folder can't be chosen on this computer"
)

// choose answers POST /admin/choose once the user has chosen a folder or given
// up. The window closes when the page goes, and after chooseLimit.
func (a *admin) choose(w http.ResponseWriter, r *http.Request) {
	if !a.choosing.CompareAndSwap(false, true) {
		writeError(w, model.ErrConflict, msgChoosing)
		return
	}
	defer a.choosing.Store(false)
	ctx, cancel := context.WithTimeout(r.Context(), chooseLimit)
	defer cancel()

	path, err := a.d.Platform.ChooseFolder(ctx)
	switch {
	case errors.Is(err, platform.ErrUnsupported):
		writeError(w, model.ErrUnsupported, msgNoChoose)
	// The time is up, which is as if the user gave up, or nobody waits.
	case ctx.Err() != nil:
		writeJSON(w, http.StatusOK, model.ChosenFolder{})
	case err != nil:
		a.log.Error("folder not chosen", "err", err)
		writeError(w, model.ErrFailed, msgSomething)
	default:
		home, _ := os.UserHomeDir() // "" if it is not known
		writeJSON(w, http.StatusOK, model.ChosenFolder{Path: inHome(path, home)})
	}
}

// inHome writes a folder in the home folder as one that starts with ~/.
func inHome(path, home string) string {
	home = strings.TrimRight(home, "/")
	switch rest, in := strings.CutPrefix(path, home+"/"); {
	case home == "":
		return path
	case path == home:
		return "~/"
	case in:
		return "~/" + rest
	}
	return path
}
