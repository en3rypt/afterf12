package httpd

// What the help guide is told: its checks, and what is remembered of phones and
// agents.

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"deck/internal/agent"
	"deck/internal/cert"
	"deck/internal/claude"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/recent"
	"deck/internal/store"
)

// askingRig is a rig whose broker tells the help guide of each request.
func askingRig(t *testing.T, options ...setup) *rig {
	t.Helper()
	pending := make(chan model.Approval, 32)
	options = append(options, func(d *Deps) {
		d.Broker = agent.NewBroker(agent.Options{
			Adapters: []agent.Adapter{claude.Adapter{}},
			Hold:     func(string) string { return model.HoldRace },
			OnChange: func(items []model.Approval) {
				d.Hub.SetApprovals(items)
				for _, a := range items {
					pending <- a
				}
			},
			OnAsked: d.Recent.Request,
		})
	})
	r := newRig(t, options...)
	r.pending, r.broker = pending, r.deps.Broker
	return r
}

// clocked gives the editor's handler a clock that the test moves, past the
// second in which an answer is given again.
func (r *rig) clocked() (pass func()) {
	at := time.Now()
	r.admin.now = func() time.Time { return at }
	return func() { at = at.Add(helpEvery) }
}

// told is what the editor is told by GET /admin/help.
func (r *rig) told() (model.HelpView, string) {
	r.t.Helper()
	w := r.editor("GET", "/admin/help", "")
	wantOK(r.t, w)
	return decode[model.HelpView](r.t, w), w.Body.String()
}

