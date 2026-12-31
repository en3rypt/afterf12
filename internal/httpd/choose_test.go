package httpd

// The window for choosing a folder, and what a failed wait says of the step that
// was left running. No window is ever shown: the platform is the fake, and the
// home folder is the test's own.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
	"deck/internal/platform"
)

const choosePath = "/admin/choose"

// waiting is a platform whose window stays open until the test chooses or the
// request ends.
type waiting struct {
	platform.Platform
	opened chan context.Context
	chosen chan string
}

func (w waiting) ChooseFolder(ctx context.Context) (string, error) {
	w.opened <- ctx
	select {
	case path := <-w.chosen:
		return path, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// A path in the home folder is written with ~/.
func TestChoose(t *testing.T) {
	home := madeUpUser(t)
	r := newRig(t)
	for chosen, want := range map[string]string{
		filepath.Join(home, "Work", "web"): "~/Work/web",
		home:                               "~/",
		home + "-other":                    home + "-other",
		"/Volumes/Work":                    "/Volumes/Work",
		"":                                 "", // given up
	} {
		r.fake.SetFolder(chosen)
		w := r.editor("POST", choosePath, "")
		wantOK(t, w)
		if got := decode[model.ChosenFolder](t, w); got.Path != want {
			t.Errorf("%q: %q, want %q", chosen, got.Path, want)
		}
	}
	r.fake.SetFolder("")
	if got := r.editor("POST", choosePath, "").Body.String(); got != `{"path":""}`+"\n" {
		t.Errorf("given up: %s", got)
	}

	r.fake.Fail("ChooseFolder", platform.ErrUnsupported)
	wantError(t, r.editor("POST", choosePath, ""),
		http.StatusNotImplemented, model.ErrUnsupported, "A folder can't be chosen on this computer")
	r.fake.Fail("ChooseFolder", errors.New("broken"))
	wantError(t, r.editor("POST", choosePath, ""), http.StatusInternalServerError, model.ErrFailed, msgSomething)
}

// Rule 141: the window for choosing a folder is opened only by the editor's
// request for it, one at a time.
func TestRule141(t *testing.T) {
	madeUpUser(t)
	window := waiting{opened: make(chan context.Context, 4), chosen: make(chan string)}
	r := newRig(t, func(d *Deps) {
		window.Platform = d.Platform
		d.Platform = window
	})
	d := r.addDevice("Phone")

	// No phone, no other method and nobody without the token.
	wantError(t, serve(r.admin, adminRequest("POST", choosePath, "")),
		http.StatusUnauthorized, model.ErrAuth, "")
	wantError(t, r.editor("GET", choosePath, ""), http.StatusNotFound, model.ErrNotFound, msgNotFound)
	if w := serve(r.phone, signed(d, "POST", choosePath, "")); w.Code == http.StatusOK {
		t.Errorf("a phone: %d %s", w.Code, w.Body)
	}
	if len(window.opened) != 0 {
		t.Fatal("a window was opened")
	}

	first := make(chan string)
	go func() { first <- r.editor("POST", choosePath, "").Body.String() }()
	ctx := <-window.opened
	// It waits at most five minutes.
	if end, ok := ctx.Deadline(); !ok || time.Until(end) > 5*time.Minute || time.Until(end) < 4*time.Minute {
		t.Errorf("deadline in %v (%v)", time.Until(end), ok)
	}
	wantError(t, r.editor("POST", choosePath, ""),
		http.StatusConflict, model.ErrConflict, "A folder is being chosen already")
	if len(window.opened) != 0 {
		t.Error("a second window was opened")
	}
	window.chosen <- "/Volumes/Work"
	if got := <-first; got != `{"path":"/Volumes/Work"}`+"\n" {
		t.Errorf("the first: %s", got)
	}

	// The page goes: the window is closed, and another can be opened.
	req := adminRequest("POST", choosePath, "")
	gone, leave := context.WithCancel(req.Context()) // which also says where it arrived
	req = req.WithContext(gone)
	req.Header.Set("Authorization", "Bearer "+r.token())
	done := make(chan struct{})
	go func() {
		serve(r.admin, req)
		close(done)
	}()
	ctx = <-window.opened
	leave()
	<-done
	if ctx.Err() == nil {
		t.Error("the window stayed open")
	}
	go func() { first <- r.editor("POST", choosePath, "").Body.String() }()
	<-window.opened
	window.chosen <- ""
	if got := <-first; got != `{"path":""}`+"\n" {
		t.Errorf("after the page went: %s", got)
	}
}

// Rule 140: what a command that was left running printed goes to the editor
// only.
func TestRule140(t *testing.T) {
	if _, err := os.Stat("/bin/zsh"); err != nil {
		t.Skip("commands are run by zsh")
	}
	t.Setenv("ZDOTDIR", t.TempDir())
	r := newRig(t)
	s := server(t, r.phone)
	d := r.addDevice("Phone")
	const marker = "left-marker"
	dir := t.TempDir()
	// A port with nothing behind it.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	// The sleep is short, so that nothing is left behind.
	r.change(func(c *model.Config) {
		c.Macros[1].Project = ""
		c.Macros[1].Steps = model.List[model.Step]{
			{Type: model.StepShell, Script: "echo " + marker + "; exec /bin/sleep 3", Cwd: dir, Detach: true},
			{Type: model.StepWaitPort, Port: port, TimeoutMs: 200},
		}
	})
	st := openStream(t, s, d)
	for range 5 {
		st.next(t)
	}

	w := r.editor("POST", "/admin/macro/run", `{"macroId":"`+testConfig(t).Macros[1].ID+`"}`)
	wantOK(t, w)
	id := decode[model.ActionResponse](t, w).RunID
	var view model.MacroRunView
	for deadline := time.Now().Add(time.Minute); view.Run.Status != model.RunFailed; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the run did not fail")
		}
		w = r.editor("GET", "/admin/macro/run?id="+id, "")
		wantOK(t, w)
		view = decode[model.MacroRunView](t, w)
	}
	if view.Because == nil || view.Because.Step != 1 || len(view.Because.Lines) != 1 || view.Because.Lines[0] != marker {
		t.Errorf("the editor: %s", w.Body)
	}
	if len(view.Steps) != 2 || view.Steps[0].Status != model.RunOK || view.Steps[1].Status != model.RunFailed {
		t.Errorf("steps: %+v", view.Steps)
	}

	w = serve(r.phone, signed(d, "GET", "/api/run?id="+id, ""))
	wantOK(t, w)
	for _, text := range []string{marker, "because", "steps"} {
		if strings.Contains(w.Body.String(), text) {
			t.Errorf("a phone got %q: %s", text, w.Body)
		}
	}
	r.hub.Update(func(state *model.State) { state.Runs = r.macros.Runs() })
	if e := st.next(t); strings.Contains(e.data, marker) {
		t.Errorf("the stream: %s", e.data)
	}
}
