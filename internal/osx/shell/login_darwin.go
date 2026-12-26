package shell

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"deck/internal/brand"
)

var errNoHome = errors.New("cannot find the home folder")

// Tests replace these, so that they never touch the real folder.
var (
	launchAgentsDir = userLaunchAgentsDir()
	executable      = os.Executable
)

// userLaunchAgentsDir is "" without a home folder.
func userLaunchAgentsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "LaunchAgents")
}

func loginItemPath() (string, error) {
	if launchAgentsDir == "" {
		return "", errNoHome
	}
	return filepath.Join(launchAgentsDir, brand.LaunchAgent+".plist"), nil
}

// LoginItem reports whether the program starts at login.
func LoginItem() bool {
	path, err := loginItemPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

// SetLoginItem writes or removes the LaunchAgent that starts the program at
// login. It takes effect at the next login. A file that already has the right
// content is not written again.
func SetLoginItem(on bool) error {
	path, err := loginItemPath()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	data := launchAgent(programArguments(exe))
	// macOS announces a new background item when the file is written.
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return writeFile(path, data)
}

// RepairLoginItem points the login item at this app if the app it names is
// gone, as after moving it. Otherwise it changes nothing.
func RepairLoginItem() error {
	path, err := loginItemPath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	started, err := startedPath(data)
	if err != nil || started == "" {
		return err
	}
	// Only a path that is surely gone is replaced.
	if _, err := os.Stat(started); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	// Only an app bundle takes over, and not from the temporary place where
	// macOS runs a downloaded app.
	if len(programArguments(exe)) == 1 || strings.Contains(exe, "/AppTranslocation/") {
		return nil
	}
	return SetLoginItem(true)
}

// startedPath is the last string of ProgramArguments in a property list, or ""
// if there is none.
func startedPath(data []byte) (string, error) {
	var plist struct {
		Dict struct {
			// Keys and values, in turn.
			Items []struct {
				XMLName xml.Name
				Text    string   `xml:",chardata"`
				Strings []string `xml:"string"`
			} `xml:",any"`
		} `xml:"dict"`
	}
	if err := xml.Unmarshal(data, &plist); err != nil {
		return "", err
	}
	items := plist.Dict.Items
	for i := 0; i+1 < len(items); i += 2 {
		if items[i].XMLName.Local == "key" && items[i].Text == "ProgramArguments" {
			if args := items[i+1].Strings; len(args) > 0 {
				return args[len(args)-1], nil
			}
		}
	}
	return "", nil
}

// programArguments is what launchd runs. An executable inside an app bundle is
// started by opening the bundle.
func programArguments(exe string) []string {
	for dir := filepath.Dir(exe); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if name := filepath.Base(dir); strings.HasSuffix(name, ".app") && name != ".app" {
			return []string{"/usr/bin/open", "-g", dir}
		}
	}
	return []string{exe}
}

// launchAgent is the property list.
func launchAgent(args []string) []byte {
	var b bytes.Buffer
	text := func(indent, s string) {
		b.WriteString(indent + "<string>")
		xml.EscapeText(&b, []byte(s)) // a Buffer does not fail
		b.WriteString("</string>\n")
	}
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
`)
	text("\t", brand.LaunchAgent)
	b.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	for _, a := range args {
		text("\t\t", a)
	}
	b.WriteString(`	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`)
	return b.Bytes()
}

// writeFile puts data at path, mode 0644, in one step.
func writeFile(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// The name does not end in .plist, so launchd ignores it.
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
