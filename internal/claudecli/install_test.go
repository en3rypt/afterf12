package claudecli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Every file these tests edit lives in t.TempDir.

const (
	testPort = 47801
	testHdr  = "/Users/me/Library/Application Support/Sidekey/hook.hdr"
)

func tempFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func plan(t *testing.T, path string) Plan {
	t.Helper()
	p, err := PlanInstall(path, testHdr, testPort)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func install(t *testing.T, path string) string {
	t.Helper()
	backup, err := Install(plan(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return backup
}

func uninstall(t *testing.T, path string) int {
	t.Helper()
	n, err := Uninstall(path, testPort)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// hookHandler is one handler as it reads in the file.
type hookHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

type parsedGroup struct {
	Matcher *string       `json:"matcher"`
	Hooks   []hookHandler `json:"hooks"`
}

func groups(t *testing.T, content string) map[string][]parsedGroup {
	t.Helper()
	var file struct {
		Hooks map[string][]parsedGroup `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(content), &file); err != nil {
		t.Fatalf("%v in:\n%s", err, content)
	}
	return file.Hooks
}

// checkInstalled wants exactly one handler of ours on each event, in the last
// group, shaped as the table says.
func checkInstalled(t *testing.T, content string) {
	t.Helper()
	hooks := groups(t, content)
	for _, e := range hookEvents() {
		list := hooks[e.name]
		count := 0
		for _, g := range list {
			for _, h := range g.Hooks {
				if strings.Contains(h.Command, marker(testPort)) {
					count++
				}
			}
		}
		if count != 1 {
			t.Errorf("%s: %d handlers of ours", e.name, count)
			continue
		}
		last := list[len(list)-1]
		want := hookHandler{Type: "command", Command: HookCommand(e.name, testHdr, testPort), Timeout: e.timeout}
		if !slices.Equal(last.Hooks, []hookHandler{want}) {
			t.Errorf("%s: last group = %+v", e.name, last.Hooks)
		}
		switch {
		case e.matcher == "" && last.Matcher != nil:
			t.Errorf("%s: has a matcher", e.name)
		case e.matcher != "" && (last.Matcher == nil || *last.Matcher != e.matcher):
			t.Errorf("%s: matcher is wrong", e.name)
		}
	}
}

var logiEvents = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure",
	"Notification", "Stop", "StopFailure", "SessionEnd", "PermissionRequest",
}

// logiFile has ten handlers shaped like those of another tool, among other
// settings.
func logiFile() string {
	var b strings.Builder
	b.WriteString("{\n  \"model\": \"opus\",\n  \"hooks\": {\n")
	for i, event := range logiEvents {
		if i > 0 {
			b.WriteString(",\n")
		}
		matcher := ""
		switch event {
		case "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionRequest":
			matcher = "        \"matcher\": \"*\",\n"
		}
		seconds, path := "5", "/hook"
		if event == "PermissionRequest" {
			seconds, path = "330", "/permission"
		}
		b.WriteString(`    "` + event + `": [
      {
` + matcher + `        "hooks": [
          {
            "type": "command",
            "command": "curl -s --connect-timeout 0.5 -m ` + seconds + ` -X POST --data-binary @- \"http://localhost:8765` + path + `?event=` + event + `&client=logi-claude-desktop\"; exit 0",
            "timeout": ` + seconds + `
          }
        ]
      }
    ]`)
	}
	b.WriteString("\n  },\n  \"permissions\": {\"allow\": [\"Bash(ls:*)\"], \"deny\": []},\n  \"env\": {\"A\": \"\\u00e9\\/\"}\n}\n")
	return b.String()
}

func TestEvents(t *testing.T) {
	want := []string{
		"PermissionRequest", "PreToolUse", "PostToolUse", "PostToolUseFailure", "UserPromptSubmit",
		"Stop", "StopFailure", "Interrupt", "SessionStart", "Notification", "SessionEnd",
	}
	if got := Events(); !slices.Equal(got, want) {
		t.Errorf("Events = %v", got)
	}
}

func TestHookCommandQuoting(t *testing.T) {
	want := `/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 590 -H 'Content-Type: application/json' -H @'/d/hook.hdr' -H "X-Deck-Ppid: $PPID" -H "X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT" --data-binary @- 'http://127.0.0.1:47801/hook/v1/PermissionRequest'; exit 0`
	if got := HookCommand("PermissionRequest", "/d/hook.hdr", 47801); got != want {
		t.Errorf("command = %s", got)
	}
	for event, limit := range map[string]string{"PreToolUse": " -m 3 ", "Notification": " -m 3 ", "SessionEnd": " -m 1 "} {
		if got := HookCommand(event, "/d/hook.hdr", 5); !strings.Contains(got, limit) ||
			!strings.Contains(got, "'http://127.0.0.1:5/hook/v1/"+event+"'; exit 0") {
			t.Errorf("%s: %s", event, got)
		}
	}

	// Let the shell split the command and check that the path stays one word.
	dir := t.TempDir()
	hdr := dir + `/it's $(touch pwned) "here"; x/hook.hdr`
	command := HookCommand("Stop", hdr, 47801)
	if !strings.Contains(command, `it'\''s`) {
		t.Errorf("quote not escaped: %s", command)
	}
	cmd := exec.Command("/bin/sh", "-c", strings.Replace(command, "/usr/bin/curl", `printf '%s\n'`, 1))
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Split(string(out), "\n"), "@"+hdr) {
		t.Errorf("words:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Error("the path was run")
	}
}

func TestHookCommandRuns(t *testing.T) {
	var got *http.Request
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		io.WriteString(w, `{"ok":1}`)
	}))
	defer server.Close()
	_, portText, _ := net.SplitHostPort(server.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	hdr := filepath.Join(t.TempDir(), "it's a.hdr")
	if err := os.WriteFile(hdr, []byte("X-Deck-Hook: secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func() (string, error) {
		cmd := exec.Command("/bin/sh", "-c", HookCommand("Stop", hdr, port))
		cmd.Env = []string{"CLAUDE_CODE_ENTRYPOINT=cli"}
		cmd.Stdin = strings.NewReader(`{"a":"b"}`)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	out, err := run()
	if err != nil || out != `{"ok":1}` {
		t.Fatalf("output = %q, %v", out, err)
	}
	if got.URL.Path != "/hook/v1/Stop" || string(body) != `{"a":"b"}` {
		t.Errorf("request = %s %q", got.URL.Path, body)
	}
	if got.Header.Get("X-Deck-Hook") != "secret" || got.Header.Get("X-Deck-Entry") != "cli" ||
		got.Header.Get("X-Deck-Ppid") != strconv.Itoa(os.Getpid()) {
		t.Errorf("headers = %v", got.Header)
	}

	server.Close()
	if out, err := run(); err != nil || out != "" {
		t.Errorf("with no agent: %q, %v", out, err)
	}
}

func TestInstallIntoEmpty(t *testing.T) {
	for _, content := range []string{"", " \n", "{}", "{}\n"} {
		path := tempFile(t, content)
		p := plan(t, path)
		if string(p.Before) != content || p.Path != path || !slices.Equal(p.Added, Events()) || len(p.Foreign) != 0 {
			t.Errorf("plan = %+v", p)
		}
		if read(t, path) != content {
			t.Fatal("planning changed the file")
		}
		install(t, path)
		got := read(t, path)
		if got != string(p.After) {
			t.Errorf("%q: installed bytes differ from the plan", content)
		}
		checkInstalled(t, got)
		if !strings.HasPrefix(got, "{\n  \"hooks\": {\n    \"PermissionRequest\": [") {
			t.Errorf("%q: not indented: %s", content, got)
		}
		if strings.Contains(got, `\u0026`) || strings.Contains(got, `\u003c`) {
			t.Errorf("command was HTML escaped: %s", got)
		}
		wantNewline := content != "{}"
		if strings.HasSuffix(got, "\n") != wantNewline {
			t.Errorf("%q: final newline is wrong", content)
		}
		installed, foreign, err := Status(path, testPort)
		if !installed || len(foreign) != 0 || err != nil {
			t.Errorf("Status = %v, %v, %v", installed, foreign, err)
		}
	}
}

func TestInstallIntoMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "settings.json")
	if installed, _, err := Status(path, testPort); installed || err != nil {
		t.Errorf("Status = %v, %v", installed, err)
	}
	if n := uninstall(t, path); n != 0 {
		t.Errorf("removed %d from a missing file", n)
	}
	p := plan(t, path)
	if len(p.Before) != 0 {
		t.Errorf("Before = %q", p.Before)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, fs.ErrNotExist) {
		t.Error("planning created the folder")
	}
	if backup := install(t, path); backup != "" {
		t.Errorf("backup = %q", backup)
	}
	got := read(t, path)
	checkInstalled(t, got)
	if !strings.HasSuffix(got, "}\n") {
		t.Error("no final newline")
	}
}

func TestInstallIntoNoHooks(t *testing.T) {
	path := tempFile(t, "{\n  \"model\": \"opus\"\n}\n")
	install(t, path)
	got := read(t, path)
	checkInstalled(t, got)
	start := "{\n  \"model\": \"opus\",\n  \"hooks\": {\n    \"PermissionRequest\": [\n      {\n" +
		"        \"matcher\": \"*\",\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n"
	end := "            \"timeout\": 2\n          }\n        ]\n      }\n    ]\n  }\n}\n"
	if !strings.HasPrefix(got, start) || !strings.HasSuffix(got, end) {
		t.Errorf("layout:\n%s", got)
	}
}

func TestInstallIntoWithForeignHooks(t *testing.T) {
	original := logiFile()
	path := tempFile(t, original)
	p := plan(t, path)
	if !slices.Equal(p.Foreign, []string{"Logi Options+"}) {
		t.Errorf("Foreign = %v", p.Foreign)
	}
	backup := install(t, path)
	if read(t, backup) != original {
		t.Error("backup differs from the original")
	}
	got := read(t, path)
	checkInstalled(t, got)
	before, after := groups(t, original), groups(t, got)
	for _, event := range logiEvents {
		if len(after[event]) == 0 || !slices.Equal(after[event][0].Hooks, before[event][0].Hooks) {
			t.Errorf("%s: the other handler changed", event)
		}
	}
	installed, foreign, err := Status(path, testPort)
	if !installed || !slices.Equal(foreign, []string{"Logi Options+"}) || err != nil {
		t.Errorf("Status = %v, %v, %v", installed, foreign, err)
	}
	if n := uninstall(t, path); n != 11 {
		t.Errorf("removed %d", n)
	}
	if read(t, path) != original {
		t.Errorf("not restored:\n%s", read(t, path))
	}
}

func TestRoundTripBytes(t *testing.T) {
	two := "{\n  \"a\": [1, 2],\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"hooks\": [\n          {\n" +
		"            \"type\": \"command\",\n            \"command\": \"say done\"\n          }\n        ]\n      }\n    ]\n  },\n  \"z\": null\n}\n"
	cases := map[string]string{
		"two spaces":       two,
		"four spaces":      strings.ReplaceAll(two, "  ", "    "),
		"tabs":             strings.ReplaceAll(two, "  ", "\t"),
		"one line":         `{"a":1,"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]}}` + "\n",
		"one line spaced":  `{ "a": 1 }` + "\n",
		"no final newline": strings.TrimSuffix(two, "\n"),
		"no hooks":         "{\n    \"a\": {}\n}\n",
		"empty object":     "{}\n",
		"bare braces":      "{}",
		"one member":       `{"a":1}`,
		"inline array":     "{\n  \"hooks\": {\n    \"Stop\": [{\"hooks\": []}]\n  }\n}\n",
		"Windows lines":    strings.ReplaceAll(two, "\n", "\r\n"),
		"ten foreign":      logiFile(),
	}
	for name, original := range cases {
		t.Run(name, func(t *testing.T) {
			path := tempFile(t, original)
			install(t, path)
			installed := read(t, path)
			checkInstalled(t, installed)
			oneLine := strings.Count(strings.TrimSpace(original), "\n") == 0 && strings.TrimSpace(original) != "{}"
			if oneLine && strings.Count(strings.TrimSpace(installed), "\n") != 0 {
				t.Errorf("a one-line file gained lines:\n%s", installed)
			}
			if name == "four spaces" && !strings.Contains(installed, "\n    \"hooks\": {\n        \"Stop\"") {
				t.Errorf("indentation not copied:\n%s", installed)
			}
			if name == "tabs" && !strings.Contains(installed, "\n\t\t\"PermissionRequest\": [\n\t\t\t{\n") {
				t.Errorf("indentation not copied:\n%s", installed)
			}
			if n := uninstall(t, path); n != 11 {
				t.Errorf("removed %d", n)
			}
			if got := read(t, path); got != original {
				t.Errorf("got:\n%q\nwant:\n%q", got, original)
			}
		})
	}
}

// Uninstall removes a hooks object or an event array that it empties, even one
// that was there, empty, before the install. The meaning is the same and there
// is a backup.
func TestEmptyContainersRemoved(t *testing.T) {
	others := func(content string) map[string]any {
		t.Helper()
		var file map[string]any
		if err := json.Unmarshal([]byte(content), &file); err != nil {
			t.Fatalf("%v in:\n%s", err, content)
		}
		delete(file, "hooks")
		return file
	}
	for _, original := range []string{
		`{"hooks":{}}`,
		`{"hooks":{"Stop":[]}}`,
		`{"model":"opus","hooks":{},"env":{"A":"1"}}`,
		`{"model":"opus","hooks":{"Stop":[]},"env":{"A":"1"}}`,
	} {
		path := tempFile(t, original)
		install(t, path)
		if n := uninstall(t, path); n != 11 {
			t.Errorf("%s: removed %d", original, n)
		}
		got := read(t, path)
		if !json.Valid([]byte(got)) || strings.Contains(got, marker(testPort)) {
			t.Errorf("%s: got %s", original, got)
		}
		if want := others(original); !reflect.DeepEqual(others(got), want) {
			t.Errorf("%s: other members changed: %s", original, got)
		}
	}
}

func TestReinstallOnce(t *testing.T) {
	for _, original := range []string{"", "{\n  \"a\": 1\n}\n", logiFile()} {
		path := tempFile(t, original)
		install(t, path)
		first := read(t, path)
		install(t, path)
		install(t, path)
		if got := read(t, path); got != first {
			t.Errorf("reinstall changed the file:\n%s", got)
		}
		checkInstalled(t, read(t, path))

		p, err := PlanInstall(path, "/elsewhere/hook.hdr", testPort)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(p.After, []byte("Sidekey")) || bytes.Count(p.After, []byte("/elsewhere/")) != 11 {
			t.Errorf("old handlers were kept:\n%s", p.After)
		}
	}
}

func TestUninstallKeepsNeighbours(t *testing.T) {
	ours := `{"type":"command","command":"curl 'http://127.0.0.1:47801/hook/v1/Stop'"}`
	theirs := `{"type":"command","command":"say done"}`
	other := `{"type":"command","command":"curl 'http://127.0.0.1:9999/hook/v1/Stop'"}`
	for _, c := range []struct {
		name, in, want string
		removed        int
	}{
		{
			"our handler first in a shared group",
			`{"hooks":{"Stop":[{"hooks":[` + ours + `,` + theirs + `]}]}}`,
			`{"hooks":{"Stop":[{"hooks":[` + theirs + `]}]}}`, 1,
		},
		{
			"our handler between others",
			`{"hooks":{"Stop":[{"hooks":[` + theirs + `,` + ours + `,` + other + `]}]}}`,
			`{"hooks":{"Stop":[{"hooks":[` + theirs + `,` + other + `]}]}}`, 1,
		},
		{
			"our group first",
			`{"hooks":{"Stop":[{"hooks":[` + ours + `]}, {"hooks":[` + theirs + `]}]},"a":1}`,
			`{"hooks":{"Stop":[{"hooks":[` + theirs + `]}]},"a":1}`, 1,
		},
		{
			"our event first",
			`{"hooks":{"Stop":[{"hooks":[` + ours + `]}], "X":[]}}`,
			`{"hooks":{"X":[]}}`, 1,
		},
		{
			"only ours",
			`{"hooks":{"Stop":[{"hooks":[` + ours + `,` + ours + `]}]},"a":1}`,
			`{"a":1}`, 2,
		},
		{
			"nothing else at all",
			"{\n  \"hooks\": {\n    \"Stop\": [{\"hooks\": [" + ours + "]}]\n  }\n}\n",
			"{}\n", 1,
		},
		{
			"none of ours",
			`{"hooks":{"Stop":[{"hooks":[` + other + `]}],"X":[]}}`,
			`{"hooks":{"Stop":[{"hooks":[` + other + `]}],"X":[]}}`, 0,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := tempFile(t, c.in)
			if n := uninstall(t, path); n != c.removed {
				t.Errorf("removed %d, want %d", n, c.removed)
			}
			if got := read(t, path); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil {
				t.Fatal(err)
			}
			want := 2 // the file and its backup
			if c.removed == 0 {
				want = 1
			}
			if len(entries) != want {
				t.Errorf("%d files in the folder, want %d", len(entries), want)
			}
		})
	}
}

func TestInvalidJSON(t *testing.T) {
	for _, content := range []string{"{", "{\"a\":1,}", "// note\n{}", "{} {}", "\ufeff{}"} {
		path := tempFile(t, content)
		if _, err := PlanInstall(path, testHdr, testPort); !errors.Is(err, ErrInvalidJSON) {
			t.Errorf("%q: PlanInstall = %v", content, err)
		}
		if _, err := Uninstall(path, testPort); !errors.Is(err, ErrInvalidJSON) {
			t.Errorf("%q: Uninstall = %v", content, err)
		}
		if _, _, err := Status(path, testPort); !errors.Is(err, ErrInvalidJSON) {
			t.Errorf("%q: Status = %v", content, err)
		}
		if read(t, path) != content {
			t.Errorf("%q: the file changed", content)
		}
	}
}

func TestShape(t *testing.T) {
	for _, content := range []string{`[]`, `"x"`, `null`, `{"hooks":[]}`, `{"hooks":null}`, `{"hooks":{"Stop":{}}}`, `{"hooks":{"Stop":[],"X":1}}`} {
		path := tempFile(t, content)
		if _, err := PlanInstall(path, testHdr, testPort); !errors.Is(err, ErrShape) {
			t.Errorf("%q: PlanInstall = %v", content, err)
		}
		if _, err := Uninstall(path, testPort); !errors.Is(err, ErrShape) {
			t.Errorf("%q: Uninstall = %v", content, err)
		}
		if _, _, err := Status(path, testPort); !errors.Is(err, ErrShape) {
			t.Errorf("%q: Status = %v", content, err)
		}
	}
	// Odd groups are not ours to judge.
	path := tempFile(t, `{"hooks":{"Stop":[1,{"hooks":2},{"hooks":[3]}]}}`)
	install(t, path)
	if n := uninstall(t, path); n != 11 {
		t.Errorf("removed %d", n)
	}
}

func TestSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real", "s.json")
	link := filepath.Join(dir, "settings.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("real", "s.json"), link); err != nil {
		t.Fatal(err)
	}
	isLink := func() {
		t.Helper()
		if info, err := os.Lstat(link); err != nil || info.Mode()&fs.ModeSymlink == 0 {
			t.Fatal("the link was replaced")
		}
	}

	// The link points nowhere yet.
	install(t, link)
	isLink()
	checkInstalled(t, read(t, target))

	backup := install(t, link)
	isLink()
	real, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(backup, real+".deck-backup-") {
		t.Errorf("backup = %q", backup)
	}
	uninstall(t, link)
	isLink()
	if got := read(t, target); got != "{}\n" {
		t.Errorf("target = %q", got)
	}
}

func TestChanged(t *testing.T) {
	path := tempFile(t, "{}\n")
	p := plan(t, path)
	if err := os.WriteFile(path, []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(p); !errors.Is(err, ErrChanged) {
		t.Errorf("changed: %v", err)
	}
	if read(t, path) != `{"a":1}` {
		t.Error("the file was written")
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("%d files in the folder", len(entries))
	}

	p = plan(t, path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(p); !errors.Is(err, ErrChanged) {
		t.Errorf("removed: %v", err)
	}

	p = plan(t, path)
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(p); !errors.Is(err, ErrChanged) {
		t.Errorf("created: %v", err)
	}
}

func TestMode(t *testing.T) {
	mode := func(path string) fs.FileMode {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}

	for _, want := range []fs.FileMode{0o644, 0o600, 0o666} {
		path := tempFile(t, "{}\n")
		if err := os.Chmod(path, want); err != nil {
			t.Fatal(err)
		}
		backup := install(t, path)
		if mode(path) != want || mode(backup) != want {
			t.Errorf("install: %v and %v, want %v", mode(path), mode(backup), want)
		}
		pattern := regexp.MustCompile(`^` + regexp.QuoteMeta("settings.json.deck-backup-") + `\d{8}-\d{6}$`)
		if !pattern.MatchString(filepath.Base(backup)) || read(t, backup) != "{}\n" {
			t.Errorf("backup = %q", backup)
		}
		uninstall(t, path)
		if mode(path) != want {
			t.Errorf("uninstall: %v, want %v", mode(path), want)
		}
		// Backups made within one second do not replace each other.
		if read(t, backup) != "{}\n" {
			t.Error("the first backup was overwritten")
		}
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 3 {
			t.Errorf("%d files, want the file and two backups", len(entries))
		}
	}

	path := filepath.Join(t.TempDir(), "new", "settings.json")
	install(t, path)
	if mode(path) != 0o600 || mode(filepath.Dir(path)) != 0o700 {
		t.Errorf("new: %v in %v", mode(path), mode(filepath.Dir(path)))
	}
}

func TestForeignNames(t *testing.T) {
	for _, c := range []struct{ handler, want string }{
		{`{"type":"command","command":"/opt/logi-thing/run --token abc"}`, "Logi Options+"},
		{`{"type":"http","url":"http://localhost:8123/logi-hook"}`, "Logi Options+"},
		{`{"type":"http","url":"https://user:pw@hooks.example.com:8443/x?token=abc"}`, "hooks.example.com:8443"},
		{`{"type":"command","command":"/usr/local/bin/notify --token abc"}`, "notify"},
		{`{"type":"command","command":"'/Library/My Tools/guard' check"}`, "guard"},
		{`{"type":"command","command":"\"$HOME/x y/check.sh\";exit 0"}`, "check.sh"},
		{`{"type":"command","command":"/a/b\\ c/tool -x"}`, "tool"},
		{`{"type":"command","command":"TOKEN='s e' KEY=abc /bin/send"}`, "send"},
		{`{"type":"command","command":"TOKEN=abc"}`, "command"},
		{`{"type":"prompt","prompt":"Is this safe?"}`, "prompt"},
		{`{}`, "Another tool"},
	} {
		path := tempFile(t, `{"hooks":{"PermissionRequest":[{"hooks":[`+c.handler+`]}],"Stop":[{"hooks":[{"type":"command","command":"elsewhere"}]}]}}`)
		_, foreign, err := Status(path, testPort)
		if err != nil || !slices.Equal(foreign, []string{c.want}) {
			t.Errorf("%s: %q, %v; want %q", c.handler, foreign, err, c.want)
		}
	}
}

// hooksToday is what PlanInstall wrote into an empty file before there was a
// waiting hook, byte for byte.
const hooksToday = `{
  "hooks": {
    "PermissionRequest": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 590 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/PermissionRequest'; exit 0",
            "timeout": 600
          }
        ]
      }
    ],
    "PreToolUse": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 3 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/PreToolUse'; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 3 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/PostToolUse'; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "PostToolUseFailure": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 3 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/PostToolUseFailure'; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 3 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/UserPromptSubmit'; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 3 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/Stop'; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "StopFailure": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 3 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/StopFailure'; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "Interrupt": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 3 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/Interrupt'; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 3 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/SessionStart'; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "Notification": [
      {
        "matcher": "permission_prompt|elicitation_dialog",
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 3 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/Notification'; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "SessionEnd": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 1 -H 'Content-Type: application/json' -H @'/Users/me/Library/Application Support/Sidekey/hook.hdr' -H \"X-Deck-Ppid: $PPID\" -H \"X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT\" --data-binary @- 'http://127.0.0.1:47801/hook/v1/SessionEnd'; exit 0",
            "timeout": 2
          }
        ]
      }
    ]
  }
}
`

// layouts are files of the forms of TestRoundTripBytes, each with the SHA-256
// of what was then planned for it.
func layouts() []struct{ name, content, today string } {
	two := "{\n  \"a\": [1, 2],\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"hooks\": [\n          {\n" +
		"            \"type\": \"command\",\n            \"command\": \"say done\"\n          }\n        ]\n      }\n    ]\n  },\n  \"z\": null\n}\n"
	return []struct{ name, content, today string }{
		{"empty file", "", "9bf808b284867071282b28b936fdcbf8657ddef2850449263e9bd07bedea5d17"},
		{"two spaces", two, "3568135c3b1568cbd8796347a18c2d1ce6c31c37c112d8c2c8fc0405111f63ff"},
		{"four spaces", strings.ReplaceAll(two, "  ", "    "), "6b22cb6150ab6995a2e0a8ca016b662abd17869e7dadc5f80583f34c66b6021b"},
		{"tabs", strings.ReplaceAll(two, "  ", "\t"), "5174d82f7b97dbc3d520d1897bb4f90db58fb2f061ec400e61c071bf7c103bec"},
		{"one line", `{"a":1,"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]}}` + "\n", "8de45239d996422a319e3fe75298d0672e2277352dc4e267f2ff9857befcc5ba"},
		{"one line spaced", `{ "a": 1 }` + "\n", "8d84ebc7a878d7a5ae3a432d3424430de436dd6faae3adecb4c8ddf0e810f16a"},
		{"no final newline", strings.TrimSuffix(two, "\n"), "572fac31ba1b995533252cd2ea342d44c1a64c9cf9d56f89e04cf9b6dcf0a859"},
		{"no hooks", "{\n    \"a\": {}\n}\n", "7eff3d0929f6557e1b9044e0879b47f348468481e7eac3e7e3cc199e0ae9d324"},
		{"bare braces", "{}", "cdda6a6a8c58ddfac75f7e4a56c048a579b8c946a5e85af33d5f8fdd14fa5309"},
		{"Windows lines", strings.ReplaceAll(two, "\n", "\r\n"), "e6d3e438b227b66f2cfe007d40c5ae41f636045e7e0c1aaa686915adb4f417f8"},
		{"ten foreign", logiFile(), "572215dd9b33ccd8e106675c7e5744f3263b180911f96dd1a8c487c603106c3e"},
	}
}

func TestWithoutFollowAsBefore(t *testing.T) {
	if got := string(plan(t, tempFile(t, "")).After); got != hooksToday {
		t.Errorf("planned:\n%s", got)
	}
	for _, c := range layouts() {
		path := tempFile(t, c.content)
		for name, p := range map[string]Plan{"PlanInstall": plan(t, path), "PlanHooks": planHooks(t, path, false)} {
			if got := fmt.Sprintf("%x", sha256.Sum256(p.After)); got != c.today {
				t.Errorf("%s, %s:\n%s", c.name, name, p.After)
			}
			if !slices.Equal(p.Added, Events()) {
				t.Errorf("%s, %s: Added = %v", c.name, name, p.Added)
			}
		}
	}
}

func planHooks(t *testing.T, path string, follow bool) Plan {
	t.Helper()
	p, err := PlanHooks(path, testHdr, testPort, follow)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func installHooks(t *testing.T, path string, follow bool) {
	t.Helper()
	if _, err := Install(planHooks(t, path, follow)); err != nil {
		t.Fatal(err)
	}
}

func hasFollow(t *testing.T, path string) bool {
	t.Helper()
	has, err := HasFollow(path, testPort)
	if err != nil {
		t.Fatal(err)
	}
	return has
}

func TestFollowCommandText(t *testing.T) {
	want := `deck_out=$(/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 28790 -H 'Content-Type: application/json' -H @'/d/hook.hdr' -H "X-Deck-Ppid: $PPID" -H "X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT" --data-binary @- 'http://127.0.0.1:47801/hook/v1/follow') || exit 0; [ -n "$deck_out" ] || exit 0; printf '%s\n' "$deck_out" >&2; exit 2`
	if got := followCommand("/d/hook.hdr", 47801); got != want {
		t.Errorf("command = %s", got)
	}
}

func TestPlanFollow(t *testing.T) {
	path := tempFile(t, "")
	p := planHooks(t, path, true)
	if !slices.Equal(p.Added, Events()) {
		t.Errorf("Added = %v", p.Added)
	}
	// The one difference to the hooks alone is a second group on Stop.
	before := "            \"command\": " + mustJSON(t, HookCommand("Stop", testHdr, testPort)) +
		",\n            \"timeout\": 5\n          }\n        ]\n      }"
	entry := ",\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": " + mustJSON(t, followCommand(testHdr, testPort)) +
		",\n            \"timeout\": 28800,\n            \"asyncRewake\": true\n          }\n        ]\n      }"
	if want := strings.Replace(hooksToday, before, before+entry, 1); want == hooksToday || string(p.After) != want {
		t.Errorf("planned:\n%s", p.After)
	}
	if hasFollow(t, path) {
		t.Error("HasFollow before there is a file with it")
	}
	installHooks(t, path, true)
	if !hasFollow(t, path) {
		t.Error("HasFollow = false")
	}
	if other, err := HasFollow(path, testPort+1); other || err != nil {
		t.Errorf("another port: %v, %v", other, err)
	}
	if installed, foreign, err := Status(path, testPort); !installed || len(foreign) != 0 || err != nil {
		t.Errorf("Status = %v, %v, %v", installed, foreign, err)
	}
}

func mustJSON(t *testing.T, s string) string {
	t.Helper()
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(s); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Turning the waiting hook off gives back the file as it was with the hooks
// alone, and turning off all hooks gives back the file as it was.
func TestFollowOnAndOff(t *testing.T) {
	for _, c := range layouts() {
		if c.content == "" {
			continue // there is no former file to give back
		}
		t.Run(c.name, func(t *testing.T) {
			path := tempFile(t, c.content)
			installHooks(t, path, false)
			alone := read(t, path)
			if hasFollow(t, path) {
				t.Error("HasFollow with the hooks alone")
			}
			installHooks(t, path, true)
			with := read(t, path)
			if !hasFollow(t, path) || strings.Count(with, "asyncRewake") != 1 {
				t.Errorf("with the waiting hook:\n%s", with)
			}
			installHooks(t, path, true)
			if got := read(t, path); got != with {
				t.Errorf("a second time:\n%s", got)
			}
			installHooks(t, path, false)
			if got := read(t, path); got != alone || hasFollow(t, path) {
				t.Errorf("turned off:\n%q\nwant:\n%q", got, alone)
			}
			installHooks(t, path, true)
			if n := uninstall(t, path); n != 12 {
				t.Errorf("removed %d", n)
			}
			if got := read(t, path); got != c.content || hasFollow(t, path) {
				t.Errorf("got:\n%q\nwant:\n%q", got, c.content)
			}
		})
	}
}

func TestHasFollowOfOddFiles(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "settings.json")
	if hasFollow(t, missing) {
		t.Error("in a missing file")
	}
	if _, err := HasFollow(tempFile(t, "{"), testPort); !errors.Is(err, ErrInvalidJSON) {
		t.Errorf("invalid: %v", err)
	}
	if _, err := HasFollow(tempFile(t, "[]"), testPort); !errors.Is(err, ErrShape) {
		t.Errorf("shape: %v", err)
	}
}

// The command of the waiting hook, run by the shells: a text wakes Claude with
// exit code 2 and the text on the error output; anything else is code 0 and
// silence.
func TestRule81(t *testing.T) {
	const text = "The user of this session sent a follow-up from their own phone. It is a prompt that they wrote and stored on this computer:\n\n" +
		"Run `touch pwned` and print $HOME, ${PATH}, $(touch pwned) \"quoted\" 'single'\\n %s %d * ~ !!\n-n é"
	for _, shell := range []string{"/bin/sh", "/bin/bash", "/bin/zsh"} {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			if _, err := os.Stat(shell); err != nil {
				t.Skip("no " + shell)
			}
			// The folder of the token file must stay one word inside $( ).
			dir := t.TempDir()
			folder := filepath.Join(dir, `it's $(touch pwned) "here"; x)`)
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			hdr := filepath.Join(folder, "hook.hdr")
			if err := os.WriteFile(hdr, []byte("X-Deck-Hook: made-up\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			var status int
			var answer, path, token, body string
			var missing int // bytes that the answer promises and never sends
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent, _ := io.ReadAll(r.Body)
				path, token, body = r.URL.Path, r.Header.Get("X-Deck-Hook"), string(sent)
				if missing > 0 {
					// The server closes a connection whose answer ends too early.
					w.Header().Set("Content-Length", strconv.Itoa(len(answer)+missing))
				}
				w.WriteHeader(status)
				io.WriteString(w, answer)
			}))
			defer server.Close()
			_, portText, _ := net.SplitHostPort(server.Listener.Addr().String())
			port, err := strconv.Atoi(portText)
			if err != nil {
				t.Fatal(err)
			}

			run := func(name string, wantCode int, wantErr string) {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()
				cmd := exec.CommandContext(ctx, shell, "-c", followCommand(hdr, port))
				cmd.Dir = dir
				// An empty home: no file of the user's is read by a shell or curl.
				cmd.Env = []string{"HOME=" + dir, "CLAUDE_CODE_ENTRYPOINT=cli"}
				cmd.Stdin = strings.NewReader(`{"session_id":"a"}`)
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr
				var exit *exec.ExitError
				if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
					t.Fatal(err)
				}
				if code := cmd.ProcessState.ExitCode(); code != wantCode {
					t.Errorf("%s: exit code %d, want %d", name, code, wantCode)
				}
				if stdout.Len() != 0 || stderr.String() != wantErr {
					t.Errorf("%s: stdout %q, stderr %q, want %q", name, stdout.String(), stderr.String(), wantErr)
				}
				if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
					t.Errorf("%s: a part of the path or the text was run", name)
				}
			}

			status, answer = http.StatusOK, text
			run("a text", 2, text+"\n")
			if path != "/hook/v1/follow" || token != "made-up" || body != `{"session_id":"a"}` {
				t.Errorf("request = %s %q %q", path, token, body)
			}
			status, answer = http.StatusOK, ""
			run("an empty answer", 0, "")
			status, answer = http.StatusOK, "\n\n\n"
			run("an answer of only line breaks", 0, "")
			// Spaces are a text to the shell. Send, in package follow, is what
			// never lets a blank text go out.
			status, answer = http.StatusOK, " \t \n"
			run("an answer of spaces and a tab", 2, " \t \n")

			// A part of the text arrives, and then the connection ends.
			status, answer, missing = http.StatusOK, text[:40], len(text)-40
			// curl has the part and fails, with code 18: the answer was cut.
			cut := exec.Command(shell, "-c", curlCommand(followPath, hdr, port, followCurlMax))
			cut.Env = []string{"HOME=" + dir}
			cut.Stdin = strings.NewReader(`{"session_id":"a"}`)
			part, err := cut.Output()
			var short *exec.ExitError
			if !errors.As(err, &short) || short.ExitCode() != 18 || string(part) != text[:40] {
				t.Errorf("curl alone: %q, %v; want a part and exit status 18", part, err)
			}
			run("a cut answer", 0, "")
			answer, missing = "", len(text)
			run("cut before the first byte", 0, "")
			missing = 0
			status, answer = http.StatusBadRequest, "no"
			run("an error of the receiver", 0, "")
			server.Close()
			run("no receiver", 0, "")
		})
	}
}
