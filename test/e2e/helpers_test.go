//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The limits of section 25, "What T1 must do". No test here runs in parallel.
const (
	// patience is for everything that should happen. It only protects against
	// hanging.
	patience = 60 * time.Second
	// noHold bounds a hook that must not be held: holding would take 45 s
	// without a phone and 590 s without an agent, and an unanswered item would
	// stay 45 s.
	noHold = 20 * time.Second
	// streamEnd bounds the end of a revoked phone's stream: the next heartbeat,
	// which would reveal a stream that was not closed, comes after 15 s.
	streamEnd = 10 * time.Second
	// exitLimit bounds the exit after SIGINT: a held approval would otherwise
	// keep the program for 45 s.
	exitLimit = 20 * time.Second
)

// What TestMain builds and writes once for the whole run.
var (
	repo      string // the project's root
	deckBin   string // the program under test
	hookBin   string // cmd/fakehook
	claudeBin string // the script that stands in for Claude Code
)

// claudeScript prints the roster from the file that E2E_ROSTER names, which the
// test edits. Each session it is told to stop, it notes beside that file.
const claudeScript = `#!/bin/sh
case "$1" in
  agents) exec /bin/cat "$E2E_ROSTER" ;;
  --version) echo '0.0.0 (stand-in)' ;;
  stop) echo "$2" >> "$E2E_ROSTER.stopped" ;;
  *) exit 1 ;;
esac
`

func TestMain(m *testing.M) { os.Exit(runTests(m)) }

func runTests(m *testing.M) int {
	tmp, err := os.MkdirTemp("", "deck-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	defer os.RemoveAll(tmp)
	if err := prepare(tmp); err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	return m.Run()
}

// prepare builds both programs, writes the stand-in and runs each once, because
// the first run of a new file can take several seconds on a guarded computer.
func prepare(tmp string) error {
	wd, err := os.Getwd()
	if err != nil {
		return err
	}
	repo = filepath.Dir(filepath.Dir(wd))
	deckBin = filepath.Join(tmp, "deck")
	hookBin = filepath.Join(tmp, "fakehook")
	claudeBin = filepath.Join(tmp, "claude")

	if err := build(deckBin, "./cmd/deck"); err != nil {
		return err
	}
	if err := build(hookBin, "./cmd/fakehook"); err != nil {
		return err
	}
	if err := os.WriteFile(claudeBin, []byte(claudeScript), 0o700); err != nil {
		return err
	}

	home := filepath.Join(tmp, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		return err
	}
	warm := [][]string{
		{claudeBin, "--version"},
		{hookBin, "-command", "true", "-payload", os.DevNull},
		{deckBin, "-dev", "-fake", "-lan=off", "-no-open", "-data", filepath.Join(tmp, "data"), "-version"},
	}
	for _, args := range warm {
		ctx, cancel := context.WithTimeout(context.Background(), patience)
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Env = childEnv(home)
		started := time.Now()
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return fmt.Errorf("first run of %s after %v: %w\n%s", filepath.Base(args[0]), time.Since(started), err, out)
		}
	}
	return nil
}

// build compiles one command as the Makefile builds the program.
func build(out, pkg string) error {
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w", "-o", out, pkg)
	cmd.Dir = repo
	cmd.Env = os.Environ()
	for _, name := range []string{"CGO_CFLAGS", "CGO_LDFLAGS"} {
		if os.Getenv(name) == "" {
			cmd.Env = append(cmd.Env, name+"=-O2 -g -mmacosx-version-min=13.0")
		}
	}
	if text, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s: %w\n%s", pkg, err, text)
	}
	return nil
}

// childEnv is the environment of every started program. The home folder is one
// of the test's own, so nothing of the user's is read or written, and nothing
// of a Claude session around the test leaks in.
func childEnv(home string, extra ...string) []string {
	var env []string
	for _, v := range os.Environ() {
		name, _, _ := strings.Cut(v, "=")
		switch {
		case strings.HasPrefix(name, "CLAUDE"), strings.HasSuffix(strings.ToLower(name), "_proxy"):
		case name == "HOME", name == "ZDOTDIR", name == "XDG_CONFIG_HOME", name == "CURL_HOME", name == "E2E_ROSTER":
		default:
			env = append(env, v)
		}
	}
	return append(append(env, "HOME="+home), extra...)
}

// syncBuffer collects the output of a program while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// process is a started program.
type process struct {
	cmd         *exec.Cmd
	out, errOut syncBuffer
	started     time.Time
	done        chan struct{} // closed once it has ended
	ended       time.Time     // set before done is closed
	err         error         // of Wait; set before done is closed
}

// start runs cmd and collects its output.
func start(t *testing.T, cmd *exec.Cmd) *process {
	t.Helper()
	p := &process{cmd: cmd, done: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = &p.out, &p.errOut
	cmd.WaitDelay = patience
	p.started = time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", filepath.Base(cmd.Path), err)
	}
	go func() {
		p.err = cmd.Wait()
		p.ended = time.Now()
		close(p.done)
	}()
	return p
}

func (p *process) running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// wait reports whether the program ended within limit.
func (p *process) wait(limit time.Duration) bool {
	select {
	case <-p.done:
		return true
	case <-time.After(limit):
		return false
	}
}

// deck is one instance of the program under test, in folders of its own.
type deck struct {
	*process
	data, home, settings, roster string
	port, adminPort              int
	tlsPort, setupPort           int // of the own certificate

	token  string // of the editor's API
	code   string // the sign-in code that was used for it
	gone   bool   // the test has ended it itself
	quiet  bool   // what the program wrote holds a key and is not to be shown
	client phoneHTTP
	flags  []string // further flags of this run
}