// Rule 146: what is remembered for the help guide is never written to a file or
// a log, holds nothing of the user, and is gone when the program ends.
func TestRule146(t *testing.T) {
	const (
		keyName  = "marker-key-name"
		command  = "marker-key-command"
		asked    = "marker-agent-command"
		project  = "marker-agent-project"
		printed  = "marker-script-2" // only the output has it, not the command
		newerRev = 99
	)
	var resets atomic.Int32
	r := askingRig(t, func(d *Deps) {
		d.Reset = func(int) (int, string, error) { resets.Add(1); return newerRev, "", nil }
	})
	captureLog(t, r.log)
	pass := r.clocked()
	dir := t.TempDir()
	r.change(func(c *model.Config) {
		for i := range c.Profiles[0].Pages[0].Keys {
			if k := &c.Profiles[0].Pages[0].Keys[i]; k.ID == "k_app1" {
				k.Label = keyName
				k.Action = model.Action{Type: model.ActClipboard, Text: command}
			}
		}
		c.Macros[1].Project = ""
		c.Macros[1].Steps = model.List[model.Step]{
			{Type: model.StepShell, Script: "echo marker-script-$((1+1)); exit 1", Cwd: dir}}
	})
	d := r.addDevice("iPhone")
	other := r.addDevice("Pixel")

	// A press, a press of a key that runs a command which prints and fails, and a
	// request with a command and a project.
	wantOK(t, r.post(d, "/api/press", `{"rid":"1","keyId":"k_app1","held":false}`))
	w := r.post(d, "/api/press", `{"rid":"2","keyId":"k_test","held":false}`)
	wantOK(t, w)
	run := decode[model.ActionResponse](t, w).RunID
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		if detail, _ := r.macros.Tail(run); detail.Status == model.RunFailed {
			if !slices.Contains(detail.Tail, printed) {
				t.Fatalf("the script printed %+v", detail)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the script did not end")
		}
	}
	cwd := filepath.Join(t.TempDir(), project)
	body, _ := json.Marshal(map[string]any{
		"session_id": "11111111-1111-4111-8111-111111111111", "cwd": cwd,
		"hook_event_name": "PermissionRequest", "tool_name": "Bash", "tool_input": map[string]string{"command": asked},
	})
	hook := adminRequest("POST", "/hook/v1/PermissionRequest", string(body))
	hook.Header.Set("X-Deck-Hook", r.store.HookToken())
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		serve(r.admin, hook)
	}()
	var approval model.Approval
	select {
	case approval = <-r.pending:
	case <-time.After(time.Minute):
		t.Fatal("no approval")
	}
	if !strings.Contains(approval.Project+approval.Title+approval.Body, "marker-agent") {
		t.Fatalf("the request is not marked: %+v", approval)
	}
	wantOK(t, r.post(d, "/api/approval", `{"rid":"3","id":"`+approval.ID+`","decision":"deny","held":false}`))
	<-answered
	wantOK(t, r.post(d, "/api/shown", `{"rid":"4","profile":"main","pinned":true}`))
	wantOK(t, serve(r.phone, phoneRequest("GET", "/", "")))
	wantOK(t, r.post(other, "/api/press", `{"rid":"1","keyId":"k_url","held":false}`))

	view, answer := r.told()
	if len(view.Presses) != 3 || len(view.Asked) != 1 || len(view.Arrivals) != 1 || len(view.Phones) != 2 {
		t.Fatalf("told %s", answer)
	}
	a := view.Asked[0]
	want := recent.Asked{At: a.At, Source: "claude", Way: recent.WayHeld, Ended: recent.EndedPhone, Device: d.id}
	if a != want {
		t.Errorf("request %+v, want %+v", a, want)
	}
	if p := view.Presses[1]; p.Key != "k_test" || p.Result != recent.ResultRunning || p.RunID != run || p.Message != "" {
		t.Errorf("press %+v", p)
	}

	// Nothing of the user is in the answer or the log, and what is remembered is
	// in no file. The settings and their history have the key, as they must.
	marks := []string{keyName, command, asked, project, printed}
	for _, mark := range marks {
		for where, text := range map[string]string{"the answer": answer, "the log": r.log.String()} {
			if strings.Contains(text, mark) {
				t.Errorf("%s holds %q", where, mark)
			}
		}
	}
	err := filepath.WalkDir(r.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name := filepath.Base(path)
		kept := []string{asked, project, printed, `"presses"`, `"asked"`, `"arrivals"`, `"phones"`, `"pinned"`}
		if !strings.HasPrefix(name, "config") && !strings.HasPrefix(name, "history") {
			kept = append(kept, keyName, command)
		}
		for _, mark := range kept {
			if bytes.Contains(data, []byte(mark)) {
				t.Errorf("%s holds %q", name, mark)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// A removed phone has no line, at once, in either answer.
	wantOK(t, r.editor("DELETE", "/admin/devices/"+d.id, ""))
	view, answer = r.told()
	if strings.Contains(answer, d.id) || len(view.Presses) != 1 || len(view.Asked) != 1 || len(view.Phones) != 1 {
		t.Errorf("after removing a phone: %s", answer)
	}
	if list := r.editor("GET", "/admin/arrivals", "").Body.String(); strings.Contains(list, d.id) {
		t.Errorf("arrivals: %s", list)
	}
	// Also one that the store removed on its own, as a switch of the connection
	// does.
	if err := r.store.DeleteAllDevices(); err != nil {
		t.Fatal(err)
	}
	pass()
	if view, answer = r.told(); strings.Contains(answer, other.id) || len(view.Presses) != 0 {
		t.Errorf("after the phones were removed: %s", answer)
	}

	// A new start remembers nothing: there is nothing to read it from.
	again := r.deps
	again.Recent = recent.New(nil)
	second := NewAdmin(again).(*admin)
	req := adminRequest("GET", "/admin/help", "")
	req.Header.Set("Authorization", "Bearer "+r.token())
	fresh := decode[model.HelpView](t, serve(second, req))
	if len(fresh.Presses)+len(fresh.Asked)+len(fresh.Arrivals)+len(fresh.Phones) != 0 {
		t.Errorf("after a new start: %+v", fresh)
	}

	// Starting again empties it all.
	if view, _ = r.told(); len(view.Asked) == 0 || len(view.Arrivals) == 0 {
		t.Fatalf("nothing to forget: %+v", view)
	}
	wantOK(t, r.editor("POST", "/admin/reset", `{"rev":2}`))
	if view, answer = r.told(); resets.Load() != 1 || len(view.Presses)+len(view.Asked)+len(view.Arrivals) != 0 {
		t.Errorf("after starting again: %s", answer)
	}
}

// Rule 147: what a phone says it shows changes nothing but that line.
func TestRule147(t *testing.T) {
	r := newRig(t)
	pass := r.clocked()
	// A phone that may only look may say what it shows.
	d := r.addPhone("iPhone")
	s := server(t, r.phone)
	st := openStream(t, s, d).ready(t)
	line := func() model.HelpPhone {
		t.Helper()
		pass()
		view, answer := r.told()
		if len(view.Phones) != 1 {
			t.Fatalf("phones: %s", answer)
		}
		return view.Phones[0]
	}
	if got := line(); got != (model.HelpPhone{Device: d.id, Online: true}) {
		t.Errorf("before it said anything: %+v", got)
	}

	before := r.folder()
	_, rev := r.store.Config()
	devices := r.store.Devices()
	wantOK(t, r.post(d, "/api/shown", `{"rid":"1","profile":"meeting","pinned":true}`))
	if got := line(); got != (model.HelpPhone{Device: d.id, Online: true, Profile: "meeting", Pinned: true}) {
		t.Errorf("after it said: %+v", got)
	}

	// What is refused changes not even that line.
	for _, body := range []string{
		`{"rid":"2","profile":"none","pinned":false}`,
		`{"rid":"3","pinned":false}`,
		`{"rid":"4","profile":"main","pinned":false,"page":"apps"}`,
		`{"profile":"main","pinned":false}`,
	} {
		wantError(t, r.post(d, "/api/shown", body), http.StatusBadRequest, "invalid", "")
	}
	wantError(t, serve(r.phone, phoneRequest("POST", "/api/shown", `{"rid":"5","profile":"main"}`)),
		http.StatusUnauthorized, "auth", msgNotPaired)
	stranger := device{id: model.NewID("d"), key: d.key}
	wantError(t, r.post(stranger, "/api/shown", `{"rid":"6","profile":"main"}`),
		http.StatusUnauthorized, "auth", msgNotPaired)
	if got := line(); got.Profile != "meeting" || !got.Pinned {
		t.Errorf("after the refused: %+v", got)
	}

	_, after := r.store.Config()
	if after != rev || len(r.fake.Calls()) != 0 || len(r.store.Devices()) != len(devices) {
		t.Error("something else changed")
	}
	for name, data := range r.folder() {
		if name != "devices.json" && before[name] != data {
			t.Errorf("%s changed", name)
		}
	}

	// Once the phone is gone, so is what it showed, and when it left is told.
	start := time.Now().Add(-time.Second)
	st.stop()
	var got model.HelpPhone
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		if got = line(); !got.Online && got.Left != 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("still %+v", got)
		}
	}
	if got.Profile != "" || got.Pinned || got.Left < model.Ms(start) || got.Left > model.Ms(time.Now()) {
		t.Errorf("after it left: %+v", got)
	}

	// A removed phone has no line, and can say nothing any more.
	wantOK(t, r.editor("DELETE", "/admin/devices/"+d.id, ""))
	wantError(t, r.post(d, "/api/shown", `{"rid":"7","profile":"main"}`), http.StatusUnauthorized, "auth", msgNotPaired)
	if view, answer := r.told(); len(view.Phones) != 0 {
		t.Errorf("after it was removed: %s", answer)
	}
}

