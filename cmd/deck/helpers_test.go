package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/auth"
	"deck/internal/model"
)

const patience = 60 * time.Second

// syncBuffer is a buffer that is written and read from several goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// logDuration prints how long a test that runs a script took, if it fails.
func logDuration(t *testing.T) {
	start := time.Now()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("took %v", time.Since(start))
		}
	})
}

// eventually waits until ok holds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never happened: %s", what)
		}
	}
}

// ownHome gives the test a home folder of its own, so that nothing of the real
// one is read or written.
func ownHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := listen(loopback, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return portOf(l)
}

// stubClaude writes a script that stands in for Claude Code, with one
// background session in its roster.
func stubClaude(t *testing.T) string {
	t.Helper()
	logDuration(t)
	path := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
case "$1" in
--version) echo "9.9.9 (stub)" ;;
agents) echo '[{"id":"abcd1234","sessionId":"sess-roster","kind":"background","state":"working","name":"nightly build","cwd":"/tmp"}]' ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

var editorLine = regexp.MustCompile(`(?m)^Editor: (http://127\.0\.0\.1:(\d+)/#c=([A-Za-z0-9_-]+))$`)

// agent is the whole program, running inside the test.
type agent struct {
	t                *testing.T
	data             string
	args             []string
	port, adminPort  int
	stdout, stderr   *syncBuffer
	stop             context.CancelFunc
	exit             chan int
	stopped          bool
	phoneURL, editor string
}

// startAgent runs the program in developer mode with the fake platform and no
// network.
func startAgent(t *testing.T, extra ...string) *agent {
	t.Helper()
	return startAgentIn(t, t.TempDir(), extra...)
}

// startAgentIn is startAgent with a data folder that holds something already.
func startAgentIn(t *testing.T, data string, extra ...string) *agent {
	t.Helper()
	ownHome(t)
	g := &agent{
		t:         t,
		data:      data,
		port:      freePort(t),
		adminPort: freePort(t),
		stdout:    &syncBuffer{},
		stderr:    &syncBuffer{},
		exit:      make(chan int, 1),
	}
	g.args = append([]string{"-dev", "-fake", "-lan=off", "-data", g.data,
		"-port", strconv.Itoa(g.port), "-admin-port", strconv.Itoa(g.adminPort)}, extra...)
	g.phoneURL = "http://127.0.0.1:" + strconv.Itoa(g.port)
	g.editor = "http://127.0.0.1:" + strconv.Itoa(g.adminPort)
	ctx, cancel := context.WithCancel(context.Background())
	g.stop = cancel
	go func() { g.exit <- run(ctx, g.args, g.stdout, g.stderr) }()
	t.Cleanup(g.end)
	eventually(t, "the editor's address is printed", func() bool {
		return editorLine.MatchString(g.stdout.String())
	})
	return g
}

// end stops the program and waits for it.
func (g *agent) end() {
	if g.stopped {
		return
	}
	g.stopped = true
	g.stop()
	select {
	case code := <-g.exit:
		if code != 0 {
			g.t.Errorf("exit code %d: %s", code, g.stderr.String())
		}
	case <-time.After(patience):
		g.t.Error("the program did not stop")
	}
}

// call sends a request and returns the status and body.
func call(t *testing.T, method, url, body string, header ...string) (int, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

// signIn uses the login code of the first printed address.
func signIn(t *testing.T, editor, code string) string {
	t.Helper()
	body, _ := json.Marshal(model.LoginRequest{Code: code})
	status, data := call(t, http.MethodPost, editor+"/admin/login", string(body))
	var answer model.LoginResponse
	if status != http.StatusOK || json.Unmarshal(data, &answer) != nil {
		t.Fatalf("login: %d %s", status, data)
	}
	return answer.Token
}

// get reads JSON from the editor's API.
func get[T any](t *testing.T, editor, token, path string) T {
	t.Helper()
	status, data := call(t, http.MethodGet, editor+path, "", "Authorization", "Bearer "+token)
	var v T
	if status != http.StatusOK || json.Unmarshal(data, &v) != nil {
		t.Fatalf("GET %s: %d %s", path, status, data)
	}
	return v
}

// phone is a paired phone.
type phone struct {
	base, id string
	key      []byte
}

// signature builds the header of spec 3.4.
func signature(id string, key []byte, method, path, body string) string {
	nonce := base64.RawURLEncoding.EncodeToString([]byte(model.NewToken(12))[:12])
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	sum := sha256.Sum256([]byte(body))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("v1\n" + method + "\n" + path + "\n" + ts + "\n" + nonce + "\n" + hex.EncodeToString(sum[:])))
	return "v1 " + id + " " + ts + " " + nonce + " " + hex.EncodeToString(mac.Sum(nil))
}

