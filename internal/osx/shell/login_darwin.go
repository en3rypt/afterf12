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
// login. It takes effect at the next login.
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
	return writeFile(path, launchAgent(programArguments(exe)))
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
