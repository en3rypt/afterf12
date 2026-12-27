// Package claudecli runs the Claude Code program and edits the hook section and
// the status line of a settings file that the caller names.
package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	// ErrNotFound means there is no Claude Code program to run.
	ErrNotFound = errors.New("Claude Code not found")
	// ErrUntrusted means Claude Code does not trust the folder yet.
	ErrUntrusted = errors.New("Open Claude once in this folder first")
	// ErrPrompt means the prompt would be read as an option.
	ErrPrompt = errors.New("The prompt can't start with a dash")

	errSessionID = errors.New("That isn't a session ID")
	errNotArray  = errors.New("Claude Code sent an unexpected session list")
	errNoID      = errors.New("Claude Code didn't start a background session")
	errVersion   = errors.New("Claude Code didn't report a version")
)

// How long each kind of run may take. Tests lengthen these.
var (
	rosterLimit     = 10 * time.Second
	versionLimit    = 10 * time.Second
	stopLimit       = 15 * time.Second
	backgroundLimit = 30 * time.Second
)

// pipeDelay bounds the wait for output still held open by a child of claude.
const pipeDelay = time.Second

var (
	sessionIDPattern    = regexp.MustCompile(`^[a-z0-9]{4,16}$`)
	backgroundedPattern = regexp.MustCompile(`backgrounded · ([a-z0-9]+)`)
)

// Entry is one session in the roster.
type Entry struct {
	PID        int    `json:"pid"`
	ID         string `json:"id"`
	Cwd        string `json:"cwd"`
	Kind       string `json:"kind"`
	StartedAt  int64  `json:"startedAt"`
	SessionID  string `json:"sessionId"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	State      string `json:"state"`
	WaitingFor string `json:"waitingFor"`
}

// CLI runs one Claude Code program.
type CLI struct {
	bin   string
	path  string
	clock func() time.Time
}

// Find returns the claude program on path, then in <home>/.local/bin, or "" if
// there is none.
func Find(path, home string) string {
	dirs := filepath.SplitList(path)
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		file := filepath.Join(dir, "claude")
		info, err := os.Stat(file)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return file
		}
	}
	return ""
}

// New returns a CLI that runs bin with path as its PATH.
func New(bin, path string, clock func() time.Time) *CLI {
	return &CLI{bin: bin, path: path, clock: clock}
}

// Bin returns the program this CLI runs.
func (c *CLI) Bin() string {
	return c.bin
}

// Version returns the first word of `claude --version`.
func (c *CLI) Version(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, versionLimit, os.TempDir(), "--version")
	if err != nil {
		return "", err
	}
	words := strings.Fields(string(out))
	if len(words) == 0 {
		return "", errVersion
	}
	return words[0], nil
}

// Roster lists the sessions Claude Code knows about. Elements that do not
// decode or have no session ID are left out.
func (c *CLI) Roster(ctx context.Context) ([]Entry, error) {
	out, _, err := c.run(ctx, rosterLimit, os.TempDir(), "agents", "--json", "--all")
	if err != nil {
		return nil, err
	}
	out = bytes.TrimSpace(out)
	var elements []json.RawMessage
	if len(out) == 0 || out[0] != '[' || json.Unmarshal(out, &elements) != nil {
		return nil, errNotArray
	}
	entries := make([]Entry, 0, len(elements))
	for _, element := range elements {
		var entry Entry
		if json.Unmarshal(element, &entry) != nil || entry.SessionID == "" {
			continue
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// Stop stops a background session.
func (c *CLI) Stop(ctx context.Context, shortID string) error {
	if !sessionIDPattern.MatchString(shortID) {
		return errSessionID
	}
	_, _, err := c.run(ctx, stopLimit, os.TempDir(), "stop", shortID)
	return err
}

// StartBackground starts a background session in cwd and returns its ID.
func (c *CLI) StartBackground(ctx context.Context, cwd, name, prompt string) (string, error) {
	if strings.HasPrefix(prompt, "-") {
		return "", ErrPrompt
	}
	stdout, stderr, err := c.run(ctx, backgroundLimit, cwd, "--bg", "--name", name, prompt)
	if errors.Is(err, ErrNotFound) {
		return "", err
	}
	out := string(stdout) + "\n" + string(stderr)
	if strings.Contains(out, "not trusted") {
		return "", ErrUntrusted
	}
	if err != nil {
		return "", err
	}
	match := backgroundedPattern.FindStringSubmatch(out)
	if match == nil {
		return "", errNoID
	}
	return match[1], nil
}

// run runs claude in dir and returns what it printed. The errors never carry
// the arguments or the output, which may hold a prompt.
func (c *CLI) run(ctx context.Context, limit time.Duration, dir string, args ...string) (stdout, stderr []byte, err error) {
	if c.bin == "" {
		return nil, nil, ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, c.bin, args...)
	cmd.Dir = dir
	cmd.Env = c.environ()
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	cmd.WaitDelay = pipeDelay
	err = cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
		err = nil
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = ctxErr
		}
		err = fmt.Errorf("Claude Code failed: %w", err)
	}
	return out.Bytes(), errOut.Bytes(), err
}

// environ is this program's environment without CLAUDE* and with the given PATH.
func (c *CLI) environ() []string {
	var env []string
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "CLAUDE") || strings.HasPrefix(v, "PATH=") {
			continue
		}
		env = append(env, v)
	}
	return append(env, "PATH="+c.path)
}
