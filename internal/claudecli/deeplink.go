package claudecli

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// DeepLink returns the link that opens a new session in cwd with the prompt
// filled in.
func DeepLink(cwd, prompt string) string {
	link := "claude-cli://open?cwd=" + escape(cwd)
	if prompt != "" {
		link += "&q=" + escape(prompt)
	}
	return link
}

// escape query-escapes s, writing spaces as %20. A literal plus is already
// escaped as %2B, so every plus left stands for a space.
func escape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// AttachCommandFile writes a .command file in dir that attaches a terminal to a
// background session, and returns its path.
func AttachCommandFile(dir, bin, id string) (string, error) {
	if bin == "" {
		return "", ErrNotFound
	}
	// The ID becomes part of a file name and of a script.
	if !sessionIDPattern.MatchString(id) {
		return "", errSessionID
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "attach-"+id+".command")
	script := "#!/bin/zsh\nclear\nexec " + shellQuote(bin) + " attach " + id + "\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		return "", err
	}
	// WriteFile keeps the mode of an existing file and applies the umask.
	if err := os.Chmod(path, 0o700); err != nil {
		return "", err
	}
	return path, nil
}

// shellQuote puts s in single quotes for the shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
