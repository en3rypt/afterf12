package main

// The Codex side of the mock. It reads and writes no file of Codex's.

import (
	"net/http"
	"slices"
	"time"

	"deck/internal/model"
)

// The values of -codex. "waiting" is installed with no hook having called yet,
// "on" is installed and heard from.
var codexStates = []string{"missing", "blocked", "managed", "off", "waiting", "on"}

var codexEvents = []string{
	"PermissionRequest", "SessionStart", "UserPromptSubmit", "Stop", "PostToolUse", "Interrupt", "SessionEnd",
}

const (
	codexHooksPath = "~/.codex/hooks.json"
	sampleHooks    = `{
  "hooks": {
    "PermissionRequest": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl … /hook/v1/codex/PermissionRequest ; exit 0",
            "timeout": 60,
            "statusMessage": "Checking your phone"
          }
        ]
      }
    ]
  }
}
`
	codexSession = "codex/22222222-2222-4222-8222-222222222222"
	// The patch of the Codex test data, as the phone shows it.
	codexDiff = `@ docs/notes.md (new)
+# Notes
+The port can be set with PORT.
@ src/server.ts
@ moved to src/http/server.ts
 @@ import { router } from "./router";

-const port = 3000;
+const port = Number(process.env.PORT ?? 3000);
 createServer(router).listen(port);
 *** End of File
@ src/old.ts (deleted)`
)

// codexMock is what the mock knows of Codex.
type codexMock struct {
	installed bool
	seen      bool
	file      bool // there is a hooks file, so that an install makes a backup
	plans     map[string]bool
}

// resetCodex returns to the state of -codex. In "on" there is a session, and a
// patch that waits as long as any request; trigger 0 brings it back. The caller
// holds the lock.
func (m *mock) resetCodex() {
	installed := m.codexStart == "waiting" || m.codexStart == "on"
	m.codex = codexMock{installed: installed, seen: m.codexStart == "on", file: installed, plans: map[string]bool{}}
	if m.codexStart != "on" {
		return
	}
	now := m.now()
	s := model.Session{
		ID: codexSession, Source: model.SourceCodex, Slot: len(m.state.Sessions), Name: "web", Project: "Codex",
		Kind: "interactive", Status: model.StBusy, StartedAt: model.Ms(now.Add(-time.Minute)),
	}
	m.state.Sessions = append(slices.Clone(m.state.Sessions), s)
	a := model.Approval{
		ID: model.NewID("a"), SessionID: s.ID, Source: s.Source, Session: s.Name, Project: s.Project,
		Kind: model.KindTool, Tool: "apply_patch", Title: "Change 3 files", Body: codexDiff, BodyKind: "diff",
		Cwd: "/Users/me/Work/web", Tier: model.TierHold, Why: model.WhyCodex,
		// For each line of codexDiff that names a path.
		Files:     model.List[string]{model.FileNew, model.FileUpdated, model.FileMoved, model.FileDeleted},
		CreatedAt: model.Ms(now), ExpiresAt: model.Ms(now.Add(m.life())),
	}
	// Empty lists are sent as lists.
	m.approvals.Items = append(m.approvals.Items, clone(a))
	m.expireLater(a.ID, m.life())
}

func (m *mock) codexStatus(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	status := model.CodexStatus{
		Found:     m.codexStart != "missing",
		Installed: m.codex.installed,
		Seen:      m.codex.seen,
		Policy:    "ok",
	}
	if m.codexStart == "managed" || m.codexStart == "blocked" {
		status.Policy = m.codexStart
	}
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, status)
}

// codexPlan answers as claudePlan does. Its plans are kept apart, so that one
// agent's plan can't be used for the other.
func (m *mock) codexPlan(http.ResponseWriter, *http.Request) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := model.NewID("plan")
	m.codex.plans[id] = true
	return ok(model.ClaudePlan{ID: id, Path: codexHooksPath, Added: codexEvents, After: sampleHooks})
}

func (m *mock) codexInstall(_ *http.Request, req model.InstallRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.codex.plans[req.PlanID] {
		return fail(model.ErrConflict, "This is out of date. Show it again.")
	}
	var backup string // a file that did not exist has none
	if m.codex.file {
		backup = codexHooksPath + ".bak"
	}
	m.codex.installed, m.codex.file = true, true
	return ok(model.InstallResponse{Backup: backup})
}

func (m *mock) codexUninstall(http.ResponseWriter, *http.Request) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.codex.installed = false
	return ok(model.UninstallResponse{Removed: len(codexEvents)})
}
