package httpd

import (
	"net/http"

	"deck/internal/actions"
	"deck/internal/model"
)

// request tells a phone that may answer requests what became of one. It says
// nothing of what was asked.
func (p *phone) request(w http.ResponseWriter, r *http.Request, by caller) {
	if !model.Allows(by.may, model.MayApprove) {
		writeError(w, actions.ErrForbidden.Code, actions.ErrForbidden.Message)
		return
	}
	state, known := p.d.Broker.State(by.device, r.URL.Query().Get("id"))
	if !known {
		writeError(w, model.ErrNotFound, "No such request")
		return
	}
	writeJSON(w, http.StatusOK, state)
}
