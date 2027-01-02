package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"deck/internal/actions"
	agents "deck/internal/agent"
	"deck/internal/auth"
	"deck/internal/brand"
	"deck/internal/claude"
	"deck/internal/claudecli"
	"deck/internal/codex"
	"deck/internal/follow"
	"deck/internal/httpd"
	"deck/internal/hub"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/native"
	"deck/internal/platform"
	"deck/internal/platform/fake"
	"deck/internal/recent"
	"deck/internal/repo"
	"deck/internal/script"
	"deck/internal/sessions"
	"deck/internal/store"
	"deck/internal/tailnet"
	"deck/internal/talk"
	"deck/internal/usage"
	"deck/web"
)

const allAddresses = "0.0.0.0"

// shutdownWait is how long requests get to finish when the program stops. Tests
// lengthen it.
var shutdownWait = time.Second

// app is the running program.
type app struct {
	opts   options
	log    *slog.Logger
	ctx    context.Context // ends when the program is to stop
	quit   func()          // ends it: the menu's Quit and the editor's
	stdout io.Writer
	outMu  sync.Mutex

	home, path   string
	adminPort    int // the port the editor is really served on
	settingsPath func(scope, dir string) (string, error)

	store    *store.Store
	platform platform.Platform
	hub      *hub.Hub
	table    *sessions.Table
	broker   *agents.Broker
	recent   *recent.Log // what phones and agents did lately, for the editor's help
	macros   *macro.Engine
	admin    *auth.Admin
	icons    *httpd.Icons
	repos    *repo.Watcher // of the sessions' repositories
	git      atomic.Pointer[model.GitSettings]
	projects atomic.Pointer[[]projectDir] // the folders of the user's projects

	follow *follow.Waiters // the sessions that wait for a stored prompt

	scripts *script.Runner // of the script keys
	tests   scriptTests    // of a script in the editor

	usage *usage.Table // the limits of the agents' plans
	talk  *talk.Log    // the conversations of the sessions
	// The two switches of the latest configuration that usage and talk follow.
	codexLimits, keepTalk atomic.Bool

	// inputOn is the switch for keys that type and press shortcuts. The platform
	// reads it before every key.
	inputOn atomic.Bool
	// inputNotes is where the fake platform notes what would be sent, the file of
	// -input-file, or nil.
	inputNotes io.Writer

	menu    *menu
	poller  *poller
	phone   *phonePort
	private *privateConn
	own     *ownConn
	notify  *notifier    // of locked phones
	server  *http.Server // the admin server
	changed chan struct{}
	workers sync.WaitGroup

	installed atomic.Bool // our hooks are in the user's Claude settings
	hooked    atomic.Bool // a hook event of Claude's has arrived since the start

	layoutMu  sync.Mutex
	layoutRev int

	awakeMu         sync.Mutex
	phones, pending bool // a phone is connected; an approval is pending
	notifying       bool // a locked phone may have to be told soon
	awake           bool

	pushOn atomic.Bool // the switch of the notifications in the latest configuration

	// roster reads Claude's roster; tests give a stand-in.
	roster func(context.Context) ([]claudecli.Entry, error)
	// pushClient makes the requests to push services, nil for the usual one.
	// Tests give a stand-in that needs no network.
	pushClient *http.Client

	streams int // open streams; used by the hub's callback only

	tailscale    *tailnet.CLI // the Tailscale command in use, or nil
	tailscaleBin string       // where it is
}

