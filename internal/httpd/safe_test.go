package httpd

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"deck/internal/actions"
	"deck/internal/auth"
	"deck/internal/model"
	"deck/internal/store"
)

// safeRoutes are the routes of the history, the backups and the start from
// nothing.
var safeRoutes = []struct{ method, path, body string }{
	{"GET", "/admin/history", ""},
	{"GET", "/admin/history/page?id=h_1&page=apps", ""},
	{"POST", "/admin/history/back", `{"rev":2}`},
	{"DELETE", "/admin/history", ""},
	{"GET", "/admin/backup", ""},
	{"POST", "/admin/backup/read", `{"text":"x"}`},
	{"POST", "/admin/backup/restore", `{"text":"x","rev":2}`},
	{"POST", "/admin/reset", `{"rev":2}`},
}

// saveChange saves the configuration as f leaves it and returns the new revision.
func (r *rig) saveChange(f func(*model.Config)) int {
	r.t.Helper()
	c, rev := r.store.Config()
	f(&c)
	next, err := r.store.SaveConfig(c, rev)
	if err != nil {
		r.t.Fatal(err)
	}
	return next
}

// folder returns every file of the data folder with its content.
func (r *rig) folder() map[string]string {
	r.t.Helper()
	dir := filepath.Dir(r.store.HookHeaderPath())
	entries, err := os.ReadDir(dir)
	if err != nil {
		r.t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			r.t.Fatal(err)
		}
		files[e.Name()] = string(data)
	}
	return files
}

