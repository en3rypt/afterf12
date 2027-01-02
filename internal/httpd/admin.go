package httpd

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"deck/internal/actions"
	"deck/internal/auth"
	"deck/internal/brand"
	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/codex"
	"deck/internal/hookfile"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/recent"
	"deck/internal/store"
)

const (
	maxAdminBody = 8 << 20
	maxPlans     = 5

	hookHeader   = "X-Deck-Hook"
	hookPrefix   = "/hook/v1/"
	devicePrefix = "/admin/devices/"
)

// ControlHeader carries the control token of a second launch.
const ControlHeader = "X-Deck-Control"

type plan struct {
	id     string
	source string // the agent it was made for, or usagePlan
	p      hookfile.Plan
}

// admin is the server for the editor, the agents' hooks and a second launch. It
// listens on this computer only.
type admin struct {
	d      Deps
	log    *slog.Logger
	hosts  hosts
	files  static
	routes map[string]http.HandlerFunc // "METHOD path" of the editor's API

	// policy reads the managed settings of this computer.
	policy func(ctx context.Context, settingsPath string) string
	// now names the file of a backup.
	now func() time.Time

	// codexSeen says that a hook of Codex's has called since the start.
	codexSeen atomic.Bool
	// testing says that the editor's test of a script is running.
	testing atomic.Bool
	// inputAsked says that the permission to send keys was asked for since the
	// start.
	inputAsked atomic.Bool
	// choosing says that the window for choosing a folder is open.
	choosing atomic.Bool

	// helpMu guards the latest answer of the help guide, and keeps one check at a
	// time.
	helpMu   sync.Mutex
	helpAt   time.Time
	helpBody []byte // nil if there is none to give again

	mu        sync.Mutex // guards what follows
	plans     []plan     // oldest first
	setupURL  string     // the address of the last setup page code drawn
	setupCode string     // that code
}

// NewAdmin returns the handler of the admin port.
func NewAdmin(d Deps) http.Handler {
	log := logger(d)
	a := &admin{
		d:      d,
		log:    log,
		hosts:  hosts{d: d, addrs: newAddrCache()},
		files:  loadStatic(d.Static, "admin", log, "shared", "admin", "extra"),
		policy: claudecli.Policy,
		now:    time.Now,
	}
	// Starting again forgets what is remembered of the phones too.
	if reset := d.Reset; reset != nil {
		a.d.Reset = func(rev int) (int, string, error) {
			rev, message, err := reset(rev)
			if err == nil {
				d.Recent.Clear()
				a.forgetHelp()
			}
			return rev, message, err
		}
	}
	a.routes = map[string]http.HandlerFunc{
		"GET /admin/config":            a.getConfig,
		"PUT /admin/config":            a.putConfig,
		"GET /admin/apps":              a.apps,
		"GET /admin/path":              a.path,
		"POST /admin/pair":             a.newOffer,
		"GET /admin/pair":              a.pairStatus,
		"DELETE /admin/pair":           a.endOffer,
		"GET /admin/devices":           a.listDevices,
		"GET /admin/arrivals":          a.arrivals,
		"POST /admin/script/test":      a.scriptTest,
		"POST /admin/macro/run":        a.macroRun,
		"POST /admin/macro/cancel":     a.macroCancel,
		"GET /admin/macro/run":         a.macroStatus,
		"POST /admin/template/export":  a.templateExport,
		"POST /admin/template/read":    a.templateRead,
		"GET /admin/style":             a.styleLooks,
		"POST /admin/style/resolve":    a.styleResolve,
		"POST /admin/style/export":     a.styleExport,
		"POST /admin/style/read":       a.styleRead,
		"GET /admin/claude":            a.claudeStatus,
		"POST /admin/claude/plan":      a.claudePlan,
		"POST /admin/claude/install":   a.claudeInstall,
		"POST /admin/claude/uninstall": a.claudeUninstall,
		"GET /admin/codex":             a.codexStatus,
		"POST /admin/codex/plan":       a.codexPlan,
		"POST /admin/codex/install":    a.codexInstall,
		"POST /admin/codex/uninstall":  a.codexUninstall,
		"GET /admin/system":            a.getSystem,
		"PUT /admin/system":            a.putSystem,
		"POST /admin/release":          a.release,
		"POST /admin/quit":             a.quit,
		"GET /admin/private":           a.getPrivate,
		"POST /admin/private":          a.setPrivate,
		"GET /admin/own":               a.getOwn,
		"POST /admin/own":              a.setOwn,
		"GET /admin/git":               a.getGit,
		"GET /admin/usage":             a.usageStatus,
		"POST /admin/usage/plan":       a.usagePlan,
		"POST /admin/usage/install":    a.usageInstall,
		"POST /admin/usage/uninstall":  a.usageUninstall,
		"GET /admin/push":              a.listPush,
		"POST /admin/push/test":        a.testPush,
		"GET /admin/input":             a.getInput,
		"POST /admin/input/ask":        a.askInput,
		"GET /admin/history":           a.getHistory,
		"GET /admin/history/page":      a.historyPage,
		"POST /admin/history/back":     a.historyBack,
		"DELETE /admin/history":        a.forgetHistory,
		"GET /admin/backup":            a.getBackup,
		"POST /admin/backup/read":      a.readBackup,
		"POST /admin/backup/restore":   a.restoreBackup,
		"POST /admin/reset":            a.reset,
		"POST /admin/choose":           a.choose,
		"GET /admin/help":              a.getHelp,
		"POST /admin/log/open":         a.openLog,
	}
	return a
}

