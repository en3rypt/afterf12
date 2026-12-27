package httpd

// The pull requests of sessions: rule 60 of spec 48.8, the operation "pr" and
// the editor's Git state.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/actions"
	"deck/internal/agent"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/repo"
	"deck/internal/sessions"
)

// The watcher of the program is what the servers are given.
var _ Repos = (*repo.Watcher)(nil)

const (
	// A Codex session, whose ID has to be escaped in an address.
	repoSession = "codex/22222222-2222-4222-8222-222222222222"
	pullAddress = "https://github.example/acme/web/pull/123"
	titleMarker = "TITLE-MARKER"
	checkMarker = "CHECK-MARKER"

	msgPlain = "Needs an encrypted connection"
	msgNone  = "No pull request"
)

// fakeRepos stands in for the watcher of the repositories.
type fakeRepos struct {
	mu      sync.Mutex
	details map[string]model.RepoDetail
	urls    map[string]string
	status  model.GitStatus
	detail  []string // the sessions Detail was asked for
	address []string // the sessions URL was asked for
}

func (f *fakeRepos) Detail(id string) (model.RepoDetail, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.detail = append(f.detail, id)
	detail, ok := f.details[id]
	return detail, ok
}

func (f *fakeRepos) URL(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.address = append(f.address, id)
	return f.urls[id]
}

func (f *fakeRepos) Status() model.GitStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *fakeRepos) askedDetails() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.detail)
}

func (f *fakeRepos) askedURLs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.address)
}

func withRepos(f Repos) setup { return func(d *Deps) { d.Repos = f } }

// pullRequests is a stand-in that knows one pull request, of repoSession.
func pullRequests() *fakeRepos {
	return &fakeRepos{
		details: map[string]model.RepoDetail{repoSession: {
			Title: titleMarker + " Rotate the keys",
			Checks: model.List[model.CheckView]{
				{Name: checkMarker + "-lint", State: "failed"},
				{Name: checkMarker + "-build", State: "running"},
				{Name: checkMarker + "-test", State: "passed"},
			},
		}},
		urls: map[string]string{repoSession: pullAddress},
	}
}

func repoPath(id string) string { return "/api/repo?id=" + url.QueryEscape(id) }

// signedProxy is a signed request of a phone as Tailscale passes it on.
func signedProxy(d device, method, target, body string) *http.Request {
	req := proxyRequest(method, target, body)
	req.Header.Set("X-Deck-Auth", signature(d.id, d.key, method, target, body, time.Now()))
	return req
}

// sendsTo is how a phone's request is made for one way of connecting.
type sendsTo func(d device, method, target, body string) *http.Request

