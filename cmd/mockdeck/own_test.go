package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deck/internal/brand"
	"deck/internal/model"
)

// ownServer serves the editor's port in one of the -own states.
func ownServer(t *testing.T, start string) (*mock, func(method, path, body string, into any) int) {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	m.ownStart = start
	m.resetOwn()
	s := httptest.NewServer(m.adminHandler())
	t.Cleanup(s.Close)
	return m, func(method, path, body string, into any) int {
		t.Helper()
		req, err := http.NewRequest(method, s.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer mock")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if into != nil {
			if err := model.DecodeStrict(resp.Body, into); err != nil {
				t.Fatalf("%s %s %s: %v", method, path, body, err)
			}
		}
		return resp.StatusCode
	}
}

// Which fields are filled follows the tables of section 33.
func TestOwnStates(t *testing.T) {
	for _, tc := range []struct {
		start, state                 string
		certificate, address, window bool
		seen, known                  bool
	}{
		{start: "off", state: "off"},
		{start: "setup", state: "setup", certificate: true, window: true, known: true},
		{start: "seen", state: "setup", certificate: true, window: true, seen: true, known: true},
		{start: "closed", state: "setup", certificate: true, known: true},
		{start: "android", state: "setup", certificate: true, window: true, known: true},
		{start: "iphone", state: "setup", certificate: true, window: true, known: true},
		{start: "on", state: "on", certificate: true, address: true, known: true},
		{start: "moved", state: "moved", certificate: true, known: true},
		{start: "ended", state: "ended", certificate: true, known: true},
		{start: "broken", state: "broken", known: true},
	} {
		_, call := ownServer(t, tc.start)
		var view model.OwnView
		var system model.SystemInfo
		call("GET", "/admin/own", "", &view)
		call("GET", "/admin/system", "", &system)
		named := tc.state != "broken"
		if view.State != tc.state || system.Own != tc.known || view.Remove ||
			(view.Host != "") != named || (view.Network != "") != named ||
			(view.Tag != "") != tc.certificate || (view.Fingerprint != "") != tc.certificate ||
			(view.Ends != 0) != tc.certificate || (view.Address != "") != tc.address ||
			(view.Setup != nil) != tc.window || (tc.window && view.Setup.Seen != tc.seen) {
			t.Errorf("-own %s: %+v, known %v", tc.start, view, system.Own)
		}
		if tc.certificate && len(strings.Split(view.Fingerprint, ":")) != 32 {
			t.Errorf("-own %s: fingerprint %q", tc.start, view.Fingerprint)
		}
		if tc.start == "ended" && view.Ends >= model.Ms(time.Now()) {
			t.Errorf("-own ended: ends in the future")
		}
	}
}

func TestOwnActions(t *testing.T) {
	m, call := ownServer(t, "off")
	m.seenAfter = time.Hour
	do := func(action string, status int, state string) model.OwnView {
		t.Helper()
		var view model.OwnView
		body := fmt.Sprintf(`{"do":%q}`, action)
		if status != http.StatusOK {
			if got := call("POST", "/admin/own", body, nil); got != status {
				t.Errorf("%s: status %d, want %d", action, got, status)
			}
			call("GET", "/admin/own", "", &view)
		} else if got := call("POST", "/admin/own", body, &view); got != status {
			t.Errorf("%s: status %d, want %d", action, got, status)
		}
		if view.State != state {
			t.Errorf("%s: state %q, want %q", action, view.State, state)
		}
		return view
	}
	phones := func(want int) {
		t.Helper()
		m.mu.Lock()
		defer m.mu.Unlock()
		if len(m.devices) != want {
			t.Errorf("%d phones, want %d", len(m.devices), want)
		}
	}

	for _, action := range []string{"open", "done", "switch", "cancel", "off"} {
		do(action, http.StatusConflict, "off")
	}
	do("forget", http.StatusBadRequest, "off")
	do("prepare", http.StatusOK, "setup")
	do("prepare", http.StatusConflict, "setup")
	do("off", http.StatusConflict, "setup")
	do("switch", http.StatusConflict, "setup") // no phone yet
	if view := do("cancel", http.StatusOK, "off"); !view.Remove || view.Tag != ownTag || view.Setup != nil {
		t.Errorf("after cancel: %+v", view)
	}
	if view := do("dismiss", http.StatusOK, "off"); view.Remove || view.Tag != "" {
		t.Errorf("after dismiss: %+v", view)
	}
	phones(2)

	m.seenAfter = 0
	do("prepare", http.StatusOK, "setup")
	if view := do("switch", http.StatusOK, "on"); view.Setup != nil || view.Address != ownAddress {
		t.Errorf("after switch: %+v", view)
	}
	phones(0)
	m.seenAfter = time.Hour
	if view := do("open", http.StatusOK, "on"); view.Setup == nil || view.Setup.Seen {
		t.Errorf("adding a phone: %+v", view)
	}
	if view := do("done", http.StatusOK, "on"); view.Setup != nil {
		t.Errorf("after done: %+v", view)
	}
	if view := do("off", http.StatusOK, "off"); !view.Remove || view.Tag != ownTag {
		t.Errorf("after off: %+v", view)
	}
}

