package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/brand"
	"deck/internal/claude"
	"deck/internal/model"
)

// bareApp is the program's parts, connected and with nothing served or polling.
func bareApp(t *testing.T, opts options) *app {
	t.Helper()
	ownHome(t)
	a := &app{
		opts:    opts,
		log:     slog.New(slog.DiscardHandler),
		ctx:     t.Context(),
		changed: make(chan struct{}, 1),
	}
	if _, err := a.open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	a.assemble(t.TempDir())
	t.Cleanup(func() {
		a.macros.Stop()
		if err := a.store.Close(); err != nil {
			t.Error(err)
		}
	})
	return a
}

func TestInstalledByEvent(t *testing.T) {
	// In developer mode the user's settings are never read.
	a := bareApp(t, options{fake: true, dev: true})
	if next := a.pollRoster(t.Context()); next != pollWithoutHooks || a.hub.State().Claude.Installed {
		t.Fatalf("before an event: next poll %v, installed %v", next, a.hub.State().Claude.Installed)
	}

	// A hook of a project's settings calls.
	body := `{"session_id":"sess-1","cwd":"/tmp/web","hook_event_name":"SessionStart"}`
	req := httptest.NewRequest(http.MethodPost, "/hook/v1/SessionStart", strings.NewReader(body))
	a.broker.HandleHook(httptest.NewRecorder(), req, claude.Source, "SessionStart")

	if !a.hub.State().Claude.Installed {
		t.Error("the phones are not told at once")
	}
	// Nothing runs the poller here, so what the hook asked of it is still there.
	select {
	case <-a.poller.hooks:
	default:
		t.Error("the roster is not read after a hook")
	}
	if next := a.pollRoster(t.Context()); next != pollWithHooks || !a.hub.State().Claude.Installed {
		t.Errorf("a poll: next in %v, installed %v", next, a.hub.State().Claude.Installed)
	}
	a.installed.Store(false)
	a.phonesChanged(1)
	if !a.installed.Load() {
		t.Error("a connecting phone forgets the event")
	}
}

func TestRosterRetry(t *testing.T) {
	logDuration(t)
	const answer = `echo '[{"id":"abcd1234","sessionId":"sess-roster","kind":"background","state":"working","name":"nightly build","cwd":"/tmp"}]'`
	for name, c := range map[string]struct {
		body     string // of the script, after it has noted the run
		runs     int
		state    string
		sessions int
	}{
		"fails once":   {`[ "$(wc -l < "$runs")" -gt 1 ] || exit 1` + "\n" + answer, 2, "ok", 1},
		"always fails": {"exit 1", 2, "unavailable", 0},
		"works":        {answer, 1, "ok", 1},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			runs := filepath.Join(dir, "runs")
			bin := filepath.Join(dir, "claude")
			script := "#!/bin/sh\nruns='" + runs + "'\necho run >> \"$runs\"\n" + c.body + "\n"
			if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			a := bareApp(t, options{fake: true, dev: true, claude: bin})
			a.pollRoster(t.Context())
			data, err := os.ReadFile(runs)
			if err != nil || strings.Count(string(data), "\n") != c.runs {
				t.Errorf("runs %q, %v, want %d", data, err, c.runs)
			}
			if got := a.table.RosterState(); got != c.state || len(a.table.View()) != c.sessions {
				t.Errorf("roster %q with %d sessions", got, len(a.table.View()))
			}
		})
	}
}

func TestDevRefusesDataFolder(t *testing.T) {
	home := ownHome(t)
	claudeDir := filepath.Join(home, ".claude")
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // a run that is let through ends at once

	refused := func(data string) {
		t.Helper()
		out, errOut := &syncBuffer{}, &syncBuffer{}
		code := run(ctx, []string{"-dev", "-fake", "-lan=off", "-data", data,
			"-port", strconv.Itoa(freePort(t)), "-admin-port", strconv.Itoa(freePort(t))}, out, errOut)
		want := brand.ID + ": Not available in developer mode\n"
		if code != 2 || errOut.String() != want || out.String() != "" {
			t.Errorf("%s: exit %d, printed %q %q", data, code, out.String(), errOut.String())
		}
	}
	refused(claudeDir)
	refused(filepath.Join(claudeDir, "deck"))
	refused(filepath.Join(home, ".CLAUDE", "deck"))
	if _, err := os.Lstat(claudeDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder was made: %v", err)
	}

	// Through a link, into a folder that is there.
	if err := os.Mkdir(claudeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "alias")
	if err := os.Symlink(claudeDir, alias); err != nil {
		t.Fatal(err)
	}
	refused(filepath.Join(alias, "deck"))
	if entries, err := os.ReadDir(claudeDir); err != nil || len(entries) != 0 {
		t.Errorf("something was made: %v, %v", entries, err)
	}
}

// An open stream does not hold up the end of the program.
// The editor's Quit ends the program as the menu's does, and held approvals go
// back to the computer.
func TestQuitFromEditor(t *testing.T) {
	g := startAgent(t)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	s := pairPhone(t, g.editor, token).stream(t)
	event(t, s, model.EvState, func(model.State) bool { return true })
	hook := askPermission(t, g.editor, g.data, "sess-1", "make deploy")
	event(t, s, model.EvState, func(st model.State) bool {
		return len(st.Sessions) == 1 && st.Sessions[0].Status == model.StApproval
	})

	code, body := call(t, http.MethodPost, g.editor+"/admin/quit", "")
	if code != http.StatusUnauthorized {
		t.Fatalf("without a token: %d %s", code, body)
	}
	select {
	case <-hook.done:
		t.Fatal("the approval was released without a token")
	case code := <-g.exit:
		t.Fatalf("quit without a token, exit %d", code)
	case <-time.After(200 * time.Millisecond):
	}

	code, body = call(t, http.MethodPost, g.editor+"/admin/quit", "", "Authorization", "Bearer "+token)
	if code != http.StatusOK || strings.TrimSpace(string(body)) != `{"status":"ok"}` {
		t.Errorf("quit: %d %s", code, body)
	}
	hook.released(t)
	select {
	case code := <-g.exit:
		g.stopped = true
		if code != 0 {
			t.Errorf("exit code %d: %s", code, g.stderr.String())
		}
	case <-time.After(patience):
		t.Fatal("the program did not stop")
	}
}

func TestStopWithPhone(t *testing.T) {
	// Far longer than stopping may take, so that waiting for the stream shows.
	// Restored once the agent, which is ended first, has stopped.
	old := shutdownWait
	shutdownWait = time.Minute
	t.Cleanup(func() { shutdownWait = old })

	g := startAgent(t)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	s := pairPhone(t, g.editor, token).stream(t)
	event(t, s, model.EvState, func(model.State) bool { return true })
	// A server also waits for a connection that was made and never used.
	http.DefaultClient.CloseIdleConnections()

	before := time.Now()
	g.end()
	if d := time.Since(before); d >= time.Second {
		t.Errorf("stopping took %v", d)
	}
	select {
	case <-s.ended:
	case <-time.After(patience):
		t.Error("the stream stayed open")
	}
}
