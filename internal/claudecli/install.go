package claudecli

import (
	"fmt"
	"strconv"

	"deck/internal/hookfile"
)

// The errors of editing a settings file.
var (
	// ErrChanged means the file is no longer the one the plan was made from.
	ErrChanged = hookfile.ErrChanged
	// ErrInvalidJSON means the settings file cannot be read as JSON.
	ErrInvalidJSON = hookfile.ErrInvalidJSON
	// ErrShape means the settings file is JSON but not laid out as expected.
	ErrShape = hookfile.ErrShape
)

const permissionEvent = "PermissionRequest"

// Plan is a change to a settings file that has not been made yet.
type Plan = hookfile.Plan

type hookEvent struct {
	name    string
	matcher string // left out when empty
	curlMax int    // seconds
	timeout int    // seconds
}

func hookEvents() []hookEvent {
	return []hookEvent{
		{permissionEvent, "*", 590, 600},
		{"PreToolUse", "*", 3, 5},
		{"PostToolUse", "*", 3, 5},
		{"PostToolUseFailure", "*", 3, 5},
		{"UserPromptSubmit", "", 3, 5},
		{"Stop", "", 3, 5},
		{"StopFailure", "", 3, 5},
		{"Interrupt", "", 3, 5},
		{"SessionStart", "", 3, 5},
		{"Notification", "permission_prompt|elicitation_dialog", 3, 5},
		{"SessionEnd", "", 1, 2},
	}
}

// Events returns the names of the events that get a hook.
func Events() []string {
	var names []string
	for _, e := range hookEvents() {
		names = append(names, e.name)
	}
	return names
}

// HookCommand returns the shell command Claude Code runs for event. It sends the
// payload to the agent and always succeeds.
func HookCommand(event, hdrPath string, port int) string {
	curlMax := 3
	for _, e := range hookEvents() {
		if e.name == event {
			curlMax = e.curlMax
		}
	}
	return "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m " + strconv.Itoa(curlMax) +
		" -H 'Content-Type: application/json' -H @" + shellQuote(hdrPath) +
		` -H "X-Deck-Ppid: $PPID" -H "X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT" --data-binary @- ` +
		shellQuote("http://"+marker(port)+event) + "; exit 0"
}

// PlanInstall works out how settingsPath changes when the hooks are added. It
// writes nothing.
func PlanInstall(settingsPath, hdrPath string, port int) (Plan, error) {
	var events []hookfile.Event
	for _, e := range hookEvents() {
		events = append(events, hookfile.Event{
			Name: e.name, Matcher: e.matcher, Command: HookCommand(e.name, hdrPath, port), Timeout: e.timeout,
		})
	}
	return hookfile.PlanInstall(settingsPath, marker(port), events)
}

// Install makes the planned change and returns the path of the backup, which is
// "" if there was no file.
func Install(p Plan) (backup string, err error) {
	return hookfile.Install(p)
}

// Uninstall removes our handlers from settingsPath and says how many there were.
func Uninstall(settingsPath string, port int) (removed int, err error) {
	return hookfile.Uninstall(settingsPath, marker(port))
}

// Status says whether any of our handlers is in settingsPath, and which other
// tools answer permission prompts.
func Status(settingsPath string, port int) (installed bool, foreign []string, err error) {
	return hookfile.Status(settingsPath, marker(port))
}

// marker is the text that tells our handlers from others.
func marker(port int) string {
	return fmt.Sprintf("127.0.0.1:%d/hook/v1/", port)
}