// Rule 60: titles and names of checks leave the computer only in answer to a
// phone with read, over an encrypted connection. They are never in the stream.
func TestRule60(t *testing.T) {
	ownCertificate := func(t *testing.T) []setup {
		own := newOwn(t, lanIP)
		own.set(ownTag)
		return []setup{withOwn(own)}
	}
	privateName := func(*testing.T) []setup { return []setup{with(&fakePrivate{host: tailHost})} }
	plain := func(*testing.T) []setup { return nil }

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
					repos := pullRequests()
					r := newRig(t, append(c.options(t), withRepos(repos))...)
					d := r.addPhone("iPhone", may...)
					ask := func(id string) *httptest.ResponseRecorder {
						return serve(r.phone, c.send(d, "GET", repoPath(id), ""))
					}
					read := slices.Contains(may, model.MayRead)
					if read && c.encrypted {
						w := ask(repoSession)
						wantOK(t, w)
						got, want := decode[model.RepoDetail](t, w), repos.details[repoSession]
						if got.Title != want.Title || !slices.Equal(got.Checks, want.Checks) {
							t.Errorf("detail = %+v", got)
						}
						wantError(t, ask("nope"), http.StatusNotFound, "notfound", msgNone)
						wantError(t, ask(""), http.StatusNotFound, "notfound", msgNone)
						if strings.Contains(r.log.String(), "MARKER") {
							t.Error("the log holds a title or a name")
						}
						return
					}
					message := msgForbidden // the right is checked first
					if read {
						message = msgPlain
					}
					// More often than failed signatures may be, which this is not.
					for range 40 {
						wantError(t, ask(repoSession), http.StatusForbidden, "forbidden", message)
					}
					wantError(t, ask("nope"), http.StatusForbidden, "forbidden", message)
					wantOK(t, serve(r.phone, c.send(d, "GET", "/", "")))
					if asked := repos.askedDetails(); len(asked) != 0 {
						t.Errorf("refused, but asked for %q", asked)
					}
				})
			}
		})
	}

	t.Run("no repository", func(t *testing.T) {
		r := newRig(t, privateName(t)...)
		d := r.addPhone("iPhone", model.MayRead)
		wantError(t, serve(r.phone, signedProxy(d, "GET", repoPath(repoSession), "")),
			http.StatusNotFound, "notfound", msgNone)
	})

	t.Run("not signed", func(t *testing.T) {
		repos := pullRequests()
		r := newRig(t, append(privateName(t), withRepos(repos))...)
		wantError(t, serve(r.phone, proxyRequest("GET", repoPath(repoSession), "")), http.StatusUnauthorized, "auth", "")
		d := r.addPhone("iPhone", model.MayRead)
		// The signature covers the session that is asked for.
		req := signedProxy(d, "GET", repoPath("nope"), "")
		req.URL.RawQuery = "id=" + url.QueryEscape(repoSession)
		req.RequestURI = repoPath(repoSession)
		wantError(t, serve(r.phone, req), http.StatusUnauthorized, "auth", "")
		if asked := repos.askedDetails(); len(asked) != 0 {
			t.Errorf("asked for %q", asked)
		}
	})

	t.Run("nowhere else", func(t *testing.T) {
		t.Run("plain", func(t *testing.T) { rule60Elsewhere(t, nil, "", signed) })
		t.Run("private name", func(t *testing.T) {
			rule60Elsewhere(t, privateName(t), tailHost, signedProxy)
		})
	})
}

// ownSession gives the phone's actions a session table of the test's own, with
// one finished session in a terminal.
func (r *rig) ownSession(id string) *sessions.Table {
	r.t.Helper()
	table := sessions.New(nil)
	table.Apply(agent.Event{SessionID: id, Name: "Stop", Pid: 100})
	r.fake.SetOwner(100, platform.App{ID: "com.googlecode.iterm2"}, false)
	r.phone.d.Actions = actions.New(actions.Deps{
		Store: r.store, Platform: r.fake, Macros: r.macros, Broker: r.broker, Sessions: table, RunDir: r.t.TempDir(),
	})
	return table
}

