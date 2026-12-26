//go:build e2e

package e2e

// The tests of Claude's hooks and sessions. No Claude Code runs: cmd/fakehook
// runs the installed command text as Claude Code would, and a script stands in
// for the program that lists sessions. The settings file is in the test's own
// folder.

import (
	"bytes"
	"encoding/json"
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
)

// installHooks turns Claude on in the test's settings file through the editor's
// API, and returns how many events got a hook.
func (d *deck) installHooks(t *testing.T) []string {
	t.Helper()
	plan := decode[struct {
		ID    string   `json:"id"`
		Path  string   `json:"path"`
		Added []string `json:"added"`
		After string   `json:"after"`
	}](t, d.admin(t, "POST", "/admin/claude/plan", map[string]string{"scope": "user"}))
	// Nothing is written unless the plan is for the test's own file.
	if plan.Path != d.settings {
		t.Fatalf("the plan is for %q, not for the test's file %q", plan.Path, d.settings)
	}
	d.admin(t, "POST", "/admin/claude/install", map[string]string{"planId": plan.ID})
	if got, err := os.ReadFile(d.settings); err != nil || string(got) != plan.After {
		t.Fatalf("the file is not what the plan showed (read error: %v)", err)
	}
	return plan.Added
}

// hookRun is one hook command being run.
type hookRun struct{ *process }

func fixture(name string) string {
	return filepath.Join(repo, "internal", "model", "testdata", "hooks", name+".json")
}

