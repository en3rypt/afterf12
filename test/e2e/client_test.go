//go:build e2e

package e2e

// The phone client and the editor client. Both are written from the
// specification (sections 3.4 to 3.6) and use nothing of the program's own.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var b64 = base64.RawURLEncoding

// phoneHTTP talks to the program directly, never through a proxy.
type phoneHTTP = *http.Client

func newHTTP() phoneHTTP {
	return &http.Client{Transport: &http.Transport{Proxy: nil}}
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

// newRID is a request ID of its own.
func newRID() string { return "r_" + b64.EncodeToString(randomBytes(9)) }

func hmacSHA256(key []byte, message string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(message))
	return h.Sum(nil)
}

// send makes one request and returns the status and the body.
func send(t *testing.T, client phoneHTTP, method, url string, header http.Header, body []byte) (int, []byte) {
	t.Helper()
	status, _, data := exchange(t, client, method, url, "", header, body)
	return status, data
}

// exchange makes one request and returns the status, the headers and the body.
// host, if not "", is sent as the Host in place of the address's own.
func exchange(t *testing.T, client phoneHTTP, method, url, host string, header http.Header, body []byte) (int, http.Header, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if header != nil {
		req.Header = header
	}
	if host != "" {
		req.Host = host
	}
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s after %v: %v", method, req.URL.Path, time.Since(started), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s after %v: %v", method, req.URL.Path, time.Since(started), err)
	}
	return resp.StatusCode, resp.Header, data
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	if v == nil {
		return nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("decode %T from %q: %v", v, data, err)
	}
	return v
}

// The parts of the answers and events that the tests look at.
type (
	apiError struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	actionResponse struct {
		Status  string `json:"status"`
		RunID   string `json:"runId"`
		Message string `json:"message"`
	}
	helloEvent struct {
		Name   string `json:"name"`
		Inst   string `json:"inst"`
		Device struct {
			ID   string   `json:"id"`
			Name string   `json:"name"`
			May  []string `json:"may"`
		} `json:"device"`
	}
	keyView struct {
		ID    string `json:"id"`
		Slot  int    `json:"slot"`
		Label string `json:"label"`
		Kind  string `json:"kind"`
		Ref   string `json:"ref"`
		Hold  bool   `json:"hold"`
	}
	layoutEvent struct {
		Rev      int `json:"rev"`
		Profiles []struct {
			ID    string `json:"id"`
			Pages []struct {
				ID   string    `json:"id"`
				Keys []keyView `json:"keys"`
			} `json:"pages"`
		} `json:"profiles"`
	}
	sessionView struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Project string `json:"project"`
		Kind    string `json:"kind"`
		Status  string `json:"status"`
		CanStop bool   `json:"canStop"`
	}
	runView struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Step   int    `json:"step"`
		Steps  int    `json:"steps"`
	}
	stateEvent struct {
		Front   string   `json:"front"`
		Running []string `json:"running"`
		Audio   struct {
			Volume int `json:"volume"`
		} `json:"audio"`
		Sessions []sessionView `json:"sessions"`
		Runs     []runView     `json:"runs"`
		Setup    *int          `json:"setup"` // nil if the event has none
	}
	approvalView struct {
		ID        string `json:"id"`
		SessionID string `json:"sessionId"`
		Kind      string `json:"kind"`
		Tool      string `json:"tool"`
		Body      string `json:"body"`
		Tier      string `json:"tier"`
	}
	approvalsEvent struct {
		Rev   int            `json:"rev"`
		Items []approvalView `json:"items"`
	}
)

func (l layoutEvent) key(id string) (keyView, bool) {
	for _, profile := range l.Profiles {
		for _, page := range profile.Pages {
			for _, key := range page.Keys {
				if key.ID == id {
					return key, true
				}
			}
		}
	}
	return keyView{}, false
}

// phone is a paired phone.
type phone struct {
	base   string
	id     string
	name   string
	key    []byte
	secret string // of the pairing code it was paired with
	url    string // the address of that code
	client phoneHTTP

	mu   sync.Mutex
	sigs []string // every signature sent
}

// header signs a request as section 3.4 says.
func (p *phone) header(method, path string, body []byte) http.Header {
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	nonce := b64.EncodeToString(randomBytes(12))
	sum := sha256.Sum256(body)
	sig := hex.EncodeToString(hmacSHA256(p.key,
		"v1\n"+method+"\n"+path+"\n"+ts+"\n"+nonce+"\n"+hex.EncodeToString(sum[:])))
	p.mu.Lock()
	p.sigs = append(p.sigs, sig)
	p.mu.Unlock()

	h := http.Header{}
	h.Set("X-Deck-Auth", strings.Join([]string{"v1", p.id, ts, nonce, sig}, " "))
	if method != http.MethodGet {
		h.Set("Origin", p.base) // as a browser does
		h.Set("Content-Type", "application/json")
	}
	return h
}

