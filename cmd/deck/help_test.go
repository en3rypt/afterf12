package main

// Where the help guide tries the page for phones, without opening anything, and
// how many phones a request is noted with.

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"

	"deck/internal/cert"
	"deck/internal/httpd"
	"deck/internal/hub"
	"deck/internal/model"
	"deck/internal/recent"
	"deck/internal/store"
)

func TestPhoneAt(t *testing.T) {
	var opened []string // the hosts listened on
	here := []netip.Addr{netip.MustParseAddr("192.168.0.10")}
	listen := func(host string, _ int) (net.Listener, error) {
		opened = append(opened, host)
		return net.Listen("tcp", "127.0.0.1:0")
	}
	p := &phonePort{lan: true, listen: listen, addrs: func() []netip.Addr { return here },
		blocked: func(int, error) {}, log: slog.New(slog.DiscardHandler), server: &http.Server{}}
	t.Cleanup(func() { _ = p.server.Close() })
	m := &menu{login: func() bool { return false }}
	a := &app{menu: m, phone: p}
	asked := func(what, url string, want error) {
		t.Helper()
		before := len(opened)
		got, err := a.phoneAt()
		if got != url || !errors.Is(err, want) {
			t.Errorf("%s: %q, %v, want %q, %v", what, got, err, url, want)
		}
		if len(opened) != before {
			t.Errorf("%s: asking opened %v", what, opened[before:])
		}
	}

	asked("nothing open", "", httpd.ErrNotOpen)
	p.start(false)
	asked("open to this computer only", "", httpd.ErrNotOpen)
	url, err := p.url() // as showing a code does
	if err != nil {
		t.Fatal(err)
	}
	asked("open to the network", url, nil)
	here = nil
	asked("no network", "", httpd.ErrNoNetwork)

	// Private: this computer's port, under the private name.
	if err := p.localOnly(); err != nil {
		t.Fatal(err)
	}
	asked("private, name not known", "", errNoName)
	p.setName("macbook.example-tailnet.ts.net")
	asked("private", "https://macbook.example-tailnet.ts.net:47802", nil)

	// A port that cannot be opened is what there is to say, whatever else.
	m.setBlocked(47800, errors.New("another reason"))
	var port *httpd.PortError
	if _, err := a.phoneAt(); !errors.As(err, &port) || port.Message != "Can't open port 47800" {
		t.Errorf("blocked: %v", err)
	}
	m.setBlocked(0, nil)

	// With the own certificate, the certificate port, and only while it is open.
	p.leavePrivate(true)
	here = []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	made, err := cert.Make("mac.local", here[0], time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.own = &ownConn{phone: p, lan: true, addrs: p.addrs, listen: listen, now: time.Now,
		log: p.log, blocked: func(int, error) {}, made: made, tlsPort: 47803}
	asked("certificate port closed", "", httpd.ErrNotOpen)
	a.own.mu.Lock()
	message := a.own.openEncrypted()
	a.own.mu.Unlock()
	if message != "" {
		t.Fatal(message)
	}
	t.Cleanup(a.own.closeEncrypted)
	asked("certificate port open", a.own.address(here[0]), nil)
	here = nil
	asked("no network with the certificate", "", httpd.ErrNoNetwork)
	here = []netip.Addr{netip.MustParseAddr("10.0.0.5")}
	asked("another network", "", errNotOpened)
}

// A request is noted with the number of phones, not of their streams.
func TestAskedPhones(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &app{store: s, hub: hub.New(), recent: recent.New(nil)}
	t.Cleanup(a.hub.Close)
	for _, id := range []string{"d_a", "d_b"} {
		may := model.FullControl()
		if id == "d_b" {
			may = model.List[string]{}
		}
		if err := s.PutDevice(model.Device{ID: id, Name: id, Key: "AAAA", May: may}); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := a.hub.Subscribe(id); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.asked(recent.Asked{Source: "claude", Phones: a.approvers(), Way: recent.WayHeld, ID: "x"})
	if got := a.recent.Requests(); len(got) != 1 || got[0].Phones != 1 {
		t.Errorf("%+v", got)
	}
}
