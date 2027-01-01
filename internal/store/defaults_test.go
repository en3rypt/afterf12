package store

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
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
	free := []int{2, 3, 4, 5, 8, 9, 10, 11, 12, 13}
	for _, tc := range []struct {
		name      string
		pinned    []platform.App
		hasClaude bool
		first     int // app keys on the first page
		second    int // and on "Apps 2"
		pages     int
	}{
		{"10 Dock apps", apps(10), true, 10, 0, 2},
		{"11 Dock apps", apps(11), true, 10, 1, 3},
		{"17 Dock apps", apps(17), false, 10, 7, 2},
		{"more than 20", apps(25), true, 10, 10, 3},
		{"none, no Claude", nil, false, 0, 0, 1},
		{"long name and no ID", long, false, 1, 0, 1},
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
			if len(keys) != tc.first+4 {
				t.Fatalf("%d keys", len(keys))
			}
			appKeys := slices.Clone(keys[:tc.first])
			if tc.second > 0 {
				p := pages[1]
				if p.ID != "apps_2" || p.Name != "Apps 2" || p.Kind != model.PageKeys || p.Moved != "" || len(p.Keys) != tc.second {
					t.Fatalf("second page: %+v", p)
				}
				appKeys = append(appKeys, p.Keys...)
			}
			for i, k := range appKeys {
				if k.ID != fmt.Sprintf("k_app%d", i) || k.Slot != free[i%10] || k.Action.Type != model.ActApp {
					t.Errorf("key %d: %+v", i, k)
				}
			}
			for i, id := range []string{"k_mic", "k_voldn", "k_volup", "k_lock"} {
				k := keys[tc.first+i]
				if k.ID != id || k.Slot != 14+i || k.Hold {
					t.Errorf("system key %d: %+v", i, k)
				}
			}
		})
	}
}
