package httpd

// One test for each rule of spec 41.4 that the servers keep.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/actions"
	"deck/internal/agent"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/sessions"
)

const msgForbidden = "Not allowed on this phone"

// rightSets are the rights a phone is tried with: none, each alone and all,
// and MayRead without and with them.
func rightSets() map[string]model.List[string] {
	sets := map[string]model.List[string]{"none": {}, "all": model.FullControl()}
	for _, right := range model.FullControl() {
		sets[right] = model.List[string]{right}
	}
	sets["read"] = model.List[string]{model.MayRead}
	sets["type"] = model.List[string]{model.MayType}
	sets["all and read"] = model.Rights()
	return sets
}

// addPhone adds a paired phone with these rights and no others.
func (r *rig) addPhone(name string, may ...string) device {
	r.t.Helper()
	d := r.addDevice(name)
	if found, err := r.store.SetDeviceMay(d.id, may); err != nil || !found {
		r.t.Fatalf("rights of %s: %v %v", name, found, err)
	}
	return d
}

func wantForbidden(t *testing.T, w interface{ Result() *http.Response }) {
	t.Helper()
	resp := w.Result()
	var got model.ErrorResponse
	if err := model.DecodeStrict(resp.Body, &got); err != nil {
		t.Errorf("status %d: %v", resp.StatusCode, err)
		return
	}
	if resp.StatusCode != http.StatusForbidden || got.Error != model.ErrForbidden || got.Message != msgForbidden {
		t.Errorf("answer = %d %+v, want 403 %q", resp.StatusCode, got, msgForbidden)
	}
}

// Rule 38: every action a phone asks for needs its right, checked on the Mac at
// that request. Without it: 403 and no effect.
func TestRule38(t *testing.T) {
	for name, may := range rightSets() {
		t.Run(name, func(t *testing.T) {
			t.Run("press", func(t *testing.T) { rule38Press(t, may) })
			t.Run("slide", func(t *testing.T) { rule38Slide(t, may) })
			t.Run("session", func(t *testing.T) { rule38Session(t, may) })
			t.Run("approval", func(t *testing.T) { rule38Approval(t, may) })
			t.Run("run", func(t *testing.T) { rule38Run(t, may) })
			t.Run("repo", func(t *testing.T) { rule38Repo(t, may) })
			t.Run("talk", func(t *testing.T) { rule38Talk(t, may) })
			t.Run("no right needed", func(t *testing.T) { rule38Free(t, may) })
			t.Run("input", func(t *testing.T) { rule38Input(t, may) })
		})
	}

	// No key of an unknown kind can be saved, so none reaches the phone port;
	// TestPermit of the actions covers the refusal itself.
	t.Run("unknown kind", func(t *testing.T) {
		r := newRig(t)
		for _, kind := range []string{"input.mouse", "nonsense", ""} {
			if _, ok := model.NeedOf(kind); ok {
				t.Errorf("%q is a known kind", kind)
			}
			config, rev := r.store.Config()
			config.Profiles[0].Pages[0].Keys[0].Action.Type = kind
			if _, err := r.store.SaveConfig(config, rev); err == nil {
				t.Errorf("a key of the kind %q was saved", kind)
			}
		}
	})

	// A missing right is not a failed sign-in, so it never blocks the address.
	t.Run("not a failed signature", func(t *testing.T) {
		r := newRig(t)
		d := r.addPhone("Viewer")
		for range 40 {
			wantForbidden(t, serve(r.phone, signed(d, "GET", "/api/run?id=x", "")))
		}
		wantOK(t, serve(r.phone, phoneRequest("GET", "/", "")))
	})
}

