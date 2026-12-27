package model

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

// The names the phone and the editor read, as section 55.3 gives them.
func TestUsageAndTalkJSONNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  []string
	}{
		{"TalkSettings", TalkSettings{}, []string{"keep"}},
		{"UsageSettings", UsageSettings{}, []string{"codex"}},
		{"UsageWindow", UsageWindow{}, []string{"agent", "at", "kind", "resetsAt", "used"}},
		{"TalkView", TalkView{}, []string{"entries", "kept", "since"}},
		{"TalkEntry, empty", TalkEntry{}, []string{"at", "kind", "n", "ok", "text"}},
		{"TalkEntry, all", TalkEntry{Word: "Ran", Cut: true}, []string{"at", "cut", "kind", "n", "ok", "text", "word"}},
		{"UsageStatus", UsageStatus{}, []string{"line", "policy", "windows", "wrap"}},
		{"UsagePlan", UsagePlan{}, []string{"after", "before", "id", "path"}},
		{"Action, no agent", Action{}, []string{"type"}},
		{"Action, usage", Action{Type: ActWidgetUsage, Agent: SourceCodex}, []string{"agent", "type"}},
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

// A state says nothing of usage while no limit is known.
func TestStateUsageLeftOut(t *testing.T) {
	for _, c := range []struct {
		usage List[UsageWindow]
		want  bool
	}{
		{nil, false},
		{List[UsageWindow]{}, false},
		{List[UsageWindow]{{Agent: SourceClaude, Kind: "5h"}}, true},
	} {
		data, err := json.Marshal(State{Usage: c.usage})
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if _, got := fields["usage"]; got != c.want {
			t.Errorf("%d windows: usage in the state %v, want %v", len(c.usage), got, c.want)
		}
	}
}