// run is the program. It returns the exit code. On macOS it must be called on
// the main goroutine, unless -fake is given.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opts, err := parseFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if opts.version {
		fmt.Fprintln(stdout, brand.Name, brand.Version)
		return 0
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "%s: %v\n", brand.ID, err)
		return 1
	}

	dataDir, cacheDir, err := folders(opts.data)
	if err != nil {
		return fail(err)
	}
	// A developer run stays out of the folders of Claude and Codex. This is
	// checked before anything is read or made there.
	if opts.dev && opts.data != "" {
		home, _ := os.UserHomeDir() // without one, nothing is known to be outside
		if insideAgents(dataDir, home) {
			fmt.Fprintf(stderr, "%s: %v\n", brand.ID, errDevSettings)
			return 2
		}
	}

	// A second launch asks the first to open the editor.
	token, adminPort := store.Peek(dataDir)
	if opts.adminPort != 0 {
		adminPort = opts.adminPort
	}
	if token != "" && askToOpen(ctx, adminPort, token) {
		return 0
	}
	// The editor's port is also the lock against two agents starting together.
	adminListener, err := listen(loopback, adminPort)
	if err != nil {
		fmt.Fprintln(stderr, portMessage(adminPort, portTaken(err)))
		return 1
	}
	defer adminListener.Close()

	logs := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return fail(err)
	}
	var sink io.Writer = stderr
	if file, err := openLog(filepath.Join(logs, brand.ID+".log"), stderr); err != nil {
		fmt.Fprintf(stderr, "%s: no log file: %v\n", brand.ID, err)
	} else {
		defer file.Close()
		sink = file
	}
	log := slog.New(slog.NewTextHandler(sink, nil))
	slog.SetDefault(log) // the store and the platform write here too

	ctx, quit := context.WithCancel(ctx)
	defer quit()
	a := &app{
		opts:      opts,
		log:       log,
		ctx:       ctx,
		quit:      quit,
		stdout:    stdout,
		adminPort: portOf(adminListener),
		changed:   make(chan struct{}, 1),
	}
	if opts.inputFile != "" {
		file, err := os.OpenFile(opts.inputFile, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			log.Error("not started", "err", err)
			return fail(err)
		}
		defer file.Close()
		a.inputNotes = file
	}
	fresh, err := a.open(dataDir)
	if errors.Is(err, store.ErrNewer) {
		log.Warn("settings of a newer version, only the editor is served", "err", err)
		if err := a.runNewer(adminListener, dataDir, token); err != nil {
			log.Error("menu bar item failed", "err", err)
			return fail(err)
		}
		return 0
	}
	if err != nil {
		log.Error("not started", "err", err)
		return fail(err)
	}
	a.assemble(cacheDir)
	a.start(adminListener)

	if opts.dev {
		a.openEditor("")
	}
	code := 0
	if err := a.runUI(fresh, quit); err != nil {
		log.Error("menu bar item failed", "err", err)
		code = fail(err)
	}
	quit()
	a.stop()
	return code
}

// runUI runs the platform's main loop, with the menu bar item, until the
// program is to stop. quit is what the menu's last item does.
func (a *app) runUI(fresh bool, quit func()) error {
	ready := func(ui platform.UI) {
		a.menu.attach(ui)
		signalOn(a.changed) // the lists of apps are right once the platform runs
		if fresh && !a.opts.dev && !a.opts.noOpen {
			a.openEditor(a.firstPage())
		}
	}
	return a.platform.Run(a.ctx, ready, func(id string) { a.click(id, quit) })
}

// firstPage is where the first run opens the editor. While no phone is paired it
// is the first page, which then welcomes and holds the code that pairs one; the
// editor itself knows whether the person has skipped that. With a phone, as where
// only the configuration was lost, it is the phones.
func (a *app) firstPage() string {
	if len(a.store.Devices()) == 0 {
		return ""
	}
	return pagePhones
}

// open reads the data folder and sets up the platform. On a first run it writes
// the default configuration and reports fresh.
func (a *app) open(dataDir string) (fresh bool, err error) {
	if a.store, err = store.Open(dataDir); err != nil {
		return false, err
	}
	// The platform asks for the switch, so it is set before there is one.
	config, _ := a.store.Config()
	a.inputOn.Store(config.Settings.Input.On)
	if a.opts.fake {
		system := fake.New()
		system.SetInputOn(a.inputOn.Load)
		if a.inputNotes != nil {
			system.NoteInput(a.inputNotes)
		}
		a.platform = system
	} else if a.platform, err = native.New(dataDir, a.inputOn.Load); err != nil {
		return false, err
	}
	// A made-up system does not run the user's shell.
	shell := loginShell
	if a.opts.fake {
		shell = ""
	}
	a.path = resolvePath(a.ctx, shell, filepath.Join(dataDir, "path"), pathLimit, a.log)
	if a.home, err = os.UserHomeDir(); err != nil {
		a.log.Warn("no home folder", "err", err)
	}
	a.settingsPath = settingsPaths(a.home, a.opts.dev, a.opts.claudeSettings)

	if !a.store.Fresh() {
		return false, nil
	}
	pinned, err := a.platform.PinnedApps()
	if err != nil {
		a.log.Warn("Dock apps not read", "err", err)
	}
	_, rev := a.store.Config()
	_, err = a.store.SaveConfig(store.DefaultConfig(pinned, a.cli() != nil || a.codexFound()), rev)
	return true, err
}

