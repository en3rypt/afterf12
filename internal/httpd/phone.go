package httpd

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"deck/internal/actions"
	"deck/internal/auth"
	"deck/internal/model"
	"deck/internal/recent"
)

const (
	maxPhoneBody = 64 << 10
	maxRID       = 40 // characters of a request ID
)

const msgNotPaired = "This phone isn't paired"

// phone is the server for phones. It has no route that edits anything but the
// caller's own pairing.
type phone struct {
	d       Deps
	log     *slog.Logger
	hosts   hosts
	files   static
	install static // the manifest and the page that links it
	limiter *auth.Limiter
	devices *auth.Verifier // signed with a device key
	offers  *auth.Verifier // signed with a pairing secret
	rate    rate
	seen    dedupe
	saves   saves  // tells the streams that the configuration was saved
	sheet   sheet  // the file of the worn style
	page    string // the mark of the page's files
	start   int64  // when the program started, in ms

	pairing sync.Mutex // one new name at a time
	claims  unclaimed  // pairings whose phone has not opened its stream yet
}

// NewPhone returns the handler of the phone port.
func NewPhone(d Deps) http.Handler {
	log := logger(d)
	started := d.Started
	if started.IsZero() {
		started = time.Now()
	}
	p := &phone{
		start:   model.Ms(started),
		d:       d,
		log:     log,
		hosts:   hosts{d: d, addrs: newAddrCache()},
		files:   loadStatic(d.Static, "phone", log, "shared", "phone", "extra"),
		limiter: auth.NewLimiter(nil),
		devices: auth.NewVerifier(d.Store.DeviceKey, nil),
		offers:  auth.NewVerifier(d.Pairing.Secret, nil),
	}
	p.page = p.files.mark()
	p.install = installFiles(p.files["/"])
	// The stored reasons come with the requests, so a stream looks at them
	// after each save.
	d.Store.OnConfig(func(model.Config, int) { p.saves.saved() })
	// When a phone was last connected is remembered for the editor's help.
	if d.Hub != nil {
		d.Hub.OnGone(d.Recent.Gone)
	}
	return p
}

func logger(d Deps) *slog.Logger {
	if d.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return d.Log
}

// ServeHTTP serves the plain phone port and the one with the own certificate,
// which r.TLS tells apart. It checks, in this order: that the request is not from
// the public internet, the addresses of the connection, the Host and whether its
// port answers at all, the Origin, and the rate limit. The API checks more.
func (p *phone) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Read once, so that every check of this request agrees.
	private := p.d.privateHost()
	own := p.d.ownCurrent()
	secure(w.Header(), p.other(r, private, own))

	// Tailscale marks what it passes on from the public internet.
	if len(r.Header.Values(funnelHeader)) > 0 {
		writeRefused(w, model.ErrForbidden, "This address isn't allowed", model.CauseAddress)
		return
	}
	// While private, only what comes through this computer is answered. This is
	// checked for each request, because a connection from the network may be
	// older than the switch.
	if !nearby(r) || private != "" && !loopbackEnds(r) {
		writeRefused(w, model.ErrForbidden, "Only this network can connect", model.CauseNetwork)
		return
	}
	if !p.addressed(r, private, own) {
		writeRefused(w, model.ErrForbidden, "This address isn't allowed", model.CauseAddress)
		return
	}
	if r.URL.Path != "/ping" && !ownOrigin(r, private) {
		writeError(w, model.ErrForbidden, "This page isn't allowed")
		return
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	// Behind the proxy every request comes from this computer, so failures are
	// counted by the address the proxy names.
	if underName(r, private) {
		if from, ok := forwardedFor(r); ok {
			ip = from
		}
	}
	if p.limiter.Blocked(ip) {
		p.d.Recent.Arrived(recent.Arrival{What: recent.Blocked})
		writeRefused(w, model.ErrLimited, "Too many attempts", model.CauseAttempts)
		return
	}
	// GET /ping is not noted: the help guide asks that itself.
	if r.URL.Path == "/" && r.Method == http.MethodGet {
		p.d.Recent.Arrived(recent.Arrival{What: recent.Page})
	}

	switch path := r.URL.Path; {
	case strings.HasPrefix(path, "/api/"):
		p.api(w, r, ip, connection(private, own), encrypted(r, private))
	case path == "/ping" && r.Method == http.MethodGet:
		p.ping(w, r, private)
	case path == workerPath:
		p.worker(w, r, encrypted(r, private))
	case strings.HasPrefix(path, iconPrefix):
		p.d.Icons.ServeHTTP(w, r)
	case path == sheetPath:
		p.styleSheet(w, r)
	case path == ManifestPath && encrypted(r, private),
		path == "/" && OffersInstall(r, encrypted(r, private)):
		if !p.install.serve(w, r) {
			writeError(w, model.ErrNotFound, msgNotFound)
		}
	default:
		if !p.files.serve(w, r) {
			writeError(w, model.ErrNotFound, msgNotFound)
		}
	}
}

