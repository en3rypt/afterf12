package main

// The own certificate mode: phones connect over TLS to a port that serves with a
// certificate this computer made, and the plain port is closed. A phone gets the
// certificate from the setup page, on a port that is open only for a while.

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"deck/internal/cert"
	"deck/internal/httpd"
	"deck/internal/hub"
	"deck/internal/model"
	"deck/internal/store"
)

const (
	defaultTLSPort   = 47803
	defaultSetupPort = 47804
)

// Times of a setup window. Tests shorten them.
var (
	setupWindow = 15 * time.Minute // how long the setup page is open
	windowCheck = time.Second      // timers pause in sleep, so the clock is read this often
)

// The states of the own certificate as the editor shows them, beside stateOn and
// stateBroken.
const (
	stateOff   = "off"
	stateSetup = "setup"
	stateMoved = "moved"
	stateEnded = "ended"
)

// What the Phones page is told when an action does not work out.
const (
	msgNoNetwork    = "Connect this computer to Wi-Fi first"
	msgOtherNetwork = "The certificate was made for another network"
	// A switch of either private connection that the store could not make.
	msgNotSaved   = "The change couldn't be saved. Nothing was switched."
	msgPhonesLost = "The change couldn't be saved, and the phones were removed. Pair them again."
)

// currentBroken stands in for the fingerprint of a certificate that cannot be
// read.
const currentBroken = "broken"

var (
	errNotFit    = errors.New("the action does not fit the state")
	errNotOpened = errors.New("the certificate port is not open") // no address: it may be logged
)

// ownPort is one of the two ports of the mode while it is open.
type ownPort struct {
	server   *http.Server
	listener net.Listener
}

// close ends the port and its connections at once. The listener is closed here
// too, as the server may not have taken it yet.
func (p *ownPort) close() {
	_ = p.listener.Close()
	_ = p.server.Close()
}

// ownWindow is one opening of the setup page.
type ownWindow struct {
	id           string
	url          string
	tlsPort      int
	opened, ends time.Time
	length       time.Duration
	seen         bool // a device that trusts the certificate has asked
	// phone is the system of the phone that has opened the setup page, "android"
	// or "iphone", or "". It is kept in memory only, and never logged.
	phone string
}

// over reports whether the time of the window is up, by the wall clock. The time
// that has passed counts too, in case the clock was set back.
func (w *ownWindow) over(now time.Time) bool {
	return w.left(now) <= 0
}

// left is how long the window stays open, by whichever of the two ends it first.
func (w *ownWindow) left(now time.Time) time.Duration {
	return min(w.ends.Sub(now), w.length-now.Sub(w.opened))
}

// ownConn is the own certificate mode. It is httpd's Own. Whether the mode is on
// or being set up is held by the plain port, which it closes.
//
// No key, fingerprint, tag, name or address of the mode is ever logged, nor the
// phone's system.
type ownConn struct {
	store  *store.Store
	hub    *hub.Hub
	phone  *phonePort
	log    *slog.Logger
	lan    bool                // -lan=on
	addrs  func() []netip.Addr // of this computer, while lan
	name   func() string       // this computer's .local name, or ""
	listen func(host string, port int) (net.Listener, error)
	now    func() time.Time
	// removed follows the removal of the phones; it may be nil.
	removed func()
	// blocked tells the menu that the certificate port cannot be opened, or with
	// 0 that nothing is in the way. It is used while the mode is on only.
	blocked func(port int, err error)

	phoneHandler http.Handler // the plain port's too
	setupHandler http.Handler

	// mu is held for each action and look, one at a time.
	mu        sync.Mutex
	tlsPort   int
	setupPort int
	encrypted *ownPort // nil if not open
	page      *ownPort // the setup page; nil if not open
	timer     *time.Timer
	message   string // what did not work in the latest action
	stopped   bool   // the program is stopping: nothing more is opened

	// held guards what request goroutines read. It is held only briefly, never
	// while a server is closed. What follows is written with mu and held, and
	// may be read with either.
	held      sync.Mutex
	made      cert.Made  // in use or being set up; empty if there is none
	window    *ownWindow // nil while the setup page is not open
	remove    bool       // the user is to remove a certificate from the phones
	removeTag string     // its tag, or ""
}