// assemble builds the parts and connects them. Nothing is served yet.
func (a *app) assemble(cacheDir string) {
	a.hub = hub.New()
	a.notify = a.newNotifier()
	a.roster = a.readRoster
	a.table = sessions.New(a.publishSessions)
	a.follow = follow.New(a.publishSessions)
	a.poller = newPoller(a.hub.Phones, a.pollRoster)
	a.poller.away = a.signedUp
	a.menu = &menu{phones: a.connectedPhones, login: a.platform.LoginItem}
	a.recent = recent.New(time.Now)
	a.broker = agents.NewBroker(agents.Options{
		Adapters: []agents.Adapter{claude.Adapter{}, codex.Adapter{}},
		Hold:     a.hold,
		Phones:   a.approvers,
		Describe: a.table.Describe,
		OnChange: a.approvalsChanged,
		OnEvent:  a.hookEvent,
		OnAsked:  a.asked,
		Log:      a.log,
	})
	// A session that goes from the list takes the rules it was given with it,
	// also one whose agent was killed and never said that it ended.
	a.table.OnLeft(a.broker.Forget)
	a.macros = macro.New(macro.Env{
		Platform: a.platform,
		Path:     a.path,
		Home:     a.home,
		LogDir:   a.store.LogDir(),
		Claude:   actions.NewRunner(a.platform, a.cli),
		Log:      a.log,
	}, func(runs []model.Run) {
		a.hub.Update(func(s *model.State) { s.Runs = runs })
	})
	a.admin = auth.NewAdmin(nil)
	a.icons = httpd.NewIcons(a.platform, filepath.Join(cacheDir, "icons"))
	a.repos = repo.New(a.repoOptions())
	a.usage = usage.New(usage.Options{
		CodexDir: a.codexSessions,
		CodexOn:  a.codexLimits.Load,
		OnChange: a.publishUsage,
		Log:      a.log,
	})
	a.talk = talk.New(a.keepTalk.Load)
	a.scripts = script.New(a.scriptOptions())
}