// rule60Elsewhere asks a phone with every right for everything but the detail,
// the stream too, and looks for a title or a name. host is the private name, or
// "" for the plain connection.
func rule60Elsewhere(t *testing.T, options []setup, host string, send sendsTo) {
	repos := pullRequests()
	r := newRig(t, append(options, withRepos(repos))...)
	d := r.addPhone("iPhone", model.Rights()...)
	table := r.ownSession(repoSession)
	pending := r.hook("Read", map[string]any{"file_path": "/etc/hosts"})

	// What the watcher puts into a session: counts, and no title.
	list := table.View()
	for i := range list {
		list[i].Repo = &model.RepoView{Branch: "main", PR: &model.PRView{Number: 123, State: "open", Failed: 1, Running: 1, Passed: 1}}
		list[i].Note = "Checks failed"
	}
	r.hub.Update(func(s *model.State) { s.Sessions = list })
	config, rev := r.store.Config()
	r.hub.SetLayout(actions.BuildLayout(config, rev, func(string) string { return "" }))

	var said []string
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := server(t, r.phone)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", signature(d.id, d.key, http.MethodGet, "/api/events", "", time.Now()))
	if host != "" {
		req.Host = host
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream: status %d", resp.StatusCode)
	}
	// Read until the sessions with their pull request have come. The server says
	// something at least every heartbeat, so this cannot wait for ever.
	limit := time.AfterFunc(time.Minute, cancel)
	defer limit.Stop()
	var stream strings.Builder
	part := make([]byte, 4096)
	for !strings.Contains(stream.String(), `"number":123`) || !strings.HasSuffix(stream.String(), "\n\n") ||
		!strings.Contains(stream.String(), "event: "+model.EvApprovals) {
		n, err := resp.Body.Read(part)
		stream.Write(part[:n])
		if err != nil {
			t.Fatalf("stream: %v, after %q", err, stream.String())
		}
	}
	said = append(said, stream.String())

	answer := func(req *http.Request) *httptest.ResponseRecorder {
		w := serve(r.phone, req)
		said = append(said, w.Body.String())
		return w
	}
	ask := func(method, target, body string) *httptest.ResponseRecorder {
		return answer(send(d, method, target, body))
	}
	for _, path := range []string{"/", "/ping", "/s/phone/app.js", "/s/shared/tokens.css", "/icon/0123456789abcdef.png", "/nope", "/api/nope"} {
		ask("GET", path, "")
	}
	rid := 0
	post := func(path, fields string) *httptest.ResponseRecorder {
		rid++
		return ask("POST", path, `{"rid":"`+strconv.Itoa(rid)+`",`+fields+`}`)
	}
	wantOK(t, post("/api/press", `"keyId":"k_app1","held":false`))
	run := decode[model.ActionResponse](t, post("/api/press", `"keyId":"k_start","held":true`))
	ask("GET", "/api/run?id="+run.RunID, "")
	wantOK(t, post("/api/run/cancel", `"runId":"`+run.RunID+`"`))
	for _, op := range []string{"ack", "jump", "prompt", "pr", "stop", "erase"} {
		post("/api/session", `"sessionId":"`+repoSession+`","op":"`+op+`","held":true,"promptId":"pr_test"`)
	}
	wantOK(t, post("/api/approval", `"id":"`+pending.approval.ID+`","decision":"allow","held":true`))
	id, secret := r.offer()
	body := pairBody(id, "Pixel")
	pair := send(d, "POST", "/api/pair", body)
	pair.Header.Set("X-Deck-Auth", signature(id, secret, "POST", "/api/pair", body, time.Now()))
	wantOK(t, answer(pair))
	// Unpairing ends the stream, so what is left of it is all it ever said.
	wantOK(t, ask("POST", "/api/unpair", `{"rid":"last"}`))
	said = append(said, readAll(t, resp.Body))

	for _, text := range said {
		if strings.Contains(text, titleMarker) || strings.Contains(text, checkMarker) {
			t.Errorf("a title or a name in %q", text)
		}
	}
	if strings.Contains(r.log.String(), "MARKER") {
		t.Error("the log holds a title or a name")
	}
	if asked := repos.askedDetails(); len(asked) != 0 {
		t.Errorf("the detail was asked for: %q", asked)
	}
}

