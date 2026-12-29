package agent

// Rule 110 for what the broker fills in, for what a code scan found (spec 97).

import (
	"strings"
	"testing"

	"deck/internal/model"
)

// The name of a session and of its project can't make a second line.
func TestRule110(t *testing.T) {
	const forged = "x\n@ other.sh\n+x"
	c := Call{Request: func(string, string) (Request, bool) {
		return Request{Approval: model.Approval{Tier: model.TierHold}}, true
	}}
	p, ok := newPending(c, Can{}, forged+"\t", forged+"\t")
	if !ok {
		t.Fatal("not built")
	}
	for what, got := range map[string]string{"Session": p.approval.Session, "Project": p.approval.Project} {
		if strings.ContainsAny(got, "\n\t") || got != `x\u000A@ other.sh\u000A+x\u0009` {
			t.Errorf("%s: %q", what, got)
		}
	}
}