// fromThisComputer makes the checks that come before anything else on the
// editor's port, and sets the headers of every answer there. It checks the
// addresses of the connection, the Host, the Origin and Sec-Fetch-Site, and
// refuses whatever came through a proxy. It answers itself if it reports false.
func fromThisComputer(w http.ResponseWriter, r *http.Request) bool {
	secure(w.Header(), "")
	if proxied(r) || !loopbackEnds(r) || !thisComputer(r) {
		writeError(w, model.ErrForbidden, "This address isn't allowed")
		return false
	}
	// Only a browser sends an Origin, and no browser has a reason to call a hook.
	hook := strings.HasPrefix(r.URL.Path, "/hook/")
	if !ownOrigin(r, "") || hook && len(r.Header.Values("Origin")) > 0 || !ownSite(r) {
		writeError(w, model.ErrForbidden, "This page isn't allowed")
		return false
	}
	return true
}

// ServeHTTP makes the checks of fromThisComputer first. Being on this computer is
// never enough on its own: each route below the pages asks for its own token.
func (a *admin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !fromThisComputer(w, r) {
		return
	}
	path := r.URL.Path
	switch post := r.Method == http.MethodPost; {
	case strings.HasPrefix(path, "/hook/"):
		a.hook(w, r)
	case path == "/admin/login" && post:
		signIn(w, r, a.d.Admin, a.d.Store.TakeKept)
	case path == "/admin/open" && post:
		showEditor(w, r, a.d.Store.ControlToken(), a.d.OpenEditor)
	case path == "/admin" || strings.HasPrefix(path, "/admin/"):
		a.api(w, r)
	case strings.HasPrefix(path, iconPrefix):
		a.d.Icons.ServeHTTP(w, r)
	default:
		if !a.files.serve(w, r) {
			writeError(w, model.ErrNotFound, msgNotFound)
		}
	}
}

// ownSite reports whether the browser says the request comes from this page or
// from the user.
func ownSite(r *http.Request) bool {
	for _, site := range r.Header.Values("Sec-Fetch-Site") {
		if site != "same-origin" && site != "none" {
			return false
		}
	}
	return true
}