// Each press is noted once, with why it did nothing, and only with a text of
// the program's own.
func TestPressRecord(t *testing.T) {
	r := newRig(t)
	pass := r.clocked()
	d := r.addPhone("iPhone", model.MayKeys, model.MayMacros, model.MayApprove, model.MayType)
	r.change(func(c *model.Config) {
		keys := c.Profiles[0].Pages[0].Keys
		keys[0].Hold = true
		keys[1].Off = true
		keys[2].Draft = true
		keys[2].Action.App = "" // a draft lacks something
	})
	r.fake.Fail("OpenApp", platform.ErrAppNotFound)
	press := func(rid, key string, held bool) {
		r.post(d, "/api/press", `{"rid":"`+rid+`","keyId":"`+key+`","held":`+map[bool]string{true: "true", false: "false"}[held]+`}`)
	}
	rows := []struct {
		key             string
		held            bool
		result, message string
	}{
		{"k_app0", false, recent.ResultHold, "Hold to run"},
		{"k_app1", false, recent.ResultOff, "Turn this on in the editor first"},
		{"k_app2", false, recent.ResultDraft, "This key isn't finished"},
		{"k_app3", true, "failed", "App not found"},
		{"k_gone", false, recent.ResultNotFound, "This key no longer exists"},
		{"k_appr", false, "invalid", "This key is handled on the phone"},
		{"k_lock", false, recent.ResultOK, ""},
	}
	for i, row := range rows {
		press("r"+string(rune('a'+i)), row.key, row.held)
		press("r"+string(rune('a'+i)), row.key, row.held) // sent again
	}
	view, answer := r.told()
	if len(view.Presses) != len(rows) {
		t.Fatalf("%d presses: %s", len(view.Presses), answer)
	}
	slices.Reverse(view.Presses)
	for i, row := range rows {
		got := view.Presses[i]
		want := recent.Press{At: got.At, Device: d.id, Key: row.key, Held: row.held,
			Result: row.result, Message: row.message}
		if got != want {
			t.Errorf("press %d: %+v, want %+v", i, got, want)
		}
	}

	// What is sent in place of an ID is not kept.
	press("x", "marker text of a phone", false)
	pass()
	if view, answer = r.told(); view.Presses[0].Key != "" || strings.Contains(answer, "marker") {
		t.Errorf("not an ID: %s", answer)
	}

	// Lacking the right, and typing over a connection that is not encrypted.
	viewer := r.addPhone("Pixel")
	r.post(viewer, "/api/press", `{"rid":"v","keyId":"k_lock","held":false}`)
	r.change(func(c *model.Config) {
		c.Profiles[0].Pages[0].Keys[4].Action = model.Action{Type: model.ActInputText, Text: "x", App: "com.apple.Notes"}
	})
	press("p", "k_app4", false)
	pass()
	view, _ = r.told()
	for i, want := range []recent.Press{
		{Result: recent.ResultPlain, Message: msgNotEncrypted},
		{Result: recent.ResultDenied, Message: "Not allowed on this phone"},
	} {
		if got := view.Presses[i]; got.Result != want.Result || got.Message != want.Message {
			t.Errorf("%+v, want %s", got, want.Result)
		}
	}

	// A text that names an app, or that is not one of the program's, is left out.
	for _, message := range []string{string(platform.OnlyIn("Marker App")), "marker output of a script"} {
		got := pressed("d", model.PressRequest{KeyID: "k"}, model.ActionResponse{}, &apiError{model.ErrFailed, message})
		if got.Result != "failed" || got.Message != "" {
			t.Errorf("%+v", got)
		}
	}
	if got := pressed("d", model.PressRequest{KeyID: "k"}, model.ActionResponse{}, errors.New("marker")); got.Result != "failed" || got.Message != "" {
		t.Errorf("an error of another kind: %+v", got)
	}
}