// load reads the certificate that is on. It is called before anything is served.
// One that cannot be used stays on, without anything to serve with.
func (c *ownConn) load() {
	stored, on, usable := c.store.Certificate()
	if on && usable {
		c.held.Lock()
		defer c.held.Unlock()
		c.made = cert.Made(stored)
	}
}

// start opens the certificate port at the start of the program, for a phone that
// was paired before.
func (c *ownConn) start(paired bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, on := c.phone.holder(); on && paired && c.made.Server != nil {
		c.openEncrypted() // a failure is logged
	}
}

// stop keeps anything more from being opened and returns the servers that are
// open, which the program shuts down with its others.
func (c *ownConn) stop() []*http.Server {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopped = true
	c.stopTimer()
	c.setWindow(nil)
	var servers []*http.Server
	for _, p := range []*ownPort{c.encrypted, c.page} {
		if p != nil {
			servers = append(servers, p.server)
		}
	}
	return servers
}

// Current names the certificate in use while the mode is on, else "". It is never
// logged.
func (c *ownConn) Current() string {
	c.held.Lock()
	defer c.held.Unlock()
	if _, on := c.phone.holder(); !on {
		return ""
	}
	if c.made.Authority == nil {
		return currentBroken
	}
	return cert.Fingerprint(c.made.Authority)
}

// Covers reports whether host is the name or an address of the certificate in use
// or being set up.
func (c *ownConn) Covers(host string) bool {
	c.held.Lock()
	kind, _ := c.phone.holder()
	made := c.made
	c.held.Unlock()
	return kind == kindOwn && made.Server != nil && made.Covers(host)
}

// Known reports whether there is anything to tell: the mode is on or being set
// up, or a certificate is to be removed from the phones.
func (c *ownConn) Known() bool {
	c.held.Lock()
	defer c.held.Unlock()
	kind, _ := c.phone.holder()
	return kind == kindOwn || c.remove
}

// Setup is what the setup page serves. ok is false unless it is open, by the
// wall clock.
func (c *ownConn) Setup() (tag string, authority []byte, id string, tlsPort int, left time.Duration, ok bool) {
	c.held.Lock()
	defer c.held.Unlock()
	w := c.window
	now := c.now()
	if w == nil || w.over(now) {
		return "", nil, "", 0, 0, false
	}
	return c.made.Tag, c.made.Authority, w.id, w.tlsPort, w.left(now), true
}

// Ends is when the certificate in use ends, or the zero time while the mode is
// not on or its certificate can't be used.
func (c *ownConn) Ends() time.Time {
	c.held.Lock()
	defer c.held.Unlock()
	if _, on := c.phone.holder(); !on {
		return time.Time{}
	}
	return c.made.Ends
}

// Seen records that a device that trusts the certificate has asked, naming the
// present opening of the setup page.
func (c *ownConn) Seen(id string) {
	c.held.Lock()
	defer c.held.Unlock()
	if w := c.window; w != nil && w.id == id && !w.over(c.now()) {
		w.seen = true
	}
}

// Opened records the system of the phone that has opened the setup page,
// "android" or "iphone", naming the present opening of it. The latest wins.
func (c *ownConn) Opened(id, system string) {
	c.held.Lock()
	defer c.held.Unlock()
	if w := c.window; w != nil && w.id == id && !w.over(c.now()) {
		w.phone = system
	}
}

// View says what the state of the mode is.
func (c *ownConn) View() model.OwnView {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()
	return c.view()
}