// addressed reports whether the port r came in on answers it under its Host. The
// port with the certificate answers only to what the certificate is for, over
// TLS 1.3, never while the private connection is on, and before the switch only
// GET /ping. The plain port does not answer while the own certificate is in use,
// unless the private connection is on, which then wins.
func (p *phone) addressed(r *http.Request, private, own string) bool {
	if r.TLS == nil {
		return (private != "" || own == "") && p.hosts.allowed(r, private)
	}
	if private != "" || r.TLS.Version < tls.VersionTLS13 || !p.hosts.certified(r) {
		return false
	}
	return own != "" || r.URL.Path == "/ping" && r.Method == http.MethodGet
}

// connection is one string for how phones reach this computer. It changes with
// every switch.
func connection(private, own string) string { return private + "\n" + own }

// other is the one origin beside its own that the phone page may talk to: the
// .local name over the same kind of connection, or "".
func (p *phone) other(r *http.Request, private, own string) string {
	name, port, ok := p.name(r)
	switch {
	case !ok || private != "":
		return ""
	case r.TLS != nil:
		if p.d.Own == nil || !p.d.Own.Covers(name) {
			return ""
		}
		return "https://" + net.JoinHostPort(name, port)
	case own != "":
		return ""
	}
	return "http://" + net.JoinHostPort(name, port)
}

// name is the .local name and port the phone page may also talk to.
func (p *phone) name(r *http.Request) (host, port string, ok bool) {
	host = p.d.Platform.Hostname()
	local, ok := localAddr(r)
	if host == "" || !ok {
		return "", "", false
	}
	return host, strconv.Itoa(int(local.Port())), true
}

// ping tells the .local name only while the connection is not private, so that
// no private page leaves HTTPS for it, and over TLS only if the certificate has
// it. A ping over TLS that names the setup says that the device trusts the
// certificate.
func (p *phone) ping(w http.ResponseWriter, r *http.Request, private string) {
	local := ""
	if private == "" {
		local = p.d.Platform.Hostname()
	}
	if r.TLS != nil { // addressed has passed, so Own is there
		if !p.d.Own.Covers(local) {
			local = ""
		}
		if id := r.URL.Query().Get("setup"); id != "" {
			p.d.Own.Seen(id)
		}
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, model.PingResponse{
		OK:    true,
		Inst:  p.d.Store.Inst(),
		Local: local,
		Now:   model.Ms(time.Now()),
	})
}

