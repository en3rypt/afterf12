package main

import (
	"context"
	"log/slog"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/internal/hub"
	"deck/internal/model"
	"deck/internal/store"
	"deck/internal/tailnet"
)

// The states of the private connection as the editor shows them.
const (
	stateReady   = "ready"
	stateMissing = "missing"
	stateStopped = "stopped"
	stateNoHTTPS = "nohttps"
	stateBusy    = "busy"
	stateOn      = "on"
	stateBroken  = "broken"
	stateWorking = "working"
)

// Why the connection is broken, beside missing, stopped and nohttps.
const (
	causeRenamed = "renamed" // this computer has another name than the phones know
	causeRule    = "rule"    // the rule isn't there
	causeOther   = "other"   // the port has another rule, or the rules can't be read
)

// Time limits of the private connection. Tests shorten them.
var (
	changeLimit  = 60 * time.Second // a whole change
	cleanupLimit = 20 * time.Second // removing our rule, counted on its own
	lookLimit    = 12 * time.Second // one look, below the page's 15 s
)

// What the Phones page is told when a change does not work out.
const (
	msgUnavailable = "The private connection isn't available"
	msgRuleLeft    = "Tailscale still has the rule. To remove it, run: tailscale serve --https=47802 off"
	msgRuleBusy    = "Tailscale already uses port 47802 for something else"
	msgFailed      = "Something went wrong"
	// Only one private connection is on or being set up at a time.
	msgOtherConnection = "Another connection is on or being set up"
)

// tailscaleCLI is what the private connection needs of the user's Tailscale
// command. *tailnet.CLI is the real one.
type tailscaleCLI interface {
	Info(ctx context.Context) (tailnet.Info, error)
	Rule(ctx context.Context, name string, phonePort int) (tailnet.Rule, error)
	Reaches(ctx context.Context, port int) (bool, error)
	On(ctx context.Context, phonePort int) error
	Off(ctx context.Context) error
}

// findTailscale returns the user's Tailscale command, or nil if there is none.
// It is looked for each time, so that one installed after the start is found,
// and the same value is kept while the program stays where it is: its Off needs
// what its Rule was asked. privateConn's lock guards this.
func (a *app) findTailscale() tailscaleCLI {
	bin := a.opts.tailscale
	switch {
	case bin != "":
		if _, err := exec.LookPath(bin); err != nil {
			return nil
		}
	case a.opts.fake: // a made-up system runs only the program it is given
		return nil
	default:
		bin = tailnet.Find(a.path)
	}
	if bin == "" {
		return nil
	}
	if a.tailscale == nil || bin != a.tailscaleBin {
		a.tailscale, a.tailscaleBin = tailnet.New(bin, a.path), bin
	}
	return a.tailscale
}

// privateConn is the private connection: the phone port for this computer only,
// reached through Tailscale. It is httpd's Private.
//
// A change runs on its own, after the request that asked for it is answered.
//
// The tailnet's name is never logged.
type privateConn struct {
	store     *store.Store
	hub       *hub.Hub
	phone     *phonePort
	adminPort int
	find      func() tailscaleCLI // nil if there is none
	log       *slog.Logger
	ctx       context.Context // the program's; a change ends with it
	workers   *sync.WaitGroup // the program's
	removed   func()          // follows the removal of the phones; may be nil

	// mu holds one value while a look or a change is under way. It is a channel
	// so that a look can give up waiting.
	mu chan struct{}

	jobMu   sync.Mutex // guards what follows; held only briefly
	job     string     // the change under way: "", "on" or "off"
	message string     // what did not work in the latest change
	closed  bool       // the program is stopping: nothing more is started
}

// Host is the private name with its port while the connection is on, else "". It
// does not wait for a change that is under way.
func (p *privateConn) Host() string {
	name, on := p.phone.privacy()
	if !on {
		return ""
	}
	return net.JoinHostPort(name, strconv.Itoa(tailnet.Port))
}

// Known reports whether there is anything private to tell: the connection is on
// or being changed, or a rule may be left.
func (p *privateConn) Known() bool {
	// The job goes first: once it is over, what it did is there to see.
	if _, busy := p.changing(); busy {
		return true
	}
	if _, on := p.phone.privacy(); on {
		return true
	}
	_, recorded := p.store.PrivateRule()
	return recorded
}

