package httpd

// Notifications on a locked phone: rule 96, the hello, the routes of both ports
// and the log. Nothing here sends a message. Every key is made by the running
// test.

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"deck/internal/model"
	"deck/internal/push"
)

// fakePush stands in for the program's sending. It checks a registration as the
// program does, against the push services of the browsers' makers, which it never
// contacts.
type fakePush struct {
	mu      sync.Mutex
	changed int
	tests   []string // "device wait"
	busy    bool     // a test was asked within the last minute
	at      int64
	problem string
}

func (f *fakePush) Check(sub push.Subscription) error {
	return push.NewSender(push.SenderOptions{}).Check(sub)
}

func (f *fakePush) Changed() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changed++
}

func (f *fakePush) Test(device string, after time.Duration) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.busy {
		return false
	}
	f.tests = append(f.tests, device+" "+after.String())
	return true
}

func (f *fakePush) Status(string) (int64, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at, f.problem
}

func (f *fakePush) changes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changed
}

const workerText = "self.name = \"the worker of the test\";\n"

// withPush gives the servers f and a worker of the test's own.
func withPush(f *fakePush) setup {
	return func(d *Deps) {
		d.Push = f
		files := pages()
		files["extra/sw.js"] = &fstest.MapFile{Data: []byte(workerText)}
		d.Static = files
	}
}

// turnPush saves the switch of the notifications.
func (r *rig) turnPush(on bool) {
	r.t.Helper()
	config, rev := r.store.Config()
	config.Settings.Push.On = on
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		r.t.Fatal(err)
	}
}

// registration is what a browser would sign up with.
func registration(t *testing.T, endpoint string) push.Subscription {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	return push.Subscription{
		Endpoint: endpoint,
		P256dh:   base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(auth),
	}
}

const pushAddress = "https://fcm.googleapis.com/fcm/send/marker-of-the-address"

var rids int

