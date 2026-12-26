package actions

import (
	"context"
	"errors"
	"testing"

	"deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/codex"
	"deck/internal/model"
	"deck/internal/platform"
)

const codexSession = "codex/22222222-2222-4222-8222-222222222222"

func TestCodexSessionOps(t *testing.T) {
	setUp := func(t *testing.T) (*rig, func(op string) error) {
		t.Helper()
		r := newRig(t)
		r.actions.d.Broker = agent.NewBroker(agent.Options{Adapters: []agent.Adapter{claude.Adapter{}, codex.Adapter{}}})
		r.table.Apply(agent.Event{
			Source: "codex", SessionID: codexSession, Name: "UserPromptSubmit", Cwd: r.project, Pid: 7,
		})
		return r, func(op string) error {
			_, err := r.actions.Session(context.Background(),
				model.SessionRequest{SessionID: codexSession, Op: op, Held: true, PromptID: "pr_test"}, model.FullControl())
			return err
		}
	}

	t.Run("stop", func(t *testing.T) {
		r, do := setUp(t)
		wantError(t, do("stop"), model.ErrUnsupported, "Stop it at the computer")
		if s := r.session(codexSession); s.Stopping || s.CanStop || r.actions.d.Broker.Stopping(codexSession) {
			t.Errorf("session %+v", s)
		}
		wantCalls(t, r.fake)
		if r.cliCalls() != "" || r.refreshed != 0 {
			t.Error("Claude was asked")
		}
	})
	t.Run("jump", func(t *testing.T) {
		r, do := setUp(t)
		r.fake.SetOwner(7, platform.App{ID: notesID}, false)
		if err := do("jump"); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, r.fake, call("OpenApp", notesID))
	})
	t.Run("jump without a window", func(t *testing.T) {
		r, do := setUp(t)
		cause := errors.New("boom")
		r.fake.Fail("OwnerApp", cause)
		err := do("jump")
		wantError(t, err, model.ErrFailed, "Open it at the computer")
		if !errors.Is(err, cause) {
			t.Errorf("cause is lost: %v", err)
		}
	})
	t.Run("prompt without a window", func(t *testing.T) {
		r, do := setUp(t)
		r.fake.Fail("OwnerApp", errors.New("boom"))
		wantError(t, do("prompt"), model.ErrFailed, "Copied, but the session didn't open")
	})
}