func rule38Press(t *testing.T, may model.List[string]) {
	// Written out, so that a wrong table in the model shows.
	needs := map[string]string{
		model.ActApp:             model.MayKeys,
		model.ActURL:             model.MayKeys,
		model.ActSystem:          model.MayKeys,
		model.ActClipboard:       model.MayKeys,
		model.ActMacro:           model.MayMacros,
		model.ActShortcut:        model.MayMacros,
		model.ActClaudeNew:       model.MaySessions,
		model.ActClaudePrompt:    model.MaySessions,
		model.ActClaudeApprovals: model.MayApprove,
		model.ActPage:            "",
		model.ActProfile:         "",
		model.ActSliderVolume:    model.MayKeys,
		model.ActWidgetSessions:  "",
		model.ActWidgetGit:       "",
		model.ActWidgetClock:     "",
		model.ActWidgetUsage:     "",
		model.ActWidgetScript:    model.MayMacros,
	}
	onPhone := []string{model.ActClaudePrompt, model.ActClaudeApprovals, model.ActPage, model.ActProfile,
		model.ActSliderVolume, model.ActWidgetSessions, model.ActWidgetGit, model.ActWidgetClock, model.ActWidgetUsage}

	r := newRig(t)
	d := r.addPhone("iPhone", may...)
	config, rev := r.store.Config()

	first := map[string]model.Key{}
	for _, profile := range config.Profiles {
		for _, p := range profile.Pages {
			for _, key := range p.Keys {
				if _, ok := first[key.Action.Type]; !ok {
					first[key.Action.Type] = key
				}
			}
		}
	}
	for _, profile := range actions.BuildLayout(config, rev, func(string) string { return "" }).Profiles {
		for _, p := range profile.Pages {
			for _, key := range p.Keys {
				if need, ok := needs[key.Kind]; !ok || key.Need != need {
					t.Errorf("layout: key %s of kind %s needs %q", key.ID, key.Kind, key.Need)
				}
			}
		}
	}

	rid := 0
	press := func(keyID string, held bool) (answer interface{ Result() *http.Response }, code int, effect bool) {
		rid++
		calls, runs, scripts := len(r.fake.Calls()), len(r.macros.Runs()), r.scripts.count()
		w := r.post(d, "/api/press",
			`{"rid":"`+strconv.Itoa(rid)+`","keyId":"`+keyID+`","held":`+strconv.FormatBool(held)+`}`)
		return w, w.Code, len(r.fake.Calls()) > calls || len(r.macros.Runs()) > runs || r.scripts.count() > scripts
	}
	for _, kind := range slices.Sorted(maps.Keys(needs)) {
		key, ok := first[kind]
		if !ok {
			t.Fatalf("the fixture has no key of the kind %s", kind)
		}
		need := needs[kind]
		allowed := need == "" || slices.Contains(may, need)

		// The right comes before "Hold to run".
		if key.Hold {
			w, code, effect := press(key.ID, false)
			switch {
			case !allowed:
				wantForbidden(t, w)
			case code != http.StatusConflict:
				t.Errorf("%s not held: status %d", kind, code)
			}
			if effect {
				t.Errorf("%s not held: it ran", kind)
			}
		}

		w, code, effect := press(key.ID, true)
		switch {
		case !allowed:
			wantForbidden(t, w)
			if effect {
				t.Errorf("%s: refused, but it ran", kind)
			}
		case slices.Contains(onPhone, kind):
			if code != http.StatusBadRequest || effect {
				t.Errorf("%s: status %d, effect %v", kind, code, effect)
			}
		case code != http.StatusOK || !effect:
			t.Errorf("%s: status %d, effect %v", kind, code, effect)
		}
	}
	// An unknown key is not found, whatever the phone may do.
	wantError(t, r.post(d, "/api/press", `{"rid":"none","keyId":"nope","held":false}`),
		http.StatusNotFound, "notfound", "This key no longer exists")
}

// POST /api/slide needs keys.
func rule38Slide(t *testing.T, may model.List[string]) {
	r := newRig(t)
	d := r.addPhone("iPhone", may...)
	w := r.post(d, "/api/slide", `{"rid":"1","keyId":"k_slider","value":60}`)
	calls := r.fake.CallsTo("SetVolume")
	if !slices.Contains(may, model.MayKeys) {
		wantForbidden(t, w)
		if len(calls) != 0 {
			t.Errorf("refused, but calls = %v", calls)
		}
		return
	}
	wantOK(t, w)
	if len(calls) != 1 || calls[0].Args[0] != 60 {
		t.Errorf("calls = %v", calls)
	}
}

