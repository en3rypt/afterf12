package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	payload := write("payload.json", `{"a":1}`)
	// The installed command only mentions the address; nothing is sent.
	settings := write("settings.json", `{"hooks":{"Stop":[
		{"hooks":[{"type":"command","command":"echo theirs"}]},
		{"hooks":[{"type":"command","command":"cat; : 'http://127.0.0.1:5/hook/v1/Stop'; exit 0"}]}]}}`)

	for _, c := range []struct {
		name string
		args []string
		code int
		out  string
	}{
		{"command", []string{"-command", "cat", "-payload", payload}, 0, `{"a":1}`},
		{"exit code", []string{"-command", "echo no; exit 7", "-payload", payload}, 7, "no\n"},
		{"settings", []string{"-settings", settings, "-event", "Stop", "-payload", payload}, 0, `{"a":1}`},
		{"no such event", []string{"-settings", settings, "-event", "SessionEnd", "-payload", payload}, 2, ""},
		{"no payload", []string{"-command", "cat"}, 2, ""},
		{"no command", []string{"-payload", payload}, 2, ""},
		{"both ways", []string{"-command", "cat", "-settings", settings, "-event", "Stop", "-payload", payload}, 2, ""},
		{"missing payload", []string{"-command", "cat", "-payload", filepath.Join(dir, "none")}, 2, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out bytes.Buffer
			if code := run(c.args, &out, io.Discard); code != c.code || out.String() != c.out {
				t.Errorf("code %d, output %q", code, out.String())
			}
		})
	}
}

// With -login the command runs in a login shell, which reads the profile of the
// home folder, here one of the test's own.
func TestLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DECK_LOGIN", "")
	for name, content := range map[string]string{".profile": "export DECK_LOGIN=read\n", "payload.json": "{}"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-command", `cat; echo " $DECK_LOGIN"`, "-payload", filepath.Join(home, "payload.json")}
	for _, c := range []struct {
		args []string
		out  string
	}{
		{args, "{} \n"},
		{append([]string{"-login"}, args...), "{} read\n"},
	} {
		var out bytes.Buffer
		if code := run(c.args, &out, io.Discard); code != 0 || out.String() != c.out {
			t.Errorf("%q: code %d, output %q", c.args, code, out.String())
		}
	}
}
