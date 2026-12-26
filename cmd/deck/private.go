package main

import (
	"context"
	"log/slog"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"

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
)

// What the Phones page is told when a change does not work out.
const (
	msgUnavailable = "The private connection isn't available"
	msgRuleLeft    = "Tailscale still has the rule. To remove it, run: tailscale serve --https=47802 off"
	msgRuleBusy    = "Tailscale already uses port 47802 for something else"
	msgFailed      = "Something went wrong"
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
// The tailnet's name is never logged.
type privateConn struct {
	store     *store.Store
	hub       *hub.Hub
	phone     *phonePort
	adminPort int
	find      func() tailscaleCLI // nil if there is none
	log       *slog.Logger

	mu sync.Mutex // one look or change at a time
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

// View says what the state of the connection is.
func (p *privateConn) View(ctx context.Context) model.PrivateView {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.look(ctx, p.find())
}

// Set turns the connection on or off. Turning it on while it is on repairs it.
// What did not work is said in the view's message.
func (p *privateConn) Set(ctx context.Context, on bool) (model.PrivateView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// A page that is closed must not leave a change half done. Each command has
	// its own time limit.
	ctx = context.WithoutCancel(ctx)
	ts := p.find()
	name, isOn := p.phone.privacy()
	message := ""
	switch {
	case on && !isOn:
		message = p.turnOn(ctx, ts)
	case on:
		message = p.repair(ctx, ts, name)
	case isOn:
		message = p.turnOff(ctx, ts, name)
	}
	view := p.look(ctx, ts)
	view.Message = message
	return view, nil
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
		view.State, view.Address = stateBroken, address(stored)
		if ts != nil {
			info, err := ts.Info(ctx)
			if err == nil && usable(info) && strings.EqualFold(info.Name, stored) &&
				ruleIs(ctx, ts, stored, port, tailnet.RuleOurs) {
				view.State = stateOn
			}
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

// turnOn makes the connection private. If a step before the choice is stored
// fails, the rule is removed again and nothing else changes.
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
	if !p.addRule(ctx, ts, name, port) {
		return p.undo(ctx, ts, name, port, msgUnavailable)
	}
	if err := p.store.SetPrivate(true, name); err != nil {
		p.log.Error("private connection not saved", "err", err)
		return p.undo(ctx, ts, name, port, msgFailed)
	}
	message := p.switchTo(name)
	p.log.Info("private connection on")
	return message
}

// repair sets the rule again. A new name counts as turning on: the phones are
// removed, as they know the old one. Our rule under the old name goes first,
// because Tailscale's port counts as taken while it is there.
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
	renamed := !strings.EqualFold(info.Name, stored)
	// A rule under the old name that is not ours is left alone.
	if renamed && ruleIs(ctx, ts, stored, port, tailnet.RuleOurs) && ts.Off(ctx) != nil {
		p.log.Warn("Tailscale rule not removed")
		return msgRuleLeft
	}
	if ruleIs(ctx, ts, info.Name, port, tailnet.RuleOther) {
		return msgRuleBusy
	}
	if !p.addRule(ctx, ts, info.Name, port) {
		if renamed {
			return p.undo(ctx, ts, info.Name, port, msgUnavailable)
		}
		return msgUnavailable // a rule that was there is left alone
	}
	message := ""
	if renamed {
		if err := p.store.SetPrivate(true, info.Name); err != nil {
			p.log.Error("private connection not saved", "err", err)
			return p.undo(ctx, ts, info.Name, port, msgFailed)
		}
		message = p.switchTo(info.Name)
	}
	p.log.Info("private connection repaired")
	return message
}

// turnOff goes back to Wi-Fi. The port is opened to the network only when the
// next code is shown.
func (p *privateConn) turnOff(ctx context.Context, ts tailscaleCLI, name string) string {
	if err := p.store.SetPrivate(false, ""); err != nil {
		p.log.Error("private connection not saved", "err", err)
		return msgFailed
	}
	p.phone.leavePrivate()
	message := ""
	if !p.removePhones() {
		message = msgFailed
	}
	gone := false
	if ts != nil && name != "" {
		if rule, err := ts.Rule(ctx, name, p.phone.number()); err == nil {
			gone = rule != tailnet.RuleOurs || ts.Off(ctx) == nil
		}
	}
	if !gone {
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
	if !p.removePhones() {
		message = msgFailed
	}
	return message
}

// removePhones removes every paired phone and ends its streams.
func (p *privateConn) removePhones() bool {
	devices := p.store.Devices()
	err := p.store.DeleteAllDevices()
	for _, d := range devices {
		p.hub.Kick(d.ID)
	}
	if err != nil {
		p.log.Error("phones not removed from disk", "err", err)
		return false
	}
	p.log.Info("phones removed", "count", len(devices))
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

// undo removes the rule of a change that failed, if it is ours, and returns what
// to say.
func (p *privateConn) undo(ctx context.Context, ts tailscaleCLI, name string, port int, message string) string {
	if ruleIs(ctx, ts, name, port, tailnet.RuleOurs) && ts.Off(ctx) != nil {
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
