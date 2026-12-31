package main

import (
	"context"
	"net"

	"deck/internal/auth"
	"deck/internal/brand"
	"deck/internal/httpd"
	"deck/internal/native"
	"deck/internal/platform"
	"deck/internal/platform/fake"
	"deck/web"
)

// newerItems is the menu while the settings are those of a newer version.
func newerItems() []platform.MenuItem {
	return []platform.MenuItem{
		{ID: menuStatus, Title: "Settings are from a newer version", Disabled: true},
		{ID: menuOpen, Title: "Open editor"},
		{ID: menuQuit, Title: "Quit"},
	}
}

// runNewer is the program for a data folder of a newer version, in place of all
// the rest: the editor's page says why. No port for phones is opened and nothing
// is written. control is the token of a second launch. It returns when the
// program is to stop.
func (a *app) runNewer(adminListener net.Listener, dataDir, control string) error {
	// Nothing is typed or pressed, whatever the settings say.
	off := func() bool { return false }
	if a.opts.fake {
		system := fake.New()
		system.SetInputOn(off)
		a.platform = system
	} else {
		system, err := native.New(dataDir, off)
		if err != nil {
			return err
		}
		a.platform = system
	}
	a.admin = auth.NewAdmin(nil)
	server := httpd.NewServer(httpd.NewNewer(httpd.NewerDeps{
		Static:       web.FS,
		Admin:        a.admin,
		ControlToken: control,
		OpenEditor:   func() { a.openEditor("") },
		Version:      brand.Version,
	}))
	serve(server, adminListener, a.log)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
		defer cancel()
		_ = server.Shutdown(ctx) // one that does not finish in time is closed
		_ = server.Close()
	}()

	if a.opts.dev {
		a.openEditor("")
	}
	ready := func(ui platform.UI) { ui.SetMenu(newerItems()) }
	return a.platform.Run(a.ctx, ready, a.clickNewer)
}

// clickNewer carries out an item of newerItems.
func (a *app) clickNewer(id string) {
	switch id {
	case menuOpen, platform.MenuReopen:
		a.openEditor("")
	case menuQuit:
		a.quit()
	}
}
