package httpd

// The status line: rule 73 of spec 55.9, and the address its input is sent to.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/claudecli"
	"deck/internal/model"
	"deck/internal/talk"
	"deck/internal/usage"
)

// The program's table and log are what the servers are given.
var (
	_ Usage = (*usage.Table)(nil)
	_ Talk  = (*talk.Log)(nil)
)

// fakeUsage stands in for the table of the limits.
type fakeUsage struct {
	mu      sync.Mutex
	inputs  []string
	windows []model.UsageWindow
	cleared []string // the agents Clear was called for
}

func (f *fakeUsage) Claude(body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, string(body))
}

func (f *fakeUsage) Windows() []model.UsageWindow {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.windows)
}

func (f *fakeUsage) Clear(agent string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleared = append(f.cleared, agent)
	f.windows = slices.DeleteFunc(f.windows, func(w model.UsageWindow) bool { return w.Agent == agent })
}

func (f *fakeUsage) read() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.inputs)
}

func (f *fakeUsage) clears() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.cleared)
}

func withUsage(u Usage) setup { return func(d *Deps) { d.Usage = u } }

const (
	ownLine       = `~/.claude/status.sh --wide "a b"`
	lineSettings  = "{\n\t\"model\": \"opus\",\n\t\"statusLine\": {\"type\":\"command\", \"command\":\"~/.claude/status.sh --wide \\\"a b\\\"\",\"padding\":0},\n\t\"hooks\": {}\n}\n"
	plainSettings = "{\n  \"model\": \"opus\"\n}\n"

	msgFileChanged = "The settings file changed. Show the plan again."
	msgUnusable    = "This status line has an unexpected form and is left alone"
)

// usageRig is a rig whose user settings are a file of the test's own.
type usageRig struct {
	*rig
	scopes []string // those SettingsPath was asked for
}

func newUsageRig(t *testing.T, options ...setup) *usageRig {
	t.Helper()
	u := &usageRig{}
	var path string
	u.rig = newRig(t, append(options, func(d *Deps) {
		d.SettingsPath = func(scope, dir string) (string, error) {
			u.scopes = append(u.scopes, scope+dir)
			return path, nil
		}
	})...)
	path = u.settings
	return u
}

func (u *usageRig) write(text string) {
	u.t.Helper()
	if err := os.WriteFile(u.settings, []byte(text), 0o600); err != nil {
		u.t.Fatal(err)
	}
}

func (u *usageRig) file() string {
	u.t.Helper()
	data, err := os.ReadFile(u.settings)
	if err != nil {
		u.t.Fatal(err)
	}
	return string(data)
}

// unchanged fails unless the settings are text and the folder holds so many
// files.
func (u *usageRig) unchanged(after, text string, files int) {
	u.t.Helper()
	if got := u.file(); got != text {
		u.t.Errorf("after %s the file is %q", after, got)
	}
	entries, err := os.ReadDir(filepath.Dir(u.settings))
	if err != nil || len(entries) != files {
		u.t.Errorf("after %s the folder holds %v, %v", after, entries, err)
	}
}

func (u *usageRig) plan() model.UsagePlan {
	u.t.Helper()
	w := u.editor("POST", "/admin/usage/plan", "")
	wantOK(u.t, w)
	return decode[model.UsagePlan](u.t, w)
}

func (u *usageRig) install(id string) *httptest.ResponseRecorder {
	return u.editor("POST", "/admin/usage/install", installBody(id))
}

func (u *usageRig) uninstall() *httptest.ResponseRecorder {
	return u.editor("POST", "/admin/usage/uninstall", "")
}

func (u *usageRig) status() model.UsageStatus {
	u.t.Helper()
	w := u.editor("GET", "/admin/usage", "")
	wantOK(u.t, w)
	return decode[model.UsageStatus](u.t, w)
}

// prefix is what our command puts in front of the user's, for the port of the
// editor's requests.
func (u *usageRig) prefix() string {
	return claudecli.StatusWrap(u.store.HookHeaderPath(), 47801).Prefix
}

func commandOf(t *testing.T, settings string) string {
	t.Helper()
	var file struct {
		StatusLine struct{ Type, Command string } `json:"statusLine"`
	}
	if err := json.Unmarshal([]byte(settings), &file); err != nil || file.StatusLine.Type != "command" {
		t.Fatalf("%q: %v", settings, err)
	}
	return file.StatusLine.Command
}

