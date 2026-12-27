// Package native returns the platform of the system the program runs on.
package native

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"deck/internal/platform"
)

type windows struct{ platform.Unsupported }

// New returns the Windows platform, which sends no keys.
func New(dataDir string, inputOn func() bool) (platform.Platform, error) {
	return windows{}, nil
}

func (windows) OS() string { return "windows" }

func (windows) Hostname() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return ""
	}
	return strings.ToLower(name) + ".local"
}

func (windows) OpenURL(ctx context.Context, url string) error {
	return open(ctx, url)
}

func (windows) OpenPath(ctx context.Context, path, appID string) error {
	if appID != "" {
		return platform.ErrUnsupported
	}
	return open(ctx, path)
}

func open(ctx context.Context, arg string) error {
	return exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", arg).Run()
}
