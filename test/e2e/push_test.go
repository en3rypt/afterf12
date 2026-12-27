//go:build e2e

package e2e

// Notifications on a locked phone (section 74) from end to end: the switch in the
// editor, a phone that signs up over TLS, a session that needs an answer, and
// the message at the push service.
//
// No push service is contacted. The program runs with -fake and -push-host, so
// the test's own receiver on 127.0.0.1 is the only address it may send to, and
// every registration names that receiver. Every key is made by the running
// program or test, stays in memory or in the test's own data folder, and is
// never shown.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// toldAfter is how long the computer waits before it tells a phone (74.5).
	// It is only a lower bound here: nothing may come sooner.
	toldAfter = 20 * time.Second

	needOne   = `{"kind":"need","n":1}`
	needTwo   = `{"kind":"need","n":2}`
	needThree = `{"kind":"need","n":3}`
	testText  = `{"kind":"test","n":1}`
)

// delivery is one request that reached the push service.
type delivery struct {
	method, host, path string
	header             http.Header
	body               []byte
	at                 time.Time
}

// pushService plays the push service of the phones' browsers on 127.0.0.1. It
// takes every message, and keeps the path of every request it ever got.
type pushService struct {
	host string // 127.0.0.1:<port>
	got  chan delivery

	mu    sync.Mutex
	paths []string
	once  int // the answer to the next request only, 0: taken
}

func newPushService(t *testing.T) *pushService {
	t.Helper()
	s := &pushService{got: make(chan delivery, 32)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := time.Now()
		body, _ := io.ReadAll(io.LimitReader(r.Body, 8192))
		s.mu.Lock()
		s.paths = append(s.paths, r.URL.Path)
		status := s.once
		if status == 0 {
			status = http.StatusCreated
		}
		s.once = 0
		s.mu.Unlock()
		s.got <- delivery{method: r.Method, host: r.Host, path: r.URL.Path, header: r.Header.Clone(), body: body, at: at}
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	s.host = strings.TrimPrefix(server.URL, "http://")
	if !strings.HasPrefix(s.host, "127.0.0.1:") {
		t.Fatalf("the push service listens on %s, not on 127.0.0.1", s.host)
	}
	return s
}

// answerOnce sets the answer to the next request.
func (s *pushService) answerOnce(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.once = status
}

// all returns the path of every request so far, in order.
func (s *pushService) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.paths)
}

// registration is what a phone's browser holds: an address at the push service,
// a key of its own and a secret.
type registration struct {
	endpoint, path string
	key            *ecdh.PrivateKey
	auth           []byte
}

func (s *pushService) registration(t *testing.T, path string) *registration {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &registration{endpoint: "http://" + s.host + path, path: path, key: key, auth: randomBytes(16)}
}

// next waits for the next request, which must be a message for r, signed for
// the Mac's key and holding exactly content. It returns when it arrived.
func (s *pushService) next(t *testing.T, r *registration, macKey, content string) time.Time {
	t.Helper()
	var d delivery
	select {
	case d = <-s.got:
	case <-time.After(patience):
		t.Fatalf("no message for %s within %v", r.path, patience)
	}
	if d.path != r.path {
		t.Fatalf("a message went to %s, the next one must go to %s", d.path, r.path)
	}
	if d.method != http.MethodPost || d.host != s.host {
		t.Fatalf("%s to host %s, want POST to %s", d.method, d.host, s.host)
	}
	for name, want := range map[string]string{
		"Topic": "deck", "TTL": "600", "Urgency": "high", "Content-Encoding": "aes128gcm",
	} {
		if got := d.header.Get(name); got != want {
			t.Errorf("%s: header %s is %q, want %q", r.path, name, got, want)
		}
	}
	// The header holds a token, so it is not shown.
	signed := d.header.Get("Authorization")
	if !strings.HasPrefix(signed, "vapid t=") || !strings.HasSuffix(signed, ", k="+macKey) {
		t.Errorf("%s: the message is not signed for the key of the latest hello", r.path)
	}
	if len(d.body) != 358 {
		t.Errorf("%s: the message has %d bytes, want 358", r.path, len(d.body))
	}
	got, err := r.decrypt(d.body)
	if err != nil {
		t.Fatalf("%s: %v", r.path, err)
	}
	if got != content {
		t.Fatalf("%s: the message holds %q, want %q", r.path, got, content)
	}
	return d.at
}

