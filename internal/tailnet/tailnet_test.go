package tailnet

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const testName = "mac.tail1234.ts.net"

const (
	runningStatus = `{"BackendState":"Running","Self":{"DNSName":"` + testName + `."},"CertDomains":["` + testName + `"]}`
	oursRules     = `{"TCP":{"47802":{"HTTPS":true}},"Web":{"` + testName + `:47802":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:47800"}}}}}`
)

// The calls as the stand-in records them, one argument to a pair of brackets.
const (
	callStatus = "[status][--json][--peers=false]"
	callRules  = "[serve][status][--json]"
	callOn     = "[serve][--bg][--https=47802][http://127.0.0.1:47800]"
	callOff    = "[serve][--https=47802][off]"
)

// allowedCall is every command the package may run, and nothing else.
var allowedCall = regexp.MustCompile(`^(` +
	`\[status\]\[--json\]\[--peers=false\]|` +
	`\[serve\]\[status\]\[--json\]|` +
	`\[serve\]\[--bg\]\[--https=47802\]\[http://127\.0\.0\.1:[0-9]+\]|` +
	`\[serve\]\[--https=47802\]\[off\])$`)

// The stand-in keeps its rules in a file. A test can put shell lines in "hook"
// to make it misbehave.
const standIn = `{ for a in "$@"; do printf '[%s]' "$a"; done; echo; } >> "$dir/calls"
env > "$dir/env"
cat >> "$dir/stdin"
if [ -f "$dir/hook" ]; then . "$dir/hook"; fi
case "$*" in
'status --json --peers=false') cat "$dir/status" ;;
'serve status --json') cat "$dir/rules" ;;
'serve --bg --https=47802 http://127.0.0.1:'*)
	printf '{"TCP":{"47802":{"HTTPS":true}},"Web":{"` + testName + `:47802":{"Handlers":{"/":{"Proxy":"%s"}}}}}' "$4" > "$dir/rules" ;;
'serve --https=47802 off') echo '{}' > "$dir/rules" ;;
*) exit 2 ;;
esac`

// logDuration prints how long a test that runs a script took, if it fails.
func logDuration(t *testing.T) {
	start := time.Now()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("took %v", time.Since(start))
		}
	})
}

type fake struct {
	*CLI
	t   *testing.T
	dir string
}

// newFake is a running Tailscale with HTTPS and no rules. Every command it was
// given is checked when the test ends.
func newFake(t *testing.T) *fake {
	t.Helper()
	logDuration(t)
	dir := t.TempDir()
	bin := filepath.Join(dir, "tailscale")
	script := "#!/bin/sh\ndir='" + dir + "'\n" + standIn + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	c := New(bin, "/usr/bin:/bin")
	c.limit = time.Minute // a slow machine must not cut a stand-in off
	f := &fake{CLI: c, t: t, dir: dir}
	f.put("status", runningStatus)
	f.put("rules", "{}")
	t.Cleanup(f.check)
	return f
}

// check fails the test if a command outside the table was run.
func (f *fake) check() {
	f.t.Helper()
	for _, call := range f.calls() {
		if !allowedCall.MatchString(call) {
			f.t.Errorf("command outside the table: %s", call)
		}
	}
}

func (f *fake) put(name, text string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// note returns a file the stand-in wrote, or "" if it did not.
func (f *fake) note(name string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		f.t.Fatal(err)
	}
	return string(data)
}

