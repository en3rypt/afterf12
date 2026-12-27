package httpd

// The conversation of a session, spec 55.3. Only this answer holds its texts:
// the live stream never carries them.

import (
	"net/http"
	"strconv"

	"deck/internal/model"
)

// Talk is what the servers need of the conversations, *talk.Log.
type Talk interface {
	View(session string, after int64) model.TalkView
}

// talk tells the entries of a session with a number above "after", only to a
// phone that reads. An unknown session has none.
func (p *phone) talk(w http.ResponseWriter, r *http.Request, by caller, secret bool) {
	if !reads(w, by, secret) {
		return
	}
	query := r.URL.Query()
	after, err := strconv.ParseInt(query.Get("after"), 10, 64)
	if err != nil {
		after = 0 // without a number, all that is kept
	}
	var view model.TalkView
	if p.d.Talk != nil {
		view = p.d.Talk.View(query.Get("id"), after)
	}
	writeJSON(w, http.StatusOK, view)
}
