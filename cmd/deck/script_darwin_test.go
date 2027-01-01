package main

// The script keys in the whole program, spec 68. Each script is a short command
// written here; it runs in a temporary folder, with an empty temporary folder as
// the home folder.

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"deck/internal/model"
)

// scriptKeysSaved adds a page with these script keys and a project "scripts" in
// folder to the configuration, and saves it.
func scriptKeysSaved(t *testing.T, g *agent, token, folder string, actions ...model.Action) {
	t.Helper()
	config := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
	config.Config.Projects = append(config.Config.Projects,
		model.Project{ID: "scripts", Name: "Scripts", Path: folder})
	page := model.Page{ID: "scripts", Name: "Scripts", Kind: model.PageKeys}
	for i, a := range actions {
		a.Type, a.Project = model.ActWidgetScript, "scripts"
		page.Keys = append(page.Keys, model.Key{ID: "k_script" + strconv.Itoa(i), Slot: freeSlot(i), W: 1, H: 1,
			Label: "Script", Icon: model.Icon{Type: model.IconAuto}, Action: a})
	}
	config.Config.Profiles[0].Pages = append(config.Config.Profiles[0].Pages, page)
	saveConfig(t, g.editor, token, config)
}

// heard keeps everything a phone's stream is sent. ended is closed with it.
func heard(t *testing.T, p phone) (sent *syncBuffer, ended chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", signature(p.id, p.key, http.MethodGet, "/api/events", ""))
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("stream: %v %+v", err, resp)
	}
	sent, ended = &syncBuffer{}, make(chan struct{})
	go func() {
		defer close(ended)
		defer resp.Body.Close()
		_, _ = io.Copy(sent, resp.Body)
	}()
	return sent, ended
}

// restricted pairs a phone and takes all rights but keys from it.
func restricted(t *testing.T, g *agent, token string) phone {
	t.Helper()
	p := pairPhone(t, g.editor, token)
	status, data := call(t, http.MethodPatch, g.editor+"/admin/devices/"+p.id, `{"may":["keys"]}`,
		"Authorization", "Bearer "+token)
	if status != http.StatusOK {
		t.Fatalf("rights: %d %s", status, data)
	}
	return p
}

// Rule 84: a script runs only as stored on the Mac. It is in no layout, stream
// or log.
func TestRule84(t *testing.T) {
	logDuration(t)
	const script, tested, folderMark, injected = "SCRIPT-MARK", "TEST-MARK", "FOLDER-MARK", "INJECTED-MARK"
	g := startAgent(t)
	token := editorToken(t, g)
	folder := filepath.Join(t.TempDir(), folderMark)
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	full := pairPhone(t, g.editor, token)
	viewer := restricted(t, g, token)
	scriptKeysSaved(t, g, token, folder,
		model.Action{Script: "printf 'OUT-%s\\n' $((40 + 2)) # " + script, Every: 30},
		model.Action{Script: "printf 'TAPPED-%s\\n' $((40 + 3)) # " + script},
		// A script that fails is written into the log, without its text.
		model.Action{Script: "exit 7 # " + script})
	fullSent, fullEnded := heard(t, full)
	viewerSent, viewerEnded := heard(t, viewer)
	has := func(sent *syncBuffer, what, text string) {
		t.Helper()
		eventually(t, what, func() bool { return strings.Contains(sent.String(), text) })
	}
	has(fullSent, "a key that runs by itself", "OUT-42")
	has(viewerSent, "the viewer's first widgets", "event: widgets")

	act(t, full, "/api/press", model.PressRequest{RID: model.NewID("q"), KeyID: "k_script1"})
	has(fullSent, "a tapped key", "TAPPED-43")
	act(t, full, "/api/press", model.PressRequest{RID: model.NewID("q"), KeyID: "k_script2"})
	has(fullSent, "a failed key", "Exit code 7")

	// A phone cannot bring a command of its own.
	body := `{"rid":"inject","keyId":"k_script1","held":false,"script":"echo ` + injected + ` > ran"}`
	status, data := call(t, http.MethodPost, full.base+"/api/press", body,
		"X-Deck-Auth", signature(full.id, full.key, http.MethodPost, "/api/press", body))
	if status != http.StatusBadRequest {
		t.Errorf("a press with a command: %d %s", status, data)
	}
	// The editor's test, which no phone is told of.
	status, data = call(t, http.MethodPost, g.editor+"/admin/script/test",
		`{"script":"printf 'RESULT-%s\\n' $((40 + 4)) # `+tested+`","project":"scripts"}`,
		"Authorization", "Bearer "+token)
	if status != http.StatusOK || !strings.Contains(string(data), "RESULT-44") {
		t.Fatalf("test: %d %s", status, data)
	}

	// A change that both phones are sent comes after all of the above.
	config := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
	config.Config.Profiles[0].Name = "Changed last"
	saveConfig(t, g.editor, token, config)
	has(fullSent, "the last change", "Changed last")
	has(viewerSent, "the last change", "Changed last")
	g.end()
	for _, ended := range []chan struct{}{fullEnded, viewerEnded} {
		select {
		case <-ended:
		case <-time.After(patience):
			t.Fatal("a stream did not end")
		}
	}

	log, err := os.ReadFile(filepath.Join(g.data, "logs", "afterf12.log"))
	if err != nil || !strings.Contains(string(log), "script key failed") {
		t.Fatalf("the log was not looked at: %v", err)
	}
	for _, mark := range []string{script, tested, folderMark, injected, "RESULT-44"} {
		for what, said := range map[string]string{
			"the log": string(log), "stderr": g.stderr.String(), "stdout": g.stdout.String(),
			"the stream": fullSent.String(), "the viewer's stream": viewerSent.String(),
		} {
			if strings.Contains(said, mark) {
				t.Errorf("%s holds %q", what, mark)
			}
		}
	}
	// What a script printed is neither in the log nor with the phone without
	// macros.
	for _, printed := range []string{"OUT-42", "TAPPED-43"} {
		if strings.Contains(string(log), printed) || strings.Contains(viewerSent.String(), printed) {
			t.Errorf("%q reached the log or the viewer", printed)
		}
	}
	if _, err := os.Stat(filepath.Join(folder, "ran")); err == nil {
		t.Error("the phone's command ran")
	}
}

