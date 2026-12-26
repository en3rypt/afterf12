package main

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeShell writes a script that stands in for the user's shell.
func fakeShell(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// wantSaved checks what the file holds and who may read it.
func wantSaved(t *testing.T, file, want string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil || string(data) != want {
		t.Fatalf("saved %q, %v, want %q", data, err, want)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
}

func TestPathSavedAndReused(t *testing.T) {
	logDuration(t)
	log := slog.New(slog.DiscardHandler)
	file := filepath.Join(t.TempDir(), "path")
	resolve := func(body string, limit time.Duration) string {
		return resolvePath(t.Context(), fakeShell(t, body), file, limit, log)
	}

	const first, second = "/from/shell:/usr/bin:/bin", "/from/a later/shell:/bin"
	if got := resolve(`printf '\n__P__`+first+`'`, time.Minute); got != first {
		t.Fatalf("asked: %q", got)
	}
	wantSaved(t, file, first)

	// The next success replaces it, and closes a file others could read.
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolve(`printf '\n__P__`+second+`'`, time.Minute); got != second {
		t.Fatalf("asked again: %q", got)
	}
	wantSaved(t, file, second)

	// Without an answer the saved PATH stands in.
	for name, c := range map[string]struct {
		body  string
		limit time.Duration
	}{
		"failing": {"exit 1", time.Minute},
		"silent":  {"true", time.Minute},
		"hanging": {"sleep 60", 200 * time.Millisecond},
	} {
		before := time.Now()
		if got := resolve(c.body, c.limit); got != second {
			t.Errorf("%s: %q", name, got)
		}
		if d := time.Since(before); d > 30*time.Second {
			t.Errorf("%s took %v", name, d)
		}
		wantSaved(t, file, second)
	}
}

func TestPathFallback(t *testing.T) {
	logDuration(t)
	log := slog.New(slog.DiscardHandler)
	failing := fakeShell(t, "exit 1")
	dir := t.TempDir()

	missing := filepath.Join(dir, "path")
	if got := resolvePath(t.Context(), failing, missing, time.Minute, log); got != fallbackPath {
		t.Errorf("nothing saved: %q", got)
	}
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a failed lookup was saved: %v", err)
	}
	for _, content := range []string{"", "  \n", "not a path"} {
		file := filepath.Join(t.TempDir(), "path")
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := resolvePath(t.Context(), failing, file, time.Minute, log); got != fallbackPath {
			t.Errorf("saved %q: %q", content, got)
		}
	}

	// A PATH that cannot be saved is used all the same.
	nowhere := filepath.Join(dir, "no such folder", "path")
	shell := fakeShell(t, `printf '\n__P__/from/shell'`)
	if got := resolvePath(t.Context(), shell, nowhere, time.Minute, log); got != "/from/shell" {
		t.Errorf("not saved: %q", got)
	}
}