// "pr" opens the watcher's address on this computer, and nothing else.
func TestPullRequestOp(t *testing.T) {
	body := func(rid, session string) string {
		return `{"rid":"` + rid + `","sessionId":"` + session + `","op":"pr","held":false}`
	}
	opened := func(r *rig) []string {
		var addresses []string
		for _, c := range r.fake.CallsTo("OpenURL") {
			addresses = append(addresses, c.Args[0].(string))
		}
		return addresses
	}
	noAddressLogged := func(t *testing.T, r *rig) {
		t.Helper()
		if strings.Contains(r.log.String(), "github.example") {
			t.Errorf("the log holds the address: %s", r.log)
		}
	}
	start := func(t *testing.T, repos Repos, may ...string) (*rig, device) {
		t.Helper()
		r := newRig(t, withRepos(repos))
		r.ownSession(repoSession)
		return r, r.addPhone("iPhone", may...)
	}

	t.Run("opened", func(t *testing.T) {
		repos := pullRequests()
		r, d := start(t, repos, model.MayKeys)
		w := r.post(d, "/api/session", body("1", repoSession))
		wantOK(t, w)
		if got := decode[model.ActionResponse](t, w); got != done {
			t.Errorf("answer = %+v", got)
		}
		if got := opened(r); !slices.Equal(got, []string{pullAddress}) {
			t.Errorf("opened %q", got)
		}
		if calls := r.fake.Calls(); len(calls) != 1 {
			t.Errorf("calls = %v", calls)
		}
		if got := repos.askedURLs(); !slices.Equal(got, []string{repoSession}) {
			t.Errorf("asked for %q", got)
		}
		// The phone cannot name the address.
		wantError(t, r.post(d, "/api/session", strings.TrimSuffix(body("2", repoSession), "}")+`,"url":"https://a"}`),
			http.StatusBadRequest, "invalid", "")
		if got := opened(r); len(got) != 1 {
			t.Errorf("opened %q", got)
		}
		noAddressLogged(t, r)
	})

	t.Run("without keys", func(t *testing.T) {
		repos := pullRequests()
		r, d := start(t, repos, model.MayMacros, model.MayApprove, model.MaySessions, model.MayRead)
		wantForbidden(t, r.post(d, "/api/session", body("1", repoSession)))
		r.notRun()
		if got := repos.askedURLs(); len(got) != 0 {
			t.Errorf("asked for %q", got)
		}
	})

	t.Run("unknown session", func(t *testing.T) {
		repos := pullRequests()
		r, d := start(t, repos, model.MayKeys)
		wantError(t, r.post(d, "/api/session", body("1", "nope")),
			http.StatusNotFound, "notfound", "This session no longer exists")
		r.notRun()
		if got := repos.askedURLs(); len(got) != 0 {
			t.Errorf("asked for %q", got)
		}
	})

	t.Run("no pull request", func(t *testing.T) {
		for name, repos := range map[string]Repos{"none": &fakeRepos{}, "no repository": nil} {
			r, d := start(t, repos, model.MayKeys)
			t.Log(name)
			wantError(t, r.post(d, "/api/session", body("1", repoSession)), http.StatusNotFound, "notfound", msgNone)
			r.notRun()
		}
	})

	t.Run("not an https address", func(t *testing.T) {
		for _, address := range []string{
			"http://github.example/pull/1", "file:///etc/hosts", "vscode://github.example/x", "HTTPS://github.example/1",
			"https://someone@github.example/pull/1", "https://someone:secret@github.example/1", "https:///pull/1",
			"github.example/pull/1", "https://github.example/%zz", " https://github.example/pull/1",
		} {
			r, d := start(t, &fakeRepos{urls: map[string]string{repoSession: address}}, model.MayKeys)
			wantError(t, r.post(d, "/api/session", body("1", repoSession)), http.StatusNotFound, "notfound", msgNone)
			if calls := r.fake.Calls(); len(calls) != 0 {
				t.Errorf("%q: calls = %v", address, calls)
			}
			noAddressLogged(t, r)
		}
	})

	t.Run("not opened", func(t *testing.T) {
		r, d := start(t, pullRequests(), model.MayKeys)
		r.fake.Fail("OpenURL", &url.Error{Op: "open", URL: pullAddress, Err: platform.ErrUnsupported})
		w := r.post(d, "/api/session", body("1", repoSession))
		wantError(t, w, http.StatusInternalServerError, "failed", "Not available here")
		if strings.Contains(w.Body.String(), "github.example") {
			t.Errorf("answer = %s", w.Body)
		}
		if !strings.Contains(r.log.String(), "action failed") {
			t.Errorf("the failure is not logged: %s", r.log)
		}
		noAddressLogged(t, r)
	})
}

// GET /admin/git says what the watcher says, and without one that there is
// nothing to ask.
func TestGitStatusRoute(t *testing.T) {
	repos := &fakeRepos{}
	r := newRig(t, withRepos(repos))
	for _, status := range []model.GitStatus{
		{Git: false, GitHub: "off"},
		{Git: true, GitHub: "off"},
		{Git: true, GitHub: "waiting"},
		{Git: true, GitHub: "ok", At: 1790000000000},
		{Git: true, GitHub: "missing"},
		{Git: true, GitHub: "signedout", At: 1790000000000},
		{Git: true, GitHub: "failed", At: 1790000000000},
	} {
		repos.mu.Lock()
		repos.status = status
		repos.mu.Unlock()
		w := r.editor("GET", "/admin/git", "")
		wantOK(t, w)
		if got := decode[model.GitStatus](t, w); got != status {
			t.Errorf("status = %+v, want %+v", got, status)
		}
	}
	if len(repos.askedDetails())+len(repos.askedURLs()) != 0 {
		t.Error("the editor asked about a session")
	}

	none := newRig(t)
	w := none.editor("GET", "/admin/git", "")
	wantOK(t, w)
	if got := decode[model.GitStatus](t, w); got != (model.GitStatus{GitHub: "off"}) {
		t.Errorf("without a watcher: %+v", got)
	}
	wantError(t, none.editor("POST", "/admin/git", "{}"), http.StatusNotFound, "notfound", "")
}
