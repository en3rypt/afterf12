package claudecli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A slow machine must not cut a stand-in off.
func TestMain(m *testing.M) {
	rosterLimit, versionLimit, stopLimit, backgroundLimit = time.Minute, time.Minute, time.Minute, time.Minute
	os.Exit(m.Run())
}

// logDuration prints how long a test that runs a script took, if it fails.
func logDuration(t *testing.T) {
	start := time.Now()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("took %v", time.Since(start))
		}
	})
}

// fakeClaude writes a shell script that stands in for claude. In the script
// $dir is a folder where it can leave notes for the test.
func fakeClaude(t *testing.T, body string) (c *CLI, dir string) {
	t.Helper()
	logDuration(t)
	dir = t.TempDir()
	bin := filepath.Join(dir, "claude")
	script := "#!/bin/sh\ndir='" + dir + "'\n" + body + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return New(bin, "/usr/bin:/bin", time.Now), dir
}

const record = `printf '%s\n' "$@" > "$dir/args"
pwd -P > "$dir/cwd"
env > "$dir/env"
`

func note(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func ran(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "args"))
	return err == nil
}

func sameDir(t *testing.T, a, b string) {
	t.Helper()
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA != nil || errB != nil || !os.SameFile(ia, ib) {
		t.Errorf("folder = %q, want %q", a, b)
	}
}

func TestFind(t *testing.T) {
	root := t.TempDir()
	onPath := filepath.Join(root, "bin", "claude")
	inHome := filepath.Join(root, "home", ".local", "bin", "claude")
	notExec := filepath.Join(root, "plain", "claude")
	for file, mode := range map[string]os.FileMode{onPath: 0o700, inHome: 0o700, notExec: 0o600} {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	home := filepath.Join(root, "home")
	path := filepath.Dir(notExec) + ":" + filepath.Dir(onPath)
	if got := Find(path, home); got != onPath {
		t.Errorf("on PATH: %q", got)
	}
	if got := Find(filepath.Dir(notExec), home); got != inHome {
		t.Errorf("in home: %q", got)
	}
	if got := Find(filepath.Dir(notExec), ""); got != "" {
		t.Errorf("none: %q", got)
	}
}

func TestVersion(t *testing.T) {
	c, dir := fakeClaude(t, record+`echo '2.1.358 (Claude Code)'`)
	got, err := c.Version(t.Context())
	if err != nil || got != "2.1.358" {
		t.Fatalf("Version = %q, %v", got, err)
	}
	if args := note(t, dir, "args"); args != "--version\n" {
		t.Errorf("args = %q", args)
	}
	if _, err := New("", "", time.Now).Version(t.Context()); !errors.Is(err, ErrNotFound) {
		t.Errorf("no program: %v", err)
	}
}

func TestRoster(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv("DECK_KEPT", "yes")
	c, dir := fakeClaude(t, record+`cat <<'EOF'
[{"pid":12,"id":"ab12cd34","cwd":"/w","kind":"background","startedAt":1798200000000,
  "sessionId":"s1","name":"web","status":"busy","state":"working","waitingFor":"input"}]
EOF`)
	got, err := c.Roster(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{{
		PID: 12, ID: "ab12cd34", Cwd: "/w", Kind: "background", StartedAt: 1798200000000,
		SessionID: "s1", Name: "web", Status: "busy", State: "working", WaitingFor: "input",
	}}
	if !slices.Equal(got, want) {
		t.Errorf("Roster = %+v", got)
	}
	if args := note(t, dir, "args"); args != "agents\n--json\n--all\n" {
		t.Errorf("args = %q", args)
	}
	sameDir(t, strings.TrimSpace(note(t, dir, "cwd")), os.TempDir())
	env := strings.Split(note(t, dir, "env"), "\n")
	for _, v := range env {
		if strings.HasPrefix(v, "CLAUDE") {
			t.Errorf("environment has %q", v)
		}
	}
	for _, v := range []string{"PATH=/usr/bin:/bin", "DECK_KEPT=yes"} {
		if !slices.Contains(env, v) {
			t.Errorf("environment lacks %q", v)
		}
	}
}

func TestRosterOddShapes(t *testing.T) {
	c, _ := fakeClaude(t, `cat <<'EOF'
[{"sessionId":"a","extra":{"x":1}},
 {"sessionId":"bad","pid":"twelve"},
 {"name":"no session"},
 null, 5, "text", [],
 {"sessionId":"b"}]
EOF`)
	got, err := c.Roster(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []Entry{{SessionID: "a"}, {SessionID: "b"}}) {
		t.Errorf("Roster = %+v", got)
	}
}

func TestRosterNotArray(t *testing.T) {
	for name, body := range map[string]string{
		"object":  `echo '{"sessions":[]}'`,
		"null":    `echo null`,
		"nothing": `true`,
		"words":   `echo 'Please log in'`,
		"cut off": `echo '[{"sessionId":"a"}'`,
		"failure": `echo '[]'; exit 1`,
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := fakeClaude(t, body)
			if got, err := c.Roster(t.Context()); err == nil {
				t.Errorf("no error, got %+v", got)
			}
		})
	}
}