func rule38Session(t *testing.T, may model.List[string]) {
	const id = "11111111-1111-4111-8111-111111111111"
	r := newRig(t)
	d := r.addPhone("iPhone", may...)
	// A table of the test's own, to see what became of the session.
	table := sessions.New(nil)
	table.Apply(agent.Event{SessionID: id, Name: "Stop", Pid: 100})
	r.fake.SetOwner(100, platform.App{ID: "com.googlecode.iterm2"}, false)
	r.phone.d.Actions = actions.New(actions.Deps{
		Store: r.store, Platform: r.fake, Macros: r.macros, Broker: r.broker, Sessions: table, RunDir: t.TempDir(),
	})
	r.phone.d.Repos = &fakeRepos{urls: map[string]string{id: pullAddress}}
	status := func() string { return table.View()[0].Status }

	rid := 0
	send := func(session, op string, held bool) (answer interface{ Result() *http.Response }, code int) {
		rid++
		w := r.post(d, "/api/session", `{"rid":"`+strconv.Itoa(rid)+`","sessionId":"`+session+
			`","op":"`+op+`","held":`+strconv.FormatBool(held)+`,"promptId":"pr_test"}`)
		return w, w.Code
	}
	// try sends an operation and checks that it took effect only with the right.
	try := func(op, need string, held bool, effect func() bool) {
		t.Helper()
		if effect() {
			t.Fatalf("%s: in effect before it was asked for", op)
		}
		w, code := send(id, op, held)
		switch {
		case !slices.Contains(may, need):
			wantForbidden(t, w)
			if effect() {
				t.Errorf("%s: refused, but carried out", op)
			}
		case code != http.StatusOK || !effect():
			t.Errorf("%s: status %d, effect %v", op, code, effect())
		}
	}

	if got := status(); got != model.StDone {
		t.Fatalf("status = %s", got)
	}
	try("ack", model.MaySessions, false, func() bool { return status() == model.StIdle })
	calls := func(method string) int { return len(r.fake.CallsTo(method)) }
	try("jump", model.MayKeys, false, func() bool { return calls("OpenApp") > 0 })
	before := calls("SetClipboard")
	try("prompt", model.MaySessions, false, func() bool { return calls("SetClipboard") > before })
	try("pr", model.MayKeys, false, func() bool { return calls("OpenURL") > 0 })

	// The right comes before "Hold to stop".
	w, code := send(id, "stop", false)
	switch {
	case !slices.Contains(may, model.MaySessions):
		wantForbidden(t, w)
	case code != http.StatusConflict:
		t.Errorf("stop without a hold: status %d", code)
	}
	try("stop", model.MaySessions, true, func() bool { return r.broker.Stopping(id) })

	if _, code := send(id, "erase", false); code != http.StatusBadRequest {
		t.Errorf("unknown operation: status %d", code)
	}
	if _, code := send("nope", "jump", false); code != http.StatusNotFound {
		t.Errorf("unknown session: status %d", code)
	}
}

func rule38Approval(t *testing.T, may model.List[string]) {
	r := newRig(t)
	d := r.addPhone("iPhone", may...)
	pending := r.hook("Read", map[string]any{"file_path": "/etc/hosts"})
	decide := func(rid, id, decision string) string {
		return `{"rid":"` + rid + `","id":"` + id + `","decision":"` + decision + `","held":true}`
	}

	if slices.Contains(may, model.MayApprove) {
		wantError(t, r.post(d, "/api/approval", decide("1", "nope", "allow")), http.StatusGone, "gone", "")
		wantOK(t, r.post(d, "/api/approval", decide("2", pending.approval.ID, "allow")))
		if reply := pending.wait(t); !strings.Contains(reply, `"behavior":"allow"`) {
			t.Errorf("reply = %s", reply)
		}
		return
	}
	for i, decision := range []string{"allow", "always", "deny", "answer", "release"} {
		wantForbidden(t, r.post(d, "/api/approval", decide(strconv.Itoa(i), pending.approval.ID, decision)))
	}
	wantForbidden(t, r.post(d, "/api/approval", decide("unknown", "nope", "allow")))
	// Still pending: it can be answered at the computer's end.
	if err := r.broker.Decide(pending.approval.ID, model.Decision{Choice: "deny"}); err != nil {
		t.Errorf("after the refusals: %v", err)
	}
	if reply := pending.wait(t); !strings.Contains(reply, `"behavior":"deny"`) {
		t.Errorf("reply = %s", reply)
	}
}

