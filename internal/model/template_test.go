package model

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

// The names are those of section 72.4.
func TestTemplateJSONNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  []string
	}{
		{"TemplateExport", TemplateExport{}, []string{"name", "note", "pages", "profile"}},
		{"TemplateFile", TemplateFile{}, []string{"leftOut", "notes", "text"}},
		{"TemplateNote", TemplateNote{}, []string{"id", "kind", "line", "name", "what"}},
		{"TemplateParts", TemplateParts{}, []string{
			"apps", "leftOut", "macros", "missing", "name", "note", "pages", "projects", "prompts",
		}},
		{"MissingKey", MissingKey{}, []string{"label", "page", "why"}},
		{"Hole", Hole{}, []string{"id", "name", "needed"}},
	} {
		data, err := json.Marshal(c.value)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := slices.Sorted(maps.Keys(fields)); !slices.Equal(got, c.want) {
			t.Errorf("%s: fields %v, want %v", c.name, got, c.want)
		}
	}
}

// off is left out when false, so that nothing changes for what is switched on,
// and is written and read when true.
func TestOffJSON(t *testing.T) {
	for _, c := range []struct {
		name    string
		on, off any
		read    func([]byte) (bool, error)
	}{
		{"Key", Key{}, Key{Off: true}, readOff(func(v Key) bool { return v.Off })},
		{"Macro", Macro{}, Macro{Off: true}, readOff(func(v Macro) bool { return v.Off })},
		{"Prompt", Prompt{}, Prompt{Off: true}, readOff(func(v Prompt) bool { return v.Off })},
		{"KeyView", KeyView{}, KeyView{Off: true}, readOff(func(v KeyView) bool { return v.Off })},
	} {
		for i, value := range []any{c.on, c.off} {
			want := i == 1
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if strings.Contains(string(data), `"off"`) != want || strings.Contains(string(data), `"off":true`) != want {
				t.Errorf("%s, off %v: written as %s", c.name, want, data)
			}
			if got, err := c.read(data); err != nil || got != want {
				t.Errorf("%s, off %v: read as %v, %v", c.name, want, got, err)
			}
		}
	}
}

// readOff reads a T as strictly as a stored file is read and returns its off.
func readOff[T any](off func(T) bool) func([]byte) (bool, error) {
	return func(data []byte) (bool, error) {
		var v T
		err := DecodeStrict(strings.NewReader(string(data)), &v)
		return off(v), err
	}
}