// Do carries out one action. An error means that it does not fit the state; what
// did not work is said in the view's message.
func (c *ownConn) Do(do string) (model.OwnView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()
	if c.stopped {
		return c.view(), nil
	}
	state := c.state()
	var act func() string
	switch {
	case do == "prepare" && state == stateOff:
		act = c.prepare
	case do == "open" && (state == stateSetup || state == stateOn):
		act = c.openWindow
	case do == "done" && state == stateOn:
		act = c.done
	case do == "switch" && state == stateSetup && c.seen():
		act = c.switchOn
	case do == "cancel" && state == stateSetup:
		act = c.cancel
	case do == "off" && (state == stateOn || state == stateMoved || state == stateEnded || state == stateBroken):
		act = c.off
	case do == "dismiss":
		act = c.dismiss
	default:
		return c.view(), errNotFit
	}
	c.message = act()
	return c.view(), nil
}

// url is the address phones use while the mode is on. It opens the certificate
// port.
func (c *ownConn) url() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, on := c.phone.holder(); !on || c.stopped || c.made.Server == nil {
		return "", errNotOpened
	}
	addr, ok := c.reach()
	if !ok {
		if len(c.here()) == 0 {
			return "", httpd.ErrNoNetwork
		}
		return "", errNotOpened
	}
	if c.openEncrypted() != "" {
		return "", errNotOpened
	}
	return c.address(addr), nil
}

// The actions. c.mu is held, and each returns what did not work, or "".

// prepare makes a certificate and opens the setup page. The plain port stays as
// it is.
func (c *ownConn) prepare() string {
	if !c.phone.claim(kindOwn) {
		return msgOtherConnection
	}
	message := c.make()
	if message == "" {
		message = c.openWindow()
	}
	if message != "" {
		c.abandon()
	}
	return message
}

// make makes a certificate for the network this computer is on. It is kept in
// memory only.
func (c *ownConn) make() string {
	here := c.here()
	if len(here) == 0 {
		return msgNoNetwork
	}
	made, err := cert.Make(c.name(), here[0], c.now())
	if err != nil {
		c.log.Error("certificate not made")
		return msgFailed
	}
	c.held.Lock()
	defer c.held.Unlock()
	c.made = made
	return ""
}

// openWindow opens both ports and the setup page, for a new window. While the
// certificate is being set up, a failure leaves neither port open.
func (c *ownConn) openWindow() string {
	addr, ok := c.reach()
	if !ok {
		if len(c.here()) == 0 {
			return msgNoNetwork
		}
		return msgOtherNetwork
	}
	if message := c.openEncrypted(); message != "" {
		return message
	}
	if message := c.openPage(); message != "" {
		if c.state() == stateSetup {
			c.closeEncrypted()
		}
		return message
	}
	now := c.now()
	w := &ownWindow{
		id:      model.NewID("w"),
		url:     "http://" + net.JoinHostPort(addr.String(), strconv.Itoa(c.setupPort)) + "/",
		tlsPort: c.tlsPort,
		opened:  now,
		ends:    now.Add(setupWindow).Round(0), // compared by the wall clock
		length:  setupWindow,
	}
	c.stopTimer()
	c.setWindow(w)
	c.watch(w)
	return ""
}

// done closes the setup page. The mode stays on.
func (c *ownConn) done() string {
	c.closeWindow()
	return ""
}

// switchOn turns the mode on. The phones go with the switch, on disk first; if it
// can't be saved, they stay as they were and nothing changes.
func (c *ownConn) switchOn() string {
	phones := c.removal()
	if message := phones.switched(c.store.SwitchToCertificate(store.Certificate(c.made))); message != "" {
		return message
	}
	c.phone.shut() // from here on Current names the certificate
	message := ""
	if !phones.latecomers() {
		message = msgFailed
	}
	c.closeWindow()
	c.log.Info("own certificate on")
	return message
}

// cancel gives up a setup.
func (c *ownConn) cancel() string {
	tag := c.made.Tag
	c.abandon()
	c.setRemove(true, tag)
	return ""
}

