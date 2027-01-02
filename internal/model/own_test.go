package model

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

func TestOwnJSONNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  []string
	}{
		{"OwnView, empty", OwnView{}, []string{
			"address", "ends", "fingerprint", "host", "network", "remove", "state", "tag",
		}},
		{"OwnView, full", OwnView{Setup: &OwnSetup{}, Message: "m"}, []string{
			"address", "ends", "fingerprint", "host", "message", "network", "remove", "setup", "state", "tag",
		}},
		{"OwnSetup", OwnSetup{}, []string{"endsAt", "file", "phone", "qr", "seen", "url"}},
		{"OwnRequest", OwnRequest{}, []string{"do"}},
		{"SetupInfo", SetupInfo{}, []string{"check", "file", "left", "tag"}},
		{"SystemInfo", SystemInfo{}, []string{"addresses", "login", "own", "private", "version"}},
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

func TestStateSetupJSONName(t *testing.T) {
	for _, c := range []struct {
		name  string
		value State
		want  any
	}{
		{"State, no setup", State{}, nil},
		{"State, setup", State{Setup: 47804}, float64(47804)},
	} {
		data, err := json.Marshal(c.value)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got, ok := fields["setup"]; ok != (c.want != nil) || got != c.want {
			t.Errorf("%s: setup %v (present %v), want %v", c.name, got, ok, c.want)
		}
	}
}
