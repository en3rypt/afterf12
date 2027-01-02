//go:build e2e

package e2e

// The tests of Codex's hooks and sessions (section 43). No Codex runs:
// cmd/fakehook runs the installed command text through a login shell, as Codex
// does. The Codex folder is one of the test's own.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	// The only two replies Codex gets besides nothing (section 43.2).
	codexAllow = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	codexDeny  = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Denied from phone"}}}`

	// sharedSession is the session_id of Codex's payloads. TestCodexSessions
	// gives it to a Claude session too.
	sharedSession = "22222222-2222-4222-8222-222222222222"
	// codexSession is the ID under which the program knows the Codex session.
	codexSession = "codex/" + sharedSession
)

// The parts of the events that only these tests look at.
type (
	agentSession struct {
		ID        string `json:"id"`
		Source    string `json:"source"`
		Slot      int    `json:"slot"`
		Name      string `json:"name"`
		Project   string `json:"project"`
		Kind      string `json:"kind"`
		Status    string `json:"status"`
		StartedAt int64  `json:"startedAt"`
		Stopping  bool   `json:"stopping"`
		CanStop   bool   `json:"canStop"`
	}
	agentState struct {
		Sessions []agentSession `json:"sessions"`
	}
	agentApproval struct {
		ID        string `json:"id"`
		Source    string `json:"source"`
		SessionID string `json:"sessionId"`
		Session   string `json:"session"`
		Project   string `json:"project"`
		Kind      string `json:"kind"`
		Tool      string `json:"tool"`
		Title     string `json:"title"`
		Body      string `json:"body"`
		BodyKind  string `json:"bodyKind"`
		Reason    string `json:"reason"`
		Tier      string `json:"tier"`
		Stop      bool   `json:"stop"`
		Truncated bool   `json:"truncated"`
	}
	agentApprovals struct {
		Rev   int             `json:"rev"`
		Items []agentApproval `json:"items"`
	}
)

// startCodexDeck starts a deck with an empty Codex folder of its own and
// returns both.
func startCodexDeck(t *testing.T) (*deck, string) {
	t.Helper()
	dir := t.TempDir()
	return startDeck(t, "-codex-home", dir), dir
}

func codexHooks(dir string) string { return filepath.Join(dir, "hooks.json") }

type codexStatus struct {
	Found     bool `json:"found"`
	Installed bool `json:"installed"`
	Seen      bool `json:"seen"`
}

func (d *deck) codexStatus(t *testing.T) codexStatus {
	t.Helper()
	return decode[codexStatus](t, d.admin(t, "GET", "/admin/codex", nil))
}

// installCodex turns Codex on in the folder dir through the editor's API, checks
// that the file is byte for byte what the plan showed, and returns the events
// that got a hook.
func (d *deck) installCodex(t *testing.T, dir string) []string {
	t.Helper()
	plan := decode[struct {
		ID    string   `json:"id"`
		Path  string   `json:"path"`
		Added []string `json:"added"`
		After string   `json:"after"`
	}](t, d.admin(t, "POST", "/admin/codex/plan", nil))
	// Nothing is written unless the plan is for the test's own folder.
	if plan.Path != codexHooks(dir) {
		t.Fatalf("the plan is for %q, not for the test's file %q", plan.Path, codexHooks(dir))
	}
	d.admin(t, "POST", "/admin/codex/install", map[string]string{"planId": plan.ID})
	if got, err := os.ReadFile(plan.Path); err != nil || string(got) != plan.After {
		t.Fatalf("the file is not what the plan showed (read error: %v):\n%s\nwant:\n%s", err, got, plan.After)
	}
	return plan.Added
}

// setSetting changes one value of the settings through the editor's API and
// returns what it was.
func (d *deck) setSetting(t *testing.T, section, name string, value any) any {
	t.Helper()
	envelope := decode[struct {
		Rev    int            `json:"rev"`
		Config map[string]any `json:"config"`
	}](t, d.admin(t, "GET", "/admin/config", nil))
	settings := envelope.Config["settings"].(map[string]any)[section].(map[string]any)
	was := settings[name]
	settings[name] = value
	d.admin(t, "PUT", "/admin/config", map[string]any{"rev": envelope.Rev, "config": envelope.Config})
	return was
}