// api serves /api/*. Nothing happens for a request whose signature is not
// right, whatever it asks for. secret says that the request came encrypted.
func (p *phone) api(w http.ResponseWriter, r *http.Request, ip, was string, secret bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPhoneBody))
	if err != nil {
		message := msgBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			message = msgTooLarge
		}
		writeError(w, model.ErrInvalid, message)
		return
	}
	post := r.Method == http.MethodPost
	if post && r.URL.Path == "/api/pair" {
		p.pair(w, r, ip, was, body)
		return
	}
	device, err := p.devices.Verify(r, body)
	if err != nil {
		p.noteRefused(r, err)
		p.refuse(w, ip, err)
		return
	}

	get := r.Method == http.MethodGet
	// The stream reads the rights itself, once a change of them would close it.
	if get && r.URL.Path == "/api/events" {
		p.events(w, r, device, secret)
		return
	}
	// Read once, so that every check of this request agrees.
	by := caller{device: device, may: p.d.Store.May(device)}
	// Typing needs an encrypted connection, so elsewhere the phone lacks the right.
	if !secret && model.Allows(by.may, model.MayType) {
		by.may, by.plain = without(by.may, model.MayType), true
	}
	switch {
	case get && r.URL.Path == "/api/run":
		p.run(w, r, by)
	case get && r.URL.Path == "/api/request":
		p.request(w, r, by)
	case get && r.URL.Path == "/api/repo":
		p.repo(w, r, by, secret)
	case get && r.URL.Path == "/api/talk":
		p.talk(w, r, by, secret)
	case post && r.URL.Path == "/api/press":
		p.act(w, r, by, body, strict(p.press))
	case post && r.URL.Path == "/api/shown":
		p.act(w, r, by, body, strict(p.shown))
	case post && r.URL.Path == "/api/outcome":
		p.act(w, r, by, body, strict(p.outcome(r.Context())))
	case post && r.URL.Path == "/api/slide":
		p.act(w, r, by, body, strict(p.slide))
	case post && r.URL.Path == "/api/approval":
		p.act(w, r, by, body, strict(p.approval))
	case post && r.URL.Path == "/api/session":
		p.act(w, r, by, body, strict(p.session))
	case post && r.URL.Path == "/api/run/cancel":
		p.act(w, r, by, body, strict(p.cancel))
	case post && r.URL.Path == "/api/unpair":
		p.act(w, r, by, body, strict(p.unpair))
	case post && r.URL.Path == "/api/push":
		p.act(w, r, by, body, strict(p.signUp(secret)))
	case post && r.URL.Path == "/api/push/off":
		p.act(w, r, by, body, strict(p.signOff))
	case post && r.URL.Path == "/api/push/test":
		p.act(w, r, by, body, strict(p.testMessage))
	default:
		writeError(w, model.ErrNotFound, msgNotFound)
	}
}

// refuse answers a request whose signature did not pass. A wrong clock is told
// only to a real phone and does not count against it.
func (p *phone) refuse(w http.ResponseWriter, ip string, err error) {
	if errors.Is(err, auth.ErrClock) {
		writeJSON(w, statusOf(model.ErrClock), model.ErrorResponse{
			Error:   model.ErrClock,
			Message: "The phone's clock is off",
			Now:     model.Ms(time.Now()),
		})
		return
	}
	p.limiter.Fail(ip)
	writeError(w, model.ErrAuth, msgNotPaired)
}

// signer is who a request says it is signed by, or "". Nothing of it is proved.
func signer(r *http.Request) string {
	if parts := strings.Split(r.Header.Get("X-Deck-Auth"), " "); len(parts) == 5 && parts[0] == "v1" {
		return parts[1]
	}
	return ""
}

// noteRefused notes for the editor why a phone's signature did not pass; the
// phone is not told. A wrong clock is only found once the signature is right, so
// the ID is a paired phone's. The ID of a removed phone is not known any more,
// and what a request claims is not kept. A removed phone that asks to be
// disconnected is no news: a phone that paired again asks that of its former
// pairing, which may be gone already.
func (p *phone) noteRefused(r *http.Request, err error) {
	id := signer(r)
	switch {
	case errors.Is(err, auth.ErrClock):
		p.d.Recent.Arrived(recent.Arrival{What: recent.Clock, Device: id})
	case strings.HasPrefix(id, "d_") && r.URL.Path != "/api/unpair":
		if _, known := p.d.Store.DeviceKey(id); !known {
			p.d.Recent.Arrived(recent.Arrival{What: recent.Removed})
		}
	}
}

// noteOffer notes what happened to a pairing with the offer id: what, or why the
// offer could not be used if what is "".
func (p *phone) noteOffer(id, what, device string) {
	why, made := p.d.Pairing.Why(id)
	a := recent.Arrival{What: cmp.Or(what, why), Device: device}
	if !made.IsZero() {
		a.Made = model.Ms(made)
	}
	p.d.Recent.Arrived(a)
}

// caller is a phone whose signature passed, with the rights it had then.
type caller struct {
	device string
	may    model.List[string]
	// plain says that it has the right to type, but the connection is not
	// encrypted.
	plain bool
}

// without returns a copy of may that lacks right.
func without(may model.List[string], right string) model.List[string] {
	return slices.DeleteFunc(slices.Clone(may), func(r string) bool { return r == right })
}

// action carries out a signed request with a body and returns the answer.
type action func(ctx context.Context, by caller, body []byte) (any, error)

