package macro

import (
	"context"
	"crypto/tls"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/internal/model"
	"deck/internal/platform"
)

// The short texts of Run.Error.
const (
	msgAppNotFound  = "App not found"
	msgFileNotFound = "File not found"
	msgTimedOut     = "Timed out"
	msgNoPage       = "Page didn't answer"
	msgNoApp        = "App didn't start"
	msgNotFront     = "App didn't come forward"
	msgShortcut     = "Shortcut failed"
	msgNoProject    = "No project chosen"
	msgCancelled    = "Cancelled"
	msgNoClaude     = "Claude isn't available"
	msgNoVolume     = "No volume control"
	msgNoMic        = "No microphone"
	msgUnavailable  = "Not available here"
	msgOther        = "Didn't work"
)

const (
	stepTimeout  = 30 * time.Second
	shellTimeout = 10 * time.Minute
	pollEvery    = 250 * time.Millisecond
	dialTimeout  = 200 * time.Millisecond
	httpTimeout  = 2 * time.Second
)

const (
	varPath = "${project.path}"
	varName = "${project.name}"
)

var errUnknownStep = errors.New("unknown step type")

// failure is why a step failed: the short text for the key and, for anything
// without a text of its own, the detail for the output.
type failure struct {
	short  string
	detail error
}

func (f *failure) Error() string {
	if f.detail != nil {
		return f.short + ": " + f.detail.Error()
	}
	return f.short
}

func fail(short string) *failure { return &failure{short: short} }

func other(err error) *failure { return &failure{short: msgOther, detail: err} }

// ErrorText is the short text for a failed platform call.
func ErrorText(err error) string {
	var input platform.InputError
	if errors.As(err, &input) {
		return input.Error()
	}
	switch {
	case errors.Is(err, platform.ErrAppNotFound):
		return msgAppNotFound
	case errors.Is(err, platform.ErrFileNotFound):
		return msgFileNotFound
	case errors.Is(err, platform.ErrNoVolume):
		return msgNoVolume
	case errors.Is(err, platform.ErrNoMic):
		return msgNoMic
	case errors.Is(err, platform.ErrUnsupported):
		return msgUnavailable
	}
	return msgOther
}

// called is the outcome of a platform call. An error without a text of its own
// keeps its detail; one after the step's time is up is left to step.
func called(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil {
		return err
	}
	if short := ErrorText(err); short != msgOther {
		return fail(short)
	}
	return other(err)
}

// label is the text shown while s runs.
func label(s model.Step) string {
	if s.Label != "" {
		return s.Label
	}
	switch s.Type {
	case model.StepAppOpen:
		return "Opening app"
	case model.StepPathOpen:
		return "Opening file"
	case model.StepURLOpen:
		return "Opening page"
	case model.StepShell:
		return "Running command"
	case model.StepWaitPort:
		return "Waiting for port " + strconv.Itoa(s.Port)
	case model.StepWaitHTTP:
		return "Waiting for page"
	case model.StepWaitApp:
		return "Waiting for app"
	case model.StepDelay:
		return "Waiting"
	case model.StepClipboard:
		return "Copying"
	case model.StepShortcut:
		return "Running shortcut"
	case model.StepSystem:
		return "System"
	case model.StepClaudeNew:
		return "Starting Claude"
	}
	return ""
}

