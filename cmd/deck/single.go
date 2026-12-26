package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"time"

	"deck/internal/httpd"
)

const (
	loopback  = "127.0.0.1"
	dialLimit = time.Second      // to reach an agent that runs
	openLimit = 20 * time.Second // for its answer; it may still be starting
)

// askToOpen asks an agent that already runs to show the editor. It reports
// whether one did.
func askToOpen(ctx context.Context, port int, token string) bool {
	ctx, cancel := context.WithTimeout(ctx, openLimit)
	defer cancel()
	address := "http://" + net.JoinHostPort(loopback, strconv.Itoa(port)) + "/admin/open"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, nil)
	if err != nil {
		return false
	}
	req.Header.Set(httpd.ControlHeader, token)
	client := &http.Client{
		// The token never goes through a proxy or on to another address.
		Transport: &http.Transport{
			Proxy:             nil,
			DialContext:       (&net.Dialer{Timeout: dialLimit}).DialContext,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

// listen opens a port on an IPv4 address.
func listen(host string, port int) (net.Listener, error) {
	return net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
}

// portOf is the port a listener is really bound to.
func portOf(l net.Listener) int { return l.Addr().(*net.TCPAddr).Port }

// portTaken reports whether a port was not opened because another program has
// it.
func portTaken(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }

// portMessage is what the user is told when a port cannot be opened.
func portMessage(port int, taken bool) string {
	if taken {
		return "Port " + strconv.Itoa(port) + " is in use"
	}
	return "Can't open port " + strconv.Itoa(port)
}
