package store

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/platform"
)

func generic(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDefaultMatchesFixture(t *testing.T) {
	want, err := os.ReadFile("../model/testdata/config/default.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(defaults(t))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(generic(t, got), generic(t, want)) {
		t.Fatalf("DefaultConfig differs from config/default.json:\n%s", got)
	}
}

func apps(n int) []platform.App {
	out := make([]platform.App, n)
	for i := range out {
		out[i] = platform.App{ID: fmt.Sprintf("com.example.a%d", i), Name: fmt.Sprintf("App %d", i)}
	}
	return out
}

func TestDefaultLayout(t *testing.T) {
	long := []platform.App{{ID: "com.example.long", Name: strings.Repeat("é", 50)}, {Name: "No ID"}}
	for _, tc := range []struct {
		name      string
		pinned    []platform.App
		hasClaude bool
		appKeys   int
		pages     int
	}{
		{"17 Dock apps", apps(17), true, 17, 2},
		{"more than 20", apps(25), true, 20, 2},
		{"none, no Claude", nil, false, 0, 1},
		{"long name and no ID", long, false, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := DefaultConfig(tc.pinned, tc.hasClaude)
			if err := Validate(c); err != nil {
				t.Fatalf("invalid: %v", err)
			}
			pages := c.Profiles[0].Pages
			if len(pages) != tc.pages {
				t.Fatalf("%d pages", len(pages))
			}
			keys := pages[0].Keys
			if len(keys) != tc.appKeys+4 {
				t.Fatalf("%d keys", len(keys))
			}
			for i, k := range keys[:tc.appKeys] {
				if k.ID != fmt.Sprintf("k_app%d", i) || k.Slot != i || k.Action.Type != model.ActApp {
					t.Errorf("key %d: %+v", i, k)
				}
			}
			for i, id := range []string{"k_mic", "k_voldn", "k_volup", "k_lock"} {
				k := keys[tc.appKeys+i]
				if k.ID != id || k.Slot != 20+i || k.Hold {
					t.Errorf("system key %d: %+v", i, k)
				}
			}
		})
	}
}
