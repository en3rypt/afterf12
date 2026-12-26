package claudecli

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDeepLink(t *testing.T) {
	for _, c := range []struct{ cwd, prompt, want string }{
		{"/Users/me/Work/web", "", "claude-cli://open?cwd=%2FUsers%2Fme%2FWork%2Fweb"},
		{"/a b", "run tests", "claude-cli://open?cwd=%2Fa%20b&q=run%20tests"},
		{"/a+b", "1+1 & x=y?\n#é", "claude-cli://open?cwd=%2Fa%2Bb&q=1%2B1%20%26%20x%3Dy%3F%0A%23%C3%A9"},
	} {
		if got := DeepLink(c.cwd, c.prompt); got != c.want {
			t.Errorf("DeepLink(%q, %q) = %q, want %q", c.cwd, c.prompt, got, c.want)
		}
	}
}

func TestAttachCommandFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	path, err := AttachCommandFile(dir, "/Users/me/it's here/claude", "ab12cd34")
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "attach-ab12cd34.command") {
		t.Errorf("path = %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "#!/bin/zsh\nclear\nexec '/Users/me/it'\\''s here/claude' attach ab12cd34\n"
	if string(data) != want {
		t.Errorf("content = %q", data)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AttachCommandFile(dir, "/bin/claude", "ab12cd34"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}
	if _, err := AttachCommandFile(dir, "/bin/claude", "../x; rm"); err == nil {
		t.Error("bad ID accepted")
	}
	if _, err := AttachCommandFile(dir, "", "ab12cd34"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no program: %v", err)
	}
}
