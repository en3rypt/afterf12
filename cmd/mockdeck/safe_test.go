package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// safeRig is a mock with the flags of safe.go, and its editor's server.
type safeRig struct {
	t   *testing.T
	m   *mock
	url string
}

// newSafeRig sets the flags, in the order of withSafe; "" is the default.
func newSafeRig(t *testing.T, history, backup, save, refuse, signin string, newer bool) *safeRig {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	def := func(v, or string) string {
		if v == "" {
			return or
		}
		return v
	}
	option := withSafe(def(history, "full"), def(backup, "own"), def(save, "ok"), refuse, def(signin, "ok"), newer)
	if err := option(m); err != nil {
		t.Fatal(err)
	}
	m.safeStart.slow = 100 * time.Millisecond
	m.reset()
	s := httptest.NewServer(m.adminHandler())
	t.Cleanup(s.Close)
	return &safeRig{t, m, s.URL}
}

func (r *safeRig) call(method, path string, body any) (int, []byte) {
	r.t.Helper()
	var text []byte
	if body != nil {
		var err error
		if text, err = json.Marshal(body); err != nil {
			r.t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(context.Background(), method, r.url+path, strings.NewReader(string(text)))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer mock")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return resp.StatusCode, data
}

// into makes the request and reads its answer, which has the status 200.
func into[T any](r *safeRig, method, path string, body any) T {
	r.t.Helper()
	status, data := r.call(method, path, body)
	var v T
	if status != http.StatusOK || json.Unmarshal(data, &v) != nil {
		r.t.Fatalf("%s %s: %d %s", method, path, status, data)
	}
	return v
}

func (r *safeRig) refusal(method, path string, body any, status int, message string) model.ErrorResponse {
	r.t.Helper()
	got, data := r.call(method, path, body)
	var v model.ErrorResponse
	if err := json.Unmarshal(data, &v); err != nil || got != status || v.Message != message {
		r.t.Errorf("%s %s: %d %s, want %d %q", method, path, got, data, status, message)
	}
	return v
}

func (r *safeRig) config() model.ConfigEnvelope {
	return into[model.ConfigEnvelope](r, "GET", "/admin/config", nil)
}

func TestSafeFlags(t *testing.T) {
	for name, option := range map[string]func(*mock) error{
		"-history": withSafe("some", "own", "ok", "", "ok", false),
		"-backup":  withSafe("full", "some", "ok", "", "ok", false),
		"-save":    withSafe("full", "own", "some", "", "ok", false),
		"-signin":  withSafe("full", "own", "ok", "", "some", false),
	} {
		if err := option(&mock{}); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSafeHistory(t *testing.T) {
	r := newSafeRig(t, "", "", "", "", "", false)
	view := into[model.HistoryView](r, "GET", "/admin/history", nil)
	var ids []string
	for _, e := range view.Entries {
		ids = append(ids, e.ID)
	}
	if !slices.Equal(ids, []string{"h_mock1", "h_mock2", "h_mock3", "h_mock4"}) || view.Previous == nil {
		t.Fatalf("history %v, previous %v", ids, view.Previous)
	}
	if page := into[model.Page](r, "GET", "/admin/history/page?id=h_mock4&page=pg_music", nil); page.Name != "Music" || len(page.Keys) != 2 {
		t.Errorf("the removed page: %+v", page)
	}
	r.refusal("GET", "/admin/history/page?id=h_mock4&page=none", nil, 404, "This is no longer kept")

	before := r.config()
	r.refusal("POST", "/admin/history/back", model.RevRequest{Rev: before.Rev + 1}, 409, "Changed in another window")
	back := into[model.RevResponse](r, "POST", "/admin/history/back", model.RevRequest{Rev: before.Rev})
	after := r.config()
	hold := func(c model.ConfigEnvelope) bool { return c.Config.Profiles[0].Pages[0].Keys[0].Hold }
	if back.Rev != before.Rev+1 || hold(after) == hold(before) {
		t.Errorf("going back: rev %d, hold %v", back.Rev, hold(after))
	}
	// Going back is a change of its own, so going back again undoes it, as in the
	// program.
	view = into[model.HistoryView](r, "GET", "/admin/history", nil)
	if view.Previous == nil || !slices.Equal(view.Previous.What, model.List[string]{"Went back one change"}) {
		t.Fatalf("after going back: previous %+v", view.Previous)
	}
	back = into[model.RevResponse](r, "POST", "/admin/history/back", model.RevRequest{Rev: back.Rev})
	if again := r.config(); hold(again) != hold(before) {
		t.Errorf("going back twice: hold %v", hold(again))
	}
	into[model.ActionResponse](r, "DELETE", "/admin/history", nil)
	if view := into[model.HistoryView](r, "GET", "/admin/history", nil); len(view.Entries) != 0 || view.Previous != nil {
		t.Errorf("deleted: %+v", view)
	}
	r.refusal("POST", "/admin/history/back", model.RevRequest{Rev: back.Rev}, 409, "There is nothing to go back to")

	// From none, a save makes an entry.
	r = newSafeRig(t, "none", "", "", "", "", false)
	if view := into[model.HistoryView](r, "GET", "/admin/history", nil); len(view.Entries) != 0 {
		t.Fatalf("none: %+v", view)
	}
	config := r.config()
	config.Config.Profiles[0].Name = "Desk"
	into[model.RevResponse](r, "PUT", "/admin/config", config)
	if view := into[model.HistoryView](r, "GET", "/admin/history", nil); len(view.Entries) != 1 || view.Previous == nil {
		t.Errorf("after a save: %+v", view)
	}
}

func TestSafeBackup(t *testing.T) {
	r := newSafeRig(t, "", "", "", "", "", false)
	file := into[model.BackupDownload](r, "GET", "/admin/backup", nil)
	if !strings.HasPrefix(file.Name, "afterf12-backup-") || !strings.Contains(file.Text, `"afterf12-backup"`) {
		t.Errorf("download %q", file.Name)
	}
	text := model.BackupRequest{Text: file.Text}
	view := into[model.BackupView](r, "POST", "/admin/backup/read", text)
	if !view.Own || view.Off != 0 || !slices.Equal(view.Changes, model.List[string]{"2 keys", "1 macro"}) {
		t.Errorf("own: %+v", view)
	}
	rev := r.config().Rev
	restore := model.RestoreRequest{Text: file.Text, Rev: rev}
	if got := into[model.RevResponse](r, "POST", "/admin/backup/restore", restore); got.Rev != rev+1 {
		t.Errorf("restore: rev %d", got.Rev)
	}
	r.refusal("POST", "/admin/backup/restore", restore, 409, "Changed in another window")

	r = newSafeRig(t, "", "other", "", "", "", false)
	if view := into[model.BackupView](r, "POST", "/admin/backup/read", text); view.Own || view.Off == 0 {
		t.Errorf("other: %+v", view)
	}
	for state, message := range map[string]string{
		"newer": "It was saved by a newer version (1.2). This one is 0.1.0.", "damaged": "This backup is damaged.",
	} {
		r = newSafeRig(t, "", state, "", "", "", false)
		r.refusal("POST", "/admin/backup/read", text, 400, message)
		r.refusal("POST", "/admin/backup/restore", model.RestoreRequest{Text: file.Text, Rev: r.config().Rev}, 400, message)
	}
}

func TestSafeSaves(t *testing.T) {
	for state, message := range map[string]string{"full": "The disk is full", "denied": "The settings file can't be written"} {
		r := newSafeRig(t, "", "", state, "", "", false)
		config := r.config()
		r.refusal("PUT", "/admin/config", config, 500, message)
		r.refusal("POST", "/admin/reset", model.RevRequest{Rev: config.Rev}, 500, message)
		if r.config().Rev != config.Rev {
			t.Errorf("%s: something was saved", state)
		}
	}

	r := newSafeRig(t, "", "", "", "", "", false)
	config := r.config()
	r.m.trigger("disk-full")
	r.refusal("PUT", "/admin/config", config, 500, "The disk is full")
	r.m.trigger("disk-free")
	into[model.RevResponse](r, "PUT", "/admin/config", config)

	// Another window: the revision is another one, and the first page too.
	config = r.config()
	r.m.trigger("other-window")
	r.refusal("PUT", "/admin/config", config, 409, "Changed in another window")
	if now := r.config(); now.Rev != config.Rev+1 || now.Config.Profiles[0].Pages[0].Name != "Elsewhere" {
		t.Errorf("another window: rev %d", now.Rev)
	}

	r = newSafeRig(t, "", "", "slow", "", "", false)
	config = r.config()
	start := time.Now()
	into[model.RevResponse](r, "PUT", "/admin/config", config)
	if took := time.Since(start); took < r.m.safeStart.slow {
		t.Errorf("slow: %v", took)
	}
}

func TestSafeRefuse(t *testing.T) {
	const path = "profiles[0].pages[0].keys[1].label"
	r := newSafeRig(t, "", "", "", path, "", false)
	config := r.config()
	config.Config.Profiles[0].Pages[0].Keys[0].Label = "Fine"
	was := config.Config.Profiles[0].Pages[0].Keys[1].Label
	config.Config.Profiles[0].Pages[0].Keys[1].Label = "Not fine"
	for range 2 {
		if got := r.refusal("PUT", "/admin/config", config, 422, "The mock refuses this"); got.Path != path {
			t.Errorf("path %q", got.Path)
		}
	}
	config.Config.Profiles[0].Pages[0].Keys[1].Label = was
	into[model.RevResponse](r, "PUT", "/admin/config", config)
}

func TestSafeSignIn(t *testing.T) {
	for state, again := range map[string]string{"restarted": nextStart, "old": mockStart} {
		r := newSafeRig(t, "", "", "", "", state, false)
		login := into[model.LoginResponse](r, "POST", "/admin/login", model.LoginRequest{Code: "mock"})
		config := r.config()
		const message = "Open the editor from the menu bar icon"
		for _, path := range []string{"PUT /admin/config", "GET /admin/config", "GET /admin/history"} {
			method, p, _ := strings.Cut(path, " ")
			if got := r.refusal(method, p, config, 401, message); login.Start != mockStart || got.Start != again {
				t.Errorf("%s, %s: start %q then %q", state, path, login.Start, got.Start)
			}
		}
		// A new sign-in ends it, and it does not end again.
		if got := into[model.LoginResponse](r, "POST", "/admin/login", model.LoginRequest{Code: "mock"}); got.Start != again {
			t.Errorf("%s: the new sign-in says %q", state, got.Start)
		}
		into[model.RevResponse](r, "PUT", "/admin/config", config)
	}
}

func TestSafeNewer(t *testing.T) {
	r := newSafeRig(t, "", "", "", "", "", true)
	into[model.LoginResponse](r, "POST", "/admin/login", model.LoginRequest{Code: "mock"})
	for _, path := range []string{"/admin/config", "/admin/devices", "/admin/history"} {
		if got := r.refusal("GET", path, nil, 409, newerMessage); got.Error != model.ErrNewer {
			t.Errorf("%s: %q", path, got.Error)
		}
	}
}

// A shortcut of modifiers only is refused in a draft too, as the program refuses
// it: a draft may lack a value, but what it has must be right.
func TestShortcutInADraft(t *testing.T) {
	r := newSafeRig(t, "", "", "", "", "", false)
	config := r.config()
	keys := config.Config.Profiles[0].Pages[0].Keys
	was := keys[1].Action
	keys[1].Draft, keys[1].Action = true, model.Action{Type: model.ActInputKeys, Keys: "cmd+"}
	got := r.refusal("PUT", "/admin/config", config, 422, "Not a valid shortcut")
	if got.Path != "profiles[0].pages[0].keys[1].action.keys" {
		t.Errorf("path %q", got.Path)
	}
	// Without the value it is a draft like any other, and a whole one is saved.
	keys[1].Action = model.Action{Type: model.ActInputKeys}
	config.Rev = into[model.RevResponse](r, "PUT", "/admin/config", config).Rev
	keys[1].Draft, keys[1].Action = false, model.Action{Type: model.ActInputKeys, Keys: "cmd+p"}
	config.Rev = into[model.RevResponse](r, "PUT", "/admin/config", config).Rev
	keys[1].Action = was
	into[model.RevResponse](r, "PUT", "/admin/config", config)
}

// -reset gives the program's two messages of a reset that did only a part.
func TestSafeResetInPart(t *testing.T) {
	if err := withReset("some")(&mock{}); err == nil || !strings.Contains(err.Error(), "-reset") {
		t.Errorf("-reset some: %v", err)
	}
	for state, want := range map[string]struct {
		message string
		phones  bool // they are still there
	}{
		"phones":  {"Your deck is new, but the phones couldn't be removed. Remove them under Phones.", true},
		"history": {"Your deck is new, but its history couldn't be removed.", false},
	} {
		r := newSafeRig(t, "", "", "", "", "", false)
		if err := withReset(state)(r.m); err != nil {
			t.Fatal(err)
		}
		got := into[model.ResetResponse](r, "POST", "/admin/reset", model.RevRequest{Rev: r.config().Rev})
		if got.Message != want.message || len(r.config().Config.Macros) != 0 {
			t.Errorf("%s: %+v", state, got)
		}
		devices := into[[]model.DeviceView](r, "GET", "/admin/devices", nil)
		if (len(devices) > 0) != want.phones {
			t.Errorf("%s: %d phones", state, len(devices))
		}
		// The program forgets the history before it removes the files.
		if view := into[model.HistoryView](r, "GET", "/admin/history", nil); len(view.Entries) != 0 {
			t.Errorf("%s: history %+v", state, view)
		}
	}
}

func TestSafeReset(t *testing.T) {
	r := newSafeRig(t, "", "", "", "", "", false)
	config := r.config()
	got := into[model.ResetResponse](r, "POST", "/admin/reset", model.RevRequest{Rev: config.Rev})
	after := r.config()
	if got.Rev != config.Rev+1 || got.Message != "" || len(after.Config.Macros) != 0 ||
		after.Config.Settings.Port != config.Config.Settings.Port {
		t.Errorf("reset: %+v, %d macros", got, len(after.Config.Macros))
	}
	if devices := into[[]model.DeviceView](r, "GET", "/admin/devices", nil); len(devices) != 0 {
		t.Errorf("%d phones", len(devices))
	}
	if view := into[model.HistoryView](r, "GET", "/admin/history", nil); len(view.Entries) != 0 {
		t.Errorf("history %+v", view)
	}
}

// With -kept the first sign-in after each start and each reset says under which
// name the settings were kept.
func TestKept(t *testing.T) {
	const name = "config.json.broken-1767312000"
	r := newSafeRig(t, "", "", "", "", "", false)
	login := func() string {
		t.Helper()
		return into[model.LoginResponse](r, "POST", "/admin/login", model.LoginRequest{Code: "mock"}).Kept
	}
	if got := login(); got != "" {
		t.Errorf("without -kept: %q", got)
	}
	if err := withKept(true)(r.m); err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"start", "reset"} {
		r.m.trigger("0")
		r.refusal("POST", "/admin/login", model.LoginRequest{}, 401, "The code is missing")
		if got := login(); got != name {
			t.Errorf("after a %s: %q, want %q", when, got, name)
		}
		if got := login(); got != "" {
			t.Errorf("after a %s, the second sign-in: %q", when, got)
		}
	}
}
