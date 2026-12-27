package httpd

// The script keys with real scripts: what they print (rule 87) and the editor's
// test. Each script is a short command written here; it runs in a temporary
// folder, with an empty temporary folder as the home folder.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/script"
)

// runner runs the script keys and shows on the hub what they print, as the
// program does. The taps of the phone port go to it.
func (r *rig) runner(keys ...script.Key) *script.Runner {
	r.t.Helper()
	var runner *script.Runner
	runner = script.New(script.Options{
		Run: r.macros.RunScript,
		Active: func() bool {
			return slices.ContainsFunc(r.hub.Devices(), func(id string) bool {
				return model.Allows(r.store.May(id), model.MayMacros)
			})
		},
		OnChange: func() {
			items := map[string]model.WidgetView{}
			for id, v := range runner.Views() {
				items[id] = model.WidgetView(v)
			}
			r.hub.SetWidgets(items)
		},
	})
	runner.Set(keys)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()
	r.t.Cleanup(func() {
		cancel()
		<-done
	})
	r.scripts.mu.Lock()
	r.scripts.next = runner
	r.scripts.mu.Unlock()
	return runner
}

// widgetsOf decodes a widgets event.
func widgetsOf(t *testing.T, e event) model.Widgets {
	t.Helper()
	if e.name != model.EvWidgets {
		t.Fatalf("event %s, want %s: %s", e.name, model.EvWidgets, e.data)
	}
	var w model.Widgets
	if err := model.DecodeStrict(strings.NewReader(e.data), &w); err != nil {
		t.Fatal(err)
	}
	if w.Items == nil {
		t.Fatalf("the items are null: %s", e.data)
	}
	return w
}