func TestStopRejectsBadID(t *testing.T) {
	c, dir := fakeClaude(t, record)
	for _, id := range []string{"", "abc", "ABCD1234", "ab12-cd34", "--all", "ab12cd34; touch x", "abcdefgh123456789"} {
		if err := c.Stop(t.Context(), id); err == nil {
			t.Errorf("Stop(%q) succeeded", id)
		}
	}
	if ran(dir) {
		t.Fatal("claude ran for a bad ID")
	}
	if err := c.Stop(t.Context(), "ab12cd34"); err != nil {
		t.Fatal(err)
	}
	if args := note(t, dir, "args"); args != "stop\nab12cd34\n" {
		t.Errorf("args = %q", args)
	}
}

func TestStartBackground(t *testing.T) {
	c, dir := fakeClaude(t, record+`echo 'backgrounded · 7f3a9c1b · web'`)
	cwd := t.TempDir()

	if _, err := c.StartBackground(t.Context(), cwd, "web", "--dangerous"); !errors.Is(err, ErrPrompt) {
		t.Errorf("dash prompt: %v", err)
	}
	if ran(dir) {
		t.Fatal("claude ran for a prompt that starts with a dash")
	}
	id, err := c.StartBackground(t.Context(), cwd, "web", "fix the tests; touch x")
	if err != nil || id != "7f3a9c1b" {
		t.Fatalf("StartBackground = %q, %v", id, err)
	}
	if args := note(t, dir, "args"); args != "--bg\n--name\nweb\nfix the tests; touch x\n" {
		t.Errorf("args = %q", args)
	}
	sameDir(t, strings.TrimSpace(note(t, dir, "cwd")), cwd)

	silent, _ := fakeClaude(t, `echo done`)
	if _, err := silent.StartBackground(t.Context(), cwd, "web", "hi"); err == nil {
		t.Error("no ID in the output: no error")
	}
	if _, err := New("", "", time.Now).StartBackground(t.Context(), cwd, "web", "hi"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no program: %v", err)
	}
}

func TestUntrusted(t *testing.T) {
	c, _ := fakeClaude(t, `echo 'This folder is not trusted.' >&2; exit 1`)
	if _, err := c.StartBackground(t.Context(), t.TempDir(), "web", "hi"); !errors.Is(err, ErrUntrusted) {
		t.Errorf("error = %v", err)
	}
}

func TestContextEndsRun(t *testing.T) {
	c, _ := fakeClaude(t, `exec sleep 60`)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Roster(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 30*time.Second {
		t.Errorf("error = %v after %v", err, time.Since(start))
	}
}

func TestChildKeepsOutputOpen(t *testing.T) {
	c, _ := fakeClaude(t, `sleep 3 & echo 'backgrounded · 7f3a9c1b'`)
	id, err := c.StartBackground(t.Context(), t.TempDir(), "web", "hi")
	if err != nil || id != "7f3a9c1b" {
		t.Errorf("StartBackground = %q, %v", id, err)
	}
}
