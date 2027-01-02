package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"deck/internal/actions"
	"deck/internal/brand"
	"deck/internal/httpd"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/platform/fake"
	"deck/internal/recent"
)

const (
	actionDelay  = 300 * time.Millisecond
	heartbeat    = 15 * time.Second
	maxPhoneBody = 64 << 10

	// The mock has no .local name, so connect-src is only 'self'.
	csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; media-src 'self'; " +
		"manifest-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".mp4":  "video/mp4",
	".png":  "image/png",

	".webmanifest": "application/manifest+json",
}

func (m *mock) phoneHandler() http.Handler {
	mux := http.NewServeMux()
	m.pageRoutes(mux, "phone")
	mux.HandleFunc("GET /ping", m.ping)
	mux.HandleFunc("GET /style.css", m.styleSheet)
	mux.HandleFunc("GET /api/events", m.events)
	mux.HandleFunc("GET /api/run", m.run)
	mux.HandleFunc("GET /api/request", m.request)
	mux.HandleFunc("GET /api/repo", m.repoDetail)
	mux.HandleFunc("GET /api/talk", m.talkView)
	mux.HandleFunc("POST /api/pair", action(maxPhoneBody, m.pair))
	mux.HandleFunc("POST /api/press", phoneAction(m, m.press))
	mux.HandleFunc("POST /api/shown", phoneAction(m, m.shownNow))
	mux.HandleFunc("POST /api/outcome", phoneAction(m, m.outcome))
	mux.HandleFunc("POST /api/slide", m.slide)
	mux.HandleFunc("POST /api/approval", phoneAction(m, m.approval))
	mux.HandleFunc("POST /api/session", phoneAction(m, m.sessionOp))
	mux.HandleFunc("POST /api/run/cancel", phoneAction(m, m.cancel))
	mux.HandleFunc("POST /api/unpair", phoneAction(m, m.unpair))
	mux.HandleFunc("POST /api/push", phoneAction(m, m.signUp))
	mux.HandleFunc("POST /api/push/off", phoneAction(m, m.signOff))
	mux.HandleFunc("POST /api/push/test", phoneAction(m, m.phoneTest))
	mux.HandleFunc("GET /sw.js", m.serviceWorker)
	mux.HandleFunc("GET "+httpd.ManifestPath, m.manifest)
	return withHeaders(m.phoneGate(m.once(mux)))
}

