package main

// The two routes of templates, spec 72.4, answered by the program's own package:
// it only calculates.

import (
	"errors"
	"net/http"

	"deck/internal/model"
	"deck/internal/store"
	"deck/internal/template"
)

// maxTemplateBody is the program's limit, so that a file that is too large is
// told as such.
const maxTemplateBody = 8 << 20

// templateText is the body of POST /admin/template/read.
type templateText struct {
	Text string `json:"text"`
}

// templateExport makes the file of a template from the saved configuration.
func (m *mock) templateExport(_ *http.Request, req model.TemplateExport) reply {
	m.mu.Lock()
	config := m.config.Config // replaced as a whole on save, never changed in place
	m.mu.Unlock()
	file, err := template.Export(config, req)
	var invalid *store.ValidationError
	switch {
	case errors.As(err, &invalid):
		return invalidConfig(invalid.Path, invalid.Message)
	case err != nil:
		return fail(model.ErrInvalid, err.Error())
	}
	return ok(file)
}

// templateRead says what a template holds, or why the file is refused.
func (m *mock) templateRead(_ *http.Request, req templateText) reply {
	parts, err := template.Read([]byte(req.Text))
	if err != nil {
		return reply{http.StatusBadRequest, model.ErrorResponse{
			Error: model.ErrInvalid, Message: err.Error(), Checks: template.Checks(err),
		}}
	}
	return ok(parts)
}
