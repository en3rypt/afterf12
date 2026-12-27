package model

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

func TestPushJSONNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  []string
	}{
		{"PushSettings", PushSettings{}, []string{"on"}},
		{"PushRequest", PushRequest{}, []string{"auth", "done", "endpoint", "p256dh", "rid"}},
		{"PushPhone", PushPhone{}, []string{"at", "device", "error", "name"}},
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

// A hello says nothing of notifications unless there is a key to sign up with.
func TestHelloPushLeftOut(t *testing.T) {
	for _, key := range []string{"", "a-public-key"} {
		data, err := json.Marshal(Hello{Push: key})
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if got, ok := fields["push"]; ok != (key != "") || ok && got != key {
			t.Errorf("key %q: push in the hello %v, %v", key, got, ok)
		}
	}
}

// That the Mac holds a registration is said only when it does.
func TestHelloPushedLeftOut(t *testing.T) {
	for _, pushed := range []bool{false, true} {
		data, err := json.Marshal(Hello{Push: "a-public-key", Pushed: pushed})
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if got, ok := fields["pushed"]; ok != pushed || ok && got != true {
			t.Errorf("pushed %v: in the hello %v, %v", pushed, got, ok)
		}
	}
}