// call sends one signed request.
func (p *phone) call(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	data := marshal(t, body)
	return send(t, p.client, method, p.base+path, p.header(method, path, data), data)
}

// press presses a key and returns the answer, which must be a success.
func (p *phone) press(t *testing.T, rid, keyID string, held bool) actionResponse {
	t.Helper()
	status, data := p.call(t, "POST", "/api/press", map[string]any{"rid": rid, "keyId": keyID, "held": held})
	if status != http.StatusOK {
		t.Fatalf("press %s: %d %s", keyID, status, data)
	}
	return decode[actionResponse](t, data)
}

// decide answers an approval.
func (p *phone) decide(t *testing.T, id, decision string, held bool, more map[string]any) (int, []byte) {
	t.Helper()
	body := map[string]any{"rid": newRID(), "id": id, "decision": decision, "held": held}
	for k, v := range more {
		body[k] = v
	}
	return p.call(t, "POST", "/api/approval", body)
}

// mustDecide answers an approval that is still pending.
func (p *phone) mustDecide(t *testing.T, id, decision string, held bool, more map[string]any) {
	t.Helper()
	if status, data := p.decide(t, id, decision, held, more); status != http.StatusOK {
		t.Fatalf("decide %s: %d %s", decision, status, data)
	}
}

// wantError checks that an answer is the given failure.
func wantError(t *testing.T, status int, data []byte, wantStatus int, code string) {
	t.Helper()
	if status != wantStatus || decode[apiError](t, data).Error != code {
		t.Fatalf("answer %d %s, want %d %q", status, data, wantStatus, code)
	}
}

// login exchanges a sign-in code for a token of the editor's API.
func (d *deck) login(t *testing.T, code string) string {
	t.Helper()
	h := http.Header{}
	h.Set("Origin", d.adminURL(""))
	h.Set("Content-Type", "application/json")
	status, data := send(t, d.client, "POST", d.adminURL("/admin/login"), h, marshal(t, map[string]string{"code": code}))
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, data)
	}
	return decode[struct {
		Token string `json:"token"`
	}](t, data).Token
}

func (d *deck) adminURL(path string) string {
	return "http://127.0.0.1:" + strconv.Itoa(d.adminPort) + path
}

func (d *deck) phoneURL(path string) string { return "http://127.0.0.1:" + strconv.Itoa(d.port) + path }

// admin sends one request of the editor, which must succeed, and returns the
// body.
func (d *deck) admin(t *testing.T, method, path string, body any) []byte {
	t.Helper()
	status, data := d.adminTry(t, method, path, body)
	if status != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, status, data)
	}
	return data
}

// adminTry sends one request of the editor and returns the answer as it is.
func (d *deck) adminTry(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	h := http.Header{}
	h.Set("Authorization", "Bearer "+d.token)
	if method != http.MethodGet {
		h.Set("Origin", d.adminURL(""))
		h.Set("Content-Type", "application/json")
	}
	return send(t, d.client, method, d.adminURL(path), h, marshal(t, body))
}

type device struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Online bool     `json:"online"`
	May    []string `json:"may"`
}

func (d *deck) devices(t *testing.T) []device {
	t.Helper()
	return decode[[]device](t, d.admin(t, "GET", "/admin/devices", nil))
}

// setMay changes in the editor what a phone may do; none is "View only".
func (d *deck) setMay(t *testing.T, id string, may ...string) {
	t.Helper()
	d.admin(t, "PATCH", "/admin/devices/"+id, map[string]any{"may": append([]string{}, may...)})
}

// offer asks the editor's API for a pairing code and returns a phone that has
// read it but is not paired yet: it signs with the code's secret.
func (d *deck) offer(t *testing.T) *phone {
	t.Helper()
	// With the network off, the address is the loopback one.
	return d.offerAt(t, d.phoneURL(""), d.client)
}

// offerMay is offer for a phone that gets the given rights; none is "View only".
func (d *deck) offerMay(t *testing.T, may ...string) *phone {
	t.Helper()
	return d.offerWith(t, d.phoneURL(""), d.client, map[string]any{"may": append([]string{}, may...)})
}

// offerAt is offer for a phone that reaches the program at base, through client.
// The pairing address must start with base.
func (d *deck) offerAt(t *testing.T, base string, client phoneHTTP) *phone {
	t.Helper()
	// Full control, which a code asked for without a body no longer gives.
	return d.offerWith(t, base, client,
		map[string]any{"may": []string{"keys", "macros", "approve", "sessions"}})
}

