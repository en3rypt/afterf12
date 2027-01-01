package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/platform/fake"
)

// snapshot is every file and folder under dir with its mode and content, but for
// the log, which was opened before the settings were read.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || path == filepath.Join(dir, "logs", "afterf12.log") {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		var data []byte
		if !e.IsDir() {
			if data, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		files[strings.TrimPrefix(path, dir)] = info.Mode().String() + " " + string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// A data folder of a newer version is left byte for byte as it was, only the
// editor is served, and it says why.
func TestRule136(t *testing.T) {
	for _, name := range []string{"config.json", "devices.json", "private.json", "certificate.json", "push.json"} {
		t.Run(name, func(t *testing.T) {
			g := startAgent(t)
			data := g.data
			g.end()
			if err := os.WriteFile(filepath.Join(data, name), []byte(`{"version":99}`), 0o600); err != nil {
				t.Fatal(err)
			}
			before := snapshot(t, data)

			tlsPort, setupPort := freePort(t), freePort(t)
			g = startAgentIn(t, data, "-tls-port", strconv.Itoa(tlsPort), "-setup-port", strconv.Itoa(setupPort))
			for _, port := range []int{g.port, tlsPort, setupPort} {
				l, err := listen(loopback, port)
				if err != nil {
					t.Errorf("port %d is open: %v", port, err)
					continue
				}
				l.Close()
			}
			if status, page := call(t, http.MethodGet, g.editor+"/", ""); status != http.StatusOK || len(page) == 0 {
				t.Errorf("the page: %d", status)
			}
			token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
			for _, route := range []string{"GET /admin/config", "PUT /admin/config", "GET /admin/devices",
				"POST /admin/pair", "POST /admin/reset", "DELETE /admin/history", "GET /admin/backup", "POST /admin/quit"} {
				method, path, _ := strings.Cut(route, " ")
				status, body := call(t, method, g.editor+path, `{"rev":1}`, "Authorization", "Bearer "+token)
				if status != http.StatusConflict || !bytes.Contains(body, []byte(`"error":"newer"`)) ||
					!bytes.Contains(body, []byte("made by a newer version of AfterF12")) {
					t.Errorf("%s: %d %s", route, status, body)
				}
			}
			if status, body := call(t, http.MethodPost, g.editor+"/hook/v1/PermissionRequest", "{}"); status != http.StatusNotFound {
				t.Errorf("a hook: %d %s", status, body)
			}

			// A second launch asks this one for the editor, and ends.
			var out, problems syncBuffer
			if code := run(context.Background(), g.args, &out, &problems); code != 0 || out.String() != "" {
				t.Errorf("a second launch: %d %s %s", code, out.String(), problems.String())
			}
			eventually(t, "the editor is shown again", func() bool {
				return len(editorLine.FindAllString(g.stdout.String(), -1)) == 2
			})

			g.end() // the exit code is 0
			if after := snapshot(t, data); !reflect.DeepEqual(after, before) {
				for path := range after {
					if after[path] != before[path] {
						t.Errorf("%s was written", path)
					}
				}
				t.Errorf("the folder holds %d entries, %d before", len(after), len(before))
			}
		})
	}
}

func TestNewerMenu(t *testing.T) {
	want := []platform.MenuItem{
		{ID: menuStatus, Title: "Settings are from a newer version", Disabled: true},
		{ID: menuOpen, Title: "Open editor"},
		{ID: menuQuit, Title: "Quit"},
	}
	if got := newerItems(); !reflect.DeepEqual(got, want) {
		t.Errorf("menu %+v", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &app{opts: options{fake: true, dev: true}, ctx: ctx, quit: cancel,
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	l, err := listen(loopback, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var out syncBuffer
	a.stdout, a.adminPort = &out, portOf(l)
	done := make(chan error, 1)
	go func() { done <- a.runNewer(l, t.TempDir(), "control") }()
	eventually(t, "the editor's address is printed", func() bool { return editorLine.MatchString(out.String()) })
	a.clickNewer(menuOpen)
	a.clickNewer(platform.MenuReopen)
	if n := len(editorLine.FindAllString(out.String(), -1)); n != 3 {
		t.Errorf("the editor was shown %d times", n)
	}
	a.clickNewer(menuQuit)
	if err := <-done; err != nil {
		t.Errorf("runNewer: %v", err)
	}
	if _, ok := a.platform.(*fake.Fake); !ok {
		t.Error("another platform than the made-up one")
	}
	if l, err := listen(loopback, a.adminPort); err != nil {
		t.Errorf("the editor's port is still open: %v", err)
	} else {
		l.Close()
	}
}

// Settings of another version are kept under another name: the program starts
// with the deck of a first start, the phones stay paired, and the first sign-in,
// and no other, says under which name.
func TestRule175(t *testing.T) {
	g := startAgent(t)
	data := g.data
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	first := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config").Config
	paired := pairPhone(t, g.editor, token)
	g.end()

	saved, err := os.ReadFile(filepath.Join(data, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	older := string(saved)
	for old, new := range map[string]string{
		`"version": ` + strconv.Itoa(model.ConfigVersion) + `,`: `"version": 14,`,
		`"keepAwake": true`: `"keepAwake": false`,
	} {
		if !strings.Contains(older, old) {
			t.Fatalf("config.json has no %s", old)
		}
		older = strings.Replace(older, old, new, 1)
	}
	for _, name := range []string{"config.json", "config.json.bak"} {
		if err := os.WriteFile(filepath.Join(data, name), []byte(older), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	g = startAgentIn(t, data)
	login := func(which int) model.LoginResponse {
		t.Helper()
		code := editorLine.FindAllStringSubmatch(g.stdout.String(), -1)[which][3]
		status, body := call(t, http.MethodPost, g.editor+"/admin/login", mustJSON(t, model.LoginRequest{Code: code}))
		var answer model.LoginResponse
		if status != http.StatusOK || json.Unmarshal(body, &answer) != nil {
			t.Fatalf("login: %d %s", status, body)
		}
		return answer
	}
	answer := login(0)
	for _, name := range []string{"config.json", "config.json.bak"} {
		aside, err := filepath.Glob(filepath.Join(data, name+".broken-*"))
		if err != nil || len(aside) != 1 {
			t.Fatalf("kept of %s: %v, %v", name, aside, err)
		}
		if got, err := os.ReadFile(aside[0]); err != nil || string(got) != older {
			t.Errorf("%s is not the file as it was: %v", aside[0], err)
		}
		if name == "config.json" && answer.Kept != filepath.Base(aside[0]) {
			t.Errorf("the first sign-in says %q, the file is %s", answer.Kept, filepath.Base(aside[0]))
		}
	}

	if got := get[model.ConfigEnvelope](t, g.editor, answer.Token, "/admin/config").Config; !reflect.DeepEqual(got, first) {
		t.Errorf("not the deck of a first start: %+v", got)
	}
	devices := get[[]model.DeviceView](t, g.editor, answer.Token, "/admin/devices")
	if len(devices) != 1 || devices[0].ID != paired.id || !reflect.DeepEqual(devices[0].May, model.FullControl()) {
		t.Errorf("the phones: %+v", devices)
	}
	paired.base = g.phoneURL
	paired.stream(t).close() // refused if the phone were no longer paired

	// A second launch asks for the editor, which signs in anew.
	var out, problems syncBuffer
	if code := run(context.Background(), g.args, &out, &problems); code != 0 {
		t.Fatalf("a second launch: %d %s", code, problems.String())
	}
	eventually(t, "the editor is shown again", func() bool {
		return len(editorLine.FindAllString(g.stdout.String(), -1)) == 2
	})
	if got := login(1).Kept; got != "" {
		t.Errorf("the second sign-in says %q", got)
	}
}
