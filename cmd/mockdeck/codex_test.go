package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// codexServer serves the editor's port in one of the -codex states.
func codexServer(t *testing.T, start string) (*mock, func(method, path, body string, into any) int) {
	t.Helper()
	m, _, admin := mayServers(t, model.FullControl())
	m.mu.Lock()
	m.codexStart = start
	m.reset()
	m.mu.Unlock()
	return m, func(method, path, body string, into any) int {
		t.Helper()
		return adminRequest(t, method, admin.URL+path, body, into)
	}
}

func TestCodexStates(t *testing.T) {
	for start, want := range map[string]model.CodexStatus{
		"missing": {Policy: "ok"},
		"blocked": {Found: true, Policy: "blocked"},
		"managed": {Found: true, Policy: "managed"},
		"off":     {Found: true, Policy: "ok"},
		"waiting": {Found: true, Installed: true, Policy: "ok"},
		"on":      {Found: true, Installed: true, Seen: true, Policy: "ok"},
	} {
		_, call := codexServer(t, start)
		var status model.CodexStatus
		if code := call("GET", "/admin/codex", "", &status); code != http.StatusOK || status != want {
			t.Errorf("-codex %s: %d %+v, want %+v", start, code, status, want)
		}
	}
}

func TestCodexInstall(t *testing.T) {
	_, call := codexServer(t, "off")
	plan := func() model.ClaudePlan {
		t.Helper()
		var p model.ClaudePlan
		if code := call("POST", "/admin/codex/plan", "", &p); code != http.StatusOK {
			t.Fatalf("plan: %d", code)
		}
		return p
	}
	install := func(id string) string {
		t.Helper()
		var got model.InstallResponse
		if code := call("POST", "/admin/codex/install", `{"planId":"`+id+`"}`, &got); code != http.StatusOK {
			t.Fatalf("install: %d", code)
		}
		return got.Backup
	}
	installed := func() bool {
		t.Helper()
		var status model.CodexStatus
		call("GET", "/admin/codex", "", &status)
		if status.Seen {
			t.Error("seen without a hook")
		}
		return status.Installed
	}

	p := plan()
	var hooks map[string]any
	if err := json.Unmarshal([]byte(p.After), &hooks); err != nil || len(hooks) != 1 || hooks["hooks"] == nil {
		t.Errorf("new text: %v %v", err, p.After)
	}
	if p.Path != codexHooksPath || len(p.Added) != 7 {
		t.Errorf("plan: %q %v", p.Path, p.Added)
	}

	// A plan made for the other agent is refused.
	var claude model.ClaudePlan
	call("POST", "/admin/claude/plan", `{"scope":"user"}`, &claude)
	for path, id := range map[string]string{"/admin/codex/install": claude.ID, "/admin/claude/install": p.ID} {
		var refused model.ErrorResponse
		code := call("POST", path, `{"planId":"`+id+`"}`, &refused)
		if code != http.StatusConflict || refused.Error != model.ErrConflict {
			t.Errorf("%s with the other plan: %d %+v", path, code, refused)
		}
	}
	if installed() {
		t.Error("installed by a refused plan")
	}

	// The first time there is no file, so there is no backup.
	if backup := install(p.ID); backup != "" || !installed() {
		t.Errorf("first install: backup %q", backup)
	}
	var removed model.UninstallResponse
	if code := call("POST", "/admin/codex/uninstall", "", &removed); code != http.StatusOK || removed.Removed != 7 || installed() {
		t.Errorf("uninstall: %d %+v", code, removed)
	}
	if backup := install(plan().ID); backup != codexHooksPath+".bak" {
		t.Errorf("second install: backup %q", backup)
	}
}

func TestCodexSessionAndPatch(t *testing.T) {
	for _, start := range codexStates {
		m, _ := codexServer(t, start)
		check := func(when string) {
			t.Helper()
			m.mu.Lock()
			state, approvals := m.snapshot()
			m.mu.Unlock()
			var codex []model.Session
			for _, s := range state.Sessions {
				switch s.Source {
				case model.SourceCodex:
					codex = append(codex, s)
				case model.SourceClaude:
				default:
					t.Errorf("-codex %s, %s: %s has source %q", start, when, s.ID, s.Source)
				}
			}
			var patches []model.Approval
			for _, a := range approvals.Items {
				if a.Source == model.SourceCodex {
					patches = append(patches, a)
				} else if a.Source != model.SourceClaude || !a.Stop {
					t.Errorf("-codex %s, %s: request of %q, stop %v", start, when, a.Source, a.Stop)
				}
			}
			if start != "on" {
				if len(codex) != 0 || len(patches) != 0 {
					t.Errorf("-codex %s, %s: %d sessions, %d requests", start, when, len(codex), len(patches))
				}
				return
			}
			if len(codex) != 1 || len(patches) != 1 {
				t.Fatalf("-codex on, %s: %d sessions, %d requests", when, len(codex), len(patches))
			}
			s, a := codex[0], patches[0]
			if !strings.HasPrefix(s.ID, "codex/") || s.Project != "Codex" || s.Status != model.StApproval || s.CanStop {
				t.Errorf("session: %+v", s)
			}
			if a.SessionID != s.ID || a.Stop || a.Tool != "apply_patch" || a.BodyKind != "diff" ||
				a.Tier != model.TierHold || a.Always == nil || len(a.Always) != 0 {
				t.Errorf("request: %+v", a)
			}
			// Titled by its files, as the program titles a patch, with a word for
			// each line that names a path.
			if a.Title != "Change 3 files" || a.Why != model.WhyCodex ||
				len(a.Files) != strings.Count("\n"+a.Body, "\n@ ") {
				t.Errorf("request: %q, why %q, files %v", a.Title, a.Why, a.Files)
			}
			if slices.ContainsFunc(state.Sessions, func(other model.Session) bool {
				return other.ID != s.ID && other.Slot == s.Slot
			}) {
				t.Errorf("slot %d is taken twice", s.Slot)
			}
		}
		check("start")
		m.trigger("1") // a request of Claude's beside it
		check("with Claude's")
		m.trigger("0")
		check("after a reset")
	}
}

func TestCodexAsk(t *testing.T) {
	_, call := codexServer(t, "on")
	var before, after model.ConfigEnvelope
	call("GET", "/admin/config", "", &before)
	if !before.Config.Settings.Codex.Ask {
		t.Error("ask is off at the start")
	}
	before.Config.Settings.Codex.Ask = false
	body, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	if code := call("PUT", "/admin/config", string(body), nil); code != http.StatusOK {
		t.Fatalf("save: %d", code)
	}
	call("GET", "/admin/config", "", &after)
	if after.Config.Settings.Codex.Ask {
		t.Error("ask was not saved")
	}
}

func TestUnknownCodexState(t *testing.T) {
	err := run(context.Background(), "127.0.0.1:0", "127.0.0.1:0", webDir, dataDir, "ok", "missing", "off", "full", "seen")
	if err == nil || !strings.Contains(err.Error(), "-codex must be") {
		t.Errorf("run = %v", err)
	}
}
