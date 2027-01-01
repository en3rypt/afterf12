package agent

// Rule 169 for what the broker fills in: the names of the session and of its
// project.

import (
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

func TestRule169(t *testing.T) {
	long := strings.Repeat("x", MaxShown+1)
	zero := 0
	for _, tc := range []struct {
		name, session, project string
		cut, want              []string // cut by the adapter, and in all
	}{
		{"nothing", "name", "web", nil, nil},
		{"the name", long, "web", nil, []string{"session"}},
		{"the project", "name", long, nil, []string{"session"}},
		{"both, once", long, long, nil, []string{"session"}},
		{"after the body", long, "web", []string{"body"}, []string{"body", "session"}},
		{"before the agent", long, "web", []string{"title", "agent"}, []string{"title", "session", "agent"}},
		{"by the adapter alone", "name", "web", []string{"question"}, []string{"question"}},
	} {
		// What an adapter hands over for a request it did not cut, or did.
		of := model.Approval{Kind: model.KindTool, Tier: model.TierTap, Why: model.WhyHarmless, Cut: tc.cut}
		if tc.cut != nil {
			of.Truncated, of.Tier, of.Why = true, model.TierHold, ""
		}
		adapters := slices.Clone(tc.cut)
		c := Call{Request: func(string, string) (Request, bool) {
			return Request{
				Approval: of,
				Allow:    func() []byte { return nil },
				Always:   func(int) ([]byte, bool) { return nil, true },
				Answer:   func(map[string]string) ([]byte, bool) { return nil, true },
			}, true
		}}
		p, ok := newPending(c, Can{}, tc.session, tc.project)
		if !ok {
			t.Fatalf("%s: not built", tc.name)
		}
		a := p.approval
		if !slices.Equal(a.Cut, tc.want) || a.Truncated != (tc.want != nil) {
			t.Errorf("%s: cut=%v truncated=%v", tc.name, a.Cut, a.Truncated)
		}
		if a.Truncated && (a.Tier != model.TierHold || a.Why != "") || !a.Truncated && a.Why != model.WhyHarmless {
			t.Errorf("%s: tier %s, why %q", tc.name, a.Tier, a.Why)
		}
		if !slices.Equal(of.Cut, adapters) {
			t.Errorf("%s: the adapter's list became %v", tc.name, of.Cut)
		}
		if !a.Truncated {
			continue
		}
		for _, d := range []model.Decision{
			{Choice: "allow", Held: true}, {Choice: "always", Held: true, Suggestion: &zero}, {Choice: "answer", Held: true},
		} {
			for _, kind := range []string{model.KindTool, model.KindQuestion, model.KindPlan} {
				p.approval.Kind = kind
				if _, err := p.decide(d); err != ErrInvalid {
					t.Errorf("%s, %s of a %s: %v", tc.name, d.Choice, kind, err)
				}
			}
		}
	}
}