// off goes back to Wi-Fi. The phones go with the switch, on disk first; if it
// can't be saved, they stay as they were and so does the mode. The plain port is
// opened only when the next code is shown.
func (c *ownConn) off() string {
	phones := c.removal()
	if message := phones.switched(c.store.SwitchFromCertificate()); message != "" {
		return message
	}
	c.closeWindow()
	c.closeEncrypted()
	c.blocked(0, nil) // a port that is not wanted is not reported
	c.phone.reopen()  // from here on Current is empty
	message := ""
	if !phones.latecomers() {
		message = msgFailed
	}
	c.phone.release(kindOwn)
	tag := c.made.Tag // unknown if the file could not be read
	c.forget()
	c.setRemove(true, tag)
	c.log.Info("own certificate off")
	return message
}

// dismiss ends the reminder to remove a certificate.
func (c *ownConn) dismiss() string {
	c.setRemove(false, "")
	return ""
}

// abandon closes both ports and forgets a certificate that is being set up.
func (c *ownConn) abandon() {
	c.closeWindow()
	c.closeEncrypted()
	c.forget()
	c.phone.release(kindOwn)
}

func (c *ownConn) forget() {
	c.held.Lock()
	defer c.held.Unlock()
	c.made = cert.Made{}
}

func (c *ownConn) setRemove(remove bool, tag string) {
	c.held.Lock()
	defer c.held.Unlock()
	c.remove, c.removeTag = remove, tag
}

func (c *ownConn) removal() removal { return removal{c.store, c.hub, c.log, c.removed} }

// The state. c.mu is held.

// state is the state of the view. If several apply to a certificate that is on,
// broken comes before ended, and ended before moved.
func (c *ownConn) state() string {
	kind, on := c.phone.holder()
	switch {
	case kind != kindOwn:
		return stateOff
	case !on:
		return stateSetup
	case c.made.Server == nil:
		return stateBroken
	case !c.now().Before(c.made.Ends):
		return stateEnded
	}
	// Without any network the computer has not moved.
	if _, ok := c.reach(); !ok && len(c.here()) > 0 {
		return stateMoved
	}
	return stateOn
}

// seen reports whether a device has accepted the certificate in the open window.
func (c *ownConn) seen() bool {
	c.held.Lock()
	defer c.held.Unlock()
	return c.window != nil && !c.window.over(c.now()) && c.window.seen
}

// here is the addresses of this computer that phones could reach.
func (c *ownConn) here() []netip.Addr {
	if !c.lan {
		return []netip.Addr{netip.MustParseAddr(loopback)}
	}
	return c.addrs()
}

// reach is the first address of this computer that lies in the certificate's
// network.
func (c *ownConn) reach() (netip.Addr, bool) {
	here := c.here()
	i := slices.IndexFunc(here, c.made.Network.Contains)
	if i < 0 {
		return netip.Addr{}, false
	}
	return here[i], true
}

// address is where phones find the certificate port under addr.
func (c *ownConn) address(addr netip.Addr) string {
	return "https://" + net.JoinHostPort(addr.String(), strconv.Itoa(c.tlsPort))
}

// view is the view of the present state.
func (c *ownConn) view() model.OwnView {
	view := model.OwnView{State: c.state(), Message: c.message, Remove: c.remove}
	switch view.State {
	case stateOff: // what a certificate made now would cover
		view.Host = c.name()
		if here := c.here(); len(here) > 0 {
			view.Network = network(here[0])
		}
		if c.remove {
			view.Tag = c.removeTag
		}
	case stateBroken:
	default:
		view.Host, view.Network, view.Tag = c.made.Host, network(c.made.Network.Addr()), c.made.Tag
		view.Fingerprint, view.Ends = cert.Fingerprint(c.made.Authority), model.Ms(c.made.Ends)
	}
	if view.State == stateOn {
		if addr, ok := c.reach(); ok {
			view.Address = c.address(addr)
		}
	}
	c.held.Lock()
	defer c.held.Unlock()
	if w := c.window; w != nil && !w.over(c.now()) {
		view.Setup = &model.OwnSetup{
			URL: w.url, EndsAt: model.Ms(w.ends), Seen: w.seen,
			File: httpd.CertFile(c.made.Tag), Phone: w.phone,
		}
	}
	return view
}

