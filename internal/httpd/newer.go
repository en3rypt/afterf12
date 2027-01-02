package httpd

// The server that runs in place of the editor's when the settings were made by a
// newer version. It serves the editor's page, so that the page can say why
// nothing else works, and it writes nothing.

import (
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"deck/internal/auth"
	"deck/internal/brand"
	"deck/internal/model"
)

// NewerDeps is what that server works with.
type NewerDeps struct {
	Static       fs.FS
	Admin        *auth.Admin
	ControlToken string // of a second launch; "" lets none in
	OpenEditor   func()
	Version      string // of this program
}

type newer struct {
	d       NewerDeps
	files   static
	message string
}

// NewNewer returns the handler of the editor's port while the settings are those
// of a newer version. Every route of the editor says so, and a hook finds
// nothing, so that an agent asks at the computer.
func NewNewer(d NewerDeps) http.Handler {
	return &newer{
		d:     d,
		files: loadStatic(d.Static, "admin", slog.Default(), "shared", "admin", "extra"),
		message: fmt.Sprintf("The settings were made by a newer version of %s, and this one is %s. "+
			"The file was left as it is, so your deck is still in it. Update %s to open it.",
			brand.Name, d.Version, brand.Name),
	}
}

func (n *newer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !fromThisComputer(w, r) {
		return
	}
	path := r.URL.Path
	switch post := r.Method == http.MethodPost; {
	case strings.HasPrefix(path, "/hook/"):
		writeError(w, model.ErrNotFound, msgNotFound)
	case path == "/admin/login" && post:
		signIn(w, r, n.d.Admin)
	case path == "/admin/open" && post:
		showEditor(w, r, n.d.ControlToken, n.d.OpenEditor)
	case path == "/admin" || strings.HasPrefix(path, "/admin/"):
		if signedIn(w, r, n.d.Admin) {
			writeError(w, model.ErrNewer, n.message)
		}
	default:
		if !n.files.serve(w, r) {
			writeError(w, model.ErrNotFound, msgNotFound)
		}
	}
}
