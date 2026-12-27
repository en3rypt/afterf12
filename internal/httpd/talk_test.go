package httpd

// The conversation of a session: rule 76 of spec 55.9.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/agent"
	"deck/internal/model"
	"deck/internal/talk"
)

const talkMarker = "TALK-MARKER"

// fakeTalk stands in for the log of the conversations.
type fakeTalk struct {
	mu    sync.Mutex
	view  model.TalkView
	asked []string // "session after"
}

func (f *fakeTalk) View(session string, after int64) model.TalkView {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, session+" "+strconv.FormatInt(after, 10))
	return f.view
}

func (f *fakeTalk) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

func withTalk(f Talk) setup { return func(d *Deps) { d.Talk = f } }

func talkPath(id, after string) string {
	return "/api/talk?id=" + url.QueryEscape(id) + "&after=" + after
}

// Rule 76: /api/talk needs read and an encrypted connection.
func TestRule76(t *testing.T) {
	ownCertificate := func(t *testing.T) []setup {
		own := newOwn(t, lanIP)
		own.set(ownTag)
		return []setup{withOwn(own)}
	}
	privateName := func(*testing.T) []setup { return []setup{with(&fakePrivate{host: tailHost})} }
	plain := func(*testing.T) []setup { return nil }
	view := model.TalkView{Kept: true, Since: 5, Entries: model.List[model.TalkEntry]{
		{N: 9, Kind: "prompt", Text: talkMarker, At: 7},
	}}

	for _, c := range []struct {
		name      string
		options   func(*testing.T) []setup
		send      sendsTo
		encrypted bool
	}{
		{"own certificate", ownCertificate, signedTLS, true},
		{"private name", privateName, signedProxy, true},
		{"plain", plain, signed, false},
		// What a phone says about itself does not make its connection encrypted.
		{"plain with a header", plain, func(d device, method, target, body string) *http.Request {
			req := signed(d, method, target, body)
			req.Header.Set("X-Forwarded-Proto", "https")
			return req
		}, false},
		// While private, this computer itself is answered without TLS.
		{"this computer while private", privateName, func(d device, method, target, body string) *http.Request {
			req := request(method, target, body, "127.0.0.1:50002", "127.0.0.1:47800")
			req.Header.Set("X-Deck-Auth", signature(d.id, d.key, method, target, body, time.Now()))
			return req
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			for name, may := range rightSets() {
				t.Run(name, func(t *testing.T) {
					kept := &fakeTalk{view: view}
					r := newRig(t, append(c.options(t), withTalk(kept))...)
					d := r.addPhone("iPhone", may...)
					ask := func(target string) *httptest.ResponseRecorder {
						return serve(r.phone, c.send(d, "GET", target, ""))
					}
					read := slices.Contains(may, model.MayRead)
					if read && c.encrypted {
						w := ask(talkPath(repoSession, "8"))
						wantOK(t, w)
						if got := decode[model.TalkView](t, w); !reflect.DeepEqual(got, view) {
							t.Errorf("view = %+v", got)
						}
						if got := w.Header().Get("Cache-Control"); got != "no-store" {
							t.Errorf("Cache-Control = %q", got)
						}
						for _, target := range []string{"/api/talk?id=s", talkPath("s", "x"), "/api/talk"} {
							wantOK(t, ask(target))
						}
						if got, want := kept.calls(), []string{repoSession + " 8", "s 0", "s 0", " 0"}; !slices.Equal(got, want) {
							t.Errorf("asked %q, want %q", got, want)
						}
						if strings.Contains(r.log.String(), talkMarker) {
							t.Error("the log holds a text")
						}
						return
					}
					message := msgForbidden // the right is checked first
					if read {
						message = msgPlain
					}
					// More often than failed signatures may be, which this is not.
					for range 40 {
						wantError(t, ask(talkPath("s", "0")), http.StatusForbidden, "forbidden", message)
					}
					wantOK(t, serve(r.phone, c.send(d, "GET", "/", "")))
					if asked := kept.calls(); len(asked) != 0 {
						t.Errorf("refused, but asked for %q", asked)
					}
				})
			}
		})
	}

	t.Run("not signed", func(t *testing.T) {
		kept := &fakeTalk{view: view}
		r := newRig(t, append(privateName(t), withTalk(kept))...)
		wantError(t, serve(r.phone, proxyRequest("GET", talkPath("s", "0"), "")), http.StatusUnauthorized, "auth", "")
		d := r.addPhone("iPhone", model.MayRead)
		// The signature covers the session that is asked for.
		req := signedProxy(d, "GET", talkPath("nope", "0"), "")
		req.URL.RawQuery = "id=s&after=0"
		req.RequestURI = talkPath("s", "0")
		wantError(t, serve(r.phone, req), http.StatusUnauthorized, "auth", "")
		if asked := kept.calls(); len(asked) != 0 {
			t.Errorf("asked for %q", asked)
		}
	})

	// With the program's log: an unknown session is an empty list, and so is
	// everything while nothing is kept.
	t.Run("the log", func(t *testing.T) {
		keep := true
		log := talk.New(func() bool { return keep })
		r := newRig(t, append(privateName(t), withTalk(log))...)
		d := r.addPhone("iPhone", model.MayRead)
		ask := func(target string) (model.TalkView, string) {
			t.Helper()
			w := serve(r.phone, signedProxy(d, "GET", target, ""))
			wantOK(t, w)
			body := w.Body.String()
			return decode[model.TalkView](t, w), body
		}
		log.Event(agent.Event{SessionID: repoSession, Name: "UserPromptSubmit",
			Said: []agent.Said{{Kind: "prompt", Text: talkMarker}, {Kind: "answer", Text: "two"}}})

		got, _ := ask(talkPath(repoSession, "0"))
		if !got.Kept || got.Since == 0 || len(got.Entries) != 2 || got.Entries[0].Text != talkMarker {
			t.Fatalf("view = %+v", got)
		}
		rest, _ := ask(talkPath(repoSession, strconv.FormatInt(got.Entries[0].N, 10)))
		if len(rest.Entries) != 1 || rest.Entries[0].Text != "two" {
			t.Errorf("after the first: %+v", rest)
		}
		empty := func(session, kept string) {
			t.Helper()
			if _, body := ask(talkPath(session, "0")); !strings.Contains(body, `"entries":[]`) || !strings.Contains(body, kept) {
				t.Errorf("%s: %s", session, body)
			}
		}
		empty("nope", `"kept":true`)
		keep = false
		empty(repoSession, `"kept":false`)
	})

	t.Run("no log", func(t *testing.T) {
		r := newRig(t, privateName(t)...)
		d := r.addPhone("iPhone", model.MayRead)
		w := serve(r.phone, signedProxy(d, "GET", talkPath("s", "0"), ""))
		wantOK(t, w)
		if got := decode[model.TalkView](t, w); got.Kept || len(got.Entries) != 0 {
			t.Errorf("view = %+v", got)
		}
	})
}