// network is the /24 of addr, as its first three numbers.
func network(addr netip.Addr) string {
	b := addr.As4()
	return fmt.Sprintf("%d.%d.%d", b[0], b[1], b[2])
}

// The ports. c.mu is held.

// openEncrypted makes sure that the certificate port is open, with a new server
// each time.
func (c *ownConn) openEncrypted() string {
	if c.encrypted != nil {
		return ""
	}
	certificate, err := c.made.TLS()
	if err != nil {
		c.log.Error("certificate not used")
		return msgFailed
	}
	server := httpd.NewServer(c.phoneHandler)
	server.TLSConfig.Certificates = append(server.TLSConfig.Certificates, certificate)
	l, err := c.open("certificate port", &c.tlsPort)
	// During a setup the menu belongs to the plain port.
	if _, on := c.phone.holder(); on {
		if err != nil {
			c.blocked(c.tlsPort, err)
		} else {
			c.blocked(0, nil)
		}
	}
	if err != nil {
		return portMessage(c.tlsPort, portTaken(err))
	}
	// What ends the server is not logged: the error would hold an address.
	go func() { _ = server.ServeTLS(l, "", "") }()
	c.encrypted = &ownPort{server, l}
	return ""
}

// openPage makes sure that the setup port is open.
func (c *ownConn) openPage() string {
	if c.page != nil {
		return ""
	}
	server := httpd.NewServer(c.setupHandler)
	l, err := c.open("setup page", &c.setupPort)
	if err != nil {
		return portMessage(c.setupPort, portTaken(err))
	}
	go func() { _ = server.Serve(l) }()
	c.page = &ownPort{server, l}
	return ""
}

// open listens for one of the two ports, on the network unless -lan=off, and
// puts the port really open into number. The log gets no address and no error
// text.
func (c *ownConn) open(what string, number *int) (net.Listener, error) {
	host := loopback
	if c.lan {
		host = allAddresses
	}
	l, err := c.listen(host, *number)
	if err != nil {
		c.log.Error(what+" not opened", "port", *number, "taken", portTaken(err))
		return nil, err
	}
	*number = portOf(l)
	c.log.Info(what+" open", "port", *number)
	return l, nil
}

func (c *ownConn) closeEncrypted() {
	if c.encrypted != nil {
		c.encrypted.close()
		c.encrypted = nil
	}
}

// closeWindow closes the setup page.
func (c *ownConn) closeWindow() {
	c.stopTimer()
	c.setWindow(nil)
	if c.page != nil {
		c.page.close()
		c.page = nil
	}
}

// setWindow records the window, or nil, and tells the connected phones the port
// of the setup page while there is one to go to: a certificate is being set up.
func (c *ownConn) setWindow(w *ownWindow) {
	c.held.Lock()
	c.window = w
	c.held.Unlock()

	port := 0
	if kind, on := c.phone.holder(); w != nil && kind == kindOwn && !on {
		port = c.setupPort
	}
	c.hub.Update(func(s *model.State) { s.Setup = port })
}

// settle closes a window whose time is up, or that a certificate which cannot be
// used has no use for. Before the switch the certificate port closes with it; the
// certificate stays, to be offered again.
func (c *ownConn) settle() {
	w := c.window
	if w == nil {
		return
	}
	state := c.state()
	if !w.over(c.now()) && (state == stateSetup || state == stateOn) {
		return
	}
	c.closeWindow()
	if state == stateSetup {
		c.closeEncrypted()
	}
}

// watch sees to it that the window w is closed when its time is up, also if
// nobody asks.
func (c *ownConn) watch(w *ownWindow) {
	c.timer = time.AfterFunc(min(w.length, windowCheck), func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.stopped || c.window != w {
			return
		}
		if c.settle(); c.window == w {
			c.watch(w)
		}
	})
}

func (c *ownConn) stopTimer() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}