// pushBody is the body of POST /api/push, with a request ID of its own.
func pushBody(t *testing.T, sub push.Subscription) string {
	t.Helper()
	rids++
	body, err := json.Marshal(model.PushRequest{RID: fmt.Sprintf("p%d", rids),
		Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth, Done: true})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func ridBody() string {
	rids++
	return fmt.Sprintf(`{"rid":"p%d"}`, rids)
}

// privately sends a signed request of a phone under the private name.
func (r *rig) privately(d device, method, path, body string) *httptest.ResponseRecorder {
	req := proxyRequest(method, path, body)
	req.Header.Set("X-Deck-Auth", signature(d.id, d.key, method, path, body, time.Now()))
	return serve(r.phone, req)
}

// Rule 96: signing up needs an encrypted connection and the switch, and so does
// the worker.
func TestRule96(t *testing.T) {
	private := &fakePrivate{}
	own := newOwn(t, lanIP)
	f := &fakePush{}
	r := newRig(t, with(private), withOwn(own), withPush(f))
	d := r.addDevice("iPhone")
	sub := registration(t, pushAddress)

	// The three ways a phone reaches the Mac. use makes one of them the one that
	// is on.
	connections := []struct {
		name      string
		encrypted bool
		use       func()
		send      func(method, path, body string) *httptest.ResponseRecorder
	}{
		{"plain Wi-Fi", false,
			func() { private.set(""); own.set("") },
			func(method, path, body string) *httptest.ResponseRecorder {
				return serve(r.phone, signed(d, method, path, body))
			}},
		{"own certificate", true,
			func() { private.set(""); own.set(ownTag) },
			func(method, path, body string) *httptest.ResponseRecorder {
				return serve(r.phone, signedTLS(d, method, path, body))
			}},
		{"private", true,
			func() { private.set(tailHost); own.set("") },
			func(method, path, body string) *httptest.ResponseRecorder {
				return r.privately(d, method, path, body)
			}},
		// This computer itself, while the private connection is on.
		{"this computer", false,
			func() { private.set(tailHost); own.set("") },
			func(method, path, body string) *httptest.ResponseRecorder {
				req := request(method, path, body, "127.0.0.1:50002", "127.0.0.1:47800")
				req.Header.Set("X-Deck-Auth", signature(d.id, d.key, method, path, body, time.Now()))
				return serve(r.phone, req)
			}},
	}
	notFound := func(w *httptest.ResponseRecorder) {
		t.Helper()
		wantError(t, w, http.StatusNotFound, "notfound", "Not found")
	}
	for _, on := range []bool{false, true} {
		r.turnPush(on)
		for _, c := range connections {
			t.Run(fmt.Sprintf("%s, on %v", c.name, on), func(t *testing.T) {
				c.use()
				before := f.changes()
				w := c.send("POST", "/api/push", pushBody(t, sub))
				switch {
				case !c.encrypted:
					wantError(t, w, http.StatusForbidden, "forbidden", "Needs an encrypted connection")
				case !on:
					wantError(t, w, http.StatusConflict, "conflict", "Notifications are off on the computer")
				default:
					wantOK(t, w)
				}
				if kept := len(r.store.PushPhones()) == 1; kept != (c.encrypted && on) || (f.changes() > before) != kept {
					t.Errorf("kept %v, told %d times", kept, f.changes()-before)
				}
				worker := c.send("GET", "/sw.js", "")
				if c.encrypted && on {
					wantOK(t, worker)
					if got := worker.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" ||
						worker.Body.String() != workerText {
						t.Errorf("worker: %q %q", got, worker.Body)
					}
					wantOK(t, c.send("HEAD", "/sw.js", ""))
					notFound(c.send("POST", "/sw.js", ""))
				} else {
					notFound(worker)
				}
				if err := r.store.DeletePushPhone(d.id); err != nil {
					t.Fatal(err)
				}
			})
		}
	}

	// What can't be signed up is refused, and nothing is kept.
	private.set(tailHost)
	long := strings.Repeat("a", maxPushText)
	for name, change := range map[string]func(*push.Subscription){
		"another host":    func(s *push.Subscription) { s.Endpoint = "https://example.com/push" },
		"another port":    func(s *push.Subscription) { s.Endpoint = "https://fcm.googleapis.com:8443/x" },
		"plain HTTP":      func(s *push.Subscription) { s.Endpoint = "http://fcm.googleapis.com/x" },
		"no address":      func(s *push.Subscription) { s.Endpoint = "" },
		"no point":        func(s *push.Subscription) { s.P256dh = base64.RawURLEncoding.EncodeToString(make([]byte, 65)) },
		"no key":          func(s *push.Subscription) { s.P256dh = "" },
		"a short secret":  func(s *push.Subscription) { s.Auth = base64.RawURLEncoding.EncodeToString(make([]byte, 15)) },
		"a long secret":   func(s *push.Subscription) { s.Auth = base64.RawURLEncoding.EncodeToString(make([]byte, 17)) },
		"a long address":  func(s *push.Subscription) { s.Endpoint += long },
		"a padded key":    func(s *push.Subscription) { s.P256dh += strings.Repeat("=", maxPushText) },
		"a padded secret": func(s *push.Subscription) { s.Auth += strings.Repeat("=", maxPushText) },
	} {
		bad := sub
		change(&bad)
		w := r.privately(d, "POST", "/api/push", pushBody(t, bad))
		wantError(t, w, http.StatusBadRequest, "invalid", "The request isn't valid")
		if len(r.store.PushPhones()) != 0 {
			t.Fatalf("%s was kept", name)
		}
	}

	// Without the worker's file there is nothing to serve.
	bare := newRig(t, with(&fakePrivate{host: tailHost}), func(d *Deps) { d.Push = &fakePush{} })
	bare.turnPush(true)
	notFound(serve(bare.phone, proxyRequest("GET", "/sw.js", "")))
	// Without anything to send with, no phone can sign up.
	none := newRig(t, with(&fakePrivate{host: tailHost}))
	none.turnPush(true)
	w := none.privately(none.addDevice("iPhone"), "POST", "/api/push", pushBody(t, sub))
	wantError(t, w, http.StatusConflict, "conflict", "Notifications are off on the computer")
}

// The routes beside signing up, on both ports.
func TestPushRoutes(t *testing.T) {
	private := &fakePrivate{}
	f := &fakePush{}
	r := newRig(t, with(private), withPush(f))
	d, other := r.addDevice("iPhone"), r.addDevice("Pixel")
	post := func(d device, path, body string) *httptest.ResponseRecorder { return r.post(d, path, body) }
	list := func() model.List[model.PushPhone] {
		t.Helper()
		w := r.editor("GET", "/admin/push", "")
		wantOK(t, w)
		return decode[model.List[model.PushPhone]](t, w)
	}
	editorTest := func(id string) *httptest.ResponseRecorder {
		return r.editor("POST", "/admin/push/test", `{"device":"`+id+`"}`)
	}
	off := func(w *httptest.ResponseRecorder) {
		t.Helper()
		wantError(t, w, http.StatusConflict, "conflict", "Notifications are off on the computer")
	}

	// Off: nothing to test, nothing listed, and signing off does no harm.
	off(post(d, "/api/push/test", ridBody()))
	off(editorTest(d.id))
	wantOK(t, post(d, "/api/push/off", ridBody()))
	if w := r.editor("GET", "/admin/push", ""); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("off: %s", w.Body)
	}

	// On, not signed up.
	r.turnPush(true)
	wantError(t, post(d, "/api/push/test", ridBody()), http.StatusNotFound, "notfound", "No such phone")
	wantError(t, editorTest(d.id), http.StatusNotFound, "notfound", "No such phone")

	sign := func(d device, endpoint string) {
		t.Helper()
		private.set(tailHost)
		wantOK(t, r.privately(d, "POST", "/api/push", pushBody(t, registration(t, endpoint))))
		private.set("")
	}
	sign(d, pushAddress)
	sign(other, "https://web.push.apple.com/marker")
	sign(d, pushAddress+"-again") // in place of the first
	phones := r.store.PushPhones()
	if len(phones) != 2 || phones[0].Device != d.id || phones[0].Subscription.Endpoint != pushAddress+"-again" || !phones[0].Done {
		t.Fatalf("%d registrations", len(phones))
	}
	f.mu.Lock()
	f.at, f.problem = 1234, "Refused (403, BadJwtToken)"
	f.mu.Unlock()
	want := model.List[model.PushPhone]{
		{Device: d.id, Name: "iPhone", At: 1234, Error: "Refused (403, BadJwtToken)"},
		{Device: other.id, Name: "Pixel", At: 1234, Error: "Refused (403, BadJwtToken)"},
	}
	if got := list(); !slices.Equal(got, want) {
		t.Errorf("list: %+v", got)
	}

	// The phone's test waits 5 s, the editor's none. Neither needs TLS.
	wantOK(t, post(d, "/api/push/test", ridBody()))
	wantOK(t, editorTest(other.id))
	if tests := []string{d.id + " 5s", other.id + " 0s"}; !slices.Equal(f.tests, tests) {
		t.Errorf("tests: %q", f.tests)
	}
	f.busy = true
	const wait = "Wait a minute before the next test"
	wantError(t, post(d, "/api/push/test", ridBody()), http.StatusConflict, "conflict", wait)
	wantError(t, editorTest(d.id), http.StatusConflict, "conflict", wait)
	f.busy = false

	for _, body := range []string{"", `{"device":1}`, `{"device":"x","url":"y"}`} {
		wantError(t, r.editor("POST", "/admin/push/test", body), http.StatusBadRequest, "invalid", "The request isn't valid")
	}

	// Each removal is told on.
	removals := []struct {
		name string
		do   func() *httptest.ResponseRecorder
	}{
		{"signing off", func() *httptest.ResponseRecorder { return post(d, "/api/push/off", ridBody()) }},
		{"the editor removes the phone", func() *httptest.ResponseRecorder {
			return r.editor("DELETE", "/admin/devices/"+other.id, "")
		}},
		{"the phone removes itself", func() *httptest.ResponseRecorder { return post(d, "/api/unpair", ridBody()) }},
	}
	for i, removal := range removals {
		before := f.changes()
		wantOK(t, removal.do())
		if f.changes() != before+1 {
			t.Errorf("%s: told %d times", removal.name, f.changes()-before)
		}
		if i == 0 {
			sign(d, pushAddress)
			wantOK(t, post(d, "/api/push/off", ridBody()))
			sign(d, pushAddress)
		}
	}
	if got := list(); len(got) != 0 || len(r.store.PushPhones()) != 0 {
		t.Errorf("after the removals: %+v", got)
	}
}

