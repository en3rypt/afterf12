package model

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

func TestGitJSONNames(t *testing.T) {
	repo := []string{
		"ahead", "at", "behind", "branch", "changed", "commit", "conflicts", "stash", "untracked", "upstream",
	}
	pr := []string{"at", "failed", "number", "passed", "running", "state"}
	session := []string{
		"canStop", "id", "kind", "name", "project", "slot", "source", "startedAt", "status", "stopping",
	}
	with := func(names []string, more ...string) []string {
		return slices.Sorted(slices.Values(slices.Concat(names, more)))
	}
	for _, c := range []struct {
		name  string
		value any
		want  []string
	}{
		{"RepoView, empty", RepoView{}, repo},
		{"RepoView, full", RepoView{Op: "merge", Worktree: true, Failed: true, PR: &PRView{}},
			with(repo, "failed", "op", "pr", "worktree")},
		{"PRView, empty", PRView{}, pr},
		{"PRView, full", PRView{Review: "approved", Conflicts: true}, with(pr, "conflicts", "review")},
		{"TestView, empty", TestView{}, []string{"at", "name", "ok"}},
		{"TestView, full", TestView{Edited: true}, []string{"at", "edited", "name", "ok"}},
		{"Session, full", Session{Repo: &RepoView{}, Test: &TestView{}, Note: "Conflicts"},
			with(session, "note", "repo", "test")},
		{"RepoDetail", RepoDetail{}, []string{"checks", "title"}},
		{"CheckView", CheckView{}, []string{"name", "state"}},
		{"GitSettings", GitSettings{}, []string{"github", "show"}},
		{"GitStatus", GitStatus{}, []string{"at", "git", "github"}},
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
	data, err := json.Marshal(RepoDetail{})
	if err != nil || string(data) != `{"title":"","checks":[]}` {
		t.Errorf("an empty RepoDetail: %s, %v", data, err)
	}
}

func TestRights(t *testing.T) {
	want := []string{"keys", "macros", "approve", "sessions", "read", "type"}
	got := Rights()
	if !slices.Equal(got, want) {
		t.Errorf("Rights() = %v, want %v", got, want)
	}
	got[0] = "changed"
	if again := Rights(); !slices.Equal(again, want) {
		t.Errorf("Rights() after a change to an earlier result = %v", again)
	}
	if full := FullControl(); !slices.Equal(full, want[:4]) {
		t.Errorf("FullControl() = %v, want %v", full, want[:4])
	}
}

func TestRead(t *testing.T) {
	for _, may := range []List[string]{{MayRead}, {MayKeys, MayRead}, {MayRead, MaySessions}, Rights()} {
		if !ValidMay(may) {
			t.Errorf("ValidMay(%v) = false", may)
		}
		if !Allows(may, MayRead) {
			t.Errorf("Allows(%v, read) = false", may)
		}
	}
	for _, may := range []List[string]{nil, {}, {MayKeys}, FullControl(), {"Read"}} {
		if Allows(may, MayRead) {
			t.Errorf("Allows(%v, read) = true", may)
		}
	}
	// It allows nothing but itself.
	for _, need := range FullControl() {
		if Allows(List[string]{MayRead}, need) {
			t.Errorf("read allows %s", need)
		}
	}
	if ValidMay(List[string]{MayRead, MayRead}) {
		t.Error("read twice is accepted")
	}
}
