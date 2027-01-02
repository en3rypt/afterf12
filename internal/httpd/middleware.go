package httpd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"deck/internal/actions"
	"deck/internal/agent"
	"deck/internal/auth"
	"deck/internal/claudecli"
	"deck/internal/hub"
	"deck/internal/model"
	"deck/internal/store"
)

const (
	actionsPerSecond = 30
	maxName          = 40 // characters of a phone's name
)

// The messages that more than one place sends. One sentence has no final
// period.
const (
	msgSomething    = "Something went wrong"
	msgNotFound     = "Not found"
	msgBadRequest   = "The request isn't valid"
	msgTooLarge     = "The request is too large"
	msgOpenFromMenu = "Open the editor from the menu bar icon"
	msgExpired      = "This code has expired"
	msgChanged      = "Changed in another window"
	msgNoRun        = "No such run"
	msgNoName       = "Enter a name"
	msgNotDrawn     = "The code couldn't be drawn"
	msgLongName     = "Use at most 40 characters"
	msgDiskFull     = "The disk is full"
	msgNotWritable  = "The settings file can't be written"
)

// apiError is a failure that a page is told about as it is.
type apiError struct{ code, message string }

func (e *apiError) Error() string { return e.message }

var errBadRequest = &apiError{model.ErrInvalid, msgBadRequest}

// statusOf returns the status of an error code. Only writeInvalid, for a
// configuration that isn't valid, answers invalid with 422.
func statusOf(code string) int {
	switch code {
	case model.ErrAuth, model.ErrClock:
		return http.StatusUnauthorized
	case model.ErrForbidden:
		return http.StatusForbidden
	case model.ErrNotFound:
		return http.StatusNotFound
	case model.ErrHold, model.ErrConflict, model.ErrNewer:
		return http.StatusConflict
	case model.ErrGone:
		return http.StatusGone
	case model.ErrInvalid:
		return http.StatusBadRequest
	case model.ErrLimited:
		return http.StatusTooManyRequests
	case model.ErrUnsupported:
		return http.StatusNotImplemented
	}
	return http.StatusInternalServerError
}

// explain returns what a page is told about err. An error that nobody has given
// a text is told as "Something went wrong" and written to the log only.
func explain(log *slog.Logger, err error) (code, message string) {
	var (
		own    *apiError
		action *actions.Error
	)
	switch {
	case errors.As(err, &own):
		return own.code, own.message
	case errors.As(err, &action):
		if action.Code == model.ErrFailed {
			log.Warn("action failed", "err", err)
		}
		return action.Code, action.Message
	case errors.Is(err, agent.ErrGone):
		return model.ErrGone, agent.ErrGone.Error()
	case errors.Is(err, agent.ErrHold):
		return model.ErrHold, agent.ErrHold.Error()
	case errors.Is(err, agent.ErrInvalid):
		return model.ErrInvalid, agent.ErrInvalid.Error()
	case errors.Is(err, hub.ErrFull):
		return model.ErrLimited, "Too many phones connected"
	case errors.Is(err, auth.ErrGone):
		return model.ErrGone, msgExpired
	case errors.Is(err, store.ErrConflict):
		return model.ErrConflict, msgChanged
	case errors.Is(err, claudecli.ErrChanged):
		return model.ErrConflict, claudecli.ErrChanged.Error()
	case errors.Is(err, claudecli.ErrInvalidJSON):
		return model.ErrConflict, claudecli.ErrInvalidJSON.Error()
	case errors.Is(err, claudecli.ErrShape):
		return model.ErrConflict, claudecli.ErrShape.Error()
	case errors.Is(err, claudecli.ErrEdited):
		return model.ErrConflict, claudecli.ErrEdited.Error()
	case errors.Is(err, claudecli.ErrUnusable):
		return model.ErrConflict, sentence(claudecli.ErrUnusable.Error())
	case errors.Is(err, store.ErrNoPrevious):
		return model.ErrConflict, "There is nothing to go back to"
	// The log gets the cause alone: the error itself names a file.
	case errors.Is(err, syscall.ENOSPC):
		log.Error("request failed", "err", syscall.ENOSPC)
		return model.ErrFailed, msgDiskFull
	case errors.Is(err, fs.ErrPermission):
		log.Error("request failed", "err", fs.ErrPermission)
		return model.ErrFailed, msgNotWritable
	case errors.Is(err, syscall.EROFS):
		log.Error("request failed", "err", syscall.EROFS)
		return model.ErrFailed, msgNotWritable
	}
	log.Error("request failed", "err", err)
	return model.ErrFailed, msgSomething
}

// encodeReply returns the status and body of an answer: v, or else what err
// says.
func encodeReply(log *slog.Logger, v any, err error) (int, []byte) {
	status := http.StatusOK
	if err != nil {
		code, message := explain(log, err)
		status, v = statusOf(code), model.ErrorResponse{Error: code, Message: message}
	}
	var body bytes.Buffer
	if encodeErr := json.NewEncoder(&body).Encode(v); encodeErr != nil {
		log.Error("answer not encoded", "err", encodeErr)
		return http.StatusInternalServerError, nil
	}
	return status, body.Bytes()
}

