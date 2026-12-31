// Package native returns the platform of the system the program runs on.
package native

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"deck/internal/osx/apps"
	"deck/internal/osx/audio"
	"deck/internal/osx/input"
	"deck/internal/osx/shell"
	"deck/internal/platform"
)

const (
	shortcutsPath = "/usr/bin/shortcuts"
	// pipeDelay bounds the wait for output a child of a shortcut still holds.
	pipeDelay = time.Second
)

var errDashName = errors.New("a shortcut name can't start with a dash")

// darwin is macOS. The errors of the packages under it are passed on as they
// are, so errors.Is finds those of the platform package.
type darwin struct {
	shortcuts string        // the program that runs a shortcut
	sender    *input.Sender // of keys

	mu          sync.Mutex
	subscribers []func(platform.EventKind)
}

var _ platform.Platform = (*darwin)(nil)

// New returns the macOS platform. It is called once. inputOn is the user's
// switch for keys that type and press shortcuts.
func New(dataDir string, inputOn func() bool) (platform.Platform, error) {
	d := &darwin{
		shortcuts: shortcutsPath,
		sender:    input.New(input.Options{On: inputOn, Front: apps.Front, Name: appName}),
	}
	// Found out now: later the terminal that started the program may be gone.
	input.Info()
	apps.Observe(d.emit)
	audio.Observe(func() { d.emit(platform.AudioChanged) })
	if err := shell.RepairLoginItem(); err != nil {
		slog.Warn("login item not repaired", "err", err)
	}
	return d, nil
}

// emit gives an event to every subscriber.
func (d *darwin) emit(k platform.EventKind) {
	d.mu.Lock()
	subscribers := slices.Clone(d.subscribers)
	d.mu.Unlock()
	for _, fn := range subscribers {
		fn(k)
	}
}

func (d *darwin) Subscribe(fn func(platform.EventKind)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.subscribers = append(d.subscribers, fn)
}

func (d *darwin) OS() string { return "macos" }

func (d *darwin) Run(ctx context.Context, ready func(platform.UI), onMenu func(id string)) error {
	return shell.Run(ctx, ready, onMenu)
}

func (d *darwin) InstalledApps() ([]platform.App, error) { return apps.Installed() }

func (d *darwin) PinnedApps() ([]platform.App, error) { return apps.Pinned() }

func (d *darwin) RunningApps() []platform.App { return apps.Running() }

func (d *darwin) FrontApp() (platform.App, bool) { return apps.Front() }

func (d *darwin) IconPNG(appPath string, px int) ([]byte, error) { return apps.IconPNG(appPath, px) }

func (d *darwin) OpenApp(ctx context.Context, id string) error { return apps.Open(ctx, id) }

func (d *darwin) OpenPath(ctx context.Context, path, appID string) error {
	return apps.OpenPath(ctx, path, appID)
}

func (d *darwin) OpenURL(ctx context.Context, url string) error { return apps.OpenURL(ctx, url) }

func (d *darwin) Audio() (platform.Audio, error) { return audio.Get() }

func (d *darwin) SetVolume(pct int) error { return audio.SetVolume(pct) }

func (d *darwin) SetMuted(on bool) error { return audio.SetMuted(on) }

func (d *darwin) SetMicMuted(on bool) error { return audio.SetMicMuted(on) }

func (d *darwin) Lock() error { return shell.Lock() }

func (d *darwin) SetClipboard(text string) error { return shell.SetClipboard(text) }

// RunShortcut runs an Apple Shortcut. A name that the program would read as an
// option is refused.
func (d *darwin) RunShortcut(ctx context.Context, name string) error {
	if strings.HasPrefix(name, "-") {
		return errDashName
	}
	cmd := exec.CommandContext(ctx, d.shortcuts, "run", name)
	cmd.WaitDelay = pipeDelay
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("shortcut failed: %w", err)
	}
	return nil
}

func (d *darwin) OwnerApp(pid int, cwd string) (platform.App, bool, error) {
	return apps.Owner(pid, cwd)
}

func (d *darwin) ProcessEnv(pid int, name string) (string, bool) { return apps.ProcessEnv(pid, name) }

func (d *darwin) QRMatrix(text string) ([][]bool, error) { return shell.QRMatrix(text) }

func (d *darwin) Hostname() string { return apps.Hostname() }

func (d *darwin) KeepResponsive(on bool) { shell.KeepResponsive(on) }

func (d *darwin) ChooseFolder(ctx context.Context) (string, error) { return shell.ChooseFolder(ctx) }

func (d *darwin) LoginItem() bool { return shell.LoginItem() }

func (d *darwin) SetLoginItem(on bool) error { return shell.SetLoginItem(on) }

func (d *darwin) CanInput() bool { return input.Allowed() }

func (d *darwin) AskInput() { input.Ask() }

func (d *darwin) InputInfo() platform.InputInfo { return input.Info() }

func (d *darwin) SendKeys(ctx context.Context, keys, app string) error {
	return d.sender.Keys(ctx, keys, app)
}

func (d *darwin) SendText(ctx context.Context, text string, enter bool, app string) error {
	return d.sender.Text(ctx, text, enter, app)
}

func (d *darwin) SendMedia(op string) error { return d.sender.Media(op) }

// appName is the name of the app with the ID, for "Only in …": of a running app,
// else of an installed one, else "".
func appName(id string) string {
	if name := nameIn(apps.Running(), id); name != "" {
		return name
	}
	// A list that cannot be read is empty, and the ID is told instead.
	installed, _ := apps.Installed()
	return nameIn(installed, id)
}

func nameIn(list []platform.App, id string) string {
	for _, a := range list {
		if a.ID == id {
			return a.Name
		}
	}
	return ""
}