// hook runs the installed command of an event through cmd/fakehook.
func (d *deck) hook(t *testing.T, event, payload string) hookRun {
	t.Helper()
	cmd := exec.Command(hookBin, "-settings", d.settings, "-event", event, "-payload", fixture(payload))
	cmd.Env = childEnv(d.home)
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

// finish waits for the hook to end, which must be with code 0, and returns what
// it printed.
func (h hookRun) finish(t *testing.T, limit time.Duration) []byte {
	t.Helper()
	if !h.wait(limit) {
		t.Fatalf("the hook still runs after %v", time.Since(h.started))
	}
	if h.err != nil {
		t.Fatalf("the hook after %v: %v\n%s", h.ended.Sub(h.started), h.err, h.errOut.String())
	}
	return []byte(h.out.String())
}

// killCurl ends the curl of the hook, as happens when the prompt is answered at
// the computer and Claude Code gives up the hook.
func (h hookRun) killCurl(t *testing.T) {
	t.Helper()
	group := strconv.Itoa(h.cmd.Process.Pid)
	var curl int
	eventually(t, "the hook's curl", func() bool {
		out, err := exec.Command("/bin/ps", "-axo", "pid=,pgid=,comm=").Output()
		if err != nil {
			t.Fatalf("ps: %v", err)
		}
		for line := range strings.Lines(string(out)) {
			f := strings.Fields(line)
			if len(f) >= 3 && f[1] == group && filepath.Base(f[2]) == "curl" {
				curl, _ = strconv.Atoi(f[0])
				return true
			}
		}
		return false
	})
	if err := syscall.Kill(curl, syscall.SIGKILL); err != nil {
		t.Fatalf("kill curl: %v", err)
	}
}

// awaitItem waits for exactly one pending approval.
func awaitItem(t *testing.T, s *stream) approvalView {
	t.Helper()
	return await(t, s, "approvals", "a pending approval", func(a approvalsEvent) bool { return len(a.Items) == 1 }).Items[0]
}

// awaitNoItem waits until nothing is pending.
func awaitNoItem(t *testing.T, s *stream) {
	t.Helper()
	await(t, s, "approvals", "no pending approval", func(a approvalsEvent) bool { return len(a.Items) == 0 })
}

// golden is the exact reply that a hook prints for a decision (section 3.9).
func golden(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, "internal", "claude", "testdata", "replies", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func wantOutput(t *testing.T, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Fatalf("the hook printed %q, want %q", got, want)
	}
}

// held starts a deck with a connected phone and a permission request that waits
// for it.
func held(t *testing.T) (*deck, *phone, *stream, hookRun, approvalView) {
	t.Helper()
	d := startDeck(t)
	d.installHooks(t)
	p := d.pair(t)
	s := p.open(t)
	h := d.hook(t, "PermissionRequest", "permission-bash")
	item := awaitItem(t, s)
	if item.Kind != "tool" || item.Tool != "Bash" || item.Body != "npm test" || item.Tier != "tap" {
		t.Fatalf("approval: %+v", item)
	}
	if !h.running() {
		t.Fatalf("the hook did not wait: %q", h.out.String())
	}
	return d, p, s, h, item
}

func TestApproveFromPhone(t *testing.T) {
	_, p, s, h, item := held(t)
	p.mustDecide(t, item.ID, "allow", false, nil)
	wantOutput(t, h.finish(t, patience), golden(t, "allow"))
	awaitNoItem(t, s)
}

func TestDeny(t *testing.T) {
	_, p, s, h, item := held(t)
	p.mustDecide(t, item.ID, "deny", false, nil)
	wantOutput(t, h.finish(t, patience), golden(t, "deny"))
	awaitNoItem(t, s)
}

// TestAnsweredAtComputer covers both orders of the two answers.
func TestAnsweredAtComputer(t *testing.T) {
	t.Run("computer first", func(t *testing.T) {
		_, p, s, h, item := held(t)
		started := time.Now()
		h.killCurl(t)
		// The bound is what is checked.
		for len(decode[approvalsEvent](t, s.last["approvals"]).Items) != 0 {
			if _, ok := s.next(noHold - time.Since(started)); !ok {
				t.Fatalf("the item is still there %v after curl was killed", time.Since(started))
			}
		}
		took(t, "the item vanishes after curl is killed", time.Since(started), noHold)
		wantOutput(t, h.finish(t, patience), nil)
		status, data := p.decide(t, item.ID, "allow", false, nil)
		wantError(t, status, data, http.StatusGone, "gone")
	})

	t.Run("phone first", func(t *testing.T) {
		d, p, s, h, item := held(t)
		p.mustDecide(t, item.ID, "allow", false, nil)
		wantOutput(t, h.finish(t, patience), golden(t, "allow"))
		awaitNoItem(t, s)
		// The computer comes second: the tool has run.
		wantOutput(t, d.hook(t, "PostToolUse", "post-tool-bash").finish(t, patience), nil)
		status, data := p.decide(t, item.ID, "deny", false, nil)
		wantError(t, status, data, http.StatusGone, "gone")
	})
}

func TestNoPhoneNoWait(t *testing.T) {
	d := startDeck(t)
	d.installHooks(t)
	d.pair(t) // paired, but with no stream open

	h := d.hook(t, "PermissionRequest", "permission-bash")
	// The bound is what is checked.
	out := h.finish(t, noHold)
	took(t, "a hook without a phone", h.ended.Sub(h.started), noHold)
	wantOutput(t, out, nil)
	// An agent that was not reached would give the same empty output.
	eventually(t, "the request in the log", func() bool {
		return strings.Contains(d.errOut.String(), "event=PermissionRequest")
	})
}

func TestAgentKilledMidHold(t *testing.T) {
	d, _, _, h, _ := held(t)
	started := time.Now()
	d.kill(t)
	// The bound is what is checked.
	out := h.finish(t, noHold)
	took(t, "the hook ends after the agent is killed", h.ended.Sub(started), noHold)
	wantOutput(t, out, nil)
}

// TestQuitWhileHeld: quitting does not wait for a held approval, and the hook is
// left with nothing to say.
func TestQuitWhileHeld(t *testing.T) {
	d, _, _, h, _ := held(t)
	started := time.Now()
	// stop sends SIGINT and checks and logs how long the program takes to exit.
	d.stop(t)
	if d.err != nil {
		t.Errorf("the program after SIGINT: %v", d.err)
	}
	// The bound is what is checked.
	out := h.finish(t, exitLimit)
	took(t, "the hook ends after SIGINT", h.ended.Sub(started), exitLimit)
	wantOutput(t, out, nil)
}

func TestAgentNotRunning(t *testing.T) {
	d := startDeck(t)
	d.installHooks(t)
	d.stop(t)

	h := d.hook(t, "PermissionRequest", "permission-bash")
	// The bound is what is checked.
	out := h.finish(t, noHold)
	took(t, "a hook without an agent", h.ended.Sub(h.started), noHold)
	wantOutput(t, out, nil)
}

// foreignSettings is a settings file with other people's hooks and settings in
// it, indented with four spaces and without a final newline.
const foreignSettings = `{
    "model": "opus",
    "permissions": {"allow": ["Read"]},
    "hooks": {
        "PermissionRequest": [
            {
                "matcher": "*",
                "hooks": [
                    {"type": "command", "command": "/opt/example/logi-hook ask", "timeout": 5}
                ]
            }
        ],
        "Stop": [
            {"hooks": [{"type": "command", "command": "/opt/example/notify done"}]}
        ]
    }
}`

// hookCommand is the command of section 3.9.
func (d *deck) hookCommand(event, curlMax string) string {
	return `/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m ` + curlMax +
		` -H 'Content-Type: application/json' -H @'` + filepath.Join(d.data, "hook.hdr") + `'` +
		` -H "X-Deck-Ppid: $PPID" -H "X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT" --data-binary @- ` +
		`'http://127.0.0.1:` + strconv.Itoa(d.adminPort) + `/hook/v1/` + event + `'; exit 0`
}

func TestInstallUninstallBytes(t *testing.T) {
	// The table of section 3.9.
	table := []struct {
		event, matcher, curlMax string
		timeout                 int
	}{
		{"PermissionRequest", "*", "590", 600},
		{"PreToolUse", "*", "3", 5},
		{"PostToolUse", "*", "3", 5},
		{"PostToolUseFailure", "*", "3", 5},
		{"UserPromptSubmit", "", "3", 5},
		{"Stop", "", "3", 5},
		{"StopFailure", "", "3", 5},
		{"Interrupt", "", "3", 5},
		{"SessionStart", "", "3", 5},
		{"Notification", "permission_prompt|elicitation_dialog", "3", 5},
		{"SessionEnd", "", "1", 2},
	}

	d := startDeck(t)
	if err := os.WriteFile(d.settings, []byte(foreignSettings), 0o600); err != nil {
		t.Fatal(err)
	}
	added := d.installHooks(t)
	var events []string
	for _, row := range table {
		events = append(events, row.event)
	}
	if !slices.Equal(added, events) {
		t.Errorf("added %v, want %v", added, events)
	}

	installed, err := os.ReadFile(d.settings)
	if err != nil {
		t.Fatal(err)
	}
	type handler struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	type group struct {
		Matcher *string   `json:"matcher"`
		Hooks   []handler `json:"hooks"`
	}
	file := decode[struct {
		Model string             `json:"model"`
		Hooks map[string][]group `json:"hooks"`
	}](t, installed)
	if file.Model != "opus" || len(file.Hooks) != len(table) {
		t.Fatalf("installed file: model %q, %d events", file.Model, len(file.Hooks))
	}
	for _, row := range table {
		groups := file.Hooks[row.event]
		if len(groups) == 0 {
			t.Fatalf("no hook for %s", row.event)
		}
		ours := groups[len(groups)-1] // added at the end
		if (row.matcher == "") != (ours.Matcher == nil) || ours.Matcher != nil && *ours.Matcher != row.matcher {
			t.Errorf("%s: matcher %v, want %q", row.event, ours.Matcher, row.matcher)
		}
		want := handler{"command", d.hookCommand(row.event, row.curlMax), row.timeout}
		if len(ours.Hooks) != 1 || ours.Hooks[0] != want {
			t.Errorf("%s: handler %+v, want %+v", row.event, ours.Hooks, want)
		}
	}
	for _, foreign := range []string{"/opt/example/logi-hook ask", "/opt/example/notify done"} {
		if !bytes.Contains(installed, []byte(foreign)) {
			t.Errorf("another tool's hook %q is gone", foreign)
		}
	}
	backups, err := filepath.Glob(d.settings + ".deck-backup-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups: %v, %v", backups, err)
	}
	if got, err := os.ReadFile(backups[0]); err != nil || string(got) != foreignSettings {
		t.Fatalf("the backup is not the file as it was (read error: %v)", err)
	}

	removed := decode[struct {
		Removed int `json:"removed"`
	}](t, d.admin(t, "POST", "/admin/claude/uninstall", map[string]string{"scope": "user"}))
	if removed.Removed != len(table) {
		t.Errorf("removed %d handlers, want %d", removed.Removed, len(table))
	}
	if got, err := os.ReadFile(d.settings); err != nil || string(got) != foreignSettings {
		t.Fatalf("after uninstalling (read error: %v):\n%s\nwant:\n%s", err, got, foreignSettings)
	}
}

