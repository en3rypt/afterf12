package model

import "encoding/json"

// Error codes of the phone and admin APIs.
const (
	ErrAuth        = "auth"        // 401
	ErrClock       = "clock"       // 401
	ErrForbidden   = "forbidden"   // 403
	ErrNotFound    = "notfound"    // 404
	ErrHold        = "hold"        // 409
	ErrGone        = "gone"        // 410
	ErrConflict    = "conflict"    // 409
	ErrInvalid     = "invalid"     // 400, or 422 for config
	ErrLimited     = "limited"     // 429
	ErrUnsupported = "unsupported" // 501
	ErrFailed      = "failed"      // 500
	ErrNewer       = "newer"       // 409, the editor's API while the settings are of a newer version
)

// PingResponse answers /ping.
type PingResponse struct {
	OK    bool   `json:"ok"`
	Inst  string `json:"inst"`
	Local string `json:"local"`
	Now   int64  `json:"now"`
}

// PairRequest asks to pair a phone.
type PairRequest struct {
	PairID string `json:"pairId"`
	Name   string `json:"name"`
}

// PairResponse confirms a pairing.
type PairResponse struct {
	DeviceID string `json:"deviceId"`
	Name     string `json:"name"`
	Inst     string `json:"inst"`
}

// PressRequest reports a key press.
type PressRequest struct {
	RID   string `json:"rid"`
	KeyID string `json:"keyId"`
	Held  bool   `json:"held"`
}

// SlideRequest reports where a slider was moved to.
type SlideRequest struct {
	RID   string `json:"rid"`
	KeyID string `json:"keyId"`
	Value *int   `json:"value"` // 0 to 100; nil is refused, so a missing value never means silence
}

// ActionResponse answers an action.
type ActionResponse struct {
	Status  string `json:"status"` // ok | started | busy
	RunID   string `json:"runId,omitempty"`
	Message string `json:"message,omitempty"`
}

// Decision is the answer to an approval.
type Decision struct {
	Choice     string            `json:"decision"` // allow | always | deny | answer | release
	Held       bool              `json:"held"`
	Interrupt  bool              `json:"interrupt,omitempty"`
	Message    string            `json:"-"`                    // set on the Mac only
	ReasonID   string            `json:"reasonId,omitempty"`   // deny only, not with interrupt
	Suggestion *int              `json:"suggestion,omitempty"` // AlwaysChoice.Index
	Answers    map[string]string `json:"answers,omitempty"`
}

// ApprovalRequest answers an approval. Decision is flattened into it.
type ApprovalRequest struct {
	RID string `json:"rid"`
	ID  string `json:"id"`
	Decision
}

// SessionRequest acts on a session.
type SessionRequest struct {
	RID       string `json:"rid"`
	SessionID string `json:"sessionId"`
	Op        string `json:"op"`
	Held      bool   `json:"held"`
	PromptID  string `json:"promptId,omitempty"`
}

// CancelRequest cancels a macro run.
type CancelRequest struct {
	RID   string `json:"rid"`
	RunID string `json:"runId"`
}

// UnpairRequest removes the calling phone.
type UnpairRequest struct {
	RID string `json:"rid"`
}

// PushRequest signs the calling phone up for notifications, in place of what it
// signed up with before.
type PushRequest struct {
	RID      string `json:"rid"`
	Endpoint string `json:"endpoint"` // the address at the push service
	P256dh   string `json:"p256dh"`   // the phone's public key, base64url
	Auth     string `json:"auth"`     // its secret, base64url
	Done     bool   `json:"done"`     // also when a session has finished
}

// OutcomeRequest asks what became of the request Of of the same phone, whose
// answer it never got.
type OutcomeRequest struct {
	RID string `json:"rid"`
	Of  string `json:"of"`
}

// OutcomeResponse tells it. A request that was not Known is closed: it does
// nothing if it still arrives. With Lost, answers were forgotten before their
// time, so nothing is known and nothing is closed.
type OutcomeResponse struct {
	Known  bool            `json:"known"`
	OK     bool            `json:"ok,omitempty"`     // it was answered with success
	Answer json.RawMessage `json:"answer,omitempty"` // the body of that answer
	Lost   bool            `json:"lost,omitempty"`
}

// RequestState tells what became of a request, GET /api/request.
type RequestState struct {
	State  string `json:"state"`            // How*, without "ran"
	Choice string `json:"choice,omitempty"` // of the asking phone's own answer
}

// ErrorResponse is the body of every API error.
type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
	Now     int64  `json:"now,omitempty"`
	Start   string `json:"start,omitempty"` // only a 401 of the editor's API
	// Checks is what was found right in a refused template, in the order it is
	// looked at, up to the first thing that was not.
	Checks []bool `json:"checks,omitempty"`
	// Cause is a word beside the message, for a page that says what helps. The
	// editor is told why there is no code for a phone: network or port. A phone
	// is told why it was refused: a Cause* value.
	Cause string `json:"cause,omitempty"`
}

// Why a request of a phone is refused before anything of it is looked at.
const (
	CauseNetwork  = "network"  // only this network can connect
	CauseAddress  = "address"  // not under this address
	CauseAttempts = "attempts" // too many failures from this address
	CauseFull     = "full"     // as many phones are connected as can be
)