// Rule 73: the status line changes only after the change was shown, and only if
// the file is still the same.
func TestRule73(t *testing.T) {
	t.Run("shown, then written", func(t *testing.T) {
		u := newUsageRig(t)
		u.write(lineSettings)

		// Nothing is written without a plan.
		wantError(t, u.install("pl_none"), http.StatusConflict, "conflict", msgAgain)
		wantError(t, u.editor("POST", "/admin/usage/install", ""), http.StatusBadRequest, "invalid", "")
		u.unchanged("an install without a plan", lineSettings, 1)
		if got := u.status(); got.Wrap != "off" || !got.Line || got.Policy != "ok" || len(got.Windows) != 0 {
			t.Errorf("status = %+v", got)
		}

		plan := u.plan()
		if plan.Path != u.settings || plan.Before != ownLine || plan.After != u.prefix()+ownLine || plan.ID == "" {
			t.Errorf("plan = %+v", plan)
		}
		u.unchanged("the plan", lineSettings, 1)
		u.status()
		u.unchanged("the status", lineSettings, 1)

		w := u.install(plan.ID)
		wantOK(t, w)
		written := u.file()
		if got := commandOf(t, written); got != plan.After {
			t.Errorf("the command is %q, shown was %q", got, plan.After)
		}
		// All else stays.
		before, after, _ := strings.Cut(lineSettings, `~/.claude`)
		if !strings.HasPrefix(written, before) || !strings.HasSuffix(written, "~/.claude"+after) {
			t.Errorf("more than the command changed: %q", written)
		}
		backup := decode[model.InstallResponse](t, w).Backup
		if data, err := os.ReadFile(backup); err != nil || string(data) != lineSettings {
			t.Errorf("backup %q: %q, %v", backup, data, err)
		}
		if got := u.status(); got.Wrap != "on" || !got.Line {
			t.Errorf("status = %+v", got)
		}

		w = u.uninstall()
		wantOK(t, w)
		if got := decode[model.UninstallResponse](t, w); got.Removed != 1 {
			t.Errorf("removed %d", got.Removed)
		}
		if got := u.file(); got != lineSettings {
			t.Errorf("after turning off the file is %q", got)
		}
		w = u.uninstall()
		wantOK(t, w)
		if got := decode[model.UninstallResponse](t, w); got.Removed != 0 {
			t.Errorf("removed %d the second time", got.Removed)
		}
		// Only the user's own settings are ever asked for.
		for _, scope := range u.scopes {
			if scope != "user" {
				t.Errorf("asked for the settings of %q", scope)
			}
		}
	})

	t.Run("changed meanwhile", func(t *testing.T) {
		for name, change := range map[string]string{
			"another command": strings.Replace(lineSettings, "--wide", "--narrow", 1),
			"another member":  strings.Replace(lineSettings, "opus", "sonnet", 1),
			"one blank":       lineSettings + " ",
			"no status line":  plainSettings,
		} {
			t.Run(name, func(t *testing.T) {
				u := newUsageRig(t)
				u.write(lineSettings)
				plan := u.plan()
				u.write(change)
				wantError(t, u.install(plan.ID), http.StatusConflict, "conflict", msgFileChanged)
				u.unchanged("the install", change, 1)
			})
		}
		t.Run("removed", func(t *testing.T) {
			u := newUsageRig(t)
			u.write(lineSettings)
			plan := u.plan()
			if err := os.Remove(u.settings); err != nil {
				t.Fatal(err)
			}
			wantError(t, u.install(plan.ID), http.StatusConflict, "conflict", msgFileChanged)
			if _, err := os.Lstat(u.settings); !os.IsNotExist(err) {
				t.Errorf("the file was made: %v", err)
			}
		})
	})

	t.Run("a plan is for one thing", func(t *testing.T) {
		codexDir := t.TempDir()
		u := newUsageRig(t, func(d *Deps) { d.CodexDir = codexDir })
		u.write(lineSettings)
		usageID := u.plan().ID
		w := u.editor("POST", "/admin/claude/plan", `{"scope":"user"}`)
		wantOK(t, w)
		claudeID := decode[model.ClaudePlan](t, w).ID
		codexID := codexPlanOf(t, u.rig).ID
		for _, id := range []string{claudeID, codexID} {
			wantError(t, u.install(id), http.StatusConflict, "conflict", msgAgain)
		}
		for _, path := range []string{"/admin/claude/install", "/admin/codex/install"} {
			wantError(t, u.editor("POST", path, installBody(usageID)), http.StatusConflict, "conflict", msgAgain)
		}
		u.unchanged("the wrong plans", lineSettings, 1)
	})

	t.Run("no status line", func(t *testing.T) {
		u := newUsageRig(t)
		if got := u.status(); got.Wrap != "off" || got.Line {
			t.Errorf("without a file: %+v", got)
		}
		u.write(plainSettings)
		if got := u.status(); got.Wrap != "off" || got.Line {
			t.Errorf("without a status line: %+v", got)
		}
		plan := u.plan()
		if plan.Before != "" || plan.After != u.prefix()+": no status line before" {
			t.Errorf("plan = %+v", plan)
		}
		wantOK(t, u.install(plan.ID))
		if got := commandOf(t, u.file()); got != plan.After {
			t.Errorf("the command is %q", got)
		}
		wantOK(t, u.uninstall())
		if got := u.file(); got != plainSettings {
			t.Errorf("after turning off the file is %q", got)
		}
	})

	t.Run("left alone", func(t *testing.T) {
		u := newUsageRig(t)
		u.write(lineSettings)
		wantOK(t, u.install(u.plan().ID))
		// Someone cut into our part.
		edited := strings.Replace(u.file(), "--noproxy", "--proxy", 1)
		unusable := `{"statusLine":"echo"}`
		for _, c := range []struct{ state, text, message string }{
			{"edited", edited, claudecli.ErrEdited.Error()},
			{"unusable", unusable, msgUnusable},
		} {
			u.write(c.text)
			if got := u.status(); got.Wrap != c.state || !got.Line {
				t.Errorf("status = %+v, want %s", got, c.state)
			}
			wantError(t, u.editor("POST", "/admin/usage/plan", ""), http.StatusConflict, "conflict", c.message)
			wantError(t, u.uninstall(), http.StatusConflict, "conflict", c.message)
			u.unchanged(c.state, c.text, 2) // the file and the backup
		}
		u.write("{")
		wantError(t, u.editor("GET", "/admin/usage", ""), http.StatusConflict, "conflict",
			claudecli.ErrInvalidJSON.Error())
		u.unchanged("a file that isn't JSON", "{", 2)
	})

	// In developer mode there is no user's file, and nothing is read or written.
	t.Run("no file for the user scope", func(t *testing.T) {
		const message = "Not available in developer mode"
		r := newRig(t, func(d *Deps) {
			d.SettingsPath = func(string, string) (string, error) {
				return "", &apiError{model.ErrConflict, message}
			}
		})
		for _, c := range [][3]string{
			{"GET", "/admin/usage", ""},
			{"POST", "/admin/usage/plan", ""},
			{"POST", "/admin/usage/install", installBody("pl_x")},
			{"POST", "/admin/usage/uninstall", ""},
		} {
			wantError(t, r.editor(c[0], c[1], c[2]), http.StatusConflict, "conflict", message)
		}
	})
}

