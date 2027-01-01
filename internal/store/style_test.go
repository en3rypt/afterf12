package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
)

// fileOf13 is c as a file of version 13, which had no styles and no clock.
func fileOf13(t *testing.T, c model.Config) string {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(mustJSON(t, c), &doc); err != nil {
		t.Fatal(err)
	}
	settings := doc["settings"].(map[string]any)
	delete(doc, "styles")
	delete(settings, "clock")
	delete(settings["look"].(map[string]any), "wear")
	doc["version"] = 13
	return string(mustJSON(t, doc))
}

// The step to version 14 adds no style, no worn one and the phone's clock, and
// changes nothing else.
func TestConfigVersion13(t *testing.T) {
	old := full(t)
	old.Styles = model.List[model.DeckStyle]{}
	old.Settings.Look = model.LookSettings{Style: model.StyleContrast, Theme: model.ThemeMoss}
	content := fileOf13(t, old)
	for _, name := range []string{`"styles"`, `"wear"`, `"clock":`} {
		if strings.Contains(content, name) {
			t.Fatalf("the file of version 13 holds %s", name)
		}
	}

	data, err := migrate([]byte(content), 13)
	if err != nil {
		t.Fatal(err)
	}
	want := generic(t, []byte(content)).(map[string]any)
	got := generic(t, data).(map[string]any)
	if fmt.Sprint(got["version"]) != "14" {
		t.Fatalf("became version %v", got["version"])
	}
	want["styles"] = []any{}
	settings := want["settings"].(map[string]any)
	settings["clock"] = ""
	settings["look"].(map[string]any)["wear"] = ""
	delete(want, "version")
	delete(got, "version")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the step did more than add the three:\n%s", data)
	}

	dir := t.TempDir()
	write(t, dir, configName, content)
	s := open(t, dir)
	c, _ := s.Config()
	if s.Fresh() || !reflect.DeepEqual(c, old) || len(brokenFiles(t, dir, configName)) != 0 {
		t.Fatalf("version %d: something else changed, or the file was taken as broken", c.Version)
	}
	if read(t, dir, configName) != content {
		t.Fatal("Open rewrote config.json")
	}
	save(t, s, c)
	version, err := readVersion([]byte(read(t, dir, configName)))
	if err != nil || version != 14 || read(t, dir, configName+bakSuffix) != content {
		t.Fatalf("saved as %v, %v", version, err)
	}
}

