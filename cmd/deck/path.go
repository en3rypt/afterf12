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
	pathLimit    = 15 * time.Second
	fallbackPath = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
)

// resolvePath returns the PATH of the user's shell, because a program started by
// launchd has a minimal one. shell is "" on a system without one to ask. What
// the shell gave is kept in the file saved, for a later start that gets nothing:
// one slow login must not leave every macro without the user's tools.
func resolvePath(ctx context.Context, shell, saved string, limit time.Duration, log *slog.Logger) string {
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
		if err := savePath(saved, path); err != nil {
			log.Warn("PATH not saved", "err", err)
		}
		return path
	}
	if path, ok := savedPath(saved); ok {
		log.Warn("PATH not read from the shell, using the saved one", "err", err)
		return path
	}
	log.Warn("PATH not read from the shell, using the usual folders", "err", err)
	return fallbackPath
}

// savePath writes the PATH to file, for the user's eyes only.
func savePath(file, path string) error {
	if err := os.WriteFile(file, []byte(path), 0o600); err != nil {
		return err
	}
	// A file that was already there keeps its mode otherwise.
	return os.Chmod(file, 0o600)
}

// savedPath reads what savePath wrote.
func savedPath(file string) (string, bool) {
	data, err := os.ReadFile(file)
	path := strings.TrimSpace(string(data))
	return path, err == nil && strings.Contains(path, "/")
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
