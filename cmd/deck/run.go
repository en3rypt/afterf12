package main

import (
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
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"deck/internal/actions"
	"deck/internal/auth"
	"deck/internal/brand"
	"deck/internal/claude"
	"deck/internal/httpd"
	"deck/internal/hub"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/native"
	"deck/internal/platform"
	"deck/internal/platform/fake"
	"deck/internal/sessions"
	"deck/internal/store"
	"deck/internal/tailnet"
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
	broker   *claude.Broker
	macros   *macro.Engine
	admin    *auth.Admin
	icons    *httpd.Icons

	menu    *menu
	poller  *poller
	phone   *phonePort
	private *privateConn
	server  *http.Server // the admin server
	changed chan struct{}
	workers sync.WaitGroup

	installed atomic.Bool // our hooks are in the user's settings
	hooked    atomic.Bool // a hook event has arrived since the start

	layoutMu  sync.Mutex
	layoutRev int

	awakeMu         sync.Mutex
	phones, pending bool // a phone is connected; an approval is pending
	awake           bool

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
	// A developer run stays out of the Claude folder. This is checked before
	// anything is read or made there.
	if opts.dev && opts.data != "" {
		home, _ := os.UserHomeDir() // without one, nothing is known to be outside
		if insideClaude(dataDir, home) {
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
	if file, err := openLog(filepath.Join(logs, "deck.log"), stderr); err != nil {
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
	fresh, err := a.open(dataDir)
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
			a.openEditor(pagePhones)
		}
	}
	return a.platform.Run(a.ctx, ready, func(id string) { a.click(id, quit) })
}

// open reads the data folder and sets up the platform. On a first run it writes
// the default configuration and reports fresh.
func (a *app) open(dataDir string) (fresh bool, err error) {
	if a.store, err = store.Open(dataDir); err != nil {
		return false, err
	}
	if a.opts.fake {
		a.platform = fake.New()
	} else if a.platform, err = native.New(dataDir); err != nil {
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
	_, err = a.store.SaveConfig(store.DefaultConfig(pinned, a.cli() != nil), rev)
	return true, err
}

// assemble builds the parts and connects them. Nothing is served yet.
func (a *app) assemble(cacheDir string) {
	a.hub = hub.New()
	a.table = sessions.New(a.publishSessions)
	a.poller = newPoller(a.hub.Phones, a.pollRoster)
	a.menu = &menu{phones: a.connectedPhones, login: a.platform.LoginItem}
	a.broker = claude.NewBroker(claude.Options{
		Hold: func() string {
			config, _ := a.store.Config()
			return config.Settings.Claude.Hold
		},
		Phones:   a.hub.Phones,
		Describe: a.table.Describe,
		OnChange: a.approvalsChanged,
		OnEvent: func(e claude.Event) {
			a.hooked.Store(true) // before the table's change is published
			a.table.Apply(e)
			a.poller.hookEvent()
		},
		Log: a.log,
	})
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
	}

	deps := httpd.Deps{
		Store: a.store,
		Hub:   a.hub,
		Actions: actions.New(actions.Deps{
			Store:    a.store,
			Platform: a.platform,
			Macros:   a.macros,
			Broker:   a.broker,
			CLI:      a.cli,
			Sessions: a.table,
			RunDir:   filepath.Join(filepath.Dir(a.store.LogDir()), "run"),
			Refresh:  a.poller.refresh,
			Log:      a.log,
		}),
		Macros:       a.macros,
		Broker:       a.broker,
		Pairing:      auth.NewPairing(nil),
		Admin:        a.admin,
		Platform:     loginWatcher{a.platform, a.menu.refresh},
		CLI:          a.cli,
		Icons:        a.icons,
		Static:       web.FS,
		SettingsPath: a.settingsPath,
		PhoneURL:     func() (string, error) { return a.phone.url() },
		OpenEditor:   func() { a.openEditor("") },
		Quit:         a.quit,
		Private:      a.private,
		Log:          a.log,
	}
	a.phone.server = httpd.NewServer(httpd.NewPhone(deps))
	a.server = httpd.NewServer(httpd.NewAdmin(deps))

	a.hub.OnPhones(a.phonesChanged)
	a.store.OnConfig(a.setLayout)
	a.setLayout(config, rev)
	a.platform.Subscribe(a.platformEvent)
	a.readPlatform()
	a.installed.Store(a.hooksInstalled())
	a.publishSessions()

	a.workers.Go(func() { a.poller.run(a.ctx) })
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
	a.phone.start(a.opts.lan && len(a.store.Devices()) > 0)
	a.log.Info("started", "version", brand.Version, "editor", a.adminPort)
}

// stop ends everything. Held approvals go back to the computer first.
func (a *app) stop() {
	a.private.close() // a change under way is waited for below
	a.broker.ReleaseAll()
	// This ends the streams, which would otherwise keep their server waiting.
	a.hub.Close()
	a.macros.Stop()
	servers := []*http.Server{a.server, a.phone.server}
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

// phonesChanged takes the number of open streams. The hub calls it one call at
// a time.
func (a *app) phonesChanged(n int) {
	first := a.streams == 0 && n > 0
	a.streams = n
	a.broker.PhonesChanged(n)
	a.keepAwake(func() { a.phones = n > 0 })
	if first {
		a.installed.Store(a.hooksInstalled())
		a.publishSessions()
	}
	// The first phone starts the polls, and the last one to leave stops them.
	if first || n == 0 {
		a.poller.refresh()
	}
	a.menu.refresh()
}

// keepAwake keeps the program responsive while a phone is connected or an
// approval is pending.
func (a *app) keepAwake(change func()) {
	a.awakeMu.Lock()
	defer a.awakeMu.Unlock()
	change()
	if on := a.phones || a.pending; on != a.awake {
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
	a.hub.SetLayout(actions.BuildLayout(c, rev, a.icons.URL))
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
				Volume:   audio.Volume,
				Muted:    audio.Muted,
				MicMuted: audio.MicMuted,
				HasMic:   audio.HasMic,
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

// phonePort is the port phones connect to. It listens on this computer only
// until the network is needed, and never on the network while the private
// connection is on. It is safe for concurrent use.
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
}

// errNoName means the private connection is on and its name is not known.
var errNoName = errors.New("no private name")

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

// leavePrivate lets the port be opened to the network again, when it is next
// asked for.
func (p *phonePort) leavePrivate() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.private, p.name = false, ""
}

// bind listens on host in place of what was open before. If that fails, the
// port stays open on this computer. p.mu is held.
func (p *phonePort) bind(host string) error {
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