// offerWith is offerAt with the body of the request for the code.
func (d *deck) offerWith(t *testing.T, base string, client phoneHTTP, body any) *phone {
	t.Helper()
	answer := decode[struct {
		PairID string `json:"pairId"`
		URL    string `json:"url"`
		QR     string `json:"qr"`
	}](t, d.admin(t, "POST", "/admin/pair", body))
	rest, ok := strings.CutPrefix(answer.URL, base+"/#p=")
	if !ok {
		t.Fatalf("pairing address does not start with %s", base+"/#p=")
	}
	id, secret, ok := strings.Cut(rest, ".")
	if !ok || id != answer.PairID {
		t.Fatalf("pairing address does not name the code %s", answer.PairID)
	}
	if !strings.HasPrefix(answer.QR, "<svg ") {
		t.Fatalf("qr is not an SVG: %.40q", answer.QR)
	}
	key, err := b64.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	return &phone{base: base, id: id, key: key, secret: secret, url: answer.URL, client: client}
}

// pairOnce sends the pairing request of a phone that holds a code.
func (p *phone) pairOnce(t *testing.T, name string) (int, []byte) {
	t.Helper()
	return p.call(t, "POST", "/api/pair", map[string]string{"pairId": p.id, "name": name})
}

// paired turns the answer of pairOnce into the paired phone, which signs with
// its device key.
func (p *phone) paired(t *testing.T, data []byte) *phone {
	t.Helper()
	answer := decode[struct {
		DeviceID string `json:"deviceId"`
		Name     string `json:"name"`
		Inst     string `json:"inst"`
	}](t, data)
	if !strings.HasPrefix(answer.DeviceID, "d_") || len(answer.DeviceID) != 18 || answer.Inst == "" {
		t.Fatalf("pair answer: %s", data)
	}
	return &phone{
		base:   p.base,
		id:     answer.DeviceID,
		name:   answer.Name,
		key:    hmacSHA256(p.key, "deck-device-v1\n"+answer.DeviceID),
		secret: p.secret,
		url:    p.url,
		client: p.client,
		sigs:   p.sigs,
	}
}

// pair pairs a new phone.
func (d *deck) pair(t *testing.T) *phone {
	t.Helper()
	return pairOffered(t, d.offer(t))
}

// pairOffered pairs a phone that has read a code.
func pairOffered(t *testing.T, offered *phone) *phone {
	t.Helper()
	status, data := offered.pairOnce(t, "Test phone")
	if status != http.StatusOK {
		t.Fatalf("pair: %d %s", status, data)
	}
	return offered.paired(t, data)
}

type event struct {
	name string
	data []byte
}

// stream is a phone's open event stream.
type stream struct {
	events chan event
	cancel context.CancelFunc
	done   chan struct{} // closed once the stream has ended
	ended  time.Time     // set before done is closed
	last   map[string][]byte
	first  []string // the names of the first four events
	all    []event  // every event that was read, in order
}

// open opens the event stream and reads the four events that every stream
// begins with.
func (p *phone) open(t *testing.T) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", p.base+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = p.header("GET", "/api/events", nil)
	// The limit is for the answer to begin; the stream itself has none.
	late := time.AfterFunc(patience, cancel)
	resp, err := p.client.Do(req)
	late.Stop()
	if err != nil {
		cancel()
		t.Fatalf("events: %v", err)
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		t.Fatalf("events: %d %q %s", resp.StatusCode, resp.Header.Get("Content-Type"), data)
	}

	s := &stream{events: make(chan event, 1024), cancel: cancel, done: make(chan struct{}), last: map[string][]byte{}}
	go func() {
		defer func() {
			resp.Body.Close()
			s.ended = time.Now()
			close(s.events)
			close(s.done)
		}()
		r := bufio.NewReader(resp.Body)
		var ev event
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSuffix(line, "\n")
			if name, ok := strings.CutPrefix(line, "event: "); ok {
				ev.name = name
			} else if data, ok := strings.CutPrefix(line, "data: "); ok {
				ev.data = []byte(data)
			} else if line == "" && ev.name != "" {
				s.events <- ev
				ev = event{}
			}
		}
	}()
	t.Cleanup(s.close)

	for range 4 {
		ev, ok := s.next(patience)
		if !ok {
			t.Fatalf("the stream gave only %v", s.first)
		}
		s.first = append(s.first, ev.name)
	}
	return s
}

// close drops the stream from the phone's side.
func (s *stream) close() {
	s.cancel()
	for range s.events {
	}
}

// next returns the next event. ok is false if none came in time or the stream
// ended.
func (s *stream) next(limit time.Duration) (event, bool) {
	select {
	case ev, ok := <-s.events:
		if ok {
			s.last[ev.name] = ev.data
			s.all = append(s.all, ev)
		}
		return ev, ok
	case <-time.After(limit):
		return event{}, false
	}
}

// await reads events until the newest one of the name is as wanted, and returns
// it.
func await[T any](t *testing.T, s *stream, name, what string, wanted func(T) bool) T {
	t.Helper()
	started := time.Now()
	for {
		if data, ok := s.last[name]; ok {
			if v := decode[T](t, data); wanted(v) {
				return v
			}
		}
		if _, ok := s.next(patience - time.Since(started)); !ok {
			t.Fatalf("%s: not after %v; newest %s event: %s", what, time.Since(started), name, s.last[name])
		}
	}
}