// The answer is made anew at most once a second, and names the network.
func TestHelpOnceASecond(t *testing.T) {
	var tries atomic.Int32
	r := newRig(t, func(d *Deps) {
		d.PhoneAt = func() (string, error) { tries.Add(1); return "", ErrNotOpen }
	})
	at := time.Now()
	r.admin.now = func() time.Time { return at }
	_, first := r.told()
	r.addDevice("iPhone")
	r.deps.Recent.Arrived(recent.Arrival{What: recent.Page})
	at = at.Add(helpEvery - time.Millisecond)
	if _, again := r.told(); again != first || tries.Load() != 1 {
		t.Errorf("within the second: %d tries, %s", tries.Load(), again)
	}
	at = at.Add(time.Millisecond)
	view, answer := r.told()
	if tries.Load() != 2 || len(view.Arrivals) != 1 || view.Now != model.Ms(at) {
		t.Errorf("after the second: %d tries, %s", tries.Load(), answer)
	}
	if view.Network != (model.HelpNetwork{OK: true, Address: lanIP}) {
		t.Errorf("network %+v", view.Network)
	}
	// Empty lists are lists.
	for _, want := range []string{`"presses":[]`, `"asked":[]`} {
		if !strings.Contains(answer, want) {
			t.Errorf("no %s in %s", want, answer)
		}
	}
	wantError(t, serve(r.admin, adminRequest("GET", "/admin/help", "")), http.StatusUnauthorized, "auth", "")
}

func TestLogFolder(t *testing.T) {
	r := newRig(t)
	w := r.editor("POST", "/admin/log/open", "")
	wantOK(t, w)
	calls := r.fake.Calls()
	if len(calls) != 1 || calls[0].Method != "OpenPath" || calls[0].Args[0] != r.store.LogDir() || calls[0].Args[1] != "" {
		t.Errorf("calls %v", calls)
	}
	r.fake.Fail("OpenPath", errors.New("marker"))
	wantError(t, r.editor("POST", "/admin/log/open", ""), http.StatusInternalServerError, "failed", "The log couldn't be opened")
	wantError(t, serve(r.admin, adminRequest("POST", "/admin/log/open", "")), http.StatusUnauthorized, "auth", "")
}

