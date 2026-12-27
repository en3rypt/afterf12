//go:build e2e

package e2e

// The test of Claude's usage limits (section 55). No Claude Code runs: a shell
// runs the status line's command of the test's own settings file, with a
// prepared input, and the real curl in it calls the program.

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// statusSettings is a settings file with a status line of the user's own, which
// shows its input and a line of its own, writes to the error output and ends
// with 3. It is indented with four spaces and has no final newline.
const statusSettings = `{
    "model": "opus",
    "statusLine": {"type": "command", "command": "/bin/cat; printf '%s\\n' \"my line\"; echo aside >&2; exit 3", "padding": 1},
    "permissions": {"allow": ["Read"]}
}`

type usageEvent struct {
	Usage []model.UsageWindow `json:"usage"`
}

// statusCommand is the status line's command in the test's settings file.
func (d *deck) statusCommand(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(d.settings)
	if err != nil {
		t.Fatal(err)
	}
	return decode[struct {
		StatusLine struct {
			Command string `json:"command"`
		} `json:"statusLine"`
	}](t, data).StatusLine.Command
}

// shown is what a run of a status line command gives Claude Code.
type shown struct {
	out, errOut string
	code        int
}

// runStatusLine runs a status line command by a shell, with the input on its
// standard input and an empty home folder.
func runStatusLine(t *testing.T, command string, input []byte) shown {
	t.Helper()
	home := t.TempDir()
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Env = childEnv(home)
	cmd.Dir = home
	cmd.Stdin = bytes.NewReader(input)
	p := start(t, cmd)
	if !p.wait(patience) {
		_ = p.cmd.Process.Kill()
		t.Fatalf("the status line still runs after %v", time.Since(p.started))
	}
	var exit *exec.ExitError
	if p.err != nil && !errors.As(p.err, &exit) {
		t.Fatalf("the status line after %v: %v", p.ended.Sub(p.started), p.err)
	}
	return shown{p.out.String(), p.errOut.String(), p.cmd.ProcessState.ExitCode()}
}

func (d *deck) usageStatus(t *testing.T) model.UsageStatus {
	t.Helper()
	return decode[model.UsageStatus](t, d.admin(t, "GET", "/admin/usage", nil))
}

// withoutTimes checks that each window was read between from and now, and
// returns them without that time.
func withoutTimes(t *testing.T, windows []model.UsageWindow, from int64) []model.UsageWindow {
	t.Helper()
	to := time.Now().UnixMilli()
	out := slices.Clone(windows)
	for i := range out {
		if out[i].At < from || out[i].At > to {
			t.Errorf("a window read at %d, not between %d and %d", out[i].At, from, to)
		}
		out[i].At = 0
	}
	return out
}

