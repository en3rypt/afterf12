package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"deck/internal/auth"
	"deck/internal/brand"
	"deck/internal/model"
	"deck/internal/platform/fake"
	"deck/internal/recent"
)

//go:embed static
var static embed.FS

const (
	maxAdminBody = 1 << 20
	pairAfter    = 5 * time.Second

	// The mock's name in a tailnet that does not exist.
	privateAddress = "https://macbook.example-tailnet.ts.net:47802"
	// The name of a computer that was renamed, with -cause renamed.
	privateRenamed = "studio.example-tailnet.ts.net"
	// How long a switch of the private connection takes.
	switchTime = 2 * time.Second
	// The program's message while it is off and its rule is still there.
	msgRuleLeft = "Tailscale still has the rule. To remove it, run: tailscale serve --https=47802 off"
)

// The values of -private. "left" is off with our rule still there; "working" is
// a switch that never ends.
var privateStates = []string{"ready", "missing", "stopped", "nohttps", "busy", "on", "broken", "working", "left"}

var hookEvents = []string{
	"PermissionRequest", "PreToolUse", "PostToolUse", "PostToolUseFailure", "UserPromptSubmit",
	"Stop", "StopFailure", "Interrupt", "SessionStart", "Notification", "SessionEnd",
}

const sampleSettings = `{
  "hooks": {
    "PermissionRequest": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl … ; exit 0",
            "timeout": 600
          }
        ]
      }
    ]
  }
}
`

// sampleFollowSettings is what a plan with the waiting hook shows.
const sampleFollowSettings = `{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/usr/bin/curl … ; exit 0",
            "timeout": 5
          }
        ]
      },
      {
        "hooks": [
          {
            "type": "command",
            "command": "deck_out=$(/usr/bin/curl … /hook/v1/follow) || exit 0; … exit 2",
            "timeout": 28800,
            "asyncRewake": true
          }
        ]
      }
    ]
  }
}
`

