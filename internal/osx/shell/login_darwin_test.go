package shell

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"deck/internal/brand"
)

// tempLaunchAgents points the login item at a temporary folder, which does not
// exist yet, and at the executable exe.
func tempLaunchAgents(t *testing.T, exe string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "LaunchAgents")
	oldDir, oldExe := launchAgentsDir, executable
	t.Cleanup(func() { launchAgentsDir, executable = oldDir, oldExe })
	launchAgentsDir = dir
	executable = func() (string, error) { return exe, nil }
	return dir
}

type agent struct {
	Label            string
	ProgramArguments []string
	RunAtLoad        bool
	ProcessType      string
}

// readAgent reads a property list the way macOS does.
func readAgent(t *testing.T, path string) agent {
	t.Helper()
	out, err := exec.Command("/usr/bin/plutil", "-convert", "json", "-o", "-", path).CombinedOutput()
	if err != nil {
		t.Fatalf("plutil: %v: %s", err, out)
	}
	var a agent
	if err := json.Unmarshal(out, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// The default is only read here, never used.
func TestLoginItemFolder(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "Library", "LaunchAgents"); launchAgentsDir != want {
		t.Errorf("folder = %q, want %q", launchAgentsDir, want)
	}
}

func TestLoginItemFile(t *testing.T) {
	dir := tempLaunchAgents(t, "/usr/local/bin/deck")
	path := filepath.Join(dir, "local.sidekey.agent.plist")
	if LoginItem() {
		t.Fatal("on before it was set")
	}

	// Twice, to replace a file that is there.
	for range 2 {
		if err := SetLoginItem(true); err != nil {
			t.Fatal(err)
		}
	}
	if !LoginItem() {
		t.Error("not on after SetLoginItem(true)")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("%d files in the folder, want 1", len(entries))
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const want = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>local.sidekey.agent</string>
	<key>ProgramArguments</key>
	<array>
		<string>/usr/local/bin/deck</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`
	if string(got) != want {
		t.Errorf("content:\n%s\nwant:\n%s", got, want)
	}
	a := readAgent(t, path)
	if a.Label != brand.LaunchAgent || !a.RunAtLoad || a.ProcessType != "Interactive" ||
		!slices.Equal(a.ProgramArguments, []string{"/usr/local/bin/deck"}) {
		t.Errorf("read as %+v", a)
	}

	for range 2 {
		if err := SetLoginItem(false); err != nil {
			t.Fatal(err)
		}
		if LoginItem() {
			t.Error("still on after SetLoginItem(false)")
		}
	}
}

func TestLoginItemEscapes(t *testing.T) {
	bundle := `/Users/x/A & <B> "c" 'd' é/Side key.app`
	dir := tempLaunchAgents(t, bundle+"/Contents/MacOS/deck")
	if err := SetLoginItem(true); err != nil {
		t.Fatal(err)
	}
	a := readAgent(t, filepath.Join(dir, brand.LaunchAgent+".plist"))
	if want := []string{"/usr/bin/open", "-g", bundle}; !slices.Equal(a.ProgramArguments, want) {
		t.Errorf("arguments = %q, want %q", a.ProgramArguments, want)
	}
}

func TestLoginItemWithoutHome(t *testing.T) {
	tempLaunchAgents(t, "/usr/local/bin/deck")
	launchAgentsDir = ""
	for _, on := range []bool{true, false} {
		if err := SetLoginItem(on); !errors.Is(err, errNoHome) {
			t.Errorf("SetLoginItem(%v): err = %v", on, err)
		}
	}
	if LoginItem() {
		t.Error("on without a home folder")
	}
}

func TestProgramArguments(t *testing.T) {
	open := func(bundle string) []string { return []string{"/usr/bin/open", "-g", bundle} }
	for _, c := range []struct {
		exe  string
		want []string
	}{
		{"/Applications/Sidekey.app/Contents/MacOS/sidekey", open("/Applications/Sidekey.app")},
		{"/a/Outer.app/Contents/Inner.app/Contents/MacOS/x", open("/a/Outer.app/Contents/Inner.app")},
		{"/usr/local/bin/deck", []string{"/usr/local/bin/deck"}},
		{"/a/deck.app", []string{"/a/deck.app"}},
		{"/a/x.application/deck", []string{"/a/x.application/deck"}},
		{"/a/.app/deck", []string{"/a/.app/deck"}},
		{"deck", []string{"deck"}},
	} {
		if got := programArguments(c.exe); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.exe, got, c.want)
		}
	}
}