func (f *fake) calls() []string {
	f.t.Helper()
	text := strings.TrimSuffix(f.note("calls"), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// forget drops the record of the calls so far, after checking them.
func (f *fake) forget() {
	f.t.Helper()
	f.check()
	if err := os.Remove(filepath.Join(f.dir, "calls")); err != nil && !errors.Is(err, os.ErrNotExist) {
		f.t.Fatal(err)
	}
}

// changed reports whether a command that changes the rules was run.
func (f *fake) changed() bool {
	f.t.Helper()
	for _, call := range f.calls() {
		if call != callStatus && call != callRules {
			return true
		}
	}
	return false
}

func TestFind(t *testing.T) {
	root := t.TempDir()
	file := func(mode os.FileMode, parts ...string) string {
		t.Helper()
		name := filepath.Join(append([]string{root}, parts...)...)
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("#!/bin/sh\n"), mode); err != nil {
			t.Fatal(err)
		}
		return name
	}
	onPath := file(0o700, "bin", "tailscale")
	first := file(0o700, "first", "tailscale")
	second := file(0o700, "app", "Tailscale")
	plain := file(0o600, "plain", "tailscale")
	file(0o700, "isdir", "tailscale", "inside")
	places := []string{first, second}

	skipped := filepath.Dir(plain) + ":" + filepath.Join(root, "isdir") + ":" + filepath.Join(root, "absent")
	if got := find(skipped+":"+filepath.Dir(onPath), places); got != onPath {
		t.Errorf("on PATH: %q", got)
	}
	if got := Find(skipped + ":" + filepath.Dir(onPath)); got != onPath {
		t.Errorf("Find on PATH: %q", got)
	}
	if got := find(skipped, places); got != first {
		t.Errorf("first place: %q", got)
	}
	if got := find("", []string{plain, second}); got != second {
		t.Errorf("second place: %q", got)
	}
	if got := find(skipped, []string{plain}); got != "" {
		t.Errorf("none: %q", got)
	}

	t.Chdir(filepath.Dir(onPath))
	if got := find(".:", nil); got != "" {
		t.Errorf("relative folder: %q", got)
	}

	want := []string{
		"/usr/local/bin/tailscale",
		"/opt/homebrew/bin/tailscale",
		"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
	}
	if got := fixedPlaces(); !slices.Equal(got, want) {
		t.Errorf("places = %q", got)
	}
}

func TestCommand(t *testing.T) {
	const want = "tailscale serve --bg --https=47802 http://127.0.0.1:47800"
	if got := Command(47800); got != want {
		t.Errorf("Command = %q", got)
	}
	if Port != 47802 {
		t.Errorf("Port = %d", Port)
	}
	if got := New("x", "").limit; got != 10*time.Second {
		t.Errorf("limit = %v", got)
	}
}

func TestInfo(t *testing.T) {
	running := Info{Running: true, HTTPS: true, Name: testName}
	for name, tc := range map[string]struct {
		status string
		want   Info
	}{
		"ready":          {runningStatus, running},
		"unknown fields": {`{"Version":"1","BackendState":"Running","Self":{"DNSName":"` + testName + `.","OS":"x"},"CertDomains":["a"],"Peer":{}}`, running},
		"no final dot":   {`{"BackendState":"Running","Self":{"DNSName":"` + testName + `"},"CertDomains":["a"]}`, running},
		"stopped":        {`{"BackendState":"Stopped","Self":{"DNSName":"` + testName + `."},"CertDomains":["a"]}`, Info{HTTPS: true, Name: testName}},
		"needs login":    {`{"BackendState":"NeedsLogin","Self":{"DNSName":""},"CertDomains":null}`, Info{}},
		"no domains":     {`{"BackendState":"Running","Self":{"DNSName":"` + testName + `."}}`, Info{Running: true, Name: testName}},
		"null domains":   {`{"BackendState":"Running","Self":{"DNSName":"` + testName + `."},"CertDomains":null}`, Info{Running: true, Name: testName}},
		"empty domains":  {`{"BackendState":"Running","Self":{"DNSName":"` + testName + `."},"CertDomains":[]}`, Info{Running: true, Name: testName}},
		"no state":       {`{"Self":{"DNSName":"` + testName + `."},"CertDomains":["a"]}`, Info{HTTPS: true, Name: testName}},
		"no self":        {`{"BackendState":"Running","CertDomains":["a"]}`, Info{Running: true, HTTPS: true}},
		"null self":      {`{"BackendState":"Running","Self":null}`, Info{Running: true}},
		"empty object":   {`{}`, Info{}},
		"null":           {`null`, Info{}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.put("status", tc.status)
			got, err := f.Info(t.Context())
			if err != nil || got != tc.want {
				t.Errorf("Info = %+v, %v; want %+v", got, err, tc.want)
			}
			if calls := f.calls(); !slices.Equal(calls, []string{callStatus}) {
				t.Errorf("calls = %q", calls)
			}
		})
	}
}

