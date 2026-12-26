// Package tailnet runs the user's own Tailscale command-line tool to learn its
// state, read its serve rules, and turn one rule on or off.
//
// The tool's output names the user's devices, so nothing here logs it or puts it
// into an error.
package tailnet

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
	"strconv"
	"strings"
	"sync"
	"time"
)

// Port is the tailnet port of our rule. Funnel cannot use it, so the rule cannot
// be made public by mistake.
const Port = 47802

// Info is the state of Tailscale.
type Info struct {
	Running, HTTPS bool
	Name           string // host name ending in .ts.net, or ""
}

// Rule says what Tailscale serves on Port.
type Rule int

const (
	RuleNone  Rule = iota // nothing
	RuleOurs              // exactly our rule
	RuleOther             // something else, which is never touched
)

var (
	errNotFound = errors.New("Tailscale not found")
	errFailed   = errors.New("Tailscale command failed")
	errAnswer   = errors.New("Tailscale sent an unexpected answer")
	errName     = errors.New("That isn't a Tailscale name")
	errPort     = errors.New("That isn't a port number")
	errNotReady = errors.New("Tailscale isn't ready for a private connection")
	errBusy     = errors.New("Tailscale already uses the port for something else")
	errNotSet   = errors.New("Tailscale didn't set the rule")
	errUnknown  = errors.New("The Tailscale rule hasn't been checked")
)

const (
	// runLimit is how long one command may take.
	runLimit = 10 * time.Second
	// pipeDelay bounds the wait for output still held open by a child of the tool.
	pipeDelay = time.Second
)

var namePattern = regexp.MustCompile(`(?i)^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+ts\.net$`)

func validName(name string) bool {
	return len(name) <= 253 && namePattern.MatchString(name)
}

func validPort(port int) bool {
	return port > 0 && port <= 65535
}

// CLI runs one Tailscale program.
type CLI struct {
	bin   string
	path  string
	limit time.Duration // tests change it

	// What "ours" meant in the latest Rule or On, for Off to check against.
	mu        sync.Mutex
	name      string
	phonePort int
}

// fixedPlaces are where the tool is looked for when it is not on PATH.
func fixedPlaces() []string {
	return []string{
		"/usr/local/bin/tailscale",
		"/opt/homebrew/bin/tailscale",
		"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
	}
}

// Find returns the tailscale program on path, then in the usual places, or "" if
// there is none.
func Find(path string) string {
	return find(path, fixedPlaces())
}

func find(path string, places []string) string {
	var files []string
	for _, dir := range filepath.SplitList(path) {
		files = append(files, filepath.Join(dir, "tailscale"))
	}
	for _, file := range append(files, places...) {
		if !filepath.IsAbs(file) {
			continue
		}
		if found, err := exec.LookPath(file); err == nil {
			return found
		}
	}
	return ""
}

// New returns a CLI that runs bin with path as its PATH.
func New(bin, path string) *CLI {
	return &CLI{bin: bin, path: path, limit: runLimit}
}

// Command is the command On runs, as text.
func Command(phonePort int) string {
	return "tailscale " + strings.Join(onArgs(phonePort), " ")
}

func target(phonePort int) string {
	return "http://127.0.0.1:" + strconv.Itoa(phonePort)
}

func onArgs(phonePort int) []string {
	return []string{"serve", "--bg", "--https=" + strconv.Itoa(Port), target(phonePort)}
}

// Info returns the state of Tailscale.
func (c *CLI) Info(ctx context.Context) (Info, error) {
	var status struct {
		BackendState string
		Self         struct{ DNSName string }
		CertDomains  []string
	}
	if err := c.read(ctx, &status, "status", "--json", "--peers=false"); err != nil {
		return Info{}, err
	}
	info := Info{
		Running: status.BackendState == "Running",
		HTTPS:   len(status.CertDomains) > 0,
	}
	if name := strings.TrimSuffix(status.Self.DNSName, "."); validName(name) {
		info.Name = name
	}
	return info, nil
}

