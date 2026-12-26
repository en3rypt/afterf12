package main

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"time"
)

const (
	loopback      = "127.0.0.1"
	controlHeader = "X-Deck-Control"
	openLimit     = time.Second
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
	req.Header.Set(controlHeader, token)
	client := &http.Client{
		// The token never goes through a proxy or on to another address.
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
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

// portInUse is what the user is told when a port cannot be opened.
func portInUse(port int) string { return "Port " + strconv.Itoa(port) + " is in use" }