// View says what the state of the connection is. It does not wait for a change.
func (p *privateConn) View(ctx context.Context) model.PrivateView {
	ctx, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	if view, busy := p.changing(); busy {
		return view
	}
	select {
	case p.mu <- struct{}{}:
	case <-ctx.Done():
		return p.unanswered() // other looks took all the time
	}
	defer func() { <-p.mu }()
	view := p.look(ctx, p.find())
	// A change that was asked for meanwhile is waiting for its turn.
	if working, busy := p.changing(); busy {
		return working
	}
	view.Message, view.Left = p.said(view.On), p.left(view.On)
	return view
}

// unanswered is the view when there was no time left to ask Tailscale.
func (p *privateConn) unanswered() model.PrivateView {
	if view, busy := p.changing(); busy {
		return view
	}
	name, on := p.phone.privacy()
	view := model.PrivateView{On: on, State: stateStopped, Command: tailnet.Command(p.phone.number())}
	if on {
		view.State, view.Address = stateBroken, address(name)
	}
	view.Message, view.Left = p.said(on), p.left(on)
	return view
}

// Set starts turning the connection on or off, and returns at once. Turning it on
// while it is on repairs it. With a change under way, it starts nothing. What did
// not work is said in the messages of later views.
func (p *privateConn) Set(on bool) model.PrivateView {
	p.jobMu.Lock()
	defer p.jobMu.Unlock()
	// The present state, before the change.
	view := p.working()
	if p.job != "" || p.closed {
		return view
	}
	p.job, p.message = "off", ""
	if on {
		p.job = "on"
	}
	// The claim is taken at once, so that the own certificate sees the change
	// from the moment it is asked for.
	claimed := p.phone.claim(kindTailscale)
	p.workers.Go(func() { p.change(on, claimed) })
	return view
}

// close keeps further changes from starting, before the program waits for the
// one under way.
func (p *privateConn) close() {
	p.jobMu.Lock()
	defer p.jobMu.Unlock()
	p.closed = true
}

// working is the view while a change is under way.
func (p *privateConn) working() model.PrivateView {
	_, on := p.phone.privacy()
	return model.PrivateView{On: on, State: stateWorking, Command: tailnet.Command(p.phone.number())}
}

// changing returns the view of a change under way, if there is one.
func (p *privateConn) changing() (model.PrivateView, bool) {
	p.jobMu.Lock()
	defer p.jobMu.Unlock()
	if p.job == "" {
		return model.PrivateView{}, false
	}
	return p.working(), true
}

// left reports whether the connection is off and the rule we set may still be
// there.
func (p *privateConn) left(on bool) bool {
	_, recorded := p.store.PrivateRule()
	return !on && recorded
}

// said is the message of a view.
func (p *privateConn) said(on bool) string {
	if p.left(on) {
		return msgRuleLeft
	}
	p.jobMu.Lock()
	defer p.jobMu.Unlock()
	return p.message
}

// change is the job that Set starts. claimed is false while the own certificate
// has the connection.
func (p *privateConn) change(on, claimed bool) {
	// A page that is closed must not leave a change half done, so only the end
	// of the program or the time limit cuts it off.
	ctx, cancel := context.WithTimeout(p.ctx, changeLimit)
	defer cancel()

	p.mu <- struct{}{}
	ts := p.find()
	name, isOn := p.phone.privacy()
	message := ""
	switch {
	case on && !isOn && !claimed:
		message = msgOtherConnection
	case on && !isOn:
		message = p.turnOn(ctx, ts)
	case on:
		message = p.repair(ctx, ts, name)
	case isOn:
		message = p.turnOff(ctx, ts)
	case !p.cleanup(ctx, ts): // off already: only a rule may be left
		message = msgRuleLeft
	}
	<-p.mu

	p.jobMu.Lock()
	defer p.jobMu.Unlock()
	// Given up only if the connection has ended off.
	if claimed {
		p.phone.release(kindTailscale)
	}
	p.job, p.message = "", message
}

// look is the whole view. p.mu is held.
func (p *privateConn) look(ctx context.Context, ts tailscaleCLI) model.PrivateView {
	view, _ := p.state(ctx, ts)
	if ts != nil {
		reached, err := ts.Reaches(ctx, p.adminPort)
		view.Exposed = err == nil && reached
	}
	return view
}

