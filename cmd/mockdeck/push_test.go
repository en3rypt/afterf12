package main

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// pushBody signs up with an address of a real push service, which the mock never
// contacts, and keys made by this test.
func pushBody(t *testing.T, endpoint string) string {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	body, err := json.Marshal(model.PushRequest{RID: "r1", Endpoint: endpoint,
		P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:   base64.RawURLEncoding.EncodeToString(auth)})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

type pushMockRig struct {
	t            *testing.T
	m            *mock
	phone, admin *httptest.Server
	ctx          context.Context
}

// newPushMock serves a mock with -push state, over a connection that counts as
// encrypted unless plain says otherwise.
func newPushMock(t *testing.T, state string, plain bool) *pushMockRig {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	// A worker of the test's own, so that the one in web/ is not needed.
	web := t.TempDir()
	if err := os.MkdirAll(filepath.Join(web, "extra"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "extra", "sw.js"), []byte("// worker\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, web)
	if err := withPush(state)(m); err != nil {
		t.Fatal(err)
	}
	if !plain {
		m.privateStart = "on"
	}
	m.reset()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	r := &pushMockRig{t: t, m: m, ctx: ctx,
		phone: httptest.NewServer(m.phoneHandler()), admin: httptest.NewServer(m.adminHandler())}
	t.Cleanup(r.phone.Close)
	t.Cleanup(r.admin.Close)
	t.Cleanup(cancel) // first, so that the streams end
	return r
}

func (r *pushMockRig) ask(method, path, body string) (int, string) {
	r.t.Helper()
	resp := request(r.t, r.ctx, method, r.phone.URL+path, body)
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return resp.StatusCode, strings.TrimSpace(string(data))
}

// want checks the answer of the phone port.
func (r *pushMockRig) want(method, path, body string, status int, answer string) {
	r.t.Helper()
	if code, got := r.ask(method, path, body); code != status || got != answer {
		r.t.Errorf("%s %s: %d %s, want %d %s", method, path, code, got, status, answer)
	}
}

func (r *pushMockRig) listed() []model.PushPhone {
	r.t.Helper()
	var phones []model.PushPhone
	if code := adminRequest(r.t, "GET", r.admin.URL+"/admin/push", "", &phones); code != http.StatusOK {
		r.t.Fatalf("/admin/push: %d", code)
	}
	return phones
}

// hellos opens a stream and returns a function that reads its next hello.
func (r *pushMockRig) hellos() func() model.Hello {
	r.t.Helper()
	resp := request(r.t, r.ctx, "GET", r.phone.URL+"/api/events", "")
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	return func() model.Hello {
		r.t.Helper()
		event := ""
		for lines.Scan() {
			if name, found := strings.CutPrefix(lines.Text(), "event: "); found {
				event = name
			}
			data, found := strings.CutPrefix(lines.Text(), "data: ")
			if found && event == model.EvHello {
				var hello model.Hello
				if err := json.Unmarshal([]byte(data), &hello); err != nil {
					r.t.Fatal(err)
				}
				return hello
			}
		}
		r.t.Fatalf("no hello: %v", lines.Err())
		return model.Hello{}
	}
}

func (r *pushMockRig) turn(on bool) {
	r.t.Helper()
	r.m.mu.Lock()
	config := clone(r.m.config)
	r.m.mu.Unlock()
	config.Config.Settings.Push.On = on
	body, err := json.Marshal(config)
	if err != nil {
		r.t.Fatal(err)
	}
	if code := adminRequest(r.t, "PUT", r.admin.URL+"/admin/config", string(body), nil); code != http.StatusOK {
		r.t.Fatalf("save: %d", code)
	}
}

const (
	goodEndpoint = "https://fcm.googleapis.com/fcm/send/mock"
	okAnswer     = `{"status":"ok"}`
	offAnswer    = `{"error":"conflict","message":"Notifications are off on the computer"}`
	rid          = `{"rid":"r2"}`
)

func TestPushStates(t *testing.T) {
	run := run // not the mock's
	err := run(context.Background(), "127.0.0.1:0", "127.0.0.1:0", webDir, dataDir, "ok", "missing", "off", "full", "off",
		withPush("loud"))
	if err == nil || err.Error() != `-push must be off, on or refused, not "loud"` {
		t.Errorf("run = %v", err)
	}

	t.Run("off", func(t *testing.T) {
		r := newPushMock(t, "off", false)
		if h := r.hellos()(); h.Push != "" || h.Pushed {
			t.Errorf("hello: %q, %v", h.Push, h.Pushed)
		}
		r.want("POST", "/api/push", pushBody(t, goodEndpoint), http.StatusConflict, offAnswer)
		r.want("POST", "/api/push/test", rid, http.StatusConflict, offAnswer)
		r.want("POST", "/api/push/off", rid, http.StatusOK, okAnswer)
		r.want("GET", "/sw.js", "", http.StatusNotFound, `{"error":"notfound","message":"Not found"}`)
		if phones := r.listed(); len(phones) != 0 {
			t.Errorf("listed: %+v", phones)
		}
		var answer model.ErrorResponse
		code := adminRequest(t, "POST", r.admin.URL+"/admin/push/test", `{"device":"`+signedUpPhone+`"}`, &answer)
		if code != http.StatusConflict || answer.Message != "Notifications are off on the computer" {
			t.Errorf("editor's test: %d %+v", code, answer)
		}
	})

	t.Run("plain Wi-Fi", func(t *testing.T) {
		r := newPushMock(t, "on", true)
		if h := r.hellos()(); h.Push != "" || h.Pushed {
			t.Errorf("hello: %q, %v", h.Push, h.Pushed)
		}
		r.want("POST", "/api/push", pushBody(t, goodEndpoint), http.StatusForbidden,
			`{"error":"forbidden","message":"Needs an encrypted connection"}`)
		r.want("GET", "/sw.js", "", http.StatusNotFound, `{"error":"notfound","message":"Not found"}`)
	})

	for _, state := range []string{"on", "refused"} {
		t.Run(state, func(t *testing.T) {
			r := newPushMock(t, state, false)
			// The other phone has signed up, this one not yet.
			if h := r.hellos()(); h.Push == "" || h.Pushed {
				t.Errorf("hello: %q, %v", h.Push, h.Pushed)
			}
			other := r.listed()
			if len(other) != 1 || other[0].Name != "Old Android" || other[0].Device != signedUpPhone {
				t.Fatalf("listed: %+v", other)
			}
			if state == "on" && (other[0].Error != "" || time.Since(time.UnixMilli(other[0].At)) < pushAge) ||
				state == "refused" && (other[0].Error != pushRefusal || other[0].At != 0) {
				t.Errorf("the other phone: %+v", other[0])
			}
			r.want("GET", "/sw.js", "", http.StatusOK, "// worker")
			r.want("POST", "/api/push/test", rid, http.StatusNotFound, `{"error":"notfound","message":"No such phone"}`)
			const invalid = `{"error":"invalid","message":"The request isn't valid"}`
			for _, bad := range []string{
				pushBody(t, "https://example.com/push"),
				pushBody(t, goodEndpoint+strings.Repeat("a", maxPushText)),
				`{"rid":"r1","endpoint":"` + goodEndpoint + `","p256dh":"AAAA","auth":"AAAA","done":false}`,
			} {
				r.want("POST", "/api/push", bad, http.StatusBadRequest, invalid)
			}
			r.want("POST", "/api/push", pushBody(t, goodEndpoint), http.StatusOK, okAnswer)
			if h := r.hellos()(); h.Push == "" || !h.Pushed {
				t.Errorf("hello after signing up: %q, %v", h.Push, h.Pushed)
			}
			mine := r.listed()
			if len(mine) != 2 || mine[1] != (model.PushPhone{Device: pairedPhone, Name: "iPhone"}) {
				t.Fatalf("listed: %+v", mine)
			}
			r.want("POST", "/api/push/test", rid, http.StatusOK, okAnswer)
			wait := `{"error":"conflict","message":"Wait a minute before the next test"}`
			r.want("POST", "/api/push/test", rid, http.StatusConflict, wait)
			var answer model.ErrorResponse
			code := adminRequest(t, "POST", r.admin.URL+"/admin/push/test", `{"device":"`+pairedPhone+`"}`, &answer)
			if code != http.StatusConflict || answer.Message != "Wait a minute before the next test" {
				t.Errorf("editor's test at once: %d %+v", code, answer)
			}
			got := r.listed()[1]
			if state == "on" && (got.At == 0 || got.Error != "") || state == "refused" && got.Error != pushRefusal {
				t.Errorf("after a test: %+v", got)
			}
			r.want("POST", "/api/push/off", rid, http.StatusOK, okAnswer)
			if phones := r.listed(); len(phones) != 1 {
				t.Errorf("after signing off: %+v", phones)
			}
		})
	}
}

// The switch sends the hello again, the two actions for tests don't.
func TestPushHelloAgain(t *testing.T) {
	r := newPushMock(t, "on", false)
	r.want("POST", "/api/push", pushBody(t, goodEndpoint), http.StatusOK, okAnswer)
	next := r.hellos()
	first := next()
	if first.Push == "" || !first.Pushed {
		t.Fatalf("first hello: %q, %v", first.Push, first.Pushed)
	}

	r.turn(false)
	if h := next(); h.Push != "" || h.Pushed {
		t.Errorf("off: %q, %v", h.Push, h.Pushed)
	}
	if phones := r.listed(); len(phones) != 0 {
		t.Errorf("off: %+v", phones)
	}
	r.turn(true)
	on := next()
	if on.Push == "" || on.Push == first.Push || on.Pushed {
		t.Errorf("on again: the same key %v, pushed %v", on.Push == first.Push, on.Pushed)
	}

	// Neither a reset that leaves the switch, nor forgetting, nor a new key sends
	// one: the next hello is that of the switch.
	r.want("POST", "/api/push", pushBody(t, goodEndpoint), http.StatusOK, okAnswer)
	for _, digit := range []string{"8", "9"} {
		r.want("POST", "/mock/"+digit, "", http.StatusNoContent, "")
	}
	if phones := r.listed(); len(phones) != 0 {
		t.Errorf("after trigger 8: %+v", phones)
	}
	now := r.hellos()()
	if now.Push == "" || now.Push == on.Push || now.Pushed {
		t.Errorf("after triggers 8 and 9: the same key %v, pushed %v", now.Push == on.Push, now.Pushed)
	}
	r.turn(false)
	if h := next(); h.Push != "" {
		t.Error("another hello came between")
	}

	// Removing the phone, or switching the connection, forgets its registration.
	r.turn(true)
	r.want("POST", "/api/push", pushBody(t, goodEndpoint), http.StatusOK, okAnswer)
	if code := adminRequest(t, "DELETE", r.admin.URL+"/admin/devices/"+pairedPhone, "", nil); code != http.StatusOK {
		t.Fatalf("delete: %d", code)
	}
	r.m.mu.Lock()
	left := len(r.m.push.phones)
	r.m.switchPrivate(false)
	after := len(r.m.push.phones)
	r.m.mu.Unlock()
	if left != 0 || after != 0 {
		t.Errorf("%d registrations after removing, %d after switching", left, after)
	}
}