var editorLine = regexp.MustCompile(`(?m)^Editor: http://127\.0\.0\.1:(\d+)/#c=([A-Za-z0-9_-]+)\n`)

// args are the flags of every run. They keep the program away from the real
// system, the network, the user's data and the user's Claude settings.
func (d *deck) args() []string {
	return append([]string{
		"-dev", "-fake", "-lan=off", "-no-open",
		"-port", strconv.Itoa(d.port), "-admin-port", strconv.Itoa(d.adminPort),
		"-tls-port", strconv.Itoa(d.tlsPort), "-setup-port", strconv.Itoa(d.setupPort),
		"-data", d.data,
		"-claude", claudeBin,
		"-claude-settings", d.settings,
	}, d.flags...)
}

// command is one run of the program with this instance's flags.
func (d *deck) command() *exec.Cmd {
	cmd := exec.Command(deckBin, d.args()...)
	cmd.Env = childEnv(d.home, "E2E_ROSTER="+d.roster)
	return cmd
}

// startDeck starts the program, waits until it serves and signs in to the
// editor's API. flags are added to those of every run. The program is stopped
// when the test ends.
func startDeck(t *testing.T, flags ...string) *deck {
	t.Helper()
	dir := t.TempDir()
	d := &deck{
		data:     filepath.Join(dir, "data"),
		home:     filepath.Join(dir, "home"),
		settings: filepath.Join(dir, "claude-settings.json"),
		roster:   filepath.Join(dir, "roster.json"),
		client:   newHTTP(),
		flags:    flags,
	}
	if err := os.Mkdir(d.home, 0o700); err != nil {
		t.Fatal(err)
	}
	d.setRoster(t, "[]")
	t.Cleanup(func() { d.cleanup(t) })

	for attempt := 1; ; attempt++ {
		d.port, d.adminPort, d.tlsPort, d.setupPort = freePorts(t)
		d.process = start(t, d.command())
		deadline := time.Now().Add(patience)
		for !editorLine.MatchString(d.out.String()) && d.running() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if m := editorLine.FindStringSubmatch(d.out.String()); m != nil {
			if m[1] != strconv.Itoa(d.adminPort) {
				t.Fatalf("editor on port %s, want %d", m[1], d.adminPort)
			}
			d.code = m[2]
			break
		}
		// Another program may have taken a port between choosing and using it.
		if !d.running() && attempt < 3 && strings.Contains(strings.ToLower(d.errOut.String()), "port ") {
			continue
		}
		if !d.running() {
			d.gone = true
			t.Fatalf("the program ended at start: %v", d.err)
		}
		t.Fatalf("no Editor: line after %v", time.Since(d.started))
	}
	d.token = d.login(t, d.code)
	return d
}

// stop sends SIGINT and fails the test if the program lives exitLimit later.
func (d *deck) stop(t *testing.T) {
	t.Helper()
	d.gone = true
	started := time.Now()
	if err := d.cmd.Process.Signal(os.Interrupt); err != nil && !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("SIGINT: %v", err)
	}
	if !d.wait(exitLimit) {
		t.Errorf("the program still lives %v after SIGINT", time.Since(started))
		d.kill(t)
		return
	}
	took(t, "exit after SIGINT", d.ended.Sub(started), exitLimit)
}

// kill ends the program without giving it a chance to do anything.
func (d *deck) kill(t *testing.T) {
	t.Helper()
	d.gone = true
	if err := d.cmd.Process.Signal(syscall.SIGKILL); err != nil && !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("kill: %v", err)
	}
	if !d.wait(patience) {
		t.Errorf("the program survived SIGKILL")
	}
}

// cleanup stops the program and, after a failure, shows what it wrote.
func (d *deck) cleanup(t *testing.T) {
	if d.process == nil {
		return
	}
	switch {
	case d.running():
		d.stop(t)
	case !d.gone:
		t.Errorf("the program ended by itself: %v", d.err)
	}
	if t.Failed() && !d.quiet {
		log, err := os.ReadFile(filepath.Join(d.data, "logs", "afterf12.log"))
		t.Logf("stderr of the program:\n%s", d.errOut.String())
		t.Logf("afterf12.log (read error: %v):\n%s", err, log)
	}
}

// setRoster replaces what the stand-in prints, in one step.
func (d *deck) setRoster(t *testing.T, json string) {
	t.Helper()
	tmp := d.roster + ".new"
	if err := os.WriteFile(tmp, []byte(json), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, d.roster); err != nil {
		t.Fatal(err)
	}
}

// freePorts returns four loopback ports that nothing uses now: the phone port,
// the editor's, the one with the own certificate and its setup page's.
func freePorts(t *testing.T) (phone, admin, tls, setup int) {
	t.Helper()
	var ports [4]int
	for i := range ports {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close() // all are held, so they differ
		ports[i] = l.Addr().(*net.TCPAddr).Port
	}
	return ports[0], ports[1], ports[2], ports[3]
}

// eventually waits until ok returns true.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	started := time.Now()
	for !ok() {
		if time.Since(started) > patience {
			t.Fatalf("%s: not after %v", what, time.Since(started))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// took logs a measured duration and fails the test if it is over its bound.
func took(t *testing.T, what string, d, bound time.Duration) {
	t.Helper()
	t.Logf("TIME %s: %v (bound %v)", what, d.Round(time.Millisecond), bound)
	if d > bound {
		t.Errorf("%s took %v, more than %v", what, d, bound)
	}
}