// Rule 87: what a script prints reaches only phones with macros, also when the
// right is taken away.
func TestRule87(t *testing.T) {
	const mark = "PRINTED-MARK"
	logDuration(t)
	t.Setenv("HOME", t.TempDir())
	r := newRig(t)
	s := server(t, r.phone)
	runs := r.addPhone("Runs", model.MayMacros)
	other := r.addPhone("Other", model.MayKeys, model.MayApprove, model.MaySessions, model.MayRead)
	// The mark is put together by the script, so only its output holds it.
	runner := r.runner(script.Key{ID: "k_script", Dir: t.TempDir(),
		Text: `printf 'PRINTED-%s\n@value 7\n' MARK; printf 'PRINTED-%s\n' MARK >&2`})

	// open returns a new stream and the widgets it starts with.
	open := func(d device) (*stream, event) {
		t.Helper()
		st := openStream(t, s, d)
		for range 4 {
			st.next(t)
		}
		return st, st.next(t)
	}
	// shown reads until the key shows the output of a run that ended after
	// since, and returns that event.
	shown := func(st *stream, since int64) model.Widgets {
		t.Helper()
		for {
			e := st.next(t)
			if e.name != model.EvWidgets {
				continue
			}
			w := widgetsOf(t, e)
			if v := w.Items["k_script"]; v.At > since && !v.Running {
				if !slices.Equal(v.Lines, model.List[string]{mark}) || v.Value == nil || *v.Value != 7 {
					t.Fatalf("shown: %s", e.data)
				}
				return w
			}
		}
	}
	// nothing reads up to the revision and checks that no event had an item.
	nothing := func(who string, st *stream, rev int) {
		t.Helper()
		for {
			e := st.next(t)
			if e.name != model.EvWidgets {
				continue
			}
			w := widgetsOf(t, e)
			if len(w.Items) != 0 || strings.Contains(e.data, mark) {
				t.Errorf("%s was sent %s", who, e.data)
			}
			if w.Rev >= rev {
				return
			}
		}
	}
	empty := func(who string, e event) {
		t.Helper()
		if w := widgetsOf(t, e); len(w.Items) != 0 {
			t.Errorf("%s starts with %s", who, e.data)
		}
	}

	seen, _ := open(runs)
	unseen, first := open(other)
	empty("the stream without macros", first)

	wantForbidden(t, r.post(other, "/api/press", `{"rid":"o","keyId":"k_script","held":true}`))
	wantOK(t, r.post(runs, "/api/press", `{"rid":"r","keyId":"k_script","held":false}`))
	ran := shown(seen, 0)
	nothing("the phone without macros", unseen, ran.Rev)

	// Streams that start now.
	if _, e := open(runs); !strings.Contains(e.data, mark) {
		t.Errorf("a new stream with macros: %s", e.data)
	}
	_, e := open(other)
	empty("a new stream without macros", e)
	if strings.Contains(e.data, mark) {
		t.Errorf("a new stream without macros: %s", e.data)
	}

	// Nothing else tells what it printed.
	wantForbidden(t, serve(r.phone, signed(other, "GET", "/api/run?id=k_script", "")))
	wantError(t, serve(r.phone, signed(other, "POST", "/admin/script/test", `{"script":"date"}`)),
		http.StatusNotFound, "notfound", "")

	// The rights change on streams that stay open: they are read at each
	// sending.
	at := ran.Items["k_script"].At
	for id, may := range map[string]model.List[string]{
		runs.id:  {model.MayKeys},
		other.id: {model.MayMacros},
	} {
		if _, err := r.store.SetDeviceMay(id, may); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(2 * time.Millisecond) // so that the next run ends later
	if started, known := runner.Press("k_script"); !started || !known {
		t.Fatalf("press: %v %v", started, known)
	}
	again := shown(unseen, at)
	nothing("the phone whose right was taken", seen, again.Rev)

	// Taken in the editor: the stream ends, and the next one gets nothing.
	wantOK(t, r.editor("PATCH", "/admin/devices/"+other.id, `{"may":["keys"]}`))
	if !unseen.ended(10 * time.Second) {
		t.Error("the stream is still open after the change")
	}
	_, e = open(other)
	empty("after the editor took the right", e)

	if strings.Contains(r.log.String(), mark) {
		t.Errorf("the log holds the output: %s", r.log)
	}
}

// testScript sends the editor's test and returns the answer.
func (r *rig) testScript(text, project string) *httptest.ResponseRecorder {
	r.t.Helper()
	body, err := json.Marshal(scriptTest{Script: text, Project: project})
	if err != nil {
		r.t.Fatal(err)
	}
	return r.editor("POST", "/admin/script/test", string(body))
}

func TestScriptTestRoute(t *testing.T) {
	logDuration(t)
	t.Setenv("HOME", t.TempDir())
	r := newRig(t)
	ran := func(text string) scriptTested {
		t.Helper()
		w := r.testScript(text, "web")
		wantOK(t, w)
		return decode[scriptTested](t, w)
	}
	exit := func(got scriptTested, want int) {
		t.Helper()
		if got.ExitCode == nil || *got.ExitCode != want {
			t.Errorf("exit code %v, want %d", got.ExitCode, want)
		}
	}

	// No phone is connected, and none is needed.
	before := time.Now().UnixMilli()
	got := ran(`printf '  MARK-42%%\n@value 42\n@state ok\n'; echo MARK-oops >&2`)
	exit(got, 0)
	if v := got.View; !slices.Equal(v.Lines, model.List[string]{"MARK-42%"}) || v.Value == nil || *v.Value != 42 ||
		v.State != "ok" || v.Error != "" || v.At < before || v.Running {
		t.Errorf("view = %+v", v)
	}
	if !slices.Equal(got.Out, model.List[string]{"  MARK-42%", "@value 42", "@state ok"}) ||
		!slices.Equal(got.Err, model.List[string]{"MARK-oops"}) {
		t.Errorf("out %q, err %q", got.Out, got.Err)
	}

	// As a tap, in the project's folder.
	config, _ := r.store.Config()
	folder, err := filepath.EvalSymlinks(config.Projects[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	got = ran(`echo "$DECK_PRESSED $DECK_PROJECT_NAME"; pwd -P`)
	if !slices.Equal(got.Out, model.List[string]{"1 " + config.Projects[0].Name, folder}) {
		t.Errorf("out = %q", got.Out)
	}

	got = ran(`echo MARK-partial; exit 3`)
	exit(got, 3)
	if v := got.View; v.Error != "Exit code 3" || len(v.Lines) != 0 || v.At != 0 ||
		!slices.Equal(got.Out, model.List[string]{"MARK-partial"}) {
		t.Errorf("failed: %+v", got)
	}
	if got = ran(`kill -TERM $$`); got.ExitCode != nil || got.View.Error != "Didn't work" {
		t.Errorf("ended by a signal: %+v", got)
	}
	got = ran(`true`)
	if !slices.Equal(got.View.Lines, model.List[string]{"Done"}) || got.Out == nil || got.Err == nil {
		t.Errorf("nothing printed: %+v", got)
	}

	// At most 200 lines of each output.
	got = ran(`for i in {1..250}; do echo $i; echo e$i >&2; done`)
	if len(got.Out) != 200 || got.Out[0] != "1" || got.Out[199] != "200" ||
		len(got.Err) != 200 || got.Err[199] != "e200" {
		t.Errorf("%d and %d lines", len(got.Out), len(got.Err))
	}

	// Hidden characters are written out, in both outputs and on the key.
	got = ran(`printf 'a\342\200\256b\n'; printf 'c\342\200\213d\n' >&2`)
	if !slices.Equal(got.Out, model.List[string]{`a\u202Eb`}) || !slices.Equal(got.Err, model.List[string]{`c\u200Bd`}) ||
		!slices.Equal(got.View.Lines, model.List[string]{`a\u202Eb`}) {
		t.Errorf("hidden: %+v", got)
	}

	// A folder that is gone: it doesn't start, and the key would say why.
	config, rev := r.store.Config()
	config.Projects[0].Path = filepath.Join(t.TempDir(), "gone")
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	if got = ran(`true`); got.ExitCode != nil || got.View.Error == "" || got.View.At != 0 || got.Out == nil {
		t.Errorf("no folder: %+v", got)
	}

	// What is refused runs nothing.
	for _, text := range []string{"", strings.Repeat("é", 10001)} {
		wantError(t, r.testScript(text, ""), http.StatusBadRequest, "invalid", "Enter a script")
	}
	wantError(t, r.testScript("true", "nope"), http.StatusNotFound, "notfound", "This project no longer exists")
	wantError(t, r.editor("POST", "/admin/script/test", `{"script":"true","dir":"/"}`),
		http.StatusBadRequest, "invalid", "")
	wantError(t, serve(r.admin, adminRequest("POST", "/admin/script/test", `{"script":"true"}`)),
		http.StatusUnauthorized, "auth", "")

	if strings.Contains(r.log.String(), "MARK-") {
		t.Errorf("the log holds a script or what it printed: %s", r.log)
	}
}

// Without a project a test runs in the home folder, and with the program's own
// function if it gives one.
func TestScriptTestHomeFolder(t *testing.T) {
	logDuration(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	engine := macro.New(macro.Env{Home: home}, nil)
	t.Cleanup(engine.Stop)
	r := newRig(t, func(d *Deps) { d.RunScript = engine.RunScript })
	w := r.testScript(strings.Repeat(" ", 9990)+"pwd -P", "")
	wantOK(t, w)
	if got := decode[scriptTested](t, w); !slices.Equal(got.Out, model.List[string]{home}) {
		t.Errorf("%+v", got)
	}
}

func TestScriptTestOneAtATime(t *testing.T) {
	entered, release := make(chan struct{}, 4), make(chan struct{})
	r := newRig(t, func(d *Deps) {
		d.RunScript = func(context.Context, macro.Script) (macro.Output, error) {
			entered <- struct{}{}
			<-release
			return macro.Output{}, nil
		}
	})
	body := `{"script":"true"}`
	first := make(chan int)
	token := r.token()
	req := adminRequest("POST", "/admin/script/test", body)
	req.Header.Set("Authorization", "Bearer "+token)
	go func() { first <- serve(r.admin, req).Code }()
	select {
	case <-entered:
	case <-time.After(time.Minute):
		t.Fatal("the test did not start")
	}
	wantError(t, r.editor("POST", "/admin/script/test", body),
		http.StatusConflict, "conflict", "A test is still running")
	close(release)
	if code := <-first; code != http.StatusOK {
		t.Errorf("the first test: %d", code)
	}
	wantOK(t, r.editor("POST", "/admin/script/test", body))
}

// A test ends when the editor's request does, with what it started.
func TestScriptTestEndsWithTheRequest(t *testing.T) {
	logDuration(t)
	t.Setenv("HOME", t.TempDir())
	r := newRig(t)
	s := server(t, r.admin)
	pidFile := filepath.Join(t.TempDir(), "pid")
	body, err := json.Marshal(scriptTest{Project: "web",
		Script: "trap '' TERM; echo $$ > " + pidFile + ".new; /bin/mv " + pidFile + ".new " + pidFile + "; exec /bin/sleep 60"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", s.URL+"/admin/script/test", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+r.token())
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		if resp, err := s.Client().Do(req); err == nil {
			data, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Errorf("the test was answered: %s %s", resp.Status, data)
		}
	}()
	var pid int
	for end := time.Now().Add(time.Minute); pid == 0; time.Sleep(10 * time.Millisecond) {
		if data, err := os.ReadFile(pidFile); err == nil {
			if pid, err = strconv.Atoi(strings.TrimSpace(string(data))); err != nil {
				t.Fatal(err)
			}
		}
		if time.Now().After(end) {
			t.Fatal("the script did not start")
		}
	}
	cancel()
	<-answered
	// The bound is what is checked: the script's own limit would end it after
	// 30 s.
	for end := time.Now().Add(20 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the script still runs after the request was dropped")
		}
	}
	// And the next test is taken.
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		w := r.testScript("true", "web")
		if w.Code == http.StatusOK {
			break
		}
		if w.Code != http.StatusConflict || time.Now().After(end) {
			t.Fatalf("the next test: %d %s", w.Code, w.Body)
		}
	}
}