// strict decodes the body, refusing unknown fields, before handle sees it.
func strict[T any](handle func(context.Context, caller, T) (any, error)) action {
	return func(ctx context.Context, by caller, body []byte) (any, error) {
		var req T
		if model.DecodeStrict(bytes.NewReader(body), &req) != nil {
			return nil, errBadRequest
		}
		return handle(ctx, by, req)
	}
}

// act applies the action rate and runs each request ID once.
func (p *phone) act(w http.ResponseWriter, r *http.Request, by caller, body []byte, run action) {
	if !p.rate.allow(by.device) {
		writeError(w, model.ErrLimited, "Too many presses")
		return
	}
	var head struct {
		RID string `json:"rid"`
	}
	err := json.Unmarshal(body, &head)
	if n := utf8.RuneCountInString(head.RID); err != nil || n < 1 || n > maxRID {
		writeError(w, model.ErrInvalid, msgBadRequest)
		return
	}
	// A phone that drops the connection sends the request again and gets this
	// answer, so the work is not cut off with the connection.
	status, answer, ok := p.seen.once(r.Context(), by.device, head.RID, func() (int, []byte) {
		v, err := run(context.WithoutCancel(r.Context()), by, body)
		return encodeReply(p.log, v, err)
	})
	if ok {
		writeBody(w, status, answer)
	}
}