// state is the view without Exposed, and, while the connection is off, the name
// Tailscale gives this computer. p.mu is held.
func (p *privateConn) state(ctx context.Context, ts tailscaleCLI) (model.PrivateView, string) {
	stored, on := p.phone.privacy()
	port := p.phone.number()
	view := model.PrivateView{On: on, Command: tailnet.Command(port)}

	if on {
		view.State, view.Address = stateOn, address(stored)
		if view.Cause, view.Name = broken(ctx, ts, stored, port); view.Cause != "" {
			view.State = stateBroken
		}
		return view, ""
	}

	if ts == nil {
		view.State = stateMissing
		return view, ""
	}
	info, err := ts.Info(ctx)
	if err != nil || !info.Running {
		view.State = stateStopped
		return view, ""
	}
	view.Address = address(info.Name)
	if !usable(info) {
		view.State = stateNoHTTPS
		return view, info.Name
	}
	switch rule, err := ts.Rule(ctx, info.Name, port); {
	case err != nil:
		view.State = stateStopped
	case rule == tailnet.RuleOther:
		view.State = stateBusy
	default:
		view.State = stateReady
	}
	return view, info.Name
}

// broken says why the connection that is on under the name stored does not work,
// or "" if it does. name is the new name of a computer that was renamed, which is
// shown and never logged.
func broken(ctx context.Context, ts tailscaleCLI, stored string, port int) (cause, name string) {
	if ts == nil {
		return stateMissing, ""
	}
	info, err := ts.Info(ctx)
	switch {
	case err != nil || !info.Running:
		return stateStopped, ""
	case !usable(info):
		return stateNoHTTPS, ""
	case !strings.EqualFold(info.Name, stored):
		return causeRenamed, info.Name
	}
	switch rule, err := ts.Rule(ctx, stored, port); {
	case err == nil && rule == tailnet.RuleOurs:
		return "", ""
	case err == nil && rule == tailnet.RuleNone:
		return causeRule, ""
	}
	return causeOther, ""
}

// turnOn makes the connection private. The rule is recorded before it is set. If
// a step before the choice is stored fails, the rule is removed again and the
// connection stays as it was.
func (p *privateConn) turnOn(ctx context.Context, ts tailscaleCLI) string {
	view, name := p.state(ctx, ts)
	if view.State != stateReady {
		return "" // the page says what is missing
	}
	// Tailscale must lead to our own port, not to whoever else has the number.
	port, err := p.phone.open()
	if err != nil {
		return portMessage(port, portTaken(err))
	}
	if !p.record(name, port) {
		return msgFailed
	}
	if !p.addRule(ctx, ts, name, port) {
		return p.undo(ts, msgUnavailable)
	}
	if message := p.removal().switched(p.store.SwitchToPrivate(name)); message != "" {
		return p.undo(ts, message)
	}
	message := p.switchTo(name)
	p.log.Info("private connection on")
	return message
}

// repair sets the rule again. A rule we recorded for another name or port goes
// first. A new name counts as turning on: the phones are removed, as they know
// the old one.
func (p *privateConn) repair(ctx context.Context, ts tailscaleCLI, stored string) string {
	if ts == nil {
		return msgUnavailable
	}
	info, err := ts.Info(ctx)
	if err != nil || !usable(info) {
		return msgUnavailable
	}
	port, err := p.phone.open()
	if err != nil {
		return portMessage(port, portTaken(err))
	}
	old, recorded := p.store.PrivateRule()
	if recorded && (!strings.EqualFold(old.Name, info.Name) || old.Port != port) && !p.cleanup(ctx, ts) {
		p.log.Warn("Tailscale rule not removed")
		return msgRuleLeft
	}
	if ruleIs(ctx, ts, info.Name, port, tailnet.RuleOther) {
		return msgRuleBusy
	}
	if !p.record(info.Name, port) {
		return msgFailed
	}
	renamed := !strings.EqualFold(info.Name, stored)
	if !p.addRule(ctx, ts, info.Name, port) {
		if renamed {
			return p.undo(ts, msgUnavailable)
		}
		return msgUnavailable // a rule that was there is left alone
	}
	message := ""
	if renamed {
		if message := p.removal().switched(p.store.SwitchToPrivate(info.Name)); message != "" {
			return p.undo(ts, message)
		}
		message = p.switchTo(info.Name)
	}
	p.log.Info("private connection repaired")
	return message
}