func TestNames(t *testing.T) {
	long := strings.Repeat("a", 64)
	for _, name := range []string{testName, "a.ts.net", "My-Mac.tail-1.ts.net"} {
		if !validName(name) {
			t.Errorf("%q refused", name)
		}
	}
	bad := []string{
		"", "ts.net", ".ts.net", "mac", "mac.example.com", "mac.ts.net.example.com",
		"mac.ts.network", "macts.net", "mac..ts.net", "-mac.ts.net", "mac-.ts.net",
		"ma c.ts.net", "mac_1.ts.net", "mac.ts.net:47802", "mac.ts.net/x", "a@mac.ts.net",
		"mac.ts.net\nx", long + ".ts.net", strings.Repeat("abcdefghi.", 26) + "ts.net",
	}
	for _, name := range bad {
		if validName(name) {
			t.Errorf("%q accepted", name)
		}
	}

	f := newFake(t)
	f.put("status", `{"BackendState":"Running","Self":{"DNSName":"mac.example.com."},"CertDomains":["a"]}`)
	if got, err := f.Info(t.Context()); err != nil || got.Name != "" {
		t.Errorf("Info = %+v, %v", got, err)
	}
	f.forget()
	for _, name := range bad {
		if _, err := f.Rule(t.Context(), name, 47800); !errors.Is(err, errName) {
			t.Errorf("Rule(%q): %v", name, err)
		}
	}
	if calls := f.calls(); calls != nil {
		t.Errorf("calls = %q", calls)
	}
}

func TestOnAndOff(t *testing.T) {
	t.Setenv("TAILSCALE_BE_CLI", "0")
	t.Setenv("DECK_KEPT", "yes")
	f := newFake(t)

	if err := f.On(t.Context(), 47800); err != nil {
		t.Fatal(err)
	}
	want := []string{callStatus, callRules, callOn, callRules}
	if calls := f.calls(); !slices.Equal(calls, want) {
		t.Errorf("On ran %q", calls)
	}
	if got, err := f.Rule(t.Context(), testName, 47800); err != nil || got != RuleOurs {
		t.Errorf("Rule after On = %v, %v", got, err)
	}
	// Again, as Repair does.
	if err := f.On(t.Context(), 47800); err != nil {
		t.Errorf("On over our rule: %v", err)
	}

	env := strings.Split(f.note("env"), "\n")
	for _, v := range []string{"TAILSCALE_BE_CLI=1", "PATH=/usr/bin:/bin", "DECK_KEPT=yes"} {
		if !slices.Contains(env, v) {
			t.Errorf("environment lacks %q", v)
		}
	}
	if slices.Contains(env, "TAILSCALE_BE_CLI=0") {
		t.Error("environment keeps the old TAILSCALE_BE_CLI")
	}

	f.forget()
	if err := f.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls := f.calls(); !slices.Equal(calls, []string{callRules, callOff}) {
		t.Errorf("Off ran %q", calls)
	}
	if got, err := f.Rule(t.Context(), testName, 47800); err != nil || got != RuleNone {
		t.Errorf("Rule after Off = %v, %v", got, err)
	}
	if stdin := f.note("stdin"); stdin != "" {
		t.Errorf("stdin = %q", stdin)
	}
}

// After a restart the program asks about the rule and then removes it.
func TestOffAfterRule(t *testing.T) {
	f := newFake(t)
	f.put("rules", oursRules)
	if got, err := f.Rule(t.Context(), testName, 47800); err != nil || got != RuleOurs {
		t.Fatalf("Rule = %v, %v", got, err)
	}
	if err := f.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls := f.calls(); !slices.Equal(calls, []string{callRules, callRules, callOff}) {
		t.Errorf("calls = %q", calls)
	}
}

func TestOffNeverForAnotherRule(t *testing.T) {
	t.Run("nothing asked", func(t *testing.T) {
		f := newFake(t)
		f.put("rules", oursRules)
		if err := f.Off(t.Context()); err == nil {
			t.Error("Off succeeded")
		}
		if calls := f.calls(); calls != nil {
			t.Errorf("calls = %q", calls)
		}
	})
	for name, rules := range otherRules {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.put("rules", rules)
			if got, err := f.Rule(t.Context(), testName, 47800); err != nil || got != RuleOther {
				t.Fatalf("Rule = %v, %v", got, err)
			}
			if err := f.Off(t.Context()); err == nil {
				t.Error("Off succeeded")
			}
			if f.changed() {
				t.Errorf("calls = %q", f.calls())
			}
			if f.note("rules") != rules {
				t.Error("rules changed")
			}
		})
	}
	t.Run("changed since it was asked", func(t *testing.T) {
		f := newFake(t)
		f.put("rules", oursRules)
		if got, err := f.Rule(t.Context(), testName, 47800); err != nil || got != RuleOurs {
			t.Fatalf("Rule = %v, %v", got, err)
		}
		f.put("rules", otherRules["another target"])
		if err := f.Off(t.Context()); err == nil || f.changed() {
			t.Errorf("Off = %v, calls %q", err, f.calls())
		}
	})
	t.Run("another phone port", func(t *testing.T) {
		f := newFake(t)
		f.put("rules", oursRules)
		if got, err := f.Rule(t.Context(), testName, 50000); err != nil || got != RuleOther {
			t.Fatalf("Rule = %v, %v", got, err)
		}
		if err := f.Off(t.Context()); err == nil || f.changed() {
			t.Errorf("Off = %v, calls %q", err, f.calls())
		}
	})
	t.Run("no rule", func(t *testing.T) {
		f := newFake(t)
		if _, err := f.Rule(t.Context(), testName, 47800); err != nil {
			t.Fatal(err)
		}
		if err := f.Off(t.Context()); err != nil || f.changed() {
			t.Errorf("Off = %v, calls %q", err, f.calls())
		}
	})
}

func TestOnChangesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		status, rules string
		want          error
	}{
		"stopped":   {`{"BackendState":"Stopped","Self":{"DNSName":"` + testName + `."},"CertDomains":["a"]}`, `{}`, errNotReady},
		"no HTTPS":  {`{"BackendState":"Running","Self":{"DNSName":"` + testName + `."}}`, `{}`, errNotReady},
		"no name":   {`{"BackendState":"Running","CertDomains":["a"]}`, `{}`, errNotReady},
		"bad name":  {`{"BackendState":"Running","Self":{"DNSName":"mac.example.com."},"CertDomains":["a"]}`, `{}`, errNotReady},
		"partial":   {`{}`, `{}`, errNotReady},
		"busy":      {runningStatus, otherRules["another target"], errBusy},
		"funnel":    {runningStatus, otherRules["funnel"], errBusy},
		"bad JSON":  {`{"BackendState":`, `{}`, errAnswer},
		"bad rules": {runningStatus, `{"TCP":`, errAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.put("status", tc.status)
			f.put("rules", tc.rules)
			if err := f.On(t.Context(), 47800); !errors.Is(err, tc.want) {
				t.Errorf("On = %v, want %v", err, tc.want)
			}
			if f.changed() {
				t.Errorf("calls = %q", f.calls())
			}
		})
	}
	t.Run("bad port", func(t *testing.T) {
		f := newFake(t)
		for _, port := range []int{-1, 0, 65536} {
			if err := f.On(t.Context(), port); !errors.Is(err, errPort) {
				t.Errorf("On(%d) = %v", port, err)
			}
			if _, err := f.Rule(t.Context(), testName, port); !errors.Is(err, errPort) {
				t.Errorf("Rule(%d) = %v", port, err)
			}
		}
		if calls := f.calls(); calls != nil {
			t.Errorf("calls = %q", calls)
		}
	})
}

// After a rename, the entry under the old name is neither removed nor in the
// way: only On changes the rules.
func TestOldName(t *testing.T) {
	old := `{"TCP":{"47802":{"HTTPS":true}},"Web":{"old.tail1234.ts.net:47802":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:47800"}}}}}`
	f := newFake(t)
	f.put("rules", old)
	if got, err := f.Rule(t.Context(), testName, 47800); err != nil || got != RuleNone {
		t.Fatalf("Rule = %v, %v", got, err)
	}
	if err := f.Off(t.Context()); err != nil || f.changed() || f.note("rules") != old {
		t.Errorf("Off = %v, calls %q", err, f.calls())
	}
	f.forget()
	if err := f.On(t.Context(), 47800); err != nil {
		t.Fatal(err)
	}
	if calls := f.calls(); !slices.Equal(calls, []string{callStatus, callRules, callOn, callRules}) {
		t.Errorf("On ran %q", calls)
	}
}

func TestOnFails(t *testing.T) {
	for name, hook := range map[string]string{
		"command fails":    `if [ "$2" = --bg ]; then exit 1; fi`,
		"rule not added":   `if [ "$2" = --bg ]; then exit 0; fi`,
		"another rule set": `if [ "$2" = --bg ]; then echo '{"TCP":{"47802":{"HTTP":true}}}' > "$dir/rules"; exit 0; fi`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.put("hook", hook)
			if err := f.On(t.Context(), 47800); err == nil {
				t.Error("On succeeded")
			}
			if slices.Contains(f.calls(), callOff) {
				t.Error("On ran off")
			}
		})
	}
}

func TestOffFails(t *testing.T) {
	f := newFake(t)
	f.put("rules", oursRules)
	f.put("hook", `if [ "$3" = off ]; then exit 1; fi`)
	if _, err := f.Rule(t.Context(), testName, 47800); err != nil {
		t.Fatal(err)
	}
	if err := f.Off(t.Context()); !errors.Is(err, errFailed) {
		t.Errorf("Off = %v", err)
	}
}