// phoneGate applies the simulated disconnect and asks for a signature header.
func (m *mock) phoneGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api := strings.HasPrefix(r.URL.Path, "/api/")
		if api || r.URL.Path == "/ping" {
			m.mu.Lock()
			down := m.now().Before(m.downUntil)
			m.mu.Unlock()
			if down {
				writeJSON(w, http.StatusServiceUnavailable,
					model.ErrorResponse{Error: model.ErrFailed, Message: "The mock is disconnected"})
				return
			}
		}
		if api && r.Header.Get("X-Deck-Auth") == "" {
			write(w, fail(model.ErrAuth, "The request is not signed"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// deviceOf reads the device ID from the signature header.
func deviceOf(r *http.Request) string {
	if fields := strings.Fields(r.Header.Get("X-Deck-Auth")); len(fields) > 1 {
		return fields[1]
	}
	return ""
}

// manifest is GET /manifest.webmanifest: only over an encrypted connection.
func (m *mock) manifest(w http.ResponseWriter, r *http.Request) {
	if !m.isEncrypted() {
		write(w, fail(model.ErrNotFound, "Not found"))
		return
	}
	serveBytes(w, r, ".webmanifest", httpd.Manifest())
}

func (m *mock) ping(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, model.PingResponse{OK: true, Inst: m.fx.hello.Inst, Now: model.Ms(m.now())})
}

func (m *mock) events(w http.ResponseWriter, r *http.Request) {
	if m.refusedStream(w) {
		return
	}
	m.claimed(deviceOf(r))
	sub := m.subscribe(deviceOf(r))
	defer m.unsubscribe(sub)

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	write := func(frame string) bool {
		if _, err := io.WriteString(w, frame); err != nil {
			return false
		}
		return controller.Flush() == nil
	}
	send := func(event string, v any) bool {
		data, err := json.Marshal(v)
		return err == nil && write(fmt.Sprintf("event: %s\ndata: %s\n\n", event, data))
	}

	key, switches := "", 0 // the Push of the latest hello, and the switches it knew
	greet := func() bool {
		hello := m.fx.hello
		hello.Now, hello.Start = model.Ms(m.now()), m.started
		m.greeting(&hello)
		m.mu.Lock()
		hello.Device.May = m.told(sub.device)
		hello.Push, hello.Pushed = m.helloPush(sub.device)
		key, switches = hello.Push, m.push.switches
		m.mu.Unlock()
		return send(model.EvHello, hello)
	}
	if !greet() {
		return
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	layoutRev, stateRev, approvalsRev, widgetsRev := 0, 0, 0, 0
	for {
		m.mu.Lock()
		again := false
		if switches != m.push.switches {
			switches = m.push.switches
			now, _ := m.helloPush(sub.device)
			again = now != key
		}
		m.mu.Unlock()
		// The switch of the notifications changes what the hello says, so it is
		// told anew.
		if again && !greet() {
			return
		}
		m.mu.Lock()
		layout := m.shown // replaced as a whole, never changed in place
		state, approvals := m.snapshot()
		// The rights are read for each event. Without the right, no request is named.
		if !model.Allows(m.mayOf(sub.device), model.MayApprove) {
			approvals.Items, approvals.Reasons = nil, nil
		} else {
			approvals.Last, approvals.Allowed = m.lastFor(sub.device), slices.Clone(m.ended.allowed)
		}
		widgets := m.widgets(sub.device)
		m.mu.Unlock()
		if layout.Rev != layoutRev {
			if !send(model.EvLayout, layout) {
				return
			}
			layoutRev = layout.Rev
		}
		if state.Rev != stateRev {
			if !send(model.EvState, state) {
				return
			}
			stateRev = state.Rev
		}
		if approvals.Rev != approvalsRev {
			if !send(model.EvApprovals, approvals) {
				return
			}
			approvalsRev = approvals.Rev
		}
		if widgets.Rev != widgetsRev {
			if !send(model.EvWidgets, widgets) {
				return
			}
			widgetsRev = widgets.Rev
		}
		m.streamOpened() // once the start state is out
		select {
		case <-r.Context().Done():
			return
		case <-sub.done:
			return
		case <-sub.wake:
		case <-ticker.C:
			if !write(": hb\n\n") {
				return
			}
		}
	}
}

func (m *mock) run(w http.ResponseWriter, r *http.Request) {
	if !m.allows(r, model.MayMacros) {
		write(w, notAllowed)
		return
	}
	view, found := m.runView(r.URL.Query().Get("id"))
	if !found {
		write(w, fail(model.ErrNotFound, "No such run"))
		return
	}
	writeJSON(w, http.StatusOK, view.Detail)
}

func (m *mock) pair(r *http.Request, req model.PairRequest) reply {
	if answer, failed := m.failedPairing(r); failed {
		return answer
	}
	// With -claim every pairing makes a phone of its own.
	paired := func(may model.List[string]) reply {
		id := pairedPhone
		if m.claim > 0 {
			id = m.newPhone(req.Name, may)
		}
		return ok(model.PairResponse{DeviceID: id, Name: req.Name, Inst: m.fx.hello.Inst})
	}
	switch req.PairID {
	case "p_mock":
		m.mu.Lock()
		defer m.mu.Unlock()
		return paired(m.mayStart)
	case "p_expired":
		return fail(model.ErrGone, "This code has expired")
	}
	// A code that the editor shows, also one that was typed.
	m.mu.Lock()
	defer m.mu.Unlock()
	if o := m.offers[req.PairID]; o != nil && !o.ended && m.now().Sub(o.created) < o.life {
		return paired(o.may)
	}
	return fail(model.ErrAuth, "Unknown pairing code")
}

// press is POST /api/press. It notes the press for the help guide, as the
// program does.
func (m *mock) press(r *http.Request, req model.PressRequest) reply {
	answer := m.pressKey(r, req)
	press := recent.Press{Device: deviceOf(r), Held: req.Held, Result: recent.ResultOK}
	if model.ValidID(req.KeyID) {
		press.Key = req.KeyID
	}
	switch body := answer.body.(type) {
	case model.ActionResponse:
		if body.Status != "ok" {
			press.Result = recent.ResultRunning
		}
		press.RunID = body.RunID
	case model.ErrorResponse:
		press.Result, press.Message = pressResult(body), body.Message
		if strings.HasPrefix(press.Message, "Only in ") { // it names an app
			press.Message = ""
		}
	}
	m.mu.Lock()
	m.recent.Pressed(press)
	m.mu.Unlock()
	return answer
}

// pressResult is the Result of a press that was refused with e.
func pressResult(e model.ErrorResponse) string {
	switch {
	case e.Message == switchedOffText:
		return recent.ResultOff
	case e.Message == "Needs an encrypted connection":
		return recent.ResultPlain
	case e.Error == model.ErrForbidden:
		return recent.ResultDenied
	case e.Error == model.ErrNotFound:
		return recent.ResultNotFound
	}
	return e.Error
}

// shownNow is POST /api/shown.
func (m *mock) shownNow(r *http.Request, req model.ShownRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.ContainsFunc(m.config.Config.Profiles, func(p model.Profile) bool { return p.ID == req.Profile }) {
		return fail(model.ErrInvalid, "The request body is not valid")
	}
	m.recent.Showing(deviceOf(r), recent.Shown{Profile: req.Profile, Pinned: req.Pinned})
	return done
}

func (m *mock) pressKey(r *http.Request, req model.PressRequest) reply {
	m.mu.Lock()
	key, found := m.keys[req.KeyID]
	m.mu.Unlock()
	if !found {
		return fail(model.ErrNotFound, "No such key")
	}
	// Page and profile keys need no right: the phone handles them itself.
	need, known := model.NeedOf(key.Kind)
	if !known || need != "" && !m.allows(r, need) {
		return notAllowed
	}
	if need == model.MayType && !m.isEncrypted() {
		return fail(model.ErrForbidden, "Needs an encrypted connection")
	}
	if key.Off {
		return switchedOff
	}
	if key.Hold && !req.Held {
		return fail(model.ErrHold, "Hold the key to run it")
	}
	switch key.Kind {
	case model.ActApp:
		m.openApp(key.Ref)
	case model.ActInputKeys, model.ActInputText:
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.sends(m.actionOf(req.KeyID).App)
	case model.ActSystem:
		switch key.Ref {
		case model.OpMediaPlay, model.OpMediaNext, model.OpMediaBack:
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.sends("") // a media key names no app
		}
		m.system(key.Ref)
	case model.ActMacro:
		return m.startRun(key.Ref)
	case model.ActWidgetScript:
		return m.tapScript(req.KeyID)
	case model.ActClaudeNew:
		return m.startSession(r)
	case model.ActURL, model.ActClipboard, model.ActShortcut:
	default:
		return fail(model.ErrInvalid, "This key is handled on the phone")
	}
	return done
}

// slide is POST /api/slide. It answers as the program does, after the time of
// -lag and without the delay of the other actions.
func (m *mock) slide(w http.ResponseWriter, r *http.Request) {
	answer := fail(model.ErrInvalid, "The request isn't valid")
	var req model.SlideRequest
	if readBody(w, r, maxPhoneBody, &req) == nil {
		answer = m.setVolume(deviceOf(r), req)
	}
	select {
	case <-time.After(m.lag):
		write(w, answer)
	case <-r.Context().Done():
	}
}

func (m *mock) setVolume(device string, req model.SlideRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failNext {
		m.failNext = false
		return fail(model.ErrFailed, "Something went wrong")
	}
	key, found := m.keys[req.KeyID]
	if !found {
		return fail(model.ErrNotFound, "This key no longer exists")
	}
	if need, known := model.NeedOf(key.Kind); !known || need != "" && !model.Allows(m.mayOf(device), need) {
		return notAllowed
	}
	switch {
	case key.Kind != model.ActSliderVolume:
		return fail(model.ErrInvalid, "This key isn't a slider")
	case key.Off:
		return switchedOff
	case req.Value == nil || *req.Value < 0 || *req.Value > 100:
		return fail(model.ErrInvalid, "The request isn't valid")
	case !m.state.Audio.HasVolume:
		return fail(model.ErrFailed, macro.ErrorText(platform.ErrNoVolume))
	}
	m.state.Audio.Volume = *req.Value
	if *req.Value > 0 {
		m.state.Audio.Muted = false // as on the Mac
	}
	m.publish(true, false)
	return done
}

func (m *mock) openApp(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Contains(m.state.Running, id) {
		m.state.Running = append(m.state.Running, id)
	}
	m.state.Front = id
	m.publish(true, false)
}

func (m *mock) system(op string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	audio := &m.state.Audio
	switch op {
	case model.OpVolumeUp:
		audio.Volume = min(audio.Volume+6, 100)
	case model.OpVolumeDown:
		audio.Volume = max(audio.Volume-6, 0)
	case model.OpVolumeMute:
		audio.Muted = !audio.Muted
	case model.OpMicMute:
		audio.MicMuted = !audio.MicMuted
	default:
		return
	}
	m.publish(true, false)
}

func (m *mock) approval(r *http.Request, req model.ApprovalRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !model.Allows(m.mayOf(deviceOf(r)), model.MayApprove) {
		return notAllowed
	}
	if m.ended.refuse {
		m.ended.refuse = false
		return fail(model.ErrFailed, "Something went wrong")
	}
	i := m.findApproval(req.ID)
	if i < 0 {
		return fail(model.ErrGone, "This request is no longer waiting")
	}
	a := m.approvals.Items[i]
	allowing := req.Choice == "allow" || req.Choice == "always"
	switch {
	case !allowing && req.Choice != "deny" && req.Choice != "answer" && req.Choice != "release":
		return fail(model.ErrInvalid, "Unknown decision")
	case req.ReasonID != "" && (req.Choice != "deny" || req.Interrupt):
		return fail(model.ErrInvalid, "The request isn't valid")
	case req.ReasonID != "" && !m.reason(req.ReasonID):
		return fail(model.ErrNotFound, "This reason no longer exists")
	case !req.Held && (req.Choice == "always" || allowing && a.Tier == model.TierHold):
		return fail(model.ErrHold, "Hold the button to approve")
	case allowing && a.Truncated:
		return fail(model.ErrInvalid, "A request that was cut short cannot be approved")
	case req.Choice == "answer" && len(req.Answers) == 0:
		return fail(model.ErrInvalid, "Choose an answer")
	}
	how, choice := model.HowPhone, req.Choice
	switch {
	case req.Choice == "release":
		how = model.HowHanded
	case req.Choice == "deny" && req.Interrupt:
		choice = model.ChoiceStop
	case req.Choice == "deny" && req.ReasonID != "":
		choice = model.ChoiceReason
	case req.Choice == "always":
		m.allow(a, req.Suggestion)
	}
	m.finish(i, model.StBusy, how, choice, deviceOf(r))
	return done
}

func (m *mock) sessionOp(r *http.Request, req model.SessionRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.session(req.SessionID)
	if s == nil {
		return fail(model.ErrNotFound, "No such session")
	}
	if need, known := sessionNeeds[req.Op]; known && !model.Allows(m.mayOf(deviceOf(r)), need) {
		return notAllowed
	}
	switch req.Op {
	case "stop":
		if !req.Held {
			return fail(model.ErrHold, "Hold the button to stop")
		}
		s.Stopping = true
		m.publish(true, false)
		gen := m.gen
		time.AfterFunc(stopTime, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if s := m.session(req.SessionID); s != nil && gen == m.gen {
				s.Stopping, s.Status = false, model.StIdle
				m.publish(true, false)
			}
		})
	case "ack":
		if s.Status == model.StDone {
			s.Status = model.StIdle
			m.publish(true, false)
		}
	case "prompt":
		if m.promptOff(req.PromptID) {
			return switchedOff
		}
		if m.work.noOpen {
			return fail(model.ErrFailed, "Copied, but the session didn't open")
		}
		return ok(model.ActionResponse{Status: "ok", Message: "Copied. Paste it in the session."})
	case "follow":
		return m.followUp(req)
	case "jump":
		if m.work.pageOf == "refused" && s == &m.state.Sessions[0] {
			return fail(model.ErrFailed, "App not found")
		}
	case "pr": // the mock opens nothing
		if m.pullRequest(req.SessionID) == nil {
			return fail(model.ErrNotFound, "No pull request")
		}
	default:
		return fail(model.ErrInvalid, "Unknown operation")
	}
	return done
}

func (m *mock) cancel(r *http.Request, req model.CancelRequest) reply {
	if !m.allows(r, model.MayMacros) {
		return notAllowed
	}
	return m.cancelRun(req.RunID)
}

func (m *mock) unpair(r *http.Request, _ model.UnpairRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	// With -claim the list is kept as the program keeps it.
	if m.claim > 0 {
		m.removePhone(deviceOf(r))
	}
	m.closeStreams(deviceOf(r))
	m.dropPush(deviceOf(r))
	return done
}

// switchedOff is the program's answer to what is switched off.
var switchedOff = fail(actions.ErrOff.Code, actions.ErrOff.Message)

var switchedOffText = actions.ErrOff.Message

// promptOff reports whether the stored prompt with the ID is switched off. The
// caller holds the lock.
func (m *mock) promptOff(id string) bool {
	return slices.ContainsFunc(m.config.Config.Prompts, func(p model.Prompt) bool { return p.ID == id && p.Off })
}

// The HTTP helpers below serve both ports.

// pageRoutes adds the pages, files, icons and triggers of one port.
func (m *mock) pageRoutes(mux *http.ServeMux, page string) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		var edits []func([]byte) []byte
		if page == "phone" && httpd.OffersInstall(r, m.isEncrypted()) {
			edits = append(edits, httpd.Installable)
		}
		serveFile(w, r, filepath.Join(m.web, page, "index.html"), edits...)
	})
	mux.HandleFunc("GET /s/shared/{file}", m.static("shared"))
	mux.HandleFunc("GET /s/extra/{file}", m.static("extra"))
	mux.HandleFunc("GET /s/"+page+"/{file}", m.static(page))
	mux.HandleFunc("GET /icon/{name}", icon)
	mux.HandleFunc("POST /mock/{digit}", m.mockTrigger)
}

