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

func TestFoldersEmbedded(t *testing.T) {
	for _, dir := range []string{"shared", "phone", "admin", "setup"} {
		entries, err := FS.ReadDir(dir)
		if err != nil || len(entries) == 0 {
			t.Errorf("%s: %d entries, err %v", dir, len(entries), err)
		}
	}
}
