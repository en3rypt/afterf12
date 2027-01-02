package httpd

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
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	"unicode"

	"deck/internal/actions"
	"deck/internal/agent"
	"deck/internal/auth"
	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/follow"
	"deck/internal/hub"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/platform/fake"
	"deck/internal/recent"
	"deck/internal/sessions"
	"deck/internal/store"
	"deck/internal/talk"
)

const (
	lanIP     = "192.168.0.10"
	phoneHost = lanIP + ":47800"
	adminHost = "127.0.0.1:47801"
)

// syncBuffer collects the log of a test.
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

type rig struct {
	t        *testing.T
	deps     Deps
	store    *store.Store
	hub      *hub.Hub
	fake     *fake.Fake
	broker   *agent.Broker
	macros   *macro.Engine
	pairing  *auth.Pairing
	tokens   *auth.Admin
	phone    *phone
	admin    *admin
	log      *syncBuffer
	dir      string // the data folder
	settings string // the file SettingsPath answers with
	pending  chan model.Approval
	follow   *follow.Waiters
	talk     *talk.Log // takes what the actions say, and keeps it
	scripts  *taps     // stands in for the runner of the script keys
}

// taps notes each tap on a script key and passes it on to next, if that is set.
// Without next no script runs, and every tap counts as started.
type taps struct {
	mu   sync.Mutex
	ids  []string
	next actions.Scripts
}

func (s *taps) Press(id string) (started, known bool) {
	s.mu.Lock()
	s.ids = append(s.ids, id)
	next := s.next
	s.mu.Unlock()
	if next != nil {
		return next.Press(id)
	}
	return true, true
}

func (s *taps) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.ids)
}

func page(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

// pages are stand-ins for the files of web/.
func pages() fstest.MapFS {
	return fstest.MapFS{
		"phone/index.html":  page("<!doctype html><title>%NAME%</title><p>phone %NAME%</p>"),
		"phone/app.js":      page("export const name = \"%NAME%\";\n" + strings.Repeat("export const a = 1;\n", 50)),
		"phone/awake.mp4":   page("0123456789abcdef"),
		"phone/notes.txt":   page("not a page file"),
		"phone/.hidden.js":  page("hidden"),
		"shared/tokens.css": page(":root { --bg: black; }\n"),
		"admin/index.html":  page("<!doctype html><title>%NAME%</title><p>editor</p>"),
		"admin/admin.js":    page("export const editor = true;\n"),
		"extra/mono.css":    page(".dk[data-look=\"mono\"] { --r: 4px; }\n"),
	}
}

// testConfig is the full fixture with macros that run nothing outside the test.
func testConfig(t *testing.T) model.Config {
	t.Helper()
	data, err := os.ReadFile("../model/testdata/config/full.json")
	if err != nil {
		t.Fatal(err)
	}
	var c model.Config
	if err := model.DecodeStrict(bytes.NewReader(data), &c); err != nil {
		t.Fatal(err)
	}
	for i := range c.Projects {
		c.Projects[i].Path = t.TempDir()
	}
	c.Macros[0].Steps = model.List[model.Step]{{Type: model.StepDelay, Ms: 60000}}
	for i := 1; i < len(c.Macros); i++ {
		c.Macros[i].Steps = model.List[model.Step]{}
	}
	return c
}

// setup adjusts the dependencies before the servers are made.
type setup func(*Deps)

func newRig(t *testing.T, options ...setup) *rig {
	t.Helper()
	r := &rig{t: t, fake: fake.New(), log: &syncBuffer{}, pending: make(chan model.Approval, 32),
		scripts: &taps{}}
	logger := slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelDebug}))

	var err error
	r.dir = t.TempDir()
	if r.store, err = store.Open(r.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.SaveConfig(testConfig(t), 1); err != nil {
		t.Fatal(err)
	}
	r.hub = hub.New()
	t.Cleanup(r.hub.Close)
	table := sessions.New(nil)
	var announced sync.Map
	r.broker = agent.NewBroker(agent.Options{
		Adapters: []agent.Adapter{claude.Adapter{}},
		Hold:     func(string) string { return model.HoldRace },
		OnEvent:  table.Apply,
		OnChange: func(items []model.Approval) {
			r.hub.SetApprovals(items)
			table.SetApprovals(items)
			for _, a := range items {
				if _, seen := announced.LoadOrStore(a.ID, true); !seen {
					r.pending <- a
				}
			}
		},
		Log: logger,
	})
	r.macros = macro.New(macro.Env{Platform: r.fake, LogDir: t.TempDir(), Log: logger}, nil)
	t.Cleanup(r.macros.Stop)
	r.pairing = auth.NewPairing(nil)
	r.tokens = auth.NewAdmin(nil)
	r.settings = filepath.Join(t.TempDir(), "settings.json")
	r.follow = follow.New(nil)
	t.Cleanup(r.follow.Close)
	r.talk = talk.New(func() bool { return true })

	noCLI := func() *claudecli.CLI { return nil }
	r.deps = Deps{
		Store:    r.store,
		Hub:      r.hub,
		Macros:   r.macros,
		Broker:   r.broker,
		Pairing:  r.pairing,
		Admin:    r.tokens,
		Platform: r.fake,
		CLI:      noCLI,
		Static:   pages(),
		SettingsPath: func(string, string) (string, error) {
			return r.settings, nil
		},
		PhoneURL: func() (string, error) { return "http://" + phoneHost, nil },
		Follow:   r.follow,
		Log:      logger,
		Recent:   recent.New(nil),
	}
	for _, option := range options {
		option(&r.deps)
	}
	r.deps.Actions = actions.New(actions.Deps{
		Store:    r.store,
		Platform: r.deps.Platform,
		Macros:   r.macros,
		Broker:   r.broker,
		CLI:      r.deps.CLI,
		Sessions: table,
		Follow:   r.follow,
		Talk:     r.talk,
		Scripts:  r.scripts,
		RunDir:   t.TempDir(),
	})
	r.deps.Icons = NewIcons(r.deps.Platform, filepath.Join(t.TempDir(), "icons"))

	r.phone = NewPhone(r.deps).(*phone)
	r.admin = NewAdmin(r.deps).(*admin)
	// The network and the settings managed on this computer are not read.
	lan := func() []netip.Addr { return []netip.Addr{netip.MustParseAddr(lanIP)} }
	r.phone.hosts.addrs.read = lan
	r.admin.hosts.addrs.read = lan
	r.admin.policy = func(context.Context, string) string { return "ok" }
	return r
}