// Without a readable certificate there is no tag to name.
func TestOwnBrokenOff(t *testing.T) {
	_, call := ownServer(t, "broken")
	var view model.OwnView
	if status := call("POST", "/admin/own", `{"do":"off"}`, &view); status != http.StatusOK ||
		view.State != "off" || !view.Remove || view.Tag != "" {
		t.Errorf("off from broken: %d %+v", status, view)
	}
}

func TestOwnShowCode(t *testing.T) {
	for start, want := range map[string]string{
		"off":    "http://192.168.0.10:",
		"setup":  "http://192.168.0.10:",
		"on":     ownAddress + "/#p=",
		"moved":  "The certificate was made for another network",
		"ended":  "The certificate has ended",
		"broken": "The certificate can't be used",
	} {
		_, call := ownServer(t, start)
		if ownNoCode[start] != "" {
			var refused model.ErrorResponse
			if status := call("POST", "/admin/pair", "", &refused); status != http.StatusUnprocessableEntity ||
				refused.Message != want {
				t.Errorf("-own %s: %d %+v", start, status, refused)
			}
			continue
		}
		var offer model.PairOffer
		if status := call("POST", "/admin/pair", "", &offer); status != http.StatusOK ||
			!strings.HasPrefix(offer.URL, want) {
			t.Errorf("-own %s: %d %q", start, status, offer.URL)
		}
	}
}

func TestOwnSetupPage(t *testing.T) {
	for start, phone := range map[string]string{
		"setup": "", "android": "android", "iphone": "iphone", "seen": "android",
	} {
		_, call := ownServer(t, start)
		var view model.OwnView
		call("GET", "/admin/own", "", &view)
		if view.Setup == nil || view.Setup.Phone != phone || view.Setup.File != brand.ID+"-"+ownTag+".crt" {
			t.Errorf("-own %s: %+v", start, view.Setup)
		}
	}
}

// The phones' state names the setup page exactly while a certificate is being
// set up and its window is open, and each change is sent.
func TestOwnPhoneState(t *testing.T) {
	m, call := ownServer(t, "off")
	rev := 0
	check := func(when string, want int) {
		t.Helper()
		m.mu.Lock()
		defer m.mu.Unlock()
		state, _ := m.snapshot()
		if state.Setup != want || state.Rev == rev {
			t.Errorf("%s: setup %d, want %d; revision %d after %d", when, state.Setup, want, state.Rev, rev)
		}
		rev = state.Rev
	}
	do := func(action string) {
		t.Helper()
		if status := call("POST", "/admin/own", fmt.Sprintf(`{"do":%q}`, action), nil); status != http.StatusOK {
			t.Fatalf("%s: status %d", action, status)
		}
	}
	check("at the start", 0)
	m.seenAfter = 0
	do("prepare")
	check("after prepare", 47804)
	do("cancel")
	check("after cancel", 0)
	do("prepare")
	check("after a new prepare", 47804)
	do("switch")
	check("after switch", 0)
	do("open")
	check("while a phone is added", 0)

	m, _ = ownServer(t, "android")
	m.mu.Lock()
	defer m.mu.Unlock()
	if state, _ := m.snapshot(); state.Setup != 47804 {
		t.Errorf("-own android: setup %d", state.Setup)
	}
	m.own.until = time.Now()
	if state, _ := m.snapshot(); state.Setup != 0 {
		t.Errorf("after the time is over: setup %d", state.Setup)
	}
}

func TestUnknownOwnState(t *testing.T) {
	err := run(context.Background(), "127.0.0.1:0", "127.0.0.1:0", webDir, dataDir, "ok", "missing", "ready", "full", "off")
	if err == nil || !strings.Contains(err.Error(), "-own must be") {
		t.Errorf("run = %v", err)
	}
}