// start connects the events, fills the hub and serves both ports.
func (a *app) start(adminListener net.Listener) {
	config, rev := a.store.Config()
	port := a.opts.port
	if port == 0 {
		port = config.Settings.Port
	}

	on, name := a.store.Private()
	a.phone = &phonePort{
		lan:     a.opts.lan,
		port:    port,
		addrs:   httpd.Addrs,
		listen:  listen,
		blocked: a.menu.setBlocked,
		log:     a.log,
		private: on,
		name:    name,
	}
	// If both files say on, Tailscale wins. With a certificate alone the plain
	// port is never opened.
	_, certified, _ := a.store.Certificate()
	switch {
	case on:
		a.phone.kind = kindTailscale
		if certified {
			a.log.Warn("Tailscale and the own certificate are both on, Tailscale is used")
		}
	case certified:
		a.phone.kind, a.phone.closed = kindOwn, true
	}
	a.private = &privateConn{
		ctx:       a.ctx,
		workers:   &a.workers,
		mu:        make(chan struct{}, 1),
		store:     a.store,
		hub:       a.hub,
		phone:     a.phone,
		adminPort: a.adminPort,
		find:      a.findTailscale,
		log:       a.log,
		removed:   a.pushChanged,
	}
	a.own = &ownConn{
		store:     a.store,
		hub:       a.hub,
		phone:     a.phone,
		log:       a.log,
		lan:       a.opts.lan,
		addrs:     httpd.Addrs,
		name:      a.platform.Hostname,
		listen:    listen,
		now:       time.Now,
		blocked:   a.menu.setBlocked,
		tlsPort:   cmp.Or(a.opts.tlsPort, defaultTLSPort),
		setupPort: cmp.Or(a.opts.setupPort, defaultSetupPort),
		removed:   a.pushChanged,
	}
	a.own.load()

	deps := a.deps()
	// One handler for both phone ports, so that nonces, the limit of failures and
	// the check for repeated requests are shared.
	a.own.phoneHandler = httpd.NewPhone(deps)
	a.own.setupHandler = httpd.NewSetup(deps)
	a.phone.server = httpd.NewServer(a.own.phoneHandler)
	a.server = httpd.NewServer(httpd.NewAdmin(deps))

	a.hub.OnPhones(a.phonesChanged)
	a.store.OnConfig(a.setLayout)
	a.setLayout(config, rev)
	a.platform.Subscribe(a.platformEvent)
	a.readPlatform()
	a.installed.Store(a.hooksInstalled())
	a.publishSessions()

	// For a phone that is signed up, the roster is read at the start.
	a.poller.refresh()
	a.workers.Go(func() { a.poller.run(a.ctx) })
	// It returns once no message is on its way any more.
	a.workers.Go(func() { a.notify.watcher.Run(a.ctx) })
	a.workers.Go(func() { a.repos.Run(a.ctx) })
	a.workers.Go(func() { a.usage.Run(a.ctx) })
	// It ends every run of a script key before it returns.
	a.workers.Go(func() { a.scripts.Run(a.ctx) })
	a.workers.Go(func() {
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-a.changed:
				a.readPlatform()
			}
		}
	})

	serve(a.server, adminListener, a.log)
	// The network is only opened here for a phone that was paired before.
	paired := len(a.store.Devices()) > 0
	a.phone.start(a.opts.lan && paired)
	a.own.start(paired)
	a.log.Info("started", "version", brand.Version, "editor", a.adminPort)
}

// deps is what the servers work with.
func (a *app) deps() httpd.Deps {
	return httpd.Deps{
		Store: a.store,
		Hub:   a.hub,
		Actions: actions.New(actions.Deps{
			Store:    a.store,
			Platform: a.platform,
			Macros:   a.macros,
			Broker:   a.broker,
			CLI:      a.cli,
			Sessions: a.table,
			Follow:   a.follow,
			Talk:     a.talk,
			Scripts:  a.scripts,
			RunDir:   filepath.Join(filepath.Dir(a.store.LogDir()), "run"),
			Refresh:  a.poller.refresh,
			Log:      a.log,
			Ctx:      a.ctx,
		}),
		Macros:       a.macros,
		Broker:       a.broker,
		Pairing:      auth.NewPairing(nil),
		Recent:       a.recent,
		PhoneAt:      a.phoneAt,
		Admin:        a.admin,
		Platform:     loginWatcher{a.platform, a.menu.refresh},
		CLI:          a.cli,
		Icons:        a.icons,
		Static:       web.FS,
		SettingsPath: a.settingsPath,
		Started:      time.Now(),

		CodexDir:          codexDir(a.opts.dev, a.opts.codexHome, a.home),
		CodexRequirements: codex.RequirementsFile,
		CodexPreferences:  codex.PreferencesFile,
		Dev:               a.opts.dev,

		PhoneURL:   a.phoneURL,
		OpenEditor: func() { a.openEditor("") },
		Quit:       a.quit,
		Reset:      a.reset,
		Private:    a.private,
		Own:        a.own,
		Repos:      a.repos,
		Talk:       a.talk,
		Follow:     a.follow,
		Usage:      a.usage,
		RunScript:  a.testScript,
		Push:       a.notify,
		Log:        a.log,
	}
}

// stop ends everything. Held approvals go back to the computer first.
func (a *app) stop() {
	a.private.close() // a change under way is waited for below
	a.broker.ReleaseAll()
	// The waits for a stored prompt end too: their server would wait for them.
	a.follow.Close()
	// This ends the streams, which would otherwise keep their server waiting.
	a.hub.Close()
	a.macros.Stop()
	servers := append([]*http.Server{a.server, a.phone.server}, a.own.stop()...)
	ctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
	defer cancel()
	var wg sync.WaitGroup
	for _, s := range servers {
		// A server that does not finish in time is closed below.
		wg.Go(func() { _ = s.Shutdown(ctx) })
	}
	wg.Wait()
	for _, s := range servers {
		_ = s.Close()
	}
	a.workers.Wait()
	a.tests.wait()
	if err := a.store.Close(); err != nil {
		a.log.Error("settings not saved", "err", err)
	}
	a.log.Info("stopped")
}