// same compares a token in constant time. An empty one never matches.
func same(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (a *admin) hook(w http.ResponseWriter, r *http.Request) {
	if !same(r.Header.Get(hookHeader), a.d.Store.HookToken()) {
		writeError(w, model.ErrForbidden, "This hook isn't allowed")
		return
	}
	event, ok := strings.CutPrefix(r.URL.Path, hookPrefix)
	if !ok || r.Method != http.MethodPost {
		writeError(w, model.ErrNotFound, msgNotFound)
		return
	}
	// Nor is the hook that waits for a stored prompt one the broker knows.
	if event == followEvent {
		a.followWait(w, r)
		return
	}
	// Claude's status line is no hook: its input never reaches the broker.
	if event == usageEvent {
		a.usageInput(w, r)
		return
	}
	// The address alone says which agent this is. Claude's names none.
	source := claude.Source
	if name, rest, named := strings.Cut(event, "/"); named {
		if name != codex.Source {
			writeError(w, model.ErrNotFound, msgNotFound)
			return
		}
		source, event = codex.Source, rest
		a.codexSeen.Store(true) // before the call, which may be held
	}
	// The broker writes the reply itself; the agent reads every byte of it.
	a.d.Broker.HandleHook(w, r, source, event)
}

// signIn exchanges the code of the editor's address for a token. kept, which the
// editor of newer settings has not, is asked only once a code was accepted.
func signIn(w http.ResponseWriter, r *http.Request, tokens *auth.Admin, kept ...func() string) {
	var req model.LoginRequest
	if !readInto(w, r, &req, msgTooLarge) {
		return
	}
	token, ok := tokens.Login(req.Code)
	if !ok {
		writeError(w, model.ErrAuth, msgOpenFromMenu)
		return
	}
	answer := model.LoginResponse{Token: token, Start: tokens.Start()}
	for _, name := range kept {
		answer.Kept = name()
	}
	writeJSON(w, http.StatusOK, answer)
}

// showEditor shows the editor for a second launch, which has the control token.
func showEditor(w http.ResponseWriter, r *http.Request, control string, open func()) {
	if !same(r.Header.Get(ControlHeader), control) {
		writeError(w, model.ErrAuth, msgOpenFromMenu)
		return
	}
	if open != nil {
		open()
	}
	writeJSON(w, http.StatusOK, done)
}

// signedIn reports whether r has a token of the editor, and answers if not. Only
// this answer says which start this is.
func signedIn(w http.ResponseWriter, r *http.Request, tokens *auth.Admin) bool {
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if bearer && tokens.Check(token) {
		return true
	}
	writeJSON(w, statusOf(model.ErrAuth),
		model.ErrorResponse{Error: model.ErrAuth, Message: msgOpenFromMenu, Start: tokens.Start()})
	return false
}

func (a *admin) api(w http.ResponseWriter, r *http.Request) {
	if !signedIn(w, r, a.d.Admin) {
		return
	}
	if handle, ok := a.routes[r.Method+" "+r.URL.Path]; ok {
		handle(w, r)
		return
	}
	if id, ok := strings.CutPrefix(r.URL.Path, devicePrefix); ok && id != "" && !strings.Contains(id, "/") {
		switch r.Method {
		case http.MethodPatch:
			a.updateDevice(w, r, id)
			return
		case http.MethodDelete:
			a.deleteDevice(w, id)
			return
		}
	}
	writeError(w, model.ErrNotFound, msgNotFound)
}

// read decodes the body into v, refusing unknown fields, and answers if it
// cannot.
func (a *admin) read(w http.ResponseWriter, r *http.Request, v any) bool {
	return readInto(w, r, v, msgTooLarge)
}

// readInto is read, with what to say of a body that is too large.
func readInto(w http.ResponseWriter, r *http.Request, v any, tooLarge string) bool {
	err := model.DecodeStrict(http.MaxBytesReader(w, r.Body, maxAdminBody), v)
	if err == nil {
		return true
	}
	message := msgBadRequest
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		message = tooLarge
	}
	writeError(w, model.ErrInvalid, message)
	return false
}

// answer writes v, or else what err says.
func (a *admin) answer(w http.ResponseWriter, v any, err error) {
	status, body := encodeReply(a.log, v, err)
	writeBody(w, status, body)
}

func (a *admin) getConfig(w http.ResponseWriter, _ *http.Request) {
	config, rev := a.d.Store.Config()
	writeJSON(w, http.StatusOK, model.ConfigEnvelope{Rev: rev, Config: config})
}

func (a *admin) putConfig(w http.ResponseWriter, r *http.Request) {
	var req model.ConfigEnvelope
	if !a.read(w, r, &req) {
		return
	}
	rev, err := a.d.Store.SaveConfig(req.Config, req.Rev)
	a.saved(w, rev, err)
}

// saved answers a save: with the new revision, or with what is wrong.
func (a *admin) saved(w http.ResponseWriter, rev int, err error) {
	var invalid *store.ValidationError
	if errors.As(err, &invalid) {
		writeInvalid(w, invalid)
		return
	}
	a.answer(w, model.RevResponse{Rev: rev}, err)
}

// writeInvalid says which field of a configuration, or of a request about it,
// cannot be used, and why.
func writeInvalid(w http.ResponseWriter, invalid *store.ValidationError) {
	writeJSON(w, http.StatusUnprocessableEntity,
		model.ErrorResponse{Error: model.ErrInvalid, Message: invalid.Message, Path: invalid.Path})
}