// privateStream opens the live stream of a phone under the private name, or as a
// phone on plain Wi-Fi, and returns it.
func privateStream(t *testing.T, s *httptest.Server, d device, private bool) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	if private {
		req.Host = tailHost
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	req.Header.Set("X-Deck-Auth", signature(d.id, d.key, http.MethodGet, "/api/events", "", time.Now()))
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream: %d", resp.StatusCode)
	}
	st := &stream{events: make(chan event, 64), stop: cancel}
	go func() {
		defer close(st.events)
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

// helloOf reads an event, which must be a hello, and returns its two fields of
// the notifications and whether it has them at all.
func helloOf(t *testing.T, e event) (hello model.Hello, fields map[string]any) {
	t.Helper()
	if e.name != model.EvHello {
		t.Fatalf("event %q, want a hello", e.name)
	}
	if err := json.Unmarshal([]byte(e.data), &hello); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(e.data), &fields); err != nil {
		t.Fatal(err)
	}
	return hello, fields
}

// The hello names the key only while notifications are on and the stream is
// encrypted, and then says whether the Mac holds a registration of this phone.
func TestHelloPush(t *testing.T) {
	private := &fakePrivate{}
	r := newRig(t, with(private), withPush(&fakePush{}))
	d, other := r.addDevice("iPhone"), r.addDevice("Pixel")
	s := server(t, r.phone)

	check := func(what string, encrypted, key, pushed bool) {
		t.Helper()
		private.set("")
		if encrypted {
			private.set(tailHost)
		}
		st := privateStream(t, s, d, encrypted)
		defer st.stop()
		hello, fields := helloOf(t, st.next(t))
		_, hasPush := fields["push"]
		_, hasPushed := fields["pushed"]
		want := ""
		if key {
			want = r.store.PushKey().Public()
		}
		if hello.Push != want || hasPush != key || hello.Pushed != pushed || hasPushed != pushed {
			t.Errorf("%s: push %v (the key %v), pushed %v %v", what, hasPush, hello.Push == want, hasPushed, hello.Pushed)
		}
	}
	register := func(d device) {
		t.Helper()
		if _, err := r.store.PutPushPhone(push.Phone{Device: d.id, Subscription: registration(t, pushAddress)}); err != nil {
			t.Fatal(err)
		}
	}
	check("off", true, false, false)
	r.turnPush(true)
	check("on without a registration", true, true, false)
	register(other)
	check("another phone's registration", true, true, false)
	register(d)
	check("on with one", true, true, true)
	check("plain Wi-Fi", false, false, false)
}