// TestUsage: the status line is wrapped as shown, the command then in the file
// runs the user's own as before and brings the limits to the stream, and turning
// it off gives back the file byte for byte.
func TestUsage(t *testing.T) {
	logTime(t)
	d, _ := startCodexDeck(t)
	if err := os.WriteFile(d.settings, []byte(statusSettings), 0o600); err != nil {
		t.Fatal(err)
	}
	own := d.statusCommand(t)

	s := d.pair(t).open(t)
	await(t, s, "state", "no limits yet", func(u usageEvent) bool { return len(u.Usage) == 0 })
	if v := d.usageStatus(t); v.Wrap != "off" || !v.Line || len(v.Windows) != 0 {
		t.Fatalf("before: %+v", v)
	}

	plan := decode[model.UsagePlan](t, d.admin(t, "POST", "/admin/usage/plan", nil))
	// Nothing is written unless the plan is for the test's own file.
	if plan.Path != d.settings {
		t.Fatalf("the plan is for %q, not for the test's file %q", plan.Path, d.settings)
	}
	if plan.Before != own || plan.After == own || !strings.HasSuffix(plan.After, "\n"+own) {
		t.Fatalf("the plan: before %q, after %q, the user's command %q", plan.Before, plan.After, own)
	}
	if got, err := os.ReadFile(d.settings); err != nil || string(got) != statusSettings {
		t.Fatalf("the plan changed the file (read error: %v)", err)
	}
	d.admin(t, "POST", "/admin/usage/install", map[string]string{"planId": plan.ID})
	command := d.statusCommand(t)
	if command != plan.After {
		t.Fatalf("the command in the file is %q, the plan showed %q", command, plan.After)
	}
	// It is run only if it calls the program under test and no other.
	address := "'http://127.0.0.1:" + strconv.Itoa(d.adminPort) + "/hook/v1/usage'"
	if strings.Count(command, "http://") != 1 || !strings.Contains(command, address) ||
		!strings.Contains(command, "-H @'"+d.data+"/hook.hdr'") {
		t.Fatalf("the command does not call the program under test: %q", command)
	}
	if v := d.usageStatus(t); v.Wrap != "on" || !v.Line || len(v.Windows) != 0 {
		t.Fatalf("after turning on: %+v", v)
	}

	// The input of section 55.2, ending in one line break.
	now := time.Now().Unix()
	fiveHours, week, spend := now+3600, now+3*86400, now+20*86400
	limit := func(used float64, resets int64) map[string]any {
		return map[string]any{"used_percentage": used, "resets_at": resets}
	}
	input := append(marshal(t, map[string]any{
		"session_id": "e2e-status",
		"cwd":        "/Users/me/Work/web",
		"cost":       map[string]any{"total_api_duration_ms": 1200},
		"rate_limits": map[string]any{
			"five_hour":   limit(42.4, fiveHours),
			"seven_day":   limit(7.6, week),
			"spend_limit": limit(101, spend),
		},
	}), '\n')

	// What the user's command shows alone, and then inside ours.
	alone := runStatusLine(t, own, input)
	if alone.code != 3 || alone.out != string(input)+"my line\n" || alone.errOut != "aside\n" {
		t.Fatalf("the user's command alone: %+v", alone)
	}
	from := time.Now().UnixMilli()
	if wrapped := runStatusLine(t, command, input); wrapped != alone {
		t.Fatalf("wrapped: %+v, alone: %+v", wrapped, alone)
	}

	read := await(t, s, "state", "the limits", func(u usageEvent) bool { return len(u.Usage) != 0 })
	want := []model.UsageWindow{
		{Agent: model.SourceClaude, Kind: "5h", Used: 42, ResetsAt: fiveHours * 1000},
		{Agent: model.SourceClaude, Kind: "week", Used: 8, ResetsAt: week * 1000},
		{Agent: model.SourceClaude, Kind: "spend", Used: 101, ResetsAt: spend * 1000},
	}
	if got := withoutTimes(t, read.Usage, from); !slices.Equal(got, want) {
		t.Fatalf("the stream: %+v, want %+v", got, want)
	}
	if v := d.usageStatus(t); v.Wrap != "on" || !slices.Equal(withoutTimes(t, v.Windows, from), want) {
		t.Fatalf("the editor: %+v, want %+v", v, want)
	}

	removed := decode[model.UninstallResponse](t, d.admin(t, "POST", "/admin/usage/uninstall", nil))
	if removed.Removed != 1 {
		t.Errorf("removed %d, want 1", removed.Removed)
	}
	if got, err := os.ReadFile(d.settings); err != nil || string(got) != statusSettings {
		t.Fatalf("after turning off (read error: %v):\n%s\nwant:\n%s", err, got, statusSettings)
	}
	await(t, s, "state", "Claude's limits are gone", func(u usageEvent) bool { return len(u.Usage) == 0 })
	if v := d.usageStatus(t); v.Wrap != "off" || !v.Line || len(v.Windows) != 0 {
		t.Fatalf("after turning off: %+v", v)
	}
}
