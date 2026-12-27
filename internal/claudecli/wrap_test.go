package claudecli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Every file these tests edit lives in t.TempDir, the token is made up, and the
// commands talk only to listeners of this test on 127.0.0.1.

// hung only guards against a test that never ends.
const hung = 60 * time.Second

const madeUpToken = "made-up-token"

// The commands a user's status line stands for here.
var statusCommands = []struct {
	name, command string
	exit          int
	ownErrors     bool // the shell's own message holds a line number
}{
	{name: "cat", command: `cat`},
	{name: "count", command: `/usr/bin/wc -c`},
	{name: "variable", command: `input=$(cat); echo "$input" | tr a b`},
	{name: "comment at the end", command: `cat # the status line`},
	{name: "exit", command: `exit 3`, exit: 3},
	{name: "read", command: `read -r l; echo "$l"`},
	{name: "failure", command: `echo one; false`, exit: 1},
	{name: "awk", command: `awk '{print $0}'`},
	{name: "here-document", command: "cat <<END\ncolumns $COLUMNS\nEND"},
	{name: "standard error", command: `echo "$COLUMNS $0 $#" >&2`},
	{name: "missing command", command: `deck-no-such-command || echo fallback`, ownErrors: true},
	// Not one of the eleven: all of the environment, but the name of the last program.
	{name: "environment", command: `env | grep -v '^_=' | sort`},
}

func statusInputs() []string {
	const input = `{"session_id":"s","note":"100% \\n 'q' \"d\" $HOME é"}` + "\n" + `{"a":1}`
	return []string{input, input + "\n", input + "\n\n"}
}

// shells returns the shells of this machine that the commands run in.
func shells(t *testing.T) []string {
	var found []string
	for _, name := range []string{"sh", "bash", "/bin/bash", "zsh"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Logf("no %s on this machine", name)
			continue
		}
		if !slices.Contains(found, path) {
			found = append(found, path)
		}
	}
	return found
}

type outcome struct {
	out, errOut string
	exit        int
}

// runIn runs command as Claude Code would: with the input on a pipe, waiting
// until the command has ended and nothing holds its output open.
func runIn(t *testing.T, shell, home, command, input string) outcome {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), hung)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-c", command)
	cmd.Dir = home
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "ZDOTDIR=" + home, "COLUMNS=80"}
	cmd.Stdin = strings.NewReader(input)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.WaitDelay = hung
	err := cmd.Run()
	var exit *exec.ExitError
	if ctx.Err() != nil || (err != nil && !errors.As(err, &exit)) {
		t.Fatalf("%s: %v, %v", shell, err, ctx.Err())
	}
	return outcome{out.String(), errOut.String(), cmd.ProcessState.ExitCode()}
}

// wrapped turns a status line with command on in a settings file and returns the
// command Claude Code would then read there.
func wrapped(t *testing.T, command, hdr string, port int) string {
	t.Helper()
	settings, err := json.Marshal(map[string]any{"statusLine": map[string]string{"type": "command", "command": command}})
	if err != nil {
		t.Fatal(err)
	}
	path := tempFile(t, string(settings))
	p, _, _, err := PlanWrap(path, hdr, port)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Install(p); err != nil {
		t.Fatal(err)
	}
	return statusLineCommand(t, read(t, path))
}

func statusLineCommand(t *testing.T, content string) string {
	t.Helper()
	var file struct {
		StatusLine struct{ Command string } `json:"statusLine"`
	}
	if err := json.Unmarshal([]byte(content), &file); err != nil {
		t.Fatal(err)
	}
	return file.StatusLine.Command
}

func listen(t *testing.T) (*net.TCPListener, int) {
	t.Helper()
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, l.Addr().(*net.TCPAddr).Port
}

