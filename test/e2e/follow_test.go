//go:build e2e

package e2e

// The tests of follow-ups to an agent (section 65). No Claude Code runs:
// cmd/fakehook runs the installed hooks, a shell runs the waiting hook's command
// of the test's own settings file, and the real curl in it calls the program.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"deck/internal/model"
)

// setStored replaces one of the stored lists of the configuration through the
// editor's API.
func (d *deck) setStored(t *testing.T, name string, list any) {
	t.Helper()
	envelope := decode[struct {
		Rev    int            `json:"rev"`
		Config map[string]any `json:"config"`
	}](t, d.admin(t, "GET", "/admin/config", nil))
	envelope.Config[name] = list
	d.admin(t, "PUT", "/admin/config", map[string]any{"rev": envelope.Rev, "config": envelope.Config})
}

// wantFailure checks that an answer is the given failure with the given message.
func wantFailure(t *testing.T, what string, status int, data []byte, wantStatus int, code, message string) {
	t.Helper()
	want := apiError{Error: code, Message: message}
	if status != wantStatus || decode[apiError](t, data) != want {
		t.Fatalf("%s: answer %d %s, want %d %q %q", what, status, data, wantStatus, code, message)
	}
}

// reasonedApprovals is an approvals event with what only a phone that may answer
// gets.
type reasonedApprovals struct {
	Rev     int            `json:"rev"`
	Items   []approvalView `json:"items"`
	Reasons []model.Reason `json:"reasons"`
}

// TestReason: a stored reason reaches the agent as the text of the denial, only a
// phone that may answer is told the reasons, and what is refused leaves the
// request held.
func TestReason(t *testing.T) {
	logTime(t)
	d := startDeck(t)
	d.installHooks(t)

	approver := d.pair(t)
	viewer := pairOffered(t, d.offerMay(t, "keys", "macros", "sessions"))
	s, seen := approver.open(t), viewer.open(t)

	reasons := []model.Reason{
		{ID: "rs_explain", Text: "Explain first what this does and why."},
		{ID: "rs_fewer", Text: "Find a way that changes fewer files."},
		{ID: "rs_install", Text: "Don't install anything new."},
	}
	d.setStored(t, "reasons", reasons)
	await(t, s, "approvals", "the stored reasons", func(a reasonedApprovals) bool {
		return slices.Equal(a.Reasons, reasons)
	})

	h := d.hook(t, "PermissionRequest", "permission-bash")
	item := awaitItem(t, s)
	held := decode[reasonedApprovals](t, s.last["approvals"])
	if !slices.Equal(held.Reasons, reasons) {
		t.Fatalf("the reasons beside the request: %+v", held.Reasons)
	}
	// One stream that saw the reasons being saved, and one opened after it.
	await(t, seen, "approvals", "the request's list", func(a reasonedApprovals) bool { return a.Rev == held.Rev })
	later := viewer.open(t)
	await(t, later, "approvals", "the request's list", func(a reasonedApprovals) bool { return a.Rev == held.Rev })

	status, data := approver.decide(t, item.ID, "deny", false, map[string]any{"reasonId": "rs_gone"})
	wantFailure(t, "an unknown reason", status, data, http.StatusNotFound, "notfound", "This reason no longer exists")
	status, data = approver.decide(t, item.ID, "deny", false,
		map[string]any{"reasonId": reasons[1].ID, "interrupt": true})
	wantFailure(t, "a reason with interrupt", status, data, http.StatusBadRequest, "invalid", "This answer is not possible here")
	status, data = approver.decide(t, item.ID, "allow", false, map[string]any{"reasonId": reasons[1].ID})
	wantFailure(t, "a reason with allow", status, data, http.StatusBadRequest, "invalid", "This answer is not possible here")
	if !h.running() {
		t.Fatalf("a refused answer ended the hook: %q", h.out.String())
	}

	// The request is still there to be answered.
	approver.mustDecide(t, item.ID, "deny", false, map[string]any{"reasonId": reasons[1].ID})
	plain := golden(t, "deny")
	want := bytes.Replace(plain, []byte(`"Denied from phone"`), []byte(`"Denied by the user: `+reasons[1].Text+`"`), 1)
	if bytes.Equal(want, plain) {
		t.Fatalf("the reply of a denial has no text to replace: %s", plain)
	}
	wantOutput(t, h.finish(t, patience), want)
	awaitNoItem(t, s)

	answered := decode[reasonedApprovals](t, s.last["approvals"]).Rev
	for _, stream := range []*stream{seen, later} {
		await(t, stream, "approvals", "the list after the answer", func(a reasonedApprovals) bool { return a.Rev == answered })
		for _, ev := range stream.all {
			if ev.name == "approvals" && bytes.Contains(ev.data, []byte(`"reasons"`)) {
				t.Errorf("a phone without approve got reasons: %s", ev.data)
			}
			for _, r := range reasons {
				if bytes.Contains(ev.data, []byte(r.Text)) {
					t.Errorf("the %s event of a phone without approve holds %q", ev.name, r.Text)
				}
			}
		}
	}
}

