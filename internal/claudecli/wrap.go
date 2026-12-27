package claudecli

import (
	"regexp"
	"strconv"
	"strings"

	"deck/internal/hookfile"
)

// Claude Code tells its usage limits only to its status line, and allows one
// status line. So our command goes around the user's own, which keeps running.
// The plan of PlanWrap is written by Install, as for the hooks.

// The reasons a status line is left alone.
var (
	// ErrEdited means our part of the status line was changed by someone else.
	ErrEdited = hookfile.ErrEdited
	// ErrUnusable means the status line has a form we don't know.
	ErrUnusable = hookfile.ErrUnusable
)

const statusMember = "statusLine"

// statusPrefix is the line in front of the user's command. token is the token
// file as a shell word.
func statusPrefix(token, port string) string {
	return `deck_in=$(/bin/cat; printf x); deck_in=${deck_in%x}; { printf %s "$deck_in" | ` +
		`/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 2 -H 'Content-Type: application/json' -H @` +
		token + ` --data-binary @- 'http://127.0.0.1:` + port + `/hook/v1/usage'; } >/dev/null 2>&1 & ` +
		`printf %s "$deck_in" | {` + "\n"
}

// statusOurs matches that line word for word, with any port and any token file,
// so that a line someone cut into is not taken for ours. If the line ever
// changes, this must match the former ones too.
var statusOurs = regexp.MustCompile("^" + strings.NewReplacer(
	"TOKEN", `'[^']*'(?:\\''[^']*')*`, // what shellQuote returns
	"PORT", "[0-9]+",
).Replace(regexp.QuoteMeta(statusPrefix("TOKEN", "PORT"))))

// StatusWrap returns what goes around the user's status line command. It reads
// the input once, sends a copy to the program beside the old command, which
// never waits for that, and hands the same bytes to the old command.
func StatusWrap(hdrPath string, port int) hookfile.Wrap {
	return hookfile.Wrap{
		Prefix: statusPrefix(shellQuote(hdrPath), strconv.Itoa(port)),
		Suffix: "\n}",
		Ours:   statusOurs,
	}
}

// PlanWrap works out how settingsPath changes when the status line is wrapped.
// before and after are the status line's command; before is "" if there is no
// status line. It writes nothing.
func PlanWrap(settingsPath, hdrPath string, port int) (p Plan, before, after string, err error) {
	return hookfile.PlanWrap(settingsPath, statusMember, StatusWrap(hdrPath, port))
}

// Unwrap gives the status line in settingsPath back as it was. removed is false
// if it wasn't wrapped.
func Unwrap(settingsPath, hdrPath string, port int) (removed bool, err error) {
	return hookfile.Unwrap(settingsPath, statusMember, StatusWrap(hdrPath, port))
}

// WrapState says whether the status line in settingsPath is wrapped for this
// port and token file: "off", "on", "edited" or "unusable". exists says whether
// there is a status line.
func WrapState(settingsPath, hdrPath string, port int) (state string, exists bool, err error) {
	return hookfile.WrapState(settingsPath, statusMember, StatusWrap(hdrPath, port))
}