// The switch sends the hello again to a deck that is open. A save of anything
// else does not.
func TestHelloPushAgain(t *testing.T) {
	private := &fakePrivate{host: tailHost}
	r := newRig(t, with(private), withPush(&fakePush{}))
	d := r.addDevice("iPhone")
	s := server(t, r.phone)
	st := privateStream(t, s, d, true)
	if hello, _ := helloOf(t, st.next(t)); hello.Push != "" {
		t.Fatal("off: a key")
	}
	for range 4 {
		st.next(t)
	}

	var keys []string
	turn := func(on bool) model.Hello {
		t.Helper()
		r.turnPush(on)
		hello, _ := helloOf(t, st.next(t))
		return hello
	}
	// Changed reasons send the list of requests again, so that event shows that
	// the save was looked at, and that no hello came before it.
	other := func() {
		t.Helper()
		config, rev := r.store.Config()
		config.Reasons = append(config.Reasons, model.Reason{ID: model.NewID("rs"), Text: "Not on this branch."})
		if _, err := r.store.SaveConfig(config, rev); err != nil {
			t.Fatal(err)
		}
		if e := st.next(t); e.name != model.EvApprovals {
			t.Fatalf("after another save: %q", e.name)
		}
	}
	other()
	for _, on := range []bool{true, false, true} {
		hello := turn(on)
		if (hello.Push != "") != on || hello.Pushed || hello.Device.ID != d.id {
			t.Errorf("on %v: key %v, pushed %v", on, hello.Push != "", hello.Pushed)
		}
		keys = append(keys, hello.Push)
		other()
	}
	if keys[0] == keys[2] {
		t.Error("the same key after the switch was off")
	}

	// Over plain Wi-Fi the switch changes nothing that the hello says.
	private.set("")
	plain := privateStream(t, s, d, false)
	for range 5 {
		plain.next(t)
	}
	r.turnPush(false)
	r.turnPush(true)
	config, rev := r.store.Config()
	config.Reasons = nil
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	if e := plain.next(t); e.name != model.EvApprovals {
		t.Errorf("plain: %q", e.name)
	}
}

// The log holds no address, no key and no secret of a registration, whatever
// became of the request.
func TestPushLog(t *testing.T) {
	private := &fakePrivate{host: tailHost}
	r := newRig(t, with(private), withPush(&fakePush{}))
	d := r.addDevice("iPhone")
	r.turnPush(true)
	good := registration(t, pushAddress)
	refused := registration(t, "https://example.com/marker-of-the-address")

	var answers []string
	ask := func(w *httptest.ResponseRecorder) {
		body, _ := io.ReadAll(w.Body)
		answers = append(answers, string(body))
	}
	ask(r.privately(d, "POST", "/api/push", pushBody(t, good)))
	ask(r.privately(d, "POST", "/api/push", pushBody(t, refused)))
	ask(r.privately(d, "POST", "/api/push", strings.Replace(pushBody(t, good), `"done"`, `"nope"`, 1)))
	ask(r.privately(d, "POST", "/api/push/test", ridBody()))
	ask(r.editor("GET", "/admin/push", ""))
	ask(r.editor("POST", "/admin/push/test", `{"device":"`+d.id+`"}`))
	ask(r.privately(d, "POST", "/api/push/off", ridBody()))

	written := r.log.String()
	if !strings.Contains(written, "phone signed up for notifications") {
		t.Errorf("the log lacks the sign-up:\n%s", written)
	}
	key := r.store.PushKey().Public()
	for _, secret := range []string{"marker-of-the-address", good.P256dh, good.Auth, refused.P256dh, refused.Auth, key} {
		if strings.Contains(written, secret) {
			t.Error("the log holds a part of a registration or the key")
		}
		if strings.Contains(strings.Join(answers, ""), secret) {
			t.Error("an answer holds a part of a registration or the key")
		}
	}
}