// The page for phones is tried at the address a phone would use, and only this
// program's own answer counts.
func TestPageCheck(t *testing.T) {
	var (
		at    atomic.Pointer[string]
		atErr error
	)
	own := newOwn(t, lanIP)
	private := &fakePrivate{}
	r := newRig(t, withOwn(own), func(d *Deps) {
		d.Private = private
		d.PhoneAt = func() (string, error) {
			if atErr != nil {
				return "", atErr
			}
			return *at.Load(), nil
		}
	})
	pass := r.clocked()
	check := func(what, url string, want model.HelpPage) {
		t.Helper()
		at.Store(&url)
		pass()
		view, _ := r.told()
		if view.Page != want {
			t.Errorf("%s: %+v, want %+v", what, view.Page, want)
		}
	}
	failed := func(message string) model.HelpPage { return model.HelpPage{Message: message} }
	ok := model.HelpPage{OK: true}
	ping := func(inst string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, model.PingResponse{OK: true, Inst: inst})
		})
	}
	serving := func(h http.Handler) string {
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return s.URL
	}

	// The program's own phone server answers, and nothing is noted of it.
	real := server(t, r.phone)
	check("the program", real.URL, ok)
	if got := r.arrivals(); len(got) != 0 {
		t.Errorf("noted: %+v", got)
	}
	check("another program", serving(ping("another")), failed(msgOtherOne))
	check("no answer of the kind", serving(http.NotFoundHandler()), failed(msgOtherOne))
	check("a page", serving(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "<!doctype html>")
	})), failed(msgOtherOne))
	var followed atomic.Int32
	target := serving(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		followed.Add(1)
		ping(r.store.Inst()).ServeHTTP(w, req)
	}))
	check("a redirect", serving(http.RedirectHandler(target+"/ping", http.StatusFound)), failed(msgOtherOne))
	if followed.Load() != 0 {
		t.Error("the redirect was followed")
	}
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	check("nothing there", "http://"+closed.Addr().String(), failed(msgNoAnswer))
	release := make(chan struct{})
	slow := serving(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(func() { close(release) }) // before the server is closed
	start := time.Now()
	check("too slow", slow, failed(msgNoAnswer))
	if took := time.Since(start); took < pageLimit || took > pageLimit+30*time.Second {
		t.Errorf("gave up after %v", took)
	}

	// What PhoneAt knows without asking.
	for _, row := range []struct {
		err  error
		want model.HelpPage
	}{
		{ErrNoNetwork, failed("Connect this computer to Wi-Fi first")},
		{&PortError{Message: "Port 47800 is in use", Err: errors.New("x")},
			model.HelpPage{Message: "Port 47800 is in use", Cause: "port"}},
		{ErrNotOpen, model.HelpPage{Message: "The page opens when a code is shown", Cause: "closed"}},
		{errors.New("marker 192.168.0.1"), model.HelpPage{}},
	} {
		atErr = row.err
		check(row.err.Error(), "", row.want)
	}
	atErr = nil

	// With the own certificate, the stored one is checked against, and no other.
	encrypted := func(made cert.Made) string {
		certificate, err := made.TLS()
		if err != nil {
			t.Fatal(err)
		}
		s := httptest.NewUnstartedServer(ping(r.store.Inst()))
		s.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}}
		s.Config.ErrorLog = log.New(io.Discard, "", 0)
		s.StartTLS()
		t.Cleanup(s.Close)
		return s.URL
	}
	newCert := func() cert.Made {
		made, err := cert.Make(ownName, netip.MustParseAddr("127.0.0.1"), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return made
	}
	stored, other := newCert(), newCert()
	if err := r.store.SetCertificate(store.Certificate(stored)); err != nil {
		t.Fatal(err)
	}
	own.set("tag")
	check("the stored certificate", encrypted(stored), ok)
	check("another certificate", encrypted(other), failed(msgBadCert))
	unknown := httptest.NewUnstartedServer(ping(r.store.Inst()))
	unknown.Config.ErrorLog = log.New(io.Discard, "", 0)
	unknown.StartTLS()
	t.Cleanup(unknown.Close)
	check("a certificate of nobody known", unknown.URL, failed(msgBadCert))
	// The private connection has a certificate that this computer knows, so the
	// stored one does not count there.
	private.host = "macbook.example-tailnet.ts.net:47802"
	check("private", encrypted(stored), failed(msgBadCert))
}
