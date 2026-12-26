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
