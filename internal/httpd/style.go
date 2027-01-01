package httpd

// Styles: the file of the worn one for the phones, and the editor's four routes.
// The routes only calculate: the editor saves a style as any other change.
// Nothing of a style is logged.

import (
	"net/http"
	"sync"

	"deck/internal/model"
	"deck/internal/store"
	"deck/internal/style"
)

// sheetPath is the file of the worn style. The phone asks for it with the mark of
// the file in the query, which is not looked at. Like every file of the page it
// needs no signature: it holds colours and measures only.
const sheetPath = "/style.css"

// sheet keeps the file of the worn style, made anew after a save.
type sheet struct {
	mu    sync.Mutex
	rev   int
	files static // empty while nothing made is worn
}

// of returns the file of the configuration as it is now.
func (s *sheet) of(settings *store.Store) static {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Read under the lock, so that an older one never takes the place of a newer.
	config, rev := settings.Config()
	if rev != s.rev {
		s.rev, s.files = rev, static{}
		// One that can't be drawn was logged when the layout was built.
		if look, ok := style.Worn(config); ok {
			s.files[sheetPath] = newAsset(look.Sheet(), "text/css; charset=utf-8", true)
		}
	}
	return s.files
}

func (p *phone) styleSheet(w http.ResponseWriter, r *http.Request) {
	if !p.sheet.of(p.d.Store).serve(w, r) {
		writeError(w, model.ErrNotFound, msgNotFound)
	}
}

func (a *admin) styleLooks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, style.Catalogue())
}

// styleResolve says what a style looks like, before or after it is saved.
func (a *admin) styleResolve(w http.ResponseWriter, r *http.Request) {
	var req model.StyleRequest
	if !a.read(w, r, &req) {
		return
	}
	if invalid := store.CheckStyleSettings("style", req.Style); invalid != nil {
		writeInvalid(w, invalid)
		return
	}
	preview, err := style.Preview(req.Style)
	if err != nil { // its text is written for the page
		writeInvalid(w, &store.ValidationError{Path: "style", Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

// styleExport makes the file of a style.
func (a *admin) styleExport(w http.ResponseWriter, r *http.Request) {
	var req model.StyleRequest
	if !a.read(w, r, &req) {
		return
	}
	if invalid := store.CheckStyleFile("style", req.Style); invalid != nil {
		writeInvalid(w, invalid)
		return
	}
	file, err := style.File(req.Style)
	a.answer(w, file, err)
}

// styleRead says what the file of a style holds, or why it is refused.
func (a *admin) styleRead(w http.ResponseWriter, r *http.Request) {
	var req model.StyleText
	if !a.read(w, r, &req) {
		return
	}
	read, notes, err := style.Read([]byte(req.Text))
	if err != nil { // its text is written for the page
		writeError(w, model.ErrInvalid, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.StyleRead{Style: read, Notes: notes})
}
