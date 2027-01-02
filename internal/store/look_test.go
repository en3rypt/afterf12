package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"deck/internal/model"
)

var defaultLook = model.LookSettings{Theme: "tide"}

func TestDefaultLook(t *testing.T) {
	for _, hasAgent := range []bool{false, true} {
		c := DefaultConfig(nil, hasAgent)
		if c.Version != model.ConfigVersion || c.Settings.Look != defaultLook {
			t.Errorf("hasAgent %v: version %d, look %+v", hasAgent, c.Version, c.Settings.Look)
		}
	}
}

func TestSavedLookStays(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	c := defaults(t)
	c.Settings.Look = model.LookSettings{Theme: "moss"}
	save(t, s, c)

	again := open(t, dir)
	got, _ := again.Config()
	if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
		t.Fatalf("after reopening: look %+v", got.Settings.Look)
	}
}

func TestDefaultSessionsPage(t *testing.T) {
	without := DefaultConfig(nil, false).Profiles[0].Pages
	if len(without) != 1 || without[0].Kind != model.PageKeys {
		t.Errorf("no agent: pages %+v", without)
	}
	with := DefaultConfig(nil, true).Profiles[0].Pages
	want := model.Page{ID: "sessions", Name: "Sessions", Kind: model.PageSessions, Keys: model.List[model.Key]{}}
	if len(with) != 2 || !reflect.DeepEqual(with[1], want) {
		t.Errorf("an agent: pages %+v", with)
	}
}

// withLook returns the default configuration as a file of the current version,
// with look as its settings.look. A nil look leaves it out.
func withLook(t *testing.T, look any) string {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(withVersion(t, defaults(t), model.ConfigVersion)), &doc); err != nil {
		t.Fatal(err)
	}
	settings := doc["settings"].(map[string]any)
	if look == nil {
		delete(settings, "look")
	} else {
		settings["look"] = look
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Rule 55: only the fixed words are accepted as a look.
func TestRule55(t *testing.T) {
	themes := []string{"tide", "mono", "graphite", "midnight", "moss", "paper"}

	t.Run("accepted", func(t *testing.T) {
		for _, theme := range themes {
			look := model.LookSettings{Theme: theme}
			c := defaults(t)
			c.Settings.Look = look
			dir := t.TempDir()
			save(t, open(t, dir), c)
			got, _ := open(t, dir).Config()
			if got.Settings.Look != look || len(brokenFiles(t, dir, configName)) != 0 {
				t.Errorf("%+v read back as %+v", look, got.Settings.Look)
			}
		}
	})

	const themePath = "settings.look.theme"
	refused := []struct {
		name  string
		theme string
	}{
		{"other theme", "sand"},
		{"theme in capitals", "PAPER"},
		{"theme with a space", "tide "},
		{"empty theme", ""},
		{"a surface as theme", "soft"},
	}

	for _, tc := range refused {
		t.Run("save "+tc.name, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			save(t, s, defaults(t))
			before := read(t, dir, configName)

			c, rev := s.Config()
			c.Settings.Look = model.LookSettings{Theme: tc.theme}
			_, err := s.SaveConfig(c, rev)
			var verr *ValidationError
			if !errors.As(err, &verr) || verr.Path != themePath || verr.Message != "Unknown value" {
				t.Fatalf("SaveConfig: %v, want %s: Unknown value", err, themePath)
			}
			now, nowRev := s.Config()
			if nowRev != rev || now.Settings.Look != defaultLook || read(t, dir, configName) != before {
				t.Fatal("the refused look changed something")
			}
		})
	}

	type file struct {
		name    string
		content string
		path    string // "" if the file cannot even be decoded
	}
	var files []file
	for _, tc := range refused {
		files = append(files, file{tc.name, withLook(t, map[string]any{"theme": tc.theme}), themePath})
	}
	files = append(files,
		file{"no look", withLook(t, nil), themePath},
		file{"empty look", withLook(t, map[string]any{}), themePath},
		file{"no theme", withLook(t, map[string]any{"wear": ""}), themePath},
		file{"a number", withLook(t, map[string]any{"theme": 1}), ""},
		file{"a further field", withLook(t, map[string]any{"theme": "graphite", "css": "x"}), ""},
	)
	// A surface is no word of a look: the field is one that isn't known.
	withStyle := withLook(t, map[string]any{"style": "glass", "theme": "graphite"})
	if _, err := parseConfig([]byte(withStyle)); err == nil || !strings.Contains(err.Error(), `unknown field "style"`) {
		t.Errorf("a look with a style: %v", err)
	}
	files = append(files, file{"a style", withStyle, ""})

	for _, f := range files {
		t.Run("load "+f.name, func(t *testing.T) {
			_, err := parseConfig([]byte(f.content))
			var verr *ValidationError
			switch {
			case err == nil:
				t.Fatal("parseConfig accepted it")
			case f.path != "" && (!errors.As(err, &verr) || verr.Path != f.path || verr.Message != "Unknown value"):
				t.Fatalf("parseConfig: %v, want %s: Unknown value", err, f.path)
			}

			// Like any other invalid file, it is moved aside and not used.
			dir := t.TempDir()
			write(t, dir, configName, f.content)
			s := open(t, dir)
			if c, _ := s.Config(); !s.Fresh() || c.Version != 0 || len(brokenFiles(t, dir, configName)) != 1 {
				t.Fatalf("Open: fresh %v, version %d", s.Fresh(), c.Version)
			}
		})
	}
}