// turnOff goes back to Wi-Fi, or to the own certificate if there is one. The
// phones go with the switch, on disk first; if it can't be saved, they stay as
// they were and the connection stays private. The port is opened to the network
// only when the next code is shown, and with a certificate not at all.
func (p *privateConn) turnOff(ctx context.Context, ts tailscaleCLI) string {
	if message := p.removal().switched(p.store.SwitchFromPrivate()); message != "" {
		return message
	}
	_, certified, _ := p.store.Certificate()
	p.phone.leavePrivate(certified)
	message := ""
	if !p.removal().latecomers() {
		message = msgFailed
	}
	// Without a record, as with a damaged private.json, the rule is not known to
	// be gone.
	if _, recorded := p.store.PrivateRule(); !recorded || !p.cleanup(ctx, ts) {
		p.log.Warn("Tailscale rule not removed")
		message = msgRuleLeft
	}
	p.log.Info("private connection off")
	return message
}

// switchTo moves the phones to the private name, once that is stored. Every step
// is taken, even after one has failed.
func (p *privateConn) switchTo(name string) string {
	message := ""
	if err := p.phone.localOnly(); err != nil {
		message = portMessage(p.phone.number(), portTaken(err))
	}
	p.phone.setName(name)
	if !p.removal().latecomers() {
		message = msgFailed
	}
	return message
}

// removal removes the paired phones.
func (p *privateConn) removal() removal { return removal{p.store, p.hub, p.log, p.removed} }

// record notes the rule that is about to be set, so that it is never forgotten.
func (p *privateConn) record(name string, port int) bool {
	if err := p.store.SetPrivateRule(&store.PrivateRule{Name: name, Port: port}); err != nil {
		p.log.Error("private connection not saved", "err", err)
		return false
	}
	return true
}

// cleanup removes the rule we recorded, if it is still there, and reports
// whether it is gone. It has its own time limit.
func (p *privateConn) cleanup(ctx context.Context, ts tailscaleCLI) bool {
	recorded, ok := p.store.PrivateRule()
	if !ok {
		return true
	}
	if ts == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, cleanupLimit)
	defer cancel()
	info, err := ts.Info(ctx)
	if err != nil {
		return false
	}
	rule, err := ts.Rule(ctx, recorded.Name, recorded.Port)
	if err != nil {
		return false
	}
	// Under an old name the rule leads nowhere, and Off could not remove it.
	renamed := info.Name != "" && !strings.EqualFold(info.Name, recorded.Name)
	if !renamed && rule == tailnet.RuleOurs && ts.Off(ctx) != nil {
		return false
	}
	if err := p.store.SetPrivateRule(nil); err != nil {
		p.log.Error("private connection not saved", "err", err)
	}
	return true
}

// addRule sets our rule and reports whether it is then there.
func (p *privateConn) addRule(ctx context.Context, ts tailscaleCLI, name string, port int) bool {
	ok := ts.On(ctx, port) == nil && ruleIs(ctx, ts, name, port, tailnet.RuleOurs)
	if !ok {
		p.log.Warn("Tailscale rule not set")
	}
	return ok
}

// undo removes the rule of a change that failed, and returns what to say. It is
// not held to the time the change had, which may be used up.
func (p *privateConn) undo(ts tailscaleCLI, message string) string {
	if !p.cleanup(p.ctx, ts) {
		p.log.Warn("Tailscale rule not removed")
		return msgRuleLeft
	}
	return message
}

// ruleIs reports whether the rules could be read and are as want says.
func ruleIs(ctx context.Context, ts tailscaleCLI, name string, port int, want tailnet.Rule) bool {
	rule, err := ts.Rule(ctx, name, port)
	return err == nil && rule == want
}

// usable reports whether Tailscale can serve this computer over HTTPS.
func usable(info tailnet.Info) bool { return info.Running && info.HTTPS && info.Name != "" }

// address is where phones find the private connection, or "" without a name.
func address(name string) string {
	if name == "" {
		return ""
	}
	return "https://" + net.JoinHostPort(name, strconv.Itoa(tailnet.Port))
}
