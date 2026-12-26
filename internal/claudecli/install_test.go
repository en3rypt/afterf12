package claudecli

import (
	"bytes"
	"encoding/json"
	"errors"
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