func TestRule71(t *testing.T) {
	t.Run("not held up", notHeldUp)

	home := t.TempDir()
	hdr := filepath.Join(home, "it's a token.hdr")
	if err := os.WriteFile(hdr, []byte("X-Deck-Hook: "+madeUpToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	answering := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	t.Cleanup(answering.Close)
	answeringPort := answering.Listener.Addr().(*net.TCPAddr).Port
	gone, gonePort := listen(t)
	gone.Close()
	// Connections to it are made by the system and nothing ever reads them.
	_, silentPort := listen(t)

	cases := []struct {
		name, hdr string
		port      int
	}{
		{"with a receiver", hdr, answeringPort},
		{"no receiver", hdr, gonePort},
		{"no token file", filepath.Join(home, "missing.hdr"), answeringPort},
		{"a receiver that never answers", hdr, silentPort},
	}

	for _, shell := range shells(t) {
		for _, c := range statusCommands {
			t.Run(filepath.Base(shell)+"/"+c.name, func(t *testing.T) {
				for _, input := range statusInputs() {
					plain := runIn(t, shell, home, c.command, input)
					if plain.exit != c.exit {
						t.Fatalf("%s, plain: %+v", shell, plain)
					}
					for _, with := range cases {
						got := runIn(t, shell, home, wrapped(t, c.command, with.hdr, with.port), input)
						if c.ownErrors {
							got.errOut = plain.errOut
						}
						if got != plain {
							t.Errorf("%s, %s, input ending %q:\n%+v\nplain:\n%+v", shell, with.name, input[len(input)-3:], got, plain)
						}
					}
				}
			})
		}
	}
}

// The receiver gets the input byte for byte, and the status line has ended while
// it still waits for its answer. The limits of curl are raised here, so that
// this does not depend on how fast the machine is.
func notHeldUp(t *testing.T) {
	home := t.TempDir()
	hdr := filepath.Join(home, "hook.hdr")
	if err := os.WriteFile(hdr, []byte("X-Deck-Hook: "+madeUpToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	silent, port := listen(t)

	for _, shell := range shells(t) {
		for _, c := range statusCommands {
			command := wrapped(t, c.command, hdr, port)
			patient := strings.Replace(command, "--connect-timeout 0.5 -m 2 ", "--connect-timeout 50 -m 50 ", 1)
			if patient == command {
				t.Fatal("the limits of curl are not where they were")
			}
			for _, input := range statusInputs() {
				runIn(t, shell, home, patient, input)
				received(t, silent, input)
				if t.Failed() {
					t.Fatalf("%s, %s", shell, c.name)
				}
			}
		}
	}
}

// received takes the one request from l and checks that its sender still waits.
// It then hangs up, which ends the sender.
func received(t *testing.T, l *net.TCPListener, input string) {
	t.Helper()
	if err := l.SetDeadline(time.Now().Add(hung)); err != nil {
		t.Fatal(err)
	}
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(hung)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	r, err := http.ReadRequest(reader)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != "POST" || r.URL.Path != "/hook/v1/usage" || r.Header.Get("Content-Type") != "application/json" {
		t.Errorf("request: %s %s", r.Method, r.URL.Path)
	}
	if r.Header.Get("X-Deck-Hook") != madeUpToken {
		t.Error("the token did not arrive")
	}
	if string(body) != input {
		t.Errorf("body = %q, want %q", body, input)
	}
	// A sender that had given up would have closed: that reads at once as the
	// end. One that still waits sends nothing more.
	if err := conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.ReadByte(); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the status line was held up by its sender: %v", err)
	}
}

func TestStatusWrap(t *testing.T) {
	// The command of 55.4, word for word.
	w := StatusWrap("/d/hook.hdr", 47801)
	const prefix = `deck_in=$(/bin/cat; printf x); deck_in=${deck_in%x}; { printf %s "$deck_in" | /usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 2 -H 'Content-Type: application/json' -H @'/d/hook.hdr' --data-binary @- 'http://127.0.0.1:47801/hook/v1/usage'; } >/dev/null 2>&1 & printf %s "$deck_in" | {` + "\n"
	if w.Prefix != prefix || w.Suffix != "\n}" {
		t.Errorf("prefix = %q, suffix = %q", w.Prefix, w.Suffix)
	}

	for _, hdr := range []string{testHdr, "/d/hook.hdr", `/it's ''/$(x)"; {` + "/hook.hdr", `/a' --x 'b`, "/two\nlines"} {
		for _, port := range []int{1, 47801, 65535} {
			p := StatusWrap(hdr, port).Prefix
			if got := w.Ours.FindString(p + "date\n}"); got != p {
				t.Errorf("Ours in %q: %q", p, got)
			}
		}
	}
	for _, command := range []string{
		"date", "x " + prefix, strings.Replace(prefix, "-m 2", "-m 9", 1), strings.Replace(prefix, " >/dev/null", "", 1),
		strings.Replace(prefix, "'/d/hook.hdr'", "'/d/hook.hdr' -v", 1), HookCommand("Stop", testHdr, testPort),
	} {
		if w.Ours.MatchString(command) {
			t.Errorf("Ours matches %q", command)
		}
	}

	// Turning on and off through the functions the servers call, beside the hooks.
	const original = "{\n  \"statusLine\": {\n    \"type\": \"command\",\n    \"command\": \"date\",\n    \"padding\": 0\n  }\n}\n"
	path := tempFile(t, original)
	state := func(port int, want string) {
		t.Helper()
		got, exists, err := WrapState(path, testHdr, port)
		if got != want || !exists || err != nil {
			t.Errorf("WrapState = %q, %v, %v; want %q", got, exists, err, want)
		}
	}
	state(testPort, "off")
	p, before, after, err := PlanWrap(path, testHdr, testPort)
	if err != nil || p.Path != path || before != "date" || after != StatusWrap(testHdr, testPort).Prefix+"date\n}" {
		t.Fatalf("PlanWrap = %q, %q, %v", before, after, err)
	}
	if read(t, path) != original {
		t.Fatal("planning wrote the file")
	}
	if _, err := Install(p); err != nil {
		t.Fatal(err)
	}
	state(testPort, "on")
	state(testPort+1, "off")
	install(t, path)
	state(testPort, "on")
	uninstall(t, path)
	for _, want := range []bool{true, false} {
		if removed, err := Unwrap(path, testHdr, testPort); removed != want || err != nil {
			t.Errorf("Unwrap = %v, %v", removed, err)
		}
	}
	if got := read(t, path); got != original {
		t.Errorf("after: %q", got)
	}

	// The reasons to leave a status line alone reach the caller.
	for content, want := range map[string]error{
		`{"statusLine":"date"}`: ErrUnusable,
		`{"statusLine":{"type":"command","command":` + strconv.Quote(prefix+"date") + `}}`: ErrEdited,
	} {
		path := tempFile(t, content)
		if _, _, _, err := PlanWrap(path, "/d/hook.hdr", 47801); !errors.Is(err, want) {
			t.Errorf("%s: PlanWrap = %v", content, err)
		}
		if _, err := Unwrap(path, "/d/hook.hdr", 47801); !errors.Is(err, want) {
			t.Errorf("%s: Unwrap = %v", content, err)
		}
		if read(t, path) != content {
			t.Errorf("%s: the file changed", content)
		}
	}
}