func (m *mock) adminHandler() http.Handler {
	mux := http.NewServeMux()
	m.pageRoutes(mux, "admin")
	mux.HandleFunc("GET /signing.html", embedded("static/signing.html"))
	mux.HandleFunc("GET /signing.js", embedded("static/signing.js"))
	mux.HandleFunc("POST /mock/sign-check", signCheck)

	mux.HandleFunc("POST /admin/login", action(maxAdminBody, m.loginCode))
	mux.HandleFunc("GET /admin/config", m.getConfig)
	mux.HandleFunc("PUT /admin/config", action(maxAdminBody, m.putConfig))
	mux.HandleFunc("GET /admin/apps", apps)
	mux.HandleFunc("GET /admin/path", pathInfo)
	mux.HandleFunc("POST /admin/pair", delayed(m.newOffer))
	mux.HandleFunc("GET /admin/pair", m.pairStatus)
	mux.HandleFunc("DELETE /admin/pair", m.endOffer)
	mux.HandleFunc("GET /admin/devices", m.listDevices)
	mux.HandleFunc("GET /admin/arrivals", m.arrivals)
	mux.HandleFunc("GET /admin/help", m.getHelp)
	mux.HandleFunc("PATCH /admin/devices/{id}", action(maxAdminBody, m.updateDevice))
	mux.HandleFunc("DELETE /admin/devices/{id}", delayed(m.deleteDevice))
	mux.HandleFunc("POST /admin/script/test", action(maxAdminBody, m.testScript))
	mux.HandleFunc("POST /admin/macro/run", action(maxAdminBody, m.macroRun))
	mux.HandleFunc("POST /admin/macro/cancel", action(maxAdminBody, m.macroCancel))
	mux.HandleFunc("GET /admin/macro/run", m.macroStatus)
	mux.HandleFunc("POST /admin/template/export", action(maxAdminBody, m.templateExport))
	mux.HandleFunc("POST /admin/template/read", action(maxTemplateBody, m.templateRead))
	mux.HandleFunc("GET /admin/style", styleLooks)
	mux.HandleFunc("POST /admin/style/resolve", action(maxAdminBody, styleResolve))
	mux.HandleFunc("POST /admin/style/export", action(maxAdminBody, styleExport))
	mux.HandleFunc("POST /admin/style/read", action(maxTemplateBody, styleRead))
	mux.HandleFunc("GET /admin/claude", m.claudeStatus)
	mux.HandleFunc("POST /admin/claude/plan", action(maxAdminBody, m.claudePlan))
	mux.HandleFunc("POST /admin/claude/install", action(maxAdminBody, m.claudeInstall))
	mux.HandleFunc("POST /admin/claude/uninstall", delayed(m.claudeUninstall))
	mux.HandleFunc("GET /admin/codex", m.codexStatus)
	mux.HandleFunc("POST /admin/codex/plan", delayed(m.codexPlan))
	mux.HandleFunc("POST /admin/codex/install", action(maxAdminBody, m.codexInstall))
	mux.HandleFunc("POST /admin/codex/uninstall", delayed(m.codexUninstall))
	mux.HandleFunc("GET /admin/git", m.gitStatus)
	mux.HandleFunc("GET /admin/usage", m.usageStatus)
	mux.HandleFunc("POST /admin/usage/plan", delayed(m.usagePlan))
	mux.HandleFunc("POST /admin/usage/install", action(maxAdminBody, m.usageInstall))
	mux.HandleFunc("POST /admin/usage/uninstall", delayed(m.usageUninstall))
	mux.HandleFunc("GET /admin/push", m.listPush)
	mux.HandleFunc("POST /admin/push/test", action(maxAdminBody, m.editorTest))
	mux.HandleFunc("GET /admin/input", m.getInput)
	mux.HandleFunc("POST /admin/input/ask", delayed(m.askInput))
	mux.HandleFunc("GET /admin/system", m.getSystem)
	mux.HandleFunc("PUT /admin/system", action(maxAdminBody, m.putSystem))
	mux.HandleFunc("GET /admin/private", m.getPrivate)
	mux.HandleFunc("POST /admin/private", action(maxAdminBody, m.putPrivate))
	mux.HandleFunc("GET /admin/own", m.getOwn)
	mux.HandleFunc("POST /admin/own", action(maxAdminBody, m.postOwn))
	// The mock holds no approval of Claude's and does not quit.
	answer := delayed(func(http.ResponseWriter, *http.Request) reply { return done })
	mux.HandleFunc("POST /admin/release", answer)
	mux.HandleFunc("POST /admin/quit", answer)
	mux.HandleFunc("POST /admin/log/open", answer) // the mock opens nothing
	mux.HandleFunc("GET /admin/history", m.getHistory)
	mux.HandleFunc("GET /admin/history/page", m.historyPage)
	mux.HandleFunc("POST /admin/history/back", action(maxAdminBody, m.historyBack))
	mux.HandleFunc("DELETE /admin/history", delayed(m.forgetHistory))
	mux.HandleFunc("GET /admin/backup", m.getBackup)
	mux.HandleFunc("POST /admin/backup/read", action(maxTemplateBody, m.readBackup))
	mux.HandleFunc("POST /admin/backup/restore", action(maxTemplateBody, m.restoreBackup))
	mux.HandleFunc("POST /admin/reset", action(maxAdminBody, m.resetDeck))
	mux.HandleFunc("POST /admin/choose", delayed(m.choose))
	return withHeaders(m.adminGate(mux))
}

// delayed answers an action that needs no body.
func delayed(handle func(http.ResponseWriter, *http.Request) reply) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if wait(r) {
			write(w, handle(w, r))
		}
	}
}

func embedded(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := static.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		serveBytes(w, r, path.Ext(name), data)
	}
}