// approvalsChanged takes in the whole list of pending approvals.
func (a *app) approvalsChanged(items []model.Approval) {
	a.hub.SetApprovals(items)
	a.table.SetApprovals(items)
	a.menu.setPending(len(items))
	a.keepAwake(func() { a.pending = len(items) > 0 })
}

// approvers returns the number of open streams of phones that may answer
// requests. An agent's request is held only while there is one.
func (a *app) approvers() int {
	n := 0
	for _, id := range a.hub.Devices() {
		if model.Allows(a.store.May(id), model.MayApprove) {
			n++
		}
	}
	return n
}

// phonesChanged takes the number of open streams. The hub calls it one call at
// a time.
func (a *app) phonesChanged(n int) {
	first := a.streams == 0 && n > 0
	a.streams = n
	a.broker.PhonesChanged(a.approvers())
	a.keepAwake(func() { a.phones = n > 0 })
	if first {
		a.installed.Store(a.hooksInstalled())
		a.publishSessions()
		a.repos.Wake()
	}
	// Such a phone may have connected: the script keys that are due run.
	a.scripts.Wake()

	// The first phone starts the polls, and the last one to leave stops them.
	if first || n == 0 {
		a.poller.refresh()
	}
	a.menu.refresh()
	// A deck that is open is told nothing, and has seen what there is.
	a.notify.watcher.Look()
}

// keepAwake keeps the program responsive while a phone is connected, an
// approval is pending or a locked phone may have to be told soon.
func (a *app) keepAwake(change func()) {
	a.awakeMu.Lock()
	defer a.awakeMu.Unlock()
	change()
	if on := a.phones || a.pending || a.notifying; on != a.awake {
		a.awake = on
		a.platform.KeepResponsive(on)
	}
}

// setLayout shows a configuration on the phones. Saves may arrive out of order.
func (a *app) setLayout(c model.Config, rev int) {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	if rev < a.layoutRev {
		return
	}
	a.layoutRev = rev
	a.followSwitches(c.Settings)
	set := c.Settings.Git
	// The watcher reads the new settings once it is woken.
	if old := a.git.Swap(&set); old != nil && *old != set {
		a.repos.Wake()
	}
	// Links are resolved here, once for each configuration.
	dirs := projectDirs(c.Projects, a.home)
	var before []projectDir
	if old := a.projects.Swap(&dirs); old != nil {
		before = *old
	}
	a.hub.SetLayout(actions.BuildLayout(c, rev, a.icons.URL))
	a.scripts.Set(scriptKeys(c))
	// The sessions name their projects, and nothing else may happen for a while.
	if !slices.Equal(before, dirs) {
		a.publishSessions()
	}
}

// platformEvent must not block.
func (a *app) platformEvent(k platform.EventKind) {
	if k == platform.Woke {
		a.poller.refresh()
	}
	signalOn(a.changed)
}

// readPlatform puts the apps and the sound of this computer into the state.
func (a *app) readPlatform() {
	front, _ := a.platform.FrontApp()
	var running model.List[string]
	for _, r := range a.platform.RunningApps() {
		running = append(running, r.ID)
	}
	audio, err := a.platform.Audio()
	a.hub.Update(func(s *model.State) {
		s.Front, s.Running = front.ID, running
		// What could not be read stays as it was.
		if err == nil {
			s.Audio = model.AudioState{
				Volume:    audio.Volume,
				Muted:     audio.Muted,
				MicMuted:  audio.MicMuted,
				HasMic:    audio.HasMic,
				HasVolume: audio.HasVolume,
			}
		}
	})
}

// serve answers on a listener until it or the server is closed.
func serve(s *http.Server, l net.Listener, log *slog.Logger) {
	go func() {
		err := s.Serve(l)
		if !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.Error("server stopped", "port", portOf(l), "err", err)
		}
	}()
}