// followedState is what only TestFollow looks at of the state.
type followedState struct {
	Sessions []struct {
		ID        string `json:"id"`
		Status    string `json:"status"`
		CanFollow bool   `json:"canFollow"`
	} `json:"sessions"`
}

// awaitFollow waits until the session has finished, and waits for a prompt or
// does not.
func awaitFollow(t *testing.T, s *stream, session, what string, can bool) {
	t.Helper()
	await(t, s, "state", what, func(st followedState) bool {
		for _, x := range st.Sessions {
			if x.ID == session {
				return x.Status == "done" && x.CanFollow == can
			}
		}
		return false
	})
}

// followStandIn writes a stand-in for Claude Code that is new enough for the
// waiting hook, and runs it once, because the first run of a new file can take
// several seconds on a guarded computer.
func followStandIn(t *testing.T) string {
	t.Helper()
	script := strings.Replace(claudeScript, "'0.0.0 (stand-in)'", "'2.1.333 (stand-in)'", 1)
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = childEnv(t.TempDir())
	started := time.Now()
	out, err := cmd.Output()
	if err != nil || string(out) != "2.1.333 (stand-in)\n" {
		t.Fatalf("the stand-in after %v: %q, %v", time.Since(started), out, err)
	}
	return path
}

// installFollow turns Claude on with the waiting hook through the editor's API
// and returns the command of that hook as it stands in the settings file.
func (d *deck) installFollow(t *testing.T) string {
	t.Helper()
	plan := decode[model.ClaudePlan](t, d.admin(t, "POST", "/admin/claude/plan",
		map[string]any{"scope": "user", "follow": true}))
	// Nothing is written unless the plan is for the test's own file.
	if plan.Path != d.settings {
		t.Fatalf("the plan is for %q, not for the test's file %q", plan.Path, d.settings)
	}
	d.admin(t, "POST", "/admin/claude/install", map[string]string{"planId": plan.ID})
	data, err := os.ReadFile(d.settings)
	if err != nil || string(data) != plan.After {
		t.Fatalf("the file is not what the plan showed (read error: %v)", err)
	}

	type handler struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
		Rewake  bool   `json:"asyncRewake"`
	}
	file := decode[struct {
		Hooks map[string][]struct {
			Hooks []handler `json:"hooks"`
		} `json:"hooks"`
	}](t, data)
	var waiting []handler
	for _, group := range file.Hooks["Stop"] {
		for _, h := range group.Hooks {
			if h.Rewake {
				waiting = append(waiting, h)
			}
		}
	}
	if len(waiting) != 1 || waiting[0].Type != "command" || waiting[0].Timeout != 28800 {
		t.Fatalf("the waiting hooks under Stop: %+v", waiting)
	}
	// It is run only if it calls the program under test and no other.
	command := waiting[0].Command
	address := "'http://127.0.0.1:" + strconv.Itoa(d.adminPort) + "/hook/v1/follow'"
	if strings.Count(command, "http://") != 1 || !strings.Contains(command, address) ||
		!strings.Contains(command, "-H @'"+d.data+"/hook.hdr'") {
		t.Fatalf("the command does not call the program under test: %q", command)
	}
	return command
}

// runWaiting starts the waiting hook's command by a shell, as Claude Code would,
// with the payload on its standard input and an empty home folder.
func runWaiting(t *testing.T, command string, payload []byte) hookRun {
	t.Helper()
	home := t.TempDir()
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Env = childEnv(home)
	cmd.Dir = home
	cmd.Stdin = bytes.NewReader(payload)
	// Its own group, so that all of it can be found and ended.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	h := hookRun{start(t, cmd)}
	t.Cleanup(func() {
		if h.running() {
			_ = syscall.Kill(-h.cmd.Process.Pid, syscall.SIGKILL)
			<-h.done
		}
	})
	return h
}

