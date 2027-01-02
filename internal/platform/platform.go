// Package platform is the only seam between the program and the operating
// system.
package platform

import (
	"context"
	"errors"
)

// ErrUnsupported is returned for anything this system cannot do.
var ErrUnsupported = errors.New("unsupported on this system")

// Errors that have a text of their own on a key. Compare them with errors.Is.
var (
	ErrAppNotFound  = errors.New("app not found")
	ErrFileNotFound = errors.New("file not found")
	ErrNoVolume     = errors.New("no volume control")
	ErrNoMic        = errors.New("no microphone")
)

// App is an application.
type App struct{ ID, Name, Path string }

// Audio is the sound and microphone state.
type Audio struct {
	Volume                  int
	Muted, MicMuted, HasMic bool
	HasVolume               bool // there is an output whose volume can be set
}

// EventKind says what changed.
type EventKind int

// Kinds of change.
const (
	AppsChanged EventKind = iota
	FrontChanged
	AudioChanged
	Woke
)

// MenuItem is one entry of the menu bar menu.
type MenuItem struct {
	ID, Title                    string
	Checked, Disabled, Separator bool
}

// MenuReopen is given to Run's onMenu when the user opens the app again while
// it runs.
const MenuReopen = "reopen"

// UI controls the menu bar item.
type UI interface {
	SetMenu(items []MenuItem)
	SetAttention(on bool)
}

// Platform is what the program needs from the operating system.
type Platform interface {
	OS() string                                                            // "macos" | "windows"
	Run(ctx context.Context, ready func(UI), onMenu func(id string)) error // blocks the main thread
	Subscribe(func(EventKind))                                             // called from any goroutine; must not block
	InstalledApps() ([]App, error)
	PinnedApps() ([]App, error)
	RunningApps() []App
	FrontApp() (App, bool)
	IconPNG(appPath string, px int) ([]byte, error)
	OpenApp(ctx context.Context, id string) error
	OpenPath(ctx context.Context, path, appID string) error // appID "" = default app
	OpenURL(ctx context.Context, url string) error
	Audio() (Audio, error)
	SetVolume(pct int) error
	SetMuted(on bool) error
	SetMicMuted(on bool) error
	Lock() error
	SetClipboard(text string) error
	RunShortcut(ctx context.Context, name string) error
	OwnerApp(pid int, cwd string) (app App, openCwd bool, err error)
	// ProcessEnv returns one environment variable of a running process of this
	// user. ok is false if the process, the variable or the right to read it is
	// missing.
	ProcessEnv(pid int, name string) (value string, ok bool)
	QRMatrix(text string) ([][]bool, error)
	Hostname() string // "name.local" or ""
	KeepResponsive(on bool)
	// ChooseFolder shows the system's own window for choosing a folder and returns
	// its path, "" if the user gave up. It waits until then or until ctx ends.
	ChooseFolder(ctx context.Context) (string, error)
	LoginItem() bool
	SetLoginItem(on bool) error
	// CanInput reports whether this program may send keys. It asks nobody.
	CanInput() bool
	// AskInput asks the system to ask the user for that permission. Only the
	// button in the editor leads here.
	AskInput()
	// InputInfo is what the editor tells about that permission. It asks nobody.
	InputInfo() InputInfo
	// The three Send functions send keys. Without the switch given to the
	// platform, or without the permission, they send nothing and return
	// ErrInputNotAllowed. Unsupported returns ErrUnsupported.
	//
	// SendKeys presses the shortcut keys, such as "cmd+shift+p". app is the only
	// app that may be in front; "*" and "" are any.
	SendKeys(ctx context.Context, keys, app string) error
	// SendText types text, and then Return if enter is true. app is the only app
	// that may be in front, "*" for any.
	SendText(ctx context.Context, text string, enter bool, app string) error
	// SendMedia presses a media key. op is "media.play", "media.next" or
	// "media.back".
	SendMedia(op string) error
}