// phoneURL makes the port for phones reachable and returns its address without a
// final slash. It is httpd's PhoneURL. With the own certificate on, that is the
// port that serves with it.
func (a *app) phoneURL() (string, error) {
	if _, shut := a.phone.holder(); shut {
		return a.own.url()
	}
	url, err := a.phone.url()
	if err != nil && portTaken(err) {
		err = &httpd.PortError{Message: portMessage(a.phone.number(), true), Err: err}
	}
	return url, err
}

// errPortBlocked is the cause of a PortError of phoneAt: the failure itself was
// logged when the port was not opened.
var errPortBlocked = errors.New("a port for phones is not open")

// phoneAt says where a phone would ask for its page now, without opening any
// port for it. It is httpd's PhoneAt.
func (a *app) phoneAt() (string, error) {
	if port, other := a.menu.failed(); port != 0 {
		return "", &httpd.PortError{Message: portMessage(port, !other), Err: errPortBlocked}
	}
	if _, shut := a.phone.holder(); shut {
		return a.own.at()
	}
	return a.phone.at()
}

// failed is the port for phones that cannot be opened, or 0, and whether that is
// for another reason than that it is in use.
func (m *menu) failed() (port int, other bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.blocked, m.other
}

// at is url for a port that is open to phones, and ErrNotOpen for one that is
// not. It opens nothing.
func (p *phonePort) at() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.closed:
		return "", errShut
	case p.private:
		if p.name == "" {
			return "", errNoName
		}
		if p.listener == nil {
			return "", httpd.ErrNotOpen
		}
		return address(p.name), nil
	}
	host := loopback
	if p.lan {
		addrs := p.addrs()
		if len(addrs) == 0 {
			return "", httpd.ErrNoNetwork
		}
		host = addrs[0].String()
	}
	if p.listener == nil || p.lan && !p.network {
		return "", httpd.ErrNotOpen
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(p.port)), nil
}

// at is url for a certificate port that is open, and ErrNotOpen for one that is
// not. It opens nothing.
func (c *ownConn) at() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.made.Server == nil {
		return "", errNotOpened
	}
	addr, ok := c.reach()
	switch {
	case !ok && len(c.here()) == 0:
		return "", httpd.ErrNoNetwork
	case !ok:
		return "", errNotOpened
	case c.encrypted == nil:
		return "", httpd.ErrNotOpen
	}
	return c.address(addr), nil
}

// asked notes a permission request for the editor's help.
func (a *app) asked(r recent.Asked) {
	// The broker counts streams, and a phone may have more than one.
	if r.Phones > 1 {
		var may []string
		for _, id := range a.hub.Devices() {
			if model.Allows(a.store.May(id), model.MayApprove) {
				may = append(may, id)
			}
		}
		slices.Sort(may)
		r.Phones = len(slices.Compact(may))
	}
	a.recent.Request(r)
}

// connKind is the kind of connection that is on or being set up.
type connKind int

const (
	kindWifi connKind = iota // none but the plain one
	kindTailscale
	kindOwn // the own certificate
)

// phonePort is the plain port phones connect to. It listens on this computer only
// until the network is needed, never on the network while the private connection
// is on, and not at all while the own certificate is on. It also holds which kind
// of connection is on or being set up. It is safe for concurrent use.
type phonePort struct {
	server  *http.Server
	lan     bool // -lan=on
	addrs   func() []netip.Addr
	listen  func(host string, port int) (net.Listener, error)
	blocked func(port int, err error) // the port cannot be opened, or 0 once it can
	log     *slog.Logger

	mu       sync.Mutex
	port     int
	listener net.Listener // nil if the port is not open
	network  bool         // the listener takes connections from the network
	private  bool         // the private connection is on
	name     string       // the name phones use for it, or ""
	kind     connKind     // who has the connection, on or being set up
	closed   bool         // the own certificate is on: the port stays closed
}

// errNoName means the private connection is on and its name is not known.
var errNoName = errors.New("no private name")

// errShut means the own certificate is on, so the plain port is not opened.
var errShut = errors.New("the plain port is closed")

// start opens the port at the start of the program.
func (p *phonePort) start(network bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	host := loopback
	if network {
		host = allAddresses
	}
	_ = p.bind(host) // the failure is shown in the menu and logged
}

