package httpd

// The two routes of templates, spec 72.4. Both only calculate: the editor adds
// what was read itself and saves it as any other change. Nothing of a template
// is logged.

import (
	"errors"
	"net/http"

	"deck/internal/model"
	"deck/internal/store"
	"deck/internal/template"
)

// templateText is the body of POST /admin/template/read.
type templateText struct {
	Text string `json:"text"`
}

// templateExport makes the file of a template from the stored configuration.
func (a *admin) templateExport(w http.ResponseWriter, r *http.Request) {
	var req model.TemplateExport
	if !a.read(w, r, &req) {
		return
	}
	config, _ := a.d.Store.Config()
	file, err := template.Export(config, req)
	var invalid *store.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeInvalid(w, invalid)
	case err != nil: // its text is written for the page
		writeError(w, model.ErrInvalid, err.Error())
	default:
		writeJSON(w, http.StatusOK, file)
	}
}

// templateRead says what a template holds, or why the file is refused.
func (a *admin) templateRead(w http.ResponseWriter, r *http.Request) {
	var req templateText
	if !a.read(w, r, &req) {
		return
	}
	parts, err := template.Read([]byte(req.Text))
	if err != nil { // its text is written for the page
		writeJSON(w, http.StatusBadRequest, model.ErrorResponse{
			Error: model.ErrInvalid, Message: err.Error(), Checks: template.Checks(err),
		})
		return
	}
	writeJSON(w, http.StatusOK, parts)
}
