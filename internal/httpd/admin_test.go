package httpd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"deck/internal/brand"
	"deck/internal/claudecli"
	"deck/internal/model"
)

func TestAdminConfigFlow(t *testing.T) {
	r := newRig(t)
	get := func() model.ConfigEnvelope {
		t.Helper()
		w := r.editor("GET", "/admin/config", "")
		wantOK(t, w)
		return decode[model.ConfigEnvelope](t, w)
	}
	body := func(e model.ConfigEnvelope) string {
		t.Helper()
		data, err := jsonBytes(e)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	current := get()
	current.Config.Profiles[0].Name = "Renamed"
	w := r.editor("PUT", "/admin/config", body(current))
	wantOK(t, w)
	if got := decode[model.RevResponse](t, w).Rev; got != current.Rev+1 {
		t.Errorf("rev = %d, was %d", got, current.Rev)
	}
	if got := get(); got.Config.Profiles[0].Name != "Renamed" || got.Rev != current.Rev+1 {
		t.Errorf("saved = rev %d, %q", got.Rev, got.Config.Profiles[0].Name)
	}

	wantError(t, r.editor("PUT", "/admin/config", body(current)), 409, "conflict", "Changed in another window")

	broken := get()
	broken.Config.Profiles[0].Name = " "
	got := wantError(t, r.editor("PUT", "/admin/config", body(broken)), 422, "invalid", "Enter a name")
	if got.Path != "profiles[0].name" {
		t.Errorf("path = %q", got.Path)
	}

	unknown := strings.Replace(body(get()), `"rev":`, `"extra":1,"rev":`, 1)
	wantError(t, r.editor("PUT", "/admin/config", unknown), 400, "invalid", "The request isn't valid")
	wantError(t, r.editor("PUT", "/admin/config", body(get())+"{}"), 400, "invalid", "")
	huge := `{"rev":1,"config":{"version":` + strings.Repeat(" ", 9<<20) + `1}}`
	wantError(t, r.editor("PUT", "/admin/config", huge), 400, "invalid", "The request is too large")
	if got := get().Rev; got != current.Rev+1 {
		t.Errorf("a refused save changed the revision to %d", got)
	}
}

func TestAdminPair(t *testing.T) {
	var lan int
	r := newRig(t, func(d *Deps) {
		d.PhoneURL = func() (string, error) { lan++; return "http://" + phoneHost, nil }
	})
	offer := func() model.PairOffer {
		t.Helper()
		w := r.editor("POST", "/admin/pair", "")
		wantOK(t, w)
		return decode[model.PairOffer](t, w)
	}
	status := func(id string) model.PairStatus {
		t.Helper()
		w := r.editor("GET", "/admin/pair?id="+id, "")
		wantOK(t, w)
		return decode[model.PairStatus](t, w)
	}

	o := offer()
	rest, ok := strings.CutPrefix(o.URL, "http://"+lanIP+":47800/#p="+o.PairID+".")
	secret, err := base64.RawURLEncoding.DecodeString(rest)
	if !ok || err != nil || len(secret) != 16 {
		t.Fatalf("url = %q", o.URL)
	}
	matrix, err := r.fake.QRMatrix(o.URL)
	if err != nil {
		t.Fatal(err)
	}
	if o.QR != qrSVG(matrix) {
		t.Error("the picture is not of the address")
	}
	if until := time.Until(time.UnixMilli(o.ExpiresAt)); until < time.Minute || until > 2*time.Minute {
		t.Errorf("expires in %v", until)
	}
	if lan != 1 {
		t.Errorf("PhoneURL called %d times", lan)
	}
	if got := status(o.PairID); got.Status != "waiting" || got.Device != nil {
		t.Errorf("status = %+v", got)
	}

	code, data := r.pairWith(o.PairID, secret, pairBody(o.PairID, "iPhone"))
	if code != 200 {
		t.Fatalf("pair: %d %s", code, data)
	}
	got := status(o.PairID)
	if got.Status != "paired" || got.Device == nil || got.Device.Name != "iPhone" || got.Device.Online {
		t.Fatalf("status = %+v", got)
	}
	wantOK(t, r.editor("DELETE", "/admin/devices/"+got.Device.ID, ""))
	if got := status(o.PairID); got.Status != "expired" || got.Device != nil {
		t.Errorf("after removal: %+v", got)
	}
	if got := status("p_nothing"); got.Status != "expired" {
		t.Errorf("unknown: %+v", got)
	}
}

// A taken port and no network are told apart, and neither answer says more.
func TestPortCause(t *testing.T) {
	base, phoneError := "http://"+phoneHost, error(nil)
	r := pairRig(t, &base, &phoneError)
	wantOK(t, r.editor("POST", "/admin/pair", ""))

	base, phoneError = "", &PortError{Message: "Port 47800 is in use",
		Err: fmt.Errorf("listen tcp4 0.0.0.0:47800: %w", syscall.EADDRINUSE)}
	w := r.editor("POST", "/admin/pair", "")
	if got := wantError(t, w, 422, "invalid", "Port 47800 is in use"); got.Cause != "port" {
		t.Errorf("cause = %q", got.Cause)
	}
	for _, part := range []string{"listen", "0.0.0.0", syscall.EADDRINUSE.Error()} {
		if strings.Contains(w.Body.String(), part) {
			t.Errorf("the answer holds %q: %s", part, w.Body)
		}
	}

	phoneError = ErrNoNetwork
	w = r.editor("POST", "/admin/pair", "")
	if got := wantError(t, w, 422, "invalid", "Connect this computer to Wi-Fi first"); got.Cause != "network" {
		t.Errorf("cause = %q", got.Cause)
	}
}

// pairRig is a rig whose PhoneURL answers with what base and err point to.
func pairRig(t *testing.T, base *string, err *error) *rig {
	t.Helper()
	return newRig(t, func(d *Deps) {
		d.PhoneURL = func() (string, error) { return *base, *err }
	})
}

func TestPairOffer(t *testing.T) {
	// Neither the address nor the port is what the settings or Addrs would give.
	base, phoneError := "http://10.1.2.3:50123", error(nil)
	r := pairRig(t, &base, &phoneError)
	w := r.editor("POST", "/admin/pair", "")
	wantOK(t, w)
	o := decode[model.PairOffer](t, w)
	secret, ok := strings.CutPrefix(o.URL, base+"/#p="+o.PairID+".")
	if !ok || secret == "" {
		t.Errorf("url = %q", o.URL)
	}
}

func TestPairNoNetwork(t *testing.T) {
	base, phoneError := "http://"+phoneHost, error(nil)
	r := pairRig(t, &base, &phoneError)
	w := r.editor("POST", "/admin/pair", "")
	wantOK(t, w)
	first := decode[model.PairOffer](t, w)

	for _, err := range []error{ErrNoNetwork, fmt.Errorf("phone port: %w", ErrNoNetwork)} {
		base, phoneError = "", err
		got := wantError(t, r.editor("POST", "/admin/pair", ""), 422, "invalid", "Connect this computer to Wi-Fi first")
		if got.Cause != "network" {
			t.Errorf("cause = %q", got.Cause)
		}
	}
	// A new code would have ended the first one.
	if status, _ := r.pairing.Status(first.PairID); status != "waiting" {
		t.Errorf("the earlier code is %s: a new one was made", status)
	}
}

func TestPairListenError(t *testing.T) {
	base, phoneError := "http://"+phoneHost, error(nil)
	r := pairRig(t, &base, &phoneError)
	w := r.editor("POST", "/admin/pair", "")
	wantOK(t, w)
	first := decode[model.PairOffer](t, w)

	base, phoneError = "", fmt.Errorf("listen tcp4 0.0.0.0:47800: %w", syscall.EACCES)
	w = r.editor("POST", "/admin/pair", "")
	if got := wantError(t, w, 500, "failed", "Can't listen on the network"); got.Cause != "" {
		t.Errorf("cause = %q", got.Cause)
	}
	for _, part := range []string{"listen tcp4", "0.0.0.0", syscall.EACCES.Error()} {
		if strings.Contains(w.Body.String(), part) {
			t.Errorf("the answer holds %q: %s", part, w.Body)
		}
	}
	if !strings.Contains(r.log.String(), "listen tcp4") {
		t.Error("the error was not logged")
	}
	if status, _ := r.pairing.Status(first.PairID); status != "waiting" {
		t.Errorf("the earlier code is %s: a new one was made", status)
	}
}

func TestRenameUnknown(t *testing.T) {
	r := newRig(t)
	wantError(t, r.editor("PATCH", "/admin/devices/d_nope", `{"name":"x"}`), 404, "notfound", "No such phone")
	if got := r.store.Devices(); len(got) != 0 {
		t.Errorf("renaming added a device: %d", len(got))
	}
}

func TestAdminDevices(t *testing.T) {
	r := newRig(t)
	list := func() []model.DeviceView {
		t.Helper()
		w := r.editor("GET", "/admin/devices", "")
		wantOK(t, w)
		return decode[model.List[model.DeviceView]](t, w)
	}
	if w := r.editor("GET", "/admin/devices", ""); w.Body.String() != "[]\n" {
		t.Errorf("empty list = %q", w.Body)
	}
	d := r.addDevice("Old name")
	sub, err := r.hub.Subscribe(d.id)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	wantOK(t, r.editor("PATCH", "/admin/devices/"+d.id, `{"name":" Desk phone "}`))
	got := list()
	if len(got) != 1 || got[0].ID != d.id || got[0].Name != "Desk phone" || !got[0].Online {
		t.Errorf("devices = %+v", got)
	}
	if key, ok := r.store.DeviceKey(d.id); !ok || string(key) != string(d.key) {
		t.Error("renaming changed the key")
	}
	wantError(t, r.editor("PATCH", "/admin/devices/"+d.id, `{"name":" "}`), 400, "invalid", "Enter a name")
	wantError(t, r.editor("PATCH", "/admin/devices/"+d.id, `{"name":"x","key":"y"}`), 400, "invalid", "")
	wantError(t, r.editor("PATCH", "/admin/devices/d_nope", `{"name":"x"}`), 404, "notfound", "No such phone")
	wantError(t, r.editor("DELETE", "/admin/devices/d_nope", ""), 404, "notfound", "No such phone")
	wantError(t, r.editor("GET", "/admin/devices/"+d.id, ""), 404, "notfound", "")
	w := r.editor("DELETE", "/admin/devices/"+d.id, "")
	if w.Body.String() != "{\"status\":\"ok\"}\n" || len(list()) != 0 || r.hub.Phones() != 0 {
		t.Errorf("delete: %s, %d streams", w.Body, r.hub.Phones())
	}
}

func TestAdminAppsPathSystem(t *testing.T) {
	r := newRig(t)
	w := r.editor("GET", "/admin/apps", "")
	wantOK(t, w)
	apps := decode[model.List[model.AppView]](t, w)
	installed, err := r.fake.InstalledApps()
	if err != nil {
		t.Fatal(err)
	}
	pinned := 0
	for _, a := range apps {
		if !strings.HasPrefix(a.Icon, "/icon/") {
			t.Errorf("%s: icon %q", a.ID, a.Icon)
		}
		if a.Pinned {
			pinned++
		}
	}
	if len(apps) != len(installed) || pinned != 20 {
		t.Errorf("%d apps, %d pinned", len(apps), pinned)
	}
	r.fake.Fail("InstalledApps", errors.New("boom"))
	wantError(t, r.editor("GET", "/admin/apps", ""), 500, "failed", "The apps couldn't be listed")

	home := t.TempDir()
	t.Setenv("HOME", home)
	file := filepath.Join(home, "a file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]model.PathInfo{
		home:             {Exists: true, Dir: true},
		file:             {Exists: true},
		"~/a+file":       {Exists: true},
		"~/nope":         {},
		"a+relative/one": {},
		".":              {},
		"":               {},
	} {
		w := r.editor("GET", "/admin/path?p="+strings.ReplaceAll(p, " ", "+"), "")
		wantOK(t, w)
		if got := decode[model.PathInfo](t, w); got != want {
			t.Errorf("path %q = %+v, want %+v", p, got, want)
		}
	}

	system := func(method, body string) model.SystemInfo {
		t.Helper()
		w := r.editor(method, "/admin/system", body)
		wantOK(t, w)
		return decode[model.SystemInfo](t, w)
	}
	got := system("GET", "")
	if got.Login || !slices.Equal(got.Addresses, []string{lanIP, "macbook.local"}) || got.Version != brand.Version {
		t.Errorf("system = %+v", got)
	}
	if got := system("PUT", `{"login":true}`); !got.Login || !r.fake.LoginItem() {
		t.Errorf("system = %+v", got)
	}
	r.fake.Fail("SetLoginItem", errors.New("boom"))
	wantError(t, r.editor("PUT", "/admin/system", `{"login":false}`), 500, "failed", "Something went wrong")
}

func TestQuitAndRelease(t *testing.T) {
	var quits atomic.Int32
	answered := make(chan struct{})
	r := newRig(t, func(d *Deps) {
		// Quit closes the server, so the answer must be out before it runs.
		d.Quit = func() {
			quits.Add(1)
			select {
			case <-answered:
			case <-time.After(time.Minute):
				t.Error("the answer did not arrive before Quit ran")
			}
		}
	})
	pending := r.hook("Read", map[string]any{"file_path": "/etc/hosts"})

	for _, path := range []string{"/admin/release", "/admin/quit"} {
		wantError(t, serve(r.admin, adminRequest(http.MethodPost, path, "")),
			http.StatusUnauthorized, "auth", "Open the editor from the menu bar icon")
	}
	if n := quits.Load(); n != 0 {
		t.Fatalf("Quit was called %d times without a token", n)
	}
	select {
	case <-pending.done:
		t.Fatal("the approval was released without a token")
	default:
	}

	w := r.editor(http.MethodPost, "/admin/release", "")
	wantOK(t, w)
	if got := decode[model.ActionResponse](t, w); got.Status != "ok" {
		t.Errorf("release answered %q", got.Status)
	}
	if reply := pending.wait(t); reply != "" {
		t.Errorf("hook reply %q, want an empty one", reply)
	}
	if n := quits.Load(); n != 0 {
		t.Errorf("release called Quit %d times", n)
	}

	s := server(t, r.admin)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/admin/quit", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+r.token())
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body := readAll(t, resp.Body)
	close(answered)
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(body) != `{"status":"ok"}` {
		t.Errorf("quit: %d %q", resp.StatusCode, body)
	}
	s.Close() // waits for the handler, and so for Quit
	if n := quits.Load(); n != 1 {
		t.Errorf("Quit was called %d times, want 1", n)
	}
}

func TestAdminMacro(t *testing.T) {
	r := newRig(t)
	run := func() model.ActionResponse {
		t.Helper()
		w := r.editor("POST", "/admin/macro/run", `{"macroId":"m_start"}`)
		wantOK(t, w)
		return decode[model.ActionResponse](t, w)
	}
	started := run()
	if started.Status != "started" || started.RunID == "" {
		t.Fatalf("run = %+v", started)
	}
	if got := run(); got.Status != "busy" {
		t.Errorf("second run = %+v", got)
	}
	w := r.editor("GET", "/admin/macro/run?id="+started.RunID, "")
	wantOK(t, w)
	view := decode[model.MacroRunView](t, w)
	if view.Run.ID != started.RunID || view.Run.MacroID != "m_start" || view.Detail.ID != started.RunID {
		t.Errorf("view = %+v", view)
	}
	wantOK(t, r.editor("POST", "/admin/macro/cancel", `{"runId":"`+started.RunID+`"}`))
	wantError(t, r.editor("POST", "/admin/macro/cancel", `{"runId":"nope"}`), 404, "notfound", "No such run")
	wantError(t, r.editor("GET", "/admin/macro/run?id=nope", ""), 404, "notfound", "No such run")
	wantError(t, r.editor("POST", "/admin/macro/run", `{"macroId":"nope"}`), 404, "notfound", "No such macro")
	// Until the cancelled run has ended, it counts towards the limit.
	for deadline := time.Now().Add(time.Minute); r.macros.Runs()[0].Status == model.RunRunning; {
		if time.Now().After(deadline) {
			t.Fatal("not cancelled")
		}
		time.Sleep(5 * time.Millisecond)
	}

	config, _ := r.store.Config()
	for i := range 4 {
		m := config.Macros[0]
		m.ID = fmt.Sprint("extra", i)
		if _, err := r.macros.Start(m, config.Projects); err != nil {
			t.Fatal(err)
		}
	}
	wantError(t, r.editor("POST", "/admin/macro/run", `{"macroId":"m_test"}`), 500, "failed", "Too many macros running")
}

func TestAdminClaude(t *testing.T) {
	logDuration(t)
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '9.8.7 (Claude Code)'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	var cli *claudecli.CLI
	var pathError error
	var asked []string
	var file string
	r := newRig(t, func(d *Deps) {
		d.CLI = func() *claudecli.CLI { return cli }
		d.SettingsPath = func(scope, dir string) (string, error) {
			asked = append(asked, scope+" "+dir)
			return file, pathError
		}
	})
	file = r.settings
	const scope = `{"scope":"project","dir":"/work"}`
	status := func() model.ClaudeStatus {
		t.Helper()
		w := r.editor("GET", "/admin/claude?scope=project&dir=%2Fwork", "")
		wantOK(t, w)
		return decode[model.ClaudeStatus](t, w)
	}
	plan := func() model.ClaudePlan {
		t.Helper()
		w := r.editor("POST", "/admin/claude/plan", scope)
		wantOK(t, w)
		return decode[model.ClaudePlan](t, w)
	}
	install := func(id string) model.InstallResponse {
		t.Helper()
		w := r.editor("POST", "/admin/claude/install", `{"planId":"`+id+`"}`)
		wantOK(t, w)
		return decode[model.InstallResponse](t, w)
	}

	got := status()
	if got.Found || got.Installed || got.Policy != "ok" || got.Hold != model.HoldHandoff || got.Version != "" {
		t.Errorf("status = %+v", got)
	}
	cli = claudecli.New(bin, "/usr/bin:/bin", nil)
	if got := status(); !got.Found || got.Version != "9.8.7" {
		t.Errorf("status = %+v", got)
	}
	if asked[0] != "project /work" {
		t.Errorf("asked for %q", asked[0])
	}

	p := plan()
	if !strings.HasPrefix(p.ID, "pl_") || p.Path != file || !slices.Equal(p.Added, claudecli.Events()) ||
		!strings.Contains(p.After, "127.0.0.1:47801/hook/v1/PermissionRequest") ||
		!strings.Contains(p.After, r.store.HookHeaderPath()) || strings.Contains(p.After, r.store.HookToken()) {
		t.Errorf("plan = %+v", p)
	}
	if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a plan wrote the file: %v", err)
	}
	if got := install(p.ID); got.Backup != "" {
		t.Errorf("backup = %q", got.Backup)
	}
	written, err := os.ReadFile(file)
	if err != nil || string(written) != p.After {
		t.Errorf("written = %q, %v", written, err)
	}
	if !status().Installed {
		t.Error("not installed")
	}
	// The same plan no longer fits the file.
	wantError(t, r.editor("POST", "/admin/claude/install", `{"planId":"`+p.ID+`"}`),
		409, "conflict", claudecli.ErrChanged.Error())

	w := r.editor("POST", "/admin/claude/uninstall", scope)
	wantOK(t, w)
	if removed := decode[model.UninstallResponse](t, w).Removed; removed != len(claudecli.Events()) {
		t.Errorf("removed = %d", removed)
	}
	if status().Installed {
		t.Error("still installed")
	}

	// Only the last five plans are kept.
	var ids []string
	for range 6 {
		ids = append(ids, plan().ID)
	}
	wantError(t, r.editor("POST", "/admin/claude/install", `{"planId":"`+ids[0]+`"}`),
		409, "conflict", "This is out of date. Show it again.")
	install(ids[1])

	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"/admin/claude/plan", "/admin/claude/uninstall"} {
		wantError(t, r.editor("POST", w, scope), 409, "conflict", claudecli.ErrInvalidJSON.Error())
	}
	wantError(t, r.editor("GET", "/admin/claude?scope=user", ""), 409, "conflict", claudecli.ErrInvalidJSON.Error())

	for err, message := range map[error]string{
		errors.New("Not available in developer mode"):              "Not available in developer mode",
		errors.New("choose a folder."):                             "Choose a folder",
		fmt.Errorf("folder: %w", fs.ErrNotExist):                   "Folder not found",
		&fs.PathError{Op: "stat", Path: "/x", Err: syscall.EACCES}: "Something went wrong",
	} {
		pathError = err
		for _, w := range []string{"/admin/claude/plan", "/admin/claude/uninstall"} {
			wantError(t, r.editor("POST", w, scope), 409, "conflict", message)
		}
		wantError(t, r.editor("GET", "/admin/claude?scope=user", ""), 409, "conflict", message)
	}
	wantError(t, r.editor("POST", "/admin/claude/plan", `{"scope":"user","path":"/x"}`), 400, "invalid", "")
}

func jsonBytes(v any) (string, error) {
	data, err := json.Marshal(v)
	return string(data), err
}