// The editor is told Claude's limits only, and they go when the status line was
// turned off (spec 64.2, ruling 9), not when that was refused.
func TestUsageStatus(t *testing.T) {
	claudes := model.UsageWindow{Agent: "claude", Kind: "5h", Used: 42, ResetsAt: 2, At: 1}
	codexes := model.UsageWindow{Agent: "codex", Kind: "week", Used: 63, ResetsAt: 2, At: 1}
	table := &fakeUsage{windows: []model.UsageWindow{claudes, codexes}}
	u := newUsageRig(t, withUsage(table))
	shown := func(when string, want ...model.UsageWindow) {
		t.Helper()
		if got := u.status(); !slices.Equal(got.Windows, want) {
			t.Errorf("%s: windows = %+v", when, got.Windows)
		}
	}
	u.write(lineSettings)
	shown("at the start", claudes)
	wantOK(t, u.install(u.plan().ID))
	wrapped := u.file()

	for _, refused := range []string{strings.Replace(wrapped, "--noproxy", "--proxy", 1), `{"statusLine":1}`, "{"} {
		u.write(refused)
		if w := u.uninstall(); w.Code != http.StatusConflict {
			t.Errorf("uninstall = %d %s", w.Code, w.Body)
		}
	}
	u.write(wrapped)
	shown("after what was refused", claudes)
	if got := table.clears(); len(got) != 0 {
		t.Errorf("refused, but cleared %q", got)
	}

	wantOK(t, u.uninstall())
	shown("after turning off")
	if got := table.clears(); !slices.Equal(got, []string{"claude"}) || !slices.Equal(table.Windows(), []model.UsageWindow{codexes}) {
		t.Errorf("cleared %q, left %+v", got, table.Windows())
	}
}

