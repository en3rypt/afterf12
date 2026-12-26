package codex

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"deck/internal/hookfile"
	"deck/internal/model"
)

// The files with company rules, outside the Codex folder. They are only read.
const (
	RequirementsFile = "/etc/codex/requirements.toml"
	PreferencesFile  = "/Library/Managed Preferences/com.openai.codex.plist"
)

// What CodexStatus.Policy says.
const (
	policyOK      = "ok"
	policyManaged = "managed"
	policyBlocked = "blocked"
)

// hook is one hook to add. Codex's trust in it covers the event, the matcher,
// the limit, the status text, the asynchronous mark and the command, so a change
// to any of them makes the user trust the hooks again.
type hook struct {
	event   string
	matcher string // left out when empty
	status  string // shown by Codex while it waits
	curlMax int    // seconds
	timeout int    // seconds
	async   bool   // Codex doesn't wait
}

func hooks() []hook {
	return []hook{
		{event: evPermissionRequest, matcher: "*", status: "Checking your phone", curlMax: 55, timeout: 60},
		{event: evSessionStart, curlMax: 3, timeout: 5, async: true},
		{event: evUserPromptSubmit, curlMax: 3, timeout: 5, async: true},
		{event: evStop, curlMax: 3, timeout: 5, async: true},
		{event: evPostToolUse, matcher: "*", curlMax: 3, timeout: 5, async: true},
		{event: evInterrupt, curlMax: 2, timeout: 3},
		{event: evSessionEnd, curlMax: 2, timeout: 3},
	}
}

func installed(event string) bool {
	return slices.ContainsFunc(hooks(), func(h hook) bool { return h.event == event })
}

// Events returns the names of the events that get a hook.
func Events() []string {
	var names []string
	for _, h := range hooks() {
		names = append(names, h.event)
	}
	return names
}

// HooksFile returns the file that holds the hooks in the Codex folder dir.
func HooksFile(dir string) string { return filepath.Join(dir, "hooks.json") }

// HookCommand returns the shell command Codex runs for event. It sends the
// payload to the program and always succeeds.
func HookCommand(event, hdrPath string, port int) string {
	curlMax := 3
	for _, h := range hooks() {
		if h.event == event {
			curlMax = h.curlMax
		}
	}
	return "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m " + strconv.Itoa(curlMax) +
		" -H 'Content-Type: application/json' -H @" + shellQuote(hdrPath) +
		` -H "X-Deck-Ppid: $PPID" --data-binary @- ` +
		shellQuote("http://"+marker(port)+event) + "; exit 0"
}

// PlanInstall works out how hooks.json in dir changes when the hooks are added.
// It writes nothing. A file that Codex would refuse as a whole, for a top-level
// key it doesn't know, is refused with hookfile.ErrShape.
func PlanInstall(dir, hdrPath string, port int) (hookfile.Plan, error) {
	path := HooksFile(dir)
	if err := knownKeys(path); err != nil {
		return hookfile.Plan{}, err
	}
	var events []hookfile.Event
	for _, h := range hooks() {
		events = append(events, hookfile.Event{
			Name: h.event, Matcher: h.matcher, Command: HookCommand(h.event, hdrPath, port),
			Status: h.status, Timeout: h.timeout, Async: h.async,
		})
	}
	return hookfile.PlanInstall(path, marker(port), events)
}

// knownKeys refuses a file with a top-level key other than "hooks" and
// "description". What is no JSON object is left to hookfile to refuse.
func knownKeys(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(data, &top) != nil {
		return nil
	}
	for key := range top {
		if key != "hooks" && key != "description" {
			return hookfile.ErrShape
		}
	}
	return nil
}

// Install makes the planned change and returns the path of the backup, which is
// "" if there was no file.
func Install(p hookfile.Plan) (backup string, err error) {
	return hookfile.Install(p)
}

// Uninstall removes our handlers from hooks.json in dir and says how many there
// were.
func Uninstall(dir string, port int) (removed int, err error) {
	return hookfile.Uninstall(HooksFile(dir), marker(port))
}

// Status describes the Codex folder dir and the company rules in the files
// requirements and preferences, which are RequirementsFile and PreferencesFile.
// Everything is only read. Seen is left false. The error is that of hooks.json;
// the other fields hold what they can even then.
func Status(dir, requirements, preferences string, port int) (model.CodexStatus, error) {
	info, err := os.Stat(dir)
	status := model.CodexStatus{
		Found:  err == nil && info.IsDir(),
		Policy: policy(requirements, preferences),
		Both: hasLine(filepath.Join(dir, "config.toml"), func(line string) bool {
			return strings.HasPrefix(line, "[[hooks.")
		}),
	}
	status.Installed, _, err = hookfile.Status(HooksFile(dir), marker(port))
	// Without a folder there is no file, and nothing to report.
	if !status.Found {
		err = nil
	}
	return status, err
}

// policy says what the company rules leave of added hooks.
func policy(requirements, preferences string) string {
	managedOnly := func(line string) bool { return strings.TrimSpace(line) == "allow_managed_hooks_only = true" }
	switch {
	case hasLine(requirements, managedOnly):
		return policyBlocked
	case exists(requirements) || exists(preferences):
		return policyManaged
	}
	return policyOK
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// hasLine reports whether the file at path can be read and has a line that match
// accepts.
func hasLine(path string, match func(string) bool) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for line := range bytes.Lines(data) {
		if match(strings.TrimRight(string(line), "\r\n")) {
			return true
		}
	}
	return false
}

// marker is the text that tells our handlers from others.
func marker(port int) string {
	return fmt.Sprintf("127.0.0.1:%d/hook/v1/codex/", port)
}

// shellQuote puts s in single quotes for the shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
