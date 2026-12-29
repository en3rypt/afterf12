package httpd

// Follow-ups to an agent, spec 65: the hook that waits for a stored prompt, and
// which Claude Code knows that hook.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"deck/internal/agent"
)

// Follow is what the servers need of the waits for a stored prompt,
// *follow.Waiters. A prompt is sent to a wait by the actions.
type Follow interface {
	Wait(ctx context.Context, session string) string
}

// followEvent is the address of the waiting hook, after hookPrefix.
const followEvent = "follow"

const msgOldClaude = "Needs Claude Code 2.1.333 or newer"

// followVersion is the oldest Claude Code that knows the waiting hook. An older
// one might wait for it at the end of each turn.
var followVersion = []int{2, 1, 333}

// followWait holds the waiting hook of a session until there is a stored prompt
// for it. It answers with the text, or with nothing, and always says how long
// the answer is, so that curl notices one that is cut off. The broker never sees
// it, and nothing of the payload but the session's ID is read.
func (a *admin) followWait(w http.ResponseWriter, r *http.Request) {
	// The whole body is read first, so that a closed connection is noticed.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, agent.MaxBody))
	var in struct {
		SessionID string `json:"session_id"`
	}
	text := ""
	// Only Claude waits, and its session IDs hold no "/".
	if err == nil && json.Unmarshal(body, &in) == nil && a.d.Follow != nil &&
		in.SessionID != "" && len(in.SessionID) <= agent.MaxSessionID && !strings.Contains(in.SessionID, "/") {
		a.log.Info("hook", "event", followEvent, "session", in.SessionID)
		text = a.d.Follow.Wait(r.Context(), in.SessionID)
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(len(text)))
	_, _ = io.WriteString(w, text) // the hook has gone if this fails
}

// followKnown reports whether the Claude Code of this computer is new enough for
// the waiting hook. One that isn't found or doesn't tell its version is not.
func (a *admin) followKnown(ctx context.Context) bool {
	cli := a.cli()
	if cli == nil || cli.Bin() == "" {
		return false
	}
	version, err := cli.Version(ctx)
	if err != nil {
		a.log.Warn("Claude Code version not read", "err", err)
		return false
	}
	var have []int
	for part := range strings.SplitSeq(version, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return false
		}
		have = append(have, n)
	}
	return len(have) == len(followVersion) && slices.Compare(have, followVersion) >= 0
}
