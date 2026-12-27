package httpd

// What the servers tell about the repositories of the sessions, spec 48.5.

import (
	"net/http"

	"deck/internal/actions"
	"deck/internal/model"
)

// Repos is what the servers need of the watcher of the sessions' repositories,
// *repo.Watcher. A session is named by its ID.
type Repos interface {
	// Detail returns the title and the checks of the pull request of a session,
	// and false if it has none to show.
	Detail(id string) (model.RepoDetail, bool)
	URL(id string) string    // of that pull request, or ""
	Status() model.GitStatus // whether Git and GitHub can be asked
}

const msgNotEncrypted = "Needs an encrypted connection"

// encrypted reports whether r came over TLS: with the program's own
// certificate, or under the private name, where Tailscale ends the TLS. private
// is as for allowed, which has checked that a request under that name says it
// came over HTTPS.
func encrypted(r *http.Request, private string) bool {
	return r.TLS != nil || underName(r, private)
}

// pulls returns what says where the pull request of a session is, or nil.
func (d Deps) pulls() func(string) string {
	if d.Repos == nil {
		return nil
	}
	return d.Repos.URL
}

// reads reports whether the caller may be told private text: it needs the right
// to read and an encrypted connection, as secret says. The right is checked
// first. It answers itself if not.
func reads(w http.ResponseWriter, by caller, secret bool) bool {
	switch {
	case !model.Allows(by.may, model.MayRead):
		writeError(w, actions.ErrForbidden.Code, actions.ErrForbidden.Message)
	case !secret:
		writeError(w, model.ErrForbidden, msgNotEncrypted)
	default:
		return true
	}
	return false
}

// repo tells the title and the names of the checks of the pull request of a
// session. Only this answer holds them, and only a phone that reads gets it.
func (p *phone) repo(w http.ResponseWriter, r *http.Request, by caller, secret bool) {
	if !reads(w, by, secret) {
		return
	}
	var detail model.RepoDetail
	found := false
	if p.d.Repos != nil {
		detail, found = p.d.Repos.Detail(r.URL.Query().Get("id"))
	}
	if !found {
		writeError(w, actions.ErrNoPull.Code, actions.ErrNoPull.Message)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// getGit tells the editor whether Git and GitHub can be asked.
func (a *admin) getGit(w http.ResponseWriter, _ *http.Request) {
	status := model.GitStatus{GitHub: "off"}
	if a.d.Repos != nil {
		status = a.d.Repos.Status()
	}
	writeJSON(w, http.StatusOK, status)
}
