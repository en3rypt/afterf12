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

// The waiting hook is a second handler on Stop. It runs in the background until
// a stored prompt is sent to its session, and curl gives up shortly before
// Claude Code would end it.
const (
	followEvent   = "Stop"
	followPath    = "follow" // after the marker, where an event's name would be
	followCurlMax = 28790    // seconds: 8 hours less 10
	followTimeout = 28800    // seconds
)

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
	return curlCommand(event, hdrPath, port, curlMax) + "; exit 0"
}

// curlCommand sends the payload to the address that ends in path, and writes
// the answer out.
func curlCommand(path, hdrPath string, port, curlMax int) string {
	return "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m " + strconv.Itoa(curlMax) +
		" -H 'Content-Type: application/json' -H @" + shellQuote(hdrPath) +
		` -H "X-Deck-Ppid: $PPID" -H "X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT" --data-binary @- ` +
		shellQuote("http://"+marker(port)+path)
}

// followCommand returns the command of the waiting hook. A text in the answer
// goes to the error output with exit code 2, which wakes Claude with it. No
// text, or a failure of curl, ends the command with code 0, and Claude notices
// nothing: that includes an answer cut off on its way, so that Claude never
// gets a part of a text.
func followCommand(hdrPath string, port int) string {
	return "deck_out=$(" + curlCommand(followPath, hdrPath, port, followCurlMax) +
		`) || exit 0; [ -n "$deck_out" ] || exit 0; printf '%s\n' "$deck_out" >&2; exit 2`
}

// PlanInstall works out how settingsPath changes when the hooks are added
// without the waiting hook. It writes nothing.
func PlanInstall(settingsPath, hdrPath string, port int) (Plan, error) {
	return PlanHooks(settingsPath, hdrPath, port, false)
}

// PlanHooks works out how settingsPath changes when the hooks are added, with
// the waiting hook if follow is true. A waiting hook that is there is removed
// if follow is false. It writes nothing.
func PlanHooks(settingsPath, hdrPath string, port int, follow bool) (Plan, error) {
	var events []hookfile.Event
	for _, e := range hookEvents() {
		events = append(events, hookfile.Event{
			Name: e.name, Matcher: e.matcher, Command: HookCommand(e.name, hdrPath, port), Timeout: e.timeout,
		})
	}
	if follow {
		events = append(events, hookfile.Event{
			Name: followEvent, Command: followCommand(hdrPath, port), Timeout: followTimeout, Rewake: true,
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

// HasFollow says whether the waiting hook is in settingsPath.
func HasFollow(settingsPath string, port int) (bool, error) {
	return hookfile.Has(settingsPath, marker(port)+followPath)
}

// marker is the text that tells our handlers from others.
func marker(port int) string {
	return fmt.Sprintf("127.0.0.1:%d/hook/v1/", port)
}
