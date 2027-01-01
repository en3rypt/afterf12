package main

// Styles as the mock has them: the editor's four routes and the file of the worn
// style, answered by the program's own packages, and the flags -styles and
// -clock.

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"

	"deck/internal/model"
	"deck/internal/store"
	"deck/internal/style"
)

// The values of -styles and -clock.
var (
	styleCounts = []int{0, 2, 12}
	clockStates = []string{"", model.Clock12, model.Clock24}
)

// withStyles sets -styles and -clock. The mock's styles lie in the folder design
// of dir; -look made wears the first, also with -styles 0. It comes after
// withStart.
func withStyles(count int, clock, dir string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(styleCounts, count) {
			return fmt.Errorf("-styles must be 0, 2 or 12, not %d", count)
		}
		if !slices.Contains(clockStates, clock) {
			return fmt.Errorf("-clock must be 12 or 24, not %q", clock)
		}
		m.stylesStart, m.clockStart = count, clock
		if count == 0 && m.lookStart != model.ThemeMade {
			return nil
		}
		var sample struct {
			Styles []model.DeckStyle `json:"styles"`
		}
		if err := readFixtures(filepath.Join(dir, "design"), map[string]any{"styles": &sample}); err != nil {
			return err
		}
		m.styles = sample.Styles
		return nil
	}
}

// resetStyles puts the styles and the clock into the configuration. The caller
// holds the lock.
func (m *mock) resetStyles() {
	config := &m.config.Config
	count, made := m.stylesStart, m.lookStart == model.ThemeMade
	if made {
		count = max(count, 1)
	}
	if count > 0 && count <= len(m.styles) {
		config.Styles = slices.Clone(m.styles[:count])
	}
	if made && len(config.Styles) > 0 {
		config.Settings.Look.Wear = config.Styles[0].ID
	}
	if m.clockStart != "" {
		config.Settings.Clock = m.clockStart
	}
}

// styleSheet is GET /style.css of the phone's page.
func (m *mock) styleSheet(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	config := m.config.Config // replaced as a whole on save, never changed in place
	m.mu.Unlock()
	look, ok := style.Worn(config)
	if !ok {
		write(w, fail(model.ErrNotFound, "Not found"))
		return
	}
	serveBytes(w, r, ".css", look.Sheet())
}

func styleLooks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, style.Catalogue())
}

func styleResolve(_ *http.Request, req model.StyleRequest) reply {
	if invalid := store.CheckStyleSettings("style", req.Style); invalid != nil {
		return invalidConfig(invalid.Path, invalid.Message)
	}
	preview, err := style.Preview(req.Style)
	if err != nil {
		return invalidConfig("style", err.Error())
	}
	return ok(preview)
}

func styleExport(_ *http.Request, req model.StyleRequest) reply {
	if invalid := store.CheckStyleFile("style", req.Style); invalid != nil {
		return invalidConfig(invalid.Path, invalid.Message)
	}
	file, err := style.File(req.Style)
	if err != nil {
		return fail(model.ErrFailed, "Something went wrong")
	}
	return ok(file)
}

func styleRead(_ *http.Request, req model.StyleText) reply {
	read, notes, err := style.Read([]byte(req.Text))
	if err != nil {
		return fail(model.ErrInvalid, err.Error())
	}
	return ok(model.StyleRead{Style: read, Notes: notes})
}