// decrypt reads a message as the phone's browser does (RFC 8291 and 8188) and
// returns what it holds. The record must be 256 bytes: the content, the byte 2
// and zeros.
func (r *registration) decrypt(body []byte) (string, error) {
	const head = 16 + 4 + 1 // the salt, the record size and the key's length
	if len(body) < head || len(body) < head+int(body[20]) {
		return "", errors.New("the message is too short")
	}
	salt, size, id, sealed := body[:16], binary.BigEndian.Uint32(body[16:20]), body[head:head+int(body[20])], body[head+int(body[20]):]
	if size != 4096 {
		return "", fmt.Errorf("record size %d, want 4096", size)
	}
	mac, err := ecdh.P256().NewPublicKey(id)
	if err != nil {
		return "", errors.New("the message names no key")
	}
	secret, err := r.key.ECDH(mac)
	if err != nil {
		return "", err
	}
	info := "WebPush: info\x00" + string(r.key.PublicKey().Bytes()) + string(id)
	ikm, err := hkdf.Key(sha256.New, secret, r.auth, info, 32)
	if err != nil {
		return "", err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return "", err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	record, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return "", errors.New("the message does not decrypt with the phone's key")
	}
	if len(record) != 256 {
		return "", fmt.Errorf("the record has %d bytes, want 256", len(record))
	}
	end := len(record) - 1
	for end >= 0 && record[end] == 0 {
		end--
	}
	if end < 0 || record[end] != 2 {
		return "", errors.New("the content has no end mark")
	}
	return string(record[:end]), nil
}

// signUp sends a registration as the phone's page does.
func (p *phone) signUp(t *testing.T, r *registration) (int, []byte) {
	t.Helper()
	return p.call(t, "POST", "/api/push", map[string]any{
		"rid": newRID(), "endpoint": r.endpoint,
		"p256dh": b64.EncodeToString(r.key.PublicKey().Bytes()), "auth": b64.EncodeToString(r.auth),
		"done": false,
	})
}

func (p *phone) mustSignUp(t *testing.T, r *registration) {
	t.Helper()
	if status, data := p.signUp(t, r); status != http.StatusOK || decode[actionResponse](t, data).Status != "ok" {
		t.Fatalf("sign up: %d %s", status, data)
	}
}

// pushHello is what a hello says about notifications: the Mac's public key, and
// whether it holds a registration of this phone.
type pushHello struct {
	Push   string `json:"push"`
	Pushed bool   `json:"pushed"`
}

// online reports whether the program counts the phone's deck as open.
func (d *deck) online(t *testing.T, id string) bool {
	t.Helper()
	return slices.ContainsFunc(d.devices(t), func(v device) bool { return v.ID == id && v.Online })
}

// glance opens the phone's deck, reads what its hello says and closes it again.
// It returns once the program has seen the deck close.
func (d *deck) glance(t *testing.T, p *phone) pushHello {
	t.Helper()
	s := p.open(t)
	hello := decode[pushHello](t, s.last["hello"])
	s.close()
	eventually(t, "the deck counts as closed", func() bool { return !d.online(t, p.id) })
	return hello
}

// switchPush turns notifications on or off, as the editor does.
func (d *deck) switchPush(t *testing.T, on bool) {
	t.Helper()
	d.changeConfig(t, func(config map[string]any) {
		config["settings"].(map[string]any)["push"] = map[string]any{"on": on}
	})
}

// wantPushFile checks that push.json is there, for its owner only, or is not
// there. What it holds is never read.
func (d *deck) wantPushFile(t *testing.T, there bool) {
	t.Helper()
	info, err := os.Stat(filepath.Join(d.data, "push.json"))
	switch {
	case !there && !errors.Is(err, fs.ErrNotExist):
		t.Fatalf("push.json is not gone (stat error: %v)", err)
	case there && err != nil:
		t.Fatalf("push.json: %v", err)
	case there && info.Mode().Perm() != 0o600:
		t.Fatalf("push.json has mode %o, want 600", info.Mode().Perm())
	}
}

// signedUpPhones are the phones the editor lists as signed up.
func (d *deck) signedUpPhones(t *testing.T) []string {
	t.Helper()
	var ids []string
	for _, p := range decode[[]struct {
		Device string `json:"device"`
	}](t, d.admin(t, "GET", "/admin/push", nil)) {
		ids = append(ids, p.Device)
	}
	slices.Sort(ids)
	return ids
}

func (d *deck) wantSignedUp(t *testing.T, phones ...*phone) {
	t.Helper()
	var want []string
	for _, p := range phones {
		want = append(want, p.id)
	}
	slices.Sort(want)
	if got := d.signedUpPhones(t); !slices.Equal(got, want) {
		t.Fatalf("signed up: %v, want %v", got, want)
	}
}