func (p *phone) press(ctx context.Context, by caller, req model.PressRequest) (any, error) {
	answer, err := p.d.Actions.Press(ctx, req.KeyID, req.Held, by.may)
	if errors.Is(err, actions.ErrForbidden) && by.plain && p.d.Actions.Need(req.KeyID) == model.MayType {
		err = &apiError{model.ErrForbidden, msgNotEncrypted}
	}
	p.d.Recent.Pressed(pressed(by.device, req, answer, err))
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// shown takes what a phone says it shows. It needs no right, as it does nothing
// but tell the editor's help what is on the phone.
func (p *phone) shown(_ context.Context, by caller, req model.ShownRequest) (any, error) {
	config, _ := p.d.Store.Config()
	if !slices.ContainsFunc(config.Profiles, func(pr model.Profile) bool { return pr.ID == req.Profile }) {
		return nil, errBadRequest
	}
	p.d.Recent.Showing(by.device, recent.Shown{Profile: req.Profile, Pinned: req.Pinned})
	return done, nil
}

// outcome tells what became of an earlier request of the same phone. It needs no
// right, as a phone learns only what it was once answered. It waits for a
// request that is still running only as long as asked, the context of the
// asking request, which the context of an action outlives.
func (p *phone) outcome(asked context.Context) func(context.Context, caller, model.OutcomeRequest) (any, error) {
	return func(_ context.Context, by caller, req model.OutcomeRequest) (any, error) {
		return p.seen.outcome(asked, by.device, req.RID, req.Of)
	}
}

func (p *phone) slide(ctx context.Context, by caller, req model.SlideRequest) (any, error) {
	return p.d.Actions.Slide(ctx, req.KeyID, req.Value, by.may)
}

func (p *phone) approval(_ context.Context, by caller, req model.ApprovalRequest) (any, error) {
	if !model.Allows(by.may, model.MayApprove) {
		return nil, actions.ErrForbidden
	}
	// A stored reason is named by its ID, and the Mac says its text. A reason
	// that comes with anything but a plain denial is refused by the broker.
	if req.ReasonID != "" && req.Choice == "deny" && !req.Interrupt {
		reasons := p.reasons()
		i := slices.IndexFunc(reasons, func(r model.Reason) bool { return r.ID == req.ReasonID })
		if i < 0 {
			return nil, &apiError{model.ErrNotFound, "This reason no longer exists"}
		}
		req.Message = "Denied by the user: " + reasons[i].Text
	}
	if err := p.d.Broker.DecideBy(by.device, req.ID, req.Decision); err != nil {
		return nil, err
	}
	return done, nil
}

func (p *phone) session(ctx context.Context, by caller, req model.SessionRequest) (any, error) {
	// A stop denies what the session asks, and the broker keeps who did.
	defer p.d.Broker.StopFrom(by.device, req.SessionID)()
	return p.d.Actions.SessionWith(ctx, req, by.may, p.d.pulls())
}

func (p *phone) cancel(_ context.Context, by caller, req model.CancelRequest) (any, error) {
	if !model.Allows(by.may, model.MayMacros) {
		return nil, actions.ErrForbidden
	}
	if err := cancelRun(p.d, req.RunID); err != nil {
		return nil, err
	}
	return done, nil
}

// cancelRun cancels a run. One that has already ended is not an error.
func cancelRun(d Deps, id string) error {
	if d.Macros.Cancel(id) {
		return nil
	}
	if _, found := d.Macros.Tail(id); !found {
		return &apiError{model.ErrNotFound, msgNoRun}
	}
	return nil
}

func (p *phone) unpair(_ context.Context, by caller, _ model.UnpairRequest) (any, error) {
	if err := p.d.Store.DeleteDevice(by.device); err != nil {
		return nil, err
	}
	p.d.Hub.Kick(by.device)
	p.d.pushChanged() // its registration went with it
	p.log.Info("phone unpaired", "device", by.device)
	return done, nil
}

// run tells the output of a run, to a phone that may see it.
func (p *phone) run(w http.ResponseWriter, r *http.Request, by caller) {
	if !model.Allows(by.may, model.MayMacros) {
		writeError(w, actions.ErrForbidden.Code, actions.ErrForbidden.Message)
		return
	}
	detail, found := p.d.Macros.Tail(r.URL.Query().Get("id"))
	if !found {
		writeError(w, model.ErrNotFound, msgNoRun)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// pair turns a pairing code into a device. The request is signed with the
// secret of the code.
func (p *phone) pair(w http.ResponseWriter, r *http.Request, ip, was string, body []byte) {
	offer, err := p.offers.Verify(r, body)
	if err != nil {
		what := ""
		if errors.Is(err, auth.ErrClock) {
			what = recent.Clock
		}
		p.noteOffer(signer(r), what, "")
		p.refuse(w, ip, err)
		return
	}
	var req model.PairRequest
	if model.DecodeStrict(bytes.NewReader(body), &req) != nil {
		writeError(w, model.ErrInvalid, msgBadRequest)
		return
	}
	if req.PairID != offer {
		p.noteOffer(req.PairID, recent.Unknown, "")
		p.refuse(w, ip, auth.ErrAuth)
		return
	}
	answer, err := p.complete(offer, req.Name, was)
	status, data := encodeReply(p.log, answer, err)
	writeBody(w, status, data)
}

// complete stores the new phone. was is the connection the request was checked
// with.
func (p *phone) complete(offer, name, was string) (model.PairResponse, error) {
	var none model.PairResponse
	name, err := cleanName(name)
	if err != nil {
		return none, err
	}
	p.pairing.Lock()
	defer p.pairing.Unlock()
	name = freeName(name, p.d.Store.Devices())

	id := model.NewID("d")
	// The rights are those the code was made with; the phone has no say.
	key, may, err := p.d.Pairing.Complete(offer, id)
	if err != nil {
		p.noteOffer(offer, "", "")
		return none, err
	}
	now := model.Ms(time.Now())
	err = p.d.Store.PutDevice(model.Device{
		ID:        id,
		Name:      name,
		Key:       base64.RawURLEncoding.EncodeToString(key),
		CreatedAt: now,
		LastSeen:  now,
		May:       may,
	})
	if err != nil {
		return none, err
	}
	// A switch of the connection removes every phone, this one too. A switch
	// changes the connection before it removes the latecomers, so one stored too
	// late for that is seen here.
	if connection(p.d.privateHost(), p.d.ownCurrent()) != was {
		if err := p.d.Store.DeleteDevice(id); err != nil {
			return none, err
		}
		return none, auth.ErrGone
	}
	p.noteOffer(offer, recent.Paired, id)
	p.log.Info("phone paired", "device", id)
	p.claims.add(id, func() { p.drop(id) })
	return model.PairResponse{DeviceID: id, Name: name, Inst: p.d.Store.Inst()}, nil
}

// freeName returns name, with a number added if a phone already has it.
func freeName(name string, devices []model.Device) string {
	taken := func(n string) bool {
		return slices.ContainsFunc(devices, func(d model.Device) bool { return d.Name == n })
	}
	next := name
	for i := 2; taken(next); i++ {
		suffix := " " + strconv.Itoa(i)
		base := []rune(name)
		base = base[:min(len(base), maxName-len(suffix))]
		next = strings.TrimSpace(string(base)) + suffix
	}
	return next
}