// Styles, the worn one and the clock are checked for their words and bounds.
func TestValidateStyles(t *testing.T) {
	const unknown, gone = "Unknown value", "No longer exists"
	one := func(c *model.Config) *model.DeckStyle { return &c.Styles[0] }
	set := func(change func(*model.DeckStyle)) func(*model.Config) {
		return func(c *model.Config) { change(one(c)) }
	}
	cases := []struct {
		name    string
		change  func(*model.Config)
		path    string // "" for accepted
		message string
	}{
		{"as it is", func(*model.Config) {}, "", ""},
		{"worn", func(c *model.Config) { c.Settings.Look.Wear = "st_1" }, "", ""},
		{"from a look", set(func(s *model.DeckStyle) { s.From = "paper" }), "", ""},
		{"a plain mark with a line", set(func(s *model.DeckStyle) { s.Mark, s.Hold = model.MarkPlain, model.SignalLine }), "", ""},
		{"the ends of the bounds", set(func(s *model.DeckStyle) {
			s.Hue, s.Hue2, s.Tint, s.Corners, s.Gap = 359, 0, 100, 0, 10
		}), "", ""},
		{"a clock of 12", func(c *model.Config) { c.Settings.Clock = "12" }, "", ""},
		{"a clock of 24", func(c *model.Config) { c.Settings.Clock = "24" }, "", ""},
		{"twelve", func(c *model.Config) {
			for i := 2; i <= 12; i++ {
				c.Styles = append(c.Styles, oneStyle("st_"+strconv.Itoa(i), "Style"))
			}
		}, "", ""},
		{"thirteen", func(c *model.Config) {
			for i := 2; i <= 13; i++ {
				c.Styles = append(c.Styles, oneStyle("st_"+strconv.Itoa(i), "Style"))
			}
		}, "styles", "Too many"},
		{"an id without st_", set(func(s *model.DeckStyle) { s.ID = "k_1" }), "styles[0].id", "Not a valid ID"},
		{"an id with a capital", set(func(s *model.DeckStyle) { s.ID = "st_A" }), "styles[0].id", "Not a valid ID"},
		{"an id used twice", func(c *model.Config) { c.Styles = append(c.Styles, c.Styles[0]) }, "styles[1].id", "Used twice"},
		{"no name", set(func(s *model.DeckStyle) { s.Name = " " }), "styles[0].name", "Enter a name"},
		{"a long name", set(func(s *model.DeckStyle) { s.Name = strings.Repeat("é", 41) }), "styles[0].name", "Use at most 40 characters"},
		{"a hidden character", set(func(s *model.DeckStyle) { s.Name = "a\u200bb" }), "styles[0].name", "Holds hidden characters"},
		{"from no look", set(func(s *model.DeckStyle) { s.From = "made" }), "styles[0].from", unknown},
		{"hue", set(func(s *model.DeckStyle) { s.Hue = 360 }), "styles[0].hue", unknown},
		{"tint", set(func(s *model.DeckStyle) { s.Tint = -1 }), "styles[0].tint", unknown},
		{"contrast", set(func(s *model.DeckStyle) { s.Contrast = "" }), "styles[0].contrast", unknown},
		{"second hue", set(func(s *model.DeckStyle) { s.Hue2 = -1 }), "styles[0].hue2", unknown},
		{"surface", set(func(s *model.DeckStyle) { s.Surface = "wood" }), "styles[0].surface", unknown},
		{"corners", set(func(s *model.DeckStyle) { s.Corners = 19 }), "styles[0].corners", unknown},
		{"gap", set(func(s *model.DeckStyle) { s.Gap = 3 }), "styles[0].gap", unknown},
		{"weight", set(func(s *model.DeckStyle) { s.Weight = 400 }), "styles[0].weight", unknown},
		{"mark", set(func(s *model.DeckStyle) { s.Mark = "x" }), "styles[0].mark", unknown},
		{"hold", set(func(s *model.DeckStyle) { s.Hold = "top" }), "styles[0].hold", unknown},
		{"a ring without a plate", set(func(s *model.DeckStyle) { s.Mark = model.MarkPlain }), "styles[0].hold", unknown},
		{"wears what is not there", func(c *model.Config) { c.Settings.Look.Wear = "st_2" }, "settings.look.wear", gone},
		{"wears a look", func(c *model.Config) { c.Settings.Look.Wear = "tide" }, "settings.look.wear", gone},
		{"a clock of 13", func(c *model.Config) { c.Settings.Clock = "13" }, "settings.clock", unknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := full(t)
			c.Styles = model.List[model.DeckStyle]{oneStyle("st_1", "Night shift")}
			tc.change(&c)
			err := Validate(c)
			switch {
			case tc.path == "" && err != nil:
				t.Fatalf("got %v, want valid", err)
			case tc.path != "" && (err == nil || err.Path != tc.path || err.Message != tc.message):
				t.Fatalf("got %v, want %s: %s", err, tc.path, tc.message)
			}
		})
	}

	// A refused save leaves everything as it was.
	dir := t.TempDir()
	s := open(t, dir)
	save(t, s, defaults(t))
	before := read(t, dir, configName)
	c, rev := s.Config()
	c.Styles = model.List[model.DeckStyle]{oneStyle("st_1", "")}
	var invalid *ValidationError
	if _, err := s.SaveConfig(c, rev); !errors.As(err, &invalid) || invalid.Path != "styles[0].name" {
		t.Fatalf("SaveConfig: %v", err)
	}
	if read(t, dir, configName) != before {
		t.Error("the refused style changed the file")
	}
}