func (a *admin) apps(w http.ResponseWriter, _ *http.Request) {
	installed, err := a.d.Platform.InstalledApps()
	pinned, pinnedErr := a.d.Platform.PinnedApps()
	if err := errors.Join(err, pinnedErr); err != nil {
		a.log.Error("apps not listed", "err", err)
		writeError(w, model.ErrFailed, "The apps couldn't be listed")
		return
	}
	docked := map[string]bool{}
	for _, app := range pinned {
		docked[app.ID] = true
	}
	views := model.List[model.AppView]{}
	for _, app := range installed {
		views = append(views, model.AppView{
			ID:     app.ID,
			Name:   app.Name,
			Icon:   a.d.Icons.URL(app.ID),
			Pinned: docked[app.ID],
		})
	}
	writeJSON(w, http.StatusOK, views)
}

// path says what is at a full path, or one under the home folder.
func (a *admin) path(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("p")
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, rest)
		}
	}
	var info model.PathInfo
	if filepath.IsAbs(p) {
		if found, err := os.Stat(p); err == nil {
			info = model.PathInfo{Exists: true, Dir: found.IsDir()}
		}
	}
	writeJSON(w, http.StatusOK, info)
}

// offered reads what a new code is asked for: what its phone may do, and whether
// it is to be typed. Without a body the phone may do nothing beyond looking. It
// answers itself if it cannot.
func (a *admin) offered(w http.ResponseWriter, r *http.Request) (model.PairOfferRequest, bool) {
	var req model.PairOfferRequest
	body := bufio.NewReader(r.Body)
	if _, err := body.Peek(1); errors.Is(err, io.EOF) {
		req.May = model.List[string]{}
		return req, true
	}
	r.Body = io.NopCloser(body)
	if !a.read(w, r, &req) {
		return req, false
	}
	if !model.ValidMay(req.May) {
		writeError(w, model.ErrInvalid, msgBadRequest)
		return req, false
	}
	return req, true
}

// Why there is no code, where the editor says what helps.
const (
	causeNetwork = "network"
	causePort    = "port"
)

const msgScanCode = "Scan the code while the certificate is being set up"

// noCodeFor answers that no code can be made now, and why.
func noCodeFor(w http.ResponseWriter, message, cause string) {
	writeJSON(w, http.StatusUnprocessableEntity,
		model.ErrorResponse{Error: model.ErrInvalid, Message: message, Cause: cause})
}

// settingUp reports whether the own certificate is being set up, or its setup
// page is open. That page is not encrypted, so someone on the network could show
// a false one and collect what is typed (spec 38.1). The picture opens the
// encrypted address itself.
func (a *admin) settingUp() bool {
	if a.d.Own == nil {
		return false
	}
	view := a.d.Own.View()
	return view.State == "setup" || view.Setup != nil
}

// newOffer makes a pairing code. Its address holds the secret and is never
// logged.
func (a *admin) newOffer(w http.ResponseWriter, r *http.Request) {
	req, ok := a.offered(w, r)
	if !ok {
		return
	}
	message := a.noCode(r.Context())
	if message == "" {
		message = a.noOwnCode()
	}
	if message == "" && req.Typed && a.settingUp() {
		message = msgScanCode
	}
	if message != "" {
		noCodeFor(w, message, "")
		return
	}
	base, err := a.d.PhoneURL()
	var taken *PortError
	switch {
	case errors.Is(err, ErrNoNetwork):
		noCodeFor(w, "Connect this computer to Wi-Fi first", causeNetwork)
		return
	case errors.As(err, &taken): // the port's owner has logged it
		noCodeFor(w, taken.Message, causePort)
		return
	case err != nil:
		var detail []any
		// With the own certificate, no address goes into the log.
		if a.d.ownCurrent() == "" {
			detail = []any{"err", err}
		}
		a.log.Error("phone port not opened to the network", detail...)
		writeError(w, model.ErrFailed, "Can't listen on the network")
		return
	}
	life := auth.PairLife
	if req.Typed {
		life = auth.TypedLife
	}
	id, secret, expires := a.d.Pairing.New(req.May, life)
	// A setup may have begun since the first look. With the call in setOwn,
	// whichever of the two comes last ends the code.
	if req.Typed && a.settingUp() {
		a.d.Pairing.EndTyped()
		noCodeFor(w, msgScanCode, "")
		return
	}
	url := base + "/#p=" + id + "." + secret
	matrix, err := a.d.Platform.QRMatrix(url)
	if err != nil {
		// The error is not logged, because it could repeat the address.
		a.log.Error("pairing code not drawn")
		writeError(w, model.ErrFailed, msgNotDrawn)
		return
	}
	offer := model.PairOffer{PairID: id, URL: url, QR: qrSVG(matrix), ExpiresAt: model.Ms(expires)}
	if req.Typed {
		raw, _ := base64.RawURLEncoding.DecodeString(secret) // New has encoded it
		offer.Code = auth.Spell(raw)
		// A phone takes an address without a scheme as not encrypted.
		offer.Address = strings.TrimPrefix(base, "http://")
	}
	writeJSON(w, http.StatusOK, offer)
}

