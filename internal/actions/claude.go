package actions

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/sessions"
)

// terminalID is the app that runs the file which attaches to a background
// session.
const terminalID = "com.apple.Terminal"

const itermID = "com.googlecode.iterm2"

// itermSession is iTerm2's session ID, such as w0t1p0:<UUID>.
// errStopThere refuses to stop a session from the phone.
var errStopThere = &Error{model.ErrUnsupported, "Stop it at the computer"}

var itermSession = regexp.MustCompile(`^w[0-9]{1,4}t[0-9]{1,4}p[0-9]{1,4}:[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)

// itermLink returns the link that shows the iTerm2 tab a process runs in, or "".
func itermLink(p platform.Platform, pid int) string {
	if _, inside := p.ProcessEnv(pid, "TMUX"); inside {
		return ""
	}
	id, ok := p.ProcessEnv(pid, "ITERM_SESSION_ID")
	if !ok || !itermSession.MatchString(id) {
		return ""
	}
	return "iterm2:reveal?sessionid=" + id
}

const kindBackground = "background"

// The operations on a session.
const (
	opJump   = "jump"
	opStop   = "stop"
	opAck    = "ack"
	opPrompt = "prompt"
	opPR     = "pr"
	opFollow = "follow"
)

// opNeeds is the right each operation on a session needs.
var opNeeds = map[string]string{
	opJump:   model.MayKeys,
	opStop:   model.MaySessions,
	opAck:    model.MaySessions,
	opPrompt: model.MaySessions,
	opPR:     model.MayKeys,
	opFollow: model.MaySessions,
}

var (
	errNoPrompt = &Error{model.ErrInvalid, "Enter the prompt"}
	errMode     = &Error{model.ErrInvalid, "Unknown way to start Claude"}
)

// runner starts Claude sessions.
type runner struct {
	platform platform.Platform
	cli      func() *claudecli.CLI
}

// NewRunner returns what starts Claude sessions for macros and keys.
func NewRunner(p platform.Platform, cli func() *claudecli.CLI) macro.ClaudeRunner {
	return runner{platform: p, cli: cli}
}

// NewSession starts a session in cwd, in the background or as a link that opens
// it in a terminal.
func (r runner) NewSession(ctx context.Context, mode, cwd, prompt string) error {
	switch mode {
	case model.ModeBackground:
		if strings.TrimSpace(prompt) == "" {
			return errNoPrompt
		}
		cli, err := claudeOf(r.cli)
		if err != nil {
			return err
		}
		_, err = cli.StartBackground(ctx, cwd, filepath.Base(cwd), prompt)
		return err
	case model.ModeTerminal:
		return private(r.platform.OpenURL(ctx, claudecli.DeepLink(cwd, prompt)))
	}
	return errMode
}

func claudeOf(cli func() *claudecli.CLI) (*claudecli.CLI, error) {
	if cli != nil {
		if c := cli(); c != nil {
			return c, nil
		}
	}
	return nil, claudecli.ErrNotFound
}

// newSession starts the session of a claude.new key.
func (a *Actions) newSession(ctx context.Context, config model.Config, act model.Action) error {
	i := slices.IndexFunc(config.Projects, func(p model.Project) bool { return p.ID == act.Project })
	if i < 0 {
		return &Error{model.ErrFailed, "No project chosen"}
	}
	cwd := config.Projects[i].Path
	if rest, ok := strings.CutPrefix(cwd, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		cwd = filepath.Join(home, rest)
	}
	start := func(ctx context.Context) error {
		if err := NewRunner(a.d.Platform, a.d.CLI).NewSession(ctx, act.Mode, cwd, act.Prompt); err != nil {
			return err
		}
		a.refresh()
		return nil
	}
	if act.Mode == model.ModeBackground {
		return a.startInBackground(ctx, start)
	}
	return start(ctx)
}

// startInBackground waits startWait for start and returns its outcome. A start
// that takes longer goes on, because cutting it off could report a failure for
// a session that did start; its failure is only logged.
func (a *Actions) startInBackground(ctx context.Context, start func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), startLimit)
	outcome := make(chan error) // unbuffered: the outcome is taken or logged
	gaveUp := make(chan struct{})
	go func() {
		defer cancel()
		err := start(ctx)
		select {
		case outcome <- err:
		case <-gaveUp:
			if err != nil {
				a.d.Log.Warn("Claude didn't start", "err", err)
			}
		}
	}()
	select {
	case err := <-outcome:
		return err
	case <-time.After(startWait):
		close(gaveUp)
		return nil
	}
}

// Session carries out an operation on a session, if a phone that has the rights
// may ask for it. A failure is an *Error, found with errors.As. No session has a
// pull request.
func (a *Actions) Session(ctx context.Context, r model.SessionRequest, may model.List[string]) (model.ActionResponse, error) {
	return a.SessionWith(ctx, r, may, nil)
}

// SessionWith is Session with pull requests. pull returns the address of the
// pull request of a session, or "", and nothing else says what "pr" opens. nil
// is as for Session.
func (a *Actions) SessionWith(ctx context.Context, r model.SessionRequest, may model.List[string], pull func(sessionID string) string) (model.ActionResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	var none model.ActionResponse
	done := model.ActionResponse{Status: statusOK}
	info, ok := a.d.Sessions.Get(r.SessionID)
	if !ok {
		return none, &Error{model.ErrNotFound, "This session no longer exists"}
	}
	need, known := opNeeds[r.Op]
	if !known {
		return none, &Error{model.ErrInvalid, "Unknown operation"}
	}
	if !model.Allows(may, need) {
		return none, ErrForbidden
	}
	switch r.Op {
	case opJump:
		if err := a.jump(ctx, info); err != nil {
			return none, failure(err)
		}
	case opStop:
		if !r.Held {
			return none, &Error{model.ErrHold, "Hold to stop"}
		}
		return a.stop(ctx, info)
	case opAck:
		a.d.Sessions.Ack(info.ID)
	case opPR:
		address := ""
		if pull != nil {
			address = pull(info.ID)
		}
		if err := a.openPull(ctx, address); err != nil {
			return none, err
		}
	case opFollow:
		if !r.Held {
			return none, &Error{model.ErrHold, "Hold to send"}
		}
		if err := a.follow(info.ID, r.PromptID); err != nil {
			return none, err
		}
	case opPrompt:
		text, err := a.prompt(r.PromptID)
		if err != nil {
			return none, err
		}
		if err := a.d.Platform.SetClipboard(text); err != nil {
			return none, failure(private(err))
		}
		if err := a.jump(ctx, info); err != nil {
			// The prompt is ready to paste, so the message says so.
			return none, &caused{&Error{model.ErrFailed, "Copied, but the session didn't open"}, err}
		}
		done.Message = "Copied. Paste it in the session."
	}
	return done, nil
}

// openPull opens the pull request at address on this computer. Only an https
// address without a user name is one.
func (a *Actions) openPull(ctx context.Context, address string) error {
	u, err := url.Parse(address)
	if err != nil || !strings.HasPrefix(address, "https://") || u.User != nil || u.Host == "" {
		return ErrNoPull
	}
	if err := a.d.Platform.OpenURL(ctx, address); err != nil {
		return failure(private(err))
	}
	return nil
}

// jump brings the session to the front.
func (a *Actions) jump(ctx context.Context, info sessions.Info) error {
	p := a.d.Platform
	if info.Kind == kindBackground {
		cli, err := claudeOf(a.d.CLI)
		if err != nil {
			return err
		}
		path, err := claudecli.AttachCommandFile(a.d.RunDir, cli.Bin(), info.ShortID)
		if err != nil {
			return err
		}
		return p.OpenPath(ctx, path, terminalID)
	}
	app, openCwd, err := p.OwnerApp(info.PID, info.Cwd)
	if err != nil {
		// Codex usually runs in a shared background process, which may have no
		// window above it.
		if info.Source() == model.SourceCodex {
			return &caused{&Error{model.ErrFailed, "Open it at the computer"}, err}
		}
		return err
	}
	if err := p.OpenApp(ctx, app.ID); err != nil {
		return err
	}
	if app.ID == itermID {
		if link := itermLink(p, info.PID); link != "" {
			// The app is in front already, so this is not a failure. The link
			// and what the system says about it are not logged.
			if err := p.OpenURL(ctx, link); err != nil {
				a.d.Log.Warn("iTerm2 tab not shown")
			}
		}
	}
	if openCwd {
		return p.OpenPath(ctx, info.Cwd, app.ID)
	}
	return nil
}

// stop stops a background session at once, and an interactive one at its next
// step unless it is waiting for an answer.
func (a *Actions) stop(ctx context.Context, info sessions.Info) (model.ActionResponse, error) {
	var none model.ActionResponse
	done := model.ActionResponse{Status: statusOK}
	if !a.d.Broker.Can(info.Source()).Stop {
		return none, errStopThere
	}
	if info.Kind == kindBackground {
		cli, err := claudeOf(a.d.CLI)
		if err == nil {
			err = cli.Stop(ctx, info.ShortID)
		}
		if err != nil {
			return none, failure(err)
		}
		a.refresh()
		return done, nil
	}
	if !claude.InteractiveStop {
		return none, errStopThere
	}
	if !a.d.Broker.RequestStop(info.ID) {
		a.d.Sessions.SetStopping(info.ID, true)
		done.Message = "Stops at the next step"
	}
	return done, nil
}
