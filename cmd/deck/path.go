package main

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	pathMarker   = "__P__"
	pathScript   = `printf "\n` + pathMarker + `%s" "$PATH"`
	pathLimit    = 5 * time.Second
	fallbackPath = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
)

// resolvePath returns the PATH of the user's shell, because a program started by
// launchd has a minimal one. shell is "" on a system without one to ask.
func resolvePath(ctx context.Context, shell string, limit time.Duration, log *slog.Logger) string {
	if shell == "" {
		return os.Getenv("PATH")
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-lic", pathScript)
	cmd.WaitDelay = time.Second // a child of the shell may keep its output open
	ownSession(cmd)
	out, err := cmd.Output()
	// What was printed counts, even if the shell then failed.
	if path, ok := parsePath(string(out)); ok {
		return path
	}
	log.Warn("PATH not read from the shell, using the usual folders", "err", err)
	return fallbackPath
}

// parsePath finds the PATH in the output of the shell, whose startup files may
// print before and after it.
func parsePath(out string) (string, bool) {
	i := strings.LastIndex(out, "\n"+pathMarker)
	if i < 0 {
		return "", false
	}
	path, _, _ := strings.Cut(out[i+1+len(pathMarker):], "\n")
	path = strings.TrimSpace(path)
	return path, strings.Contains(path, "/")
}