// arrivals tells the editor what phones did lately.
func (a *admin) arrivals(w http.ResponseWriter, _ *http.Request) {
	a.prune()
	writeJSON(w, http.StatusOK, model.List[recent.Arrival](a.d.Recent.Arrivals()))
}

// noCode says why no code can be shown now because of the private connection,
// or "".
func (a *admin) noCode(ctx context.Context) string {
	// Without a private connection, Tailscale is not asked.
	if a.d.Private == nil || !a.d.Private.Known() {
		return ""
	}
	switch state := a.d.Private.View(ctx).State; {
	case state == stateWorking:
		return msgChanging
	// A code for the private address is no use while nothing leads there.
	case state != stateOn && a.d.privateHost() != "":
		return msgNoPrivate
	}
	return ""
}

func (a *admin) view(d model.Device) model.DeviceView {
	return model.DeviceView{
		ID:        d.ID,
		Name:      d.Name,
		CreatedAt: d.CreatedAt,
		LastSeen:  d.LastSeen,
		Online:    a.d.Hub.Online(d.ID),
		May:       a.d.Store.May(d.ID),
	}
}

func (a *admin) device(id string) (model.Device, bool) {
	devices := a.d.Store.Devices()
	i := slices.IndexFunc(devices, func(d model.Device) bool { return d.ID == id })
	if i < 0 {
		return model.Device{}, false
	}
	return devices[i], true
}

func (a *admin) pairStatus(w http.ResponseWriter, r *http.Request) {
	status, deviceID := a.d.Pairing.Status(r.URL.Query().Get("id"))
	answer := model.PairStatus{Status: status}
	if deviceID != "" {
		if d, ok := a.device(deviceID); ok {
			view := a.view(d)
			answer.Device = &view
		} else {
			answer.Status = "expired" // the phone has been removed since
		}
	}
	writeJSON(w, http.StatusOK, answer)
}

// endOffer takes a pairing code back and answers as pairStatus does, so the
// editor learns of a phone that was quicker.
func (a *admin) endOffer(w http.ResponseWriter, r *http.Request) {
	a.d.Pairing.End(r.URL.Query().Get("id"))
	a.pairStatus(w, r)
}

func (a *admin) listDevices(w http.ResponseWriter, _ *http.Request) {
	views := model.List[model.DeviceView]{}
	for _, d := range a.d.Store.Devices() {
		views = append(views, a.view(d))
	}
	writeJSON(w, http.StatusOK, views)
}

var errNoPhone = &apiError{model.ErrNotFound, "No such phone"}

// updateDevice renames a phone or changes what it may do, one of the two.
func (a *admin) updateDevice(w http.ResponseWriter, r *http.Request, id string) {
	var req model.DeviceUpdate
	if !a.read(w, r, &req) {
		return
	}
	switch {
	case (req.Name == nil) == (req.May == nil), req.May != nil && !model.ValidMay(*req.May):
		writeError(w, model.ErrInvalid, msgBadRequest)
	case req.Name != nil:
		a.answer(w, done, a.rename(id, *req.Name))
	default:
		a.answer(w, done, a.setMay(id, *req.May))
	}
}

func (a *admin) rename(id, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	found, err := a.d.Store.RenameDevice(id, name)
	if err == nil && !found {
		return errNoPhone
	}
	return err
}

// setMay changes what a phone may do and then closes its streams, so that it
// connects again and is told.
func (a *admin) setMay(id string, may model.List[string]) error {
	found, err := a.d.Store.SetDeviceMay(id, may)
	switch {
	case err != nil:
		return err
	case !found:
		return errNoPhone
	}
	a.d.Hub.Kick(id)
	return nil
}

