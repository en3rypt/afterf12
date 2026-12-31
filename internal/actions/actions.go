// Package actions turns a key press or a session operation from the phone into
// its effect.
package actions

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"deck/internal/agent"
	"deck/internal/claudecli"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/sessions"
	"deck/internal/store"
)

// limit bounds one press or session operation. The phone gives up after 10 s,
// so it gets the real answer.
const limit = 8 * time.Second

// startLimit is how long starting Claude in the background may take.
const startLimit = 30 * time.Second

// startWait is how long a key waits for the outcome of that start. It is a
// variable so that a test can shorten it.
var startWait = 7 * time.Second

const statusOK = "ok"

// The answers of Press that are not "ok".
const (
	statusStarted = "started"
	statusBusy    = "busy"
)

// Error is a failure the phone is told about. Code is an error code of the
// model package and Message is what the page shows.
type Error struct{ Code, Message string }

// Error returns the message.
func (e *Error) Error() string { return e.Message }

// ErrForbidden is what a phone is told that lacks the right to what it asks.
var ErrForbidden = &Error{model.ErrForbidden, "Not allowed on this phone"}

// ErrNoPull is what a phone is told that asks about the pull request of a
// session that has none.
var ErrNoPull = &Error{model.ErrNotFound, "No pull request"}

var errNoKey = &Error{model.ErrNotFound, "This key no longer exists"}

// ErrOff is what is told to who asks to run, open or send what is switched off.
var ErrOff = &Error{model.ErrConflict, "Turn this on in the editor first"}

// errDraft is told of a key that lacks what it needs. Turning it on would not
// help, so it comes before ErrOff.
var errDraft = &Error{model.ErrConflict, "This key isn't finished"}

// switchedOff reports whether key can't be run: it is switched off, itself or
// through the macro it runs or the prompt it sends, or it is not finished.
func switchedOff(c model.Config, key model.Key) bool {
	act := key.Action
	switch {
	case key.Off, key.Draft:
		return true
	case act.Type == model.ActMacro:
		return slices.ContainsFunc(c.Macros, func(m model.Macro) bool { return m.ID == act.Macro && m.Off })
	case act.Type == model.ActClaudePrompt:
		return slices.ContainsFunc(c.Prompts, func(p model.Prompt) bool { return p.ID == act.Prompt && p.Off })
	}
	return false
}

// permit refuses an action of a type that needs a right may lacks, and one of an
// unknown type.
func permit(action string, may model.List[string]) error {
	need, known := model.NeedOf(action)
	if !known || need != "" && !model.Allows(may, need) {
		return ErrForbidden
	}
	return nil
}

// caused is a failure together with the error behind it, which is for the log
// only. errors.As finds the *Error that may be shown.
type caused struct {
	shown *Error
	cause error
}

func (c *caused) Error() string   { return c.cause.Error() }
func (c *caused) Unwrap() []error { return []error{c.shown, c.cause} }

// withheld hides the text of an error from a call that was given an address, a
// prompt or clipboard text, because the system may repeat it and none of them
// may be logged. errors.Is still works.
type withheld struct{ err error }

func (w withheld) Error() string { return macro.ErrorText(w.err) + " (error text withheld)" }
func (w withheld) Unwrap() error { return w.err }

func private(err error) error {
	if err == nil {
		return nil
	}
	return withheld{err}
}

// failure turns an error of an effect into what the phone is told: the text of
// a failed platform call, or one that Claude Code's own error carries.
func failure(err error) error {
	var shown *Error
	if errors.As(err, &shown) {
		return err
	}
	message := macro.ErrorText(err)
	for _, known := range []error{claudecli.ErrNotFound, claudecli.ErrUntrusted, claudecli.ErrPrompt, macro.ErrTooMany} {
		if errors.Is(err, known) {
			message = known.Error()
			break
		}
	}
	return &caused{&Error{model.ErrFailed, message}, err}
}

// Scripts runs the commands of the script keys, *script.Runner.
type Scripts interface {
	// Press is a tap on a key. started is false if it already runs; known is
	// false if there is no such script key.
	Press(keyID string) (started, known bool)
}

// Deps is what the actions work with.
type Deps struct {
	Store    *store.Store
	Platform platform.Platform
	Macros   *macro.Engine
	Broker   *agent.Broker
	CLI      func() *claudecli.CLI
	Sessions *sessions.Table
	Follow   Follower // sends a stored prompt to a session; nil means that none waits
	Talk     Talk     // the conversations, which take a sent prompt; nil means none
	Scripts  Scripts  // the script keys; nil means that none runs
	RunDir   string
	Refresh  func()       // Refresh asks for a roster poll
	Log      *slog.Logger // nil discards
	// Ctx ends when the program is to stop, and a press with it. nil: never.
	Ctx context.Context
}

// Actions carries out what the phone asks for. It is safe for concurrent use.
type Actions struct{ d Deps }

// New returns the actions.
func New(d Deps) *Actions {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	return &Actions{d: d}
}