// Rule says whether the rule on Port is ours, for this name and phone port.
func (c *CLI) Rule(ctx context.Context, name string, phonePort int) (Rule, error) {
	if !validName(name) {
		return RuleNone, errName
	}
	if !validPort(phonePort) {
		return RuleNone, errPort
	}
	c.mu.Lock()
	c.name, c.phonePort = name, phonePort
	c.mu.Unlock()
	config, err := c.serveStatus(ctx)
	if err != nil {
		return RuleNone, err
	}
	return config.rule(name, phonePort), nil
}

// Reaches reports whether any rule passes connections on to this local port.
func (c *CLI) Reaches(ctx context.Context, port int) (bool, error) {
	config, err := c.serveStatus(ctx)
	if err != nil {
		return false, err
	}
	return config.reaches(port), nil
}

// On adds our rule for phonePort. It changes nothing unless Tailscale is running,
// issues certificates and has nothing else on Port.
func (c *CLI) On(ctx context.Context, phonePort int) error {
	if !validPort(phonePort) {
		return errPort
	}
	// serve can start an interactive step to enable HTTPS, so check first.
	info, err := c.Info(ctx)
	if err != nil {
		return err
	}
	if !info.Running || !info.HTTPS || info.Name == "" {
		return errNotReady
	}
	rule, err := c.Rule(ctx, info.Name, phonePort)
	if err != nil {
		return err
	}
	if rule == RuleOther {
		return errBusy
	}
	if _, err := c.run(ctx, onArgs(phonePort)...); err != nil {
		return err
	}
	rule, err = c.Rule(ctx, info.Name, phonePort)
	if err != nil {
		return err
	}
	if rule != RuleOurs {
		return errNotSet
	}
	return nil
}

// Off removes our rule. It reads the rules first and runs nothing unless the rule
// is exactly the one the latest Rule or On asked about, so one of those must have
// been called. With nothing on Port there is nothing to do.
func (c *CLI) Off(ctx context.Context) error {
	c.mu.Lock()
	name, phonePort := c.name, c.phonePort
	c.mu.Unlock()
	if name == "" {
		return errUnknown
	}
	config, err := c.serveStatus(ctx)
	if err != nil {
		return err
	}
	switch config.rule(name, phonePort) {
	case RuleNone:
		return nil
	case RuleOurs:
		_, err = c.run(ctx, "serve", "--https="+strconv.Itoa(Port), "off")
		return err
	default:
		return errBusy
	}
}

func (c *CLI) serveStatus(ctx context.Context) (*serveConfig, error) {
	config := new(serveConfig)
	if err := c.read(ctx, config, "serve", "status", "--json"); err != nil {
		return nil, err
	}
	return config, nil
}

// read runs the tool and decodes the JSON it prints into v.
func (c *CLI) read(ctx context.Context, v any, args ...string) error {
	out, err := c.run(ctx, args...)
	if err != nil {
		return err
	}
	// The decoding error would quote the output.
	if json.Unmarshal(out, v) != nil {
		return errAnswer
	}
	return nil
}

// run runs the tool with empty stdin and returns what it printed on stdout. The
// errors carry neither the output nor the arguments.
func (c *CLI) run(ctx context.Context, args ...string) ([]byte, error) {
	if c.bin == "" {
		return nil, errNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, c.limit)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, c.bin, args...)
	cmd.Dir = os.TempDir()
	cmd.Env = c.environ()
	cmd.Stdout = &out
	cmd.WaitDelay = pipeDelay
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
		err = nil
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("%w: %w", errFailed, ctxErr)
		}
		return nil, errFailed
	}
	return out.Bytes(), nil
}

// environ is this program's environment with the given PATH, and with the
// variable that makes the program inside the macOS app act as the command.
func (c *CLI) environ() []string {
	var env []string
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "PATH=") || strings.HasPrefix(v, "TAILSCALE_BE_CLI=") {
			continue
		}
		env = append(env, v)
	}
	return append(env, "PATH="+c.path, "TAILSCALE_BE_CLI=1")
}
