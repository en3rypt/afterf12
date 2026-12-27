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

type statusCommand struct {
	name, command string
	exit          int
	ownErrors     bool // the shell's own message holds a line number
	// bare: only stdout and the exit code are compared, and which exit code that
	// is, the shell decides.
	bare bool
}

// The commands a user's status line stands for here.
var statusCommands = []statusCommand{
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

// More of what a user's status line may hold, all of them bare.
var moreCommands = []statusCommand{
	{name: "empty", command: ``, bare: true},
	{name: "three spaces", command: `   `, bare: true},
	{name: "only a comment", command: `# only a comment`, bare: true},
	{name: "ends in a backslash", command: `echo a \`, bare: true},
	{name: "backslash on a word", command: `cat\`, bare: true},
	{name: "here-document without its end", command: "cat <<END\nleft open", bare: true},
	{name: "trap", command: `trap 'echo bye' EXIT`, bare: true},
	{name: "trap and exit", command: `trap 'echo bye' EXIT; cat; exit 4`, bare: true},
	{name: "last job", command: `echo "[$!]"; wait; echo waited`, bare: true},
	{name: "own job", command: `sleep 0.1 & wait; echo x`, bare: true},
	{name: "jobs", command: `jobs; echo j`, bare: true},
	{name: "cat twice", command: `cat; cat`, bare: true},
	{name: "brackets and a pipe", command: `(cat) | cat`, bare: true},
	{name: "exec", command: `exec cat`, bare: true},
	{name: "another descriptor", command: `exec 3<&0; cat <&3`, bare: true},
	{name: "last exit code", command: `echo "[$?]"`, bare: true},
	{name: "set -e", command: `set -e; false; echo no`, bare: true},
	{name: "closing brace", command: `}`, bare: true},
	{name: "open if", command: `if true`, bare: true},
	{name: "colon", command: `:`, bare: true},
}

// hostileInput holds what a shell could take for its own.
const hostileInput = `{"a":"$HOME ${PATH} $(echo no) $((1+1)) 'q' \"d\" \\ \\n \$ é ` + "`echo no`" + `"}` +
	"\ndeck_end\n$deck_in\n`echo no`\n  trailing \\\nlast \\"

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
func runIn(t *testing.T, shell, home, command, input string, env ...string) outcome {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), hung)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-c", command)
	cmd.Dir = home
	cmd.Env = append([]string{"PATH=/usr/bin:/bin", "HOME=" + home, "ZDOTDIR=" + home, "COLUMNS=80"}, env...)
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

	// The line breaks at the end of the input do not depend on what our part
	// meets, so all of them are tried with a receiver and none in the other cases.
	noBreak, allBreaks := []string{""}, []string{"", "\n", "\n\n"}
	cases := []struct {
		name, hdr string
		port      int
		ends      []string
	}{
		{"with a receiver", hdr, answeringPort, allBreaks},
		{"no receiver", hdr, gonePort, noBreak},
		{"no token file", filepath.Join(home, "missing.hdr"), answeringPort, noBreak},
		{"a receiver that never answers", hdr, silentPort, noBreak},
	}

	behind := func(command string) []behindOurs {
		var list []behindOurs
		for _, c := range cases {
			list = append(list, behindOurs{c.name, wrapped(t, command, c.hdr, c.port), c.ends})
		}
		return list
	}
	onceWithReceiver := func(command string) []behindOurs {
		return []behindOurs{{"with a receiver", wrapped(t, command, hdr, answeringPort), noBreak}}
	}
	input := statusInputs()[0]
	all := slices.Concat(statusCommands, moreCommands)
	for _, c := range all {
		with := behind(c.command)
		for _, shell := range shells(t) {
			t.Run(filepath.Base(shell)+"/"+c.name, func(t *testing.T) {
				sameAsAlone(t, shell, home, c, input, with)
			})
		}
	}

	// An input that holds what a shell could take for its own, for commands that
	// show what they got.
	for _, command := range []string{
		`cat`, `/usr/bin/wc -c`, `read -r l; printf '%s\n' "$l"`, `cat; cat`, `(cat) | cat`, `exec cat`, `exec 3<&0; cat <&3`,
	} {
		c := statusCommand{name: command, command: command}
		with := behind(command)
		for _, shell := range shells(t) {
			t.Run(filepath.Base(shell)+"/hostile input", func(t *testing.T) {
				sameAsAlone(t, shell, home, c, hostileInput, with)
			})
		}
	}

	// A large input and an empty one, once in each shell.
	count := statusCommand{name: "size", command: `/usr/bin/wc -c`}
	counted := onceWithReceiver(count.command)
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell)+"/size", func(t *testing.T) {
			for _, input := range []string{strings.Repeat("x", 400_000), ""} {
				sameAsAlone(t, shell, home, count, input, counted)
			}
		})
	}

	// Shells may keep the new input in a temporary file. Some commands, once each
	// with a receiver, where TMPDIR names a folder that doesn't exist.
	t.Run("no temporary folder", func(t *testing.T) {
		missing := "TMPDIR=" + filepath.Join(home, "no-such-folder")
		ran := 0
		for _, c := range all {
			if !slices.Contains([]string{"cat", "count", "here-document", "trap and exit"}, c.name) {
				continue
			}
			ran++
			with := onceWithReceiver(c.command)
			for _, shell := range shells(t) {
				sameAsAlone(t, shell, home, c, input, with, missing)
			}
		}
		if ran != 4 {
			t.Errorf("%d commands ran, want 4", ran)
		}
	})
}

// behindOurs is a command behind our prefix, what our part meets there, and the
// line breaks at the end of the input it is run with there.
type behindOurs struct {
	name, command string
	ends          []string
}

// sameAsAlone runs c.command alone, with one line break at the end of input, and
// behind our prefix with each of the ends, and compares.
func sameAsAlone(t *testing.T, shell, home string, c statusCommand, input string, with []behindOurs, env ...string) {
	t.Helper()
	plain := runIn(t, shell, home, c.command, input+"\n", env...)
	if !c.bare && plain.exit != c.exit {
		t.Fatalf("%s, %s, plain: %+v", shell, c.name, plain)
	}
	for _, w := range with {
		for _, end := range w.ends {
			got := runIn(t, shell, home, w.command, input+end, env...)
			if c.ownErrors || c.bare {
				got.errOut = plain.errOut
			}
			if got != plain {
				t.Errorf("%s, %s, %s, %q after the input:\n%+v\nplain:\n%+v", shell, c.name, w.name, end, got, plain)
			}
		}
	}
}

// The receiver gets the input, but for line breaks at its end, and the status
// line has ended while it still waits for its answer, also if the old command
// waits for its jobs. The limits of curl are raised here, so that this does not
// depend on how fast the machine is.
func notHeldUp(t *testing.T) {
	home := t.TempDir()
	hdr := filepath.Join(home, "hook.hdr")
	if err := os.WriteFile(hdr, []byte("X-Deck-Hook: "+madeUpToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	silent, port := listen(t)

	// What comes after our part does not change how we send, so one command gets
	// every input, and one that ends early and one that waits get the first.
	commands := []struct {
		command string
		inputs  []string
	}{
		{`cat`, statusInputs()},
		{`exit 3`, statusInputs()[:1]},
		{`wait`, statusInputs()[:1]},
	}
	for _, shell := range shells(t) {
		for _, c := range commands {
			command := wrapped(t, c.command, hdr, port)
			patient := strings.Replace(command, "--connect-timeout 0.5 -m 2 ", "--connect-timeout 50 -m 50 ", 1)
			if patient == command {
				t.Fatal("the limits of curl are not where they were")
			}
			for _, input := range c.inputs {
				runIn(t, shell, home, patient, input)
				received(t, silent, strings.TrimRight(input, "\n"))
				if t.Failed() {
					t.Fatalf("%s, %s", shell, c.command)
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
	// The command of 57.3, word for word.
	w := StatusWrap("/d/hook.hdr", 47801)
	const prefix = `deck_in=$(/bin/cat); ( { printf %s "$deck_in" | /usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 2 -H 'Content-Type: application/json' -H @'/d/hook.hdr' --data-binary @- 'http://127.0.0.1:47801/hook/v1/usage'; } >/dev/null 2>&1 & ); exec <<deck_end; unset deck_in` + "\n$deck_in\ndeck_end\n"
	if w.Prefix != prefix {
		t.Errorf("prefix = %q", w.Prefix)
	}
	if got := w.Address.String(); got != `127\.0\.0\.1:[0-9]+/hook/v1/usage` {
		t.Errorf("address = %q", got)
	}

	for _, hdr := range []string{testHdr, "/d/hook.hdr", `/it's ''/$(x)"; {` + "/hook.hdr", `/a' --x 'b`, "/two\nlines"} {
		for _, port := range []int{1, 47801, 65535} {
			p := StatusWrap(hdr, port).Prefix
			if got := w.Ours.FindString(p + "date"); got != p {
				t.Errorf("Ours in %q: %q", p, got)
			}
		}
	}
	for _, command := range []string{
		"date", "x " + prefix, strings.Replace(prefix, "-m 2", "-m 9", 1), strings.Replace(prefix, " >/dev/null", "", 1),
		strings.Replace(prefix, "'/d/hook.hdr'", "'/d/hook.hdr' -v", 1), HookCommand("Stop", testHdr, testPort),
		strings.Replace(prefix, "\ndeck_end\n", "\n", 1),
		// The form of 55.4, which no copy of the program ever wrote.
		`deck_in=$(/bin/cat; printf x); deck_in=${deck_in%x}; { printf %s "$deck_in" | /usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 2 -H 'Content-Type: application/json' -H @'/d/hook.hdr' --data-binary @- 'http://127.0.0.1:47801/hook/v1/usage'; } >/dev/null 2>&1 & printf %s "$deck_in" | {` + "\n",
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
	if err != nil || p.Path != path || before != "date" || after != StatusWrap(testHdr, testPort).Prefix+"date" {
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
		`{"statusLine":{"type":"command","command":` + strconv.Quote(strings.Replace(prefix, "-m 2", "-m 9", 1)+"date") + `}}`: ErrEdited,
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
