package main

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"deck/internal/brand"
	"deck/internal/platform"
)

// The menu's items.
const (
	menuStatus  = "status"
	menuConnect = "connect"
	menuOpen    = "open"
	menuAnswer  = "answer"
	menuLogin   = "login"
	menuQuit    = "quit"
)

// pagePhones is the editor's page for connecting a phone.
const pagePhones = "phones"

const browserLimit = 10 * time.Second

// menuState is what the menu shows.
type menuState struct {
	phones  int  // connected phones
	pending int  // approvals waiting
	blocked int  // the phone port that cannot be opened, or 0
	other   bool // it cannot for another reason than that it is in use
	login   bool
}

// statusText is the first line of the menu.
func statusText(s menuState) string {
	switch {
	case s.blocked != 0:
		return portMessage(s.blocked, !s.other)
	case s.pending == 1:
		return "1 approval waiting"
	case s.pending > 1:
		return fmt.Sprintf("%d approvals waiting", s.pending)
	case s.phones == 1:
		return "1 phone connected"
	case s.phones > 1:
		return fmt.Sprintf("%d phones connected", s.phones)
	}
	return "No phone connected"
}

func menuItems(s menuState) []platform.MenuItem {
	return []platform.MenuItem{
		{ID: menuStatus, Title: statusText(s), Disabled: true},
		{ID: menuConnect, Title: "Connect a phone…"},
		{ID: menuOpen, Title: "Open editor"},
		{Separator: true},
		{ID: menuAnswer, Title: "Answer Claude at the computer", Disabled: s.pending == 0},
		{ID: menuLogin, Title: "Start at login", Checked: s.login},
		{Separator: true},
		{ID: menuQuit, Title: "Quit " + brand.Name},
	}
}

// menu keeps the menu bar item up to date. It is safe for concurrent use.
type menu struct {
	phones func() int
	login  func() bool

	mu      sync.Mutex
	ui      platform.UI // nil until the platform runs
	pending int
	blocked int
	other   bool
}

func (m *menu) attach(ui platform.UI) { m.change(func() { m.ui = ui }) }

func (m *menu) setPending(n int) { m.change(func() { m.pending = n }) }

func (m *menu) setBlocked(port int, err error) {
	m.change(func() { m.blocked, m.other = port, !portTaken(err) })
}

func (m *menu) refresh() { m.change(func() {}) }

// change applies f and shows the result, one change at a time.
func (m *menu) change(f func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f()
	if m.ui == nil {
		return
	}
	m.ui.SetMenu(menuItems(menuState{
		phones:  m.phones(),
		pending: m.pending,
		blocked: m.blocked,
		other:   m.other,
		login:   m.login(),
	}))
	m.ui.SetAttention(m.pending > 0)
}

// connectedPhones counts the paired phones that have a stream. One phone may
// have several.
func (a *app) connectedPhones() int {
	n := 0
	for _, d := range a.store.Devices() {
		if a.hub.Online(d.ID) {
			n++
		}
	}
	return n
}

// click carries out a menu item. quit ends the program.
func (a *app) click(id string, quit func()) {
	switch id {
	case menuConnect:
		a.openEditor(pagePhones)
	case menuOpen, platform.MenuReopen:
		a.openEditor("")
	case menuAnswer:
		a.broker.ReleaseAll()
	case menuLogin:
		a.setLogin(!a.platform.LoginItem())
	case menuQuit:
		quit()
	}
}

func (a *app) setLogin(on bool) {
	if err := a.platform.SetLoginItem(on); err != nil {
		a.log.Error("login item not set", "err", err)
	}
	a.menu.refresh()
}

// loginWatcher keeps the menu's check mark right when the editor changes the
// login item.
type loginWatcher struct {
	platform.Platform
	changed func()
}

func (w loginWatcher) SetLoginItem(on bool) error {
	err := w.Platform.SetLoginItem(on)
	w.changed()
	return err
}

// openEditor makes a new sign-in code and shows the editor at page, or at its
// first page if page is "". In developer mode it prints the address instead of
// opening a browser. It does not wait for the browser.
func (a *app) openEditor(page string) {
	address := "http://" + net.JoinHostPort(loopback, strconv.Itoa(a.adminPort)) + "/#c=" + a.admin.NewCode()
	if a.opts.dev {
		a.outMu.Lock()
		defer a.outMu.Unlock()
		fmt.Fprintf(a.stdout, "Editor: %s\n", address)
		return
	}
	if page != "" {
		address += "&p=" + page
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, browserLimit)
		defer cancel()
		// The error is not logged, because it may repeat the address and its code.
		if a.platform.OpenURL(ctx, address) != nil {
			a.log.Error("editor not opened in a browser")
		}
	}()
}
