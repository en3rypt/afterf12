package store

import (
	"reflect"
	"slices"
	"testing"

	"deck/internal/model"
)

var defaultGit = model.GitSettings{Show: true, GitHub: false}

func TestDefaultGit(t *testing.T) {
	for _, hasAgent := range []bool{false, true} {
		c := DefaultConfig(nil, hasAgent)
		if c.Version != model.ConfigVersion || c.Settings.Git != defaultGit {
			t.Errorf("hasAgent %v: version %d, git %+v", hasAgent, c.Version, c.Settings.Git)
		}
	}
}

func TestSavedGitStays(t *testing.T) {
	for _, git := range []model.GitSettings{{}, {Show: true, GitHub: true}, {GitHub: true}} {
		dir := t.TempDir()
		c := defaults(t)
		c.Settings.Git = git
		save(t, open(t, dir), c)
		got, _ := open(t, dir).Config()
		if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("%+v read back as %+v", git, got.Settings.Git)
		}
	}
}

// read is stored like the other rights and comes after them.
func TestMayRead(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	d := device("d_1")
	d.May = model.List[string]{"read", "sessions", "keys"}
	if err := s.PutDevice(d); err != nil {
		t.Fatal(err)
	}
	if got, want := s.May("d_1"), []string{"keys", "sessions", "read"}; !slices.Equal(got, want) {
		t.Errorf("May = %v, want %v", got, want)
	}

	all := []string{"keys", "macros", "approve", "sessions", "read"}
	for _, c := range []struct {
		given model.List[string]
		want  []string
	}{
		{model.List[string]{"read", "approve", "sessions", "macros", "keys"}, all},
		{model.List[string]{"read"}, []string{"read"}},
		{model.FullControl(), all[:4]},
		{model.Rights(), append(slices.Clone(all), "type")},
	} {
		if found, err := s.SetDeviceMay("d_1", c.given); !found || err != nil {
			t.Fatalf("SetDeviceMay(%v): %v, %v", c.given, found, err)
		}
		want := map[string][]string{"d_1": c.want}
		wantMay(t, s, want)
		wantMay(t, open(t, dir), want)
	}
}