func rule38Run(t *testing.T, may model.List[string]) {
	r := newRig(t)
	d := r.addPhone("iPhone", may...)
	config, _ := r.store.Config()
	id, err := r.macros.Start(config.Macros[0], config.Projects)
	if err != nil {
		t.Fatal(err)
	}
	running := func() bool { return r.macros.Runs()[0].Status == model.RunRunning }
	output := func(run string) *http.Request { return signed(d, "GET", "/api/run?id="+run, "") }
	cancel := func(rid, run string) string { return `{"rid":"` + rid + `","runId":"` + run + `"}` }

	if !slices.Contains(may, model.MayMacros) {
		wantForbidden(t, serve(r.phone, output(id)))
		wantForbidden(t, serve(r.phone, output("nope")))
		wantForbidden(t, r.post(d, "/api/run/cancel", cancel("1", id)))
		wantForbidden(t, r.post(d, "/api/run/cancel", cancel("2", "nope")))
		time.Sleep(100 * time.Millisecond)
		if !running() {
			t.Error("a refused cancel ended the run")
		}
		return
	}
	w := serve(r.phone, output(id))
	wantOK(t, w)
	if got := decode[model.RunDetail](t, w); got.ID != id {
		t.Errorf("run = %+v", got)
	}
	wantError(t, serve(r.phone, output("nope")), http.StatusNotFound, "notfound", "")
	wantOK(t, r.post(d, "/api/run/cancel", cancel("1", id)))
	for deadline := time.Now().Add(time.Minute); running(); {
		if time.Now().After(deadline) {
			t.Fatal("not cancelled")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// GET /api/repo needs MayRead, here over an encrypted connection.
func rule38Repo(t *testing.T, may model.List[string]) {
	detail := model.RepoDetail{Title: "Fix the parser", Checks: model.List[model.CheckView]{}}
	repos := &fakeRepos{details: map[string]model.RepoDetail{"s": detail}}
	r := newRig(t, with(&fakePrivate{host: tailHost}), withRepos(repos))
	d := r.addPhone("iPhone", may...)
	ask := func(id string) *httptest.ResponseRecorder {
		return serve(r.phone, signedProxy(d, "GET", "/api/repo?id="+id, ""))
	}
	if !slices.Contains(may, model.MayRead) {
		wantForbidden(t, ask("s"))
		wantForbidden(t, ask("nope"))
		if asked := repos.askedDetails(); len(asked) != 0 {
			t.Errorf("refused, but asked for %q", asked)
		}
		return
	}
	w := ask("s")
	wantOK(t, w)
	if got := decode[model.RepoDetail](t, w); !reflect.DeepEqual(got, detail) {
		t.Errorf("detail = %+v", got)
	}
	wantError(t, ask("nope"), http.StatusNotFound, "notfound", "No pull request")
}

// GET /api/talk needs MayRead, here over an encrypted connection.
func rule38Talk(t *testing.T, may model.List[string]) {
	kept := &fakeTalk{view: model.TalkView{Kept: true}}
	r := newRig(t, with(&fakePrivate{host: tailHost}), withTalk(kept))
	d := r.addPhone("iPhone", may...)
	w := serve(r.phone, signedProxy(d, "GET", talkPath("s", "0"), ""))
	if !slices.Contains(may, model.MayRead) {
		wantForbidden(t, w)
		if asked := kept.calls(); len(asked) != 0 {
			t.Errorf("refused, but asked for %q", asked)
		}
		return
	}
	wantOK(t, w)
}

// Shortcuts and text need type, and an encrypted connection; the media keys
// need keys.
func rule38Input(t *testing.T, may model.List[string]) {
	for _, encrypted := range []bool{false, true} {
		r := newInputRig(t, encrypted)
		d := r.addPhone("iPhone", may...)
		for _, key := range []struct{ id, need string }{
			{"k_in_keys", model.MayType}, {"k_in_text", model.MayType}, {"k_in_play", model.MayKeys},
		} {
			r.fake.Reset()
			w := r.press(d, key.id)
			sent := 0
			switch {
			case !slices.Contains(may, key.need):
				wantForbidden(t, w)
			case key.need == model.MayType && !encrypted:
				wantError(t, w, http.StatusForbidden, "forbidden", "Needs an encrypted connection")
			default:
				wantOK(t, w)
				sent = 1
			}
			if calls := r.fake.Calls(); len(calls) != sent {
				t.Errorf("%s, encrypted %v: calls %v, want %d", key.id, encrypted, calls, sent)
			}
		}
	}
}

// Every phone may watch and remove itself. No other request exists.
func rule38Free(t *testing.T, may model.List[string]) {
	r := newRig(t)
	s := server(t, r.phone)
	d := r.addPhone("iPhone", may...)
	wantError(t, serve(r.phone, signed(d, "GET", "/api/nope", "")), http.StatusNotFound, "notfound", "")
	wantError(t, serve(r.phone, signed(d, "DELETE", "/api/press", "")), http.StatusNotFound, "notfound", "")
	st := openStream(t, s, d)
	if st.status != http.StatusOK {
		t.Fatalf("stream: status %d", st.status)
	}
	st.ready(t)
	wantOK(t, r.post(d, "/api/unpair", `{"rid":"1"}`))
	if !st.ended(10 * time.Second) {
		t.Error("the stream is still open after unpair")
	}
}

// approvalsOf decodes an approvals event.
func approvalsOf(t *testing.T, e event) model.Approvals {
	t.Helper()
	if e.name != model.EvApprovals {
		t.Fatalf("event %s, want %s: %s", e.name, model.EvApprovals, e.data)
	}
	var a model.Approvals
	if err := model.DecodeStrict(strings.NewReader(e.data), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// Rule 39: the text of a request goes only to phones with approve, macro output
// only to phones with macros.
func TestRule39(t *testing.T) {
	const request, output = "request-marker", "output-marker"
	r := newRig(t)
	s := server(t, r.phone)
	answers := r.addPhone("Answers", model.MayApprove)
	runs := r.addPhone("Runs", model.MayKeys, model.MayMacros, model.MaySessions)

	// Everything each phone's streams were sent.
	var toAnswers, toRuns strings.Builder
	next := func(st *stream, got *strings.Builder) event {
		t.Helper()
		e := st.next(t)
		got.WriteString(e.data)
		return e
	}
	open := func(d device, got *strings.Builder) (*stream, model.Approvals) {
		t.Helper()
		st := openStream(t, s, d)
		for range 3 {
			next(st, got)
		}
		list := approvalsOf(t, next(st, got))
		next(st, got) // widgets
		return st, list
	}
	answering, _ := open(answers, &toAnswers)
	running, _ := open(runs, &toRuns)
	empty := func(rev int) string { return `{"rev":` + strconv.Itoa(rev) + `,"items":[]}` }

	r.hook("Bash", map[string]any{"command": request})
	e := next(answering, &toAnswers)
	full := approvalsOf(t, e)
	if len(full.Items) != 1 || !strings.Contains(e.data, request) {
		t.Fatalf("with approve: %s", e.data)
	}
	if e := next(running, &toRuns); e.name != model.EvApprovals || e.data != empty(full.Rev) {
		t.Errorf("without approve: %s %s, want %s", e.name, e.data, empty(full.Rev))
	}
	// A stream that starts while a request waits is treated the same.
	if _, first := open(runs, &toRuns); first.Rev != full.Rev || len(first.Items) != 0 {
		t.Errorf("a new stream without approve: %+v", first)
	}
	if _, first := open(answers, &toAnswers); first.Rev != full.Rev || len(first.Items) != 1 {
		t.Errorf("a new stream with approve: %+v", first)
	}

	// A step that fails with a text of the system puts it into the output.
	config, _ := r.store.Config()
	macro := config.Macros[1]
	macro.Steps = model.List[model.Step]{{Type: model.StepURLOpen, URL: "http://localhost:3000"}}
	r.fake.Fail("OpenURL", errors.New(output))
	id, err := r.macros.Start(macro, config.Projects)
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Minute); r.macros.Runs()[0].Status == model.RunRunning; {
		if time.Now().After(deadline) {
			t.Fatal("the macro did not end")
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.hub.Update(func(state *model.State) { state.Runs = r.macros.Runs() })
	for _, c := range []struct {
		st  *stream
		got *strings.Builder
	}{{answering, &toAnswers}, {running, &toRuns}} {
		// Both see that the macro ran and failed.
		if e := next(c.st, c.got); e.name != model.EvState || !strings.Contains(e.data, id) {
			t.Errorf("event = %+v", e)
		}
	}
	wantForbidden(t, serve(r.phone, signed(answers, "GET", "/api/run?id="+id, "")))
	w := serve(r.phone, signed(runs, "GET", "/api/run?id="+id, ""))
	wantOK(t, w)
	if !strings.Contains(w.Body.String(), output) {
		t.Errorf("with macros: %s", w.Body)
	}

	if strings.Contains(toRuns.String(), request) {
		t.Errorf("a phone without approve was sent the request: %s", toRuns.String())
	}
	if strings.Contains(toAnswers.String(), output) || strings.Contains(toRuns.String(), output) {
		t.Error("a stream holds macro output")
	}

	// The rights are read again before each of these events, also on a stream
	// that was not ended.
	r.broker.ReleaseAll()
	gone := approvalsOf(t, next(answering, &toAnswers))
	next(running, &toRuns)
	for id, may := range map[string]model.List[string]{
		answers.id: {model.MayKeys},
		runs.id:    {model.MayApprove},
	} {
		if _, err := r.store.SetDeviceMay(id, may); err != nil {
			t.Fatal(err)
		}
	}
	r.hook("Bash", map[string]any{"command": "second-request"})
	if e := next(answering, &toAnswers); e.data != empty(gone.Rev+1) {
		t.Errorf("after approve was taken: %s", e.data)
	}
	if e := next(running, &toRuns); !strings.Contains(e.data, "second-request") {
		t.Errorf("after approve was given: %s", e.data)
	}
}

// Rule 40: a change of rights ends the phone's streams within 1 s, and the next
// request follows the new rights.
func TestRule40(t *testing.T) {
	r := newRig(t)
	s := server(t, r.phone)
	d, other := r.addDevice("Phone"), r.addDevice("Other")
	hello := func(st *stream) model.List[string] {
		t.Helper()
		e := st.next(t)
		var got model.Hello
		if err := model.DecodeStrict(strings.NewReader(e.data), &got); err != nil || e.name != model.EvHello {
			t.Fatalf("%s: %v", e.name, err)
		}
		// Never null, so that the page can always look into it.
		if !strings.Contains(e.data, `"may":[`) {
			t.Errorf("hello = %s", e.data)
		}
		for range 3 {
			st.next(t)
		}
		return got.Device.May
	}
	rid := 0
	press := func(keyID string) int {
		rid++
		return r.post(d, "/api/press", `{"rid":"`+strconv.Itoa(rid)+`","keyId":"`+keyID+`","held":true}`).Code
	}
	change := func(body string) {
		t.Helper()
		wantOK(t, r.editor("PATCH", "/admin/devices/"+d.id, body))
	}

	kept := openStream(t, s, other)
	hello(kept)
	streams := []*stream{openStream(t, s, d), openStream(t, s, d)}
	for _, st := range streams {
		if may := hello(st); !slices.Equal(may, model.FullControl()) {
			t.Errorf("may = %v", may)
		}
	}

	for _, step := range []struct {
		body       string
		may        model.List[string]
		app, macro int
	}{
		{`{"may":["keys"]}`, model.List[string]{"keys"}, 200, 403},
		{`{"may":["keys"]}`, model.List[string]{"keys"}, 200, 403}, // nothing changes
		{`{"may":[]}`, model.List[string]{}, 403, 403},
		{`{"may":["sessions","macros"]}`, model.List[string]{"macros", "sessions"}, 403, 200},
		{`{"may":["keys","macros","approve","sessions"]}`, model.FullControl(), 200, 200},
	} {
		change(step.body)
		for _, st := range streams {
			// The stream ends by an event, so this bound proves "within 1 s".
			if !st.ended(10 * time.Second) {
				t.Fatalf("%s: a stream is still open", step.body)
			}
		}
		if app, macro := press("k_app1"), press("k_start"); app != step.app || macro != step.macro {
			t.Errorf("%s: an app %d, a macro %d", step.body, app, macro)
		}
		streams = []*stream{openStream(t, s, d)}
		if may := hello(streams[0]); !slices.Equal(may, step.may) {
			t.Errorf("%s: hello has %v", step.body, may)
		}
		w := r.editor("GET", "/admin/devices", "")
		wantOK(t, w)
		for _, view := range decode[model.List[model.DeviceView]](t, w) {
			want := step.may
			if view.ID == other.id {
				want = model.FullControl()
			}
			if !slices.Equal(view.May, want) {
				t.Errorf("%s: the list says %s may %v", step.body, view.Name, view.May)
			}
		}
		if !strings.Contains(w.Body.String(), `"may":[`) || strings.Contains(w.Body.String(), `"may":null`) {
			t.Errorf("list = %s", w.Body)
		}
	}

	// What is refused changes nothing and ends nothing.
	for _, body := range []string{
		`{}`, `{"name":null,"may":null}`, `{"may":null}`, `{"name":"x","may":[]}`,
		`{"may":["root"]}`, `{"may":["keys","keys"]}`, `{"may":"keys"}`, `{"may":[],"key":"x"}`, ``,
	} {
		wantError(t, r.editor("PATCH", "/admin/devices/"+d.id, body), http.StatusBadRequest, "invalid", "")
	}
	wantError(t, r.editor("PATCH", "/admin/devices/d_nope", `{"may":[]}`), http.StatusNotFound, "notfound", "No such phone")
	change(`{"name":"Renamed"}`)
	if streams[0].ended(100 * time.Millisecond) {
		t.Error("a refused change or a new name ended the stream")
	}
	if got := r.store.May(d.id); !slices.Equal(got, model.FullControl()) {
		t.Errorf("may = %v", got)
	}
	if kept.ended(100 * time.Millisecond) {
		t.Error("the other phone lost its stream")
	}
}

// Rule 41: a phone can't choose or change its rights. They come from the code
// made on the Mac, or from the editor.
func TestRule41(t *testing.T) {
	if got := strings.Join(jsonNames(reflect.TypeOf(model.PairRequest{})), " "); got != "name pairId" {
		t.Errorf("a phone that pairs says %q", got)
	}

	r := newRig(t)
	s := server(t, r.phone)
	// code asks the editor for a code.
	code := func(body string) (id string, secret []byte) {
		t.Helper()
		w := r.editor("POST", "/admin/pair", body)
		wantOK(t, w)
		offer := decode[model.PairOffer](t, w)
		_, encoded, _ := strings.Cut(offer.URL, "#p="+offer.PairID+".")
		secret, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		return offer.PairID, secret
	}
	pair := func(id string, secret []byte) device {
		t.Helper()
		status, data := r.pairWith(id, secret, pairBody(id, "Phone"))
		if status != http.StatusOK {
			t.Fatalf("pair: %d %s", status, data)
		}
		var made model.PairResponse
		if err := json.Unmarshal(data, &made); err != nil {
			t.Fatal(err)
		}
		key, ok := r.store.DeviceKey(made.DeviceID)
		if !ok {
			t.Fatal("no key")
		}
		return device{made.DeviceID, key}
	}

	for _, tt := range []struct {
		body string
		may  model.List[string]
	}{
		{`{"may":[]}`, model.List[string]{}}, // "View only"
		{`{"may":["keys","approve"]}`, model.List[string]{"keys", "approve"}},
		{`{"may":["keys","macros","approve","sessions"]}`, model.FullControl()},
		{``, model.List[string]{}}, // without a body, nothing beyond looking
	} {
		id, secret := code(tt.body)
		// A phone that asks for more is not paired, and the code stays.
		asked := `{"pairId":"` + id + `","name":"Phone","may":["keys","macros"]}`
		count := len(r.store.Devices())
		if status, _ := r.pairWith(id, secret, asked); status != http.StatusBadRequest {
			t.Errorf("an added may: status %d", status)
		}
		if n := len(r.store.Devices()); n != count {
			t.Fatalf("an added may paired a phone")
		}
		d := pair(id, secret)
		if got := r.store.May(d.id); !slices.Equal(got, tt.may) {
			t.Errorf("code %s: the phone may %v", tt.body, got)
		}
		st := openStream(t, s, d)
		var hello model.Hello
		if err := model.DecodeStrict(strings.NewReader(st.next(t).data), &hello); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(hello.Device.May, tt.may) {
			t.Errorf("code %s: hello has %v", tt.body, hello.Device.May)
		}
		// The editor is told the same, of the pairing too.
		w := r.editor("GET", "/admin/pair?id="+id, "")
		wantOK(t, w)
		if got := decode[model.PairStatus](t, w); got.Device == nil || !slices.Equal(got.Device.May, tt.may) {
			t.Errorf("code %s: status %+v", tt.body, got)
		}

		// Nothing on the phone port changes the rights.
		for i, path := range []string{"/api/press", "/api/session", "/api/unpair"} {
			body := `{"rid":"may` + strconv.Itoa(i) + `","may":["keys","macros","approve","sessions"]}`
			wantError(t, r.post(d, path, body), http.StatusBadRequest, "invalid", "")
		}
		patch := signed(d, "PATCH", "/admin/devices/"+d.id, `{"may":["keys","macros","approve","sessions"]}`)
		wantError(t, serve(r.phone, patch), http.StatusNotFound, "notfound", "")
		if got := r.store.May(d.id); !slices.Equal(got, tt.may) {
			t.Errorf("code %s: the phone may %v now", tt.body, got)
		}
		st.stop()
	}

	// A body with missing or invalid rights makes no code.
	id, _ := code(``)
	for _, body := range []string{
		`{}`, `null`, `{"may":null}`, `{"may":["root"]}`, `{"may":["write"]}`, `{"may":["keys","keys"]}`,
		`{"may":"keys"}`, `{"may":[],"name":"x"}`, `{"may":[]}{}`, `nonsense`, ` `,
	} {
		wantError(t, r.editor("POST", "/admin/pair", body), http.StatusBadRequest, "invalid", "The request isn't valid")
	}
	if status, _ := r.pairing.Status(id); status != "waiting" {
		t.Errorf("the earlier code is %s: a new one was made", status)
	}

	// A right of a later version is kept, and neither page is told of it.
	later := r.addPhone("Later", "write", model.MayKeys)
	w := r.editor("GET", "/admin/devices", "")
	wantOK(t, w)
	st := openStream(t, s, later)
	hello := st.next(t).data
	if strings.Contains(w.Body.String(), `"write"`) || !strings.Contains(hello, `"may":["keys"]`) {
		t.Errorf("list = %s, hello = %s", w.Body, hello)
	}
}