// runHook runs the installed command of an event in a hooks file through
// cmd/fakehook, with the payload in a file.
func (d *deck) runHook(t *testing.T, file, event, payload string, flags ...string) hookRun {
	t.Helper()
	args := append([]string{"-settings", file, "-event", event, "-payload", payload}, flags...)
	cmd := exec.Command(hookBin, args...)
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

// codexHook runs a Codex hook as Codex does, through a login shell.
func (d *deck) codexHook(t *testing.T, dir, event, payload string) hookRun {
	t.Helper()
	return d.runHook(t, codexHooks(dir), event, fixture("codex/"+payload), "-login")
}

// codexEvent runs a Codex hook that only reports, which prints nothing.
func (d *deck) codexEvent(t *testing.T, dir, event, payload string) {
	t.Helper()
	wantOutput(t, d.codexHook(t, dir, event, payload).finish(t, patience), nil)
}

// pendingItems returns the requests of the newest approvals event.
func pendingItems(t *testing.T, s *stream) []agentApproval {
	t.Helper()
	return decode[agentApprovals](t, s.last["approvals"]).Items
}

// awaitSessions waits for a state whose sessions are as wanted and returns them
// by ID.
func awaitSessions(t *testing.T, s *stream, what string, wanted func(map[string]agentSession) bool) map[string]agentSession {
	t.Helper()
	byID := func(st agentState) map[string]agentSession {
		m := map[string]agentSession{}
		for _, session := range st.Sessions {
			m[session.ID] = session
		}
		return m
	}
	return byID(await(t, s, "state", what, func(st agentState) bool { return wanted(byID(st)) }))
}

// hasStatus is for awaitSessions: the session is listed with that status.
func hasStatus(id, status string) func(map[string]agentSession) bool {
	return func(m map[string]agentSession) bool {
		session, ok := m[id]
		return ok && session.Status == status
	}
}

// TestCodexApprove: Codex is turned on in the editor, and a command and a patch
// are answered on the phone with Codex's exact replies.
func TestCodexApprove(t *testing.T) {
	d, dir := startCodexDeck(t)
	if got := d.codexStatus(t); got != (codexStatus{Found: true}) {
		t.Fatalf("status before: %+v", got)
	}
	added := d.installCodex(t, dir)
	want := []string{"PermissionRequest", "SessionStart", "UserPromptSubmit", "Stop", "PostToolUse", "Interrupt", "SessionEnd"}
	if !slices.Equal(added, want) {
		t.Fatalf("added %v, want %v", added, want)
	}
	// No other file is written; without an earlier file there is no backup.
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "hooks.json" {
		t.Fatalf("the Codex folder: %v, %v", entries, err)
	}
	if got := d.codexStatus(t); got != (codexStatus{Found: true, Installed: true}) {
		t.Fatalf("status after turning on: %+v", got)
	}

	p := d.pair(t)
	s := p.open(t)

	// request starts the hook of a request and returns it with what the phone
	// got.
	request := func(payload string) (hookRun, agentApproval) {
		t.Helper()
		h := d.codexHook(t, dir, "PermissionRequest", payload)
		awaitItem(t, s)
		item := pendingItems(t, s)[0]
		if !h.running() {
			t.Fatalf("the hook did not wait: %q", h.out.String())
		}
		return h, item
	}

	h, item := request("permission-bash")
	if want := (agentApproval{
		ID: item.ID, Source: "codex", SessionID: codexSession, Session: "web", Project: "Codex",
		Kind: "tool", Tool: "Bash", Title: "Run a command", Body: "npm test", BodyKind: "command",
		Reason: "Run test suite", Tier: "hold",
	}); item != want {
		t.Fatalf("approval: %+v\nwant %+v", item, want)
	}
	// Every Codex request needs a hold: a tap changes nothing.
	status, data := p.decide(t, item.ID, "allow", false, nil)
	wantError(t, status, data, http.StatusConflict, "hold")
	p.mustDecide(t, item.ID, "allow", true, nil)
	wantOutput(t, h.finish(t, patience), []byte(codexAllow))
	awaitNoItem(t, s)

	h, item = request("permission-patch")
	diff := strings.Join([]string{
		`@ docs/notes.md (new)`,
		`+# Notes`,
		`+The port can be set with PORT.`,
		`@ src/server.ts`,
		`@ moved to src/http/server.ts`,
		` @@ import { router } from "./router";`,
		` `,
		`-const port = 3000;`,
		`+const port = Number(process.env.PORT ?? 3000);`,
		` createServer(router).listen(port);`,
		` *** End of File`,
		`@ src/old.ts (deleted)`,
	}, "\n")
	if item.Source != "codex" || item.SessionID != codexSession || item.Tool != "apply_patch" ||
		item.Title != "Change 3 files" || item.BodyKind != "diff" || item.Tier != "hold" ||
		item.Stop || item.Truncated || strings.TrimSuffix(item.Body, "\n") != diff {
		t.Fatalf("approval: %+v\nwant the diff:\n%s", item, diff)
	}
	p.mustDecide(t, item.ID, "deny", false, nil)
	wantOutput(t, h.finish(t, patience), []byte(codexDeny))
	awaitNoItem(t, s)

	if got := d.codexStatus(t); got != (codexStatus{Found: true, Installed: true, Seen: true}) {
		t.Fatalf("status after the requests: %+v", got)
	}
}

// TestCodexGivenBack: a request that no phone may answer, or that is not to be
// asked, goes back to Codex at once; and one that Codex gives up leaves the
// phone.
func TestCodexGivenBack(t *testing.T) {
	d, dir := startCodexDeck(t)
	d.installCodex(t, dir)

	// atOnce runs a request that must get nothing without waiting. reached is
	// the number of requests that the program has got by then: a hook that
	// reaches nothing prints the same empty output.
	atOnce := func(what string, reached int) {
		t.Helper()
		h := d.codexHook(t, dir, "PermissionRequest", "permission-bash")
		// The bound is what is checked.
		out := h.finish(t, noHold)
		took(t, "a Codex hook "+what, h.ended.Sub(h.started), noHold)
		wantOutput(t, out, nil)
		eventually(t, "the request in the log", func() bool {
			return strings.Count(d.errOut.String(), "event=PermissionRequest session="+codexSession) == reached
		})
	}

	d.pair(t) // paired, but with no stream open
	atOnce("without a phone", 1)

	viewer := pairOffered(t, d.offerMay(t))
	seen := viewer.open(t)
	atOnce("with only a view-only phone", 2)
	// Codex now asks at the computer, and the tile says so.
	awaitSessions(t, seen, "the session waits at the computer", hasStatus(codexSession, "waiting"))
	await(t, seen, "approvals", "no request", func(a agentApprovals) bool { return len(a.Items) == 0 })

	full := d.pair(t)
	answering := full.open(t)
	d.codexEvent(t, dir, "UserPromptSubmit", "prompt-submit")
	awaitSessions(t, answering, "the session works", hasStatus(codexSession, "busy"))
	if was := d.setSetting(t, "codex", "ask", false); was != true {
		t.Fatalf("ask was %v, want true", was)
	}
	atOnce("with ask off", 3)
	// A second session shows that all the request changed has arrived: the
	// first one's state is as before it.
	other := withSession(t, fixture("codex/session-start"), "other")
	wantOutput(t, d.runHook(t, codexHooks(dir), "SessionStart", other, "-login").finish(t, patience), nil)
	after := awaitSessions(t, answering, "both sessions", func(m map[string]agentSession) bool { return len(m) == 2 })
	if got := after[codexSession].Status; got != "busy" {
		t.Fatalf("with ask off the session became %q, want %q", got, "busy")
	}
	if items := pendingItems(t, answering); len(items) != 0 {
		t.Fatalf("with ask off the phone got %+v", items)
	}

	// Asked again, the request is held, and Codex giving up its hook ends it.
	d.setSetting(t, "codex", "ask", true)
	h := d.codexHook(t, dir, "PermissionRequest", "permission-bash")
	item := awaitItem(t, answering)
	// The view-only phone sees nothing of it.
	rev := decode[approvalsEvent](t, answering.last["approvals"]).Rev
	theirs := await(t, seen, "approvals", "the list with the request's number",
		func(a agentApprovals) bool { return a.Rev == rev })
	if len(theirs.Items) != 0 {
		t.Fatalf("the view-only phone got %+v", theirs.Items)
	}
	if !h.running() {
		t.Fatalf("the hook did not wait: %q", h.out.String())
	}
	started := time.Now()
	// The whole group: the program that runs hooks, its shell and curl.
	if err := syscall.Kill(-h.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatalf("kill the hook: %v", err)
	}
	// The bound is what is checked: the request's own time would end it after
	// 45 s.
	for len(decode[approvalsEvent](t, answering.last["approvals"]).Items) != 0 {
		if _, ok := answering.next(noHold - time.Since(started)); !ok {
			t.Fatalf("the request is still there %v after the hook was killed", time.Since(started))
		}
	}
	took(t, "the request vanishes after the hook is killed", time.Since(started), noHold)
	if !h.wait(patience) {
		t.Fatalf("the hook survived SIGKILL")
	}
	wantOutput(t, []byte(h.out.String()), nil)
	status, data := full.decide(t, item.ID, "allow", true, nil)
	wantError(t, status, data, http.StatusGone, "gone")
}

// withSession writes a copy of a payload with another session_id and returns the
// copy's path.
func withSession(t *testing.T, path, id string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	payload := decode[map[string]any](t, data)
	if _, ok := payload["session_id"]; !ok {
		t.Fatalf("%s has no session_id", path)
	}
	payload["session_id"] = id
	out := filepath.Join(t.TempDir(), filepath.Base(path))
	if err := os.WriteFile(out, marshal(t, payload), 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestCodexSessions: a Codex session as the phone sees it, from start to end,
// beside a Claude session with the same session_id in the same folder. Neither
// agent's events touch the other's session or request.
func TestCodexSessions(t *testing.T) {
	d, dir := startCodexDeck(t)
	d.installHooks(t)
	d.installCodex(t, dir)
	// Claude's request stays open over many steps: not for 45 s only.
	d.setSetting(t, "claude", "hold", "race")
	roster, err := json.Marshal([]map[string]any{{
		"pid": 4242, "id": "abcd1234", "cwd": "/Users/me/Work/web", "kind": "interactive",
		"startedAt": time.Now().UnixMilli() - 1000, "sessionId": sharedSession,
	}})
	if err != nil {
		t.Fatal(err)
	}
	d.setRoster(t, string(roster))
	p := d.pair(t)
	s := p.open(t)

	claude := func(event, payload string) hookRun {
		t.Helper()
		return d.runHook(t, d.settings, event, withSession(t, fixture(payload), sharedSession))
	}
	claudeEvent := func(event, payload string) {
		t.Helper()
		wantOutput(t, claude(event, payload).finish(t, patience), nil)
	}
	codex := func(event, payload string) { t.Helper(); d.codexEvent(t, dir, event, payload) }
	// itemOf returns the pending request of a session, which must be there.
	itemOf := func(sessionID string, pending int) agentApproval {
		t.Helper()
		list := await(t, s, "approvals", "the pending requests", func(a agentApprovals) bool {
			return len(a.Items) == pending &&
				slices.ContainsFunc(a.Items, func(i agentApproval) bool { return i.SessionID == sessionID })
		})
		return list.Items[slices.IndexFunc(list.Items, func(i agentApproval) bool { return i.SessionID == sessionID })]
	}

	first := awaitSessions(t, s, "Claude's session", hasStatus(sharedSession, "idle"))
	if got := first[sharedSession]; len(first) != 1 || got.Source != "claude" || got.Name != "web" || got.Project != "web" {
		t.Fatalf("Claude's session: %+v", first)
	}

	// Codex's session starts. It has Claude's folder and session_id, and is one
	// of its own.
	codex("SessionStart", "session-start")
	both := awaitSessions(t, s, "Codex's session", hasStatus(codexSession, "idle"))
	got := both[codexSession]
	if want := (agentSession{
		ID: codexSession, Source: "codex", Slot: got.Slot, Name: "web", Project: "Codex",
		Kind: "interactive", Status: "idle", StartedAt: got.StartedAt,
	}); len(both) != 2 || got != want || got.Slot == both[sharedSession].Slot {
		t.Fatalf("sessions: %+v", both)
	}
	if both[sharedSession] != first[sharedSession] {
		t.Fatalf("Claude's session changed: %+v, was %+v", both[sharedSession], first[sharedSession])
	}

	// Claude asks, and its request stays open while Codex goes through a whole
	// session.
	claudeHook := claude("PermissionRequest", "permission-bash")
	claudeItem := itemOf(sharedSession, 1)
	if claudeItem.Source != "claude" {
		t.Fatalf("Claude's request: %+v", claudeItem)
	}
	claudes := awaitSessions(t, s, "Claude asks", hasStatus(sharedSession, "approval"))[sharedSession]

	// codexNow waits for Codex's session to have the status, with Claude's
	// session as it was.
	codexNow := func(status string) {
		t.Helper()
		m := awaitSessions(t, s, "Codex's session is "+status, hasStatus(codexSession, status))
		if len(m) != 2 || m[sharedSession] != claudes {
			t.Fatalf("with Codex %s: %+v, want Claude's %+v", status, m, claudes)
		}
	}

	codex("UserPromptSubmit", "prompt-submit")
	codexNow("busy")

	h := d.codexHook(t, dir, "PermissionRequest", "permission-bash")
	item := itemOf(codexSession, 2)
	codexNow("approval")
	p.mustDecide(t, item.ID, "allow", true, nil)
	wantOutput(t, h.finish(t, patience), []byte(codexAllow))
	codexNow("busy")

	codex("Stop", "stop")
	codexNow("done")

	// An interrupt leaves Codex idle and ends Codex's own request only.
	codex("UserPromptSubmit", "prompt-submit")
	codexNow("busy")
	h = d.codexHook(t, dir, "PermissionRequest", "permission-bash")
	itemOf(codexSession, 2)
	codex("Interrupt", "interrupt")
	wantOutput(t, h.finish(t, patience), nil)
	codexNow("idle")
	if left := itemOf(sharedSession, 1); left.ID != claudeItem.ID {
		t.Fatalf("Claude's request: %+v, want %+v", left, claudeItem)
	}

	codex("SessionEnd", "session-end")
	ended := awaitSessions(t, s, "Codex's session ends", func(m map[string]agentSession) bool { return len(m) == 1 })
	if ended[sharedSession] != claudes {
		t.Fatalf("after Codex's end: %+v, want %+v", ended, claudes)
	}

	// Claude's request has lived through all of it and can still be answered.
	p.mustDecide(t, claudeItem.ID, "allow", false, nil)
	wantOutput(t, claudeHook.finish(t, patience), golden(t, "allow"))
	awaitNoItem(t, s)

	// The other way round: Codex asks, and Claude goes through its events.
	codex("UserPromptSubmit", "prompt-submit")
	h = d.codexHook(t, dir, "PermissionRequest", "permission-bash")
	item = itemOf(codexSession, 1)
	codexs := awaitSessions(t, s, "Codex asks", hasStatus(codexSession, "approval"))[codexSession]
	// claudeNow waits for Claude's session to have the status, with Codex's as
	// it was.
	claudeNow := func(status string) {
		t.Helper()
		m := awaitSessions(t, s, "Claude's session is "+status, hasStatus(sharedSession, status))
		if len(m) != 2 || m[codexSession] != codexs {
			t.Fatalf("with Claude %s: %+v, want Codex's %+v", status, m, codexs)
		}
	}
	claudeEvent("UserPromptSubmit", "prompt-submit")
	claudeNow("busy")
	claudeEvent("Stop", "stop")
	claudeNow("done")
	d.setRoster(t, "[]") // or the roster would keep the ended session
	claudeEvent("SessionEnd", "session-end")
	alone := awaitSessions(t, s, "Claude's session ends", func(m map[string]agentSession) bool { return len(m) == 1 })
	if alone[codexSession] != codexs {
		t.Fatalf("after Claude's end: %+v, want %+v", alone, codexs)
	}
	if !h.running() {
		t.Fatalf("Codex's hook did not wait: %q", h.out.String())
	}
	p.mustDecide(t, item.ID, "deny", false, nil)
	wantOutput(t, h.finish(t, patience), []byte(codexDeny))
	awaitNoItem(t, s)

	codex("SessionEnd", "session-end")
	awaitSessions(t, s, "no session", func(m map[string]agentSession) bool { return len(m) == 0 })
}

// foreignCodexHooks is a hooks.json with other hooks in it, also on events that
// get one of ours, indented with four spaces, with characters that another
// encoder would write differently and without a final newline.
const foreignCodexHooks = `{
    "description": "My own hooks: <build> & test, caf\u00e9",
    "hooks": {
        "PermissionRequest": [
            {
                "matcher": "Bash",
                "hooks": [
                    {"type": "command", "command": "/opt/example/guard ask", "timeout": 5}
                ]
            }
        ],
        "PreToolUse": [
            {"hooks": [{"type": "command", "command": "/opt/example/audit", "async": true}]}
        ],
        "Stop": [
            {"hooks": [{"type": "command", "command": "/opt/example/notify done"}]}
        ]
    }
}`

func TestCodexUninstallBytes(t *testing.T) {
	d, dir := startCodexDeck(t)
	const config = "model = \"test-model\"\n"
	for path, content := range map[string]string{
		codexHooks(dir):                   foreignCodexHooks,
		filepath.Join(dir, "config.toml"): config,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	added := d.installCodex(t, dir)

	installed, err := os.ReadFile(codexHooks(dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, foreign := range []string{"/opt/example/guard ask", "/opt/example/audit", "/opt/example/notify done"} {
		if !bytes.Contains(installed, []byte(foreign)) {
			t.Errorf("another tool's hook %q is gone", foreign)
		}
	}
	backups, err := filepath.Glob(codexHooks(dir) + ".deck-backup-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups: %v, %v", backups, err)
	}
	if got, err := os.ReadFile(backups[0]); err != nil || string(got) != foreignCodexHooks {
		t.Fatalf("the backup is not the file as it was (read error: %v)", err)
	}
	if !d.codexStatus(t).Installed {
		t.Error("not installed after turning on")
	}

	removed := decode[struct {
		Removed int `json:"removed"`
	}](t, d.admin(t, "POST", "/admin/codex/uninstall", nil))
	if removed.Removed != len(added) || len(added) != 7 {
		t.Errorf("removed %d handlers, added %d, want 7", removed.Removed, len(added))
	}
	if got, err := os.ReadFile(codexHooks(dir)); err != nil || string(got) != foreignCodexHooks {
		t.Fatalf("after uninstalling (read error: %v):\n%s\nwant:\n%s", err, got, foreignCodexHooks)
	}
	if d.codexStatus(t).Installed {
		t.Error("still installed after turning off")
	}
	// No other file of Codex's is written.
	if got, err := os.ReadFile(filepath.Join(dir, "config.toml")); err != nil || string(got) != config {
		t.Errorf("config.toml: %q, %v", got, err)
	}
}