// pushSessions are the made-up sessions of TestPush.
var pushSessions = [...]struct{ id, name, cwd string }{
	{"11111111-1111-4111-8111-111111111111", "Fix tests", "/Users/me/Work/web"},
	{"22222222-2222-4222-8222-222222222222", "Update the help", "/Users/me/Work/help"},
	{"33333333-3333-4333-8333-333333333333", "Write the guide", "/Users/me/Work/docs"},
	{"44444444-4444-4444-8444-444444444444", "Tidy the build", "/Users/me/Work/api"},
}

// requests says which of pushSessions have a request open.
type requests [len(pushSessions)]bool

// list makes the stand-in list the sessions: it says waiting for as long as a
// request is open, and busy else. The program reads this once more before it
// sends a message (87.2).
func (d *deck) list(t *testing.T, open requests) {
	t.Helper()
	var list []map[string]any
	for i, s := range pushSessions {
		status := "busy"
		if open[i] {
			status = "waiting"
		}
		list = append(list, map[string]any{
			"pid": 4241 + i, "id": fmt.Sprintf("abcd000%d", i+1), "cwd": s.cwd, "kind": "interactive",
			"startedAt": 1_700_000_000_000 + i, "sessionId": s.id, "name": s.name, "status": status,
		})
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	d.setRoster(t, string(data))
}

// ask makes session i need an answer: the stand-in says that it waits, and its
// Notification hook runs, as when Claude Code shows a permission prompt. It
// returns a time before all of that.
func (d *deck) ask(t *testing.T, open *requests, i int) time.Time {
	t.Helper()
	before := time.Now()
	open[i] = true
	d.list(t, *open)
	payload := filepath.Join(t.TempDir(), "notification.json")
	s := pushSessions[i]
	if err := os.WriteFile(payload, marshal(t, map[string]string{
		"session_id": s.id, "cwd": s.cwd, "hook_event_name": "Notification",
		"message": "Claude needs your permission", "notification_type": "permission_prompt",
	}), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(hookBin, "-settings", d.settings, "-event", "Notification", "-payload", payload)
	cmd.Env = childEnv(d.home)
	hook := hookRun{start(t, cmd)}
	hook.finish(t, patience)
	return before
}

// answer is the request of session i being answered at the computer: no hook
// says so while the command runs, only the stand-in.
func (d *deck) answer(t *testing.T, open *requests, i int) {
	t.Helper()
	open[i] = false
	d.list(t, *open)
}

// waited checks that a message did not come before its time.
func waited(t *testing.T, since, arrived time.Time) {
	t.Helper()
	d := arrived.Sub(since)
	t.Logf("TIME the message after the request: %v (at least %v)", d.Round(time.Millisecond), toldAfter)
	if d < toldAfter {
		t.Errorf("the message came after %v, sooner than %v", d, toldAfter)
	}
}

// TestPush runs sections 74, 86.5 and 87.5. That something is not sent is proven by
// order, not by waiting: a later message that did arrive shows that the earlier
// one would have, and the push service's list of every request, compared at the
// end, shows that there was no other.
func TestPush(t *testing.T) {
	logTime(t)
	service := newPushService(t)
	ts := newTailscale(t)
	d := startDeck(t, "-tailscale", ts.bin, "-push-host", service.host)
	d.goPrivate(t)
	client := startProxy(t, d.port) // TLS, as with Tailscale
	newPhone := func() *phone {
		t.Helper()
		return pairOffered(t, d.offerAt(t, privateURL, client))
	}
	d.installHooks(t)
	var asking requests
	d.list(t, asking) // all at work

	// Off until it is switched on.
	d.wantPushFile(t, false)
	d.switchPush(t, true)
	d.wantPushFile(t, true)

	// Two phones: one stays locked, the other has the deck open. Its stream also
	// has the sessions read once, so that a request that comes later is news.
	locked, open := newPhone(), newPhone()
	deckOpen := open.open(t)
	await(t, deckOpen, "state", "the sessions at work", func(st stateEvent) bool {
		return len(st.Sessions) == len(pushSessions) &&
			!slices.ContainsFunc(st.Sessions, func(s sessionView) bool { return s.Status != "busy" })
	})
	hello := decode[pushHello](t, deckOpen.last["hello"])
	if hello.Push == "" || hello.Pushed {
		t.Fatalf("hello before signing up: has a key %v, pushed %v", hello.Push != "", hello.Pushed)
	}
	key := hello.Push

	// The receiver is the only address the program may send to.
	elsewhere := service.registration(t, "/elsewhere")
	elsewhere.endpoint = "http://127.0.0.1:1/elsewhere"
	status, data := locked.signUp(t, elsewhere)
	wantError(t, status, data, http.StatusBadRequest, "invalid")

	lockedSub, openSub := service.registration(t, "/locked"), service.registration(t, "/open")
	locked.mustSignUp(t, lockedSub)
	open.mustSignUp(t, openSub)
	d.wantSignedUp(t, locked, open)

	// A session needs an answer: the locked phone is told, once and after 20 s.
	asked := d.ask(t, &asking, 0)
	await(t, deckOpen, "state", "a session waits", func(st stateEvent) bool {
		return slices.ContainsFunc(st.Sessions, func(s sessionView) bool { return s.Status == "waiting" })
	})
	waited(t, asked, service.next(t, lockedSub, key, needOne))

	// The phone with the open deck got none: it would have been due at the same
	// moment, and the first message it gets is this later test. The push
	// service answers it, once, that the registration is gone.
	if !d.online(t, open.id) {
		t.Fatal("the deck was not open all along")
	}
	// The locked phone signs off, so that nothing more can become due for it.
	if status, data := locked.call(t, "POST", "/api/push/off", map[string]string{"rid": newRID()}); status != http.StatusOK {
		t.Fatalf("sign off: %d %s", status, data)
	}
	d.wantSignedUp(t, open)
	service.answerOnce(http.StatusGone)
	d.admin(t, "POST", "/admin/push/test", map[string]string{"device": open.id})
	service.next(t, openSub, key, testText)

	eventually(t, "the registration is removed", func() bool { return len(d.signedUpPhones(t)) == 0 })
	deckOpen.close()
	eventually(t, "the deck counts as closed", func() bool { return !d.online(t, open.id) })
	if h := d.glance(t, open); h.Push != key || h.Pushed {
		t.Fatalf("the next stream after a 410: same key %v, pushed %v", h.Push == key, h.Pushed)
	}

	// The phone signs up again and gets the next message.
	againSub := service.registration(t, "/open-again")
	open.mustSignUp(t, againSub)
	d.wantSignedUp(t, open)

	// A request that is answered within the 20 s is not told. A second session
	// asks, a third one after it, and the second is answered at the computer:
	// the stand-in calls it busy, and no hook says anything. A message for it
	// would be due before that of the third, so the next one to arrive, which
	// must come 20 s after the third asked and count only the sessions that
	// still wait, shows that there was none. No deck is open now: with one, the
	// roster would be read every 10 s anyway, and here only the read before
	// sending can learn of the answer in time.
	d.ask(t, &asking, 1)
	asked = d.ask(t, &asking, 2)
	d.answer(t, &asking, 1)
	waited(t, asked, service.next(t, againSub, key, needTwo))

	// Off and on again. A third phone signs up just before: it was never sent
	// anything, so no limit of one a minute would hold back a message to it.
	old := newPhone()
	oldSub := service.registration(t, "/before-off")
	old.mustSignUp(t, oldSub)
	d.wantSignedUp(t, open, old)

	d.switchPush(t, false)
	d.wantPushFile(t, false)
	d.wantSignedUp(t)
	d.switchPush(t, true)
	d.wantPushFile(t, true)
	d.wantSignedUp(t)

	fresh := newPhone()
	hello = d.glance(t, fresh)
	if hello.Push == "" || hello.Push == key || hello.Pushed {
		t.Fatalf("hello after off and on: has a key %v, the old one %v, pushed %v",
			hello.Push != "", hello.Push == key, hello.Pushed)
	}
	key = hello.Push
	freshSub := service.registration(t, "/after-on")
	fresh.mustSignUp(t, freshSub)
	d.wantSignedUp(t, fresh)
	for _, p := range []*phone{open, old} {
		status, data := d.adminTry(t, "POST", "/admin/push/test", map[string]string{"device": p.id})
		wantError(t, status, data, http.StatusNotFound, "notfound")
	}

	// One more request: a registration from before the switch would be told at
	// the same moment as the new one. The test message comes later still.
	asked = d.ask(t, &asking, 3)
	waited(t, asked, service.next(t, freshSub, key, needThree))
	d.admin(t, "POST", "/admin/push/test", map[string]string{"device": fresh.id})
	service.next(t, freshSub, key, testText)

	// The program has ended, so nothing more can come: these were all.
	d.stop(t)
	want := []string{lockedSub.path, openSub.path, againSub.path, freshSub.path, freshSub.path}
	if got := service.all(); !slices.Equal(got, want) {
		t.Errorf("the push service got requests for %v, want %v", got, want)
	}
}