// pairPhone scans a code, as a phone would.
func pairPhone(t *testing.T, editor, token string) phone {
	t.Helper()
	// Full control, which a code asked for without a body no longer gives.
	status, data := call(t, http.MethodPost, editor+"/admin/pair",
		mustJSON(t, model.PairOfferRequest{May: model.FullControl()}), "Authorization", "Bearer "+token)
	var offer model.PairOffer
	if status != http.StatusOK || json.Unmarshal(data, &offer) != nil {
		t.Fatalf("pair offer: %d %s", status, data)
	}
	base, fragment, _ := strings.Cut(offer.URL, "/#p=")
	id, secretText, _ := strings.Cut(fragment, ".")
	secret, err := base64.RawURLEncoding.DecodeString(secretText)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(model.PairRequest{PairID: id, Name: "Test phone"})
	status, data = call(t, http.MethodPost, base+"/api/pair", string(body),
		"X-Deck-Auth", signature(id, secret, http.MethodPost, "/api/pair", string(body)))
	var answer model.PairResponse
	if status != http.StatusOK || json.Unmarshal(data, &answer) != nil {
		t.Fatalf("pair: %d %s", status, data)
	}
	return phone{base: base, id: answer.DeviceID, key: auth.DeviceKey(secret, answer.DeviceID)}
}

func (p phone) press(t *testing.T, keyID string) {
	t.Helper()
	body, _ := json.Marshal(model.PressRequest{RID: model.NewID("q"), KeyID: keyID})
	status, data := call(t, http.MethodPost, p.base+"/api/press", string(body),
		"X-Deck-Auth", signature(p.id, p.key, http.MethodPost, "/api/press", string(body)))
	if status != http.StatusOK {
		t.Fatalf("press %s: %d %s", keyID, status, data)
	}
}

// stream holds the latest event of each kind of a phone's live stream.
type stream struct {
	mu     sync.Mutex
	latest map[string][]byte
	close  context.CancelFunc
	ended  chan struct{}
}

func (p phone) stream(t *testing.T) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", signature(p.id, p.key, http.MethodGet, "/api/events", ""))
	// A connection of its own, so that closing it is seen by the server.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream: %d", resp.StatusCode)
	}
	s := &stream{latest: map[string][]byte{}, close: cancel, ended: make(chan struct{})}
	go func() {
		defer close(s.ended)
		defer resp.Body.Close()
		lines := bufio.NewScanner(resp.Body)
		lines.Buffer(nil, 1<<20)
		name := ""
		for lines.Scan() {
			if v, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
				name = v
			} else if v, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				s.mu.Lock()
				s.latest[name] = []byte(v)
				s.mu.Unlock()
			}
		}
	}()
	return s
}

// event waits for the latest event of a kind to satisfy ok.
func event[T any](t *testing.T, s *stream, name string, ok func(T) bool) T {
	t.Helper()
	var v T
	eventually(t, "a "+name+" event", func() bool {
		s.mu.Lock()
		data := s.latest[name]
		s.mu.Unlock()
		var next T
		if data == nil || json.Unmarshal(data, &next) != nil || !ok(next) {
			return false
		}
		v = next
		return true
	})
	return v
}

// held is a hook call that waits for its reply.
type held struct {
	done chan struct{}
	body []byte
	at   time.Time
}

// askPermission calls the permission hook of the agent, as Claude would.
func askPermission(t *testing.T, editor, data, session, command string) *held {
	t.Helper()
	header, err := os.ReadFile(filepath.Join(data, "hook.hdr"))
	if err != nil {
		t.Fatal(err)
	}
	name, token, _ := strings.Cut(strings.TrimSpace(string(header)), ": ")
	body, _ := json.Marshal(map[string]any{
		"session_id":      session,
		"cwd":             "/tmp/web",
		"hook_event_name": "PermissionRequest",
		"tool_name":       "Bash",
		"tool_input":      map[string]any{"command": command},
	})
	req, err := http.NewRequest(http.MethodPost, editor+"/hook/v1/PermissionRequest", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(name, token)
	h := &held{done: make(chan struct{})}
	go func() {
		defer close(h.done)
		client := &http.Client{Transport: &http.Transport{DialContext: (&net.Dialer{}).DialContext, DisableKeepAlives: true}}
		resp, err := client.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		h.body, err = io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Errorf("hook: %d %v", resp.StatusCode, err)
		}
		h.at = time.Now()
	}()
	return h
}

// released waits for the reply and checks that it is empty, so that Claude asks
// at the computer.
func (h *held) released(t *testing.T) {
	t.Helper()
	select {
	case <-h.done:
		if len(h.body) != 0 {
			t.Errorf("reply %q, want an empty one", h.body)
		}
	case <-time.After(patience):
		t.Fatal("the hook is still held")
	}
}