func quoted(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func firstKey(c *model.Config) *model.Key { return &c.Profiles[0].Pages[0].Keys[0] }

// Nothing of the history reaches a phone, and the editor's routes ask for its
// token.
func TestRule132(t *testing.T) {
	r := newRig(t)
	d := r.addDevice("iPhone")
	r.saveChange(func(c *model.Config) { firstKey(c).Label = "zzgone" })

	for _, route := range safeRoutes {
		bare := serve(r.admin, adminRequest(route.method, route.path, route.body))
		wantError(t, bare, http.StatusUnauthorized, model.ErrAuth, msgOpenFromMenu)
		// A phone's signature is no token of the editor.
		req := adminRequest(route.method, route.path, route.body)
		req.Header.Set("X-Deck-Auth", signature(d.id, d.key, route.method, route.path, route.body, time.Now()))
		wantError(t, serve(r.admin, req), http.StatusUnauthorized, model.ErrAuth, msgOpenFromMenu)

		phone := serve(r.phone, signed(d, route.method, route.path, route.body))
		if phone.Code != http.StatusNotFound || strings.Contains(phone.Body.String(), "zzgone") {
			t.Errorf("the phone's port: %s %s: %d %s", route.method, route.path, phone.Code, phone.Body)
		}
	}

	// As the program does: a save is shown on the phones.
	show := func(c model.Config, rev int) { r.hub.SetLayout(actions.BuildLayout(c, rev, r.deps.Icons.URL)) }
	r.store.OnConfig(show)
	config, rev := r.store.Config()
	show(config, rev)
	s := server(t, r.phone)
	stream := openStream(t, s, d)
	var sent []event
	for range 5 {
		sent = append(sent, stream.next(t))
	}
	r.saveChange(func(c *model.Config) { firstKey(c).Label = "Docs" })
	sent = append(sent, stream.next(t))
	after := sent[len(sent)-1]
	if after.name != model.EvLayout {
		t.Fatalf("after a save came %q", after.name)
	}
	for _, text := range []string{"zzgone", "is now called"} {
		if strings.Contains(after.data, text) {
			t.Errorf("the stream has %q of the history", text)
		}
	}
}

func TestHistoryRoutes(t *testing.T) {
	r := newRig(t)
	// The rig's first save is the folder's first one, which has no history.
	if got := r.editor("GET", "/admin/history", "").Body.String(); got != `{"entries":[]}`+"\n" {
		t.Fatalf("an empty history: %s", got)
	}
	wantError(t, r.editor("POST", "/admin/history/back", `{"rev":2}`),
		http.StatusConflict, model.ErrConflict, "There is nothing to go back to")

	before, _ := r.store.Config()
	page := before.Profiles[0].Pages[0]
	rev := r.saveChange(func(c *model.Config) { firstKey(c).Label = "Docs" })

	view := decode[model.HistoryView](t, r.editor("GET", "/admin/history", ""))
	if len(view.Entries) != 1 {
		t.Fatalf("%d entries", len(view.Entries))
	}
	e := view.Entries[0]
	want := model.List[model.HistoryPage]{{Profile: before.Profiles[0].ID, Page: page.ID, Name: page.Name}}
	if !slices.Equal(e.Pages, want) || len(e.What) != 1 || e.At == 0 || e.From != e.At || !strings.HasPrefix(e.ID, "h_") {
		t.Errorf("entry %+v", e)
	}
	if view.Previous == nil || view.Previous.At != e.At || !slices.Equal(view.Previous.What, e.What) {
		t.Errorf("previous %+v", view.Previous)
	}

	got := decode[model.Page](t, r.editor("GET", "/admin/history/page?id="+e.ID+"&page="+page.ID, ""))
	if quoted(t, got) != quoted(t, page) {
		t.Errorf("the page as it was: %s", quoted(t, got))
	}
	for _, query := range []string{"", "?id=h_none&page=" + page.ID, "?id=" + e.ID + "&page=none"} {
		wantError(t, r.editor("GET", "/admin/history/page"+query, ""),
			http.StatusNotFound, model.ErrNotFound, "This is no longer kept")
	}

	wantError(t, r.editor("POST", "/admin/history/back", `{"rev":1}`), http.StatusConflict, model.ErrConflict, msgChanged)
	back := decode[model.RevResponse](t, r.editor("POST", "/admin/history/back", quoted(t, model.RevRequest{Rev: rev})))
	if now, at := r.store.Config(); at != back.Rev || at != rev+1 || quoted(t, now) != quoted(t, before) {
		t.Errorf("after going back: rev %d, answered %d", at, back.Rev)
	}

	wantOK(t, r.editor("DELETE", "/admin/history", ""))
	if got := r.editor("GET", "/admin/history", "").Body.String(); got != `{"entries":[]}`+"\n" {
		t.Errorf("a deleted history: %s", got)
	}
	for name := range r.folder() {
		if name == "history.json" || name == "config.json.bak" {
			t.Errorf("%s is still there", name)
		}
	}
}

// previous is listed only while going back is possible: a change that was taken
// back within a minute leaves the older entries and nothing to go back to.
func TestPreviousOnlyIfBack(t *testing.T) {
	r := newRig(t)
	r.saveChange(func(c *model.Config) { firstKey(c).Label = "Docs" })
	old, _ := r.store.Config()
	label := old.Profiles[0].Pages[0].Keys[1].Label
	r.saveChange(func(c *model.Config) { c.Profiles[0].Pages[0].Keys[1].Label = "Other" })
	rev := r.saveChange(func(c *model.Config) { c.Profiles[0].Pages[0].Keys[1].Label = label })

	view := decode[model.HistoryView](t, r.editor("GET", "/admin/history", ""))
	if len(view.Entries) != 1 || view.Previous != nil {
		t.Errorf("%d entries, previous %+v", len(view.Entries), view.Previous)
	}
	wantError(t, r.editor("POST", "/admin/history/back", fmt.Sprintf(`{"rev":%d}`, rev)),
		http.StatusConflict, model.ErrConflict, "There is nothing to go back to")
}

func TestBackupRoutes(t *testing.T) {
	r := newRig(t)
	r.admin.now = func() time.Time { return time.Date(2026, 12, 31, 9, 0, 0, 0, time.Local) }
	saved, _ := r.store.Config()

	download := decode[model.BackupDownload](t, r.editor("GET", "/admin/backup", ""))
	if download.Name != "afterf12-backup-2026-12-31.json" || !strings.Contains(download.Text, `"afterf12-backup"`) {
		t.Fatalf("backup %q", download.Name)
	}
	rev := r.saveChange(func(c *model.Config) {
		keys := c.Profiles[0].Pages[0].Keys
		keys[0].Label, keys[1].Label = "One", "Two"
		c.Macros[0].Name = "Other"
	})

	files := r.folder()
	read := func(text string) model.BackupView {
		t.Helper()
		return decode[model.BackupView](t, r.editor("POST", "/admin/backup/read", quoted(t, model.BackupRequest{Text: text})))
	}
	view := read(download.Text)
	keys, pages := 0, 0
	for _, p := range saved.Profiles {
		pages += len(p.Pages)
		for _, page := range p.Pages {
			keys += len(page.Keys)
		}
	}
	want := model.BackupHolds{Profiles: len(saved.Profiles), Pages: pages, Keys: keys,
		Macros: len(saved.Macros), Prompts: len(saved.Prompts), Reasons: len(saved.Reasons)}
	if !view.Own || view.Off != 0 || view.At == 0 || view.App == "" || view.Holds != want ||
		!slices.Equal(view.Changes, model.List[string]{"2 keys", "1 macro"}) {
		t.Errorf("read: %+v, want holds %+v", view, want)
	}

	// Changed by one byte it is someone else's.
	foreign := strings.Replace(download.Text, `"mark": "`, `"mark": "0`, 1)
	if got := read(foreign); got.Own || got.Off == 0 {
		t.Errorf("a changed file: own %v, off %d", got.Own, got.Off)
	}
	if now := r.folder(); quoted(t, now) != quoted(t, files) {
		t.Error("reading a backup wrote something")
	}
	if _, at := r.store.Config(); at != rev {
		t.Errorf("reading a backup made revision %d", at)
	}

	restore := func(text string, rev int) string { return quoted(t, model.RestoreRequest{Text: text, Rev: rev}) }
	wantError(t, r.editor("POST", "/admin/backup/restore", restore(download.Text, rev-1)),
		http.StatusConflict, model.ErrConflict, msgChanged)
	answer := decode[model.RevResponse](t, r.editor("POST", "/admin/backup/restore", restore(download.Text, rev)))
	if now, at := r.store.Config(); at != answer.Rev || quoted(t, now) != quoted(t, saved) {
		t.Errorf("after restoring: rev %d, answered %d", at, answer.Rev)
	}
	what := "Restored a backup of " + time.UnixMilli(view.At).Format("2 January")
	if got := r.store.History().Entries[0].What; !slices.Equal(got, model.List[string]{what}) {
		t.Errorf("noted as %q, want %q", got, what)
	}

	// What is restored is judged from its own text, not from what was read before.
	decode[model.RevResponse](t, r.editor("POST", "/admin/backup/restore", restore(foreign, answer.Rev)))
	if now, _ := r.store.Config(); !slices.ContainsFunc(now.Macros, func(m model.Macro) bool { return m.Off }) {
		t.Error("another text was restored as one's own")
	}

	for text, message := range map[string]string{
		"hello": "This isn't a backup.",
		`{"kind":"afterf12-backup","format":2,"app":"1.2"}`: "It was saved by a newer version (1.2). This one is 0.1.0.",
		`{"kind":"afterf12-backup","format":1}`:             "This backup is damaged.",
		strings.Repeat("x", maxAdminBody):                   "This file is too large for a backup.",
	} {
		for _, route := range []string{"/admin/backup/read", "/admin/backup/restore"} {
			body := quoted(t, model.BackupRequest{Text: text})
			if route == "/admin/backup/restore" {
				body = restore(text, answer.Rev+1)
			}
			w := r.editor("POST", route, body)
			got := decode[model.ErrorResponse](t, w)
			if w.Code != http.StatusBadRequest || got.Error != model.ErrInvalid || got.Message != message {
				t.Errorf("%s: %d %q, want %q", route, w.Code, got.Message, message)
			}
		}
	}
}

func TestBackupChanges(t *testing.T) {
	before := testConfig(t)
	after := testConfig(t)
	for i := range after.Projects {
		after.Projects[i].Path = before.Projects[i].Path
	}
	if got := changes(before, after); len(got) != 0 {
		t.Fatalf("the same: %v", got)
	}
	after.Settings.Look.Style, after.Settings.KeepAwake = model.StyleSoft, !after.Settings.KeepAwake
	after.Profiles[0].Pages[0].Name = "Renamed"
	after.Profiles[0].Pages = append(after.Profiles[0].Pages, model.Page{ID: "pg_new", Name: "New", Kind: model.PageKeys})
	after.Prompts = append(after.Prompts, model.Prompt{ID: "pr_new", Name: "New", Text: "x"})
	after.Projects[0].Name = "Renamed"
	after.Reasons = append(after.Reasons, model.Reason{ID: "rs_new", Text: "Not now"})
	moved := after.Profiles[0].Pages[0].Keys[0]
	after.Profiles[0].Pages[0].Keys = after.Profiles[0].Pages[0].Keys[1:]
	after.Profiles[0].Pages[1].Keys = append(slices.Clone(after.Profiles[0].Pages[1].Keys), moved)
	after.Macros = after.Macros[1:]
	want := model.List[string]{"2 pages", "1 key", "1 macro", "1 prompt", "1 project", "1 reason", "2 settings"}
	if got := changes(before, after); !slices.Equal(got, want) {
		t.Errorf("changes %q, want %q", got, want)
	}
}

// The route hands the revision on and answers what the program says.
func TestResetRoute(t *testing.T) {
	var asked []int
	r := newRig(t, func(d *Deps) {
		d.Reset = func(rev int) (int, string, error) {
			asked = append(asked, rev)
			if rev != 12 {
				return 0, "", store.ErrConflict
			}
			return 13, "", nil
		}
	})
	if got := r.editor("POST", "/admin/reset", `{"rev":12}`).Body.String(); got != `{"rev":13,"message":""}`+"\n" {
		t.Errorf("answer %s", got)
	}
	wantError(t, r.editor("POST", "/admin/reset", `{"rev":11}`), http.StatusConflict, model.ErrConflict, msgChanged)
	wantError(t, r.editor("POST", "/admin/reset", `{"rev":12,"also":1}`), http.StatusBadRequest, model.ErrInvalid, msgBadRequest)
	if !slices.Equal(asked, []int{12, 11}) {
		t.Errorf("asked %v", asked)
	}
}

// A save that fails for a reason the user can do something about says which, and
// neither the answer nor the log names a file.
func TestSaveErrors(t *testing.T) {
	const path = "/Users/zz/Library/zz-data/config.json"
	for name, c := range map[string]struct {
		err            error
		code, message  string
		status         int
		log, forbidden string
	}{
		"a full disk": {&fs.PathError{Op: "write", Path: path, Err: syscall.ENOSPC},
			model.ErrFailed, "The disk is full", 500, "no space left", "zz"},
		"no rights": {&fs.PathError{Op: "open", Path: path, Err: syscall.EACCES},
			model.ErrFailed, "The settings file can't be written", 500, "permission denied", "zz"},
		"a disk that is only read": {&os.LinkError{Op: "rename", Old: path, New: path, Err: syscall.EROFS},
			model.ErrFailed, "The settings file can't be written", 500, "read-only", "zz"},
		"nothing before": {store.ErrNoPrevious,
			model.ErrConflict, "There is nothing to go back to", 409, "", "zz"},
	} {
		log := &syncBuffer{}
		status, body := encodeReply(slog.New(slog.NewTextHandler(log, nil)), nil, c.err)
		var got model.ErrorResponse
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		if status != c.status || got.Error != c.code || got.Message != c.message {
			t.Errorf("%s: %d %+v", name, status, got)
		}
		checkMessage(t, got.Message)
		if !strings.Contains(log.String(), c.log) || strings.Contains(log.String()+string(body), c.forbidden) {
			t.Errorf("%s: log %q, answer %s", name, log.String(), body)
		}
	}

	// And through a save, with a data folder that can't be written.
	r := newRig(t)
	config, rev := r.store.Config()
	dir := filepath.Dir(r.store.HookHeaderPath())
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	w := r.editor("PUT", "/admin/config", quoted(t, model.ConfigEnvelope{Rev: rev, Config: config}))
	wantError(t, w, http.StatusInternalServerError, model.ErrFailed, "The settings file can't be written")
	if strings.Contains(r.log.String(), dir) || strings.Contains(w.Body.String(), dir) {
		t.Errorf("the data folder is named: %s", r.log.String())
	}
}

// Each start of the program has a name of its own, which only a 401 of the
// editor's API and a sign-in tell.
func TestStart(t *testing.T) {
	r := newRig(t)
	start := r.tokens.Start()
	if start == "" || start == auth.NewAdmin(nil).Start() {
		t.Fatalf("start %q", start)
	}
	login := decode[model.LoginResponse](t, serve(r.admin,
		adminRequest("POST", "/admin/login", quoted(t, model.LoginRequest{Code: r.tokens.NewCode()}))))
	if login.Start != start {
		t.Errorf("the sign-in says %q", login.Start)
	}
	old := adminRequest("GET", "/admin/config", "")
	old.Header.Set("Authorization", "Bearer of-another-start")
	for name, req := range map[string]*http.Request{"an old token": old, "no token": adminRequest("GET", "/admin/config", "")} {
		if got := wantError(t, serve(r.admin, req), http.StatusUnauthorized, model.ErrAuth, ""); got.Start != start {
			t.Errorf("%s: start %q", name, got.Start)
		}
	}
	for name, body := range map[string]string{
		"the phone's 401":  serve(r.phone, phoneRequest("GET", "/api/events", "")).Body.String(),
		"a refused code":   serve(r.admin, adminRequest("POST", "/admin/login", `{"code":"x"}`)).Body.String(),
		"a second launch":  serve(r.admin, adminRequest("POST", "/admin/open", "")).Body.String(),
		"an unknown route": r.editor("GET", "/admin/none", "").Body.String(),
	} {
		if strings.Contains(body, `"start"`) {
			t.Errorf("%s says which start it is: %s", name, body)
		}
	}
}

// The name under which settings that could not be read were kept is said with the
// first sign-in, once, and a refused one does not use it up.
func TestKeptSaidOnce(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, func(d *Deps) { d.Store = broken })
	aside, err := filepath.Glob(filepath.Join(dir, "config.json.broken-*"))
	if err != nil || len(aside) != 1 {
		t.Fatalf("kept: %v, %v", aside, err)
	}
	refused := serve(r.admin, adminRequest("POST", "/admin/login", `{"code":"x"}`))
	wantError(t, refused, http.StatusUnauthorized, model.ErrAuth, "")
	login := func() model.LoginResponse {
		t.Helper()
		return decode[model.LoginResponse](t, serve(r.admin,
			adminRequest("POST", "/admin/login", quoted(t, model.LoginRequest{Code: r.tokens.NewCode()}))))
	}
	if got := login().Kept; got != filepath.Base(aside[0]) {
		t.Errorf("the first sign-in says %q, want %q", got, filepath.Base(aside[0]))
	}
	if got := login().Kept; got != "" {
		t.Errorf("the second sign-in says %q", got)
	}
}