func (a *admin) deleteDevice(w http.ResponseWriter, id string) {
	a.answer(w, done, a.revoke(id))
}

// revoke removes a phone and closes its streams.
func (a *admin) revoke(id string) error {
	if _, ok := a.device(id); !ok {
		return errNoPhone
	}
	if err := a.d.Store.DeleteDevice(id); err != nil {
		return err
	}
	a.d.Hub.Kick(id)
	a.d.pushChanged() // its registration went with it
	a.forgetHelp()    // an answer given again would still have its lines
	a.log.Info("phone removed", "device", id)
	return nil
}

func (a *admin) macroRun(w http.ResponseWriter, r *http.Request) {
	var req model.MacroRunRequest
	if !a.read(w, r, &req) {
		return
	}
	config, _ := a.d.Store.Config()
	i := slices.IndexFunc(config.Macros, func(m model.Macro) bool { return m.ID == req.MacroID })
	if i < 0 {
		writeError(w, model.ErrNotFound, "No such macro")
		return
	}
	if config.Macros[i].Off {
		writeError(w, actions.ErrOff.Code, actions.ErrOff.Message)
		return
	}
	id, err := a.d.Macros.Start(config.Macros[i], config.Projects)
	switch {
	case errors.Is(err, macro.ErrBusy):
		writeJSON(w, http.StatusOK, model.ActionResponse{Status: "busy"})
	case errors.Is(err, macro.ErrTooMany):
		writeError(w, model.ErrFailed, macro.ErrTooMany.Error())
	default:
		a.answer(w, model.ActionResponse{Status: "started", RunID: id}, err)
	}
}

func (a *admin) macroCancel(w http.ResponseWriter, r *http.Request) {
	var req model.AdminCancel
	if !a.read(w, r, &req) {
		return
	}
	a.answer(w, done, cancelRun(a.d, req.RunID))
}

