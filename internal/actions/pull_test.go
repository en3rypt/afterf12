package actions

import (
	"context"
	"errors"
	"strings"
	"testing"

	"deck/internal/model"
)

// "pr" opens the address that the caller's source of pull requests names for the
// session.
func TestPullRequestOp(t *testing.T) {
	const address = "https://github.example/acme/web/pull/123"
	request := model.SessionRequest{SessionID: interactive, Op: "pr"}
	of := func(address string) func(string) string {
		return func(session string) string {
			if session != interactive {
				return ""
			}
			return address
		}
	}
	setUp := func(t *testing.T) *rig {
		t.Helper()
		r := newRig(t)
		r.withSessions()
		return r
	}
	keys := model.List[string]{model.MayKeys}

	r := setUp(t)
	got, err := r.actions.SessionWith(context.Background(), request, keys, of(address))
	if err != nil || got != (model.ActionResponse{Status: "ok"}) {
		t.Fatalf("SessionWith = %+v, %v", got, err)
	}
	wantCalls(t, r.fake, call("OpenURL", address))

	r = setUp(t)
	_, err = r.actions.SessionWith(context.Background(), request,
		model.List[string]{model.MayMacros, model.MayApprove, model.MaySessions, model.MayRead}, of(address))
	wantError(t, err, model.ErrForbidden, "Not allowed on this phone")
	wantCalls(t, r.fake)

	// Without a source of pull requests there is none.
	_, err = r.actions.Session(context.Background(), request, keys)
	wantError(t, err, model.ErrNotFound, "No pull request")
	for _, not := range []string{"", "http://github.example/1", "file:///etc/hosts", "https://me@github.example/1", "https://"} {
		_, err = r.actions.SessionWith(context.Background(), request, keys, of(not))
		wantError(t, err, model.ErrNotFound, "No pull request")
	}
	wantCalls(t, r.fake)

	// What the system says about the address is not logged.
	cause := errors.New("cannot open " + address)
	r.fake.Fail("OpenURL", cause)
	_, err = r.actions.SessionWith(context.Background(), request, keys, of(address))
	wantError(t, err, model.ErrFailed, "Didn't work")
	if strings.Contains(err.Error(), "github") || !errors.Is(err, cause) {
		t.Errorf("err = %v", err)
	}
}