func writeBody(w http.ResponseWriter, status int, body []byte) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body) // the other side has gone if this fails
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(v); err != nil {
		panic(err) // the model's types always encode
	}
	writeBody(w, status, body.Bytes())
}

// writeError answers with a code and its status.
func writeError(w http.ResponseWriter, code, message string) {
	writeRefused(w, code, message, "")
}

// writeRefused is writeError with a cause, a model.Cause* word, for a phone that
// is turned away before anything of its request is looked at.
func writeRefused(w http.ResponseWriter, code, message, cause string) {
	writeJSON(w, statusOf(code), model.ErrorResponse{Error: code, Message: message, Cause: cause})
}

var done = model.ActionResponse{Status: "ok"}

// secure sets the headers of rule 13. other is the one origin beside its own
// that the page may talk to, or "".
func secure(h http.Header, other string) {
	connect := "'self'"
	if other != "" {
		connect += " " + other
	}
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; "+
		"img-src 'self' data:; media-src 'self'; manifest-src 'self'; connect-src "+connect+
		"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
}

// localAddr is the address the request came in on.
func localAddr(r *http.Request) (netip.AddrPort, bool) {
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return netip.AddrPort{}, false
	}
	ap, err := netip.ParseAddrPort(addr.String())
	return ap, err == nil
}

func privateOrLoopback(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsPrivate() || addr.IsLoopback()
}

// nearby reports whether both ends of the connection are on a private network
// or on this computer.
func nearby(r *http.Request) bool {
	local, ok := localAddr(r)
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	return ok && err == nil && privateOrLoopback(local.Addr()) && privateOrLoopback(remote.Addr())
}

// hosts decides which Host headers name this computer.
type hosts struct {
	d     Deps
	addrs *addrCache
}

// thisComputer reports whether the Host of r is localhost or 127.0.0.1, with the
// port the request came in on. The admin port accepts nothing else.
func thisComputer(r *http.Request) bool {
	host, ok := hostName(r)
	return ok && (strings.EqualFold(host, "localhost") || host == "127.0.0.1")
}

// hostName returns the Host of r without its port, if that is the port the
// request came in on.
func hostName(r *http.Request) (string, bool) {
	local, ok := localAddr(r)
	if !ok {
		return "", false
	}
	host, port, err := net.SplitHostPort(r.Host)
	return host, err == nil && port == strconv.Itoa(int(local.Port()))
}

// allowed reports whether the phone port accepts the Host of r. private is the
// private name with its port while the private connection is on, else "". While
// it is on, only that name, over HTTPS, and this computer itself are accepted.
// While it is off, this computer's own names are.
func (h hosts) allowed(r *http.Request, private string) bool {
	if private != "" {
		if underName(r, private) {
			return slices.Equal(r.Header.Values("X-Forwarded-Proto"), []string{"https"})
		}
		return thisComputer(r) && !hasHeader(r, "X-Forwarded-")
	}
	if thisComputer(r) {
		return true
	}
	local, _ := localAddr(r)
	host, ok := hostName(r)
	if !ok {
		return false
	}
	if name := h.d.Platform.Hostname(); name != "" && strings.EqualFold(host, name) {
		return true
	}
	config, _ := h.d.Store.Config()
	if slices.ContainsFunc(config.Settings.ExtraHosts, func(extra string) bool { return strings.EqualFold(host, extra) }) {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsPrivate() {
		return false
	}
	// The address the connection arrived on is one of this computer's, even if
	// the list has not caught up yet.
	return ip == local.Addr().Unmap() || slices.Contains(h.addrs.get(), ip)
}

// ownOrigin reports whether r has no Origin but that of its own host. Over TLS
// and under the private name that is the HTTPS one. private is as for allowed.
func ownOrigin(r *http.Request, private string) bool {
	scheme := "http://"
	if encrypted(r, private) {
		scheme = "https://"
	}
	for _, origin := range r.Header.Values("Origin") {
		if !strings.EqualFold(origin, scheme+r.Host) {
			return false
		}
	}
	return true
}

// rate allows each device a number of actions per second.
type rate struct {
	mu    sync.Mutex
	times map[string][]time.Time // device to the actions of the last second
}

func (l *rate) allow(device string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	recent := slices.DeleteFunc(l.times[device], func(t time.Time) bool { return now.Sub(t) >= time.Second })
	ok := len(recent) < actionsPerSecond
	if ok {
		recent = append(recent, now)
	}
	if l.times == nil {
		l.times = map[string][]time.Time{}
	}
	l.times[device] = recent
	return ok
}

// cleanName returns a phone's name without surrounding space, or what is wrong
// with it.
func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch n := utf8.RuneCountInString(name); {
	case n == 0:
		return "", &apiError{model.ErrInvalid, msgNoName}
	case n > maxName:
		return "", &apiError{model.ErrInvalid, msgLongName}
	}
	return name, nil
}

// sentence makes a text from elsewhere follow the rules for messages: a capital
// first letter, and no period after a single sentence.
func sentence(text string) string {
	if rest, ok := strings.CutSuffix(text, "."); ok && !strings.Contains(rest, ". ") {
		text = rest
	}
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return msgSomething
	}
	return string(unicode.ToUpper(first)) + text[size:]
}
