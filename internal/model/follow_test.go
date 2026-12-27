package model

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

// The names the phone and the editor read, as section 65.3 gives them, and what
// is left out when there is nothing to say.
func TestFollowJSONNames(t *testing.T) {
	names := func(v any) []string {
		t.Helper()
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		return slices.Sorted(maps.Keys(fields))
	}
	for _, c := range []struct {
		name  string
		value any
		want  []string
	}{
		{"Reason", Reason{}, []string{"id", "text"}},
		{"Approvals, no reasons", Approvals{}, []string{"items", "rev"}},
		{"Approvals, an empty list", Approvals{Reasons: List[Reason]{}}, []string{"items", "rev"}},
		{"Approvals, a reason", Approvals{Reasons: List[Reason]{{}}}, []string{"items", "reasons", "rev"}},
		{"Decision, no reason", Decision{Message: "on the Mac"}, []string{"decision", "held"}},
		{"Decision, a reason", Decision{ReasonID: "r_1"}, []string{"decision", "held", "reasonId"}},
		{"ClaudeScope, hooks alone", ClaudeScope{}, []string{"scope"}},
		{"ClaudeScope, with waiting", ClaudeScope{Follow: true}, []string{"follow", "scope"}},
		{"ClaudeStatus", ClaudeStatus{}, []string{"follow", "foreign", "found", "hold", "installed", "policy", "version"}},
	} {
		if got := names(c.value); !slices.Equal(got, c.want) {
			t.Errorf("%s: fields %v, want %v", c.name, got, c.want)
		}
	}
	if slices.Contains(names(Session{}), "canFollow") {
		t.Error("a session that doesn't wait says canFollow")
	}
	if !slices.Contains(names(Session{CanFollow: true}), "canFollow") {
		t.Error("a session that waits doesn't say canFollow")
	}
}

// A phone names a reason. It never sends a text with a denial.
func TestApprovalRequestReason(t *testing.T) {
	var req ApprovalRequest
	in := `{"rid":"r1","id":"a1","decision":"deny","held":false,"reasonId":"r_1"}`
	if err := DecodeStrict(strings.NewReader(in), &req); err != nil {
		t.Fatal(err)
	}
	if req.ReasonID != "r_1" || req.Message != "" {
		t.Errorf("decoded %+v", req)
	}
	for _, field := range []string{`"message":"x"`, `"Message":"x"`, `"reason":"x"`} {
		in := `{"rid":"r1","id":"a1","decision":"deny",` + field + `}`
		if err := DecodeStrict(strings.NewReader(in), new(ApprovalRequest)); err == nil {
			t.Errorf("%s was taken", field)
		}
	}
}
