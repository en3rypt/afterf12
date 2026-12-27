package model

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

// The names are those of section 75.3.
func TestInputJSONNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  []string
	}{
		{"InputSettings", InputSettings{}, []string{"on"}},
		{"InputStatus", InputStatus{}, []string{"allowed", "app", "asked", "on", "pane", "stable"}},
		{"a shortcut", Action{Type: ActInputKeys, Keys: "cmd+p", App: AnyApp}, []string{"app", "keys", "type"}},
		{"a text", Action{Type: ActInputText, Text: "x", Enter: true, App: "a"}, []string{"app", "enter", "text", "type"}},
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

func TestHasHidden(t *testing.T) {
	for text, want := range map[string]bool{
		"":                             false,
		"two\nlines\tand é":            false,
		"a \U0001F469\u200D\U0001F4BB": false, // a joiner between two emoji
		"\u2764\uFE0F":                 false,
		"1\uFE0F\u20E3":                false,
		"a\rb":                         true,
		"\x00":                         true,
		"\x1b[8m":                      true,
		"a\u200Bb":                     true,
		"a\u200Db":                     true,
		"a\u202Eb":                     true,
		"a\u2028b":                     true,
		"a\uFE0F":                      true,
	} {
		if got := HasHidden(text); got != want {
			t.Errorf("HasHidden(%q) = %v, want %v", text, got, want)
		}
	}
}
