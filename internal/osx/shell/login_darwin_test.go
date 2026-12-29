package shell

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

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
	dir := tempLaunchAgents(t, "/usr/local/bin/afterf12")
	path := filepath.Join(dir, "com.en3rypt.afterf12.agent.plist")
	if LoginItem() {
		t.Fatal("on before it was set")
	}

	// Twice, over a file that is there.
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
	<string>com.en3rypt.afterf12.agent</string>
	<key>ProgramArguments</key>
	<array>
		<string>/usr/local/bin/afterf12</string>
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
		!slices.Equal(a.ProgramArguments, []string{"/usr/local/bin/afterf12"}) {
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
	bundle := `/Users/x/A & <B> "c" 'd' é/AfterF12 Test.app`
	dir := tempLaunchAgents(t, bundle+"/Contents/MacOS/afterf12")
	if err := SetLoginItem(true); err != nil {
		t.Fatal(err)
	}
	a := readAgent(t, filepath.Join(dir, brand.LaunchAgent+".plist"))
	if want := []string{"/usr/bin/open", "-g", bundle}; !slices.Equal(a.ProgramArguments, want) {
		t.Errorf("arguments = %q, want %q", a.ProgramArguments, want)
	}
}

func TestLoginItemWithoutHome(t *testing.T) {
	tempLaunchAgents(t, "/usr/local/bin/afterf12")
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

// loginItemFor writes the login item as the program at exe would, into a
// temporary folder, and then runs as the program at now. It returns the file
// and its content.
func loginItemFor(t *testing.T, exe, now string) (string, []byte) {
	t.Helper()
	dir := tempLaunchAgents(t, exe)
	if err := SetLoginItem(true); err != nil {
		t.Fatal(err)
	}
	executable = func() (string, error) { return now, nil }
	path := filepath.Join(dir, brand.LaunchAgent+".plist")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, data
}

// repairKeeps repairs and expects the file at path to still hold want.
func repairKeeps(t *testing.T, path string, want []byte) {
	t.Helper()
	if err := RepairLoginItem(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("content changed:\n%s\nwant:\n%s", got, want)
	}
}

func TestRepairMovedApp(t *testing.T) {
	root := t.TempDir() // nothing is in it, so every path below is gone
	bundle := filepath.Join(root, "new", "AfterF12 & Test.app")
	for name, old := range map[string]string{
		"app":    filepath.Join(root, "old", "AfterF12.app", "Contents", "MacOS", "afterf12"),
		"binary": filepath.Join(root, "old", "deck"),
	} {
		t.Run(name, func(t *testing.T) {
			path, _ := loginItemFor(t, old, bundle+"/Contents/MacOS/afterf12")
			if err := RepairLoginItem(); err != nil {
				t.Fatal(err)
			}
			a := readAgent(t, path)
			if want := []string{"/usr/bin/open", "-g", bundle}; !slices.Equal(a.ProgramArguments, want) {
				t.Errorf("arguments = %q, want %q", a.ProgramArguments, want)
			}
		})
	}
}

func TestRepairKeepsWorkingEntry(t *testing.T) {
	root := t.TempDir()
	// The characters are escaped in the file.
	bundle := filepath.Join(root, `A & <B> "c" 'd' é.app`)
	binary := filepath.Join(root, "deck")
	if err := os.Mkdir(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, old := range map[string]string{
		"app":    bundle + "/Contents/MacOS/afterf12",
		"binary": binary,
	} {
		t.Run(name, func(t *testing.T) {
			path, data := loginItemFor(t, old, filepath.Join(root, "dev", "AfterF12.app", "Contents", "MacOS", "afterf12"))
			repairKeeps(t, path, data)
		})
	}
}

func TestRepairOutsideBundle(t *testing.T) {
	root := t.TempDir()
	path, data := loginItemFor(t, filepath.Join(root, "old", "deck"), filepath.Join(root, "new", "deck"))
	repairKeeps(t, path, data)
}

func TestRepairTranslocated(t *testing.T) {
	root := t.TempDir()
	path, data := loginItemFor(t, filepath.Join(root, "old", "deck"),
		filepath.Join(root, "AppTranslocation", "1234", "d", "AfterF12.app", "Contents", "MacOS", "afterf12"))
	repairKeeps(t, path, data)
}

func TestRepairWithoutLoginItem(t *testing.T) {
	dir := tempLaunchAgents(t, "/Applications/AfterF12.app/Contents/MacOS/afterf12")
	if err := RepairLoginItem(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder was made: err = %v", err)
	}
}

func TestRepairUnreadableEntry(t *testing.T) {
	dir := tempLaunchAgents(t, "/Applications/AfterF12.app/Contents/MacOS/afterf12")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, brand.LaunchAgent+".plist")
	data := []byte("<plist><dict>")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RepairLoginItem(); err == nil {
		t.Error("no error for a file that is cut off")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Errorf("content changed:\n%s", got)
	}
}

func TestSetLoginItemUnchanged(t *testing.T) {
	dir := tempLaunchAgents(t, "/usr/local/bin/afterf12")
	path := filepath.Join(dir, brand.LaunchAgent+".plist")
	if err := SetLoginItem(true); err != nil {
		t.Fatal(err)
	}
	past := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	modTime := func() time.Time {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.ModTime()
	}

	if err := SetLoginItem(true); err != nil {
		t.Fatal(err)
	}
	if got := modTime(); !got.Equal(past) {
		t.Errorf("written again: modified %v", got)
	}

	// Other content is still written.
	executable = func() (string, error) { return "/usr/local/bin/other", nil }
	if err := SetLoginItem(true); err != nil {
		t.Fatal(err)
	}
	if modTime().Equal(past) {
		t.Error("new content was not written")
	}
}

func TestProgramArguments(t *testing.T) {
	open := func(bundle string) []string { return []string{"/usr/bin/open", "-g", bundle} }
	for _, c := range []struct {
		exe  string
		want []string
	}{
		{"/Applications/AfterF12.app/Contents/MacOS/afterf12", open("/Applications/AfterF12.app")},
		{"/a/Outer.app/Contents/Inner.app/Contents/MacOS/x", open("/a/Outer.app/Contents/Inner.app")},
		{"/usr/local/bin/afterf12", []string{"/usr/local/bin/afterf12"}},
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