func (a *admin) macroStatus(w http.ResponseWriter, r *http.Request) {
	view, found := a.d.Macros.Detail(r.URL.Query().Get("id"))
	if !found {
		writeError(w, model.ErrNotFound, msgNoRun)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// settingsPath answers 409 itself if there is no settings file for the scope.
func (a *admin) settingsPath(w http.ResponseWriter, scope, dir string) (string, bool) {
	path, err := a.d.SettingsPath(scope, dir)
	if err == nil {
		return path, true
	}
	// The texts of SettingsPath are written for the page; those of the file
	// system are not.
	var fileError *fs.PathError
	message := sentence(err.Error())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		message = "Folder not found"
	case errors.As(err, &fileError):
		a.log.Error("settings path", "err", err)
		message = msgSomething
	}
	writeError(w, model.ErrConflict, message)
	return "", false
}

// adminPort is the port hooks have to call: the one the editor is talking to.
func adminPort(r *http.Request) int {
	local, _ := localAddr(r) // the Host check has passed, so there is one
	return int(local.Port())
}

func (a *admin) cli() *claudecli.CLI {
	if a.d.CLI == nil {
		return nil
	}
	return a.d.CLI()
}

func (a *admin) claudeStatus(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	path, ok := a.settingsPath(w, query.Get("scope"), query.Get("dir"))
	if !ok {
		return
	}
	installed, foreign, err := claudecli.Status(path, adminPort(r))
	if err != nil {
		a.answer(w, nil, err)
		return
	}
	follows, err := claudecli.HasFollow(path, adminPort(r))
	if err != nil {
		a.answer(w, nil, err)
		return
	}
	config, _ := a.d.Store.Config()
	status := model.ClaudeStatus{
		Follow:    follows,
		Installed: installed,
		Foreign:   model.List[string](foreign),
		Policy:    a.policy(r.Context(), path),
		Hold:      config.Settings.Claude.Hold,
	}
	if cli := a.cli(); cli != nil && cli.Bin() != "" {
		status.Found = true
		version, err := cli.Version(r.Context())
		if err != nil {
			a.log.Warn("Claude Code version not read", "err", err)
		}
		status.Version = version
	}
	writeJSON(w, http.StatusOK, status)
}

// claudePlan shows what turning Claude on would write, and keeps it, so that
// install writes exactly that.
func (a *admin) claudePlan(w http.ResponseWriter, r *http.Request) {
	var req model.ClaudeScope
	if !a.read(w, r, &req) {
		return
	}
	path, ok := a.settingsPath(w, req.Scope, req.Dir)
	if !ok {
		return
	}
	// The waiting hook is only shown, and so written, for a Claude Code that
	// knows it. Planned without it, one that is there goes.
	if req.Follow && !a.followKnown(r.Context()) {
		writeError(w, model.ErrConflict, msgOldClaude)
		return
	}
	p, err := claudecli.PlanHooks(path, a.d.Store.HookHeaderPath(), adminPort(r), req.Follow)
	if err != nil {
		a.answer(w, nil, err)
		return
	}
	writeJSON(w, http.StatusOK, a.keep(claude.Source, p))
}

// keep remembers a plan for the agent source and returns what the editor shows
// of it.
func (a *admin) keep(source string, p hookfile.Plan) model.ClaudePlan {
	id := a.remember(source, p)
	return model.ClaudePlan{ID: id, Path: p.Path, Added: model.List[string](p.Added), After: string(p.After)}
}

// remember keeps a plan for source and returns the ID it is installed by.
func (a *admin) remember(source string, p hookfile.Plan) string {
	id := model.NewID("pl")
	a.mu.Lock()
	defer a.mu.Unlock()
	a.plans = append(a.plans, plan{id, source, p})
	if len(a.plans) > maxPlans {
		a.plans = slices.Delete(a.plans, 0, len(a.plans)-maxPlans)
	}
	return id
}

// planned returns the plan that was shown under id for source. It
// answers 409 itself if there is none.
func (a *admin) planned(w http.ResponseWriter, source, id string) (hookfile.Plan, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(a.plans, func(p plan) bool { return p.id == id && p.source == source })
	if i < 0 {
		writeError(w, model.ErrConflict, "This is out of date. Show it again.")
		return hookfile.Plan{}, false
	}
	return a.plans[i].p, true
}

func (a *admin) claudeInstall(w http.ResponseWriter, r *http.Request) {
	var req model.InstallRequest
	if !a.read(w, r, &req) {
		return
	}
	p, ok := a.planned(w, claude.Source, req.PlanID)
	if !ok {
		return
	}
	backup, err := claudecli.Install(p)
	a.answer(w, model.InstallResponse{Backup: backup}, err)
}

func (a *admin) claudeUninstall(w http.ResponseWriter, r *http.Request) {
	var req model.ClaudeScope
	if !a.read(w, r, &req) {
		return
	}
	path, ok := a.settingsPath(w, req.Scope, req.Dir)
	if !ok {
		return
	}
	removed, err := claudecli.Uninstall(path, adminPort(r))
	a.answer(w, model.UninstallResponse{Removed: removed}, err)
}

func (a *admin) systemInfo() model.SystemInfo {
	addresses := model.List[string]{}
	for _, addr := range a.hosts.addrs.get() {
		addresses = append(addresses, addr.String())
	}
	if name := a.d.Platform.Hostname(); name != "" {
		addresses = append(addresses, name)
	}
	return model.SystemInfo{
		Login:     a.d.Platform.LoginItem(),
		Addresses: addresses,
		Version:   brand.Version,
		Private:   a.d.Private != nil && a.d.Private.Known(),
		Own:       a.d.Own != nil && a.d.Own.Known(),
	}
}

func (a *admin) getSystem(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.systemInfo())
}

func (a *admin) putSystem(w http.ResponseWriter, r *http.Request) {
	var req model.SystemUpdate
	if !a.read(w, r, &req) {
		return
	}
	if err := a.d.Platform.SetLoginItem(req.Login); err != nil {
		a.log.Error("login item not set", "err", err)
		writeError(w, model.ErrFailed, msgSomething)
		return
	}
	writeJSON(w, http.StatusOK, a.systemInfo())
}

// release hands every held approval back to the computer.
func (a *admin) release(w http.ResponseWriter, _ *http.Request) {
	a.d.Broker.ReleaseAll()
	writeJSON(w, http.StatusOK, done)
}

// quit answers first, because quitting closes this server.
func (a *admin) quit(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, done)
	// A writer that cannot be flushed sends the answer when this returns.
	_ = http.NewResponseController(w).Flush()
	if a.d.Quit != nil {
		a.d.Quit()
	}
}