// Press runs the key with the ID, if a phone that has the rights may run it and
// it is not switched off. held says that the key was held down. A failure is an
// *Error, found with errors.As.
func (a *Actions) Press(ctx context.Context, keyID string, held bool, may model.List[string]) (model.ActionResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if a.d.Ctx != nil {
		defer context.AfterFunc(a.d.Ctx, cancel)()
	}

	var none model.ActionResponse
	config, _ := a.d.Store.Config()
	key, ok := findKey(config, keyID)
	if !ok {
		return none, errNoKey
	}
	// The key that is checked is the one that is run.
	if err := permit(key.Action.Type, may); err != nil {
		return none, err
	}
	if key.Draft {
		return none, errDraft
	}
	if switchedOff(config, key) {
		return none, ErrOff
	}
	if key.Hold && !held {
		return none, &Error{model.ErrHold, "Hold to run"}
	}

	var err error
	switch act := key.Action; act.Type {
	case model.ActApp:
		err = a.d.Platform.OpenApp(ctx, act.App)
	case model.ActURL:
		err = private(a.d.Platform.OpenURL(ctx, act.URL))
	case model.ActMacro:
		return a.startMacro(config, act.Macro)
	case model.ActSystem:
		err = macro.System(a.d.Platform, act.Op, nil)
	case model.ActClipboard:
		err = private(a.d.Platform.SetClipboard(act.Text))
	case model.ActShortcut:
		err = a.d.Platform.RunShortcut(ctx, act.Name)
		// A failure without a text of its own reads as it does in a macro.
		if err != nil && macro.ErrorText(err) == "Didn't work" {
			err = &caused{&Error{model.ErrFailed, "Shortcut failed"}, err}
		}
	case model.ActClaudeNew:
		err = a.newSession(ctx, config, act)
	case model.ActInputKeys:
		err = private(a.d.Platform.SendKeys(ctx, act.Keys, act.App))
	case model.ActInputText:
		err = private(a.d.Platform.SendText(ctx, act.Text, act.Enter, act.App))
	case model.ActWidgetScript:
		return a.runScript(key.ID)
	default:
		return none, &Error{model.ErrInvalid, "This key is handled on the phone"}
	}
	if err != nil {
		return none, failure(err)
	}
	return model.ActionResponse{Status: statusOK}, nil
}

// Need is the right that the stored key with the ID needs, "" for none.
func (a *Actions) Need(keyID string) string {
	config, _ := a.d.Store.Config()
	key, ok := findKey(config, keyID)
	if !ok {
		return ""
	}
	need, _ := model.NeedOf(key.Action.Type)
	return need
}

// Slide sets the volume to value, from 0 to 100, where the slider with the ID
// was moved to, if a phone that has the rights may move it and it is not
// switched off. A missing value is refused. It can do nothing but set the
// volume. A failure is an *Error, found with errors.As.
func (a *Actions) Slide(_ context.Context, keyID string, value *int, may model.List[string]) (model.ActionResponse, error) {
	var none model.ActionResponse
	config, _ := a.d.Store.Config()
	key, ok := findKey(config, keyID)
	if !ok {
		return none, errNoKey
	}
	// As in Press, the right comes first.
	if err := permit(key.Action.Type, may); err != nil {
		return none, err
	}
	if key.Action.Type != model.ActSliderVolume {
		return none, &Error{model.ErrInvalid, "This key isn't a slider"}
	}
	if key.Draft {
		return none, errDraft
	}
	if switchedOff(config, key) {
		return none, ErrOff
	}
	if value == nil || *value < 0 || *value > 100 {
		return none, &Error{model.ErrInvalid, "The request isn't valid"}
	}
	if err := a.d.Platform.SetVolume(*value); err != nil {
		return none, failure(err)
	}
	return model.ActionResponse{Status: statusOK}, nil
}

func (a *Actions) startMacro(config model.Config, id string) (model.ActionResponse, error) {
	var none model.ActionResponse
	i := slices.IndexFunc(config.Macros, func(m model.Macro) bool { return m.ID == id })
	if i < 0 {
		return none, &Error{model.ErrNotFound, "This macro no longer exists"}
	}
	runID, err := a.d.Macros.Start(config.Macros[i], config.Projects)
	switch {
	case errors.Is(err, macro.ErrBusy):
		return model.ActionResponse{Status: statusBusy}, nil
	case err != nil:
		return none, failure(err)
	}
	return model.ActionResponse{Status: statusStarted, RunID: runID}, nil
}

// runScript taps the script key with the ID. The command is the stored one: the
// phone names only the key.
func (a *Actions) runScript(keyID string) (model.ActionResponse, error) {
	var none model.ActionResponse
	if a.d.Scripts == nil {
		return none, errNoKey
	}
	switch started, known := a.d.Scripts.Press(keyID); {
	case !known: // removed since the key was found
		return none, errNoKey
	case !started:
		return model.ActionResponse{Status: statusBusy}, nil
	}
	return model.ActionResponse{Status: statusStarted}, nil
}

func findKey(config model.Config, id string) (model.Key, bool) {
	for _, profile := range config.Profiles {
		for _, page := range profile.Pages {
			for _, key := range page.Keys {
				if key.ID == id {
					return key, true
				}
			}
		}
	}
	return model.Key{}, false
}

func (a *Actions) refresh() {
	if a.d.Refresh != nil {
		a.d.Refresh()
	}
}
