package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"syscall"
	"testing"
	"time"

	"deck/internal/httpd"
	"deck/internal/platform/fake"
)

func TestPortMessages(t *testing.T) {
	// The error of a port that is really taken.
	held, err := listen(loopback, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	_, taken := listen(loopback, portOf(held))
	if taken == nil || !portTaken(taken) {
		t.Fatalf("a taken port: %v", taken)
	}
	denied := &net.OpError{Op: "listen", Net: "tcp4", Err: os.NewSyscallError("bind", syscall.EACCES)}
	for _, other := range []error{denied, errors.New("boom")} {
		if portTaken(other) {
			t.Errorf("%v counts as taken", other)
		}
	}
	if got := portMessage(47800, true); got != "Port 47800 is in use" {
		t.Errorf("taken: %q", got)
	}
	if got := portMessage(47800, false); got != "Can't open port 47800" {
		t.Errorf("otherwise: %q", got)
	}

	// The menu says the same about the phone port.
	system := fake.New()
	m := &menu{phones: func() int { return 0 }, login: func() bool { return false }}
	ended, end := context.WithCancel(t.Context())
	end() // the main loop only has to hand out the menu
	if err := system.Run(ended, m.attach, func(string) {}); err != nil {
		t.Fatal(err)
	}
	p, ports, _ := testPhonePort(t, false, nil)
	p.blocked = m.setBlocked
	port := strconv.Itoa(p.port)
	for _, c := range []struct {
		refuse error
		want   string
	}{
		{taken, "Port " + port + " is in use"},
		{denied, "Can't open port " + port},
		{nil, "No phone connected"},
	} {
		ports.refuse[loopback] = c.refuse
		p.start(false)
		if got := system.Menu()[0].Title; got != c.want {
			t.Errorf("after %v the menu says %q, want %q", c.refuse, got, c.want)
		}
	}
}

// The first agent holds the port before it serves it, so a second launch waits.
func TestSecondLaunchWaits(t *testing.T) {
	const (
		token = "the-control-token"
		delay = 2 * time.Second
	)
	l, err := listen(loopback, 0)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/admin/open" || r.Header.Get(httpd.ControlHeader) != token {
			w.WriteHeader(http.StatusUnauthorized)
		}
	})}
	t.Cleanup(func() {
		server.Close()
		l.Close()
	})

	before := time.Now()
	serving := time.AfterFunc(delay, func() { _ = server.Serve(l) })
	defer serving.Stop()
	if !askToOpen(t.Context(), portOf(l), token) {
		t.Fatalf("gave up after %v", time.Since(before))
	}
	if d := time.Since(before); d < delay {
		t.Errorf("answered after %v, before anything served", d)
	}
}
