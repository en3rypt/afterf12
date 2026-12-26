package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

func TestSymbolNames(t *testing.T) {
	src, err := FS.ReadFile("shared/symbols.js")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(src), "export const SYMBOLS = {")
	block, _, closed := strings.Cut(rest, "\n};")
	if !found || !closed {
		t.Fatal("SYMBOLS object not found")
	}
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^\s*'?([a-z-]+)'?:\s*'`).FindAllStringSubmatch(block, -1) {
		names = append(names, m[1])
	}
	if !slices.Equal(names, model.Symbols) {
		t.Errorf("symbols.js has %v, model.Symbols is %v", names, model.Symbols)
	}
}

// The setup page is served unencrypted, so it must show no fingerprint of its
// own, and it has no link into the phone's settings.
func TestRule36(t *testing.T) {
	entries, err := FS.ReadDir("setup")
	if err != nil || len(entries) == 0 {
		t.Fatalf("setup: %d entries, err %v", len(entries), err)
	}
	link := regexp.MustCompile(`(?i)intent:`)
	pairs := regexp.MustCompile(`(?i)[0-9a-f]{2}:[0-9a-f]{2}:`)
	for _, entry := range entries {
		src, err := FS.ReadFile("setup/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []*regexp.Regexp{link, pairs} {
			if found := banned.Find(src); found != nil {
				t.Errorf("setup/%s has %q", entry.Name(), found)
			}
		}
	}
}

// Only these folders are in the program, so the test page is not.
func TestRule37(t *testing.T) {
	entries, err := FS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{"admin", "phone", "setup", "shared"}; !slices.Equal(names, want) {
		t.Errorf("embedded are %v, want %v", names, want)
	}
}

func TestFoldersEmbedded(t *testing.T) {
	for _, dir := range []string{"shared", "phone", "admin", "setup"} {
		entries, err := FS.ReadDir(dir)
		if err != nil || len(entries) == 0 {
			t.Errorf("%s: %d entries, err %v", dir, len(entries), err)
		}
	}
}