// signedRequest is one case of signing.html: what the page signed and what it
// got.
type signedRequest struct {
	Secret   string `json:"secret"`
	DeviceID string `json:"deviceId"`
	Pairing  bool   `json:"pairing"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Body     string `json:"body"`
	TS       int64  `json:"ts"`
	Nonce    string `json:"nonce"`
	Key      string `json:"key"`
	Header   string `json:"header"`
}

type signResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// signCheck works out the key and header of section 3.4 again and compares
// them with the page's. It logs no values.
func signCheck(w http.ResponseWriter, r *http.Request) {
	var req signedRequest
	err := readBody(w, r, maxAdminBody, &req)
	secret, secretErr := base64.RawURLEncoding.DecodeString(req.Secret)
	if errors.Join(err, secretErr) != nil {
		write(w, fail(model.ErrInvalid, "The request body is not valid"))
		return
	}
	sum := func(key []byte, message string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(message))
		return h.Sum(nil)
	}
	key := secret // pairing signs with the secret itself
	if !req.Pairing {
		key = sum(secret, "deck-device-v1\n"+req.DeviceID)
	}
	bodyHash := sha256.Sum256([]byte(req.Body))
	message := fmt.Sprintf("v1\n%s\n%s\n%d\n%s\n%x", req.Method, req.Path, req.TS, req.Nonce, bodyHash)
	header := fmt.Sprintf("v1 %s %d %s %s", req.DeviceID, req.TS, req.Nonce, hex.EncodeToString(sum(key, message)))

	result := signResult{OK: true}
	switch {
	case req.Key != base64.RawURLEncoding.EncodeToString(key):
		result = signResult{Message: "key differs"}
	case req.Header != header:
		result = signResult{Message: "header differs"}
	}
	writeJSON(w, http.StatusOK, result)
}

func (m *mock) getConfig(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	config := m.config // replaced as a whole on save, never changed in place
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, config)
}

func invalidConfig(where, message string) reply {
	return reply{http.StatusUnprocessableEntity,
		model.ErrorResponse{Error: model.ErrInvalid, Message: message, Path: where}}
}

func (m *mock) putConfig(r *http.Request, req model.ConfigEnvelope) reply {
	if no, failed := m.writeFails(r); failed {
		return no
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.Rev != m.config.Rev {
		return fail(model.ErrConflict, "Changed in another window")
	}
	for i, profile := range req.Config.Profiles {
		if profile.Name == "" {
			return invalidConfig(fmt.Sprintf("profiles[%d].name", i), "Enter a name")
		}
	}
	if no, bad := badKeys(req.Config); bad {
		return no
	}
	for i, macro := range req.Config.Macros {
		for j, step := range macro.Steps {
			if step.Type == model.StepShell && step.Script == "" {
				return invalidConfig(fmt.Sprintf("macros[%d].steps[%d].script", i, j), "Enter a script")
			}
		}
	}
	if where, message := reasonProblem(req.Config.Reasons); message != "" {
		return invalidConfig(where, message)
	}
	if no, refused := m.refused(req.Config); refused {
		return no
	}
	return ok(model.RevResponse{Rev: m.replace(req.Config, "")})
}

func apps(w http.ResponseWriter, _ *http.Request) {
	system := fake.New()
	installed, err := system.InstalledApps()
	pinned, pinnedErr := system.PinnedApps()
	if err := errors.Join(err, pinnedErr); err != nil {
		write(w, fail(model.ErrFailed, "The apps could not be listed"))
		return
	}
	var views model.List[model.AppView]
	for _, a := range installed {
		views = append(views, model.AppView{
			ID:     a.ID,
			Name:   a.Name,
			Icon:   "/icon/" + fake.Slug(a.Name) + ".png",
			Pinned: slices.Contains(pinned, a),
		})
	}
	writeJSON(w, http.StatusOK, views)
}

func pathInfo(w http.ResponseWriter, r *http.Request) {
	info, err := os.Stat(r.URL.Query().Get("p"))
	writeJSON(w, http.StatusOK, model.PathInfo{Exists: err == nil, Dir: err == nil && info.IsDir()})
}

// noCode answers that there is no code for a phone, and why.
func noCode(message, cause string) reply {
	return reply{http.StatusUnprocessableEntity,
		model.ErrorResponse{Error: model.ErrInvalid, Message: message, Cause: cause}}
}

// newOffer takes what the phone may do, and whether the code is to be typed, as
// the body. An empty body means that the phone may do nothing beyond looking.
func (m *mock) newOffer(w http.ResponseWriter, r *http.Request) reply {
	var req model.PairOfferRequest
	switch err := readBody(w, r, maxAdminBody, &req); {
	case errors.Is(err, io.EOF):
		req.May = model.List[string]{}
	case err != nil || !model.ValidMay(req.May):
		return fail(model.ErrInvalid, "The request body is not valid")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch m.pairStart {
	case "nonetwork":
		return noCode("Connect this computer to Wi-Fi first", "network")
	case "port":
		return noCode(fmt.Sprintf("Port %d is in use", m.config.Config.Settings.Port), "port")
	}
	base := fmt.Sprintf("http://192.168.0.10:%d", m.config.Config.Settings.Port)
	switch m.own.state {
	case "on":
		base = ownAddress
	case "moved", "ended", "broken":
		return noCode(ownNoCode[m.own.state], "")
	}
	life := auth.PairLife
	if req.Typed {
		if m.own.state == "setup" || m.setupOpen() {
			return noCode("Scan the code while the certificate is being set up", "")
		}
		life = auth.TypedLife
	}
	// The ID of a code that is typed follows from its secret, as in the program,
	// so that the mock's phone page can pair with it. A picture holds its ID, so
	// there the mock keeps the form of its other IDs, which a recording of the
	// editor's requests can tell apart.
	id, secret, expires := model.NewID("p"), model.NewToken(16), m.now().Add(life)
	if req.Typed {
		id, secret, expires = auth.NewPairing(nil).New(req.May, life)
	}
	url := base + "/#p=" + id + "." + secret
	matrix, err := fake.New().QRMatrix(url)
	if err != nil {
		return fail(model.ErrFailed, "The code could not be drawn")
	}
	m.offers[id] = &offer{created: m.now(), life: life, may: req.May, ended: m.pairStart == "expired"}
	shown := model.PairOffer{PairID: id, URL: url, QR: qrSVG(matrix), ExpiresAt: model.Ms(expires)}
	if req.Typed {
		raw, _ := base64.RawURLEncoding.DecodeString(secret) // New has encoded it
		shown.Code, shown.Address = auth.Spell(raw), strings.TrimPrefix(base, "http://")
	}
	return ok(shown)
}

// arrivals tells what phones did lately.
func (m *mock) arrivals(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	list := m.arrivalList()
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, list)
}

// arrivalList is what -help says was seen, or else what -arrivals says a phone
// did, a moment ago. The caller holds the lock.
func (m *mock) arrivalList() model.List[recent.Arrival] {
	list := model.List[recent.Arrival]{}
	if m.helpSeen.arrivals != nil {
		return append(list, m.helpSeen.arrivals...)
	}
	if m.arrivalsStart != "none" {
		at := m.now().Add(-20 * time.Second)
		a := recent.Arrival{At: model.Ms(at), What: m.arrivalsStart}
		switch m.arrivalsStart {
		case recent.Expired:
			a.Made = model.Ms(at.Add(-3 * time.Minute))
		case recent.Used:
			a.Made = model.Ms(at.Add(-time.Minute))
		}
		list = append(list, a)
	}
	return list
}

// helpPage is what the check of the page for phones would find with the flags of
// the connection. The caller holds the lock.
func (m *mock) helpPage() model.HelpPage {
	switch {
	case m.pairStart == "nonetwork":
		return model.HelpPage{Message: "Connect this computer to Wi-Fi first"}
	case m.pairStart == "port":
		return model.HelpPage{Message: "Port 47800 is in use", Cause: "port"}
	case len(m.devices) == 0 && len(m.offers) == 0:
		return model.HelpPage{Message: "The page opens when a code is shown", Cause: "closed"}
	case m.private == "broken":
		return model.HelpPage{Message: "The page didn't answer"}
	case m.own.state == "ended":
		return model.HelpPage{Message: "The certificate wasn't accepted"}
	case m.own.state == "moved" || m.own.state == "broken":
		return model.HelpPage{}
	}
	return model.HelpPage{OK: true}
}

// getHelp is GET /admin/help. The program makes it anew at most once a second;
// the mock each time.
func (m *mock) getHelp(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	view := model.HelpView{
		Now:      model.Ms(m.now()),
		Network:  model.HelpNetwork{OK: true, Address: "192.168.0.10"},
		Page:     m.helpPage(),
		Arrivals: m.arrivalList(),
		Presses:  append(model.List[recent.Press](m.recent.Presses()), m.helpSeen.presses...),
		Asked:    model.List[recent.Asked](m.helpSeen.asked),
	}
	if m.pairStart == "nonetwork" {
		view.Network = model.HelpNetwork{}
	}
	for _, d := range m.devices {
		phone := model.HelpPhone{Device: d.ID, Online: d.Online}
		if d.Online {
			shown, _ := m.recent.Phone(d.ID)
			phone.Profile, phone.Pinned = shown.Profile, shown.Pinned
		} else if d.ID == pairedPhone {
			phone.Left = m.helpSeen.left
		}
		view.Phones = append(view.Phones, phone)
	}
	// A removed phone has no line.
	gone := func(device string) bool { return device != "" && m.findDevice(device) < 0 }
	view.Arrivals = slices.DeleteFunc(view.Arrivals, func(a recent.Arrival) bool { return gone(a.Device) })
	view.Presses = slices.DeleteFunc(view.Presses, func(p recent.Press) bool { return gone(p.Device) })
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, view)
}

// qrSVG draws black modules on a white square with a 4-module quiet zone.
func qrSVG(matrix [][]bool) string {
	size := len(matrix) + 8
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, size, size)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, size, size)
	for y, row := range matrix {
		for x, dark := range row {
			if dark {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

func (m *mock) pairStatus(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.offers[r.URL.Query().Get("id")]
	if o == nil {
		write(w, fail(model.ErrNotFound, "No such code"))
		return
	}
	status := model.PairStatus{Status: "waiting"}
	switch age := m.now().Sub(o.created); {
	case o.ended || age >= o.life:
		status.Status = "expired"
	case age >= pairAfter:
		if o.device == nil {
			now := model.Ms(m.now())
			device := model.DeviceView{ID: model.NewID("d"), Name: "iPhone", CreatedAt: now, LastSeen: now, Online: true, May: o.may}
			m.devices = append(m.devices, device)
			o.device = &device
		}
		status.Status, status.Device = "paired", o.device
	}
	writeJSON(w, http.StatusOK, status)
}

// endOffer ends a code that the editor takes back, and answers as pairStatus
// does. The mock's phone uses a code pairAfter after it was made, so an older
// one is paired: the phone was quicker.
func (m *mock) endOffer(w http.ResponseWriter, r *http.Request) {
	if !wait(r) {
		return
	}
	m.mu.Lock()
	if o := m.offers[r.URL.Query().Get("id")]; o != nil && o.device == nil && m.now().Sub(o.created) < pairAfter {
		o.ended = true
	}
	m.mu.Unlock()
	m.pairStatus(w, r)
}

func (m *mock) listDevices(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	devices := model.List[model.DeviceView](slices.Clone(m.devices))
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, devices)
}

func (m *mock) findDevice(id string) int {
	return slices.IndexFunc(m.devices, func(d model.DeviceView) bool { return d.ID == id })
}

// updateDevice renames a phone or changes what it may do. A change of rights
// ends the phone's streams, even if nothing changed.
func (m *mock) updateDevice(r *http.Request, req model.DeviceUpdate) reply {
	switch {
	case (req.Name == nil) == (req.May == nil), req.May != nil && !model.ValidMay(*req.May):
		return fail(model.ErrInvalid, "The request body is not valid")
	case req.Name != nil && *req.Name == "":
		return fail(model.ErrInvalid, "Enter a name")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.findDevice(r.PathValue("id"))
	if i < 0 {
		return fail(model.ErrNotFound, "No such phone")
	}
	if req.Name != nil {
		m.devices[i].Name = *req.Name
		return done
	}
	m.devices[i].May = *req.May
	m.closeStreams(m.devices[i].ID)
	return done
}

func (m *mock) deleteDevice(_ http.ResponseWriter, r *http.Request) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.findDevice(r.PathValue("id"))
	if i < 0 {
		return fail(model.ErrNotFound, "No such phone")
	}
	m.dropPush(m.devices[i].ID)
	m.devices = slices.Delete(m.devices, i, i+1)
	return done
}

func (m *mock) macroRun(_ *http.Request, req model.MacroRunRequest) reply {
	return m.startRun(req.MacroID)
}

func (m *mock) macroCancel(_ *http.Request, req model.AdminCancel) reply {
	return m.cancelRun(req.RunID)
}

func (m *mock) macroStatus(w http.ResponseWriter, r *http.Request) {
	view, found := m.runView(r.URL.Query().Get("id"))
	if !found {
		write(w, fail(model.ErrNotFound, "No such run"))
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (m *mock) claudeStatus(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	status := model.ClaudeStatus{
		Found:     true,
		Version:   "2.1.358",
		Installed: m.installed,
		Follow:    m.installed && m.followHook,
		Foreign:   model.List[string]{"Logi Options+"},
		Policy:    m.policy,
		Hold:      m.config.Config.Settings.Claude.Hold,
	}
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, status)
}

// claudePlan only names a settings file; the mock never touches one.
func (m *mock) claudePlan(_ *http.Request, req model.ClaudeScope) reply {
	var settings string
	switch {
	case req.Scope == "user":
		settings = "~/.claude/settings.json"
	case req.Scope == "project" && req.Dir != "":
		settings = strings.TrimSuffix(req.Dir, "/") + "/.claude/settings.local.json"
	default:
		return fail(model.ErrInvalid, "Choose where to turn Claude on")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id := model.NewID("plan")
	m.plans[id], m.followPlans[id] = settings, req.Follow
	after := sampleSettings
	if req.Follow {
		after = sampleFollowSettings
	}
	return ok(model.ClaudePlan{ID: id, Path: settings, Added: hookEvents, After: after})
}

func (m *mock) claudeInstall(_ *http.Request, req model.InstallRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	settings, found := m.plans[req.PlanID]
	if !found {
		return fail(model.ErrConflict, "This is out of date. Show it again.")
	}
	m.installed, m.followHook = true, m.followPlans[req.PlanID]
	return ok(model.InstallResponse{Backup: settings + ".bak"})
}

// claudeUninstall takes the scope as an optional body.
func (m *mock) claudeUninstall(w http.ResponseWriter, r *http.Request) reply {
	var scope model.ClaudeScope
	if err := readBody(w, r, maxAdminBody, &scope); err != nil && !errors.Is(err, io.EOF) {
		return fail(model.ErrInvalid, "The request body is not valid")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	removed := len(hookEvents)
	if m.followHook {
		removed++ // the waiting hook
	}
	m.installed, m.followHook = false, false
	return ok(model.UninstallResponse{Removed: removed})
}

// systemInfo describes the mock. The caller holds the lock.
func (m *mock) systemInfo() model.SystemInfo {
	return model.SystemInfo{
		Login:     m.login,
		Addresses: model.List[string]{"192.168.0.10", "macbook.local"},
		Version:   brand.Version,
		Private:   m.privateKnown(),
		Own:       m.ownKnown(),
	}
}

func (m *mock) getSystem(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	info := m.systemInfo()
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, info)
}

func (m *mock) putSystem(_ *http.Request, req model.SystemUpdate) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.login = req.Login
	return ok(m.systemInfo())
}

// choose answers as the window for choosing a folder would end, as -choose says.
// The mock shows none.
func (m *mock) choose(_ http.ResponseWriter, r *http.Request) reply {
	if m.chooseStart == "busy" || !m.choosing.CompareAndSwap(false, true) {
		return fail(model.ErrConflict, "A folder is being chosen already")
	}
	defer m.choosing.Store(false)
	switch m.chooseStart {
	case "unsupported":
		return reply{http.StatusNotImplemented, model.ErrorResponse{
			Error: model.ErrUnsupported, Message: "A folder can't be chosen on this computer"}}
	case "gaveup":
		return ok(model.ChosenFolder{})
	case "slow":
		select {
		case <-time.After(m.safeStart.slow):
		case <-r.Context().Done():
		}
	}
	return ok(model.ChosenFolder{Path: "~/Work/web"})
}

// privateOn reports whether the private connection is on, reachable or not. The
// caller holds the lock.
func (m *mock) privateOn() bool { return m.private == "on" || m.private == "broken" }

// privateKnown reports whether the connection is on, being switched, or a rule
// is left. The caller holds the lock.
func (m *mock) privateKnown() bool {
	return m.privateOn() || m.switching || m.private == "working" || m.private == "left"
}

// privateView describes the private connection. The caller holds the lock.
func (m *mock) privateView() model.PrivateView {
	view := model.PrivateView{
		On:      m.privateOn(),
		State:   m.private,
		Command: fmt.Sprintf("tailscale serve --bg --https=47802 http://127.0.0.1:%d", m.config.Config.Settings.Port),
	}
	if m.switching {
		view.State = "working"
		return view
	}
	if m.private == "left" {
		view.State, view.Message, view.Left = "ready", msgRuleLeft, true
	}
	if view.State == "broken" {
		view.Cause = m.causeStart
		if view.Cause == "renamed" {
			view.Name = privateRenamed
		}
	}
	// The plan names the address before it is turned on.
	if view.On || view.State == "ready" {
		view.Address = privateAddress
	}
	return view
}

func (m *mock) getPrivate(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	view := m.privateView()
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, view)
}

// putPrivate only changes the state: the mock runs no command. As in the
// program, the answer is "working" and the new state comes later.
func (m *mock) putPrivate(_ *http.Request, req model.PrivateRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.switching && m.private != "working" {
		m.switching = true
		gen := m.gen
		time.AfterFunc(m.switchTime, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if gen == m.gen {
				m.switchPrivate(req.On)
			}
		})
	}
	return ok(m.privateView())
}

// switchPrivate ends a switch. As in the program, switching removes the paired
// phones; a repair does not. The caller holds the lock.
func (m *mock) switchPrivate(on bool) {
	m.switching = false
	switch {
	case on && (m.private == "ready" || m.private == "left"):
		m.private, m.devices, m.push.phones = "on", nil, nil
	case on && m.private == "broken":
		m.private = "on"
	case !on && m.privateOn():
		m.private, m.devices, m.push.phones = "ready", nil, nil
	case !on && m.private == "left":
		m.private = "ready"
	}
}