// step runs step number n of r within its time limit. A delay has none: its
// length is the limit. skipped reports a command that was left out because its
// port was open, which is no failure.
func (e *Engine) step(r *run, n int, s model.Step) (skipped bool, f *failure) {
	ctx := r.ctx
	if s.Type != model.StepDelay {
		limit := stepTimeout
		if s.Type == model.StepShell {
			limit = shellTimeout
		}
		if s.TimeoutMs > 0 {
			limit = time.Duration(s.TimeoutMs) * time.Millisecond
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}

	err := e.do(ctx, r, n, s)
	switch {
	case err == nil:
		return false, nil
	case errors.Is(err, errSkipped):
		return true, nil
	}
	if f, ok := errors.AsType[*failure](err); ok {
		return false, f
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false, fail(msgTimedOut)
	}
	return false, other(err)
}

// do carries out one step. An error that is not a *failure is reported as a
// time out if the step's time is up.
func (e *Engine) do(ctx context.Context, r *run, n int, s model.Step) error {
	p := e.env.Platform
	switch s.Type {
	case model.StepAppOpen:
		return e.openApp(ctx, s)

	case model.StepPathOpen:
		path, err := e.path(r, s.Path)
		if err != nil {
			return err
		}
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return fail(msgFileNotFound)
		} else if err != nil {
			return other(err)
		}
		return called(ctx, p.OpenPath(ctx, path, s.App))

	case model.StepURLOpen:
		u, err := e.expand(r, s.URL)
		if err != nil {
			return err
		}
		return called(ctx, p.OpenURL(ctx, u))

	case model.StepShell:
		return e.shell(ctx, r, n, s)

	case model.StepWaitPort:
		return poll(ctx, "Port "+strconv.Itoa(s.Port)+" didn't open", func() bool {
			return portOpen(ctx, s.Port)
		})

	case model.StepWaitHTTP:
		u, err := e.expand(r, s.URL)
		if err != nil {
			return err
		}
		client, err := httpClient(u)
		if err != nil {
			return other(err)
		}
		return poll(ctx, msgNoPage, func() bool { return answers(ctx, client, u) })

	case model.StepWaitApp:
		return poll(ctx, msgNoApp, func() bool { return isRunning(p, s.App) })

	case model.StepDelay:
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(s.Ms) * time.Millisecond):
			return nil
		}

	case model.StepClipboard:
		text, err := e.expand(r, s.Text)
		if err != nil {
			return err
		}
		return called(ctx, p.SetClipboard(text))

	case model.StepShortcut:
		if err := p.RunShortcut(ctx, s.Name); err != nil {
			if ctx.Err() != nil {
				return err
			}
			return fail(msgShortcut)
		}
		return nil

	case model.StepSystem:
		return called(ctx, System(p, s.Op, s.Value))

	case model.StepClaudeNew:
		return e.newSession(ctx, r, s)
	}
	return errUnknownStep
}

func (e *Engine) openApp(ctx context.Context, s model.Step) error {
	p := e.env.Platform
	if err := called(ctx, p.OpenApp(ctx, s.App)); err != nil {
		return err
	}
	switch s.Wait {
	case model.WaitRunning:
		return poll(ctx, msgNoApp, func() bool { return isRunning(p, s.App) })
	case model.WaitFront:
		return poll(ctx, msgNotFront, func() bool {
			front, ok := p.FrontApp()
			return ok && front.ID == s.App
		})
	}
	return nil
}

func (e *Engine) newSession(ctx context.Context, r *run, s model.Step) error {
	if e.env.Claude == nil {
		return fail(msgNoClaude)
	}
	project := r.findProject(s.Project)
	if project == nil {
		return fail(msgNoProject)
	}
	prompt, err := e.expand(r, s.Prompt)
	if err != nil {
		return err
	}
	cwd := e.home(project.Path)
	if err := folder(cwd); err != nil {
		return err
	}
	return e.env.Claude.NewSession(ctx, s.Mode, cwd, prompt)
}

// expand puts the macro's project into text. It is never used on a script.
func (e *Engine) expand(r *run, text string) (string, error) {
	if r.project == nil {
		if strings.Contains(text, varPath) || strings.Contains(text, varName) {
			return "", fail(msgNoProject)
		}
		return text, nil
	}
	return strings.NewReplacer(varPath, e.home(r.project.Path), varName, r.project.Name).Replace(text), nil
}

// home replaces a leading ~/ with the home folder.
func (e *Engine) home(path string) string {
	if strings.HasPrefix(path, "~/") {
		return e.env.Home + path[1:]
	}
	return path
}

// path is a path field with the project and the home folder put in.
func (e *Engine) path(r *run, text string) (string, error) {
	text, err := e.expand(r, text)
	return e.home(text), err
}

// folder fails unless dir is an existing folder.
func folder(dir string) error {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fail(msgFileNotFound)
	}
	return nil
}

// poll tries ready at once and then every 250 ms until ctx ends, and then
// fails with short.
func poll(ctx context.Context, short string, ready func() bool) error {
	for {
		if ctx.Err() != nil {
			return fail(short)
		}
		if ready() {
			return nil
		}
		select {
		case <-ctx.Done():
			return fail(short)
		case <-time.After(pollEvery):
		}
	}
}

func isRunning(p platform.Platform, id string) bool {
	return slices.ContainsFunc(p.RunningApps(), func(a platform.App) bool { return a.ID == id })
}

// portOpen reports whether something accepts connections on the port of this
// computer.
func portOpen(ctx context.Context, port int) bool {
	dialer := net.Dialer{Timeout: dialTimeout}
	for _, host := range []string{"127.0.0.1", "::1"} {
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			conn.Close()
			return true
		}
	}
	return false
}

// httpClient returns the client for waiting on address. It does not follow
// redirects, and it checks certificates except for this computer.
func httpClient(address string) (*http.Client, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true}
	host := u.Hostname()
	if ip := net.ParseIP(host); strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback()) {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// answers reports whether the page replies with a status below 500.
func answers(ctx context.Context, client *http.Client, address string) bool {
	ctx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < http.StatusInternalServerError
}
