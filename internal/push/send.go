package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	sendLimit   = 10 * time.Second // for the answer of a push service
	maxAnswer   = 4096             // bytes read of it
	maxReason   = 64
	maxAfter    = 24 * time.Hour // of a Retry-After
	maxEndpoint = 1024
	topic       = "deck" // one message replaces the one before
)

// Known reports whether u is the address of one of the push services of the
// browsers' makers: https, port 443, no user name.
func Known(u *url.URL) bool {
	if u.Scheme != "https" || u.Opaque != "" || u.User != nil {
		return false
	}
	name := u.Hostname()
	if u.Host != name && u.Host != name+":443" {
		return false
	}
	// Only plain letters, so that no other letter turns into one of them.
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.'
	}
	if strings.ContainsFunc(name, func(r rune) bool { return !plain(r) }) {
		return false
	}
	switch name = strings.ToLower(name); name {
	case "fcm.googleapis.com", "jmt17.google.com", "updates.push.services.mozilla.com":
		return true
	}
	sub, ok := strings.CutSuffix(name, ".push.apple.com")
	return ok && sub != "" && !strings.HasPrefix(sub, ".") && !strings.HasSuffix(sub, ".") &&
		!strings.Contains(sub, "..")
}

// Outcome says what became of a message.
type Outcome int

const (
	Sent    Outcome = iota + 1 // the push service has taken it, not yet delivered it
	Gone                       // the registration no longer exists
	Later                      // it may work later
	Refused                    // it would not work again
)

// Reply is what Send found out.
type Reply struct {
	Outcome Outcome
	Status  int           // of the answer, 0: none
	Reason  string        // the service's word for a refusal, or why nothing was sent
	After   time.Duration // the wait that the service named, or 0
}

// Text is the problem as the editor shows it, "" for none.
func (r Reply) Text() string {
	switch {
	case r.Outcome == Sent:
		return ""
	case r.Status != 0 && r.Reason != "":
		return "Refused (" + strconv.Itoa(r.Status) + ", " + r.Reason + ")"
	case r.Status != 0:
		return "Refused (" + strconv.Itoa(r.Status) + ")"
	case r.Reason != "":
		return r.Reason
	}
	return "No answer"
}

// SenderOptions is what a Sender needs.
type SenderOptions struct {
	// Key returns the current key, or nil while notifications are off.
	Key func() *Key
	// Allowed reports whether an address may be contacted; nil means Known.
	Allowed func(*url.URL) bool
	// Client makes the requests; nil means one with the system's certificates. It
	// is never let follow a redirect.
	Client *http.Client
}

// Sender sends messages to push services. It may be used by any goroutine.
type Sender struct {
	key     func() *Key
	allowed func(*url.URL) bool
	client  http.Client
	limit   time.Duration // tests change this
}

// NewSender returns a Sender.
func NewSender(o SenderOptions) *Sender {
	s := &Sender{key: o.Key, allowed: o.Allowed, limit: sendLimit}
	if s.allowed == nil {
		s.allowed = Known
	}
	if o.Client != nil {
		s.client = *o.Client
	}
	s.client.Jar = nil
	s.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return s
}

func (s *Sender) address(endpoint string) (*url.URL, error) {
	if len(endpoint) > maxEndpoint {
		return nil, errors.New("push: address too long")
	}
	u, err := url.Parse(endpoint)
	// The error of url.Parse holds the address, so it is not passed on.
	if err != nil || !s.allowed(u) {
		return nil, errors.New("push: address not allowed")
	}
	return u, nil
}

// Check reports whether sub can be signed up: its address is allowed and not too
// long, its key is a point of the curve and its secret has 16 bytes.
func (s *Sender) Check(sub Subscription) error {
	if _, err := s.address(sub.Endpoint); err != nil {
		return err
	}
	_, _, err := sub.keys()
	return err
}

// Send sends m to the phone of sub and waits at most 10 s for the answer.
func (s *Sender) Send(ctx context.Context, sub Subscription, m Message) Reply {
	var key *Key
	if s.key != nil {
		key = s.key()
	}
	if key == nil {
		return Reply{Outcome: Refused, Reason: "Notifications are off"}
	}
	u, err := s.address(sub.Endpoint)
	if err != nil {
		return Reply{Outcome: Refused, Reason: "Address not allowed"}
	}
	data, err := body(sub, m)
	if err != nil {
		return Reply{Outcome: Refused, Reason: "Bad registration"}
	}
	signed := key.Token(origin(u), time.Now())
	if signed == "" {
		return Reply{Outcome: Refused, Reason: "Can't sign the message"}
	}
	ctx, cancel := context.WithTimeout(ctx, s.limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(data))
	if err != nil {
		return Reply{Outcome: Refused, Reason: "Address not allowed"}
	}
	ttl, urgency := "3600", "normal"
	if m.Kind == KindNeed || m.Kind == KindTest {
		ttl, urgency = "600", "high"
	}
	req.Header.Set("Authorization", "vapid t="+signed+", k="+key.Public())
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", ttl)
	req.Header.Set("Urgency", urgency)
	req.Header.Set("Topic", topic)
	res, err := s.client.Do(req)
	if err != nil {
		return Reply{Outcome: Later}
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, maxAnswer))

	r := Reply{Outcome: Refused, Status: res.StatusCode}
	switch {
	case r.Status == 200 || r.Status == 201 || r.Status == 202:
		r.Outcome = Sent
	case r.Status == 404 || r.Status == 410:
		r.Outcome = Gone
	case r.Status == 429 || r.Status >= 500 && r.Status <= 599:
		r.Outcome, r.After = Later, after(res.Header.Get("Retry-After"), time.Now())
	}
	if r.Outcome != Sent {
		r.Reason = reason(answer)
	}
	return r
}

// origin is that of RFC 6454: without the default port.
func origin(u *url.URL) string {
	host := strings.ToLower(u.Host)
	if u.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	}
	return u.Scheme + "://" + host
}

// after reads a Retry-After: seconds or a date.
func after(value string, now time.Time) time.Duration {
	if n, err := strconv.ParseUint(value, 10, 64); err == nil {
		return time.Duration(min(n, uint64(maxAfter/time.Second))) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(0, min(at.Sub(now), maxAfter))
	}
	return 0
}

// reason takes the one word of an answer such as {"reason":"BadJwtToken"}.
// Nothing else of an answer is passed on.
func reason(answer []byte) string {
	var a struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(answer, &a) != nil || len(a.Reason) > maxReason {
		return ""
	}
	for _, r := range a.Reason {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	return a.Reason
}