// result waits for the command to end and returns what it gives Claude Code.
func (h hookRun) result(t *testing.T) shown {
	t.Helper()
	if !h.wait(patience) {
		t.Fatalf("the waiting hook still runs after %v", time.Since(h.started))
	}
	var exit *exec.ExitError
	if h.err != nil && !errors.As(h.err, &exit) {
		t.Fatalf("the waiting hook after %v: %v", h.ended.Sub(h.started), h.err)
	}
	return shown{h.out.String(), h.errOut.String(), h.cmd.ProcessState.ExitCode()}
}

// TestFollow: the waiting hook that the editor wrote is run, a held send from the
// phone ends it with the stored prompt, and it is sent once. Quitting ends a
// waiting hook with nothing to say.
func TestFollow(t *testing.T) {
	logTime(t)
	d := startDeck(t, "-claude", followStandIn(t))
	command := d.installFollow(t)

	// The payload of a Stop, which the waiting hook gets as the other one does.
	payload, err := os.ReadFile(fixture("stop"))
	if err != nil {
		t.Fatal(err)
	}
	var stop struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(payload, &stop); err != nil || stop.SessionID == "" || strings.Contains(stop.SessionID, "/") {
		t.Fatalf("the session of the payload: %q, %v", stop.SessionID, err)
	}
	session := stop.SessionID
	// The stand-in lists the session too: one that no roster lists is dropped
	// after two reads, however soon those come.
	roster, err := json.Marshal([]map[string]any{{
		"pid": 4242, "id": "abcd1234", "cwd": "/Users/me/Work/web", "kind": "interactive",
		"startedAt": time.Now().UnixMilli(), "sessionId": session,
	}})
	if err != nil {
		t.Fatal(err)
	}
	d.setRoster(t, string(roster))

	const text = "Run `make check` and print $HOME, \"twice\" 'over' \\n %s é"
	d.setStored(t, "prompts", []model.Prompt{{ID: "pr_follow", Name: "Follow up", Text: text}})

	sender, second := d.pair(t), d.pair(t)
	without := pairOffered(t, d.offerMay(t, "keys", "macros", "approve"))
	s := sender.open(t)

	wantOutput(t, d.hook(t, "SessionStart", "session-start").finish(t, patience), nil)
	wantOutput(t, d.hook(t, "Stop", "stop").finish(t, patience), nil)
	awaitFollow(t, s, session, "the session has finished and nothing waits", false)

	h := runWaiting(t, command, payload)
	awaitFollow(t, s, session, "the session waits for a prompt", true)

	send := func(p *phone, held bool) (int, []byte) {
		t.Helper()
		return p.call(t, "POST", "/api/session", model.SessionRequest{
			RID: newRID(), SessionID: session, Op: "follow", PromptID: "pr_follow", Held: held,
		})
	}
	status, data := send(sender, false)
	wantFailure(t, "without held", status, data, http.StatusConflict, "hold", "Hold to send")
	status, data = send(without, true)
	wantFailure(t, "without sessions", status, data, http.StatusForbidden, "forbidden", msgNotMay)
	if !h.running() {
		t.Fatalf("a refused send ended the waiting hook: %q", h.errOut.String())
	}

	status, data = send(sender, true)
	if status != http.StatusOK || decode[actionResponse](t, data).Status != "ok" {
		t.Fatalf("send: %d %s", status, data)
	}
	want := shown{code: 2, errOut: "The user of this session sent a follow-up from their own phone. " +
		"It is a prompt that they wrote and stored on this computer:\n" +
		"\n" +
		text + "\n"}
	if got := h.result(t); got != want {
		t.Fatalf("the waiting hook: %+v, want %+v", got, want)
	}
	status, data = send(second, true)
	wantFailure(t, "a second send", status, data, http.StatusConflict, "conflict", "This session isn't waiting any more")
	awaitFollow(t, s, session, "nothing waits after the send", false)

	// The session waits again, and the program quits.
	h = runWaiting(t, command, payload)
	awaitFollow(t, s, session, "the session waits again", true)
	d.stop(t)
	if d.err != nil {
		t.Errorf("the program after SIGINT: %v", d.err)
	}
	if got := h.result(t); got != (shown{}) {
		t.Fatalf("the waiting hook after the program quit: %+v, want exit code 0 and nothing", got)
	}
}