// device is a paired phone of a test.
type device struct {
	id  string
	key []byte
}

func (r *rig) addDevice(name string) device {
	r.t.Helper()
	d := device{id: model.NewID("d"), key: make([]byte, 32)}
	rand.Read(d.key)
	err := r.store.PutDevice(model.Device{ID: d.id, Name: name, Key: base64.RawURLEncoding.EncodeToString(d.key),
		May: model.FullControl()})
	if err != nil {
		r.t.Fatal(err)
	}
	return d
}

// signature builds the header of spec 3.4 with the standard library.
func signature(id string, key []byte, method, path, body string, at time.Time) string {
	random := make([]byte, 12)
	rand.Read(random)
	nonce := base64.RawURLEncoding.EncodeToString(random)
	ts := strconv.FormatInt(at.UnixMilli(), 10)
	sum := sha256.Sum256([]byte(body))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("v1\n" + method + "\n" + path + "\n" + ts + "\n" + nonce + "\n" + hex.EncodeToString(sum[:])))
	return "v1 " + id + " " + ts + " " + nonce + " " + hex.EncodeToString(mac.Sum(nil))
}

// request is a request that has arrived from the address from, at the address
// to.
func request(method, target, body, from, to string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = to
	req.RemoteAddr = from
	local := net.TCPAddrFromAddrPort(netip.MustParseAddrPort(to))
	return req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, local))
}

func phoneRequest(method, target, body string) *http.Request {
	return request(method, target, body, "192.168.0.20:50000", phoneHost)
}

func adminRequest(method, target, body string) *http.Request {
	return request(method, target, body, "127.0.0.1:50001", adminHost)
}