// The status line's input has an address of its own, with the hook token, and
// is not handled by the broker.
func TestUsageInput(t *testing.T) {
	table := &fakeUsage{}
	r := newRig(t, withUsage(table))
	send := func(h http.Handler, method, body, token string, change func(*http.Request)) *httptest.ResponseRecorder {
		req := adminRequest(method, "/hook/v1/usage", body)
		req.Header.Set("X-Deck-Hook", token)
		if change != nil {
			change(req)
		}
		return serve(h, req)
	}
	accepted := func(body string) {
		t.Helper()
		w := send(r.admin, "POST", body, r.store.HookToken(), nil)
		if w.Code != http.StatusOK || w.Body.Len() != 0 {
			t.Errorf("answer to %d bytes = %d %q, want 200 and nothing", len(body), w.Code, w.Body)
		}
	}

	for _, token := range []string{"", "wrong", r.store.ControlToken()} {
		wantError(t, send(r.admin, "POST", "{}", token, nil), http.StatusForbidden, "forbidden", "")
	}
	wantError(t, send(r.admin, "GET", "", r.store.HookToken(), nil), http.StatusNotFound, "notfound", "")
	fromPage := func(req *http.Request) { req.Header.Set("Origin", "http://"+adminHost) }
	wantError(t, send(r.admin, "POST", "{}", r.store.HookToken(), fromPage), http.StatusForbidden, "forbidden", "")
	phone := phoneRequest("POST", "/hook/v1/usage", "{}")
	phone.Header.Set("X-Deck-Hook", r.store.HookToken())
	wantError(t, serve(r.phone, phone), http.StatusNotFound, "notfound", "")
	if got := table.read(); len(got) != 0 {
		t.Fatalf("refused, but read %q", got)
	}

	largest := strings.Repeat("x", 1<<20)
	for _, body := range []string{`{"session_id":"a"}`, "not JSON", "", largest} {
		accepted(body)
	}
	if got := table.read(); !slices.Equal(got, []string{`{"session_id":"a"}`, "not JSON", "", largest}) {
		t.Errorf("read %d inputs", len(got))
	}
	accepted(largest + "x")
	if got := table.read(); len(got) != 4 {
		t.Error("a body over 1 MiB was read")
	}
	if log := r.log.String(); strings.Contains(log, "msg=hook") {
		t.Errorf("handled as a hook: %s", log)
	}

	// Without a table it is dropped.
	none := newRig(t)
	if w := send(none.admin, "POST", "{}", none.store.HookToken(), nil); w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Errorf("without a table: %d %q", w.Code, w.Body)
	}

	// What the program's table makes of it reaches the editor.
	u := newUsageRig(t, withUsage(usage.New(usage.Options{})))
	resets := time.Now().Add(time.Hour).Unix()
	input, err := json.Marshal(map[string]any{
		"session_id": "a",
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": 41.6, "resets_at": resets},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := adminRequest("POST", "/hook/v1/usage", string(input))
	req.Header.Set("X-Deck-Hook", u.store.HookToken())
	wantOK(t, serve(u.admin, req))
	got := u.status().Windows
	if len(got) != 1 || got[0].Agent != "claude" || got[0].Kind != "5h" || got[0].Used != 42 || got[0].ResetsAt != resets*1000 {
		t.Errorf("windows = %+v", got)
	}
}