// url makes the port reachable for a phone and returns its address without a
// final slash. It is httpd's PhoneURL.
func (p *phonePort) url() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return "", errShut
	}
	if p.private {
		if p.listener == nil || p.network {
			if err := p.bind(loopback); err != nil {
				return "", err
			}
		}
		if p.name == "" {
			return "", errNoName
		}
		return address(p.name), nil
	}
	if !p.lan {
		if p.listener == nil {
			if err := p.bind(loopback); err != nil {
				return "", err
			}
		}
		return "http://" + net.JoinHostPort(loopback, strconv.Itoa(p.port)), nil
	}
	addrs := p.addrs()
	if len(addrs) == 0 {
		return "", httpd.ErrNoNetwork
	}
	if p.listener == nil || !p.network {
		if err := p.bind(allAddresses); err != nil {
			return "", err
		}
	}
	return "http://" + net.JoinHostPort(addrs[0].String(), strconv.Itoa(p.port)), nil
}

// privacy returns the private name, and whether the private connection is on.
func (p *phonePort) privacy() (name string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.name, p.private
}

// number is the port.
func (p *phonePort) number() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.port
}

// open makes sure that the port is open, on this computer at least, and returns
// it.
func (p *phonePort) open() (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var err error
	if p.listener == nil {
		err = p.bind(loopback)
	}
	return p.port, err
}

// localOnly closes the port to the network and keeps it closed.
func (p *phonePort) localOnly() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.private = true
	if p.listener != nil && !p.network {
		return nil
	}
	return p.bind(loopback)
}

// setName records the name phones use for the private connection.
func (p *phonePort) setName(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.name = name
}

// leavePrivate ends the private connection. Without a certificate the port may be
// opened to the network again, when it is next asked for; the change that is
// under way still has the connection until it gives it up. With a certificate,
// the own certificate takes over and the port is closed in the same step, so that
// no plain port is open in between.
func (p *phonePort) leavePrivate(certified bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.private, p.name = false, ""
	if certified {
		p.kind = kindOwn
		p.close()
	}
}

// claim takes the connection for a kind, which then is on or being set up. It
// reports false if the other kind has it.
func (p *phonePort) claim(kind connKind) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.private && kind != kindTailscale || p.kind != kindWifi && p.kind != kind {
		return false
	}
	p.kind = kind
	return true
}

// release gives up the connection, unless that kind is on.
func (p *phonePort) release(kind connKind) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.kind == kind && !p.private && !p.closed {
		p.kind = kindWifi
	}
}

// holder returns the kind that has the connection, and whether the port is shut
// because the own certificate is on.
func (p *phonePort) holder() (kind connKind, shut bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.kind, p.closed
}

// shut closes the port and keeps it closed. Connections already accepted stay
// open: the server refuses their requests.
func (p *phonePort) shut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.close()
}

// close is shut with p.mu held.
func (p *phonePort) close() {
	p.closed = true
	if p.listener != nil {
		_ = p.listener.Close()
		p.listener, p.network = nil, false
	}
	p.blocked(0, nil) // a port that is not wanted is not reported
}

// reopen lets the port be opened again, when it is next asked for.
func (p *phonePort) reopen() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = false
}

// bind listens on host in place of what was open before. If that fails, the
// port stays open on this computer. p.mu is held.
func (p *phonePort) bind(host string) error {
	// Whoever asks: with the own certificate on, there is no plain port.
	if p.closed {
		return errShut
	}
	// Whoever asks: while private, the port is for this computer only.
	if p.private {
		host = loopback
	}
	had := p.listener != nil
	if had {
		// Connections already accepted stay open.
		_ = p.listener.Close()
		p.listener, p.network = nil, false
	}
	l, err := p.listen(host, p.port)
	if err != nil {
		p.log.Error("phone port not opened", "port", p.port, "err", err)
		p.blocked(p.port, err)
		if had {
			if back, berr := p.listen(loopback, p.port); berr == nil {
				p.listener = back
				serve(p.server, back, p.log)
			}
		}
		return err
	}
	p.listener, p.network = l, host == allAddresses
	p.port = portOf(l)
	p.blocked(0, nil)
	serve(p.server, l, p.log)
	p.log.Info("phone port open", "address", l.Addr().String())
	return nil
}