func signed(d device, method, target, body string) *http.Request {
	req := phoneRequest(method, target, body)
	req.Header.Set("X-Deck-Auth", signature(d.id, d.key, method, target, body, time.Now()))
	return req
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// post sends a signed action.
func (r *rig) post(d device, path, body string) *httptest.ResponseRecorder {
	return serve(r.phone, signed(d, http.MethodPost, path, body))
}

// editor sends a request of a signed-in editor.
func (r *rig) editor(method, target, body string) *httptest.ResponseRecorder {
	req := adminRequest(method, target, body)
	req.Header.Set("Authorization", "Bearer "+r.token())
	return serve(r.admin, req)
}

func (r *rig) token() string {
	r.t.Helper()
	token, ok := r.tokens.Login(r.tokens.NewCode())
	if !ok {
		r.t.Fatal("no token")
	}
	return token
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := model.DecodeStrict(bytes.NewReader(w.Body.Bytes()), &v); err != nil {
		t.Fatalf("status %d, body %q: %v", w.Code, w.Body, err)
	}
	return v
}

// wantOK fails unless the answer is 200.
func wantOK(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
}

// wantError checks the status, the code and, unless "", the message of an
// error, and that the message follows the punctuation rule.
func wantError(t *testing.T, w *httptest.ResponseRecorder, status int, code, message string) model.ErrorResponse {
	t.Helper()
	if w.Code != status {
		t.Errorf("status = %d, want %d (body %s)", w.Code, status, w.Body)
	}
	got := decode[model.ErrorResponse](t, w)
	if got.Error != code || message != "" && got.Message != message {
		t.Errorf("error = {%q, %q}, want {%q, %q}", got.Error, got.Message, code, message)
	}
	checkMessage(t, got.Message)
	return got
}

func checkMessage(t *testing.T, message string) {
	t.Helper()
	if message == "" || !unicode.IsUpper([]rune(message)[0]) {
		t.Errorf("message %q does not start with a capital letter", message)
	}
	several := strings.Contains(message, ". ")
	if period := strings.HasSuffix(message, "."); period != several {
		t.Errorf("message %q breaks the punctuation rule", message)
	}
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

// server runs a handler on a loopback port.
func server(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	s := httptest.NewUnstartedServer(nil)
	s.Config = NewServer(h)
	s.Start()
	t.Cleanup(s.Close)
	return s
}

type event struct{ name, data string }

// stream is an open live stream.
type stream struct {
	status int
	header http.Header
	events chan event // closed when the stream ends
	stop   context.CancelFunc
}

func openStream(t *testing.T, s *httptest.Server, d device) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", signature(d.id, d.key, http.MethodGet, "/api/events", "", time.Now()))
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	st := &stream{status: resp.StatusCode, header: resp.Header, events: make(chan event, 64), stop: cancel}
	go func() {
		defer close(st.events)
		if resp.StatusCode != http.StatusOK {
			return
		}
		lines := bufio.NewScanner(resp.Body)
		lines.Buffer(nil, 1<<20)
		var e event
		for lines.Scan() {
			switch line := lines.Text(); {
			case strings.HasPrefix(line, "event: "):
				e.name = line[len("event: "):]
			case strings.HasPrefix(line, "data: "):
				e.data = line[len("data: "):]
			case line == "" && e.name != "":
				st.events <- e
				e = event{}
			}
		}
	}()
	return st
}

// next returns the next event of the stream.
func (s *stream) next(t *testing.T) event {
	t.Helper()
	select {
	case e, ok := <-s.events:
		if !ok {
			t.Fatal("the stream ended")
		}
		return e
	case <-time.After(time.Minute):
		t.Fatal("no event")
	}
	return event{}
}

// ready reads the five events every stream starts with.
func (s *stream) ready(t *testing.T) *stream {
	t.Helper()
	for range 5 {
		s.next(t)
	}
	return s
}

// ended reports whether the stream ends within the time.
func (s *stream) ended(within time.Duration) bool {
	deadline := time.After(within)
	for {
		select {
		case _, ok := <-s.events:
			if !ok {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

// held is a hook call that is waiting for its answer.
type held struct {
	approval model.Approval
	answer   *httptest.ResponseRecorder
	done     chan struct{} // closed when the hook is answered
}

// hook sends a permission request through the admin server and waits until it
// is pending.
func (r *rig) hook(tool string, input any) *held {
	r.t.Helper()
	body, err := json.Marshal(map[string]any{
		"session_id":      "11111111-1111-4111-8111-111111111111",
		"cwd":             r.t.TempDir(),
		"hook_event_name": "PermissionRequest",
		"tool_name":       tool,
		"tool_input":      input,
	})
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	req := adminRequest(http.MethodPost, "/hook/v1/PermissionRequest", string(body))
	local := req.Context().Value(http.LocalAddrContextKey)
	req = req.WithContext(context.WithValue(ctx, http.LocalAddrContextKey, local))
	req.Header.Set("X-Deck-Hook", r.store.HookToken())
	h := &held{answer: httptest.NewRecorder(), done: make(chan struct{})}
	go func() {
		defer close(h.done)
		r.admin.ServeHTTP(h.answer, req)
	}()
	r.t.Cleanup(func() {
		cancel()
		<-h.done
	})
	select {
	case h.approval = <-r.pending:
	case <-h.done:
		r.t.Fatalf("the hook was answered at once: %d %s", h.answer.Code, h.answer.Body)
	case <-time.After(time.Minute):
		r.t.Fatal("no approval")
	}
	return h
}

func (h *held) wait(t *testing.T) string {
	t.Helper()
	select {
	case <-h.done:
	case <-time.After(time.Minute):
		t.Fatal("the hook is still held")
	}
	return h.answer.Body.String()
}

// noName is a computer without a .local name.
type noName struct{ platform.Platform }

func (noName) Hostname() string { return "" }

func readAll(t *testing.T, r io.Reader) string {
	t.Helper()
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
