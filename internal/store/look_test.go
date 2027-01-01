package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"deck/internal/model"
)

var defaultLook = model.LookSettings{Style: "glass", Theme: "tide"}

// Versions 1 and 2 had no look. They get the default one and keep the rest.
func TestConfigOlderGetsLook(t *testing.T) {
	for _, from := range []int{1, 2} {
		old := defaults(t)
		old.Settings.KeepAwake = false
		old.Settings.AdminPort = 50000
		// Version 2 knew Codex, so its choice stays. Version 1 gets the default.
		old.Settings.Codex.Ask = from == 1
		content := withVersion(t, old, from)

		dir := t.TempDir()
		write(t, dir, configName, content)
		s := open(t, dir)
		c, _ := s.Config()
		if c.Version != model.ConfigVersion || c.Settings.Look != defaultLook {
			t.Fatalf("from %d: version %d, look %+v", from, c.Version, c.Settings.Look)
		}
		if s.Fresh() || !reflect.DeepEqual(c, old) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Fatalf("from %d: something else changed, or the file was taken as broken", from)
		}
		if read(t, dir, configName) != content {
			t.Fatalf("from %d: Open rewrote config.json", from)
		}
		save(t, s, c)
		version, err := readVersion([]byte(read(t, dir, configName)))
		if err != nil || version != model.ConfigVersion {
			t.Fatalf("from %d: saved version %v, %v", from, version, err)
		}
		if read(t, dir, configName+bakSuffix) != content {
			t.Fatalf("from %d: the backup is not the old file", from)
		}
	}
}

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
	c.Settings.Look = model.LookSettings{Style: "glass", Theme: "moss"}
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
	styles := []string{"matte", "soft", "glass", "contrast"}
	themes := []string{"tide", "mono", "graphite", "midnight", "moss", "paper"}

	t.Run("accepted", func(t *testing.T) {
		for _, style := range styles {
			for _, theme := range themes {
				look := model.LookSettings{Style: style, Theme: theme}
				c := defaults(t)
				c.Settings.Look = look
				dir := t.TempDir()
				save(t, open(t, dir), c)
				got, _ := open(t, dir).Config()
				if got.Settings.Look != look || len(brokenFiles(t, dir, configName)) != 0 {
					t.Errorf("%+v read back as %+v", look, got.Settings.Look)
				}
			}
		}
	})

	const (
		stylePath = "settings.look.style"
		themePath = "settings.look.theme"
	)
	refused := []struct {
		name  string
		style string
		theme string
		path  string
	}{
		{"other style", "neon", "graphite", stylePath},
		{"other theme", "matte", "sand", themePath},
		{"style in capitals", "Matte", "graphite", stylePath},
		{"theme in capitals", "matte", "PAPER", themePath},
		{"style with a space", "glass ", "graphite", stylePath},
		{"empty style", "", "graphite", stylePath},
		{"empty theme", "matte", "", themePath},
		{"theme as style", "moss", "moss", stylePath},
		{"style as theme", "soft", "soft", themePath},
		{"both wrong", "x", "y", stylePath},
	}

	for _, tc := range refused {
		t.Run("save "+tc.name, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			save(t, s, defaults(t))
			before := read(t, dir, configName)

			c, rev := s.Config()
			c.Settings.Look = model.LookSettings{Style: tc.style, Theme: tc.theme}
			_, err := s.SaveConfig(c, rev)
			var verr *ValidationError
			if !errors.As(err, &verr) || verr.Path != tc.path || verr.Message != "Unknown value" {
				t.Fatalf("SaveConfig: %v, want %s: Unknown value", err, tc.path)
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
		look := map[string]any{"style": tc.style, "theme": tc.theme}
		files = append(files, file{tc.name, withLook(t, look), tc.path})
	}
	files = append(files,
		file{"no look", withLook(t, nil), stylePath},
		file{"empty look", withLook(t, map[string]any{}), stylePath},
		file{"no style", withLook(t, map[string]any{"theme": "graphite"}), stylePath},
		file{"no theme", withLook(t, map[string]any{"style": "matte"}), themePath},
		file{"a number", withLook(t, map[string]any{"style": 1, "theme": "graphite"}), ""},
		file{"a third word", withLook(t, map[string]any{"style": "matte", "theme": "graphite", "css": "x"}), ""},
	)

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