// Every method, through every state the stand-in has, runs only the four
// commands of the table.
func TestOnlyTheTableCommands(t *testing.T) {
	f := newFake(t)
	all := []string{runningStatus, `{}`, `nonsense`}
	rules := []string{`{}`, `null`, oursRules, `nonsense`}
	for _, other := range otherRules {
		rules = append(rules, other)
	}
	ctx := t.Context()
	for _, status := range all {
		for _, rule := range rules {
			f.put("status", status)
			f.put("rules", rule)
			_, _ = f.Info(ctx)
			_, _ = f.Rule(ctx, testName, 47800)
			_, _ = f.Reaches(ctx, 47801)
			_ = f.Off(ctx)
			_ = f.On(ctx, 47800)
			_ = f.Off(ctx)
		}
	}
	got := f.calls()
	slices.Sort(got)
	got = slices.Compact(got)
	want := []string{callStatus, callRules, callOn, callOff}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("commands = %q, want %q", got, want)
	}
	for _, call := range got {
		args := strings.Split(strings.Trim(call, "[]"), "][")
		for _, never := range []string{"reset", "funnel", "up", "set", "cert"} {
			if slices.Contains(args, never) {
				t.Errorf("%s has %q", call, never)
			}
		}
	}
}

func TestFailures(t *testing.T) {
	const loud = `echo 'SECRET-OUT ` + testName + `'; echo 'SECRET-ERR ` + testName + `' >&2; `
	for name, hook := range map[string]string{
		"exit status": loud + `exit 1`,
		"not JSON":    loud + `exit 0`,
		"cut off":     `echo '{"BackendState":"Running","Self":{"DNSName":"` + testName + `."'; exit 0`,
		"nothing":     `exit 0`,
		"wrong types": `echo '{"BackendState":["SECRET-OUT"],"TCP":"SECRET-OUT"}'; exit 0`,
		"an array":    `echo '["SECRET-OUT"]'; exit 0`,
		"two answers": `echo '{}{}'; exit 0`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.put("rules", oursRules)
			if _, err := f.Rule(t.Context(), testName, 47800); err != nil {
				t.Fatal(err)
			}
			f.put("hook", hook)
			f.forget()
			ctx := t.Context()
			info, infoErr := f.Info(ctx)
			rule, ruleErr := f.Rule(ctx, testName, 47800)
			reaches, reachesErr := f.Reaches(ctx, 47800)
			onErr := f.On(ctx, 47800)
			offErr := f.Off(ctx)
			if info != (Info{}) || rule != RuleNone || reaches {
				t.Errorf("answers = %+v, %v, %v", info, rule, reaches)
			}
			for method, err := range map[string]error{"Info": infoErr, "Rule": ruleErr, "Reaches": reachesErr, "On": onErr, "Off": offErr} {
				if err == nil {
					t.Errorf("%s: no error", method)
					continue
				}
				for _, secret := range []string{"SECRET", "ts.net", "mac", f.dir, "BackendState", "47802"} {
					if strings.Contains(err.Error(), secret) {
						t.Errorf("%s: error has %q: %v", method, secret, err)
					}
				}
			}
			if f.changed() {
				t.Errorf("calls = %q", f.calls())
			}
		})
	}
}

func TestNoProgram(t *testing.T) {
	logDuration(t)
	for name, bin := range map[string]string{"none": "", "absent": filepath.Join(t.TempDir(), "SECRET")} {
		c := New(bin, "")
		c.limit = time.Minute
		_, err := c.Info(t.Context())
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v", name, err)
		}
		if err := c.On(t.Context(), 47800); err == nil {
			t.Errorf("%s: On succeeded", name)
		}
	}
}

// The stand-in would take a minute, so only a limit can end these in time.
func TestLimit(t *testing.T) {
	for name, tc := range map[string]struct{ own, callers time.Duration }{
		"own limit":    {200 * time.Millisecond, time.Minute},
		"caller's end": {time.Minute, 200 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.put("hook", `exec sleep 60`)
			f.limit = tc.own
			ctx, cancel := context.WithTimeout(t.Context(), tc.callers)
			defer cancel()
			start := time.Now()
			_, err := f.Info(ctx)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("error = %v", err)
			}
			if took := time.Since(start); took > 30*time.Second {
				t.Errorf("took %v", took)
			}
		})
	}
}