// A key runs by itself only while a phone with macros is connected, and a tap
// says so to the script.
func TestScriptKeyRuns(t *testing.T) {
	logDuration(t)
	g := startAgent(t)
	token := editorToken(t, g)
	folder := t.TempDir()
	full := pairPhone(t, g.editor, token)
	viewer := restricted(t, g, token)
	scriptKeysSaved(t, g, token, folder, model.Action{
		Script: `echo "run $DECK_PRESSED" >> runs; echo "ran $DECK_PRESSED"`, Every: 30})
	runs := func() string {
		data, _ := os.ReadFile(filepath.Join(folder, "runs"))
		return string(data)
	}
	shows := func(s *stream, line string) {
		t.Helper()
		event(t, s, model.EvWidgets, func(w model.Widgets) bool {
			v := w.Items["k_script0"]
			return v.At > 0 && !v.Running && len(v.Lines) == 1 && v.Lines[0] == line
		})
	}

	seen := viewer.stream(t)
	event(t, seen, model.EvWidgets, func(w model.Widgets) bool { return w.Items != nil && len(w.Items) == 0 })
	// Longer than a start takes: that nothing starts cannot be waited for.
	time.Sleep(500 * time.Millisecond)
	if got := runs(); got != "" {
		t.Fatalf("ran without a phone with macros: %q", got)
	}
	answering := full.stream(t)
	shows(answering, "ran")
	if got := runs(); got != "run \n" {
		t.Errorf("runs = %q", got)
	}
	full.press(t, "k_script0")
	shows(answering, "ran 1")
	if got := runs(); got != "run \nrun 1\n" {
		t.Errorf("runs = %q", got)
	}
}

// Quitting ends the runs of the keys and of the editor's test, and waits until
// they have ended.
func TestQuitEndsScripts(t *testing.T) {
	logDuration(t)
	g := startAgent(t)
	token := editorToken(t, g)
	folder := t.TempDir()
	full := pairPhone(t, g.editor, token)
	// It ignores the request to end, so that it is killed 3 s later.
	sleeper := func(name string) string {
		return "trap '' TERM; echo $$ > " + name + ".new; /bin/mv " + name + ".new " + name + "; exec /bin/sleep 60"
	}
	scriptKeysSaved(t, g, token, folder, model.Action{Script: sleeper("key")})
	pid := func(name string) (pid int) {
		t.Helper()
		eventually(t, "the script "+name+" runs", func() bool {
			data, err := os.ReadFile(filepath.Join(folder, name))
			if err == nil {
				pid, err = strconv.Atoi(strings.TrimSpace(string(data)))
			}
			return err == nil
		})
		return pid
	}

	full.press(t, "k_script0")
	ofKey := pid("key")
	answered := make(chan struct{})
	req, err := http.NewRequest(http.MethodPost, g.editor+"/admin/script/test",
		strings.NewReader(mustJSON(t, map[string]string{"script": sleeper("test"), "project": "scripts"})))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	go func() {
		defer close(answered)
		// The connection may be closed before the answer.
		if resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	ofTest := pid("test")

	start := time.Now()
	g.end()
	// The bound is what is checked: the scripts' own limit would end them after
	// 30 s.
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("quitting took %v", took)
	}
	for name, pid := range map[string]int{"key": ofKey, "test": ofTest} {
		if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
			t.Errorf("the script of the %s still runs after the program has stopped: %v", name, err)
		}
	}
	<-answered
}