// mockTrigger is POST /mock/{digit}, a trigger by its number or word.
func (m *mock) mockTrigger(w http.ResponseWriter, r *http.Request) {
	if !m.trigger(r.PathValue("digit")) {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *mock) static(folder string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		file := r.PathValue("file")
		if strings.ContainsAny(file, `/\`) || strings.HasPrefix(file, ".") || strings.EqualFold(file, "index.html") {
			http.NotFound(w, r)
			return
		}
		serveFile(w, r, filepath.Join(m.web, folder, file))
	}
}

// serveFile reads the file on every request, so that edits show at once.
func serveFile(w http.ResponseWriter, r *http.Request, path string, edits ...func([]byte) []byte) {
	data, err := os.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if filepath.Base(path) == "index.html" {
		data = bytes.ReplaceAll(data, []byte("%NAME%"), []byte(brand.Name))
		data = bytes.ReplaceAll(data, []byte("%PAGE%"), []byte(pageMark))
	}
	for _, edit := range edits {
		data = edit(data)
	}
	serveBytes(w, r, filepath.Ext(path), data)
}

func serveBytes(w http.ResponseWriter, r *http.Request, ext string, data []byte) {
	contentType, known := contentTypes[ext]
	if !known {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

func icon(w http.ResponseWriter, r *http.Request) {
	slug, png := strings.CutSuffix(r.PathValue("name"), ".png")
	if !png {
		http.NotFound(w, r)
		return
	}
	serveBytes(w, r, ".png", fake.IconPNG(slug, 180))
}

// recorder keeps the status for the log.
type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap lets the stream flush through the recorder.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// withHeaders sets the security headers and logs one line per request.
func withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Info("Request", "method", r.Method, "path", r.URL.Path, "status", rec.status)
	})
}

// reply is the status and body of an answer.
type reply struct {
	status int
	body   any
}

var statuses = map[string]int{
	model.ErrAuth:      http.StatusUnauthorized,
	model.ErrForbidden: http.StatusForbidden,
	model.ErrNotFound:  http.StatusNotFound,
	model.ErrHold:      http.StatusConflict,
	model.ErrGone:      http.StatusGone,
	model.ErrConflict:  http.StatusConflict,
	model.ErrInvalid:   http.StatusBadRequest,
	model.ErrFailed:    http.StatusInternalServerError,
}

var done = ok(model.ActionResponse{Status: "ok"})

func ok(body any) reply { return reply{http.StatusOK, body} }

func fail(code, message string) reply {
	return reply{statuses[code], model.ErrorResponse{Error: code, Message: message}}
}

func write(w http.ResponseWriter, r reply) {
	writeJSON(w, r.status, r.body)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("Response not written", "error", err)
	}
}

// wait holds an action back for a moment, as a slow computer would.
func wait(r *http.Request) bool {
	select {
	case <-time.After(actionDelay):
		return true
	case <-r.Context().Done():
		return false
	}
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	return model.DecodeStrict(http.MaxBytesReader(w, r.Body, limit), v)
}

// action answers a request that has a JSON body.
func action[T any](limit int64, handle func(*http.Request, T) reply) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req T
		err := readBody(w, r, limit, &req)
		if !wait(r) {
			return
		}
		if err != nil {
			write(w, fail(model.ErrInvalid, "The request body is not valid"))
			return
		}
		write(w, handle(r, req))
	}
}

// phoneAction is an action that trigger 5 can make fail.
func phoneAction[T any](m *mock, handle func(*http.Request, T) reply) http.HandlerFunc {
	return action(maxPhoneBody, func(r *http.Request, req T) reply {
		m.mu.Lock()
		failing := m.failNext
		m.failNext = false
		m.mu.Unlock()
		if failing {
			return fail(model.ErrFailed, "Something went wrong")
		}
		return handle(r, req)
	})
}