func TestSessionsAppear(t *testing.T) {
	d := startDeck(t)
	p := d.pair(t)
	s := p.open(t)
	await(t, s, "state", "no session yet", func(st stateEvent) bool { return len(st.Sessions) == 0 })

	now := time.Now().UnixMilli()
	roster := func(first string) string {
		data, err := json.Marshal([]map[string]any{
			{
				"pid": 4242, "id": "abcd1234", "cwd": "/Users/me/Work/web", "kind": "interactive",
				"startedAt": now - 2000, "sessionId": "session-one", "name": "Fix tests", "status": first,
			},
			{
				"id": "efgh5678", "cwd": "/Users/me/Work/api", "kind": "background",
				"startedAt": now - 1000, "sessionId": "session-two", "state": "working",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	d.setRoster(t, roster("busy"))
	want := []sessionView{
		{ID: "session-one", Name: "Fix tests", Project: "web", Kind: "interactive", Status: "busy", CanStop: true},
		{ID: "session-two", Name: "api", Project: "api", Kind: "background", Status: "busy", CanStop: true},
	}
	await(t, s, "state", "both sessions", func(st stateEvent) bool { return slices.Equal(st.Sessions, want) })

	// A later read of the roster changes what is shown.
	d.setRoster(t, roster("waiting"))
	want[0].Status, want[0].CanStop = "waiting", false
	await(t, s, "state", "the first session waits", func(st stateEvent) bool { return slices.Equal(st.Sessions, want) })
}
